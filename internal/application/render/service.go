// Package render owns renderer-origin delivery sessions, the lazily bound
// loopback listeners behind origins reserved through the per-user origins
// ledger, and verified version-content serving for those origins. It has no
// HTTP surface of its own: trusted-host routes live in adapters/http/v1 and
// the per-origin server is supplied by product wiring through Options.
//
// Locking discipline: render.mu guards only the in-memory session and
// listener maps and is never held across a store transaction; store
// transactions never call back into the mutex from another goroutine's
// renewal path. All cross-boundary reads use immutable snapshots.
//
// Current-authority discipline: every protected delivery read and the
// handoff recheck the remembered authority (owner session or scoped
// credential) plus the exact version's current lifecycle/anchors through
// auth.DeliveryAuthorityCurrent. Any definitive denial terminates the
// session permanently: an expired lease is not an explicit close, and a
// restored document never resurrects a delivery a lifecycle event ended.
package render

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/origins"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

// RendererVersion identifies the loader derivative family: a derivative is
// keyed by immutable content digest, exact page path and this version.
const RendererVersion = "haeryong-loader-v3"

// Fixed local native companion UI origin shared by the companion binary and
// the local renderer handoff boundary.
const (
	CompanionUIPort   = "9271"
	CompanionUIOrigin = "http://127.0.0.1:" + CompanionUIPort
)

// Ingress describes the trusted management endpoint context that initiated a
// render control operation.
type Ingress struct {
	Remote       bool
	ParentOrigin string
	ShellScope   string
}

// Binding is the immutable version identity one renderer origin serves.
type Binding struct {
	LibraryID     string
	VersionID     string
	DocumentID    string
	ContentSetID  string
	PayloadSHA256 string
	Origin        string
	DraftID       string
	DraftRevision int64
}

// Server serves one renderer origin; product wiring supplies the HTTP
// implementation so this package stays free of net/http.
type Server interface {
	Serve(net.Listener) error
}

// RemoteEndpointServer is implemented by renderer HTTP servers that support
// activating a validated private HTTPS renderer origin and its trusted
// management parent origin.
type RemoteEndpointServer interface {
	SetRemoteEndpoint(origin, parent string)
}

const (
	defaultLease      = 30 * time.Minute
	defaultHandoffTTL = 2 * time.Minute
)

// Options carries the internal constructor dependencies. AppStateDir is the
// per-user Haeryong base for the origin ledger; empty resolves the fixed
// production account base. NewServer builds the per-origin server.
type Options struct {
	AppStateDir      string
	Ledger           *origins.Manager
	Listen           func(network, address string) (net.Listener, error)
	NewServer        func(origin string, binding Binding) Server
	Now              func() time.Time
	Lease            time.Duration
	HandoffTTL       time.Duration
	ManagementOrigin func() string
	PrincipalEnds    *PrincipalEnds
}

// Typed renderer conditions surfaced as honest reasons, never 500s.
type Error struct{ Reason string }

func (e *Error) Error() string { return "renderer: " + e.Reason }

const (
	ReasonUnsupportedAccount = "renderer_unavailable_account"
	ReasonRemoteIngress      = "renderer_remote_ingress"
	ReasonBindingMismatch    = "renderer_binding_mismatch"
	ReasonBindConflict       = "renderer_bind_conflict"
	ReasonExhausted          = "renderer_pool_exhausted"
	ReasonLedgerClosed       = "renderer_ledger_closed"
	ReasonUnknownSession     = "render_session_not_found"
	ReasonClosedSession      = "render_session_closed"
	ReasonStaleSession       = "render_session_stale"
	ReasonDeniedDelivery     = "delivery_denied"
	ReasonTransientOwner     = "owner_check_retryable"
)

type handoff struct {
	secretHash string
	value      string
	ExpiresAt  time.Time
	used       bool
	consuming  bool
}

type delivery struct {
	principalRef    string
	shell           shellRegistration
	lifetime        context.Context
	cancel          context.CancelFunc
	ID              string
	cookieName      string
	cookieValue     string
	secretHash      string
	Binding         Binding
	deliveryOrigin  string
	parentOrigin    string
	upstreamOrigin  string
	remote          bool
	OwnerSession    string
	authorityKind   string
	authorityID     string
	PrincipalID     string
	Generation      string
	TrashGeneration int64
	DraftLifecycle  map[string]int64
	LeaseExpires    time.Time
	closed          bool
	offer           *handoff
}

// snapshot is the immutable copy every cross-boundary read uses.
type snapshot struct {
	principalRef    string
	shell           shellRegistration
	lifetime        context.Context
	ID              string
	cookieName      string
	cookieValue     string
	secretHash      string
	binding         Binding
	deliveryOrigin  string
	parentOrigin    string
	upstreamOrigin  string
	remote          bool
	ownerSession    string
	authorityKind   string
	authorityID     string
	principalID     string
	generation      string
	trashGeneration int64
	draftLifecycle  map[string]int64
	leaseExpires    time.Time
	closed          bool
}

func (d *delivery) copy() snapshot {
	deliveryOrigin := d.deliveryOrigin
	if deliveryOrigin == "" {
		deliveryOrigin = d.Binding.Origin
	}
	return snapshot{
		principalRef:    d.principalRef,
		shell:           d.shell,
		lifetime:        d.lifetime,
		ID:              d.ID,
		cookieName:      d.cookieName,
		cookieValue:     d.cookieValue,
		secretHash:      d.secretHash,
		binding:         d.Binding,
		deliveryOrigin:  deliveryOrigin,
		parentOrigin:    d.parentOrigin,
		upstreamOrigin:  d.upstreamOrigin,
		remote:          d.remote,
		ownerSession:    d.OwnerSession,
		authorityKind:   d.authorityKind,
		authorityID:     d.authorityID,
		principalID:     d.PrincipalID,
		generation:      d.Generation,
		leaseExpires:    d.LeaseExpires,
		closed:          d.closed,
		trashGeneration: d.TrashGeneration,
		draftLifecycle:  d.DraftLifecycle,
	}
}

// Service is lazily constructed by product wiring on the first render use so
// ordinary daemon operation never touches per-user origin state.
type Service struct {
	store app.Store
	auth  *appauth.Service
	bytes byteReader
	opts  Options

	ledger *origins.Manager

	mu           sync.Mutex
	sessions     map[string]*delivery
	listeners    map[string]net.Listener
	servers      map[string]Server
	stopped      bool
	shutdownDone chan struct{}
	shutdownErr  error
}

