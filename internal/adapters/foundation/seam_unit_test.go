package foundation

import (
	"context"
	"database/sql"
	"io"
	"io/fs"
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/contentstore"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

type foundationMemRoot struct {
	fs  *memfs.MemFS
	dir string
}

func (r foundationMemRoot) join(name string) string { return path.Join(r.dir, name) }
func (r foundationMemRoot) Open(name string) (contentstore.RootFile, error) {
	return r.fs.Open(r.join(name))
}
func (r foundationMemRoot) OpenFile(name string, flag int, perm fs.FileMode) (contentstore.RootFile, error) {
	return r.fs.OpenFile(r.join(name), flag, perm)
}
func (r foundationMemRoot) Lstat(name string) (fs.FileInfo, error) { return r.fs.Lstat(r.join(name)) }
func (r foundationMemRoot) Rename(oldname, newname string) error {
	return r.fs.Rename(r.join(oldname), r.join(newname))
}
func (r foundationMemRoot) Remove(name string) error       { return r.fs.Remove(r.join(name)) }
func (r foundationMemRoot) SameFile(a, b fs.FileInfo) bool { return r.fs.SameFile(a, b) }
func (r foundationMemRoot) SyncDir() error                 { return nil }
func (r foundationMemRoot) Close() error                   { return nil }

var _ = Describe("foundation NewFromDB and NewWithStores DI seams", Label("unit"), func() {
	It("composes sqlmock-backed sqlite.Store with memfs-backed contentstore for Publish and Read with zero real DB or disk I/O", func() {
		db, mock, err := sqlmock.New()
		Expect(err).NotTo(HaveOccurred())
		defer db.Close()

		fsys := memfs.New()
		Expect(fsys.MkdirAll("/objects", 0700)).To(Succeed())
		objects, err := contentstore.NewWithRoot(foundationMemRoot{fs: fsys, dir: "/objects"})
		Expect(err).NotTo(HaveOccurred())
		defer objects.Close()

		store := NewFromDB(db, service.Profile{LibraryID: "lib-1", ProfileID: "prof-1"}, objects)
		Expect(store.Store).NotTo(BeNil())
		Expect(store.Objects).To(Equal(objects))

		ctx := context.Background()
		payload := "foundation-seam-bytes"
		staged, err := store.Objects.Stage(ctx, strings.NewReader(payload))
		Expect(err).NotTo(HaveOccurred())
		hash := staged.Object.Hash
		size := staged.Object.Size

		// Publish: checks existing object (not found), publishes in memfs, inserts object & pin.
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
			WithArgs("pin-1").WillReturnError(sql.ErrNoRows)
		mock.ExpectExec(`INSERT INTO object_pins VALUES\(\?,\?,\?,\?\)`).
			WithArgs("pin-1", "import", "owner-1", hash).WillReturnResult(1, 1)
		mock.ExpectCommit()

		published, err := store.Publish(ctx, staged, domain.Pin{ID: "pin-1", Kind: "import", OwnerID: "owner-1"})
		Expect(err).NotTo(HaveOccurred())
		Expect(published).To(Equal(domain.Object{Hash: hash, Size: size, State: "ready"}))

		// Read: acquires transient read pin, streams verified bytes from memfs, releases pin.
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(hash).WillReturnRows(sqlmock.NewRows("byte_size", "state", "gc_token").AddRow(size, "ready", ""))
		mock.ExpectQuery(`SELECT pin_id,owner_kind,owner_id,content_hash FROM object_pins WHERE pin_id=\?`).
			WithArgs(sqlmock.AnyArg()).WillReturnError(sql.ErrNoRows)
		mock.ExpectExec(`INSERT INTO object_pins VALUES\(\?,\?,\?,\?\)`).
			WithArgs(sqlmock.AnyArg(), "read", "reader-1", hash).WillReturnResult(1, 1)
		mock.ExpectCommit()

		mock.ExpectBegin()
		mock.ExpectExec(`DELETE FROM object_pins WHERE pin_id=\?`).
			WithArgs(sqlmock.AnyArg()).WillReturnResult(0, 1)
		mock.ExpectCommit()

		var got string
		Expect(store.Read(ctx, published, domain.Pin{Kind: "read", OwnerID: "reader-1"}, func(r io.ReadSeeker) error {
			raw, readErr := io.ReadAll(r)
			got = string(raw)
			return readErr
		})).To(Succeed())
		Expect(got).To(Equal(payload))
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
