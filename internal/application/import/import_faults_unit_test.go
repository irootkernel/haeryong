package importer_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	auth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

type postPutUnitBytes struct {
	importer.Bytes
	after func()
}

func (b *postPutUnitBytes) Put(ctx context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	o, err := b.Bytes.Put(ctx, r, commit)
	if err == nil && b.after != nil {
		fn := b.after
		b.after = nil
		fn()
	}
	return o, err
}

type interruptAfterEntryUnitCodec struct {
	importer.Codec
	stop context.CancelFunc
}

func (c interruptAfterEntryUnitCodec) Expand(ctx context.Context, r io.ReaderAt, size int64, emit func(importer.EntryInput, io.Reader) error) error {
	return c.Codec.Expand(ctx, r, size, func(entry importer.EntryInput, input io.Reader) error {
		if e := emit(entry, input); e != nil {
			return e
		}
		c.stop()
		return nil
	})
}

type publishFaultStore struct {
	*writeFaultStore
	armPublish atomic.Bool
}

type publishFaultTx struct {
	app.WriteTx
	owner *publishFaultStore
}

func (s *publishFaultStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.writeFaultStore.Write(ctx, func(tx app.WriteTx) error {
		return fn(publishFaultTx{WriteTx: tx, owner: s})
	})
}

func (t publishFaultTx) FinalizeImport(intent domain.ImportIntent, v domain.Version) error {
	if err := t.WriteTx.FinalizeImport(intent, v); err != nil {
		return err
	}
	t.owner.armPublish.Store(true)
	return nil
}

type sealConfirmStopStore struct {
	*storagetest.MemoryStore
}

type sealConfirmStopTx struct {
	app.WriteTx
	store *storagetest.MemoryStore
}

func (s *sealConfirmStopStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.MemoryStore.Write(ctx, func(tx app.WriteTx) error {
		return fn(sealConfirmStopTx{WriteTx: tx, store: s.MemoryStore})
	})
}

func (t sealConfirmStopTx) ConfirmStop(id string, generation int64) error {
	if err := t.WriteTx.ConfirmStop(id, generation); err != nil {
		return err
	}
	if j, ok := t.store.Ops.Jobs[id]; ok && j.Kind == "upload_seal" && j.State == "cancelled" {
		if u, ok := t.store.Imports.Uploads[j.UploadID]; ok && u.State == "sealing" && u.SealJobID == id {
			u.State = "open"
			t.store.Imports.Uploads[j.UploadID] = u
		}
	}
	return nil
}