type byteReader interface {
	Read(context.Context, domain.Object, domain.Pin, func(io.ReadSeeker) error) error
}

func randomToken() (string, string) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	value := hex.EncodeToString(raw)
	digest := sha256.Sum256([]byte(value))
	return value, hex.EncodeToString(digest[:])
}

func hashOf(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

// New constructs the renderer service. The ledger manager binds to the
// injected app-state base (focused checks) or the fixed production account
// base; nothing is created until the first render-session open.
func New(store app.Store, auth *appauth.Service, bytes byteReader, opts Options) (*Service, error) {
	ledger := opts.Ledger
	if ledger == nil {
		base := opts.AppStateDir
		if base == "" {
			resolved, err := origins.ProdBase(origins.AccountHome)
			if err != nil {
				return nil, &Error{Reason: ReasonUnsupportedAccount}
			}
			base = resolved
		}
		ledger = origins.NewManager(base, origins.Faults{})
	}
	if opts.Listen == nil {
		opts.Listen = net.Listen
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return time.Now().UTC() }
	}
	if opts.Lease <= 0 {
		opts.Lease = defaultLease
	}
	if opts.HandoffTTL <= 0 {
		opts.HandoffTTL = defaultHandoffTTL
	}
	if opts.PrincipalEnds == nil {
		opts.PrincipalEnds = &PrincipalEnds{}
	}
	return &Service{store: store, auth: auth, bytes: bytes, opts: opts, ledger: ledger, sessions: map[string]*delivery{}, listeners: map[string]net.Listener{}, servers: map[string]Server{}}, nil
}

// ManagementOrigin returns the configured local management origin when known.
func (s *Service) ManagementOrigin() string {
	if s == nil || s.opts.ManagementOrigin == nil {
		return ""
	}
	return s.opts.ManagementOrigin()
}

type remoteOpenAuthority struct {
	base          app.Authority
	service       *Service
	versionID     string
	parentOrigin  string
	wantOrigin    string
	wantUpstream  string
	externalShell bool
}

func (a remoteOpenAuthority) Authorize(ctx context.Context, request domain.Request) error {
	return a.base.Authorize(ctx, request)
}

func (a remoteOpenAuthority) AuthorizeWrite(ctx context.Context, tx app.WriteTx, request domain.Request) error {
	if err := a.base.AuthorizeWrite(ctx, tx, request); err != nil {
		return err
	}
	_, err := a.service.verifyRemoteRouteTx(tx, a.versionID, a.parentOrigin, a.wantOrigin, a.wantUpstream, a.externalShell)
	return err
}

func (a remoteOpenAuthority) Filter(ctx context.Context, request domain.Request, response domain.Response) (domain.Response, error) {
	out, err := a.base.Filter(ctx, request, response)
	if err != nil {
		return out, err
	}
	if err := a.service.store.Write(ctx, func(tx app.WriteTx) error {
		_, err := a.service.verifyRemoteRouteTx(tx, a.versionID, a.parentOrigin, a.wantOrigin, a.wantUpstream, a.externalShell)
		return err
	}); err != nil {
		return domain.Response{}, err
	}
	return out, nil
}

func sameExternalOrigin(left, right string) bool {
	l, lErr := origins.CanonicalExternalOrigin(left)
	r, rErr := origins.CanonicalExternalOrigin(right)
	return lErr == nil && rErr == nil && l == r
}

func sameDeliveryOrigin(left, right string) bool {
	if left == right && left != "" {
		return true
	}
	return sameExternalOrigin(left, right)
}

func (s *Service) verifyRemoteRouteTx(tx app.WriteTx, versionID, parentOrigin, wantOrigin, wantUpstream string, externalShell bool) (appconfig.RendererMapping, error) {
	if parentOrigin == "" {
		return appconfig.RendererMapping{}, &Error{Reason: ReasonRemoteIngress}
	}
	configuration, err := tx.Configuration()
	if err != nil {
		return appconfig.RendererMapping{}, err
	}
	value, err := appconfig.Decode(strings.NewReader(string(configuration.Value)), "json")
	if err != nil {
		return appconfig.RendererMapping{}, err
	}
	network, _ := value["network"].(map[string]any)
	if !externalShell && (network == nil || network["remote_enabled"] != true) {
		return appconfig.RendererMapping{}, &Error{Reason: ReasonRemoteIngress}
	}
	external, _ := network["external_base_url"].(string)
	if !externalShell && (external == "" || !sameExternalOrigin(external, parentOrigin)) {
		return appconfig.RendererMapping{}, &Error{Reason: ReasonRemoteIngress}
	}
	localOrigin := s.ManagementOrigin()
	if localOrigin == "" {
		if listener, ok := network["listener"].(map[string]any); ok {
			localOrigin = "http://" + fmt.Sprint(listener["bind"]) + ":" + fmt.Sprint(listener["port"])
		}
	}
	for _, mapping := range appconfig.RendererMappings(value) {
		if mapping.VersionID != versionID {
			continue
		}
		if appconfig.PrivateRendererMappingReason(parentOrigin, mapping, localOrigin) != "" {
			return appconfig.RendererMapping{}, &Error{Reason: ReasonRemoteIngress}
		}
		if wantOrigin != "" && !sameExternalOrigin(mapping.Origin, wantOrigin) {
			return appconfig.RendererMapping{}, &Error{Reason: ReasonRemoteIngress}
		}
		if wantUpstream != "" && mapping.Upstream != wantUpstream {
			return appconfig.RendererMapping{}, &Error{Reason: ReasonRemoteIngress}
		}
		return mapping, nil
	}
	return appconfig.RendererMapping{}, &Error{Reason: ReasonRemoteIngress}
}

// verifyMappedOwnership is read-only. Reserve repeats the same ownership
// check under the publication lock, covering a concurrent ledger update.
func (s *Service) verifyMappedOwnership(tx app.WriteTx, mapping appconfig.RendererMapping) error {
	library, err := tx.Library()
	if err != nil {
		return err
	}
	rows, err := s.ledger.Records()
	if err != nil {
		return mapLedgerError(err)
	}
	alias, err := origins.CanonicalExternalOrigin(mapping.Origin)
	if err != nil {
		return &Error{Reason: ReasonRemoteIngress}
	}
	upstream, err := url.Parse(mapping.Upstream)
	if err != nil {
		return &Error{Reason: ReasonRemoteIngress}
	}
	port, err := strconv.Atoi(upstream.Port())
	if err != nil || !origins.MappingAvailable(rows, library.ID, mapping.VersionID, port, alias) {
		return &Error{Reason: ReasonRemoteIngress}
	}
	return nil
}

