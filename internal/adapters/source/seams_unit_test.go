package source_test

import (
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/ai/codex"
	adapter "haeryong.local/haeryong/internal/adapters/source"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("ManagedFilesWithProviders host-env seam", Label("unit"), func() {
	It("uses injected CODEX_HOME and UserConfigDir without leaking host env", func() {
		providers := domain.NewProviderRegistry(codex.Declaration())
		files := adapter.ManagedFilesWithProviders(
			"/mem/profile",
			providers,
			func(k string) (string, bool) {
				if k == "CODEX_HOME" {
					return "/mem/codex-custom", true
				}
				return "", false
			},
			func() (string, error) { return "/mem/unused-home", nil },
			func() (string, error) { return "/mem/cfg", nil },
			"/mem/extra",
		)
		Expect(files.ExcludedPaths).To(ConsistOf(
			"/mem/profile",
			filepath.Join("/mem/profile", "profile.json"),
			"/mem/extra",
			filepath.Join("/mem/codex-custom", "auth.json"),
			filepath.Join("/mem/codex-custom", "config.toml"),
			filepath.Join("/mem/cfg", "haeryong", "clients"),
		))
	})

	It("falls back to injected UserHomeDir/.codex when CODEX_HOME is unset", func() {
		providers := domain.NewProviderRegistry(codex.Declaration())
		files := adapter.ManagedFilesWithProviders(
			"/mem/profile",
			providers,
			func(string) (string, bool) { return "", false },
			func() (string, error) { return "/mem/home", nil },
			func() (string, error) { return "/mem/cfg", nil },
		)
		Expect(files.ExcludedPaths).To(ContainElement(filepath.Join("/mem/home", ".codex", "auth.json")))
		Expect(files.ExcludedPaths).To(ContainElement(filepath.Join("/mem/home", ".codex", "config.toml")))
		Expect(files.ExcludedPaths).To(ContainElement(filepath.Join("/mem/cfg", "haeryong", "clients")))
	})

	It("excludes credential and config locations declared by every registered provider", func() {
		second := domain.ProviderDeclaration{
			ID:               "offline-second",
			TransportID:      "broker-transport",
			Version:          "2.0.0",
			AuthModes:        []string{"subscription"},
			ApprovalPolicies: []string{"never"},
			CredentialPaths: func(envLookup func(string) (string, bool), userHomeDir func() (string, error), _ func() (string, error)) []string {
				if dir, ok := envLookup("SECOND_HOME"); ok && dir != "" {
					return []string{filepath.Join(dir, "creds.json"), filepath.Join(dir, "config.toml")}
				}
				home, err := userHomeDir()
				if err != nil {
					return nil
				}
				return []string{filepath.Join(home, ".second", "creds.json")}
			},
		}
		providers := domain.NewProviderRegistry(codex.Declaration(), second)
		files := adapter.ManagedFilesWithProviders(
			"/mem/profile",
			providers,
			func(k string) (string, bool) {
				if k == "SECOND_HOME" {
					return "/mem/second-custom", true
				}
				return "", false
			},
			func() (string, error) { return "/mem/home", nil },
			func() (string, error) { return "/mem/cfg", nil },
		)
		Expect(files.ExcludedPaths).To(ContainElements(
			filepath.Join("/mem/home", ".codex", "auth.json"),
			filepath.Join("/mem/home", ".codex", "config.toml"),
			filepath.Join("/mem/second-custom", "creds.json"),
			filepath.Join("/mem/second-custom", "config.toml"),
			filepath.Join("/mem/cfg", "haeryong", "clients"),
		))
	})
})
