package foundation

import (
	"context"
	"database/sql"
	"errors"
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = It("TestDurableRangeLedgerInterruptionResumeAndNaturalIdentity", Label("unit"), func() {
	f := newMemFoundationFixture()
	injected := errors.New("injected range ledger commit failure")

	// 1. Publish verified range bytes into memfs; simulated ledger commit failure leaves
	//    durable bytes protected by staging pin so Collect returns ErrPinned.
	first := f.publish(strings.Repeat("A", 4096), "first-stage")
	f.mock.ExpectBegin()
	f.mock.ExpectExec(`DELETE FROM object_pins WHERE pin_id=\?`).
		WithArgs("first-stage").WillReturnResult(0, 1)
	f.mock.ExpectCommit().WillReturnError(injected)
	err := f.s.Write(context.Background(), func(tx app.WriteTx) error {
		return tx.ReleasePin("first-stage")
	})
	Expect(errors.Is(err, injected)).To(BeTrue())

	expectCollectPinnedSQL(f.mock, first.Hash, first.Size, 1, 0, 0)
	Expect(f.s.Collect(context.Background(), first)).To(MatchError(domain.ErrPinned))

	// 2. Store.Put rejects callback errors by rolling back READY metadata while retaining safe orphan bytes.
	secondData := strings.Repeat("B", 4096)
	secondHash := testSHA256(secondData)
	secondSize := int64(len(secondData))
	f.mock.ExpectBegin()
	f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(secondHash).WillReturnError(sql.ErrNoRows)
	f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(secondHash).WillReturnError(sql.ErrNoRows)
	f.mock.ExpectExec(`INSERT INTO content_objects VALUES\(\?,\?,'ready',NULL\)`).
		WithArgs(secondHash, secondSize).WillReturnResult(1, 1)
	f.mock.ExpectRollback()

	_, err = f.s.Put(context.Background(), strings.NewReader(secondData), func(app.WriteTx, domain.Object) error {
		return domain.ErrConflict
	})
	Expect(errors.Is(err, domain.ErrConflict)).To(BeTrue())
	_, statErr := f.fsys.Lstat(path.Join("/profile/storage/objects", secondHash))
	Expect(statErr).NotTo(HaveOccurred())
	Expect(f.mock.ExpectationsWereMet()).To(Succeed())
})

var _ = It("TestAbandonedRangeHistoryDoesNotRetainOrReviveObjects", Label("unit"), func() {
	f := newMemFoundationFixture()
	data := "accepted bytes later explicitly abandoned"
	object := f.publish(data, "pre-transfer")

	// Once abandoned (no remaining pins/refs), Collect physically removes the bytes from memfs
	// and deletes the content_objects row.
	f.mock.ExpectBegin()
	f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(object.Hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(object.Size, "deleting", "tok-abandon"))
	f.mock.ExpectCommit()
	expectCollectFinishSQL(f.mock, object.Hash, "tok-abandon")
	Expect(f.s.Collect(context.Background(), object)).To(Succeed())
	_, statErr := f.fsys.Lstat(path.Join("/profile/storage/objects", object.Hash))
	Expect(statErr).To(HaveOccurred())

	// Fresh re-publication of the same bytes creates a new pinned object protected from GC.
	fresh := f.publish(data, "new-owner")
	Expect(fresh.Hash).To(Equal(object.Hash))
	expectCollectPinnedSQL(f.mock, fresh.Hash, fresh.Size, 1, 0, 0)
	Expect(f.s.Collect(context.Background(), fresh)).To(MatchError(domain.ErrPinned))
	Expect(f.mock.ExpectationsWereMet()).To(Succeed())
})
