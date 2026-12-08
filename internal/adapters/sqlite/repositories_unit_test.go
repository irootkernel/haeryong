package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

var _ = Describe("sqlite repositories and cockpit audit contracts", Label("unit"), func() {
	const validHash = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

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

	It("maps Receipt reads, ReserveOperation new/replay/conflict, and CompleteOperation guards", func() {
		store, mock := newMockStore()
		ctx := context.Background()
		const opID = "00000000-0000-4000-8000-000000000001"
		key := domain.OperationKey{PrincipalID: "owner-1", OperationID: opID}
		req := domain.Request{Key: key, Method: "POST", Target: "/api/v1/projects", Body: []byte(`{"name":"A"}`)}
		norm := []byte(`{"v":1}`)
		fp, err := app.Fingerprint(req, norm)
		Expect(err).NotTo(HaveOccurred())

		// Store.Receipt not found
		mock.ExpectQuery(`SELECT request_fingerprint,original_request,normalization_context,state,result FROM operation_receipts`).
			WithArgs("owner-1", opID).WillReturnError(sql.ErrNoRows)
		_, err = store.Receipt(ctx, key)
		Expect(err).To(MatchError(domain.ErrNotFound))

		// ReserveOperation: new reservation
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT request_fingerprint,original_request,normalization_context,state,result FROM operation_receipts`).
			WithArgs("owner-1", opID).WillReturnError(sql.ErrNoRows)
		mock.ExpectExec(`INSERT INTO operation_receipts VALUES`).
			WithArgs("owner-1", opID, fp, sqlmock.AnyArg(), norm).WillReturnResult(1, 1)
		mock.ExpectCommit()

		var got domain.Receipt
		var existed bool
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			var e error
			got, existed, e = tx.ReserveOperation(req, func() ([]byte, error) { return norm, nil })
			return e
		})).To(Succeed())
		Expect(existed).To(BeFalse())
		Expect(got.Fingerprint).To(Equal(fp))
		Expect(got.State).To(Equal("accepted"))

		// ReserveOperation: identical replay vs fingerprint conflict
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT request_fingerprint,original_request,normalization_context,state,result FROM operation_receipts`).
			WithArgs("owner-1", opID).
			WillReturnRows(sqlmock.NewRows("fp", "orig", "norm", "state", "res").AddRow(fp, jsonBytes(req), norm, "accepted", nil))
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			_, ex, e := tx.ReserveOperation(req, nil)
			Expect(ex).To(BeTrue())
			return e
		})).To(Succeed())

		otherReq := req
		otherReq.Body = []byte(`{"name":"B"}`)
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT request_fingerprint,original_request,normalization_context,state,result FROM operation_receipts`).
			WithArgs("owner-1", opID).
			WillReturnRows(sqlmock.NewRows("fp", "orig", "norm", "state", "res").AddRow(fp, jsonBytes(req), norm, "accepted", nil))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			_, ex, e := tx.ReserveOperation(otherReq, nil)
			Expect(ex).To(BeTrue())
			return e
		})).To(MatchError(domain.ErrConflict))

		// CompleteOperation: rejects out-of-range status before SQL, accepts 200, detects conflict
		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CompleteOperation(key, domain.Response{Status: 99})
		})).To(MatchError("invalid recorded HTTP status"))

		resp := domain.Response{Status: 201, Body: []byte(`{"id":"p1"}`)}
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT request_fingerprint,original_request,normalization_context,state,result FROM operation_receipts`).
			WithArgs("owner-1", opID).
			WillReturnRows(sqlmock.NewRows("fp", "orig", "norm", "state", "res").AddRow(fp, jsonBytes(req), norm, "accepted", nil))
		mock.ExpectExec(`UPDATE operation_receipts SET state=\?,original_status=\?,result=\? WHERE principal_id=\? AND operation_id=\?`).
			WithArgs("completed", 201, jsonBytes(resp), "owner-1", opID).WillReturnResult(0, 1)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CompleteOperation(key, resp)
		})).To(Succeed())

		// CompleteOperation idempotent vs conflict on already-completed receipt
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT request_fingerprint,original_request,normalization_context,state,result FROM operation_receipts`).
			WithArgs("owner-1", opID).
			WillReturnRows(sqlmock.NewRows("fp", "orig", "norm", "state", "res").AddRow(fp, jsonBytes(req), norm, "completed", jsonBytes(resp)))
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CompleteOperation(key, resp)
		})).To(Succeed())

		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT request_fingerprint,original_request,normalization_context,state,result FROM operation_receipts`).
			WithArgs("owner-1", opID).
			WillReturnRows(sqlmock.NewRows("fp", "orig", "norm", "state", "res").AddRow(fp, jsonBytes(req), norm, "completed", jsonBytes(resp)))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CompleteOperation(key, domain.Response{Status: 500, Body: []byte(`{}`)})
		})).To(MatchError(domain.ErrConflict))

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("enforces MutateResource preconditions, Events stream_epoch guard, and CreateDocument/ContentSet/PutEntry checks", func() {
		fixed := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
		store, mock := newMockStore(WithClock(seamFakeClock{t: fixed}))
		ctx := context.Background()

		// Empty resource/event identity fails before SQL
		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.MutateResource(domain.Resource{Kind: "", ID: "r1"}, 0, "evt")
			return err
		})).To(MatchError("resource/event identity required"))

		// Precondition mismatch
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT revision,value FROM resource_revisions WHERE resource_kind=\? AND resource_id=\?`).
			WithArgs("project", "p1").WillReturnRows(sqlmock.NewRows("rev", "val").AddRow(int64(2), []byte(`{}`)))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.MutateResource(domain.Resource{Kind: "project", ID: "p1", Value: []byte(`{}`)}, 1, "project.updated")
			return err
		})).To(MatchError(domain.ErrPrecondition))

		// Successful MutateResource upserts and appends event with deterministic clock
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT revision,value FROM resource_revisions WHERE resource_kind=\? AND resource_id=\?`).
			WithArgs("project", "p1").WillReturnError(sql.ErrNoRows)
		mock.ExpectExec(`INSERT INTO resource_revisions VALUES`).
			WithArgs("project", "p1", int64(1), []byte(`{"a":1}`)).WillReturnResult(1, 1)
		mock.ExpectExec(`INSERT INTO events\(stream_epoch,resource_kind,resource_id,kind,revision,body,created_at\)`).
			WithArgs("project", "p1", "project.created", int64(1), sqlmock.AnyArg(), fixed.Format(time.RFC3339Nano)).WillReturnResult(1, 1)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			updated, err := tx.MutateResource(domain.Resource{Kind: "project", ID: "p1", Value: []byte(`{"a":1}`)}, 0, "project.created")
			Expect(err).NotTo(HaveOccurred())
			Expect(updated.Revision).To(Equal(int64(1)))
			return nil
		})).To(Succeed())

		// Events rejects wrong epoch and clamps limit on match
		mock.ExpectQuery(`SELECT stream_epoch FROM libraries`).WillReturnRows(sqlmock.NewRows("e").AddRow("epoch-2"))
		_, err := store.Events(ctx, "epoch-1", 0, 10)
		Expect(err).To(MatchError(domain.ErrPrecondition))

		mock.ExpectQuery(`SELECT stream_epoch FROM libraries`).WillReturnRows(sqlmock.NewRows("e").AddRow("epoch-2"))
		mock.ExpectQuery(`SELECT stream_epoch,sequence,resource_kind,resource_id,kind,revision,body FROM events`).
			WithArgs("epoch-2", int64(5), 256).
			WillReturnRows(sqlmock.NewRows("se", "seq", "rk", "rid", "kind", "rev", "body").
				AddRow("epoch-2", int64(6), "project", "p1", "project.updated", int64(2), []byte(`{}`)))
		evts, err := store.Events(ctx, "epoch-2", 5, 999)
		Expect(err).NotTo(HaveOccurred())
		Expect(evts).To(HaveLen(1))
		Expect(evts[0].Sequence).To(Equal(int64(6)))

		// CreateDocument rejects pre-set LatestVersionID; CreateContentSet rejects bad digest; PutEntry rejects sealed set
		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CreateDocument(domain.Document{ID: "d1", ProjectID: "p1", LatestVersionID: "v1"})
		})).To(MatchError(domain.ErrTransition))

		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CreateContentSet("cs1", "not-a-sha256")
		})).To(MatchError("invalid payload digest"))

		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT sealed FROM content_sets WHERE content_set_id=\?`).
			WithArgs("cs1").WillReturnRows(sqlmock.NewRows("sealed").AddRow(true))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutEntry(domain.Entry{ContentSetID: "cs1", Path: "index.html", Kind: "file", Hash: validHash})
		})).To(MatchError(domain.ErrTransition))

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("enforces PutDurableObject, AcquirePin, Adopt, ReserveGC, FinishGC, SealContentSet, and CockpitRequestAudit contracts", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		// PutDurableObject rejects invalid hash or negative size before SQL
		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutDurableObject(domain.Object{Hash: strings.Repeat("Z", 64), Size: 10})
		})).To(MatchError("invalid durable object identity"))

		// PutDurableObject rejects deleting or size conflict
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(validHash).WillReturnRows(sqlmock.NewRows("sz", "st", "tok").AddRow(int64(10), "deleting", "tok-1"))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutDurableObject(domain.Object{Hash: validHash, Size: 10})
		})).To(MatchError(domain.ErrDeleting))

		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(validHash).WillReturnRows(sqlmock.NewRows("sz", "st", "tok").AddRow(int64(10), "ready", ""))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.PutDurableObject(domain.Object{Hash: validHash, Size: 99})
		})).To(MatchError(domain.ErrConflict))

		// ReserveGC: blocks on empty token, active capturing copy_set, live pins/refs, and succeeds when unpinned
		mock.ExpectBegin()
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.ReserveGC(validHash, "")
			return err
		})).To(MatchError("GC reservation token required"))

		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(validHash).WillReturnRows(sqlmock.NewRows("sz", "st", "tok").AddRow(int64(10), "ready", ""))
		mock.ExpectQuery(`SELECT count\(\*\) FROM copy_sets WHERE stage='capturing'`).
			WillReturnRows(sqlmock.NewRows("c").AddRow(1))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.ReserveGC(validHash, "gc-1")
			return err
		})).To(MatchError(domain.ErrPinned))

		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT byte_size,state,coalesce\(gc_token,''\) FROM content_objects WHERE content_hash=\?`).
			WithArgs(validHash).WillReturnRows(sqlmock.NewRows("sz", "st", "tok").AddRow(int64(10), "ready", ""))
		mock.ExpectQuery(`SELECT count\(\*\) FROM copy_sets WHERE stage='capturing'`).
			WillReturnRows(sqlmock.NewRows("c").AddRow(0))
		mock.ExpectQuery(`SELECT \(SELECT count\(\*\) FROM object_pins`).
			WithArgs(validHash, validHash, validHash, validHash, validHash, validHash, validHash).
			WillReturnRows(sqlmock.NewRows("p", "r", "o").AddRow(0, 0, 0))
		mock.ExpectExec(`UPDATE content_objects SET state='deleting',gc_token=\? WHERE content_hash=\?`).
			WithArgs("gc-1", validHash).WillReturnResult(0, 1)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			res, err := tx.ReserveGC(validHash, "gc-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(res).To(Equal(domain.GCReservation{Hash: validHash, Token: "gc-1"}))
			return nil
		})).To(Succeed())

		// FinishGC rejects mismatched token and deletes on matching token
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT gc_token FROM content_objects WHERE content_hash=\? AND state='deleting'`).
			WithArgs(validHash).WillReturnRows(sqlmock.NewRows("tok").AddRow("gc-other"))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.FinishGC(domain.GCReservation{Hash: validHash, Token: "gc-1"})
		})).To(MatchError(domain.ErrConflict))

		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT gc_token FROM content_objects WHERE content_hash=\? AND state='deleting'`).
			WithArgs(validHash).WillReturnRows(sqlmock.NewRows("tok").AddRow("gc-1"))
		mock.ExpectExec(`DELETE FROM content_objects WHERE content_hash=\?`).WithArgs(validHash).WillReturnResult(0, 1)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.FinishGC(domain.GCReservation{Hash: validHash, Token: "gc-1"})
		})).To(Succeed())

		// SealContentSet rejects unavailable file objects and missing content sets
		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT count\(\*\) FROM version_entries e LEFT JOIN content_objects o`).
			WithArgs("cs-1").WillReturnRows(sqlmock.NewRows("c").AddRow(1))
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SealContentSet("cs-1")
		})).To(MatchError(domain.ErrDeleting))

		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT count\(\*\) FROM version_entries e LEFT JOIN content_objects o`).
			WithArgs("cs-missing").WillReturnRows(sqlmock.NewRows("c").AddRow(0))
		mock.ExpectExec(`UPDATE content_sets SET sealed=1 WHERE content_set_id=\?`).
			WithArgs("cs-missing").WillReturnResult(0, 0)
		mock.ExpectRollback()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SealContentSet("cs-missing")
		})).To(MatchError(domain.ErrNotFound))

		// CockpitRequestAudit put and trim
		cutoff := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
		mock.ExpectBegin()
		mock.ExpectExec(`INSERT INTO cockpit_request_audit`).WillReturnResult(1, 1)
		mock.ExpectExec(`DELETE FROM cockpit_request_audit WHERE request_id IN`).
			WithArgs(cutoff.UnixMilli(), 50).WillReturnResult(0, 3)
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			if err := tx.PutCockpitRequestAudit(domain.CockpitRequestAudit{
				RequestID: "req-1", RecordedAtMS: 1000, PrincipalID: "owner-1",
				Method: "GET", OperationName: "health", ContextSource: "local_host",
			}); err != nil {
				return err
			}
			n, err := tx.TrimCockpitRequestAudit(cutoff, 50)
			Expect(err).NotTo(HaveOccurred())
			Expect(n).To(Equal(int64(3)))
			return nil
		})).To(Succeed())

		// ReferencedObjects pagination error propagation
		mock.ExpectQuery(`SELECT content_hash,byte_size,state,coalesce\(gc_token,''\) FROM content_objects`).
			WithArgs("", 256).WillReturnError(errors.New("db busy"))
		_, err := store.ReferencedObjects(ctx, "", 0)
		Expect(err).To(MatchError("db busy"))

		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
