package render

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("fences earlier and later principal opens for a full 35-minute window", Label("unit"), func() {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	service := &Service{
		opts:        Options{Now: func() time.Time { return now }, Lease: 30 * time.Minute, PrincipalEnds: &PrincipalEnds{}},
		sessions:    map[string]*delivery{},
		byTokenHash: map[string]string{},
	}
	first, cancel := context.WithCancel(context.Background())
	defer cancel()
	hashA := hashOf("tok-a")
	hashB := hashOf("tok-b")
	service.sessions["a"] = &delivery{ID: "a", principalRef: "a", secretHash: hashA, cancel: cancel}
	service.sessions["b"] = &delivery{ID: "b", principalRef: "b", secretHash: hashB}
	service.byTokenHash[hashA] = "a"
	service.byTokenHash[hashB] = "b"

	service.endPrincipal("a")
	Expect(first.Err()).To(MatchError(context.Canceled))
	Expect(service.sessions["a"].closed).To(BeTrue())
	Expect(service.byTokenHash).NotTo(HaveKey(hashA))
	Expect(service.sessions["b"].closed).To(BeFalse())
	Expect(service.byTokenHash).To(HaveKey(hashB))

	service.endPrincipal("unregistered")
	now = now.Add(35*time.Minute - time.Nanosecond)
	replacement := &Service{opts: service.opts}
	Expect(replacement.admitPrincipal("a")).To(MatchError(ContainSubstring(ReasonPrincipalEnded)))
	Expect(replacement.admitPrincipal("unregistered")).To(MatchError(ContainSubstring(ReasonPrincipalEnded)))
	Expect(service.admitPrincipal("b")).To(Succeed())
	now = now.Add(time.Nanosecond)
	Expect(service.admitPrincipal("a")).To(Succeed())
	Expect(service.opts.PrincipalEnds.refs).To(BeEmpty())
})

const (
	testLibrary = "00000000-0000-4000-8000-000000000001"
	testVersion = "00000000-0000-4000-8000-000000000002"
	testSet     = "00000000-0000-4000-8000-000000000003"
)

type cockpitTx struct {
	app.WriteTx
	config   map[string]any
	rows     map[string]domain.Resource
	drafts   map[string]domain.Draft
	receipts map[domain.OperationKey]domain.Receipt
	mutated  []struct{ kind, id, event string }
}

func (tx *cockpitTx) Draft(id string) (domain.Draft, error) {
	d, ok := tx.drafts[id]
	if !ok {
		return domain.Draft{}, domain.ErrNotFound
	}
	return d, nil
}
func (tx *cockpitTx) Scope(projectID string) (domain.ScopeState, error) {
	return domain.ScopeState{Project: domain.Project{ID: projectID, Lifecycle: "active"}}, nil
}
func (tx *cockpitTx) GenerationIntent(string) (domain.GenerationIntent, error) {
	return domain.GenerationIntent{}, nil
}
func (tx *cockpitTx) QueryEntry(set, name string) (domain.Entry, error) {
	if set == testSet && name == "index.html" {
		return domain.Entry{ContentSetID: set, Path: name, Kind: "file", Hash: strings.Repeat("b", 64), Size: 12}, nil
	}
	return domain.Entry{}, domain.ErrNotFound
}
func (tx *cockpitTx) ReserveOperation(r domain.Request, normalize func() ([]byte, error)) (domain.Receipt, bool, error) {
	if existing, ok := tx.receipts[r.Key]; ok {
		return existing, true, nil
	}
	var normBytes []byte
	if normalize != nil {
		var err error
		normBytes, err = normalize()
		if err != nil {
			return domain.Receipt{}, false, err
		}
	}
	rec := domain.Receipt{Key: r.Key, Original: r, State: "accepted", Normalization: normBytes}
	tx.receipts[r.Key] = rec
	return rec, false, nil
}
func (tx *cockpitTx) CompleteOperation(key domain.OperationKey, resp domain.Response) error {
	rec := tx.receipts[key]
	rec.State = "completed"
	cp := resp
	rec.Response = &cp
	tx.receipts[key] = rec
	return nil
}

func (tx *cockpitTx) Configuration() (domain.Configuration, error) {
	return domain.Configuration{Value: appconfig.Canonical(tx.config)}, nil
}

