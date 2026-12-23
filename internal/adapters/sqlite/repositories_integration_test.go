package sqlite

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite repositories and cockpit audit behavior", Label("integration"), func() {
	It("reports real SQLite Health matching profile identity and PRAGMAs", func() {
		f := newRealSQLiteStore()
		health, err := f.store.Health(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(health.Library.ID).To(Equal(f.profile.LibraryID))
		Expect(health.Library.ProfileID).To(Equal(f.profile.ProfileID))
		Expect(health.Library.SchemaRevision).To(Equal(SchemaRevision))
		Expect(health.ForeignKeys).To(Equal(1))
		Expect(health.BusyTimeout).To(Equal(5000))

		// Health rejects databases with broken foreign keys.
		f.exec("PRAGMA foreign_keys=OFF")
		f.exec("INSERT INTO documents(document_id,project_id,title,lifecycle,latest_version_id,revision) VALUES('doc-orphan','missing-proj','Orphan','active',NULL,1)")
		f.exec("PRAGMA foreign_keys=ON")
		_, err = f.store.Health(context.Background())
		Expect(err).To(MatchError("database foreign-key integrity failed"))
	})

	It("persists Receipt reads, ReserveOperation new/replay/conflict, and CompleteOperation guards", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		const opID = "00000000-0000-4000-8000-000000000001"
		key := domain.OperationKey{PrincipalID: f.ownerID, OperationID: opID}
		req := domain.Request{Key: key, Method: "POST", Target: "/api/v1/projects", Body: []byte(`{"name":"A"}`)}
		norm := []byte(`{"v":1}`)
		fp, err := app.Fingerprint(req, norm)
		Expect(err).NotTo(HaveOccurred())

		_, err = f.store.Receipt(ctx, key)
		Expect(err).To(MatchError(domain.ErrNotFound))

		var got domain.Receipt
		var existed bool
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			var e error
			got, existed, e = tx.ReserveOperation(req, func() ([]byte, error) { return norm, nil })
			return e
		})).To(Succeed())
		Expect(existed).To(BeFalse())
		Expect(got.Fingerprint).To(Equal(fp))
		Expect(got.State).To(Equal("accepted"))

		// Identical replay returns existed=true with same fingerprint.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			r, ex, e := tx.ReserveOperation(req, nil)
			Expect(e).NotTo(HaveOccurred())
			Expect(ex).To(BeTrue())
			Expect(r.Fingerprint).To(Equal(fp))
			return nil
		})).To(Succeed())

		// Different body with same operation key conflicts.
		otherReq := req
		otherReq.Body = []byte(`{"name":"B"}`)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, ex, e := tx.ReserveOperation(otherReq, nil)
			Expect(ex).To(BeTrue())
			return e
		})).To(MatchError(domain.ErrConflict))

		// Invalid HTTP status rejected.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CompleteOperation(key, domain.Response{Status: 99})
		})).To(MatchError("invalid recorded HTTP status"))

		// Valid completion persists, replays idempotently, and rejects conflicting response.
		resp := domain.Response{Status: 201, Body: []byte(`{"id":"p1"}`)}
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CompleteOperation(key, resp)
		})).To(Succeed())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CompleteOperation(key, resp)
		})).To(Succeed())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CompleteOperation(key, domain.Response{Status: 500, Body: []byte(`{}`)})
		})).To(MatchError(domain.ErrConflict))

		loaded, err := f.store.Receipt(ctx, key)
		Expect(err).NotTo(HaveOccurred())
		Expect(loaded.State).To(Equal("completed"))
		Expect(loaded.Response.Status).To(Equal(201))
	})

	It("enforces MutateResource preconditions, Events stream_epoch guard, and Document/ContentSet/Entry constraints", func() {
		fixed := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
		f := newRealSQLiteStore(WithClock(seamFakeClock{t: fixed}))
		ctx := context.Background()

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.MutateResource(domain.Resource{Kind: "", ID: "r1"}, 0, "evt")
			return err
		})).To(MatchError("resource/event identity required"))

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			updated, err := tx.MutateResource(domain.Resource{Kind: "project", ID: "p1", Value: []byte(`{"a":1}`)}, 0, "project.created")
			Expect(err).NotTo(HaveOccurred())
			Expect(updated.Revision).To(Equal(int64(1)))
			return nil
		})).To(Succeed())

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.MutateResource(domain.Resource{Kind: "project", ID: "p1", Value: []byte(`{}`)}, 9, "project.updated")
			return err
		})).To(MatchError(domain.ErrPrecondition))

		_, err := f.store.Events(ctx, "wrong-epoch", 0, 10)
		Expect(err).To(MatchError(domain.ErrPrecondition))

		evts, err := f.store.Events(ctx, f.lib.StreamEpoch, 0, 999)
		Expect(err).NotTo(HaveOccurred())
		Expect(evts).To(HaveLen(1))
		Expect(evts[0].Kind).To(Equal("project.created"))

		// Document, ContentSet, and sealed-entry guards against real schema constraints.
		hash := testSHA("entry-obj")
		f.seedObject(hash, 42)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CreateDocument(domain.Document{ID: "d1", ProjectID: f.lib.UnfiledProjectID, LatestVersionID: "v1"})
		})).To(MatchError(domain.ErrTransition))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CreateContentSet("cs1", "not-a-sha256")
		})).To(MatchError("invalid payload digest"))

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.CreateContentSet("cs-real", testSHA("payload"))).To(Succeed())
			Expect(tx.PutEntry(domain.Entry{ContentSetID: "cs-real", Path: "index.html", Kind: "file", Hash: hash, Size: 42})).To(Succeed())
			return tx.SealContentSet("cs-real")
		})).To(Succeed())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutEntry(domain.Entry{ContentSetID: "cs-real", Path: "other.html", Kind: "file", Hash: hash, Size: 42})
		})).To(MatchError(domain.ErrTransition))
	})

	It("enforces PutDurableObject, ReserveGC/FinishGC, SealContentSet, CockpitRequestAudit, and ReferencedObjects pagination", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		hash := testSHA("gc-lifecycle-obj")

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutDurableObject(domain.Object{Hash: "ZZZZ", Size: 10})
		})).To(MatchError("invalid durable object identity"))

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutDurableObject(domain.Object{Hash: hash, Size: 10, State: "ready"})
		})).To(Succeed())

		// Size conflict rejected.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutDurableObject(domain.Object{Hash: hash, Size: 99, State: "ready"})
		})).To(MatchError(domain.ErrConflict))

		// Empty GC token rejected.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.ReserveGC(hash, "")
			return err
		})).To(MatchError("GC reservation token required"))

		// Active capturing copy_set blocks GC.
		f.exec("INSERT INTO copy_sets(set_id,kind,stage,job_id,value) VALUES('cs-cap','backup','capturing',NULL,'{}')")
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.ReserveGC(hash, "gc-1")
			return err
		})).To(MatchError(domain.ErrPinned))
		f.exec("DELETE FROM copy_sets WHERE set_id='cs-cap'")

		// ReserveGC blocks while pinned, succeeds once unpinned, and FinishGC enforces token match.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.AcquirePin(domain.Pin{ID: "pin-1", Kind: "import", OwnerID: "o1", Hash: hash})
		})).To(Succeed())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.ReserveGC(hash, "gc-1")
			return err
		})).To(MatchError(domain.ErrPinned))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ReleasePin("pin-1")
		})).To(Succeed())

		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			res, err := tx.ReserveGC(hash, "gc-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(res).To(Equal(domain.GCReservation{Hash: hash, Token: "gc-1"}))
			return nil
		})).To(Succeed())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutDurableObject(domain.Object{Hash: hash, Size: 10, State: "ready"})
		})).To(MatchError(domain.ErrDeleting))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.FinishGC(domain.GCReservation{Hash: hash, Token: "gc-wrong"})
		})).To(MatchError(domain.ErrConflict))
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.FinishGC(domain.GCReservation{Hash: hash, Token: "gc-1"})
		})).To(Succeed())

		// SealContentSet rejects missing content set and deleting file objects.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SealContentSet("cs-missing")
		})).To(MatchError(domain.ErrNotFound))
		delHash := testSHA("seal-deleting-obj")
		f.seedObject(delHash, 8)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.CreateContentSet("cs-deleting", testSHA("seal-del-payload"))).To(Succeed())
			return tx.PutEntry(domain.Entry{ContentSetID: "cs-deleting", Path: "index.html", Kind: "file", Hash: delHash, Size: 8})
		})).To(Succeed())
		f.exec("UPDATE content_objects SET state='deleting',gc_token='tok-seal' WHERE content_hash=?", delHash)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SealContentSet("cs-deleting")
		})).To(MatchError(domain.ErrDeleting))

		// CockpitRequestAudit inserts and trims expired rows accurately.
		cutoff := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.PutCockpitRequestAudit(domain.CockpitRequestAudit{
				RequestID: "req-old", RecordedAtMS: cutoff.Add(-time.Hour).UnixMilli(), PrincipalID: f.ownerID,
				Method: "GET", OperationName: "health", ContextSource: "local_host",
			})).To(Succeed())
			Expect(tx.PutCockpitRequestAudit(domain.CockpitRequestAudit{
				RequestID: "req-new", RecordedAtMS: cutoff.Add(time.Hour).UnixMilli(), PrincipalID: f.ownerID,
				Method: "GET", OperationName: "health", ContextSource: "local_host",
			})).To(Succeed())
			n, err := tx.TrimCockpitRequestAudit(cutoff, 50)
			Expect(err).NotTo(HaveOccurred())
			Expect(n).To(Equal(int64(1)))
			return nil
		})).To(Succeed())

		// ReferencedObjects returns both the version_entries-referenced object and the object_references object.
		refHash := testSHA("referenced-obj")
		f.seedObject(refHash, 5)
		f.exec("INSERT INTO object_references(owner_kind,owner_id,content_hash) VALUES('version','v1',?)", refHash)
		objs, err := f.store.ReferencedObjects(ctx, "", 0)
		Expect(err).NotTo(HaveOccurred())
		gotHashes := map[string]bool{}
		for _, o := range objs {
			gotHashes[o.Hash] = true
		}
		Expect(gotHashes).To(Equal(map[string]bool{refHash: true, delHash: true}))
	})
})
