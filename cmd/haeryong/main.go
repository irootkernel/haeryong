// Haeryong is the headless local CLI and daemon.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/cockpit"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/service"
)

type options struct {
	selection       service.Selection
	port            int
	portSelected    bool
	profileSelected bool
	endpoint        string
	json            bool
	command         []string
	flags           map[string]string
	contextRefs     contextrefs.Refs
	noInput         bool
}

const managedProfileFlag = "launchd-profile-id"

type commandError struct {
	code int
	err  error
}

func (e commandError) Error() string { return e.err.Error() }
func (e commandError) Unwrap() error { return e.err }
func invalid(s string) error         { return commandError{2, errors.New(s)} }

type envelope struct {
	Warnings  []string   `json:"warnings,omitempty"`
	Data      any        `json:"data"`
	Error     *errorBody `json:"error"`
	RequestID string     `json:"request_id"`
}
type errorBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Details any    `json:"details,omitempty"`
}

type daemonLogSinkKey struct{}

func daemonLogSink(ctx context.Context) io.Writer {
	if w, ok := ctx.Value(daemonLogSinkKey{}).(io.Writer); ok && w != nil {
		return w
	}
	return os.Stderr
}

func parse(args []string) (options, error) {
	opt := options{selection: service.Selection{Profile: "default"}, port: service.DefaultPort, flags: map[string]string{}}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if !strings.HasPrefix(arg, "--") {
			opt.command = append(opt.command, arg)
			continue
		}
		key, value, equals := strings.Cut(arg, "=")
		if key == "--json" || key == "--no-input" || key == "--new-document" || key == "--resolve-link" || key == "--confirm" || key == "--confirmed" || key == "--unadopted" || key == "--include-retained-sources" || key == "--all-allowed-projects" || key == "--active-only" || key == "--include-library" || key == "--web-search" {
			if equals {
				return opt, invalid("boolean flags do not accept a value")
			}
			if key == "--json" {
				opt.json = true
			} else if key == "--no-input" {
				opt.noInput = true
			} else {
				opt.flags[strings.TrimPrefix(key, "--")] = "true"
			}
			continue
		}
		switch key {
		case "--" + managedProfileFlag:
		case "--context-ref", "--review", "--revisit", "--document-purpose", "--work", "--receipt", "--draft", "--impact", "--impact-digest", "--finding", "--expected-finding-revision", "--pinned", "--depth", "--job", "--status", "--target-set", "--source-mode", "--request-file", "--provider-binary", "--capture", "--other", "--read", "--decision", "--expected-attempt-generation", "--destination", "--metadata-destination", "--records", "--choices", "--index", "--expected-revision", "--flag", "--action", "--if-match", "--if-none-match", "--profile", "--data-dir", "--volume-root", "--port", "--endpoint", "--daemon-endpoint", "--credential", "--credential-file", "--attempt-id", "--provider-id", "--ttl-seconds", "--note-id", "--scope-kind", "--topic", "--persona-id", "--projects", "--client-dir", "--operation-id", "--project", "--document", "--base-version", "--metadata", "--version", "--path", "--output", "--input", "--state", "--cursor", "--limit", "--directory", "--kind", "--file", "--format", "--expected-config-revision", "--scope", "--name", "--evidence", "--expected-sha256", "--expected-excerpt-file", "--source-id", "--root-path", "--repo-id", "--retention-mode", "--provider-ids", "--plan-id", "--page", "--region", "--coverage-set", "--reference-id", "--query", "--lifecycle", "--versions", "--category":
		default:
			return opt, invalid("unsupported flag: " + key)
		}
		if !equals {
			i++
			if i >= len(args) {
				return opt, invalid("flag value required: " + key)
			}
			value = args[i]
		}
		if value == "" && key != "--query" {
			return opt, invalid("empty flag value: " + key)
		}
		switch key {
		case "--context-ref":
			opt.contextRefs = append(opt.contextRefs, value)
		case "--profile":
			opt.selection.Profile = value
			opt.profileSelected = true
		case "--data-dir":
			opt.selection.DataDir = value
		case "--volume-root":
			opt.selection.VolumeRoot = value
		case "--endpoint":
			opt.endpoint = value
		default:
			flag := strings.TrimPrefix(key, "--")
			if _, exists := opt.flags[flag]; exists {
				return opt, invalid("duplicate flag: " + key)
			}
			opt.flags[flag] = value
		case "--port":
			port, err := strconv.Atoi(value)
			if err != nil || port < 1024 || port > 65535 {
				return opt, invalid("port must be between 1024 and 65535")
			}
			if err := appconfig.ValidateReservedPort(port); err != nil {
				return opt, commandError{2, err}
			}
			opt.port = port
			opt.portSelected = true
		}
	}
	if len(opt.command) == 0 {
		return opt, invalid(`command required (run "haeryong --help" for all commands): init, daemon run, service, doctor, status, version, auth, projects, documents, drafts, authoring, import, search, config, context refs, manager`)
	}
	return opt, nil
}

