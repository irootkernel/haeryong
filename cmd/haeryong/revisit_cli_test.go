package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

var _ = It("Revisit CLI retains the original automatic key and condition after an uncertain server outcome", Label("integration"), func() {
	const document = "11111111-1111-4111-8111-111111111111"
	var mu sync.Mutex
	var key string
	writes, lookups := 0, 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer GinkgoRecover()
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		data := func(v any) { json.NewEncoder(w).Encode(map[string]any{"data": v}) }
		switch {
		case r.URL.Path == "/api/v1/session":
			data(domain.Session{LibraryID: "revisit-library", PrincipalID: "owner", Scope: domain.CredentialScope{Kind: "owner"}})
		case r.URL.Path == "/api/v1/capabilities":
			data(map[string]any{"library_id": "revisit-library", "runtime_generation": "generation", "features": map[string]bool{"revisit": true}})
		case r.Method == "PUT" && r.URL.Path == "/api/v1/documents/"+document+"/revisit":
			writes++
			key = r.Header.Get("Idempotency-Key")
			Expect(r.Header.Get("If-Match")).To(Equal(`"original"`))
			w.WriteHeader(503)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "SERVICE_RECOVERING"}})
		case strings.HasPrefix(r.URL.Path, "/api/v1/operations/"):
			lookups++
			Expect(strings.TrimPrefix(r.URL.Path, "/api/v1/operations/")).To(Equal(key))
			data(map[string]any{"operation_id": key, "state": "completed", "original_status": 200, "result_metadata": map[string]any{"document_id": document, "exists": true, "value": map[string]bool{"flag": true}, "revision": 1, "etag": `"saved"`, "page_position_url": nil}})
		default:
			w.WriteHeader(404)
		}
	}))
	DeferCleanup(server.Close)
	token, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	root, flags := callerProfile(GinkgoT(), service.Selection{Profile: "revisit-recovery"}, domain.Session{LibraryID: "revisit-library"}, token, server.URL)
	args := append([]string{"revisit", "set", "--document", document, "--flag", "true", "--if-match", `"original"`}, flags...)
	first := failedOperation(GinkgoT(), cli(GinkgoT(), 5, args...))
	Expect(pendingOperations(GinkgoT(), root)).To(Equal([]string{first}))
	journal := readCallerJournal(GinkgoT(), root, first)
	Expect(string(journal.FinalBody)).To(Equal(`{"flag":true}`))
	Expect(journal.Preconditions).To(Equal(map[string]string{"If-Match": `"original"`}))
	second := failedOperation(GinkgoT(), cli(GinkgoT(), 0, args...))
	Expect(second).To(Equal(first))
	mu.Lock()
	Expect(writes).To(Equal(1))
	Expect(lookups).To(Equal(1))
	mu.Unlock()
	Expect(pendingOperations(GinkgoT(), root)).To(BeEmpty())
})

