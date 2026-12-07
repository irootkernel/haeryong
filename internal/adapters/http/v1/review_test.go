package v1

import (
	"bytes"
	"context"
	"encoding/json"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"net/http"
	"net/http/httptest"
)

var _ = It("C1 Review HTTP preserves a reconciling receipt and returns its public error", Label("integration"), func() {
	f := newFixture(GinkgoT())
	upload := f.create()
	f.put(upload, "hello.html", "file", []byte("<h1>Review</h1>"))
	version := f.publish(upload, nil)
	actor, err := f.auth.Authenticate(context.Background(), f.token)
	Expect(err).NotTo(HaveOccurred())
	body := []byte(`{"action":"complete","state":"reviewed"}`)
	request := domain.Request{Key: domain.OperationKey{PrincipalID: actor.PrincipalID, OperationID: id(GinkgoT())}, Method: "PUT", Target: "/api/v1/versions/" + version.ID + "/review", Body: body, Preconditions: map[string]string{"if-none-match": "*"}}
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		if _, _, err := tx.ReserveOperation(request, nil); err != nil {
			return err
		}
		return tx.ReconcileOperation(request.Key)
	})).To(Succeed())
	status, _, data := f.request("PUT", request.Target, bytes.NewReader(body), map[string]string{"Content-Type": "application/json", "Idempotency-Key": request.Key.OperationID, "If-None-Match": "*"})
	want(GinkgoT(), status, 409, data)
	var failure struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	Expect(json.Unmarshal(data, &failure)).To(Succeed())
	Expect(failure.Error.Code).To(Equal("OPERATION_RECONCILIATION_REQUIRED"))
	status, _, data = f.request("GET", request.Target, nil, nil)
	want(GinkgoT(), status, 200, data)
	Expect(decoded[struct {
		Exists bool `json:"exists"`
	}](GinkgoT(), data).Exists).To(BeFalse())
	status, _, data = f.request("GET", request.Target+"/history", nil, nil)
	want(GinkgoT(), status, 200, data)
	Expect(decoded[struct {
		Items []json.RawMessage `json:"items"`
	}](GinkgoT(), data).Items).To(BeEmpty())
	// Repeating the original request must still reconcile, without a new mutation.
	status, _, data = f.request("PUT", request.Target, bytes.NewReader(body), map[string]string{"Content-Type": "application/json", "Idempotency-Key": request.Key.OperationID, "If-None-Match": "*"})
	want(GinkgoT(), status, 409, data)
	Expect(json.Unmarshal(data, &failure)).To(Succeed())
	Expect(failure.Error.Code).To(Equal("OPERATION_RECONCILIATION_REQUIRED"))
})

var _ = It("T-016-07 Review PUT enforces strict If-Match and If-None-Match header parsing without mutating state", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	upload := f.create()
	f.put(upload, "hello.html", "file", []byte("<h1>Strict If-Match</h1>"))
	version := f.publish(upload, nil)
	handler := New(f.query, nil, nil)
	route := "/api/v1/versions/" + version.ID + "/review"
	body := []byte(`{"action":"complete","state":"reviewed"}`)

	type testCase struct {
		name    string
		headers http.Header
		status  int
		code    string
	}
	cases := []testCase{
		{name: "missing_precondition", headers: http.Header{}, status: http.StatusPreconditionRequired, code: "PRECONDITION_REQUIRED"},
		{name: "weak_etag", headers: http.Header{"If-Match": {`W/"1"`}}, status: http.StatusBadRequest, code: "INVALID_REQUEST"},
		{name: "wildcard_if_match", headers: http.Header{"If-Match": {"*"}}, status: http.StatusBadRequest, code: "INVALID_REQUEST"},
		{name: "comma_list_if_match", headers: http.Header{"If-Match": {`"1", "2"`}}, status: http.StatusBadRequest, code: "INVALID_REQUEST"},
		{name: "duplicate_if_match_headers", headers: http.Header{"If-Match": {`"1"`, `"2"`}}, status: http.StatusBadRequest, code: "INVALID_REQUEST"},
		{name: "unquoted_etag", headers: http.Header{"If-Match": {"1"}}, status: http.StatusBadRequest, code: "INVALID_REQUEST"},
		{name: "empty_etag", headers: http.Header{"If-Match": {`""`}}, status: http.StatusBadRequest, code: "INVALID_REQUEST"},
		{name: "both_if_match_and_if_none_match", headers: http.Header{"If-Match": {`"1"`}, "If-None-Match": {"*"}}, status: http.StatusBadRequest, code: "INVALID_REQUEST"},
	}

	for _, tc := range cases {
		By(tc.name)
		req := httptest.NewRequest(http.MethodPut, route, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+f.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", id(t))
		for k, vals := range tc.headers {
			for _, v := range vals {
				req.Header.Add(k, v)
			}
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(tc.status), "%s: %s", tc.name, rec.Body.String())
		var failure struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(rec.Body.Bytes(), &failure)).To(Succeed())
		Expect(failure.Error.Code).To(Equal(tc.code), tc.name)
	}

	// Verify none of the rejected requests created review state or history.
	status, _, data := f.request("GET", route, nil, nil)
	want(t, status, 200, data)
	Expect(decoded[struct {
		Exists bool `json:"exists"`
	}](t, data).Exists).To(BeFalse())
	status, _, data = f.request("GET", route+"/history", nil, nil)
	want(t, status, 200, data)
	Expect(decoded[struct {
		Items []json.RawMessage `json:"items"`
	}](t, data).Items).To(BeEmpty())
})
