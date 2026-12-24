package manager

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

const (
	mcpProtocolVersion = "2024-11-05"
	maxMCPMessageBytes = 4 * 1024 * 1024
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type mcpCallParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments,omitempty"`
}

type mcpContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type mcpCallResult struct {
	Content []mcpContent `json:"content"`
	IsError bool         `json:"isError,omitempty"`
}

// evidenceArraySchema exposes the exact FindingEvidence item shape so manager
// models do not guess unsupported fields like line/excerpt and hit INVALID_ARGUMENT.
func evidenceArraySchema() map[string]any {
	return map[string]any{
		"type":     "array",
		"minItems": 1,
		"items": map[string]any{
			"type": "object",
			"properties": map[string]any{
				"kind":            map[string]any{"type": "string", "description": "Evidence kind, e.g. explanation_text."},
				"basis":           map[string]any{"type": "string"},
				"read_id":         map[string]any{"type": "string"},
				"input_origin":    map[string]any{"type": "string"},
				"target_set_id":   map[string]any{"type": "string"},
				"source_id":       map[string]any{"type": "string"},
				"version_id":      map[string]any{"type": "string"},
				"page_path":       map[string]any{"type": "string"},
				"region_id":       map[string]any{"type": "string"},
				"path":            map[string]any{"type": "string"},
				"snapshot_sha256": map[string]any{"type": "string"},
				"byte_size":       map[string]any{"type": "integer"},
			},
			"required":             []string{"kind", "version_id"},
			"additionalProperties": false,
		},
	}
}

