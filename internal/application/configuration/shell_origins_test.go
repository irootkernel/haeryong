package configuration

import (
	"encoding/json"
	"errors"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/origins"
)

var _ = It("keeps unreadable renderer ownership out of default startup and unrelated configuration changes", Label("unit"), func() {
	ledgerError := errors.New("renderer ledger could not be read")
	calls := 0
	core := &Service{OriginRecords: func() ([]origins.Record, error) {
		calls++
		return nil, ledgerError
	}}
	old := decodeDefault()
	Expect(core.ValidateRuntimeOrigins(old)).To(Succeed())

	next := Merge(old, map[string]any{"security": map[string]any{"session_idle_seconds": json.Number("1800")}})
	calls = 0
	Expect(core.validateRuntimeOriginChange(old, next)).To(Succeed())
	Expect(calls).To(BeZero())

	registered := Merge(old, map[string]any{"shell_origins": []any{map[string]any{
		"origin": "http://127.0.0.1:17425", "scope": "local", "reader_route_template": "/reader/{version_id}",
	}}})
	Expect(core.ValidateRuntimeOrigins(registered)).To(MatchError(ledgerError))
	Expect(core.validateRuntimeOriginChange(old, registered)).To(MatchError(ledgerError))
	Expect(core.validateRuntimeOriginChange(registered, Merge(registered, map[string]any{
		"security": map[string]any{"session_idle_seconds": json.Number("1800")},
	}))).To(Succeed())
	reconfigured := Merge(old, map[string]any{"network": map[string]any{
		"renderer_pool": map[string]any{"base_port": json.Number("18300"), "count": json.Number("2")},
	}})
	Expect(core.validateRuntimeOriginChange(old, reconfigured)).To(MatchError(ledgerError))
})

var _ = It("validates closed shell-origin registration in both collision directions", Label("unit"), func() {
	entry := func(origin, scope, route string) map[string]any {
		return map[string]any{"origin": origin, "scope": scope, "reader_route_template": route}
	}
	const route = "/cockpit/library/route/{document_id}/{version_id}"
	cfg := decodeDefault()
	delete(cfg, "shell_origins")
	Expect(Validate(cfg)).To(Succeed())
	Expect(ShellOrigins(cfg)).To(BeEmpty())
	local := entry("http://127.0.0.1:17425", "local", route)
	remote := entry("https://Shell.Example:443", "remote", route)
	cfg["shell_origins"] = []any{remote, local}
	Expect(Validate(cfg)).To(Succeed())
	Expect(normalizeShellOrigins(cfg)).To(Succeed())
	Expect(ShellOrigins(cfg)).To(Equal([]ShellOrigin{
		{"http://127.0.0.1:17425", "local", route},
		{"https://shell.example", "remote", route},
	}))
	Expect(ShellOrigins(cfg)[0].ReaderURL("document", "version")).To(Equal("http://127.0.0.1:17425/cockpit/library/route/document/version"))
	for _, invalid := range []map[string]any{
		entry("http://127.0.0.1:17425/path", "local", route),
		entry("http://127.0.0.1", "local", route),
		entry("https://127.1", "remote", route),
		entry("https://127.0.0.1", "remote", route),
		entry("https://localhost:443", "remote", route),
		entry("https://*.example", "remote", route),
		entry("https://user@shell.example", "remote", route),
		entry("https://shell.example?", "remote", route),
		entry("http://127.0.0.1:9271", "local", route),
		entry("http://127.0.0.1:9281", "local", route),
		entry("http://127.0.0.1:17425", "remote", route),
	} {
		cfg["shell_origins"] = []any{invalid}
		Expect(Validate(cfg)).To(MatchError(ContainSubstring("/shell_origins")))
	}
	for _, invalid := range []string{"//external/{version_id}", "/reader//{version_id}", "/../{version_id}",
		"/%2e%2e/{version_id}", "/a%2fb/{version_id}", "/{version_id}/x?y=z", "/{version_id}/x#y",
		"/v-{version_id}", "/{version_id}/{version_id}", "/{document_id}/{document_id}/{version_id}", "/{document_id}"} {
		cfg["shell_origins"] = []any{entry("http://127.0.0.1:17425", "local", invalid)}
		Expect(Validate(cfg)).To(MatchError(ContainSubstring("/shell_origins")))
	}
	cfg["shell_origins"] = []any{remote, entry("https://shell.example", "remote", route)}
	Expect(Validate(cfg)).To(MatchError(ContainSubstring("/shell_origins")))
	cfg["shell_origins"] = []any{local, remote}
	core := &Service{RuntimeEndpoint: "http://127.0.0.1:17425", ListenerOverride: true}
	Expect(core.ValidateRuntimeOrigins(cfg)).To(MatchError(ContainSubstring("/shell_origins")))
	core.RuntimeEndpoint = "http://127.0.0.1:17426"
	core.OriginRecords = func() ([]origins.Record, error) {
		return []origins.Record{{Port: 17427, ExternalOrigins: []string{"https://shell.example"}, State: origins.StateTombstoned}}, nil
	}
	Expect(core.ValidateRuntimeOrigins(cfg)).To(MatchError(ContainSubstring("/shell_origins")))
	cfg["shell_origins"] = []any{local}
	Expect(core.ValidateRuntimeOrigins(cfg)).To(Succeed())
	cfg["network"].(map[string]any)["renderer_pool"] = map[string]any{"base_port": json.Number("17424"), "count": json.Number("2")}
	Expect(Validate(cfg)).To(MatchError(ContainSubstring("/shell_origins")))
})

