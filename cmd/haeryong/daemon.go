package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/ai/dolgorae"
	"haeryong.local/haeryong/internal/adapters/cockpit"
	"haeryong.local/haeryong/internal/adapters/configpath"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/adapters/foundation"
	"haeryong.local/haeryong/internal/adapters/gitreader"
	httpconfig "haeryong.local/haeryong/internal/adapters/http/configuration"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	httpmanager "haeryong.local/haeryong/internal/adapters/http/manager"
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
	appmanager "haeryong.local/haeryong/internal/application/manager"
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
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/skills"
)

type daemonRunOptions struct {
	selection        service.Selection
	port             int
	portSelected     bool
	managedProfileID string
	selectedBinary   string
	validateManaged  func(context.Context, service.Profile) error
}

// daemonDeps holds optional concrete composition-root hooks for runDaemon.
// Every nil/zero field resolves to the exact production implementation.
type daemonDeps struct {
	// NewStore constructs the concrete *foundation.Store per restart iteration.
	NewStore func() *foundation.Store
	// OnStoreOpened receives the concrete *foundation.Store and auth service
	// created for each restart iteration before runner.Run begins.
	OnStoreOpened func(*foundation.Store, *appauth.Service)
	// Clock supplies wall/monotonic time for storage, retention, and purger.
	Clock domain.Clock
	// SignalCh cancels the daemon loop cleanly when signaled or closed.
	SignalCh <-chan os.Signal
	// ListenerFactory overrides net.Listen for the local control listener.
	ListenerFactory func(network, address string) (net.Listener, error)
	// CockpitListenerFactory overrides cockpit.Listen for the cockpit socket.
	CockpitListenerFactory func(ctx context.Context, profile string) (*cockpit.Listener, error)
	// ProviderRegistry optionally supplies the full registered provider set.
	// ProviderDriver and ProviderStatus optionally replace the default registrant.
	ProviderRegistry *work.ProviderRegistry
	ProviderDriver   work.ProviderDriver
	ProviderStatus   func(context.Context) domain.ProviderStatus
	// WrapScanWorker optionally wraps the scan.Worker passed to work.Dispatcher.
	WrapScanWorker func(*scan.Worker) work.Processor
	// ExtraOwnedPaths appends host-owned exclusions to ManagedFiles.
	ExtraOwnedPaths []string
	// EnvLookup, UserHomeDir, UserConfigDir, TempRoot isolate host path lookups.
	EnvLookup     func(string) (string, bool)
	UserHomeDir   func() (string, error)
	UserConfigDir func() (string, error)
	TempRoot      func() string
	// OriginRecords optionally overrides origin-state/ledger.json reads.
	OriginRecords func() ([]origins.Record, error)
	// ForceListenerOverride forces configurationCore.ListenerOverride = true.
	ForceListenerOverride bool
	// OnRestart overrides the default in-process restart trigger when a caller
	// (such as an external controlled launcher harness) owns stop/restart.
	OnRestart func()
}