func (tx *cockpitTx) AuthState() (domain.AuthState, error) {
	return domain.AuthState{LibraryID: testLibrary, OwnerID: "owner", AuthEpoch: "epoch"}, nil
}
func (tx *cockpitTx) PutCockpitRequestAudit(domain.CockpitRequestAudit) error { return nil }
func (tx *cockpitTx) PublishedVersion(id string) (domain.Version, error) {
	return domain.Version{ID: id, DocumentID: "doc", ContentSetID: testSet, PayloadSHA: strings.Repeat("a", 64)}, nil
}
func (tx *cockpitTx) Document(id string) (domain.Document, error) {
	return domain.Document{ID: id, Lifecycle: "active"}, nil
}
func (tx *cockpitTx) LifecycleDocument(string) (domain.LifecycleDocument, error) {
	return domain.LifecycleDocument{}, nil
}
func (tx *cockpitTx) Library() (domain.Library, error) {
	return domain.Library{ID: testLibrary}, nil
}
func (tx *cockpitTx) ResourceRow(kind, id string) (domain.Resource, error) {
	row, ok := tx.rows[kind+"/"+id]
	if !ok {
		return row, domain.ErrNotFound
	}
	return row, nil
}
func (tx *cockpitTx) MutateResource(row domain.Resource, expected int64, event string) (domain.Resource, error) {
	key := row.Kind + "/" + row.ID
	if tx.rows[key].Revision != expected {
		return row, domain.ErrPrecondition
	}
	row.Revision = expected + 1
	tx.rows[key] = row
	tx.mutated = append(tx.mutated, struct{ kind, id, event string }{kind: row.Kind, id: row.ID, event: event})
	return row, nil
}

type cockpitStore struct {
	app.Store
	tx *cockpitTx
}

func (s cockpitStore) Write(_ context.Context, f func(app.WriteTx) error) error { return f(s.tx) }

func cockpitUnitService(shell appconfig.ShellOrigin) (*Service, *cockpitTx, context.Context) {
	tx := &cockpitTx{
		config:   map[string]any{},
		rows:     map[string]domain.Resource{},
		drafts:   map[string]domain.Draft{},
		receipts: map[domain.OperationKey]domain.Receipt{},
	}
	err := json.Unmarshal(app.DefaultConfiguration(), &tx.config)
	Expect(err).NotTo(HaveOccurred())
	tx.setShells(shell)
	store := cockpitStore{tx: tx}
	auth := appauth.New(store)
	auth.CockpitInstance = "fixture"
	auth.CockpitAllows = func(string, string) bool { return true }
	ref := "gul:fixturePrincipalRef000"
	ctx, err := auth.AdmitCockpit(context.Background(), domain.CockpitRequestAudit{PrincipalRef: &ref})
	Expect(err).NotTo(HaveOccurred())
	service, err := New(store, auth, nil, Options{
		ManagementOrigin: func() string { return "http://127.0.0.1:9270" },
	})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(service.Shutdown)
	return service, tx, ctx
}

func (tx *cockpitTx) setShells(shells ...appconfig.ShellOrigin) {
	entries := make([]any, 0, len(shells))
	for _, shell := range shells {
		entries = append(entries, map[string]any{"origin": shell.Origin, "scope": shell.Scope, "reader_route_template": shell.ReaderRouteTemplate})
	}
	tx.config["shell_origins"] = entries
}

func cockpitUnitOpen(service *Service, ctx context.Context, ingress Ingress) (openView, string) {
	registration, err := service.checkShell(ctx, ingress)
	Expect(err).NotTo(HaveOccurred())
	writer, err := service.auth.Authenticate(ctx, "")
	Expect(err).NotTo(HaveOccurred())
	view, rawToken, err := service.newDelivery(writer, Binding{LibraryID: testLibrary, VersionID: testVersion, DocumentID: "doc"},
		ingress.ParentOrigin, ingress.Remote, "", 0, nil, appauth.CockpitPrincipalRef(ctx), registration)
	Expect(err).NotTo(HaveOccurred())
	return view, rawToken
}