// ManagerTools returns the closed, bounded tool list served by the manager MCP server.
func ManagerTools() []mcpTool {
	return []mcpTool{
		{
			Name:        "search",
			Description: "Paginated text and region search across non-Trash projects.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query":      map[string]any{"type": "string"},
					"project_id": map[string]any{"type": "string"},
					"purpose":    map[string]any{"type": "string"},
					"topic":      map[string]any{"type": "string"},
					"lifecycle":  map[string]any{"type": "string", "enum": []string{"active", "archived", "all"}},
					"versions":   map[string]any{"type": "string", "enum": []string{"latest", "all"}},
					"kind":       map[string]any{"type": "string", "enum": []string{"document", "page", "region", "source", "attachment"}},
					"limit":      map[string]any{"type": "integer", "minimum": 1, "maximum": domain.ManagerMaxLimit},
					"max_bytes":  map[string]any{"type": "integer", "minimum": 1, "maximum": domain.ManagerMaxBytes},
					"cursor":     map[string]any{"type": "string"},
				},
				"required":             []string{"query"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "list_documents",
			Description: "List non-Trash documents by project, topic, purpose, and lifecycle.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id": map[string]any{"type": "string"},
					"topic":      map[string]any{"type": "string"},
					"purpose":    map[string]any{"type": "string"},
					"lifecycle":  map[string]any{"type": "string", "enum": []string{"active", "archived"}},
					"limit":      map[string]any{"type": "integer", "minimum": 1, "maximum": domain.ManagerMaxLimit},
					"cursor":     map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "list_versions",
			Description: "List immutable versions of a non-Trash document.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"document_id": map[string]any{"type": "string"},
					"limit":       map[string]any{"type": "integer", "minimum": 1, "maximum": domain.ManagerMaxLimit},
					"cursor":      map[string]any{"type": "string"},
				},
				"required":             []string{"document_id"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "list_pages",
			Description: "List indexed pages (and optional regions) or directory file entries for a version.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"version_id":      map[string]any{"type": "string"},
					"scope":           map[string]any{"type": "string", "enum": []string{"pages", "files"}},
					"directory":       map[string]any{"type": "string"},
					"kind":            map[string]any{"type": "string", "enum": []string{"file", "directory", "symlink"}},
					"include_regions": map[string]any{"type": "boolean"},
					"limit":           map[string]any{"type": "integer", "minimum": 1, "maximum": domain.ManagerMaxLimit},
					"cursor":          map[string]any{"type": "string"},
				},
				"required":             []string{"version_id"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "read_page_region",
			Description: "Read bounded text from a page or region of a version.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"version_id":   map[string]any{"type": "string"},
					"page_path":    map[string]any{"type": "string"},
					"region_id":    map[string]any{"type": "string"},
					"offset_bytes": map[string]any{"type": "integer", "minimum": 0},
					"max_bytes":    map[string]any{"type": "integer", "minimum": 1, "maximum": domain.ManagerMaxBytes},
				},
				"required":             []string{"version_id", "page_path"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "read_file_lines",
			Description: "Stream exact stored file bytes by 1-based inclusive line range with stable line numbers.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"version_id": map[string]any{"type": "string"},
					"path":       map[string]any{"type": "string"},
					"start_line": map[string]any{"type": "integer", "minimum": 1},
					"end_line":   map[string]any{"type": "integer", "minimum": 1},
					"max_bytes":  map[string]any{"type": "integer", "minimum": 1, "maximum": domain.ManagerMaxBytes},
				},
				"required":             []string{"version_id", "path"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "list_relations_and_topics",
			Description: "List accepted relation overlays and topic assignments across non-Trash documents.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"document_id": map[string]any{"type": "string"},
					"version_id":  map[string]any{"type": "string"},
					"page_path":   map[string]any{"type": "string"},
					"region_id":   map[string]any{"type": "string"},
					"kind":        map[string]any{"type": "string", "enum": []string{"related_explanation", "topic_assignment"}},
					"limit":       map[string]any{"type": "integer", "minimum": 1, "maximum": domain.ManagerMaxLimit},
					"cursor":      map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "list_backlinks",
			Description: "List incoming pinned references to a version, page, or region excluding Trash.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"version_id": map[string]any{"type": "string"},
					"page_path":  map[string]any{"type": "string"},
					"region_id":  map[string]any{"type": "string"},
					"limit":      map[string]any{"type": "integer", "minimum": 1, "maximum": domain.ManagerMaxLimit},
					"cursor":     map[string]any{"type": "string"},
				},
				"required":             []string{"version_id"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "get_freshness",
			Description: "Read freshness assessment state and reassessment triggers for a version.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"version_id": map[string]any{"type": "string"},
				},
				"required":             []string{"version_id"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "read_source",
			Description: "Read bounded source lines from a configured source if allowed for the attempt's final provider_id.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id": map[string]any{"type": "string"},
					"source_id":  map[string]any{"type": "string"},
					"path":       map[string]any{"type": "string"},
					"revision":   map[string]any{"type": "string"},
					"start_line": map[string]any{"type": "integer", "minimum": 1},
					"end_line":   map[string]any{"type": "integer", "minimum": 1},
					"max_bytes":  map[string]any{"type": "integer", "minimum": 1, "maximum": domain.ManagerMaxBytes},
				},
				"required":             []string{"project_id", "source_id", "path"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "propose_relation",
			Description: "Record a relation overlay finding under the current maintenance policy and owner decisions.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"document_id":        map[string]any{"type": "string"},
					"version_id":         map[string]any{"type": "string"},
					"page_path":          map[string]any{"type": "string"},
					"region_id":          map[string]any{"type": "string"},
					"target_document_id": map[string]any{"type": "string"},
					"target_version_id":  map[string]any{"type": "string"},
					"target_page_path":   map[string]any{"type": "string"},
					"target_region_id":   map[string]any{"type": "string"},
					"relation_type":      map[string]any{"type": "string"},
					"mechanism_key":      map[string]any{"type": "string"},
					"evidence_basis":     map[string]any{"type": "string"},
					"rationale":          map[string]any{"type": "string"},
					"uncertainty":        map[string]any{"type": "string"},
					"evidence":           evidenceArraySchema(),
				},
				"required":             []string{"document_id", "version_id", "target_document_id", "target_version_id", "relation_type", "mechanism_key", "rationale", "evidence"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "propose_topic",
			Description: "Record a topic assignment finding under the current maintenance policy and owner decisions.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"document_id":    map[string]any{"type": "string"},
					"version_id":     map[string]any{"type": "string"},
					"page_path":      map[string]any{"type": "string"},
					"region_id":      map[string]any{"type": "string"},
					"topic":          map[string]any{"type": "string"},
					"evidence_basis": map[string]any{"type": "string", "enum": []string{"explanation_text", "source_verified"}},
					"rationale":      map[string]any{"type": "string"},
					"uncertainty":    map[string]any{"type": "string"},
					"evidence":       evidenceArraySchema(),
				},
				"required":             []string{"document_id", "version_id", "topic", "rationale", "evidence"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "propose_text_correction",
			Description: "Record an exact text correction proposal as a finding (at most builds an unpublished draft candidate under policy; never auto-publishes).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"document_id":     map[string]any{"type": "string"},
					"base_version_id": map[string]any{"type": "string"},
					"page_path":       map[string]any{"type": "string"},
					"old_text":        map[string]any{"type": "string"},
					"new_text":        map[string]any{"type": "string"},
					"rationale":       map[string]any{"type": "string"},
					"uncertainty":     map[string]any{"type": "string"},
					"evidence":        evidenceArraySchema(),
				},
				"required":             []string{"document_id", "base_version_id", "page_path", "old_text", "new_text", "rationale", "evidence"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "list_proposals",
			Description: "List existing non-Trash manager proposals (pending or decided) across projects to avoid duplicate proposals.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project_id":  map[string]any{"type": "string"},
					"document_id": map[string]any{"type": "string"},
					"kind":        map[string]any{"type": "string", "enum": []string{"related_explanation", "topic_assignment", "freshness_assessment", "new_version_proposal", "new_document_proposal", "lifecycle_proposal"}},
					"status":      map[string]any{"type": "string", "enum": []string{"proposed", "applied", "rejected", "stale", "blocked", "undone"}},
					"limit":       map[string]any{"type": "integer", "minimum": 1, "maximum": domain.ManagerMaxLimit},
					"cursor":      map[string]any{"type": "string"},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "propose_lifecycle",
			Description: "Propose Archive or Trash for an outdated document through the existing lifecycle impact plan path (Trash never auto-applies).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"document_id":           map[string]any{"type": "string"},
					"version_id":            map[string]any{"type": "string"},
					"operation":             map[string]any{"type": "string", "enum": []string{"archive", "trash"}},
					"reason_class":          map[string]any{"type": "string", "enum": []string{"historical", "wrong", "duplicate", "replaced"}},
					"replacing_document_id": map[string]any{"type": "string"},
					"rationale":             map[string]any{"type": "string"},
					"uncertainty":           map[string]any{"type": "string"},
					"evidence":              evidenceArraySchema(),
				},
				"required":             []string{"document_id", "version_id", "operation", "reason_class", "rationale", "evidence"},
				"additionalProperties": false,
			},
		},
	}
}

