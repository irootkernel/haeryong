package importer_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/adapters/contentstore"
	"haeryong.local/haeryong/internal/adapters/sqlite"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("TestSealFilesystemFaultsRetainUnpublishedRetryableInput", Label("persistence"), func() {
	t := GinkgoT()

	for _, boundary := range []contentstore.Boundary{contentstore.Write, contentstore.FileSync, contentstore.FileClose, contentstore.Rename, contentstore.DirectorySync} {
		func() {
			By(string(boundary))
			f := newFixture(t)
			u, j, cp := f.pendingSeal(t, nil, "<html>durable raw input</html>")
			fired := false
			fault := syscall.EIO
			if boundary == contentstore.Rename {
				fault = syscall.EXDEV
			}
			f.filesFault(t, func(b contentstore.Boundary) error {
				if b == boundary && !fired {
					fired = true
					return fault
				}
				return nil
			})
			{
				e := f.core.Process(ctx, j)
				Expect(!errors.Is(e, fault) || !fired).To(BeFalse(), func() string { return fmt.Sprint("actual filesystem boundary fault not reached", e) })
			}

			upload, e := f.store.Upload(ctx, u)
			Expect(e != nil || upload.State != "open" || upload.Checkpoint != cp).To(BeFalse(), func() string { return fmt.Sprint("failed seal lost accepted input/open recovery", upload, e) })

			r, e := f.core.Complete(ctx, f.token, u, key(t), cp)
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

			retry := decoded(t, r)["job_id"]
			Expect(retry == j).To(BeFalse(), func() string { return fmt.Sprint("terminal seal attempt was reused") })
			{

				e := f.core.Process(ctx, retry)
				Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
			}

			doc, version := f.imported(t, u, "")
			v, e := f.store.Version(ctx, version)
			Expect(e != nil || v.DocumentID != doc).To(BeFalse(), func() string { return fmt.Sprint("retry did not publish whole version", e) })

		}()
	}
})
var _ = It("TestPublicationDatabaseCommitFaultRollsBackVersionEventAndJobResult", Label("persistence"), func() {
	t := GinkgoT()

	f := newFixture(t)
	u := f.sealed(t, nil, "<html>atomic final commit</html>")
	version := key(t)
	op := key(t)
	request := importer.ImportRequest{UploadID: u, DocumentPresent: true, VersionID: version}
	accepted, e := f.core.Import(ctx, f.token, op, request)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	job := decoded(t, accepted)["job_id"]
	armed, fired := false, false
	f.dbFault = func(b sqlite.Boundary) error {
		if b == sqlite.BeforePublicationCommit {
			armed = true
		}
		if b == sqlite.BeforeCommit && armed && !fired {
			fired = true
			return syscall.ENOSPC
		}
		return nil
	}
	{
		e := f.core.Process(ctx, job)
		Expect(!errors.Is(e, syscall.ENOSPC) || !fired).To(BeFalse(), func() string { return fmt.Sprint("actual final SQLite commit fault not reached", e) })
	}

	f.dbFault = nil
	{
		_, e := f.store.Version(ctx, version)
		Expect(!errors.Is(e, domain.ErrNotFound)).To(BeFalse(), func() string { return fmt.Sprint("partial version escaped failed commit", e) })
	}

	failed, e := f.store.Job(ctx, job)
	Expect(e != nil || failed.State != "failed" || len(failed.Result) != 0).To(BeFalse(), func() string { return fmt.Sprint("failed publication retained success result", failed, e) })

	var intent domain.ImportIntent
	{
		e := f.store.Write(ctx, func(tx app.WriteTx) error { var e error; intent, e = tx.ImportIntent(job); return e })
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}
	{

		_, e := f.store.Document(ctx, intent.DocumentID)
		Expect(!errors.Is(e, domain.ErrNotFound)).To(BeFalse(), func() string { return fmt.Sprint("new logical document escaped failed final transaction", e) })
	}

	health, e := f.store.Health(ctx)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	events, e := f.store.Events(ctx, health.Library.StreamEpoch, 0, 64)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

	for _, event := range events {
		Expect(event.Kind == "version.published").To(BeFalse(), func() string { return fmt.Sprint("publication event escaped failed final transaction") })

	}
	replay, e := f.core.Import(ctx, f.token, op, request)
	Expect(e != nil || replay.Status != 202 || !bytes.Equal(replay.Body, accepted.Body)).To(BeFalse(), func() string { return fmt.Sprint("completed job creation receipt was rewritten", e) })

	r, e := f.core.Import(ctx, f.token, key(t), request)
	Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	{

		e := f.core.Process(ctx, decoded(t, r)["job_id"])
		Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
	}

	v, e := f.store.Version(ctx, version)
	Expect(e != nil || v.Sequence != 1).To(BeFalse(), func() string { return fmt.Sprint("retry did not produce exactly one first version", e) })

})
var _ = It("TestSealCancelAbandonFencesAndCheckpointKeys", Label("persistence"), func() {
	t := GinkgoT()

	for _, abandon := range []bool{false, true} {
		name := "cancel"
		if abandon {
			name = "abandon"
		}
		func() {
			By(name)
			f := newFixture(t)
			u, j, cp := f.pendingSeal(t, nil, string(bytes.Repeat([]byte("a"), 256<<10)))
			coalesced, e := f.core.Complete(ctx, f.token, u, key(t), cp)
			Expect(e != nil || decoded(t, coalesced)["job_id"] != j).To(BeFalse(), func() string { return fmt.Sprint("same checkpoint did not coalesce", e) })

			changed := cp
			changed.AcceptedBytes = "999"
			{
				_, e := f.core.Complete(ctx, f.token, u, key(t), changed)
				Expect(!errors.Is(e, domain.ErrTransition)).To(BeFalse(), func() string { return fmt.Sprint("different active checkpoint accepted", e) })
			}

			entered, release := make(chan struct{}), make(chan struct{})
			blocked := false
			f.filesFault(t, func(b contentstore.Boundary) error {
				if b == contentstore.Write && !blocked {
					blocked = true
					close(entered)
					<-release
				}
				return nil
			})
			done := make(chan error, 1)
			go func() { defer GinkgoRecover(); done <- f.core.Process(ctx, j) }()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				Fail(fmt.Sprint("actual FS write barrier not reached"))
			}
			if abandon {
				_, e = f.core.Abandon(ctx, f.token, u, key(t))
			} else {
				_, e = f.auth.CancelJob(ctx, f.token, j, key(t))
			}
			if e != nil {
				close(release)
				Fail(fmt.Sprint(e))
			}
			upload, e := f.store.Upload(ctx, u)
			if e != nil {
				close(release)
				Fail(fmt.Sprint(e))
			}
			if (!abandon && upload.State != "sealing") || (abandon && upload.State != "abandoned") {
				close(release)
				Fail(fmt.Sprint("writes reopened before stop confirmation", upload.State))
			}
			close(release)
			select {
			case e := <-done:
				if !errors.Is(e, domain.ErrStaleWorker) {
					Fail(fmt.Sprint("fenced worker applied or lost fence reason", e))
				}
			case <-time.After(5 * time.Second):
				Fail(fmt.Sprint("cancelled verifier did not stop"))
			}
			job, e := f.store.Job(ctx, j)
			Expect(e != nil || job.State != "cancelled").To(BeFalse(), func() string { return fmt.Sprint("stop not settled", job, e) })

			upload, e = f.store.Upload(ctx, u)
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

			if abandon {
				Expect(upload.State != "abandoned").To(BeFalse(), func() string { return fmt.Sprint("late worker reopened abandoned upload") })
				{

					_, e := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{UploadID: u, DocumentPresent: true})
					Expect(!errors.Is(e, domain.ErrTransition)).To(BeFalse(), func() string { return fmt.Sprint("abandoned input reused", e) })
				}

			} else {
				Expect(upload.State != "open" || upload.Checkpoint != cp).To(BeFalse(), func() string { return fmt.Sprint("cancel discarded accepted bytes/checkpoint", upload) })

				r, e := f.core.Complete(ctx, f.token, u, key(t), cp)
				Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

				next := decoded(t, r)["job_id"]
				Expect(next == j).To(BeFalse(), func() string { return fmt.Sprint("cancelled seal resumed instead of linked new job") })
				{

					e := f.core.Process(ctx, next)
					Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
				}

			}
		}()
	}
})

