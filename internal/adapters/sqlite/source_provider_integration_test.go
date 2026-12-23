package sqlite

import (
	"context"
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite source capture recovery and job creation guards on real SQLite", Label("integration"), func() {
	It("recoverSourceCaptures completes interrupted captures with 503 SERVICE_RECOVERING retryable=false and cleans capture-read pins", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		key := domain.OperationKey{PrincipalID: f.ownerID, OperationID: "op-cap-1"}
		origReq := domain.Request{Key: key, Method: "POST", Target: "/api/v1/sources/capture"}
		hash := testSHA("cap-obj")
		f.seedObject(hash, 12)
		f.exec("INSERT INTO captured_target_sets(target_set_id,project_id,requested_selection,targets_json,captured_at) VALUES('ts-1',?,?,'[]','2026-12-08T00:00:00Z')", f.lib.UnfiledProjectID, []byte("{}"))
		f.exec("INSERT INTO operation_receipts(principal_id,operation_id,request_fingerprint,original_request,normalization_context,state,original_status,result) VALUES(?,?,'fp-1',?,?,'accepted',NULL,NULL)", f.ownerID, "op-cap-1", jsonBytes(origReq), []byte("{}"))
		f.exec("INSERT INTO source_captures(capture_id,principal_id,project_id,target_set_id,state,requested_selection,config_revision,permissions_revision,captured_at,operation_id,reason) VALUES('cap-1',?,?,'ts-1','capturing',?,1,1,'2026-12-08T00:00:00Z','op-cap-1','')", f.ownerID, f.lib.UnfiledProjectID, []byte("{}"))
		f.exec("INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES('p-cap','source_capture','cap-1',?)", hash)
		f.exec("INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES('p-read','source_capture_read','read-1',?)", hash)

		Expect(f.store.recoverSourceCaptures(ctx)).To(Succeed())

		var state, reason string
		Expect(f.db.QueryRowContext(ctx, "SELECT state,reason FROM source_captures WHERE capture_id='cap-1'").Scan(&state, &reason)).To(Succeed())
		Expect(state).To(Equal("failed"))
		Expect(reason).To(Equal("interrupted_before_commit"))

		var pinCount int
		Expect(f.db.QueryRowContext(ctx, "SELECT count(*) FROM object_pins WHERE owner_kind IN ('source_capture','source_capture_read')").Scan(&pinCount)).To(Succeed())
		Expect(pinCount).To(Equal(0))

		var rawResult []byte
		var origStatus int
		Expect(f.db.QueryRowContext(ctx, "SELECT original_status,result FROM operation_receipts WHERE principal_id=? AND operation_id='op-cap-1'", f.ownerID).Scan(&origStatus, &rawResult)).To(Succeed())
		Expect(origStatus).To(Equal(503))
		var resp domain.Response
		Expect(json.Unmarshal(rawResult, &resp)).To(Succeed())
		var payload struct {
			Error struct {
				Code      string            `json:"code"`
				Retryable bool              `json:"retryable"`
				Details   map[string]string `json:"details"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(resp.Body, &payload)).To(Succeed())
		Expect(payload.Error.Code).To(Equal("SERVICE_RECOVERING"))
		Expect(payload.Error.Retryable).To(BeFalse())
		Expect(payload.Error.Details["reason"]).To(Equal("interrupted_before_commit"))
	})

	It("recoverSourceCaptures returns ErrReconciliation if receipt is not in accepted state", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		key := domain.OperationKey{PrincipalID: f.ownerID, OperationID: "op-done"}
		origReq := domain.Request{Key: key, Method: "POST", Target: "/api/v1/sources/capture"}
		f.exec("INSERT INTO captured_target_sets(target_set_id,project_id,requested_selection,targets_json,captured_at) VALUES('ts-2',?,?,'[]','2026-12-08T00:00:00Z')", f.lib.UnfiledProjectID, []byte("{}"))
		f.exec("INSERT INTO operation_receipts(principal_id,operation_id,request_fingerprint,original_request,normalization_context,state,original_status,result) VALUES(?,?,'fp-2',?,?,'completed',200,?)", f.ownerID, "op-done", jsonBytes(origReq), []byte("{}"), jsonBytes(domain.Response{Status: 200}))
		f.exec("INSERT INTO source_captures(capture_id,principal_id,project_id,target_set_id,state,requested_selection,config_revision,permissions_revision,captured_at,operation_id,reason) VALUES('cap-2',?,?,'ts-2','capturing',?,1,1,'2026-12-08T00:00:00Z','op-done','')", f.ownerID, f.lib.UnfiledProjectID, []byte("{}"))

		Expect(f.store.recoverSourceCaptures(ctx)).To(MatchError(domain.ErrReconciliation))
	})

	It("enforces CreateJob kind allowlist and initial state guards", func() {
		f := newRealSQLiteStore()
		ctx := context.Background()
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.CreateJob(domain.Job{ID: "j-bad", Kind: "future_kind"})).To(MatchError("local job kind not implemented"))
			Expect(tx.CreateJob(domain.Job{ID: "j-run", Kind: "import", State: "running"})).To(MatchError(domain.ErrTransition))
			Expect(tx.CreateJob(domain.Job{ID: "j-can", Kind: "import", CancelRequested: true})).To(MatchError(domain.ErrTransition))
			return nil
		})).To(Succeed())
	})
})
