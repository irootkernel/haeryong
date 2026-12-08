package localcontrol

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	sec "haeryong.local/haeryong/internal/security/session"
)

// A controlled in-memory transport peer proves the local client does not impose
// a short timeout on complete filesystem operations while still obeying caller
// cancellation.
var _ = It("Task01102 AWC01 verified authoring transport permits progress without a client timeout and still obeys caller cancellation", Label("unit"), func() {
	p := service.Profile{LibraryID: "library", ProfileID: "profile", ControlKey: strings.Repeat("ab", 32)}
	id := service.Identity{LibraryID: p.LibraryID, ProfileID: p.ProfileID, InstanceID: "instance", API: service.APIVersion, ControlReady: true}
	entered := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	var enteredOnce sync.Once
	peer, _ := startMemHTTPServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
		enteredOnce.Do(func() { close(entered) })
		select {
		case <-r.Context().Done():
			return
		case <-release:
		}
		out := []byte(`{"saved":true}`)
		w.Header().Set("X-Haeryong-Proof", workflowResponseProof(p, nonce, 200, out))
		_, _ = w.Write(out)
	}))
	DeferCleanup(func() { releaseOnce.Do(func() { close(release) }) })
	id.Endpoint = peer.URL()
	token, e := sec.Secret()
	Expect(e).To(Succeed())

	ctx := WithDialContext(context.Background(), peer.DialContext)
	type callRes struct {
		raw json.RawMessage
		err error
	}
	done := make(chan callRes, 1)
	go func() {
		raw, err := AuthoringCall(ctx, p, id, token, workflowTestID(), AuthoringInvocation{Request: importer.AuthoringRequest{Action: "submit"}, InvocationCheckout: "/controlled"})
		done <- callRes{raw: raw, err: err}
	}()
	Eventually(entered).Should(BeClosed())
	releaseOnce.Do(func() { close(release) })
	var res callRes
	Eventually(done).Should(Receive(&res))
	Expect(res.err).To(Succeed())
	Expect(string(res.raw)).To(Equal(`{"saved":true}`))

	cancelled, stop := context.WithCancel(ctx)
	stop()
	_, e = AuthoringCall(cancelled, p, id, token, workflowTestID(), AuthoringInvocation{Request: importer.AuthoringRequest{Action: "show"}})
	Expect(e).To(HaveOccurred())
})

var _ = It("Task01102 AWC02 verified authoring client accepts queued generation only and rejects other status or invalid proof", Label("unit"), func() {
	p := service.Profile{LibraryID: "library", ProfileID: "profile", ControlKey: strings.Repeat("cd", 32)}
	id := service.Identity{LibraryID: p.LibraryID, ProfileID: p.ProfileID, InstanceID: "instance", API: service.APIVersion, ControlReady: true}
	var status atomic.Int64
	var validProof atomic.Bool
	status.Store(http.StatusOK)
	validProof.Store(true)
	peer, _ := startMemHTTPServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	id.Endpoint = peer.URL()
	token, e := sec.Secret()
	Expect(e).To(Succeed())
	ctx := WithDialContext(context.Background(), peer.DialContext)
	for _, action := range []string{"generate", "submit"} {
		for _, code := range []int{http.StatusOK, http.StatusAccepted, http.StatusNoContent} {
			status.Store(int64(code))
			_, e := AuthoringCall(ctx, p, id, token, workflowTestID(), AuthoringInvocation{Request: importer.AuthoringRequest{Action: action}})
			if code == http.StatusOK || action == "generate" && code == http.StatusAccepted {
				Expect(e).To(Succeed())
			} else {
				Expect(e).To(HaveOccurred())
			}
		}
	}
	status.Store(http.StatusAccepted)
	validProof.Store(false)
	_, e = AuthoringCall(ctx, p, id, token, workflowTestID(), AuthoringInvocation{Request: importer.AuthoringRequest{Action: "generate"}})
	Expect(e).To(HaveOccurred())
})
