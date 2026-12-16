package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"path"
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
	w := newMemWorld()
	var trapRequests atomic.Int64
	trapURL := w.RegisterHandler(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		trapRequests.Add(1)
		rw.WriteHeader(500)
	}))
	value, e := config.Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
	Expect(e).NotTo(HaveOccurred())
	network := value["network"].(map[string]any)
	network["remote_enabled"] = true
	network["external_base_url"] = "https://unprobed.invalid:9271"
	network["allowed_origins"] = []any{"http://127.0.0.1:9270", "https://unprobed.invalid:9271"}
	network["renderer_mappings"] = []any{map[string]any{"version_id": "00000000-0000-0000-0000-000000000001", "origin": "https://unprobed.invalid:9291", "upstream": trapURL, "reassignable": false}}
	Expect(config.Validate(value)).To(Succeed())
	token, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	var revision atomic.Int64
	revision.Store(7)
	var mu sync.Mutex
	paths := []string{}
	serverURL := w.RegisterHandler(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health/live" {
			mu.Lock()
			paths = append(paths, r.Method+" "+r.URL.Path)
			mu.Unlock()
			rw.Header().Set("Content-Type", "application/json")
			_, _ = rw.Write([]byte(`{"live":true}`))
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			rw.WriteHeader(401)
			return
		}
		mu.Lock()
		paths = append(paths, r.Method+" "+r.URL.Path)
		mu.Unlock()
		rw.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/capabilities":
			_, _ = rw.Write([]byte(`{"data":{"library_id":"doctor-library","runtime_generation":"fixture","features":{"renderer":true,"html_js_v1":true}}}`))
		case "/api/v1/session":
			_, _ = rw.Write([]byte(`{"data":{"library_id":"doctor-library","principal_id":"owner","scope":{"kind":"owner"}}}`))
		case "/api/v1/status":
			_, _ = rw.Write([]byte(`{"data":{"config_revision":7,"listener":{"endpoint":"http://127.0.0.1:9490","ephemeral_override":true},"big_counter":9223372036854775807,"source":{"available":false,"reason":"not_observed"}}}`))
		case "/api/v1/configuration":
			_ = json.NewEncoder(rw).Encode(map[string]any{"data": config.View{ConfigRevision: revision.Load(), Value: config.Canonical(value)}})
		default:
			rw.WriteHeader(404)
		}
	}))
	root := w.MemDir()
	credential := path.Join(root, "owner.json")
	Expect(w.Env().SaveCredential(credential, client.Credential{Endpoint: serverURL, Profile: "fixture", LibraryID: "doctor-library", Token: token})).To(Succeed())
	flags := []string{"--profile", "fixture", "--client-dir", root, "--credential", credential, "--json"}
	out := wCLI(w, 0, append([]string{"doctor"}, flags...)...)
	var result struct {
		Data map[string]json.RawMessage `json:"data"`
	}
	Expect(json.Unmarshal(out, &result)).To(Succeed())
	Expect(string(result.Data["big_counter"])).To(Equal("9223372036854775807"))
	var checks doctorEndpoints
	Expect(json.Unmarshal(result.Data["endpoint_checks"], &checks)).To(Succeed())
	Expect(checks.ConnectedEndpoint).To(Equal(serverURL))
	Expect(checks.RuntimeLocalEndpoint).To(Equal("http://127.0.0.1:9490"))
	Expect(checks.ConfiguredLocalEndpoint).To(Equal("http://127.0.0.1:9270"))
	Expect(checks.EphemeralOverride).To(BeTrue())
	Expect(checks.RendererMappings).To(HaveLen(1))
	Expect(checks.RendererMappings[0].Supported).To(BeFalse())
	Expect(checks.RendererMappings[0].Reason).To(Equal("legacy_deprecated_single_port_active"))
	Expect(checks.States.Configured.Status).To(Equal("pass"))
	Expect(checks.States.Bound.Status).To(Equal("pass"))
	Expect(checks.States.LocalDelivery.Status).To(Equal("pass"))
	Expect(checks.States.RemoteVerified.Status).To(Equal("not_tested"))
	Expect(checks.Reachability).To(Equal(map[string]string{"connected_endpoint": "verified", "other_endpoints": "not_tested"}))
	Expect(trapRequests.Load()).To(BeZero())
	mu.Lock()
	observed := append([]string(nil), paths...)
	mu.Unlock()
	Expect(observed).To(Equal([]string{"GET /api/v1/capabilities", "GET /api/v1/session", "GET /api/v1/status", "GET /api/v1/configuration", "GET /health/live"}))
	wCLI(w, 3, append([]string{"doctor", "--endpoint", trapURL}, flags...)...)
	Expect(trapRequests.Load()).To(BeZero())

	revision.Store(8)
	out = wCLI(w, 4, append([]string{"doctor"}, flags...)...)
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
})
