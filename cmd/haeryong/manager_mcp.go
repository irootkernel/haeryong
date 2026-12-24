package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/foundation"
	"haeryong.local/haeryong/internal/adapters/gitreader"
	sourcefiles "haeryong.local/haeryong/internal/adapters/source"
	appmanager "haeryong.local/haeryong/internal/application/manager"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/domain"
)

func openManagerService(ctx context.Context, opt options) (*foundation.Store, *appmanager.Service, func(), error) {
	locked, err := service.OpenWriter(opt.selection)
	if err != nil {
		return nil, nil, nil, err
	}
	profile := locked.Profile
	store := foundation.New(nil)
	state, closer, err := store.Prepare(ctx, profile)
	if err != nil {
		_ = locked.Close()
		return nil, nil, nil, err
	}
	if !state.Ready {
		_ = closer()
		_ = locked.Close()
		return nil, nil, nil, errors.New("profile storage is not ready")
	}
	reg := domain.NewProviderRegistry(codex.Declaration())
	store.SetProviderRegistry(reg)
	env := envFrom(ctx)
	var envLookup func(string) (string, bool)
	var homeDir, configDir func() (string, error)
	if env != nil {
		envLookup = env.EnvLookup
		homeDir = env.UserHomeDir
		configDir = env.UserConfigDir
	}
	defaultClient, _ := clientDirectoryWith(opt, configDir)
	profilesRoot, _ := service.DefaultProfilesRootWith(envLookup, homeDir)
	extra := []string{}
	if profilesRoot != "" {
		extra = append(extra, profilesRoot)
	}
	if defaultClient != "" {
		extra = append(extra, filepath.Join(defaultClient, "credential.json"))
	}
	files := sourcefiles.ManagedFilesWithProviders(profile.DataDir, reg, envLookup, homeDir, configDir, extra...)
	svc := appmanager.New(store, store, gitreader.New(), files, reg)
	cleanup := func() {
		_ = closer()
		_ = locked.Close()
	}
	return store, svc, cleanup, nil
}

