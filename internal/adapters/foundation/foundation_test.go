package foundation

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/contentstore"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

type captureStringArg struct{ dst *string }

func (c captureStringArg) Match(v driver.Value) bool {
	s, ok := v.(string)
	if !ok {
		return false
	}
	if c.dst != nil {
		*c.dst = s
	}
	return true
}

type memFoundationFixture struct {
	fsys    *memfs.MemFS
	db      *sql.DB
	mock    *sqlmock.Mock
	s       *Store
	profile service.Profile
}

func newMemFoundationFixture(opts ...contentstore.Option) *memFoundationFixture {
	GinkgoHelper()
	db, mock, err := sqlmock.New()
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = db.Close() })

	fsys := memfs.New()
	Expect(fsys.MkdirAll("/profile/storage/objects", 0700)).To(Succeed())
	objects, err := contentstore.NewWithRoot(foundationMemRoot{fs: fsys, dir: "/profile/storage/objects"}, opts...)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = objects.Close() })

	prof := service.Profile{
		LibraryID: "00000000-0000-4000-8000-000000000001",
		ProfileID: "00000000-0000-4000-8000-000000000002",
		DataDir:   "/profile",
	}
	s := NewFromDB(db, prof, objects)
	return &memFoundationFixture{fsys: fsys, db: db, mock: mock, s: s, profile: prof}
}

func (f *memFoundationFixture) setObjectsFault(fault func(contentstore.Boundary) error) {
	GinkgoHelper()
	objects, err := contentstore.NewWithRoot(foundationMemRoot{fs: f.fsys, dir: "/profile/storage/objects"}, contentstore.WithFault(fault))
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = objects.Close() })
	f.s.Objects = objects
}

func (f *memFoundationFixture) stage(data string) *contentstore.Staged {
	GinkgoHelper()
	staged, err := f.s.Objects.Stage(context.Background(), strings.NewReader(data))
	Expect(err).NotTo(HaveOccurred())
	return staged
}

func expectPublishSQL(mock *sqlmock.Mock, hash string, size int64, pin domain.Pin) {
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(hash).WillReturnError(sql.ErrNoRows)
	mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(hash).WillReturnError(sql.ErrNoRows)
	mock.ExpectExec(`INSERT INTO content_objects VALUES\(\?,\?,'ready',NULL\)`).
		WithArgs(hash, size).WillReturnResult(1, 1)
	mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(size, "ready", ""))
	mock.ExpectQuery(`SELECT pin_id,owner_kind,owner_id,content_hash FROM object_pins WHERE pin_id=\?`).
		WithArgs(pin.ID).WillReturnError(sql.ErrNoRows)
	mock.ExpectExec(`INSERT INTO object_pins VALUES\(\?,\?,\?,\?\)`).
		WithArgs(pin.ID, pin.Kind, pin.OwnerID, hash).WillReturnResult(1, 1)
	mock.ExpectCommit()
}

func expectAcquireReadPinSQL(mock *sqlmock.Mock, hash string, size int64, kind, owner string, capturedID *string) {
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(size, "ready", ""))
	mock.ExpectQuery(`SELECT pin_id,owner_kind,owner_id,content_hash FROM object_pins WHERE pin_id=\?`).
		WithArgs(captureStringArg{dst: capturedID}).WillReturnError(sql.ErrNoRows)
	mock.ExpectExec(`INSERT INTO object_pins VALUES\(\?,\?,\?,\?\)`).
		WithArgs(sqlmock.AnyArg(), kind, owner, hash).WillReturnResult(1, 1)
	mock.ExpectCommit()
}

func expectReleasePinSQL(mock *sqlmock.Mock, pinID any) {
	mock.ExpectBegin()
	mock.ExpectExec(`DELETE FROM object_pins WHERE pin_id=\?`).
		WithArgs(pinID).WillReturnResult(0, 1)
	mock.ExpectCommit()
}