func decodeStrict(raw json.RawMessage, out any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		trimmed = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("%w: invalid arguments: %v", domain.ErrInvalidTarget, err)
	}
	var extra any
	if err := dec.Decode(&extra); !errors.Is(err, io.EOF) {
		return fmt.Errorf("%w: trailing argument data", domain.ErrInvalidTarget)
	}
	return nil
}

func classifyToolErr(err error) (outcome, code string) {
	switch {
	case err == nil:
		return "ok", ""
	case errors.Is(err, domain.ErrManagerSourceDenied):
		return "denied", "SOURCE_DENIED"
	case errors.Is(err, domain.ErrManagerAuth), errors.Is(err, domain.ErrManagerExpired), errors.Is(err, domain.ErrManagerRevoked), errors.Is(err, domain.ErrManagerMismatch), errors.Is(err, domain.ErrDenied):
		return "denied", "DENIED"
	case errors.Is(err, domain.ErrNotFound):
		return "not_found", "NOT_FOUND"
	case errors.Is(err, domain.ErrManagerNoMatch):
		return "conflict", "NO_MATCH"
	case errors.Is(err, domain.ErrManagerAmbiguous):
		return "conflict", "AMBIGUOUS_MATCH"
	case errors.Is(err, domain.ErrManagerStaleBase):
		return "conflict", "VERSION_CONFLICT"
	case errors.Is(err, domain.ErrManagerCancelled):
		return "conflict", "CONFLICT"
	case errors.Is(err, domain.ErrPrecondition), errors.Is(err, domain.ErrConflict), errors.Is(err, domain.ErrTransition):
		return "conflict", "CONFLICT"
	case errors.Is(err, domain.ErrInvalidTarget):
		return "invalid", "INVALID_ARGUMENT"
	default:
		return "error", "INTERNAL_ERROR"
	}
}

func toolJSONResult(v any) mcpCallResult {
	b, _ := json.Marshal(v)
	return mcpCallResult{Content: []mcpContent{{Type: "text", Text: string(b)}}}
}

func toolErrResult(code, message string) mcpCallResult {
	b, _ := json.Marshal(map[string]any{"error": map[string]any{"code": code, "message": message}})
	return mcpCallResult{Content: []mcpContent{{Type: "text", Text: string(b)}}, IsError: true}
}

