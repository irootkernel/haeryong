package importer_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"strconv"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	auth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/origins"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

type draftMemOriginFS struct {
	fs    *memfs.MemFS
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func newDraftMemOriginFS() *draftMemOriginFS {
	return &draftMemOriginFS{fs: memfs.New(), locks: map[string]*sync.Mutex{}}
}

func (m *draftMemOriginFS) Lstat(name string) (fs.FileInfo, error)     { return m.fs.Lstat(name) }
func (m *draftMemOriginFS) ReadFile(name string) ([]byte, error)       { return m.fs.ReadFile(name) }
func (m *draftMemOriginFS) ReadDir(name string) ([]fs.DirEntry, error) { return m.fs.ReadDir(name) }
func (m *draftMemOriginFS) Remove(name string) error                   { return m.fs.Remove(name) }
func (m *draftMemOriginFS) Rename(oldpath, newpath string) error {
	return m.fs.Rename(oldpath, newpath)
}
func (m *draftMemOriginFS) Mkdir(name string, perm fs.FileMode) error { return m.fs.Mkdir(name, perm) }
func (m *draftMemOriginFS) OpenFile(name string, flag int, perm fs.FileMode) (origins.File, error) {
	f, err := m.fs.OpenFile(name, flag, perm)
	if err != nil {
		return nil, err
	}
	return f, nil
}
func (m *draftMemOriginFS) SyncDir(dir string) error {
	f, err := m.fs.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func (m *draftMemOriginFS) Lock(file origins.File) (func(), error) {
	named, ok := file.(interface{ Name() string })
	if !ok {
		return nil, &origins.Error{Reason: origins.ReasonPrivatePath}
	}
	key := named.Name()
	m.mu.Lock()
	l, ok := m.locks[key]
	if !ok {
		l = &sync.Mutex{}
		m.locks[key] = l
	}
	m.mu.Unlock()
	l.Lock()
	return l.Unlock, nil
}

func pureGenerationJob(f *pureImportFixture, intent string, doc, base *string) domain.GenerationIntent {
	t := GinkgoT()
	request := sha256.Sum256([]byte("independent requested explanation " + key(t)))
	g := domain.GenerationIntent{
		JobID: key(t), ProjectID: f.project, AllocatedDocumentID: key(t), VersionID: key(t), DraftID: key(t),
		Intent: intent, RequestHash: hex.EncodeToString(request[:]), Title: "complete generated explanation",
		CreatedAt: "2026-10-30T12:00:00Z", DocumentID: doc, BaseVersionID: base,
	}
	actor, e := f.auth.Authenticate(ctx, f.token)
	Expect(e).NotTo(HaveOccurred())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		p, e := tx.Scope(f.project)
		if e != nil {
			return e
		}
		if doc != nil {
			d, e := tx.Document(*doc)
			if e != nil {
				return e
			}
			g.AllocatedDocumentID = d.ID
			g.DocumentRevision = d.Revision
		}
		target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": doc})
		scope, _ := json.Marshal(domain.ProviderScope{PrincipalID: actor.PrincipalID, AuthEpoch: actor.AuthEpoch, CredentialScope: actor.Scope, Target: target, RequestSHA: g.RequestHash})
		if e = tx.CreateJob(domain.Job{ID: g.JobID, Kind: "generation", Scope: scope, ConfigRevision: cfg.Revision, Permissions: map[string]int64{f.project: p.Project.PermissionsRevision}}); e != nil {
			return e
		}
		if e = tx.CreateDraft(domain.Draft{ID: g.DraftID, ProjectID: g.ProjectID, DocumentID: doc, BaseVersionID: base, AllocatedDocumentID: g.AllocatedDocumentID, ProposedVersionID: g.VersionID, JobID: g.JobID, State: "preparing", Intent: intent, CreatedAt: g.CreatedAt}); e != nil {
			return e
		}
		return tx.CreateGenerationIntent(g)
	})).To(Succeed())
	return g
}

func pureReadyGeneration(f *pureImportFixture, doc, base *string) (domain.GenerationIntent, *generationDriver) {
	g := pureGenerationJob(f, "draft", doc, base)
	driver := &generationDriver{data: generationArchive()}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(p.Process(ctx, g.JobID)).To(Succeed())
	return g, driver
}

func pureDraftUpload(f *pureImportFixture, draft string, doc *string, text string) string {
	target := encodedTest(map[string]any{"project_id": f.project, "document_id": doc, "draft_id": draft})
	r, e := f.core.Create(ctx, f.token, key(GinkgoT()), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: target})
	Expect(e).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	data := []byte(text)
	size := int64(len(data))
	ack, e := f.core.Put(ctx, f.token, created.ID, importer.Chunk{Path: "new/only.html", Kind: "file", Hash: sha256HexUnit(text), Length: &size, Final: true}, bytes.NewReader(data))
	Expect(e).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, e = f.core.Complete(ctx, f.token, created.ID, key(GinkgoT()), cp)
	Expect(e).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(GinkgoT(), r)["job_id"])).To(Succeed())
	return created.ID
}