const cliHelpText = `Haeryong — headless local library daemon and CLI (managed through Gul cockpit)

Usage:
  haeryong <command> [args...] [flags]

Lifecycle & diagnostics:
  init                                    Initialize a profile data directory
  daemon run                              Run the headless daemon foreground loop
  service install|start|status|stop|uninstall  Manage macOS LaunchAgent service
  status | doctor | version               Inspect daemon status, health, or binary/skill identity

Authentication & projects:
  auth connect                            Create/verify local owner credential for the selected profile
  auth grant ...                          Manage scoped workflow grants
  projects list                           List projects
  projects register --name NAME           Register a project (optional --operation-id UUID)

Authoring, drafts & documents:
  authoring open --project ID --operation-id UUID [--document ID]
  authoring submit --input FILE --name TITLE [--document-purpose PURPOSE] [--context-ref REF] --operation-id UUID
  authoring release --input FILE --operation-id UUID
  drafts list | drafts show ID            Inspect unpublished drafts
  drafts publish ID --if-match ETAG --operation-id UUID
  drafts replace ID --input DIR --if-match ETAG --operation-id UUID [--metadata FILE]
  import DIR --project ID (--new-document | --document ID --base-version VER) --operation-id UUID
  documents list | documents show ID      List or inspect published documents
  search --query Q                        Search library documents

Review, lifecycle, backup & manager:
  review | revisit | lifecycle | trash | retention
  sources | evidence | assessments | config | backup | restore | export
  manager ... | manager-mcp               Wiki Manager (EPIC-012) commands & MCP server
  context refs                            Emit Git repo/worktree correlation refs (no --profile/--data-dir)

Common flags:
  --profile NAME      Profile name (default: "default")
  --data-dir PATH     Explicit profile data directory
  --port PORT         Daemon loopback port
  --json              Emit structured JSON envelope
  --no-input          Fail closed instead of prompting
  -h, --help          Show this help text
`

func isHelpRequest(args []string) bool {
	if len(args) > 0 && args[0] == "help" {
		return true
	}
	for _, a := range args {
		if a == "-h" || a == "--help" {
			return true
		}
	}
	return false
}

