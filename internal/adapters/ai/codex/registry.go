package codex

import (
	"context"
	"path/filepath"
	"runtime"

	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

const (
	// ProviderID is the final model provider identifier for Codex.
	ProviderID = "codex"
	// TransportID identifies the host-local Codex app-server transport.
	TransportID = "codex-app-server"
	// SkillRelativePath is where Codex discovers materialized generation guidance.
	SkillRelativePath = ".agents/skills/use-haeryong/SKILL.md"
)

// CredentialPaths returns Codex's host-owned authentication store path without
// reading its contents.
func CredentialPaths(envLookup func(string) (string, bool), userHomeDir func() (string, error), _ func() (string, error)) []string {
	home := ""
	if envLookup != nil {
		home, _ = envLookup("CODEX_HOME")
	}
	if home == "" && userHomeDir != nil {
		if ownerHome, err := userHomeDir(); err == nil {
			home = filepath.Join(ownerHome, ".codex")
		}
	}
	if home == "" {
		return nil
	}
	return []string{filepath.Join(home, "auth.json"), filepath.Join(home, "config.toml")}
}

// Declaration returns Codex's immutable provider declaration without
// constructing a driver or starting any process.
func Declaration() domain.ProviderDeclaration {
	decl := domain.ProviderDeclaration{
		ID:                ProviderID,
		TransportID:       TransportID,
		Version:           Version,
		RequireBinarySHA:  true,
		AuthModes:         []string{"chatgpt"},
		ApprovalPolicies:  []string{"never"},
		SkillRelativePath: SkillRelativePath,
		CredentialPaths:   CredentialPaths,
	}
	if runtime.GOOS == "darwin" && runtime.GOARCH == "arm64" {
		decl.BinarySHA = DarwinARM64SHA
	}
	return decl
}

// NewRegistryEntry binds driver and dataDir into a work.ProviderEntry.
func NewRegistryEntry(driver *Driver, dataDir string) work.ProviderEntry {
	return work.ProviderEntry{
		Declaration: Declaration(),
		Driver:      driver,
		Identity:    SemanticRequestSHA,
		Status: func(ctx context.Context) domain.ProviderStatus {
			return driver.Status(ctx, dataDir)
		},
	}
}
