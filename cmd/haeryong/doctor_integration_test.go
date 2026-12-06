package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/client"
	config "haeryong.local/haeryong/internal/application/configuration"
	app "haeryong.local/haeryong/internal/application/storage"
	sec "haeryong.local/haeryong/internal/security/session"
)

var _ = It("TestActualCLIPrivateIngressDoctorUsesCapturedOriginAndHonestSnapshot", Label("integration"), func() {
	t := GinkgoT()
	var trapRequests atomic.Int64
	trap := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { trapRequests.Add(1); w.WriteHeader(500) }))
	defer trap.Close()
	value, e := config.Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
	Expect(e).NotTo(HaveOccurred())
	network := value["network"].(map[string]any)
	network["remote_enabled"] = true
	network["external_base_url"] = "https://unprobed.invalid:9271"
	network["allowed_origins"] = []any{"http://127.0.0.1:9270", "https://unprobed.invalid:9271"}
	network["renderer_mappings"] = []any{map[string]any{"version_id": "00000000-0000-0000-0000-000000000001", "origin": "https://unprobed.invalid:9291", "upstream": trap.URL, "reassignable": false}}
	Expect(config.Validate(value)).To(Succeed())
	token, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	var revision atomic.Int64
	revision.Store(7)
	var mu sync.Mutex
	paths := []string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			w.WriteHeader(401)
			return
		}
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/capabilities":
			w.Write([]byte(`{"data":{"library_id":"doctor-library","runtime_generation":"fixture"}}`))
		case "/api/v1/session":
			w.Write([]byte(`{"data":{"library_id":"doctor-library","principal_id":"owner","scope":{"kind":"owner"}}}`))
		case "/api/v1/status":
			w.Write([]byte(`{"data":{"config_revision":7,"listener":{"endpoint":"http://127.0.0.1:9490","ephemeral_override":true},"big_counter":9223372036854775807,"source":{"available":false,"reason":"not_observed"}}}`))
		case "/api/v1/configuration":
			json.NewEncoder(w).Encode(map[string]any{"data": config.View{ConfigRevision: revision.Load(), Value: config.Canonical(value)}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	root := t.TempDir()
	credential := filepath.Join(root, "owner.json")
	Expect(client.SaveCredential(credential, client.Credential{Endpoint: server.URL, Profile: "fixture", LibraryID: "doctor-library", Token: token})).To(Succeed())
	flags := []string{"--profile", "fixture", "--client-dir", root, "--credential", credential, "--json"}
	out := cli(t, 0, append([]string{"doctor"}, flags...)...)
	var result struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	Expect(json.Unmarshal(out, &result)).To(Succeed())
	Expect(string(result.Data["big_counter"])).To(Equal("9223372036854775807"))
	var checks doctorEndpoints
	Expect(json.Unmarshal(result.Data["endpoint_checks"], &checks)).To(Succeed())
	Expect(checks.ConnectedEndpoint).To(Equal(server.URL))
	Expect(checks.RuntimeLocalEndpoint).To(Equal("http://127.0.0.1:9490"))
	Expect(checks.ConfiguredLocalEndpoint).To(Equal("http://127.0.0.1:9270"))
	Expect(checks.EphemeralOverride).To(BeTrue())
	Expect(checks.RendererMappings).To(HaveLen(1))
	Expect(checks.RendererMappings[0].Supported).To(BeTrue())
	Expect(checks.Reachability).To(Equal(map[string]string{"connected_endpoint": "verified", "other_endpoints": "not_tested"}))
	Expect(trapRequests.Load()).To(BeZero())
	mu.Lock()
	observed := append([]string(nil), paths...)
	mu.Unlock()
	Expect(observed).To(Equal([]string{"GET /api/v1/capabilities", "GET /api/v1/session", "GET /api/v1/status", "GET /api/v1/configuration"}))
	cli(t, 3, append([]string{"doctor", "--endpoint", trap.URL}, flags...)...)
	Expect(trapRequests.Load()).To(BeZero())

	revision.Store(8)
	out = cli(t, 4, append([]string{"doctor"}, flags...)...)
	var failure struct {
		Data  any `json:"data"`
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	Expect(json.Unmarshal(out, &failure)).To(Succeed())
	Expect(failure.Data).To(BeNil())
	Expect(failure.Error.Message).To(ContainSubstring("retry doctor"))
	Expect(trapRequests.Load()).To(BeZero())

	// Status keeps its previous surface even when a doctor snapshot would retry.
	out = cli(t, 0, append([]string{"status"}, flags...)...)
	result.Data = nil
	Expect(json.Unmarshal(out, &result)).To(Succeed())
	Expect(result.Data).NotTo(HaveKey("endpoint_checks"))
})