var _ = It("mints hash-indexed 256-bit capability tokens and never stores raw tokens in sessions", Label("unit"), func() {
	shell := appconfig.ShellOrigin{Origin: "http://127.0.0.1:17425", Scope: "local", ReaderRouteTemplate: "/reader/{version_id}"}
	service, _, ctx := cockpitUnitService(shell)
	binding := Ingress{ParentOrigin: shell.Origin, ShellScope: shell.Scope}
	opened, rawToken := cockpitUnitOpen(service, ctx, binding)
	Expect(rawToken).To(HaveLen(64))

	// Raw token is indexed by SHA-256 hash only and never stored in plain form.
	snap := service.snapshot(opened.ID)
	Expect(snap.secretHash).To(Equal(hashOf(rawToken)))
	Expect(snap.secretHash).NotTo(Equal(rawToken))

	// Valid capability authorizes; tampered token is rejected.
	authorized, err := service.AuthorizeCapability(ctx, false, rawToken)
	Expect(err).NotTo(HaveOccurred())
	Expect(authorized.ID).To(Equal(opened.ID))
	Expect(authorized.Shell.Origin).To(Equal(shell.Origin))

	// Retired Companion origins are refused at Open and Renew.
	for _, retired := range []string{CompanionUIOrigin, "http://localhost:9271", "wails://wails.localhost", "http://wails.localhost"} {
		_, err = service.OpenWithIngress(ctx, "", "00000000-0000-4000-8000-000000000091", testVersion, Ingress{ParentOrigin: retired, ShellScope: "local"})
		Expect(err).To(MatchError(&Error{Reason: ReasonHandoffOrigin}), retired)
		_, err = service.RenewWithIngress(ctx, "", testVersion, opened.ID, Ingress{ParentOrigin: retired, ShellScope: "local"})
		Expect(err).To(MatchError(&Error{Reason: ReasonHandoffOrigin}), retired)
	}

	_, err = service.AuthorizeCapability(ctx, false, strings.Repeat("0", 64))
	Expect(err).To(MatchError(&Error{Reason: ReasonDeniedDelivery}))
	// Published token cannot be used on draft /rd/ namespace.
	_, err = service.AuthorizeCapability(ctx, true, rawToken)
	Expect(err).To(MatchError(&Error{Reason: ReasonDeniedDelivery}))
})

var _ = It("fences only changed shell registrations and never revives a re-registered delivery", Label("unit"), func() {
	shell := appconfig.ShellOrigin{Origin: "http://127.0.0.1:17425", Scope: "local", ReaderRouteTemplate: "/reader/{version_id}"}
	other := appconfig.ShellOrigin{Origin: "http://127.0.0.1:17426", Scope: "local", ReaderRouteTemplate: "/reader/{version_id}"}
	service, tx, ctx := cockpitUnitService(shell)
	binding := Ingress{ParentOrigin: shell.Origin, ShellScope: shell.Scope}
	before, beforeToken := cockpitUnitOpen(service, ctx, binding)
	Expect(service.GuardDelivery(ctx, testVersion, before.ID)).To(Succeed())
	Expect(appconfig.AdvanceShellOriginGenerations(tx, []appconfig.ShellOrigin{shell}, []appconfig.ShellOrigin{other, shell})).To(Succeed())
	tx.setShells(other, shell)
	Expect(service.GuardDelivery(ctx, testVersion, before.ID)).To(Succeed())

	// No delivery request occurs between the removal and re-registration.
	Expect(appconfig.AdvanceShellOriginGenerations(tx, []appconfig.ShellOrigin{shell, other}, []appconfig.ShellOrigin{other})).To(Succeed())
	tx.setShells(other)
	Expect(appconfig.AdvanceShellOriginGenerations(tx, []appconfig.ShellOrigin{other}, []appconfig.ShellOrigin{other, shell})).To(Succeed())
	tx.setShells(other, shell)
	Expect(service.GuardDelivery(ctx, testVersion, before.ID)).To(MatchError(&Error{Reason: ReasonDeniedDelivery}))
	Expect(service.snapshot(before.ID).closed).To(BeTrue())
	_, err := service.AuthorizeCapability(ctx, false, beforeToken)
	Expect(err).To(MatchError(&Error{Reason: ReasonDeniedDelivery}))

	after, _ := cockpitUnitOpen(service, ctx, binding)
	Expect(service.GuardDelivery(ctx, testVersion, after.ID)).To(Succeed())
})

