package storage

import (
	"encoding/json"
	"sort"

	"haeryong.local/haeryong/internal/domain"
)

// Finding decision identity is shared by admission and detached publication.
func ManagementCandidate(f domain.Finding) (domain.ManagementEffect, error) {
	var p struct {
		TargetDocumentID string `json:"target_document_id"`
		TargetVersionID  string `json:"target_version_id"`
		TargetPagePath   string `json:"target_page_path"`
		TargetRegionID   string `json:"target_region_id"`
		RelationType     string `json:"relation_type"`
		MechanismKey     string `json:"mechanism_key"`
		Topic            string `json:"topic"`
	}
	if json.Unmarshal(f.Proposal, &p) != nil || f.DocumentID == nil || f.VersionID == nil {
		return domain.ManagementEffect{}, domain.ErrInvalidTarget
	}
	m := domain.ManagementEffect{Kind: f.Kind, From: domain.ManagementAnchor{DocumentID: *f.DocumentID, VersionID: *f.VersionID, PagePath: f.PagePath, RegionID: f.RegionID}, Topic: p.Topic, TopicID: domain.ManagementDigest(p.Topic), RelationType: p.RelationType, MechanismKey: p.MechanismKey}
	if f.Kind == "related_explanation" {
		m.Target = &domain.ManagementAnchor{DocumentID: p.TargetDocumentID, VersionID: p.TargetVersionID, PagePath: decisionNullableString(p.TargetPagePath), RegionID: decisionNullableString(p.TargetRegionID)}
	}
	return m, nil
}
func FindingMaterialValue(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, v := range x {
			switch k {
			case "job_id", "finding_id", "assessment_id", "coverage_set_id", "target_set_id", "read_id", "verification_id", "attempt_id", "attempt_facts", "captured_at", "assessed_at", "verified_at", "checked_at", "created_at", "updated_at", "rationale", "uncertainty", "config_revision", "permissions_revision", "shortlist_fingerprint", "captured_read_id", "source_capture_id", "owner_decision_revisions":
				continue
			}
			out[k] = FindingMaterialValue(v)
		}
		return out
	case []any:
		out := make([]any, 0, len(x))
		for _, v := range x {
			out = append(out, FindingMaterialValue(v))
		}
		sort.Slice(out, func(i, j int) bool { return string(decisionJSON(out[i])) < string(decisionJSON(out[j])) })
		return out
	}
	return v
}
func FindingDecisionIdentity(tx WriteTx, f domain.Finding) (string, string, error) {
	var proposal, evidence any
	if json.Unmarshal(f.Proposal, &proposal) != nil || json.Unmarshal(f.Evidence, &evidence) != nil {
		return "", "", domain.ErrReconciliation
	}
	key := domain.ManagementDigest([]any{f.Kind, f.VersionID, f.PagePath, f.RegionID, FindingMaterialValue(proposal)})
	if f.Kind == "related_explanation" || f.Kind == "topic_assignment" {
		m, e := ManagementCandidate(f)
		if e != nil {
			return "", "", e
		}
		key = m.Key()
	}
	if f.Kind == "freshness_assessment" {
		var a domain.Assessment
		if json.Unmarshal(f.Proposal, &a) != nil {
			return "", "", domain.ErrReconciliation
		}
		var scope any
		if json.Unmarshal(a.ScopeJSON, &scope) != nil {
			return "", "", domain.ErrReconciliation
		}
		key = domain.ManagementDigest([]any{f.Kind, f.VersionID, scope})
	}
	material := []any{"decision-evidence-v1", f.Kind, f.VersionID, f.PagePath, f.RegionID, FindingMaterialValue(evidence)}
	for _, id := range FindingVersions(f) {
		v, e := tx.PublishedVersion(id)
		if e != nil {
			return "", "", e
		}
		material = append(material, []string{id, v.ManifestSHA, v.PayloadSHA, v.MetadataHash})
	}
	if f.TargetSetID != nil && *f.TargetSetID != "" {
		ts, e := tx.TargetSetByID(*f.TargetSetID)
		if e != nil {
			return "", "", e
		}
		var targets any
		if json.Unmarshal(ts.TargetsJSON, &targets) != nil {
			return "", "", domain.ErrReconciliation
		}
		// Resolved targets and inspected evidence define novelty; a request mode
		// or another allocated capture identity cannot dismiss the owner choice.
		material = append(material, FindingMaterialValue(targets))
	}
	return key, domain.ManagementDigest(material), nil
}

func decisionJSON(v any) []byte { b, _ := json.Marshal(v); return b }
func decisionNullableString(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}
