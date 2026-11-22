package generation

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"reflect"

	"haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/scan"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type generationAccess struct {
	s     *Service
	token string
	key   string
	input Request
}

func (g generationAccess) authenticate(ctx context.Context) (actor domain.Session, err error) {
	err = g.s.Store.Write(ctx, func(tx app.WriteTx) error { var e error; actor, e = g.current(ctx, tx); return e })
	return
}
func (g generationAccess) current(ctx context.Context, tx app.WriteTx) (domain.Session, error) {
	if g.input.scanID == "" {
		a, e := g.s.Auth.AuthenticateWrite(ctx, tx, g.token)
		if e == nil && g.input.FindingID != "" && a.Scope.Kind != "owner" {
			e = domain.ErrDenied
		}
		return a, e
	}
	r, e := tx.ScanRun(g.input.scanID)
	if e != nil {
		return domain.Session{}, e
	}
	j, e := tx.Job(r.JobID)
	if e != nil {
		return domain.Session{}, e
	}
	if j.Kind != "scan" || j.State != "running" || j.CancelRequested {
		return domain.Session{}, domain.ErrStaleWorker
	}
	var captured struct {
		AuthEpoch string `json:"auth_epoch"`
	}
	if json.Unmarshal(j.Scope, &captured) != nil || captured.AuthEpoch == "" {
		return domain.Session{}, domain.ErrDenied
	}
	a := domain.Session{PrincipalID: r.PrincipalID, AuthEpoch: captured.AuthEpoch, Scope: r.CapturedScope, MutationProjectID: r.MutationProjectID}
	// Only the issuer-selected mutation project can receive automatic output.
	// Read-project unions and the current owner cannot widen accepted authority.
	if r.AuthKind != "owner" {
		if r.AuthKind != "workflow" || r.MutationProjectID == "" || r.MutationProjectID != g.input.ProjectID {
			return a, domain.ErrDenied
		}
		p, err := tx.WorkflowPrincipal(r.PrincipalID)
		if err != nil {
			return a, err
		}
		if !p.Active {
			return a, domain.ErrDenied
		}
		a.Scope = auth.RestrictScope(r.CapturedScope, p.Scope)
	}
	if e = auth.AuthorizeAccepted(tx, a.PrincipalID, a.AuthEpoch, "body", g.s.promptTarget(g.key, g.input), a.Scope); e != nil {
		return a, e
	}
	return a, nil
}
func (g generationAccess) authority() app.Authority {
	if g.input.scanID == "" {
		return g.s.Auth.Authority(g.token)
	}
	return g
}
func (g generationAccess) Authorize(ctx context.Context, r domain.Request) error {
	return g.s.Store.Write(ctx, func(tx app.WriteTx) error { return g.AuthorizeWrite(ctx, tx, r) })
}
func (g generationAccess) AuthorizeWrite(ctx context.Context, tx app.WriteTx, r domain.Request) error {
	a, e := g.current(ctx, tx)
	if e != nil {
		return e
	}
	if r.Key.PrincipalID != a.PrincipalID {
		return domain.ErrDenied
	}
	return app.AuthorizeTarget(tx, g.s.promptTarget(r.Key.OperationID, g.input))
}
func (g generationAccess) Filter(ctx context.Context, r domain.Request, v domain.Response) (domain.Response, error) {
	return v, g.Authorize(ctx, r)
}

