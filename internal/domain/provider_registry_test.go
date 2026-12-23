package domain_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("ProviderRegistry and identifier scheme", Label("unit"), func() {
	codexDecl := func() domain.ProviderDeclaration {
		return domain.ProviderDeclaration{
			ID:                "codex",
			TransportID:       "codex-app-server",
			Version:           "0.164.0",
			RequireBinarySHA:  true,
			BinarySHA:         strings.Repeat("a", 64),
			AuthModes:         []string{"chatgpt"},
			ApprovalPolicies:  []string{"never"},
			SkillRelativePath: ".agents/skills/use-haeryong/SKILL.md",
			CredentialPaths: func(env func(string) (string, bool), home func() (string, error), _ func() (string, error)) []string {
				if v, ok := env("CODEX_HOME"); ok && v != "" {
					return []string{filepath.Join(v, "auth.json")}
				}
				h, _ := home()
				return []string{filepath.Join(h, ".codex", "auth.json")}
			},
		}
	}

	secondDecl := func() domain.ProviderDeclaration {
		return domain.ProviderDeclaration{
			ID:               "offline-second",
			TransportID:      "broker-transport",
			Version:          "2.1.0",
			RequireBinarySHA: false,
			AuthModes:        []string{"subscription"},
			ApprovalPolicies: []string{"never", "on-request"},
			CredentialPaths: func(env func(string) (string, bool), home func() (string, error), _ func() (string, error)) []string {
				if v, ok := env("SECOND_HOME"); ok && v != "" {
					return []string{filepath.Join(v, "credentials.json")}
				}
				h, _ := home()
				return []string{filepath.Join(h, ".second", "credentials.json")}
			},
		}
	}

	It("validates provider IDs and resolves disclosure to the final model provider", func() {
		Expect(domain.ValidProviderID("codex")).To(BeTrue())
		Expect(domain.ValidProviderID("offline-second")).To(BeTrue())
		Expect(domain.ValidProviderID("Codex")).To(BeFalse())
		Expect(domain.ValidProviderID("bad_id")).To(BeFalse())
		Expect(domain.ValidProviderID("")).To(BeFalse())

		reg := domain.NewProviderRegistry(codexDecl(), secondDecl())
		Expect(reg.DefaultID()).To(Equal("codex"))
		Expect(reg.Has("codex")).To(BeTrue())
		Expect(reg.Has("offline-second")).To(BeTrue())
		Expect(reg.Has("unknown")).To(BeFalse())

		resolved, ok := reg.ResolveDisclosure("broker-transport")
		Expect(ok).To(BeTrue())
		Expect(resolved).To(Equal("offline-second"))

		resolved, ok = reg.ResolveDisclosure("offline-second")
		Expect(ok).To(BeTrue())
		Expect(resolved).To(Equal("offline-second"))

		_, ok = reg.ResolveDisclosure("unregistered-transport")
		Expect(ok).To(BeFalse())

		// Duplicate registration is rejected.
		Expect(reg.Register(codexDecl())).To(MatchError(domain.ErrProviderDuplicate))
		// Invalid declaration is rejected.
		Expect(reg.Register(domain.ProviderDeclaration{ID: "BAD"})).To(MatchError(domain.ErrProviderInvalid))

		// Shared transport ID across two distinct final providers is ambiguous.
		ambig := domain.NewProviderRegistry(
			domain.ProviderDeclaration{ID: "alpha", TransportID: "shared-broker", Version: "1", AuthModes: []string{"sub"}, ApprovalPolicies: []string{"never"}},
			domain.ProviderDeclaration{ID: "beta", TransportID: "shared-broker", Version: "1", AuthModes: []string{"sub"}, ApprovalPolicies: []string{"never"}},
		)
		_, ok = ambig.ResolveDisclosure("shared-broker")
		Expect(ok).To(BeFalse())
		resolved, ok = ambig.ResolveDisclosure("alpha")
		Expect(ok).To(BeTrue())
		Expect(resolved).To(Equal("alpha"))
	})

	It("validates transport audits strictly against each registered provider declaration", func() {
		reg := domain.NewProviderRegistry(codexDecl(), secondDecl())

		validCodex := domain.ProviderTransport{
			Provider:   "codex",
			Version:    "0.164.0",
			BinarySHA:  strings.Repeat("a", 64),
			PreparedAt: "2026-12-23T00:00:00Z",
			AuthMode:   "chatgpt",
			Approval:   "never",
		}
		Expect(reg.ValidateTransport(validCodex)).To(Succeed())

		badCodex := validCodex
		badCodex.BinarySHA = ""
		Expect(reg.ValidateTransport(badCodex)).To(MatchError(domain.ErrInvalidTarget))

		badCodex = validCodex
		badCodex.BinarySHA = strings.Repeat("b", 64)
		Expect(reg.ValidateTransport(badCodex)).To(MatchError(domain.ErrInvalidTarget))

		badCodex = validCodex
		badCodex.AuthMode = "subscription"
		Expect(reg.ValidateTransport(badCodex)).To(MatchError(domain.ErrInvalidTarget))

		badCodex = validCodex
		badCodex.Version = "0.163.0"
		Expect(reg.ValidateTransport(badCodex)).To(MatchError(domain.ErrInvalidTarget))

		validSecond := domain.ProviderTransport{
			Provider:   "offline-second",
			Version:    "2.1.0",
			PreparedAt: "2026-12-23T00:00:00Z",
			AuthMode:   "subscription",
			Approval:   "on-request",
		}
		Expect(reg.ValidateTransport(validSecond)).To(Succeed())

		badSecond := validSecond
		badSecond.Approval = "auto"
		Expect(reg.ValidateTransport(badSecond)).To(MatchError(domain.ErrInvalidTarget))

		badSecond = validSecond
		badSecond.BinarySHA = "not-hex"
		Expect(reg.ValidateTransport(badSecond)).To(MatchError(domain.ErrInvalidTarget))

		unregistered := validSecond
		unregistered.Provider = "ghost"
		Expect(reg.ValidateTransport(unregistered)).To(MatchError(domain.ErrInvalidTarget))
	})

	It("keeps Codex semantic request identities byte-identical and distinct from other providers (T-012-01-03)", func() {
		inv := domain.ProviderInvocation{
			PromptRef: &domain.ProviderText{Hash: strings.Repeat("c", 64), Size: 42},
			CWD:       "/tmp/attempt-cwd",
			Generation: &domain.GenerationInvocation{
				Intent:       "draft",
				SkillPath:    "/tmp/skills/use-haeryong/SKILL.md",
				SkillSHA:     strings.Repeat("d", 64),
				SkillVersion: "1.4.1",
			},
		}
		target := json.RawMessage(`{"project_id":"p1","document_id":null,"operation_id":"op-1"}`)
		gotCodex, err := domain.ProviderSemanticRequestSHA("codex", "owner-1", target, inv, nil)
		Expect(err).NotTo(HaveOccurred())

		// Compute the exact legacy Codex wire struct digest directly.
		legacyInv := inv
		legacyInv.CWD = ""
		managed := *inv.Generation
		managed.SkillPath = ""
		legacyInv.Generation = &managed
		legacyTarget := json.RawMessage(`{"document_id":null,"project_id":"p1"}`)
		type emptyInput struct {
			Source   json.RawMessage `json:"source"`
			Location json.RawMessage `json:"location"`
			Hash     string          `json:"hash"`
		}
		raw, err := json.Marshal(struct {
			Principal  string
			Target     json.RawMessage
			Provider   string
			Invocation domain.ProviderInvocation
			Inputs     []emptyInput
		}{"owner-1", legacyTarget, "codex", legacyInv, []emptyInput{}})
		Expect(err).NotTo(HaveOccurred())
		wantSum := sha256.Sum256(raw)
		Expect(gotCodex).To(Equal(hex.EncodeToString(wantSum[:])))

		gotSecond, err := domain.ProviderSemanticRequestSHA("offline-second", "owner-1", target, inv, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(gotSecond).NotTo(Equal(gotCodex))
		Expect(gotSecond).To(HaveLen(64))
	})

	It("aggregates credential paths across every registered provider without reading files", func() {
		reg := domain.NewProviderRegistry(codexDecl(), secondDecl())
		paths := reg.CredentialPaths(
			func(k string) (string, bool) {
				if k == "SECOND_HOME" {
					return "/mem/custom-second", true
				}
				return "", false
			},
			func() (string, error) { return "/mem/home", nil },
			func() (string, error) { return "/mem/cfg", nil },
		)
		Expect(paths).To(ConsistOf(
			filepath.Join("/mem/home", ".codex", "auth.json"),
			filepath.Join("/mem/custom-second", "credentials.json"),
		))
	})
})
