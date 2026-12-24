package dolgorae

import (
	"context"
	"os"
	"path/filepath"
	"time"

	appmanager "haeryong.local/haeryong/internal/application/manager"
	"haeryong.local/haeryong/internal/domain"
)

// NewManagerMCPHook constructs a CallerMCPFor callback that issues a private
// attempt-scoped 0600 credential file, attaches `haeryong manager-mcp` as the
// caller-declared stdio MCP server, and revokes + deletes the credential when
// the session finishes. Secret token bytes never appear in argv, env, or logs.
func NewManagerMCPHook(mgr *appmanager.Service, haeryongBinary, credRoot string, ttl time.Duration) func(context.Context, domain.ProviderAttempt, string) (*McpServerInjection, func(), error) {
	return NewManagerMCPHookWithEndpoint(mgr, haeryongBinary, credRoot, ttl, nil)
}

// NewManagerMCPHookWithEndpoint behaves like NewManagerMCPHook and passes the
// running daemon's loopback endpoint via --daemon-endpoint so manager-mcp
// relays tool calls through POST /local/v1/manager/mcp-tool without competing
// for writer.lock (H2).
func NewManagerMCPHookWithEndpoint(mgr *appmanager.Service, haeryongBinary, credRoot string, ttl time.Duration, endpointFunc func() string) func(context.Context, domain.ProviderAttempt, string) (*McpServerInjection, func(), error) {
	if ttl <= 0 {
		ttl = time.Hour
	}
	return func(ctx context.Context, att domain.ProviderAttempt, sessionKind string) (*McpServerInjection, func(), error) {
		if mgr == nil || haeryongBinary == "" || credRoot == "" {
			return nil, nil, nil
		}
		if sessionKind != domain.SessionKindManager && sessionKind != domain.SessionKindWorkspaceWriting {
			return nil, nil, nil
		}
		if err := os.MkdirAll(credRoot, 0o700); err != nil {
			return nil, nil, err
		}
		credPath := filepath.Join(credRoot, att.ID+".cred.json")
		providerID := att.Provider
		if providerID == "" {
			providerID = domain.ProviderCodex
		}
		if _, err := mgr.IssueCredential(ctx, att.ID, providerID, ttl, credPath); err != nil {
			return nil, nil, err
		}
		cleanup := func() {
			_ = mgr.RevokeCredential(context.WithoutCancel(ctx), att.ID)
			_ = os.Remove(credPath)
		}
		args := []string{"manager-mcp", "--credential-file", credPath, "--attempt-id", att.ID}
		if endpointFunc != nil {
			if ep := endpointFunc(); ep != "" {
				args = append(args, "--daemon-endpoint", ep)
			}
		}
		srv := &McpServerInjection{
			Name:    CallerMCPServerName,
			Command: haeryongBinary,
			Args:    args,
			Env:     map[string]string{},
		}
		return srv, cleanup, nil
	}
}
