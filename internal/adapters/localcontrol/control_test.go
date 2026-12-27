package localcontrol

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
)

var _ = It("TestReplayAndIdentityMismatchRejected", Label("unit"), func() {
	p := service.Profile{LibraryID: "library", ProfileID: "profile", ControlKey: strings.Repeat("ab", 32)}
	id := service.Identity{LibraryID: p.LibraryID, ProfileID: p.ProfileID, InstanceID: "instance", API: service.APIVersion, ControlReady: true, Storage: service.StorageState{State: "pending_task_002_02"}}
	var captured []byte
	var capturedProof string
	var mode atomic.Value
	mode.Store("live")
	ln, _ := startMemHTTPServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actual := id
		cur := mode.Load().(string)
		if cur == "wrong_library" {
			actual.LibraryID = "other"
		}
		if cur == "wrong_profile" {
			actual.ProfileID = "other"
		}
		if cur == "wrong_api" {
			actual.API = "unsupported"
		}
		if cur == "wrong_instance" {
			actual.InstanceID = "old"
		}
		body, _ := json.Marshal(actual)
		proof := signature(p.ControlKey, "response", r.Header.Get("X-Haeryong-Nonce"), body)
		if cur == "replay" {
			body = captured
			proof = capturedProof
		} else {
			captured = body
			capturedProof = proof
		}
		w.Header().Set("X-Haeryong-Proof", proof)
		w.Write(body)
	}))
	id.Endpoint = ln.URL()
	ctx := WithDialContext(context.Background(), ln.DialContext)
	{
		_, err := Verify(ctx, p, id)
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}

	for _, candidate := range []string{"replay", "wrong_library", "wrong_profile", "wrong_api", "wrong_instance"} {
		mode.Store(candidate)
		_, err := Verify(ctx, p, id)
		Expect(err == nil).To(BeFalse(), func() string { return fmt.Sprintf("accepted %s response", candidate) })
	}
})

var _ = It("TestEndpointValidationDoesNotFollowRedirectOrProxy", Label("unit"), func() {
	t := GinkgoT()

	for _, endpoint := range []string{"https://127.0.0.1:9270", "http://localhost:9270", "http://127.0.0.1:0", "http://127.0.0.1:9270/", "http://user@127.0.0.1:9270", "http://127.0.0.1:9270?x=y", "http://127.0.0.1:9270#fragment"} {
		_, err := endpointURL(endpoint)
		Expect(err == nil).To(BeFalse(), func() string { return fmt.Sprintf("accepted invalid endpoint %s", endpoint) })
	}
	p := service.Profile{LibraryID: "library", ProfileID: "profile", ControlKey: strings.Repeat("ab", 32)}
	var targetHit atomic.Bool
	targetLn, _ := startMemHTTPServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targetHit.Store(true) }))
	redirectLn, _ := startMemHTTPServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, targetLn.URL(), http.StatusFound)
	}))
	t.Setenv("HTTP_PROXY", targetLn.URL())
	id := service.Identity{LibraryID: p.LibraryID, ProfileID: p.ProfileID, InstanceID: "instance", API: service.APIVersion, Endpoint: redirectLn.URL(), ControlReady: true}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == targetLn.Addr().String() {
			return targetLn.DialContext(ctx, network, address)
		}
		if address == redirectLn.Addr().String() {
			return redirectLn.DialContext(ctx, network, address)
		}
		return nil, fmt.Errorf("unexpected dial %s", address)
	}
	_, err := Verify(WithDialContext(context.Background(), dial), p, id)
	Expect(err == nil).To(BeFalse(), func() string { return fmt.Sprint("redirect accepted") })
	Expect(targetHit.Load()).To(BeFalse(), func() string { return fmt.Sprint("credential proof forwarded to proxy or redirect target") })
})

var _ = It("TestLocalEndpointPortBoundaries", Label("unit"), func() {
	for _, test := range []struct {
		endpoint string
		valid    bool
	}{
		{"http://127.0.0.1:1", false}, {"http://127.0.0.1:1023", false},
		{"http://127.0.0.1:1024", true}, {"http://127.0.0.1:9000", true},
		{"http://127.0.0.1:9999", true}, {"http://127.0.0.1:65535", true},
		{"http://127.0.0.1:65536", false},
	} {
		_, err := endpointURL(test.endpoint)
		Expect((err == nil) != test.valid).To(BeFalse(), func() string { return fmt.Sprintf("endpoint %s valid=%v error=%v", test.endpoint, test.valid, err) })
	}
})

