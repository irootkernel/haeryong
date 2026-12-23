package sqlite

import (
	"context"
	"encoding/json"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = Describe("sqlite behavioral helper and driver-fault contracts", Label("unit"), func() {
	It("formats assessmentInstantSQL padding expression deterministically", func() {
		Expect(assessmentInstantSQL("a.created_at")).To(Equal("(substr(a.created_at,1,19)||'.'||substr(rtrim(substr(a.created_at,21),'Z')||'000000000',1,9))"))
	})

	It("protectRestoredDatabaseDB propagates driver PRAGMA table_list failures cleanly", func() {
		db, mock, err := sqlmock.New()
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { _ = db.Close() })

		boom := errors.New("schema table missing")
		mock.ExpectQuery(`PRAGMA table_list`).WillReturnError(boom)

		_, err = protectRestoredDatabaseDB(
			context.Background(),
			db,
			service.Profile{ProfileID: "prof-1"},
			"restore-1",
			json.RawMessage(`{}`),
			func(map[string]any) error { return nil },
		)
		Expect(err).To(MatchError(boom))
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
