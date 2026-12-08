package main

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

var _ = It("T-016-04 haeryong scan recovers dropped HTTP 202 response via GET /api/v1/operations/{id} without duplicate POST", Label("integration"), func() {
	const (
		docID       = "11111111-1111-4111-8111-111111111111"
		verID       = "22222222-2222-4222-8222-222222222222"
		jobID       = "33333333-3333-4333-8333-333333333333"
		targetSetID = "44444444-4444-4444-8444-444444444444"
	)
	var mu sync.Mutex
	var recordedKey string
	postScans := 0
	getOps := 0
	dropped := false

	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer GinkgoRecover()
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		data := func(status int, v any) {
			w.WriteHeader(status)
			_ = json.NewEncoder(w).Encode(map[string]any{"data": v})
		}
		switch {
		case r.URL.Path == "/api/v1/session":
			data(200, domain.Session{LibraryID: "scan-lib", PrincipalID: "owner", Scope: domain.CredentialScope{Kind: "owner"}})
		case r.URL.Path == "/api/v1/capabilities":
			data(200, map[string]any{"library_id": "scan-lib", "runtime_generation": "gen-1"})
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/scans":
			_, _ = io.Copy(io.Discard, r.Body)
			postScans++
			recordedKey = r.Header.Get("Idempotency-Key")
			Expect(recordedKey).NotTo(BeEmpty())
			data(202, map[string]any{
				"job_id":        jobID,
				"job_url":       "/api/v1/jobs/" + jobID,
				"coalesced":     false,
				"target_set_id": targetSetID,
			})
		case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v1/operations/"):
			op := strings.TrimPrefix(r.URL.Path, "/api/v1/operations/")
			getOps++
			if op != "" && op == recordedKey {
				data(200, map[string]any{
					"operation_id":    recordedKey,
					"state":           "completed",
					"original_status": 202,
					"result_metadata": map[string]any{
						"job_id":        jobID,
						"job_url":       "/api/v1/jobs/" + jobID,
						"coalesced":     false,
						"target_set_id": targetSetID,
					},
				})
				return
			}
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": "NOT_FOUND"}})
		default:
			w.WriteHeader(404)
		}
	})

	rt := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		resp, err := memnet.HandlerRoundTripper(handler).RoundTrip(req)
		if err != nil {
			return nil, err
		}
		if req.Method == http.MethodPost && req.URL.Path == "/api/v1/scans" {
			mu.Lock()
			first := !dropped
			dropped = true
			mu.Unlock()
			if first {
				_ = resp.Body.Close()
				return nil, io.ErrUnexpectedEOF
			}
		}
		return resp, nil
	})

	w := newMemWorld()
	origin := w.RegisterTransport(rt)
	token, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	root, flags := w.CallerProfile(service.Selection{Profile: "scan-recovery"}, domain.Session{LibraryID: "scan-lib"}, token, origin)
	scanArgs := append([]string{"scan", "--document", docID, "--version", verID, "--depth", "change-focused", "--source-mode", "pinned"}, flags...)

	// 1. First invocation loses the HTTP 202 response and exits 5 with pending operation_id.
	lostOut := wCLI(w, 5, scanArgs...)
	var lostEnv struct {
		Data struct {
			OperationID string `json:"operation_id"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(lostOut, &lostEnv)).To(Succeed(), string(lostOut))
	Expect(lostEnv.Data.OperationID).NotTo(BeEmpty())
	Expect(w.PendingOperations(root)).To(Equal([]string{lostEnv.Data.OperationID}))

	// 2. Retry without --operation-id recovers via GET /api/v1/operations/{lost_op} with zero duplicate POST.
	retryOut := wCLI(w, 0, scanArgs...)
	var retryEnv struct {
		Data struct {
			OperationID string `json:"operation_id"`
			Result      struct {
				JobID       string `json:"job_id"`
				JobURL      string `json:"job_url"`
				Coalesced   bool   `json:"coalesced"`
				TargetSetID string `json:"target_set_id"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(retryOut, &retryEnv)).To(Succeed(), string(retryOut))
	Expect(retryEnv.Data.OperationID).To(Equal(lostEnv.Data.OperationID))
	Expect(retryEnv.Data.Result.JobID).To(Equal(jobID))
	Expect(retryEnv.Data.Result.JobURL).To(Equal("/api/v1/jobs/" + jobID))
	Expect(retryEnv.Data.Result.Coalesced).To(BeFalse())
	Expect(retryEnv.Data.Result.TargetSetID).To(Equal(targetSetID))
	Expect(w.PendingOperations(root)).To(BeEmpty())

	mu.Lock()
	Expect(postScans).To(Equal(1))
	Expect(getOps).To(BeNumerically(">=", 1))
	mu.Unlock()

	// 3. Explicit --operation-id replay returns the same job_id without another POST.
	replayOut := wCLI(w, 0, append([]string{"scan", "--document", docID, "--version", verID, "--depth", "change-focused", "--source-mode", "pinned", "--operation-id", lostEnv.Data.OperationID}, flags...)...)
	var replayEnv struct {
		Data struct {
			OperationID string `json:"operation_id"`
			Result      struct {
				JobID string `json:"job_id"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(replayOut, &replayEnv)).To(Succeed(), string(replayOut))
	Expect(replayEnv.Data.OperationID).To(Equal(lostEnv.Data.OperationID))
	Expect(replayEnv.Data.Result.JobID).To(Equal(jobID))

	mu.Lock()
	Expect(postScans).To(Equal(1))
	mu.Unlock()
})

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