// AuthenticateCredential validates a parsed ManagerCredentialFile against the
// durable DB row and expectedAttemptID (reused by localcontrol relay, H2).
func (s *Service) AuthenticateCredential(ctx context.Context, cf domain.ManagerCredentialFile, expectedAttemptID string) (domain.ManagerCredential, error) {
	var zero domain.ManagerCredential
	if cf.Version != domain.ManagerCredentialVersion ||
		cf.CredentialID == "" ||
		!domain.ValidManagerAttemptID(cf.AttemptID) ||
		!domain.ValidProviderID(cf.ProviderID) ||
		len(cf.Token) < 32 ||
		cf.ExpiresAt == "" {
		return zero, domain.ErrManagerAuth
	}
	if expectedAttemptID != "" && cf.AttemptID != expectedAttemptID {
		return zero, domain.ErrManagerMismatch
	}
	tokenHash := domain.HashManagerToken(cf.Token)
	var stored domain.ManagerCredential
	if err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		stored, e = tx.ManagerCredentialByHash(tokenHash)
		return e
	}); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return zero, domain.ErrManagerAuth
		}
		return zero, err
	}
	if stored.ID != cf.CredentialID || stored.AttemptID != cf.AttemptID || stored.ProviderID != cf.ProviderID {
		return zero, domain.ErrManagerMismatch
	}
	if stored.Revoked {
		return zero, domain.ErrManagerRevoked
	}
	expires, err := time.Parse(time.RFC3339Nano, stored.ExpiresAt)
	if err != nil || !s.nowTime().Before(expires) {
		return zero, domain.ErrManagerExpired
	}
	return stored, nil
}

// ExecuteMCPTool dispatches and audits one manager MCP tool call using an
// already-authenticated credential (reused by localcontrol relay, H2).
func (s *Service) ExecuteMCPTool(ctx context.Context, cred domain.ManagerCredential, toolName string, rawArgs json.RawMessage) ([]byte, error) {
	res, audited, callErr := s.dispatchTool(ctx, cred, toolName, rawArgs)
	if !audited {
		outcome, code := classifyToolErr(callErr)
		if auditErr := s.RecordToolCall(ctx, cred, toolName, rawArgs, outcome, code); auditErr != nil {
			return nil, auditErr
		}
	}
	if callErr != nil {
		_, code := classifyToolErr(callErr)
		res = toolErrResult(code, callErr.Error())
	}
	return json.Marshal(res)
}

// ServeMCPRelay runs the stdio JSON-RPC 2.0 MCP server proxying every
// tools/call through relayFn so the child process never competes for writer.lock
// with the running Haeryong daemon (H2).
func ServeMCPRelay(ctx context.Context, credPath, attemptID string, relayFn func(context.Context, domain.ManagerCredentialFile, string, string, json.RawMessage) ([]byte, error), in io.Reader, out io.Writer) error {
	cf, err := ReadCredentialFile(credPath)
	if err != nil {
		return err
	}
	if attemptID != "" && cf.AttemptID != attemptID {
		return domain.ErrManagerMismatch
	}
	br := bufio.NewReaderSize(in, 64*1024)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	writeResp := func(resp rpcResponse) error {
		resp.JSONRPC = "2.0"
		if len(resp.ID) == 0 {
			resp.ID = json.RawMessage("null")
		}
		return enc.Encode(resp)
	}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line, err := readBoundedLine(br, maxMCPMessageBytes)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil || req.JSONRPC != "2.0" || req.Method == "" {
			if wErr := writeResp(rpcResponse{Error: &rpcError{Code: -32700, Message: "parse error"}}); wErr != nil {
				return wErr
			}
			continue
		}
		if len(req.ID) == 0 {
			continue
		}
		switch req.Method {
		case "initialize":
			if err := writeResp(rpcResponse{
				ID: req.ID,
				Result: map[string]any{
					"protocolVersion": mcpProtocolVersion,
					"capabilities":    map[string]any{"tools": map[string]any{}},
					"serverInfo":      map[string]any{"name": "haeryong-manager-mcp", "version": "1.0"},
				},
			}); err != nil {
				return err
			}
		case "ping":
			if err := writeResp(rpcResponse{ID: req.ID, Result: map[string]any{}}); err != nil {
				return err
			}
		case "tools/list":
			if err := writeResp(rpcResponse{ID: req.ID, Result: map[string]any{"tools": ManagerTools()}}); err != nil {
				return err
			}
		case "tools/call":
			var params mcpCallParams
			if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
				if wErr := writeResp(rpcResponse{ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}}); wErr != nil {
					return wErr
				}
				continue
			}
			rawRes, callErr := relayFn(ctx, cf, attemptID, params.Name, params.Arguments)
			if callErr != nil {
				if wErr := writeResp(rpcResponse{ID: req.ID, Error: &rpcError{Code: -32001, Message: callErr.Error()}}); wErr != nil {
					return wErr
				}
				continue
			}
			if err := writeResp(rpcResponse{ID: req.ID, Result: json.RawMessage(rawRes)}); err != nil {
				return err
			}
		default:
			if err := writeResp(rpcResponse{ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found"}}); err != nil {
				return err
			}
		}
	}
}

