package scan

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func NormalizeDepth(depth string) (string, error) {
	return app.NormalizeScanDepth(depth)
}

func ValidateAutoApplyMode(mode string) bool {
	return app.ValidateScanAutoApplyMode(mode)
}

func StricterAutoApplyMode(a, b string) string {
	return app.StricterAutoApplyMode(a, b)
}

func StricterContentGeneration(a, b string) string {
	return app.StricterContentGeneration(a, b)
}

func ResolveEffectivePolicy(cfg domain.Configuration, projectIDs []string, reqDepth string) (domain.ScanPolicySnapshot, error) {
	return app.ResolveEffectiveScanPolicy(cfg, projectIDs, reqDepth)
}

func ResolveProjectEffectivePolicy(cfg domain.Configuration, capturedCeiling domain.ScanPolicySnapshot, projectIDs ...string) (domain.ScanPolicySnapshot, error) {
	return app.ResolveCurrentScanPolicy(cfg, capturedCeiling, projectIDs...)
}

func StricterPositiveInt(captured, current int) int {
	return app.StricterPositiveInt(captured, current)
}

func EffectiveMaxRunSeconds(captured int, cfg domain.Configuration, projectIDs []string) int {
	cur, err := ResolveEffectivePolicy(cfg, projectIDs, "")
	if err != nil {
		return captured
	}
	return StricterPositiveInt(captured, cur.MaxRunSeconds)
}

func ComputeScopeHash(libraryID string, scope domain.ScanRequestedScope, versions []domain.ScanCapturedVersion, configRev int64, perms map[string]int64, policy domain.ScanPolicySnapshot) string {
	return ComputeAuthorizedScopeHash(domain.Session{}, libraryID, scope, versions, configRev, perms, policy)
}