// Open performs the durable K render-session open: it authorizes the exact
// version, checks the per-library ledger binding marker, reserves or reuses
// the sticky origin of the exact immutable tuple, binds the lazy loopback
// listener and returns the delivery session with a one-use handoff secret.
// A completed receipt replays its original response verbatim after restart:
// the old handoff is inactive and the host opens a new session under a new
// key once the original outcome is known; nothing here revives old state.
func (s *Service) Open(ctx context.Context, token, key, versionID string) (domain.Response, error) {
	return s.OpenWithIngress(ctx, token, key, versionID, Ingress{})
}

// OpenWithIngress performs a render-session open under the trusted ingress
// context supplied by product wiring.
func (s *Service) OpenWithIngress(ctx context.Context, token, key, versionID string, ingress Ingress) (domain.Response, error) {
	return s.open(ctx, token, key, versionID, ingress, nil)
}

func (s *Service) open(ctx context.Context, token, key, versionID string, ingress Ingress, candidate *draftSelection) (domain.Response, error) {
	if !validOperationKey(key) {
		return domain.Response{}, sec.ErrInvalid
	}
	ref := appauth.CockpitPrincipalRef(ctx)
	externalShell := appauth.IsCockpit(ctx)
	var shell shellRegistration
	if externalShell {
		if ref == "" || ingress.ShellScope == "" {
			return domain.Response{}, sec.ErrInvalid
		}
		lock := s.opts.PrincipalEnds.principalLock(ref)
		lock.Lock()
		defer lock.Unlock()
		if err := s.admitPrincipal(ref); err != nil {
			return domain.Response{}, err
		}
		var err error
		shell, err = s.checkShell(ctx, ingress)
		if err != nil {
			return domain.Response{}, err
		}
	}
	actor, err := s.auth.Authenticate(ctx, token)
	if err != nil {
		return domain.Response{}, err
	}
	preconditions := map[string]string{}
	target := "/api/v1/versions/" + versionID + "/render-sessions"
	var requestBody []byte
	if candidate != nil {
		target = "/api/v1/drafts/" + candidate.ID + "/render-sessions"
		preconditions["if-match"] = candidate.ETag
		requestBody, _ = json.Marshal(map[string]string{"page_path": candidate.Page})
	}
	authority := s.auth.Authority(token)
	if ingress.Remote {
		var preMapping appconfig.RendererMapping
		if err := s.store.Write(ctx, func(tx app.WriteTx) error {
			writer, err := s.auth.AuthenticateWrite(ctx, tx, token)
			if err != nil {
				return err
			}
			if err := s.auth.Authority(token).AuthorizeWrite(ctx, tx, domain.Request{
				Key:    domain.OperationKey{PrincipalID: writer.PrincipalID, OperationID: key},
				Method: "POST",
				Target: target, Body: requestBody,
			}); err != nil {
				return err
			}
			if _, _, err := renderTarget(tx, versionID, candidate); err != nil {
				return err
			}
			var routeErr error
			preMapping, routeErr = s.verifyRemoteRouteTx(tx, versionID, ingress.ParentOrigin, "", "", externalShell)
			if routeErr != nil {
				return routeErr
			}
			return s.verifyMappedOwnership(tx, preMapping)
		}); err != nil {
			return domain.Response{}, err
		}
		canonicalParent, err := origins.CanonicalExternalOrigin(ingress.ParentOrigin)
		if err != nil {
			return domain.Response{}, &Error{Reason: ReasonRemoteIngress}
		}
		canonicalDelivery, err := origins.CanonicalExternalOrigin(preMapping.Origin)
		if err != nil {
			return domain.Response{}, &Error{Reason: ReasonRemoteIngress}
		}
		preconditions["ingress_mode"] = "remote"
		preconditions["parent_origin"] = canonicalParent
		preconditions["delivery_origin"] = canonicalDelivery
		authority = remoteOpenAuthority{
			base:          s.auth.Authority(token),
			service:       s,
			versionID:     versionID,
			parentOrigin:  canonicalParent,
			wantOrigin:    canonicalDelivery,
			wantUpstream:  preMapping.Upstream,
			externalShell: externalShell,
		}
	}
	if externalShell {
		preconditions["render_principal"] = principalDigest(ref)
		preconditions["shell_origin"] = shell.Origin
		preconditions["shell_scope"] = shell.Scope
		preconditions["shell_reader_route"] = shell.ReaderRouteTemplate
		authority = shellOpenAuthority{Authority: authority, service: s, shell: shell}
	}
	request := domain.Request{Key: domain.OperationKey{PrincipalID: actor.PrincipalID, OperationID: key}, Method: "POST", Target: target, Body: requestBody, Preconditions: preconditions}
	return app.Execute(ctx, s.store, authority, request, nil, func(tx app.WriteTx, receipt domain.Receipt) (domain.Response, error) {
		writer, err := s.auth.AuthenticateWrite(ctx, tx, token)
		if err != nil {
			return domain.Response{}, err
		}
		version, document, err := renderTarget(tx, versionID, candidate)
		if err != nil {
			return domain.Response{}, err
		}
		if document.Lifecycle == "trash" || document.Lifecycle == "purged" {
			return domain.Response{}, domain.ErrNotFound
		}
		library, err := tx.Library()
		if err != nil {
			return domain.Response{}, err
		}
		// Configuration is read through the same transaction: calling the
		// store's read API here would take the store lock the transaction
		// already holds.
		configuration, err := tx.Configuration()
		if err != nil {
			return domain.Response{}, err
		}
		pool, exclude, err := currentPool(configuration.Value)
		if err != nil {
			return domain.Response{}, err
		}
		configuredExclude := exclude
		managementPort := 0
		if s.opts.ManagementOrigin != nil {
			endpoint, err := url.Parse(s.opts.ManagementOrigin())
			if err != nil || endpoint.Port() == "" {
				return domain.Response{}, &Error{Reason: ReasonLedgerClosed}
			}
			managementPort, err = strconv.Atoi(endpoint.Port())
			if err != nil {
				return domain.Response{}, err
			}
		}
		exclude = func(port int) bool { return port == managementPort || configuredExclude(port) }
		reservation := origins.Reservation{LibraryID: library.ID, VersionID: version.ID, ContentSetID: version.ContentSetID, PayloadSHA256: version.PayloadSHA}
		remoteOrigin := ""
		remoteParent := ""
		canonicalRemoteOrigin := ""
		canonicalRemoteParent := ""
		upstreamOrigin := ""
		if ingress.Remote {
			mapping, err := s.verifyRemoteRouteTx(tx, versionID, ingress.ParentOrigin, "", "", externalShell)
			if err != nil {
				return domain.Response{}, err
			}
			canonicalRemoteOrigin, err = origins.CanonicalExternalOrigin(mapping.Origin)
			if err != nil {
				return domain.Response{}, &Error{Reason: ReasonRemoteIngress}
			}
			canonicalRemoteParent, err = origins.CanonicalExternalOrigin(ingress.ParentOrigin)
			if err != nil {
				return domain.Response{}, &Error{Reason: ReasonRemoteIngress}
			}
			upstreamURL, err := url.Parse(mapping.Upstream)
			if err != nil || upstreamURL.Port() == "" {
				return domain.Response{}, &Error{Reason: ReasonRemoteIngress}
			}
			upstreamPort, err := strconv.Atoi(upstreamURL.Port())
			if err != nil {
				return domain.Response{}, &Error{Reason: ReasonRemoteIngress}
			}
			otherExclude, err := otherUpstreamsExclude(configuration.Value, version.ID, managementPort)
			if err != nil {
				return domain.Response{}, err
			}
			exclude = otherExclude
			reservation.PreferredPort = upstreamPort
			reservation.ExternalOrigin = canonicalRemoteOrigin
			remoteOrigin = mapping.Origin
			remoteParent = ingress.ParentOrigin
			if externalShell {
				remoteParent = ""
				cfg, err := appconfig.Decode(strings.NewReader(string(configuration.Value)), "json")
				if err != nil {
					return domain.Response{}, err
				}
				network := cfg["network"].(map[string]any)
				if network["remote_enabled"] == true {
					remoteParent, _ = network["external_base_url"].(string)
				}
			}
			upstreamOrigin = mapping.Upstream
		}
		bound := true
		marker, markerErr := tx.ResourceRow("origin_ledger_binding", library.ID)
		if markerErr != nil {
			if !errors.Is(markerErr, domain.ErrNotFound) {
				return domain.Response{}, markerErr
			}
			bound = false
		} else if err := s.ledger.BindingMatch(marker.Value); err != nil {
			// A remembered ledger that is no longer the opened one fails the
			// renderer closed for this library; ordinary flows continue.
			return domain.Response{}, &Error{Reason: ReasonBindingMismatch}
		}
		record, err := s.ledger.Reserve(reservation, pool, exclude)
		if err != nil {
			var ownership *origins.Error
			if ingress.Remote && errors.As(err, &ownership) && ownership.Reason == origins.ReasonOriginConflict {
				return domain.Response{}, &Error{Reason: ReasonRemoteIngress}
			}
			return domain.Response{}, mapLedgerError(err)
		}
		origin := origins.Origin(record.Port)
		binding := Binding{LibraryID: library.ID, VersionID: version.ID, DocumentID: version.DocumentID, ContentSetID: version.ContentSetID, PayloadSHA256: version.PayloadSHA, Origin: origin}
		if candidate != nil {
			binding.DraftID = candidate.ID
			binding.DraftRevision = candidate.Revision
		}
		if err := s.ensureListener(binding, remoteOrigin, remoteParent); err != nil {
			// The reservation stays recorded and sticky; only the bind failed.
			return domain.Response{}, err
		}
		trashGeneration := int64(0)
		var draftLifecycle map[string]int64
		if candidate != nil {
			d, err := app.DraftCandidate(tx, candidate.ID, candidate.Revision)
			if err != nil {
				return domain.Response{}, err
			}
			draftLifecycle, err = app.DraftCandidateLifecycle(tx, d)
			if err != nil {
				return domain.Response{}, err
			}
		} else {
			lifecycle, err := tx.LifecycleDocument(document.ID)
			if err != nil {
				return domain.Response{}, err
			}
			trashGeneration = lifecycle.TrashGeneration
		}
		deliveryOrigin := origin
		parentOrigin := s.ManagementOrigin()
		if parentOrigin == "" {
			if network, ok := func() (map[string]any, bool) {
				v, err := appconfig.Decode(strings.NewReader(string(configuration.Value)), "json")
				if err != nil {
					return nil, false
				}
				n, ok := v["network"].(map[string]any)
				return n, ok
			}(); ok {
				if listener, ok := network["listener"].(map[string]any); ok {
					parentOrigin = "http://" + fmt.Sprint(listener["bind"]) + ":" + fmt.Sprint(listener["port"])
				}
			}
		}
		if ingress.Remote {
			deliveryOrigin = canonicalRemoteOrigin
			parentOrigin = canonicalRemoteParent
		} else {
			upstreamOrigin = origin
		}
		if externalShell {
			parentOrigin = shell.Origin
		}
		if err := publishContentOrigin(tx, record); err != nil {
			return domain.Response{}, err
		}
		view, err := s.newDelivery(writer, binding, deliveryOrigin, parentOrigin, upstreamOrigin, ingress.Remote, library.RuntimeGeneration, trashGeneration, draftLifecycle, ref, shell)
		if err != nil {
			return domain.Response{}, err
		}
		if !bound {
			identity, err := s.ledger.Identity()
			if err != nil {
				return domain.Response{}, mapLedgerError(err)
			}
			value, err := json.Marshal(origins.Identity{LedgerID: identity.LedgerID, Path: identity.Path})
			if err != nil {
				return domain.Response{}, err
			}
			if _, err := tx.MutateResource(domain.Resource{Kind: "origin_ledger_binding", ID: library.ID, Value: value}, 0, "origin.bound"); err != nil {
				return domain.Response{}, err
			}
		}
		body, err := json.Marshal(map[string]any{
			"version_id":       versionID,
			"render_origin":    deliveryOrigin,
			"session_id":       view.ID,
			"handoff":          map[string]any{"url": deliveryOrigin + "/__haeryong/handoff", "secret": view.OfferValue, "expires_at": view.OfferExpires.Format(time.RFC3339Nano)},
			"lease_expires_at": view.LeaseExpires.Format(time.RFC3339Nano),
		})
		if err != nil {
			return domain.Response{}, err
		}
		if candidate != nil {
			var fields map[string]any
			if err := json.Unmarshal(body, &fields); err != nil {
				return domain.Response{}, err
			}
			fields["draft_id"], fields["revision"], fields["page_path"] = candidate.ID, candidate.Revision, candidate.Page
			body, err = json.Marshal(fields)
			if err != nil {
				return domain.Response{}, err
			}
		}
		return domain.Response{Status: 201, Body: body}, nil
	})
}

