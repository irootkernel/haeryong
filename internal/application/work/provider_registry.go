package work

import (
	"context"
	"encoding/json"
	"sync"

	"haeryong.local/haeryong/internal/domain"
)

// ProviderIdentityFn computes the provider-specific semantic request SHA-256
// for a principal, target, invocation and captured reads.
type ProviderIdentityFn func(principal string, target json.RawMessage, invocation domain.ProviderInvocation, reads []domain.CapturedRead) (string, error)

// ProviderEntry binds a registered provider's immutable declaration to its
// runtime driver, request-identity function and status probe.
type ProviderEntry struct {
	Declaration domain.ProviderDeclaration
	Driver      ProviderDriver
	Identity    ProviderIdentityFn
	Status      func(context.Context) domain.ProviderStatus
}

// ProviderRegistry selects drivers, identity functions and status probes by
// canonical final model provider ID. Registration order is preserved for
// deterministic status listing.
type ProviderRegistry struct {
	mu      sync.RWMutex
	order   []string
	entries map[string]ProviderEntry
}

// NewProviderRegistry constructs a registry pre-populated with entries.
func NewProviderRegistry(entries ...ProviderEntry) *ProviderRegistry {
	r := &ProviderRegistry{entries: map[string]ProviderEntry{}}
	for _, entry := range entries {
		if err := r.Register(entry); err != nil {
			panic(err)
		}
	}
	return r
}

// Register validates and inserts entry into the registry.
func (r *ProviderRegistry) Register(entry ProviderEntry) error {
	decl := entry.Declaration
	if !domain.ValidProviderID(decl.ID) {
		return domain.ErrProviderInvalid
	}
	if decl.TransportID != "" && !domain.ValidProviderID(decl.TransportID) {
		return domain.ErrProviderInvalid
	}
	if len(decl.AuthModes) == 0 || len(decl.ApprovalPolicies) == 0 {
		return domain.ErrProviderInvalid
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entries == nil {
		r.entries = map[string]ProviderEntry{}
	}
	if _, exists := r.entries[decl.ID]; exists {
		return domain.ErrProviderDuplicate
	}
	r.entries[decl.ID] = entry
	r.order = append(r.order, decl.ID)
	return nil
}

// Lookup returns the registered entry for provider id.
func (r *ProviderRegistry) Lookup(id string) (ProviderEntry, bool) {
	if r == nil || id == "" {
		return ProviderEntry{}, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	entry, ok := r.entries[id]
	return entry, ok
}

// Driver returns the driver registered for provider id.
func (r *ProviderRegistry) Driver(id string) (ProviderDriver, bool) {
	entry, ok := r.Lookup(id)
	if !ok || entry.Driver == nil {
		return nil, false
	}
	return entry.Driver, true
}

// Identity returns the request-identity function registered for provider id.
func (r *ProviderRegistry) Identity(id string) (ProviderIdentityFn, bool) {
	entry, ok := r.Lookup(id)
	if !ok {
		return nil, false
	}
	if entry.Identity != nil {
		return entry.Identity, true
	}
	pid := entry.Declaration.ID
	return func(principal string, target json.RawMessage, invocation domain.ProviderInvocation, reads []domain.CapturedRead) (string, error) {
		return domain.ProviderSemanticRequestSHA(pid, principal, target, invocation, reads)
	}, true
}

// Has reports whether id is registered.
func (r *ProviderRegistry) Has(id string) bool {
	_, ok := r.Lookup(id)
	return ok
}

// DefaultID returns the first registered provider ID, or "" if empty.
func (r *ProviderRegistry) DefaultID() string {
	if r == nil {
		return ""
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.order) == 0 {
		return ""
	}
	return r.order[0]
}

// Declarations returns a pure domain declaration registry preserving order.
func (r *ProviderRegistry) Declarations() *domain.ProviderRegistry {
	if r == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	decls := make([]domain.ProviderDeclaration, 0, len(r.order))
	for _, id := range r.order {
		decls = append(decls, r.entries[id].Declaration)
	}
	return domain.NewProviderRegistry(decls...)
}

// StatusList probes each registered provider in deterministic registration order
// and returns its truthful status, version and transport identity.
func (r *ProviderRegistry) StatusList(ctx context.Context) domain.ProviderStatusList {
	if r == nil {
		return domain.ProviderStatusList{Items: []domain.ProviderStatus{}}
	}
	r.mu.RLock()
	entries := make([]ProviderEntry, 0, len(r.order))
	for _, id := range r.order {
		entries = append(entries, r.entries[id])
	}
	r.mu.RUnlock()
	items := make([]domain.ProviderStatus, 0, len(entries))
	for _, entry := range entries {
		var status domain.ProviderStatus
		if entry.Status != nil {
			status = entry.Status(ctx)
		} else {
			status = domain.ProviderStatus{
				Provider:       entry.Declaration.ID,
				TransportID:    entry.Declaration.EffectiveTransportID(),
				State:          "provider_error",
				Reason:         "transport_unavailable",
				Authentication: "unknown",
				Models:         []string{},
			}
		}
		if status.Provider == "" {
			status.Provider = entry.Declaration.ID
		}
		if status.TransportID == "" {
			status.TransportID = entry.Declaration.EffectiveTransportID()
		}
		if status.Models == nil {
			status.Models = []string{}
		}
		items = append(items, status)
	}
	return domain.ProviderStatusList{Items: items}
}
