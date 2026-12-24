package manager

import (
	"context"
	"encoding/json"
	"errors"
	"sort"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// ProviderStatusHook optionally supplies live provider status snapshots when
// AI is enabled and Dolgorae is running.
type ProviderStatusHook func(context.Context) domain.ProviderStatusList

// ListProviders returns owner-visible per-provider status, minimum_version
// floors, active owner approvals (including standing Agy approvals), and
// configured session-kind defaults. It works under BOTH ai.enabled: false and
// ai.enabled: true without failing with FEATURE_NOT_READY (T-012-06-06).
func (s *Service) ListProviders(ctx context.Context, liveHook ProviderStatusHook, dolgoraeReady bool) (domain.ManagerProvidersView, error) {
	cfg, err := s.Store.Configuration(ctx)
	if err != nil {
		return domain.ManagerProvidersView{}, err
	}
	var parsedAI struct {
		AI struct {
			Enabled bool `json:"enabled"`
		} `json:"ai"`
	}
	_ = json.Unmarshal(cfg.Value, &parsedAI)
	dolgCfg, err := domain.ExtractDolgoraeConfig(cfg.Value)
	if err != nil {
		return domain.ManagerProvidersView{}, err
	}

	liveByID := map[string]domain.ProviderStatus{}
	if parsedAI.AI.Enabled && liveHook != nil {
		list := liveHook(ctx)
		for _, item := range list.Items {
			liveByID[item.Provider] = item
		}
	}

	defaults := map[string]string{
		domain.SessionKindJudgment:         dolgCfg.DefaultProvider(domain.SessionKindJudgment),
		domain.SessionKindManager:          dolgCfg.DefaultProvider(domain.SessionKindManager),
		domain.SessionKindWorkspaceWriting: dolgCfg.DefaultProvider(domain.SessionKindWorkspaceWriting),
	}

	items := make([]domain.ManagerProviderStatusView, 0, 3)
	for _, pid := range domain.DolgoraeProviders() {
		driverID, minVer, _ := domain.DolgoraeDriverForProvider(pid)
		enabled := dolgCfg.ProviderEnabled(pid)
		approvals := append([]string{}, dolgCfg.GateApprovals[pid]...)
		sort.Strings(approvals)
		item := domain.ManagerProviderStatusView{
			ProviderID:         pid,
			DriverID:           driverID,
			TransportID:        domain.TransportDolgorae,
			MinimumVersion:     minVer,
			Enabled:            enabled,
			State:              "ai_disabled",
			Reason:             "ai_disabled",
			AuthenticationMode: "unknown",
			Approvals:          approvals,
			StandingAgyApplied: pid == domain.ProviderAgy && dolgCfg.StandingAgyApplied,
		}
		if pid == domain.ProviderAgy {
			t := true
			item.WebSearchPresent = &t
			f := false
			item.WorkspaceFileDeletion = &f
		}
		if !enabled {
			item.State = "paused"
			item.Reason = "provider_disabled"
		} else if parsedAI.AI.Enabled {
			if live, ok := liveByID[pid]; ok {
				item.State = live.State
				item.Reason = live.Reason
				item.Version = live.Version
				if live.MinimumVersion != "" {
					item.MinimumVersion = live.MinimumVersion
				}
				if live.Authentication != "" {
					item.AuthenticationMode = live.Authentication
				}
				if live.WebSearchPresent != nil {
					item.WebSearchPresent = live.WebSearchPresent
				}
				if live.WorkspaceFileDeletion != nil {
					item.WorkspaceFileDeletion = live.WorkspaceFileDeletion
				}
			} else if dolgCfg.BinaryPath != "" && !dolgoraeReady {
				item.State = "provider_error"
				item.Reason = "dolgorae_unavailable"
			} else {
				item.State = "provider_error"
				item.Reason = "transport_unavailable"
			}
		}
		items = append(items, item)
	}

	return domain.ManagerProvidersView{
		AIEnabled:          parsedAI.AI.Enabled,
		ConfigRevision:     cfg.Revision,
		DolgoraeConfigured: dolgCfg.BinaryPath != "",
		DolgoraeReady:      parsedAI.AI.Enabled && dolgoraeReady,
		Defaults:           defaults,
		Items:              items,
	}, nil
}

// ListManagerRuns returns owner-visible admitted manager runs with selected
// provider, persona, web_search flag, state, and latest gate outcome.
func (s *Service) ListManagerRuns(ctx context.Context, limit int) (domain.ManagerRunListPage, error) {
	return s.ListManagerRunsPage(ctx, "", limit)
}

// ListManagerRunsPage returns a paginated list of owner-visible admitted
// manager runs using an opaque cursor (L1).
func (s *Service) ListManagerRunsPage(ctx context.Context, cursor string, limit int) (domain.ManagerRunListPage, error) {
	out := domain.ManagerRunListPage{Items: []domain.ManagerRunSummary{}}
	effLimit, err := normalizeLimit(limit)
	if err != nil {
		return out, err
	}
	type runCursor struct {
		CreatedAt string `json:"c"`
		JobID     string `json:"j"`
	}
	var cur runCursor
	if cursor != "" {
		if err := decodeCursor(cursor, &cur); err != nil {
			return out, err
		}
	}
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		jobs, err := tx.Jobs()
		if err != nil {
			return err
		}
		var all []domain.ManagerRunSummary
		for _, j := range jobs {
			if j.Kind != "scan" {
				continue
			}
			var scope struct {
				Origin     string   `json:"origin"`
				RunKind    string   `json:"run_kind"`
				ScopeKind  string   `json:"scope_kind"`
				ProjectIDs []string `json:"project_ids"`
				PersonaID  string   `json:"persona_id"`
				ProviderID string   `json:"provider_id"`
				WebSearch  bool     `json:"web_search"`
				Admission  string   `json:"admission_origin"`
			}
			if json.Unmarshal(j.Scope, &scope) != nil {
				continue
			}
			if scope.RunKind != "manager" && scope.Origin != "manager_run" {
				continue
			}
			summary := domain.ManagerRunSummary{
				JobID:      j.ID,
				ScopeKind:  scope.ScopeKind,
				ProjectIDs: scope.ProjectIDs,
				PersonaID:  scope.PersonaID,
				ProviderID: scope.ProviderID,
				WebSearch:  scope.WebSearch,
				Origin:     scope.Admission,
				State:      j.State,
				AttemptIDs: []string{},
			}
			if summary.ProjectIDs == nil {
				summary.ProjectIDs = []string{}
			}
			if run, rErr := tx.ScanRun(j.ID); rErr == nil {
				summary.Stage = run.Stage
				summary.CreatedAt = run.CapturedAt
				summary.UpdatedAt = run.UpdatedAt
				if summary.PersonaID == "" {
					summary.PersonaID = run.RequestedScope.PersonaID
				}
				if !summary.WebSearch {
					summary.WebSearch = run.RequestedScope.WebSearch
				}
			}
			if atts, aErr := tx.ProviderAttempts(j.ID); aErr == nil {
				for _, att := range atts {
					summary.AttemptIDs = append(summary.AttemptIDs, att.ID)
					if att.Transport != nil && att.Transport.Dolgorae != nil {
						gp := att.Transport.Dolgorae.GatesPassed
						summary.GatesPassed = &gp
						summary.Refusal = att.Transport.Dolgorae.RefusalReason
					}
				}
			}
			all = append(all, summary)
		}
		sort.Slice(all, func(i, j int) bool {
			if all[i].CreatedAt != all[j].CreatedAt {
				return all[i].CreatedAt > all[j].CreatedAt
			}
			return all[i].JobID < all[j].JobID
		})
		for _, item := range all {
			if cursor != "" {
				if item.CreatedAt > cur.CreatedAt || (item.CreatedAt == cur.CreatedAt && item.JobID <= cur.JobID) {
					continue
				}
			}
			if len(out.Items) == effLimit {
				last := out.Items[len(out.Items)-1]
				c := encodeCursor(runCursor{CreatedAt: last.CreatedAt, JobID: last.JobID})
				out.NextCursor = &c
				break
			}
			out.Items = append(out.Items, item)
		}
		return nil
	})
	return out, err
}

