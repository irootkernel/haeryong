package query_test

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// lifecycleUnitStore augments storagetest.MemoryStore with package-local hooks
// for incoming reference impact, purge reader-row impact, and irreversible
// purge job cancel guards without modifying shared storagetest.
type lifecycleUnitStore struct {
	app.Store
	incomingByDoc     map[string][]domain.LifecycleItem
	includeReaderRows bool
	denyPurgeCancel   bool
}

func (s *lifecycleUnitStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error {
		return fn(&lifecycleUnitTx{WriteTx: tx, s: s})
	})
}

type lifecycleUnitTx struct {
	app.WriteTx
	s *lifecycleUnitStore
}

func (t *lifecycleUnitTx) LifecycleImpact(document string) ([]domain.LifecycleItem, error) {
	base, err := t.WriteTx.LifecycleImpact(document)
	if err != nil {
		return nil, err
	}
	if extra := t.s.incomingByDoc[document]; len(extra) > 0 {
		base = append(base, extra...)
	}
	return base, nil
}

func (t *lifecycleUnitTx) PurgeImpact(document string) ([]domain.LifecycleItem, error) {
	base, err := t.LifecycleImpact(document)
	if err != nil {
		return nil, err
	}
	if t.s.includeReaderRows {
		owner, oErr := t.AuthState()
		if oErr != nil {
			return nil, oErr
		}
		for _, item := range base {
			if item.Kind != "version" || item.VersionID == nil {
				continue
			}
			res, rErr := t.ResourceRow("reading_position", owner.OwnerID+"/"+*item.VersionID)
			if rErr == nil {
				vid := *item.VersionID
				base = append(base, domain.LifecycleItem{
					Kind:      "reading_position",
					ID:        res.ID,
					VersionID: &vid,
					Revision:  res.Revision,
				})
			}
		}
	}
	return base, nil
}

func (t *lifecycleUnitTx) CancelJob(id string) (domain.Job, error) {
	if t.s.denyPurgeCancel {
		j, err := t.WriteTx.Job(id)
		if err != nil {
			return domain.Job{}, err
		}
		if j.Kind == "lifecycle" {
			return j, domain.ErrTransition
		}
	}
	return t.WriteTx.CancelJob(id)
}

var _ = It("Lifecycle atomic rollback alias collision concurrent replay and late synthetic maintenance", Label("unit"), func() {
	f := newFixture(GinkgoT())
	faults := &queryFaultStore{Store: f.store}
	f.queries.Store = faults

	actor, err := f.auth.Authenticate(ctx, f.token)
	Expect(err).NotTo(HaveOccurred())

	p := lifecyclePlan(f, "trash")
	for _, point := range []string{"commit_lifecycle", "event_kind:document.lifecycle_changed", "complete_operation"} {
		faults.failAt = point
		_, e := f.queries.LifecycleCommit(ctx, f.token, p.ID, "", lifecycleBody(p))
		Expect(e).To(HaveOccurred(), point)

		faults.failAt = ""
		d, e := f.store.Document(ctx, f.document)
		Expect(e).NotTo(HaveOccurred())
		Expect(d.Lifecycle).To(Equal("active"))
		Expect(d.Revision).To(Equal(p.ExpectedRevision))

		stored, e := f.queries.LifecyclePlanGet(ctx, f.token, p.ID, query.Options{})
		Expect(e).NotTo(HaveOccurred())
		Expect(stored.State).To(Equal("open"))
		Expect(stored.Result).To(BeNil())

		var lifecycleEvents int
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
				if ev.Kind == "document.lifecycle_changed" {
					lifecycleEvents++
				}
			}
			_, rErr := tx.Receipt(domain.OperationKey{PrincipalID: actor.PrincipalID, OperationID: p.ID})
			Expect(rErr).To(MatchError(domain.ErrNotFound))
			return nil
		})).To(Succeed())
		Expect(lifecycleEvents).To(BeZero())
	}

	collision := key(GinkgoT())
	_, err = reviewPut(f, collision, "complete", "", true)
	Expect(err).NotTo(HaveOccurred())

	p = lifecyclePlan(f, "trash")
	_, err = f.queries.LifecycleCommit(ctx, f.token, p.ID, collision, lifecycleBody(p))
	Expect(err).To(MatchError(domain.ErrConflict))
	d, err := f.store.Document(ctx, f.document)
	Expect(err).NotTo(HaveOccurred())
	Expect(d.Lifecycle).To(Equal("active"))

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := f.queries.LifecycleCommit(ctx, f.token, p.ID, "", lifecycleBody(p))
			errs <- e
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		Expect(e).NotTo(HaveOccurred())
	}

	captured := p.ExpectedRevision
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { return app.CheckLifecycleApplication(tx, f.document, captured) })).To(MatchError(domain.ErrNotFound))
	lifecycleCommit(f, lifecyclePlan(f, "restore"))
	// Synthetic maintenance accepted before trash is still stale after owner restore.
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { return app.CheckLifecycleApplication(tx, f.document, captured) })).To(MatchError(domain.ErrPrecondition))
})

