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

var _ = It("Lifecycle atomic rollback alias collision concurrent replay and late synthetic maintenance", Label("persistence"), func() {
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
