package source

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/security/session"
)

// assertCockpitError compares the native envelope with the published row.
func assertCockpitError(status int, body []byte, code string, branch ...struct {
	status    int
	retryable bool
}) {
	GinkgoHelper()
	var native struct {
		Error struct {
			Code      string
			Retryable *bool
		}
	}
	Expect(json.Unmarshal(body, &native)).To(Succeed())
	Expect(native.Error.Code).To(Equal(code))
	Expect(native.Error.Retryable).NotTo(BeNil())

	raw, err := os.ReadFile("../../../tests/contracts/operation-manifest.json")
	Expect(err).NotTo(HaveOccurred())
	var manifest struct {
		Errors []struct {
			Code      string
			Status    int `json:"http_status"`
			Retryable *bool
			Action    string `json:"action_class"`
		}
	}
	Expect(json.Unmarshal(raw, &manifest)).To(Succeed())
	for _, row := range manifest.Errors {
		if row.Code != code {
			continue
		}
		Expect(row.Retryable).NotTo(BeNil())
		if len(branch) == 0 {
			Expect(status).To(Equal(row.Status))
			Expect(*native.Error.Retryable).To(Equal(*row.Retryable))
			return
		}
		Expect(*row.Retryable).To(BeFalse())
		Expect(row.Action).NotTo(Equal("retry"))
		Expect(status).To(Equal(branch[0].status))
		Expect(*native.Error.Retryable).To(Equal(branch[0].retryable))
		return
	}
	Fail("missing cockpit error " + code)
}

type cockpitErrorBranch = struct {
	status    int
	retryable bool
}

var _ = DescribeTable("Cockpit source verification terminal authority receipts",
	func(err error, code string, branch ...cockpitErrorBranch) {

		status, actualCode := settleClass(err)
		response := errorEnvelope(status, actualCode, settleReason(actualCode))
		assertCockpitError(response.Status, response.Body, code, branch...)
	},
	Label("unit"),

	Entry("missing authentication", session.ErrRequired, "AUTH_REQUIRED"),
	Entry("expired session", session.ErrExpired, "SESSION_EXPIRED"),
	Entry("revoked session", session.ErrRevoked, "SESSION_REVOKED"),

	Entry("target no longer visible", domain.ErrNotFound, "NOT_FOUND"),
	Entry("scope lost", domain.ErrDenied, "FORBIDDEN"),
)

var _ = DescribeTable("Cockpit settled source error writers",
	func(response domain.Response, code string, branch cockpitErrorBranch) {
		assertCockpitError(response.Status, response.Body, code, branch)
	},
	Label("unit"),
	Entry("saved verification invalid referenced text", errorEnvelope(400, "INVALID_REQUEST", "expected_excerpt_ref_not_utf8"), "INVALID_REQUEST", cockpitErrorBranch{400, false}),
	Entry("saved verification recoverable service error", errorEnvelope(503, "SERVICE_RECOVERING", "stage_failure"), "SERVICE_RECOVERING", cockpitErrorBranch{503, false}),
	Entry("saved verification read failure", errorEnvelope(503, "FILE_ACCESS_ERROR", "expectation_read_failed"), "FILE_ACCESS_ERROR", cockpitErrorBranch{503, false}),
	Entry("saved observation missing page", invalidPageEnvelope("missing.html"), "INVALID_REQUEST", cockpitErrorBranch{400, false}),
)

type cockpitCaptureFailureStore struct {
	storage.Store
	tx *cockpitCaptureFailureTx
}

func (s cockpitCaptureFailureStore) Write(_ context.Context, write func(storage.WriteTx) error) error {
	return write(s.tx)
}

type cockpitCaptureFailureTx struct {
	storage.WriteTx
	capture domain.SourceCapture
	reason  string
	key     domain.OperationKey
	saved   domain.Response
}

func (tx *cockpitCaptureFailureTx) SourceCapture(id string) (domain.SourceCapture, error) {
	Expect(id).To(Equal(tx.capture.ID))
	return tx.capture, nil
}

func (tx *cockpitCaptureFailureTx) FinishSourceCapture(id, state, reason string) error {
	Expect(id).To(Equal(tx.capture.ID))
	tx.capture.State, tx.reason = state, reason
	return nil
}

func (tx *cockpitCaptureFailureTx) CompleteOperation(key domain.OperationKey, response domain.Response) error {
	tx.key, tx.saved = key, response
	return nil
}

var _ = It("maps capture ENOSPC to a terminal RESOURCE_EXHAUSTED receipt", Label("unit"), func() {
	capture := domain.SourceCapture{ID: "capture", State: "capturing", PrincipalID: "owner", OperationID: "operation"}
	tx := &cockpitCaptureFailureTx{capture: capture}
	service := &Service{Store: cockpitCaptureFailureStore{tx: tx}}

	response, err := service.failCapture(context.Background(), capture, syscall.ENOSPC)
	Expect(err).NotTo(HaveOccurred())
	Expect(tx.capture.State).To(Equal("failed"))
	Expect(tx.reason).To(Equal("resource_exhausted"))
	Expect(tx.key).To(Equal(domain.OperationKey{PrincipalID: capture.PrincipalID, OperationID: capture.OperationID}))
	Expect(tx.saved).To(Equal(response))
	assertCockpitError(response.Status, response.Body, "RESOURCE_EXHAUSTED", cockpitErrorBranch{503, false})
})

var _ = It("maps settled observation I/O to a non-retryable FILE_ACCESS_ERROR", Label("unit"), func() {
	branch := readFailure(errors.New("controlled source I/O failure"))
	response := errorEnvelope(branch.status, branch.code, branch.reason)
	assertCockpitError(response.Status, response.Body, "FILE_ACCESS_ERROR", cockpitErrorBranch{503, false})
})

var _ = It("preserves the saved source policy fence", Label("unit"), func() {
	response := errorEnvelope(412, "PRECONDITION_FAILED", "config_changed")
	assertCockpitError(response.Status, response.Body, "PRECONDITION_FAILED")
})
