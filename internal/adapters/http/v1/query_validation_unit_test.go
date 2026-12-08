package v1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

const unitValidationVersionID = "11111111-1111-4111-8111-111111111111"

type unitValidationRefTx struct {
	app.WriteTx
}

func (unitValidationRefTx) ReferenceMaterialization(versionID string) (domain.ReferenceMaterialization, error) {
	return domain.ReferenceMaterialization{FromVersionID: versionID, State: "ready"}, nil
}

func (unitValidationRefTx) AuthoredReferences(string, string, int) ([]domain.AuthoredReference, error) {
	return nil, nil
}

func (unitValidationRefTx) AuthoredReference(string, string) (domain.AuthoredReference, error) {
	return domain.AuthoredReference{}, domain.ErrNotFound
}

type unitValidationStore struct {
	*storagetest.MemoryStore
}

func (s *unitValidationStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.MemoryStore.Write(ctx, func(tx app.WriteTx) error {
		return fn(unitValidationRefTx{WriteTx: tx})
	})
}

func newValidationUnitHandler() (*Handler, string) {
	GinkgoHelper()
	ctx := context.Background()
	store := &unitValidationStore{MemoryStore: storagetest.New()}
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		lib, err := tx.Library()
		if err != nil {
			return err
		}
		const docID = "22222222-2222-4222-8222-222222222222"
		const setID = "cs-unit-val-1"
		if err := tx.CreateDocument(domain.Document{ID: docID, ProjectID: lib.UnfiledProjectID, Title: "Validation doc", Lifecycle: "active"}); err != nil {
			return err
		}
		if err := tx.CreateContentSet(setID, "directory"); err != nil {
			return err
		}
		if err := tx.SealContentSet(setID); err != nil {
			return err
		}
		if err := tx.PutVersion(domain.Version{ID: unitValidationVersionID, DocumentID: docID, ContentSetID: setID, Title: "Validation doc", ViewerProfile: "html_js_v1", SourceBasis: "unverified"}); err != nil {
			return err
		}
		return tx.PublishVersion(unitValidationVersionID, 1)
	})).To(Succeed())
	auth := appauth.New(store)
	auth.Now = func() time.Time { return time.Date(2026, 12, 8, 0, 0, 0, 0, time.UTC) }
	pairing, err := auth.CreatePairing(ctx, "http://127.0.0.1:9270", "unit owner", "unit")
	Expect(err).NotTo(HaveOccurred())
	op, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	_, err = auth.BootstrapDecide(ctx, domain.PairingDecision{
		ID: pairing.ID, Action: "approve", Code: pairing.Code, Origin: pairing.Origin, ETag: pairing.ETag, OperationID: op,
	})
	Expect(err).NotTo(HaveOccurred())
	poll, err := auth.Poll(ctx, pairing.ID, pairing.PollingSecret, pairing.Origin)
	Expect(err).NotTo(HaveOccurred())
	return New(query.New(store, auth, store), nil, nil), poll.Token
}

