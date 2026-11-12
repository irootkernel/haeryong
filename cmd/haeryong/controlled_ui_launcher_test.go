//go:build haeryong_controlled_ui

package main

// This opt-in fixture uses a synthetic peer at the existing ProviderDriver DI
// seam. It does not enable a production switch or replay retained model output.
import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/configpath"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/adapters/foundation"
	httpconfig "haeryong.local/haeryong/internal/adapters/http/configuration"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	httpscans "haeryong.local/haeryong/internal/adapters/http/scans"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/scan"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/skills"
)

var controlledRoot = flag.String("controlled-root", "", "new private fixture root; no existing profile")
var controlledFixture = flag.String("controlled-fixture", "", "U6 synthetic input definitions and inputs directory")
var controlledSelfcheck = flag.Bool("controlled-selfcheck", false, "run the finite mechanical API selfcheck and stop")

type controlledPhase struct {
	Phase   string `json:"phase"`  // hold, release, fail
	Output  string `json:"output"` // generated, replacement
	DelayMS int    `json:"delay_ms"`
}
type controlledControl struct {
	Default  controlledPhase            `json:"default"`
	Jobs     map[string]controlledPhase `json:"jobs"`
	ScanCase string                     `json:"scan_case"` // proposed input setup before normal scan processing
}
type controlledSeed struct {
	CaseID   string          `json:"case_id"`
	Kind     string          `json:"kind"`
	Proposal json.RawMessage `json:"proposal"`
}
type controlledPeer struct {
	root      string
	archives  map[string][]byte
	mu        sync.Mutex
	calls     atomic.Int64
	active    atomic.Int64
	returned  atomic.Int64
	cancelled sync.Map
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
	p.mu.Lock()
	defer p.mu.Unlock()
	f, err := os.OpenFile(filepath.Join(p.root, "peer-events.jsonl"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return
	}
	defer f.Close()
	_ = json.NewEncoder(f).Encode(map[string]any{"class": "controlled_synthetic_peer", "job_id": a.JobID, "attempt_id": a.ID, "phase": phase, "at": time.Now().UTC().Format(time.RFC3339Nano)})
}
func (p *controlledPeer) Execute(ctx context.Context, a domain.ProviderAttempt, _ []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	if err := send(); err != nil {
		return work.ProviderOutcome{LocalClosed: true}, err
	}
	p.calls.Add(1)
	p.active.Add(1)
	defer p.active.Add(-1)
	defer p.returned.Add(1)
	request, session := "controlled-request:"+a.ID, "controlled-session:"+a.ID
	if err := ack(work.ProviderProgress{RequestID: request, SessionID: session}); err != nil {
		return work.ProviderOutcome{LocalClosed: true}, err
	}
	p.event(a, "entered")
	ticker := time.NewTicker(25 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, ok := p.cancelled.Load(a.ID); ok {
			p.event(a, "cancelled")
			return work.ProviderOutcome{State: "cancelled", Reason: "cancel_confirmed", LocalClosed: true, RequestID: request, SessionID: session}, nil
		}
		c, err := p.control()
		if err != nil {
			return work.ProviderOutcome{LocalClosed: true}, err
		}
		v := c.Default
		if selected, ok := c.Jobs[a.JobID]; ok {
			v = selected
		}
		if v.Output == "" {
			v.Output = "generated"
		}
		if v.DelayMS < 0 || v.DelayMS > 60000 {
			return work.ProviderOutcome{LocalClosed: true}, errors.New("controlled delay outside 0..60000 ms")
		}
		if v.Phase == "release" || v.Phase == "fail" {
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
			if v.Phase == "fail" {
				return work.ProviderOutcome{State: "failed", Reason: "provider_failed", LocalClosed: true, RequestID: request, SessionID: session}, nil
			}
			body, ok := p.archives[v.Output]
			if !ok {
				return work.ProviderOutcome{LocalClosed: true}, errors.New("unknown controlled output variant")
			}
			return work.ProviderOutcome{State: "result_saved", CompletionObserved: true, LocalClosed: true, RequestID: request, SessionID: session, Body: io.NopCloser(bytes.NewReader(body))}, nil
		}
		if v.Phase != "hold" {
			return work.ProviderOutcome{LocalClosed: true}, errors.New("controlled phase must be hold, release or fail")
		}
		select {
		case <-ctx.Done():
			p.event(a, "cancelled")
			return work.ProviderOutcome{State: "cancelled", Reason: "cancel_confirmed", LocalClosed: true, RequestID: request, SessionID: session}, nil
		case <-ticker.C:
		}
	}
}
func (p *controlledPeer) Cancel(_ context.Context, a domain.ProviderAttempt) error {
	p.cancelled.Store(a.ID, true)
	p.event(a, "cancel-request")
	return nil
}
func (p *controlledPeer) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	return work.ProviderOutcome{State: "outcome_unknown", Reason: "transport_unknown", LocalClosed: true}, nil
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
	if etag != "" {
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

func TestTask06ControlledUILauncher(t *testing.T) {
	if *controlledRoot == "" {
		t.Skip("explicit private -controlled-root is required")
	}
	if *controlledFixture == "" {
		t.Fatal("explicit U6 -controlled-fixture is required")
	}
	if e := os.MkdirAll(*controlledRoot, 0700); e != nil {
		t.Fatal(e)
	}
	root, e := filepath.EvalSymlinks(*controlledRoot)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(filepath.Join(root, "profile")); !os.IsNotExist(e) {
		t.Fatal("fresh owned profile required; refusing existing profile")
	}
	a := &controlledApplication{root: root, fixture: *controlledFixture, cases: map[string]domain.Finding{}}
	a.peer = &controlledPeer{root: root, archives: map[string][]byte{}}
	contract := map[string]any{"class": "controlled synthetic ZIP output through actual Driver/Coordinator/application; zero native model calls"}
	for _, variant := range []string{"generated", "replacement"} {
		raw, e := os.ReadFile(filepath.Join(a.fixture, "inputs", variant+".zip"))
		if e != nil {
			t.Fatal(e)
		}
		a.peer.archives[variant] = raw
		h := sha256.Sum256(raw)
		contract[variant] = map[string]any{"sha256": hex.EncodeToString(h[:]), "bytes": len(raw)}
	}
	seedRaw, e := os.ReadFile(filepath.Join(a.fixture, "seed-inputs.json"))
	if e != nil {
		t.Fatal(e)
	}
	var definition struct {
		Seeds []controlledSeed `json:"seeds"`
	}
	if e = json.Unmarshal(seedRaw, &definition); e != nil || len(definition.Seeds) != 9 {
		t.Fatal("nine U6 definitions required", e)
	}
	a.seeds = definition.Seeds
	if e = controlledWrite(filepath.Join(root, "output-contract.json"), contract); e != nil {
		t.Fatal(e)
	}
	if e = controlledWrite(filepath.Join(root, "control.json"), controlledControl{Default: controlledPhase{Phase: "hold", Output: "generated"}}); e != nil {
		t.Fatal(e)
	}
	selection := service.Selection{Profile: "controlled", DataDir: filepath.Join(root, "profile")}
	if _, e = service.Initialize(selection); e != nil {
		t.Fatal(e)
	}
	a.store = foundation.New(nil)
	a.auth = appauth.New(a.store)
	imports := importer.New(a.store, a.auth, a.store, staging.New())
	queries := query.New(a.store, a.auth, a.store)
	queries.GenerationAvailable = true
	queries.ProviderStatus = func(context.Context) domain.ProviderStatus {
		return domain.ProviderStatus{Provider: "codex", State: "ready", Authentication: "unknown", Reason: "controlled_synthetic_driver_no_native_auth", Models: []string{"controlled-static"}, OutputFormat: "zip", InputFormats: []string{}, OrdinaryUsageAllowed: nil}
	}
	scans := scan.New(a.store, a.auth, a.store, nil)
	worker := scan.NewWorker(a.store, a.store)
	worker.Identity = codex.SemanticRequestSHA
	cfgCore := configuration.New(a.store, a.auth, configpath.Resolver{})
	cfgCore.GenerationAvailable = true
	cfgCore.ProviderTransportAvailable = true
	var origin string
	renderer := newRenderFacade(a.store, a.auth, a.store, func() string { return origin })
	endpoint := &localcontrol.HTTP{Auth: a.auth, Product: func(url string) (http.Handler, error) {
		origin = url
		cfgCore.RuntimeEndpoint = url
		cfgCore.ListenerOverride = true
		path, owned, e := skills.Materialize(filepath.Join(root, "profile", "storage", "owned-skills"))
		if e != nil {
			return nil, e
		}
		gen := generation.New(a.store, a.auth, nil, domain.GenerationInvocation{SkillPath: path, SkillSHA: owned.SHA256, SkillVersion: owned.Version}, codex.SemanticRequestSHA)
		worker.AutoDraft = gen.StartScanDraft
		cfg, e := a.store.Configuration(context.Background())
		if e != nil {
			return nil, e
		}
		reader := httpv1.New(queries, renderer, func() (string, string) { return origin, "" })
		return productHandler(a.auth, url, cfg.Value, productRoutes{httpscans.New(scans), httpimports.NewQuestions(imports, gen, nil, reader.DraftPreviewHandler(imports)), reader, httpconfig.New(cfgCore)})
	}}
	listener, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if e = listener.Close(); e != nil {
		t.Fatal(e)
	}
	coordinator := &work.ProviderCoordinator{Store: a.store, Bytes: a.store, Driver: a.peer, Prepare: imports.PrepareGeneration, Apply: imports.ApplyGeneration}
	dispatch := work.Dispatcher{Store: a.store, Imports: imports, Provider: coordinator, Derived: work.NewMaintenance(a.store, a.store), Scans: controlledScanSetup{app: a, worker: worker}}
	runner := service.Runner{Selection: selection, Port: port, Storage: a.store, Endpoint: endpoint, Work: dispatch.Run, CloseDependents: renderer.Shutdown}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	ready := make(chan service.Identity, 1)
	go func() { done <- runner.Run(ctx, func(id service.Identity) { ready <- id }); close(done) }()
	defer func() {
		cancel()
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
		_ = controlledWrite(filepath.Join(root, "drain.json"), map[string]any{"runner_done_observed": drained, "runner_error": stopError, "execute_calls": a.peer.calls.Load(), "active": a.peer.active.Load(), "returned": a.peer.returned.Load(), "native_model_calls": 0})
		if a.peer.active.Load() != 0 {
			t.Error("controlled peer still active")
		}
	}()
	select {
	case id := <-ready:
		a.endpoint = id.Endpoint
	case err := <-done:
		t.Fatal("startup", err)
	case <-time.After(20 * time.Second):
		t.Fatal("startup timeout")
	}
	setupCtx, stopSetup := context.WithTimeout(ctx, 60*time.Second)
	defer stopSetup()
	pair, _, e := a.call(setupCtx, "POST", "/api/v1/auth/pairings", map[string]any{"device_label": "controlled-owner"}, "")
	if e != nil {
		t.Fatal(e)
	}
	_, e = a.auth.BootstrapDecide(setupCtx, domain.PairingDecision{ID: pair["pairing_id"].(string), Code: pair["code"].(string), Origin: a.endpoint, ETag: pair["etag"].(string), OperationID: controlledID(t), Action: "approve"})
	// BootstrapDecide returns the normal application response, not a seeded session.
	if e != nil {
		t.Fatal(e)
	}
	poll, _, e := a.call(setupCtx, "POST", "/api/v1/auth/pairings/"+pair["pairing_id"].(string)+"/poll", map[string]any{"polling_secret": pair["polling_secret"]}, "")
	if e != nil {
		t.Fatal(e)
	}
	a.token = poll["token"].(string)
	identity, _, e := a.call(setupCtx, "GET", "/api/v1/capabilities", nil, "")
	if e != nil {
		t.Fatal(e)
	}
	a.project = identity["unfiled_project_id"].(string)
	credential := filepath.Join(root, "owner-credential.json")
	if e = client.SaveCredential(credential, client.Credential{Endpoint: a.endpoint, Profile: selection.Profile, LibraryID: identity["library_id"].(string), Token: a.token}); e != nil {
		t.Fatal(e)
	}
	opt, e := parse([]string{"import", filepath.Join(a.fixture, "inputs", "generated"), "--new-document", "--project", a.project, "--endpoint", a.endpoint, "--profile", selection.Profile, "--credential", credential, "--client-dir", filepath.Join(root, "client")})
	if e != nil {
		t.Fatal(e)
	}
	e = execute(setupCtx, opt, func(v any) error {
		raw, e := json.Marshal(v)
		if e != nil {
			return e
		}
		var result map[string]any
		if e = json.Unmarshal(raw, &result); e != nil {
			return e
		}
		a.document, _ = result["document_id"].(string)
		a.version, _ = result["version_id"].(string)
		return controlledWrite(filepath.Join(root, "import-receipt.json"), v)
	})
	if e != nil {
		t.Fatal("normal import", e)
	}
	if a.document == "" || a.version == "" {
		t.Fatal("normal import omitted published identities")
	}
	if e = a.setMode(setupCtx, "disabled"); e != nil {
		t.Fatal(e)
	}
	scanData, _, e := a.call(setupCtx, "POST", "/api/v1/scans", map[string]any{"project_id": a.project, "document_id": a.document, "version_id": a.version, "depth": "full_scope"}, "")
	if e != nil {
		t.Fatal(e)
	}
	a.cases, e = a.seed(setupCtx, scanData["job_id"].(string), a.seeds)
	if e != nil {
		t.Fatal("controlled proposed setup", e)
	}
	if e = controlledWrite(filepath.Join(root, "ready.json"), map[string]any{"class": "controlled synthetic mechanics only", "endpoint": a.endpoint, "credential_file": credential, "project_id": a.project, "document_id": a.document, "version_id": a.version, "parent_scan_job_id": scanData["job_id"], "cases": a.cases, "control_file": filepath.Join(root, "control.json"), "stop_file": filepath.Join(root, "stop")}); e != nil {
		t.Fatal(e)
	}
	if *controlledSelfcheck {
		if e = a.selfcheck(setupCtx); e != nil {
			t.Error(e)
		}
		if e = os.WriteFile(filepath.Join(root, "stop"), []byte("selfcheck complete\n"), 0600); e != nil {
			t.Fatal(e)
		}
	}
	t.Log("controlled service ready; owner credential remains private in ready.json's credential_file")
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, e = os.Stat(filepath.Join(root, "stop")); e == nil {
				return
			}
		}
	}
}
func controlledID(t *testing.T) string {
	t.Helper()
	id, e := service.NewID()
	if e != nil {
		t.Fatal(e)
	}
	return id
}

