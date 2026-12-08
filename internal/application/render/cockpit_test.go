package render

import (
	"context"
	"encoding/json"
	"io/fs"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/origins"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

var _ = It("fences earlier and later principal opens for a full 35-minute window", Label("unit"), func() {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	service := &Service{
		opts:     Options{Now: func() time.Time { return now }, Lease: 30 * time.Minute, HandoffTTL: 2 * time.Minute, PrincipalEnds: &PrincipalEnds{}},
		sessions: map[string]*delivery{},
	}
	first, cancel := context.WithCancel(context.Background())
	defer cancel()
	service.sessions["a"] = &delivery{principalRef: "a", offer: &handoff{}, cancel: cancel}
	service.sessions["b"] = &delivery{principalRef: "b", offer: &handoff{}}
	service.endPrincipal("a")
	Expect(first.Err()).To(MatchError(context.Canceled))
	Expect(service.sessions["a"].offer.used).To(BeTrue())
	Expect(service.sessions["b"].closed).To(BeFalse())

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

var _ = It("replaces stale or same-owner cookie slots and fences a live different owner", Label("unit"), func() {
	now := time.Now()
	shell := appconfig.ShellOrigin{Origin: "http://127.0.0.1:17425", Scope: "local"}
	other := appconfig.ShellOrigin{Origin: "http://127.0.0.1:17426", Scope: "local"}
	lease := now.Add(time.Minute)
	makeDelivery := func(id, name, ref string, shell appconfig.ShellOrigin, until time.Time) *delivery {
		return &delivery{ID: id, cookieName: name, secretHash: hashOf("valid"), principalRef: ref,
			shell: shellRegistration{ShellOrigin: shell}, deliveryOrigin: "http://127.0.0.1:9281", LeaseExpires: until}
	}
	service := &Service{
		opts: Options{Now: func() time.Time { return now }},
		sessions: map[string]*delivery{
			"a": makeDelivery("a", "cookieA", "principalA", shell, lease),
			"b": makeDelivery("b", "cookieB", "principalB", other, lease),
			"c": makeDelivery("c", "cookieC", "principalC", shell, now),
		},
	}
	fresh := service.sessions["a"].copy()
	slotA := CookieSlot{"cookieA", "a.valid"}
	slotB := CookieSlot{"cookieB", "b.valid"}
	slotC := CookieSlot{"cookieC", "c.valid"}
	Expect(fresh.live(lease)).To(BeFalse())
	_, err := service.replaceableSlots(fresh, []CookieSlot{slotB})
	Expect(err).To(MatchError(ContainSubstring(ReasonCookieSlot)))
	evicted, err := service.replaceableSlots(fresh, []CookieSlot{slotA, slotC})
	Expect(err).NotTo(HaveOccurred())
	Expect(evicted).To(Equal([]string{"cookieA", "cookieC"}))
	service.sessions["b"].end()
	evicted, err = service.replaceableSlots(fresh, []CookieSlot{slotB})
	Expect(err).NotTo(HaveOccurred())
	Expect(evicted).To(Equal([]string{"cookieB"}))
	evicted, err = service.replaceableSlots(fresh, []CookieSlot{{"cookieB", "b.invalid"}, {"cookieD", "malformed"}, {"cookieE", "unknown.valid"}})
	Expect(err).NotTo(HaveOccurred())
	Expect(evicted).To(Equal([]string{"cookieB", "cookieD", "cookieE"}))
})

const (
	testLibrary = "00000000-0000-4000-8000-000000000001"
	testVersion = "00000000-0000-4000-8000-000000000002"
	testSet     = "00000000-0000-4000-8000-000000000003"
)

type cockpitTx struct {
	app.WriteTx
	config  map[string]any
	rows    map[string]domain.Resource
	mutated []struct{ kind, id, event string }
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

type memOriginsFS struct {
	fs    *memfs.MemFS
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func newMemOriginsFS() *memOriginsFS {
	return &memOriginsFS{
		fs:    memfs.New(),
		locks: map[string]*sync.Mutex{},
	}
}

func (m *memOriginsFS) Lstat(name string) (fs.FileInfo, error)     { return m.fs.Lstat(name) }
func (m *memOriginsFS) ReadFile(name string) ([]byte, error)       { return m.fs.ReadFile(name) }
func (m *memOriginsFS) ReadDir(name string) ([]fs.DirEntry, error) { return m.fs.ReadDir(name) }
func (m *memOriginsFS) Remove(name string) error                   { return m.fs.Remove(name) }
func (m *memOriginsFS) Rename(oldpath, newpath string) error       { return m.fs.Rename(oldpath, newpath) }
func (m *memOriginsFS) Mkdir(name string, perm fs.FileMode) error  { return m.fs.Mkdir(name, perm) }
func (m *memOriginsFS) OpenFile(name string, flag int, perm fs.FileMode) (origins.File, error) {
	return m.fs.OpenFile(name, flag, perm)
}
func (m *memOriginsFS) SyncDir(dir string) error {
	f, err := m.fs.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func (m *memOriginsFS) Lock(file origins.File) (func(), error) {
	named, ok := file.(interface{ Name() string })
	if !ok {
		return nil, &origins.Error{Reason: origins.ReasonPrivatePath}
	}
	key := named.Name()
	m.mu.Lock()
	l, exists := m.locks[key]
	if !exists {
		l = &sync.Mutex{}
		m.locks[key] = l
	}
	m.mu.Unlock()
	l.Lock()
	return l.Unlock, nil
}

func cockpitUnitService(shell appconfig.ShellOrigin) (*Service, *cockpitTx, context.Context) {
	tx := &cockpitTx{config: map[string]any{}, rows: map[string]domain.Resource{}}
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
	mfs := newMemOriginsFS()
	Expect(mfs.fs.MkdirAll("/mem/app", 0o700)).To(Succeed())
	service, err := New(store, auth, nil, Options{Ledger: origins.NewManagerWithFS("/mem/app", origins.Faults{}, mfs)})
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

func cockpitUnitOpen(service *Service, ctx context.Context, ingress Ingress, origin, upstream string) openView {
	registration, err := service.checkShell(ctx, ingress)
	Expect(err).NotTo(HaveOccurred())
	writer, err := service.auth.Authenticate(ctx, "")
	Expect(err).NotTo(HaveOccurred())
	view, err := service.newDelivery(writer, Binding{VersionID: testVersion, DocumentID: "doc", Origin: upstream},
		origin, ingress.ParentOrigin, upstream, ingress.Remote, "", 0, nil, appauth.CockpitPrincipalRef(ctx), registration)
	Expect(err).NotTo(HaveOccurred())
	return view
}

var _ = It("redeems an authorized handoff with cookies left by a previous daemon", Label("unit"), func() {
	shell := appconfig.ShellOrigin{Origin: "http://127.0.0.1:17425", Scope: "local", ReaderRouteTemplate: "/reader/{version_id}"}
	service, _, ctx := cockpitUnitService(shell)
	binding := Ingress{ParentOrigin: shell.Origin, ShellScope: shell.Scope}
	origin := origins.Origin(9281)
	opened := cockpitUnitOpen(service, ctx, binding, origin, origin)
	cookie := ExternalCookiePrefix(testVersion, origin) + "previous-daemon"
	delivered, evicted, err := service.ConsumeBrowserHandoff(ctx, testVersion, origin, opened.OfferValue, shell.Origin, false, []CookieSlot{
		{Name: cookie, Value: "previous-daemon.valid"}, {Name: cookie + "-malformed", Value: "bad-value"},
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(delivered.ID).To(Equal(opened.ID))
	Expect(evicted).To(Equal([]string{cookie, cookie + "-malformed"}))
})

var _ = It("replaces a stale external slot for a removed shell before its old lease expires", Label("unit"), func() {
	former := appconfig.ShellOrigin{Origin: "http://127.0.0.1:17425", Scope: "local", ReaderRouteTemplate: "/reader/{version_id}"}
	current := appconfig.ShellOrigin{Origin: "http://127.0.0.1:17426", Scope: "local", ReaderRouteTemplate: "/reader/{version_id}"}
	service, tx, ctx := cockpitUnitService(former)
	origin := origins.Origin(9281)
	old := cockpitUnitOpen(service, ctx, Ingress{ParentOrigin: former.Origin, ShellScope: former.Scope}, origin, origin)
	_, _, err := service.ConsumeBrowserHandoff(ctx, testVersion, origin, old.OfferValue, former.Origin, false, nil)
	Expect(err).NotTo(HaveOccurred())
	name, value, ok := service.Cookie(old.ID)
	Expect(ok).To(BeTrue())
	Expect(appconfig.AdvanceShellOriginGenerations(tx, []appconfig.ShellOrigin{former}, []appconfig.ShellOrigin{current})).To(Succeed())
	tx.setShells(current)
	next := cockpitUnitOpen(service, ctx, Ingress{ParentOrigin: current.Origin, ShellScope: current.Scope}, origin, origin)
	delivered, evicted, err := service.ConsumeBrowserHandoff(ctx, testVersion, origin, next.OfferValue, current.Origin, false, []CookieSlot{{Name: name, Value: value}})
	Expect(err).NotTo(HaveOccurred())
	Expect(delivered.ID).To(Equal(next.ID))
	Expect(evicted).To(Equal([]string{name}))
	Expect(service.snapshot(old.ID).closed).To(BeTrue())
})

var _ = It("fences only changed shell registrations and never revives a re-registered delivery", Label("unit"), func() {
	shell := appconfig.ShellOrigin{Origin: "http://127.0.0.1:17425", Scope: "local", ReaderRouteTemplate: "/reader/{version_id}"}
	other := appconfig.ShellOrigin{Origin: "http://127.0.0.1:17426", Scope: "local", ReaderRouteTemplate: "/reader/{version_id}"}
	service, tx, ctx := cockpitUnitService(shell)
	binding := Ingress{ParentOrigin: shell.Origin, ShellScope: shell.Scope}
	origin := origins.Origin(9281)
	before := cockpitUnitOpen(service, ctx, binding, origin, origin)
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
	after := cockpitUnitOpen(service, ctx, binding, origin, origin)
	Expect(service.GuardDelivery(ctx, testVersion, after.ID)).To(Succeed())
})

var _ = It("checks the current socket shell before ownership and preserves remote route refusal on Renew", Label("unit"), func() {
	shell := appconfig.ShellOrigin{Origin: "https://fixture.test", Scope: "remote", ReaderRouteTemplate: "/reader/{version_id}"}
	service, tx, ctx := cockpitUnitService(shell)
	ingress := Ingress{Remote: true, ParentOrigin: shell.Origin, ShellScope: shell.Scope}
	_, err := service.RenewWithIngress(ctx, "", testVersion, "unknown", Ingress{ParentOrigin: shell.Origin, ShellScope: "local"})
	Expect(err).To(MatchError(&Error{Reason: ReasonShellScope}))
	_, err = service.RenewWithIngress(ctx, "", testVersion, "unknown", Ingress{ParentOrigin: "https://another.test", ShellScope: "remote"})
	Expect(err).To(MatchError(&Error{Reason: ReasonShellUnregistered}))
	_, err = service.RenewWithIngress(ctx, "", testVersion, "unknown", ingress)
	Expect(err).To(MatchError(&Error{Reason: ReasonUnknownSession}))

	origin, upstream := "https://fixture.test:17427", origins.Origin(17427)
	opened := cockpitUnitOpen(service, ctx, ingress, origin, upstream)
	tx.setShells()
	_, err = service.RenewWithIngress(ctx, "", testVersion, opened.ID, ingress)
	Expect(err).To(MatchError(&Error{Reason: ReasonShellUnregistered}))
	tx.setShells(shell)

	// Simulate a current mapping removal while the handler still exists.
	network := tx.config["network"].(map[string]any)
	network["renderer_mappings"] = []any{map[string]any{
		"version_id": testVersion, "origin": origin, "upstream": upstream, "reassignable": false,
	}}
	reopen := cockpitUnitOpen(service, ctx, ingress, origin, upstream)
	Expect(service.GuardDelivery(ctx, testVersion, reopen.ID)).To(Succeed())
	network["renderer_mappings"] = []any{}
	_, err = service.RenewWithIngress(ctx, "", testVersion, reopen.ID, ingress)
	Expect(err).To(MatchError(&Error{Reason: ReasonRemoteIngress}))
	Expect(service.snapshot(reopen.ID).closed).To(BeTrue())
	Expect(service.GuardDelivery(ctx, testVersion, reopen.ID)).To(MatchError(&Error{Reason: ReasonDeniedDelivery}))
})

var _ = It("omits a mismatched sticky upstream from Describe and refuses it before remote reservation", Label("unit"), func() {
	shell := appconfig.ShellOrigin{Origin: "https://fixture.test", Scope: "remote", ReaderRouteTemplate: "/reader/{version_id}"}
	service, tx, ctx := cockpitUnitService(shell)
	reservation := origins.Reservation{LibraryID: testLibrary, VersionID: testVersion, ContentSetID: testSet, PayloadSHA256: strings.Repeat("a", 64)}
	record, err := service.ledger.Reserve(reservation, origins.Pool{BasePort: 9281, Count: 8}, nil)
	Expect(err).NotTo(HaveOccurred())
	network := tx.config["network"].(map[string]any)
	const remote = "https://fixture.test:17427"
	wrong := origins.Origin(17428)
	mapping := map[string]any{"version_id": testVersion, "origin": remote, "upstream": wrong, "reassignable": false}
	network["renderer_mappings"] = []any{mapping}
	got, bindings, err := ContentOrigins(ctx, service.store, service.ledger.Records, "")
	Expect(err).NotTo(HaveOccurred())
	Expect(got).To(ContainElement(origins.Origin(record.Port)))
	Expect(got).NotTo(ContainElement(remote))
	Expect(got).NotTo(ContainElement(wrong))
	Expect(bindings.Upstream).To(BeEmpty())
	Expect(bindings.Remote).To(BeEmpty())
	current := appconfig.RendererMappings(tx.config)[0]
	Expect(service.verifyMappedOwnership(tx, current)).To(MatchError(&Error{Reason: ReasonRemoteIngress}))
	mapping["upstream"] = origins.Origin(record.Port)
	current = appconfig.RendererMappings(tx.config)[0]
	Expect(service.verifyMappedOwnership(tx, current)).To(Succeed())
})

var _ = It("T-016-07 projects active local upstream and remote ContentOrigins bindings and emits renderer_origin_binding on change", Label("unit"), func() {
	shell := appconfig.ShellOrigin{Origin: "https://shell.fixture.test", Scope: "remote", ReaderRouteTemplate: "/reader/{version_id}"}
	service, tx, ctx := cockpitUnitService(shell)
	reservation := origins.Reservation{LibraryID: testLibrary, VersionID: testVersion, ContentSetID: testSet, PayloadSHA256: strings.Repeat("a", 64)}
	record, err := service.ledger.Reserve(reservation, origins.Pool{BasePort: 9281, Count: 2}, nil)
	Expect(err).NotTo(HaveOccurred())
	stickyUpstream := origins.Origin(record.Port)

	const remoteOrigin = "https://fixture.test:17427"
	const otherVersion = "00000000-0000-4000-8000-000000000099"
	otherReservation := origins.Reservation{LibraryID: testLibrary, VersionID: otherVersion, ContentSetID: testSet, PayloadSHA256: strings.Repeat("a", 64)}
	_, err = service.ledger.Reserve(otherReservation, origins.Pool{BasePort: 9281, Count: 2}, nil)
	Expect(err).NotTo(HaveOccurred())
	network := tx.config["network"].(map[string]any)
	network["remote_enabled"] = true
	network["external_base_url"] = "https://haeryong.fixture.test"
	network["allowed_origins"] = []any{"http://127.0.0.1:9270", "https://haeryong.fixture.test"}
	network["renderer_pool"] = map[string]any{"base_port": 9285, "count": 2}
	network["renderer_mappings"] = []any{
		map[string]any{"version_id": testVersion, "origin": remoteOrigin, "upstream": stickyUpstream, "reassignable": false},
		map[string]any{"version_id": otherVersion, "origin": "https://fixture.test:17429", "upstream": origins.Origin(17429), "reassignable": false},
	}

	got, bindings, err := ContentOrigins(ctx, service.store, service.ledger.Records, "")
	Expect(err).NotTo(HaveOccurred())
	Expect(bindings.Local).To(ContainElement(stickyUpstream))
	Expect(bindings.Upstream).To(Equal([]OriginBinding{{VersionID: testVersion, Origin: stickyUpstream}}))
	Expect(bindings.Remote).To(Equal([]OriginBinding{{VersionID: testVersion, Origin: remoteOrigin}}))
	Expect(got).To(ContainElements(stickyUpstream, remoteOrigin))
	Expect(got).NotTo(ContainElement("https://fixture.test:17429"))

	// Publishing a binding change emits resource.invalidated for renderer_origin_binding once per distinct record.
	Expect(publishContentOrigin(tx, record)).To(Succeed())
	Expect(tx.mutated).To(HaveLen(1))
	Expect(tx.mutated[0]).To(Equal(struct{ kind, id, event string }{
		kind: "renderer_origin_binding", id: testVersion, event: "resource.invalidated",
	}))
	Expect(publishContentOrigin(tx, record)).To(Succeed())
	Expect(tx.mutated).To(HaveLen(1), "unchanged binding must not emit duplicate invalidation")

	changed := record
	changed.ExternalOrigins = append(changed.ExternalOrigins, remoteOrigin)
	Expect(publishContentOrigin(tx, changed)).To(Succeed())
	Expect(tx.mutated).To(HaveLen(2))
	Expect(tx.mutated[1]).To(Equal(struct{ kind, id, event string }{
		kind: "renderer_origin_binding", id: testVersion, event: "resource.invalidated",
	}))
})
