package work

import (
	"context"
	"encoding/json"
	"errors"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

// ProviderDriver is supplied by the ordered provider adapter owner. It must
// distinguish a verified backend terminal outcome from local transport shutdown.
// Execute invokes the send fence immediately before the external request and
// acknowledges observed progress durably before its long wait. It returns only
// after owned native processes, readers and handles are drained.
// Reconcile with outputAllowed=false inspects status/IDs only: no source reads
// or output-body retrieval. Context cancellation does not prove remote cessation.
type ProviderDriver interface {
	Execute(context.Context, domain.ProviderAttempt, []domain.ProviderInput, func() error, func(ProviderProgress) error) (ProviderOutcome, error)
	Cancel(context.Context, domain.ProviderAttempt) error
	Reconcile(context.Context, domain.ProviderAttempt, bool) (ProviderOutcome, error)
}

// Progress is acknowledged only after its observed provider identities and exact
// input delivery facts commit. RequestID denotes the provider operation/turn ID;
// local JSON-RPC correlation is not a provider reconciliation identity.
type ProviderProgress struct {
	RequestID, SessionID string
	Observed             []domain.ProviderInput
}
type ProviderOutcome struct {
	// LocalClosed is an explicit producer observation: owned transport was
	// drained, or no owned transport was created. Its zero value is unknown.
	// It carries no backend, source-delivery or complete native audit identity.
	LocalClosed        bool
	LocalCleanupReason string
	Transport          *domain.ProviderTransport
	// CleanupError is independent owned-process uncertainty, even before verified
	// setup permits a complete typed transport audit. It contains no native prose.
	CleanupError                 error
	Lookup                       *domain.ProviderLookup
	State                        string
	RequestID, SessionID, Reason string
	// CompletionObserved means a successful native completed turn, never EOF.
	// Explicit failed/interrupted outcomes use State without this result flag.
	CompletionObserved bool
	Body               io.ReadCloser
	Observed           []domain.ProviderInput
	// AfterSave runs strictly after durable result persistence (saved == true)
	// or after terminal failed/cancelled settlement during reconciliation, and
	// before RecordProviderTransport. Used to close/purge remote sessions only
	// once output bytes are durably saved (N3).
	AfterSave func(context.Context) (*domain.ProviderTransport, error)
}
type ProviderBytes interface {
	Put(context.Context, io.Reader, func(app.WriteTx, domain.Object) error) (domain.Object, error)
}

// ProviderCoordinator uses the existing writer and job ledger. Nil transport
// reports unavailable, never substitutes a mock or executes a configured shell.
type ProviderCoordinator struct {
	Store           app.Store
	Bytes           ProviderBytes
	Driver          ProviderDriver
	Registry        *ProviderRegistry
	ReconcileDriver func(domain.ProviderAttempt) (ProviderDriver, bool)
	// Disabled marks AI-OFF operation: never dispatch, reconcile via driver, or
	// claim/apply saved continuations even if Bytes or Apply is populated.
	Disabled bool
	// Prepare verifies and stages a saved whole result outside the writer. It
	// cannot dispatch; final application still rechecks the same authority.
	Prepare           func(context.Context, domain.ProviderAttempt) error
	Apply             func(app.WriteTx, domain.ProviderAttempt) error
	MaintenanceSource func(context.Context, string) error
	Clock             Clock
	PollInterval      time.Duration
	CancelGrace       time.Duration
	mu                sync.Mutex
	active            map[string]*providerPhase
	order             []string
	accountingFailure atomic.Pointer[providerAccountingError]
	accountingUnsafe  atomic.Pointer[providerAccountingError]
}

func (p *ProviderCoordinator) Process(ctx context.Context, id string) error {
	e := p.process(ctx, id, nil)
	p.rememberAccountingFailure(e)
	return e
}

func (p *ProviderCoordinator) process(ctx context.Context, id string, phase *providerPhase) error {
	if jPre, err := p.Store.Job(ctx, id); err == nil && jPre.Kind == "maintenance" && jPre.State == "paused" && jPre.Error == "source_capture_pending" && !jPre.CancelRequested {
		if p.Disabled || p.MaintenanceSource == nil {
			_ = p.Store.Write(context.WithoutCancel(ctx), func(tx app.WriteTx) error {
				return tx.PauseMaintenanceCapture(id, "source_capture_unavailable", nil)
			})
			if phase != nil {
				phase.accounted = true
			}
			return nil
		}
		if err := p.MaintenanceSource(ctx, id); err != nil {
			_ = p.Store.Write(context.WithoutCancel(ctx), func(tx app.WriteTx) error {
				cur, e := tx.Job(id)
				if e != nil {
					return e
				}
				if cur.CancelRequested {
					if err := tx.ConfirmStop(cur.ID, cur.AttemptGeneration); err != nil {
						return err
					}
					return settleParentScanAfterChild(tx, cur)
				}
				if cur.State == "paused" && cur.Error == "source_capture_pending" {
					return tx.PauseMaintenanceCapture(id, "source_capture_unavailable", nil)
				}
				return nil
			})
			if phase != nil {
				phase.accounted = true
			}
			return nil
		}
		jPost, err := p.Store.Job(ctx, id)
		if err != nil || jPost.State != "queued" {
			if phase != nil {
				phase.accounted = true
			}
			return err
		}
	}
	var a domain.ProviderAttempt
	var inputs []domain.ProviderInput
	var j domain.Job
	var reconcile bool
	var ownerRuntime string
	var normalizing bool
	var unschedulable bool
	var runningSaved *domain.ProviderAttempt
	var cached *domain.ProviderAttempt
	var cachedObjects []domain.Object
	outputAllowed := true
	e := p.Store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		j, e = tx.Job(id)
		if e != nil {
			return e
		}
		if !domain.ProviderJob(j.Kind) {
			return domain.ErrTransition
		}
		// Commit the normative normalization before any lookup/cancel branch can
		// fail and roll back, or before collector cleanup sees the recovered job.
		if j.State == "interrupted" {
			normalizing = true
			return tx.ReconcileJob(id)
		}
		rows, e := tx.ProviderAttempts(id)
		if e != nil {
			return e
		}
		lookupID, lookupErr := tx.NextProviderReconciliation(id)
		if lookupErr != nil && !errors.Is(lookupErr, domain.ErrNotFound) {
			return lookupErr
		}
		if lookupID != "" {
			a, e = tx.ProviderAttempt(lookupID)
			if e != nil {
				return e
			}
			if e = tx.ClaimProviderReconciliation(id, a.ID); e != nil {
				return e
			}
			if a.State != "dispatching" && a.State != "running" && a.State != "outcome_unknown" {
				if e = tx.CompleteProviderReconciliation(id, a.ID); e != nil {
					return e
				}
				a.ID = ""
				return nil
			}
			reconcile = true
			library, e := tx.Library()
			if e != nil {
				return e
			}
			ownerRuntime = library.RuntimeGeneration
			// Reconciliation is owned by this authorized carrier job.
			originalJob := a.JobID
			a.JobID = id
			outputAllowed = originalJob == id && !terminalProviderJob(j.State) && !j.CancelRequested
			if a.Runtime == "" {
				outputAllowed = false
			}
			var scope domain.ProviderScope
			if json.Unmarshal(j.Scope, &scope) != nil {
				return domain.ErrInvalidTarget
			}
			auth, e := tx.AuthState()
			if e != nil {
				return e
			}
			if scope.PrincipalID != auth.OwnerID || scope.AuthEpoch != auth.AuthEpoch {
				outputAllowed = false
			}
			if e = app.AuthorizeTarget(tx, scope.Target); e != nil {
				if !errors.Is(e, domain.ErrDenied) && !errors.Is(e, domain.ErrNotFound) {
					return e
				}
				outputAllowed = false
			}
			if outputAllowed {
				parentScanID := ""
				if j.Kind == "maintenance" {
					parentScanID = j.ParentID
				} else if j.Kind == "generation" {
					link, lErr := tx.GenerationLink(j.ID)
					if lErr != nil && !errors.Is(lErr, domain.ErrNotFound) {
						return lErr
					}
					if lErr == nil && link.AdmissionKind == "scan_policy" {
						parentScanID = link.ScanJobID
					}
				}
				if parentScanID != "" {
					parentRun, rErr := tx.ScanRun(parentScanID)
					if rErr != nil && !errors.Is(rErr, domain.ErrNotFound) {
						return rErr
					}
					if rErr == nil {
						if parentRun.Report.BudgetExhausted {
							outputAllowed = false
						} else {
							_, _, expired, dErr := app.CheckScanRunDeadline(tx, parentRun, time.Now().UTC())
							if dErr != nil {
								return dErr
							}
							if expired {
								outputAllowed = false
							}
						}
						if app.IsScheduledScanOrigin(parentRun) {
							stopFenced, stopErr := app.IsScanStopFenced(tx, parentScanID)
							if stopErr != nil {
								return stopErr
							}
							if stopFenced {
								outputAllowed = false
							}
							if outputAllowed {
								allowed, authErr := app.AuthorizeScheduledReconcileOutput(tx, j, scope, a)
								if authErr != nil {
									return authErr
								}
								if !allowed {
									outputAllowed = false
								}
							}
						}
					}
				}
			}
			return nil
		}
		if j.CancelRequested {
			if e := tx.ConfirmStop(id, j.AttemptGeneration); e != nil {
				return e
			}
			return settleParentScanAfterChild(tx, j)
		}

		if j.State == "running" {
			for _, saved := range rows {
				if saved.State == "result_saved" && saved.ApplyGeneration == j.AttemptGeneration {
					if p.Disabled {
						unschedulable = true
						if err := tx.PauseProviderJob(id, "saved_result_unavailable"); err != nil {
							return err
						}
						return settleParentScanAfterChild(tx, j)
					}
					if p.Prepare != nil {
						if e = app.GuardProvider(tx, saved); e != nil {
							if !ProviderAuthorityRefusal(e) || errors.Is(e, domain.ErrStaleWorker) {
								return e
							}
							unschedulable = true
							if err := tx.PauseProviderJob(id, "authority_reconciliation_required"); err != nil {
								return err
							}
							return settleParentScanAfterChild(tx, j)
						}
					}
					runningSaved = &saved
					return nil
				}
			}
			unschedulable = true
			return domain.ErrTransition
		}

		if j.State == "reconciling" {
			return tx.PauseProviderJob(id, "reconciliation_required")
		}

		if j.State != "queued" {
			unschedulable = true
			return domain.ErrTransition
		}
		// Exact owner-authorized cached work is a distinct branch. Unavailable
		// bytes/authority cannot turn the last continue choice into a new dispatch.
		for index := len(rows) - 1; index >= 0; index-- {
			saved := rows[index]
			if saved.ApplyGeneration != j.AttemptGeneration+1 {
				continue
			}
			cached = &saved
			if e = app.GuardProviderContinuation(tx, saved); e != nil {
				return e
			}
			cachedObjects, e = app.ProviderSavedObjects(tx, saved)
			return e
		}
		if p.Disabled || (p.Registry == nil && p.Driver == nil) {
			return tx.PauseProviderJob(id, "provider_unavailable")
		}
		j, e = tx.ClaimJob(id)
		if e != nil {
			return e
		}
		var scope domain.ProviderScope
		if json.Unmarshal(j.Scope, &scope) != nil {
			return domain.ErrInvalidTarget
		}
		l, e := tx.Library()
		if e != nil {
			return e
		}
		attemptID, e := service.NewID()
		if e != nil {
			return e
		}
		ownerRuntime = l.RuntimeGeneration
		a = domain.ProviderAttempt{ID: attemptID, JobID: id, Provider: scope.ProviderID, Generation: j.AttemptGeneration, State: "prepared", Runtime: l.RuntimeGeneration, TargetSetID: scope.TargetSetID, RequestSHA: scope.RequestSHA}
		// Captures identify exact objects; constructing these rows does not mark
		// input observed. The dispatching adapter supplies that separate evidence.
		for _, readID := range scope.ReadIDs {
			// CaptureLookup preserves the source reader's exact identity.
			read, e := tx.CapturedRead(readID)
			if e != nil {
				return e
			}
			inputs = append(inputs, domain.ProviderInput{AttemptID: a.ID, ReadID: readID, Hash: read.BytesSHA})
		}
		if e = tx.PrepareProviderAttempt(a, inputs); e != nil {
			if !errors.Is(e, app.ErrScanAttemptBudgetSpent) {
				return e
			}
			// Preparation refused before inserting a new attempt. Preserve any
			// older unresolved attempt independently of this local no-send.
			unschedulable = true
			a = domain.ProviderAttempt{}
			reason := providerPreparationReason(e)
			if j.ProviderAttempts != nil && j.ProviderAttempts.Unknown > 0 {
				reason = "outcome_unknown"
			}
			return tx.PauseProviderJob(j.ID, reason)
		}
		return nil
	})
	if e == nil && runningSaved != nil {
		if p.Prepare != nil {
			if e = p.Prepare(ctx, *runningSaved); e != nil {
				return errors.Join(e, p.pause(context.WithoutCancel(ctx), id, providerPreparationReason(e)))
			}
		}
		return p.Store.Write(ctx, func(tx app.WriteTx) error {
			return tx.ApplyProviderResult(runningSaved.ID, func(tx app.WriteTx) error {
				if p.Apply != nil {
					return p.Apply(tx, *runningSaved)
				}
				return nil
			})
		})
	}
	if e == nil && cached != nil {
		return p.continueSaved(ctx, j, *cached, cachedObjects)
	}
	if errors.Is(e, app.ErrScanAttemptBudgetDeferred) {
		// The claim and failed preparation rolled back together. No new
		// local transport or durable attempt was created.
		if phase != nil {
			phase.accounted = true
		}
		return nil
	}
	if e != nil || a.ID == "" {
		if e != nil && ctx.Err() == nil && !normalizing && !unschedulable {
			reason := providerPreparationReason(e)
			if cached != nil {
				_ = p.pauseContinuation(context.WithoutCancel(ctx), j, reason)
			} else {
				_ = p.pause(context.WithoutCancel(ctx), id, reason)
			}
		}
		if phase != nil && unschedulable {
			phase.accounted = true
		}
		return e
	}
	if phase != nil {
		if reconcile {
			phase.runtime = ownerRuntime
			phase.reconcileAttempt = a.ID
		} else {
			phase.generation = a.Generation
		}
	}
	var out ProviderOutcome
	var dispatched atomic.Bool
	providerID := attemptProviderID(j, a)
	driver, driverOK := p.selectDriver(providerID)
	if reconcile && p.ReconcileDriver != nil {
		if legacy, ok := p.ReconcileDriver(a); ok {
			driver, driverOK = legacy, true
		}
	}
	if reconcile {
		if p.Disabled || !driverOK {
			out = ProviderOutcome{State: "outcome_unknown", Reason: "provider_unavailable"}
		} else {
			if phase != nil {
				phase.attemptID = a.ID
				phase.driverInvoked = true
				phase.localClosed = false
			}
			out, e = driver.Reconcile(ctx, a, outputAllowed)
		}
	} else if !driverOK {
		out = ProviderOutcome{State: "failed", Reason: "provider_unavailable", LocalClosed: true, LocalCleanupReason: "no_owned_transport"}
		e = nil
		if phase != nil {
			p.mu.Lock()
			phase.unsentDone = true
			phase.unsentLocalClosed = true
			p.mu.Unlock()
		}
	} else {
		if phase != nil {
			phase.attemptID = a.ID
			phase.driverInvoked = true
			phase.localClosed = false
		}
		callCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		watchDone := make(chan struct{})
		watchStopped := make(chan struct{})
		defer func() { cancel(); close(watchDone); <-watchStopped }()
		go func() {
			defer close(watchStopped)
			clk := clockOrDefault(p.Clock)
			pollInterval := p.PollInterval
			if pollInterval <= 0 {
				pollInterval = 50 * time.Millisecond
			}
			cancelGrace := p.CancelGrace
			if cancelGrace <= 0 {
				cancelGrace = 5 * time.Second
			}
			registrationDeadline := time.Time{}
			tickCh, stopTick := clk.NewTicker(pollInterval)
			defer stopTick()
			for {
				select {
				case <-watchDone:
					return
				case <-callCtx.Done():
					return
				case <-tickCh:
					current, err := p.Store.Job(callCtx, id)
					if err == nil && (current.CancelRequested || current.AttemptGeneration != a.Generation) {
						if !dispatched.Load() {
							cancel()
							return
						}
						if registrationDeadline.IsZero() {
							registrationDeadline = clk.Now().Add(cancelGrace)
						}
						if !clk.Now().Before(registrationDeadline) {
							cancel()
							return
						}
						if err := driver.Cancel(callCtx, a); !errors.Is(err, domain.ErrReconciliation) {
							return
						}
					}
				}
			}
		}()
		var localBudgetRefusal atomic.Pointer[error]
		out, e = driver.Execute(callCtx, a, inputs, func() error {
			if dispatched.Load() {
				return domain.ErrTransition
			}
			err := p.Store.Write(callCtx, func(tx app.WriteTx) error {
				if phase != nil && phase.lane == laneAutomatic {
					if err := p.checkAutomaticSendCapacity(tx, phase); err != nil {
						return err
					}
				}
				if err := tx.DispatchProviderAttempt(a.ID); err != nil {
					if phase != nil && phase.lane == laneAutomatic {
						p.mu.Lock()
						phase.sent = false
						p.mu.Unlock()
					}
					return err
				}
				return nil
			})
			if err == nil {
				dispatched.Store(true)
			} else if errors.Is(err, errCapacityDeferred) || errors.Is(err, app.ErrScanAttemptBudgetDeferred) || errors.Is(err, app.ErrScanAttemptBudgetSpent) || ProviderAuthorityRefusal(err) {
				localBudgetRefusal.Store(&err)
			}
			return err
		}, func(progress ProviderProgress) error {
			if !dispatched.Load() {
				return domain.ErrTransition
			}
			return p.observeProgress(context.WithoutCancel(ctx), a, progress)
		})
		// The driver may return a generic no-send outcome after a callback
		// refusal. Retain the coordinator's exact local capacity decision.
		if refusal := localBudgetRefusal.Load(); !dispatched.Load() && refusal != nil {
			e = errors.Join(e, *refusal)
		}
		if !dispatched.Load() && phase != nil {
			p.mu.Lock()
			phase.unsentDone = true
			phase.unsentLocalClosed = providerLocalDrainConfirmed(out)
			p.mu.Unlock()
		}
	}
	return p.settleProvider(ctx, a, j, out, e, reconcile, outputAllowed, dispatched.Load(), ownerRuntime, phase)
}

