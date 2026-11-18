package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"haeryong.local/haeryong/internal/domain"
	"sort"
	"strings"
	"time"
)

func MaintenanceMemberVisible(tx WriteTx, actor domain.Session, project, document, version string) bool {
	p, e := tx.Scope(project)
	if e != nil || p.Project.Lifecycle == "trash" || p.Project.Lifecycle == "purged" {
		return false
	}
	if document != "" {
		d, e := tx.Document(document)
		if e != nil || d.ProjectID != project || d.Lifecycle == "trash" || d.Lifecycle == "purged" {
			return false
		}
	}
	return version == "" || FindingVersionVisible(tx, actor, version)
}

func MaintenanceMembers(tx WriteTx, run string) ([]domain.ScanCapturedVersion, error) {
	out := []domain.ScanCapturedVersion{}
	after := 0
	for {
		rows, e := tx.ScanCapturedVersions(run, after, 256)
		if e != nil {
			return nil, e
		}
		if len(rows) == 0 {
			return out, nil
		}
		out = append(out, rows...)
		after = rows[len(rows)-1].VersionOrdinal
	}
}

func MaintenanceFindings(tx WriteTx, actor domain.Session, run string) ([]domain.Finding, error) {
	out := []domain.Finding{}
	at, id := "", ""
	for {
		rows, e := tx.JobFindings(domain.FindingFilter{JobID: run, Limit: 200}, at, id)
		if e != nil {
			return nil, e
		}
		if len(rows) == 0 {
			return out, nil
		}
		for _, f := range rows {
			if FindingVisible(tx, actor, f) {
				out = append(out, f)
			}
		}
		last := rows[len(rows)-1]
		at, id = last.CreatedAt, last.ID
	}
}

func MaintenanceLinks(tx WriteTx, run string) ([]domain.GenerationLink, error) {
	out := []domain.GenerationLink{}
	after := ""
	for {
		rows, e := tx.GenerationLinks(run, after, 256)
		if e != nil {
			return nil, e
		}
		if len(rows) == 0 {
			return out, nil
		}
		out = append(out, rows...)
		after = rows[len(rows)-1].DraftID
	}
}