var _ = It("T-016-03 GET /health/live returns 200 live JSON and rejects non-GET methods", Label("unit"), func() {
	ln := newLoopbackPipeListener(0)
	p := service.Profile{LibraryID: "library", ProfileID: "profile", ControlKey: strings.Repeat("ab", 32)}
	id := service.Identity{LibraryID: p.LibraryID, ProfileID: p.ProfileID, InstanceID: "instance", API: service.APIVersion}
	srv := &HTTP{Listen: func(string, string) (net.Listener, error) { return ln, nil }}
	started, err := srv.Start(context.Background(), p, id, 0, func() {})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { Expect(srv.Close(context.Background())).To(Succeed()) })

	client := ln.HTTPClient()
	resp, err := client.Get(started.Endpoint + "/health/live")
	Expect(err).NotTo(HaveOccurred())
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())
	Expect(resp.StatusCode).To(Equal(http.StatusOK))
	Expect(resp.Header.Get("Content-Type")).To(Equal("application/json"))
	Expect(string(body)).To(Equal("{\"live\":true}\n"))

	postResp, err := client.Post(started.Endpoint+"/health/live", "application/json", nil)
	Expect(err).NotTo(HaveOccurred())
	postResp.Body.Close()
	Expect(postResp.StatusCode).To(Equal(http.StatusMethodNotAllowed))
})

var _ = It("TestLocalControlRejectsPresentEmptyOriginAndAnyForwardedHeader", Label("unit"), func() {
	store := storagetest.New()
	health, err := store.Health(context.Background())
	Expect(err).NotTo(HaveOccurred())
	ln := newLoopbackPipeListener(0)
	p := service.Profile{
		Name:         "header-guard",
		LibraryID:    health.Library.ID,
		ProfileID:    health.Library.ProfileID,
		ControlKey:   strings.Repeat("ab", 32),
		StorageState: "ready",
	}
	id := service.Identity{
		LibraryID:  p.LibraryID,
		ProfileID:  p.ProfileID,
		InstanceID: "instance-header-guard",
		API:        service.APIVersion,
		Storage:    service.StorageState{Ready: true, State: "ready"},
	}
	srv := &HTTP{
		Auth:   appauth.New(store),
		Listen: func(string, string) (net.Listener, error) { return ln, nil },
	}
	started, err := srv.Start(context.Background(), p, id, 0, func() {})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { Expect(srv.Close(context.Background())).To(Succeed()) })

	client := ln.HTTPClient()
	nonce := strings.Repeat("ef", 32)
	op, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	body, err := json.Marshal(map[string]string{"device_label": "cli-guard", "origin": started.Endpoint})
	Expect(err).NotTo(HaveOccurred())
	ownerProof := ownerSessionRequestProof(p, started, nonce, http.MethodPost, ownerSessionsPath, op, body)
	idProof := requestProof(p.ControlKey, nonce, http.MethodGet, identityPath, started.InstanceID)

	forbiddenCases := []struct {
		name  string
		key   string
		value string
	}{
		{name: "empty Origin", key: "Origin", value: ""},
		{name: "non-empty Origin", key: "Origin", value: started.Endpoint},
		{name: "X-Forwarded-Port", key: "X-Forwarded-Port", value: "443"},
		{name: "empty X-Forwarded-For", key: "X-Forwarded-For", value: ""},
		{name: "empty Forwarded", key: "Forwarded", value: ""},
		{name: "non-empty Forwarded", key: "Forwarded", value: "for=127.0.0.1"},
		{name: "custom X-Forwarded-Prefix", key: "X-Forwarded-Prefix", value: "/proxy"},
	}

	for _, tc := range forbiddenCases {
		// Control middleware rejects before handler dispatch on /local/v1/owner-sessions.
		req, err := http.NewRequest(http.MethodPost, started.Endpoint+ownerSessionsPath, bytes.NewReader(body))
		Expect(err).NotTo(HaveOccurred())
		req.Header["Content-Type"] = []string{"application/json"}
		req.Header["X-Haeryong-Nonce"] = []string{nonce}
		req.Header["X-Haeryong-Proof"] = []string{ownerProof}
		req.Header["Idempotency-Key"] = []string{op}
		req.Header[tc.key] = []string{tc.value}
		resp, err := client.Do(req)
		Expect(err).NotTo(HaveOccurred(), tc.name)
		resp.Body.Close()
		Expect(resp.StatusCode).To(Equal(http.StatusForbidden), "owner-sessions must reject %s", tc.name)

		// Control middleware also rejects on /local/v1/identity.
		idReq, err := http.NewRequest(http.MethodGet, started.Endpoint+identityPath, nil)
		Expect(err).NotTo(HaveOccurred())
		idReq.Header["X-Haeryong-Nonce"] = []string{nonce}
		idReq.Header["X-Haeryong-Proof"] = []string{idProof}
		idReq.Header[tc.key] = []string{tc.value}
		idResp, err := client.Do(idReq)
		Expect(err).NotTo(HaveOccurred(), tc.name)
		idResp.Body.Close()
		Expect(idResp.StatusCode).To(Equal(http.StatusForbidden), "identity must reject %s", tc.name)
	}

	// Clean signed loopback request without Origin or Forwarded/X-Forwarded-* succeeds (201).
	cleanReq, err := http.NewRequest(http.MethodPost, started.Endpoint+ownerSessionsPath, bytes.NewReader(body))
	Expect(err).NotTo(HaveOccurred())
	cleanReq.Header.Set("Content-Type", "application/json")
	cleanReq.Header.Set("X-Haeryong-Nonce", nonce)
	cleanReq.Header.Set("X-Haeryong-Proof", ownerProof)
	cleanReq.Header.Set("Idempotency-Key", op)
	cleanResp, err := client.Do(cleanReq)
	Expect(err).NotTo(HaveOccurred())
	cleanResp.Body.Close()
	Expect(cleanResp.StatusCode).To(Equal(http.StatusCreated))
})

