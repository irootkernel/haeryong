package importer_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("Task01102 reopen guards", Label("persistence"), func() {
	It("AW13 legacy exact material is lazily bound and Trash during reopen preparation preserves all original edits", func() {
		f := newFixture(GinkgoT())
		document, version := f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "exact legacy bytes"), key(GinkgoT()))
		a := &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(GinkgoT())}
		checkout := GinkgoT().TempDir()
		r, e := a.Request(ctx, f.token, key(GinkgoT()), checkout, importer.AuthoringRequest{Action: "open", ProjectID: f.project, DocumentID: &document})
		Expect(e).To(Succeed())
		var v importer.AuthoringView
		Expect(json.Unmarshal(r.Body, &v)).To(Succeed())
		Expect(*v.BaseVersionID).To(Equal(version))
		prior, e := os.ReadFile(filepath.Join(v.AbsolutePath, "hello.html"))
		Expect(e).To(Succeed())
		Expect(string(prior)).To(Equal("exact legacy bytes"))
		release, e := a.Request(ctx, f.token, key(GinkgoT()), checkout, importer.AuthoringRequest{Action: "release", WorkID: v.WorkID, Precondition: &v.Precondition})
		Expect(e).To(Succeed())
		Expect(json.Unmarshal(release.Body, &v)).To(Succeed())
		originalRoot := filepath.Join(f.profile.DataDir, "storage", "provider-spool", f.project, v.WorkID)
		f.core.Bytes = &authoringReadBytes{Bytes: f.store, change: func() {
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { return tx.TestTrashDocument(document) })).To(Succeed())
		}}
		_, e = a.Request(ctx, f.token, key(GinkgoT()), checkout, importer.AuthoringRequest{Action: "reopen", WorkID: v.WorkID, Precondition: &v.Precondition})
		Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
		retained, e := os.ReadFile(filepath.Join(originalRoot, "hello.html"))
		Expect(e).To(Succeed())
		Expect(string(retained)).To(Equal("exact legacy bytes"))
	})
	It("AW14 configured source-root physical aliases refuse issuance before any source write", func() {
		f := newFixture(GinkgoT())
		a := &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(GinkgoT())}
		ancestor := filepath.Dir(f.profile.DataDir)
		alias := filepath.Join(GinkgoT().TempDir(), "source-alias")
		Expect(os.Symlink(ancestor, alias)).To(Succeed())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			cfg, e := tx.Configuration()
			if e != nil {
				return e
			}
			var value map[string]any
			Expect(json.Unmarshal(cfg.Value, &value)).To(Succeed())
			projects := value["projects"].(map[string]any)
			projects[f.project] = map[string]any{"sources": []domain.ManagedSourceMapping{{SourceID: "alias", Kind: "files", RootPath: alias, RetentionMode: "reference_only", ProviderIDs: []string{}}}}
			cfg.Value, _ = json.Marshal(value)
			previous := cfg.Revision
			cfg.Revision++
			cfg.Actor = "controlled authoring locality"
			return tx.SetConfiguration(cfg, previous)
		})).To(Succeed())
		_, e := a.Request(ctx, f.token, key(GinkgoT()), GinkgoT().TempDir(), importer.AuthoringRequest{Action: "open", ProjectID: f.project})
		Expect(e).To(MatchError(domain.ErrDenied))
		_, e = os.Stat(filepath.Join(f.profile.DataDir, "storage", "provider-spool"))
		Expect(os.IsNotExist(e)).To(BeTrue())
		bytes, e := os.ReadFile(filepath.Join(f.profile.DataDir, "profile.json"))
		Expect(e).To(Succeed())
		Expect(string(bytes)).NotTo(ContainSubstring("source-alias"))
	})
	for _, mode := range []string{"commit", "missing-prepared"} {
		mode := mode
		It("AW15 released reopen recovers "+mode+" journal with retained exact prior material", func() {
			f := newAuthoringFixture()
			f.write("overview.html", "saved")
			r, e := f.submit(key(GinkgoT()))
			Expect(e).To(Succeed())
			draft := f.saved(r)
			released, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "release", WorkID: f.view.WorkID, Precondition: &f.view.Precondition})
			Expect(e).To(Succeed())
			root := f.view.AbsolutePath
			Expect(json.Unmarshal(released.Body, &f.view)).To(Succeed())
			f.view.AbsolutePath = root
			fault := &authoringInstallStore{Store: f.store, work: f.view.WorkID, mode: mode, failure: errors.New("controlled reopen rename rollback")}
			f.core.Store = fault
			_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: f.view.WorkID, Precondition: &f.view.Precondition})
			Expect(e).To(HaveOccurred())
			f.core.Store = f.store
			var pending domain.AuthoringWork
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; pending, e = tx.AuthoringWork(f.view.WorkID); return e })).To(Succeed())
			Expect(pending.Installing).NotTo(BeEmpty())
			Expect(pending.Displaced).To(BeADirectory())
			r, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: f.view.WorkID})
			Expect(e).To(Succeed())
			Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
			bytes, e := os.ReadFile(filepath.Join(root, "overview.html"))
			Expect(e).To(Succeed())
			Expect(strings.TrimSpace(string(bytes))).To(Equal("saved"))
			candidate, e := f.core.Draft(ctx, f.token, draft.ID)
			Expect(e).To(Succeed())
			Expect(candidate).To(Equal(draft))
		})
	}
})

