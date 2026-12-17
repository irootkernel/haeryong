package auth

import (
	"context"
	"strings"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type cockpitKey struct{}
type cockpitRemoteKey struct{}

type cockpitBinding struct {
	instance, principal, library, epoch, ref string
}

func IsCockpit(ctx context.Context) bool {
	_, ok := ctx.Value(cockpitKey{}).(cockpitBinding)
	return ok
}

func WithCockpitRemote(ctx context.Context) context.Context {
	return context.WithValue(ctx, cockpitRemoteKey{}, true)
}

func IsCockpitRemote(ctx context.Context) bool {
	remote, _ := ctx.Value(cockpitRemoteKey{}).(bool)
	return remote
}

// AdmitCockpit is called by the peer-verified socket ingress after issuing a
// server request ID. Commit the private audit before admitting any effects.
func (s *Service) AdmitCockpit(ctx context.Context, audit domain.CockpitRequestAudit) (context.Context, error) {
	if s.CockpitInstance == "" || s.CockpitAllows == nil {
		return ctx, domain.ErrDenied
	}
	var binding cockpitBinding
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		state, err := tx.AuthState()
		if err != nil {
			return err
		}
		binding = cockpitBinding{instance: s.CockpitInstance, principal: state.OwnerID, library: state.LibraryID, epoch: state.AuthEpoch}
		if audit.PrincipalRef != nil {
			binding.ref = *audit.PrincipalRef
		}
		audit.PrincipalID = binding.principal
		audit.RecordedAtMS = s.now().UnixMilli()
		return tx.PutCockpitRequestAudit(audit)
	})
	if err != nil {
		return ctx, err
	}
	return context.WithValue(ctx, cockpitKey{}, binding), nil
}

func (s *Service) authenticateCockpit(tx app.WriteTx, b cockpitBinding) (domain.Session, error) {
	state, err := tx.AuthState()
	if err != nil {
		return domain.Session{}, err
	}
	if b.instance != s.CockpitInstance || b.principal != state.OwnerID || b.library != state.LibraryID || b.epoch != state.AuthEpoch {
		return domain.Session{}, sec.ErrRevoked
	}
	return domain.Session{
		ID: b.instance, PrincipalID: b.principal, LibraryID: b.library, AuthEpoch: b.epoch,
		Cockpit: true, Scope: domain.CredentialScope{Kind: "owner"},
	}, nil
}

func (s *Service) cockpitCeiling(ctx context.Context, r domain.Request) error {
	if !IsCockpit(ctx) {
		return nil
	}
	path := strings.SplitN(r.Target, "?", 2)[0]
	if s.CockpitAllows == nil || !s.CockpitAllows(r.Method, path) {
		return domain.ErrDenied
	}
	if IsCockpitRemote(ctx) && (s.CockpitAllowsRemote == nil || !s.CockpitAllowsRemote(r.Method, path)) {
		return domain.ErrDenied
	}
	return nil
}

// DeliveryAuthority keeps the original session ID for page-context freshness
// while binding a cockpit delivery to the exact authority that created it.
func DeliveryAuthority(writer domain.Session) (kind, id string) {
	if writer.Cockpit {
		return "cockpit", writer.ID + ":" + writer.LibraryID + ":" + writer.AuthEpoch
	}
	return writer.Scope.Kind, writer.ID
}

// CockpitPrincipalRef returns only the validated ref admitted by the
// peer-verified edge. A request header by itself confers no authority.
func CockpitPrincipalRef(ctx context.Context) string {
	binding, _ := ctx.Value(cockpitKey{}).(cockpitBinding)
	return binding.ref
}

type remoteManagementKey struct{}

func WithRemoteManagement(ctx context.Context) context.Context {
	return context.WithValue(ctx, remoteManagementKey{}, true)
}

func RestrictedConfigurationIngress(ctx context.Context) bool {
	remote, _ := ctx.Value(remoteManagementKey{}).(bool)
	return remote || IsCockpit(ctx)
}
