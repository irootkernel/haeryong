package localcontrol

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appauth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/recovery"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/tests/contracts"
)

type noopAuthoringHandler struct{}

func (noopAuthoringHandler) Request(context.Context, string, string, string, importer.AuthoringRequest) (domain.Response, error) {
	return domain.Response{Status: http.StatusOK, Body: []byte(`{"ok":true}`)}, nil
}
func (noopAuthoringHandler) ValidateSelection(context.Context, string, importer.AuthoringRequest) error {
	return nil
}

var _ = It("T-019-03-02 dispatches all 10 /local/v1 operations in operation-manifest.json and rejects invalid method/path pairs", Label("unit"), func() {
	var manifest struct {
		Operations []struct {
			ID     string `json:"id"`
			Method string `json:"method"`
			Path   string `json:"path"`
		} `json:"operations"`
	}
	Expect(json.Unmarshal([]byte(contracts.OperationManifest), &manifest)).To(Succeed())

	pipe := newLoopbackPipeListener(19488)
	defer pipe.Close()

	store := storagetest.New()
	core := appauth.New(store)
	lc := &HTTP{
		Listen:           func(string, string) (net.Listener, error) { return pipe, nil },
		Auth:             core,
		authoringHandler: noopAuthoringHandler{},
		Copies:           &recovery.Service{},
	}
	profile := service.Profile{
		LibraryID:  "parity-lib",
		ProfileID:  "parity-profile",
		ControlKey: strings.Repeat("ab", 32),
	}
	id := service.Identity{
		LibraryID:  profile.LibraryID,
		ProfileID:  profile.ProfileID,
		InstanceID: "parity-instance",
		API:        service.APIVersion,
		Storage:    service.StorageState{Ready: true, State: "ready"},
	}
	started, err := lc.Start(context.Background(), profile, id, 19488, func() {})
	Expect(err).NotTo(HaveOccurred())
	defer lc.Close(context.Background())

	client := &http.Client{Transport: &http.Transport{DialContext: pipe.DialContext}}
	nonce := strings.Repeat("01", 32)

	// Create a real owner session before dispatching so pairing and workflow-grant
	// requests pass authentication and reach route/method dispatch.
	ctx := context.Background()
	created, err := core.CreatePairing(ctx, "http://127.0.0.1:9270", "lc-owner", "127.0.0.1")
	Expect(err).NotTo(HaveOccurred())
	opID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	_, err = core.BootstrapDecide(ctx, domain.PairingDecision{
		ID: created.ID, Code: created.Code, Origin: "http://127.0.0.1:9270", ETag: created.ETag, OperationID: opID, Action: "approve",
	})
	Expect(err).NotTo(HaveOccurred())
	polled, err := core.Poll(ctx, created.ID, created.PollingSecret, "http://127.0.0.1:9270")
	Expect(err).NotTo(HaveOccurred())

	localCount := 0
	for _, op := range manifest.Operations {
		if !strings.HasPrefix(op.Path, "/local/v1/") {
			continue
		}
		localCount++
		concrete := strings.ReplaceAll(op.Path, "{id}", "11111111-1111-4111-8111-111111111111")
		req, err := http.NewRequest(op.Method, started.Endpoint+concrete, nil)
		Expect(err).NotTo(HaveOccurred())
		if op.Path == identityPath || op.Path == stopPath {
			req.Header.Set("X-Haeryong-Nonce", nonce)
			req.Header.Set("X-Haeryong-Proof", requestProof(profile.ControlKey, nonce, op.Method, concrete, id.InstanceID))
		} else if op.Path == pairingsPath || strings.HasPrefix(op.Path, pairingsPath+"/") {
			key := ""
			etag := ""
			if op.Method == http.MethodPost {
				key = "88888888-8888-4888-8888-888888888888"
				etag = `"etag-parity"`
				req.Header.Set("Idempotency-Key", key)
				req.Header.Set("If-Match", etag)
			}
			req.Header.Set("X-Haeryong-Nonce", nonce)
			req.Header.Set("X-Haeryong-Proof", bootstrapProof(profile.ControlKey, nonce, id.InstanceID, op.Method, concrete, key, etag, nil))
		} else if op.Path == workflowGrantsPath || strings.HasPrefix(op.Path, workflowGrantsPath+"/") {
			key := "99999999-9999-4999-8999-999999999999"
			req.Header.Set("Authorization", "Bearer "+polled.Token)
			req.Header.Set("Idempotency-Key", key)
			req.Header.Set("X-Haeryong-Nonce", nonce)
			req.Header.Set("X-Haeryong-Proof", workflowRequestProof(profile, id, nonce, op.Method, concrete, key, polled.Token, nil))
		} else if op.Path == copiesPath {
			key := "77777777-7777-4777-8777-777777777777"
			req.Header.Set("Authorization", "Bearer "+polled.Token)
			req.Header.Set("Idempotency-Key", key)
			req.Header.Set("X-Haeryong-Nonce", nonce)
			req.Header.Set("X-Haeryong-Proof", copyRequestProof(profile, id, nonce, key, polled.Token, nil))
		}
		resp, err := client.Do(req)
		Expect(err).NotTo(HaveOccurred(), "%s %s", op.Method, concrete)
		buf := make([]byte, 2048)
		n, _ := resp.Body.Read(buf)
		_ = resp.Body.Close()
		body := string(buf[:n])
		if op.Path != authoringPath && op.Path != managerMCPToolPath {
			Expect(resp.StatusCode).NotTo(Equal(http.StatusUnauthorized), "local op %s (%s %s) failed auth with 401", op.ID, op.Method, concrete)
		}
		if resp.StatusCode == http.StatusNotFound {
			Expect(op.Path).To(BeElementOf(
				workflowGrantsPath+"/{id}",
				workflowGrantsPath+"/{id}/revoke",
			), "local op %s (%s %s) returned unexpected 404: %s", op.ID, op.Method, concrete, body)
			Expect(body).To(ContainSubstring(`"code":"NOT_FOUND"`), "local op %s (%s %s) 404 body: %s", op.ID, op.Method, concrete, body)
		}
		Expect(resp.StatusCode).NotTo(Equal(http.StatusMethodNotAllowed), "local op %s (%s %s) returned 405", op.ID, op.Method, concrete)
		if op.Path == identityPath || op.Path == stopPath {
			Expect(resp.StatusCode).To(Equal(http.StatusOK), "%s %s", op.Method, concrete)
		}
	}
	Expect(localCount).To(Equal(11))

	invalid := []struct {
		method string
		path   string
		sign   bool
	}{
		{http.MethodPost, "/local/v1/identity", false},
		{http.MethodGet, "/local/v1/stop", false},
		{http.MethodGet, "/local/v1/unregistered", false},
		{http.MethodGet, "/local/v1/authoring", false},
		{http.MethodGet, "/local/v1/copy-requests", false},
		{http.MethodDelete, "/local/v1/workflow-grants", true},
	}
	for _, tc := range invalid {
		req, err := http.NewRequest(tc.method, started.Endpoint+tc.path, nil)
		Expect(err).NotTo(HaveOccurred())
		if tc.sign {
			key := "99999999-9999-4999-8999-999999999999"
			req.Header.Set("Authorization", "Bearer "+polled.Token)
			req.Header.Set("Idempotency-Key", key)
			req.Header.Set("X-Haeryong-Nonce", nonce)
			req.Header.Set("X-Haeryong-Proof", workflowRequestProof(profile, id, nonce, tc.method, tc.path, key, polled.Token, nil))
		}
		resp, err := client.Do(req)
		Expect(err).NotTo(HaveOccurred(), "%s %s", tc.method, tc.path)
		_ = resp.Body.Close()
		Expect(resp.StatusCode).To(SatisfyAny(Equal(http.StatusNotFound), Equal(http.StatusMethodNotAllowed)),
			"invalid local route %s %s returned %d", tc.method, tc.path, resp.StatusCode)
	}
})