// runDaemon executes the full daemon restart loop without mutating process-global
// environment variables. Callers such as execute()'s "daemon run" branch clear
// ambient context before calling runDaemon.
func runDaemon(ctx context.Context, opt daemonRunOptions, deps daemonDeps, emit func(any) error) error {
	if deps.EnvLookup != nil || deps.UserHomeDir != nil || deps.UserConfigDir != nil || deps.TempRoot != nil || deps.OriginRecords != nil {
		merged := cmdEnv{}
		if existing := envFrom(ctx); existing != nil {
			merged = *existing
		}
		if deps.EnvLookup != nil {
			merged.EnvLookup = deps.EnvLookup
		}
		if deps.UserHomeDir != nil {
			merged.UserHomeDir = deps.UserHomeDir
		}
		if deps.UserConfigDir != nil {
			merged.UserConfigDir = deps.UserConfigDir
		}
		if deps.TempRoot != nil {
			merged.TempRoot = deps.TempRoot
		}
		if deps.OriginRecords != nil {
			merged.OriginRecords = deps.OriginRecords
		}
		ctx = withCmdEnv(ctx, &merged)
	}
	daemonCtx, cancelDaemon := context.WithCancel(ctx)
	defer cancelDaemon()
	if deps.SignalCh != nil {
		go func() {
			select {
			case <-deps.SignalCh:
				cancelDaemon()
			case <-daemonCtx.Done():
			}
		}()
	}
	var historicalDiagnostic error
	var endedRenderPrincipals render.PrincipalEnds
	envLookup := deps.EnvLookup
	userHomeDir := deps.UserHomeDir
	userConfigDir := deps.UserConfigDir
	for {
		var outputErr error
		var store *foundation.Store
		if deps.NewStore != nil {
			store = deps.NewStore()
		} else {
			store = foundation.New(nil)
		}
		clock := deps.Clock
		if clock == nil {
			clock = retention.NewRealClock()
		}
		store.SetClock(clock)
		core := appauth.New(store)
		if deps.OnStoreOpened != nil {
			deps.OnStoreOpened(store, core)
		}
		imports := importer.New(store, core, store, staging.New())
		configurationCore := appconfig.New(store, core, configpath.Resolver{})
		configurationCore.Backup = store.BackupStatus
		retentionCore := retention.New(store, core, store, store, clock)
		configurationCore.RetentionStatus = retentionCore.Status
		configurationCore.RetentionEligibility = retentionCore.Eligibility
		configurationCore.RetentionAudit = retentionCore.Audit
		configurationCore.RetentionReconcileClock = func(ctx context.Context, token, key string, rev int64, confirmed bool) (domain.Response, error) {
			return retentionCore.ReconcileClock(ctx, token, key, retention.ReconcileClockRequest{ExpectedConfigRevision: rev, Confirmed: confirmed})
		}
		queries := query.New(store, core, store)
		copyCore := recovery.New(store, core, store)
		sourceCore := appsource.New(store, core, store, gitreader.New())
		selection := opt.selection
		if selection.EnvLookup == nil {
			selection.EnvLookup = envLookup
		}
		if selection.UserHomeDir == nil {
			selection.UserHomeDir = userHomeDir
		}
		profile, profileErr := service.Load(selection)
		if profileErr != nil {
			if opt.managedProfileID != "" {
				return errors.Join(historicalDiagnostic, managedProfileUnavailable(profileErr))
			}
			return errors.Join(historicalDiagnostic, profileErr)
		}
		if opt.managedProfileID != "" && opt.managedProfileID != profile.ProfileID {
			return errors.Join(historicalDiagnostic, managedProfileMismatch())
		}
		defaultClient, profileErr := clientDirectoryWith(options{selection: selection}, userConfigDir)
		if profileErr != nil {
			return errors.Join(historicalDiagnostic, profileErr)
		}
		profilesRoot, profileErr := service.DefaultProfilesRootWith(envLookup, userHomeDir)
		if profileErr != nil {
			return errors.Join(historicalDiagnostic, profileErr)
		}
		extraOwned := append([]string{profilesRoot, filepath.Join(defaultClient, "credential.json")}, deps.ExtraOwnedPaths...)
		// Static declarations provide credential exclusions and audit validation
		// metadata without constructing any provider driver or process while AI is off.
		providerDeclarations := domain.NewProviderRegistry(codex.Declaration())
		if deps.ProviderRegistry != nil {
			providerDeclarations = deps.ProviderRegistry.Declarations()
		}
		store.SetProviderRegistry(providerDeclarations)
		sourceCore.Files = sourcefiles.ManagedFilesWithProviders(profile.DataDir, providerDeclarations, envLookup, userHomeDir, userConfigDir, extraOwned...)
		var managementOrigin string
		var externalOrigin string
		var dolgoraeSupervisor *dolgorae.Supervisor
		var scanWorker *scan.Worker
		renderFacade := newRenderFacade(store, core, store, func() string { return managementOrigin }, &endedRenderPrincipals)
		runCtx, cancelRun := context.WithCancel(daemonCtx)
		sourceCore.Lifetime = runCtx
		var restart atomic.Bool
		if deps.OnRestart != nil {
			configurationCore.Restart = deps.OnRestart
		} else {
			configurationCore.Restart = func() { restart.Store(true); cancelRun() }
		}
		configurationCore.OriginRecords = func() ([]origins.Record, error) { return configuredOriginRecordsCtx(daemonCtx) }
		configurationCore.OriginBindingMatch = configuredOriginBindingMatchCtx(daemonCtx)
		sharedLog := requestmeta.NewSyncLogWriter(daemonLogSink(daemonCtx))
		authoringCore := &importer.Authoring{Core: imports, Profile: profile}
		// Pre-initialize with the Zero-AI baseline so unready-storage
		// startup never runs a nil-Store dispatcher and AI OFF runs zero
		// provider or maintenance-scan workers.
		dispatcher := work.Dispatcher{
			Provider:  &work.ProviderCoordinator{Store: store, Disabled: true},
			Scans:     work.DisabledScans{Store: store},
			Copies:    copyCore,
			Purge:     &work.Purger{Store: store, Bytes: store, Now: clock.WallNow},
			Retention: retentionCore,
			Store:     store,
			Imports:   imports,
			Derived:   work.NewMaintenance(store, store),
		}
		var endpoint *localcontrol.HTTP
		endpoint = &localcontrol.HTTP{
			Authoring:     authoringCore,
			Auth:          core,
			Copies:        copyCore,
			Log:           sharedLog,
			BeforeDrain:   cancelRun,
			Listen:        deps.ListenerFactory,
			ListenCockpit: deps.CockpitListenerFactory,
			Product: func(origin string) (http.Handler, error) {
				if err := sourceCore.Recover(runCtx); err != nil {
					return nil, err
				}
				managementOrigin = origin
				configurationCore.RuntimeEndpoint = origin
				configurationCore.ListenerOverride = opt.portSelected || deps.ForceListenerOverride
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
				managerCore := appmanager.New(store, store, gitreader.New(), sourceCore.Files, providerDeclarations)
				endpoint.ManagerMCPTool = func(rCtx context.Context, cf domain.ManagerCredentialFile, attID, toolName string, rawArgs json.RawMessage) (int, []byte, error) {
					cred, authErr := managerCore.AuthenticateCredential(rCtx, cf, attID)
					if authErr != nil {
						return http.StatusUnauthorized, nil, authErr
					}
					body, callErr := managerCore.ExecuteMCPTool(rCtx, cred, toolName, rawArgs)
					if callErr != nil {
						return http.StatusInternalServerError, nil, callErr
					}
					return http.StatusOK, body, nil
				}
				if !aiEnabled {
					queries.ProviderStatus = nil
					queries.ProviderStatuses = nil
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
						httpmanager.NewWithRuns(managerCore, core, false),
						httpimports.NewDrafts(imports, readerHTTP.DraftPreviewHandler(imports)),
						readerHTTP,
						httpconfig.New(configurationCore),
					})
				}

				var providerRegistry *work.ProviderRegistry
				var legacyCodexDriver work.ProviderDriver
				dolgoraeCfg, cfgErr := appconfig.ExtractDolgoraeConfig(configuration.Value)
				if cfgErr != nil {
					return nil, cfgErr
				}
				if deps.ProviderRegistry != nil {
					providerRegistry = deps.ProviderRegistry
				} else if deps.ProviderDriver != nil {
					providerRegistry = work.NewProviderRegistry(work.ProviderEntry{
						Declaration: codex.Declaration(),
						Driver:      deps.ProviderDriver,
						Identity:    codex.SemanticRequestSHA,
						Status:      deps.ProviderStatus,
					})
				} else if dolgoraeCfg.BinaryPath != "" {
					// Retain legacy Codex driver strictly for historical attempt
					// reconciliation; never registered for new dispatch (F10).
					legacyDriver := codex.New(store, store, filepath.Join(profile.DataDir, "storage", "provider-spool"))
					legacyDriver.Binary = opt.selectedBinary
					_ = legacyDriver.RecoverSpool()
					legacyCodexDriver = legacyDriver

					sup := dolgorae.NewSupervisor(dolgorae.SupervisorConfig{
						BinaryPath:     dolgoraeCfg.BinaryPath,
						ProfileDataDir: profile.DataDir,
					}, nil, nil, nil, nil)
					// Status-only reconciliation of open Dolgorae sessions on start/crash (F6).
					sup.OnReconcile = func(recCtx context.Context, open []dolgorae.SessionSnapshot) error {
						return reconcileOpenDolgoraeSessions(recCtx, store, sup.Client(), open)
					}
					// Do NOT fail daemon startup on an invalid/unavailable Dolgorae binary
					// so Reader, Notes, and Settings remain usable (F9).
					if startErr := sup.Start(runCtx); startErr != nil {
						fmt.Fprintf(sharedLog, "dolgorae supervisor unavailable: %s\n", startErr.Error())
					}
					dolgoraeSupervisor = sup
					legacyDecl := codex.Declaration()
					selfBin := opt.selectedBinary
					if selfBin == "" {
						selfBin, _ = os.Executable()
					}
					credRoot := filepath.Join(profile.DataDir, "dolgorae", "mcp-credentials")
					providerRegistry = dolgorae.NewRegistry(dolgorae.RegistryOptions{
						Supervisor:          sup,
						Client:              sup.Client(),
						Store:               store,
						Bytes:               store,
						WorkspaceRoot:       filepath.Join(profile.DataDir, "dolgorae", "workspaces"),
						LegacyCodexFallback: &legacyDecl,
						CallerMCPFor:        dolgorae.NewManagerMCPHookWithEndpoint(managerCore, selfBin, credRoot, 0, func() string { return managementOrigin }),
						NotesFor: func(nCtx context.Context, _ domain.ProviderAttempt, inv domain.ProviderInvocation) ([]dolgorae.NoteMessage, error) {
							if inv.Session == nil || len(inv.Session.NoteIDs) == 0 {
								return nil, nil
							}
							out := make([]dolgorae.NoteMessage, 0, len(inv.Session.NoteIDs))
							for _, nid := range inv.Session.NoteIDs {
								note, nErr := managerCore.GetNote(nCtx, nid)
								if nErr != nil {
									return nil, nErr
								}
								out = append(out, dolgorae.NoteMessage{Subject: note.Kind, Body: note.Body})
							}
							return out, nil
						},
						OnMailboxNotes: func(nCtx context.Context, att domain.ProviderAttempt, notes []dolgorae.CollectedNote) error {
							var scopeKind string
							var targets []string
							// Refuse saving if the parent job/run scope cannot be verified (N6).
							if err := store.Write(nCtx, func(tx appstorage.WriteTx) error {
								j, jErr := tx.Job(att.JobID)
								if jErr != nil {
									return jErr
								}
								var sc struct {
									ScopeKind  string   `json:"scope_kind"`
									ProjectIDs []string `json:"project_ids"`
								}
								if uErr := json.Unmarshal(j.Scope, &sc); uErr != nil {
									return uErr
								}
								scopeKind = sc.ScopeKind
								targets = sc.ProjectIDs
								if len(targets) == 0 && j.ParentID != "" {
									sr, srErr := tx.ScanRun(j.ParentID)
									if srErr != nil {
										return srErr
									}
									targets = sr.RequestedScope.ProjectIDs
									if sr.RequestedScope.Scope == "all_allowed_projects" {
										scopeKind = domain.NoteScopeLibrary
									}
								} else if len(targets) == 0 {
									sr, srErr := tx.ScanRun(j.ID)
									if srErr != nil {
										return srErr
									}
									targets = sr.RequestedScope.ProjectIDs
									if sr.RequestedScope.Scope == "all_allowed_projects" {
										scopeKind = domain.NoteScopeLibrary
									}
								}
								return nil
							}); err != nil {
								return err
							}
							switch {
							case scopeKind == domain.NoteScopeLibrary:
								targets = []string{}
							case len(targets) == 1:
								scopeKind = domain.NoteScopeProject
							case len(targets) >= 2:
								scopeKind = domain.NoteScopeProjects
							default:
								return domain.ErrInvalidTarget
							}
							for _, cn := range notes {
								kind := cn.Subject
								if kind == "" {
									kind = "handoff"
								}
								if _, err := managerCore.CreateNote(nCtx, domain.ManagerNote{
									ScopeKind:       scopeKind,
									ScopeTargets:    targets,
									Kind:            kind,
									Body:            cn.Body,
									OriginAttemptID: att.ID,
								}); err != nil {
									return err
								}
							}
							return nil
						},
						OnWorkspaceCaptured: func(wCtx context.Context, att domain.ProviderAttempt, resultDir string, removedPaths []string, exitProof *domain.DolgoraeExitProof) (string, error) {
							var ownerID, projID, docID, baseVerID string
							if err := store.Write(wCtx, func(tx appstorage.WriteTx) error {
								st, err := tx.AuthState()
								if err != nil {
									return err
								}
								ownerID = st.OwnerID
								j, err := tx.Job(att.JobID)
								if err != nil {
									return err
								}
								var sc struct {
									ProjectID  string `json:"project_id"`
									Invocation *struct {
										Session *domain.ManagerSessionBinding `json:"session"`
									} `json:"invocation"`
								}
								if json.Unmarshal(j.Scope, &sc) == nil {
									projID = sc.ProjectID
									if sc.Invocation != nil && sc.Invocation.Session != nil {
										if sc.Invocation.Session.ProjectID != "" {
											projID = sc.Invocation.Session.ProjectID
										}
										docID = sc.Invocation.Session.DocumentID
										baseVerID = sc.Invocation.Session.BaseVersionID
									}
								}
								return nil
							}); err != nil {
								return "", err
							}
							if projID == "" {
								return "", domain.ErrInvalidTarget
							}
							dv, _, err := dolgorae.BuildWorkspaceDraft(wCtx, store, store, ownerID, projID, docID, baseVerID, "", resultDir, removedPaths, exitProof, clock.WallNow())
							if err != nil {
								return "", err
							}
							return dv.ID, nil
						},
						OnAttemptFacts: func(fCtx context.Context, att domain.ProviderAttempt, facts domain.ManagerAttemptFacts) error {
							if err := managerCore.RecordAttemptFacts(fCtx, att.ID, facts); err != nil {
								return err
							}
							if facts.EndedWithoutOutput {
								_, err := managerCore.HoldAttemptFindings(fCtx, att.ID)
								return err
							}
							_, err := managerCore.SettleAttemptFindings(fCtx, att.ID)
							return err
						},
						ConfigFunc: func() (domain.DolgoraeConfig, error) {
							cur, e := store.Configuration(runCtx)
							if e != nil {
								return domain.DolgoraeConfig{}, e
							}
							return appconfig.ExtractDolgoraeConfig(cur.Value)
						},
					})
				} else {
					providerDriver := codex.New(store, store, filepath.Join(profile.DataDir, "storage", "provider-spool"))
					providerDriver.Binary = opt.selectedBinary
					// Resolve open staged checks left by a crash before serving.
					if err := providerDriver.RecoverSpool(); err != nil {
						return nil, err
					}
					providerRegistry = work.NewProviderRegistry(codex.NewRegistryEntry(providerDriver, profile.DataDir))
				}
				activeDecls := providerRegistry.Declarations()
				store.SetProviderRegistry(activeDecls)
				sourceCore.Files = sourcefiles.ManagedFilesWithProviders(profile.DataDir, activeDecls, envLookup, userHomeDir, userConfigDir, extraOwned...)
				queries.ProviderStatuses = providerRegistry.StatusList
				identityFor := func(id string) (func(string, json.RawMessage, domain.ProviderInvocation, []domain.CapturedRead) (string, error), bool) {
					fn, ok := providerRegistry.Identity(id)
					if !ok {
						return nil, false
					}
					return fn, true
				}
				defaultIdentity, _ := identityFor(providerRegistry.DefaultID())
				questionCore := questions.New(store, core, sourceCore, defaultIdentity)
				questionCore.Providers = activeDecls
				questionCore.IdentityByProvider = func(id string) (questions.Identity, bool) {
					fn, ok := identityFor(id)
					return fn, ok
				}
				scanCore := scan.New(store, core, store, nil)
				scanCore.OnManagerScheduleDue = managerCore.AdmitScheduledManagerRun
				scanWorker = scan.NewWorker(store, store)
				scanWorker.Sources = sourceCore
				scanWorker.Scheduler = scanCore
				scanWorker.Identity = defaultIdentity
				scanWorker.Providers = activeDecls
				scanWorker.IdentityByProvider = identityFor
				configurationCore.SyncSchedules = scanCore.SyncSchedules
				if err := scanCore.SyncSchedules(runCtx); err != nil {
					return nil, err
				}
				skillPath, ownedSkill, err := skills.Materialize(filepath.Join(profile.DataDir, "storage", "owned-skills"))
				if err != nil {
					return nil, err
				}
				generationCore := generation.New(store, core, sourceCore, domain.GenerationInvocation{SkillPath: skillPath, SkillSHA: ownedSkill.SHA256, SkillVersion: ownedSkill.Version}, defaultIdentity)
				generationCore.Providers = activeDecls
				generationCore.IdentityByProvider = func(id string) (generation.Identity, bool) {
					fn, ok := identityFor(id)
					return fn, ok
				}
				endpoint.AuthoringGenerate = func(ctx context.Context, token, key string, local localcontrol.AuthoringInvocation) (domain.Response, error) {
					return authoringGeneration(ctx, authoringCore, generationCore, token, key, local)
				}
				scanWorker.AutoDraft = generationCore.StartScanDraft
				mgrRunner := &appmanager.ManagerRunner{
					Service: managerCore,
					Executor: func(eCtx context.Context, att domain.ProviderAttempt, inv domain.ProviderInvocation, _ []domain.ManagerNote) (appmanager.SessionRunOutcome, error) {
						drv, ok := providerRegistry.Driver(att.Provider)
						if !ok {
							return appmanager.SessionRunOutcome{State: "failed", Reason: "provider_unavailable"}, nil
						}
						out, err := drv.Execute(eCtx, att, nil, nil, nil)
						res := appmanager.SessionRunOutcome{
							State:     out.State,
							Reason:    out.Reason,
							RequestID: out.RequestID,
							SessionID: out.SessionID,
						}
						if out.Body != nil {
							_ = out.Body.Close()
						}
						if out.AfterSave != nil && out.State == "result_saved" {
							tr, afterErr := out.AfterSave(eCtx)
							if afterErr != nil {
								err = errors.Join(err, afterErr)
							}
							if tr != nil {
								out.Transport = tr
							}
						}
						if out.Transport != nil && out.Transport.Dolgorae != nil {
							res.EndedWithoutOutput = out.Transport.Dolgorae.DenialNoOutput
							res.WebSearchRecorded = (out.Transport.Dolgorae.WebSearchActivity != nil && out.Transport.Dolgorae.WebSearchActivity.Used) || inv.Session != nil && inv.Session.WebSearch
						}
						res.HasFinalOutput = out.State == "result_saved" && !res.EndedWithoutOutput
						return res, err
					},
				}
				scanWorker.ManagerRunner = mgrRunner.Run
				queries.GenerationAvailable = true
				queries.QuestionsAvailable = true
				configurationCore.ProviderTransportAvailable = true
				configurationCore.GenerationAvailable = true
				configurationCore.QuestionsAvailable = true
				dispatcher.Provider = &work.ProviderCoordinator{
					Store:    store,
					Bytes:    store,
					Registry: providerRegistry,
					ReconcileDriver: func(a domain.ProviderAttempt) (work.ProviderDriver, bool) {
						if legacyCodexDriver != nil && a.Transport != nil && a.Transport.Dolgorae == nil && a.Transport.Provider == codex.ProviderID {
							return legacyCodexDriver, true
						}
						return nil, false
					},
					MaintenanceSource: func(ctx context.Context, id string) error {
						idFn := defaultIdentity
						_ = store.Write(ctx, func(tx appstorage.WriteTx) error {
							if j, e := tx.Job(id); e == nil {
								var sc domain.ProviderScope
								if json.Unmarshal(j.Scope, &sc) == nil {
									if fn, ok := identityFor(sc.ProviderID); ok {
										idFn = fn
									}
								}
							}
							return nil
						})
						return sourceCore.CaptureMaintenanceAndAdmit(ctx, id, idFn)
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
				if deps.WrapScanWorker != nil {
					dispatcher.Scans = deps.WrapScanWorker(scanWorker)
				} else {
					dispatcher.Scans = scanWorker
				}
				managerHTTP := httpmanager.NewWithRuns(managerCore, core, true)
				if cfgd, ok := managerHTTP.(httpmanager.ProviderStatusConfigurer); ok {
					cfgd.SetProviderStatus(providerRegistry.StatusList, func() bool {
						return dolgoraeSupervisor != nil && dolgoraeSupervisor.Ready()
					})
				}
				return productHandlerWithLog(core, origin, configuration.Value, sharedLog, productRoutes{
					httpsource.New(sourceCore),
					httpscans.New(scanCore),
					managerHTTP,
					httpimports.NewQuestions(imports, generationCore, questionCore, readerHTTP.DraftPreviewHandler(imports)),
					readerHTTP,
					httpconfig.New(configurationCore),
				})
			},
		}
		configureCockpit(endpoint, core, configurationCore, queries, renderFacade, sharedLog)
		runner := service.Runner{
			Selection: selection,
			Port:      opt.port,
			Storage:   store,
			Endpoint:  endpoint,
			Work:      func(workCtx context.Context) error { return dispatcher.Run(workCtx) },
			CloseDependents: func() error {
				cancelRun()
				if scanWorker != nil {
					scanWorker.WaitManagerJobs()
				}
				var stopErr error
				if dolgoraeSupervisor != nil {
					stopErr = dolgoraeSupervisor.Stop(context.Background())
				}
				return errors.Join(stopErr, renderFacade.Shutdown())
			},
			ListenerPort: func(ctx context.Context) (int, error) {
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
			},
		}
		if opt.managedProfileID != "" {
			runner.ValidateProfile = func(ctx context.Context, owned service.Profile) error {
				if owned != profile || owned.ProfileID != opt.managedProfileID {
					return managedProfileMismatch()
				}
				if opt.validateManaged != nil {
					return opt.validateManaged(ctx, owned)
				}
				return managedProfileMismatch()
			}
		}
		err := runner.Run(runCtx, func(id service.Identity) { outputErr = emit(id) })
		cancelRun()
		again, final := daemonRestartResult(daemonCtx, restart.Load(), err, outputErr, &historicalDiagnostic)
		if !again {
			return final
		}
	}
}

