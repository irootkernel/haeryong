package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"path"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type unitAuthoringStoreFault struct {
	app.Store
	work     string
	revision int64
	failure  error
}

func (s *unitAuthoringStoreFault) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error {
		if err := fn(tx); err != nil {
			return err
		}
		w, err := tx.AuthoringWork(s.work)
		if err != nil {
			return err
		}
		if w.Revision > s.revision {
			return s.failure
		}
		return nil
	})
}

var _ = Describe("Task01102 authoring faults", Label("unit"), func() {
	It("AW06 opening receipt has no absolute path and exact unknown acknowledgement cannot allocate another binding", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		operation := key(t)
		input := importer.AuthoringRequest{Action: "open", ProjectID: f.project}
		first, err := f.a.Request(ctx, f.token, operation, f.checkout, input)
		Expect(err).To(Succeed())
		second, err := f.a.Request(ctx, f.token, operation, f.checkout, input)
		Expect(err).To(Succeed())
		Expect(second.Body).To(Equal(first.Body))
		receipt, err := f.auth.Operation(ctx, f.token, operation)
		Expect(err).To(Succeed())
		var v importer.AuthoringView
		Expect(json.Unmarshal(first.Body, &v)).To(Succeed())
		Expect(string(receipt.Response.Body)).NotTo(ContainSubstring(v.AbsolutePath))
		Expect(string(receipt.Response.Body)).NotTo(ContainSubstring("absolute_path"))
		input.Title = "different"
		_, err = f.a.Request(ctx, f.token, operation, f.checkout, input)
		Expect(err).To(MatchError(domain.ErrConflict))
	})

	It("AW07 actual edits during capture preserve the tree and reject the exact submitted snapshot", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		f.write("overview.html", "before")
		f.write("nested/z.txt", "retained")
		before := f.digest(f.view.AbsolutePath)
		f.core.Bytes = &unitAuthoringPutHook{Bytes: f.store, change: func() { f.write("overview.html", "concurrent out-of-band edit") }}
		_, err := f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
			Action: "submit", Precondition: &f.view.Precondition, SubmittedDigest: before,
		})
		Expect(err).To(MatchError(domain.ErrPrecondition))
		data, err := f.fsys.ReadFile(path.Join(f.view.AbsolutePath, "overview.html"))
		Expect(err).To(Succeed())
		Expect(string(data)).To(Equal("concurrent out-of-band edit"))
		f.core.Bytes = f.store
		r, err := f.submit(key(t))
		Expect(err).To(Succeed())
		Expect(f.saved(r).State).To(Equal("ready"))
	})

	It("AW08 simultaneous saves and cancelled capture cannot publish partial state or allocate duplicate candidates", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		f.write("overview.html", "complete")
		digest := f.digest(f.view.AbsolutePath)
		input := importer.AuthoringRequest{Action: "submit", Precondition: &f.view.Precondition, SubmittedDigest: digest}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		_, err := f.a.Request(cancelled, f.token, key(t), f.checkout, input)
		Expect(errors.Is(err, context.Canceled)).To(BeTrue())
		type result struct {
			r domain.Response
			e error
		}
		results := make(chan result, 2)
		for i := 0; i < 2; i++ {
			op := key(t)
			go func() {
				defer GinkgoRecover()
				r, err := f.a.Request(ctx, f.token, op, f.checkout, input)
				results <- result{r, err}
			}()
		}
		first, second := <-results, <-results
		if first.e != nil {
			first, second = second, first
		}
		Expect(first.e).To(Succeed())
		Expect(second.e).To(MatchError(domain.ErrPrecondition))
		d := f.saved(first.r)
		drafts, err := f.core.Drafts(ctx, f.token, f.project, "")
		Expect(err).To(Succeed())
		Expect(drafts.Items).To(HaveLen(1))
		Expect(drafts.Items[0].ID).To(Equal(d.ID))
	})

	It("AW09 save transaction failure and first Publish failure retain one original pending work and exact ready candidate across retry", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		f.write("overview.html", "complete")
		failure := errors.New("controlled save commit rollback")
		original := f.core.Store
		f.core.Store = &unitAuthoringStoreFault{Store: original, work: f.view.WorkID, revision: f.view.Precondition.Revision, failure: failure}
		operation := key(t)
		_, err := f.submit(operation)
		Expect(err).To(MatchError(failure))
		f.core.Store = original
		r, err := f.submit(operation)
		Expect(err).To(Succeed())
		d := f.saved(r)

		var fired atomic.Bool
		wf := &writeFaultStore{MemoryStore: f.store}
		pf := &publishFaultStore{writeFaultStore: wf}
		wf.onCommit = func() error {
			if pf.armPublish.Load() && fired.CompareAndSwap(false, true) {
				return failure
			}
			return nil
		}
		f.core.Store = pf
		pub := key(t)
		_, err = f.core.PublishDraft(ctx, f.token, pub, d.ID, d.ETag)
		Expect(err).To(MatchError(failure))
		Expect(fired.Load()).To(BeTrue())
		f.core.Store = original

		unchanged, err := f.core.Draft(ctx, f.token, d.ID)
		Expect(err).To(Succeed())
		Expect(unchanged).To(Equal(d))
		Expect(f.binding(f.view.WorkID).DocumentID).To(BeNil())
		_, err = f.core.PublishDraft(ctx, f.token, pub, d.ID, d.ETag)
		Expect(err).To(Succeed())
	})
})