func expectCollectPinnedSQL(mock *sqlmock.Mock, hash string, size int64, pins, refs, owners int) {
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(size, "ready", ""))
	mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(size, "ready", ""))
	mock.ExpectQuery(`SELECT count\(\*\) FROM copy_sets`).WillReturnRows(sqlmock.NewRows("c").AddRow(0))
	mock.ExpectQuery(`SELECT \(SELECT count\(\*\) FROM object_pins`).
		WithArgs(hash, hash, hash, hash, hash, hash, hash).
		WillReturnRows(sqlmock.NewRows("pins", "refs", "owners").AddRow(pins, refs, owners))
	mock.ExpectRollback()
}

func expectCollectReserveSQL(mock *sqlmock.Mock, hash string, size int64, capturedToken *string) {
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(size, "ready", ""))
	mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(size, "ready", ""))
	mock.ExpectQuery(`SELECT count\(\*\) FROM copy_sets`).WillReturnRows(sqlmock.NewRows("c").AddRow(0))
	mock.ExpectQuery(`SELECT \(SELECT count\(\*\) FROM object_pins`).
		WithArgs(hash, hash, hash, hash, hash, hash, hash).
		WillReturnRows(sqlmock.NewRows("pins", "refs", "owners").AddRow(0, 0, 0))
	mock.ExpectExec(`UPDATE content_objects SET state='deleting',gc_token=\? WHERE content_hash=\?`).
		WithArgs(captureStringArg{dst: capturedToken}, hash).WillReturnResult(0, 1)
	mock.ExpectCommit()
}

func expectCollectFinishSQL(mock *sqlmock.Mock, hash string, token string) {
	mock.ExpectBegin()
	mock.ExpectQuery(`SELECT gc_token FROM content_objects WHERE content_hash=\? AND state='deleting'`).
		WithArgs(hash).WillReturnRows(sqlmock.NewRows("gc_token").AddRow(token))
	mock.ExpectExec(`DELETE FROM content_objects WHERE content_hash=\?`).
		WithArgs(hash).WillReturnResult(0, 1)
	mock.ExpectCommit()
}

func (f *memFoundationFixture) publish(data, pinID string) domain.Object {
	GinkgoHelper()
	staged := f.stage(data)
	pin := domain.Pin{ID: pinID, Kind: "staging", OwnerID: pinID}
	expectPublishSQL(f.mock, staged.Object.Hash, staged.Object.Size, pin)
	obj, err := f.s.Publish(context.Background(), staged, pin)
	Expect(err).NotTo(HaveOccurred())
	return obj
}

func awaitResult(t GinkgoTInterface, result <-chan error) error {
	GinkgoHelper()
	select {
	case err := <-result:
		return err
	case <-time.After(10 * time.Second):
		Fail("foundation barrier did not settle")
		return nil
	}
}

func awaitBarrier(t GinkgoTInterface, barrier <-chan struct{}) {
	GinkgoHelper()
	select {
	case <-barrier:
	case <-time.After(10 * time.Second):
		Fail("foundation barrier was not reached")
	}
}

