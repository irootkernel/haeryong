package dolgorae

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Wire types mirroring Dolgorae v2 crates/dolgorae-spi, dolgorae-core, and
// dolgorae-api at pinned commit da6c8a62611ebc54e81fd93601f9765982258c22.

type HealthResponse struct {
	Status     string `json:"status"`
	Version    string `json:"version"`
	APIVersion string `json:"api_version"`
	PID        int    `json:"pid"`
}

type DriverFeatures struct {
	OutputSchema                string `json:"output_schema,omitempty"`
	ModelScope                  string `json:"model_scope,omitempty"`
	EffortScope                 string `json:"effort_scope,omitempty"`
	InteractiveApproval         *bool  `json:"interactive_approval,omitempty"`
	MCPInjection                *bool  `json:"mcp_injection,omitempty"`
	Resume                      *bool  `json:"resume,omitempty"`
	NonPersistentHistory        *bool  `json:"non_persistent_history,omitempty"`
	ReadRoots                   *bool  `json:"read_roots,omitempty"`
	WebToolMode                 string `json:"web_tool_mode,omitempty"`
	WorkspaceFileDeletion       *bool  `json:"workspace_file_deletion,omitempty"`
	CallerMCPAttachVerification *bool  `json:"caller_mcp_attach_verification,omitempty"`
}

type ModelDescriptor struct {
	ID          string   `json:"id"`
	DisplayName string   `json:"display_name"`
	Efforts     []string `json:"efforts,omitempty"`
}

type DriverCapabilities struct {
	DriverID          string            `json:"driver_id"`
	CLIVersion        *string           `json:"cli_version,omitempty"`
	Available         bool              `json:"available"`
	UnavailableReason *string           `json:"unavailable_reason,omitempty"`
	Models            []ModelDescriptor `json:"models,omitempty"`
	MinimumVersion    *string           `json:"minimum_version,omitempty"`
	Features          DriverFeatures    `json:"features"`
}

type CapabilitiesSnapshot struct {
	APIVersion string               `json:"api_version"`
	Drivers    []DriverCapabilities `json:"drivers"`
}

type Constraint[T any] struct {
	Value    T    `json:"value"`
	Required bool `json:"required"`
}

type ToolSurfaceConstraint struct {
	NativeTools       string   `json:"native_tools"`
	AllowedMCPServers []string `json:"allowed_mcp_servers"`
}

type SessionConstraints struct {
	WriteScope           *Constraint[string]                `json:"write_scope,omitempty"`
	ReadScope            *Constraint[string]                `json:"read_scope,omitempty"`
	ReadRoots            *Constraint[[]string]              `json:"read_roots,omitempty"`
	NetworkAccess        *Constraint[bool]                  `json:"network_access,omitempty"`
	NonPersistentHistory *Constraint[bool]                  `json:"non_persistent_history,omitempty"`
	ToolSurface          *Constraint[ToolSurfaceConstraint] `json:"tool_surface,omitempty"`
	ConfigIsolation      *Constraint[bool]                  `json:"config_isolation,omitempty"`
	WebSearch            *Constraint[bool]                  `json:"web_search,omitempty"`
}

