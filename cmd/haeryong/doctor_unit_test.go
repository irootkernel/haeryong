package main

import (
	"bytes"
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appauth "haeryong.local/haeryong/internal/application/auth"
	config "haeryong.local/haeryong/internal/application/configuration"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
)

var _ = It("TestProductHandlerHostSeparationExplicit443AndLocalDoctorGuidance", Label("unit"), func() {
	base, err := config.Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
	Expect(err).NotTo(HaveOccurred())

	// Explicit external HTTPS 443 on 127.0.0.1 and IP literal succeed when local listener is 127.0.0.1:9270.
	for _, validExternal := range []struct {
		ext, mapOrigin, mapUpstream string
	}{
		{"https://127.0.0.1:443", "https://127.0.0.1:9291", "http://127.0.0.1:9292"},
		{"https://100.64.0.1:443", "https://100.64.0.1:9291", "http://127.0.0.1:9291"},
		{"https://Node.Tailnet.ts.net:443", "https://Node.Tailnet.ts.net:09291", "http://127.0.0.1:9291"},
	} {
		candidate, err := config.Decode(bytes.NewReader(config.Canonical(base)), "json")
		Expect(err).NotTo(HaveOccurred())
		netCfg := candidate["network"].(map[string]any)
		netCfg["remote_enabled"] = true
		netCfg["external_base_url"] = validExternal.ext
		netCfg["allowed_origins"] = []any{"http://127.0.0.1:9270", validExternal.ext}
		netCfg["renderer_mappings"] = []any{
			map[string]any{"version_id": "00000000-0000-0000-0000-000000000001", "origin": validExternal.mapOrigin, "upstream": validExternal.mapUpstream, "reassignable": false},
		}
		_, err = productHandler(appauth.New(nil), "http://127.0.0.1:9270", config.Canonical(candidate))
		Expect(err).NotTo(HaveOccurred(), validExternal.ext)
	}

	// Collisions between local listener and external base URL or renderer mapping origin/upstream fail construction.
	for _, collide := range []func(map[string]any){
		func(netCfg map[string]any) {
			netCfg["remote_enabled"] = true
			netCfg["external_base_url"] = "https://127.0.0.1:09270"
			netCfg["allowed_origins"] = []any{"http://127.0.0.1:9270", "https://127.0.0.1:09270"}
		},
		func(netCfg map[string]any) {
			netCfg["remote_enabled"] = true
			netCfg["external_base_url"] = "https://node.tailnet.ts.net:443"
			netCfg["allowed_origins"] = []any{"http://127.0.0.1:9270", "https://node.tailnet.ts.net:443"}
			netCfg["renderer_mappings"] = []any{
				map[string]any{"version_id": "00000000-0000-0000-0000-000000000001", "origin": "https://NODE.tailnet.ts.net:00443", "upstream": "http://127.0.0.1:9291", "reassignable": false},
			}
		},
		func(netCfg map[string]any) {
			netCfg["renderer_mappings"] = []any{
				map[string]any{"version_id": "00000000-0000-0000-0000-000000000001", "origin": "https://node.tailnet.ts.net:9291", "upstream": "http://127.0.0.1:9270", "reassignable": false},
			}
		},
	} {
		candidate, err := config.Decode(bytes.NewReader(config.Canonical(base)), "json")
		Expect(err).NotTo(HaveOccurred())
		collide(candidate["network"].(map[string]any))
		_, err = productHandler(appauth.New(nil), "http://127.0.0.1:9270", config.Canonical(candidate))
		Expect(err).To(HaveOccurred())
	}

	// Local no-credential doctor failure returns exit code 3; endpointChecks includes local recovery instruction.
	w := newMemWorld()
	root := w.MemDir()
	opt, err := parse([]string{"doctor", "--profile", "missing-cred", "--client-dir", root, "--json"})
	Expect(err).NotTo(HaveOccurred())
	_, _, err = selectedClient(w.Context(), opt)
	Expect(err).To(HaveOccurred())
	code, _, formatted := classifyCommandFailure(opt, err)
	Expect(code).To(Equal(3))
	Expect(formatted.Error()).To(ContainSubstring("credential.json"))
	checks, err := endpointChecks(
		"http://127.0.0.1:9490",
		map[string]json.RawMessage{
			"config_revision": json.RawMessage(`1`),
			"listener":        json.RawMessage(`{"endpoint":"http://127.0.0.1:9490","ephemeral_override":true}`),
		},
		config.View{ConfigRevision: 1, Value: config.Canonical(base)},
	)
	Expect(err).NotTo(HaveOccurred())
	Expect(checks.LocalRecovery["instruction"]).To(ContainSubstring("haeryong daemon run"))
})

var _ = It("TestProductHandlerRefusesExternalHostCollisionWithActualEndpoint", Label("unit"), func() {
	auth := appauth.New(storagetest.New())
	configuration := []byte(`{"network":{"remote_enabled":true,"external_base_url":"https://127.0.0.1:9443","allowed_origins":["http://127.0.0.1:9443","https://127.0.0.1:9443"]}}`)
	_, e := productHandler(auth, "http://127.0.0.1:9443", configuration)
	Expect(e).To(HaveOccurred())
	Expect(e.Error()).To(ContainSubstring("differ"))
	_, e = productHandler(auth, "http://127.0.0.1:9270", configuration)
	Expect(e).NotTo(HaveOccurred())
	_, e = productHandler(auth, "http://127.0.0.1:9443", []byte(`{"network":{"remote_enabled":false}}`))
	Expect(e).NotTo(HaveOccurred())
})
