package localcontrol

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/recovery"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/security/session"
)

type cockpitCopyError struct{ storage.Store }

func (cockpitCopyError) Write(context.Context, func(storage.WriteTx) error) error {
	return session.ErrOrigin
}

var _ = It("audits the alternate ORIGIN_REJECTED status on the protected copy route", Label("unit"), func() {
	p := service.Profile{ControlKey: strings.Repeat("00", 32)}
	id := service.Identity{InstanceID: "controlled-instance"}
	nonce := strings.Repeat("01", 32)
	token := strings.Repeat("02", 32)
	key := "10000000-0000-4000-8000-000000000001"
	body, err := json.Marshal(domain.CopyRequest{
		Action: "backup.create", Runtime: "10000000-0000-4000-8000-000000000002", Destination: "controlled",
	})
	Expect(err).NotTo(HaveOccurred())
	r := httptest.NewRequest("POST", copiesPath, bytes.NewReader(body))
	r.RemoteAddr = "127.0.0.1:12345"
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Idempotency-Key", key)
	r.Header.Set("X-Haeryong-Nonce", nonce)
	r.Header.Set("X-Haeryong-Proof", copyRequestProof(p, id, nonce, key, token, body))
	w := httptest.NewRecorder()
	h := HTTP{Copies: recovery.New(nil, auth.New(cockpitCopyError{}), nil)}
	h.copyRequest(w, r, p, id)

	var native struct{ Error map[string]any }
	Expect(json.Unmarshal(w.Body.Bytes(), &native)).To(Succeed())
	Expect(w.Code).To(Equal(503))
	Expect(native.Error).To(Equal(map[string]any{"code": "ORIGIN_REJECTED"}))

	raw, err := os.ReadFile("../../../tests/contracts/operation-manifest.json")
	Expect(err).NotTo(HaveOccurred())
	var manifest struct {
		Errors []struct {
			Code       string
			HTTPStatus int    `json:"http_status"`
			Action     string `json:"action_class"`
			Retryable  *bool
		}
	}
	Expect(json.Unmarshal(raw, &manifest)).To(Succeed())
	for _, row := range manifest.Errors {
		if row.Code == "ORIGIN_REJECTED" {
			Expect(row.HTTPStatus).To(Equal(403))
			Expect(row.Retryable).To(HaveValue(BeFalse()))
			Expect(row.Action).NotTo(Equal("retry"))
			return
		}
	}
	Fail("missing ORIGIN_REJECTED cockpit error")
})

var _ = DescribeTable("Cockpit audit of the protected workflow error shape",
	func(cause error, code string, status int) {
		response := workflowFailure(cause)
		var native struct{ Error map[string]any }
		Expect(json.Unmarshal(response.Body, &native)).To(Succeed())
		Expect(response.Status).To(Equal(status))
		Expect(native.Error["code"]).To(Equal(code))
		Expect(native.Error).NotTo(HaveKey("retryable"))
	},
	Label("unit"),
	Entry("integrity error", domain.ErrContentIntegrity, "CONTENT_INTEGRITY_ERROR", 503),
	Entry("capability unavailable", domain.ErrFeatureNotReady, "FEATURE_NOT_READY", 503),
	Entry("missing precondition", session.ErrMissing, "PRECONDITION_REQUIRED", 428),
	Entry("service recovery", session.ErrUnavailable, "SERVICE_RECOVERING", 503),
)