func ComputeAuthorizedScopeHash(actor domain.Session, libraryID string, scope domain.ScanRequestedScope, versions []domain.ScanCapturedVersion, configRev int64, perms map[string]int64, policy domain.ScanPolicySnapshot) string {
	type semanticTargetKey struct {
		ProjectID           string `json:"project_id"`
		SourceID            string `json:"source_id"`
		Kind                string `json:"kind"`
		Mode                string `json:"mode"`
		SelectionSource     string `json:"selection_source"`
		RequestedRevision   string `json:"requested_revision,omitempty"`
		RequestedBranch     string `json:"requested_branch,omitempty"`
		RequestedSnapshotID string `json:"requested_snapshot_id,omitempty"`
		ResolvedRevision    string `json:"resolved_revision,omitempty"`
		SnapshotSHA256      string `json:"snapshot_sha256,omitempty"`
		AssetPath           string `json:"asset_path,omitempty"`
		BytesOrigin         string `json:"bytes_origin,omitempty"`
		Availability        string `json:"availability"`
		Reason              string `json:"reason,omitempty"`
		ReassessmentNeeded  bool   `json:"reassessment_required,omitempty"`
	}
	type semanticSelectionKey struct {
		ProjectID   string   `json:"project_id,omitempty"`
		SourceID    string   `json:"source_id,omitempty"`
		SourceIDs   []string `json:"source_ids,omitempty"`
		Mode        string   `json:"mode,omitempty"`
		Revision    string   `json:"revision,omitempty"`
		Branch      string   `json:"branch,omitempty"`
		SnapshotID  string   `json:"snapshot_id,omitempty"`
		TargetSetID string   `json:"target_set_id,omitempty"`
	}
	type versionKey struct {
		Ordinal             int                  `json:"ordinal"`
		ProjectID           string               `json:"project_id"`
		DocumentID          string               `json:"document_id"`
		VersionID           string               `json:"version_id"`
		ManifestSHA256      string               `json:"manifest_sha256"`
		MetadataSHA256      string               `json:"metadata_sha256"`
		SelectedMode        string               `json:"selected_mode"`
		SelectionSource     string               `json:"selection_source"`
		ExplicitTargetSetID string               `json:"explicit_target_set_id,omitempty"`
		Selection           semanticSelectionKey `json:"selection"`
		Targets             []semanticTargetKey  `json:"targets"`
		Exclusion           string               `json:"exclusion"`
	}
	vkeys := make([]versionKey, 0, len(versions))
	for _, v := range versions {
		var sel domain.ScanSourceSelector
		_ = json.Unmarshal(v.SelectionJSON, &sel)
		explicitTS := ""
		if v.SelectionSource == "target_set" {
			explicitTS = v.TargetSetID
		}
		sids := append([]string(nil), sel.SourceIDs...)
		sort.Strings(sids)
		selKey := semanticSelectionKey{
			ProjectID:   sel.ProjectID,
			SourceID:    sel.SourceID,
			SourceIDs:   sids,
			Mode:        sel.Mode,
			Revision:    sel.Revision,
			Branch:      sel.Branch,
			SnapshotID:  sel.SnapshotID,
			TargetSetID: explicitTS,
		}
		tkeys := make([]semanticTargetKey, 0, len(v.Targets))
		for _, t := range v.Targets {
			tkeys = append(tkeys, semanticTargetKey{
				ProjectID:           t.ProjectID,
				SourceID:            t.SourceID,
				Kind:                t.Kind,
				Mode:                t.Mode,
				SelectionSource:     t.SelectionSource,
				RequestedRevision:   t.RequestedSelection.Revision,
				RequestedBranch:     t.RequestedSelection.Branch,
				RequestedSnapshotID: t.RequestedSelection.SnapshotID,
				ResolvedRevision:    t.ResolvedRevision,
				SnapshotSHA256:      t.SnapshotSHA256,
				AssetPath:           t.AssetPath,
				BytesOrigin:         t.BytesOrigin,
				Availability:        t.Availability,
				Reason:              t.Reason,
				ReassessmentNeeded:  t.ReassessmentNeeded,
			})
		}
		vkeys = append(vkeys, versionKey{
			Ordinal:             v.VersionOrdinal,
			ProjectID:           v.ProjectID,
			DocumentID:          v.DocumentID,
			VersionID:           v.VersionID,
			ManifestSHA256:      v.ManifestSHA256,
			MetadataSHA256:      v.MetadataSHA256,
			SelectedMode:        v.SelectedMode,
			SelectionSource:     v.SelectionSource,
			ExplicitTargetSetID: explicitTS,
			Selection:           selKey,
			Targets:             tkeys,
			Exclusion:           v.ExclusionReason,
		})
	}
	type permPair struct {
		ProjectID string `json:"project_id"`
		Revision  int64  `json:"revision"`
	}
	pp := make([]permPair, 0, len(perms))
	for k, v := range perms {
		pp = append(pp, permPair{ProjectID: k, Revision: v})
	}
	sort.Slice(pp, func(i, j int) bool { return pp[i].ProjectID < pp[j].ProjectID })

	normScope := scope
	normScope.PagePath = normScope.PathPrefix
	if len(normScope.Sources) > 0 {
		normSources := make([]domain.ScanSourceSelector, len(normScope.Sources))
		for i, s := range normScope.Sources {
			sc := s
			sc.SourceIDs = append([]string(nil), s.SourceIDs...)
			sort.Strings(sc.SourceIDs)
			normSources[i] = sc
		}
		sort.Slice(normSources, func(i, j int) bool {
			bi, _ := json.Marshal(normSources[i])
			bj, _ := json.Marshal(normSources[j])
			return string(bi) < string(bj)
		})
		normScope.Sources = normSources
	}

	type actorKey struct {
		PrincipalID       string   `json:"principal_id,omitempty"`
		AuthKind          string   `json:"auth_kind,omitempty"`
		MutationProjectID string   `json:"mutation_project_id,omitempty"`
		Actions           []string `json:"actions,omitempty"`
		ProjectIDs        []string `json:"project_ids,omitempty"`
		VersionIDs        []string `json:"version_ids,omitempty"`
	}
	var ak *actorKey
	if actor.PrincipalID != "" || actor.Scope.Kind != "" {
		ak = &actorKey{
			PrincipalID: actor.PrincipalID,
			AuthKind:    actor.Scope.Kind,
		}
		if actor.Scope.Kind != "owner" {
			actions := append([]string(nil), actor.Scope.Actions...)
			sort.Strings(actions)
			pids := append([]string(nil), actor.Scope.ProjectIDs...)
			sort.Strings(pids)
			vids := append([]string(nil), actor.Scope.VersionIDs...)
			sort.Strings(vids)
			ak.MutationProjectID = actor.MutationProjectID
			ak.Actions = actions
			ak.ProjectIDs = pids
			ak.VersionIDs = vids
		}
	}

	policyForHash := policy
	policyForHash.Schedule = nil
	policyForHash.ScheduleOverridden = false
	payload := struct {
		Actor       *actorKey                 `json:"actor,omitempty"`
		LibraryID   string                    `json:"library_id"`
		Scope       domain.ScanRequestedScope `json:"scope"`
		Versions    []versionKey              `json:"versions"`
		ConfigRev   int64                     `json:"config_revision"`
		Permissions []permPair                `json:"permissions"`
		Policy      domain.ScanPolicySnapshot `json:"policy"`
	}{
		Actor:       ak,
		LibraryID:   libraryID,
		Scope:       normScope,
		Versions:    vkeys,
		ConfigRev:   configRev,
		Permissions: pp,
		Policy:      policyForHash,
	}
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func ComputeEvidenceFingerprint(kind, versionID string, payload any) string {
	raw, _ := json.Marshal(payload)
	sum := sha256.Sum256([]byte(kind + ":" + versionID + ":" + string(raw)))
	return hex.EncodeToString(sum[:])
}