var _ = It("T-016-07 lifecycle plan show and operation receipt replay redact incoming impact after referring document is trashed", Label("unit"), func() {
	f := newFixture(GinkgoT())
	targetDoc := f.document

	// Publish referring Doc A targeting Doc B (targetDoc).
	f.publishVersion(GinkgoT(), map[string]string{"hello.html": "<html>referring doc A</html>"}, "alias.html", "hello.html")
	sourceDoc, sourceVer := f.document, f.version
	pinned := "pinned"
	wrapped := &lifecycleUnitStore{
		Store: f.store,
		incomingByDoc: map[string][]domain.LifecycleItem{
			targetDoc: {{
				Kind:             "incoming",
				ID:               "ref-doc-a-to-b",
				VersionID:        &sourceVer,
				SourceDocumentID: &sourceDoc,
				Resolution:       &pinned,
			}},
		},
	}
	f.queries.Store = wrapped
	f.auth.Store = wrapped

	targetState, err := f.store.Document(ctx, targetDoc)
	Expect(err).NotTo(HaveOccurred())
	planKey := key(GinkgoT())
	planBody := []byte(fmt.Sprintf(`{"operation":"trash","expected_revision":%d}`, targetState.Revision))
	planResp, err := f.queries.LifecyclePlanCreate(ctx, f.token, planKey, targetDoc, planBody)
	Expect(err).NotTo(HaveOccurred())
	var planned domain.LifecyclePage
	Expect(json.Unmarshal(planResp.Body, &planned)).To(Succeed())
	Expect(planned.Impact["incoming"]).To(Equal(1))
	Expect(planned.Impact["referring_documents"]).To(Equal(1))
	Expect(string(planResp.Body)).To(ContainSubstring(sourceDoc))

	// Capture Limit:1 first page and cursor BEFORE trashing sourceDoc.
	prePage1, err := f.queries.LifecyclePlanGet(ctx, f.token, planned.ID, query.Options{Limit: 1})
	Expect(err).NotTo(HaveOccurred())
	Expect(prePage1.Items).To(HaveLen(1))
	Expect(prePage1.NextCursor).NotTo(BeNil())
	savedCursor := *prePage1.NextCursor

	// Move referring Doc A (sourceDoc) to Trash.
	f.document, f.version = sourceDoc, sourceVer
	lifecycleCommit(f, lifecyclePlan(f, "trash"))

	// 1. Live LifecyclePlanGet (full and Limit:1 cursor pagination from savedCursor) redacts trashed Doc A.
	shown, err := f.queries.LifecyclePlanGet(ctx, f.token, planned.ID, query.Options{})
	Expect(err).NotTo(HaveOccurred())
	Expect(shown.Impact["incoming"]).To(Equal(0))
	Expect(shown.Impact["referring_documents"]).To(Equal(0))
	for _, item := range shown.Items {
		Expect(item.Kind).NotTo(Equal("incoming"))
	}
	shownJSON, err := json.Marshal(shown)
	Expect(err).NotTo(HaveOccurred())
	Expect(string(shownJSON)).NotTo(ContainSubstring(sourceDoc))

	cursor := savedCursor
	for cursor != "" {
		pg, pgErr := f.queries.LifecyclePlanGet(ctx, f.token, planned.ID, query.Options{Limit: 1, Cursor: cursor})
		Expect(pgErr).NotTo(HaveOccurred())
		Expect(pg.Impact["incoming"]).To(Equal(0))
		Expect(pg.Impact["referring_documents"]).To(Equal(0))
		for _, item := range pg.Items {
			Expect(item.Kind).NotTo(Equal("incoming"))
		}
		pgJSON, _ := json.Marshal(pg)
		Expect(string(pgJSON)).NotTo(ContainSubstring(sourceDoc))
		if pg.NextCursor == nil {
			break
		}
		cursor = *pg.NextCursor
	}

	freshCursor := ""
	pagedTotal := 0
	for {
		pg, pgErr := f.queries.LifecyclePlanGet(ctx, f.token, planned.ID, query.Options{Limit: 1, Cursor: freshCursor})
		Expect(pgErr).NotTo(HaveOccurred())
		Expect(pg.Impact["incoming"]).To(Equal(0))
		Expect(pg.Impact["referring_documents"]).To(Equal(0))
		for _, item := range pg.Items {
			Expect(item.Kind).NotTo(Equal("incoming"))
			pagedTotal++
		}
		pgJSON, _ := json.Marshal(pg)
		Expect(string(pgJSON)).NotTo(ContainSubstring(sourceDoc))
		if pg.NextCursor == nil {
			break
		}
		freshCursor = *pg.NextCursor
	}
	Expect(pagedTotal).To(Equal(len(shown.Items)))

	// 2. Keyed operation receipt replay redacts trashed Doc A through Authority.Filter.
	replayResp, err := f.queries.LifecyclePlanCreate(ctx, f.token, planKey, targetDoc, planBody)
	Expect(err).NotTo(HaveOccurred())
	var replayed domain.LifecyclePage
	Expect(json.Unmarshal(replayResp.Body, &replayed)).To(Succeed())
	Expect(replayed.ID).To(Equal(planned.ID))
	Expect(replayed.Impact["incoming"]).To(Equal(0))
	Expect(replayed.Impact["referring_documents"]).To(Equal(0))
	for _, item := range replayed.Items {
		Expect(item.Kind).NotTo(Equal("incoming"))
	}
	Expect(string(replayResp.Body)).NotTo(ContainSubstring(sourceDoc))

	// 3. Direct operation receipt read redacts trashed Doc A as well.
	receipt, err := f.auth.Operation(ctx, f.token, planKey)
	Expect(err).NotTo(HaveOccurred())
	Expect(receipt.Response).NotTo(BeNil())
	var receiptPage domain.LifecyclePage
	Expect(json.Unmarshal(receipt.Response.Body, &receiptPage)).To(Succeed())
	Expect(receiptPage.Impact["incoming"]).To(Equal(0))
	Expect(receiptPage.Impact["referring_documents"]).To(Equal(0))
	Expect(string(receipt.Response.Body)).NotTo(ContainSubstring(sourceDoc))

	// 4. Committing the stale saved plan after referring Doc A moved to Trash is refused.
	commitBody := []byte(fmt.Sprintf(`{"plan_id":%q,"expected_revision":%d,"confirmed":true}`, planned.ID, targetState.Revision))
	_, err = f.queries.LifecycleCommit(ctx, f.token, planned.ID, "", commitBody)
	Expect(err).To(MatchError(query.ErrStaleLifecyclePlan))
})

