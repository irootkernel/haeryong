package foundation

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func openRealFoundationStore() (*Store, service.Profile) {
	GinkgoHelper()
	dataDir := filepath.Join(GinkgoT().TempDir(), "library")
	Expect(os.MkdirAll(filepath.Join(dataDir, "storage"), 0o700)).To(Succeed())
	libID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	profID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	prof := service.Profile{
		Format:       2,
		ProfileID:    profID,
		LibraryID:    libID,
		DataDir:      dataDir,
		StorageState: "pending",
	}

	store := New(nil)
	state, closer, err := store.Prepare(context.Background(), prof)
	Expect(err).NotTo(HaveOccurred())
	Expect(state.Ready).To(BeTrue())
	DeferCleanup(func() { _ = closer() })
	prof.StorageState = "ready"
	return store, prof
}

var _ = Describe("foundation real local SQLite and TempDir round-trips", Label("integration"), func() {
	It("publishes, reads with transient pins, protects preexisting backup pins, and garbage-collects unpinned objects", func() {
		store, _ := openRealFoundationStore()
		ctx := context.Background()

		payload := "real foundation integration payload"
		staged, err := store.Objects.Stage(ctx, strings.NewReader(payload))
		Expect(err).NotTo(HaveOccurred())

		obj, err := store.Publish(ctx, staged, domain.Pin{ID: "durable-backup", Kind: "backup", OwnerID: "backup"})
		Expect(err).NotTo(HaveOccurred())
		Expect(obj.State).To(Equal("ready"))

		// Transient read must not release the preexisting durable backup pin.
		var readBack string
		Expect(store.Read(ctx, obj, domain.Pin{ID: "durable-backup", Kind: "backup", OwnerID: "backup", Hash: obj.Hash}, func(r io.ReadSeeker) error {
			raw, e := io.ReadAll(r)
			readBack = string(raw)
			return e
		})).To(Succeed())
		Expect(readBack).To(Equal(payload))

		// Durable pin blocks GC.
		Expect(store.Collect(ctx, obj)).To(MatchError(domain.ErrPinned))

		// Releasing the durable pin allows GC to remove metadata and object bytes.
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ReleasePin("durable-backup")
		})).To(Succeed())
		Expect(store.Collect(ctx, obj)).To(Succeed())
	})

	It("rolls back READY metadata when Put callback fails", func() {
		store, _ := openRealFoundationStore()
		ctx := context.Background()
		const payload = "rollback-put-bytes"
		expectedHash := testSHA256(payload)

		obj, err := store.Put(ctx, strings.NewReader(payload), func(app.WriteTx, domain.Object) error {
			return domain.ErrConflict
		})
		Expect(err).To(MatchError(domain.ErrConflict))
		Expect(obj.Hash).To(BeEmpty())

		// Verify no READY metadata row was committed for the rolled-back Put.
		err = store.Write(ctx, func(tx app.WriteTx) error {
			_, getErr := tx.Object(expectedHash)
			return getErr
		})
		Expect(errors.Is(err, domain.ErrNotFound)).To(BeTrue())
	})
})
