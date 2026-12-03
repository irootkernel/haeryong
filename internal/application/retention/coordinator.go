package retention

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"time"

	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type BackupRetirer interface {
	ExpireBackupSet(ctx context.Context, target domain.CopySet, runJobID string, runGen int64, liveConfigRev int64, liveDuration time.Duration, wallNow time.Time, checkClockTx func(tx app.WriteTx) (time.Time, bool, string, func(), error)) (domain.BackupRetirementDecision, error)
	ContinueBackupRetirement(ctx context.Context, set domain.CopySet, wallNow time.Time) (outcome, reason string, err error)
}

type ProtectedTreeObserver interface {
	DiscoverProtectedTrees(ctx context.Context) (domain.ProtectedTreesSummary, error)
}

type readOnlyTrashBlocker interface {
	TrashCandidateBlockedReadOnly(ctx context.Context, documentID string) (bool, string, error)
}

type retentionTurn struct {
	cancel context.CancelFunc
	done   chan struct{}
}

// Coordinator owns dedicated daemon-driven retention lifecycle sweeps, clock
// anomaly safeguards, eligibility/audit queries, and bounded same-runtime
// committed backup retirement continuation (TASK-009-05).
type Coordinator struct {
	Store                       app.Store
	Auth                        *appauth.Service
	Backups                     BackupRetirer
	Trees                       ProtectedTreeObserver
	Clock                       domain.Clock
	ForwardJumpTolerance        time.Duration
	RestartForwardJumpThreshold time.Duration
	PollInterval                time.Duration
	NoProgressCooldown          time.Duration
	Fault                       func(stage string) error

	mu                  sync.Mutex
	seenStart           bool
	prevWall            time.Time
	prevMono            time.Duration
	lastPollMono        time.Duration
	hasPolled           bool
	probeCursor         domain.RetentionDueProbeCursor
	probeConfigRev      int64
	admittedCatIdx      int
	noProgressActive    bool
	noProgressConfigRev int64
	noProgressCats      [4]bool
	noProgressMono      time.Duration
	activeTurn          *retentionTurn
	pollErr             error
}

func New(store app.Store, auth *appauth.Service, backups BackupRetirer, trees ProtectedTreeObserver, clock domain.Clock) *Coordinator {
	if clock == nil {
		clock = NewRealClock()
	}
	return &Coordinator{
		Store:                       store,
		Auth:                        auth,
		Backups:                     backups,
		Trees:                       trees,
		Clock:                       clock,
		ForwardJumpTolerance:        DefaultForwardJumpTolerance,
		RestartForwardJumpThreshold: DefaultRestartForwardJumpThreshold,
		PollInterval:                DefaultPollInterval,
		NoProgressCooldown:          DefaultNoProgressCooldown,
	}
}

func (c *Coordinator) wallNow() time.Time {
	if c.Clock != nil {
		return c.Clock.WallNow().UTC().Round(0)
	}
	return time.Now().UTC().Round(0)
}

func (c *Coordinator) monoNow() time.Duration {
	if c.Clock != nil {
		return c.Clock.MonoNow()
	}
	return 0
}

func (c *Coordinator) forwardJumpTolerance() time.Duration {
	if c.ForwardJumpTolerance > 0 {
		return c.ForwardJumpTolerance
	}
	return DefaultForwardJumpTolerance
}

func (c *Coordinator) restartJumpThreshold() time.Duration {
	if c.RestartForwardJumpThreshold > 0 {
		return c.RestartForwardJumpThreshold
	}
	return DefaultRestartForwardJumpThreshold
}

func (c *Coordinator) pollInterval() time.Duration {
	if c.PollInterval >= 0 {
		return c.PollInterval
	}
	return DefaultPollInterval
}

func (c *Coordinator) noProgressCooldown() time.Duration {
	if c.NoProgressCooldown > 0 {
		return c.NoProgressCooldown
	}
	return DefaultNoProgressCooldown
}

func (c *Coordinator) ResetClockBaseline() {
	c.setClockBaseline(c.wallNow(), c.monoNow())
}

func (c *Coordinator) setClockBaseline(wall time.Time, mono time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.seenStart = true
	c.prevWall = wall.UTC().Round(0)
	c.prevMono = mono
	c.probeCursor = domain.RetentionDueProbeCursor{}
	c.noProgressActive = false
	c.noProgressCats = [4]bool{}
}

func (c *Coordinator) faultAt(stage string) error {
	if c.Fault != nil {
		return c.Fault(stage)
	}
	return nil
}

// evaluateClockTx samples the current wall and monotonic clock and verifies
// against persisted retention_state and the in-process baseline inside the
// caller's Store.Write transaction (zero nested writes). It returns a
// post-commit baseline publisher (nil when paused or anomaly detected) so a
// rolled-back BeforeCommit/tx.Commit can never overwrite the pre-anomaly
// baseline or swallow a forward jump.
func (c *Coordinator) evaluateClockTx(tx app.WriteTx) (time.Time, bool, string, func(), error) {
	c.mu.Lock()
	seenStart := c.seenStart
	prevWall := c.prevWall
	prevMono := c.prevMono
	wallNow := c.wallNow()
	monoNow := c.monoNow()
	c.mu.Unlock()

	stamp := wallNow.Format(time.RFC3339Nano)
	publishNormal := func() {
		c.mu.Lock()
		c.seenStart = true
		c.prevWall = wallNow
		c.prevMono = monoNow
		c.mu.Unlock()
	}

	eval, err := tx.ConfirmedRetentionPolicy()
	if err != nil {
		return wallNow, false, "", nil, err
	}
	state, err := tx.RetentionState()
	if err != nil {
		return wallNow, false, "", nil, err
	}
	if state.ClockAnomalyPaused {
		reason := state.ClockAnomalyReason
		if reason == "" {
			reason = "clock_anomaly_paused"
		}
		// Never advance/rebaseline in memory while an anomaly remains unreconciled.
		return wallNow, true, reason, nil, nil
	}

	var persistedWall time.Time
	if state.LastObservedWallAt != "" {
		if parsed, pErr := time.Parse(time.RFC3339Nano, state.LastObservedWallAt); pErr == nil {
			persistedWall = parsed.UTC().Round(0)
		}
	}

	// While auto_purge_enabled is false or recovery hold is active, advance
	// last_observed_wall_at monotonically without tripping clock_anomaly_paused.
	if !eval.Policy.AutoPurgeEnabled || eval.RecoveryHoldActive {
		if persistedWall.IsZero() || wallNow.After(persistedWall) {
			state.LastObservedWallAt = stamp
			state.UpdatedAt = stamp
			if err := tx.SaveRetentionState(state); err != nil {
				return wallNow, false, "", nil, err
			}
		}
		return wallNow, false, "", publishNormal, nil
	}

	// Check forward clock jumps while auto_purge_enabled == true.
	jumpReason := ""
	fromWall := persistedWall
	if seenStart {
		wallDelta := wallNow.Sub(prevWall)
		monoDelta := monoNow - prevMono
		if wallDelta > monoDelta+c.forwardJumpTolerance() {
			jumpReason = "suspected_forward_clock_jump"
			fromWall = prevWall
		}
	} else if !persistedWall.IsZero() && wallNow.Sub(persistedWall) > c.restartJumpThreshold() {
		jumpReason = "suspected_forward_clock_jump_across_restart"
		fromWall = persistedWall
	}

	if jumpReason != "" {
		state.ClockAnomalyPaused = true
		state.ClockAnomalyReason = jumpReason
		state.ClockAnomalyFromAt = fromWall.Format(time.RFC3339Nano)
		state.ClockAnomalyToAt = stamp
		state.ClockAnomalyDetectedAt = stamp
		state.UpdatedAt = stamp
		if err := tx.SaveRetentionState(state); err != nil {
			return wallNow, false, "", nil, err
		}
		// Pause any active sweep keeping active_slot=1 so no second sweep starts.
		if run, j, ok, err := tx.ActiveRetentionRun(); err != nil {
			return wallNow, false, "", nil, err
		} else if ok && j.State != "paused" && j.State != "completed" && j.State != "failed" && j.State != "cancelled" {
			if err := tx.PauseRetentionRun(run.JobID, j.AttemptGeneration, "clock_anomaly_paused"); err != nil && !errors.Is(err, domain.ErrStaleWorker) {
				return wallNow, false, "", nil, err
			}
		}
		if err := tx.AppendRetentionAudit(domain.RetentionAuditEntry{
			RunConfigRevision: eval.ConfigRevision,
			Category:          "clock",
			TargetKind:        "retention_clock",
			TargetID:          "singleton",
			Outcome:           "paused",
			Reason:            jumpReason,
			Detail:            mustJSON(map[string]any{"from_at": state.ClockAnomalyFromAt, "to_at": state.ClockAnomalyToAt}),
			CreatedAt:         stamp,
		}); err != nil {
			return wallNow, false, "", nil, err
		}
		// Keep pre-anomaly baseline intact in memory so any commit rollback re-detects the jump.
		return wallNow, true, jumpReason, nil, nil
	}

	// Normal forward wall progression: advance monotonically, never move backward.
	if persistedWall.IsZero() || wallNow.After(persistedWall) {
		state.LastObservedWallAt = stamp
		state.UpdatedAt = stamp
		if err := tx.SaveRetentionState(state); err != nil {
			return wallNow, false, "", nil, err
		}
	}
	return wallNow, false, "", publishNormal, nil
}

