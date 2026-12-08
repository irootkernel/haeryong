package query_test

import (
	"context"
	"errors"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type queryFaultStore struct {
	app.Store
	failAt string
}

func (s *queryFaultStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error {
		return fn(&queryFaultTx{WriteTx: tx, failAt: s.failAt})
	})
}

type queryFaultTx struct {
	app.WriteTx
	failAt string
}

func (t *queryFaultTx) SaveReview(r domain.Review, e domain.ReviewEvent) error {
	if t.failAt == "save_review" {
		return errors.New("injected review save failure")
	}
	if err := t.WriteTx.SaveReview(r, e); err != nil {
		return err
	}
	if t.failAt == "event:review" {
		return errors.New("injected audit outbox failure")
	}
	return nil
}

func (t *queryFaultTx) AppendEvent(resourceKind, id, kind string, revision int64, body []byte) error {
	if t.failAt == "event:"+resourceKind || t.failAt == "event_kind:"+kind {
		return errors.New("injected audit outbox failure")
	}
	return t.WriteTx.AppendEvent(resourceKind, id, kind, revision, body)
}

func (t *queryFaultTx) CompleteOperation(key domain.OperationKey, response domain.Response) error {
	if t.failAt == "complete_operation" {
		return errors.New("injected receipt completion failure")
	}
	return t.WriteTx.CompleteOperation(key, response)
}

func (t *queryFaultTx) CommitLifecycle(p domain.LifecyclePlan, r domain.LifecycleResult, actor string) error {
	if t.failAt == "commit_lifecycle" {
		return errors.New("injected lifecycle commit failure")
	}
	if err := t.WriteTx.CommitLifecycle(p, r, actor); err != nil {
		return err
	}
	if t.failAt == "event_kind:document.lifecycle_changed" {
		return errors.New("injected lifecycle audit outbox failure")
	}
	return nil
}

func (t *queryFaultTx) AcquirePin(pin domain.Pin) error {
	if t.failAt == "pin:"+pin.Kind {
		return errors.New("injected pin acquisition failure")
	}
	return t.WriteTx.AcquirePin(pin)
}

func (t *queryFaultTx) SaveAnnotation(a domain.Annotation) error {
	if t.failAt == "save_annotation" {
		return errors.New("injected annotation save failure")
	}
	if err := t.WriteTx.SaveAnnotation(a); err != nil {
		return err
	}
	if t.failAt == "event:annotation" {
		return errors.New("injected annotation audit outbox failure")
	}
	return nil
}

var _ = It("Review rolls back state history audit and receipt at each failed storage boundary", Label("unit"), func() {
	f := newFixture(GinkgoT())
	faults := &queryFaultStore{Store: f.store}
	f.queries.Store = faults

	actor, err := f.auth.Authenticate(ctx, f.token)
	Expect(err).NotTo(HaveOccurred())

	for _, point := range []string{"save_review", "event:review", "complete_operation"} {
		faults.failAt = point
		k := key(GinkgoT())
		_, err = reviewPut(f, k, "complete", "", true)
		Expect(err).To(HaveOccurred(), point)

		faults.failAt = ""
		view, err := f.queries.ReviewGet(ctx, f.token, f.version)
		Expect(err).NotTo(HaveOccurred())
		Expect(view.Exists).To(BeFalse())

		history, err := f.queries.ReviewHistory(ctx, f.token, f.version, query.Options{})
		Expect(err).NotTo(HaveOccurred())
		Expect(history.Items).To(BeEmpty())

		var reviewEvents int
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			epoch, _, e := tx.EventHead()
			if e != nil {
				return e
			}
			events, e := tx.Events(epoch, 0, 256)
			if e != nil {
				return e
			}
			for _, ev := range events {
				if ev.ResourceKind == "review" {
					reviewEvents++
				}
			}
			_, rErr := tx.Receipt(domain.OperationKey{OperationID: k, PrincipalID: actor.PrincipalID})
			Expect(rErr).To(MatchError(domain.ErrNotFound))
			return nil
		})).To(Succeed())
		Expect(reviewEvents).To(BeZero())
	}
})

var _ = It("Review X11 concurrent duplicate is one transition and competing edit stays stale", Label("unit"), func() {
	f := newFixture(GinkgoT())
	k := key(GinkgoT())
	var group sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		group.Add(1)
		go func(idx int) {
			defer group.Done()
			_, results[idx] = reviewPut(f, k, "complete", "", true)
		}(i)
	}
	group.Wait()
	Expect(results).To(Equal([]error{nil, nil}))

	history, err := f.queries.ReviewHistory(ctx, f.token, f.version, query.Options{})
	Expect(err).NotTo(HaveOccurred())
	Expect(history.Items).To(HaveLen(1))

	_, err = reviewPut(f, key(GinkgoT()), "start", "", true)
	Expect(err).To(MatchError("PRECONDITION_FAILED"))
})