func pureDraftMetadata(f *pureImportFixture, draft, operation, raw string) *importer.ObjectRef {
	r, e := f.core.Create(ctx, f.token, key(GinkgoT()), importer.CreateRequest{Purpose: "metadata", InputMode: "object", Target: encodedTest(map[string]any{"action": "draft_replace", "operation_id": operation, "draft_id": draft})})
	Expect(e).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	b := []byte(raw)
	h := sha256HexUnit(raw)
	size := int64(len(b))
	ack, e := f.core.Put(ctx, f.token, created.ID, importer.Chunk{Path: "_input", Kind: "file", Hash: h, Length: &size, Final: true}, bytes.NewReader(b))
	Expect(e).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, e = f.core.Complete(ctx, f.token, created.ID, key(GinkgoT()), cp)
	Expect(e).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(GinkgoT(), r)["job_id"])).To(Succeed())
	return &importer.ObjectRef{ID: created.ID, Hash: h, Size: strconv.FormatInt(size, 10), MediaType: "application/json"}
}

var _ = Describe("draft persistence and continuation unit semantics", Label("unit"), func() {
	It("GDF07 draft publication commit failure rolls back candidate state and version together and exact retry does not Execute", func() {
		f := newPureImportFixture(GinkgoT())
		g, driver := pureReadyGeneration(f, nil, nil)
		before, e := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(e).NotTo(HaveOccurred())
		fault := errors.New("controlled draft publication commit")
		faultStore := &writeFaultStore{MemoryStore: f.store, onCommit: func() error { return fault }}
		faultAuth := auth.New(faultStore)
		faultCore := importer.New(faultStore, faultAuth, f.store, staging.New())
		k := key(GinkgoT())
		_, e = faultCore.PublishDraft(ctx, f.token, k, g.DraftID, before.ETag)
		Expect(errors.Is(e, fault)).To(BeTrue())
		after, e := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(e).NotTo(HaveOccurred())
		Expect(after).To(Equal(before))
		_, e = f.store.Version(ctx, g.VersionID)
		Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
		_, e = f.core.PublishDraft(ctx, f.token, k, g.DraftID, before.ETag)
		Expect(e).NotTo(HaveOccurred())
		Expect(driver.calls.Load()).To(Equal(int32(1)))
	})

	It("GDF08 exact draft_replace metadata remains optional, validates consuming operation and survives store reopen with indexed publication", func() {
		f := newPureImportFixture(GinkgoT())
		g, driver := pureReadyGeneration(f, nil, nil)
		other, _ := pureReadyGeneration(f, nil, nil)
		before, e := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(e).NotTo(HaveOccurred())
		upload := pureDraftUpload(f, g.DraftID, nil, "new whole tree")
		raw := `{"schema_version":"1.0","document":{"title":"Replacement 日本語"},"content":{"default_page":"new/only.html"},"pages":[{"page_path":"new/only.html","label":"Replacement page"}]}`
		operation := key(GinkgoT())
		ref := pureDraftMetadata(f, g.DraftID, operation, raw)
		_, e = f.core.ReplaceDraft(ctx, f.token, key(GinkgoT()), g.DraftID, before.ETag, upload, ref)
		Expect(errors.Is(e, sec.ErrInvalid)).To(BeTrue())
		wrong := pureDraftMetadata(f, other.DraftID, operation, raw)
		_, e = f.core.ReplaceDraft(ctx, f.token, operation, g.DraftID, before.ETag, upload, wrong)
		Expect(errors.Is(e, sec.ErrInvalid)).To(BeTrue())
		mismatch := *ref
		mismatch.Size = "1"
		_, e = f.core.ReplaceDraft(ctx, f.token, operation, g.DraftID, before.ETag, upload, &mismatch)
		Expect(errors.Is(e, sec.ErrInvalid)).To(BeTrue())
		response, e := f.core.ReplaceDraft(ctx, f.token, operation, g.DraftID, before.ETag, upload, ref)
		Expect(e).NotTo(HaveOccurred())
		after, e := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(e).NotTo(HaveOccurred())
		Expect(after.MetadataSHA).To(Equal(&ref.Hash))
		f.store.SimulateRestart()
		current, e := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(e).NotTo(HaveOccurred())
		Expect(current).To(Equal(after))
		replay, e := f.core.ReplaceDraft(ctx, f.token, operation, g.DraftID, before.ETag, upload, ref)
		Expect(e).NotTo(HaveOccurred())
		Expect(replay).To(Equal(response))
		history, e := f.core.DraftHistory(ctx, f.token, g.DraftID, 0)
		Expect(e).NotTo(HaveOccurred())
		Expect(history.Items).To(HaveLen(3))
		Expect(history.Items[1].PayloadSHA).To(Equal(before.PayloadSHA))
		_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), g.DraftID, current.ETag)
		Expect(e).NotTo(HaveOccurred())
		published, e := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(e).NotTo(HaveOccurred())
		v, e := f.store.Version(ctx, *published.PublishedVersionID)
		Expect(e).NotTo(HaveOccurred())
		Expect(v.Title).To(Equal("Replacement 日本語"))
		Expect(v.DefaultPage).To(Equal(strTest("new/only.html")))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			page, e := tx.Page(v.ID, "new/only.html")
			if e != nil {
				return e
			}
			Expect(string(page.Metadata)).To(ContainSubstring("Replacement page"))
			old, e := tx.GenerationIntent(g.JobID)
			if e != nil {
				return e
			}
			entries, e := tx.Entries(old.ContentSetID, "", 64)
			Expect(entries).To(HaveLen(6))
			return e
		})).To(Succeed())
		Expect(driver.calls.Load()).To(Equal(int32(1)))
	})

	It("GGEN21 generated publication and saved continuation retain a UUID whole set through draft history without re-Execute", func() {
		for _, resumed := range []bool{false, true} {
			f := newPureImportFixture(GinkgoT())
			g := pureGenerationJob(f, "publish", nil, nil)
			driver := &generationDriver{data: generationArchive()}
			p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
			if resumed {
				preparation := errors.New("controlled pre-import interruption after complete saved output")
				p.Prepare = func(context.Context, domain.ProviderAttempt) error { return preparation }
				Expect(errors.Is(p.Process(ctx, g.JobID), preparation)).To(BeTrue())
				job, e := f.store.Job(ctx, g.JobID)
				Expect(e).NotTo(HaveOccurred())
				Expect(job.State).To(Equal("paused"))
				f.store.SimulateRestart()
				Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
					_, e := tx.ResumeProviderJob(g.JobID, job.AttemptGeneration, "continue")
					return e
				})).To(Succeed())
				p.Driver = nil
				p.Prepare = f.core.PrepareGeneration
			}
			Expect(p.Process(ctx, g.JobID)).To(Succeed())
			Expect(driver.calls.Load()).To(Equal(int32(1)))
			version, e := f.store.Version(ctx, g.VersionID)
			Expect(e).NotTo(HaveOccurred())
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				attempts, e := tx.ProviderAttempts(g.JobID)
				if e != nil {
					return e
				}
				Expect(attempts).To(HaveLen(1))
				Expect(attempts[0].State).To(Equal("result_saved"))
				intent, e := tx.GenerationIntent(g.JobID)
				if e != nil {
					return e
				}
				Expect(intent.ContentSetID).To(Equal(version.ContentSetID))
				draft, e := tx.Draft(g.DraftID)
				if e != nil {
					return e
				}
				Expect(draft.ContentSetID).To(Equal(version.ContentSetID))
				history, e := tx.DraftHistory(g.DraftID, 0, 64)
				if e != nil {
					return e
				}
				Expect(history).To(HaveLen(3))
				Expect(history[0].ContentSetID).To(BeEmpty())
				Expect(history[1].ContentSetID).To(Equal(version.ContentSetID))
				Expect(history[2].ContentSetID).To(Equal(version.ContentSetID))
				Expect(errors.Is(tx.DiscardContentSet(version.ContentSetID), domain.ErrPinned)).To(BeTrue())
				entries, e := tx.Entries(version.ContentSetID, "", 64)
				Expect(entries).To(HaveLen(6))
				return e
			})).To(Succeed())

			// Prove origins/ledger.Reserve accepts the generated ContentSetID as a valid UUID whole-set identity.
			health, e := f.store.Health(ctx)
			Expect(e).NotTo(HaveOccurred())
			originFS := newDraftMemOriginFS()
			Expect(originFS.fs.MkdirAll("/mem/app", 0o700)).To(Succeed())
			ledger := origins.NewManagerWithFS("/mem/app", origins.Faults{}, originFS)
			rec, e := ledger.Reserve(origins.Reservation{
				LibraryID:     health.Library.ID,
				VersionID:     version.ID,
				ContentSetID:  version.ContentSetID,
				PayloadSHA256: version.PayloadSHA,
			}, origins.Pool{BasePort: 9281, Count: 8}, nil)
			Expect(e).NotTo(HaveOccurred())
			Expect(rec.ContentSetID).To(Equal(version.ContentSetID))
		}
	})
})
