package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/sqlite"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type authoringBytes struct {
	importer.Bytes
	once   sync.Once
	change func()
}

func (b *authoringBytes) Put(ctx context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	b.once.Do(b.change)
	return b.Bytes.Put(ctx, r, commit)
}

type authoringStoreFault struct {
	app.Store
	work     string
	revision int64
	failure  error
}

func (s *authoringStoreFault) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error {
		if e := fn(tx); e != nil {
			return e
		}
		w, e := tx.AuthoringWork(s.work)
		if e != nil {
			return e
		}
		if w.Revision > s.revision {
			return s.failure
		}
		return nil
	})
}

var _ = Describe("Task01102 authoring faults", Label("persistence"), func() {
	It("AW06 opening receipt has no absolute path and exact unknown acknowledgement cannot allocate another binding", func() {
		f := newFixture(GinkgoT())
		a := &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(GinkgoT())}
		checkout := GinkgoT().TempDir()
		operation := key(GinkgoT())
		input := importer.AuthoringRequest{Action: "open", ProjectID: f.project}
		first, e := a.Request(ctx, f.token, operation, checkout, input)
		Expect(e).To(Succeed())
		second, e := a.Request(ctx, f.token, operation, checkout, input)
		Expect(e).To(Succeed())
		Expect(second.Body).To(Equal(first.Body))
		receipt, e := f.auth.Operation(ctx, f.token, operation)
		Expect(e).To(Succeed())
		var v importer.AuthoringView
		Expect(json.Unmarshal(first.Body, &v)).To(Succeed())
		Expect(string(receipt.Response.Body)).NotTo(ContainSubstring(v.AbsolutePath))
		Expect(string(receipt.Response.Body)).NotTo(ContainSubstring("absolute_path"))
		input.Title = "different"
		_, e = a.Request(ctx, f.token, operation, checkout, input)
		Expect(e).To(MatchError(domain.ErrConflict))
	})
	It("AW07 actual edits during capture preserve the tree and reject the exact submitted snapshot", func() {
		f := newAuthoringFixture()
		f.write("overview.html", "before")
		f.write("nested/z.txt", "retained")
		before, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
		Expect(e).To(Succeed())
		f.core.Bytes = &authoringBytes{Bytes: f.store, change: func() { f.write("overview.html", "concurrent out-of-band edit") }}
		_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "submit", Precondition: &f.view.Precondition, SubmittedDigest: before})
		Expect(e).To(MatchError(domain.ErrPrecondition))
		bytes, e := os.ReadFile(filepath.Join(f.view.AbsolutePath, "overview.html"))
		Expect(e).To(Succeed())
		Expect(string(bytes)).To(Equal("concurrent out-of-band edit"))
		f.core.Bytes = f.store
		r, e := f.submit(key(GinkgoT()))
		Expect(e).To(Succeed())
		Expect(f.saved(r).State).To(Equal("ready"))
	})
	It("AW08 simultaneous saves and cancelled capture cannot publish partial state or allocate duplicate candidates", func() {
		f := newAuthoringFixture()
		f.write("overview.html", "complete")
		digest, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
		Expect(e).To(Succeed())
		input := importer.AuthoringRequest{Action: "submit", Precondition: &f.view.Precondition, SubmittedDigest: digest}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, e = f.a.Request(cancelled, f.token, key(GinkgoT()), f.checkout, input)
		Expect(errors.Is(e, context.Canceled)).To(BeTrue())
		type result struct {
			r domain.Response
			e error
		}
		results := make(chan result, 2)
		for i := 0; i < 2; i++ {
			operation := key(GinkgoT())
			go func() { r, e := f.a.Request(ctx, f.token, operation, f.checkout, input); results <- result{r, e} }()
		}
		first, second := <-results, <-results
		if first.e != nil {
			first, second = second, first
		}
		Expect(first.e).To(Succeed())
		Expect(second.e).To(MatchError(domain.ErrPrecondition))
		d := f.saved(first.r)
		drafts, e := f.core.Drafts(ctx, f.token, f.project, "")
		Expect(e).To(Succeed())
		Expect(drafts.Items).To(HaveLen(1))
		Expect(drafts.Items[0].ID).To(Equal(d.ID))
	})
	It("AW09 save transaction failure and first Publish failure retain one original pending work and exact ready candidate across retry", func() {
		f := newAuthoringFixture()
		f.write("overview.html", "complete")
		failure := errors.New("controlled save commit rollback")
		original := f.core.Store
		f.core.Store = &authoringStoreFault{Store: original, work: f.view.WorkID, revision: f.view.Precondition.Revision, failure: failure}
		operation := key(GinkgoT())
		_, e := f.submit(operation)
		Expect(e).To(MatchError(failure))
		f.core.Store = original
		r, e := f.submit(operation)
		Expect(e).To(Succeed())
		d := f.saved(r)
		f.dbFault = func(b sqlite.Boundary) error {
			if b == sqlite.BeforePublicationCommit {
				return failure
			}
			return nil
		}
		pub := key(GinkgoT())
		_, e = f.core.PublishDraft(ctx, f.token, pub, d.ID, d.ETag)
		Expect(e).To(MatchError(failure))
		unchanged, e := f.core.Draft(ctx, f.token, d.ID)
		Expect(e).To(Succeed())
		Expect(unchanged).To(Equal(d))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			w, e := tx.AuthoringWork(f.view.WorkID)
			Expect(w.DocumentID).To(BeNil())
			return e
		})).To(Succeed())
		f.dbFault = nil
		_, e = f.core.PublishDraft(ctx, f.token, pub, d.ID, d.ETag)
		Expect(e).To(Succeed())
	})
})
