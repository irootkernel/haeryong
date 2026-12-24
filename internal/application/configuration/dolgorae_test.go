package configuration_test

import (
	"context"
	"encoding/json"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("Dolgorae configuration, standing Agy approval, and provider selection (T-012-05-07, T-012-05-08)", Label("unit"), func() {
	It("applies standing Agy approvals, shows approval consequences in plans, rejects non-overridable approvals, and resolves provider selection", func() {
		ctx := context.Background()
		store := storagetest.New()
		authSvc := appauth.New(store)
		cfgSvc := appconfig.New(store, authSvc, nil)
		cfgSvc.Now = func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }
		token, _ := store.AddOwnerSession("owner", cfgSvc.Now())

		// Default config applies standing Agy (all 7 items) and Codex (read_scope) approvals automatically.
		initialView, err := cfgSvc.Read(ctx, token)
		Expect(err).NotTo(HaveOccurred())
		initialCfg, err := appconfig.ExtractDolgoraeConfig(initialView.Value)
		Expect(err).NotTo(HaveOccurred())
		Expect(initialCfg.StandingAgyApplied).To(BeTrue())
		Expect(initialCfg.GateApprovals[domain.ProviderAgy]).To(Equal(domain.StandingAgyGateApprovals()))
		Expect(initialCfg.GateApprovals[domain.ProviderCodex]).To(Equal(domain.StandingCodexGateApprovals()))

		// Adding codex web_search_present approval and setting binary_path shows consequences & requires restart.
		planResp, err := cfgSvc.Plan(ctx, token, "", appconfig.PlanRequest{
			Scope:            appconfig.Scope{Kind: "library"},
			ExpectedRevision: 1,
			Changes: map[string]any{
				"ai": map[string]any{
					"enabled": true,
					"dolgorae": map[string]any{
						"binary_path": "/Volumes/RootKernel/tmp/epic-012-dolgorae-da6c8a62/dolgorae",
					},
					"providers": map[string]any{
						"codex":  true,
						"claude": false,
						"agy":    true,
					},
					"defaults": map[string]any{
						"judgment":          "codex",
						"manager":           "agy",
						"workspace_writing": "codex",
					},
					"gate_approvals": map[string]any{
						"codex": []any{"read_scope", "web_search_present"},
					},
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		var plan domain.ConfigurationPlan
		Expect(json.Unmarshal(planResp.Body, &plan)).To(Succeed())

		var impact map[string]any
		Expect(json.Unmarshal(plan.Impact, &impact)).To(Succeed())
		Expect(impact["controlled_restart_required"]).To(BeTrue())
		Expect(impact["requires_confirmation"]).To(BeTrue())
		dolgImpact, ok := impact["dolgorae"].(map[string]any)
		Expect(ok).To(BeTrue())
		Expect(dolgImpact["binary_path_changed"]).To(BeTrue())
		changes, ok := dolgImpact["gate_approval_changes"].([]any)
		Expect(ok).To(BeTrue())
		Expect(changes).To(HaveLen(1))
		Expect(changes[0].(map[string]any)["action"]).To(Equal("added"))
		Expect(changes[0].(map[string]any)["consequence"]).To(ContainSubstring("web_search_present"))

		_, err = cfgSvc.Commit(ctx, token, plan.ID, "", appconfig.CommitRequest{ExpectedRevision: 1, Confirmed: true})
		Expect(err).NotTo(HaveOccurred())

		// Provider selection: persona overrides session-kind default; disabled provider refused.
		updatedView, err := cfgSvc.Read(ctx, token)
		Expect(err).NotTo(HaveOccurred())
		updatedCfg, err := appconfig.ExtractDolgoraeConfig(updatedView.Value)
		Expect(err).NotTo(HaveOccurred())

		sel, err := appconfig.ResolveProviderForSession(updatedCfg, domain.SessionKindManager, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(sel).To(Equal(domain.ProviderAgy))

		codexDriver := domain.ProviderCodex
		sel, err = appconfig.ResolveProviderForSession(updatedCfg, domain.SessionKindManager, &codexDriver)
		Expect(err).NotTo(HaveOccurred())
		Expect(sel).To(Equal(domain.ProviderCodex))

		claudeDriver := domain.ProviderClaude
		_, err = appconfig.ResolveProviderForSession(updatedCfg, domain.SessionKindManager, &claudeDriver)
		Expect(err).To(MatchError(domain.ErrDenied))

		// Removing standing Agy and Codex approvals reports all removals with consequences.
		rmPlanResp, err := cfgSvc.Plan(ctx, token, "", appconfig.PlanRequest{
			Scope:            appconfig.Scope{Kind: "library"},
			ExpectedRevision: 2,
			Changes: map[string]any{
				"ai": map[string]any{
					"gate_approvals": map[string]any{
						"agy":   []any{},
						"codex": []any{},
					},
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		var rmPlan domain.ConfigurationPlan
		Expect(json.Unmarshal(rmPlanResp.Body, &rmPlan)).To(Succeed())
		var rmImpact map[string]any
		Expect(json.Unmarshal(rmPlan.Impact, &rmImpact)).To(Succeed())
		rmChanges := rmImpact["dolgorae"].(map[string]any)["gate_approval_changes"].([]any)
		Expect(rmChanges).To(HaveLen(9))
		Expect(rmChanges[0].(map[string]any)["action"]).To(Equal("removed"))

		// Non-overridable approvals MUST be rejected by schema & validator (T-012-05-08).
		for _, forbidden := range []string{"exit_proof", "auth_mode", "usage_billed", "driver_binary", "qualified"} {
			_, err := cfgSvc.Plan(ctx, token, "", appconfig.PlanRequest{
				Scope:            appconfig.Scope{Kind: "library"},
				ExpectedRevision: 2,
				Changes: map[string]any{
					"ai": map[string]any{
						"gate_approvals": map[string]any{
							"agy": []any{forbidden},
						},
					},
				},
			})
			Expect(err).To(HaveOccurred(), "expected rejection for non-overridable gate %q", forbidden)
		}
	})
})
