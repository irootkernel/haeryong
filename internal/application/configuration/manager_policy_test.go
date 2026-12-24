package configuration_test

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("manager policy categories (T-012-04-02, T-012-04-07)", Label("unit"), func() {
	It("defaults new categories to propose, accepts valid modes, and rejects auto trash and auto publish modes", func() {
		// Default config without new optional fields resolves all three to propose.
		defCfg := domain.Configuration{Revision: 1, Value: json.RawMessage(app.DefaultConfiguration())}
		pol, err := app.ResolveEffectiveScanPolicy(defCfg, nil, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(pol.TextCorrection).To(Equal("propose"))
		Expect(pol.AutoApply.ArchiveProposal).To(Equal("propose"))
		Expect(pol.AutoApply.TrashProposal).To(Equal("propose"))

		// Valid modes pass schema + validator.
		for _, tc := range []struct {
			tcMode, archMode, trashMode string
		}{
			{"disabled", "disabled", "disabled"},
			{"propose", "propose", "propose"},
			{"draft", "auto", "propose"},
		} {
			raw := map[string]any{}
			Expect(json.Unmarshal(defCfg.Value, &raw)).To(Succeed())
			maint := raw["maintenance"].(map[string]any)
			maint["text_correction"] = tc.tcMode
			aa := maint["auto_apply"].(map[string]any)
			aa["archive_proposal"] = tc.archMode
			aa["trash_proposal"] = tc.trashMode
			b, _ := json.Marshal(raw)
			decoded, err := appconfig.Decode(strings.NewReader(string(b)), "json")
			Expect(err).NotTo(HaveOccurred())
			Expect(appconfig.Validate(decoded)).To(Succeed())
		}

		// Automatic Trash mode MUST be rejected.
		{
			raw := map[string]any{}
			Expect(json.Unmarshal(defCfg.Value, &raw)).To(Succeed())
			aa := raw["maintenance"].(map[string]any)["auto_apply"].(map[string]any)
			aa["trash_proposal"] = "auto"
			b, _ := json.Marshal(raw)
			decoded, err := appconfig.Decode(strings.NewReader(string(b)), "json")
			Expect(err).NotTo(HaveOccurred())
			Expect(appconfig.Validate(decoded)).To(HaveOccurred())
		}

		// Automatic publication mode for text_correction MUST be rejected.
		for _, forbidden := range []string{"auto", "publish", "auto_publish"} {
			raw := map[string]any{}
			Expect(json.Unmarshal(defCfg.Value, &raw)).To(Succeed())
			raw["maintenance"].(map[string]any)["text_correction"] = forbidden
			b, _ := json.Marshal(raw)
			decoded, err := appconfig.Decode(strings.NewReader(string(b)), "json")
			Expect(err).NotTo(HaveOccurred())
			Expect(appconfig.Validate(decoded)).To(HaveOccurred())
		}

		// Per-project stricter narrowing applies on ResolveEffectiveScanPolicy and IntersectScanPolicySnapshot.
		raw := map[string]any{}
		Expect(json.Unmarshal(defCfg.Value, &raw)).To(Succeed())
		raw["maintenance"].(map[string]any)["text_correction"] = "draft"
		raw["maintenance"].(map[string]any)["auto_apply"].(map[string]any)["archive_proposal"] = "auto"
		raw["projects"] = map[string]any{
			"p1": map[string]any{
				"maintenance": map[string]any{
					"text_correction": "propose",
					"auto_apply":      map[string]any{"archive_proposal": "disabled"},
				},
			},
		}
		b, _ := json.Marshal(raw)
		eff, err := app.ResolveEffectiveScanPolicy(domain.Configuration{Revision: 2, Value: b}, []string{"p1"}, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(eff.TextCorrection).To(Equal("propose"))
		Expect(eff.AutoApply.ArchiveProposal).To(Equal("disabled"))
		Expect(eff.AutoApply.TrashProposal).To(Equal("propose"))

		// Plan impact preview exposes maintenance_policy category effective values and change flags.
		store := storagetest.New()
		authSvc := appauth.New(store)
		authSvc.Now = func() time.Time { return time.Date(2026, 12, 24, 0, 0, 0, 0, time.UTC) }
		ctx := context.Background()
		created, err := authSvc.CreatePairing(ctx, "http://127.0.0.1:9270", "owner", "127.0.0.1")
		Expect(err).NotTo(HaveOccurred())
		_, err = authSvc.BootstrapDecide(ctx, domain.PairingDecision{
			ID: created.ID, Code: created.Code, Origin: "http://127.0.0.1:9270", ETag: created.ETag,
			OperationID: "11111111-1111-4111-8111-111111111111", Action: "approve",
		})
		Expect(err).NotTo(HaveOccurred())
		polled, err := authSvc.Poll(ctx, created.ID, created.PollingSecret, "http://127.0.0.1:9270")
		Expect(err).NotTo(HaveOccurred())
		cfgSvc := appconfig.New(store, authSvc, nil)
		cfgSvc.Now = authSvc.Now
		planResp, err := cfgSvc.Plan(ctx, polled.Token, "", appconfig.PlanRequest{
			Scope:            appconfig.Scope{Kind: "library"},
			ExpectedRevision: 1,
			Changes: map[string]any{
				"maintenance": map[string]any{
					"text_correction": "draft",
					"auto_apply":      map[string]any{"archive_proposal": "auto"},
				},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		var plan domain.ConfigurationPlan
		Expect(json.Unmarshal(planResp.Body, &plan)).To(Succeed())
		var impact map[string]any
		Expect(json.Unmarshal(plan.Impact, &impact)).To(Succeed())
		mp := impact["maintenance_policy"].(map[string]any)
		Expect(mp["text_correction"]).To(Equal("draft"))
		Expect(mp["text_correction_changed"]).To(Equal(true))
		Expect(mp["archive_proposal"]).To(Equal("auto"))
		Expect(mp["archive_proposal_changed"]).To(Equal(true))
		Expect(mp["trash_proposal"]).To(Equal("propose"))
	})
})