var _ = Describe("import sealing, publication faults, and cancellation recovery", Label("unit"), func() {
	It("TestSealByteFaultsRetainUnpublishedRetryableInput", func() {
		t := GinkgoT()
		for _, fault := range []error{syscall.EIO, syscall.EXDEV} {
			f := newPureImportFixture(t)
			u, j, cp := f.pendingSeal(t, nil, "<html>durable raw input</html>")
			var fired atomic.Bool
			f.store.SetReadFault(func() error {
				if fired.CompareAndSwap(false, true) {
					return fault
				}
				return nil
			})
			e := f.core.Process(ctx, j)
			Expect(errors.Is(e, fault)).To(BeTrue())
			Expect(fired.Load()).To(BeTrue())
			f.store.SetReadFault(nil)

			upload, e := f.store.Upload(ctx, u)
			Expect(e).NotTo(HaveOccurred())
			Expect(upload.State).To(Equal("open"))
			Expect(upload.Checkpoint).To(Equal(cp))

			r, e := f.core.Complete(ctx, f.token, u, key(t), cp)
			Expect(e).NotTo(HaveOccurred())
			retry := decoded(t, r)["job_id"]
			Expect(retry).NotTo(Equal(j))
			Expect(f.core.Process(ctx, retry)).To(Succeed())

			doc, version := f.imported(t, u, "")
			v, e := f.store.Version(ctx, version)
			Expect(e).NotTo(HaveOccurred())
			Expect(v.DocumentID).To(Equal(doc))
		}
	})

	It("TestPublicationCommitFaultRollsBackVersionEventAndJobResult", func() {
		t := GinkgoT()
		f := newPureImportFixture(t)
		u := f.sealed(t, nil, "<html>atomic final commit</html>")
		version := key(t)
		op := key(t)
		request := importer.ImportRequest{UploadID: u, DocumentPresent: true, VersionID: version}
		accepted, e := f.core.Import(ctx, f.token, op, request)
		Expect(e).NotTo(HaveOccurred())
		job := decoded(t, accepted)["job_id"]

		var fired atomic.Bool
		wf := &writeFaultStore{MemoryStore: f.store}
		pf := &publishFaultStore{writeFaultStore: wf}
		wf.onCommit = func() error {
			if pf.armPublish.Load() && fired.CompareAndSwap(false, true) {
				return syscall.ENOSPC
			}
			return nil
		}
		faultCore := importer.New(pf, auth.New(pf), f.store, staging.New())
		e = faultCore.Process(ctx, job)
		Expect(errors.Is(e, syscall.ENOSPC)).To(BeTrue())
		Expect(fired.Load()).To(BeTrue())

		_, e = f.store.Version(ctx, version)
		Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
		failed, e := f.store.Job(ctx, job)
		Expect(e).NotTo(HaveOccurred())
		Expect(failed.State).To(Equal("failed"))
		Expect(failed.Result).To(BeEmpty())

		var intent domain.ImportIntent
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; intent, e = tx.ImportIntent(job); return e })).To(Succeed())
		_, e = f.store.Document(ctx, intent.DocumentID)
		Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())

		health, e := f.store.Health(ctx)
		Expect(e).NotTo(HaveOccurred())
		events, e := f.store.Events(ctx, health.Library.StreamEpoch, 0, 64)
		Expect(e).NotTo(HaveOccurred())
		for _, event := range events {
			Expect(event.Kind).NotTo(Equal("version.published"))
		}

		replay, e := f.core.Import(ctx, f.token, op, request)
		Expect(e).NotTo(HaveOccurred())
		Expect(replay.Status).To(Equal(202))
		Expect(replay.Body).To(Equal(accepted.Body))

		r, e := f.core.Import(ctx, f.token, key(t), request)
		Expect(e).NotTo(HaveOccurred())
		Expect(f.core.Process(ctx, decoded(t, r)["job_id"])).To(Succeed())
		v, e := f.store.Version(ctx, version)
		Expect(e).NotTo(HaveOccurred())
		Expect(v.Sequence).To(Equal(int64(1)))
	})

	It("TestSealCancelAbandonFencesAndCheckpointKeys", func() {
		t := GinkgoT()
		for _, abandon := range []bool{false, true} {
			f := newPureImportFixture(t)
			s := &sealConfirmStopStore{MemoryStore: f.store}
			f.auth = auth.New(s)
			f.core = importer.New(s, f.auth, f.store, staging.New())
			u, j, cp := f.pendingSeal(t, nil, string(bytes.Repeat([]byte("a"), 16<<10)))
			coalesced, e := f.core.Complete(ctx, f.token, u, key(t), cp)
			Expect(e).NotTo(HaveOccurred())
			Expect(decoded(t, coalesced)["job_id"]).To(Equal(j))

			changed := cp
			changed.AcceptedBytes = "999"
			_, e = f.core.Complete(ctx, f.token, u, key(t), changed)
			Expect(errors.Is(e, domain.ErrTransition)).To(BeTrue())

			entered, release := make(chan struct{}), make(chan struct{})
			var blocked atomic.Bool
			f.store.SetReadFault(func() error {
				if blocked.CompareAndSwap(false, true) {
					close(entered)
					<-release
				}
				return nil
			})
			done := make(chan error, 1)
			go func() { defer GinkgoRecover(); done <- f.core.Process(ctx, j) }()
			Eventually(entered, 5*time.Second).Should(BeClosed())
			if abandon {
				_, e = f.core.Abandon(ctx, f.token, u, key(t))
			} else {
				_, e = f.auth.CancelJob(ctx, f.token, j, key(t))
			}
			Expect(e).NotTo(HaveOccurred())
			upload, e := f.store.Upload(ctx, u)
			Expect(e).NotTo(HaveOccurred())
			if abandon {
				Expect(upload.State).To(Equal("abandoned"))
			} else {
				Expect(upload.State).To(Equal("sealing"))
			}
			close(release)
			var procErr error
			Eventually(done, 5*time.Second).Should(Receive(&procErr))
			Expect(errors.Is(procErr, domain.ErrStaleWorker)).To(BeTrue())
			f.store.SetReadFault(nil)

			job, e := f.store.Job(ctx, j)
			Expect(e).NotTo(HaveOccurred())
			Expect(job.State).To(Equal("cancelled"))
			upload, e = f.store.Upload(ctx, u)
			Expect(e).NotTo(HaveOccurred())
			if abandon {
				Expect(upload.State).To(Equal("abandoned"))
				_, e := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{UploadID: u, DocumentPresent: true})
				Expect(errors.Is(e, domain.ErrTransition)).To(BeTrue())
			} else {
				Expect(upload.State).To(Equal("open"))
				Expect(upload.Checkpoint).To(Equal(cp))
				r, e := f.core.Complete(ctx, f.token, u, key(t), cp)
				Expect(e).NotTo(HaveOccurred())
				next := decoded(t, r)["job_id"]
				Expect(next).NotTo(Equal(j))
				Expect(f.core.Process(ctx, next)).To(Succeed())
			}
		}
	})

	It("TestInlineMetadataPinCleanupSurvivesRevocationAfterDurablePut", func() {
		t := GinkgoT()
		f := newPureImportFixture(t)
		u := f.sealed(t, nil, "<html>pin lifetime</html>")
		op := key(t)
		f.core.Bytes = &postPutUnitBytes{Bytes: f.store, after: func() {
			_, err := f.auth.Revoke(ctx, f.token, "")
			Expect(err).NotTo(HaveOccurred())
		}}
		_, err := f.core.Import(ctx, f.token, op, importer.ImportRequest{UploadID: u, DocumentPresent: true, Metadata: bytes.NewBufferString(`{"document":{"title":"metadata"}}`)})
		Expect(err).To(HaveOccurred())
		Expect(f.countPins("import", op)).To(Equal(0))
	})

	It("TestQueuedImportCancellationReleasesOnlyStoppedJobPins", func() {
		t := GinkgoT()
		f := newPureImportFixture(t)
		u := f.sealed(t, nil, "<html>cancel pins</html>")
		r, err := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{UploadID: u, DocumentPresent: true, Metadata: bytes.NewBufferString(`{"document":{"title":"cancel metadata"}}`)})
		Expect(err).NotTo(HaveOccurred())
		job := decoded(t, r)["job_id"]
		Expect(f.countPins("job", job)).To(BeNumerically(">", 0))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			index, e := tx.MetadataIndex(job)
			if e != nil {
				return e
			}
			return tx.AcquirePin(domain.Pin{ID: "cancel-backup", Kind: "backup", OwnerID: "keep-backup", Hash: index.Hash})
		})).To(Succeed())
		_, err = f.auth.CancelJob(ctx, f.token, job, key(t))
		Expect(err).NotTo(HaveOccurred())
		j, err := f.store.Job(ctx, job)
		Expect(err).NotTo(HaveOccurred())
		Expect(j.State).To(Equal("cancelled"))
		Expect(f.countPins("job", job)).To(Equal(0))
		Expect(f.countPins("backup", "keep-backup")).To(Equal(1))
	})

	It("TestMetadataSemanticValidationIsSharedByPreviewAndAdmission", func() {
		t := GinkgoT()
		f := newPureImportFixture(t)
		u := f.sealed(t, nil, "<html>metadata validation</html>")
		cases := map[string]string{
			"uuid":                `{"document":{"id":"not-a-uuid"}}`,
			"git_identity":        `{"sources":[{"id":"s","kind":"git","retention_mode":"reference_only"}]}`,
			"snapshot_identity":   `{"sources":[{"id":"s","kind":"snapshot","retention_mode":"reference_only"}]}`,
			"selected_snapshot":   `{"sources":[{"id":"s","kind":"snapshot","retention_mode":"selected_snapshot","snapshot_sha256":"` + strings.Repeat("a", 64) + `","asset_path":"hello.html"}]}`,
			"bounded_range":       `{"sources":[{"id":"s","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"` + strings.Repeat("a", 64) + `"}],"evidence":[{"id":"e","source_id":"s","capture_status":"reference_only","path":"hello.html","line_start":9,"line_end":2}]}`,
			"paired_range":        `{"sources":[{"id":"s","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"` + strings.Repeat("a", 64) + `"}],"evidence":[{"id":"e","source_id":"s","capture_status":"reference_only","path":"hello.html","line_start":1}]}`,
			"duplicate_id":        `{"sources":[{"id":"s","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"` + strings.Repeat("a", 64) + `"},{"id":"s","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"` + strings.Repeat("a", 64) + `"}]}`,
			"unknown_source":      `{"evidence":[{"id":"e","source_id":"missing","capture_status":"reference_only","path":"hello.html"}]}`,
			"region_without_page": `{"references":[{"id":"r","document_id":"` + key(t) + `","version_id":"` + key(t) + `","page_path":null,"region_id":"region"}]}`,
		}
		for name, metadata := range cases {
			By(name)
			_, err := f.core.Validate(ctx, f.token, "", importer.ImportRequest{UploadID: u, Metadata: bytes.NewBufferString(metadata)})
			Expect(errors.Is(err, importer.ErrPackageInvalid)).To(BeTrue(), name)
			_, err = f.core.Import(ctx, f.token, key(t), importer.ImportRequest{UploadID: u, DocumentPresent: true, Metadata: bytes.NewBufferString(metadata)})
			Expect(errors.Is(err, importer.ErrPackageInvalid)).To(BeTrue(), name)
		}
	})

	It("TestInterruptedImportCancelRecoveryReleasesOwnedIndexAndPins", func() {
		t := GinkgoT()
		f := newPureImportFixture(t)
		u := f.sealed(t, nil, "<html>cancel recovery</html>")
		response, err := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{UploadID: u, DocumentPresent: true, Metadata: bytes.NewBufferString(`{"document":{"title":"cancel recovery"}}`)})
		Expect(err).NotTo(HaveOccurred())
		job := decoded(t, response)["job_id"]
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error { _, e := tx.ClaimJob(job); return e })).To(Succeed())
		_, err = f.auth.CancelJob(ctx, f.token, job, key(t))
		Expect(err).NotTo(HaveOccurred())
		Expect(f.countPins("job", job)).To(BeNumerically(">", 0))
		f.store.SimulateRestart()
		Expect(f.core.Process(ctx, job)).To(Succeed())
		j, err := f.store.Job(ctx, job)
		Expect(err).NotTo(HaveOccurred())
		Expect(j.State).To(Equal("cancelled"))
		Expect(f.countPins("job", job)).To(Equal(0))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, e := tx.MetadataIndex(job)
			Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
			return nil
		})).To(Succeed())
	})

	It("TestInterruptedSealCancellationReclaimsOnlyStoppedPartialOwnership", func() {
		t := GinkgoT()
		for _, abandon := range []bool{false, true} {
			f := newPureImportFixture(t)
			s := &sealConfirmStopStore{MemoryStore: f.store}
			f.auth = auth.New(s)
			f.core = importer.New(s, f.auth, f.store, staging.New())
			var archive bytes.Buffer
			z := zip.NewWriter(&archive)
			for _, name := range []string{"first.html", "second.html"} {
				w, e := z.Create(name)
				Expect(e).NotTo(HaveOccurred())
				_, e = w.Write([]byte("<html>" + name + "</html>"))
				Expect(e).NotTo(HaveOccurred())
			}
			Expect(z.Close()).To(Succeed())

			target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": nil})
			response, e := f.core.Create(ctx, f.token, key(t), importer.CreateRequest{Purpose: "result", InputMode: "archive", SelectionName: "interrupted.zip", Target: target})
			Expect(e).NotTo(HaveOccurred())
			var created struct {
				ID string `json:"upload_id"`
			}
			Expect(json.Unmarshal(response.Body, &created)).To(Succeed())
			upload := created.ID
			length := int64(archive.Len())
			ack, e := f.core.Put(ctx, f.token, upload, importer.Chunk{Path: "_input", Kind: "file", Hash: sha256HexUnit(archive.String()), Length: &length, Final: true}, bytes.NewReader(archive.Bytes()))
			Expect(e).NotTo(HaveOccurred())
			cp := ack.Checkpoint
			cp.Generation++
			cp.Complete = true
			response, e = f.core.Complete(ctx, f.token, upload, key(t), cp)
			Expect(e).NotTo(HaveOccurred())
			job := decoded(t, response)["job_id"]

			workCtx, stop := context.WithCancel(ctx)
			f.core.Codec = interruptAfterEntryUnitCodec{Codec: staging.New(), stop: stop}
			Expect(errors.Is(f.core.Process(workCtx, job), context.Canceled)).To(BeTrue())
			f.core.Codec = staging.New()

			partial, e := f.store.Entries(ctx, job, "", 64)
			Expect(e).NotTo(HaveOccurred())
			Expect(partial).To(HaveLen(1))
			Expect(f.countPins("job", job)).To(BeNumerically(">", 0))
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				return tx.AcquirePin(domain.Pin{ID: "retained-seal-backup", Kind: "backup", OwnerID: "keep-recovered-seal", Hash: partial[0].Hash})
			})).To(Succeed())

			if abandon {
				_, e = f.core.Abandon(ctx, f.token, upload, key(t))
			} else {
				_, e = f.auth.CancelJob(ctx, f.token, job, key(t))
			}
			Expect(e).NotTo(HaveOccurred())

			f.store.SimulateRestart()
			Expect(f.core.Process(ctx, job)).To(Succeed())

			partial, e = f.store.Entries(ctx, job, "", 64)
			Expect(e).NotTo(HaveOccurred())
			Expect(partial).To(BeEmpty())
			Expect(f.countPins("job", job)).To(Equal(0))
			Expect(f.countPins("backup", "keep-recovered-seal")).To(Equal(1))

			u, e := f.store.Upload(ctx, upload)
			Expect(e).NotTo(HaveOccurred())
			Expect(u.Checkpoint).To(Equal(cp))
			if abandon {
				Expect(u.State).To(Equal("abandoned"))
			} else {
				Expect(u.State).To(Equal("open"))
				Expect(f.countPins("upload", upload)).To(BeNumerically(">", 0))
				response, e = f.core.Complete(ctx, f.token, upload, key(t), cp)
				Expect(e).NotTo(HaveOccurred())
				next := decoded(t, response)["job_id"]
				Expect(next).NotTo(Equal(job))
				Expect(f.core.Process(ctx, next)).To(Succeed())
			}
		}
	})
})