type McpServerInjection struct {
	Name    string            `json:"name"`
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

type InlineInstructions struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

type CreateSessionRequest struct {
	Workspace                    string               `json:"workspace"`
	Driver                       *string              `json:"driver,omitempty"`
	InlineInstructions           *InlineInstructions  `json:"inline_instructions,omitempty"`
	Model                        *string              `json:"model,omitempty"`
	Effort                       *string              `json:"effort,omitempty"`
	Access                       string               `json:"access,omitempty"`
	ApprovalPolicy               string               `json:"approval_policy,omitempty"`
	OutputSchema                 json.RawMessage      `json:"output_schema,omitempty"`
	AllowDelegation              bool                 `json:"allow_delegation,omitempty"`
	MailboxTools                 string               `json:"mailbox_tools,omitempty"`
	ContextRefs                  []string             `json:"context_refs,omitempty"`
	Constraints                  SessionConstraints   `json:"constraints"`
	MCPServers                   []McpServerInjection `json:"mcp_servers"`
	RequireMCPAttachVerification *bool                `json:"require_mcp_attach_verification,omitempty"`
}

type EffectiveSetting[T any] struct {
	Value    *T     `json:"value"`
	Evidence string `json:"evidence"`
}

type EffectiveAuthMode struct {
	Value    string `json:"value"`
	Evidence string `json:"evidence"`
}

type ToolSurfaceReport struct {
	NativeTools          *string  `json:"native_tools,omitempty"`
	AllowedMCPServers    []string `json:"allowed_mcp_servers,omitempty"`
	Form                 string   `json:"form,omitempty"`
	Enforcer             string   `json:"enforcer,omitempty"`
	RemainingNativeTools []string `json:"remaining_native_tools,omitempty"`
}

type ConfigIsolationGroup1 struct {
	Isolated               bool     `json:"isolated"`
	HooksRemoved           bool     `json:"hooks_removed"`
	PluginsRemoved         bool     `json:"plugins_removed"`
	UserMCPServersRemoved  bool     `json:"user_mcp_servers_removed"`
	DisabledPluginIDs      []string `json:"disabled_plugin_ids,omitempty"`
	DisabledUserMCPServers []string `json:"disabled_user_mcp_servers,omitempty"`
}

type ConfigIsolationGroup2 struct {
	Isolated                 bool     `json:"isolated"`
	InstructionsRemoved      bool     `json:"instructions_removed"`
	MemoryRemoved            bool     `json:"memory_removed"`
	SkillsRemoved            bool     `json:"skills_removed"`
	LoadedInstructionSources []string `json:"loaded_instruction_sources,omitempty"`
	RemainingSkills          []string `json:"remaining_skills,omitempty"`
}

type ConfigIsolationReport struct {
	Group1 EffectiveSetting[ConfigIsolationGroup1] `json:"group_1"`
	Group2 EffectiveSetting[ConfigIsolationGroup2] `json:"group_2"`
}

type AttachedMcpServer struct {
	Name                       string `json:"name"`
	Attached                   bool   `json:"attached"`
	ToolCount                  int    `json:"tool_count"`
	RunsOutsideProviderSandbox bool   `json:"runs_outside_provider_sandbox"`
}

type ApprovalBehaviorValue struct {
	Policy                  string `json:"policy"`
	ProviderPolicy          string `json:"provider_policy,omitempty"`
	MCPAllowEnforcer        string `json:"mcp_allow_enforcer,omitempty"`
	DeniedInteractionsCount uint64 `json:"denied_interactions_count"`
}

type DriverBinaryIdentity struct {
	Path      *string `json:"path,omitempty"`
	SHA256    *string `json:"sha256,omitempty"`
	Version   *string `json:"version,omitempty"`
	Qualified bool    `json:"qualified"`
}

type OutputSchemaReport struct {
	Configured        bool `json:"configured"`
	NativeEnforcement bool `json:"native_enforcement"`
}

type SessionEffectiveSettings struct {
	WorkingDirectory       EffectiveSetting[string]                `json:"working_directory"`
	WriteScope             EffectiveSetting[string]                `json:"write_scope"`
	ReadScope              EffectiveSetting[string]                `json:"read_scope"`
	ReadRoots              EffectiveSetting[[]string]              `json:"read_roots"`
	NetworkAccess          EffectiveSetting[bool]                  `json:"network_access"`
	Model                  EffectiveSetting[string]                `json:"model"`
	Effort                 EffectiveSetting[string]                `json:"effort"`
	AuthMode               EffectiveAuthMode                       `json:"auth_mode"`
	ToolSurface            EffectiveSetting[ToolSurfaceReport]     `json:"tool_surface"`
	WebSearch              EffectiveSetting[bool]                  `json:"web_search"`
	ConfigIsolation        ConfigIsolationReport                   `json:"config_isolation"`
	MCPServers             EffectiveSetting[[]AttachedMcpServer]   `json:"mcp_servers"`
	ApprovalBehavior       EffectiveSetting[ApprovalBehaviorValue] `json:"approval_behavior"`
	NonPersistentHistory   EffectiveSetting[bool]                  `json:"non_persistent_history"`
	DriverBinary           EffectiveSetting[DriverBinaryIdentity]  `json:"driver_binary"`
	OutputSchema           EffectiveSetting[OutputSchemaReport]    `json:"output_schema"`
	MailboxOutputAvailable EffectiveSetting[bool]                  `json:"mailbox_output_available"`
}

type LeaderExitStatus struct {
	Kind   string `json:"kind"`
	Code   *int   `json:"code,omitempty"`
	Signal *int   `json:"signal,omitempty"`
}

type ExitProof struct {
	PGID       *uint32          `json:"pgid,omitempty"`
	LeaderExit LeaderExitStatus `json:"leader_exit"`
	PGIDEmpty  string           `json:"pgid_empty"`
}

type SessionSnapshot struct {
	SessionID         string                   `json:"session_id"`
	RootSessionID     string                   `json:"root_session_id,omitempty"`
	Driver            string                   `json:"driver"`
	Model             *string                  `json:"model,omitempty"`
	Effort            *string                  `json:"effort,omitempty"`
	Workspace         string                   `json:"workspace"`
	Status            string                   `json:"status"`
	Access            string                   `json:"access,omitempty"`
	ApprovalPolicy    string                   `json:"approval_policy,omitempty"`
	InstructionName   *string                  `json:"instruction_name,omitempty"`
	InstructionSHA256 *string                  `json:"instruction_sha256,omitempty"`
	ActiveTurnID      *string                  `json:"active_turn_id,omitempty"`
	ContextRefs       []string                 `json:"context_refs,omitempty"`
	EffectiveSettings SessionEffectiveSettings `json:"effective_settings"`
	ExitProof         *ExitProof               `json:"exit_proof,omitempty"`
	HeadCursor        string                   `json:"head_cursor,omitempty"`
	Revision          uint64                   `json:"revision,omitempty"`
}

type ListSessionsResponse struct {
	Sessions []SessionSnapshot `json:"sessions"`
}

type PurgeSessionResponse struct {
	SessionID              string `json:"session_id"`
	Purged                 bool   `json:"purged"`
	PurgedAt               string `json:"purged_at"`
	DeletedEvents          uint64 `json:"deleted_events"`
	DeletedTurns           uint64 `json:"deleted_turns"`
	DeletedInteractions    uint64 `json:"deleted_interactions"`
	DeletedMailboxMessages uint64 `json:"deleted_mailbox_messages"`
	DeletedArtifacts       uint64 `json:"deleted_artifacts"`
}

type SubmitTurnRequest struct {
	Text   string  `json:"text"`
	Effort *string `json:"effort,omitempty"`
}

type TurnAccepted struct {
	SessionID     string `json:"session_id"`
	TurnID        string `json:"turn_id"`
	Revision      uint64 `json:"revision"`
	HeadCursor    string `json:"head_cursor"`
	EffortApplied *bool  `json:"effort_applied,omitempty"`
}

type TurnRecord struct {
	TurnID                     string          `json:"turn_id"`
	SessionID                  string          `json:"session_id"`
	SessionGeneration          uint64          `json:"session_generation"`
	Status                     string          `json:"status"`
	CreatedAt                  string          `json:"created_at"`
	CompletedAt                *string         `json:"completed_at,omitempty"`
	ErrorCode                  *string         `json:"error_code,omitempty"`
	ErrorMessage               *string         `json:"error_message,omitempty"`
	ErrorDetails               json.RawMessage `json:"error_details,omitempty"`
	DeniedInteractionsCount    uint64          `json:"denied_interactions_count"`
	DeliveredMailboxMessageIDs []string        `json:"delivered_mailbox_message_ids,omitempty"`
}

type TurnListResponse struct {
	SessionID  string       `json:"session_id"`
	Revision   uint64       `json:"revision"`
	HeadCursor string       `json:"head_cursor"`
	Turns      []TurnRecord `json:"turns"`
}

type ArtifactRef struct {
	ArtifactID string `json:"artifact_id"`
	SHA256     string `json:"sha256"`
	MediaType  string `json:"media_type"`
	ByteLen    uint64 `json:"byte_len"`
}

type TurnAssistantOutput struct {
	Cursor                  string          `json:"cursor"`
	CreatedAt               string          `json:"created_at"`
	ItemID                  *string         `json:"item_id,omitempty"`
	InlineText              *string         `json:"inline_text,omitempty"`
	Artifact                *ArtifactRef    `json:"artifact,omitempty"`
	StructuredOutput        json.RawMessage `json:"structured_output,omitempty"`
	StructuredOutputOmitted bool            `json:"structured_output_omitted,omitempty"`
}

type TimelineItem struct {
	Cursor     string          `json:"cursor"`
	TurnID     *string         `json:"turn_id,omitempty"`
	Kind       string          `json:"kind"`
	CreatedAt  string          `json:"created_at"`
	InlineText *string         `json:"inline_text,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
	Artifact   *ArtifactRef    `json:"artifact,omitempty"`
}

type TimelinePage struct {
	SessionID     string         `json:"session_id"`
	Revision      uint64         `json:"revision"`
	HeadCursor    string         `json:"head_cursor"`
	HighestCursor string         `json:"highest_cursor"`
	NextPageToken *string        `json:"next_page_token,omitempty"`
	Items         []TimelineItem `json:"items"`
}

type TurnResult struct {
	SessionID             string               `json:"session_id"`
	Revision              uint64               `json:"revision"`
	HeadCursor            string               `json:"head_cursor"`
	Turn                  TurnRecord           `json:"turn"`
	AssistantMessage      *TurnAssistantOutput `json:"assistant_message,omitempty"`
	AssistantOutputPruned bool                 `json:"assistant_output_pruned"`
}

type PostMailboxRequest struct {
	FromSessionID *string  `json:"from_session_id,omitempty"`
	Kind          string   `json:"kind"`
	Subject       *string  `json:"subject,omitempty"`
	Body          string   `json:"body"`
	ArtifactIDs   []string `json:"artifact_ids"`
}

type MailboxMessage struct {
	MessageID         string       `json:"message_id"`
	Cursor            string       `json:"cursor"`
	SessionID         string       `json:"session_id"`
	FromSessionID     *string      `json:"from_session_id,omitempty"`
	Kind              string       `json:"kind"`
	SenderKind        string       `json:"sender_kind"`
	Subject           *string      `json:"subject,omitempty"`
	InlineBody        *string      `json:"inline_body,omitempty"`
	Artifact          *ArtifactRef `json:"artifact,omitempty"`
	DeliveredInTurnID *string      `json:"delivered_in_turn_id,omitempty"`
	CreatedAt         string       `json:"created_at"`
}

type MailboxPage struct {
	HighestCursor string           `json:"highest_cursor"`
	NextPageToken *string          `json:"next_page_token,omitempty"`
	Messages      []MailboxMessage `json:"messages"`
}

type WaitSessionsRequest struct {
	SessionIDs []string `json:"session_ids"`
	Mode       string   `json:"mode"`
	TimeoutMS  uint64   `json:"timeout_ms"`
}

type WaitSessionsResponse struct {
	CompletedSessionIDs []string          `json:"completed_session_ids"`
	TimedOut            bool              `json:"timed_out"`
	Sessions            []SessionSnapshot `json:"sessions"`
}

type AcquireLeaseRequest struct {
	Workspace string `json:"workspace"`
	SessionID string `json:"session_id"`
}

type WriterLease struct {
	Workspace       string `json:"workspace"`
	HolderSessionID string `json:"holder_session_id"`
	AcquiredAt      string `json:"acquired_at"`
}

type ErrorEnvelope struct {
	Error struct {
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Details json.RawMessage `json:"details,omitempty"`
	} `json:"error"`
}

// APIError preserves Dolgorae's canonical error code and any nested native
// error code returned by the driver (N14).
type APIError struct {
	HTTPStatus      int
	Code            string
	DriverErrorKind string
	NativeCode      string
	Message         string
}

func (e *APIError) Error() string {
	if e.NativeCode != "" {
		return fmt.Sprintf("dolgorae %s (native=%s): %s", e.Code, e.NativeCode, e.Message)
	}
	if e.Code != "" {
		return fmt.Sprintf("dolgorae %s: %s", e.Code, e.Message)
	}
	return fmt.Sprintf("dolgorae http %d: %s", e.HTTPStatus, e.Message)
}

type SSEEvent struct {
	ID    string
	Event string
	Data  string
}

// Client speaks Dolgorae's /v2 HTTP/1.1 JSON + SSE API over an injectable
// RoundTripper (production uses a Unix domain socket; unit tests use an
// in-memory RoundTripper with zero OS sockets).
type Client struct {
	BaseURL string
	HTTP    *http.Client
	Secrets []string
}

// NewUnixClient creates a Client talking to a local Dolgorae Unix domain socket.
func NewUnixClient(socketPath string) *Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		},
	}
	return &Client{
		BaseURL: "http://dolgorae.local",
		HTTP:    &http.Client{Transport: tr},
	}
}

// NewClient creates a Client using the supplied RoundTripper (ideal for offline tests).
func NewClient(rt http.RoundTripper) *Client {
	return &Client{
		BaseURL: "http://dolgorae.local",
		HTTP:    &http.Client{Transport: rt},
	}
}

func (c *Client) baseURL() string {
	if c.BaseURL != "" {
		return strings.TrimRight(c.BaseURL, "/")
	}
	return "http://dolgorae.local"
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) doJSON(ctx context.Context, method, path string, reqBody, respBody any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		raw, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL()+path, bodyReader)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return errors.New(RedactSecrets(err.Error(), c.Secrets))
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return errors.New(RedactSecrets(err.Error(), c.Secrets))
	}
	if resp.StatusCode >= 400 {
		return c.parseError(resp.StatusCode, data)
	}
	if respBody == nil || len(bytes.TrimSpace(data)) == 0 {
		return nil
	}
	return json.Unmarshal(data, respBody)
}

func (c *Client) parseError(status int, data []byte) error {
	apiErr := &APIError{HTTPStatus: status, Code: "INTERNAL_ERROR"}
	var env ErrorEnvelope
	if json.Unmarshal(data, &env) == nil && env.Error.Code != "" {
		apiErr.Code = env.Error.Code
		apiErr.Message = RedactSecrets(env.Error.Message, c.Secrets)
		if len(env.Error.Details) > 0 {
			var details struct {
				DriverErrorKind string `json:"driver_error_kind"`
				NativeCode      string `json:"native_code"`
			}
			if json.Unmarshal(env.Error.Details, &details) == nil {
				apiErr.DriverErrorKind = details.DriverErrorKind
				apiErr.NativeCode = details.NativeCode
			}
		}
		return apiErr
	}
	apiErr.Message = RedactSecrets(strings.TrimSpace(string(data)), c.Secrets)
	return apiErr
}

func (c *Client) Health(ctx context.Context) (HealthResponse, error) {
	var out HealthResponse
	err := c.doJSON(ctx, http.MethodGet, "/v2/health", nil, &out)
	return out, err
}

func (c *Client) Capabilities(ctx context.Context) (CapabilitiesSnapshot, error) {
	var out CapabilitiesSnapshot
	err := c.doJSON(ctx, http.MethodGet, "/v2/capabilities", nil, &out)
	return out, err
}

func (c *Client) CreateSession(ctx context.Context, req CreateSessionRequest) (SessionSnapshot, error) {
	var out SessionSnapshot
	err := c.doJSON(ctx, http.MethodPost, "/v2/sessions", req, &out)
	return out, err
}

func (c *Client) GetSession(ctx context.Context, sessionID string) (SessionSnapshot, error) {
	var out SessionSnapshot
	err := c.doJSON(ctx, http.MethodGet, "/v2/sessions/"+url.PathEscape(sessionID), nil, &out)
	return out, err
}

func (c *Client) ListSessions(ctx context.Context, contextRef, status string) ([]SessionSnapshot, error) {
	q := url.Values{}
	if contextRef != "" {
		q.Set("context_ref", contextRef)
	}
	if status != "" {
		q.Set("status", status)
	}
	path := "/v2/sessions"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out ListSessionsResponse
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out.Sessions, err
}

func (c *Client) CloseSession(ctx context.Context, sessionID string) (SessionSnapshot, error) {
	var out SessionSnapshot
	err := c.doJSON(ctx, http.MethodDelete, "/v2/sessions/"+url.PathEscape(sessionID), nil, &out)
	return out, err
}

func (c *Client) PurgeSession(ctx context.Context, sessionID string) (PurgeSessionResponse, error) {
	var out PurgeSessionResponse
	err := c.doJSON(ctx, http.MethodPost, "/v2/sessions/"+url.PathEscape(sessionID)+"/purge", nil, &out)
	return out, err
}

func (c *Client) SubmitTurn(ctx context.Context, sessionID string, req SubmitTurnRequest) (TurnAccepted, error) {
	var out TurnAccepted
	err := c.doJSON(ctx, http.MethodPost, "/v2/sessions/"+url.PathEscape(sessionID)+"/turns", req, &out)
	return out, err
}

func (c *Client) ListTurns(ctx context.Context, sessionID string) (TurnListResponse, error) {
	var out TurnListResponse
	err := c.doJSON(ctx, http.MethodGet, "/v2/sessions/"+url.PathEscape(sessionID)+"/turns", nil, &out)
	return out, err
}

func (c *Client) GetTurn(ctx context.Context, sessionID, turnID string) (TurnRecord, error) {
	var out TurnRecord
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/turns/" + url.PathEscape(turnID)
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) GetTurnResult(ctx context.Context, sessionID, turnID string) (TurnResult, error) {
	var out TurnResult
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/turns/" + url.PathEscape(turnID) + "/result"
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) InterruptTurn(ctx context.Context, sessionID, turnID string) error {
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/turns/" + url.PathEscape(turnID) + "/interrupt"
	return c.doJSON(ctx, http.MethodPost, path, nil, nil)
}

func (c *Client) PostMailbox(ctx context.Context, sessionID string, req PostMailboxRequest) (MailboxMessage, error) {
	if req.ArtifactIDs == nil {
		req.ArtifactIDs = []string{}
	}
	var out MailboxMessage
	err := c.doJSON(ctx, http.MethodPost, "/v2/sessions/"+url.PathEscape(sessionID)+"/mailbox", req, &out)
	return out, err
}

func (c *Client) ListMailbox(ctx context.Context, sessionID string) (MailboxPage, error) {
	return c.ListMailboxPage(ctx, sessionID, "", 100)
}

func (c *Client) ListMailboxPage(ctx context.Context, sessionID, pageToken string, limit int) (MailboxPage, error) {
	q := url.Values{}
	if pageToken != "" {
		q.Set("page_token", pageToken)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/mailbox"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out MailboxPage
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) ListTimeline(ctx context.Context, sessionID, pageToken string, limit int) (TimelinePage, error) {
	q := url.Values{}
	if pageToken != "" {
		q.Set("page_token", pageToken)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/timeline"
	if encoded := q.Encode(); encoded != "" {
		path += "?" + encoded
	}
	var out TimelinePage
	err := c.doJSON(ctx, http.MethodGet, path, nil, &out)
	return out, err
}

func (c *Client) WaitSessions(ctx context.Context, req WaitSessionsRequest) (WaitSessionsResponse, error) {
	var out WaitSessionsResponse
	err := c.doJSON(ctx, http.MethodPost, "/v2/sessions/wait", req, &out)
	return out, err
}

func (c *Client) AcquireLease(ctx context.Context, workspace, sessionID string) (WriterLease, error) {
	var out WriterLease
	err := c.doJSON(ctx, http.MethodPost, "/v2/workspaces/lease", AcquireLeaseRequest{Workspace: workspace, SessionID: sessionID}, &out)
	return out, err
}

func (c *Client) ReleaseLease(ctx context.Context, workspace, sessionID string) error {
	q := url.Values{"workspace": {workspace}, "session_id": {sessionID}}
	return c.doJSON(ctx, http.MethodDelete, "/v2/workspaces/lease?"+q.Encode(), nil, nil)
}

// GetArtifact fetches a complete content-addressed artifact (>256 KiB turn
// outputs) via GET /v2/artifacts/{artifact_id} in bounded chunks and verifies
// x-dolgorae-sha256 when provided (F12).
func (c *Client) GetArtifact(ctx context.Context, ref ArtifactRef) ([]byte, error) {
	const chunkSize = 262144
	var out []byte
	var expectedSHA string
	var offset uint64
	for {
		q := url.Values{
			"offset":    {strconv.FormatUint(offset, 10)},
			"max_bytes": {strconv.Itoa(chunkSize)},
		}
		path := "/v2/artifacts/" + url.PathEscape(ref.ArtifactID) + "?" + q.Encode()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+path, nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, errors.New(RedactSecrets(err.Error(), c.Secrets))
		}
		data, readErr := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, errors.New(RedactSecrets(readErr.Error(), c.Secrets))
		}
		if resp.StatusCode >= 400 {
			return nil, c.parseError(resp.StatusCode, data)
		}
		if hdr := strings.TrimSpace(resp.Header.Get("x-dolgorae-sha256")); hdr != "" && expectedSHA == "" {
			expectedSHA = hdr
		}
		if len(data) == 0 {
			break
		}
		out = append(out, data...)
		offset += uint64(len(data))
		if ref.ByteLen > 0 && offset >= ref.ByteLen {
			break
		}
		if len(data) < chunkSize {
			break
		}
	}
	if ref.ByteLen > 0 && uint64(len(out)) != ref.ByteLen {
		return nil, fmt.Errorf("dolgorae artifact %s truncated: got %d of %d bytes", ref.ArtifactID, len(out), ref.ByteLen)
	}
	wantSHA := ref.SHA256
	if wantSHA == "" {
		wantSHA = expectedSHA
	}
	if wantSHA != "" {
		sum := sha256.Sum256(out)
		if hex.EncodeToString(sum[:]) != wantSHA {
			return nil, fmt.Errorf("dolgorae artifact %s digest mismatch", ref.ArtifactID)
		}
	}
	return out, nil
}

// StreamEvents opens GET /v2/sessions/{id}/events and delivers parsed SSE
// frames to handler until EOF, handler error, or context cancellation.
func (c *Client) StreamEvents(ctx context.Context, sessionID, afterCursor string, handler func(SSEEvent) error) error {
	path := "/v2/sessions/" + url.PathEscape(sessionID) + "/events"
	if afterCursor != "" {
		path += "?after=" + url.QueryEscape(afterCursor)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL()+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "text/event-stream")
	if afterCursor != "" {
		req.Header.Set("Last-Event-ID", afterCursor)
	}
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return errors.New(RedactSecrets(err.Error(), c.Secrets))
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		data, _ := io.ReadAll(resp.Body)
		return c.parseError(resp.StatusCode, data)
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 16*1024), 4*1024*1024)
	var cur SSEEvent
	var dataLines []string
	flush := func() error {
		if cur.ID == "" && cur.Event == "" && len(dataLines) == 0 {
			return nil
		}
		cur.Data = strings.Join(dataLines, "\n")
		ev := cur
		cur = SSEEvent{}
		dataLines = nil
		if handler != nil {
			return handler(ev)
		}
		return nil
	}
	for scanner.Scan() {
		line := scanner.Text()
		if line == "" {
			if err := flush(); err != nil {
				return err
			}
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, val, ok := strings.Cut(line, ":")
		if !ok {
			field, val = line, ""
		}
		val = strings.TrimPrefix(val, " ")
		switch field {
		case "id":
			cur.ID = val
		case "event":
			cur.Event = val
		case "data":
			dataLines = append(dataLines, val)
		}
	}
	if err := scanner.Err(); err != nil {
		return errors.New(RedactSecrets(err.Error(), c.Secrets))
	}
	return flush()
}