// openView is the immutable result of creating a delivery session.
type openView struct {
	ID           string
	LeaseExpires time.Time
	OfferValue   string
	OfferExpires time.Time
}

// Renew extends an active session's lease. It requires the caller to own the
// exact known session, the current version to remain visible (a restore
// after a lifecycle denial never resurrects a terminated delivery), and the
// session's captured library generation to still be current.
func (s *Service) Renew(ctx context.Context, token, versionID, sessionID string) (domain.Response, error) {
	return s.RenewWithIngress(ctx, token, versionID, sessionID, Ingress{})
}

// RenewWithIngress extends an active session's lease under the caller's
// trusted ingress context. Cross-ingress renewal is refused without mutating
// or terminating the existing session.
func (s *Service) RenewWithIngress(ctx context.Context, token, versionID, sessionID string, ingress Ingress) (domain.Response, error) {
	return s.renew(ctx, token, versionID, "", sessionID, ingress)
}

func (s *Service) renew(ctx context.Context, token, versionID, draftID, sessionID string, ingress Ingress) (domain.Response, error) {
	if appauth.IsCockpit(ctx) {
		if _, err := s.checkShell(ctx, ingress); err != nil {
			return domain.Response{}, err
		}
	}
	if draftID != "" {
		delivery := s.snapshot(sessionID)
		if delivery.ID == "" || delivery.binding.DraftID != draftID {
			return domain.Response{}, &Error{Reason: ReasonUnknownSession}
		}
		versionID = delivery.binding.VersionID
	}
	current, err := s.controlKnownSession(ctx, token, versionID, sessionID, ingress)
	if err != nil {
		return domain.Response{}, err
	}
	if current.closed || current.principalRef != "" && !current.live(s.opts.Now()) {
		return domain.Response{}, &Error{Reason: ReasonClosedSession}
	}
	if current.remote != ingress.Remote || (ingress.Remote && !sameExternalOrigin(current.parentOrigin, ingress.ParentOrigin)) {
		return domain.Response{}, &Error{Reason: ReasonDeniedDelivery}
	}
	check, refusal := s.authorizeCurrent(ctx, current)
	switch check {
	case authorityOK:
	case authorityDefinite:
		s.terminate(sessionID)
		if current.principalRef != "" && refusal != nil {
			return domain.Response{}, refusal
		}
		return domain.Response{}, &Error{Reason: ReasonDeniedDelivery}
	default:
		return domain.Response{}, &Error{Reason: ReasonTransientOwner}
	}
	if err := s.checkGeneration(ctx, current.generation); err != nil {
		return domain.Response{}, err
	}
	s.mu.Lock()
	session := s.sessions[sessionID]
	if session == nil || session.closed || session.Generation != current.generation || session.principalRef != "" && !s.opts.Now().Before(session.LeaseExpires) {
		closed := session != nil && (session.closed || session.principalRef != "" && !s.opts.Now().Before(session.LeaseExpires))
		s.mu.Unlock()
		if closed {
			return domain.Response{}, &Error{Reason: ReasonClosedSession}
		}
		return domain.Response{}, &Error{Reason: ReasonUnknownSession}
	}
	session.LeaseExpires = s.opts.Now().Add(s.opts.Lease)
	s.mu.Unlock()
	body, err := json.Marshal(map[string]string{"session_id": sessionID, "state": "active"})
	if err != nil {
		return domain.Response{}, err
	}
	return domain.Response{Status: 200, Body: body}, nil
}