var _ = It("TestX14VerifiedReadPinProtectsDeliveryAndCleanup", Label("unit"), func() {
	t := GinkgoT()
	f := newMemFoundationFixture()
	data := strings.Repeat("verified private bytes\n", 1024)
	object := f.publish(data, "staging-read")

	entered, releaseConsumer := make(chan struct{}), make(chan struct{})
	closing, releaseClose := make(chan struct{}), make(chan struct{})
	var closeArmed atomic.Bool
	f.setObjectsFault(func(p contentstore.Boundary) error {
		if p == contentstore.FileClose && closeArmed.Load() {
			close(closing)
			<-releaseClose
		}
		return nil
	})

	var readPinID string
	expectAcquireReadPinSQL(f.mock, object.Hash, object.Size, "active_read", "reader", &readPinID)

	want := errors.New("consumer interrupted after verified bytes")
	result := make(chan error, 1)
	go func() {
		defer GinkgoRecover()
		result <- f.s.Read(context.Background(), object, domain.Pin{ID: "read-lifetime", Kind: "active_read", OwnerID: "reader"}, func(r io.ReadSeeker) error {
			close(entered)
			<-releaseConsumer
			hash := sha256.New()
			if _, err := io.Copy(hash, r); err != nil {
				return err
			}
			if hex.EncodeToString(hash.Sum(nil)) != object.Hash {
				return errors.New("verified delivery changed")
			}
			return want
		})
	}()
	awaitBarrier(t, entered)
	Expect(readPinID).NotTo(BeEmpty())
	Expect(readPinID).NotTo(Equal("read-lifetime"))

	// While active read is in progress, Collect sees the live read pin and refuses with ErrPinned.
	expectCollectPinnedSQL(f.mock, object.Hash, object.Size, 1, 0, 0)
	Expect(f.s.Collect(context.Background(), object)).To(MatchError(domain.ErrPinned))

	// Hold FileClose: read pin must still be held before Read's defer runs.
	closeArmed.Store(true)
	close(releaseConsumer)
	awaitBarrier(t, closing)
	expectCollectPinnedSQL(f.mock, object.Hash, object.Size, 1, 0, 0)
	Expect(f.s.Collect(context.Background(), object)).To(MatchError(domain.ErrPinned))

	// Release FileClose -> Read's defer deletes its exact unique read pin and preserves consumer error.
	expectReleasePinSQL(f.mock, readPinID)
	close(releaseClose)
	Expect(awaitResult(t, result)).To(MatchError(want))

	// Now unpinned -> Collect resumes deletion, removes bytes from memfs, and finishes GC.
	closeArmed.Store(false)
	f.mock.ExpectBegin()
	f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(object.Hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(object.Size, "deleting", "tok-read-done"))
	f.mock.ExpectCommit()
	expectCollectFinishSQL(f.mock, object.Hash, "tok-read-done")
	Expect(f.s.Collect(context.Background(), object)).To(Succeed())
	_, statErr := f.fsys.Lstat(path.Join("/profile/storage/objects", object.Hash))
	Expect(statErr).To(HaveOccurred())
	Expect(f.mock.ExpectationsWereMet()).To(Succeed())
})

var _ = It("TestX14DurablePinKindsSurviveRestartAndPreventGC", Label("unit"), func() {
	for _, kind := range []string{"staging", "backup", "job", "recovery", "draft"} {
		By(kind)
		f := newMemFoundationFixture()
		object := f.publish("pin fixture "+kind, "seed")

		// Acquire durable pin of this kind and release seed pin
		f.mock.ExpectBegin()
		f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(object.Hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(object.Size, "ready", ""))
		f.mock.ExpectQuery(`SELECT pin_id,owner_kind,owner_id,content_hash FROM object_pins WHERE pin_id=\?`).
			WithArgs("protected").WillReturnError(sql.ErrNoRows)
		f.mock.ExpectExec(`INSERT INTO object_pins VALUES\(\?,\?,\?,\?\)`).
			WithArgs("protected", kind, "fixture", object.Hash).WillReturnResult(1, 1)
		f.mock.ExpectExec(`DELETE FROM object_pins WHERE pin_id=\?`).
			WithArgs("seed").WillReturnResult(0, 1)
		f.mock.ExpectCommit()
		Expect(f.s.Write(context.Background(), func(tx app.WriteTx) error {
			if err := tx.AcquirePin(domain.Pin{ID: "protected", Kind: kind, OwnerID: "fixture", Hash: object.Hash}); err != nil {
				return err
			}
			return tx.ReleasePin("seed")
		})).To(Succeed())

		// While protected pin exists, Collect refuses with ErrPinned and retains bytes in memfs.
		expectCollectPinnedSQL(f.mock, object.Hash, object.Size, 1, 0, 0)
		Expect(f.s.Collect(context.Background(), object)).To(MatchError(domain.ErrPinned))
		_, statErr := f.fsys.Lstat(path.Join("/profile/storage/objects", object.Hash))
		Expect(statErr).NotTo(HaveOccurred())

		// Release protected pin -> deleting resume completes GC and deletes bytes from memfs.
		expectReleasePinSQL(f.mock, "protected")
		Expect(f.s.Write(context.Background(), func(tx app.WriteTx) error { return tx.ReleasePin("protected") })).To(Succeed())

		f.mock.ExpectBegin()
		f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(object.Hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(object.Size, "deleting", "tok-1"))
		f.mock.ExpectCommit()
		expectCollectFinishSQL(f.mock, object.Hash, "tok-1")
		Expect(f.s.Collect(context.Background(), object)).To(Succeed())

		_, statErr = f.fsys.Lstat(path.Join("/profile/storage/objects", object.Hash))
		Expect(statErr).To(HaveOccurred())
		Expect(f.mock.ExpectationsWereMet()).To(Succeed())
	}
})