var _ = It("T-016-04 Revisit CLI show, set, and documents?revisit=true filter roundtrip absent, true, and false states with exact preconditions", Label("integration"), func() {
	f := newSourceCommandFixture(GinkgoT())
	ctx := context.Background()
	const document = "22222222-2222-4222-8222-222222222222"
	const version = "33333333-3333-4333-8333-333333333333"
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		lib, e := tx.Library()
		if e != nil {
			return e
		}
		if e = tx.CreateDocument(domain.Document{ID: document, ProjectID: lib.UnfiledProjectID, Title: "Revisit target", Lifecycle: "active"}); e != nil {
			return e
		}
		if e = tx.CreateContentSet("cs-revisit-1", "directory"); e != nil {
			return e
		}
		if e = tx.SealContentSet("cs-revisit-1"); e != nil {
			return e
		}
		if e = tx.PutVersion(domain.Version{ID: version, DocumentID: document, ContentSetID: "cs-revisit-1", Title: "Revisit target", ViewerProfile: "html_js_v1", SourceBasis: "unverified"}); e != nil {
			return e
		}
		return tx.PublishVersion(version, 1)
	})).To(Succeed())
	_, flags := callerProfile(GinkgoT(), f.sel, f.session, f.token, f.base)

	listRevisitTrue := func() []string {
		req, e := http.NewRequest(http.MethodGet, f.base+"/api/v1/documents?revisit=true", nil)
		Expect(e).NotTo(HaveOccurred())
		req.Header.Set("Authorization", "Bearer "+f.token)
		resp, e := http.DefaultClient.Do(req)
		Expect(e).NotTo(HaveOccurred())
		defer resp.Body.Close()
		Expect(resp.StatusCode).To(Equal(http.StatusOK))
		var env struct {
			Data struct {
				Items []struct {
					DocumentID string `json:"document_id"`
				} `json:"items"`
			} `json:"data"`
		}
		Expect(json.NewDecoder(resp.Body).Decode(&env)).To(Succeed())
		ids := make([]string, 0, len(env.Data.Items))
		for _, item := range env.Data.Items {
			ids = append(ids, item.DocumentID)
		}
		return ids
	}

	showOut := cli(GinkgoT(), 0, append([]string{"revisit", "show", "--document", document}, flags...)...)
	var shown struct {
		Data struct {
			Exists   bool   `json:"exists"`
			Revision *int64 `json:"revision"`
			Value    struct {
				Flag bool `json:"flag"`
			} `json:"value"`
			ETag string `json:"etag"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(showOut, &shown)).To(Succeed())
	Expect(shown.Data.Exists).To(BeFalse())
	Expect(shown.Data.Value.Flag).To(BeFalse())
	Expect(shown.Data.Revision).To(BeNil())
	Expect(listRevisitTrue()).To(BeEmpty())

	setTrueOut := cli(GinkgoT(), 0, append([]string{"revisit", "set", "--document", document, "--flag", "true", "--if-none-match", "*"}, flags...)...)
	var setRes struct {
		Data struct {
			Result struct {
				Exists   bool   `json:"exists"`
				Revision int64  `json:"revision"`
				ETag     string `json:"etag"`
				Value    struct {
					Flag bool `json:"flag"`
				} `json:"value"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(setTrueOut, &setRes)).To(Succeed())
	Expect(setRes.Data.Result.Exists).To(BeTrue())
	Expect(setRes.Data.Result.Value.Flag).To(BeTrue())
	Expect(setRes.Data.Result.ETag).NotTo(BeEmpty())
	Expect(listRevisitTrue()).To(Equal([]string{document}))

	showAfterTrue := cli(GinkgoT(), 0, append([]string{"revisit", "show", "--document", document}, flags...)...)
	shown = struct {
		Data struct {
			Exists   bool   `json:"exists"`
			Revision *int64 `json:"revision"`
			Value    struct {
				Flag bool `json:"flag"`
			} `json:"value"`
			ETag string `json:"etag"`
		} `json:"data"`
	}{}
	Expect(json.Unmarshal(showAfterTrue, &shown)).To(Succeed())
	Expect(shown.Data.Exists).To(BeTrue())
	Expect(shown.Data.Value.Flag).To(BeTrue())
	Expect(shown.Data.Revision).To(HaveValue(Equal(int64(1))))

	cli(GinkgoT(), 0, append([]string{"revisit", "set", "--document", document, "--flag", "false", "--if-match", setRes.Data.Result.ETag}, flags...)...)
	showAfterFalse := cli(GinkgoT(), 0, append([]string{"revisit", "show", "--document", document}, flags...)...)
	Expect(json.Unmarshal(showAfterFalse, &shown)).To(Succeed())
	Expect(shown.Data.Exists).To(BeTrue())
	Expect(shown.Data.Value.Flag).To(BeFalse())
	Expect(shown.Data.Revision).To(HaveValue(Equal(int64(2))))
	Expect(listRevisitTrue()).To(BeEmpty())
})