// OwnsSession reports whether the given principal owns a known in-memory
// session for the version.
func (s *Service) OwnsSession(principalID, versionID, sessionID string) bool {
	if s == nil {
		return false
	}
	current := s.snapshot(sessionID)
	return current.ID != "" && current.principalRef == "" && current.principalID == principalID && current.binding.VersionID == versionID
}

// TerminateRemoteSession marks a known remote session for the version closed
// when its remote route is disabled or removed.
func (s *Service) TerminateRemoteSession(principalID, versionID, sessionID string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if session := s.sessions[sessionID]; session != nil && session.principalRef == "" && session.remote && session.PrincipalID == principalID && session.Binding.VersionID == versionID {
		session.end()
	}
}

// Close terminates a delivery session. Closing a known owned session stays
// possible after any lifecycle change (the host must be able to end delivery
// when a document becomes trash) and is idempotent; a session id unknown to
// this process (for example after restart, when delivery sessions are
// ephemeral) is reported absent without disclosure. The origin reservation
// is never released, and an explicitly closed selection is never reopened by
// renewal or recovery.
func (s *Service) Close(ctx context.Context, token, versionID, sessionID string) (domain.Response, error) {
	return s.CloseWithIngress(ctx, token, versionID, sessionID, Ingress{})
}

func (s *Service) CloseWithIngress(ctx context.Context, token, versionID, sessionID string, ingress Ingress) (domain.Response, error) {
	if _, err := s.controlKnownSession(ctx, token, versionID, sessionID, ingress); err != nil {
		return domain.Response{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	session := s.sessions[sessionID]
	if session == nil {
		return domain.Response{}, &Error{Reason: ReasonUnknownSession}
	}
	session.end()
	return domain.Response{Status: 204}, nil
}

// controlKnownSession authenticates the caller and verifies ownership of the
// exact known session without any document-lifecycle masking: closing and
// renewing a session the caller owns must not depend on the target still
// being visible. Unknown ids are nondisclosing.
func (s *Service) controlKnownSession(ctx context.Context, token, versionID, sessionID string, ingress Ingress) (snapshot, error) {
	var current snapshot
	err := s.store.Write(ctx, func(tx app.WriteTx) error {
		writer, err := s.auth.AuthenticateWrite(ctx, tx, token)
		if err != nil {
			return err
		}
		current = s.snapshot(sessionID)
		if current.ID == "" {
			return &Error{Reason: ReasonUnknownSession}
		}
		if current.principalID != writer.PrincipalID || current.binding.VersionID != versionID || !current.matchesControl(ctx, ingress) {
			return &Error{Reason: ReasonUnknownSession}
		}
		return nil
	})
	if err != nil {
		return snapshot{}, err
	}
	return current, nil
}

func (s *Service) snapshot(id string) snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if session := s.sessions[id]; session != nil {
		return session.copy()
	}
	return snapshot{}
}

// terminate marks a session permanently closed after a definitive authority
// denial; a lease expiring is not an explicit close, but revocation, scope
// loss or a lifecycle denial ends the delivery session entirely.
func (s *Service) terminate(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if session := s.sessions[id]; session != nil {
		session.end()
	}
}

// checkGeneration compares a session's captured library generation with the
// current one without holding render.mu across the store transaction.
func (s *Service) checkGeneration(ctx context.Context, generation string) error {
	return s.store.Write(ctx, func(tx app.WriteTx) error {
		library, err := tx.Library()
		if err != nil {
			return err
		}
		if library.RuntimeGeneration != generation {
			return &Error{Reason: ReasonStaleSession}
		}
		return nil
	})
}

// currentPool derives the effective renderer pool and excluded ports (the
// management listener and renderer_mappings upstreams) from a configuration
// value captured inside the caller's transaction.
func currentPool(raw []byte) (origins.Pool, func(int) bool, error) {
	value, err := appconfig.Decode(strings.NewReader(string(raw)), "json")
	if err != nil {
		return origins.Pool{}, nil, err
	}
	if err := appconfig.Validate(value); err != nil {
		return origins.Pool{}, nil, err
	}
	base, count := appconfig.RendererPool(value)
	excluded := map[int]bool{}
	network := value["network"].(map[string]any)
	listener := network["listener"].(map[string]any)
	if port, err := intValue(listener["port"]); err == nil {
		excluded[port] = true
	}
	if mappings, ok := network["renderer_mappings"].([]any); ok {
		for _, entry := range mappings {
			upstream, ok := entry.(map[string]any)["upstream"].(string)
			if !ok {
				continue
			}
			if host, portText, err := net.SplitHostPort(strings.TrimPrefix(strings.TrimPrefix(upstream, "https://"), "http://")); err == nil && host != "" {
				if port, err := strconv.Atoi(portText); err == nil {
					excluded[port] = true
				}
			}
		}
	}
	return origins.Pool{BasePort: base, Count: count}, func(port int) bool { return excluded[port] }, nil
}

// otherUpstreamsExclude excludes the configured/runtime management port and
// every renderer_mappings upstream except the selected version's own mapping.
func otherUpstreamsExclude(raw []byte, versionID string, managementPort int) (func(int) bool, error) {
	value, err := appconfig.Decode(strings.NewReader(string(raw)), "json")
	if err != nil {
		return nil, err
	}
	excluded := map[int]bool{}
	if managementPort > 0 {
		excluded[managementPort] = true
	}
	network, _ := value["network"].(map[string]any)
	if network != nil {
		if listener, ok := network["listener"].(map[string]any); ok {
			if port, err := intValue(listener["port"]); err == nil {
				excluded[port] = true
			}
		}
	}
	for _, mapping := range appconfig.RendererMappings(value) {
		if mapping.VersionID == versionID {
			continue
		}
		if u, err := url.Parse(mapping.Upstream); err == nil && u.Port() != "" {
			if port, err := strconv.Atoi(u.Port()); err == nil {
				excluded[port] = true
			}
		}
	}
	return func(port int) bool { return excluded[port] }, nil
}

// DeliveryView is the validated delivery session used by the renderer
// origin server for one request.
type DeliveryView struct {
	Shell        appconfig.ShellOrigin
	Lifetime     context.Context
	cookieName   string
	ID           string
	VersionID    string
	Origin       string
	OwnerSession string
	PrincipalID  string
}

// Cookie exposes the per-delivery narrow cookie of a session for the one
// handoff consumption that establishes it.
func (s *Service) Cookie(sessionID string) (name, value string, ok bool) {
	current := s.snapshot(sessionID)
	if current.ID == "" {
		return "", "", false
	}
	return current.cookieName, current.cookieValue, true
}

// AuthorizeDelivery validates a renderer-origin request's narrow cookie and
// the CURRENT delivery authority behind the session. Definitive denial ends
// the session and clears the cookie; transient failures are retryable.
func (s *Service) AuthorizeDelivery(ctx context.Context, versionID, origin, deliveryID, secret string) (*DeliveryView, error) {
	return s.AuthorizeNamedDelivery(ctx, versionID, origin, deliveryID, secret, "")
}

func (s *Service) AuthorizeNamedDelivery(ctx context.Context, versionID, origin, deliveryID, secret, name string) (*DeliveryView, error) {
	current := s.snapshot(deliveryID)
	if current.ID == "" || !current.live(s.opts.Now()) || name != "" && name != current.cookieName ||
		current.binding.VersionID != versionID || !sameDeliveryOrigin(current.deliveryOrigin, origin) ||
		subtle.ConstantTimeCompare([]byte(hashOf(secret)), []byte(current.secretHash)) != 1 {
		return nil, &Error{Reason: ReasonDeniedDelivery}
	}
	check, _ := s.authorizeCurrent(ctx, current)
	switch check {
	case authorityOK:
		if !s.snapshot(deliveryID).live(s.opts.Now()) {
			return nil, &Error{Reason: ReasonDeniedDelivery}
		}
		return current.view(), nil
	case authorityDefinite:
		s.terminate(deliveryID)
		return nil, &Error{Reason: ReasonDeniedDelivery}
	default:
		return nil, &Error{Reason: ReasonTransientOwner}
	}
}

// GuardDelivery rechecks a delivery session's lease, its exact version and
// the current authority for per-write use during protected streaming.
func (s *Service) GuardDelivery(ctx context.Context, versionID, deliveryID string) error {
	current := s.snapshot(deliveryID)
	if current.ID == "" || !current.live(s.opts.Now()) || current.binding.VersionID != versionID {
		return &Error{Reason: ReasonDeniedDelivery}
	}
	check, _ := s.authorizeCurrent(ctx, current)
	switch check {
	case authorityOK:
		// Bounded reads and writes are progress. Idle sessions still expire;
		// an active transfer does not require a separate host renewal timer.
		s.mu.Lock()
		defer s.mu.Unlock()
		session := s.sessions[deliveryID]
		if session == nil || session.closed || s.stopped || !s.opts.Now().Before(session.LeaseExpires) {
			return &Error{Reason: ReasonDeniedDelivery}
		}
		if session.principalRef == "" {
			session.LeaseExpires = s.opts.Now().Add(s.opts.Lease)
		}
		return nil
	case authorityDefinite:
		s.terminate(deliveryID)
		return &Error{Reason: ReasonDeniedDelivery}
	default:
		return &Error{Reason: ReasonTransientOwner}
	}
}

type authorityCheck int

const (
	authorityOK authorityCheck = iota
	authorityDefinite
	authorityTransient
)

// authorizeCurrent applies the one shared current-delivery authorization:
// the remembered owner session or scoped credential plus the exact
// version's current lifecycle, anchors, and (for remote sessions) the
// active supported private renderer route. Definitive denials (revocation,
// expiry, scope loss, hidden lifecycle, disabled/changed remote mapping) are
// terminal.
func (s *Service) authorizeCurrent(ctx context.Context, current snapshot) (authorityCheck, *Error) {
	var check authorityCheck
	var refusal *Error
	err := s.store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		if current.binding.DraftID != "" {
			err = s.draftAuthorityCurrent(tx, current)
		} else {
			err = s.auth.DeliveryAuthorityCurrent(ctx, tx, current.authorityKind, current.authorityID, current.principalID, current.binding.VersionID)
		}
		if err == nil && current.binding.DraftID == "" {
			d, e := tx.LifecycleDocument(current.binding.DocumentID)
			err = e
			if err == nil && d.TrashGeneration != current.trashGeneration {
				err = domain.ErrNotFound
			}
		}
		if err == nil && current.principalRef != "" {
			shell, shellErr := registeredShell(tx, current.shell.Origin, current.shell.Scope)
			if errors.As(shellErr, &refusal) || shellErr == nil && shell != current.shell {
				err = domain.ErrDenied
			} else {
				err = shellErr
			}
		}
		if err == nil && current.remote {
			if _, routeErr := s.verifyRemoteRouteTx(tx, current.binding.VersionID, current.parentOrigin, current.deliveryOrigin, current.upstreamOrigin, current.principalRef != ""); routeErr != nil {
				var renderErr *Error
				if errors.As(routeErr, &renderErr) && renderErr.Reason == ReasonRemoteIngress {
					refusal = renderErr
					err = domain.ErrDenied
				} else {
					err = routeErr
				}
			}
		}
		if err == nil {
			check = authorityOK
			return nil
		}
		if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrDenied) || errors.Is(err, sec.ErrRevoked) || errors.Is(err, sec.ErrExpired) {
			check = authorityDefinite
			return nil
		}
		check = authorityTransient
		return nil
	})
	if err != nil {
		return authorityTransient, nil
	}
	return check, refusal
}