func managerMCPCommand(ctx context.Context, opt options) error {
	credFile := opt.flags["credential-file"]
	attemptID := opt.flags["attempt-id"]
	if credFile == "" {
		return invalid("--credential-file is required")
	}
	if attemptID == "" {
		return invalid("--attempt-id is required")
	}
	if !domain.ValidManagerAttemptID(attemptID) {
		return invalid("invalid --attempt-id")
	}
	// Pre-validate credential file permissions/shape before taking the profile lock.
	if _, err := appmanager.ReadCredentialFile(credFile); err != nil {
		return commandError{3, err}
	}
	// When the running daemon passes --daemon-endpoint, relay tool calls over
	// POST /local/v1/manager/mcp-tool instead of acquiring writer.lock (H2).
	if ep := strings.TrimSpace(opt.flags["daemon-endpoint"]); ep != "" {
		httpCli := &http.Client{Timeout: 60 * time.Second}
		relay := func(rCtx context.Context, cf domain.ManagerCredentialFile, attID, toolName string, rawArgs json.RawMessage) ([]byte, error) {
			if len(rawArgs) == 0 {
				rawArgs = json.RawMessage("{}")
			}
			payload, err := json.Marshal(map[string]any{
				"credential": cf,
				"attempt_id": attID,
				"tool_name":  toolName,
				"arguments":  rawArgs,
			})
			if err != nil {
				return nil, err
			}
			req, err := http.NewRequestWithContext(rCtx, http.MethodPost, strings.TrimRight(ep, "/")+"/local/v1/manager/mcp-tool", bytes.NewReader(payload))
			if err != nil {
				return nil, err
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := httpCli.Do(req)
			if err != nil {
				return nil, err
			}
			defer resp.Body.Close()
			body, err := io.ReadAll(resp.Body)
			if err != nil {
				return nil, err
			}
			if resp.StatusCode >= 400 {
				return nil, domain.ErrManagerAuth
			}
			return body, nil
		}
		if err := appmanager.ServeMCPRelay(ctx, credFile, attemptID, relay, os.Stdin, os.Stdout); err != nil {
			if errors.Is(err, domain.ErrManagerAuth) ||
				errors.Is(err, domain.ErrManagerExpired) ||
				errors.Is(err, domain.ErrManagerRevoked) ||
				errors.Is(err, domain.ErrManagerMismatch) ||
				errors.Is(err, domain.ErrDenied) {
				return commandError{3, err}
			}
			return err
		}
		return nil
	}
	_, svc, cleanup, err := openManagerService(ctx, opt)
	if err != nil {
		return err
	}
	defer cleanup()
	if err := svc.ServeMCP(ctx, credFile, attemptID, os.Stdin, os.Stdout); err != nil {
		if errors.Is(err, domain.ErrManagerAuth) ||
			errors.Is(err, domain.ErrManagerExpired) ||
			errors.Is(err, domain.ErrManagerRevoked) ||
			errors.Is(err, domain.ErrManagerMismatch) ||
			errors.Is(err, domain.ErrDenied) {
			return commandError{3, err}
		}
		return err
	}
	return nil
}

func managerCommand(ctx context.Context, opt options, emit func(any) error) error {
	sub := strings.Join(opt.command, " ")
	switch sub {
	case "manager credential issue":
		attemptID := opt.flags["attempt-id"]
		providerID := opt.flags["provider-id"]
		outputPath := opt.flags["output"]
		ttlRaw := opt.flags["ttl-seconds"]
		if attemptID == "" || providerID == "" || outputPath == "" {
			return invalid("manager credential issue requires --attempt-id, --provider-id, and --output")
		}
		ttlSec := int64(3600)
		if ttlRaw != "" {
			v, err := strconv.ParseInt(ttlRaw, 10, 64)
			if err != nil || v < domain.ManagerMinTTLSeconds || v > domain.ManagerMaxTTLSeconds {
				return invalid(fmt.Sprintf("--ttl-seconds must be between %d and %d", domain.ManagerMinTTLSeconds, domain.ManagerMaxTTLSeconds))
			}
			ttlSec = v
		}
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		cred, err := svc.IssueCredential(ctx, attemptID, providerID, time.Duration(ttlSec)*time.Second, outputPath)
		if err != nil {
			if errors.Is(err, domain.ErrConflict) {
				return commandError{4, err}
			}
			if errors.Is(err, domain.ErrInvalidTarget) {
				return commandError{2, err}
			}
			return err
		}
		// Never emit raw token bytes; only metadata and output path.
		return emit(map[string]any{
			"credential_id": cred.ID,
			"attempt_id":    cred.AttemptID,
			"provider_id":   cred.ProviderID,
			"expires_at":    cred.ExpiresAt,
			"output_path":   outputPath,
		})
	case "manager credential revoke":
		attemptID := opt.flags["attempt-id"]
		if attemptID == "" {
			return invalid("manager credential revoke requires --attempt-id")
		}
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		if err := svc.RevokeCredential(ctx, attemptID); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return commandError{4, err}
			}
			return err
		}
		return emit(map[string]any{"attempt_id": attemptID, "revoked": true})
	case "manager calls":
		attemptID := opt.flags["attempt-id"]
		if attemptID == "" {
			return invalid("manager calls requires --attempt-id")
		}
		var afterSeq int64
		if raw := opt.flags["cursor"]; raw != "" {
			v, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || v < 0 {
				return invalid("invalid --cursor")
			}
			afterSeq = v
		}
		var limit int
		if raw := opt.flags["limit"]; raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil || v < 1 || v > domain.ManagerMaxLimit {
				return invalid("invalid --limit")
			}
			limit = v
		}
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		page, err := svc.ListToolCalls(ctx, attemptID, afterSeq, limit)
		if err != nil {
			return err
		}
		return emit(page)
	case "manager apply-correction":
		findingID := opt.flags["finding"]
		etag := opt.flags["if-match"]
		if findingID == "" || etag == "" {
			return invalid("manager apply-correction requires --finding and --if-match")
		}
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		res, err := svc.AcceptTextCorrection(ctx, "", findingID, etag)
		if err != nil {
			if errors.Is(err, domain.ErrPrecondition) || errors.Is(err, domain.ErrConflict) ||
				errors.Is(err, domain.ErrTransition) || errors.Is(err, domain.ErrManagerNoMatch) ||
				errors.Is(err, domain.ErrManagerAmbiguous) || errors.Is(err, domain.ErrManagerStaleBase) {
				return commandError{4, err}
			}
			if errors.Is(err, domain.ErrInvalidTarget) {
				return commandError{2, err}
			}
			return err
		}
		return emit(res)
	case "manager notes list":
		var limit int
		if raw := opt.flags["limit"]; raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil || v < 1 || v > domain.ManagerMaxLimit {
				return invalid("invalid --limit")
			}
			limit = v
		}
		filter := domain.ManagerNoteFilter{
			ScopeKind:      opt.flags["scope-kind"],
			ProjectID:      opt.flags["project"],
			Topic:          opt.flags["topic"],
			IncludeExpired: opt.flags["active-only"] != "true",
		}
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		page, err := svc.ListNotes(ctx, filter, opt.flags["cursor"], limit)
		if err != nil {
			if errors.Is(err, domain.ErrInvalidTarget) {
				return commandError{2, err}
			}
			return err
		}
		return emit(page)
	case "manager notes show":
		noteID := opt.flags["note-id"]
		if noteID == "" {
			return invalid("manager notes show requires --note-id")
		}
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		note, err := svc.GetNote(ctx, noteID)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return commandError{4, err}
			}
			if errors.Is(err, domain.ErrInvalidTarget) {
				return commandError{2, err}
			}
			return err
		}
		return emit(note)
	case "manager notes delete":
		noteID := opt.flags["note-id"]
		if noteID == "" {
			return invalid("manager notes delete requires --note-id")
		}
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		if err := svc.DeleteNote(ctx, noteID); err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return commandError{4, err}
			}
			if errors.Is(err, domain.ErrInvalidTarget) {
				return commandError{2, err}
			}
			return err
		}
		return emit(map[string]any{"note_id": noteID, "deleted": true})
	case "manager personas list":
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		view, err := svc.ListPersonas(ctx)
		if err != nil {
			return err
		}
		return emit(view)
	case "manager runs start":
		// AI-gated: fail closed when ai.enabled is false.
		store, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		cfg, cfgErr := store.Configuration(ctx)
		if cfgErr != nil {
			return cfgErr
		}
		var parsed struct {
			AI struct {
				Enabled bool `json:"enabled"`
			} `json:"ai"`
		}
		_ = json.Unmarshal(cfg.Value, &parsed)
		if !parsed.AI.Enabled {
			return commandError{5, errors.New("FEATURE_NOT_READY: ai.enabled is false")}
		}
		var projects []string
		if raw := opt.flags["projects"]; raw != "" {
			for _, p := range strings.Split(raw, ",") {
				if trimmed := strings.TrimSpace(p); trimmed != "" {
					projects = append(projects, trimmed)
				}
			}
		} else if p := opt.flags["project"]; p != "" {
			projects = append(projects, p)
		}
		res, err := svc.AdmitManagerRun(ctx, "", domain.ManagerRunRequest{
			ProjectIDs:     projects,
			IncludeLibrary: opt.flags["include-library"] == "true",
			PersonaID:      opt.flags["persona-id"],
			WebSearch:      opt.flags["web-search"] == "true",
			Origin:         "manual",
		})
		if err != nil {
			if errors.Is(err, domain.ErrManagerBudgetExhausted) || errors.Is(err, domain.ErrPrecondition) || errors.Is(err, domain.ErrNotFound) {
				return commandError{4, err}
			}
			if errors.Is(err, domain.ErrInvalidTarget) {
				return commandError{2, err}
			}
			return err
		}
		return emit(res)
	case "manager providers", "manager providers status":
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		view, err := svc.ListProviders(ctx, nil, false)
		if err != nil {
			return err
		}
		// Clearly distinguish offline config inspection from live daemon probes (M8).
		return emit(map[string]any{
			"source":              "offline_config_only",
			"ai_enabled":          view.AIEnabled,
			"config_revision":     view.ConfigRevision,
			"dolgorae_configured": view.DolgoraeConfigured,
			"dolgorae_ready":      view.DolgoraeReady,
			"defaults":            view.Defaults,
			"items":               view.Items,
		})
	case "manager runs list":
		var limit int
		if raw := opt.flags["limit"]; raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil || v < 1 || v > domain.ManagerMaxLimit {
				return invalid("invalid --limit")
			}
			limit = v
		}
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		page, err := svc.ListManagerRuns(ctx, limit)
		if err != nil {
			return err
		}
		return emit(page)
	case "manager audit":
		attemptID := opt.flags["attempt-id"]
		if attemptID == "" {
			return invalid("manager audit requires --attempt-id")
		}
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		audit, err := svc.GetAttemptAudit(ctx, attemptID)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return commandError{4, err}
			}
			if errors.Is(err, domain.ErrInvalidTarget) {
				return commandError{2, err}
			}
			return err
		}
		return emit(audit)
	case "manager proposals list":
		var limit int
		if raw := opt.flags["limit"]; raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil || v < 1 || v > domain.ManagerMaxLimit {
				return invalid("invalid --limit")
			}
			limit = v
		}
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		page, err := svc.ListProposals(ctx, domain.ManagerProposalFilter{
			ProjectID: opt.flags["project"],
			Kind:      opt.flags["kind"],
			Status:    opt.flags["status"],
			AttemptID: opt.flags["attempt-id"],
			Limit:     limit,
			Cursor:    opt.flags["cursor"],
		})
		if err != nil {
			if errors.Is(err, domain.ErrInvalidTarget) {
				return commandError{2, err}
			}
			return err
		}
		return emit(page)
	case "manager proposals show":
		findingID := opt.flags["finding"]
		if findingID == "" {
			return invalid("manager proposals show requires --finding")
		}
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		prop, err := svc.GetProposal(ctx, findingID)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return commandError{4, err}
			}
			if errors.Is(err, domain.ErrInvalidTarget) {
				return commandError{2, err}
			}
			return err
		}
		return emit(prop)
	case "manager proposals approve":
		findingID := opt.flags["finding"]
		etag := opt.flags["if-match"]
		if findingID == "" || etag == "" {
			return invalid("manager proposals approve requires --finding and --if-match")
		}
		_, svc, cleanup, err := openManagerService(ctx, opt)
		if err != nil {
			return err
		}
		defer cleanup()
		prop, err := svc.GetProposal(ctx, findingID)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return commandError{4, err}
			}
			return err
		}
		if prop.Kind == "new_version_proposal" {
			res, err := svc.AcceptTextCorrection(ctx, "", findingID, etag)
			if err != nil {
				if errors.Is(err, domain.ErrPrecondition) || errors.Is(err, domain.ErrConflict) ||
					errors.Is(err, domain.ErrTransition) || errors.Is(err, domain.ErrManagerNoMatch) ||
					errors.Is(err, domain.ErrManagerAmbiguous) || errors.Is(err, domain.ErrManagerStaleBase) {
					return commandError{4, err}
				}
				return err
			}
			return emit(res)
		}
		if prop.Kind == "lifecycle_proposal" {
			var approveOpts domain.ManagerApproveRequest
			if rawRev := opt.flags["expected-revision"]; rawRev != "" {
				rev, pErr := strconv.ParseInt(rawRev, 10, 64)
				if pErr != nil || rev < 1 {
					return invalid("invalid --expected-revision")
				}
				approveOpts.ExpectedRevision = &rev
			}
			if dig := opt.flags["impact-digest"]; dig != "" {
				approveOpts.ImpactDigest = dig
			}
			res, err := svc.ApproveLifecycleProposal(ctx, "", findingID, etag, approveOpts)
			if err != nil {
				if errors.Is(err, domain.ErrPrecondition) || errors.Is(err, domain.ErrConflict) ||
					errors.Is(err, domain.ErrTransition) || errors.Is(err, domain.ErrManagerStaleBase) {
					return commandError{4, err}
				}
				return err
			}
			return emit(res)
		}
		return commandError{4, domain.ErrTransition}
	default:
		return commandError{5, errors.New("command capability is not implemented: " + sub)}
	}
}
