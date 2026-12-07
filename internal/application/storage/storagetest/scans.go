package storagetest

import (
	"encoding/json"
	"maps"
	"sort"

	"haeryong.local/haeryong/internal/domain"
)

// ScanMemory holds in-memory scan runs, captured versions, and maintenance intents.
type ScanMemory struct {
	Runs               map[string]domain.ScanRun
	CapturedVersions   map[string][]domain.ScanCapturedVersion // jobID -> captured versions
	MaintenanceIntents map[string]domain.MaintenanceIntent     // jobID -> intent
}

func newScanMemory() ScanMemory {
	return ScanMemory{
		Runs:               map[string]domain.ScanRun{},
		CapturedVersions:   map[string][]domain.ScanCapturedVersion{},
		MaintenanceIntents: map[string]domain.MaintenanceIntent{},
	}
}

func (m *ScanMemory) clone() ScanMemory {
	out := ScanMemory{
		Runs:               maps.Clone(m.Runs),
		CapturedVersions:   make(map[string][]domain.ScanCapturedVersion, len(m.CapturedVersions)),
		MaintenanceIntents: maps.Clone(m.MaintenanceIntents),
	}
	for k, v := range m.CapturedVersions {
		out.CapturedVersions[k] = append([]domain.ScanCapturedVersion(nil), v...)
	}
	return out
}

func marshalJSONFallback(v any, empty string) []byte {
	b, err := json.Marshal(v)
	if err != nil || len(b) == 0 || string(b) == "null" {
		return []byte(empty)
	}
	return b
}

func (t *memoryTx) CreateScanRun(run domain.ScanRun, versions []domain.ScanCapturedVersion) error {
	if run.ScheduleTrigger != nil && run.Report.ScheduleTrigger == nil {
		run.Report.ScheduleTrigger = run.ScheduleTrigger
		run.ReportJSON = nil
	} else if run.Report.ScheduleTrigger != nil && run.ScheduleTrigger == nil {
		run.ScheduleTrigger = run.Report.ScheduleTrigger
	}
	if len(run.RequestedScopeJSON) == 0 {
		run.RequestedScopeJSON = marshalJSONFallback(run.RequestedScope, "{}")
	}
	if len(run.EffectivePolicyJSON) == 0 {
		run.EffectivePolicyJSON = marshalJSONFallback(run.EffectivePolicy, "{}")
	}
	if len(run.DenominatorJSON) == 0 {
		run.DenominatorJSON = marshalJSONFallback(run.Denominator, "{}")
	}
	if len(run.ReportJSON) == 0 {
		run.ReportJSON = marshalJSONFallback(run.Report, "{}")
	}
	if run.NextItemOrdinal < 1 {
		run.NextItemOrdinal = 1
	}
	if run.Stage == "" {
		run.Stage = "inventory"
	}
	if _, exists := t.s.Scans.Runs[run.JobID]; exists {
		return domain.ErrConflict
	}
	t.s.Scans.Runs[run.JobID] = run
	stored := make([]domain.ScanCapturedVersion, 0, len(versions))
	for _, v := range versions {
		v.JobID = run.JobID
		if len(v.SelectionJSON) == 0 {
			v.SelectionJSON = []byte("{}")
		}
		if len(v.TargetsJSON) == 0 {
			v.TargetsJSON = []byte("[]")
		}
		if v.EnumState == "" {
			v.EnumState = "pending"
		}
		if v.SelectedMode == "" {
			v.SelectedMode = "pinned"
		}
		if v.SelectionSource == "" {
			v.SelectionSource = "default_pinned"
		}
		stored = append(stored, v)
		if v.ExclusionReason == "" && v.VersionID != "" {
			for _, hash := range []string{v.ManifestSHA256, v.MetadataSHA256} {
				if hash == "" {
					continue
				}
				if obj, e := t.Object(hash); e == nil && obj.State == "ready" {
					pinID := "scan:" + run.JobID + ":" + v.VersionID + ":" + hash
					if err := t.AcquirePin(domain.Pin{ID: pinID, Kind: "job", OwnerID: run.JobID, Hash: hash}); err != nil {
						return err
					}
				}
			}
		}
	}
	sort.Slice(stored, func(i, j int) bool { return stored[i].VersionOrdinal < stored[j].VersionOrdinal })
	t.s.Scans.CapturedVersions[run.JobID] = stored
	return t.SetJobResult(run.JobID, run.ReportJSON)
}

func (t *memoryTx) ScanRun(jobID string) (domain.ScanRun, error) {
	run, ok := t.s.Scans.Runs[jobID]
	if !ok {
		return domain.ScanRun{}, domain.ErrNotFound
	}
	return run, nil
}

func (t *memoryTx) ScanCapturedVersionByID(jobID, versionID string) (domain.ScanCapturedVersion, error) {
	for _, v := range t.s.Scans.CapturedVersions[jobID] {
		if v.VersionID == versionID {
			return v, nil
		}
	}
	return domain.ScanCapturedVersion{}, domain.ErrNotFound
}

func (t *memoryTx) MaintenanceIntentsByScan(scanJobID string) ([]domain.MaintenanceIntent, error) {
	out := []domain.MaintenanceIntent{}
	for _, m := range t.s.Scans.MaintenanceIntents {
		if m.ScanJobID == scanJobID {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ItemID != out[j].ItemID {
			return out[i].ItemID < out[j].ItemID
		}
		return out[i].JobID < out[j].JobID
	})
	return out, nil
}

func (t *memoryTx) MaintenanceAssessmentUnits(scan, version string) ([]domain.AssessmentUnit, error) {
	origin := "freshness:" + scan
	type row struct {
		assessedAt   string
		assessmentID string
		unit         domain.AssessmentUnit
	}
	rows := []row{}
	for _, a := range t.s.Query.Assessments[version] {
		for _, u := range t.s.Query.AssessmentUnits[a.ID] {
			c, ok := t.s.Query.CoverageSets[u.CoverageSetID]
			if !ok || c.Origin != origin {
				continue
			}
			u.AssessedAt = a.AssessedAt
			rows = append(rows, row{assessedAt: a.AssessedAt, assessmentID: a.ID, unit: u})
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].assessedAt != rows[j].assessedAt {
			return rows[i].assessedAt < rows[j].assessedAt
		}
		if rows[i].assessmentID != rows[j].assessmentID {
			return rows[i].assessmentID < rows[j].assessmentID
		}
		if rows[i].unit.Kind != rows[j].unit.Kind {
			return rows[i].unit.Kind < rows[j].unit.Kind
		}
		if rows[i].unit.PagePath != rows[j].unit.PagePath {
			return rows[i].unit.PagePath < rows[j].unit.PagePath
		}
		return rows[i].unit.RegionID < rows[j].unit.RegionID
	})
	out := make([]domain.AssessmentUnit, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.unit)
	}
	return out, nil
}
