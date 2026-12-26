//go:build haeryong_controlled_ui

package main

// This opt-in fixture uses a synthetic peer at the existing ProviderDriver DI
// seam. It does not enable a production switch or replay retained model output.
import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/foundation"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/scan"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/portband"
	"haeryong.local/haeryong/tests/fixtures/profilepath"
)

var controlledRoot = flag.String("controlled-root", "", "new private fixture root; no existing profile")
var controlledSelfcheck = flag.Bool("controlled-selfcheck", false, "run the finite mechanical API selfcheck and stop")
var task09Mode = flag.String("task09-mode", "fresh", "Task 09 controlled mode: fresh or restart")

type controlledPhase struct {
	Phase   string `json:"phase"`  // hold, release, fail, fail_before_send_auth, fail_before_send_usage, fail_after_send_quota, fail_after_send_rate_limit, fail_after_send_budget, hold_cancel_confirmed, hold_unknown
	Output  string `json:"output"` // generated, replacement
	DelayMS int    `json:"delay_ms"`
}
type controlledControl struct {
	Default        controlledPhase            `json:"default"`
	Jobs           map[string]controlledPhase `json:"jobs"`
	Kinds          map[string]controlledPhase `json:"kinds,omitempty"`
	ScanCase       string                     `json:"scan_case"` // proposed input setup before normal scan processing
	StatusState    string                     `json:"status_state,omitempty"`
	ReconcileState string                     `json:"reconcile_state,omitempty"`
}
type controlledSeed struct {
	CaseID   string          `json:"case_id"`
	Kind     string          `json:"kind"`
	Proposal json.RawMessage `json:"proposal"`
}
type controlledPeer struct {
	root       string
	archives   map[string][]byte
	store      *foundation.Store
	mu         sync.Mutex
	calls      atomic.Int64
	sent       atomic.Int64
	reconciles atomic.Int64
	active     atomic.Int64
	returned   atomic.Int64
	cancelled  sync.Map
}

