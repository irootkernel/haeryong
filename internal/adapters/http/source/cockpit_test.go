package source

import (
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/http/requestmeta"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("T-014-02-06 preserves every stored source failure byte and reports the current audit ID in the header", Label("unit"), func() {
	original := []byte("{ \"request_id\": \"stored-id\",\n \"error\": {\"code\":\"SOURCE_UNAVAILABLE\"}}")
	req := requestmeta.WithID(httptest.NewRequest("POST", "/api/v1/versions/id/source-observations", nil), "new-audit-id")
	rec := httptest.NewRecorder()
	durable(rec, req, domain.Response{Status: 409, Body: original}, nil)
	Expect(rec.Code).To(Equal(409))
	Expect(rec.Body.Bytes()).To(Equal(original))
	Expect(rec.Header().Get(requestmeta.RequestIDHeader)).To(Equal("new-audit-id"))
})
