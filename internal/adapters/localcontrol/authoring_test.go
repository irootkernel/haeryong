package localcontrol

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	sec "haeryong.local/haeryong/internal/security/session"
)

// A controlled transport peer proves the local client does not impose the
// control handshake's five-second deadline on complete filesystem operations.
// Public production service/auth/profile behavior is exercised by the E2E cases.
var _ = It("Task01102 AWC01 verified authoring transport permits progress beyond five seconds and still obeys caller cancellation", Label("integration"), func() {
	p := service.Profile{LibraryID: "library", ProfileID: "profile", ControlKey: strings.Repeat("ab", 32)}
	id := service.Identity{LibraryID: p.LibraryID, ProfileID: p.ProfileID, InstanceID: "instance", API: service.APIVersion, ControlReady: true}
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonce := r.Header.Get("X-Haeryong-Nonce")
		if r.URL.Path == identityPath {
			body, _ := json.Marshal(id)
			w.Header().Set("X-Haeryong-Proof", signature(p.ControlKey, "response", nonce, body))
			_, _ = w.Write(body)
			return
		}
		body, e := io.ReadAll(r.Body)
		if e != nil {
			return
		}
		if r.Header.Get("X-Haeryong-Proof") != workflowRequestProof(p, id, nonce, r.Method, r.URL.Path, r.Header.Get("Idempotency-Key"), strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "), body) {
			w.WriteHeader(401)
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(6 * time.Second):
		}
		out := []byte(`{"saved":true}`)
		w.Header().Set("X-Haeryong-Proof", workflowResponseProof(p, nonce, 200, out))
		_, _ = w.Write(out)
	}))
	defer peer.Close()
	id.Endpoint = peer.URL
	token, e := sec.Secret()
	Expect(e).To(Succeed())
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	raw, e := AuthoringCall(ctx, p, id, token, workflowTestID(), AuthoringInvocation{Request: importer.AuthoringRequest{Action: "submit"}, InvocationCheckout: "/controlled"})
	Expect(e).To(Succeed())
	Expect(string(raw)).To(Equal(`{"saved":true}`))
	cancelled, stop := context.WithCancel(context.Background())
	stop()
	_, e = AuthoringCall(cancelled, p, id, token, workflowTestID(), AuthoringInvocation{Request: importer.AuthoringRequest{Action: "show"}})
	Expect(e).To(HaveOccurred())
})

var _ = It("Task01102 AWC02 verified authoring client accepts queued generation only and rejects other status or invalid proof", Label("integration"), func() {
	p := service.Profile{LibraryID: "library", ProfileID: "profile", ControlKey: strings.Repeat("cd", 32)}
	id := service.Identity{LibraryID: p.LibraryID, ProfileID: p.ProfileID, InstanceID: "instance", API: service.APIVersion, ControlReady: true}
	var status atomic.Int64
	var validProof atomic.Bool
	status.Store(http.StatusOK)
	validProof.Store(true)
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nonce := r.Header.Get("X-Haeryong-Nonce")
		if r.URL.Path == identityPath {
			body, _ := json.Marshal(id)
			w.Header().Set("X-Haeryong-Proof", signature(p.ControlKey, "response", nonce, body))
			_, _ = w.Write(body)
			return
		}
		body := []byte(`{"job_id":"controlled-queued-admission"}`)
		code := int(status.Load())
		proof := workflowResponseProof(p, nonce, code, body)
		if !validProof.Load() {
			proof = "invalid"
		}
		w.Header().Set("X-Haeryong-Proof", proof)
		w.WriteHeader(code)
		_, _ = w.Write(body)
	}))
	defer peer.Close()
	id.Endpoint = peer.URL
	token, e := sec.Secret()
	Expect(e).To(Succeed())
	for _, action := range []string{"generate", "submit"} {
		for _, code := range []int{http.StatusOK, http.StatusAccepted, http.StatusNoContent} {
			status.Store(int64(code))
			_, e := AuthoringCall(context.Background(), p, id, token, workflowTestID(), AuthoringInvocation{Request: importer.AuthoringRequest{Action: action}})
			if code == http.StatusOK || action == "generate" && code == http.StatusAccepted {
				Expect(e).To(Succeed())
			} else {
				Expect(e).To(HaveOccurred())
			}
		}
	}
	status.Store(http.StatusAccepted)
	validProof.Store(false)
	_, e = AuthoringCall(context.Background(), p, id, token, workflowTestID(), AuthoringInvocation{Request: importer.AuthoringRequest{Action: "generate"}})
	Expect(e).To(HaveOccurred())
})