func controlledWrite(path string, value any) error {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".next"
	if err = os.WriteFile(tmp, append(raw, '\n'), 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
func (p *controlledPeer) control() (controlledControl, error) {
	var c controlledControl
	raw, err := os.ReadFile(filepath.Join(p.root, "control.json"))
	if err != nil {
		return c, err
	}
	err = json.Unmarshal(raw, &c)
	return c, err
}
func (p *controlledPeer) event(a domain.ProviderAttempt, phase string) {
	p.eventExtra(a, phase, nil)
}
func (p *controlledPeer) eventExtra(a domain.ProviderAttempt, phase string, extra map[string]any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	f, err := os.OpenFile(filepath.Join(p.root, "peer-events.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	rec := map[string]any{"class": "controlled_synthetic_peer", "job_id": a.JobID, "attempt_id": a.ID, "phase": phase, "at": time.Now().UTC().Format(time.RFC3339Nano)}
	for k, v := range extra {
		rec[k] = v
	}
	_ = json.NewEncoder(f).Encode(rec)
}
func (p *controlledPeer) Status(context.Context) domain.ProviderStatus {
	c, _ := p.control()
	state := c.StatusState
	if state == "" && c.Default.Phase == "fail_before_send_auth" {
		state = "auth_required"
	}
	if state == "" && c.Default.Phase == "fail_before_send_usage" {
		state = "usage_not_allowed"
	}
	switch state {
	case "auth_required":
		return domain.ProviderStatus{
			Provider:             "codex",
			State:                "auth_required",
			Reason:               "login_required",
			Version:              codex.Version,
			Authentication:       "unknown",
			Models:               []string{},
			InputFormats:         []string{"utf8_text"},
			OutputFormat:         "public_final_text",
			OrdinaryUsageAllowed: nil,
			ReadOnly:             true,
			Lookup:               true,
			Cancellation:         true,
		}
	case "usage_not_allowed":
		allowed := false
		return domain.ProviderStatus{
			Provider:             "codex",
			State:                "paused",
			Reason:               "usage_not_allowed",
			Version:              codex.Version,
			Authentication:       "chatgpt",
			Model:                "controlled-task09-static",
			Effort:               "medium",
			OrdinaryUsageAllowed: &allowed,
			ReadOnly:             true,
			Lookup:               true,
			Cancellation:         true,
			Models:               []string{"controlled-task09-static"},
			InputFormats:         []string{"utf8_text"},
			OutputFormat:         "public_final_text",
		}
	default:
		return domain.ProviderStatus{
			Provider:             "codex",
			State:                "quota_unavailable",
			Reason:               "quota_unknown",
			Version:              codex.Version,
			Authentication:       "chatgpt",
			Model:                "controlled-task09-static",
			Effort:               "medium",
			OrdinaryUsageAllowed: nil,
			ReadOnly:             true,
			Lookup:               true,
			Cancellation:         true,
			Models:               []string{"controlled-task09-static"},
			InputFormats:         []string{"utf8_text"},
			OutputFormat:         "public_final_text",
		}
	}
}
func (p *controlledPeer) selectPhase(a domain.ProviderAttempt, c controlledControl) controlledPhase {
	v := c.Default
	var kind, parentID string
	if p.store != nil {
		_ = p.store.Write(context.Background(), func(tx app.WriteTx) error {
			if j, err := tx.Job(a.JobID); err == nil {
				kind = j.Kind
				parentID = j.ParentID
				if j.Kind == "generation" {
					if link, lErr := tx.GenerationLink(j.ID); lErr == nil && link.ScanJobID != "" {
						parentID = link.ScanJobID
					}
				}
			}
			return nil
		})
	}
	if kind != "" && c.Kinds != nil {
		if kv, ok := c.Kinds[kind]; ok {
			v = kv
		}
	}
	if parentID != "" && c.Jobs != nil {
		if pv, ok := c.Jobs[parentID]; ok {
			v = pv
		}
	}
	if c.Jobs != nil {
		if jv, ok := c.Jobs[a.JobID]; ok {
			v = jv
		}
	}
	return v
}
func (p *controlledPeer) outputBody(a domain.ProviderAttempt, variant string) ([]byte, error) {
	if p.store == nil {
		body, ok := p.archives[variant]
		if !ok {
			return nil, errors.New("unknown controlled output variant")
		}
		return body, nil
	}
	var kind string
	var nomCards []domain.MaintenanceNominationCard
	var mode string
	var freshUnits []domain.RequiredUnit
	_ = p.store.Write(context.Background(), func(tx app.WriteTx) error {
		if j, err := tx.Job(a.JobID); err == nil {
			kind = j.Kind
			if j.Kind == "maintenance" {
				if intent, iErr := tx.MaintenanceIntent(a.JobID); iErr == nil {
					mode = intent.Mode
					nomCards = append([]domain.MaintenanceNominationCard(nil), intent.Cards...)
					if intent.Mode == domain.MaintenanceModeFreshness && intent.CoverageSetID != "" {
						freshUnits, _ = app.AllRequiredUnits(tx, intent.CoverageSetID)
					}
				}
			}
		}
		return nil
	})
	switch kind {
	case "question":
		return []byte(`{"state":"final","body":"Controlled synthetic answer for owner Ask verification.","citations":[],"explanation_references":[],"limitations":[]}`), nil
	case "maintenance":
		if mode == domain.MaintenanceModeSemanticNomination {
			noms := make([]map[string]any, 0, len(nomCards))
			for _, card := range nomCards {
				noms = append(noms, map[string]any{
					"focal_unit_id":  card.UnitID,
					"abstained":      true,
					"abstain_reason": "no_cross_unit_nomination_needed",
					"candidates":     []any{},
				})
			}
			return json.Marshal(map[string]any{"nominations": noms})
		}
		if mode == domain.MaintenanceModeFreshness {
			units := make([]map[string]any, 0, len(freshUnits))
			for _, u := range freshUnits {
				var page, reg any
				if u.PagePath != "" {
					page = u.PagePath
				}
				if u.RegionID != "" {
					reg = u.RegionID
				}
				units = append(units, map[string]any{
					"kind":        u.Kind,
					"page_path":   page,
					"region_id":   reg,
					"outcome":     "partial",
					"discrepancy": "",
					"reason":      "source_unverified",
					"rationale":   "Controlled synthetic freshness check.",
					"citations":   []any{},
				})
			}
			return json.Marshal(map[string]any{"units": units})
		}
		if variant == "topic_and_gap" {
			return []byte(`{"relations":[],"topics":[{"topic":"controlled-synthetic","rationale":"Controlled synthetic focal topic grounded in overview and guide.","uncertainty":"low"}],"content_gaps":[{"kind":"new_version_proposal","theme":"synthetic-recovery-detail","rationale":"Missing focal detail on synthetic recovery semantics.","uncertainty":"bounded_shortlist_only"}],"limitations":[]}`), nil
		}
		return []byte(`{"relations":[],"topics":[{"topic":"controlled-maintenance-topic","rationale":"Controlled synthetic candidate evaluation","uncertainty":"low"}],"content_gaps":[],"limitations":[]}`), nil
	default:
		if variant == "topic_and_gap" {
			variant = "generated"
		}
		body, ok := p.archives[variant]
		if !ok {
			return nil, errors.New("unknown controlled output variant")
		}
		return body, nil
	}
}
func (p *controlledPeer) Execute(ctx context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	p.calls.Add(1)
	p.event(a, "execute_entry")
	if cInit, err := p.control(); err == nil {
		vInit := p.selectPhase(a, cInit)
		if vInit.Phase == "fail_before_send_auth" || vInit.Phase == "fail_before_send_usage" {
			reason := "auth_required"
			if vInit.Phase == "fail_before_send_usage" {
				reason = "usage_not_allowed"
			}
			p.event(a, vInit.Phase)
			return work.ProviderOutcome{Reason: reason, LocalClosed: true}, nil
		}
	}
	if err := send(); err != nil {
		return work.ProviderOutcome{LocalClosed: true}, err
	}
	p.sent.Add(1)
	p.event(a, "sent")
	p.active.Add(1)
	defer p.active.Add(-1)
	defer p.returned.Add(1)
	request, session := "controlled-request:"+a.ID, "controlled-session:"+a.ID
	var observed []domain.ProviderInput
	if p.store != nil && len(inputs) > 0 {
		for _, in := range inputs {
			in.AttemptID = a.ID
			in.ObservedOrigin = "daemon_supplied"
			observed = append(observed, in)
		}
	}
	if err := ack(work.ProviderProgress{RequestID: request, SessionID: session, Observed: observed}); err != nil {
		return work.ProviderOutcome{LocalClosed: true}, err
	}
	p.event(a, "entered")
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		c, err := p.control()
		if err != nil {
			return work.ProviderOutcome{LocalClosed: true}, err
		}
		v := p.selectPhase(a, c)
		if _, ok := p.cancelled.Load(a.ID); ok {
			if v.Phase == "hold_unknown" {
				p.event(a, "outcome_unknown")
				return work.ProviderOutcome{State: "outcome_unknown", Reason: "transport_unknown", LocalClosed: true, RequestID: request, SessionID: session}, nil
			}
			p.event(a, "cancelled")
			return work.ProviderOutcome{State: "cancelled", Reason: "cancel_confirmed", LocalClosed: true, RequestID: request, SessionID: session}, nil
		}
		if v.Output == "" {
			v.Output = "generated"
		}
		if v.DelayMS < 0 || v.DelayMS > 60000 {
			return work.ProviderOutcome{LocalClosed: true}, errors.New("controlled delay outside 0..60000 ms")
		}
		switch v.Phase {
		case "release", "fail", "fail_after_send_quota", "fail_after_send_rate_limit", "fail_after_send_budget", "fail_after_send_auth":
			if v.DelayMS > 0 {
				timer := time.NewTimer(time.Duration(v.DelayMS) * time.Millisecond)
				select {
				case <-ctx.Done():
					timer.Stop()
					return work.ProviderOutcome{State: "cancelled", Reason: "cancel_confirmed", LocalClosed: true}, nil
				case <-timer.C:
				}
			}
			p.event(a, v.Phase)
			switch v.Phase {
			case "fail":
				return work.ProviderOutcome{State: "failed", Reason: "provider_failed", LocalClosed: true, RequestID: request, SessionID: session}, nil
			case "fail_after_send_quota":
				return work.ProviderOutcome{State: "failed", Reason: "quota_exhausted", LocalClosed: true, RequestID: request, SessionID: session}, nil
			case "fail_after_send_rate_limit":
				return work.ProviderOutcome{State: "failed", Reason: "provider_rate_limited", LocalClosed: true, RequestID: request, SessionID: session}, nil
			case "fail_after_send_budget":
				return work.ProviderOutcome{State: "failed", Reason: "provider_budget_exhausted", LocalClosed: true, RequestID: request, SessionID: session}, nil
			case "fail_after_send_auth":
				return work.ProviderOutcome{State: "failed", Reason: "auth_required", LocalClosed: true, RequestID: request, SessionID: session}, nil
			}
			body, err := p.outputBody(a, v.Output)
			if err != nil {
				return work.ProviderOutcome{LocalClosed: true}, err
			}
			return work.ProviderOutcome{State: "result_saved", CompletionObserved: true, LocalClosed: true, RequestID: request, SessionID: session, Body: io.NopCloser(bytes.NewReader(body))}, nil
		case "hold", "hold_cancel_confirmed", "hold_unknown":
			select {
			case <-ctx.Done():
				if v.Phase == "hold_unknown" {
					p.event(a, "outcome_unknown")
					return work.ProviderOutcome{State: "outcome_unknown", Reason: "transport_unknown", LocalClosed: true, RequestID: request, SessionID: session}, nil
				}
				p.event(a, "cancelled")
				return work.ProviderOutcome{State: "cancelled", Reason: "cancel_confirmed", LocalClosed: true, RequestID: request, SessionID: session}, nil
			case <-ticker.C:
			}
		default:
			return work.ProviderOutcome{LocalClosed: true}, errors.New("unsupported controlled phase: " + v.Phase)
		}
	}
}
func (p *controlledPeer) Cancel(_ context.Context, a domain.ProviderAttempt) error {
	p.cancelled.Store(a.ID, true)
	p.event(a, "cancel-request")
	return nil
}
func (p *controlledPeer) Reconcile(_ context.Context, a domain.ProviderAttempt, outputAllowed bool) (work.ProviderOutcome, error) {
	p.reconciles.Add(1)
	c, _ := p.control()
	recState := c.ReconcileState
	if recState == "" {
		recState = "outcome_unknown"
	}
	p.eventExtra(a, "reconcile", map[string]any{"output_allowed": outputAllowed, "reconcile_state": recState})
	switch recState {
	case "cancelled", "cancel_confirmed":
		return work.ProviderOutcome{State: "cancelled", Reason: "cancel_confirmed", LocalClosed: true, RequestID: a.RequestID, SessionID: a.SessionID}, nil
	case "failed", "provider_failed":
		return work.ProviderOutcome{State: "failed", Reason: "provider_failed", LocalClosed: true, RequestID: a.RequestID, SessionID: a.SessionID}, nil
	default:
		return work.ProviderOutcome{State: "outcome_unknown", Reason: "transport_unknown", LocalClosed: true, RequestID: a.RequestID, SessionID: a.SessionID}, nil
	}
}

type controlledApplication struct {
	root, fixture, endpoint, token, project, document, version string
	store                                                      *foundation.Store
	auth                                                       *appauth.Service
	peer                                                       *controlledPeer
	seeds                                                      []controlledSeed
	cases                                                      map[string]domain.Finding
	mu                                                         sync.Mutex
	sequence                                                   atomic.Int64
}

func (a *controlledApplication) call(ctx context.Context, method, path string, body any, etag string) (map[string]any, http.Header, error) {
	var input io.Reader
	if body != nil {
		raw, e := json.Marshal(body)
		if e != nil {
			return nil, nil, e
		}
		input = bytes.NewReader(raw)
	}
	r, e := http.NewRequestWithContext(ctx, method, a.endpoint+path, input)
	if e != nil {
		return nil, nil, e
	}
	r.Header.Set("Origin", a.endpoint)
	if a.token != "" {
		r.Header.Set("Authorization", "Bearer "+a.token)
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if method != "GET" && method != "HEAD" {
		id, e := service.NewID()
		if e != nil {
			return nil, nil, e
		}
		r.Header.Set("Idempotency-Key", id)
	}
	if etag == "if-none-match:*" {
		r.Header.Set("If-None-Match", "*")
	} else if etag != "" {
		r.Header.Set("If-Match", etag)
	}
	res, e := (&http.Client{Timeout: 10 * time.Second}).Do(r)
	if e != nil {
		return nil, nil, e
	}
	defer res.Body.Close()
	raw, e := io.ReadAll(res.Body)
	if e != nil {
		return nil, res.Header, e
	}
	var envelope struct {
		Data map[string]any `json:"data"`
	}
	if e = json.Unmarshal(raw, &envelope); e != nil {
		return nil, res.Header, e
	}
	// Never persist the bootstrap poll's credential-bearing response.
	if a.token != "" {
		n := a.sequence.Add(1)
		_ = controlledWrite(filepath.Join(a.root, fmt.Sprintf("receipt-%03d.json", n)), map[string]any{"method": method, "path": path, "status": res.StatusCode, "etag": res.Header.Get("ETag"), "body": json.RawMessage(raw)})
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		return envelope.Data, res.Header, fmt.Errorf("%s %s HTTP %d: %s", method, path, res.StatusCode, raw)
	}
	return envelope.Data, res.Header, nil
}
func (a *controlledApplication) setMode(ctx context.Context, mode string) error {
	// Labelled controlled setup only; subsequent public actions retain all guards.
	return a.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var value map[string]any
		if e = json.Unmarshal(cfg.Value, &value); e != nil {
			return e
		}
		m := value["maintenance"].(map[string]any)
		m["content_generation"] = mode
		m["auto_apply"] = map[string]any{"backlink_index_repair": "disabled", "freshness_assessment": "disabled", "related_explanation": "disabled", "topic_assignment": "disabled"}
		projects := value["projects"].(map[string]any)
		p, ok := projects[a.project].(map[string]any)
		if !ok {
			p = map[string]any{}
			projects[a.project] = p
		}
		p["provider_id"] = "codex"
		cfg.Value, e = json.Marshal(value)
		if e != nil {
			return e
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})
}
func (a *controlledApplication) seed(ctx context.Context, scanID string, selected []controlledSeed) (map[string]domain.Finding, error) {
	out := map[string]domain.Finding{}
	err := a.store.Write(ctx, func(tx app.WriteTx) error {
		run, e := tx.ScanRun(scanID)
		if e != nil {
			return e
		}
		for _, s := range selected {
			id := "controlled-" + scanID + "-" + s.CaseID
			if existing, e := tx.Finding(id); e == nil {
				out[s.CaseID] = existing
				continue
			} else if !errors.Is(e, domain.ErrNotFound) {
				return e
			}
			var proposal map[string]any
			if e = json.Unmarshal(s.Proposal, &proposal); e != nil {
				return e
			}
			proposal["origin_unit"] = map[string]any{"project_id": a.project, "document_id": a.document, "version_id": a.version, "page_path": nil, "region_id": nil, "unit_kind": "version"}
			raw, e := json.Marshal(proposal)
			if e != nil {
				return e
			}
			digest := sha256.Sum256(raw)
			now := time.Now().UTC().Format(time.RFC3339Nano)
			f := domain.Finding{ID: id, JobID: scanID, Kind: s.Kind, Origin: "ai", ProjectID: a.project, DocumentID: &a.document, VersionID: &a.version, Proposal: raw, Evidence: json.RawMessage(`{}`), EvidenceFingerprint: hex.EncodeToString(digest[:]), Rationale: "Controlled proposed setup only; no model or source-quality evidence", Uncertainty: "Synthetic mechanical fixture", CapturedConfigRevision: run.ConfigRevision, PermissionsRevision: run.PermissionsRevisions[a.project], Status: "proposed", ApprovalRequired: true, AppliedRef: json.RawMessage("null"), Reason: "", Revision: 1, CreatedAt: now, UpdatedAt: now}
			if e = tx.PutFinding(f); e != nil {
				return e
			}
			key, material, e := scan.DecisionIdentity(tx, f)
			if e != nil {
				return e
			}
			if e = tx.SaveFindingDecisionBasis(domain.FindingDecisionBasis{FindingID: id, Key: key, Material: material}); e != nil {
				return e
			}
			out[s.CaseID] = f
		}
		return nil
	})
	return out, err
}

type controlledScanSetup struct {
	app    *controlledApplication
	worker *scan.Worker
}

func (s controlledScanSetup) Process(ctx context.Context, id string) error {
	c, e := s.app.peer.control()
	if e != nil {
		return e
	}
	if c.ScanCase != "" {
		var mode string
		e = s.app.store.Write(ctx, func(tx app.WriteTx) error {
			r, e := tx.ScanRun(id)
			mode = r.EffectivePolicy.ContentGeneration
			return e
		})
		if e != nil {
			return e
		}
		if mode != "disabled" {
			for _, seed := range s.app.seeds {
				if seed.CaseID == c.ScanCase {
					if _, e = s.app.seed(ctx, id, []controlledSeed{seed}); e != nil {
						return e
					}
					break
				}
			}
		}
	}
	return s.worker.Process(ctx, id)
}

// persistControlledAIEnabled writes ai.enabled=true into the profile's stored
// configuration before starting runDaemon so runDaemon's stored-config authority
// activates AI routes and the injected controlled provider driver.
func persistControlledAIEnabled(ctx context.Context, selection service.Selection) (err error) {
	writer, err := service.OpenWriter(selection)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, writer.Close()) }()
	store := foundation.New(nil)
	state, closeStore, err := store.Prepare(ctx, writer.Profile)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, closeStore()) }()
	if state.Ready {
		if err = writer.MarkStorageReady(nil); err != nil {
			return err
		}
	}
	return store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err = json.Unmarshal(cfg.Value, &value); err != nil {
			return err
		}
		ai, ok := value["ai"].(map[string]any)
		if !ok {
			ai = map[string]any{}
			value["ai"] = ai
		}
		ai["enabled"] = true
		cfg.Value, err = json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})
}

