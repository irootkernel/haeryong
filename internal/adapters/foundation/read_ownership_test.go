package foundation

import (
	"context"
	"io"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = It("TestReadNeverReleasesPreexistingOwnerPin", Label("unit"), func() {
	f := newMemFoundationFixture()
	object := f.publish("backup stays pinned after a transient read", "stage")
	backup := domain.Pin{ID: "durable-backup", Kind: "backup", OwnerID: "backup", Hash: object.Hash}

	// Read must allocate its own unique pin ID (never reusing backup.ID) and release only that ID.
	var transientPinID string
	expectAcquireReadPinSQL(f.mock, object.Hash, object.Size, "backup", "backup", &transientPinID)
	f.mock.ExpectBegin()
	var releasedPinID string
	f.mock.ExpectExec(`DELETE FROM object_pins WHERE pin_id=\?`).
		WithArgs(captureStringArg{dst: &releasedPinID}).WillReturnResult(0, 1)
	f.mock.ExpectCommit()

	Expect(f.s.Read(context.Background(), object, backup, func(io.ReadSeeker) error { return nil })).To(Succeed())
	Expect(transientPinID).NotTo(BeEmpty())
	Expect(transientPinID).NotTo(Equal(backup.ID))
	Expect(releasedPinID).To(Equal(transientPinID))

	// Durable backup pin remains, so Collect refuses with ErrPinned.
	expectCollectPinnedSQL(f.mock, object.Hash, object.Size, 1, 0, 0)
	Expect(f.s.Collect(context.Background(), object)).To(MatchError(domain.ErrPinned))
	Expect(f.mock.ExpectationsWereMet()).To(Succeed())
})

var _ = It("TestOverlappingReadsWithSameDescriptorRemainIndependentlyPinned", Label("unit"), func() {
	t := GinkgoT()
	f := newMemFoundationFixture()
	object := f.publish("two simultaneous readers have distinct lifetimes", "stage")
	descriptor := domain.Pin{ID: "same-descriptor", Kind: "active_read", OwnerID: "reader"}

	enteredA, enteredB := make(chan struct{}), make(chan struct{})
	releaseA, releaseB := make(chan struct{}), make(chan struct{})
	doneA, doneB := make(chan error, 1), make(chan error, 1)

	var pinA, pinB string
	expectAcquireReadPinSQL(f.mock, object.Hash, object.Size, "active_read", "reader", &pinA)
	go func() {
		defer GinkgoRecover()
		doneA <- f.s.Read(context.Background(), object, descriptor, func(io.ReadSeeker) error {
			close(enteredA)
			<-releaseA
			return nil
		})
	}()
	awaitBarrier(t, enteredA)

	expectAcquireReadPinSQL(f.mock, object.Hash, object.Size, "active_read", "reader", &pinB)
	go func() {
		defer GinkgoRecover()
		doneB <- f.s.Read(context.Background(), object, descriptor, func(io.ReadSeeker) error {
			close(enteredB)
			<-releaseB
			return nil
		})
	}()
	awaitBarrier(t, enteredB)

	Expect(pinA).NotTo(BeEmpty())
	Expect(pinB).NotTo(BeEmpty())
	Expect(pinA).NotTo(Equal(pinB))
	Expect(pinA).NotTo(Equal(descriptor.ID))
	Expect(pinB).NotTo(Equal(descriptor.ID))

	// First reader exits -> releases only pinA; pinB still protects object from Collect.
	expectReleasePinSQL(f.mock, pinA)
	close(releaseA)
	Expect(awaitResult(t, doneA)).NotTo(HaveOccurred())

	expectCollectPinnedSQL(f.mock, object.Hash, object.Size, 1, 0, 0)
	Expect(f.s.Collect(context.Background(), object)).To(MatchError(domain.ErrPinned))

	// Second reader exits -> releases pinB; now unpinned Collect completes GC.
	expectReleasePinSQL(f.mock, pinB)
	close(releaseB)
	Expect(awaitResult(t, doneB)).NotTo(HaveOccurred())

	f.mock.ExpectBegin()
	f.mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
		WithArgs(object.Hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(object.Size, "deleting", "tok-final"))
	f.mock.ExpectCommit()
	expectCollectFinishSQL(f.mock, object.Hash, "tok-final")
	Expect(f.s.Collect(context.Background(), object)).To(Succeed())
	Expect(f.mock.ExpectationsWereMet()).To(Succeed())
})
