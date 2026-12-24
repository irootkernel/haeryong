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

var _ = Describe("persona library revisioned configuration (T-012-03-05)", Label("unit"), func() {
	It("commits valid multi-persona config, rejects invalid edits without modifying prior config, and reports stale edits as conflict", func() {
		ctx := context.Background()
		store := storagetest.New()
		authSvc := appauth.New(store)
		cfgSvc := appconfig.New(store, authSvc, nil)
		cfgSvc.Now = func() time.Time { return time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC) }

		token, _ := store.AddOwnerSession("owner", cfgSvc.Now())
		projectID := store.Auth.Library.UnfiledProjectID

		// Plan and commit valid personas assigned to Unfiled project with one project default.
		driver := "codex"
		planResp, err := cfgSvc.Plan(ctx, token, "", appconfig.PlanRequest{
			Scope:            appconfig.Scope{Kind: "library"},
			ExpectedRevision: 1,
			Changes: map[string]any{
				"personas": map[string]any{
					"default_persona_id": "concise",
					"items": map[string]any{
						"concise": map[string]any{
							"name":         "Concise",
							"instructions": "Keep summaries short.",
							"driver":       driver,
						},
						"thorough": map[string]any{
							"name":         "Thorough",
							"instructions": "Check every cross-reference.",
							"model":        "example-model",
							"effort":       "high",
						},
					},
				},
				"projects": map[string]any{
					projectID: map[string]any{
						"persona_ids":        []any{"concise", "thorough"},
						"default_persona_id": "concise",
					},
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		var plan domain.ConfigurationPlan
		Expect(json.Unmarshal(planResp.Body, &plan)).To(Succeed())

		_, err = cfgSvc.Commit(ctx, token, plan.ID, "", appconfig.CommitRequest{
			ExpectedRevision: 1,
			Confirmed:        true,
		})
		Expect(err).NotTo(HaveOccurred())

		afterValid, err := cfgSvc.Read(ctx, token)
		Expect(err).NotTo(HaveOccurred())
		Expect(afterValid.ConfigRevision).To(Equal(int64(2)))

		// Invalid persona edits fail without changing revision 2.
		invalidChanges := []map[string]any{
			{"personas": map[string]any{"items": map[string]any{"bad": map[string]any{"name": "   ", "instructions": "text"}}}},
			{"personas": map[string]any{"items": map[string]any{"bad": map[string]any{"name": "Bad", "instructions": "   "}}}},
			{"personas": map[string]any{"default_persona_id": "missing"}},
			{"personas": map[string]any{"items": map[string]any{"concise": nil}}}, // still referenced!
			{"projects": map[string]any{projectID: map[string]any{"persona_ids": []any{"concise"}, "default_persona_id": "thorough"}}},
			{"projects": map[string]any{projectID: map[string]any{"persona_ids": []any{"concise", "concise"}}}},
		}
		for _, ch := range invalidChanges {
			_, err := cfgSvc.Plan(ctx, token, "", appconfig.PlanRequest{
				Scope:            appconfig.Scope{Kind: "library"},
				ExpectedRevision: 2,
				Changes:          ch,
			})
			Expect(err).To(HaveOccurred())
			cur, rErr := cfgSvc.Read(ctx, token)
			Expect(rErr).NotTo(HaveOccurred())
			Expect(cur.ConfigRevision).To(Equal(int64(2)))
			Expect(string(cur.Value)).To(Equal(string(afterValid.Value)))
		}

		// Stale plan fails with precondition conflict without overwriting.
		_, err = cfgSvc.Plan(ctx, token, "", appconfig.PlanRequest{
			Scope:            appconfig.Scope{Kind: "library"},
			ExpectedRevision: 1, // stale!
			Changes: map[string]any{
				"personas": map[string]any{"default_persona_id": "thorough"},
			},
		})
		Expect(err).To(MatchError(domain.ErrPrecondition))

		// Prepare a valid plan at rev 2, advance config via another plan to rev 3, then commit stale plan -> ErrStalePlan.
		stalePlanResp, err := cfgSvc.Plan(ctx, token, "", appconfig.PlanRequest{
			Scope:            appconfig.Scope{Kind: "library"},
			ExpectedRevision: 2,
			Changes:          map[string]any{"personas": map[string]any{"default_persona_id": "thorough"}},
		})
		Expect(err).NotTo(HaveOccurred())
		var stalePlan domain.ConfigurationPlan
		Expect(json.Unmarshal(stalePlanResp.Body, &stalePlan)).To(Succeed())

		freshPlanResp, err := cfgSvc.Plan(ctx, token, "", appconfig.PlanRequest{
			Scope:            appconfig.Scope{Kind: "library"},
			ExpectedRevision: 2,
			Changes:          map[string]any{"projects": map[string]any{projectID: map[string]any{"default_persona_id": "thorough"}}},
		})
		Expect(err).NotTo(HaveOccurred())
		var freshPlan domain.ConfigurationPlan
		Expect(json.Unmarshal(freshPlanResp.Body, &freshPlan)).To(Succeed())
		_, err = cfgSvc.Commit(ctx, token, freshPlan.ID, "", appconfig.CommitRequest{ExpectedRevision: 2, Confirmed: true})
		Expect(err).NotTo(HaveOccurred())

		_, err = cfgSvc.Commit(ctx, token, stalePlan.ID, "", appconfig.CommitRequest{ExpectedRevision: 2, Confirmed: true})
		Expect(err).To(MatchError(appconfig.ErrStalePlan))

		finalView, err := cfgSvc.Read(ctx, token)
		Expect(err).NotTo(HaveOccurred())
		Expect(finalView.ConfigRevision).To(Equal(int64(3)))
		lib, projs, err := appconfig.ExtractPersonasConfig(finalView.Value)
		Expect(err).NotTo(HaveOccurred())
		Expect(*lib.DefaultPersonaID).To(Equal("concise"))
		Expect(*projs[projectID].DefaultPersonaID).To(Equal("thorough"))
	})
})
