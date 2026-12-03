package render

import (
	"context"
	"sync"
	"time"

	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/domain"
)

// Lazy defers renderer construction to the first render use: ordinary
// daemon operation and untagged headless tests never initialize per-user
// origin state.
type Lazy struct {
	mu            sync.Mutex
	new           func() (*Service, error)
	service       *Service
	err           error
	closed        bool
	principalEnds *PrincipalEnds
}

// NewLazy wraps a constructor; a nil constructor reports an honest
// renderer-unavailable error on first use.
func NewLazy(new func() (*Service, error)) *Lazy {
	return NewLazyWithPrincipalEnds(new, nil)
}

func NewLazyWithPrincipalEnds(new func() (*Service, error), principalEnds *PrincipalEnds) *Lazy {
	if principalEnds == nil {
		principalEnds = &PrincipalEnds{}
	}
	return &Lazy{new: new, principalEnds: principalEnds}
}

// Get returns the shared service, constructing it at most once.
func (l *Lazy) Get() (*Service, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil, &Error{Reason: ReasonClosedSession}
	}
	if l.service != nil {
		return l.service, nil
	}
	if l.err != nil {
		return nil, l.err
	}
	if l.new == nil {
		l.err = &Error{Reason: ReasonUnsupportedAccount}
		return nil, l.err
	}
	service, err := l.new()
	if err != nil {
		l.err = err
		return nil, err
	}
	service.opts.PrincipalEnds = l.principalEnds
	l.service = service
	return service, nil
}

// EndPrincipal fences Open even before the renderer has been constructed,
// or when constructing it is unavailable. It never opens renderer state.
func (l *Lazy) EndPrincipal(ctx context.Context) error {
	ref := appauth.CockpitPrincipalRef(ctx)
	if ref == "" {
		return domain.ErrDenied
	}
	l.mu.Lock()
	service := l.service
	if service == nil {
		lock := l.principalEnds.principalLock(ref)
		lock.Lock()
		l.principalEnds.remember(ref, time.Now(), max(endedRefTTL, defaultLease, defaultHandoffTTL))
		lock.Unlock()
	}
	l.mu.Unlock()
	if service != nil {
		service.endPrincipal(ref)
	}
	return nil
}

// Shutdown does not initialize an unused renderer or its origin state.
func (l *Lazy) Shutdown() error {
	l.mu.Lock()
	l.closed = true
	service := l.service
	l.mu.Unlock()
	if service == nil {
		return nil
	}
	return service.Shutdown()
}

// Unavailable reports missing configuration, shutdown or any known constructor
// failure without invoking the factory or creating app state.
func (l *Lazy) Unavailable() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed || l.new == nil || l.err != nil
}

// Peek returns the initialized service without invoking the constructor or
// creating app state.
func (l *Lazy) Peek() *Service {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed {
		return nil
	}
	return l.service
}

// Context carries the lazy facade through adapters without forcing use.
func (l *Lazy) Context() context.Context { return context.Background() }