// All counting and Review reads share the caller's current-authority metadata
// transaction. No source byte, provider, queue or history mutation is involved.
func MaintenanceCurrent(tx WriteTx, actor domain.Session, run domain.ScanRun, at string) (domain.MaintenanceCounts, map[string][]domain.ReviewImpact, error) {
	out := domain.MaintenanceCounts{AsOf: at, Basis: "current_authority", DraftsByState: map[string]int{}, DraftsByAdmission: map[string]int{}, Usage: json.RawMessage("null")}
	impacts := map[string][]domain.ReviewImpact{}
	findings, e := MaintenanceFindings(tx, actor, run.JobID)
	if e != nil {
		return out, nil, e
	}
	byID := map[string]domain.Finding{}
	for _, f := range findings {
		byID[f.ID] = f
	}
	links, e := MaintenanceLinks(tx, run.JobID)
	if e != nil {
		return out, nil, e
	}
	seenDraft := map[string]bool{}
	for _, l := range links {
		f, ok := byID[l.FindingID]
		if !ok {
			continue
		}
		d, e := tx.Draft(l.DraftID)
		if e != nil {
			return out, nil, e
		}
		if !MaintenanceMemberVisible(tx, actor, d.ProjectID, valueOrEmpty(d.DocumentID), valueOrEmpty(d.BaseVersionID)) {
			continue
		}
		allowed := true
		for _, v := range l.OriginVersions {
			allowed = allowed && FindingVersionVisible(tx, actor, v)
		}
		if !allowed {
			continue
		}
		if !seenDraft[d.ID] {
			seenDraft[d.ID] = true
			out.Drafts++
			out.DraftsByState[d.State]++
			out.DraftsByAdmission[l.AdmissionKind]++
		}
		// An admitted update affects its original exact base, including after
		// separate publication. A new-document context never has this meaning.
		if f.Kind == "new_version_proposal" && d.BaseVersionID != nil {
			impacts[*d.BaseVersionID] = append(impacts[*d.BaseVersionID], domain.ReviewImpact{Kind: "admitted_new_version", FindingID: maintenanceNullable(f.ID), DraftID: maintenanceNullable(d.ID)})
		}
	}
	attempts, e := tx.MaintenanceAttempts(run.JobID)
	if e != nil {
		return out, nil, e
	}
	for _, kind := range attempts {
		out.ProviderAttempts++
		if kind == "scan_policy" {
			out.AutomaticAttempts++
		} else {
			out.ExplicitAttempts++
		}
	}
	for _, f := range findings {
		if f.Status != "proposed" && f.Status != "applied" && !domain.OwnerContentCreateEligible(f) {
			continue
		}
		if f.VersionID == nil {
			continue
		}
		switch f.Kind {
		case "new_version_proposal":
			actionable, e := MaintenanceActionableUpdate(tx, run, f)
			if e != nil {
				return out, nil, e
			}
			if !actionable {
				continue
			}
			impacts[*f.VersionID] = append(impacts[*f.VersionID], domain.ReviewImpact{Kind: "actionable_new_version", FindingID: maintenanceNullable(f.ID)})
		case "freshness_assessment":
			var result domain.FreshnessResult
			if json.Unmarshal(f.Evidence, &result) != nil {
				continue
			}
			for _, u := range result.Units {
				if strings.TrimSpace(u.Discrepancy) != "" && len(u.Citations) > 0 {
					impacts[*f.VersionID] = append(impacts[*f.VersionID], domain.ReviewImpact{Kind: "evidenced_discrepancy", FindingID: maintenanceNullable(f.ID)})
					break
				}
			}
		}
	}
	// Fetch the scan's published contributions once. Most progress turns have
	// none; an unchanged full roster must not trigger per-member authority and
	// assessment queries merely to establish that absence.
	byVersion, e := tx.MaintenanceAssessmentUnitsByVersion(run.JobID)
	if e != nil {
		return out, nil, e
	}
	cvs := []domain.ScanCapturedVersion{}
	if len(byVersion) > 0 {
		cvs, e = MaintenanceMembers(tx, run.JobID)
		if e != nil {
			return out, nil, e
		}
	}
	seen := map[string]bool{}
	for _, cv := range cvs {
		units := byVersion[cv.VersionID]
		if len(units) == 0 {
			continue
		}
		if cv.VersionID == "" || seen[cv.VersionID] || !MaintenanceMemberVisible(tx, actor, cv.ProjectID, cv.DocumentID, cv.VersionID) {
			continue
		}
		seen[cv.VersionID] = true
		for _, u := range units {
			if strings.TrimSpace(u.Discrepancy) != "" {
				impacts[cv.VersionID] = append(impacts[cv.VersionID], domain.ReviewImpact{Kind: "published_discrepancy", AssessmentID: maintenanceNullable(u.AssessmentID)})
			}
		}
	}
	for version, rows := range impacts {
		if !FindingVersionVisible(tx, actor, version) {
			delete(impacts, version)
			continue
		}
		r, e := tx.Review(actor.PrincipalID, version)
		if errors.Is(e, domain.ErrNotFound) {
			delete(impacts, version)
			continue
		}
		if e != nil {
			return out, nil, e
		}
		if r.State != "reviewed" {
			delete(impacts, version)
			continue
		}
		unique := map[string]bool{}
		filtered := []domain.ReviewImpact{}
		for _, row := range rows {
			row.ReviewRevision, row.ReviewedAt = r.Revision, r.ReviewedAt
			key := maintenanceValidator(row)
			if !unique[key] {
				unique[key] = true
				filtered = append(filtered, row)
			}
		}
		sort.Slice(filtered, func(i, j int) bool { return maintenanceValidator(filtered[i]) < maintenanceValidator(filtered[j]) })
		impacts[version] = filtered
		out.AffectedReviewedVersions++
	}
	return out, impacts, nil
}

func valueOrEmpty(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}

// A historical proposed row is not by itself an actionable update. Reads use
// exact origin/base and the existing narrow decision and permission generations;
// admitted drafts retain their separate actual-impact attribution above.
func MaintenanceActionableUpdate(tx WriteTx, run domain.ScanRun, f domain.Finding) (bool, error) {
	parent, err := tx.Job(run.JobID)
	if err != nil {
		return false, err
	}
	if parent.CancelRequested || parent.State == "cancelled" {
		return false, nil
	}
	if f.DocumentID == nil || f.VersionID == nil {
		return false, nil
	}
	d, err := tx.Document(*f.DocumentID)
	if err != nil {
		return false, err
	}
	if d.LatestVersionID != *f.VersionID {
		return false, nil
	}
	var proposal struct {
		Origin struct {
			ProjectID  string `json:"project_id"`
			DocumentID string `json:"document_id"`
			VersionID  string `json:"version_id"`
		} `json:"origin_unit"`
	}
	if json.Unmarshal(f.Proposal, &proposal) != nil || proposal.Origin.ProjectID != d.ProjectID || proposal.Origin.DocumentID != d.ID || proposal.Origin.VersionID != *f.VersionID {
		return false, nil
	}
	for _, id := range FindingVersions(f) {
		v, e := tx.PublishedVersion(id)
		if e != nil {
			return false, e
		}
		doc, e := tx.Document(v.DocumentID)
		if e != nil {
			return false, e
		}
		p, e := tx.Scope(doc.ProjectID)
		if e != nil {
			return false, e
		}
		expected, ok := run.PermissionsRevisions[doc.ProjectID]
		if !ok || p.Project.PermissionsRevision != expected {
			return false, nil
		}
	}
	b, found, err := tx.FindingDecisionBasis(f.ID)
	if err != nil {
		return false, err
	}
	if !found {
		return false, nil
	}
	choice, _, err := tx.FindingDecision(b.Key)
	if err != nil {
		return false, err
	}
	return choice.Revision == b.OwnerRevision && choice.Action != "reject" && choice.Action != "undo", nil
}