var _ = It("TestInlineMetadataPinCleanupSurvivesRevocationAfterDurablePut", Label("persistence"), func() {
	t := GinkgoT()

	f := newFixture(t)
	u := f.sealed(t, nil, "<html>pin lifetime</html>")
	op := key(t)
	f.core.Bytes = &postPutBytes{Bytes: f.store, after: func() {
		{
			_, err := f.auth.Revoke(ctx, f.token, "")
			Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
		}

	}}
	_, err := f.core.Import(ctx, f.token, op, importer.ImportRequest{UploadID: u, DocumentPresent: true, Metadata: bytes.NewBufferString(`{"document":{"title":"metadata"}}`)})
	Expect(err == nil).To(BeFalse(), func() string { return fmt.Sprint("revoked request accepted") })
	{

		n := pinCount(t, f, "import", op)
		Expect(n != 0).To(BeFalse(), func() string { return fmt.Sprintf("request-owned metadata pins leaked after revocation: %d", n) })
	}

})
var _ = It("TestQueuedImportCancellationReleasesOnlyStoppedJobPins", Label("persistence"), func() {
	t := GinkgoT()

	f := newFixture(t)
	u := f.sealed(t, nil, "<html>cancel pins</html>")
	r, err := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{UploadID: u, DocumentPresent: true, Metadata: bytes.NewBufferString(`{"document":{"title":"cancel metadata"}}`)})
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	job := decoded(t, r)["job_id"]
	{
		n := pinCount(t, f, "job", job)
		Expect(n == 0).To(BeFalse(), func() string { return fmt.Sprint("accepted import owns no pins") })
	}
	{

		err = f.store.Write(ctx, func(tx app.WriteTx) error {
			index, e := tx.MetadataIndex(job)
			if e != nil {
				return e
			}
			return tx.AcquirePin(domain.Pin{ID: "cancel-backup", Kind: "backup", OwnerID: "keep-backup", Hash: index.Hash})
		})
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}
	{

		_, err = f.auth.CancelJob(ctx, f.token, job, key(t))
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}

	j, err := f.store.Job(ctx, job)
	Expect(err != nil || j.State != "cancelled").To(BeFalse(), func() string { return fmt.Sprint(j, err) })
	{

		n := pinCount(t, f, "job", job)
		Expect(n != 0).To(BeFalse(), func() string { return fmt.Sprintf("stop-confirmed import retains owned pins: %d", n) })
	}
	{

		n := pinCount(t, f, "backup", "keep-backup")
		Expect(n != 1).To(BeFalse(), func() string { return fmt.Sprint("cancel released independent backup pin", n) })
	}

})