func (p *ProviderCoordinator) pause(ctx context.Context, id, reason string) error {
	return p.Store.Write(ctx, func(tx app.WriteTx) error { return tx.PauseProviderJob(id, reason) })
}

func (p *ProviderCoordinator) observeProgress(ctx context.Context, a domain.ProviderAttempt, progress ProviderProgress) error {
	return p.Store.Write(ctx, func(tx app.WriteTx) error {
		current, e := tx.ProviderAttempt(a.ID)
		if e != nil {
			return e
		}
		state, reason := "running", ""
		if current.State == "outcome_unknown" {
			state, reason = "outcome_unknown", "transport_unknown"
		}
		for _, v := range progress.Observed {
			if v.AttemptID != a.ID {
				return domain.ErrInvalidTarget
			}
			if e = tx.ObserveProviderInput(a.ID, v.ReadID, v.ObservedOrigin); e != nil {
				return e
			}
		}
		return tx.ObserveProviderAttempt(a.ID, state, progress.RequestID, progress.SessionID, reason)
	})
}
func (p *ProviderCoordinator) continueSaved(ctx context.Context, expected domain.Job, saved domain.ProviderAttempt, objects []domain.Object) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	// Explicit AI-disabled guard before reading bytes or calling ClaimJob:
	// a saved continuation must never silently claim and complete with a no-op
	// Apply even if Bytes is non-nil under AI OFF.
	if p.Disabled {
		_ = p.pauseContinuation(context.WithoutCancel(ctx), expected, "saved_result_unavailable")
		return domain.ErrReconciliation
	}
	reader, ok := p.Bytes.(interface {
		Read(context.Context, domain.Object, domain.Pin, func(io.ReadSeeker) error) error
	})
	if !ok || len(objects) == 0 {
		_ = p.pauseContinuation(context.WithoutCancel(ctx), expected, "saved_result_unavailable")
		return domain.ErrReconciliation
	}
	claim := func() error {
		if p.Prepare != nil {
			if e := p.Prepare(ctx, saved); e != nil {
				return e
			}
		}
		return p.Store.Write(ctx, func(tx app.WriteTx) error {
			j, e := tx.Job(expected.ID)
			if e != nil {
				return e
			}
			a, e := tx.ProviderAttempt(saved.ID)
			if e != nil {
				return e
			}
			if j.AttemptGeneration != expected.AttemptGeneration || a.ApplyGeneration != saved.ApplyGeneration || a.ResultHash != saved.ResultHash {
				return domain.ErrStaleWorker
			}
			if e = app.GuardProviderContinuation(tx, a); e != nil {
				return e
			}
			currentObjects, e := app.ProviderSavedObjects(tx, a)
			if e != nil {
				return e
			}
			if len(currentObjects) != len(objects) {
				return domain.ErrReconciliation
			}
			for index, object := range currentObjects {
				if object.Hash != objects[index].Hash || object.Size != objects[index].Size {
					return domain.ErrReconciliation
				}
			}
			if _, e = tx.ClaimJob(j.ID); e != nil {
				return e
			}
			return tx.ApplyProviderResult(a.ID, func(tx app.WriteTx) error {
				if p.Apply != nil {
					return p.Apply(tx, a)
				}
				return nil
			})
		})
	}
	var e error
	reason := "saved_result_unavailable"
	for index, object := range objects {
		callbackEntered := false
		e = reader.Read(ctx, object, domain.Pin{Kind: "provider_continuation", OwnerID: saved.ID}, func(io.ReadSeeker) error {
			callbackEntered = true
			if index == len(objects)-1 {
				return claim()
			}
			return nil
		})
		if e != nil {
			if callbackEntered || errors.Is(e, domain.ErrDenied) || errors.Is(e, domain.ErrPrecondition) || errors.Is(e, domain.ErrReconciliation) {
				reason = providerPreparationReason(e)
			} else if index != len(objects)-1 {
				reason = "captured_input_unavailable"
				if errors.Is(e, domain.ErrContentIntegrity) {
					reason = "captured_input_invalid"
				}
			}
			break
		}
	}
	if e != nil && ctx.Err() == nil {
		_ = p.pauseContinuation(context.WithoutCancel(ctx), expected, reason)
	}
	return e
}