func MaintenanceFindingCounts(tx WriteTx, run *domain.ScanRun) error {
	summary, err := tx.ScanFindingSummary(run.JobID)
	if err != nil {
		return err
	}
	run.Report.Findings = summary
	counts := domain.ScanOverlayCounts{}
	effects := map[string]bool{}
	at, id := "", ""
	for {
		rows, err := tx.JobFindings(domain.FindingFilter{JobID: run.JobID, Limit: 200}, at, id)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		for _, f := range rows {
			if f.Kind != "related_explanation" && f.Kind != "topic_assignment" && f.Kind != "freshness_assessment" {
				continue
			}
			switch f.Status {
			case "proposed":
				counts.Proposed++
			case "rejected":
				counts.Rejected++
			case "applied":
				var ref struct {
					Overlay    string `json:"overlay_id"`
					Assessment string `json:"assessment_id"`
				}
				if json.Unmarshal(f.AppliedRef, &ref) != nil {
					continue
				}
				if ref.Overlay != "" {
					effects["overlay:"+ref.Overlay] = true
				}
				if ref.Assessment != "" {
					effects["assessment:"+ref.Assessment] = true
				}
			}
		}
		last := rows[len(rows)-1]
		at, id = last.CreatedAt, last.ID
	}
	counts.Applied = len(effects)
	run.Report.Overlays = counts
	return nil
}

// CaptureMaintenanceSnapshot is the sole integration hook for Main's existing
// scan writer. Call after native UpdateScanRun refresh, inside that same
// transaction. Set terminal=true only at actual settlement. Main's writer must
// retain terminal reports rather than refreshing them on later owner actions.
// Later reads and explicit retries never invoke this function.
func CaptureMaintenanceSnapshot(tx WriteTx, run *domain.ScanRun, revision int64, at string, terminal bool) error {
	callerTrigger := run.Report.ScheduleTrigger
	if callerTrigger == nil {
		callerTrigger = run.ScheduleTrigger
	}
	callerCoalesced := run.Report.CoalescedTriggers
	stored, err := tx.ScanRun(run.JobID)
	if err != nil && !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	if err == nil && stored.Report.SnapshotBasis != nil && stored.Report.SnapshotBasis.Kind == "terminal" {
		run.Report = stored.Report
		return nil
	}
	if err == nil {
		run.Report = stored.Report
	}
	if run.Report.ScheduleTrigger == nil && callerTrigger != nil {
		run.Report.ScheduleTrigger = callerTrigger
	}
	if len(run.Report.CoalescedTriggers) == 0 && len(callerCoalesced) > 0 {
		run.Report.CoalescedTriggers = callerCoalesced
	}
	run.ScheduleTrigger = run.Report.ScheduleTrigger
	if run.Report.SnapshotBasis != nil && run.Report.SnapshotBasis.Kind == "terminal" {
		return nil
	}
	if revision < 1 {
		return domain.ErrInvalidTarget
	}
	if _, err = time.Parse(time.RFC3339Nano, at); err != nil {
		return domain.ErrInvalidTarget
	}
	a, e := tx.AuthState()
	if e != nil {
		return e
	}
	counts, _, e := MaintenanceCurrent(tx, domain.Session{PrincipalID: a.OwnerID, Scope: domain.CredentialScope{Kind: "owner"}}, *run, at)
	if e != nil {
		return e
	}
	run.Report.Drafts = counts.Drafts
	run.Report.AffectedReviewedVersions = counts.AffectedReviewedVersions
	run.Report.ProviderAttempts = counts.ProviderAttempts
	if e = MaintenanceFindingCounts(tx, run); e != nil {
		return e
	}
	kind := "progress"
	if terminal {
		kind = "terminal"
	}
	run.Report.SnapshotBasis = &domain.ScanSnapshotBasis{Kind: kind, AsOf: &at, RunRevision: revision, MetricKnown: map[string]bool{"drafts": true, "affected_reviewed_versions": true, "provider_attempts": true, "usage": false}}
	return tx.SaveScanReportSnapshot(run.JobID, run.Report)
}

