package scan

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"time"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type MaintenancePageOptions struct {
	Cursor, Impact string
	Limit          int
}
type maintenanceCursor struct {
	Binding string `json:"binding"`
	After   int    `json:"after"`
}

func reportValidator(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return `"sha256-` + hex.EncodeToString(h[:]) + `"`
}

// Authentication and the owner check precede the job lookup. Missing targets
// remain fixed unavailable rows rather than making the entire run disappear.
func (s *Service) maintenanceRead(ctx context.Context, token, id string, fn func(app.WriteTx, domain.Session, domain.Job, domain.ScanRun) error) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error {
		actor, err := s.Auth.AuthenticateWrite(ctx, tx, token)
		if err != nil {
			return err
		}
		if actor.Scope.Kind != "owner" {
			return domain.ErrDenied
		}
		j, err := tx.Job(id)
		if err != nil {
			return err
		}
		if j.Kind != "scan" {
			return domain.ErrNotFound
		}
		run, err := tx.ScanRun(id)
		if err != nil {
			return err
		}
		return fn(tx, actor, j, run)
	})
}

func reportMemberVisible(tx app.WriteTx, actor domain.Session, project, document, version string) bool {
	return app.MaintenanceMemberVisible(tx, actor, project, document, version)
}
func reportMembers(tx app.WriteTx, run string) ([]domain.ScanCapturedVersion, error) {
	return app.MaintenanceMembers(tx, run)
}
func reportFindings(tx app.WriteTx, actor domain.Session, run string) ([]domain.Finding, error) {
	return app.MaintenanceFindings(tx, actor, run)
}
func reportLinks(tx app.WriteTx, run string) ([]domain.GenerationLink, error) {
	return app.MaintenanceLinks(tx, run)
}
func maintenanceCurrent(tx app.WriteTx, actor domain.Session, run domain.ScanRun, at string) (domain.MaintenanceCounts, map[string][]domain.ReviewImpact, error) {
	return app.MaintenanceCurrent(tx, actor, run, at)
}
func valueOrEmpty(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
func reportActionableUpdate(tx app.WriteTx, run domain.ScanRun, f domain.Finding) (bool, error) {
	return app.MaintenanceActionableUpdate(tx, run, f)
}

func snapshotFindingCounts(tx app.WriteTx, run *domain.ScanRun) error {
	return app.MaintenanceFindingCounts(tx, run)
}
func CaptureMaintenanceSnapshot(tx app.WriteTx, run *domain.ScanRun, revision int64, at string, terminal bool) error {
	return app.CaptureMaintenanceSnapshot(tx, run, revision, at, terminal)
}

func (s *Service) MaintenanceReport(ctx context.Context, token, id string) (domain.MaintenanceReport, error) {
	var out domain.MaintenanceReport
	err := s.maintenanceRead(ctx, token, id, func(tx app.WriteTx, actor domain.Session, j domain.Job, run domain.ScanRun) error {
		// job.result is the authoritative persisted snapshot; never synthesize
		// historical personal state from today's metadata.
		if len(j.Result) == 0 || json.Unmarshal(j.Result, &out.RunSnapshot) != nil {
			return domain.ErrContentIntegrity
		}
		if out.RunSnapshot.ScheduleTrigger == nil && run.Report.ScheduleTrigger != nil {
			out.RunSnapshot.ScheduleTrigger = run.Report.ScheduleTrigger
		}
		if len(out.RunSnapshot.CoalescedTriggers) == 0 && len(run.Report.CoalescedTriggers) > 0 {
			out.RunSnapshot.CoalescedTriggers = run.Report.CoalescedTriggers
		}
		out.JobID = id
		out.SnapshotBasis = domain.ScanSnapshotBasis{Kind: "legacy_unmeasured", MetricKnown: map[string]bool{"drafts": false, "affected_reviewed_versions": false, "provider_attempts": false, "usage": false}}
		if out.RunSnapshot.SnapshotBasis != nil {
			out.SnapshotBasis = *out.RunSnapshot.SnapshotBasis
		}
		at := s.Now().UTC().Format(time.RFC3339Nano)
		var e error
		var impacts map[string][]domain.ReviewImpact
		out.Current, impacts, e = maintenanceCurrent(tx, actor, run, at)
		if e != nil {
			return e
		}
		// Captured totals remain intact. Hide private source selectors and any
		// historical target identity that is no longer currently readable.
		targets := []domain.ScanSourceTarget{}
		for _, target := range out.RunSnapshot.SourceTargets {
			if !reportMemberVisible(tx, actor, target.ProjectID, "", "") {
				continue
			}
			// Explicit metadata allowlist. Asset paths and raw selectors are
			// private source configuration, never part of this report DTO.
			targets = append(targets, domain.ScanSourceTarget{ProjectID: target.ProjectID, SourceID: target.SourceID, Kind: target.Kind, Mode: target.Mode, SelectionSource: target.SelectionSource, ResolvedRevision: target.ResolvedRevision, SnapshotSHA256: target.SnapshotSHA256, BytesOrigin: target.BytesOrigin, Availability: target.Availability, Reason: target.Reason, ReassessmentNeeded: target.ReassessmentNeeded, CapturedAt: target.CapturedAt})
		}
		out.RunSnapshot.SourceTargets = targets
		permissions := map[string]int64{}
		for pid, revision := range out.RunSnapshot.PermissionsRevisions {
			if reportMemberVisible(tx, actor, pid, "", "") {
				permissions[pid] = revision
			}
		}
		out.RunSnapshot.PermissionsRevisions = permissions
		if ep := out.RunSnapshot.EffectivePolicy; ep != nil && len(ep.ProjectIDs) > 0 {
			epCopy := *ep
			var epProjs []string
			for _, pid := range ep.ProjectIDs {
				if reportMemberVisible(tx, actor, pid, "", "") {
					epProjs = append(epProjs, pid)
				}
			}
			epCopy.ProjectIDs = epProjs
			out.RunSnapshot.EffectivePolicy = &epCopy
		}
		if out.RunSnapshot.PolicyAudit == nil && run.Report.PolicyAudit != nil {
			out.RunSnapshot.PolicyAudit = run.Report.PolicyAudit
		}
		if pa := out.RunSnapshot.PolicyAudit; pa != nil {
			auditCopy := *pa
			if pa.CapturedPolicy != nil && len(pa.CapturedPolicy.ProjectIDs) > 0 {
				cpCopy := *pa.CapturedPolicy
				var cpProjs []string
				for _, pid := range pa.CapturedPolicy.ProjectIDs {
					if reportMemberVisible(tx, actor, pid, "", "") {
						cpProjs = append(cpProjs, pid)
					}
				}
				cpCopy.ProjectIDs = cpProjs
				auditCopy.CapturedPolicy = &cpCopy
			}
			if pa.EffectivePolicy != nil && len(pa.EffectivePolicy.ProjectIDs) > 0 {
				epCopy := *pa.EffectivePolicy
				var epProjs []string
				for _, pid := range pa.EffectivePolicy.ProjectIDs {
					if reportMemberVisible(tx, actor, pid, "", "") {
						epProjs = append(epProjs, pid)
					}
				}
				epCopy.ProjectIDs = epProjs
				auditCopy.EffectivePolicy = &epCopy
			}
			if len(pa.CapturedPermissionsRevisions) > 0 {
				capPerms := map[string]int64{}
				for pid, rev := range pa.CapturedPermissionsRevisions {
					if reportMemberVisible(tx, actor, pid, "", "") {
						capPerms[pid] = rev
					}
				}
				auditCopy.CapturedPermissionsRevisions = capPerms
			}
			if len(pa.LastEvaluatedPermissionsRevisions) > 0 {
				evalPerms := map[string]int64{}
				for pid, rev := range pa.LastEvaluatedPermissionsRevisions {
					if reportMemberVisible(tx, actor, pid, "", "") {
						evalPerms[pid] = rev
					}
				}
				auditCopy.LastEvaluatedPermissionsRevisions = evalPerms
			}
			if len(pa.ProjectModes) > 0 {
				pModes := map[string]domain.ScanPolicyProjectModes{}
				for pid, pm := range pa.ProjectModes {
					if reportMemberVisible(tx, actor, pid, "", "") {
						pModes[pid] = pm
					}
				}
				auditCopy.ProjectModes = pModes
			}
			if len(pa.Observations) > 0 {
				var obsList []domain.ScanPolicyRevisionObservation
				for _, obs := range pa.Observations {
					if obs.ProjectID != "" && !reportMemberVisible(tx, actor, obs.ProjectID, "", "") {
						continue
					}
					obsCopy := obs
					if len(obs.PermissionsRevisions) > 0 {
						op := map[string]int64{}
						for pid, rev := range obs.PermissionsRevisions {
							if reportMemberVisible(tx, actor, pid, "", "") {
								op[pid] = rev
							}
						}
						obsCopy.PermissionsRevisions = op
					}
					obsList = append(obsList, obsCopy)
				}
				auditCopy.Observations = obsList
			}
			out.RunSnapshot.PolicyAudit = &auditCopy
		}
		if q := out.RunSnapshot.RequestedScope; q != nil {
			copy := *q
			copy.Sources = nil
			copy.OwnerRevisions = nil
			copy.FindingID = ""
			copy.ExpectedFindingRevision = nil
			copy.ProjectIDs = nil
			for _, pid := range q.ProjectIDs {
				if reportMemberVisible(tx, actor, pid, "", "") {
					copy.ProjectIDs = append(copy.ProjectIDs, pid)
				}
			}
			if copy.VersionID != "" && !checkVersionVisibleForFinding(tx, actor, copy.VersionID) {
				copy.VersionID = ""
				copy.DocumentID = ""
				copy.PagePath = ""
				copy.PathPrefix = ""
				copy.RegionID = ""
				copy.TargetSetID = ""
			}
			copy.DocumentIDs = nil
			for _, did := range q.DocumentIDs {
				d, e := tx.Document(did)
				if e == nil && reportMemberVisible(tx, actor, d.ProjectID, did, "") {
					copy.DocumentIDs = append(copy.DocumentIDs, did)
				}
			}
			if copy.DocumentID != "" {
				d, e := tx.Document(copy.DocumentID)
				if e != nil || !reportMemberVisible(tx, actor, d.ProjectID, copy.DocumentID, "") {
					copy.DocumentID = ""
				}
			}
			out.RunSnapshot.RequestedScope = &copy
		}
		repairs := []string{}
		for _, v := range out.RunSnapshot.IncompleteReferenceRepairs {
			if checkVersionVisibleForFinding(tx, actor, v) {
				repairs = append(repairs, v)
			}
		}
		out.RunSnapshot.IncompleteReferenceRepairs = repairs
		base := "/api/v1/jobs/" + url.PathEscape(id)
		out.MembersURL = base + "/members"
		out.ItemsURL = base + "/items"
		out.FindingsURL = base + "/findings"
		out.DraftsURL = "/api/v1/drafts?scan_job_id=" + url.QueryEscape(id)
		binding, _, e := reportPageCursor(tx, actor, j, run, "maintenance-report", MaintenancePageOptions{}, impacts)
		if e != nil {
			return e
		}
		out.ETag = reportValidator([]any{binding.Binding, out})
		return nil
	})
	return out, err
}

func reportPageCursor(tx app.WriteTx, actor domain.Session, j domain.Job, run domain.ScanRun, resource string, o MaintenancePageOptions, impacts map[string][]domain.ReviewImpact) (maintenanceCursor, int, error) {
	n := o.Limit
	if n == 0 {
		n = 50
	}
	if n < 1 || n > 200 {
		return maintenanceCursor{}, 0, domain.ErrInvalidTarget
	}
	l, e := tx.Library()
	if e != nil {
		return maintenanceCursor{}, 0, e
	}
	cvs, e := reportMembers(tx, j.ID)
	if e != nil {
		return maintenanceCursor{}, 0, e
	}
	authority := []any{}
	for _, cv := range cvs {
		p, e := tx.Scope(cv.ProjectID)
		state := any(nil)
		if e == nil {
			state = p.Project
		}
		authority = append(authority, []any{cv.VersionOrdinal, state, reportMemberVisible(tx, actor, cv.ProjectID, cv.DocumentID, cv.VersionID), impacts[cv.VersionID]})
	}
	c := maintenanceCursor{Binding: reportValidator([]any{l.ID, l.RuntimeGeneration, actor.PrincipalID, actor.Scope, j.ID, run.ScopeHash, j.Revision, run.UpdatedAt, resource, o.Impact, n, authority})}
	if o.Cursor != "" {
		raw, e := base64.RawURLEncoding.DecodeString(o.Cursor)
		var prior maintenanceCursor
		if e != nil || json.Unmarshal(raw, &prior) != nil || prior.Binding != c.Binding || prior.After < 1 {
			return c, 0, sec.ErrInvalid
		}
		c = prior
	}
	return c, n, nil
}

func reportCursorNext(c maintenanceCursor, after int) *string {
	c.After = after
	raw, _ := json.Marshal(c)
	v := base64.RawURLEncoding.EncodeToString(raw)
	return &v
}

func memberCoverage(tx app.WriteTx, run, version string) (json.RawMessage, error) {
	sets, e := tx.CoverageSetsByVersion(version, "")
	if e != nil {
		return nil, e
	}
	// Prefer the actual full set linked by this run. Historical observation
	// C/A selection remains solely with query.composeApplicable.
	intents, e := tx.MaintenanceIntentsByScan(run)
	if e != nil {
		return nil, e
	}
	id := ""
	for _, m := range intents {
		if m.VersionID == version && m.FullCoverageSetID != "" {
			id = m.FullCoverageSetID
			break
		}
	}
	var selected *domain.CoverageSet
	for i := range sets {
		set := &sets[i]
		if set.ID == id {
			selected = set
			break
		}
		if id == "" && set.Origin == "freshness:"+run {
			selected = set
		}
	}
	if selected == nil {
		return json.RawMessage("null"), nil
	}
	units, e := app.AllRequiredUnits(tx, selected.ID)
	if e != nil {
		return nil, e
	}
	contributions, e := tx.MaintenanceAssessmentUnits(run, version)
	if e != nil {
		return nil, e
	}
	latest := map[string]domain.AssessmentUnit{}
	key := func(target, kind, page, region string) string {
		raw, _ := json.Marshal([]string{target, kind, page, region})
		return string(raw)
	}
	for _, u := range contributions {
		if u.TargetSetID == selected.TargetSetID {
			latest[key(u.TargetSetID, u.Kind, u.PagePath, u.RegionID)] = u
		}
	}
	assessed := 0
	for _, u := range units {
		if v, ok := latest[key(u.TargetSetID, u.Kind, u.PagePath, u.RegionID)]; ok && v.Outcome == "assessed" {
			assessed++
		}
	}
	raw, e := json.Marshal(map[string]any{"coverage_set_id": selected.ID, "unit_kind": selected.UnitKind, "eligible": len(units), "assessed": assessed, "complete": len(units) > 0 && assessed == len(units), "units_url": "/api/v1/versions/" + url.PathEscape(version) + "/assessments/coverage?coverage_set_id=" + url.QueryEscape(selected.ID) + "&scan_job_id=" + url.QueryEscape(run)})
	return raw, e
}

func (s *Service) JobMembers(ctx context.Context, token, id string, o MaintenancePageOptions) (domain.ScanPage[domain.ScanMember], error) {
	out := domain.ScanPage[domain.ScanMember]{Items: []domain.ScanMember{}}
	if o.Impact != "" && o.Impact != "reviewed" {
		return out, domain.ErrInvalidTarget
	}
	err := s.maintenanceRead(ctx, token, id, func(tx app.WriteTx, actor domain.Session, j domain.Job, run domain.ScanRun) error {
		_, impacts, e := maintenanceCurrent(tx, actor, run, "")
		if e != nil {
			return e
		}
		c, n, e := reportPageCursor(tx, actor, j, run, "members", o, impacts)
		if e != nil {
			return e
		}
		after := c.After
		last := after
		for {
			rows, e := tx.ScanCapturedVersions(id, after, 256)
			if e != nil {
				return e
			}
			if len(rows) == 0 {
				break
			}
			for _, v := range rows {
				after = v.VersionOrdinal
				if o.Impact == "reviewed" && len(impacts[v.VersionID]) == 0 {
					continue
				}
				if len(out.Items) == n {
					out.NextCursor = reportCursorNext(c, last)
					out.ETag = reportValidator([]any{c.Binding, o.Cursor, out})
					return nil
				}
				row := domain.ScanMember{Ordinal: v.VersionOrdinal, Availability: "unavailable", MaterializedUnits: v.MaterializedUnits, RequiredUnits: v.UnitCount, EnumerationState: v.EnumState, Coverage: json.RawMessage("null"), ReviewedImpact: []domain.ReviewImpact{}}
				if reportMemberVisible(tx, actor, v.ProjectID, v.DocumentID, v.VersionID) {
					row.Availability = "available"
					row.ProjectID = nullableStr(v.ProjectID)
					row.DocumentID = nullableStr(v.DocumentID)
					row.VersionID = nullableStr(v.VersionID)
					row.ExclusionReason = nullableStr(v.ExclusionReason)
					row.ReviewedImpact = impacts[v.VersionID]
					if row.ReviewedImpact == nil {
						row.ReviewedImpact = []domain.ReviewImpact{}
					}
					if v.VersionID != "" {
						row.Coverage, e = memberCoverage(tx, id, v.VersionID)
						if e != nil {
							return e
						}
					}
				} else {
					row.EnumerationState = "unavailable"
				}
				out.Items = append(out.Items, row)
				last = v.VersionOrdinal
			}
		}
		out.ETag = reportValidator([]any{c.Binding, o.Cursor, out})
		return nil
	})
	return out, err
}

func (s *Service) JobItems(ctx context.Context, token, id string, o MaintenancePageOptions) (domain.ScanPage[domain.ScanItemView], error) {
	out := domain.ScanPage[domain.ScanItemView]{Items: []domain.ScanItemView{}}
	if o.Impact != "" {
		return out, domain.ErrInvalidTarget
	}
	err := s.maintenanceRead(ctx, token, id, func(tx app.WriteTx, actor domain.Session, j domain.Job, run domain.ScanRun) error {
		c, n, e := reportPageCursor(tx, actor, j, run, "items", o, nil)
		if e != nil {
			return e
		}
		rows, e := tx.JobItems(id, c.After, n+1)
		if e != nil {
			return e
		}
		for i, v := range rows {
			if i == n {
				out.NextCursor = reportCursorNext(c, rows[i-1].Ordinal)
				break
			}
			row := domain.ScanItemView{Ordinal: v.Ordinal, Availability: "unavailable", UnitKind: v.UnitKind, State: v.State}
			if reportMemberVisible(tx, actor, v.ProjectID, v.DocumentID, v.VersionID) {
				row.Availability = "available"
				row.VersionID = nullableStr(v.VersionID)
				row.PagePath = nullableStr(v.PagePath)
				row.RegionID = nullableStr(v.RegionID)
				row.Reason = nullableStr(v.Reason)
				if v.FindingID != "" {
					f, e := tx.Finding(v.FindingID)
					if e == nil && visibleFindingForActor(tx, actor, f) {
						row.FindingID = nullableStr(v.FindingID)
					}
				}
			}
			out.Items = append(out.Items, row)
		}
		out.ETag = reportValidator([]any{c.Binding, o.Cursor, out})
		return nil
	})
	return out, err
}