var _ = It("TestX14AdoptionReferenceAndConsumerPinCommitBeforeStagingRelease", Label("unit"), func() {
	for _, failCommit := range []bool{false, true} {
		By(fmt.Sprintf("commit_failure_%v", failCommit))
		f := newMemFoundationFixture()
		data := "adopt exact bytes"
		hash := testSHA256(data)
		size := int64(len(data))
		ref := domain.Reference{Kind: "saved_context", ID: "context", Hash: hash}
		consumer := domain.Pin{ID: "consumer", Kind: "consumer", OwnerID: "accepted-operation", Hash: hash}

		// Store.Put stages + finalizes into memfs and executes caller's adoption callback inside one DB tx.
		f.mock.ExpectBegin()
		f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(hash).WillReturnError(sql.ErrNoRows)
		f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(hash).WillReturnError(sql.ErrNoRows)
		f.mock.ExpectExec(`INSERT INTO content_objects VALUES\(\?,\?,'ready',NULL\)`).
			WithArgs(hash, size).WillReturnResult(1, 1)
		f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(size, "ready", ""))
		f.mock.ExpectQuery(`SELECT pin_id,owner_kind,owner_id,content_hash FROM object_pins WHERE pin_id=\?`).
			WithArgs(consumer.ID).WillReturnError(sql.ErrNoRows)
		f.mock.ExpectExec(`INSERT INTO object_pins VALUES\(\?,\?,\?,\?\)`).
			WithArgs(consumer.ID, consumer.Kind, consumer.OwnerID, hash).WillReturnResult(1, 1)
		f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(size, "ready", ""))
		f.mock.ExpectExec(`INSERT OR IGNORE INTO object_references VALUES\(\?,\?,\?\)`).
			WithArgs(ref.Kind, ref.ID, ref.Hash).WillReturnResult(1, 1)
		if failCommit {
			f.mock.ExpectCommit().WillReturnError(syscall.EIO)
		} else {
			f.mock.ExpectCommit()
		}

		obj, err := f.s.Put(context.Background(), strings.NewReader(data), func(tx app.WriteTx, o domain.Object) error {
			if err := tx.AcquirePin(consumer); err != nil {
				return err
			}
			return tx.Adopt(ref, "")
		})
		if failCommit {
			Expect(errors.Is(err, syscall.EIO)).To(BeTrue())
			// Recoverable orphan bytes remain safely in memfs after DB commit failure.
			_, statErr := f.fsys.Lstat(path.Join("/profile/storage/objects", hash))
			Expect(statErr).NotTo(HaveOccurred())
		} else {
			Expect(err).NotTo(HaveOccurred())
			Expect(obj).To(Equal(domain.Object{Hash: hash, Size: size, State: "ready"}))
			// Accepted reference prevents GC even after consumer pin release.
			expectCollectPinnedSQL(f.mock, hash, size, 0, 1, 0)
			Expect(f.s.Collect(context.Background(), obj)).To(MatchError(domain.ErrPinned))
		}
		Expect(f.mock.ExpectationsWereMet()).To(Succeed())
	}
})