// ServeMCP runs a zero-dependency JSON-RPC 2.0 MCP server over in/out for one
// manager attempt authenticated via credPath. It authenticates at startup and
// re-checks expiry/revocation on every tools/call invocation.
func (s *Service) ServeMCP(ctx context.Context, credPath, attemptID string, in io.Reader, out io.Writer) error {
	if _, err := s.Authenticate(ctx, credPath, attemptID); err != nil {
		return err
	}
	br := bufio.NewReaderSize(in, 64*1024)
	enc := json.NewEncoder(out)
	enc.SetEscapeHTML(false)
	writeResp := func(resp rpcResponse) error {
		resp.JSONRPC = "2.0"
		if len(resp.ID) == 0 {
			resp.ID = json.RawMessage("null")
		}
		return enc.Encode(resp)
	}

	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line, err := readBoundedLine(br, maxMCPMessageBytes)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var req rpcRequest
		if err := json.Unmarshal(line, &req); err != nil || req.JSONRPC != "2.0" || req.Method == "" {
			if wErr := writeResp(rpcResponse{Error: &rpcError{Code: -32700, Message: "parse error"}}); wErr != nil {
				return wErr
			}
			continue
		}
		isNotification := len(req.ID) == 0
		switch req.Method {
		case "notifications/initialized":
			continue
		case "initialize":
			if isNotification {
				continue
			}
			if err := writeResp(rpcResponse{
				ID: req.ID,
				Result: map[string]any{
					"protocolVersion": mcpProtocolVersion,
					"capabilities":    map[string]any{"tools": map[string]any{}},
					"serverInfo":      map[string]any{"name": "haeryong-manager-mcp", "version": "1.0"},
				},
			}); err != nil {
				return err
			}
		case "ping":
			if isNotification {
				continue
			}
			if err := writeResp(rpcResponse{ID: req.ID, Result: map[string]any{}}); err != nil {
				return err
			}
		case "tools/list":
			if isNotification {
				continue
			}
			if _, err := s.Authenticate(ctx, credPath, attemptID); err != nil {
				if wErr := writeResp(rpcResponse{ID: req.ID, Error: &rpcError{Code: -32001, Message: "unauthorized"}}); wErr != nil {
					return wErr
				}
				continue
			}
			if err := writeResp(rpcResponse{ID: req.ID, Result: map[string]any{"tools": ManagerTools()}}); err != nil {
				return err
			}
		case "tools/call":
			if isNotification {
				continue
			}
			var params mcpCallParams
			if err := json.Unmarshal(req.Params, &params); err != nil || params.Name == "" {
				if wErr := writeResp(rpcResponse{ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}}); wErr != nil {
					return wErr
				}
				continue
			}
			cred, err := s.Authenticate(ctx, credPath, attemptID)
			if err != nil {
				if wErr := writeResp(rpcResponse{ID: req.ID, Error: &rpcError{Code: -32001, Message: "unauthorized"}}); wErr != nil {
					return wErr
				}
				continue
			}
			res, audited, callErr := s.dispatchTool(ctx, cred, params.Name, params.Arguments)
			if !audited {
				outcome, code := classifyToolErr(callErr)
				if auditErr := s.RecordToolCall(ctx, cred, params.Name, params.Arguments, outcome, code); auditErr != nil {
					if wErr := writeResp(rpcResponse{ID: req.ID, Error: &rpcError{Code: -32603, Message: "audit write failed"}}); wErr != nil {
						return wErr
					}
					continue
				}
			}
			if callErr != nil {
				_, code := classifyToolErr(callErr)
				res = toolErrResult(code, callErr.Error())
			}
			if err := writeResp(rpcResponse{ID: req.ID, Result: res}); err != nil {
				return err
			}
		default:
			if isNotification {
				continue
			}
			if err := writeResp(rpcResponse{ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found"}}); err != nil {
				return err
			}
		}
	}
}