func execute(ctx context.Context, opt options, emit func(any) error) error {
	if opt.contextRefs.Validate() != nil {
		return invalid("invalid --context-ref")
	}
	if e := scopeContextRefFlags(opt); e != nil {
		return e
	}
	ctx = context.WithValue(ctx, contextRefOptionsKey{}, opt.contextRefs)
	command := strings.Join(opt.command, " ")
	managedProfileID := opt.flags[managedProfileFlag]
	if managedProfileID != "" && command != "daemon run" {
		return invalid("the managed profile selection belongs to daemon run")
	}
	selectedBinary, e := providerBinarySelection(opt)
	if e != nil {
		return e
	}
	if opt.endpoint != "" && (command == "init" || command == "daemon run") {
		return invalid("initialization and daemon startup require local profile settings")
	}
	if len(opt.command) >= 2 && opt.command[0] == "auth" && opt.command[1] == "connect" {
		if e := validateCommandFlags(opt); e != nil {
			return e
		}
		return connectCommand(ctx, opt, emit)
	}
	if len(opt.command) >= 2 && opt.command[0] == "auth" && opt.command[1] == "grant" {
		if e := validateCommandFlags(opt); e != nil {
			return e
		}
		return grantCommand(ctx, opt, emit)
	}
	if opt.command[0] == "authoring" {
		if e := validateCommandFlags(opt); e != nil {
			return e
		}
		return authoringError(authoringCommand(ctx, opt, emit))
	}
	if opt.command[0] == "backup" || opt.command[0] == "restore" || opt.command[0] == "export" {
		if e := validateCommandFlags(opt); e != nil {
			return e
		}
		return copyCommand(ctx, opt, emit)
	}
	if opt.command[0] == "drafts" {
		if e := validateCommandFlags(opt); e != nil {
			return e
		}
		return draftCommand(ctx, opt, emit)
	}
	if opt.command[0] == "ask" || opt.command[0] == "questions" {
		if e := validateCommandFlags(opt); e != nil {
			return e
		}
		return questionCommand(ctx, opt, emit)
	}
	if opt.command[0] == "manager-mcp" {
		if len(opt.command) != 1 || opt.endpoint != "" {
			return invalid("manager-mcp accepts no extra arguments or --endpoint")
		}
		return managerMCPCommand(ctx, opt)
	}
	if opt.command[0] == "manager" {
		if opt.endpoint != "" {
			return invalid("manager commands require local profile selection")
		}
		return managerCommand(ctx, opt, emit)
	}
	if opt.command[0] == "generate" {
		if e := validateCommandFlags(opt); e != nil {
			return e
		}
		return generationCommand(ctx, opt, emit)
	}
	if isProductCommandCtx(ctx, opt) {
		if e := validateCommandFlags(opt); e != nil {
			return e
		}
		return productCommand(ctx, opt, emit)
	}
	if len(opt.command) >= 2 && opt.command[0] == "auth" {
		return bootstrapCommand(ctx, opt, emit, stdinFor(ctx))
	}
	switch command {
	case "context refs":
		if len(opt.flags) != 0 || opt.profileSelected || opt.endpoint != "" {
			return invalid("context refs accepts no profile or request flags")
		}
		cwd, e := fsFor(ctx).Getwd()
		if e != nil {
			return invalid("working directory unavailable")
		}
		refs, e := gitContextRefs(ctx, cwd)
		if e != nil {
			return e
		}
		return emit(refs)
	case "version":
		return emitVersion(emit)
	case "init":
		p, err := initProfileCtx(ctx, opt.selection)
		if err != nil {
			return err
		}
		return emit(map[string]string{"library_id": p.LibraryID, "profile_id": p.ProfileID, "profile": p.Name, "data_dir": p.DataDir})
	case "daemon run":
		if err := os.Unsetenv(contextrefs.Env); err != nil {
			return err
		}
		return runDaemon(ctx, newDaemonRunOptions(opt, managedProfileID, selectedBinary), daemonDeps{}, emit)
	case "service status", "status", "doctor", "service stop":
		p, err := loadProfileCtx(ctx, opt.selection)
		if err != nil {
			return err
		}
		id, err := readDiscoveryCtx(ctx, p)
		if err != nil {
			if command == "doctor" {
				return fmt.Errorf("service discovery unavailable; use haeryong daemon run with the same --profile/--data-dir selection; for a port conflict choose an explicit unused --port, then rerun doctor: %w", err)
			}
			return fmt.Errorf("service discovery unavailable; daemon may be stopped: %w", err)
		}
		if opt.endpoint != "" {
			id.Endpoint = opt.endpoint
		}
		if command == "service stop" {
			if err := stopService(ctx, p, id); err != nil {
				return err
			}
			return emit(map[string]any{"stopped": true, "instance_id": id.InstanceID})
		}
		actual, err := verifyLocalCtx(ctx, p, id)
		if err != nil {
			if command == "doctor" {
				return fmt.Errorf("local endpoint identity check failed; preserve the existing listener, verify the selected profile and use daemon run with an explicit unused --port for recovery: %w", err)
			}
			return err
		}
		if command == "doctor" {
			return emit(actual)
		}
		socket := domain.CockpitStatus{Path: cockpit.Path(p.DataDir), State: "unavailable"}
		if actual.Storage.Ready {
			socket = cockpit.Status(ctx, p.DataDir, actual.InstanceID)
		}
		return emit(struct {
			service.Identity
			Cockpit domain.CockpitStatus `json:"cockpit"`
		}{actual, socket})
	case "service install", "service start", "service uninstall":
		if opt.endpoint != "" || len(opt.flags) != 0 && !(command == "service install" && len(opt.flags) == 1 && selectedBinary != "") {
			return invalid("OS service management takes only local profile selection, JSON and installation options")
		}
		if opt.portSelected && command != "service install" {
			return invalid("--port belongs to service install")
		}
		return manageOSService(ctx, command, opt, selectedBinary, emit)
	default:
		return commandError{5, errors.New("command capability is not implemented: " + command)}
	}
}

func newDaemonRunOptions(opt options, managedProfileID, selectedBinary string) daemonRunOptions {
	var validateManaged func(context.Context, service.Profile) error
	if managedProfileID != "" {
		validateManaged = func(vctx context.Context, owned service.Profile) error {
			return validateManagedDaemon(vctx, opt, owned, selectedBinary)
		}
	}
	return daemonRunOptions{
		selection:        opt.selection,
		port:             opt.port,
		portSelected:     opt.portSelected,
		managedProfileID: managedProfileID,
		selectedBinary:   selectedBinary,
		validateManaged:  validateManaged,
	}
}

func managedProfileUnavailable(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return commandError{4, errors.New("the installed profile is unavailable; preserve the LaunchAgent and verify the original profile and storage before recovery")}
	}
	return err
}

func managedProfileMismatch() error {
	return commandError{3, errors.New("the installed LaunchAgent does not own the selected profile; preserve the agent and verify the original profile before recovery")}
}

func stopService(ctx context.Context, p service.Profile, id service.Identity) error {
	if err := stopLocalCtx(ctx, p, id); err != nil {
		return err
	}
	deadline, cancel := context.WithTimeout(ctx, 7*time.Second)
	defer cancel()
	return waitStoppedCtx(deadline, p)
}