// ConsumeHandoff atomically redeems the one-use handoff secret of a session
// and applies the full current delivery authority before any cookie is
// issued. A second use never re-establishes delivery; an expired secret is
// denied.
func (s *Service) ConsumeHandoff(ctx context.Context, versionID, origin, secret string) (*DeliveryView, error) {
	view, _, err := s.ConsumeBrowserHandoff(ctx, versionID, origin, secret, "", true, nil)
	return view, err
}

func (s *Service) ConsumeBrowserHandoff(ctx context.Context, versionID, origin, secret, parent string, legacyAllowed bool, slots []CookieSlot) (*DeliveryView, []string, error) {
	hash := hashOf(secret)
	var current snapshot
	s.mu.Lock()
	for _, session := range s.sessions {
		deliveryOrigin := session.deliveryOrigin
		if deliveryOrigin == "" {
			deliveryOrigin = session.Binding.Origin
		}
		if session.Binding.VersionID != versionID || !sameDeliveryOrigin(deliveryOrigin, origin) {
			continue
		}
		offer := session.offer
		if offer == nil || offer.used || subtle.ConstantTimeCompare([]byte(hash), []byte(offer.secretHash)) != 1 {
			continue
		}
		if session.principalRef != "" && parent != session.shell.Origin || session.principalRef == "" && !legacyAllowed {
			s.mu.Unlock()
			return nil, nil, &Error{Reason: ReasonHandoffOrigin}
		}
		if offer.consuming {
			s.mu.Unlock()
			return nil, nil, &Error{Reason: ReasonTransientOwner}
		}
		if !s.opts.Now().Before(offer.ExpiresAt) || session.closed || session.principalRef != "" && !s.opts.Now().Before(session.LeaseExpires) {
			s.mu.Unlock()
			return nil, nil, &Error{Reason: ReasonDeniedDelivery}
		}
		// Reserve the single consumer while current authority is checked.
		// Transient failure releases this claim without burning the secret.
		offer.consuming = true
		current = session.copy()
		break
	}
	s.mu.Unlock()
	if current.ID == "" {
		return nil, nil, &Error{Reason: ReasonDeniedDelivery}
	}
	check, _ := s.authorizeCurrent(ctx, current)
	if check == authorityOK && current.principalRef != "" {
		// Recheck presented slots outside render.mu. A former parent whose
		// registry or lifecycle authority was withdrawn no longer occupies
		// the jar, even if its stored lease has time left.
		for _, slot := range slots {
			id, cookieSecret, ok := strings.Cut(slot.Value, ".")
			if !ok {
				continue
			}
			_, err := s.AuthorizeNamedDelivery(ctx, versionID, origin, id, cookieSecret, slot.Name)
			var temporarilyUnavailable *Error
			if errors.As(err, &temporarilyUnavailable) && temporarilyUnavailable.Reason == ReasonTransientOwner {
				check = authorityTransient
				break
			}
		}
	}
	s.mu.Lock()
	session := s.sessions[current.ID]
	if session == nil {
		s.mu.Unlock()
		return nil, nil, &Error{Reason: ReasonDeniedDelivery}
	}
	session.offer.consuming = false
	if check == authorityTransient && !session.closed && !session.offer.used {
		s.mu.Unlock()
		return nil, nil, &Error{Reason: ReasonTransientOwner}
	}
	if check != authorityOK || session.closed || session.offer.used || s.stopped || !s.opts.Now().Before(session.offer.ExpiresAt) || session.principalRef != "" && !s.opts.Now().Before(session.LeaseExpires) {
		session.end()
		s.mu.Unlock()
		return nil, nil, &Error{Reason: ReasonDeniedDelivery}
	}
	var evict []string
	if current.principalRef != "" {
		var err error
		evict, err = s.replaceableSlots(current, slots)
		if err != nil {
			s.mu.Unlock()
			return nil, nil, err
		}
	}
	session.offer.used = true
	s.mu.Unlock()
	return current.view(), evict, nil
}