func readBoundedLine(br *bufio.Reader, max int) ([]byte, error) {
	var buf bytes.Buffer
	for {
		chunk, isPrefix, err := br.ReadLine()
		if len(chunk) > 0 {
			if buf.Len()+len(chunk) > max {
				return nil, fmt.Errorf("mcp message exceeds %d bytes", max)
			}
			buf.Write(chunk)
		}
		if err != nil {
			return nil, err
		}
		if !isPrefix {
			return buf.Bytes(), nil
		}
	}
}

func (s *Service) dispatchTool(ctx context.Context, cred domain.ManagerCredential, name string, rawArgs json.RawMessage) (mcpCallResult, bool, error) {
	switch name {
	case "search":
		var args SearchArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		res, err := s.Search(ctx, args)
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), false, nil
	case "list_documents":
		var args ListDocumentsArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		res, err := s.ListDocuments(ctx, args)
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), false, nil
	case "list_versions":
		var args ListVersionsArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		res, err := s.ListVersions(ctx, args)
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), false, nil
	case "list_pages":
		var args ListPagesArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		res, err := s.ListPages(ctx, args)
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), false, nil
	case "read_page_region":
		var args ReadPageRegionArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		res, err := s.ReadPageRegion(ctx, args)
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), false, nil
	case "read_file_lines":
		var args ReadFileLinesArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		res, err := s.ReadFileLines(ctx, args)
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), false, nil
	case "list_relations_and_topics":
		var args ListRelationsTopicsArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		res, err := s.ListRelationsAndTopics(ctx, args)
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), false, nil
	case "list_backlinks":
		var args ListBacklinksArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		res, err := s.ListBacklinks(ctx, args)
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), false, nil
	case "get_freshness":
		var args GetFreshnessArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		res, err := s.GetFreshness(ctx, args)
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), false, nil
	case "read_source":
		var args ReadSourceArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		res, err := s.ReadSource(ctx, cred, args)
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), false, nil
	case "propose_relation":
		var args ProposeRelationArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		// M7: Record finding and tool-call audit atomically in the same transaction.
		audited := false
		res, err := s.proposeRelationWithAudit(ctx, cred, args, func(tx app.WriteTx) error {
			if e := s.recordToolCallTx(tx, cred, name, rawArgs, "ok", ""); e != nil {
				return e
			}
			audited = true
			return nil
		})
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), audited, nil
	case "propose_topic":
		var args ProposeTopicArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		audited := false
		res, err := s.proposeTopicWithAudit(ctx, cred, args, func(tx app.WriteTx) error {
			if e := s.recordToolCallTx(tx, cred, name, rawArgs, "ok", ""); e != nil {
				return e
			}
			audited = true
			return nil
		})
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), audited, nil
	case "propose_text_correction":
		var args ProposeTextCorrectionArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		audited := false
		res, err := s.proposeTextCorrectionWithAudit(ctx, cred, args, func(tx app.WriteTx) error {
			if e := s.recordToolCallTx(tx, cred, name, rawArgs, "ok", ""); e != nil {
				return e
			}
			audited = true
			return nil
		})
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), audited, nil
	case "list_proposals":
		var args struct {
			ProjectID  string `json:"project_id"`
			DocumentID string `json:"document_id"`
			Kind       string `json:"kind"`
			Status     string `json:"status"`
			Limit      int    `json:"limit"`
			Cursor     string `json:"cursor"`
		}
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		res, err := s.ListProposals(ctx, domain.ManagerProposalFilter{
			ProjectID:      args.ProjectID,
			DocumentID:     args.DocumentID,
			Kind:           args.Kind,
			Status:         args.Status,
			ExcludeTrashed: true,
			Limit:          args.Limit,
			Cursor:         args.Cursor,
		})
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), false, nil
	case "propose_lifecycle":
		var args ProposeLifecycleArgs
		if err := decodeStrict(rawArgs, &args); err != nil {
			return mcpCallResult{}, false, err
		}
		audited := false
		res, err := s.proposeLifecycleWithAudit(ctx, cred, args, func(tx app.WriteTx) error {
			if e := s.recordToolCallTx(tx, cred, name, rawArgs, "ok", ""); e != nil {
				return e
			}
			audited = true
			return nil
		})
		if err != nil {
			return mcpCallResult{}, false, err
		}
		return toolJSONResult(res), audited, nil
	default:
		// Refuse unknown and any owner-only operation names explicitly.
		return mcpCallResult{}, false, fmt.Errorf("%w: tool %q is not permitted for manager sessions", domain.ErrDenied, name)
	}
}
