package configuration_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpconfig "haeryong.local/haeryong/internal/adapters/http/configuration"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/retention"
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

type cockpitConfigurationError struct {
	storage.Store
	cause error
}

func (s cockpitConfigurationError) Write(context.Context, func(storage.WriteTx) error) error {
	return s.cause
}

var _ = DescribeTable("Cockpit configuration error mapping",
	func(err error, code string, branch ...cockpitErrorBranch) {

		w := httptest.NewRecorder()
		h := httpconfig.New(appconfig.New(cockpitConfigurationError{cause: err}, nil, nil))
		r := httptest.NewRequest("GET", "/api/v1/configuration", nil)
		if err != session.ErrRequired {
			r.Header.Set("Authorization", "Bearer controlled")
		}
		h.ServeHTTP(w, r)
		assertCockpitError(w.Code, w.Body.Bytes(), code, branch...)
		Expect(w.Body.String()).To(ContainSubstring(`"data":null`))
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
	Entry("missing input precondition", retention.ErrIdempotencyRequired, "PRECONDITION_REQUIRED", cockpitErrorBranch{428, false}),

	Entry("configuration plan stale", appconfig.ErrStalePlan, "STALE_PLAN"),
	Entry("invalid configuration value", &appconfig.Error{Field: "setting"}, "INVALID_REQUEST", cockpitErrorBranch{400, false}),
	Entry("invalid retention policy", retention.ErrInvalidRetention, "INVALID_REQUEST", cockpitErrorBranch{400, false}),
)