// reconcileOpenDolgoraeSessions runs status-only inspection of open Dolgorae
// sessions on daemon startup or restart (F6). Terminal or unowned orphaned
// sessions are closed and purged; active/running attempts are left intact for
// normal coordinator reconciliation. Zero output bodies are read.
func reconcileOpenDolgoraeSessions(ctx context.Context, store *foundation.Store, cli *dolgorae.Client, open []dolgorae.SessionSnapshot) error {
	if cli == nil {
		return nil
	}
	for _, snap := range open {
		attemptID := ""
		for _, ref := range snap.ContextRefs {
			if id, ok := dolgorae.AttemptIDFromCallerRef(ref); ok {
				attemptID = id
				break
			}
		}
		if attemptID == "" {
			continue
		}
		var state string
		var found bool
		var lookupErr error
		_ = store.Write(ctx, func(tx appstorage.WriteTx) error {
			att, err := tx.ProviderAttempt(attemptID)
			if err != nil {
				lookupErr = err
				return nil
			}
			found = true
			state = att.State
			return nil
		})
		// Treat ONLY domain.ErrNotFound as an unowned orphan; on transient DB
		// errors leave the session open without closing or purging (N5).
		if lookupErr != nil && !errors.Is(lookupErr, domain.ErrNotFound) {
			continue
		}
		if found && (state == "dispatching" || state == "running" || state == "outcome_unknown") {
			// Still awaiting coordinator reconciliation; leave session open (F4).
			continue
		}
		// Status-only turn check before closing/purging unowned or settled session.
		turns, err := cli.ListTurns(ctx, snap.SessionID)
		if err != nil {
			continue
		}
		hasRunning := false
		for _, t := range turns.Turns {
			if t.Status == "running" {
				hasRunning = true
				break
			}
		}
		if hasRunning && found {
			continue
		}
		closeCtx := context.WithoutCancel(ctx)
		_, _ = cli.CloseSession(closeCtx, snap.SessionID)
		_, _ = cli.PurgeSession(closeCtx, snap.SessionID)
	}
	return nil
}
