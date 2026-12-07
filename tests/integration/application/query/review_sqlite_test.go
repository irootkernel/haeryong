package query_test

import (
	"database/sql"
	"encoding/json"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func reviewPut(f *fixture, key, action, etag string, create bool) (query.ReviewView, error) {
	state := map[string]string{"start": "reviewing", "complete": "reviewed", "reopen": "reviewing", "clear": "unreviewed"}[action]
	response, err := f.queries.ReviewPut(ctx, f.token, key, f.version, etag, create, []byte(`{"action":"`+action+`","state":"`+state+`"}`))
	var view query.ReviewView
	if err == nil {
		err = json.Unmarshal(response.Body, &view)
	}
	return view, err
}

var _ = It("Review rolls back state history audit and receipt at each failed storage boundary", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	db, err := sql.Open("sqlite", f.dbPath)
	Expect(err).NotTo(HaveOccurred())
	defer db.Close()
	for _, trigger := range []string{
		`CREATE TRIGGER fail_review BEFORE INSERT ON review_events BEGIN SELECT RAISE(ABORT,'injected history'); END`,
		`CREATE TRIGGER fail_review BEFORE INSERT ON events WHEN NEW.resource_kind='review' BEGIN SELECT RAISE(ABORT,'injected audit outbox'); END`,
		`CREATE TRIGGER fail_review BEFORE UPDATE ON operation_receipts WHEN NEW.state='completed' BEGIN SELECT RAISE(ABORT,'injected receipt'); END`,
	} {
		_, err = db.Exec(trigger)
		Expect(err).NotTo(HaveOccurred())
		k := key(GinkgoT())
		_, err = reviewPut(f, k, "complete", "", true)
		Expect(err).To(HaveOccurred())
		view, err := f.queries.ReviewGet(ctx, f.token, f.version)
		Expect(err).NotTo(HaveOccurred())
		Expect(view.Exists).To(BeFalse())
		for _, table := range []string{"review_states", "review_events"} {
			var count int
			Expect(db.QueryRow("SELECT count(*) FROM " + table).Scan(&count)).To(Succeed())
			Expect(count).To(BeZero())
		}
		var count int
		Expect(db.QueryRow(`SELECT count(*) FROM events WHERE resource_kind='review'`).Scan(&count)).To(Succeed())
		Expect(count).To(BeZero())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.Receipt(domain.OperationKey{OperationID: k, PrincipalID: "missing"})
			return err
		})).To(MatchError(domain.ErrNotFound))
		Expect(db.QueryRow(`SELECT count(*) FROM operation_receipts WHERE operation_id=?`, k).Scan(&count)).To(Succeed())
		Expect(count).To(BeZero())
		_, err = db.Exec(`DROP TRIGGER fail_review`)
		Expect(err).NotTo(HaveOccurred())
	}
})

var _ = It("Review X11 concurrent duplicate is one transition and competing edit stays stale", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	k := key(GinkgoT())
	var group sync.WaitGroup
	results := make([]error, 2)
	for i := range results {
		group.Add(1)
		go func() { defer group.Done(); _, results[i] = reviewPut(f, k, "complete", "", true) }()
	}
	group.Wait()
	Expect(results).To(Equal([]error{nil, nil}))
	history, err := f.queries.ReviewHistory(ctx, f.token, f.version, query.Options{})
	Expect(err).NotTo(HaveOccurred())
	Expect(history.Items).To(HaveLen(1))
	_, err = reviewPut(f, key(GinkgoT()), "start", "", true)
	Expect(err).To(MatchError("PRECONDITION_FAILED"))
})