var _ = Describe("HTTP v1 closed query parameter and filter validation", Label("unit"), func() {
	It("rejects every invalid search query parameter and filter with 400 INVALID_REQUEST and bodyless HEAD", func() {
		h, token := newValidationUnitHandler()
		cases := []struct {
			suffix string
			reason string
		}{
			{"q=x&q=y", "unknown_duplicate_or_empty_query"},
			{"unknown=x", "unknown_duplicate_or_empty_query"},
			{"kind=", "unknown_duplicate_or_empty_query"},
			{"q=%FF", "invalid_query"},
			{"q=%GG", "invalid_query"},
			{"q=%00", "invalid_query"},
			{"q=%01", "invalid_query"},
			{"q=%22unclosed", "malformed_phrase"},
			{"lifecycle=trash", "invalid_lifecycle"},
			{"versions=oldest", "invalid_versions"},
			{"kind=topic", "invalid_kind"},
			{"limit=0", "invalid_page_size"},
			{"limit=201", "invalid_page_size"},
			{"limit=no", "invalid_page_size"},
			{"cursor=bad", "cursor_mismatch"},
			{url.Values{"q": {strings.Repeat("a", 4097)}}.Encode(), "query_too_long"},
			{url.Values{"q": {`"a` + strings.Repeat("ß", 3000) + `z"`}}.Encode(), "query_too_long"},
		}
		for _, tc := range cases {
			path := "/api/v1/search?" + tc.suffix
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			Expect(rec.Code).To(Equal(http.StatusBadRequest), path)
			var payload struct {
				Error struct {
					Code      string         `json:"code"`
					Retryable bool           `json:"retryable"`
					Details   map[string]any `json:"details"`
				} `json:"error"`
			}
			Expect(json.Unmarshal(rec.Body.Bytes(), &payload)).To(Succeed(), path)
			Expect(payload.Error.Code).To(Equal("INVALID_REQUEST"), path)
			Expect(payload.Error.Retryable).To(BeFalse(), path)
			Expect(payload.Error.Details["reason"]).To(Equal(tc.reason), path)

			headReq := httptest.NewRequest(http.MethodHead, path, nil)
			headReq.Header.Set("Authorization", "Bearer "+token)
			headRec := httptest.NewRecorder()
			h.ServeHTTP(headRec, headReq)
			Expect(headRec.Code).To(Equal(http.StatusBadRequest), "HEAD "+path)
			Expect(headRec.Body.Len()).To(BeZero(), "HEAD "+path)
			Expect(headRec.Header().Get("Content-Length")).NotTo(BeEmpty(), "HEAD "+path)
		}

		for _, method := range []string{http.MethodGet, http.MethodHead} {
			req := httptest.NewRequest(method, "/api/v1/search?q=source", nil)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			Expect(rec.Code).To(Equal(http.StatusUnauthorized), method)
			if method == http.MethodHead {
				Expect(rec.Body.Len()).To(BeZero())
			}
		}
	})

	It("rejects invalid and duplicate document_purpose filters on documents and search", func() {
		h, token := newValidationUnitHandler()
		for _, base := range []string{"/api/v1/documents", "/api/v1/search?q=needle"} {
			sep := "?"
			if strings.Contains(base, "?") {
				sep = "&"
			}
			for _, bad := range []string{"", "unknown", "PLAN", "null"} {
				target := base + sep + url.Values{"document_purpose": {bad}}.Encode()
				req := httptest.NewRequest(http.MethodGet, target, nil)
				req.Header.Set("Authorization", "Bearer "+token)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				Expect(rec.Code).To(Equal(http.StatusBadRequest), target)
				Expect(rec.Body.String()).To(ContainSubstring(`"INVALID_REQUEST"`), target)
			}
			dup := base + sep + "document_purpose=plan&document_purpose=explanation"
			req := httptest.NewRequest(http.MethodGet, dup, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			Expect(rec.Code).To(Equal(http.StatusBadRequest), dup)
		}
	})

	It("rejects invalid backlinks and references query parameters with 400/401/404 and bodyless HEAD", func() {
		h, token := newValidationUnitHandler()
		versionID := "11111111-1111-4111-8111-111111111111"

		// Backlinks: region_id without page_path and unknown parameter return 400 with bodyless HEAD.
		blBase := "/api/v1/versions/" + versionID + "/backlinks"
		for _, suffix := range []string{"?region_id=retry", "?unknown=canary"} {
			for _, method := range []string{http.MethodGet, http.MethodHead} {
				req := httptest.NewRequest(method, blBase+suffix, nil)
				req.Header.Set("Authorization", "Bearer "+token)
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				Expect(rec.Code).To(Equal(http.StatusBadRequest), method+" "+blBase+suffix)
				if method == http.MethodHead {
					Expect(rec.Body.Len()).To(BeZero())
				} else {
					Expect(rec.Body.String()).To(ContainSubstring(`"INVALID_REQUEST"`))
				}
			}
		}

		// References: invalid list/resolve queries return 400 with {pointer, reason} and bodyless HEAD.
		refBase := "/api/v1/versions/" + versionID + "/references"
		for _, suffix := range []string{
			"?limit=0", "?limit=201", "?cursor=bad", "?unknown=x", "?limit=1&limit=2",
			"/resolve", "/resolve?reference_id=x&region_id=r", "/resolve?reference_id=",
		} {
			req := httptest.NewRequest(http.MethodGet, refBase+suffix, nil)
			req.Header.Set("Authorization", "Bearer "+token)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			Expect(rec.Code).To(Equal(http.StatusBadRequest), refBase+suffix)
			var payload struct {
				Error struct {
					Code    string         `json:"code"`
					Details map[string]any `json:"details"`
				} `json:"error"`
			}
			Expect(json.Unmarshal(rec.Body.Bytes(), &payload)).To(Succeed())
			Expect(payload.Error.Code).To(Equal("INVALID_REQUEST"))
			Expect(payload.Error.Details).To(HaveKey("pointer"))
			Expect(payload.Error.Details).To(HaveKey("reason"))
			Expect(payload.Error.Details).To(HaveLen(2))

			headReq := httptest.NewRequest(http.MethodHead, refBase+suffix, nil)
			headReq.Header.Set("Authorization", "Bearer "+token)
			headRec := httptest.NewRecorder()
			h.ServeHTTP(headRec, headReq)
			Expect(headRec.Code).To(Equal(http.StatusBadRequest))
			Expect(headRec.Body.Len()).To(BeZero())
		}

		unauthHead := httptest.NewRequest(http.MethodHead, refBase, nil)
		unauthRec := httptest.NewRecorder()
		h.ServeHTTP(unauthRec, unauthHead)
		Expect(unauthRec.Code).To(Equal(http.StatusUnauthorized))
		Expect(unauthRec.Body.Len()).To(BeZero())

		missingReq := httptest.NewRequest(http.MethodGet, refBase+"/resolve?reference_id=unknown", nil)
		missingReq.Header.Set("Authorization", "Bearer "+token)
		missingRec := httptest.NewRecorder()
		h.ServeHTTP(missingRec, missingReq)
		Expect(missingRec.Code).To(Equal(http.StatusNotFound))
		var missingPayload struct {
			Error struct {
				Details map[string]any `json:"details"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(missingRec.Body.Bytes(), &missingPayload)).To(Succeed())
		Expect(missingPayload.Error.Details).To(BeEmpty())
	})
})
