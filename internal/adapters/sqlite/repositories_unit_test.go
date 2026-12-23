package sqlite

import (
	"context"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("sqlite repository helpers and driver-fault propagation", Label("unit"), func() {
	It("enforces pure helper bounds for batch, nullable, and receiptState", func() {
		Expect(batch(0)).To(Equal(256))
		Expect(batch(-5)).To(Equal(256))
		Expect(batch(257)).To(Equal(256))
		Expect(batch(64)).To(Equal(64))
		Expect(nullable("")).To(BeNil())
		Expect(nullable("abc")).To(Equal("abc"))
		Expect(receiptState(200)).To(Equal("completed"))
		Expect(receiptState(399)).To(Equal("completed"))
		Expect(receiptState(400)).To(Equal("failed"))
		Expect(receiptState(503)).To(Equal("failed"))
	})

	It("propagates SQL driver query errors from ReferencedObjects", func() {
		store, mock := newMockStore()
		boom := errors.New("db busy")
		mock.ExpectQuery(`SELECT content_hash,byte_size,state,coalesce\(gc_token,''\) FROM content_objects`).
			WillReturnError(boom)
		_, err := store.ReferencedObjects(context.Background(), "", 0)
		Expect(err).To(MatchError(boom))
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