// The daemon loop uses this decision only after Runner has joined all owners.
func daemonRestartResult(ctx context.Context, requested bool, runErr, outputErr error, historical *error) (bool, error) {
	if requested && ctx.Err() == nil && outputErr == nil && work.ProviderRestartDiagnostics(runErr) {
		if *historical == nil {
			*historical = runErr
		}
		return true, nil
	}
	if runErr != nil || outputErr != nil {
		return false, errors.Join(*historical, runErr, outputErr)
	}
	if !requested || ctx.Err() != nil {
		return false, *historical
	}
	return true, nil
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if isHelpRequest(args) {
		_, _ = io.WriteString(stdout, cliHelpText)
		return 0
	}
	requestID, err := service.NewID()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 5
	}
	opt, err := parse(args)
	var warnings []string
	ctx = context.WithValue(ctx, contextRefWarningKey{}, func() {
		if len(warnings) == 0 {
			warnings = []string{contextWarning}
			if !opt.json {
				fmt.Fprintln(stderr, "Warning: "+contextWarning)
			}
		}
	})
	emit := func(data any) error {
		// Both modes encode local data safely; --json guarantees the envelope contract.
		if opt.json {
			return json.NewEncoder(stdout).Encode(envelope{Warnings: warnings, Data: data, RequestID: requestID})
		}
		return json.NewEncoder(stdout).Encode(data)
	}
	if err == nil {
		if opt.portSelected && (opt.port < 9000 || opt.port > 9999) {
			fmt.Fprintf(stderr, "Warning: explicitly selected port %d is outside preferred range 9000..9999\n", opt.port)
		}
		err = execute(context.WithValue(ctx, daemonLogSinkKey{}, stderr), opt, emit)
	}
	if err == nil {
		return 0
	}
	code, errCode, err := classifyCommandFailure(opt, err)
	var recorded *recordedCommandError
	var data any
	if errors.As(err, &recorded) {
		data = map[string]any{"operation_id": recorded.operation, "original_status": recorded.status}
	}
	var pending interface{ PendingOperationID() string }
	if errors.As(err, &pending) {
		data = map[string]any{"operation_id": pending.PendingOperationID(), "original_status": nil}
	}
	var details any
	var apiErr *client.Error
	var cfgErr *appconfig.Error
	switch {
	case errors.As(err, &apiErr) && len(apiErr.Details) > 0:
		var parsed map[string]any
		if json.Unmarshal(apiErr.Details, &parsed) == nil && len(parsed) > 0 {
			details = parsed
		}
	case errors.As(err, &cfgErr):
		details = map[string]any{"field": cfgErr.Field, "reason": cfgErr.Reason}
	}
	var emitted error
	if opt.json {
		emitted = json.NewEncoder(stdout).Encode(envelope{Warnings: warnings, Data: data, Error: &errorBody{Code: errCode, Message: err.Error(), Details: details}, RequestID: requestID})
	}
	_, diagnosticError := fmt.Fprintln(stderr, err)
	if recorded != nil && emitted == nil && diagnosticError == nil && recorded.acknowledge != nil {
		if e := recorded.acknowledge(); e != nil {
			fmt.Fprintln(stderr, e)
			return 5
		}
	}
	return code
}

func classifyCommandFailure(opt options, err error) (int, string, error) {
	code := 5
	var typed commandError
	if errors.As(err, &typed) {
		code = typed.code
	} else if errors.Is(err, service.ErrLocked) {
		code = 4
	} else {
		var op *net.OpError
		if errors.As(err, &op) && errors.Is(err, syscall.EADDRINUSE) {
			code = 4
			if strings.Join(opt.command, " ") == "daemon run" && op.Op == "listen" && (op.Net == "tcp4" || op.Net == "tcp") {
				err = fmt.Errorf("%w; preserve the existing listener (no random port fallback); run haeryong daemon run with an explicit unused --port (not reserved) and the same --profile/--data-dir selection for temporary recovery, then review the persisted network.listener through configuration or roll back to the previous port", err)
			}
		}
	}
	errCode := map[int]string{2: "INVALID_INPUT", 3: "DENIED", 4: "CONFLICT", 5: "UNAVAILABLE", 6: "RECONCILIATION_REQUIRED"}[code]
	return code, errCode, err
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func providerBinarySelection(opt options) (string, error) {
	binary := opt.flags["provider-binary"]
	if binary == "" {
		return "", nil
	}
	command := strings.Join(opt.command, " ")
	if command != "daemon run" && command != "service install" {
		return "", invalid("--provider-binary belongs to daemon run or service install")
	}
	if !filepath.IsAbs(binary) {
		return "", invalid("--provider-binary requires an absolute path")
	}
	return filepath.Clean(binary), nil
}
