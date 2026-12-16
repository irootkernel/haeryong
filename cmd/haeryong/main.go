// Haeryong is the headless local CLI and daemon.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
	"io"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/cockpit"
	"haeryong.local/haeryong/internal/adapters/configpath"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/adapters/foundation"
	"haeryong.local/haeryong/internal/adapters/gitreader"
	httpconfig "haeryong.local/haeryong/internal/adapters/http/configuration"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	"haeryong.local/haeryong/internal/adapters/http/requestmeta"
	httpscans "haeryong.local/haeryong/internal/adapters/http/scans"
	httpsource "haeryong.local/haeryong/internal/adapters/http/source"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	sourcefiles "haeryong.local/haeryong/internal/adapters/source"
	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	generation "haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/questions"
	"haeryong.local/haeryong/internal/application/recovery"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/application/retention"
	"haeryong.local/haeryong/internal/application/scan"
	"haeryong.local/haeryong/internal/application/service"
	appsource "haeryong.local/haeryong/internal/application/source"
	appstorage "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/skills"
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
		if key == "--json" || key == "--no-input" || key == "--new-document" || key == "--resolve-link" || key == "--confirm" || key == "--confirmed" || key == "--unadopted" || key == "--include-retained-sources" || key == "--all-allowed-projects" {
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
		case "--context-ref", "--review", "--revisit", "--document-purpose", "--work", "--receipt", "--draft", "--impact", "--finding", "--expected-finding-revision", "--pinned", "--depth", "--job", "--status", "--target-set", "--source-mode", "--request-file", "--provider-binary", "--capture", "--other", "--read", "--decision", "--expected-attempt-generation", "--destination", "--metadata-destination", "--records", "--choices", "--index", "--expected-revision", "--flag", "--action", "--if-match", "--if-none-match", "--profile", "--data-dir", "--volume-root", "--port", "--endpoint", "--credential", "--client-dir", "--operation-id", "--project", "--document", "--base-version", "--metadata", "--version", "--path", "--output", "--input", "--state", "--cursor", "--limit", "--directory", "--kind", "--file", "--format", "--expected-config-revision", "--scope", "--name", "--evidence", "--expected-sha256", "--expected-excerpt-file", "--source-id", "--root-path", "--repo-id", "--retention-mode", "--provider-ids", "--plan-id", "--page", "--region", "--coverage-set", "--reference-id", "--query", "--lifecycle", "--versions", "--category":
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
		return opt, invalid("command required: init, daemon run, service install/start/status/stop/uninstall, doctor, status or version")
	}
	return opt, nil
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
		var historicalDiagnostic error
		var endedRenderPrincipals render.PrincipalEnds
		for {
			var outputErr error
			store := foundation.New(nil)
			realClock := retention.NewRealClock()
			store.SetClock(realClock)
			core := appauth.New(store)
			imports := importer.New(store, core, store, staging.New())
			configurationCore := appconfig.New(store, core, configpath.Resolver{})
			configurationCore.Backup = store.BackupStatus
			retentionCore := retention.New(store, core, store, store, realClock)
			configurationCore.RetentionStatus = retentionCore.Status
			configurationCore.RetentionEligibility = retentionCore.Eligibility
			configurationCore.RetentionAudit = retentionCore.Audit
			configurationCore.RetentionReconcileClock = func(ctx context.Context, token, key string, rev int64, confirmed bool) (domain.Response, error) {
				return retentionCore.ReconcileClock(ctx, token, key, retention.ReconcileClockRequest{ExpectedConfigRevision: rev, Confirmed: confirmed})
			}
			queries := query.New(store, core, store)
			copyCore := recovery.New(store, core, store)
			sourceCore := appsource.New(store, core, store, gitreader.New())
			profile, profileErr := service.Load(opt.selection)
			if profileErr != nil {
				if managedProfileID != "" {
					return errors.Join(historicalDiagnostic, managedProfileUnavailable(profileErr))
				}
				return errors.Join(historicalDiagnostic, profileErr)
			}
			if managedProfileID != "" && managedProfileID != profile.ProfileID {
				return errors.Join(historicalDiagnostic, managedProfileMismatch())
			}
			defaultClient, profileErr := clientDirectory(options{selection: opt.selection})
			if profileErr != nil {
				return errors.Join(historicalDiagnostic, profileErr)
			}
			profilesRoot, profileErr := service.DefaultProfilesRoot()
			if profileErr != nil {
				return errors.Join(historicalDiagnostic, profileErr)
			}
			sourceCore.Files = sourcefiles.ManagedFiles(profile.DataDir, profilesRoot, filepath.Join(defaultClient, "credential.json"))
			var managementOrigin string
			var externalOrigin string
			renderFacade := newRenderFacade(store, core, store, func() string { return managementOrigin }, &endedRenderPrincipals)
			runCtx, cancelRun := context.WithCancel(ctx)
			sourceCore.Lifetime = runCtx
			var restart atomic.Bool
			configurationCore.Restart = func() { restart.Store(true); cancelRun() }
			configurationCore.OriginRecords = func() ([]origins.Record, error) { return configuredOriginRecordsCtx(ctx) }
			configurationCore.OriginBindingMatch = configuredOriginBindingMatchCtx(ctx)
			sharedLog := requestmeta.NewSyncLogWriter(daemonLogSink(ctx))
			authoringCore := &importer.Authoring{Core: imports, Profile: profile}
			// Pre-initialize with the Zero-AI baseline so unready-storage
			// startup never runs a nil-Store dispatcher and AI OFF runs zero
			// provider or maintenance-scan workers.
			dispatcher := work.Dispatcher{
				Provider:  &work.ProviderCoordinator{Store: store, Disabled: true},
				Scans:     work.DisabledScans{Store: store},
				Copies:    copyCore,
				Purge:     &work.Purger{Store: store, Bytes: store, Now: realClock.WallNow},
				Retention: retentionCore,
				Store:     store,
				Imports:   imports,
				Derived:   work.NewMaintenance(store, store),
			}
			var endpoint *localcontrol.HTTP
			endpoint = &localcontrol.HTTP{Authoring: authoringCore, Auth: core, Copies: copyCore, Log: sharedLog, BeforeDrain: cancelRun, Product: func(origin string) (http.Handler, error) {
				if err := sourceCore.Recover(runCtx); err != nil {
					return nil, err
				}
				managementOrigin = origin
				configurationCore.RuntimeEndpoint = origin
				configurationCore.ListenerOverride = opt.portSelected
				configuration, err := store.Configuration(runCtx)
				if err != nil {
					return nil, err
				}
				parsedConfig, err := appconfig.Decode(strings.NewReader(string(configuration.Value)), "json")
				if err != nil {
					return nil, err
				}
				if err = appconfig.Validate(parsedConfig); err != nil {
					return nil, err
				}
				if err = configurationCore.ValidateStoredRuntimeOrigins(runCtx, parsedConfig); err != nil {
					return nil, err
				}

				externalOrigin = configuredExternalOrigin(configuration.Value)
				aiEnabled := appconfig.AIEnabled(parsedConfig)

				core.AIDisabled = !aiEnabled
				queries.AIEnabled = aiEnabled
				queries.DraftsAvailable = true
				queries.ScansAvailable = aiEnabled
				queries.SchedulerAvailable = aiEnabled
				queries.ManagementOverlaysAvailable = aiEnabled
				configurationCore.AIEnabled = aiEnabled
				configurationCore.ScansAvailable = aiEnabled
				configurationCore.SchedulerAvailable = aiEnabled

				readerHTTP := httpv1.New(queries, renderFacade, func() (string, string) { return managementOrigin, externalOrigin })
				if !aiEnabled {
					queries.ProviderStatus = nil
					queries.GenerationAvailable = false
					queries.QuestionsAvailable = false
					configurationCore.ProviderTransportAvailable = false
					configurationCore.GenerationAvailable = false
					configurationCore.QuestionsAvailable = false
					configurationCore.SyncSchedules = nil
					endpoint.AuthoringGenerate = nil
					dispatcher.Provider = &work.ProviderCoordinator{Store: store, Disabled: true}
					dispatcher.Scans = work.DisabledScans{Store: store}
					return productHandlerWithLog(core, origin, configuration.Value, sharedLog, productRoutes{
						httpsource.New(sourceCore),
						httpimports.NewDrafts(imports, readerHTTP.DraftPreviewHandler(imports)),
						readerHTTP,
						httpconfig.New(configurationCore),
					})
				}

				providerDriver := codex.New(store, store, filepath.Join(profile.DataDir, "storage", "provider-spool"))
				providerDriver.Binary = selectedBinary
				// Resolve open staged checks left by a crash before serving.
				if err := providerDriver.RecoverSpool(); err != nil {
					return nil, err
				}
				questionCore := questions.New(store, core, sourceCore, codex.SemanticRequestSHA)
				scanCore := scan.New(store, core, store, nil)
				scanWorker := scan.NewWorker(store, store)
				scanWorker.Sources = sourceCore
				scanWorker.Scheduler = scanCore
				scanWorker.Identity = codex.SemanticRequestSHA
				configurationCore.SyncSchedules = scanCore.SyncSchedules
				if err := scanCore.SyncSchedules(runCtx); err != nil {
					return nil, err
				}
				skillPath, ownedSkill, err := skills.Materialize(filepath.Join(profile.DataDir, "storage", "owned-skills"))
				if err != nil {
					return nil, err
				}
				generationCore := generation.New(store, core, sourceCore, domain.GenerationInvocation{SkillPath: skillPath, SkillSHA: ownedSkill.SHA256, SkillVersion: ownedSkill.Version}, codex.SemanticRequestSHA)
				endpoint.AuthoringGenerate = func(ctx context.Context, token, key string, local localcontrol.AuthoringInvocation) (domain.Response, error) {
					return authoringGeneration(ctx, authoringCore, generationCore, token, key, local)
				}
				scanWorker.AutoDraft = generationCore.StartScanDraft
				queries.ProviderStatus = func(ctx context.Context) domain.ProviderStatus { return providerDriver.Status(ctx, profile.DataDir) }
				queries.GenerationAvailable = true
				queries.QuestionsAvailable = true
				configurationCore.ProviderTransportAvailable = true
				configurationCore.GenerationAvailable = true
				configurationCore.QuestionsAvailable = true
				dispatcher.Provider = &work.ProviderCoordinator{
					Store:  store,
					Bytes:  store,
					Driver: providerDriver,
					MaintenanceSource: func(ctx context.Context, id string) error {
						return sourceCore.CaptureMaintenanceAndAdmit(ctx, id, codex.SemanticRequestSHA)
					},
					Prepare: func(ctx context.Context, a domain.ProviderAttempt) error {
						if e := imports.PrepareGeneration(ctx, a); e != nil {
							return e
						}
						if e := questionCore.Prepare(ctx, a); e != nil {
							return e
						}
						return scanWorker.PrepareMaintenance(ctx, a)
					},
					Apply: func(tx appstorage.WriteTx, a domain.ProviderAttempt) error {
						if e := imports.ApplyGeneration(tx, a); e != nil {
							return e
						}
						if e := questionCore.Apply(tx, a); e != nil {
							return e
						}
						return scanWorker.ApplyMaintenance(tx, a)
					},
				}
				dispatcher.Scans = scanWorker
				return productHandlerWithLog(core, origin, configuration.Value, sharedLog, productRoutes{
					httpsource.New(sourceCore),
					httpscans.New(scanCore),
					httpimports.NewQuestions(imports, generationCore, questionCore, readerHTTP.DraftPreviewHandler(imports)),
					readerHTTP,
					httpconfig.New(configurationCore),
				})
			}}
			configureCockpit(endpoint, core, configurationCore, queries, renderFacade, sharedLog)
			runner := service.Runner{Selection: opt.selection, Port: opt.port, Storage: store, Endpoint: endpoint, Work: func(workCtx context.Context) error {
				return dispatcher.Run(workCtx)
			}, CloseDependents: renderFacade.Shutdown, ListenerPort: func(ctx context.Context) (int, error) {
				configuration, e := store.Configuration(ctx)
				if e != nil {
					return 0, e
				}
				parsed, e := appconfig.Decode(strings.NewReader(string(configuration.Value)), "json")
				if e != nil {
					return 0, e
				}
				if e = appconfig.Validate(parsed); e != nil {
					return 0, e
				}
				if e = configurationCore.ValidateStoredRuntimeOrigins(ctx, parsed); e != nil {
					return 0, e
				}
				if opt.portSelected {
					if e = appconfig.ValidateReservedPort(opt.port); e != nil {
						return 0, commandError{2, e}
					}
					records, recErr := configuredOriginRecordsCtx(ctx)
					if recErr != nil {
						return 0, fmt.Errorf("origin-state/ledger.json could not be verified (%w); recover origin-state/ledger.json or select an unreserved alternate non-privileged port", recErr)
					}
					if e = appconfig.ValidatePortAgainstLedger(opt.port, records); e != nil {
						return 0, commandError{2, e}
					}
					return opt.port, nil
				}
				var value struct {
					Network struct {
						Listener struct {
							Port int `json:"port"`
						} `json:"listener"`
					} `json:"network"`
				}
				if e = json.Unmarshal(configuration.Value, &value); e != nil {
					return 0, e
				}
				if e = appconfig.ValidateReservedPort(value.Network.Listener.Port); e != nil {
					return 0, commandError{2, e}
				}
				records, recErr := configuredOriginRecordsCtx(ctx)
				if recErr != nil && value.Network.Listener.Port != 9270 {
					return 0, fmt.Errorf("origin-state/ledger.json could not be verified (%w); recover origin-state/ledger.json or select an unreserved alternate non-privileged port", recErr)
				}
				if recErr == nil {
					if e = appconfig.ValidatePortAgainstLedger(value.Network.Listener.Port, records); e != nil {
						return 0, commandError{2, e}
					}
				}
				return value.Network.Listener.Port, nil
			}}
			if managedProfileID != "" {
				runner.ValidateProfile = func(ctx context.Context, owned service.Profile) error {
					if owned != profile || owned.ProfileID != managedProfileID {
						return managedProfileMismatch()
					}
					return validateManagedDaemon(ctx, opt, owned, selectedBinary)
				}
			}
			err := runner.Run(runCtx, func(id service.Identity) { outputErr = emit(id) })
			cancelRun()
			again, final := daemonRestartResult(ctx, restart.Load(), err, outputErr, &historicalDiagnostic)
			if !again {
				return final
			}
		}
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