func FindingVersionVisible(tx WriteTx, actor domain.Session, verID string) bool {
	if verID == "" {
		return true
	}
	if tomb, err := tx.TombstonedVersion(verID); err != nil || tomb {
		return false
	}
	v, err := tx.PublishedVersion(verID)
	if err != nil {
		return false
	}
	doc, err := tx.Document(v.DocumentID)
	if err != nil || doc.Lifecycle == "trash" || doc.Lifecycle == "purged" {
		return false
	}
	if pScope, err := tx.Scope(doc.ProjectID); err != nil || pScope.Project.Lifecycle == "trash" || pScope.Project.Lifecycle == "purged" {
		return false
	}
	if actor.Scope.Kind != "" && actor.Scope.Kind != "owner" {
		if _, _, err := CheckSourceVersion(tx, actor, verID); err != nil {
			return false
		}
	}
	return true
}

func FindingVisible(tx WriteTx, actor domain.Session, f domain.Finding) bool {
	if f.Reason == "document_purged" {
		return false
	}
	if pScope, err := tx.Scope(f.ProjectID); err != nil || pScope.Project.Lifecycle == "trash" || pScope.Project.Lifecycle == "purged" {
		return false
	}
	if f.DocumentID != nil && *f.DocumentID != "" {
		doc, err := tx.Document(*f.DocumentID)
		if err != nil || doc.Lifecycle == "trash" || doc.Lifecycle == "purged" {
			return false
		}
	}
	if f.VersionID != nil && *f.VersionID != "" {
		if !FindingVersionVisible(tx, actor, *f.VersionID) {
			return false
		}
	}
	var prop struct {
		Purged           bool   `json:"purged"`
		TargetProjectID  string `json:"target_project_id"`
		TargetDocumentID string `json:"target_document_id"`
		TargetVersionID  string `json:"target_version_id"`
		OriginUnit       *struct {
			ProjectID  string `json:"project_id"`
			DocumentID string `json:"document_id"`
			VersionID  string `json:"version_id"`
		} `json:"origin_unit"`
	}
	if len(f.Proposal) > 0 && json.Unmarshal(f.Proposal, &prop) == nil {
		if prop.Purged {
			return false
		}
		if prop.TargetProjectID != "" {
			if pScope, err := tx.Scope(prop.TargetProjectID); err != nil || pScope.Project.Lifecycle == "trash" || pScope.Project.Lifecycle == "purged" {
				return false
			}
		}
		if prop.TargetDocumentID != "" {
			doc, err := tx.Document(prop.TargetDocumentID)
			if err != nil || doc.Lifecycle == "trash" || doc.Lifecycle == "purged" {
				return false
			}
		}
		if prop.TargetVersionID != "" {
			if !FindingVersionVisible(tx, actor, prop.TargetVersionID) {
				return false
			}
		}
		if prop.OriginUnit != nil {
			if prop.OriginUnit.ProjectID != "" {
				if pScope, err := tx.Scope(prop.OriginUnit.ProjectID); err != nil || pScope.Project.Lifecycle == "trash" || pScope.Project.Lifecycle == "purged" {
					return false
				}
			}
			if prop.OriginUnit.DocumentID != "" {
				doc, err := tx.Document(prop.OriginUnit.DocumentID)
				if err != nil || doc.Lifecycle == "trash" || doc.Lifecycle == "purged" {
					return false
				}
			}
			if prop.OriginUnit.VersionID != "" {
				if !FindingVersionVisible(tx, actor, prop.OriginUnit.VersionID) {
					return false
				}
			}
		}
	}
	if len(f.Evidence) > 0 {
		var evArr []struct {
			VersionID string `json:"version_id"`
		}
		if json.Unmarshal(f.Evidence, &evArr) == nil {
			for _, ev := range evArr {
				if ev.VersionID != "" && !FindingVersionVisible(tx, actor, ev.VersionID) {
					return false
				}
			}
		} else {
			var evObj struct {
				VersionID string `json:"version_id"`
			}
			if json.Unmarshal(f.Evidence, &evObj) == nil && evObj.VersionID != "" {
				if !FindingVersionVisible(tx, actor, evObj.VersionID) {
					return false
				}
			}
		}
	}
	return true
}

func FindingVersions(f domain.Finding) []string {
	set := map[string]bool{}
	if f.VersionID != nil {
		set[*f.VersionID] = true
	}
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, v := range x {
				if k == "version_id" || k == "target_version_id" || k == "source_version_id" {
					if id, ok := v.(string); ok && id != "" {
						set[id] = true
					}
				}
				walk(v)
			}
		case []any:
			for _, v := range x {
				walk(v)
			}
		}
	}
	for _, raw := range []json.RawMessage{f.Proposal, f.Evidence} {
		var v any
		if json.Unmarshal(raw, &v) == nil {
			walk(v)
		}
	}
	out := []string{}
	for id := range set {
		if id != "" {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func maintenanceNullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
func maintenanceValidator(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return "\"sha256-" + hex.EncodeToString(h[:]) + "\""
}