func (a *controlledApplication) selfcheck(ctx context.Context) error {
	blockers := []string{}
	set := func(phase, scanCase string) error {
		return controlledWrite(filepath.Join(a.root, "control.json"), controlledControl{Default: controlledPhase{Phase: phase, Output: "generated"}, ScanCase: scanCase})
	}
	request := func(caseID string) (map[string]any, error) {
		f, ok := a.cases[caseID]
		if !ok {
			return nil, errors.New("unknown controlled case")
		}
		page, _, e := a.call(ctx, "GET", "/api/v1/jobs/"+f.JobID+"/findings", nil, "")
		if e != nil {
			return nil, e
		}
		revision := float64(0)
		for _, item := range page["items"].([]any) {
			v := item.(map[string]any)
			if v["finding_id"] == f.ID {
				revision = v["revision"].(float64)
			}
		}
		if revision == 0 {
			return nil, errors.New("finding not publicly visible")
		}
		var doc, base any = a.document, a.version
		if f.Kind == "new_document_proposal" {
			doc, base = nil, nil
		}
		return map[string]any{"project_id": a.project, "document_id": doc, "base_version_id": base, "intent": "draft", "provider_id": "codex", "prompt": "Controlled synthetic mechanics; return the complete supplied static tree", "source_selection": map[string]any{"selections": []any{}}, "finding_id": f.ID, "expected_finding_revision": revision}, nil
	}
	waitDraft := func(id, want string) (map[string]any, error) {
		deadline := time.Now().Add(12 * time.Second)
		for {
			v, _, e := a.call(ctx, "GET", "/api/v1/drafts/"+id, nil, "")
			if e != nil {
				return nil, e
			}
			if v["state"] == want {
				return v, nil
			}
			if time.Now().After(deadline) {
				return nil, fmt.Errorf("draft %s stayed %v; expected %s", id, v["state"], want)
			}
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(50 * time.Millisecond):
			}
		}
	}
	start := func(caseID string) (map[string]any, error) {
		body, e := request(caseID)
		if e != nil {
			return nil, e
		}
		v, _, e := a.call(ctx, "POST", "/api/v1/generations", body, "")
		return v, e
	}
	if e := set("hold", ""); e != nil {
		return e
	}
	root, e := start("B-ready-reject-retry")
	if e != nil {
		return e
	}
	rootID := root["draft_id"].(string)
	preparing, e := waitDraft(rootID, "preparing")
	if e != nil {
		return e
	}
	_ = preparing
	if e = set("release", ""); e != nil {
		return e
	}
	ready, e := waitDraft(rootID, "ready")
	if e != nil {
		return e
	}
	files, _, e := a.call(ctx, "GET", fmt.Sprintf("/api/v1/drafts/%s/files?revision=%.0f", rootID, ready["revision"]), nil, "")
	if e != nil {
		return e
	}
	seen := 0
	for _, item := range files["items"].([]any) {
		v := item.(map[string]any)
		if v["kind"] != "file" {
			continue
		}
		path := v["path"].(string)
		wanted, e := os.ReadFile(filepath.Join(a.fixture, "inputs", "generated", filepath.FromSlash(path)))
		if e != nil {
			return e
		}
		r, e := http.NewRequestWithContext(ctx, "GET", a.endpoint+fmt.Sprintf("/api/v1/drafts/%s/file?revision=%.0f&path=", rootID, ready["revision"])+url.QueryEscape(path), nil)
		if e != nil {
			return e
		}
		r.Header.Set("Authorization", "Bearer "+a.token)
		res, e := http.DefaultClient.Do(r)
		if e != nil {
			return e
		}
		body, e := io.ReadAll(res.Body)
		res.Body.Close()
		if e != nil {
			return e
		}
		if res.StatusCode != 200 || !bytes.Equal(body, wanted) {
			return fmt.Errorf("complete controlled output mismatch: %s HTTP %d", path, res.StatusCode)
		}
		seen++
	}
	if seen != 5 || files["next_cursor"] != nil {
		return fmt.Errorf("unexpected complete tree inventory: %d", seen)
	}
	rejected, _, e := a.call(ctx, "PATCH", "/api/v1/drafts/"+rootID, map[string]any{"action": "reject"}, ready["etag"].(string))
	if e != nil {
		return e
	}
	if rejected["state"] != "rejected" {
		return errors.New("ready reject not recorded")
	}
	if e = set("release", ""); e != nil {
		return e
	}
	retryBody, e := request("B-ready-reject-retry")
	if e != nil {
		return e
	}
	retry, _, e := a.call(ctx, "POST", "/api/v1/drafts/"+rootID+"/retry", retryBody, rejected["etag"].(string))
	if e != nil {
		return e
	}
	retryID := retry["draft_id"].(string)
	if retryID == rootID || retry["job_id"] == root["job_id"] {
		return errors.New("retry reused original work")
	}
	next, e := waitDraft(retryID, "ready")
	if e != nil {
		return e
	}
	link := next["generation_link"].(map[string]any)
	if link["root_draft_id"] != rootID || link["predecessor_draft_id"] != rootID {
		return errors.New("retry lineage mismatch")
	}
	if e = set("fail", ""); e != nil {
		return e
	}
	failed, e := start("N-failed-retry")
	if e != nil {
		return e
	}
	failedID := failed["draft_id"].(string)
	var failure map[string]any
	deadline := time.Now().Add(12 * time.Second)
	for {
		job, _, err := a.call(ctx, "GET", "/api/v1/jobs/"+failed["job_id"].(string), nil, "")
		if err != nil {
			return err
		}
		if job["state"] == "paused" || job["state"] == "failed" {
			failure, _, e = a.call(ctx, "GET", "/api/v1/drafts/"+failedID, nil, "")
			if e != nil {
				return e
			}
			break
		}
		if time.Now().After(deadline) {
			return errors.New("controlled failure did not settle its normal job")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	if e = set("release", ""); e != nil {
		return e
	}
	retryBody, e = request("N-failed-retry")
	if e != nil {
		return e
	}
	retried, _, e := a.call(ctx, "POST", "/api/v1/drafts/"+failedID+"/retry", retryBody, failure["etag"].(string))
	if failure["state"] != "failed" {
		if e == nil || !strings.Contains(e.Error(), "HTTP 409") {
			return fmt.Errorf("nonfailed predecessor retry boundary: %v", e)
		}
		blockers = append(blockers, "normal provider_failed settles job paused while draft remains preparing; failed-predecessor linked retry remains unexercised because a normal terminal generation/draft path is not established")
		if _, _, e = a.call(ctx, "POST", "/api/v1/jobs/"+failed["job_id"].(string)+"/cancel", map[string]any{}, ""); e != nil {
			return e
		}
	} else {
		if e != nil {
			return e
		}
		if retried["draft_id"] == failedID {
			return errors.New("failed retry reused draft")
		}
		if _, e = waitDraft(retried["draft_id"].(string), "ready"); e != nil {
			return e
		}
	}
	if e = set("hold", ""); e != nil {
		return e
	}
	held, e := start("B-preparing-reject")
	if e != nil {
		return e
	}
	heldID := held["draft_id"].(string)
	heldView, e := waitDraft(heldID, "preparing")
	if e != nil {
		return e
	}
	deadline = time.Now().Add(8 * time.Second)
	for a.peer.active.Load() == 0 {
		if time.Now().After(deadline) {
			return errors.New("held peer never entered actual Execute")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
	_, _, e = a.call(ctx, "PATCH", "/api/v1/drafts/"+heldID, map[string]any{"action": "reject"}, heldView["etag"].(string))
	if e != nil {
		return e
	}
	if _, e = waitDraft(heldID, "rejected"); e != nil {
		return e
	}
	if e = set("release", ""); e != nil {
		return e
	}
	fresh, e := start("B-new-document")
	if e != nil {
		return e
	}
	freshView, e := waitDraft(fresh["draft_id"].(string), "ready")
	if e != nil {
		return e
	}
	if freshView["document_id"] != nil || freshView["base_version_id"] != nil {
		return errors.New("new-document target was rewritten")
	}
	// Each mode uses a newly admitted scan and at most one labelled proposed
	// input. The normal worker/automatic child/coordinator remain authoritative.
	modeReports := map[string]any{}
	scanIDs := []string{a.cases["B-new-document"].JobID}
	for _, mode := range []string{"disabled", "propose", "draft"} {
		if e = a.setMode(ctx, mode); e != nil {
			return e
		}
		if e = set("release", "B-owner-explicit-disabled"); e != nil {
			return e
		}
		admitted, _, e := a.call(ctx, "POST", "/api/v1/scans", map[string]any{"project_id": a.project, "document_id": a.document, "version_id": a.version, "depth": "full_scope"}, "")
		if e != nil {
			return e
		}
		id := admitted["job_id"].(string)
		scanIDs = append(scanIDs, id)
		deadline := time.Now().Add(12 * time.Second)
		for {
			report, _, e := a.call(ctx, "GET", "/api/v1/jobs/"+id+"/maintenance-report", nil, "")
			if e != nil {
				return e
			}
			current := report["current"].(map[string]any)
			job, _, e := a.call(ctx, "GET", "/api/v1/jobs/"+id, nil, "")
			if e != nil {
				return e
			}
			snapshot := job["result"].(map[string]any)
			if mode != "draft" && snapshot["enumeration_complete"] == true {
				if current["drafts"] != float64(0) || current["provider_attempts"] != float64(0) {
					return fmt.Errorf("mode %s dispatched generation", mode)
				}
				modeReports[mode] = report
				break
			}
			if mode == "draft" && current["drafts"] == float64(1) && current["automatic_attempts"] == float64(1) {
				drafts, _, e := a.call(ctx, "GET", "/api/v1/drafts?scan_job_id="+id, nil, "")
				if e != nil {
					return e
				}
				items := drafts["items"].([]any)
				if len(items) == 1 && items[0].(map[string]any)["state"] == "ready" {
					modeReports[mode] = report
					break
				}
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("controlled scan mode %s did not reach required public branch", mode)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	for _, id := range scanIDs {
		if _, _, e = a.call(ctx, "POST", "/api/v1/jobs/"+id+"/cancel", map[string]any{}, ""); e != nil {
			return e
		}
	}
	if e = controlledWrite(filepath.Join(a.root, "selfcheck.json"), map[string]any{"class": "controlled synthetic mechanical API selfcheck; no browser/native/model/source-quality qualification", "root_draft": root, "rejected_retry": retry, "failure_draft": failure, "failed_retry": retried, "new_document": fresh, "complete_output_files": seen, "mode_reports": modeReports, "blocked_required_branches": blockers, "fake_execute_calls": a.peer.calls.Load(), "native_model_calls": 0}); e != nil {
		return e
	}
	if len(blockers) > 0 {
		return errors.New(strings.Join(blockers, "; "))
	}
	return nil
}