// EvaluateClock checks for in-process or cross-restart forward wall jumps and
// updates last_observed_wall_at monotonically without moving backward.
func (c *Coordinator) EvaluateClock(ctx context.Context) (bool, string, error) {
	var paused bool
	var reason string
	var publish func()
	err := c.Store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		_, paused, reason, publish, err = c.evaluateClockTx(tx)
		return err
	})
	if err == nil && publish != nil {
		publish()
	}
	return paused, reason, err
}

func (c *Coordinator) turnBusyLocked() bool {
	if c.activeTurn == nil {
		return false
	}
	select {
	case <-c.activeTurn.done:
		c.activeTurn = nil
		return false
	default:
		return true
	}
}

// ScheduleRetention launches at most one asynchronous retention sweep turn owned
// by the dispatcher so independent queued work (imports, seals, copies) keeps
// advancing during long backup verification/custody phases while StopRetention
// drains the in-flight turn cleanly before shutdown.
func (c *Coordinator) ScheduleRetention(ctx context.Context, jobID string) error {
	c.mu.Lock()
	if c.turnBusyLocked() {
		c.mu.Unlock()
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	turn := &retentionTurn{cancel: cancel, done: done}
	c.activeTurn = turn
	c.mu.Unlock()

	go func() {
		defer close(done)
		defer cancel()
		_ = c.Process(runCtx, jobID)
	}()
	return nil
}

// ScheduleCommittedRetirements checks for due same-runtime committed backup
// retirements and, when no retention turn is currently active, runs them on
// the single dispatcher-owned retention turn so filesystem custody waits never
// block the serial dispatcher or overlap with a retention sweep.
func (c *Coordinator) ScheduleCommittedRetirements(ctx context.Context) error {
	if c.Backups == nil {
		return nil
	}
	c.mu.Lock()
	if c.turnBusyLocked() {
		c.mu.Unlock()
		return nil
	}
	wallNow := c.wallNow()
	stamp := wallNow.Format(time.RFC3339Nano)
	c.mu.Unlock()

	var due []domain.CopySet
	if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		due, err = tx.DueCommittedBackupRetirements(stamp, 8)
		return err
	}); err != nil {
		return err
	}
	if len(due) == 0 {
		return nil
	}

	c.mu.Lock()
	if c.turnBusyLocked() {
		c.mu.Unlock()
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	turn := &retentionTurn{cancel: cancel, done: done}
	c.activeTurn = turn
	c.mu.Unlock()

	go func() {
		defer close(done)
		defer cancel()
		for _, set := range due {
			if runCtx.Err() != nil {
				return
			}
			_, _, _ = c.Backups.ContinueBackupRetirement(runCtx, set, wallNow)
		}
	}()
	return nil
}

// ScheduleRetentionPoll runs scheduled clock evaluation and bounded due-work
// admission on the single dispatcher-owned nonblocking retention turn so
// read-only blocker verification never stalls the serial dispatcher tick and
// drains cleanly on StopRetention. Scheduled admission errors are preserved
// strictly for ScheduleRetentionPoll/StopRetention without being cleared by
// ScheduleCommittedRetirements or changing Process/continuation retry policy.
func (c *Coordinator) ScheduleRetentionPoll(ctx context.Context) error {
	c.mu.Lock()
	if c.turnBusyLocked() {
		c.mu.Unlock()
		return nil
	}
	if c.pollErr != nil {
		err := c.pollErr
		c.pollErr = nil
		c.mu.Unlock()
		return err
	}
	mono := c.monoNow()
	if c.hasPolled && c.pollInterval() > 0 && mono-c.lastPollMono < c.pollInterval() {
		c.mu.Unlock()
		return nil
	}
	c.lastPollMono = mono
	c.hasPolled = true
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	turn := &retentionTurn{cancel: cancel, done: done}
	c.activeTurn = turn
	c.mu.Unlock()

	go func() {
		defer close(done)
		defer cancel()
		if _, err := c.AdmitSweep(runCtx, "scheduled"); err != nil && runCtx.Err() == nil {
			c.mu.Lock()
			c.pollErr = err
			c.mu.Unlock()
		}
	}()
	return nil
}

// PollRetention evaluates clock safeguards and admits at most one dedicated
// lifecycle retention sweep when live owner-confirmed policy authorizes it and
// eligible work exists.
func (c *Coordinator) PollRetention(ctx context.Context) error {
	c.mu.Lock()
	if c.activeTurn != nil {
		select {
		case <-c.activeTurn.done:
			c.activeTurn = nil
		default:
			c.mu.Unlock()
			return nil
		}
	}
	mono := c.monoNow()
	if c.hasPolled && c.pollInterval() > 0 && mono-c.lastPollMono < c.pollInterval() {
		c.mu.Unlock()
		return nil
	}
	c.lastPollMono = mono
	c.hasPolled = true
	c.mu.Unlock()

	// Reuse AdmitSweep's single Store.Write transaction for both clock evaluation
	// and bounded due-work admission (no redundant double write-lock acquisition).
	_, err := c.AdmitSweep(ctx, "scheduled")
	return err
}

