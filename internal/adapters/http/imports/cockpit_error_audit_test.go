package imports

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/questions"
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

var _ = DescribeTable("Cockpit import error mapping",
	func(err error, code string, branch ...cockpitErrorBranch) {
		w := httptest.NewRecorder()
		fail(w, httptest.NewRequest("GET", "/api/v1/uploads", nil), err)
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

	Entry("no space", syscall.ENOSPC, "RESOURCE_EXHAUSTED", cockpitErrorBranch{503, true}),
	Entry("disk quota", syscall.EDQUOT, "RESOURCE_EXHAUSTED", cockpitErrorBranch{503, true}),
	Entry("memory exhausted", syscall.ENOMEM, "RESOURCE_EXHAUSTED", cockpitErrorBranch{503, true}),
	Entry("file permission", os.ErrPermission, "FILE_ACCESS_ERROR", cockpitErrorBranch{503, true}),
	Entry("file I/O", syscall.EIO, "FILE_ACCESS_ERROR", cockpitErrorBranch{503, true}),
	Entry("read-only filesystem", syscall.EROFS, "FILE_ACCESS_ERROR", cockpitErrorBranch{503, true}),
	Entry("interrupted body", io.ErrUnexpectedEOF, "TRANSFER_INTERRUPTED"),
	Entry("request canceled", context.Canceled, "TRANSFER_INTERRUPTED"),
	Entry("request deadline", context.DeadlineExceeded, "TRANSFER_INTERRUPTED"),

	Entry("origin rejected", session.ErrOrigin, "ORIGIN_REJECTED", cockpitErrorBranch{403, false}),
	Entry("missing header", missing("Idempotency-Key"), "PRECONDITION_REQUIRED", cockpitErrorBranch{428, false}),
	Entry("transition rejected", domain.ErrTransition, "INVALID_TRANSITION"),
	Entry("changed input", importer.ErrInputChanged, "INPUT_CHANGED"),
	Entry("digest mismatch", importer.ErrHashMismatch, "HASH_MISMATCH"),
	Entry("invalid package", importer.ErrPackageInvalid, "PACKAGE_INVALID"),
	Entry("version conflict", importer.ErrVersionConflict, "VERSION_CONFLICT"),
	Entry("explicit immutable version conflict", importer.ErrImmutableConflict, "IMMUTABLE_VERSION_CONFLICT"),
	Entry("feature unavailable", domain.ErrFeatureNotReady, "FEATURE_NOT_READY"),
	Entry("cross-device I/O", syscall.EXDEV, "FILE_ACCESS_ERROR", cockpitErrorBranch{503, true}),
)

var _ = It("keeps the question-refusal receipt envelope and its private principal detail", Label("unit"), func() {
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/api/v1/versions/example/questions", nil)
	fail(w, r, &questions.AdmissionRefusal{OperationID: "op", RuntimeGeneration: "generation", PrincipalID: "owner"})
	assertCockpitError(w.Code, w.Body.Bytes(), "FORBIDDEN")
	Expect(w.Body.String()).To(ContainSubstring(`"principal_id":"owner"`))
})