type logLineChan chan string

func (c logLineChan) Write(p []byte) (int, error) {
	c <- string(p)
	return len(p), nil
}

var _ = It("HR-01 rejects Haeryong-Companion-Origin on /health/live and /local/v1/* with 403 companion_origin_rejected", Label("unit"), func() {
	Expect(forbiddenLoopbackHeaderReason(http.Header{"Haeryong-Companion-Origin": {"http://127.0.0.1:9271"}})).To(Equal("companion_origin_rejected"))
	Expect(forbiddenLoopbackHeaderReason(http.Header{"Haeryong-Companion-Origin": {""}})).To(Equal("companion_origin_rejected"))
	Expect(forbiddenLoopbackHeaderReason(http.Header{"haeryong-companion-origin": {"1"}})).To(Equal("companion_origin_rejected"))

	store := storagetest.New()
	health, err := store.Health(context.Background())
	Expect(err).NotTo(HaveOccurred())
	ln := newLoopbackPipeListener(0)
	logCh := make(logLineChan, 16)
	p := service.Profile{
		Name:         "companion-guard",
		LibraryID:    health.Library.ID,
		ProfileID:    health.Library.ProfileID,
		ControlKey:   strings.Repeat("ab", 32),
		StorageState: "ready",
	}
	id := service.Identity{
		LibraryID:  p.LibraryID,
		ProfileID:  p.ProfileID,
		InstanceID: "instance-companion-guard",
		API:        service.APIVersion,
		Storage:    service.StorageState{Ready: true, State: "ready"},
	}
	srv := &HTTP{
		Auth:   appauth.New(store),
		Listen: func(string, string) (net.Listener, error) { return ln, nil },
		Log:    logCh,
	}
	started, err := srv.Start(context.Background(), p, id, 0, func() {})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { Expect(srv.Close(context.Background())).To(Succeed()) })

	client := ln.HTTPClient()
	nonce := strings.Repeat("cd", 32)
	idProof := requestProof(p.ControlKey, nonce, http.MethodGet, identityPath, started.InstanceID)

	for _, val := range []string{"http://127.0.0.1:9271", "1", ""} {
		liveReq, err := http.NewRequest(http.MethodGet, started.Endpoint+livePath, nil)
		Expect(err).NotTo(HaveOccurred())
		liveReq.Header["Haeryong-Companion-Origin"] = []string{val}
		liveResp, err := client.Do(liveReq)
		Expect(err).NotTo(HaveOccurred())
		liveResp.Body.Close()
		Expect(liveResp.StatusCode).To(Equal(http.StatusForbidden), "live val=%q", val)
		Expect(<-logCh).To(ContainSubstring(`"reason_code":"companion_origin_rejected"`), "live val=%q", val)

		idReq, err := http.NewRequest(http.MethodGet, started.Endpoint+identityPath, nil)
		Expect(err).NotTo(HaveOccurred())
		idReq.Header["X-Haeryong-Nonce"] = []string{nonce}
		idReq.Header["X-Haeryong-Proof"] = []string{idProof}
		idReq.Header["Haeryong-Companion-Origin"] = []string{val}
		idResp, err := client.Do(idReq)
		Expect(err).NotTo(HaveOccurred())
		idResp.Body.Close()
		Expect(idResp.StatusCode).To(Equal(http.StatusForbidden), "identity val=%q", val)
		Expect(<-logCh).To(ContainSubstring(`"reason_code":"companion_origin_rejected"`), "identity val=%q", val)
	}
})