var _ = It("TestX14GCFirstFencesAdoptionUntilFreshDurablePublication", Label("unit"), func() {
	t := GinkgoT()
	f := newMemFoundationFixture()
	data := "GC reservation and replacement bytes"
	object := f.publish(data, "stage")

	deleted, settleDelete := make(chan struct{}), make(chan struct{})
	var armed atomic.Bool
	armed.Store(true)
	var publishes atomic.Int32
	f.setObjectsFault(func(p contentstore.Boundary) error {
		if p == contentstore.Rename {
			publishes.Add(1)
		}
		if p == contentstore.DirectorySync && armed.Load() {
			close(deleted)
			<-settleDelete
			return syscall.EIO
		}
		return nil
	})
	replacement := f.stage(data)

	// Start Collect: reserves deleting state, then blocks on DirectorySync fault.
	var capturedTok string
	expectCollectReserveSQL(f.mock, object.Hash, object.Size, &capturedTok)

	gcResult := make(chan error, 1)
	go func() {
		defer GinkgoRecover()
		gcResult <- f.s.Collect(context.Background(), object)
	}()
	awaitBarrier(t, deleted)

	// While object is deleting, Publish must refuse with ErrDeleting BEFORE filesystem Rename.
	f.mock.ExpectBegin()
	f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(object.Hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(object.Size, "deleting", capturedTok))
	f.mock.ExpectRollback()
	_, pubErr := f.s.Publish(context.Background(), replacement, domain.Pin{ID: "replacement", Kind: "staging", OwnerID: "replacement"})
	Expect(errors.Is(pubErr, domain.ErrDeleting)).To(BeTrue())
	Expect(publishes.Load()).To(Equal(int32(0)), "deleting object reached filesystem publication")

	// Settle GC fault -> returns syscall.EIO, FinishGC never ran.
	close(settleDelete)
	Expect(errors.Is(awaitResult(t, gcResult), syscall.EIO)).To(BeTrue())

	// Recovery Collect resumes the deleting reservation without re-reserving and finishes GC.
	armed.Store(false)
	f.mock.ExpectBegin()
	f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(object.Hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(object.Size, "deleting", capturedTok))
	f.mock.ExpectCommit()
	expectCollectFinishSQL(f.mock, object.Hash, capturedTok)
	Expect(f.s.Collect(context.Background(), object)).To(Succeed())

	// Fresh publication + verified Read succeeds.
	fresh := f.publish(data, "fresh-stage")
	Expect(fresh.Hash).To(Equal(object.Hash))
	var readID string
	expectAcquireReadPinSQL(f.mock, fresh.Hash, fresh.Size, "active_read", "reader", &readID)
	expectReleasePinSQL(f.mock, sqlmock.AnyArg())
	Expect(f.s.Read(context.Background(), fresh, domain.Pin{ID: "fresh-read", Kind: "active_read", OwnerID: "reader"}, func(r io.ReadSeeker) error {
		b, err := io.ReadAll(r)
		Expect(string(b)).To(Equal(data))
		return err
	})).To(Succeed())
	Expect(f.mock.ExpectationsWereMet()).To(Succeed())
})

