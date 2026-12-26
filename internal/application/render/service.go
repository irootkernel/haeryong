// Package render owns single-port opaque-sandbox capability-token delivery
// sessions and verified version/draft content serving. Raw capability tokens
// are minted transiently in memory, returned only on the initial 201 Open
// response, indexed solely by SHA-256 digest, and never persisted to SQLite,
// operation_receipts, backups, exports, or logs.
//
// Locking discipline: render.mu guards only the in-memory session and token
// hash maps and is never held across a store transaction. All cross-boundary
// reads use immutable snapshots.
//
// Current-authority discipline: every protected delivery read and renewal
// rechecks the remembered authority (owner session, scoped credential, or
// verified cockpit principal) plus the exact version/draft's current
// lifecycle/generation through auth.DeliveryAuthorityCurrent. Any definitive
// denial terminates the session permanently: an expired lease is not an
// explicit close, and a restored document never resurrects a delivery a
// lifecycle event ended.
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
	"slices"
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

// DeliverySinglePortOpaqueSandbox is the single-port response-enforced
// opaque-sandbox capability delivery mode (ADR-006 / TASK-017-01/02).
const DeliverySinglePortOpaqueSandbox = "single_port_opaque_sandbox"

// Retired local native companion UI origin (TASK-015-03). Retained solely as a
// permanent refusal and port-reservation sentinel; the renderer never allows
// framing or handoffs from this origin.
const (
	CompanionUIPort   = "9271"
	CompanionUIOrigin = "http://127.0.0.1:" + CompanionUIPort
)

func isRetiredCompanionOrigin(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "wails://") {
		return true
	}
	if canonical, _, _, ok := appconfig.CanonicalOrigin(trimmed); ok {
		if canonical == CompanionUIOrigin {
			return true
		}
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "wails.localhost" || strings.HasSuffix(host, ".wails.localhost") {
		return true
	}
	return (host == "127.0.0.1" || host == "localhost" || host == "::1") && u.Port() == CompanionUIPort
}

// Ingress describes the trusted management endpoint context that initiated a
// render control operation.
type Ingress struct {
	Remote       bool
	ParentOrigin string
	ShellScope   string
}

// Binding is the immutable version or draft candidate identity a capability
// delivery session serves.
type Binding struct {
	LibraryID     string
	VersionID     string
	DocumentID    string
	ContentSetID  string
	PayloadSHA256 string
	Origin        string
	DraftID       string
	DraftRevision int64
	DraftPage     string
	IsDraft       bool
}

// Server is kept as a compatibility interface for legacy Options fields;
// single-port delivery serves content directly on the configured listener
// without binding additional renderer ports.
type Server interface {
	Serve(net.Listener) error
}

// RemoteEndpointServer is retained for interface compatibility.
type RemoteEndpointServer interface {
	SetRemoteEndpoint(origin, parent string)
}

const (
	defaultLease      = 30 * time.Minute
	defaultHandoffTTL = 2 * time.Minute
)

// Options carries the internal constructor dependencies. Single-port delivery
// does not open or write origin-state/ledger.json and binds no extra ports.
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

type delivery struct {
	principalRef    string
	shell           shellRegistration
	lifetime        context.Context
	cancel          context.CancelFunc
	ID              string
	secretHash      string
	Binding         Binding
	parentOrigin    string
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
}