var _ = It("TestMetadataSemanticValidationIsSharedByPreviewAndAdmission", Label("persistence"), func() {
	t := GinkgoT()

	f := newFixture(t)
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
		func() {
			By(name)
			{
				_, err := f.core.Validate(ctx, f.token, "", importer.ImportRequest{UploadID: u, Metadata: bytes.NewBufferString(metadata)})
				Expect(!errors.Is(err, importer.ErrPackageInvalid)).To(BeFalse(), func() string { return fmt.Sprintf("preview accepted invalid semantic metadata: %v", err) })
			}

			op := key(t)
			{
				_, err := f.core.Import(ctx, f.token, op, importer.ImportRequest{UploadID: u, DocumentPresent: true, Metadata: bytes.NewBufferString(metadata)})
				Expect(!errors.Is(err, importer.ErrPackageInvalid)).To(BeFalse(), func() string { return fmt.Sprintf("admission accepted invalid semantic metadata: %v", err) })
			}

		}()
	}
})

var _ = It("TestMetadataPreparationRestartReclaimsOnlyDeadCallOwnership", Label("persistence"), func() {
	t := GinkgoT()

	f := newFixture(t)
	u := f.sealed(t, nil, "<html>namespace restart</html>")
	response, err := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{UploadID: u, DocumentPresent: true, Metadata: bytes.NewBufferString(`{"document":{"title":"linked index"}}`)})
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	job := decoded(t, response)["job_id"]
	unlinked := key(t)
	err = f.store.Write(ctx, func(tx app.WriteTx) error {
		index, e := tx.MetadataIndex(job)
		if e != nil {
			return e
		}
		if e = tx.CreateMetadataIndex(domain.MetadataIndex{ID: unlinked, PrincipalID: index.PrincipalID, Hash: index.Hash, ContentSetID: index.ContentSetID}); e != nil {
			return e
		}
		if e = tx.PutImportMetadata(unlinked, "sources", "partial", []byte(`{"id":"partial","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"`+strings.Repeat("a", 64)+`"}`)); e != nil {
			return e
		}
		for _, p := range []domain.Pin{{ID: "dead-read", Kind: "import_prepare", OwnerID: unlinked, Hash: index.Hash}, {ID: "metadata-request:" + key(t), Kind: "import", OwnerID: "dead-call", Hash: index.Hash}, {ID: "other-owner", Kind: "backup", OwnerID: "independent", Hash: index.Hash}} {
			if e = tx.AcquirePin(p); e != nil {
				return e
			}
		}
		return nil
	})
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	f.reopen(t)
	err = f.store.Write(ctx, func(tx app.WriteTx) error {
		{
			_, e := tx.MetadataIndex(unlinked)
			Expect(!errors.Is(e, domain.ErrNotFound)).To(BeFalse(), func() string { return fmt.Sprintf("dead-call index survived: %v", e) })
		}

		rows, e := tx.ImportMetadata(unlinked, "sources", "", 64)
		Expect(e != nil || len(rows) != 0).To(BeFalse(), func() string { return fmt.Sprint("partial dead-call rows survived cleanup", rows, e) })

		index, e := tx.MetadataIndex(job)
		Expect(e != nil || !index.Complete || index.JobID != job).To(BeFalse(), func() string { return fmt.Sprint("linked accepted index changed", index, e) })

		return nil
	})
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	Expect(pinCount(t, f, "import_prepare", unlinked) != 0 || pinCount(t, f, "metadata_prepare", unlinked) != 0 || pinCount(t, f, "import", "dead-call") != 0).To(BeFalse(), func() string { return fmt.Sprint("dead call pins survived restart") })
	Expect(pinCount(t, f, "backup", "independent") != 1 || pinCount(t, f, "job", job) == 0).To(BeFalse(), func() string { return fmt.Sprint("restart reclaimed independent or accepted ownership") })
	{

		err = f.core.Process(ctx, job)
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint("linked index could not publish after restart", err) })
	}

})
var _ = It("TestInterruptedImportCancelRecoveryReleasesOwnedIndexAndPins", Label("persistence"), func() {
	t := GinkgoT()

	f := newFixture(t)
	u := f.sealed(t, nil, "<html>cancel recovery</html>")
	response, err := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{UploadID: u, DocumentPresent: true, Metadata: bytes.NewBufferString(`{"document":{"title":"cancel recovery"}}`)})
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	job := decoded(t, response)["job_id"]
	{
		err = f.store.Write(ctx, func(tx app.WriteTx) error { _, e := tx.ClaimJob(job); return e })
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}
	{

		_, err = f.auth.CancelJob(ctx, f.token, job, key(t))
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}
	Expect(pinCount(t, f, "job", job) == 0).To(BeFalse(), func() string { return fmt.Sprint("unconfirmed cancellation released active pins") })

	f.reopen(t)
	{
		err = f.core.Process(ctx, job)
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}

	j, err := f.store.Job(ctx, job)
	Expect(err != nil || j.State != "cancelled").To(BeFalse(), func() string { return fmt.Sprint(j, err) })
	Expect(pinCount(t, f, "job", job) != 0).To(BeFalse(), func() string { return fmt.Sprint("confirmed recovered cancellation leaked pins") })
	{

		err = f.store.Write(ctx, func(tx app.WriteTx) error {
			_, e := tx.MetadataIndex(job)
			if !errors.Is(e, domain.ErrNotFound) {
				Fail(fmt.Sprint("cancelled index remained", e))
			}
			return nil
		})
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}

})

