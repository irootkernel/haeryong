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

var _ = It("TestProductHandlerLoopbackSeparationAndLocalDoctorGuidance", Label("unit"), func() {
	base, err := config.Decode(bytes.NewReader(app.DefaultConfiguration()), "json")
	Expect(err).NotTo(HaveOccurred())

	// Valid loopback management handler with non-colliding renderer_mappings succeeds.
	candidate, err := config.Decode(bytes.NewReader(config.Canonical(base)), "json")
	Expect(err).NotTo(HaveOccurred())
	candidate["network"].(map[string]any)["renderer_mappings"] = []any{
		map[string]any{"version_id": "00000000-0000-0000-0000-000000000001", "origin": "https://node.tailnet.ts.net:9291", "upstream": "http://127.0.0.1:9291", "reassignable": false},
	}
	_, err = productHandler(appauth.New(nil), "http://127.0.0.1:9270", config.Canonical(candidate))
	Expect(err).NotTo(HaveOccurred())

	// Collision between local listener and renderer mapping upstream fails construction.
	colliding, err := config.Decode(bytes.NewReader(config.Canonical(base)), "json")
	Expect(err).NotTo(HaveOccurred())
	colliding["network"].(map[string]any)["renderer_mappings"] = []any{
		map[string]any{"version_id": "00000000-0000-0000-0000-000000000001", "origin": "https://node.tailnet.ts.net:9291", "upstream": "http://127.0.0.1:9270", "reassignable": false},
	}
	_, err = productHandler(appauth.New(nil), "http://127.0.0.1:9270", config.Canonical(colliding))
	Expect(err).To(HaveOccurred())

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

var _ = It("TestProductHandlerLoopbackOnlyAcceptsLocalEndpoint", Label("unit"), func() {
	auth := appauth.New(storagetest.New())
	_, e := productHandler(auth, "http://127.0.0.1:9443", app.DefaultConfiguration())
	Expect(e).NotTo(HaveOccurred())
})