func (s *Service) newDelivery(writer domain.Session, binding Binding, deliveryOrigin, parentOrigin, upstreamOrigin string, remote bool, generation string, trashGeneration int64, draftLifecycle map[string]int64, ref string, shell shellRegistration) (openView, error) {
	id := randomUUID()
	// The stored hash is over the SAME cookie secret issued at handoff.
	cookieSecret, secretHash := randomToken()
	handoffSecret, handoffHash := randomToken()
	now := s.opts.Now()
	if deliveryOrigin == "" {
		deliveryOrigin = binding.Origin
	}
	authorityKind, authorityID := appauth.DeliveryAuthority(writer)
	session := &delivery{
		ID:              id,
		cookieName:      "hyr_view_" + binding.VersionID + "_" + id,
		cookieValue:     id + "." + cookieSecret,
		secretHash:      secretHash,
		Binding:         binding,
		deliveryOrigin:  deliveryOrigin,
		parentOrigin:    parentOrigin,
		upstreamOrigin:  upstreamOrigin,
		remote:          remote,
		OwnerSession:    writer.ID,
		authorityKind:   authorityKind,
		authorityID:     authorityID,
		PrincipalID:     writer.PrincipalID,
		Generation:      generation,
		TrashGeneration: trashGeneration,
		DraftLifecycle:  draftLifecycle,
		LeaseExpires:    now.Add(s.opts.Lease),
		offer:           &handoff{secretHash: handoffHash, value: handoffSecret, ExpiresAt: now.Add(s.opts.HandoffTTL)},
	}
	if ref != "" {
		session.principalRef, session.shell = ref, shell
		session.cookieName = ExternalCookiePrefix(binding.VersionID, deliveryOrigin) + id
		session.lifetime, session.cancel = context.WithCancel(context.Background())
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		session.end()
		return openView{}, &Error{Reason: ReasonClosedSession}
	}
	if existing, ok := s.sessions[id]; ok {
		return openView{ID: existing.ID, LeaseExpires: existing.LeaseExpires, OfferValue: existing.offer.value, OfferExpires: existing.offer.ExpiresAt}, nil
	}
	s.sessions[id] = session
	return openView{ID: session.ID, LeaseExpires: session.LeaseExpires, OfferValue: session.offer.value, OfferExpires: session.offer.ExpiresAt}, nil
}

