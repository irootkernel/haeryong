package query_test

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func lifecyclePlan(f *fixture, op string) domain.LifecyclePage {
	GinkgoHelper()
	d, e := f.store.Document(ctx, f.document)
	Expect(e).NotTo(HaveOccurred())
	r, e := f.queries.LifecyclePlanCreate(ctx, f.token, "", f.document, []byte(fmt.Sprintf(`{"operation":%q,"expected_revision":%d}`, op, d.Revision)))
	Expect(e).NotTo(HaveOccurred())
	var p domain.LifecyclePage
	Expect(json.Unmarshal(r.Body, &p)).To(Succeed())
	return p
}

func lifecycleBody(p domain.LifecyclePage) []byte {
	return []byte(fmt.Sprintf(`{"plan_id":%q,"expected_revision":%d,"confirmed":true}`, p.ID, p.ExpectedRevision))
}

func lifecycleCommit(f *fixture, p domain.LifecyclePage) domain.LifecycleResult {
	GinkgoHelper()
	r, e := f.queries.LifecycleCommit(ctx, f.token, p.ID, "", lifecycleBody(p))
	Expect(e).NotTo(HaveOccurred())
	var v domain.LifecycleResult
	Expect(json.Unmarshal(r.Body, &v)).To(Succeed())
	return v
}

var _ = It("Lifecycle atomic rollback alias collision concurrent replay and late synthetic maintenance", Label("integration"), func() {
	f := newFixture(GinkgoT())
	p := lifecyclePlan(f, "trash")
	db, e := sql.Open("sqlite", f.dbPath)
	Expect(e).NotTo(HaveOccurred())
	defer db.Close()
	for _, trigger := range []string{
		`CREATE TRIGGER fail_lifecycle BEFORE UPDATE ON documents BEGIN SELECT RAISE(ABORT,'injected document'); END`,
		`CREATE TRIGGER fail_lifecycle BEFORE INSERT ON events WHEN NEW.kind='document.lifecycle_changed' BEGIN SELECT RAISE(ABORT,'injected outbox'); END`,
		`CREATE TRIGGER fail_lifecycle BEFORE UPDATE ON lifecycle_plans BEGIN SELECT RAISE(ABORT,'injected plan'); END`,
		`CREATE TRIGGER fail_lifecycle BEFORE UPDATE ON operation_receipts WHEN NEW.state='completed' BEGIN SELECT RAISE(ABORT,'injected receipt'); END`,
	} {
		_, e = db.Exec(trigger)
		Expect(e).NotTo(HaveOccurred())
		_, e = f.queries.LifecycleCommit(ctx, f.token, p.ID, "", lifecycleBody(p))
		Expect(e).To(HaveOccurred())
		d, e := f.store.Document(ctx, f.document)
		Expect(e).NotTo(HaveOccurred())
		Expect(d.Lifecycle).To(Equal("active"))
		Expect(d.Revision).To(Equal(p.ExpectedRevision))
		stored, e := f.queries.LifecyclePlanGet(ctx, f.token, p.ID, query.Options{})
		Expect(e).NotTo(HaveOccurred())
		Expect(stored.State).To(Equal("open"))
		Expect(stored.Result).To(BeNil())
		var count int
		Expect(db.QueryRow(`SELECT count(*) FROM events WHERE kind='document.lifecycle_changed'`).Scan(&count)).To(Succeed())
		Expect(count).To(BeZero())
		Expect(db.QueryRow(`SELECT count(*) FROM operation_receipts WHERE operation_id=?`, p.ID).Scan(&count)).To(Succeed())
		Expect(count).To(BeZero())
		_, e = db.Exec(`DROP TRIGGER fail_lifecycle`)
		Expect(e).NotTo(HaveOccurred())
	}
	collision := key(GinkgoT())
	_, e = reviewPut(f, collision, "complete", "", true)
	Expect(e).NotTo(HaveOccurred())
	p = lifecyclePlan(f, "trash")
	_, e = f.queries.LifecycleCommit(ctx, f.token, p.ID, collision, lifecycleBody(p))
	Expect(e).To(MatchError(domain.ErrConflict))
	d, e := f.store.Document(ctx, f.document)
	Expect(e).NotTo(HaveOccurred())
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

var _ = It("T-016-07 lifecycle plan show and operation receipt replay redact incoming impact after referring document is trashed", Label("integration"), func() {
	f := newFixture(GinkgoT())
	targetDoc, targetVer := f.document, f.version

	// Publish referring Doc A with a pinned reference targeting Doc B (targetDoc/targetVer).
	refDecl := map[string]any{
		"id":          "ref-doc-a-to-b",
		"document_id": targetDoc,
		"version_id":  targetVer,
		"page_path":   "hello.html",
		"region_id":   nil,
		"resolution":  "resolved",
	}
	metaRaw, err := json.Marshal(map[string]any{"schema_version": "1.0", "references": []any{refDecl}})
	Expect(err).NotTo(HaveOccurred())
	f.publishVersion(GinkgoT(), map[string]string{"hello.html": "<html>referring doc A</html>"}, "alias.html", "hello.html", string(metaRaw))
	sourceDoc, sourceVer := f.document, f.version
	cr3MaterializeReferences(f, sourceVer)

	// Create a keyed lifecycle trash plan on targetDoc while sourceDoc is active.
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

	// F7: Capture Limit:1 first page and cursor BEFORE trashing sourceDoc.
	prePage1, err := f.queries.LifecyclePlanGet(ctx, f.token, planned.ID, query.Options{Limit: 1})
	Expect(err).NotTo(HaveOccurred())
	Expect(prePage1.Items).To(HaveLen(1))
	Expect(prePage1.NextCursor).NotTo(BeNil())
	savedCursor := *prePage1.NextCursor

	// Move referring Doc A (sourceDoc) to Trash.
	f.document, f.version = sourceDoc, sourceVer
	lifecycleCommit(f, lifecyclePlan(f, "trash"))

	// 1. Live LifecyclePlanGet (both full and Limit:1 cursor pagination from savedCursor)
	// redacts trashed Doc A from every page and impact counts.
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

	// Resume from savedCursor (captured before trashing sourceDoc) -> zero incoming items or sourceDoc leakage.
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
	// Fresh Limit:1 cursor walk after trashing sourceDoc matches full shown.Items with zero leakage.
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

	// 4. M6: Committing the stale saved plan after referring Doc A moved to Trash is refused with ErrStaleLifecyclePlan.
	commitBody := []byte(fmt.Sprintf(`{"plan_id":%q,"expected_revision":%d,"confirmed":true}`, planned.ID, targetState.Revision))
	_, err = f.queries.LifecycleCommit(ctx, f.token, planned.ID, "", commitBody)
	Expect(err).To(MatchError(query.ErrStaleLifecyclePlan))
})