func (p *ProviderCoordinator) pauseContinuation(ctx context.Context, expected domain.Job, reason string) error {
	return p.Store.Write(ctx, func(tx app.WriteTx) error {
		j, e := tx.Job(expected.ID)
		if e != nil {
			return e
		}
		if j.AttemptGeneration != expected.AttemptGeneration || j.State != "queued" || j.CancelRequested {
			return nil
		}
		if err := tx.PauseProviderJob(j.ID, reason); err != nil {
			return err
		}
		return settleParentScanAfterChild(tx, j)
	})
}

// These are local preparation/authority categories, never backend terminal facts.
func providerPreparationReason(e error) string {
	switch {
	case errors.Is(e, app.ErrScanAttemptBudgetSpent):
		return "provider_attempt_budget_exhausted"
	case errors.Is(e, domain.ErrNotFound), errors.Is(e, domain.ErrDeleting):
		return "captured_input_unavailable"
	case errors.Is(e, domain.ErrInvalidTarget), errors.Is(e, domain.ErrContentIntegrity):
		return "captured_input_invalid"
	case errors.Is(e, domain.ErrDenied), errors.Is(e, domain.ErrPrecondition), errors.Is(e, domain.ErrReconciliation):
		return "authority_reconciliation_required"
	default:
		return "preparation_failed"
	}
}

func attemptProviderID(j domain.Job, a domain.ProviderAttempt) string {
	if a.Provider != "" {
		return a.Provider
	}
	if a.Transport != nil && a.Transport.Provider != "" {
		return a.Transport.Provider
	}
	var scope domain.ProviderScope
	if json.Unmarshal(j.Scope, &scope) == nil && scope.ProviderID != "" {
		return scope.ProviderID
	}
	return ""
}

func (p *ProviderCoordinator) selectDriver(providerID string) (ProviderDriver, bool) {
	if p.Registry != nil {
		if providerID != "" {
			return p.Registry.Driver(providerID)
		}
		if def := p.Registry.DefaultID(); def != "" {
			return p.Registry.Driver(def)
		}
		return nil, false
	}
	if p.Driver != nil {
		return p.Driver, true
	}
	return nil, false
}