var _ = It("TestX17FilesystemAndSQLiteCommitFaultsNeverPublishReadyMetadata", Label("unit"), func() {
	for _, point := range []string{"write", "file_sync", "file_close", "rename", "directory_sync", "transaction_commit"} {
		By(point)
		var armed atomic.Bool
		f := newMemFoundationFixture(contentstore.WithFault(func(p contentstore.Boundary) error {
			if armed.Load() && string(p) == point {
				return syscall.ENOSPC
			}
			return nil
		}))

		armed.Store(true)
		payload := strings.Repeat("durability", 1024)
		staged, stageErr := f.s.Objects.Stage(context.Background(), strings.NewReader(payload))
		Expect(staged).NotTo(BeNil())

		pin := domain.Pin{ID: "failed-stage", Kind: "staging", OwnerID: "failed"}
		switch point {
		case "write", "file_sync", "file_close":
			// Finalize rejects unsealed staged handle before opening a DB transaction.
		case "rename", "directory_sync":
			// Publish opens DB tx, checks existing object, then publish() fails -> tx rolls back with 0 commits.
			f.mock.ExpectBegin()
			f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
				WithArgs(staged.Object.Hash).WillReturnError(sql.ErrNoRows)
			f.mock.ExpectRollback()
		case "transaction_commit":
			// publish() succeeds, DB writes run, then Commit fails with ENOSPC.
			f.mock.ExpectBegin()
			f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
				WithArgs(staged.Object.Hash).WillReturnError(sql.ErrNoRows)
			f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
				WithArgs(staged.Object.Hash).WillReturnError(sql.ErrNoRows)
			f.mock.ExpectExec(`INSERT INTO content_objects VALUES\(\?,\?,'ready',NULL\)`).
				WithArgs(staged.Object.Hash, staged.Object.Size).WillReturnResult(1, 1)
			f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
				WithArgs(staged.Object.Hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(staged.Object.Size, "ready", ""))
			f.mock.ExpectQuery(`SELECT pin_id,owner_kind,owner_id,content_hash FROM object_pins WHERE pin_id=\?`).
				WithArgs(pin.ID).WillReturnError(sql.ErrNoRows)
			f.mock.ExpectExec(`INSERT INTO object_pins VALUES\(\?,\?,\?,\?\)`).
				WithArgs(pin.ID, pin.Kind, pin.OwnerID, staged.Object.Hash).WillReturnResult(1, 1)
			f.mock.ExpectCommit().WillReturnError(syscall.ENOSPC)
		}

		_, publishErr := f.s.Publish(context.Background(), staged, pin)
		Expect(publishErr).To(HaveOccurred())
		if point == "write" || point == "file_sync" || point == "file_close" {
			Expect(errors.Is(stageErr, syscall.ENOSPC)).To(BeTrue())
		} else {
			Expect(stageErr).NotTo(HaveOccurred())
			Expect(errors.Is(publishErr, syscall.ENOSPC)).To(BeTrue())
		}

		armed.Store(false)
		if point == "transaction_commit" || point == "directory_sync" {
			_, err := f.fsys.Lstat(path.Join("/profile/storage/objects", staged.Object.Hash))
			Expect(err).NotTo(HaveOccurred(), "recoverable finalized orphan missing")
		} else {
			_, err := f.fsys.Lstat(path.Join("/profile/storage/objects", staged.RecoveryName))
			Expect(err).NotTo(HaveOccurred(), "recoverable staging missing")
		}
		Expect(f.mock.ExpectationsWereMet()).To(Succeed())
	}
})

var _ = It("TestX17ReopenRejectsDamagedReferencedBytes", Label("unit"), func() {
	f := newMemFoundationFixture()
	object := f.publish("must stay verified", "retained")

	// Corrupt published bytes in memfs -> verifyReferencedObjects (Prepare's readiness gate) must reject.
	Expect(f.fsys.WriteFile(path.Join("/profile/storage/objects", object.Hash), []byte("damaged"), 0600)).To(Succeed())
	f.mock.ExpectQuery(`SELECT content_hash,byte_size,state,coalesce\(gc_token,''\) FROM content_objects`).
		WithArgs("", 64).
		WillReturnRows(sqlmock.NewRows("content_hash", "byte_size", "state", "gc_token").AddRow(object.Hash, object.Size, "ready", ""))
	Expect(f.s.verifyReferencedObjects(context.Background())).To(HaveOccurred())

	// Referenced object in "deleting" state must also fail with ErrDeleting.
	f.mock.ExpectQuery(`SELECT content_hash,byte_size,state,coalesce\(gc_token,''\) FROM content_objects`).
		WithArgs("", 64).
		WillReturnRows(sqlmock.NewRows("content_hash", "byte_size", "state", "gc_token").AddRow(object.Hash, object.Size, "deleting", "tok"))
	Expect(f.s.verifyReferencedObjects(context.Background())).To(MatchError(domain.ErrDeleting))
	Expect(f.mock.ExpectationsWereMet()).To(Succeed())
})