var _ = It("checks socket shell scope and allows Gul remote published and draft delivery independently of Haeryong remote_enabled", Label("unit"), func() {
	shell := appconfig.ShellOrigin{Origin: "https://fixture.test", Scope: "remote", ReaderRouteTemplate: "/reader/{version_id}"}
	service, tx, ctx := cockpitUnitService(shell)
	// Confirm network.remote_enabled is retired/absent (default) yet Gul remote published works.
	Expect(tx.config["network"].(map[string]any)).NotTo(HaveKey("remote_enabled"))

	ingress := Ingress{Remote: true, ParentOrigin: shell.Origin, ShellScope: shell.Scope}
	_, err := service.RenewWithIngress(ctx, "", testVersion, "unknown", Ingress{ParentOrigin: shell.Origin, ShellScope: "local"})
	Expect(err).To(MatchError(&Error{Reason: ReasonShellScope}))
	_, err = service.RenewWithIngress(ctx, "", testVersion, "unknown", Ingress{ParentOrigin: "https://another.test", ShellScope: "remote"})
	Expect(err).To(MatchError(&Error{Reason: ReasonShellUnregistered}))
	_, err = service.RenewWithIngress(ctx, "", testVersion, "unknown", ingress)
	Expect(err).To(MatchError(&Error{Reason: ReasonUnknownSession}))

	opened, _ := cockpitUnitOpen(service, ctx, ingress)
	// Gul remote published delivery succeeds with network.remote_enabled == false and zero renderer_mappings.
	Expect(service.GuardDelivery(ctx, testVersion, opened.ID)).To(Succeed())
	renewed, err := service.RenewWithIngress(ctx, "", testVersion, opened.ID, ingress)
	Expect(err).NotTo(HaveOccurred())
	Expect(renewed.Status).To(Equal(200))
	var renewBody map[string]any
	Expect(json.Unmarshal(renewed.Body, &renewBody)).To(Succeed())
	Expect(renewBody["session_id"]).To(Equal(opened.ID))
	Expect(renewBody["expires_at"]).NotTo(BeEmpty())
	Expect(renewBody).NotTo(HaveKey("content_base_url"))

	// Removing shell registration revokes active Gul remote delivery immediately.
	tx.setShells()
	_, err = service.RenewWithIngress(ctx, "", testVersion, opened.ID, ingress)
	Expect(err).To(MatchError(&Error{Reason: ReasonShellUnregistered}))

	// Gul remote draft render open/renew/close succeed with a registered remote shell independently of remote_enabled.
	tx.setShells(shell)
	draft := domain.Draft{
		ID:                "00000000-0000-4000-8000-000000000010",
		ProjectID:         "00000000-0000-4000-8000-000000000020",
		ProposedVersionID: "00000000-0000-4000-8000-000000000030",
		ContentSetID:      testSet,
		PayloadSHA:        strings.Repeat("a", 64),
		State:             "ready",
		Intent:            "draft",
		Revision:          1,
		CreatedAt:         "2026-12-17T00:00:00Z",
		UpdatedAt:         "2026-12-17T00:00:00Z",
	}
	tx.drafts[draft.ID] = draft
	draftETag := domain.DraftValidator(draft)
	draftOpenResp, err := service.OpenDraftWithIngress(ctx, "", "00000000-0000-4000-8000-000000000099", draft.ID, "index.html", draftETag, ingress)
	Expect(err).NotTo(HaveOccurred())
	Expect(draftOpenResp.Status).To(Equal(201))
	var draftOpenBody map[string]any
	Expect(json.Unmarshal(draftOpenResp.Body, &draftOpenBody)).To(Succeed())
	Expect(draftOpenBody["content_base_url"]).To(HavePrefix("/rd/"))
	Expect(draftOpenBody).NotTo(HaveKey("render_origin"))
	draftSessionID, _ := draftOpenBody["session_id"].(string)
	Expect(draftSessionID).NotTo(BeEmpty())

	draftRenewResp, err := service.RenewDraftWithIngress(ctx, "", draft.ID, draftSessionID, ingress)
	Expect(err).NotTo(HaveOccurred())
	Expect(draftRenewResp.Status).To(Equal(200))

	draftCloseResp, err := service.CloseDraftWithIngress(ctx, "", draft.ID, draftSessionID, ingress)
	Expect(err).NotTo(HaveOccurred())
	Expect(draftCloseResp.Status).To(Equal(204))
})

var _ = It("projects single-port ContentOrigins without touching renderer_pool or origin-state ledger", Label("unit"), func() {
	shell := appconfig.ShellOrigin{Origin: "https://shell.fixture.test", Scope: "remote", ReaderRouteTemplate: "/reader/{version_id}"}
	service, _, ctx := cockpitUnitService(shell)

	got, bindings, err := ContentOrigins(ctx, service.store, nil, "http://127.0.0.1:9270")
	Expect(err).NotTo(HaveOccurred())
	Expect(got).To(Equal([]string{"http://127.0.0.1:9270"}))
	Expect(bindings.Local).To(Equal([]string{"http://127.0.0.1:9270"}))
	Expect(bindings.Upstream).To(BeEmpty())
	Expect(bindings.Remote).To(BeEmpty())

	// Default listener port projection when runtimeEndpoint is omitted.
	gotDefault, bindingsDefault, err := ContentOrigins(ctx, service.store, nil, "")
	Expect(err).NotTo(HaveOccurred())
	Expect(gotDefault).To(Equal([]string{"http://127.0.0.1:9270"}))
	Expect(bindingsDefault.Local).To(Equal([]string{"http://127.0.0.1:9270"}))
})
