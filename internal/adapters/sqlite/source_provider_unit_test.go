package sqlite

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/sqlmock"
)

type captureArg struct {
	got driver.Value
}

func (c *captureArg) Match(v driver.Value) bool {
	c.got = v
	return true
}

var _ = Describe("sqlite source capture recovery, provider transport, and job contracts", Label("unit"), func() {
	It("recoverSourceCaptures completes interrupted captures with 503 SERVICE_RECOVERING retryable=false and cleans capture-read pins", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		key := domain.OperationKey{PrincipalID: "owner-1", OperationID: "op-cap-1"}
		origReq := domain.Request{Key: key, Method: "POST", Target: "/api/v1/sources/capture"}
		recordedResult := &captureArg{}

		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT capture_id FROM source_captures WHERE state='capturing'`).
			WillReturnRows(sqlmock.NewRows("id").AddRow("cap-1"))
		mock.ExpectQuery(`SELECT principal_id,project_id,target_set_id,state,requested_selection,config_revision,permissions_revision,captured_at,operation_id,reason FROM source_captures WHERE capture_id=\?`).
			WithArgs("cap-1").WillReturnRows(sqlmock.NewRows("p", "pr", "ts", "st", "sel", "cr", "prr", "ca", "op", "rsn").
			AddRow("owner-1", "proj-1", "ts-1", "capturing", []byte(`{}`), int64(2), int64(1), "2026-12-08T00:00:00Z", "op-cap-1", ""))
		mock.ExpectQuery(`SELECT request_fingerprint,original_request,normalization_context,state,result FROM operation_receipts WHERE principal_id=\? AND operation_id=\?`).
			WithArgs("owner-1", "op-cap-1").WillReturnRows(sqlmock.NewRows("fp", "orig", "norm", "st", "res").
			AddRow("fp-1", jsonBytes(origReq), []byte(`{}`), "accepted", nil))
		// FinishSourceCapture reads capture again, updates state=failed, and releases source_capture owner pins
		mock.ExpectQuery(`SELECT principal_id,project_id,target_set_id,state,requested_selection,config_revision,permissions_revision,captured_at,operation_id,reason FROM source_captures WHERE capture_id=\?`).
			WithArgs("cap-1").WillReturnRows(sqlmock.NewRows("p", "pr", "ts", "st", "sel", "cr", "prr", "ca", "op", "rsn").
			AddRow("owner-1", "proj-1", "ts-1", "capturing", []byte(`{}`), int64(2), int64(1), "2026-12-08T00:00:00Z", "op-cap-1", ""))
		mock.ExpectExec(`UPDATE source_captures SET state=\?,reason=\? WHERE capture_id=\?`).
			WithArgs("failed", "interrupted_before_commit", "cap-1").WillReturnResult(0, 1)
		mock.ExpectExec(`DELETE FROM object_pins WHERE owner_kind=\? AND owner_id=\?`).
			WithArgs("source_capture", "cap-1").WillReturnResult(0, 1)
		// CompleteOperation reads receipt and updates with status=503, state='failed', body containing SERVICE_RECOVERING
		mock.ExpectQuery(`SELECT request_fingerprint,original_request,normalization_context,state,result FROM operation_receipts WHERE principal_id=\? AND operation_id=\?`).
			WithArgs("owner-1", "op-cap-1").WillReturnRows(sqlmock.NewRows("fp", "orig", "norm", "st", "res").
			AddRow("fp-1", jsonBytes(origReq), []byte(`{}`), "accepted", nil))
		mock.ExpectExec(`UPDATE operation_receipts SET state=\?,original_status=\?,result=\? WHERE principal_id=\? AND operation_id=\?`).
			WithArgs("failed", 503, recordedResult, "owner-1", "op-cap-1").WillReturnResult(0, 1)
		mock.ExpectExec(`DELETE FROM object_pins WHERE owner_kind='source_capture_read'`).WillReturnResult(0, 0)
		mock.ExpectCommit()

		Expect(store.recoverSourceCaptures(ctx)).To(Succeed())
		Expect(mock.ExpectationsWereMet()).To(Succeed())

		rawBytes, ok := recordedResult.got.([]byte)
		Expect(ok).To(BeTrue())
		var resp domain.Response
		Expect(json.Unmarshal(rawBytes, &resp)).To(Succeed())
		Expect(resp.Status).To(Equal(503))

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
		store, mock := newMockStore()
		ctx := context.Background()
		key := domain.OperationKey{PrincipalID: "owner-1", OperationID: "op-done"}
		origReq := domain.Request{Key: key, Method: "POST", Target: "/api/v1/sources/capture"}

		mock.ExpectBegin()
		mock.ExpectQuery(`SELECT capture_id FROM source_captures WHERE state='capturing'`).
			WillReturnRows(sqlmock.NewRows("id").AddRow("cap-2"))
		mock.ExpectQuery(`SELECT principal_id,project_id,target_set_id,state,requested_selection`).
			WithArgs("cap-2").WillReturnRows(sqlmock.NewRows("p", "pr", "ts", "st", "sel", "cr", "prr", "ca", "op", "rsn").
			AddRow("owner-1", "proj-1", "ts-1", "capturing", []byte(`{}`), int64(2), int64(1), "2026-12-08T00:00:00Z", "op-done", ""))
		mock.ExpectQuery(`SELECT request_fingerprint,original_request,normalization_context,state,result FROM operation_receipts`).
			WithArgs("owner-1", "op-done").WillReturnRows(sqlmock.NewRows("fp", "orig", "norm", "st", "res").
			AddRow("fp-2", jsonBytes(origReq), []byte(`{}`), "completed", jsonBytes(domain.Response{Status: 200})))
		mock.ExpectRollback()

		Expect(store.recoverSourceCaptures(ctx)).To(MatchError(domain.ErrReconciliation))
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})

	It("enforces generation and question transport monotonic merge, conflict detection, and object extraction", func() {
		sha1 := strings.Repeat("a", 64)
		sha2 := strings.Repeat("b", 64)
		prompt := &domain.ProviderText{Hash: sha1, Size: 12}

		base := &domain.GenerationTransport{
			Format:          "directory_zip",
			SkillSHA:        sha1,
			SkillVersion:    "v1",
			SkillDiscovered: true,
			Prompt:          prompt,
			References:      []domain.GenerationReference{{ObjectHash: sha2, Size: 34}},
		}
		next := *base
		next.SkillInputAcknowledged = true
		next.PublicFinalSHA = sha2
		next.PublicFinalSize = 99
		next.CapturedAt = "2026-12-08T00:00:00Z"

		merged, conflict := mergeGenerationTransport(base, &next)
		Expect(conflict).To(BeFalse())
		Expect(merged.SkillInputAcknowledged).To(BeTrue())
		Expect(merged.PublicFinalSHA).To(Equal(sha2))
		Expect(merged.CapturedAt).To(Equal("2026-12-08T00:00:00Z"))

		// Conflicting PublicFinalSHA is flagged as conflict
		divergent := *merged
		divergent.PublicFinalSHA = sha1
		_, conflict = mergeGenerationTransport(merged, &divergent)
		Expect(conflict).To(BeTrue())

		// generationTransportObjects extracts prompt + references without fabricating project sources
		objs := generationTransportObjects(base)
		Expect(objs).To(Equal([]domain.ProviderText{
			{Hash: sha1, Size: 12},
			{Hash: sha2, Size: 34},
		}))
		Expect(generationTransportObjects(nil)).To(BeEmpty())

		// questionTransportAdvance enforces monotonic acknowledgement bits and immutable identity
		qOld := &domain.QuestionTransport{QuestionID: "q1", SourceMode: "explanation_only", PromptInputAcknowledged: true}
		qAdvance := &domain.QuestionTransport{QuestionID: "q1", SourceMode: "explanation_only", PromptInputAcknowledged: true, ExplanationInputAcknowledged: true}
		qRegress := &domain.QuestionTransport{QuestionID: "q1", SourceMode: "explanation_only", PromptInputAcknowledged: false}
		qDrifted := &domain.QuestionTransport{QuestionID: "q2", SourceMode: "explanation_only", PromptInputAcknowledged: true}

		Expect(questionTransportAdvance(nil, nil)).To(BeTrue())
		Expect(questionTransportAdvance(qOld, nil)).To(BeFalse())
		Expect(questionTransportAdvance(qOld, qAdvance)).To(BeTrue())
		Expect(questionTransportAdvance(qOld, qRegress)).To(BeFalse())
		Expect(questionTransportAdvance(qOld, qDrifted)).To(BeFalse())
	})

	It("enforces CreateJob kind allowlist and initial state guards before SQL", func() {
		store, mock := newMockStore()
		ctx := context.Background()

		mock.ExpectBegin()
		mock.ExpectCommit()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.CreateJob(domain.Job{ID: "j-bad", Kind: "future_kind"})).To(MatchError("local job kind not implemented"))
			Expect(tx.CreateJob(domain.Job{ID: "j-run", Kind: "import", State: "running"})).To(MatchError(domain.ErrTransition))
			Expect(tx.CreateJob(domain.Job{ID: "j-can", Kind: "import", CancelRequested: true})).To(MatchError(domain.ErrTransition))
			return nil
		})).To(Succeed())

		Expect(terminal("completed")).To(BeTrue())
		Expect(terminal("failed")).To(BeTrue())
		Expect(terminal("cancelled")).To(BeTrue())
		Expect(terminal("queued")).To(BeFalse())
		Expect(terminal("running")).To(BeFalse())
		Expect(mock.ExpectationsWereMet()).To(Succeed())
	})
})