// GetAttemptAudit returns the owner-visible gate outcomes, evidence levels,
// refusal reasons, active approvals, mailbox delivery, web search usage, exit
// proof, and purge confirmation for one provider attempt.
func (s *Service) GetAttemptAudit(ctx context.Context, attemptID string) (domain.ManagerAttemptAuditView, error) {
	var out domain.ManagerAttemptAuditView
	if !domain.ValidManagerAttemptID(attemptID) {
		return out, domain.ErrInvalidTarget
	}
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		att, err := tx.ProviderAttempt(attemptID)
		if err != nil {
			return err
		}
		out = domain.ManagerAttemptAuditView{
			AttemptID:  att.ID,
			JobID:      att.JobID,
			ProviderID: att.Provider,
			State:      att.State,
			Reason:     att.Reason,
			RequestID:  att.RequestID,
			SessionID:  att.SessionID,
			Approvals:  []string{},
		}
		if j, jErr := tx.Job(att.JobID); jErr == nil {
			var scope struct {
				ProviderID string `json:"provider_id"`
				PersonaID  string `json:"persona_id"`
				WebSearch  bool   `json:"web_search"`
				Invocation *struct {
					Session *domain.ManagerSessionBinding `json:"session"`
				} `json:"invocation"`
			}
			if json.Unmarshal(j.Scope, &scope) == nil {
				if out.ProviderID == "" {
					out.ProviderID = scope.ProviderID
				}
				out.PersonaID = scope.PersonaID
				out.WebSearch = scope.WebSearch
				if scope.Invocation != nil && scope.Invocation.Session != nil {
					if out.PersonaID == "" {
						out.PersonaID = scope.Invocation.Session.PersonaID
					}
					if scope.Invocation.Session.WebSearch {
						out.WebSearch = true
					}
				}
			}
		}
		if cfg, cErr := tx.Configuration(); cErr == nil {
			if dolgCfg, dErr := domain.ExtractDolgoraeConfig(cfg.Value); dErr == nil && out.ProviderID != "" {
				approvals := append([]string{}, dolgCfg.GateApprovals[out.ProviderID]...)
				sort.Strings(approvals)
				out.Approvals = approvals
			}
		}
		if res, rErr := tx.ResourceRow(managerAttemptFactsKind, attemptID); rErr == nil {
			var facts domain.ManagerAttemptFacts
			if json.Unmarshal(res.Value, &facts) == nil {
				out.AttemptFacts = &facts
			}
		} else if !errors.Is(rErr, domain.ErrNotFound) {
			return rErr
		}
		if att.Transport != nil && att.Transport.Dolgorae != nil {
			cp := *att.Transport.Dolgorae
			out.Dolgorae = &cp
		}
		return nil
	})
	return out, err
}
