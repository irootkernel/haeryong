package importer_test

import (
	"database/sql"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/foundation"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func authoringCaptureCount(f *fixture) {
	u := url.URL{Scheme: "file", Path: f.dbPath}
	db, e := sql.Open("sqlite", u.String())
	Expect(e).To(Succeed())
	defer db.Close()
	var rows, pins int
	Expect(db.QueryRow("SELECT count(*) FROM authoring_staging").Scan(&rows)).To(Succeed())
	Expect(db.QueryRow("SELECT count(*) FROM object_pins WHERE owner_kind='authoring_capture'").Scan(&pins)).To(Succeed())
	Expect(rows).To(BeZero())
	Expect(pins).To(BeZero())
}

var _ = It("Task01102 AW12 capture cleanup releases failed/saved pins and exclusive restart reclaims interrupted empty/nonempty staging without deleting work", Label("persistence"), func() {
	f := newAuthoringFixture()
	f.write("overview.html", "saved complete bytes")
	r, e := f.submit(key(GinkgoT()))
	Expect(e).To(Succeed())
	d := f.saved(r)
	authoringCaptureCount(f.fixture)
	f.write("unsaved.txt", "still inspectable")
	var abandoned []string
	for _, withBytes := range []bool{false, true} {
		set := key(GinkgoT())
		abandoned = append(abandoned, set)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			if e := tx.CreateContentSet(set, app.EmptyInventorySHA256); e != nil {
				return e
			}
			return tx.BeginAuthoringCapture(set, f.view.WorkID)
		})).To(Succeed())
		if withBytes {
			_, e = f.store.Put(ctx, strings.NewReader("dead service snapshot"), func(tx app.WriteTx, o domain.Object) error {
				if e := tx.AcquirePin(domain.Pin{ID: "authoring:" + set + ":dead.txt", Kind: "authoring_capture", OwnerID: set, Hash: o.Hash}); e != nil {
					return e
				}
				return tx.StageEntry(domain.Entry{ContentSetID: set, Path: "dead.txt", Kind: "file", Hash: o.Hash, Size: o.Size})
			})
			Expect(e).To(Succeed())
		}
	}
	Expect(f.closeStore()).To(Succeed())
	f.store = foundation.New(nil)
	_, closer, e := f.store.Prepare(ctx, f.profile)
	Expect(e).To(Succeed())
	f.closeStore = closer
	authoringCaptureCount(f.fixture)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		for _, set := range abandoned {
			_, _, e := tx.ContentSet(set)
			Expect(e).To(MatchError(domain.ErrNotFound))
		}
		current, e := tx.Draft(d.ID)
		Expect(e).To(Succeed())
		Expect(current.ContentSetID).NotTo(BeEmpty())
		entries, e := tx.Entries(current.ContentSetID, "", 64)
		Expect(e).To(Succeed())
		for _, entry := range entries {
			if entry.Kind == "file" {
				o, e := tx.Object(entry.Hash)
				if e != nil {
					return e
				}
				Expect(o.State).To(Equal("ready"))
			}
		}
		return e
	})).To(Succeed())
	bytes, e := os.ReadFile(filepath.Join(f.view.AbsolutePath, "unsaved.txt"))
	Expect(e).To(Succeed())
	Expect(string(bytes)).To(Equal("still inspectable"))
	// Read the saved object under a real storage pin after startup cleanup.
	var candidate domain.Draft
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; candidate, e = tx.Draft(d.ID); return e })).To(Succeed())
	entries, e := f.store.Entries(ctx, candidate.ContentSetID, "", 64)
	Expect(e).To(Succeed())
	for _, entry := range entries {
		if entry.Kind == "file" {
			var o domain.Object
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; o, e = tx.Object(entry.Hash); return e })).To(Succeed())
			Expect(f.store.Read(ctx, o, domain.Pin{Kind: "authoring_test", OwnerID: d.ID}, func(r io.ReadSeeker) error { _, e := io.ReadAll(r); return e })).To(Succeed())
		}
	}
})
