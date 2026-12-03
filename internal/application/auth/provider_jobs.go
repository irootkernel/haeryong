package auth

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"strings"
)

type ResumeJobRequest struct {
	Decision           string `json:"decision"`
	ExpectedGeneration int64  `json:"expected_attempt_generation"`
}

func JobETag(j domain.Job) string {
	j = redactProviderInvocation(j)
	b, _ := json.Marshal(struct {
		domain.Job
		ContextRefs contextrefs.Refs `json:"context_refs,omitempty"`
	}{Job: j})
	h := sha256.Sum256(b)
	return fmt.Sprintf(`"job-%s-%x"`, j.ID, h[:])
}

// Provider operational status remains owner-readable when its original payload
// becomes hidden. It carries no scope, result, source identity or private text.
func projectProviderJob(tx app.WriteTx, actor domain.Session, j domain.Job) (domain.Job, error) {
	if e := visibleScanJobForActor(tx, actor, j); e != nil {
		return j, e
	}
	if j.Kind == "maintenance" && j.ParentID != "" && actor.Scope.Kind != "owner" {
		parent, e := tx.Job(j.ParentID)
		if e != nil {
			return j, e
		}
		if e := visibleScanJobForActor(tx, actor, parent); e != nil {
			return j, e
		}
	}
	e := visibleJob(tx, j)
	if e == nil {
		return projectScanJobForActor(actor, redactProviderInvocation(j)), nil
	}
	if !domain.ProviderJob(j.Kind) || actor.Scope.Kind != "owner" || (!errors.Is(e, domain.ErrNotFound) && !errors.Is(e, domain.ErrDenied)) {
		return j, e
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) != nil || (scope.PrincipalID != actor.PrincipalID && j.Kind != "maintenance") {
		return j, domain.ErrNotFound
	}
	j.ProjectionETag = JobETag(j)
	j.ContextRefs = contextrefs.Refs{}
	j.Scope = json.RawMessage(`{}`)
	j.Result = nil
	j.Permissions = nil
	j.ParentID = ""
	j.UploadID = ""
	return j, nil
}