// PollCommittedRetirements drives already-committed same-runtime expiring and
// retiring_custody backup rows independently of sweep lifetime or later policy
// disablement (EEP-T05-03). Zero new admission or complete-set evaluation occurs.
func (c *Coordinator) PollCommittedRetirements(ctx context.Context) error {
	if c.Backups == nil {
		return nil
	}
	wallNow := c.wallNow()
	stamp := wallNow.Format(time.RFC3339Nano)
	var due []domain.CopySet
	if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		due, err = tx.DueCommittedBackupRetirements(stamp, 8)
		return err
	}); err != nil {
		return err
	}
	for _, set := range due {
		if ctx.Err() != nil {
			return nil
		}
		_, _, _ = c.Backups.ContinueBackupRetirement(ctx, set, wallNow)
	}
	return nil
}

func (c *Coordinator) StopRetention() error {
	c.mu.Lock()
	turn := c.activeTurn
	c.mu.Unlock()
	if turn != nil {
		turn.cancel()
		<-turn.done
		c.mu.Lock()
		if c.activeTurn == turn {
			c.activeTurn = nil
		}
		c.mu.Unlock()
	}
	c.mu.Lock()
	err := c.pollErr
	c.pollErr = nil
	c.mu.Unlock()
	return err
}

func retentionCategoryIndex(cat string) int {
	switch cat {
	case "trash":
		return 0
	case "backups":
		return 1
	case "completed_job_detail":
		return 2
	case "diagnostic_data":
		return 3
	default:
		return -1
	}
}

func createRetentionRunTx(tx app.WriteTx, eval domain.ConfirmedRetentionEvaluation, lib domain.Library, triggerKind, stamp string) (string, error) {
	jobID, err := service.NewID()
	if err != nil {
		return "", err
	}
	slot := 1
	scope := mustJSON(map[string]any{
		"lifecycle_kind":  "retention_sweep",
		"owner_id":        eval.OwnerPrincipalID,
		"trigger_kind":    triggerKind,
		"config_revision": eval.ConfigRevision,
	})
	initialCursor := mustJSON(map[string]any{
		"stage_cursor": map[string]any{"stage": "trash", "after_id": ""},
		"batch_trace":  []any{},
	})
	job := domain.Job{
		ID:             jobID,
		Kind:           "lifecycle",
		Scope:          scope,
		ConfigRevision: eval.ConfigRevision,
	}
	run := domain.RetentionRun{
		JobID:             jobID,
		RuntimeGeneration: lib.RuntimeGeneration,
		ConfigRevision:    eval.ConfigRevision,
		OwnerID:           eval.OwnerPrincipalID,
		TriggerKind:       triggerKind,
		Stage:             "trash",
		ActiveSlot:        &slot,
		CursorJSON:        initialCursor,
		SummaryJSON:       []byte(`{}`),
		StartedAt:         stamp,
		UpdatedAt:         stamp,
	}
	if err := tx.CreateRetentionRun(job, run); err != nil {
		return "", err
	}
	return jobID, nil
}

// AdmitSweep admits one retention sweep job if live confirmed policy authorizes
// at least one finite category, no active sweep occupies active_slot=1, and (for
// scheduled polling) bounded rotating due-work detection finds a due candidate
// outside a no-progress cooldown window.
func (c *Coordinator) AdmitSweep(ctx context.Context, triggerKind string) (string, error) {
	if triggerKind == "" {
		triggerKind = "scheduled"
	}
	c.mu.Lock()
	startCursor := c.probeCursor
	startProbeRev := c.probeConfigRev
	noProgActive := c.noProgressActive
	noProgRev := c.noProgressConfigRev
	noProgCats := c.noProgressCats
	noProgMono := c.noProgressMono
	c.mu.Unlock()

	var admittedID string
	admittedCat := -1
	var candidateTrashDocID string
	var candidateRuntime string
	var nextCursor domain.RetentionDueProbeCursor
	var nextProbeRev int64
	var probeUpdated bool
	var publishBaseline func()
	roBlocker, hasROBlocker := c.Store.(readOnlyTrashBlocker)
	err := c.Store.Write(ctx, func(tx app.WriteTx) error {
		wallNow, paused, _, publish, err := c.evaluateClockTx(tx)
		if err != nil || paused {
			return err
		}
		publishBaseline = publish
		stamp := wallNow.Format(time.RFC3339Nano)
		eval, err := tx.ConfirmedRetentionPolicy()
		if err != nil {
			return err
		}
		if !eval.Authorized || !hasAnyFiniteCategory(eval.Policy) {
			return nil
		}
		state, err := tx.RetentionState()
		if err != nil {
			return err
		}
		if state.ClockAnomalyPaused {
			return nil
		}
		if _, _, exists, err := tx.ActiveRetentionRun(); err != nil {
			return err
		} else if exists {
			return nil
		}
		if triggerKind == "scheduled" {
			cur := startCursor
			if startProbeRev != eval.ConfigRevision {
				cur = domain.RetentionDueProbeCursor{}
			}
			cur.SkipCategories = [4]bool{}
			if noProgActive && noProgRev == eval.ConfigRevision && (c.monoNow()-noProgMono) < c.noProgressCooldown() {
				cur.SkipCategories = noProgCats
			}
			probe, err := tx.ProbeRetentionDueWork(wallNow, eval.Policy, cur, 16)
			if err != nil {
				return err
			}
			probe.NextCursor.SkipCategories = [4]bool{}
			nextCursor = probe.NextCursor
			nextProbeRev = eval.ConfigRevision
			probeUpdated = true
			if !probe.HasDue {
				return nil
			}
			admittedCat = retentionCategoryIndex(probe.DueCategory)
			if probe.DueCategory == "trash" && hasROBlocker {
				// Release Store.mu before evaluating transitive TrashPurgeBlocked on a
				// cancellable read-only WAL snapshot, then fence admission in a short tx.
				lib, err := tx.Library()
				if err != nil {
					return err
				}
				candidateRuntime = lib.RuntimeGeneration
				candidateTrashDocID = strings.TrimPrefix(probe.DueKey, "trash:")
				return nil
			}
		}
		lib, err := tx.Library()
		if err != nil {
			return err
		}
		jobID, err := createRetentionRunTx(tx, eval, lib, triggerKind, stamp)
		if err != nil {
			return err
		}
		admittedID = jobID
		return nil
	})
	if err == nil {
		if publishBaseline != nil {
			publishBaseline()
		}
		if probeUpdated || admittedID != "" {
			c.mu.Lock()
			if probeUpdated {
				c.probeCursor = nextCursor
				c.probeConfigRev = nextProbeRev
			}
			if admittedID != "" {
				c.admittedCatIdx = admittedCat
			}
			c.mu.Unlock()
		}
	}
	if err != nil || candidateTrashDocID == "" {
		return admittedID, err
	}

	// Verify Trash candidate blockers strictly outside Store.mu on a cancellable
	// read-only WAL snapshot so independent writers and the dispatcher tick never wait.
	if fErr := c.faultAt("trash_ro_blocker_check"); fErr != nil {
		return "", fErr
	}
	blocked, _, roErr := roBlocker.TrashCandidateBlockedReadOnly(ctx, candidateTrashDocID)
	if roErr != nil || blocked {
		return "", roErr
	}

	// Short admission fence after read-only confirmation: recheck clock, exact probed
	// config revision & runtime, active_slot, and PK-indexed Trash lifecycle/age so
	// owner policy lengthening or concurrent restore never admits an obsolete candidate.
	var publishFence func()
	err = c.Store.Write(ctx, func(tx app.WriteTx) error {
		wallNow, paused, _, publish, err := c.evaluateClockTx(tx)
		if err != nil || paused {
			return err
		}
		publishFence = publish
		stamp := wallNow.Format(time.RFC3339Nano)
		eval, err := tx.ConfirmedRetentionPolicy()
		if err != nil {
			return err
		}
		if !eval.Authorized || (nextProbeRev > 0 && eval.ConfigRevision != nextProbeRev) {
			return nil
		}
		trashDur, finite := ParseDuration(eval.Policy.Trash)
		if !finite {
			return nil
		}
		state, err := tx.RetentionState()
		if err != nil {
			return err
		}
		if state.ClockAnomalyPaused {
			return nil
		}
		if _, _, exists, err := tx.ActiveRetentionRun(); err != nil {
			return err
		} else if exists {
			return nil
		}
		lib, err := tx.Library()
		if err != nil {
			return err
		}
		if candidateRuntime != "" && lib.RuntimeGeneration != candidateRuntime {
			return nil
		}
		doc, err := tx.LifecycleDocument(candidateTrashDocID)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return nil
			}
			return err
		}
		if doc.Lifecycle != "trash" || doc.TrashedAt == nil || *doc.TrashedAt == "" {
			return nil
		}
		trashedAt, pErr := time.Parse(time.RFC3339Nano, *doc.TrashedAt)
		if pErr != nil {
			return nil
		}
		trashedAt = trashedAt.UTC().Round(0)
		if trashedAt.After(wallNow) || wallNow.Sub(trashedAt) < trashDur {
			return nil
		}
		jobID, err := createRetentionRunTx(tx, eval, lib, triggerKind, stamp)
		if err != nil {
			return err
		}
		admittedID = jobID
		return nil
	})
	if err == nil {
		if publishFence != nil {
			publishFence()
		}
		if admittedID != "" {
			c.mu.Lock()
			c.admittedCatIdx = 0
			c.mu.Unlock()
		}
	}
	return admittedID, err
}

