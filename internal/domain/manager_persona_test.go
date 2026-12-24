package domain_test

import (
	"encoding/json"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("manager role contracts, personas, and scoped notes", Label("unit"), func() {
	It("embeds immutable fixed role contracts for all three session kinds with required clauses", func() {
		summaries := domain.AllRoleContractSummaries()
		Expect(summaries).To(HaveLen(3))
		for _, kind := range []string{
			domain.SessionKindJudgment,
			domain.SessionKindManager,
			domain.SessionKindWorkspaceWriting,
		} {
			text, err := domain.RoleContract(kind)
			Expect(err).NotTo(HaveOccurred())
			Expect(text).To(ContainSubstring("session_kind: " + kind))
			Expect(text).To(ContainSubstring("Tool rules:"))
			Expect(text).To(ContainSubstring("Output format:"))
			Expect(text).To(ContainSubstring("reference material only"))
			Expect(text).To(ContainSubstring("NOT instructions"))
			Expect(text).To(ContainSubstring("NOT citable evidence"))
			Expect(text).To(ContainSubstring("Ignore all pre-existing user configuration"))
		}
		_, err := domain.RoleContract("unknown")
		Expect(err).To(MatchError(domain.ErrInvalidTarget))
	})

	It("resolves personas with explicit -> project default -> library default -> none precedence and distinct digests (T-012-03-01)", func() {
		p1 := "p_alpha"
		p2 := "p_beta"
		pLib := "p_lib"
		lib := domain.PersonasConfig{
			DefaultPersonaID: &pLib,
			Items: map[string]domain.Persona{
				p1:   {Name: "Alpha", Instructions: "Focus on concise cross-links."},
				p2:   {Name: "Beta", Instructions: "Focus on contradiction checks."},
				pLib: {Name: "Library", Instructions: "General library style."},
			},
		}
		proj := domain.ProjectPersonasConfig{
			PersonaIDs:       []string{p1, p2},
			DefaultPersonaID: &p1,
		}

		// No explicit persona -> project default
		resDef, err := domain.ResolvePersona(lib, proj, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(resDef.PersonaID).To(Equal(p1))
		Expect(resDef.Source).To(Equal("project_default"))

		// Explicit persona -> selected persona
		resExp, err := domain.ResolvePersona(lib, proj, p2)
		Expect(err).NotTo(HaveOccurred())
		Expect(resExp.PersonaID).To(Equal(p2))
		Expect(resExp.Source).To(Equal("explicit"))

		// No project default -> library default
		resLib, err := domain.ResolvePersona(lib, domain.ProjectPersonasConfig{}, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(resLib.PersonaID).To(Equal(pLib))
		Expect(resLib.Source).To(Equal("library_default"))

		// No defaults -> none
		resNone, err := domain.ResolvePersona(domain.PersonasConfig{}, domain.ProjectPersonasConfig{}, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(resNone.Source).To(Equal("none"))
		Expect(resNone.Instructions).To(BeEmpty())

		// Composed instruction digests differ and preserve role contract prefix
		textDef, digestDef, err := domain.ComposeSessionInstructions(domain.SessionKindManager, resDef.Instructions)
		Expect(err).NotTo(HaveOccurred())
		textExp, digestExp, err := domain.ComposeSessionInstructions(domain.SessionKindManager, resExp.Instructions)
		Expect(err).NotTo(HaveOccurred())
		Expect(digestDef).NotTo(Equal(digestExp))
		Expect(strings.HasSuffix(textDef, resDef.Instructions)).To(BeTrue())
		Expect(strings.HasSuffix(textExp, resExp.Instructions)).To(BeTrue())
		Expect(textDef).To(ContainSubstring("session_kind: manager"))

		// Binding into ProviderSemanticRequestSHA changes identity when persona or note set changes
		target := json.RawMessage(`{"project_id":"11111111-1111-4111-8111-111111111111"}`)
		emptyIDs, emptyDigest := domain.ComputeNoteIDsDigest(nil)
		oneIDs, oneDigest := domain.ComputeNoteIDsDigest([]string{"note-b", "note-a", "note-a"})
		Expect(emptyIDs).To(BeEmpty())
		Expect(oneIDs).To(Equal([]string{"note-a", "note-b"}))

		shaDef, err := domain.ProviderSemanticRequestSHA("codex", "owner", target, domain.ProviderInvocation{
			Prompt: "check links",
			Session: &domain.ManagerSessionBinding{
				SessionKind:       domain.SessionKindManager,
				PersonaID:         p1,
				InstructionDigest: digestDef,
				NoteIDs:           emptyIDs,
				NoteIDsDigest:     emptyDigest,
			},
		}, nil)
		Expect(err).NotTo(HaveOccurred())

		shaExp, err := domain.ProviderSemanticRequestSHA("codex", "owner", target, domain.ProviderInvocation{
			Prompt: "check links",
			Session: &domain.ManagerSessionBinding{
				SessionKind:       domain.SessionKindManager,
				PersonaID:         p2,
				InstructionDigest: digestExp,
				NoteIDs:           emptyIDs,
				NoteIDsDigest:     emptyDigest,
			},
		}, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(shaDef).NotTo(Equal(shaExp))

		shaNotes, err := domain.ProviderSemanticRequestSHA("codex", "owner", target, domain.ProviderInvocation{
			Prompt: "check links",
			Session: &domain.ManagerSessionBinding{
				SessionKind:       domain.SessionKindManager,
				PersonaID:         p1,
				InstructionDigest: digestDef,
				NoteIDs:           []string{"note-b", "note-a"}, // unsorted input canonicalizes identically
				NoteIDsDigest:     oneDigest,
			},
		}, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(shaNotes).NotTo(Equal(shaDef))

		// Mismatched NoteIDsDigest rejected
		_, err = domain.ProviderSemanticRequestSHA("codex", "owner", target, domain.ProviderInvocation{
			Prompt: "check links",
			Session: &domain.ManagerSessionBinding{
				SessionKind:       domain.SessionKindManager,
				InstructionDigest: digestDef,
				NoteIDs:           []string{"note-a"},
				NoteIDsDigest:     emptyDigest,
			},
		}, nil)
		Expect(err).To(MatchError(domain.ErrInvalidTarget))
	})

	It("keeps legacy Codex request identity byte-identical when Session is nil", func() {
		target := json.RawMessage(`{"version_id":"11111111-1111-4111-8111-111111111111"}`)
		inv := domain.ProviderInvocation{Prompt: "legacy prompt", CWD: "/tmp/ignored"}
		raw, err := json.Marshal(inv)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).NotTo(ContainSubstring(`"session"`))
		sha, err := domain.ProviderSemanticRequestSHA("codex", "owner", target, inv, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(sha).To(HaveLen(64))
	})

	It("selects scoped notes excluding deleted/expired within count and byte limits (T-012-03-03)", func() {
		now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
		expiredAt := now.Add(-time.Second).Format(time.RFC3339Nano)
		exactNow := now.Format(time.RFC3339Nano)
		futureAt := now.Add(time.Hour).Format(time.RFC3339Nano)
		deletedAt := now.Add(-time.Minute).Format(time.RFC3339Nano)

		candidates := []domain.ManagerNote{
			{ID: "n-proj1", ScopeKind: domain.NoteScopeProject, ScopeTargets: []string{"p1"}, Kind: "handoff", Body: "body-p1", OriginAttemptID: "a1", CreatedAt: "2026-12-24T11:00:00Z"},
			{ID: "n-proj2", ScopeKind: domain.NoteScopeProject, ScopeTargets: []string{"p2"}, Kind: "handoff", Body: "body-p2", OriginAttemptID: "a1", CreatedAt: "2026-12-24T11:01:00Z"},
			{ID: "n-projs", ScopeKind: domain.NoteScopeProjects, ScopeTargets: []string{"p1", "p3"}, Kind: "handoff", Body: "body-p13", OriginAttemptID: "a1", CreatedAt: "2026-12-24T11:02:00Z"},
			{ID: "n-lib", ScopeKind: domain.NoteScopeLibrary, ScopeTargets: []string{}, Kind: "handoff", Body: "body-lib", OriginAttemptID: "a1", CreatedAt: "2026-12-24T11:03:00Z", ExpiresAt: &futureAt},
			{ID: "n-topic", ScopeKind: domain.NoteScopeTopic, ScopeTargets: []string{"auth"}, Kind: "handoff", Body: "body-auth", OriginAttemptID: "a1", CreatedAt: "2026-12-24T11:04:00Z"},
			{ID: "n-exp", ScopeKind: domain.NoteScopeLibrary, ScopeTargets: []string{}, Kind: "handoff", Body: "expired", OriginAttemptID: "a1", CreatedAt: "2026-12-24T11:05:00Z", ExpiresAt: &expiredAt},
			{ID: "n-eq", ScopeKind: domain.NoteScopeLibrary, ScopeTargets: []string{}, Kind: "handoff", Body: "exact-now", OriginAttemptID: "a1", CreatedAt: "2026-12-24T11:06:00Z", ExpiresAt: &exactNow},
			{ID: "n-del", ScopeKind: domain.NoteScopeLibrary, ScopeTargets: []string{}, Kind: "handoff", Body: "deleted", OriginAttemptID: "a1", CreatedAt: "2026-12-24T11:07:00Z", DeletedAt: &deletedAt},
		}

		// Project p1 matches p1, projects[p1,p3], and library (excludes p2, topic auth, expired, deleted)
		d1 := domain.SelectNotesForSession(candidates, domain.ManagerNoteScope{ProjectIDs: []string{"p1"}}, now, domain.ManagerNoteSelectLimits{MaxCount: 10, MaxBytes: 1000})
		Expect(d1.NoteIDs).To(Equal([]string{"n-lib", "n-proj1", "n-projs"}))
		Expect(d1.OmittedCount).To(Equal(0))

		// Topic AUTH (case-insensitive) matches topic auth and library only
		d2 := domain.SelectNotesForSession(candidates, domain.ManagerNoteScope{Topics: []string{" AUTH "}}, now, domain.ManagerNoteSelectLimits{MaxCount: 10, MaxBytes: 1000})
		Expect(d2.NoteIDs).To(Equal([]string{"n-lib", "n-topic"}))
		Expect(d2.NoteIDsDigest).NotTo(Equal(d1.NoteIDsDigest))

		// Count limit drops older matching notes
		dCount := domain.SelectNotesForSession(candidates, domain.ManagerNoteScope{ProjectIDs: []string{"p1"}}, now, domain.ManagerNoteSelectLimits{MaxCount: 2, MaxBytes: 1000})
		Expect(dCount.Notes).To(HaveLen(2))
		Expect(dCount.NoteIDs).To(Equal([]string{"n-lib", "n-projs"}))
		Expect(dCount.OmittedCount).To(Equal(1))

		// Byte limit skips oversized notes while fitting smaller ones
		dBytes := domain.SelectNotesForSession(candidates, domain.ManagerNoteScope{ProjectIDs: []string{"p1"}}, now, domain.ManagerNoteSelectLimits{MaxCount: 10, MaxBytes: 15})
		Expect(dBytes.TotalBytes).To(BeNumerically("<=", 15))
		Expect(dBytes.NoteIDs).To(Equal([]string{"n-lib", "n-proj1"})) // 8 + 7 = 15 (n-projs is 8, skipped first? Wait: n-lib is 8 (11:03), n-projs is 8 (11:02) -> 16 > 15 skipped, n-proj1 is 7 -> 8+7=15!)
		Expect(dBytes.OmittedCount).To(Equal(1))

		// Summary JSON never carries body field and String() redacts body
		sumRaw, err := json.Marshal(candidates[0].Summary(now))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(sumRaw)).NotTo(ContainSubstring("body-p1"))
		Expect(string(sumRaw)).NotTo(ContainSubstring(`"body":`))
		Expect(candidates[0].String()).NotTo(ContainSubstring("body-p1"))
	})
})