// ensureListener lazily binds the loopback listener of a reserved origin.
// A bind collision fails visibly; the reservation stays sticky and a
// same-selection retry under current authority may re-attempt when the port
// is actually free. No listener, delivery session or handoff secret exists
// before the durable reservation. When a remote origin is activated, the
// server's remote endpoint is configured even if a local listener already
// exists.
func (s *Service) ensureListener(binding Binding, remoteOrigin, remoteParent string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return &Error{Reason: ReasonClosedSession}
	}
	if _, ok := s.listeners[binding.Origin]; ok {
		if remoteOrigin != "" {
			server, hasServer := s.servers[binding.Origin]
			remoteServer, supported := server.(RemoteEndpointServer)
			if !hasServer || !supported {
				return &Error{Reason: ReasonRemoteIngress}
			}
			remoteServer.SetRemoteEndpoint(remoteOrigin, remoteParent)
		}
		return nil
	}
	if remoteOrigin != "" && s.opts.NewServer == nil {
		return &Error{Reason: ReasonRemoteIngress}
	}
	var server Server
	if s.opts.NewServer != nil {
		server = s.opts.NewServer(binding.Origin, binding)
		if remoteOrigin != "" {
			remoteServer, supported := server.(RemoteEndpointServer)
			if !supported {
				return &Error{Reason: ReasonRemoteIngress}
			}
			remoteServer.SetRemoteEndpoint(remoteOrigin, remoteParent)
		}
	}
	listener, err := s.opts.Listen("tcp", strings.TrimPrefix(binding.Origin, "http://"))
	if err != nil {
		return &Error{Reason: ReasonBindConflict}
	}
	s.listeners[binding.Origin] = listener
	if server != nil {
		s.servers[binding.Origin] = server
		go func() { _ = server.Serve(listener) }()
	}
	return nil
}

// Shutdown ends this daemon generation's delivery authority and listeners.
// Origin ownership remains durable. The composition root calls it on both
// process stop and controlled in-process restart before constructing a new
// facade, so an old listener cannot occupy the replacement's sticky port.
func (s *Service) Shutdown() error {
	s.mu.Lock()
	if s.shutdownDone != nil {
		done := s.shutdownDone
		s.mu.Unlock()
		<-done
		return s.shutdownErr
	}
	s.shutdownDone = make(chan struct{})
	s.stopped = true
	for _, session := range s.sessions {
		session.end()
	}
	listeners, servers := s.listeners, s.servers
	s.listeners = map[string]net.Listener{}
	s.servers = map[string]Server{}
	s.mu.Unlock()
	var result error
	for _, server := range servers {
		if closer, ok := server.(interface{ Close() error }); ok {
			if err := closer.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
				result = errors.Join(result, err)
			}
		}
	}
	for _, listener := range listeners {
		if err := listener.Close(); err != nil && !errors.Is(err, net.ErrClosed) {
			result = errors.Join(result, err)
		}
	}
	s.mu.Lock()
	s.shutdownErr = result
	close(s.shutdownDone)
	s.mu.Unlock()
	return result
}

// BindingFor returns the binding served for a version, when a session
// exists.
func (s *Service) BindingFor(versionID string) (Binding, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, session := range s.sessions {
		if session.Binding.VersionID == versionID {
			return session.Binding, true
		}
	}
	return Binding{}, false
}

func mapLedgerError(err error) error {
	var ledgerErr *origins.Error
	if errors.As(err, &ledgerErr) {
		switch ledgerErr.Reason {
		case origins.ReasonExhausted:
			return &Error{Reason: ReasonExhausted}
		case origins.ReasonOriginConflict:
			return &Error{Reason: ReasonBindConflict}
		case origins.ReasonBindingMismatch:
			return &Error{Reason: ReasonBindingMismatch}
		case origins.ReasonRetiredIdentity:
			return &Error{Reason: ReasonLedgerClosed}
		default:
			return &Error{Reason: ReasonLedgerClosed}
		}
	}
	return err
}

func validOperationKey(key string) bool {
	if len(key) != 36 {
		return false
	}
	for i, r := range key {
		switch i {
		case 8, 13, 18, 23:
			if r != '-' {
				return false
			}
		default:
			if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
				return false
			}
		}
	}
	return true
}

func randomUUID() string {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		panic(err)
	}
	raw[6] = raw[6]&0x0f | 0x40
	raw[8] = raw[8]&0x3f | 0x80
	return hex.EncodeToString(raw[:4]) + "-" + hex.EncodeToString(raw[4:6]) + "-" + hex.EncodeToString(raw[6:8]) + "-" + hex.EncodeToString(raw[8:10]) + "-" + hex.EncodeToString(raw[10:])
}

func intValue(v any) (int, error) {
	switch number := v.(type) {
	case interface{ String() string }:
		return strconv.Atoi(number.String())
	}
	return 0, errors.New("integer required")
}
