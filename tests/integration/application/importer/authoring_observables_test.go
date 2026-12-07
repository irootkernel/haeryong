package importer_test

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type authoringCancelBytes struct {
	importer.Bytes
	calls    int
	cancel   func()
	observed func()
}

func (b *authoringCancelBytes) Put(c context.Context, r io.Reader, fn func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	b.calls++
	if b.calls == 2 {
		b.observed()
		b.cancel()
	}
	return b.Bytes.Put(c, r, fn)
}

type authoringLeaseBoundaryStore struct {
	app.Store
	work    string
	change  func()
	fired   bool
	journal bool
}

func (s *authoringLeaseBoundaryStore) Write(c context.Context, fn func(app.WriteTx) error) error {
	installed := false
	e := s.Store.Write(c, func(tx app.WriteTx) error {
		if e := fn(tx); e != nil {
			return e
		}
		w, e := tx.AuthoringWork(s.work)
		if e != nil {
			return e
		}
		if w.Installing != "" {
			s.journal = true
		}
		installed = s.journal && w.Installing == "" && w.Displaced != "" && w.Released
		return nil
	})
	if e == nil && installed && !s.fired {
		s.fired = true
		s.change()
	}
	return e
}

var _ = Describe("Task01102 required observable boundaries", Label("persistence"), func() {
	for _, change := range []string{"base", "permissions", "runtime"} {
		It("AW45 "+change+" advances after complete install but before final lease commit and cannot issue stale authority", func() {
			f := newAuthoringFixture()
			document, version := initialAuthoringPrior(f.fixture)
			r, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "open", ProjectID: f.project, DocumentID: &document})
			Expect(e).To(Succeed())
			Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
			f.view = releaseAuthoring(f, f.view)
			before := authoringBinding(f, f.view.WorkID)
			// Initial lazy restore already has a retained sibling; arm only after the
			// next journal is visible so the fault lies after its install transaction.
			boundary := &authoringLeaseBoundaryStore{Store: f.store, work: f.view.WorkID, change: func() {
				f.core.Store = f.store
				if change == "base" {
					externalAuthoringVersion(f, document, version, "published during lease commit")
				} else if change == "runtime" {
					f.execSQL("UPDATE libraries SET runtime_generation='" + key(GinkgoT()) + "'")
				} else {
					Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
						scope, e := tx.Scope(f.project)
						if e != nil {
							return e
						}
						return tx.ApplyProjectConfiguration(f.project, "", "", true, scope.Project.PermissionsRevision)
					})).To(Succeed())
				}
			}}
			// The wrapper starts seeing a fresh journal at the third control writer.
			f.core.Bytes = &authoringReadBytes{Bytes: f.store, change: func() { f.core.Store = boundary }}
			_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: f.view.WorkID, Precondition: &f.view.Precondition})
			Expect(boundary.fired).To(BeTrue())
			if change == "base" {
				Expect(e).To(MatchError(importer.ErrVersionConflict))
			} else {
				Expect(e).To(MatchError(domain.ErrPrecondition))
			}
			after := authoringBinding(f, f.view.WorkID)
			Expect(after.Lease).To(Equal(before.Lease))
			Expect(after.Released).To(BeTrue())
			Expect(after.OperationID).To(Equal(before.OperationID))
		})
	}

	It("AW43 takeover records supersession and rejects every old writer action without changing the exact saved candidate", func() {
		f := newAuthoringFixture()
		candidate := readyAuthoringManaged(f)
		old := f.view
		before := authoringBinding(f, old.WorkID)
		r, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: old.WorkID})
		Expect(e).To(Succeed())
		Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
		current := authoringBinding(f, old.WorkID)
		Expect(current.Revision).To(Equal(before.Revision + 1))
		Expect(current.Superseded).To(ContainElement(old.Precondition.Lease))
		for _, action := range []string{"release", "submit", "materialize"} {
			_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: action, WorkID: old.WorkID, Precondition: &old.Precondition, SubmittedDigest: old.Precondition.Digest, CandidateID: candidate.ID, CandidateRevision: candidate.Revision})
			Expect(e).To(MatchError(domain.ErrPrecondition))
			Expect(authoringBinding(f, old.WorkID)).To(Equal(current))
		}
		_, e = f.a.WorkspaceAdmission(ctx, f.token, f.checkout, &old.Precondition)
		Expect(e).To(MatchError(domain.ErrPrecondition))
		saved, e := f.core.Draft(ctx, f.token, candidate.ID)
		Expect(e).To(Succeed())
		Expect(saved).To(Equal(candidate))
	})
	It("AW44 pending saved work is absent from Library Trash and canonical document/version/reference targets", func() {
		f := newAuthoringFixture()
		f.write("pending.html", "not yet a document")
		r, e := f.submit(key(GinkgoT()))
		Expect(e).To(Succeed())
		candidate := f.saved(r)
		Expect(candidate.DocumentID).To(BeNil())
		Expect(f.view.DocumentID).To(BeNil())
		q := query.New(f.store, f.auth, f.store)
		documents, e := q.Documents(ctx, f.token, query.Options{})
		Expect(e).To(Succeed())
		Expect(documents.Items).To(BeEmpty())
		trash, e := q.Trash(ctx, f.token, query.Options{})
		Expect(e).To(Succeed())
		Expect(trash.Items).To(BeEmpty())
		_, e = q.Document(ctx, f.token, f.view.WorkID)
		Expect(e).To(MatchError(domain.ErrNotFound))
		_, e = q.Version(ctx, f.token, f.view.WorkID)
		Expect(e).To(MatchError(domain.ErrNotFound))
		_, e = q.ResolveReference(ctx, f.token, f.view.WorkID, "pending", query.ReferenceOptions{})
		Expect(e).To(MatchError(domain.ErrNotFound))
	})
	It("AW40 legacy document-ID discovery rejects replaces and publishes complete edited bytes without changing prior material", func() {
		f := newAuthoringFixture()
		document, version := initialAuthoringPrior(f.fixture)
		original, e := f.store.Version(ctx, version)
		Expect(e).To(Succeed())
		prior := authoringFileBytes(f.fixture, original.ContentSetID)
		r, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "open", ProjectID: f.project, DocumentID: &document})
		Expect(e).To(Succeed())
		Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
		show, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "show", DocumentID: &document})
		Expect(e).To(Succeed())
		Expect(show.Body).To(MatchJSON(r.Body))
		f.write("prior.html", "first legacy revision")
		r, e = f.submit(key(GinkgoT()))
		Expect(e).To(Succeed())
		first := f.saved(r)
		_, e = f.core.RejectDraft(ctx, f.token, key(GinkgoT()), first.ID, first.ETag)
		Expect(e).To(Succeed())
		r, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "takeover", DocumentID: &document})
		Expect(e).To(Succeed())
		Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
		r, e = f.submit(key(GinkgoT()))
		Expect(e).To(Succeed())
		second := f.saved(r)
		Expect(second.ID).NotTo(Equal(first.ID))
		f.write("prior.html", "replacement legacy revision")
		r, e = f.submit(key(GinkgoT()))
		Expect(e).To(Succeed())
		replacement := f.saved(r)
		Expect(replacement.ID).To(Equal(second.ID))
		Expect(replacement.Revision).To(Equal(second.Revision + 1))
		_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), replacement.ID, replacement.ETag)
		Expect(e).To(Succeed())
		current, e := f.store.Document(ctx, document)
		Expect(e).To(Succeed())
		Expect(current.LatestVersionID).NotTo(Equal(version))
		published, e := f.store.Version(ctx, current.LatestVersionID)
		Expect(e).To(Succeed())
		Expect(published.DocumentID).To(Equal(document))
		expected := map[string]string{}
		for path, bytes := range prior {
			expected[path] = bytes
		}
		expected["prior.html"] = "replacement legacy revision"
		Expect(authoringFileBytes(f.fixture, published.ContentSetID)).To(Equal(expected))
		Expect(authoringFileBytes(f.fixture, original.ContentSetID)).To(Equal(prior))
	})
	It("AW41 cancellation after first durable capture pin reclaims staging and retains the exact original work and edited tree", func() {
		f := newAuthoringFixture()
		f.write("a.html", "first durable bytes")
		f.write("z.html", "cancel second")
		before := authoringBinding(f, f.view.WorkID)
		digest, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
		Expect(e).To(Succeed())
		c, cancel := context.WithCancel(ctx)
		defer cancel()
		observed := false
		f.core.Bytes = &authoringCancelBytes{Bytes: f.store, cancel: cancel, observed: func() {
			Expect(f.pinCount("SELECT count(*) FROM object_pins WHERE owner_kind='authoring_capture'")).To(Equal(1))
			Expect(f.pinCount("SELECT count(*) FROM authoring_staging")).To(Equal(1))
			observed = true
		}}
		_, e = f.a.Request(c, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "submit", WorkID: f.view.WorkID, Precondition: &f.view.Precondition, SubmittedDigest: digest})
		Expect(e).To(MatchError(context.Canceled))
		Expect(observed).To(BeTrue())
		authoringCaptureCount(f.fixture)
		Expect(authoringBinding(f, f.view.WorkID)).To(Equal(before))
		after, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
		Expect(e).To(Succeed())
		Expect(after).To(Equal(digest))
		Expect(f.pinCount("SELECT count(*) FROM drafts")).To(BeZero())
		Expect(f.pinCount("SELECT count(*) FROM provider_attempts")).To(BeZero())
	})
	for _, change := range []string{"base", "permissions"} {
		It("AW42 "+change+" changes during saved preparation refuse before install or lease commit", func() {
			f := newAuthoringFixture()
			document, version := initialAuthoringPrior(f.fixture)
			r, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "open", ProjectID: f.project, DocumentID: &document})
			Expect(e).To(Succeed())
			Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
			f.view = releaseAuthoring(f, f.view)
			before := authoringBinding(f, f.view.WorkID)
			tree, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
			Expect(e).To(Succeed())
			f.core.Bytes = &authoringReadBytes{Bytes: f.store, change: func() {
				f.core.Bytes = f.store
				if change == "base" {
					externalAuthoringVersion(f, document, version, "new independent bytes")
				} else {
					Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
						scope, e := tx.Scope(f.project)
						if e != nil {
							return e
						}
						return tx.ApplyProjectConfiguration(f.project, "", "", true, scope.Project.PermissionsRevision)
					})).To(Succeed())
				}
			}}
			_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: f.view.WorkID, Precondition: &f.view.Precondition})
			Expect(e).To(MatchError(domain.ErrPrecondition))
			Expect(authoringBinding(f, f.view.WorkID)).To(Equal(before))
			digest, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
			Expect(e).To(Succeed())
			Expect(digest).To(Equal(tree))
			bytes, e := os.ReadFile(filepath.Join(f.view.AbsolutePath, "assets", "app.js"))
			Expect(e).To(Succeed())
			Expect(string(bytes)).To(Equal("globalThis.prior=true"))
		})
	}
})
