package source_test

import (
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	adapter "haeryong.local/haeryong/internal/adapters/source"
)

var _ = Describe("ManagedFilesWith host-env seam", Label("unit"), func() {
	It("uses injected CODEX_HOME and UserConfigDir without leaking host env", func() {
		files := adapter.ManagedFilesWith(
			"/mem/profile",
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
			filepath.Join("/mem/cfg", "haeryong", "clients"),
		))
	})

	It("falls back to injected UserHomeDir/.codex when CODEX_HOME is unset", func() {
		files := adapter.ManagedFilesWith(
			"/mem/profile",
			func(string) (string, bool) { return "", false },
			func() (string, error) { return "/mem/home", nil },
			func() (string, error) { return "/mem/cfg", nil },
		)
		Expect(files.ExcludedPaths).To(ContainElement(filepath.Join("/mem/home", ".codex", "auth.json")))
		Expect(files.ExcludedPaths).To(ContainElement(filepath.Join("/mem/cfg", "haeryong", "clients")))
	})
})
