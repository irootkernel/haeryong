package scans

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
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

	raw, err := os.ReadFile("../../../../tests/contracts/operation-manifest.json")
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

var _ = DescribeTable("Cockpit scan error mapping",
	func(err error, code string, branch ...cockpitErrorBranch) {
		w := httptest.NewRecorder()
		fail(w, httptest.NewRequest("POST", "/api/v1/scans", nil), err)
		assertCockpitError(w.Code, w.Body.Bytes(), code, branch...)
	},
	Label("unit"),

	Entry("missing authentication", session.ErrRequired, "AUTH_REQUIRED"),
	Entry("expired session", session.ErrExpired, "SESSION_EXPIRED"),
	Entry("revoked session", session.ErrRevoked, "SESSION_REVOKED"),

	Entry("invalid request", session.ErrInvalid, "INVALID_REQUEST", cockpitErrorBranch{400, false}),
	Entry("scope denied", domain.ErrDenied, "FORBIDDEN"),
	Entry("target absent", domain.ErrNotFound, "NOT_FOUND"),
	Entry("stale validator", domain.ErrPrecondition, "PRECONDITION_FAILED"),
	Entry("operation conflict", domain.ErrConflict, "OPERATION_CONFLICT"),
	Entry("operation needs reconciliation", domain.ErrReconciliation, "OPERATION_RECONCILIATION_REQUIRED"),
	Entry("infrastructure unavailable", errors.New("controlled failure"), "SERVICE_RECOVERING", cockpitErrorBranch{503, true}),
	Entry("missing input precondition", session.ErrMissing, "PRECONDITION_REQUIRED", cockpitErrorBranch{428, false}),

	Entry("origin rejected", session.ErrOrigin, "ORIGIN_REJECTED", cockpitErrorBranch{403, false}),
	Entry("rate limited", session.ErrLimited, "RATE_LIMITED"),
	Entry("missing header", missingHeader("If-Match"), "PRECONDITION_REQUIRED", cockpitErrorBranch{428, false}),
	Entry("unavailable scan feature", domain.ErrFeatureNotReady, "FEATURE_NOT_READY"),
	Entry("transition rejected", domain.ErrTransition, "INVALID_TRANSITION"),
	Entry("typed finding transition", &domain.FindingActionError{Status: 409, Code: "INVALID_TRANSITION"}, "INVALID_TRANSITION"),
	Entry("typed finding conflict", &domain.FindingActionError{Status: 409, Code: "OPERATION_CONFLICT"}, "OPERATION_CONFLICT"),
	Entry("typed finding version conflict", &domain.FindingActionError{Status: 409, Code: "VERSION_CONFLICT"}, "VERSION_CONFLICT"),
	Entry("typed finding precondition", &domain.FindingActionError{Status: 428, Code: "PRECONDITION_REQUIRED"}, "PRECONDITION_REQUIRED", cockpitErrorBranch{428, false}),
)
