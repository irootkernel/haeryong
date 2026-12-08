package localcontrol

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http/httptest"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

func workflowTestID() string { id, e := service.NewID(); Expect(e).NotTo(HaveOccurred()); return id }

func workflowMemoryFixture() (*storagetest.MemoryStore, *HTTP, *loopbackPipeListener, service.Profile, service.Identity, string, string) {
	ctx := context.Background()
	store := storagetest.New()
	core := appauth.New(store)
	pair, e := core.CreatePairing(ctx, "http://127.0.0.1:9270", "owner workflow fixture", "fixture")
	Expect(e).NotTo(HaveOccurred())
	_, e = core.BootstrapDecide(ctx, domain.PairingDecision{ID: pair.ID, Code: pair.Code, Origin: pair.Origin, ETag: pair.ETag, OperationID: workflowTestID(), Action: "approve"})
	Expect(e).NotTo(HaveOccurred())
	redeemed, e := core.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
	Expect(e).NotTo(HaveOccurred())
	health, e := store.Health(ctx)
	Expect(e).NotTo(HaveOccurred())
	profile := service.Profile{
		Name:         "workflow",
		ProfileID:    health.Library.ProfileID,
		LibraryID:    health.Library.ID,
		ControlKey:   strings.Repeat("ef", 32),
		StorageState: "ready",
	}
	ln := newLoopbackPipeListener(0)
	endpoint := &HTTP{
		Auth:   core,
		Listen: func(string, string) (net.Listener, error) { return ln, nil },
	}
	id := service.Identity{InstanceID: workflowTestID(), LibraryID: profile.LibraryID, ProfileID: profile.ProfileID, API: service.APIVersion, Storage: service.StorageState{Ready: true}}
	id, e = endpoint.Start(ctx, profile, id, 0, func() {})
	Expect(e).NotTo(HaveOccurred())
	DeferCleanup(func() { Expect(endpoint.Close(ctx)).To(Succeed()); Expect(<-endpoint.Done()).To(Succeed()) })
	return store, endpoint, ln, profile, id, redeemed.Token, health.Library.UnfiledProjectID
}

func workflowRequest(project string) (appauth.WorkflowGrantRequest, string) {
	secret, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	return appauth.WorkflowGrantRequest{BindingID: workflowTestID(), CredentialID: workflowTestID(), TokenVerifier: sec.Verifier("workflow", secret), Workflow: "generation", ProjectID: project, ProviderID: "codex", SourceSelection: []byte(`{}`)}, secret
}

type workflowAuthFailureStore struct {
	app.Store
	cause error
}

func (s workflowAuthFailureStore) Write(context.Context, func(app.WriteTx) error) error {
	return s.cause
}

type workflowUnreadBody struct{ reads int }

func (b *workflowUnreadBody) Read([]byte) (int, error) { b.reads++; return 0, io.EOF }

var _ = It("GGR09 workflow preauthentication preserves transient store503 versus session401 and nonowner403 without consuming content", Label("integration"), func() {
	store, endpoint, ln, profile, id, owner, project := workflowMemoryFixture()
	input, workflowToken := workflowRequest(project)
	_, e := IssueWorkflowGrant(WithDialContext(context.Background(), ln.DialContext), profile, id, owner, workflowTestID(), input)
	Expect(e).NotTo(HaveOccurred())
	check := func(h *HTTP, token string, status int, code string) {
		body := &workflowUnreadBody{}
		nonce := strings.Repeat("b", 64)
		key := workflowTestID()
		req := httptest.NewRequest("POST", workflowGrantsPath, body)
		req.RemoteAddr = "127.0.0.1:40000"
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("X-Haeryong-Nonce", nonce)
		req.Header.Set("Idempotency-Key", key)
		req.Header.Set("X-Haeryong-Proof", workflowRequestProof(profile, id, nonce, "POST", workflowGrantsPath, key, token, nil))
		response := httptest.NewRecorder()
		h.workflowGrant(response, req, profile, id)
		Expect(response.Code).To(Equal(status))
		Expect(body.reads).To(BeZero())
		var failure struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(response.Body.Bytes(), &failure)).To(Succeed())
		Expect(failure.Error.Code).To(Equal(code))
		Expect(response.Header().Get("X-Haeryong-Proof")).To(Equal(workflowResponseProof(profile, nonce, status, response.Body.Bytes())))
	}
	for _, test := range []struct {
		cause  error
		status int
		code   string
	}{
		{errors.New("controlled auth storage unavailable"), 503, "SERVICE_RECOVERING"}, {context.DeadlineExceeded, 503, "SERVICE_RECOVERING"},
		{sec.ErrRequired, 401, "AUTH_REQUIRED"}, {sec.ErrExpired, 401, "AUTH_REQUIRED"}, {sec.ErrRevoked, 401, "AUTH_REQUIRED"}, {domain.ErrDenied, 403, "FORBIDDEN"},
	} {
		h := &HTTP{Auth: appauth.New(workflowAuthFailureStore{Store: store, cause: test.cause})}
		check(h, owner, test.status, test.code)
	}
	// This is an actual issued workflow credential, not an owner inference.
	check(endpoint, workflowToken, 403, "FORBIDDEN")

	// Non-loopback peer address is rejected with 403 before consuming body or mutating state (retained from GGR02 wire check).
	peerBody := &workflowUnreadBody{}
	peerNonce := strings.Repeat("c", 64)
	peerKey := workflowTestID()
	peerReq := httptest.NewRequest("POST", workflowGrantsPath, peerBody)
	peerReq.RemoteAddr = "192.0.2.1:1"
	peerReq.Header.Set("Authorization", "Bearer "+owner)
	peerReq.Header.Set("X-Haeryong-Nonce", peerNonce)
	peerReq.Header.Set("Idempotency-Key", peerKey)
	peerReq.Header.Set("X-Haeryong-Proof", workflowRequestProof(profile, id, peerNonce, "POST", workflowGrantsPath, peerKey, owner, nil))
	peerResp := httptest.NewRecorder()
	endpoint.workflowGrant(peerResp, peerReq, profile, id)
	Expect(peerResp.Code).To(Equal(403))
	Expect(peerBody.reads).To(BeZero())
})