func (s *Service) findingAdmission(tx app.WriteTx, actor domain.Session, input Request, g domain.GenerationIntent) (*domain.GenerationLink, error) {
	f, e := tx.Finding(input.FindingID)
	if e != nil {
		return nil, e
	}
	b, e := scan.GuardContentFinding(tx, actor, f)
	if e != nil {
		return nil, e
	}
	if input.FindingRevision == nil || f.Revision != *input.FindingRevision {
		return nil, domain.ErrPrecondition
	}
	var p struct {
		Origin struct {
			ProjectID  string `json:"project_id"`
			DocumentID string `json:"document_id"`
			VersionID  string `json:"version_id"`
		} `json:"origin_unit"`
	}
	if json.Unmarshal(f.Proposal, &p) != nil || p.Origin.ProjectID != input.ProjectID || p.Origin.VersionID == "" || f.VersionID == nil || *f.VersionID != p.Origin.VersionID || f.DocumentID == nil || *f.DocumentID != p.Origin.DocumentID {
		return nil, domain.ErrInvalidTarget
	}
	if f.Kind == "new_version_proposal" {
		if input.DocumentID == nil || *input.DocumentID != p.Origin.DocumentID || input.BaseVersionID == nil || *input.BaseVersionID != p.Origin.VersionID {
			return nil, domain.ErrInvalidTarget
		}
		d, e := tx.Document(*input.DocumentID)
		if e != nil {
			return nil, e
		}
		if d.LatestVersionID != *input.BaseVersionID {
			return nil, importer.ErrVersionConflict
		}
	} else if input.DocumentID != nil || input.BaseVersionID != nil {
		return nil, domain.ErrInvalidTarget
	}
	run, e := tx.ScanRun(f.JobID)
	if e != nil {
		return nil, e
	}
	if input.scanID != "" {
		if input.scanID != f.JobID {
			return nil, domain.ErrInvalidTarget
		}
		cfg, e := tx.Configuration()
		if e != nil {
			return nil, e
		}
		current, e := app.ResolveCurrentScanPolicy(cfg, run.EffectivePolicy, input.ProjectID)
		if e != nil {
			return nil, e
		}
		if current.ContentGeneration != "draft" {
			return nil, &app.AutoDraftPolicyDeniedError{
				FindingID:       f.ID,
				FindingRevision: f.Revision,
				ProjectID:       input.ProjectID,
				ConfigRevision:  cfg.Revision,
				EffectiveMode:   current.ContentGeneration,
			}
		}
		if fenced, fErr := app.IsFindingAutoDraftFenced(tx, f); fErr != nil {
			return nil, fErr
		} else if fenced {
			return nil, &app.AutoDraftPolicyDeniedError{
				FindingID:       f.ID,
				FindingRevision: f.Revision,
				ProjectID:       input.ProjectID,
				ConfigRevision:  cfg.Revision,
				EffectiveMode:   current.ContentGeneration,
			}
		}
	}
	link := &domain.GenerationLink{DraftLineage: domain.DraftLineage{FindingID: f.ID, FindingRevision: f.Revision, ScanJobID: f.JobID, AdmissionKind: "owner_selected", RootDraftID: g.DraftID}, JobID: g.JobID, DraftID: g.DraftID, CreatedAt: g.CreatedAt, OwnerBasis: encode(b)}
	link.OriginVersions = scan.ContentFindingVersions(f)
	link.Permissions = map[string]int64{}
	for _, id := range link.OriginVersions {
		v, e := tx.PublishedVersion(id)
		if e != nil {
			return nil, e
		}
		d, e := tx.Document(v.DocumentID)
		if e != nil {
			return nil, e
		}
		scope, e := tx.Scope(d.ProjectID)
		if e != nil {
			return nil, e
		}
		link.Permissions[d.ProjectID] = scope.Project.PermissionsRevision
	}
	if input.scanID != "" {
		link.AdmissionKind = "scan_policy"
	}
	if input.retryDraft != "" {
		if actor.Scope.Kind != "owner" || input.scanID != "" {
			return nil, domain.ErrDenied
		}
		d, e := tx.Draft(input.retryDraft)
		if e != nil {
			return nil, e
		}
		if d.Lineage == nil || d.Lineage.FindingID != f.ID || d.ProjectID != input.ProjectID || !reflect.DeepEqual(d.DocumentID, input.DocumentID) || !reflect.DeepEqual(d.BaseVersionID, input.BaseVersionID) {
			return nil, domain.ErrInvalidTarget
		}
		if importer.DraftValidator(d) != input.retryETag {
			return nil, domain.ErrPrecondition
		}
		if d.State != "failed" && d.State != "rejected" {
			return nil, domain.ErrTransition
		}
		if _, found, e := tx.GenerationSuccessor(d.ID); e != nil {
			return nil, e
		} else if found {
			return nil, &domain.FindingActionError{Status: 409, Code: "INVALID_TRANSITION", Reason: "draft_retry_successor_exists"}
		}
		link.AdmissionKind = "owner_retry"
		link.RootDraftID = d.Lineage.RootDraftID
		link.PredecessorDraftID = &d.ID
		link.FindingRevision = d.Lineage.FindingRevision
	} else if f.Status != "proposed" && !(input.scanID == "" && actor.Scope.Kind == "owner" && domain.OwnerContentCreateEligible(f)) {
		return nil, domain.ErrTransition
	}
	return link, nil
}

func (s *Service) Retry(ctx context.Context, token, key, id, etag string, input Request) (domain.Response, error) {
	if id == "" || etag == "" || input.FindingID == "" {
		return domain.Response{}, domain.ErrInvalidTarget
	}
	input.retryDraft = id
	input.retryETag = etag
	return s.Start(ctx, token, key, input)
}

// StartScanDraft is an accepted-work continuation, never an owner-token fallback.
// The scan worker invokes it outside its writer and yields to the same dispatcher.
func (s *Service) StartScanDraft(ctx context.Context, scanID, findingID string) error {
	var input Request
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		f, e := tx.Finding(findingID)
		if e != nil {
			return e
		}
		if f.JobID != scanID || f.Status != "proposed" || f.VersionID == nil {
			return domain.ErrTransition
		}
		v, e := tx.PublishedVersion(*f.VersionID)
		if e != nil {
			return e
		}
		input = Request{ProjectID: f.ProjectID, DocumentPresent: true, BasePresent: true, Intent: "draft", FindingID: f.ID, FindingRevision: &f.Revision, scanID: scanID, PriorReferences: []domain.ExplanationReference{{VersionID: v.ID, Hash: v.PayloadSHA}}}
		if f.Kind == "new_version_proposal" {
			input.DocumentID = f.DocumentID
			input.BaseVersionID = f.VersionID
		} else if f.Kind != "new_document_proposal" {
			return domain.ErrInvalidTarget
		}
		input.Prompt = fmt.Sprintf("Create an unpublished complete result directory for this selected content gap. Preserve the supplied exact explanation context. Establish source claims only from actually supplied source evidence; identify all unsupported guarantees and uncertainty. Finding theme/proposal: %s\nReason: %s\nLimitations: %s", f.Proposal, f.Rationale, f.Uncertainty)
		return nil
	})
	if err != nil {
		return err
	}
	h := sha256.Sum256([]byte("scan-draft:" + scanID + ":" + findingID))
	key := fmt.Sprintf("%x-%x-%x-%x-%x", h[:4], h[4:6], h[6:8], h[8:10], h[10:16])
	_, err = s.Start(ctx, "", key, input)
	return err
}
