package v1

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/render"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/tests/contracts"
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

	raw := []byte(contracts.OperationManifest)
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

var _ = DescribeTable("Cockpit query and renderer error mapping",
	func(err error, code string, branch ...cockpitErrorBranch) {
		w := httptest.NewRecorder()
		failure(w, httptest.NewRequest("GET", "/api/v1/documents", nil), err)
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
	Entry("request canceled", context.Canceled, "TRANSFER_INTERRUPTED"),
	Entry("request deadline", context.DeadlineExceeded, "TRANSFER_INTERRUPTED"),

	Entry("bad query", &query.Error{Reason: "bad_query"}, "INVALID_REQUEST", cockpitErrorBranch{400, false}),
	Entry("bad reference", &query.ReferenceInvalid{Reason: "bad_reference"}, "INVALID_REQUEST", cockpitErrorBranch{400, false}),
	Entry("historical target gone", &query.TargetGone{}, "TARGET_GONE"),
	Entry("stored content failed verification", domain.ErrContentIntegrity, "CONTENT_INTEGRITY_ERROR"),
	Entry("missing file", os.ErrNotExist, "FILE_ACCESS_ERROR", cockpitErrorBranch{503, true}),
	Entry("review invalid enum", &query.ReviewError{Code: "INVALID_ENUM"}, "INVALID_ENUM"),
	Entry("review invalid request", &query.ReviewError{Code: "INVALID_REQUEST"}, "INVALID_REQUEST", cockpitErrorBranch{400, false}),
	Entry("review invalid transition", &query.ReviewError{Code: "INVALID_TRANSITION"}, "INVALID_TRANSITION"),
	Entry("review stale validator", &query.ReviewError{Code: "PRECONDITION_FAILED"}, "PRECONDITION_FAILED"),
	Entry("configured feature disabled", domain.ErrFeatureNotReady, "FEATURE_NOT_READY"),
	Entry("render session absent", &render.Error{Reason: render.ReasonUnknownSession}, "NOT_FOUND"),
	Entry("render session closed", &render.Error{Reason: render.ReasonClosedSession}, "INVALID_TRANSITION"),
	Entry("render session stale", &render.Error{Reason: render.ReasonStaleSession}, "INVALID_TRANSITION"),
	Entry("render delivery revoked", &render.Error{Reason: render.ReasonDeniedDelivery}, "INVALID_TRANSITION"),
	Entry("renderer exhausted", &render.Error{Reason: render.ReasonExhausted}, "INVALID_TRANSITION"),
	Entry("renderer bind conflict", &render.Error{Reason: render.ReasonBindConflict}, "INVALID_TRANSITION"),
	Entry("renderer transient failure", &render.Error{Reason: render.ReasonTransientOwner}, "SERVICE_RECOVERING", cockpitErrorBranch{503, true}),
	Entry("renderer requires repair", &render.Error{Reason: "controlled_unrecognized_reason"}, "SERVICE_RECOVERING", cockpitErrorBranch{503, false}),
	Entry("renderer account unsupported", &render.Error{Reason: render.ReasonUnsupportedAccount}, "FEATURE_NOT_READY"),
	Entry("renderer ingress unsupported", &render.Error{Reason: render.ReasonRemoteIngress}, "FEATURE_NOT_READY"),
)

var _ = DescribeTable("Cockpit query 503 normalization",
	func(path string, err error) {
		w := httptest.NewRecorder()
		failure(w, httptest.NewRequest("GET", path, nil), err)
		assertCockpitError(w.Code, w.Body.Bytes(), "SERVICE_RECOVERING", cockpitErrorBranch{503, true})
		Expect(w.Header().Get("Retry-After")).To(Equal("2"))
	},
	Label("unit"),
	Entry("search timeout", "/api/v1/search", context.DeadlineExceeded),
	Entry("references unavailable", "/api/v1/versions/id/references", domain.ErrFeatureNotReady),
	Entry("backlink content failed verification", "/api/v1/versions/id/backlinks", domain.ErrContentIntegrity),
)

type cockpitFailedSeek struct{ io.Reader }

func (cockpitFailedSeek) Seek(int64, int) (int64, error) {
	return 0, errors.New("controlled seek failure")
}

var _ = It("checks ServeContent seek status and the delivery error envelope helper", Label("unit"), func() {
	r := httptest.NewRequest("GET", "/api/v1/versions/id/file?path=example", nil)
	w := httptest.NewRecorder()
	failureCode(w, r, http.StatusRequestedRangeNotSatisfiable, "RANGE_NOT_SATISFIABLE", nil, false)
	assertCockpitError(w.Code, w.Body.Bytes(), "RANGE_NOT_SATISFIABLE")

	w = httptest.NewRecorder()
	delivery := &deliveryWriter{ResponseWriter: w}
	http.ServeContent(delivery, r, "example.html", time.Time{}, cockpitFailedSeek{})
	Expect(delivery.status).To(Equal(http.StatusInternalServerError))
	// The version and draft handlers select the fallback code. This call tests
	// its serialization with the status captured by the real delivery writer.
	failureCode(w, r, delivery.status, "INVALID_REQUEST", nil, false)
	assertCockpitError(w.Code, w.Body.Bytes(), "INVALID_REQUEST", cockpitErrorBranch{500, false})
})

type cockpitIngressUnitStore struct{ app.Store }
type cockpitIngressUnitTx struct{ app.WriteTx }

func (cockpitIngressUnitStore) Write(_ context.Context, fn func(app.WriteTx) error) error {
	return fn(cockpitIngressUnitTx{})
}

func (cockpitIngressUnitTx) AuthState() (domain.AuthState, error) {
	return domain.AuthState{OwnerID: "owner-1", LibraryID: "lib-1", AuthEpoch: "epoch-1"}, nil
}

func (cockpitIngressUnitTx) PutCockpitRequestAudit(domain.CockpitRequestAudit) error { return nil }

var _ = It("T-015-03 unconditionally rejects mixed Cockpit render-session open and renew requests carrying Haeryong-Companion-Origin", Label("unit"), func() {
	authSvc := appauth.New(cockpitIngressUnitStore{})
	authSvc.CockpitInstance = "inst-unit-render"
	authSvc.CockpitAllows = func(string, string) bool { return true }
	ref := "gul:unitPrincipal001"
	cockpitCtx, err := authSvc.AdmitCockpit(context.Background(), domain.CockpitRequestAudit{PrincipalRef: &ref})
	Expect(err).NotTo(HaveOccurred())
	Expect(appauth.IsCockpit(cockpitCtx)).To(BeTrue())

	h := New(nil, nil, nil)
	const shellOrigin = "http://127.0.0.1:39312"

	// Control: valid Cockpit render request without Haeryong-Companion-Origin passes renderIngress.
	ctrlReq := httptest.NewRequest(http.MethodPost, "/api/v1/versions/ver-1/render-sessions", strings.NewReader("{}")).WithContext(cockpitCtx)
	ctrlReq.Header.Set("Aquarium-Origin", "local")
	ctrlReq.Header.Set("Aquarium-Shell-Origin", shellOrigin)
	ingress, ingressErr := h.renderIngress(ctrlReq)
	Expect(ingressErr).NotTo(HaveOccurred())
	Expect(ingress.ParentOrigin).To(Equal(shellOrigin))
	Expect(ingress.ShellScope).To(Equal("local"))

	for _, companionVal := range []string{"http://127.0.0.1:9271", ""} {
		for _, tc := range []struct {
			name string
			path string
			segs []string
		}{
			{"open", "/api/v1/versions/ver-1/render-sessions", []string{"versions", "ver-1", "render-sessions"}},
			{"renew", "/api/v1/versions/ver-1/render-sessions/rs-1/renew", []string{"versions", "ver-1", "render-sessions", "rs-1", "renew"}},
		} {
			req := httptest.NewRequest(http.MethodPost, tc.path, strings.NewReader("{}")).WithContext(cockpitCtx)
			req.Header.Set("Idempotency-Key", "01955555-5555-7555-8555-555555555555")
			req.Header.Set("Aquarium-Origin", "local")
			req.Header.Set("Aquarium-Shell-Origin", shellOrigin)
			req.Header["Haeryong-Companion-Origin"] = []string{companionVal}
			w := httptest.NewRecorder()
			h.renderSession(w, req, "", tc.segs)
			Expect(w.Code).To(Equal(http.StatusForbidden), "%s companionVal=%q body=%s", tc.name, companionVal, w.Body.String())
			code, _ := decodeError(w.Body.Bytes())
			Expect(code).To(Equal("FORBIDDEN"), tc.name)
		}
	}
})