var _ = It("TestX14GCExecutorDoesNotReuseInflightReservation", Label("unit"), func() {
	t := GinkgoT()
	f := newMemFoundationFixture()
	data := "identical bytes published after completed GC"
	object := f.publish(data, "old-staging")

	beforeDelete, releaseDelete := make(chan struct{}), make(chan struct{})
	var deletes atomic.Int32
	f.setObjectsFault(func(point contentstore.Boundary) error {
		if point == contentstore.BeforeDelete && deletes.Add(1) == 1 {
			close(beforeDelete)
			<-releaseDelete
		}
		return nil
	})

	// C1 resumes deleting reservation tok-inflight and blocks at BeforeDelete while holding gcMu.
	f.mock.ExpectBegin()
	f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(object.Hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(object.Size, "deleting", "tok-inflight"))
	f.mock.ExpectCommit()

	first := make(chan error, 1)
	go func() {
		defer GinkgoRecover()
		first <- f.s.Collect(context.Background(), object)
	}()
	awaitBarrier(t, beforeDelete)

	// Prove gcMu is exclusively held by C1 (zero wall-clock wait!).
	Expect(f.s.gcMu.TryLock()).To(BeFalse(), "gcMu must stay exclusively held while C1 is in physical delete")

	// Enqueue C2 while C1 holds gcMu. C1 will finish GC, then C2 enters and sees ErrNotFound.
	expectCollectFinishSQL(f.mock, object.Hash, "tok-inflight")
	f.mock.ExpectBegin()
	f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(object.Hash).WillReturnError(sql.ErrNoRows)
	f.mock.ExpectRollback()

	secondStarted, second := make(chan struct{}), make(chan error, 1)
	go func() {
		defer GinkgoRecover()
		close(secondStarted)
		second <- f.s.Collect(context.Background(), object)
	}()
	awaitBarrier(t, secondStarted)

	close(releaseDelete)
	Expect(awaitResult(t, first)).NotTo(HaveOccurred())
	Expect(awaitResult(t, second)).To(MatchError(domain.ErrNotFound))
	Expect(deletes.Load()).To(Equal(int32(1)))

	// Fresh same-hash publication + verified read succeeds after C1+C2 settle.
	fresh := f.publish(data, "fresh-staging")
	var readID string
	expectAcquireReadPinSQL(f.mock, fresh.Hash, fresh.Size, "active_read", "reader", &readID)
	expectReleasePinSQL(f.mock, sqlmock.AnyArg())
	Expect(f.s.Read(context.Background(), fresh, domain.Pin{ID: "fresh-active-read", Kind: "active_read", OwnerID: "reader"}, func(r io.ReadSeeker) error {
		b, err := io.ReadAll(r)
		Expect(string(b)).To(Equal(data))
		return err
	})).To(Succeed())
	Expect(f.mock.ExpectationsWereMet()).To(Succeed())
})

var _ = It("TestX14GCExecutorReleasesAfterDeleteFailureAndCancellation", Label("unit"), func() {
	t := GinkgoT()
	for _, mode := range []string{"delete_failure", "cancelled_finish"} {
		By(mode)
		f := newMemFoundationFixture()
		object := f.publish("retry after executor interruption", "old-stage")

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		var injected atomic.Bool
		f.setObjectsFault(func(point contentstore.Boundary) error {
			if point == contentstore.BeforeDelete && injected.CompareAndSwap(false, true) {
				if mode == "delete_failure" {
					return syscall.EIO
				}
				cancel()
			}
			return nil
		})

		f.mock.ExpectBegin()
		f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(object.Hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(object.Size, "deleting", "tok-retry"))
		f.mock.ExpectCommit()

		err := f.s.Collect(ctx, object)
		if mode == "delete_failure" {
			Expect(errors.Is(err, syscall.EIO)).To(BeTrue())
		} else {
			Expect(errors.Is(err, context.Canceled)).To(BeTrue())
		}

		// gcMu must be released so a recovery Collect can proceed and complete FinishGC.
		f.mock.ExpectBegin()
		f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(object.Hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(object.Size, "deleting", "tok-retry"))
		f.mock.ExpectCommit()
		expectCollectFinishSQL(f.mock, object.Hash, "tok-retry")

		retried := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			retried <- f.s.Collect(context.Background(), object)
		}()
		Expect(awaitResult(t, retried)).NotTo(HaveOccurred())
		Expect(f.mock.ExpectationsWereMet()).To(Succeed())
	}
})
