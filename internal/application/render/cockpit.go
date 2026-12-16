package render

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"sync"
	"time"

	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

const (
	ReasonShellUnregistered = "shell_origin_unregistered"
	ReasonShellScope        = "shell_origin_scope_mismatch"
	ReasonPrincipalEnded    = "render_principal_ended"
	ReasonHandoffOrigin     = "handoff_origin_denied"
	ReasonCookieSlot        = "external_cookie_slot_occupied"
	endedRefTTL             = 35 * time.Minute
)

func principalDigest(ref string) string {
	return hashOf("haeryong.render.principal-ref/v1\x00" + ref)
}

// PrincipalEnds keeps the in-memory fences through controlled daemon
// reconfiguration. A new operating-system process starts a new table.
type PrincipalEnds struct {
	locks [64]sync.Mutex
	mu    sync.Mutex
	refs  map[string]time.Time
}

func (p *PrincipalEnds) principalLock(ref string) *sync.Mutex {
	digest := sha256.Sum256([]byte(ref))
	return &p.locks[int(digest[0])%len(p.locks)]
}

func (p *PrincipalEnds) prune(now time.Time) {
	for ref, expiry := range p.refs {
		if !now.Before(expiry) {
			delete(p.refs, ref)
		}
	}
}

func (s *Service) admitPrincipal(ref string) error {
	p := s.opts.PrincipalEnds
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prune(s.opts.Now())
	if _, ended := p.refs[ref]; ended {
		return &Error{Reason: ReasonPrincipalEnded}
	}
	return nil
}

// remember is called with the ref's admission lock held.
func (p *PrincipalEnds) remember(ref string, now time.Time, ttl time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prune(now)
	if p.refs == nil {
		p.refs = make(map[string]time.Time)
	}
	p.refs[ref] = now.Add(ttl)
}

func (s *Service) endPrincipal(ref string) {
	p := s.opts.PrincipalEnds
	lock := p.principalLock(ref)
	lock.Lock()
	defer lock.Unlock()
	p.remember(ref, s.opts.Now(), max(endedRefTTL, s.opts.Lease, s.opts.HandoffTTL))

	s.mu.Lock()
	defer s.mu.Unlock()
	for _, session := range s.sessions {
		if session.principalRef == ref {
			session.end()
			delete(s.byTokenHash, session.secretHash)
		}
	}
}

type shellRegistration struct {
	appconfig.ShellOrigin
	generation int64
}

func registeredShell(tx app.WriteTx, origin, scope string) (shellRegistration, error) {
	cfg, err := tx.Configuration()
	if err != nil {
		return shellRegistration{}, err
	}
	value, err := appconfig.Decode(bytes.NewReader(cfg.Value), "json")
	if err != nil {
		return shellRegistration{}, err
	}
	for _, shell := range appconfig.ShellOrigins(value) {
		if shell.Origin == origin {
			if shell.Scope != scope {
				return shellRegistration{}, &Error{Reason: ReasonShellScope}
			}
			generation, err := appconfig.ShellOriginGeneration(tx, origin)
			return shellRegistration{ShellOrigin: shell, generation: generation}, err
		}
	}
	return shellRegistration{}, &Error{Reason: ReasonShellUnregistered}
}

func (s *Service) checkShell(ctx context.Context, ingress Ingress) (shellRegistration, error) {
	var shell shellRegistration
	err := s.store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		shell, err = registeredShell(tx, ingress.ParentOrigin, ingress.ShellScope)
		return err
	})
	return shell, err
}

type shellOpenAuthority struct {
	app.Authority
	service *Service
	shell   shellRegistration
}

func (a shellOpenAuthority) AuthorizeWrite(ctx context.Context, tx app.WriteTx, request domain.Request) error {
	if err := a.Authority.AuthorizeWrite(ctx, tx, request); err != nil {
		return err
	}
	current, err := registeredShell(tx, a.shell.Origin, a.shell.Scope)
	if err == nil && current != a.shell {
		return domain.ErrDenied
	}
	return err
}

func (a shellOpenAuthority) Filter(ctx context.Context, request domain.Request, result domain.Response) (domain.Response, error) {
	result, err := a.Authority.Filter(ctx, request, result)
	if err != nil {
		return result, err
	}
	if err := a.service.guardRenderResult(ctx, request, &result); err != nil {
		return domain.Response{}, err
	}
	return result, nil
}

// GuardReceipt protects retrieval through operation-outcome as well as the
// keyed Open route.
func (l *Lazy) GuardReceipt(ctx context.Context, receipt domain.Receipt) error {
	if receipt.Original.Preconditions["render_principal"] == "" {
		return nil
	}
	if service := l.Peek(); service != nil {
		return service.guardRenderResult(ctx, receipt.Original, receipt.Response)
	}
	return &Error{Reason: ReasonUnknownSession}
}

func (s *Service) guardRenderResult(ctx context.Context, request domain.Request, result *domain.Response) error {
	ref := appauth.CockpitPrincipalRef(ctx)
	if ref == "" || principalDigest(ref) != request.Preconditions["render_principal"] {
		return domain.ErrDenied
	}
	var body struct {
		ID string `json:"session_id"`
	}
	if result == nil || result.Status != 201 || json.Unmarshal(result.Body, &body) != nil {
		return &Error{Reason: ReasonUnknownSession}
	}
	current := s.snapshot(body.ID)
	if current.ID == "" || current.principalRef != ref || !current.live(s.opts.Now()) {
		return &Error{Reason: ReasonClosedSession}
	}
	return s.GuardDelivery(ctx, current.binding.VersionID, current.ID)
}

func (d *delivery) end() {
	d.closed = true
	if d.cancel != nil {
		d.cancel()
	}
}

func (d snapshot) live(now time.Time) bool {
	return !d.closed && now.Before(d.leaseExpires)
}

// MatchesControlIngress fences the control path against mismatched ingress.
func (s *Service) MatchesControlIngress(ctx context.Context, id string, ingress Ingress) bool {
	if s == nil {
		return false
	}
	return s.snapshot(id).matchesControl(ctx, ingress)
}

func (d snapshot) matchesControl(ctx context.Context, ingress Ingress) bool {
	ref := appauth.CockpitPrincipalRef(ctx)
	if d.principalRef == "" {
		return !appauth.IsCockpit(ctx)
	}
	return ref == d.principalRef && ingress.ParentOrigin == d.shell.Origin && ingress.ShellScope == d.shell.Scope
}

func (d snapshot) view(registeredShells []string) *DeliveryView {
	return &DeliveryView{
		ID:               d.ID,
		VersionID:        d.binding.VersionID,
		DocumentID:       d.binding.DocumentID,
		PayloadSHA256:    d.binding.PayloadSHA256,
		DraftID:          d.binding.DraftID,
		DraftRevision:    d.binding.DraftRevision,
		IsDraft:          d.binding.IsDraft,
		ParentOrigin:     d.parentOrigin,
		Remote:           d.remote,
		CompanionLocal:   d.companionLocal,
		OwnerSession:     d.ownerSession,
		PrincipalID:      d.principalID,
		Shell:            d.shell.ShellOrigin,
		RegisteredShells: registeredShells,
		Lifetime:         d.lifetime,
	}
}

func (s *Service) DeliveryWriteDeadline(version, id string) (time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.sessions[id]
	if d == nil || d.closed || d.Binding.VersionID != version || !s.opts.Now().Before(d.LeaseExpires) {
		return time.Time{}, &Error{Reason: ReasonDeniedDelivery}
	}
	if d.principalRef == "" {
		return time.Time{}, nil
	}
	return d.LeaseExpires, nil
}