var _ = It("Purge T-005-04-01 exact irreversible winner replay and parallel confirmation", Label("unit"), func() {
	f := newFixture(GinkgoT())
	wrapped := &lifecycleUnitStore{Store: f.store, denyPurgeCancel: true}
	f.queries.Store = wrapped
	f.auth.Store = wrapped

	lifecycleCommit(f, lifecyclePlan(f, "trash"))
	p := lifecyclePlan(f, "purge")
	restore := lifecyclePlan(f, "restore")

	var wg sync.WaitGroup
	var re, pe error
	var result domain.Response
	wg.Add(2)
	go func() {
		defer wg.Done()
		result, pe = f.queries.LifecycleCommit(ctx, f.token, p.ID, "", lifecycleBody(p))
	}()
	go func() {
		defer wg.Done()
		_, re = f.queries.LifecycleCommit(ctx, f.token, restore.ID, "", lifecycleBody(restore))
	}()
	wg.Wait()
	Expect((pe == nil) != (re == nil)).To(BeTrue())
	if pe != nil {
		lifecycleCommit(f, lifecyclePlan(f, "trash"))
		p = lifecyclePlan(f, "purge")
		result, pe = f.queries.LifecycleCommit(ctx, f.token, p.ID, "", lifecycleBody(p))
		Expect(pe).NotTo(HaveOccurred())
	}
	Expect(result.Status).To(Equal(202))
	var r domain.LifecycleResult
	Expect(json.Unmarshal(result.Body, &r)).To(Succeed())
	Expect(r.JobID).NotTo(BeEmpty())

	replay, e := f.queries.LifecycleCommit(ctx, f.token, p.ID, key(GinkgoT()), lifecycleBody(p))
	Expect(e).NotTo(HaveOccurred())
	Expect(replay).To(Equal(result))

	_, e = f.auth.CancelJob(ctx, f.token, r.JobID, key(GinkgoT()))
	Expect(e).To(HaveOccurred())
	j, e := f.auth.Job(ctx, f.token, r.JobID)
	Expect(e).NotTo(HaveOccurred())
	Expect(j.CancelRequested).To(BeFalse())

	d, e := f.store.Document(ctx, f.document)
	Expect(e).NotTo(HaveOccurred())
	Expect(d.Title).To(BeEmpty())
	Expect(d.Lifecycle).To(Equal("purged"))
})

var _ = It("Purge freshness includes late reader rows rather than the preserving lifecycle exclusion", Label("unit"), func() {
	f := newFixture(GinkgoT())
	wrapped := &lifecycleUnitStore{Store: f.store, includeReaderRows: true}
	f.queries.Store = wrapped

	var owner string
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { a, e := tx.AuthState(); owner = a.OwnerID; return e })).To(Succeed())

	lifecycleCommit(f, lifecyclePlan(f, "trash"))
	plan := lifecyclePlan(f, "purge")
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		_, e := tx.MutateResource(domain.Resource{Kind: "reading_position", ID: owner + "/" + f.version, Value: []byte(`{}`)}, 0, "resource.invalidated")
		return e
	})).To(Succeed())

	_, e := f.queries.LifecycleCommit(ctx, f.token, plan.ID, "", lifecycleBody(plan))
	Expect(e).To(MatchError(query.ErrStaleLifecyclePlan))

	d, e := f.store.Document(ctx, f.document)
	Expect(e).NotTo(HaveOccurred())
	Expect(d.Lifecycle).To(Equal("trash"))
})
