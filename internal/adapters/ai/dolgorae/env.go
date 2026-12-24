// Package dolgorae owns Haeryong's dedicated Dolgorae child instance and
// implements the gated multi-provider session adapter for Codex, Claude, and Agy
// over Dolgorae's local /v2 HTTP, SSE, and mailbox API.
package dolgorae

import (
	"slices"
	"strings"
)

// explicitStrippedEnvVars are always removed from the owned Dolgorae child
// environment and never forwarded to provider processes (T-012-05-06).
var explicitStrippedEnvVars = map[string]bool{
	"OPENAI_API_KEY":                 true,
	"OPENAI_ADMIN_KEY":               true,
	"OPENAI_ORG_ID":                  true,
	"OPENAI_PROJECT_ID":              true,
	"OPENAI_BASE_URL":                true,
	"ANTHROPIC_API_KEY":              true,
	"ANTHROPIC_AUTH_TOKEN":           true,
	"ANTHROPIC_BASE_URL":             true,
	"CLAUDE_API_KEY":                 true,
	"CLAUDE_CODE_USE_BEDROCK":        true,
	"CLAUDE_CODE_USE_VERTEX":         true,
	"CODEX_API_KEY":                  true,
	"GEMINI_API_KEY":                 true,
	"GOOGLE_API_KEY":                 true,
	"GOOGLE_GENAI_USE_VERTEXAI":      true,
	"GOOGLE_APPLICATION_CREDENTIALS": true,
	"VERTEX_API_KEY":                 true,
	"DOLGORAE_ACTOR_TOKEN":           true,
	"HAERYONG_TOOL_TOKEN":            true,
	"HAERYONG_TOOL_SECRET":           true,
	"HAERYONG_SESSION_TOKEN":         true,
	"AWS_ACCESS_KEY_ID":              true,
	"AWS_SECRET_ACCESS_KEY":          true,
	"AWS_SESSION_TOKEN":              true,
	"AWS_BEARER_TOKEN_BEDROCK":       true,
	"AZURE_OPENAI_API_KEY":           true,
	"MISTRAL_API_KEY":                true,
	"COHERE_API_KEY":                 true,
	"XAI_API_KEY":                    true,
	"DEEPSEEK_API_KEY":               true,
	"OPENROUTER_API_KEY":             true,
}

var strippedEnvPrefixes = []string{
	"OPENAI_",
	"ANTHROPIC_",
	"CODEX_API_",
	"CLAUDE_API_",
	"GEMINI_API_",
	"DOLGORAE_",
	"HAERYONG_TOOL_",
	"MCP_SECRET_",
	"MCP_TOKEN_",
}

var strippedEnvSuffixes = []string{
	"_API_KEY",
	"_AUTH_TOKEN",
	"_ACCESS_TOKEN",
	"_SECRET_KEY",
	"_CLIENT_SECRET",
	"_TOOL_TOKEN",
	"_TOOL_SECRET",
}

// IsStrippedEnvKey reports whether an environment variable name must be removed
// from the Dolgorae child process environment.
func IsStrippedEnvKey(key string) bool {
	upper := strings.ToUpper(strings.TrimSpace(key))
	if upper == "" {
		return true
	}
	if explicitStrippedEnvVars[upper] {
		return true
	}
	for _, prefix := range strippedEnvPrefixes {
		if strings.HasPrefix(upper, prefix) {
			return true
		}
	}
	for _, suffix := range strippedEnvSuffixes {
		if strings.HasSuffix(upper, suffix) {
			return true
		}
	}
	return false
}

// ScrubbedEnv returns a deterministic, scrubbed child environment containing no
// API-key variables, provider billing overrides, or tool-server credentials.
// Dedicated DOLGORAE_HOME and DOLGORAE_SOCKET values are appended explicitly
// when provided via overrides.
func ScrubbedEnv(base []string, homeDir, socketPath string) []string {
	entries := map[string]string{}
	for _, kv := range base {
		key, val, ok := strings.Cut(kv, "=")
		if !ok || IsStrippedEnvKey(key) {
			continue
		}
		entries[key] = val
	}
	if homeDir != "" {
		entries["DOLGORAE_HOME"] = homeDir
	}
	if socketPath != "" {
		entries["DOLGORAE_SOCKET"] = socketPath
	}
	keys := make([]string, 0, len(entries))
	for k := range entries {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+entries[k])
	}
	return out
}

// RedactSecrets replaces any non-empty sensitive value in text with "[REDACTED]".
func RedactSecrets(text string, secrets []string) string {
	if text == "" || len(secrets) == 0 {
		return text
	}
	out := text
	for _, s := range secrets {
		if s == "" {
			continue
		}
		out = strings.ReplaceAll(out, s, "[REDACTED]")
	}
	return out
}