var _ = It("retains explicit default local port when normalizing shell registration", Label("unit"), func() {
	cfg := decodeDefault()
	cfg["shell_origins"] = []any{map[string]any{"origin": "http://127.0.0.1:80", "scope": "local", "reader_route_template": "/view/{version_id}"}}
	Expect(Validate(cfg)).To(Succeed())
	Expect(normalizeShellOrigins(cfg)).To(Succeed())
	Expect(Validate(cfg)).To(Succeed())
	Expect(strings.Contains(string(Canonical(cfg)), "127.0.0.1:80")).To(BeTrue())
	Expect(ShellOrigins(cfg)[0].Origin).To(Equal("http://127.0.0.1"))
})

var _ = It("F-01 fails closed on unreadable or conflicting ledger when effective --port overrides default listener", Label("unit"), func() {
	ledgerError := errors.New("renderer ledger unreadable")
	old := decodeDefault() // saved network.listener.port == 9270

	// Even with saved listener at 9270, a CLI --port override requires ledger verification.
	core := &Service{
		RuntimeEndpoint:  "http://127.0.0.1:9281",
		ListenerOverride: true,
		OriginRecords: func() ([]origins.Record, error) {
			return nil, ledgerError
		},
	}
	Expect(core.ValidateRuntimeOrigins(old)).To(MatchError(ledgerError))

	// Even without ListenerOverride flag, a non-9270 RuntimeEndpoint fails closed when ledger is unreadable.
	coreNoFlag := &Service{
		RuntimeEndpoint: "http://127.0.0.1:9281",
		OriginRecords: func() ([]origins.Record, error) {
			return nil, ledgerError
		},
	}
	Expect(coreNoFlag.ValidateRuntimeOrigins(old)).To(MatchError(ledgerError))

	// And when the ledger records 9281 as a past renderer port, --port 9281 is rejected.
	coreConflict := &Service{
		RuntimeEndpoint:  "http://127.0.0.1:9281",
		ListenerOverride: true,
		OriginRecords: func() ([]origins.Record, error) {
			return []origins.Record{{Port: 9281, State: origins.StateTombstoned}}, nil
		},
	}
	Expect(coreConflict.ValidateRuntimeOrigins(old)).To(MatchError(ContainSubstring("/network")))
})