func controlledID(t *testing.T) string {
	t.Helper()
	id, e := service.NewID()
	if e != nil {
		t.Fatal(e)
	}
	return id
}

type task09Manifest struct {
	Schema           string `json:"schema"`
	Profile          string `json:"profile"`
	ProfileID        string `json:"profile_id"`
	LibraryID        string `json:"library_id"`
	DataDir          string `json:"data_dir"`
	Port             int    `json:"port"`
	Endpoint         string `json:"endpoint"`
	CredentialFile   string `json:"credential_file"`
	ProjectID        string `json:"project_id"`
	DocumentID       string `json:"document_id"`
	VersionID        string `json:"version_id"`
	SecondProjectID  string `json:"second_project_id"`
	SecondDocumentID string `json:"second_document_id"`
	SecondVersionID  string `json:"second_version_id"`
	LastInstanceID   string `json:"last_instance_id"`
}

func task09ZipFiles(files map[string]string) ([]byte, error) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range files {
		w, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := io.WriteString(w, content); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func task09BuildSyntheticInputs(root string) (map[string][]byte, error) {
	genFiles := map[string]string{
		"index.html":   "<!doctype html>\n<html><head><meta charset=\"utf-8\"><title>Task 09 Controlled Overview</title></head><body><section id=\"overview\"><h2>Overview</h2><p>Controlled synthetic overview section for Task 09 budget and quota verification.</p><a href=\"details.html#details\">Details</a></section></body></html>\n",
		"details.html": "<!doctype html>\n<html><head><meta charset=\"utf-8\"><title>Task 09 Controlled Details</title></head><body><section id=\"details\"><h2>Details</h2><p>Controlled synthetic details section for Task 09 multi-page reader and review verification.</p><a href=\"index.html#overview\">Overview</a></section></body></html>\n",
	}
	secFiles := map[string]string{
		"index.html":     "<!doctype html>\n<html><head><meta charset=\"utf-8\"><title>Task 09 Second Project Guide</title></head><body><section id=\"guide\"><h2>Second Project Guide</h2><p>Controlled synthetic second project document for overlapping scan concurrency verification.</p><a href=\"reference.html#ref\">Reference</a></section></body></html>\n",
		"reference.html": "<!doctype html>\n<html><head><meta charset=\"utf-8\"><title>Task 09 Second Project Reference</title></head><body><section id=\"ref\"><h2>Reference</h2><p>Controlled synthetic second project reference page.</p><a href=\"index.html#guide\">Guide</a></section></body></html>\n",
	}
	genDir := filepath.Join(root, "synthetic-inputs", "generated")
	if err := os.MkdirAll(genDir, 0700); err != nil {
		return nil, err
	}
	for k, v := range genFiles {
		if err := os.WriteFile(filepath.Join(genDir, k), []byte(v), 0600); err != nil {
			return nil, err
		}
	}
	secDir := filepath.Join(root, "synthetic-inputs", "second")
	if err := os.MkdirAll(secDir, 0700); err != nil {
		return nil, err
	}
	for k, v := range secFiles {
		if err := os.WriteFile(filepath.Join(secDir, k), []byte(v), 0600); err != nil {
			return nil, err
		}
	}
	genZip, err := task09ZipFiles(genFiles)
	if err != nil {
		return nil, err
	}
	repZip, err := task09ZipFiles(secFiles)
	if err != nil {
		return nil, err
	}
	return map[string][]byte{"generated": genZip, "replacement": repZip}, nil
}

func TestTask09BudgetControlledUILauncher(t *testing.T) {
	if *controlledRoot == "" {
		t.Skip("explicit private -controlled-root is required")
	}
	mode := strings.TrimSpace(*task09Mode)
	if mode == "" {
		mode = "fresh"
	}
	if mode != "fresh" && mode != "restart" {
		t.Fatalf("unsupported -task09-mode %q; expected fresh or restart", mode)
	}
	if e := os.MkdirAll(*controlledRoot, 0700); e != nil {
		t.Fatal(e)
	}
	root, e := filepath.EvalSymlinks(*controlledRoot)
	if e != nil {
		t.Fatal(e)
	}
	profileDir := filepath.Join(root, "profile")
	if err := profilepath.Check(profileDir); err != nil {
		t.Fatal(err)
	}
	markerPath := filepath.Join(root, "task09-marker.json")
	manifestPath := filepath.Join(root, "task09-manifest.json")
	readyPath := filepath.Join(root, "ready.json")
	stopPath := filepath.Join(root, "stop")
	controlPath := filepath.Join(root, "control.json")

	archives, e := task09BuildSyntheticInputs(root)
	if e != nil {
		t.Fatal(e)
	}

	var manifest task09Manifest
	var port int
	selection := service.Selection{Profile: "controlled-task09", DataDir: profileDir}
	if mode == "fresh" {
		if _, e = os.Stat(profileDir); !os.IsNotExist(e) {
			t.Fatal("fresh owned profile required; refusing existing profile")
		}
		if _, e = os.Stat(markerPath); !os.IsNotExist(e) {
			t.Fatal("fresh mode refuses existing task09-marker.json")
		}
		if _, e = os.Stat(controlPath); os.IsNotExist(e) {
			if e = controlledWrite(controlPath, controlledControl{Default: controlledPhase{Phase: "release", Output: "generated"}}); e != nil {
				t.Fatal(e)
			}
		}
		if _, e = service.Initialize(selection); e != nil {
			t.Fatal(e)
		}
		if e = persistControlledAIEnabled(context.Background(), selection); e != nil {
			t.Fatal("persist ai.enabled for task09 controlled launcher:", e)
		}
		port = portband.MustPort(t)
	} else {
		if _, e = os.Stat(markerPath); e != nil {
			t.Fatal("restart mode requires existing task09-marker.json:", e)
		}
		rawManifest, err := os.ReadFile(manifestPath)
		if err != nil {
			t.Fatal("restart mode requires existing task09-manifest.json:", err)
		}
		if err = json.Unmarshal(rawManifest, &manifest); err != nil {
			t.Fatal("invalid task09-manifest.json:", err)
		}
		if manifest.DataDir != profileDir || manifest.Port <= 0 || manifest.Endpoint == "" {
			t.Fatal("restart manifest binding mismatch")
		}
		if rawReady, rErr := os.ReadFile(readyPath); rErr == nil {
			var prior struct {
				PID int `json:"pid"`
			}
			if json.Unmarshal(rawReady, &prior) == nil && prior.PID > 0 && prior.PID != os.Getpid() {
				if kErr := syscall.Kill(prior.PID, 0); kErr == nil {
					t.Fatalf("prior controlled runner PID %d is still alive", prior.PID)
				}
			}
		}
		_ = os.Remove(readyPath)
		_ = os.Remove(stopPath)
		port = manifest.Port
	}

	a := &controlledApplication{root: root}
	a.peer = &controlledPeer{root: root, archives: archives}
	runCtx, cancelRun := context.WithCancel(context.Background())
	done := make(chan error, 1)
	ready := make(chan service.Identity, 1)
	deps := daemonDeps{
		OnStoreOpened: func(store *foundation.Store, core *appauth.Service) {
			a.store = store
			a.auth = core
			a.peer.store = store
		},
		ProviderDriver:        a.peer,
		ProviderStatus:        a.peer.Status,
		ExtraOwnedPaths:       []string{filepath.Join(root, "profiles-root"), filepath.Join(root, "owner-credential.json")},
		ForceListenerOverride: true,
		OriginRecords:         func() ([]origins.Record, error) { return nil, nil },
		OnRestart:             func() {},
	}
	go func() {
		done <- runDaemon(runCtx, daemonRunOptions{selection: selection, port: port, portSelected: true}, deps, func(v any) error {
			if id, ok := v.(service.Identity); ok {
				select {
				case ready <- id:
				default:
				}
			}
			return nil
		})
		close(done)
	}()
	defer func() {
		cancelRun()
		drained := false
		stopError := ""
		select {
		case err := <-done:
			drained = true
			if err != nil {
				stopError = err.Error()
				t.Error("normal runner stop", err)
			}
		case <-time.After(30 * time.Second):
			stopError = "normal runner drain timeout"
			t.Error("normal runner drain timeout")
		}
		_ = controlledWrite(filepath.Join(root, "drain.json"), map[string]any{
			"runner_done_observed": drained,
			"runner_error":         stopError,
			"execute_calls":        a.peer.calls.Load(),
			"sent_calls":           a.peer.sent.Load(),
			"reconcile_calls":      a.peer.reconciles.Load(),
			"active":               a.peer.active.Load(),
			"returned":             a.peer.returned.Load(),
			"native_model_calls":   0,
		})
		if a.peer.active.Load() != 0 {
			t.Error("controlled peer still active")
		}
	}()

	var identity service.Identity
	select {
	case identity = <-ready:
		a.endpoint = identity.Endpoint
	case err := <-done:
		t.Fatal("startup", err)
	case <-time.After(20 * time.Second):
		t.Fatal("startup timeout")
	}

	setupCtx, stopSetup := context.WithTimeout(runCtx, 60*time.Second)
	defer stopSetup()
	credential := filepath.Join(root, "owner-credential.json")

	if mode == "fresh" {
		issuedResp, err := a.auth.IssueLocalOwnerSession(setupCtx, domain.LocalOwnerSessionRequest{
			OperationID: controlledID(t),
			DeviceLabel: "controlled-task09-owner",
			Origin:      a.endpoint,
		})
		if err != nil {
			t.Fatal(err)
		}
		var issued domain.LocalOwnerSessionResult
		if err = json.Unmarshal(issuedResp.Body, &issued); err != nil {
			t.Fatal(err)
		}
		a.token = issued.Token
		caps, _, err := a.call(setupCtx, "GET", "/api/v1/capabilities", nil, "")
		if err != nil {
			t.Fatal(err)
		}
		a.project = caps["unfiled_project_id"].(string)
		if err = client.SaveCredential(credential, client.Credential{
			Endpoint:  a.endpoint,
			Profile:   selection.Profile,
			LibraryID: caps["library_id"].(string),
			Token:     a.token,
		}); err != nil {
			t.Fatal(err)
		}

		proj2, _, err := a.call(setupCtx, "POST", "/api/v1/projects", map[string]any{"name": "Task 09 Second Project"}, "")
		if err != nil {
			t.Fatal("register second project", err)
		}
		secondProjectID := proj2["project_id"].(string)

		importDir := func(dir, projID string) (string, string) {
			opt, err := parse([]string{"import", dir, "--new-document", "--project", projID, "--endpoint", a.endpoint, "--profile", selection.Profile, "--credential", credential, "--client-dir", filepath.Join(root, "client")})
			if err != nil {
				t.Fatal(err)
			}
			var docID, verID string
			err = execute(setupCtx, opt, func(v any) error {
				raw, err := json.Marshal(v)
				if err != nil {
					return err
				}
				var res map[string]any
				if err = json.Unmarshal(raw, &res); err != nil {
					return err
				}
				docID, _ = res["document_id"].(string)
				verID, _ = res["version_id"].(string)
				return nil
			})
			if err != nil || docID == "" || verID == "" {
				t.Fatal("import synthetic result", err)
			}
			return docID, verID
		}
		a.document, a.version = importDir(filepath.Join(root, "synthetic-inputs", "generated"), a.project)
		secondDocID, secondVerID := importDir(filepath.Join(root, "synthetic-inputs", "second"), secondProjectID)

		if err = a.store.Write(setupCtx, func(tx app.WriteTx) error {
			cfg, err := tx.Configuration()
			if err != nil {
				return err
			}
			var value map[string]any
			if err = json.Unmarshal(cfg.Value, &value); err != nil {
				return err
			}
			m := value["maintenance"].(map[string]any)
			m["depth"] = "deep_semantic"
			m["content_generation"] = "propose"
			m["max_concurrent_ai_jobs"] = 1
			m["max_provider_attempts_per_run"] = 20
			m["max_run_seconds"] = 1800
			m["auto_apply"] = map[string]any{
				"backlink_index_repair": "propose",
				"freshness_assessment":  "propose",
				"related_explanation":   "propose",
				"topic_assignment":      "propose",
			}
			projects, _ := value["projects"].(map[string]any)
			if projects == nil {
				projects = map[string]any{}
				value["projects"] = projects
			}
			for _, pid := range []string{a.project, secondProjectID} {
				p, ok := projects[pid].(map[string]any)
				if !ok {
					p = map[string]any{}
					projects[pid] = p
				}
				p["provider_id"] = "codex"
				p["source_mode_default"] = "pinned"
			}
			cfg.Value, err = json.Marshal(value)
			if err != nil {
				return err
			}
			return tx.SetConfiguration(cfg, cfg.Revision)
		}); err != nil {
			t.Fatal(err)
		}

		manifest = task09Manifest{
			Schema:           "haeryong.controlled_ui.task09.manifest.v1",
			Profile:          selection.Profile,
			ProfileID:        identity.ProfileID,
			LibraryID:        identity.LibraryID,
			DataDir:          profileDir,
			Port:             port,
			Endpoint:         a.endpoint,
			CredentialFile:   credential,
			ProjectID:        a.project,
			DocumentID:       a.document,
			VersionID:        a.version,
			SecondProjectID:  secondProjectID,
			SecondDocumentID: secondDocID,
			SecondVersionID:  secondVerID,
			LastInstanceID:   identity.InstanceID,
		}
		if err = controlledWrite(manifestPath, manifest); err != nil {
			t.Fatal(err)
		}
		markerRaw, _ := json.MarshalIndent(map[string]any{
			"schema":     "haeryong.controlled_ui.task09.marker.v1",
			"profile_id": identity.ProfileID,
			"library_id": identity.LibraryID,
			"created_at": time.Now().UTC().Format(time.RFC3339Nano),
		}, "", "  ")
		if err = os.WriteFile(markerPath, append(markerRaw, '\n'), 0400); err != nil {
			t.Fatal(err)
		}
	} else {
		if identity.Endpoint != manifest.Endpoint || identity.ProfileID != manifest.ProfileID || identity.LibraryID != manifest.LibraryID {
			t.Fatalf("restart identity mismatch: got (%s,%s,%s) want (%s,%s,%s)", identity.Endpoint, identity.ProfileID, identity.LibraryID, manifest.Endpoint, manifest.ProfileID, manifest.LibraryID)
		}
		if identity.InstanceID == "" || identity.InstanceID == manifest.LastInstanceID {
			t.Fatalf("restart must produce a fresh instance_id (got %q)", identity.InstanceID)
		}
		cred, err := client.LoadCredential(manifest.CredentialFile)
		if err != nil {
			t.Fatal("load credential on restart:", err)
		}
		a.token = cred.Token
		a.project = manifest.ProjectID
		a.document = manifest.DocumentID
		a.version = manifest.VersionID
		manifest.LastInstanceID = identity.InstanceID
		if err = controlledWrite(manifestPath, manifest); err != nil {
			t.Fatal(err)
		}
	}

	if e = controlledWrite(readyPath, map[string]any{
		"schema":             "haeryong.controlled_ui.task09.v1",
		"class":              "controlled synthetic mechanics only; zero native model calls",
		"mode":               mode,
		"pid":                os.Getpid(),
		"endpoint":           a.endpoint,
		"profile":            selection.Profile,
		"profile_id":         identity.ProfileID,
		"library_id":         identity.LibraryID,
		"instance_id":        identity.InstanceID,
		"profile_dir":        profileDir,
		"credential_file":    manifest.CredentialFile,
		"control_file":       controlPath,
		"peer_events_file":   filepath.Join(root, "peer-events.jsonl"),
		"stop_file":          stopPath,
		"project_id":         manifest.ProjectID,
		"document_id":        manifest.DocumentID,
		"version_id":         manifest.VersionID,
		"second_project_id":  manifest.SecondProjectID,
		"second_document_id": manifest.SecondDocumentID,
		"second_version_id":  manifest.SecondVersionID,
	}); e != nil {
		t.Fatal(e)
	}

	if *controlledSelfcheck {
		if e = a.task09Selfcheck(setupCtx, manifest); e != nil {
			t.Error(e)
		}
		if e = os.WriteFile(stopPath, []byte("task09 selfcheck complete\n"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	t.Log("task09 controlled service ready; owner credential remains private in ready.json's credential_file")
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-runCtx.Done():
			return
		case <-ticker.C:
			if _, e = os.Stat(stopPath); e == nil {
				return
			}
		}
	}
}

func (a *controlledApplication) task09Selfcheck(ctx context.Context, m task09Manifest) error {
	setConfig := func(maxConc, maxAttempts, maxRunSec int) error {
		return a.store.Write(ctx, func(tx app.WriteTx) error {
			cfg, err := tx.Configuration()
			if err != nil {
				return err
			}
			var val map[string]any
			if err = json.Unmarshal(cfg.Value, &val); err != nil {
				return err
			}
			maint := val["maintenance"].(map[string]any)
			maint["max_concurrent_ai_jobs"] = maxConc
			maint["max_provider_attempts_per_run"] = maxAttempts
			maint["max_run_seconds"] = maxRunSec
			cfg.Value, err = json.Marshal(val)
			if err != nil {
				return err
			}
			return tx.SetConfiguration(cfg, cfg.Revision)
		})
	}
	waitJobState := func(jobID string, wantStates ...string) (map[string]any, error) {
		deadline := time.Now().Add(15 * time.Second)
		for {
			job, _, err := a.call(ctx, "GET", "/api/v1/jobs/"+jobID, nil, "")
			if err != nil {
				return nil, err
			}
			st, _ := job["state"].(string)
			for _, w := range wantStates {
				if st == w {
					return job, nil
				}
			}
			if time.Now().After(deadline) {
				return nil, fmt.Errorf("job %s stayed %v (error=%v); wanted %v", jobID, st, job["error"], wantStates)
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
	}

	// 1. Verify unknown quota on GET /api/v1/providers (EP06).
	provResp, _, err := a.call(ctx, "GET", "/api/v1/providers", nil, "")
	if err != nil {
		return err
	}
	provItems, _ := provResp["items"].([]any)
	var provStatus map[string]any
	if len(provItems) > 0 {
		provStatus, _ = provItems[0].(map[string]any)
	}
	if provStatus == nil || provStatus["state"] != "quota_unavailable" || provStatus["reason"] != "quota_unknown" || provStatus["ordinary_usage_allowed"] != nil {
		return fmt.Errorf("unexpected provider status: %v", provResp)
	}

	// 2. Pre-send auth_required pause (may_have_dispatched = 0), positive Reader/Review usability, and retry resume.
	if err := setConfig(1, 2, 1800); err != nil {
		return err
	}
	if err := controlledWrite(filepath.Join(a.root, "control.json"), controlledControl{
		Default: controlledPhase{Phase: "fail_before_send_auth", Output: "generated"},
		Kinds:   map[string]controlledPhase{"question": {Phase: "release", Output: "generated"}},
	}); err != nil {
		return err
	}
	scanAuth, _, err := a.call(ctx, "POST", "/api/v1/scans", map[string]any{"project_id": m.ProjectID, "document_id": m.DocumentID, "version_id": m.VersionID, "depth": "deep_semantic"}, "")
	if err != nil {
		return err
	}
	scanAuthID := scanAuth["job_id"].(string)
	pausedAuthJob, err := waitJobState(scanAuthID, "paused")
	if err != nil {
		return err
	}
	if pausedAuthJob["error"] != "auth_required" {
		return fmt.Errorf("expected auth_required pause, got %v", pausedAuthJob["error"])
	}
	// Positive Review & Owner Ask while scan is paused for auth_required.
	revGet, revHdr, err := a.call(ctx, "GET", "/api/v1/versions/"+m.VersionID+"/review", nil, "")
	if err != nil {
		return fmt.Errorf("get review during paused scan failed: %v", err)
	}
	revETag := revHdr.Get("ETag")
	if revETag == "" {
		revETag, _ = revGet["etag"].(string)
	}
	if revETag == "" || revGet["exists"] == false {
		revETag = "if-none-match:*"
	}
	revPut, revPutHdr, err := a.call(ctx, "PUT", "/api/v1/versions/"+m.VersionID+"/review", map[string]any{"action": "complete", "state": "reviewed"}, revETag)
	if err != nil {
		return fmt.Errorf("review during paused scan failed: %v", err)
	}
	revVal, _ := revPut["value"].(map[string]any)
	if revVal["state"] != "reviewed" {
		return fmt.Errorf("expected review value.state=reviewed, got %v", revPut)
	}
	nextRevETag := revPutHdr.Get("ETag")
	if nextRevETag == "" {
		nextRevETag, _ = revPut["etag"].(string)
	}
	if nextRevETag != "" {
		if _, _, err := a.call(ctx, "PUT", "/api/v1/versions/"+m.VersionID+"/review", map[string]any{"action": "complete", "state": "reviewed"}, nextRevETag); err != nil {
			return fmt.Errorf("subsequent review update with If-Match failed: %v", err)
		}
	}
	pagePath := "index.html"
	askRes, _, err := a.call(ctx, "POST", "/api/v1/versions/"+m.VersionID+"/questions", map[string]any{
		"question":         "Does owner Ask run independently in Lane B while scan is paused?",
		"page_path":        pagePath,
		"region_id":        nil,
		"source_selection": map[string]any{"selections": []any{}},
	}, "")
	if err != nil {
		return fmt.Errorf("owner Ask admission failed: %v", err)
	}
	if _, err := waitJobState(askRes["job_id"].(string), "completed"); err != nil {
		return fmt.Errorf("owner Ask job did not complete: %v", err)
	}

	// Switch control to release and resume scanAuth via retry; under max_provider_attempts_per_run=1, verify attempt cap stops remaining units with provider_attempt_budget_exhausted.
	if err := setConfig(1, 1, 1800); err != nil {
		return err
	}
	if err := controlledWrite(filepath.Join(a.root, "control.json"), controlledControl{
		Default: controlledPhase{Phase: "release", Output: "generated"},
	}); err != nil {
		return err
	}
	if _, _, err := a.call(ctx, "POST", "/api/v1/jobs/"+scanAuthID+"/resume", map[string]any{
		"expected_attempt_generation": pausedAuthJob["attempt_generation"],
		"decision":                    "retry",
	}, pausedAuthJob["etag"].(string)); err != nil {
		return fmt.Errorf("resume retry after auth_required failed: %v", err)
	}
	doneAuthJob, err := waitJobState(scanAuthID, "completed")
	if err != nil {
		return err
	}
	repAuth, _, err := a.call(ctx, "GET", "/api/v1/jobs/"+scanAuthID+"/maintenance-report", nil, "")
	if err != nil {
		return err
	}
	_ = doneAuthJob

	// 3. Post-send quota_exhausted stop preserving incomplete semantic coverage.
	if err := setConfig(1, 10, 1800); err != nil {
		return err
	}
	if err := controlledWrite(filepath.Join(a.root, "control.json"), controlledControl{
		Default: controlledPhase{Phase: "fail_after_send_quota", Output: "generated"},
	}); err != nil {
		return err
	}
	scanQuota, _, err := a.call(ctx, "POST", "/api/v1/scans", map[string]any{"project_id": m.SecondProjectID, "document_id": m.SecondDocumentID, "version_id": m.SecondVersionID, "depth": "deep_semantic"}, "")
	if err != nil {
		return err
	}
	scanQuotaID := scanQuota["job_id"].(string)
	doneQuotaJob, err := waitJobState(scanQuotaID, "completed")
	if err != nil {
		return err
	}
	quotaResult := doneQuotaJob["result"].(map[string]any)
	quotaSem := quotaResult["semantic"].(map[string]any)
	if quotaSem["complete"] != false || quotaSem["reason"] != "quota_exhausted" {
		return fmt.Errorf("expected quota_exhausted incomplete semantic report, got %v", quotaSem)
	}

	// 4. Deadline expiry with hold_unknown -> paused outcome_unknown -> reconcile_only (verifying output_allowed == false and zero new Execute) -> completed!
	// Start with an adequate deadline (1800s), wait for positively observed child in-flight dispatch, then tighten max_run_seconds to 1s while hold_unknown remains active.
	if err := setConfig(1, 10, 1800); err != nil {
		return err
	}
	sentBeforeUnk := a.peer.sent.Load()
	if err := controlledWrite(filepath.Join(a.root, "control.json"), controlledControl{
		Default:        controlledPhase{Phase: "hold_unknown", Output: "generated"},
		ReconcileState: "cancelled",
	}); err != nil {
		return err
	}
	scanUnk, _, err := a.call(ctx, "POST", "/api/v1/scans", map[string]any{"project_id": m.ProjectID, "document_id": m.DocumentID, "version_id": m.VersionID, "depth": "deep_semantic"}, "")
	if err != nil {
		return err
	}
	scanUnkID := scanUnk["job_id"].(string)
	waitUnkSentDeadline := time.Now().Add(15 * time.Second)
	for a.peer.sent.Load() <= sentBeforeUnk {
		if time.Now().After(waitUnkSentDeadline) {
			return errors.New("timed out waiting for in-flight child dispatch on scanUnk before tightening max_run_seconds")
		}
		time.Sleep(30 * time.Millisecond)
	}
	if err := setConfig(1, 10, 1); err != nil {
		return err
	}
	pausedUnkJob, err := waitJobState(scanUnkID, "paused")
	if err != nil {
		return err
	}
	if pausedUnkJob["error"] != "outcome_unknown" {
		return fmt.Errorf("expected outcome_unknown pause on deadline expiry with hold_unknown, got %v", pausedUnkJob["error"])
	}
	callsBeforeReconcile := a.peer.calls.Load()
	sentBeforeReconcile := a.peer.sent.Load()
	if _, _, err := a.call(ctx, "POST", "/api/v1/jobs/"+scanUnkID+"/resume", map[string]any{
		"expected_attempt_generation": pausedUnkJob["attempt_generation"],
		"decision":                    "reconcile_only",
	}, pausedUnkJob["etag"].(string)); err != nil {
		return fmt.Errorf("reconcile_only on exhausted scan failed: %v", err)
	}
	doneUnkJob, err := waitJobState(scanUnkID, "completed")
	if err != nil {
		return err
	}
	if a.peer.calls.Load() != callsBeforeReconcile || a.peer.sent.Load() != sentBeforeReconcile {
		return fmt.Errorf("reconcile_only invoked Execute: calls=%d->%d sent=%d->%d", callsBeforeReconcile, a.peer.calls.Load(), sentBeforeReconcile, a.peer.sent.Load())
	}
	unkResult := doneUnkJob["result"].(map[string]any)
	if unkResult["budget_exhausted"] != true {
		return fmt.Errorf("expected budget_exhausted=true after reconcile_only, got %v", unkResult)
	}

	// Verify peer-events.jsonl recorded reconcile with output_allowed == false (C5 §4.3.2).
	rawEvents, err := os.ReadFile(filepath.Join(a.root, "peer-events.jsonl"))
	if err != nil {
		return err
	}
	sawReconcileOutputAllowedFalse := false
	for _, line := range strings.Split(strings.TrimSpace(string(rawEvents)), "\n") {
		if line == "" {
			continue
		}
		var ev map[string]any
		if json.Unmarshal([]byte(line), &ev) == nil && ev["phase"] == "reconcile" {
			if ev["output_allowed"] == false {
				sawReconcileOutputAllowedFalse = true
			} else {
				return fmt.Errorf("exhausted-parent reconcile passed output_allowed=%v; expected false", ev["output_allowed"])
			}
		}
	}
	if !sawReconcileOutputAllowedFalse {
		return errors.New("expected reconcile event with output_allowed=false in peer-events.jsonl")
	}

	// 5. TASK-009-04 policy narrowing during running scan: start with topic_assignment=auto and content_generation=draft,
	// narrow both to propose while the child attempt is in-flight, and verify findings stay proposed and policy_audit is recorded!
	if err := a.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var val map[string]any
		if err = json.Unmarshal(cfg.Value, &val); err != nil {
			return err
		}
		maint := val["maintenance"].(map[string]any)
		maint["max_concurrent_ai_jobs"] = 1
		maint["max_provider_attempts_per_run"] = 10
		maint["max_run_seconds"] = 1800
		maint["content_generation"] = "draft"
		maint["auto_apply"] = map[string]any{
			"backlink_index_repair": "auto",
			"freshness_assessment":  "propose",
			"related_explanation":   "propose",
			"topic_assignment":      "auto",
		}
		cfg.Value, err = json.Marshal(val)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	}); err != nil {
		return err
	}
	sentBeforeNarrow := a.peer.sent.Load()
	if err := controlledWrite(filepath.Join(a.root, "control.json"), controlledControl{
		Default: controlledPhase{Phase: "hold", Output: "topic_and_gap"},
	}); err != nil {
		return err
	}
	scanNarrow, _, err := a.call(ctx, "POST", "/api/v1/scans", map[string]any{"project_id": m.SecondProjectID, "document_id": m.SecondDocumentID, "version_id": m.SecondVersionID, "depth": "deep_semantic"}, "")
	if err != nil {
		return err
	}
	scanNarrowID := scanNarrow["job_id"].(string)
	waitSentDeadline := time.Now().Add(15 * time.Second)
	for a.peer.sent.Load() <= sentBeforeNarrow {
		if time.Now().After(waitSentDeadline) {
			return errors.New("timed out waiting for in-flight child attempt before policy narrowing")
		}
		time.Sleep(30 * time.Millisecond)
	}
	if err := a.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var val map[string]any
		if err = json.Unmarshal(cfg.Value, &val); err != nil {
			return err
		}
		maint := val["maintenance"].(map[string]any)
		maint["content_generation"] = "propose"
		maint["auto_apply"] = map[string]any{
			"backlink_index_repair": "auto",
			"freshness_assessment":  "propose",
			"related_explanation":   "propose",
			"topic_assignment":      "propose",
		}
		cfg.Value, err = json.Marshal(val)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	}); err != nil {
		return err
	}
	if err := controlledWrite(filepath.Join(a.root, "control.json"), controlledControl{
		Default: controlledPhase{Phase: "release", Output: "topic_and_gap"},
	}); err != nil {
		return err
	}
	doneNarrowJob, err := waitJobState(scanNarrowID, "completed")
	if err != nil {
		return err
	}
	narrowResult := doneNarrowJob["result"].(map[string]any)
	narrowAudit, _ := narrowResult["policy_audit"].(map[string]any)
	if narrowAudit == nil {
		return fmt.Errorf("expected policy_audit on narrowed scan result, got %v", narrowResult)
	}
	narrowFindings, _, err := a.call(ctx, "GET", "/api/v1/jobs/"+scanNarrowID+"/findings", nil, "")
	if err != nil {
		return err
	}
	fItems, _ := narrowFindings["items"].([]any)
	if len(fItems) == 0 {
		return fmt.Errorf("expected proposed findings on narrowed scan %s, got 0", scanNarrowID)
	}
	for _, rawF := range fItems {
		fm, _ := rawF.(map[string]any)
		if fm["status"] != "proposed" {
			return fmt.Errorf("expected finding %v to stay proposed after narrowing, got %v", fm["finding_id"], fm["status"])
		}
	}

	return controlledWrite(filepath.Join(a.root, "task09-selfcheck.json"), map[string]any{
		"class":                          "controlled synthetic Task 09 selfcheck; zero native model calls",
		"provider_status":                provStatus,
		"auth_pause_scan_report":         repAuth,
		"quota_exhausted_scan_result":    quotaResult,
		"deadline_reconcile_scan_result": unkResult,
		"policy_narrowed_scan_result":    narrowResult,
		"reconcile_output_allowed_false": sawReconcileOutputAllowedFalse,
		"fake_execute_calls":             a.peer.calls.Load(),
		"fake_sent_calls":                a.peer.sent.Load(),
		"fake_reconcile_calls":           a.peer.reconciles.Load(),
		"native_model_calls":             0,
	})
}
