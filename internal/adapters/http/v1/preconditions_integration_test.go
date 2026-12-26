package v1

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("T-015-01-03 non-pairing mutation preconditions, CAS race, and auth-first replay", Label("integration"), func() {
	It("enforces 401 auth-before-parse, 428 missing headers, 400 malformed/duplicate headers, and 412 stale If-Match on retained Review and Notes routes", func() {
		t := GinkgoT()
		f := newFixture(t)
		upload := f.create()
		f.put(upload, "first.html", "file", []byte("<h1>Precondition Subject</h1>"))
		version := f.publish(upload, nil)

		reviewRoute := "/api/v1/versions/" + version.ID + "/review"
		reviewBody := []byte(`{"action":"start","state":"reviewing"}`)

		// 1. Unauthenticated malformed mutation returns 401 AUTH_REQUIRED before parsing headers or body.
		unauthReq, err := http.NewRequest(http.MethodPut, f.server.URL+reviewRoute, bytes.NewReader([]byte(`{bad json`)))
		Expect(err).NotTo(HaveOccurred())
		unauthReq.Header.Set("Origin", f.server.URL)
		unauthReq.Header.Set("Content-Type", "application/json")
		unauthResp, err := f.server.Client().Do(unauthReq)
		Expect(err).NotTo(HaveOccurred())
		unauthResp.Body.Close()
		Expect(unauthResp.StatusCode).To(Equal(http.StatusUnauthorized))

		// 2. Missing Idempotency-Key -> 428 PRECONDITION_REQUIRED with details.missing.
		st, _, data := f.request(http.MethodPut, reviewRoute, bytes.NewReader(reviewBody), map[string]string{
			"Content-Type":  "application/json",
			"If-None-Match": "*",
		})
		Expect(st).To(Equal(http.StatusPreconditionRequired), string(data))
		Expect(string(data)).To(ContainSubstring(`"PRECONDITION_REQUIRED"`))
		Expect(string(data)).To(ContainSubstring(`"missing"`))

		// 3. Quoted/malformed Idempotency-Key and unknown-field JSON body -> 400 INVALID_REQUEST.
		st, _, data = f.request(http.MethodPut, reviewRoute, bytes.NewReader(reviewBody), map[string]string{
			"Content-Type":    "application/json",
			"Idempotency-Key": `"` + id(t) + `"`,
			"If-None-Match":   "*",
		})
		Expect(st).To(Equal(http.StatusBadRequest), string(data))
		Expect(string(data)).To(ContainSubstring(`"INVALID_REQUEST"`))

		st, _, data = f.request(http.MethodPut, reviewRoute, bytes.NewReader([]byte(`{"action":"start","state":"reviewing","unknown":true}`)), map[string]string{
			"Content-Type":    "application/json",
			"Idempotency-Key": id(t),
			"If-None-Match":   "*",
		})
		Expect(st).To(Equal(http.StatusBadRequest), string(data))

		// 4. Duplicate Idempotency-Key header -> 400 INVALID_REQUEST.
		dupReq := httptest.NewRequest(http.MethodPut, reviewRoute, bytes.NewReader(reviewBody))
		dupReq.Header.Set("Authorization", "Bearer "+f.token)
		dupReq.Header.Set("Content-Type", "application/json")
		dupReq.Header.Add("Idempotency-Key", id(t))
		dupReq.Header.Add("Idempotency-Key", id(t))
		dupReq.Header.Set("If-None-Match", "*")
		dupRec := httptest.NewRecorder()
		New(f.query, nil, nil).ServeHTTP(dupRec, dupReq)
		Expect(dupRec.Code).To(Equal(http.StatusBadRequest), dupRec.Body.String())

		// 5. Notes PATCH enforces 428 missing If-Match, 400 weak ETag, and 412 stale If-Match without mutating body.
		noteBody := []byte(`{"page_path":"first.html","region_id":null,"page_query":"","page_fragment":"","selected_text":"Precondition","body":"initial","body_ref":null,"context":null,"context_ref":null}`)
		st, _, data = f.request(http.MethodPost, "/api/v1/versions/"+version.ID+"/annotations", bytes.NewReader(noteBody), map[string]string{
			"Content-Type":    "application/json",
			"Idempotency-Key": id(t),
		})
		want(t, st, http.StatusCreated, data)
		createdNote := decoded[struct {
			ID   string `json:"annotation_id"`
			ETag string `json:"etag"`
		}](t, data)
		noteRoute := "/api/v1/annotations/" + createdNote.ID
		patchBody := []byte(`{"action":"edit","body":"changed","body_ref":null,"selected_text":null,"context":null,"context_ref":null}`)

		st, _, data = f.request(http.MethodPatch, noteRoute, bytes.NewReader(patchBody), map[string]string{
			"Content-Type":    "application/json",
			"Idempotency-Key": id(t),
		})
		Expect(st).To(Equal(http.StatusPreconditionRequired), string(data))

		st, _, data = f.request(http.MethodPatch, noteRoute, bytes.NewReader(patchBody), map[string]string{
			"Content-Type":    "application/json",
			"Idempotency-Key": id(t),
			"If-Match":        `W/` + createdNote.ETag,
		})
		Expect(st).To(Equal(http.StatusBadRequest), string(data))

		st, _, data = f.request(http.MethodPatch, noteRoute, bytes.NewReader(patchBody), map[string]string{
			"Content-Type":    "application/json",
			"Idempotency-Key": id(t),
			"If-Match":        `"stale-note-etag"`,
		})
		Expect(st).To(Equal(http.StatusPreconditionFailed), string(data))
		var staleErr struct {
			Error struct {
				Code    string `json:"code"`
				Details struct {
					ETag     string `json:"etag"`
					Revision int64  `json:"revision"`
				} `json:"details"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(data, &staleErr)).To(Succeed())
		Expect(staleErr.Error.Code).To(Equal("PRECONDITION_FAILED"))
		Expect(staleErr.Error.Details.ETag).To(Equal(createdNote.ETag))
		Expect(staleErr.Error.Details.Revision).To(Equal(int64(1)))
		st, _, data = f.request(http.MethodGet, noteRoute, nil, nil)
		want(t, st, http.StatusOK, data)
		Expect(decoded[struct {
			Body string `json:"body"`
		}](t, data).Body).To(Equal("initial"))
	})

	It("serializes concurrent CAS Review writes to one 200 winner, preserves old-ETag same-key replay, rejects mutated-key 409, and enforces 401 after revocation", func() {
		t := GinkgoT()
		f := newFixture(t)
		upload := f.create()
		f.put(upload, "first.html", "file", []byte("<h1>Race Subject</h1>"))
		version := f.publish(upload, nil)

		reviewRoute := "/api/v1/versions/" + version.ID + "/review"
		initKey := id(t)
		initBody := []byte(`{"action":"start","state":"reviewing"}`)
		st, hdr, data := f.request(http.MethodPut, reviewRoute, bytes.NewReader(initBody), map[string]string{
			"Content-Type":    "application/json",
			"Idempotency-Key": initKey,
			"If-None-Match":   "*",
		})
		want(t, st, http.StatusOK, data)
		initial := decoded[struct {
			ETag     string `json:"etag"`
			Revision int64  `json:"revision"`
		}](t, data)
		Expect(hdr.Get("ETag")).To(Equal(initial.ETag))

		// Concurrent CAS race on the exact same If-Match ETag: strictly one 200 winner and one 412 loser.
		start := make(chan struct{})
		results := make(chan int, 2)
		payloads := [][]byte{
			[]byte(`{"action":"complete","state":"reviewed"}`),
			[]byte(`{"action":"clear","state":"unreviewed"}`),
		}
		for _, body := range payloads {
			go func(b []byte) {
				defer GinkgoRecover()
				<-start
				code, _, _ := f.request(http.MethodPut, reviewRoute, bytes.NewReader(b), map[string]string{
					"Content-Type":    "application/json",
					"Idempotency-Key": id(t),
					"If-Match":        initial.ETag,
				})
				results <- code
			}(body)
		}
		close(start)
		a, b := <-results, <-results
		Expect((a == http.StatusOK && b == http.StatusPreconditionFailed) || (a == http.StatusPreconditionFailed && b == http.StatusOK)).To(BeTrue(),
			"concurrent CAS race statuses: %d, %d", a, b)

		// Matching-key replay of the initial write still returns 200 even after the ETag advanced.
		st, _, data = f.request(http.MethodPut, reviewRoute, bytes.NewReader(initBody), map[string]string{
			"Content-Type":    "application/json",
			"Idempotency-Key": initKey,
			"If-None-Match":   "*",
		})
		want(t, st, http.StatusOK, data)

		// Same key with mutated payload returns 409 OPERATION_CONFLICT.
		st, _, data = f.request(http.MethodPut, reviewRoute, bytes.NewReader([]byte(`{"action":"complete","state":"reviewed"}`)), map[string]string{
			"Content-Type":    "application/json",
			"Idempotency-Key": initKey,
			"If-None-Match":   "*",
		})
		Expect(st).To(Equal(http.StatusConflict), string(data))
		var conflict struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(data, &conflict)).To(Succeed())
		Expect(conflict.Error.Code).To(Equal("OPERATION_CONFLICT"))

		// Revoking the session blocks both receipt lookup and same-key replay with 401.
		actor, err := f.auth.Authenticate(context.Background(), f.token)
		Expect(err).NotTo(HaveOccurred())
		_, err = f.auth.Revoke(context.Background(), f.token, actor.ID)
		Expect(err).NotTo(HaveOccurred())

		st, _, _ = f.request(http.MethodGet, "/api/v1/operations/"+initKey, nil, nil)
		Expect(st).To(Equal(http.StatusUnauthorized))
		st, _, _ = f.request(http.MethodPut, reviewRoute, bytes.NewReader(initBody), map[string]string{
			"Content-Type":    "application/json",
			"Idempotency-Key": initKey,
			"If-None-Match":   "*",
		})
		Expect(st).To(Equal(http.StatusUnauthorized))
	})
})