type initialAuthoringReadFailure struct {
	importer.Bytes
	fail func() error
}

func (b *initialAuthoringReadFailure) Read(context.Context, domain.Object, domain.Pin, func(io.ReadSeeker) error) error {
	return b.fail()
}

func initialAuthoringPrior(f *fixture) (string, string) {
	target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": nil})
	r, e := f.core.Create(ctx, f.token, key(GinkgoT()), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: target})
	Expect(e).To(Succeed())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	upload := created.ID
	var cp domain.Checkpoint
	for _, entry := range []struct{ path, body string }{
		{"prior.html", "<html>complete original</html>"}, {"assets", ""},
		{"assets/app.js", "globalThis.prior=true"}, {"assets/style.css", "body{color:blue}"},
	} {
		chunk := importer.Chunk{Path: entry.path, Kind: "directory", Final: true}
		if entry.body != "" {
			hash := sha256.Sum256([]byte(entry.body))
			size := int64(len(entry.body))
			chunk.Kind, chunk.Hash, chunk.Length = "file", hex.EncodeToString(hash[:]), &size
		}
		ack, e := f.core.Put(ctx, f.token, upload, chunk, strings.NewReader(entry.body))
		Expect(e).To(Succeed())
		cp = ack.Checkpoint
	}
	cp.Generation++
	cp.Complete = true
	r, e = f.core.Complete(ctx, f.token, upload, key(GinkgoT()), cp)
	Expect(e).To(Succeed())
	Expect(f.core.Process(ctx, decoded(GinkgoT(), r)["job_id"])).To(Succeed())
	return f.imported(GinkgoT(), upload, key(GinkgoT()))
}

