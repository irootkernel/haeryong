package scan

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("planScopedNominationBatches multi-provider partitioning (F3)", Label("unit"), func() {
	It("partitions eligible cards by resolved provider_id so batches never mix providers and preserves single-provider IDs", func() {
		singleCfg, err := json.Marshal(map[string]any{
			"projects": map[string]any{
				"proj-a": map[string]any{"provider_id": "codex"},
				"proj-b": map[string]any{"provider_id": "codex"},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		singleItems := []domain.JobItem{
			{ItemID: "i1", ProjectID: "proj-a", VersionID: "v1", UnitKind: "version"},
			{ItemID: "i2", ProjectID: "proj-b", VersionID: "v2", UnitKind: "version"},
		}
		singleRun := domain.ScanRun{
			EffectivePolicy: domain.ScanPolicySnapshot{
				AutoApply: domain.ScanAutoApplyPolicy{RelatedExplanation: "propose"},
			},
		}
		singlePlanned := planScopedNominationBatches(singleItems, singleRun, singleCfg, 0)
		Expect(singlePlanned).To(HaveLen(1))
		Expect(singlePlanned[0].BatchID).To(Equal("nomination:p0:b0000"))

		multiCfg, err := json.Marshal(map[string]any{
			"projects": map[string]any{
				"proj-a": map[string]any{"provider_id": "codex"},
				"proj-b": map[string]any{"provider_id": "offline-second"},
			},
		})
		Expect(err).NotTo(HaveOccurred())
		multiItems := []domain.JobItem{
			{ItemID: "a1", ProjectID: "proj-a", VersionID: "va1", UnitKind: "version"},
			{ItemID: "a2", ProjectID: "proj-a", VersionID: "va2", UnitKind: "version"},
			{ItemID: "b1", ProjectID: "proj-b", VersionID: "vb1", UnitKind: "version"},
			{ItemID: "b2", ProjectID: "proj-b", VersionID: "vb2", UnitKind: "version"},
		}
		multiPlanned := planScopedNominationBatches(multiItems, singleRun, multiCfg, 0)
		Expect(multiPlanned).To(HaveLen(2))
		Expect(multiPlanned[0].BatchID).To(HavePrefix("nomination:prov:codex:"))
		Expect(multiPlanned[1].BatchID).To(HavePrefix("nomination:prov:offline-second:"))
		for _, it := range multiPlanned[0].Items {
			Expect(it.ProjectID).To(Equal("proj-a"))
		}
		for _, it := range multiPlanned[1].Items {
			Expect(it.ProjectID).To(Equal("proj-b"))
		}
	})
})