var _ = It("TestInterruptedSealCancellationReclaimsOnlyStoppedPartialOwnership", Label("persistence"), func() {
	t := GinkgoT()

	for _, abandon := range []bool{false, true} {
		name := "cancel"
		if abandon {
			name = "abandon"
		}
		func() {
			By(name)
			f := newFixture(t)
			var archive bytes.Buffer
			z := zip.NewWriter(&archive)
			for _, name := range []string{"first.html", "second.html"} {
				w, e := z.Create(name)
				Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
				{

					_, e = w.Write([]byte("<html>" + name + "</html>"))
					Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
				}

			}
			{
				e := z.Close()
				Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
			}

			target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": nil})
			response, e := f.core.Create(ctx, f.token, key(t), importer.CreateRequest{Purpose: "result", InputMode: "archive", SelectionName: "interrupted.zip", Target: target})
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

			var created struct {
				ID string `json:"upload_id"`
			}
			{
				e = json.Unmarshal(response.Body, &created)
				Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
			}

			upload := created.ID
			sum := sha256.Sum256(archive.Bytes())
			length := int64(archive.Len())
			ack, e := f.core.Put(ctx, f.token, upload, importer.Chunk{Path: "_input", Kind: "file", Hash: hex.EncodeToString(sum[:]), Length: &length, Final: true}, bytes.NewReader(archive.Bytes()))
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

			cp := ack.Checkpoint
			cp.Generation++
			cp.Complete = true
			response, e = f.core.Complete(ctx, f.token, upload, key(t), cp)
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

			job := decoded(t, response)["job_id"]
			workCtx, stop := context.WithCancel(ctx)
			f.core.Codec = interruptAfterEntryCodec{Codec: staging.New(), stop: stop}
			{
				e = f.core.Process(workCtx, job)
				Expect(!errors.Is(e, context.Canceled)).To(BeFalse(), func() string { return fmt.Sprint("actual worker interruption not observed", e) })
			}

			f.core.Codec = staging.New()
			partial, e := f.store.Entries(ctx, job, "", 64)
			Expect(e != nil || len(partial) != 1).To(BeFalse(), func() string {
				return fmt.Sprint("actual interrupted seal did not retain durable first entry", partial, e)
			})
			Expect(pinCount(t, f, "job", job) == 0).To(BeFalse(), func() string { return fmt.Sprint("archive input job pin missing before confirmed stop") })
			{

				e = f.store.Write(ctx, func(tx app.WriteTx) error {
					return tx.AcquirePin(domain.Pin{ID: "retained-seal-backup", Kind: "backup", OwnerID: "keep-recovered-seal", Hash: partial[0].Hash})
				})
				Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
			}

			if abandon {
				_, e = f.core.Abandon(ctx, f.token, upload, key(t))
			} else {
				_, e = f.auth.CancelJob(ctx, f.token, job, key(t))
			}
			Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

			f.reopen(t)
			{
				e = f.core.Process(ctx, job)
				Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })
			}

			partial, e = f.store.Entries(ctx, job, "", 64)
			Expect(e != nil || len(partial) != 0).To(BeFalse(), func() string {
				return fmt.Sprintf("stop-confirmed recovered seal retained partial content refs: %d %v", len(partial), e)
			})
			{

				n := pinCount(t, f, "job", job)
				Expect(n != 0).To(BeFalse(), func() string { return fmt.Sprintf("recovered cancelled seal retained owned job pins: %d", n) })
			}
			Expect(pinCount(t, f, "backup", "keep-recovered-seal") != 1).To(BeFalse(), func() string { return fmt.Sprint("stop cleanup released independent backup") })

			u, e := f.store.Upload(ctx, upload)
			Expect(e != nil || u.Checkpoint != cp).To(BeFalse(), func() string { return fmt.Sprint("raw confirmed input changed", u, e) })

			if abandon {
				Expect(u.State != "abandoned").To(BeFalse(), func() string { return fmt.Sprint("abandoned input reopened", u) })

			} else {
				Expect(u.State != "open" || pinCount(t, f, "upload", upload) == 0).To(BeFalse(), func() string { return fmt.Sprint("cancel discarded resumable raw input", u) })

				response, e = f.core.Complete(ctx, f.token, upload, key(t), cp)
				Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint(e) })

				next := decoded(t, response)["job_id"]
				Expect(next == job).To(BeFalse(), func() string { return fmt.Sprint("terminal seal reused") })
				{

					e = f.core.Process(ctx, next)
					Expect(e != nil).To(BeFalse(), func() string { return fmt.Sprint("retained raw input did not reseal", e) })
				}

			}
		}()
	}
})