type sweepSummary struct {
	ConfigRevision    int64            `json:"config_revision"`
	TrashPurged       int              `json:"trash_purged"`
	TrashProtected    int              `json:"trash_protected"`
	TrashSkipped      int              `json:"trash_skipped"`
	BackupsExpired    int              `json:"backups_expired"`
	BackupsProtected  int              `json:"backups_protected"`
	BackupsSkipped    int              `json:"backups_skipped"`
	DetailTrimmed     int              `json:"detail_trimmed"`
	EventsTrimmed     int64            `json:"events_trimmed"`
	AuditTrimmed      int64            `json:"audit_trimmed"`
	HaltedReason      string           `json:"halted_reason,omitempty"`
	CategoryRevisions map[string]int64 `json:"category_revisions,omitempty"`
}

func (s sweepSummary) totalMutations() int64 {
	return int64(s.TrashPurged+s.BackupsExpired+s.DetailTrimmed) + s.EventsTrimmed + s.AuditTrimmed
}

// Process executes one retention sweep job step-by-step under live policy,
// clock, and cancellation rechecks, writing producer-owned transient trace to
// retention_runs.cursor_json.
func (c *Coordinator) Process(ctx context.Context, jobID string) error {
	// 1. Check clock before starting/resuming work.
	paused, _, err := c.EvaluateClock(ctx)
	if err != nil {
		return err
	}
	if paused {
		return nil
	}

	// 2. Claim or reconcile the sweep job.
	var j domain.Job
	var run domain.RetentionRun
	var shouldStop bool
	err = c.Store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		j, err = tx.JobRow(jobID)
		if err != nil {
			return err
		}
		if j.Kind != "lifecycle" {
			return domain.ErrTransition
		}
		run, err = tx.RetentionRun(jobID)
		if err != nil {
			return err
		}
		if j.State == "completed" || j.State == "failed" || j.State == "cancelled" || j.State == "paused" {
			shouldStop = true
			return nil
		}
		if j.CancelRequested {
			shouldStop = true
			return tx.ConfirmStop(jobID, j.AttemptGeneration)
		}
		if j.State == "interrupted" {
			if err := tx.ReconcileJob(jobID); err != nil {
				return err
			}
			j, err = tx.JobRow(jobID)
			if err != nil {
				return err
			}
			if j.CancelRequested {
				shouldStop = true
				return nil
			}
		}
		if j.State == "queued" {
			j, err = tx.ClaimJob(jobID)
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil || shouldStop {
		return err
	}

	return c.RunSweep(ctx, j, run)
}

func (c *Coordinator) finishHaltedTx(tx app.WriteTx, j domain.Job, configRev int64, stage, reason string, summary sweepSummary, wallNow time.Time) error {
	stamp := wallNow.UTC().Round(0).Format(time.RFC3339Nano)
	jid := j.ID
	summary.ConfigRevision = configRev
	summary.HaltedReason = reason
	if err := tx.AppendRetentionAudit(domain.RetentionAuditEntry{
		JobID:             &jid,
		RunConfigRevision: configRev,
		Category:          stage,
		TargetKind:        "retention_run",
		TargetID:          j.ID,
		Outcome:           "skipped",
		Reason:            reason,
		Detail:            mustJSON(map[string]any{"halted_stage": stage}),
		CreatedAt:         stamp,
	}); err != nil {
		return err
	}
	st, err := tx.RetentionState()
	if err != nil {
		return err
	}
	st.LastEvaluatedAt = stamp
	st.LastRunJobID = j.ID
	st.LastConfigRevision = configRev
	st.UpdatedAt = stamp
	if err := tx.SaveRetentionState(st); err != nil {
		return err
	}
	return tx.FinishRetentionRun(j.ID, j.AttemptGeneration, "", mustJSON(summary))
}

// RunSweep executes the 4-stage retention sweep and serves as the actual
// producer of retention_runs.cursor_json (stage_cursor & batch_trace).
func (c *Coordinator) RunSweep(ctx context.Context, j domain.Job, run domain.RetentionRun) error {
	summary := sweepSummary{ConfigRevision: run.ConfigRevision, CategoryRevisions: map[string]int64{}}
	if len(run.SummaryJSON) > 0 {
		_ = json.Unmarshal(run.SummaryJSON, &summary)
		if summary.CategoryRevisions == nil {
			summary.CategoryRevisions = map[string]int64{}
		}
	}

	cursorObj := map[string]any{}
	if len(run.CursorJSON) > 0 {
		_ = json.Unmarshal(run.CursorJSON, &cursorObj)
	}
	if cursorObj == nil {
		cursorObj = map[string]any{}
	}
	resumedAfter := ""
	if sc, ok := cursorObj["stage_cursor"].(map[string]any); ok {
		if st, ok := sc["stage"].(string); ok && st == run.Stage {
			if a, ok := sc["after_id"].(string); ok {
				resumedAfter = a
			}
		}
	}
	trace := []map[string]any{}
	if rawTrace, ok := cursorObj["batch_trace"].([]any); ok {
		for _, item := range rawTrace {
			if m, ok := item.(map[string]any); ok {
				trace = append(trace, m)
			}
		}
	}

	// fenceTx verifies clock, active job generation/cancellation, and confirmed
	// policy atomically inside a mutating Store.Write transaction.
	fenceTx := func(tx app.WriteTx) (domain.ConfirmedRetentionEvaluation, time.Time, string, bool, func(), error) {
		wallNow, paused, pauseReason, publish, err := c.evaluateClockTx(tx)
		if err != nil {
			return domain.ConfirmedRetentionEvaluation{}, wallNow, "", false, nil, err
		}
		if paused {
			return domain.ConfirmedRetentionEvaluation{}, wallNow, pauseReason, false, nil, nil
		}
		curJob, err := tx.JobRow(j.ID)
		if err != nil {
			return domain.ConfirmedRetentionEvaluation{}, wallNow, "", false, nil, err
		}
		if curJob.CancelRequested {
			if err := tx.ConfirmStop(j.ID, curJob.AttemptGeneration); err != nil {
				return domain.ConfirmedRetentionEvaluation{}, wallNow, "", false, nil, err
			}
			return domain.ConfirmedRetentionEvaluation{}, wallNow, "job_cancelled", false, nil, nil
		}
		if curJob.State != "running" || curJob.AttemptGeneration != j.AttemptGeneration {
			return domain.ConfirmedRetentionEvaluation{}, wallNow, "run_superseded", false, nil, nil
		}
		eval, err := tx.ConfirmedRetentionPolicy()
		if err != nil {
			return domain.ConfirmedRetentionEvaluation{}, wallNow, "", false, nil, err
		}
		if !eval.Authorized {
			return eval, wallNow, eval.Reason, false, publish, nil
		}
		return eval, wallNow, "", true, publish, nil
	}

	persistCursor := func(stage, afterID string, stepInfo map[string]any) (bool, error) {
		if stepInfo != nil {
			stepInfo["stage"] = stage
			stepInfo["at"] = c.wallNow().Format(time.RFC3339Nano)
			trace = append(trace, stepInfo)
			if len(trace) > 32 {
				trace = trace[len(trace)-32:]
			}
		}
		cursorObj["stage_cursor"] = map[string]any{"stage": stage, "after_id": afterID}
		cursorObj["batch_trace"] = trace
		rawCursor := mustJSON(cursorObj)
		rawSummary := mustJSON(summary)
		var stopped bool
		err := c.Store.Write(ctx, func(tx app.WriteTx) error {
			curJob, err := tx.JobRow(j.ID)
			if err != nil {
				return err
			}
			if curJob.CancelRequested {
				stopped = true
				return tx.ConfirmStop(j.ID, curJob.AttemptGeneration)
			}
			if curJob.State != "running" || curJob.AttemptGeneration != j.AttemptGeneration {
				stopped = true
				return nil
			}
			curRun, err := tx.RetentionRun(run.JobID)
			if err != nil {
				return err
			}
			curRun.Stage = stage
			curRun.ConfigRevision = summary.ConfigRevision
			curRun.CursorJSON = rawCursor
			curRun.SummaryJSON = rawSummary
			curRun.UpdatedAt = c.wallNow().Format(time.RFC3339Nano)
			return tx.UpdateRetentionRun(curRun)
		})
		return stopped, err
	}

	checkLive := func() (domain.ConfirmedRetentionEvaluation, time.Time, bool, string, error) {
		if ctx.Err() != nil {
			return domain.ConfirmedRetentionEvaluation{}, c.wallNow(), false, "context_cancelled", ctx.Err()
		}
		var eval domain.ConfirmedRetentionEvaluation
		var wallNow time.Time
		var ok bool
		var reason string
		var publish func()
		err := c.Store.Write(ctx, func(tx app.WriteTx) error {
			var err error
			eval, wallNow, reason, ok, publish, err = fenceTx(tx)
			return err
		})
		if err != nil {
			return eval, wallNow, false, "", err
		}
		if publish != nil {
			publish()
		}
		if !ok {
			if reason != "job_cancelled" && reason != "run_superseded" && reason != "suspected_forward_clock_jump" && reason != "suspected_forward_clock_jump_across_restart" && reason != "clock_anomaly_paused" {
				summary.ConfigRevision = eval.ConfigRevision
				summary.HaltedReason = reason
			}
			return eval, wallNow, false, reason, nil
		}
		summary.ConfigRevision = eval.ConfigRevision
		return eval, wallNow, true, "", nil
	}

	isNonCompletionHalt := func(reason string) bool {
		switch reason {
		case "job_cancelled", "run_superseded", "suspected_forward_clock_jump", "suspected_forward_clock_jump_across_restart", "clock_anomaly_paused":
			return true
		default:
			return false
		}
	}

	stages := []string{"trash", "backups", "completed_job_detail", "diagnostic_data"}
	startIdx := 0
	if run.Stage == "complete" {
		startIdx = len(stages)
	} else {
		for i, st := range stages {
			if st == run.Stage {
				startIdx = i
				break
			}
		}
	}

	for _, stage := range stages[startIdx:] {
		eval, _, ok, haltReason, err := checkLive()
		if err != nil {
			return err
		}
		if !ok {
			if isNonCompletionHalt(haltReason) {
				return nil
			}
			return c.finishHalted(ctx, j, eval.ConfigRevision, stage, haltReason, summary)
		}

		summary.CategoryRevisions[stage] = eval.ConfigRevision
		jid := j.ID

		switch stage {
		case "trash":
			dur, finite := ParseDuration(eval.Policy.Trash)
			if !finite {
				summary.TrashSkipped++
				stopped, err := persistCursor("backups", "", map[string]any{"action": "skip", "reason": "category_indefinite"})
				if err != nil || stopped {
					return err
				}
				continue
			}
			after := ""
			if stage == run.Stage {
				after = resumedAfter
			}
		trashLoop:
			for {
				var batchItems []domain.TrashItem
				if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
					var err error
					batchItems, err = tx.TrashDocuments("", after, 64)
					return err
				}); err != nil {
					return err
				}
				if len(batchItems) == 0 {
					break
				}
				for _, item := range batchItems {
					after = item.DocumentID
					liveEval, preWall, liveOK, liveHalt, err := checkLive()
					if err != nil {
						return err
					}
					if !liveOK {
						if isNonCompletionHalt(liveHalt) {
							return nil
						}
						return c.finishHalted(ctx, j, liveEval.ConfigRevision, "trash", liveHalt, summary)
					}
					liveDur, liveFinite := ParseDuration(liveEval.Policy.Trash)
					if !liveFinite {
						summary.TrashSkipped++
						summary.CategoryRevisions["trash"] = liveEval.ConfigRevision
						if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
							return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
								JobID: &jid, RunConfigRevision: liveEval.ConfigRevision, Category: "trash",
								TargetKind: "document", TargetID: item.DocumentID, Outcome: "skipped", Reason: "category_indefinite", CreatedAt: preWall.Format(time.RFC3339Nano),
							})
						}); err != nil {
							return err
						}
						break trashLoop
					}
					initialCutoff := preWall.Add(-liveDur)
					if dur > 0 && liveDur > dur {
						// Duration was already lengthened since stage start.
						initialCutoff = preWall.Add(-dur)
					}
					if ferr := c.faultAt("trash_before_item"); ferr != nil {
						return ferr
					}
					var admitted bool
					var skipReason string
					var stoppedRun, haltedRun, brokeIndefinite bool
					var txConfigRev int64
					var txPublish func()
					if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
						txEval, freshWall, txHalt, txOK, publish, err := fenceTx(tx)
						if err != nil {
							return err
						}
						txPublish = publish
						if !txOK {
							if isNonCompletionHalt(txHalt) {
								stoppedRun = true
								return nil
							}
							haltedRun = true
							return c.finishHaltedTx(tx, j, txEval.ConfigRevision, "trash", txHalt, summary, freshWall)
						}
						txConfigRev = txEval.ConfigRevision
						if _, ok := ParseDuration(txEval.Policy.Trash); !ok {
							brokeIndefinite = true
							return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
								JobID: &jid, RunConfigRevision: txEval.ConfigRevision, Category: "trash",
								TargetKind: "document", TargetID: item.DocumentID, Outcome: "skipped", Reason: "category_indefinite", CreatedAt: freshWall.Format(time.RFC3339Nano),
							})
						}
						_, admitted, skipReason, err = tx.StartTimedTrashPurge(item.DocumentID, item.Revision, j.ID, j.AttemptGeneration, txEval.ConfigRevision, initialCutoff, freshWall)
						if err != nil {
							return err
						}
						if !admitted && skipReason != "" && skipReason != "within_retention_window" {
							outcome := "skipped"
							if skipReason != "duration_lengthened_ineligible" && skipReason != "category_indefinite" && skipReason != "future_timestamp" && skipReason != "missing_timestamp" && skipReason != "invalid_timestamp" && skipReason != "document_revision_changed" && skipReason != "not_in_trash" && skipReason != "document_not_found" {
								outcome = "protected"
							}
							if err := tx.AppendRetentionAudit(domain.RetentionAuditEntry{
								JobID: &jid, RunConfigRevision: txEval.ConfigRevision, Category: "trash",
								TargetKind: "document", TargetID: item.DocumentID, Outcome: outcome, Reason: skipReason, CreatedAt: freshWall.Format(time.RFC3339Nano),
							}); err != nil {
								return err
							}
						}
						return nil
					}); err != nil {
						return err
					}
					if txPublish != nil {
						txPublish()
					}
					if stoppedRun || haltedRun {
						return nil
					}
					if txConfigRev > 0 {
						summary.ConfigRevision = txConfigRev
						summary.CategoryRevisions["trash"] = txConfigRev
					}
					if brokeIndefinite {
						summary.TrashSkipped++
						break trashLoop
					}
					dur = liveDur
					if admitted {
						summary.TrashPurged++
					} else if skipReason == "active_or_unknown_provider_attempt" || skipReason == "unresolved_provider_orphan" || skipReason == "pending_provider_reconcile" || skipReason == "active_document_job" || skipReason == "active_check_or_source_capture" || skipReason == "active_draft_or_authoring_work" || skipReason == "purge_already_started" {
						summary.TrashProtected++
					} else {
						summary.TrashSkipped++
					}
					stopped, err := persistCursor("trash", after, map[string]any{"doc": item.DocumentID, "admitted": admitted, "reason": skipReason})
					if err != nil || stopped {
						return err
					}
				}
				if len(batchItems) < 64 {
					break
				}
			}
			stopped, err := persistCursor("backups", "", map[string]any{"trash_purged": summary.TrashPurged})
			if err != nil || stopped {
				return err
			}

		case "backups":
			dur, finite := ParseDuration(eval.Policy.Backups)
			if !finite {
				summary.BackupsSkipped++
				stopped, err := persistCursor("completed_job_detail", "", map[string]any{"action": "skip", "reason": "category_indefinite"})
				if err != nil || stopped {
					return err
				}
				continue
			}
			if c.Backups != nil {
				after := ""
				if stage == run.Stage {
					after = resumedAfter
				}
			backupsLoop:
				for {
					var page []domain.CopySet
					var lib domain.Library
					var owner domain.AuthState
					if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
						var err error
						lib, err = tx.Library()
						if err != nil {
							return err
						}
						owner, err = tx.AuthState()
						if err != nil {
							return err
						}
						page, err = tx.CopySets("backup", after, 64)
						return err
					}); err != nil {
						return err
					}
					if len(page) == 0 {
						break
					}
					for _, set := range page {
						after = set.ID
						if set.Stage != "complete" || set.Runtime != lib.RuntimeGeneration || set.LibraryID != lib.ID || set.OwnerID != owner.OwnerID {
							continue
						}
						liveEval, now, liveOK, liveHalt, err := checkLive()
						if err != nil {
							return err
						}
						if !liveOK {
							if isNonCompletionHalt(liveHalt) {
								return nil
							}
							return c.finishHalted(ctx, j, liveEval.ConfigRevision, "backups", liveHalt, summary)
						}
						liveDur, liveFinite := ParseDuration(liveEval.Policy.Backups)
						if !liveFinite {
							summary.BackupsSkipped++
							summary.CategoryRevisions["backups"] = liveEval.ConfigRevision
							if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
								return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
									JobID: &jid, RunConfigRevision: liveEval.ConfigRevision, Category: "backups",
									TargetKind: "backup_set", TargetID: set.ID, Outcome: "skipped", Reason: "category_indefinite", CreatedAt: now.Format(time.RFC3339Nano),
								})
							}); err != nil {
								return err
							}
							break backupsLoop
						}
						prevDur := dur
						dur = liveDur
						completedAt, pErr := time.Parse(time.RFC3339Nano, set.CompletedAt)
						if pErr != nil {
							summary.BackupsSkipped++
							continue
						}
						completedAt = completedAt.UTC().Round(0)
						if completedAt.After(now) {
							if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
								return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
									JobID: &jid, RunConfigRevision: liveEval.ConfigRevision, Category: "backups",
									TargetKind: "backup_set", TargetID: set.ID, Outcome: "skipped", Reason: "future_timestamp", CreatedAt: now.Format(time.RFC3339Nano),
								})
							}); err != nil {
								return err
							}
							summary.BackupsSkipped++
							stopped, err := persistCursor("backups", after, map[string]any{"set": set.ID, "outcome": "skipped", "reason": "future_timestamp"})
							if err != nil || stopped {
								return err
							}
							continue
						}
						if now.Sub(completedAt) < dur {
							if prevDur > 0 && dur > prevDur && now.Sub(completedAt) >= prevDur {
								if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
									return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
										JobID: &jid, RunConfigRevision: liveEval.ConfigRevision, Category: "backups",
										TargetKind: "backup_set", TargetID: set.ID, Outcome: "skipped", Reason: "duration_lengthened_ineligible", CreatedAt: now.Format(time.RFC3339Nano),
									})
								}); err != nil {
									return err
								}
							}
							summary.BackupsSkipped++
							stopped, err := persistCursor("backups", after, map[string]any{"set": set.ID, "outcome": "skipped", "reason": "within_retention_window"})
							if err != nil || stopped {
								return err
							}
							continue
						}
						if ferr := c.faultAt("backups_before_set"); ferr != nil {
							return ferr
						}
						dec, expErr := c.Backups.ExpireBackupSet(ctx, set, j.ID, j.AttemptGeneration, liveEval.ConfigRevision, dur, now, c.evaluateClockTx)
						if expErr != nil {
							return expErr
						}
						decRev := dec.ConfigRevision
						if decRev < 1 {
							decRev = liveEval.ConfigRevision
						}
						decWall := dec.DecidedAt
						if decWall.IsZero() {
							decWall = c.wallNow()
						}
						if decRev > 0 {
							summary.ConfigRevision = decRev
							summary.CategoryRevisions["backups"] = decRev
						}
						if dec.Outcome == "paused" || dec.Reason == "run_cancelled_or_paused" {
							return nil
						}
						if dec.Outcome == "skipped" && (dec.Reason == "auto_purge_disabled" || dec.Reason == "recovery_hold_pending_review" || dec.Reason == "owner_confirmation_required") {
							return c.finishHaltedAt(ctx, j, decRev, "backups", dec.Reason, summary, decWall)
						}
						if dec.Reason == "category_indefinite" {
							if !dec.AuditRecorded {
								if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
									return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
										JobID: &jid, RunConfigRevision: decRev, Category: "backups",
										TargetKind: "backup_set", TargetID: set.ID, Outcome: "skipped", Reason: "category_indefinite", CreatedAt: decWall.UTC().Round(0).Format(time.RFC3339Nano),
									})
								}); err != nil {
									return err
								}
							}
							summary.BackupsSkipped++
							break backupsLoop
						}
						switch dec.Outcome {
						case "expired":
							summary.BackupsExpired++
						case "protected":
							if !dec.AuditRecorded && dec.Reason != "target_identity_mismatch" && dec.Reason != "custody_path_exists" && dec.Reason != "custody_path_replaced" && dec.Reason != "unsupported_filesystem_noreplace" && dec.Reason != "pre_custody_target_missing" && dec.Reason != "post_custody_target_missing_before_unlink" {
								if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
									return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
										JobID: &jid, RunConfigRevision: decRev, Category: "backups",
										TargetKind: "backup_set", TargetID: set.ID, Outcome: "protected", Reason: dec.Reason, CreatedAt: decWall.UTC().Round(0).Format(time.RFC3339Nano),
									})
								}); err != nil {
									return err
								}
							}
							summary.BackupsProtected++
						default:
							if !dec.AuditRecorded && dec.Reason != "" && dec.Reason != "within_retention_window" {
								if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
									return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
										JobID: &jid, RunConfigRevision: decRev, Category: "backups",
										TargetKind: "backup_set", TargetID: set.ID, Outcome: dec.Outcome, Reason: dec.Reason, CreatedAt: decWall.UTC().Round(0).Format(time.RFC3339Nano),
									})
								}); err != nil {
									return err
								}
							}
							summary.BackupsSkipped++
						}
						stopped, err := persistCursor("backups", after, map[string]any{"set": set.ID, "outcome": dec.Outcome, "reason": dec.Reason})
						if err != nil || stopped {
							return err
						}
					}
					if len(page) < 64 {
						break
					}
				}
			}
			stopped, err := persistCursor("completed_job_detail", "", map[string]any{"backups_expired": summary.BackupsExpired})
			if err != nil || stopped {
				return err
			}

		case "completed_job_detail":
			_, finite := ParseDuration(eval.Policy.CompletedJobDetail)
			if !finite {
				stopped, err := persistCursor("diagnostic_data", "", map[string]any{"action": "skip", "reason": "category_indefinite"})
				if err != nil || stopped {
					return err
				}
				continue
			}
			if ferr := c.faultAt("detail_before_trim"); ferr != nil {
				return ferr
			}
			var trimmed []string
			var stoppedRun, haltedRun bool
			var txConfigRev int64
			var txPublish func()
			if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
				liveEval, freshWall, txHalt, txOK, publish, err := fenceTx(tx)
				if err != nil {
					return err
				}
				txPublish = publish
				if !txOK {
					if isNonCompletionHalt(txHalt) {
						stoppedRun = true
						return nil
					}
					haltedRun = true
					return c.finishHaltedTx(tx, j, liveEval.ConfigRevision, "completed_job_detail", txHalt, summary, freshWall)
				}
				txConfigRev = liveEval.ConfigRevision
				liveDur, ok := ParseDuration(liveEval.Policy.CompletedJobDetail)
				if !ok {
					return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
						JobID: &jid, RunConfigRevision: liveEval.ConfigRevision, Category: "completed_job_detail",
						TargetKind: "category", TargetID: "completed_job_detail", Outcome: "skipped", Reason: "category_indefinite", CreatedAt: freshWall.Format(time.RFC3339Nano),
					})
				}
				cutoff := freshWall.Add(-liveDur)
				trimmed, err = tx.TrimCompletedRetentionRunDetail(cutoff, freshWall, 64)
				if err != nil {
					return err
				}
				for _, tid := range trimmed {
					if err := tx.AppendRetentionAudit(domain.RetentionAuditEntry{
						JobID: &jid, RunConfigRevision: liveEval.ConfigRevision, Category: "completed_job_detail",
						TargetKind: "retention_run_cursor", TargetID: tid, Outcome: "trimmed", Reason: "completed_sweep_trace_trimmed", CreatedAt: freshWall.Format(time.RFC3339Nano),
					}); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return err
			}
			if txPublish != nil {
				txPublish()
			}
			if stoppedRun || haltedRun {
				return nil
			}
			if txConfigRev > 0 {
				summary.ConfigRevision = txConfigRev
				summary.CategoryRevisions["completed_job_detail"] = txConfigRev
			}
			summary.DetailTrimmed += len(trimmed)
			stopped, err := persistCursor("diagnostic_data", "", map[string]any{"detail_trimmed": len(trimmed)})
			if err != nil || stopped {
				return err
			}

		case "diagnostic_data":
			_, finite := ParseDuration(eval.Policy.DiagnosticData)
			if !finite {
				stopped, err := persistCursor("complete", "", map[string]any{"action": "skip", "reason": "category_indefinite"})
				if err != nil || stopped {
					return err
				}
				continue
			}
			if ferr := c.faultAt("diagnostic_before_trim"); ferr != nil {
				return ferr
			}
			var evDeleted, lastSeq, auditDeleted, cockpitDeleted int64
			var stoppedRun, haltedRun bool
			var txConfigRev int64
			var txPublish func()
			if err := c.Store.Write(ctx, func(tx app.WriteTx) error {
				liveEval, freshWall, txHalt, txOK, publish, err := fenceTx(tx)
				if err != nil {
					return err
				}
				txPublish = publish
				if !txOK {
					if isNonCompletionHalt(txHalt) {
						stoppedRun = true
						return nil
					}
					haltedRun = true
					return c.finishHaltedTx(tx, j, liveEval.ConfigRevision, "diagnostic_data", txHalt, summary, freshWall)
				}
				txConfigRev = liveEval.ConfigRevision
				liveDur, ok := ParseDuration(liveEval.Policy.DiagnosticData)
				if !ok {
					return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
						JobID: &jid, RunConfigRevision: liveEval.ConfigRevision, Category: "diagnostic_data",
						TargetKind: "category", TargetID: "diagnostic_data", Outcome: "skipped", Reason: "category_indefinite", CreatedAt: freshWall.Format(time.RFC3339Nano),
					})
				}
				cutoff := freshWall.Add(-liveDur)
				evDeleted, lastSeq, err = tx.TrimDiagnosticEventsPrefix(cutoff, freshWall, 64)
				if err != nil {
					return err
				}
				auditDeleted, err = tx.TrimRetentionAudit(cutoff, freshWall, 64)
				if err != nil {
					return err
				}
				cockpitDeleted, err = tx.TrimCockpitRequestAudit(cutoff, 64)
				if err != nil {
					return err
				}
				if evDeleted > 0 {
					if err := tx.AppendRetentionAudit(domain.RetentionAuditEntry{
						JobID: &jid, RunConfigRevision: liveEval.ConfigRevision, Category: "diagnostic_data",
						TargetKind: "event_prefix", TargetID: "events", Outcome: "trimmed", Reason: "contiguous_event_prefix_trimmed",
						Detail: mustJSON(map[string]any{"deleted_count": evDeleted, "last_deleted_sequence": lastSeq}), CreatedAt: freshWall.Format(time.RFC3339Nano),
					}); err != nil {
						return err
					}
				}
				if cockpitDeleted > 0 {
					if err := tx.AppendRetentionAudit(domain.RetentionAuditEntry{
						JobID: &jid, RunConfigRevision: liveEval.ConfigRevision, Category: "diagnostic_data",
						TargetKind: "cockpit_request_audit", TargetID: "cockpit_request_audit", Outcome: "trimmed", Reason: "aged_cockpit_request_audit_trimmed",
						Detail: mustJSON(map[string]any{"deleted_count": cockpitDeleted}), CreatedAt: freshWall.Format(time.RFC3339Nano),
					}); err != nil {
						return err
					}
				}
				if auditDeleted > 0 {
					if err := tx.AppendRetentionAudit(domain.RetentionAuditEntry{
						JobID: &jid, RunConfigRevision: liveEval.ConfigRevision, Category: "diagnostic_data",
						TargetKind: "retention_audit", TargetID: "retention_audit", Outcome: "trimmed", Reason: "aged_retention_audit_trimmed",
						Detail: mustJSON(map[string]any{"deleted_count": auditDeleted}), CreatedAt: freshWall.Format(time.RFC3339Nano),
					}); err != nil {
						return err
					}
				}
				return nil
			}); err != nil {
				return err
			}
			if txPublish != nil {
				txPublish()
			}
			if stoppedRun || haltedRun {
				return nil
			}
			if txConfigRev > 0 {
				summary.ConfigRevision = txConfigRev
				summary.CategoryRevisions["diagnostic_data"] = txConfigRev
			}
			summary.EventsTrimmed += evDeleted
			summary.AuditTrimmed += auditDeleted + cockpitDeleted
			stopped, err := persistCursor("complete", "", map[string]any{"events_trimmed": evDeleted, "audit_trimmed": auditDeleted + cockpitDeleted})
			if err != nil || stopped {
				return err
			}
		}
	}

	// Finalize the sweep cleanly under job generation & cancellation fence,
	// retaining cursor_json (stage_cursor + batch_trace) until completed_job_detail
	// ages it on a later sweep. Never repeat full history scans on finalization.
	var finalized bool
	err := c.Store.Write(ctx, func(tx app.WriteTx) error {
		curJob, err := tx.JobRow(j.ID)
		if err != nil {
			return err
		}
		if curJob.CancelRequested {
			return tx.ConfirmStop(j.ID, curJob.AttemptGeneration)
		}
		if curJob.State != "running" || curJob.AttemptGeneration != j.AttemptGeneration {
			return nil
		}
		wallNow := c.wallNow()
		stamp := wallNow.Format(time.RFC3339Nano)
		st, err := tx.RetentionState()
		if err != nil {
			return err
		}
		st.LastEvaluatedAt = stamp
		st.LastRunJobID = j.ID
		st.LastConfigRevision = summary.ConfigRevision
		st.UpdatedAt = stamp
		if err := tx.SaveRetentionState(st); err != nil {
			return err
		}
		if err := tx.FinishRetentionRun(j.ID, j.AttemptGeneration, "", mustJSON(summary)); err != nil {
			return err
		}
		finalized = true
		return nil
	})
	if err == nil && finalized {
		c.mu.Lock()
		if summary.totalMutations() == 0 {
			var cats [4]bool
			if c.noProgressActive && c.noProgressConfigRev == summary.ConfigRevision {
				cats = c.noProgressCats
			}
			if c.admittedCatIdx >= 0 && c.admittedCatIdx < 4 {
				cats[c.admittedCatIdx] = true
			}
			if summary.TrashProtected > 0 {
				cats[0] = true
			}
			if summary.BackupsProtected > 0 {
				cats[1] = true
			}
			if cats != ([4]bool{}) {
				c.noProgressActive = true
				c.noProgressConfigRev = summary.ConfigRevision
				c.noProgressCats = cats
				c.noProgressMono = c.monoNow()
			}
		} else {
			c.noProgressActive = false
			c.noProgressCats = [4]bool{}
		}
		c.admittedCatIdx = -1
		c.mu.Unlock()
	}
	return err
}

func (c *Coordinator) finishHalted(ctx context.Context, j domain.Job, configRev int64, stage, reason string, summary sweepSummary) error {
	return c.finishHaltedAt(ctx, j, configRev, stage, reason, summary, c.wallNow())
}

func (c *Coordinator) finishHaltedAt(ctx context.Context, j domain.Job, configRev int64, stage, reason string, summary sweepSummary, wallNow time.Time) error {
	if wallNow.IsZero() {
		wallNow = c.wallNow()
	}
	return c.Store.Write(ctx, func(tx app.WriteTx) error {
		curJob, err := tx.JobRow(j.ID)
		if err != nil {
			return err
		}
		if curJob.CancelRequested {
			return tx.ConfirmStop(j.ID, curJob.AttemptGeneration)
		}
		if curJob.State != "running" || curJob.AttemptGeneration != j.AttemptGeneration {
			return nil
		}
		return c.finishHaltedTx(tx, j, configRev, stage, reason, summary, wallNow)
	})
}