var _ = Describe("Task01102 initial prior recovery", Label("persistence"), func() {
	for _, mode := range []string{"retry", "restart", "cancel", "edited"} {
		It("AW26 "+mode+" after initial prior read failure never issues an empty legacy workspace", func() {
			f := newFixture(GinkgoT())
			document, version := initialAuthoringPrior(f)
			original, e := f.store.Version(ctx, version)
			Expect(e).To(Succeed())
			a := &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(GinkgoT())}
			checkout, operation := GinkgoT().TempDir(), key(GinkgoT())
			request := importer.AuthoringRequest{Action: "open", ProjectID: f.project, DocumentID: &document}
			requestContext, cancel := context.WithCancel(ctx)
			defer cancel()
			reads := 0
			f.core.Bytes = &initialAuthoringReadFailure{Bytes: f.store, fail: func() error {
				reads++
				if mode == "cancel" {
					cancel()
					return context.Canceled
				}
				return errors.New("controlled transient prior read")
			}}
			_, e = a.Request(requestContext, f.token, operation, checkout, request)
			Expect(e).To(HaveOccurred())
			Expect(reads).To(Equal(1))
			f.core.Bytes = f.store
			var pending domain.AuthoringWork
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; pending, e = tx.AuthoringByDocument(document); return e })).To(Succeed())
			Expect(pending.Revision).To(Equal(int64(1)))
			Expect(pending.Lease).To(BeEmpty())
			Expect(pending.Installing).To(BeEmpty())
			root := filepath.Join(f.profile.DataDir, "storage", "provider-spool", f.project, pending.ID)
			Expect(root).NotTo(BeAnExistingFile())
			if mode == "restart" {
				Expect(f.closeStore()).To(Succeed())
				_, closer, e := f.store.Prepare(ctx, f.profile)
				Expect(e).To(Succeed())
				f.closeStore = closer
				a = &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(GinkgoT())}
			}
			if mode == "edited" {
				Expect(os.MkdirAll(root, 0700)).To(Succeed())
				Expect(os.WriteFile(filepath.Join(root, "owner-edit.txt"), []byte("retain displaced attempt edit"), 0600)).To(Succeed())
			}
			retry, retryError := a.Request(ctx, f.token, operation, checkout, request)
			digest, hashError := importer.AuthoringDigest(ctx, root)
			Expect(hashError).To(Succeed())
			AddReportEntry("initial prior retry observation", map[string]any{"accepted": retryError == nil, "mode": mode, "complete_prior": digest == original.PayloadSHA})
			if mode == "edited" {
				Expect(retryError).To(MatchError(domain.ErrPrecondition))
				body, e := os.ReadFile(filepath.Join(root, "owner-edit.txt"))
				Expect(e).To(Succeed())
				Expect(string(body)).To(Equal("retain displaced attempt edit"))
				Expect(authoringBinding(&authoringFixture{fixture: f}, pending.ID)).To(Equal(pending))
			} else {
				Expect(retryError).To(Succeed())
				Expect(digest).To(Equal(original.PayloadSHA))
				for path, expected := range map[string]string{
					"prior.html": "<html>complete original</html>", "assets/app.js": "globalThis.prior=true", "assets/style.css": "body{color:blue}",
				} {
					body, e := os.ReadFile(filepath.Join(root, path))
					Expect(e).To(Succeed())
					Expect(string(body)).To(Equal(expected))
				}
				replay, e := a.Request(ctx, f.token, operation, checkout, request)
				Expect(e).To(Succeed())
				Expect(replay.Body).To(Equal(retry.Body))
			}
			retained, e := f.store.Version(ctx, version)
			Expect(e).To(Succeed())
			Expect(retained).To(Equal(original))
			Expect(f.pinCount("SELECT count(*) FROM authoring_works")).To(Equal(1))
			Expect(f.pinCount("SELECT count(*) FROM drafts")).To(BeZero())
			Expect(f.pinCount("SELECT count(*) FROM provider_attempts")).To(BeZero())
		})
	}
})

type initialAuthoringLeaseFault struct {
	app.Store
	document string
}

func (s *initialAuthoringLeaseFault) Write(ctx context.Context, apply func(app.WriteTx) error) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error {
		if e := apply(tx); e != nil {
			return e
		}
		w, e := tx.AuthoringByDocument(s.document)
		if e == nil && w.Lease != "" {
			return errors.New("controlled initial lease commit failure")
		}
		if e != nil && !errors.Is(e, domain.ErrNotFound) {
			return e
		}
		return nil
	})
}

var _ = It("AW27 initial lease commit retry reuses exact installed prior while unissued owner edits remain guarded", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	document, version := initialAuthoringPrior(f)
	prior, e := f.store.Version(ctx, version)
	Expect(e).To(Succeed())
	a := &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(GinkgoT())}
	checkout, operation := GinkgoT().TempDir(), key(GinkgoT())
	request := importer.AuthoringRequest{Action: "open", ProjectID: f.project, DocumentID: &document}
	f.core.Store = &initialAuthoringLeaseFault{Store: f.store, document: document}
	_, e = a.Request(ctx, f.token, operation, checkout, request)
	Expect(e).To(MatchError("controlled initial lease commit failure"))
	f.core.Store = f.store
	var w domain.AuthoringWork
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; w, e = tx.AuthoringByDocument(document); return e })).To(Succeed())
	Expect(w.Lease).To(BeEmpty())
	Expect(w.Installing).To(BeEmpty())
	root := filepath.Join(f.profile.DataDir, "storage", "provider-spool", f.project, w.ID)
	digest, e := importer.AuthoringDigest(ctx, root)
	Expect(e).To(Succeed())
	Expect(digest).To(Equal(prior.PayloadSHA))
	retry, e := a.Request(ctx, f.token, operation, checkout, request)
	Expect(e).To(Succeed())
	var opened importer.AuthoringView
	Expect(json.Unmarshal(retry.Body, &opened)).To(Succeed())
	Expect(opened.WorkID).To(Equal(w.ID))
	Expect(opened.Precondition.Lease).NotTo(BeEmpty())
	Expect(opened.Precondition.Digest).To(Equal(prior.PayloadSHA))
	Expect(f.pinCount("SELECT count(*) FROM authoring_works")).To(Equal(1))
	retained, e := f.store.Version(ctx, version)
	Expect(e).To(Succeed())
	Expect(retained).To(Equal(prior))
})