func projectScanJobForActor(actor domain.Session, j domain.Job) domain.Job {
	if actor.Scope.Kind == "owner" || j.Kind != "scan" || len(j.Result) == 0 {
		return j
	}
	allowed := make(map[string]bool, len(actor.Scope.ProjectIDs))
	for _, pid := range actor.Scope.ProjectIDs {
		pid = strings.TrimSpace(pid)
		if pid != "" {
			allowed[pid] = true
		}
	}
	var rep domain.ScanReport
	if json.Unmarshal(j.Result, &rep) != nil {
		return j
	}
	changed := false
	filterProjects := func(list []string) []string {
		if len(list) == 0 {
			return list
		}
		var out []string
		for _, pid := range list {
			if allowed[pid] {
				out = append(out, pid)
			} else {
				changed = true
			}
		}
		return out
	}
	filterPerms := func(m map[string]int64) map[string]int64 {
		if len(m) == 0 {
			return m
		}
		out := make(map[string]int64, len(m))
		for pid, rev := range m {
			if allowed[pid] {
				out[pid] = rev
			} else {
				changed = true
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	if rep.RequestedScope != nil {
		rsCopy := *rep.RequestedScope
		rsCopy.ProjectIDs = filterProjects(rsCopy.ProjectIDs)
		rep.RequestedScope = &rsCopy
	}
	if rep.EffectivePolicy != nil {
		epCopy := *rep.EffectivePolicy
		epCopy.ProjectIDs = filterProjects(epCopy.ProjectIDs)
		rep.EffectivePolicy = &epCopy
	}
	rep.PermissionsRevisions = filterPerms(rep.PermissionsRevisions)
	if pa := rep.PolicyAudit; pa != nil {
		auditCopy := *pa
		if pa.CapturedPolicy != nil {
			cpCopy := *pa.CapturedPolicy
			cpCopy.ProjectIDs = filterProjects(cpCopy.ProjectIDs)
			auditCopy.CapturedPolicy = &cpCopy
		}
		if pa.EffectivePolicy != nil {
			epCopy := *pa.EffectivePolicy
			epCopy.ProjectIDs = filterProjects(epCopy.ProjectIDs)
			auditCopy.EffectivePolicy = &epCopy
		}
		auditCopy.CapturedPermissionsRevisions = filterPerms(pa.CapturedPermissionsRevisions)
		auditCopy.LastEvaluatedPermissionsRevisions = filterPerms(pa.LastEvaluatedPermissionsRevisions)
		if len(pa.ProjectModes) > 0 {
			pmOut := make(map[string]domain.ScanPolicyProjectModes, len(pa.ProjectModes))
			for pid, pm := range pa.ProjectModes {
				if allowed[pid] {
					pmOut[pid] = pm
				} else {
					changed = true
				}
			}
			if len(pmOut) == 0 {
				pmOut = nil
			}
			auditCopy.ProjectModes = pmOut
		}
		if len(pa.Observations) > 0 {
			var obsOut []domain.ScanPolicyRevisionObservation
			for _, obs := range pa.Observations {
				if obs.ProjectID != "" && !allowed[obs.ProjectID] {
					changed = true
					continue
				}
				obsCopy := obs
				obsCopy.PermissionsRevisions = filterPerms(obs.PermissionsRevisions)
				obsOut = append(obsOut, obsCopy)
			}
			auditCopy.Observations = obsOut
		}
		rep.PolicyAudit = &auditCopy
	}
	if changed {
		if raw, err := json.Marshal(rep); err == nil {
			j.Result = raw
		}
	}
	return j
}
func providerReconcileOnly(tx app.WriteTx, actor domain.Session, r domain.Request) (bool, error) {
	parts := strings.Split(strings.Trim(r.Target, "/"), "/")
	if len(parts) != 5 || parts[0] != "api" || parts[1] != "v1" || parts[2] != "jobs" || parts[4] != "resume" || r.Method != "POST" {
		return false, nil
	}
	var input ResumeJobRequest
	if json.Unmarshal(r.Body, &input) != nil || input.Decision != "reconcile_only" {
		return false, nil
	}
	if actor.Scope.Kind != "owner" || actor.PrincipalID != r.Key.PrincipalID {
		return false, domain.ErrDenied
	}
	j, e := tx.Job(parts[3])
	if e != nil {
		return false, e
	}
	if j.Kind == "scan" {
		return true, nil
	}
	if !domain.ProviderJob(j.Kind) {
		return false, nil
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) != nil || (scope.PrincipalID != actor.PrincipalID && j.Kind != "maintenance") {
		return false, domain.ErrNotFound
	}
	return true, nil
}
func (s *Service) ResumeJob(ctx context.Context, token, id, key, match string, input ResumeJobRequest) (domain.Response, error) {
	if match == "" {
		return domain.Response{}, sec.ErrMissing
	}
	if input.ExpectedGeneration < 1 || (input.Decision != "continue" && input.Decision != "retry" && input.Decision != "reconcile_only") {
		return domain.Response{}, sec.ErrInvalid
	}
	actor, e := s.Authenticate(ctx, token)
	if e != nil {
		return domain.Response{}, e
	}
	if actor.Scope.Kind != "owner" {
		return domain.Response{}, domain.ErrDenied
	}
	if s.AIDisabled {
		j, e := s.Store.Job(ctx, id)
		if e != nil {
			return domain.Response{}, e
		}
		if domain.ProviderJob(j.Kind) || j.Kind == "scan" {
			return domain.Response{}, domain.ErrFeatureNotReady
		}
	}
	b, _ := json.Marshal(input)
	r := domain.Request{Key: domain.OperationKey{PrincipalID: actor.PrincipalID, OperationID: key}, Method: "POST", Target: "/api/v1/jobs/" + id + "/resume", Body: b, Preconditions: map[string]string{"If-Match": match}}
	return app.Execute(ctx, s.Store, s.Authority(token), r, nil, func(tx app.WriteTx, _ domain.Receipt) (domain.Response, error) {
		j, e := tx.Job(id)
		if e != nil {
			return domain.Response{}, e
		}
		if JobETag(j) != match {
			return domain.Response{}, domain.ErrPrecondition
		}
		h, e := tx.RecoveryHold()
		if e != nil {
			return domain.Response{}, e
		}
		if h != nil && h.State != "reviewed" {
			return domain.Response{}, domain.ErrReconciliation
		}
		j, e = tx.ResumeProviderJob(id, input.ExpectedGeneration, input.Decision)
		if errors.Is(e, domain.ErrStaleWorker) {
			e = domain.ErrTransition
		}
		if e != nil {
			return domain.Response{}, e
		}
		tag := JobETag(j)
		j, e = projectProviderJob(tx, actor, j)
		if e != nil {
			return domain.Response{}, e
		}
		body, _ := json.Marshal(j)
		return domain.Response{Status: 200, Body: body, Headers: map[string]string{"ETag": tag}}, nil
	})
}

func redactProviderInvocation(j domain.Job) domain.Job {
	if !domain.ProviderJob(j.Kind) {
		return j
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(j.Scope, &fields) == nil {
		delete(fields, "invocation")
		j.Scope, _ = json.Marshal(fields)
	}
	return j
}