// snapshot is the immutable copy every cross-boundary read uses.
type snapshot struct {
	principalRef    string
	shell           shellRegistration
	lifetime        context.Context
	ID              string
	secretHash      string
	binding         Binding
	parentOrigin    string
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
	return snapshot{
		principalRef:    d.principalRef,
		shell:           d.shell,
		lifetime:        d.lifetime,
		ID:              d.ID,
		secretHash:      d.secretHash,
		binding:         d.Binding,
		parentOrigin:    d.parentOrigin,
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

// Service owns ephemeral single-port capability-token render sessions.
type Service struct {
	store app.Store
	auth  *appauth.Service
	bytes byteReader
	opts  Options

	ledger *origins.Manager

	mu           sync.Mutex
	activeReads  sync.WaitGroup
	sessions     map[string]*delivery
	byTokenHash  map[string]string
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

// New constructs the single-port renderer service without creating or opening
// origin-state/ledger.json or binding additional TCP ports.
func New(store app.Store, auth *appauth.Service, bytes byteReader, opts Options) (*Service, error) {
	ledger := opts.Ledger
	if ledger == nil && opts.AppStateDir != "" {
		ledger = origins.NewManager(opts.AppStateDir, origins.Faults{})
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
	return &Service{
		store:       store,
		auth:        auth,
		bytes:       bytes,
		opts:        opts,
		ledger:      ledger,
		sessions:    map[string]*delivery{},
		byTokenHash: map[string]string{},
	}, nil
}

// ManagementOrigin returns the configured local management origin when known.
func (s *Service) ManagementOrigin() string {
	if s == nil || s.opts.ManagementOrigin == nil {
		return ""
	}
	return s.opts.ManagementOrigin()
}

type remoteOpenAuthority struct {
	base         app.Authority
	service      *Service
	parentOrigin string
}

func (a remoteOpenAuthority) Authorize(ctx context.Context, request domain.Request) error {
	return a.base.Authorize(ctx, request)
}

func (a remoteOpenAuthority) AuthorizeWrite(ctx context.Context, tx app.WriteTx, request domain.Request) error {
	if err := a.base.AuthorizeWrite(ctx, tx, request); err != nil {
		return err
	}
	return a.service.verifyRemoteManagementTx(tx, a.parentOrigin)
}

func (a remoteOpenAuthority) Filter(ctx context.Context, request domain.Request, response domain.Response) (domain.Response, error) {
	out, err := a.base.Filter(ctx, request, response)
	if err != nil {
		return out, err
	}
	if err := a.service.store.Write(ctx, func(tx app.WriteTx) error {
		return a.service.verifyRemoteManagementTx(tx, a.parentOrigin)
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

// verifyRemoteManagementTx checks that Haeryong's own remote management
// ingress is currently enabled and matches the caller's exact HTTPS parent
// origin. Single-port delivery requires no per-version renderer_mappings.
func (s *Service) verifyRemoteManagementTx(tx app.WriteTx, parentOrigin string) error {
	if parentOrigin == "" {
		return &Error{Reason: ReasonRemoteIngress}
	}
	configuration, err := tx.Configuration()
	if err != nil {
		return err
	}
	value, err := appconfig.Decode(strings.NewReader(string(configuration.Value)), "json")
	if err != nil {
		return err
	}
	network, _ := value["network"].(map[string]any)
	if network == nil || network["remote_enabled"] != true {
		return &Error{Reason: ReasonRemoteIngress}
	}
	external, _ := network["external_base_url"].(string)
	if external == "" || !sameExternalOrigin(external, parentOrigin) {
		return &Error{Reason: ReasonRemoteIngress}
	}
	return nil
}

func escapeCapabilityPath(p string) string {
	if p == "" {
		return ""
	}
	parts := strings.Split(p, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// Open performs the durable K single-port render-session open for a published
// version. The initial 201 response carries the ephemeral raw capability URLs
// (/r/{session_token}/); durable operation_receipts and same-key replays store
// and return only non-secret session metadata without re-emitting the raw token.
func (s *Service) Open(ctx context.Context, token, key, versionID string) (domain.Response, error) {
	return s.OpenWithIngress(ctx, token, key, versionID, Ingress{})
}

// OpenWithIngress performs a single-port render-session open under the trusted
// ingress context supplied by product wiring.
func (s *Service) OpenWithIngress(ctx context.Context, token, key, versionID string, ingress Ingress) (domain.Response, error) {
	return s.open(ctx, token, key, versionID, ingress, nil)
}

type freshOpen struct {
	id          string
	rawToken    string
	isDraft     bool
	entrySuffix string
}

func (s *Service) open(ctx context.Context, token, key, versionID string, ingress Ingress, candidate *draftSelection) (domain.Response, error) {
	if !validOperationKey(key) {
		return domain.Response{}, sec.ErrInvalid
	}
	if isRetiredCompanionOrigin(ingress.ParentOrigin) {
		return domain.Response{}, &Error{Reason: ReasonHandoffOrigin}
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
	if ingress.Remote && !externalShell {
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
			return s.verifyRemoteManagementTx(tx, ingress.ParentOrigin)
		}); err != nil {
			return domain.Response{}, err
		}
		canonicalParent, err := origins.CanonicalExternalOrigin(ingress.ParentOrigin)
		if err != nil {
			return domain.Response{}, &Error{Reason: ReasonRemoteIngress}
		}
		preconditions["ingress_mode"] = "remote"
		preconditions["parent_origin"] = canonicalParent
		authority = remoteOpenAuthority{
			base:         s.auth.Authority(token),
			service:      s,
			parentOrigin: canonicalParent,
		}
	}
	if externalShell {
		preconditions["render_principal"] = principalDigest(ref)
		preconditions["shell_origin"] = shell.Origin
		preconditions["shell_scope"] = shell.Scope
		preconditions["shell_reader_route"] = shell.ReaderRouteTemplate
		if ingress.Remote {
			preconditions["ingress_mode"] = "remote"
		}
		authority = shellOpenAuthority{Authority: authority, service: s, shell: shell}
	}
	request := domain.Request{
		Key:           domain.OperationKey{PrincipalID: actor.PrincipalID, OperationID: key},
		Method:        "POST",
		Target:        target,
		Body:          requestBody,
		Preconditions: preconditions,
	}
	var fresh *freshOpen
	response, err := app.Execute(ctx, s.store, authority, request, nil, func(tx app.WriteTx, receipt domain.Receipt) (domain.Response, error) {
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
		configuration, err := tx.Configuration()
		if err != nil {
			return domain.Response{}, err
		}
		if ingress.Remote && !externalShell {
			if err := s.verifyRemoteManagementTx(tx, ingress.ParentOrigin); err != nil {
				return domain.Response{}, err
			}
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
		localOrigin := s.localOriginFromConfig(configuration.Value)
		parentOrigin := localOrigin
		if ingress.Remote && !externalShell {
			canonicalParent, err := origins.CanonicalExternalOrigin(ingress.ParentOrigin)
			if err != nil {
				return domain.Response{}, &Error{Reason: ReasonRemoteIngress}
			}
			parentOrigin = canonicalParent
		}
		if externalShell {
			parentOrigin = shell.Origin
		}
		binding := Binding{
			LibraryID:     library.ID,
			VersionID:     version.ID,
			DocumentID:    version.DocumentID,
			ContentSetID:  version.ContentSetID,
			PayloadSHA256: version.PayloadSHA,
			Origin:        localOrigin,
			IsDraft:       candidate != nil,
		}
		if candidate != nil {
			binding.DraftID = candidate.ID
			binding.DraftRevision = candidate.Revision
			binding.DraftPage = candidate.Page
		}
		view, rawToken, err := s.newDelivery(writer, binding, parentOrigin, ingress.Remote, library.RuntimeGeneration, trashGeneration, draftLifecycle, ref, shell)
		if err != nil {
			return domain.Response{}, err
		}
		renewURL := "/api/v1/versions/" + versionID + "/render-sessions/" + view.ID + "/renew"
		closeURL := "/api/v1/versions/" + versionID + "/render-sessions/" + view.ID + "/close"
		entrySuffix := ""
		if candidate != nil {
			renewURL = "/api/v1/drafts/" + candidate.ID + "/render-sessions/" + view.ID + "/renew"
			closeURL = "/api/v1/drafts/" + candidate.ID + "/render-sessions/" + view.ID
			entrySuffix = escapeCapabilityPath(candidate.Page)
		} else if version.DefaultPage != nil && *version.DefaultPage != "" {
			entrySuffix = escapeCapabilityPath(*version.DefaultPage)
		}
		// F1 hash-only capability token invariant: durable operation_receipts
		// store ONLY non-secret session metadata and NEVER the raw session_token.
		receiptFields := map[string]any{
			"version_id": versionID,
			"session_id": view.ID,
			"delivery":   DeliverySinglePortOpaqueSandbox,
			"state":      "active",
			"expires_at": view.LeaseExpires.Format(time.RFC3339Nano),
			"renew_url":  renewURL,
			"close_url":  closeURL,
		}
		if candidate != nil {
			receiptFields["draft_id"] = candidate.ID
			receiptFields["revision"] = candidate.Revision
			receiptFields["page_path"] = candidate.Page
			receiptFields["etag"] = candidate.ETag
		}
		if externalShell && !ingress.Remote && localOrigin != "" {
			receiptFields["render_origin"] = localOrigin
		}
		receiptBody, err := json.Marshal(receiptFields)
		if err != nil {
			s.terminate(view.ID)
			return domain.Response{}, err
		}
		fresh = &freshOpen{
			id:          view.ID,
			rawToken:    rawToken,
			isDraft:     candidate != nil,
			entrySuffix: entrySuffix,
		}
		return domain.Response{Status: 201, Body: receiptBody}, nil
	})
	if err != nil {
		if fresh != nil {
			s.terminate(fresh.id)
		}
		return domain.Response{}, err
	}
	if fresh == nil {
		// Same-key replay from operation_receipts: return non-secret session
		// metadata only, never re-emitting any raw capability token.
		return response, nil
	}
	var liveFields map[string]any
	if err := json.Unmarshal(response.Body, &liveFields); err != nil {
		s.terminate(fresh.id)
		return domain.Response{}, err
	}
	prefix := "/r/"
	if fresh.isDraft {
		prefix = "/rd/"
	}
	contentBase := prefix + fresh.rawToken + "/"
	liveFields["content_base_url"] = contentBase
	liveFields["entry_url"] = contentBase + fresh.entrySuffix
	liveBody, err := json.Marshal(liveFields)
	if err != nil {
		s.terminate(fresh.id)
		return domain.Response{}, err
	}
	response.Body = liveBody
	return response, nil
}

func (s *Service) localOriginFromConfig(raw []byte) string {
	if origin := s.ManagementOrigin(); origin != "" {
		return origin
	}
	v, err := appconfig.Decode(strings.NewReader(string(raw)), "json")
	if err != nil {
		return ""
	}
	network, ok := v["network"].(map[string]any)
	if !ok {
		return ""
	}
	listener, ok := network["listener"].(map[string]any)
	if !ok {
		return ""
	}
	return "http://" + fmt.Sprint(listener["bind"]) + ":" + fmt.Sprint(listener["port"])
}

// openView is the immutable result of creating a delivery session.
type openView struct {
	ID           string
	LeaseExpires time.Time
}

// Renew extends an active session's lease without minting or returning a new
// capability token.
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
	if isRetiredCompanionOrigin(ingress.ParentOrigin) {
		return domain.Response{}, &Error{Reason: ReasonHandoffOrigin}
	}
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
	if current.closed || !current.live(s.opts.Now()) {
		if current.closed || current.principalRef != "" {
			return domain.Response{}, &Error{Reason: ReasonClosedSession}
		}
		// Expired capability tokens are never reactivated (Case 5).
		s.terminate(sessionID)
		return domain.Response{}, &Error{Reason: ReasonClosedSession}
	}
	if current.remote != ingress.Remote || (ingress.Remote && !sameExternalOrigin(current.parentOrigin, ingress.ParentOrigin)) {
		return domain.Response{}, &Error{Reason: ReasonDeniedDelivery}
	}
	check, refusal, _ := s.authorizeCurrent(ctx, current)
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
		s.terminate(sessionID)
		return domain.Response{}, err
	}
	s.mu.Lock()
	session := s.sessions[sessionID]
	if session == nil || session.closed || session.Generation != current.generation || !s.opts.Now().Before(session.LeaseExpires) {
		closed := session != nil && (session.closed || !s.opts.Now().Before(session.LeaseExpires))
		if session != nil && !s.opts.Now().Before(session.LeaseExpires) {
			session.end()
			delete(s.byTokenHash, session.secretHash)
		}
		s.mu.Unlock()
		if closed {
			return domain.Response{}, &Error{Reason: ReasonClosedSession}
		}
		return domain.Response{}, &Error{Reason: ReasonUnknownSession}
	}
	nextExpiry := s.opts.Now().Add(s.opts.Lease)
	session.LeaseExpires = nextExpiry
	s.mu.Unlock()
	body, err := json.Marshal(map[string]string{
		"session_id": sessionID,
		"state":      "active",
		"expires_at": nextExpiry.Format(time.RFC3339Nano),
	})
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
// when remote ingress is disabled.
func (s *Service) TerminateRemoteSession(principalID, versionID, sessionID string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if session := s.sessions[sessionID]; session != nil && session.principalRef == "" && session.remote && session.PrincipalID == principalID && session.Binding.VersionID == versionID {
		session.end()
		delete(s.byTokenHash, session.secretHash)
	}
}

// Close terminates a delivery session idempotently.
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
	delete(s.byTokenHash, session.secretHash)
	return domain.Response{Status: 204}, nil
}

// controlKnownSession authenticates the caller and verifies ownership of the
// exact known session without any document-lifecycle masking.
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

// terminate marks a session permanently closed and removes its token hash index.
func (s *Service) terminate(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if session := s.sessions[id]; session != nil {
		session.end()
		delete(s.byTokenHash, session.secretHash)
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

// DeliveryView is the validated delivery session used by the single-port
// renderer handler for one content request.
type DeliveryView struct {
	Shell            appconfig.ShellOrigin
	RegisteredShells []string
	Lifetime         context.Context
	ID               string
	VersionID        string
	DocumentID       string
	PayloadSHA256    string
	DraftID          string
	DraftRevision    int64
	IsDraft          bool
	ParentOrigin     string
	Remote           bool
	OwnerSession     string
	PrincipalID      string
}

// AuthorizeCapability validates a single-port capability path token
// (/r/{token}/... or /rd/{token}/...) by SHA-256 hash lookup and rechecks
// current authority, lease expiry, runtime generation, and document/draft
// lifecycle. Definitive denials permanently terminate the session.
func (s *Service) AuthorizeCapability(ctx context.Context, isDraft bool, rawToken string) (*DeliveryView, error) {
	if rawToken == "" {
		return nil, &Error{Reason: ReasonDeniedDelivery}
	}
	digest := hashOf(rawToken)
	now := s.opts.Now()
	s.mu.Lock()
	id, ok := s.byTokenHash[digest]
	var current snapshot
	if ok && !s.stopped {
		if session := s.sessions[id]; session != nil &&
			session.Binding.IsDraft == isDraft &&
			!session.closed &&
			now.Before(session.LeaseExpires) &&
			subtle.ConstantTimeCompare([]byte(digest), []byte(session.secretHash)) == 1 {
			current = session.copy()
		} else if session != nil && !now.Before(session.LeaseExpires) {
			session.end()
			delete(s.byTokenHash, session.secretHash)
		}
	}
	s.mu.Unlock()
	if current.ID == "" {
		return nil, &Error{Reason: ReasonDeniedDelivery}
	}
	check, _, shells := s.authorizeCurrent(ctx, current)
	switch check {
	case authorityOK:
		if !s.snapshot(current.ID).live(s.opts.Now()) {
			return nil, &Error{Reason: ReasonDeniedDelivery}
		}
		return current.view(shells), nil
	case authorityDefinite:
		s.terminate(current.ID)
		return nil, &Error{Reason: ReasonDeniedDelivery}
	default:
		return nil, &Error{Reason: ReasonTransientOwner}
	}
}

// RegisteredShellHosts returns the normalized host[:port] values of currently
// registered Gul shell_origins so single-port infrastructure routes such as
// /__haeryong/loader.js can serve requests proxied by a registered Gul shell.
func (s *Service) RegisteredShellHosts(ctx context.Context) ([]string, error) {
	if s == nil || s.store == nil {
		return nil, nil
	}
	var hosts []string
	err := s.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		value, err := appconfig.Decode(strings.NewReader(string(cfg.Value)), "json")
		if err != nil {
			return err
		}
		for _, shell := range appconfig.ShellOrigins(value) {
			if u, err := url.Parse(shell.Origin); err == nil && u.Host != "" {
				hosts = append(hosts, u.Host)
			}
			if _, canonicalHost, _, ok := appconfig.CanonicalOrigin(shell.Origin); ok && canonicalHost != "" {
				hosts = append(hosts, canonicalHost)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(hosts)
	return slices.Compact(hosts), nil
}

// GuardDelivery rechecks a delivery session's lease, its exact version/draft
// binding, and current authority for per-write use during protected streaming.
func (s *Service) GuardDelivery(ctx context.Context, versionID, deliveryID string) error {
	current := s.snapshot(deliveryID)
	if current.ID == "" || !current.live(s.opts.Now()) || current.binding.VersionID != versionID {
		return &Error{Reason: ReasonDeniedDelivery}
	}
	check, _, _ := s.authorizeCurrent(ctx, current)
	switch check {
	case authorityOK:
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

// authorizeCurrent applies the shared current-delivery authorization:
// remembered owner session / workflow credential / cockpit principal, runtime
// generation, version or draft lifecycle, registered Gul shell generation, and
// (for non-cockpit remote sessions) remote management enablement.
func (s *Service) authorizeCurrent(ctx context.Context, current snapshot) (authorityCheck, *Error, []string) {
	var check authorityCheck
	var refusal *Error
	var registeredShells []string
	err := s.store.Write(ctx, func(tx app.WriteTx) error {
		library, err := tx.Library()
		if err != nil {
			return err
		}
		if library.RuntimeGeneration != current.generation {
			err = domain.ErrNotFound
		}
		if err == nil {
			if current.binding.DraftID != "" {
				err = s.draftAuthorityCurrent(tx, current)
			} else {
				err = s.auth.DeliveryAuthorityCurrent(ctx, tx, current.authorityKind, current.authorityID, current.principalID, current.binding.VersionID)
			}
		}
		if err == nil && current.binding.DraftID == "" {
			d, e := tx.LifecycleDocument(current.binding.DocumentID)
			err = e
			if err == nil && d.TrashGeneration != current.trashGeneration {
				err = domain.ErrNotFound
			}
		}
		if err == nil {
			cfg, cfgErr := tx.Configuration()
			if cfgErr != nil {
				err = cfgErr
			} else {
				value, decErr := appconfig.Decode(strings.NewReader(string(cfg.Value)), "json")
				if decErr != nil {
					err = decErr
				} else {
					for _, sh := range appconfig.ShellOrigins(value) {
						if sh.Origin != "" {
							registeredShells = append(registeredShells, sh.Origin)
						}
					}
					if current.principalRef != "" {
						shell, shellErr := registeredShell(tx, current.shell.Origin, current.shell.Scope)
						if errors.As(shellErr, &refusal) || shellErr == nil && shell != current.shell {
							err = domain.ErrDenied
						} else {
							err = shellErr
						}
					} else if current.remote {
						network, _ := value["network"].(map[string]any)
						external, _ := network["external_base_url"].(string)
						if network == nil || network["remote_enabled"] != true || external == "" || !sameExternalOrigin(external, current.parentOrigin) {
							refusal = &Error{Reason: ReasonRemoteIngress}
							err = domain.ErrDenied
						}
					}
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
		return authorityTransient, nil, nil
	}
	return check, refusal, registeredShells
}

func (s *Service) newDelivery(writer domain.Session, binding Binding, parentOrigin string, remote bool, generation string, trashGeneration int64, draftLifecycle map[string]int64, ref string, shell shellRegistration) (openView, string, error) {
	id := randomUUID()
	rawToken, secretHash := randomToken()
	now := s.opts.Now()
	authorityKind, authorityID := appauth.DeliveryAuthority(writer)
	lifetime, cancel := context.WithCancel(context.Background())
	session := &delivery{
		ID:              id,
		secretHash:      secretHash,
		Binding:         binding,
		parentOrigin:    parentOrigin,
		remote:          remote,
		OwnerSession:    writer.ID,
		authorityKind:   authorityKind,
		authorityID:     authorityID,
		PrincipalID:     writer.PrincipalID,
		Generation:      generation,
		TrashGeneration: trashGeneration,
		DraftLifecycle:  draftLifecycle,
		LeaseExpires:    now.Add(s.opts.Lease),
		lifetime:        lifetime,
		cancel:          cancel,
	}
	if ref != "" {
		session.principalRef, session.shell = ref, shell
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		session.end()
		return openView{}, "", &Error{Reason: ReasonClosedSession}
	}
	s.sessions[id] = session
	s.byTokenHash[secretHash] = id
	return openView{ID: session.ID, LeaseExpires: session.LeaseExpires}, rawToken, nil
}

// beginRead registers an in-flight content read with Shutdown drain tracking.
func (s *Service) beginRead() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return false
	}
	s.activeReads.Add(1)
	return true
}

// Shutdown ends this daemon generation's delivery authority, wipes all
// ephemeral capability tokens, and waits until in-flight content reads and
// their read pins have drained.
func (s *Service) Shutdown() error {
	s.mu.Lock()
	if s.shutdownDone != nil {
		done := s.shutdownDone
		s.mu.Unlock()
		<-done
		return s.shutdownErr
	}
	done := make(chan struct{})
	s.shutdownDone = done
	s.stopped = true
	for _, session := range s.sessions {
		session.end()
	}
	s.byTokenHash = map[string]string{}
	s.shutdownErr = nil
	s.mu.Unlock()
	s.activeReads.Wait()
	close(done)
	return nil
}

// BindingFor returns the binding served for a version or draft channel when a
// session exists.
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
	case float64:
		if number == float64(int(number)) {
			return int(number), nil
		}
	}
	return 0, errors.New("integer required")
}
