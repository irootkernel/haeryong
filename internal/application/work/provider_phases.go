package work

import (
	"context"
	"encoding/json"
	"errors"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"sync"
)

var errCapacityDeferred = errors.New("automatic provider capacity deferred")

type providerLane string

const (
	laneAutomatic providerLane = "automatic"
	laneOwner     providerLane = "owner"
	laneReconcile providerLane = "reconcile"
)

// Active provider phases are owned, scheduled and collected by Dispatcher.
// They share WorkJobs and the serialized writer; lock order is Store.mu -> p.mu.
type providerPhase struct {
	collectMu         sync.Mutex
	jobID             string
	attemptID         string
	generation        int64
	lane              providerLane
	scanJobID         string
	projectIDs        []string
	sent              bool
	unsentDone        bool
	unsentLocalClosed bool
	driverInvoked     bool
	localClosed       bool
	resultSaved       bool
	undrained         bool
	collected         bool
	cancel            context.CancelFunc
	done              chan error
	result            error
	drained           bool
	reconcileAttempt  string
	runtime           string
	accounted         bool
}

func classifyProviderJob(tx app.WriteTx, j domain.Job) (lane providerLane, scanJobID string, projectIDs []string, libCap int, projCaps map[string]int, runCap int, err error) {
	if j.State == "interrupted" || j.State == "reconciling" || j.CancelRequested {
		return laneReconcile, "", nil, 1, nil, 1, nil
	}
	if lookupID, lErr := tx.NextProviderReconciliation(j.ID); lErr == nil && lookupID != "" {
		return laneReconcile, "", nil, 1, nil, 1, nil
	}
	if j.Kind == "question" {
		return laneOwner, "", nil, 1, nil, 1, nil
	}
	extraProjs := make([]string, 0, len(j.Permissions)+4)
	for pid := range j.Permissions {
		if pid != "" {
			extraProjs = append(extraProjs, pid)
		}
	}
	if j.Kind == "generation" {
		link, lErr := tx.GenerationLink(j.ID)
		if lErr != nil || link.AdmissionKind != "scan_policy" {
			return laneOwner, "", nil, 1, nil, 1, nil
		}
		scanJobID = link.ScanJobID
		if scanJobID == "" {
			scanJobID = j.ParentID
		}
		for pid := range link.Permissions {
			if pid != "" {
				extraProjs = append(extraProjs, pid)
			}
		}
		if d, dErr := tx.Draft(link.DraftID); dErr == nil && d.ProjectID != "" {
			extraProjs = append(extraProjs, d.ProjectID)
		}
		if f, fErr := tx.Finding(link.FindingID); fErr == nil && f.ProjectID != "" {
			extraProjs = append(extraProjs, f.ProjectID)
		}
	} else if j.Kind == "maintenance" {
		scanJobID = j.ParentID
		var scope domain.ProviderScope
		if json.Unmarshal(j.Scope, &scope) == nil && scope.Invocation != nil && scope.Invocation.Maintenance != nil {
			if scope.Invocation.Maintenance.ProjectID != "" {
				extraProjs = append(extraProjs, scope.Invocation.Maintenance.ProjectID)
			}
			for _, exp := range scope.Invocation.Maintenance.Explanations {
				if exp.ProjectID != "" {
					extraProjs = append(extraProjs, exp.ProjectID)
				}
			}
		}
		if len(extraProjs) == 0 {
			if intent, iErr := tx.MaintenanceIntent(j.ID); iErr == nil {
				if intent.ProjectID != "" {
					extraProjs = append(extraProjs, intent.ProjectID)
				}
				for _, card := range intent.Cards {
					if card.ProjectID != "" {
						extraProjs = append(extraProjs, card.ProjectID)
					}
				}
				for _, cand := range intent.Shortlist.Candidates {
					if cand.ProjectID != "" {
						extraProjs = append(extraProjs, cand.ProjectID)
					}
				}
			}
		}
	} else {
		return laneOwner, "", nil, 1, nil, 1, nil
	}
	if scanJobID == "" {
		return laneOwner, "", nil, 1, nil, 1, nil
	}
	run, err := tx.ScanRun(scanJobID)
	if err != nil {
		return laneAutomatic, scanJobID, nil, 1, nil, 1, err
	}
	projectIDs, err = app.CapturedScanProjectIDs(tx, run, extraProjs...)
	if err != nil {
		return laneAutomatic, scanJobID, nil, 1, nil, 1, err
	}
	cfg, err := tx.Configuration()
	if err != nil {
		return laneAutomatic, scanJobID, projectIDs, 1, nil, 1, err
	}
	libCap, projCaps, _, _, _ = app.ResolveCurrentNumericBounds(cfg, projectIDs)
	runCap, _, _, err = app.EffectiveScanNumericBounds(tx, run, projectIDs...)
	if err != nil {
		return laneAutomatic, scanJobID, projectIDs, libCap, projCaps, 1, err
	}
	return laneAutomatic, scanJobID, projectIDs, libCap, projCaps, runCap, nil
}

func phaseSharesProject(ph *providerPhase, pid string) bool {
	for _, p := range ph.projectIDs {
		if p == pid {
			return true
		}
	}
	return false
}

func (p *ProviderCoordinator) checkAutomaticSendCapacity(tx app.WriteTx, phase *providerPhase) error {
	if phase == nil || phase.lane != laneAutomatic || phase.scanJobID == "" {
		return nil
	}
	cfg, err := tx.Configuration()
	if err != nil {
		return err
	}
	libraryCap, _, _, _, _ := app.ResolveCurrentNumericBounds(cfg, nil)

	// Automatic phase registration takes the same serialized Store write before
	// acquiring mu. Collectors may remove or retain a phase without that write,
	// so read live occupancy again after resolving the transactional policy.
	p.mu.Lock()
	targets := make(map[*providerPhase][]string, len(p.active))
	for _, active := range p.active {
		if active != nil && active.lane == laneAutomatic {
			targets[active] = append([]string(nil), active.projectIDs...)
		}
	}
	p.mu.Unlock()

	type phaseLimits struct {
		projects    []string
		projectCaps map[string]int
		runCap      int
	}
	limits := make(map[*providerPhase]phaseLimits, len(targets))
	runs := make(map[string]domain.ScanRun)
	for active, projects := range targets {
		run, known := runs[active.scanJobID]
		if !known {
			run, err = tx.ScanRun(active.scanJobID)
			if err != nil {
				if active == phase || !errors.Is(err, domain.ErrNotFound) {
					return err
				}
				continue
			}
			runs[active.scanJobID] = run
		}
		projects, err = app.CapturedScanProjectIDs(tx, run, projects...)
		if err != nil {
			return err
		}
		_, projectCaps, _, _, _ := app.ResolveCurrentNumericBounds(cfg, projects)
		runCap, _, _, err := app.EffectiveScanNumericBounds(tx, run, projects...)
		if err != nil {
			return err
		}
		limits[active] = phaseLimits{projects: projects, projectCaps: projectCaps, runCap: runCap}
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	usedLibrary := 0
	usedRuns := map[string]int{}
	usedProjects := map[string]int{}
	charge := func(active *providerPhase, projects []string) {
		usedLibrary++
		usedRuns[active.scanJobID]++
		for _, project := range projects {
			usedProjects[project]++
		}
	}
	for _, id := range p.order {
		active := p.active[id]
		if active == nil || active.lane != laneAutomatic || (!active.sent && !active.undrained && !(active.unsentDone && !active.unsentLocalClosed)) {
			continue
		}
		charge(active, active.projectIDs)
	}
	for _, id := range p.order {
		active := p.active[id]
		if active == nil || active.lane != laneAutomatic || active.sent || active.undrained || active.unsentDone {
			continue
		}
		bound, known := limits[active]
		if !known {
			continue
		}
		fits := (libraryCap <= 0 || usedLibrary < libraryCap) && (bound.runCap <= 0 || usedRuns[active.scanJobID] < bound.runCap)
		for _, project := range bound.projects {
			cap := bound.projectCaps[project]
			if cap > 0 && usedProjects[project] >= cap {
				fits = false
				break
			}
		}
		if active == phase {
			if !fits {
				return errCapacityDeferred
			}
			phase.projectIDs = bound.projects
			phase.sent = true
			return nil
		}
		if fits {
			charge(active, bound.projects)
		}
	}
	return domain.ErrStaleWorker
}

func (p *ProviderCoordinator) hasActiveRunningPhase() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, ph := range p.active {
		if ph != nil && !ph.collected && !ph.undrained {
			return true
		}
	}
	return false
}

func (p *ProviderCoordinator) reservePhaseUnderLock(ctx context.Context, id string, generation int64, lane providerLane, scanJobID string, projectIDs []string, libCap int, projCaps map[string]int, runCap int) (*providerPhase, context.Context) {
	if p.active == nil {
		p.active = map[string]*providerPhase{}
	}
	if existing := p.active[id]; existing != nil {
		return nil, nil
	}
	switch lane {
	case laneOwner:
		for _, ph := range p.active {
			if ph != nil && ph.lane == laneOwner {
				return nil, nil
			}
		}
	case laneReconcile:
		for _, ph := range p.active {
			if ph != nil && ph.lane == laneReconcile {
				return nil, nil
			}
		}
	case laneAutomatic:
		autoTotal := 0
		runActive := 0
		projActive := make(map[string]int, len(projectIDs))
		for _, ph := range p.active {
			if ph == nil || ph.lane != laneAutomatic {
				continue
			}
			if ph.undrained && ph.jobID == id {
				return nil, nil
			}
			autoTotal++
			if ph.scanJobID == scanJobID {
				runActive++
			}
			for _, pid := range projectIDs {
				if phaseSharesProject(ph, pid) {
					projActive[pid]++
				}
			}
		}
		if (libCap > 0 && autoTotal >= libCap) || (runCap > 0 && runActive >= runCap) {
			return nil, nil
		}
		for _, pid := range projectIDs {
			if c := projCaps[pid]; c > 0 && projActive[pid] >= c {
				return nil, nil
			}
		}
	}
	turn, cancel := context.WithCancel(ctx)
	phase := &providerPhase{
		jobID:       id,
		generation:  generation,
		lane:        lane,
		scanJobID:   scanJobID,
		projectIDs:  projectIDs,
		localClosed: true,
		cancel:      cancel,
		done:        make(chan error, 1),
	}
	p.active[id] = phase
	p.order = append(p.order, id)
	return phase, turn
}

func (p *ProviderCoordinator) ScheduleProvider(ctx context.Context, id string) error {
	p.mu.Lock()
	already := p.active != nil && p.active[id] != nil && !p.active[id].undrained
	p.mu.Unlock()
	if already {
		return nil
	}

	jPre, preErr := p.Store.Job(ctx, id)
	if preErr != nil {
		if p.hasActiveRunningPhase() {
			return nil
		}
		return preErr
	}
	if !domain.ProviderJob(jPre.Kind) {
		if p.hasActiveRunningPhase() {
			return nil
		}
		return domain.ErrTransition
	}
	if jPre.Kind == "question" && jPre.State == "queued" && !jPre.CancelRequested {
		p.mu.Lock()
		phase, turn := p.reservePhaseUnderLock(ctx, id, jPre.AttemptGeneration, laneOwner, "", nil, 1, nil, 1)
		p.mu.Unlock()
		if phase == nil {
			return nil
		}
		go func() { phase.done <- p.process(turn, id, phase); close(phase.done) }()
		return nil
	}

	var phase *providerPhase
	var turn context.Context
	err := p.Store.Write(ctx, func(tx app.WriteTx) error {
		j, e := tx.Job(id)
		if e != nil {
			return e
		}
		if !domain.ProviderJob(j.Kind) {
			return domain.ErrTransition
		}
		if j.State == "running" && !j.CancelRequested {
			lookupID, lErr := tx.NextProviderReconciliation(id)
			if lErr != nil && !errors.Is(lErr, domain.ErrNotFound) {
				return lErr
			}
			if lookupID == "" {
				rows, rErr := tx.ProviderAttempts(id)
				if rErr != nil {
					return rErr
				}
				hasRunningSaved := false
				for _, saved := range rows {
					if saved.State == "result_saved" && saved.ApplyGeneration == j.AttemptGeneration {
						hasRunningSaved = true
						break
					}
				}
				if !hasRunningSaved {
					return nil
				}
			}
		}
		lane, scanJobID, projectIDs, libCap, projCaps, runCap, e := classifyProviderJob(tx, j)
		if e != nil {
			return e
		}

		p.mu.Lock()
		phase, turn = p.reservePhaseUnderLock(ctx, id, j.AttemptGeneration, lane, scanJobID, projectIDs, libCap, projCaps, runCap)
		p.mu.Unlock()
		return nil
	})
	if err != nil {
		if phase != nil {
			phase.collectMu.Lock()
			phase.accounted = true
			phase.localClosed = true
			phase.drained = true
			phase.collected = true
			phase.cancel()
			close(phase.done)
			phase.collectMu.Unlock()
			p.removePhase(phase)
		}
		return err
	}
	if phase == nil {
		return nil
	}
	go func() { phase.done <- p.process(turn, id, phase); close(phase.done) }()
	return nil
}

func (p *ProviderCoordinator) removePhase(phase *providerPhase) {
	if phase == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.active != nil && p.active[phase.jobID] == phase {
		delete(p.active, phase.jobID)
		for i, id := range p.order {
			if id == phase.jobID {
				p.order = append(p.order[:i], p.order[i+1:]...)
				break
			}
		}
	}
}

func (p *ProviderCoordinator) retainOrReleasePhase(phase *providerPhase) {
	if phase == nil {
		return
	}
	if phase.driverInvoked && !phase.localClosed && (phase.lane == laneAutomatic || !phase.resultSaved) {
		p.rememberAccountingFailure(&providerAccountingError{cause: errUnsafeLocalDrain, restartSafe: false})
		p.mu.Lock()
		phase.undrained = true
		phase.collected = true
		if p.active != nil && p.active[phase.jobID] == phase {
			undrainedKey := "undrained:" + phase.jobID
			if phase.attemptID != "" {
				undrainedKey = "undrained:" + phase.attemptID
			}
			p.active[undrainedKey] = phase
			delete(p.active, phase.jobID)
			for i, oid := range p.order {
				if oid == phase.jobID {
					p.order[i] = undrainedKey
					break
				}
			}
		}
		p.mu.Unlock()
		return
	}
	p.mu.Lock()
	phase.collected = true
	p.mu.Unlock()
	p.removePhase(phase)
}

func (p *ProviderCoordinator) collectProvider(phase *providerPhase) error {
	phase.cancel()
	if phase.accounted {
		p.rememberAccountingFailure(phase.result)
		p.retainOrReleasePhase(phase)
		return nil
	}
	e := p.Store.Write(context.Background(), func(tx app.WriteTx) error {
		j, e := tx.Job(phase.jobID)
		if e != nil {
			return e
		}
		if phase.reconcileAttempt != "" {
			if phase.result != nil {
				return tx.AbandonProviderReconciliation(j.ID, phase.reconcileAttempt, phase.runtime, phase.generation, "provider_accounting_unavailable")
			}
			if e = tx.CompleteProviderReconciliation(j.ID, phase.reconcileAttempt); e != nil {
				return e
			}
		}
		if terminalProviderJob(j.State) {
			return nil
		}
		if j.AttemptGeneration != phase.generation && !(j.CancelRequested && j.AttemptGeneration == phase.generation+1) {
			return nil
		}
		attempts, e := tx.ProviderAttempts(j.ID)
		if e != nil {
			return e
		}
		for _, a := range attempts {
			if a.Generation != phase.generation {
				continue
			}
			if a.State == "dispatching" || a.State == "running" {
				if e = tx.ObserveProviderAttempt(a.ID, "outcome_unknown", "", "", "transport_unknown"); e != nil {
					return e
				}
			}
		}
		if j.CancelRequested {
			if e := tx.ConfirmStop(j.ID, j.AttemptGeneration); e != nil {
				return e
			}
			return settleParentScanAfterChild(tx, j)
		}
		// A successful turn may only normalize or advance a finite lookup set.
		// Keep that intended progress after the unchanged ownership/cancel guards.
		if j.State == "reconciling" && phase.result == nil {
			return nil
		}
		if j.State == "running" || j.State == "reconciling" {
			return tx.PauseProviderJob(j.ID, "reconciliation_required")
		}
		return nil
	})
	if e == nil {
		p.retainOrReleasePhase(phase)
	}
	return e
}

func terminalProviderJob(state string) bool {
	return state == "completed" || state == "failed" || state == "cancelled"
}

type automaticPhaseSnapshot struct {
	jobID     string
	scanJobID string
	lane      providerLane
}

func checkActiveAutomaticChildAuthority(tx app.WriteTx, cfg domain.Configuration, authSt domain.AuthState, parentRun domain.ScanRun, jRow domain.Job, activeAtt domain.ProviderAttempt) (revoked bool, err error) {
	var scope domain.ProviderScope
	if json.Unmarshal(jRow.Scope, &scope) != nil || scope.PrincipalID == "" {
		return true, nil
	}
	if scope.AuthEpoch != authSt.AuthEpoch || scope.TargetSetID != activeAtt.TargetSetID || scope.RequestSHA != activeAtt.RequestSHA {
		return true, nil
	}
	if scope.PrincipalID != authSt.OwnerID {
		wp, wpErr := tx.WorkflowPrincipal(scope.PrincipalID)
		if errors.Is(wpErr, domain.ErrNotFound) {
			return true, nil
		}
		if wpErr != nil {
			return false, wpErr
		}
		if !wp.Active {
			return true, nil
		}
	}
	for pid, rev := range jRow.Permissions {
		pScope, sErr := tx.Scope(pid)
		if errors.Is(sErr, domain.ErrNotFound) || errors.Is(sErr, domain.ErrDenied) {
			return true, nil
		}
		if sErr != nil {
			return false, sErr
		}
		if pScope.Project.PermissionsRevision != rev {
			return true, nil
		}
		if runRev, ok := parentRun.PermissionsRevisions[pid]; ok && runRev != pScope.Project.PermissionsRevision {
			return true, nil
		}
	}
	if pErr := tx.CheckProviderPolicy(activeAtt); pErr != nil {
		if ProviderAuthorityRefusal(pErr) || errors.Is(pErr, domain.ErrNotFound) {
			return true, nil
		}
		return false, pErr
	}
	if tErr := app.AuthorizeTarget(tx, scope.Target); tErr != nil {
		if ProviderAuthorityRefusal(tErr) || errors.Is(tErr, domain.ErrNotFound) {
			return true, nil
		}
		return false, tErr
	}
	switch jRow.Kind {
	case "maintenance":
		if scope.Invocation == nil || scope.Invocation.Maintenance == nil {
			return true, nil
		}
		m, mErr := tx.MaintenanceIntent(jRow.ID)
		if errors.Is(mErr, domain.ErrNotFound) {
			return true, nil
		}
		if mErr != nil {
			return false, mErr
		}
		if m.Purged {
			return true, nil
		}
		var cfgProjects struct {
			Projects map[string]struct {
				ProviderID *string `json:"provider_id"`
			} `json:"projects"`
		}
		if json.Unmarshal(cfg.Value, &cfgProjects) != nil {
			return true, nil
		}
		extraProjects := []string{scope.Invocation.Maintenance.ProjectID}
		for _, exp := range scope.Invocation.Maintenance.Explanations {
			if exp.ProjectID != "" {
				extraProjects = append(extraProjects, exp.ProjectID)
			}
			pCfg, ok := cfgProjects.Projects[exp.ProjectID]
			if !ok || pCfg.ProviderID == nil || *pCfg.ProviderID != scope.ProviderID {
				return true, nil
			}
			doc, dErr := tx.Document(exp.DocumentID)
			if errors.Is(dErr, domain.ErrNotFound) {
				return true, nil
			}
			if dErr != nil {
				return false, dErr
			}
			if doc.ProjectID != exp.ProjectID || doc.Lifecycle == "trash" || doc.Lifecycle == "purged" {
				return true, nil
			}
			if _, vErr := tx.PublishedVersion(exp.VersionID); errors.Is(vErr, domain.ErrNotFound) {
				return true, nil
			} else if vErr != nil {
				return false, vErr
			}
		}
		capturedProjects, cErr := app.CapturedScanProjectIDs(tx, parentRun, extraProjects...)
		if cErr != nil {
			return false, cErr
		}
		if m.Mode == domain.MaintenanceModeFreshness {
			if parentRun.EffectivePolicy.AutoApply.FreshnessAssessment == "disabled" {
				return true, nil
			}
			for _, pid := range capturedProjects {
				pPol, pErr := app.ResolveCurrentScanPolicy(cfg, parentRun.EffectivePolicy, pid)
				if pErr != nil || pPol.AutoApply.FreshnessAssessment == "disabled" {
					return true, nil
				}
			}
		} else if m.Mode == domain.MaintenanceModeSemanticNomination {
			cardProjects := map[string]bool{}
			for _, card := range m.Cards {
				if card.ProjectID != "" {
					cardProjects[card.ProjectID] = true
				}
			}
			if len(cardProjects) == 0 {
				for _, pid := range capturedProjects {
					cardProjects[pid] = true
				}
			}
			crossProj := len(cardProjects) > 1
			for pid := range cardProjects {
				pPol, pErr := app.ResolveCurrentScanPolicy(cfg, parentRun.EffectivePolicy, pid)
				if pErr != nil {
					return true, nil
				}
				if pPol.AutoApply.RelatedExplanation == "disabled" &&
					pPol.AutoApply.TopicAssignment == "disabled" &&
					pPol.ContentGeneration == "disabled" {
					return true, nil
				}
				if crossProj && pPol.AutoApply.RelatedExplanation == "disabled" {
					return true, nil
				}
			}
		} else if m.Mode == "" {
			focalPID := scope.Invocation.Maintenance.ProjectID
			if focalPID != "" {
				focalPol, fErr := app.ResolveCurrentScanPolicy(cfg, parentRun.EffectivePolicy, focalPID)
				if fErr != nil {
					return true, nil
				}
				if focalPol.AutoApply.RelatedExplanation == "disabled" &&
					focalPol.AutoApply.TopicAssignment == "disabled" &&
					focalPol.ContentGeneration == "disabled" {
					return true, nil
				}
				for _, exp := range scope.Invocation.Maintenance.Explanations {
					if exp.ProjectID != "" && exp.ProjectID != focalPID {
						candPol, cErr := app.ResolveCurrentScanPolicy(cfg, parentRun.EffectivePolicy, exp.ProjectID)
						if cErr != nil || focalPol.AutoApply.RelatedExplanation == "disabled" || candPol.AutoApply.RelatedExplanation == "disabled" {
							return true, nil
						}
					}
				}
			}
		}
		boundReads := map[string]bool{}
		for _, rid := range m.SourceReadIDs {
			if rid != "" {
				boundReads[rid] = true
			}
		}
		for _, rb := range m.ReadBindings {
			if rb.ReadID != "" {
				boundReads[rb.ReadID] = true
			}
		}
		for _, rb := range scope.Invocation.Maintenance.ReadBindings {
			if rb.ReadID != "" {
				boundReads[rb.ReadID] = true
			}
		}
		if len(boundReads) > 0 {
			for _, rid := range scope.ReadIDs {
				if rid != "" {
					boundReads[rid] = true
				}
			}
		}
		for rid := range boundReads {
			if gErr := app.GuardSourceInput(tx, scope, rid); gErr != nil {
				if ProviderAuthorityRefusal(gErr) || errors.Is(gErr, domain.ErrNotFound) {
					return true, nil
				}
				return false, gErr
			}
		}
	case "generation":
		if aErr := app.AuthorizeGeneration(tx, scope); aErr != nil {
			if ProviderAuthorityRefusal(aErr) || errors.Is(aErr, domain.ErrNotFound) {
				return true, nil
			}
			return false, aErr
		}
		g, gErr := tx.GenerationIntent(jRow.ID)
		if errors.Is(gErr, domain.ErrNotFound) {
			return true, nil
		}
		if gErr != nil {
			return false, gErr
		}
		if lErr := app.GuardGenerationLink(tx, g, scope); lErr != nil {
			if ProviderAuthorityRefusal(lErr) || errors.Is(lErr, domain.ErrNotFound) {
				return true, nil
			}
			return false, lErr
		}
	}
	return false, nil
}

func (p *ProviderCoordinator) observeActiveAutomaticAuthority(ctx context.Context, snaps []automaticPhaseSnapshot) error {
	if len(snaps) == 0 || p.Store == nil {
		return nil
	}
	return p.Store.Write(ctx, func(tx app.WriteTx) error {
		lib, err := tx.Library()
		if err != nil {
			return err
		}
		authSt, err := tx.AuthState()
		if err != nil {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		for _, snap := range snaps {
			if snap.lane != laneAutomatic || snap.scanJobID == "" || snap.jobID == "" {
				continue
			}
			parentRun, rErr := tx.ScanRun(snap.scanJobID)
			if errors.Is(rErr, domain.ErrNotFound) {
				continue
			}
			if rErr != nil {
				return rErr
			}
			if !app.IsScheduledScanOrigin(parentRun) {
				continue
			}
			stopFenced, stopErr := app.IsScanStopFenced(tx, snap.scanJobID)
			if stopErr != nil {
				return stopErr
			}
			jRow, jErr := tx.JobRow(snap.jobID)
			if errors.Is(jErr, domain.ErrNotFound) {
				continue
			}
			if jErr != nil {
				return jErr
			}
			if terminalProviderJob(jRow.State) || jRow.CancelRequested {
				continue
			}
			activeAtt, foundAtt, aErr := app.ProviderAttemptByGeneration(tx, jRow.ID, jRow.AttemptGeneration)
			if aErr != nil {
				return aErr
			}
			if !foundAtt {
				continue
			}
			if activeAtt.JobID != jRow.ID || activeAtt.Generation != jRow.AttemptGeneration || activeAtt.Runtime != lib.RuntimeGeneration {
				continue
			}
			if activeAtt.State != "prepared" && activeAtt.State != "dispatching" && activeAtt.State != "running" {
				continue
			}
			revoked := stopFenced || app.IsScanDeadlineFenced(parentRun)
			if !revoked {
				var cErr error
				revoked, cErr = checkActiveAutomaticChildAuthority(tx, cfg, authSt, parentRun, jRow, activeAtt)
				if cErr != nil {
					return cErr
				}
			}
			if !revoked {
				continue
			}
			var focalPID string
			var childScope domain.ProviderScope
			if json.Unmarshal(jRow.Scope, &childScope) == nil {
				if childScope.Invocation != nil && childScope.Invocation.Maintenance != nil && childScope.Invocation.Maintenance.ProjectID != "" {
					focalPID = childScope.Invocation.Maintenance.ProjectID
				} else if pid, tErr := app.TargetProject(tx, childScope.Target); tErr == nil {
					focalPID = pid
				}
			}
			var auditErr error
			if focalPID != "" {
				auditErr = app.RecordScanPolicyAuditWithConfig(tx, cfg, &parentRun, "active_provider_authority_cutoff", focalPID)
			} else {
				auditErr = app.RecordScanPolicyAuditWithConfig(tx, cfg, &parentRun, "active_provider_authority_cutoff")
			}
			if auditErr != nil {
				return auditErr
			}
			if pErr := app.PersistScanPolicyAudit(tx, parentRun); pErr != nil {
				return pErr
			}
			if _, cErr := tx.RequestScanChildCancel(jRow.ID); cErr != nil {
				return cErr
			}
		}
		return nil
	})
}

func (p *ProviderCoordinator) PollProvider(ctx context.Context) error {
	p.mu.Lock()
	phases := make([]*providerPhase, 0, len(p.order))
	autoSnaps := make([]automaticPhaseSnapshot, 0, len(p.order))
	for _, id := range p.order {
		if ph := p.active[id]; ph != nil && !ph.collected {
			phases = append(phases, ph)
			if ph.lane == laneAutomatic && ph.scanJobID != "" {
				autoSnaps = append(autoSnaps, automaticPhaseSnapshot{
					jobID:     ph.jobID,
					scanJobID: ph.scanJobID,
					lane:      ph.lane,
				})
			}
		}
	}
	p.mu.Unlock()

	var firstErr error
	if len(autoSnaps) > 0 && ctx.Err() == nil {
		if err := p.observeActiveAutomaticAuthority(ctx, autoSnaps); err != nil {
			if ctx.Err() == nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
				firstErr = err
			}
		}
	}

	for _, phase := range phases {
		phase.collectMu.Lock()
		if phase.collected {
			phase.collectMu.Unlock()
			continue
		}
		if !phase.drained {
			select {
			case phase.result = <-phase.done:
				phase.drained = true
			default:
				phase.collectMu.Unlock()
				continue
			}
		}
		err := p.collectProvider(phase)
		phase.collectMu.Unlock()
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (p *ProviderCoordinator) StopProviders() (result error) {
	defer func() {
		if first := p.accountingFailure.Load(); first != nil && !errors.Is(result, first) {
			if first.restartSafe {
				result = errors.Join(result, &providerShutdownDiagnostic{first})
			} else {
				result = errors.Join(result, first)
			}
		}
		if unsafe := p.accountingUnsafe.Load(); unsafe != nil && !errors.Is(result, unsafe) {
			result = errors.Join(result, unsafe)
		}
	}()
	for {
		p.mu.Lock()
		phases := make([]*providerPhase, 0, len(p.order))
		for _, id := range p.order {
			if ph := p.active[id]; ph != nil && !ph.collected {
				phases = append(phases, ph)
			}
		}
		p.mu.Unlock()
		if len(phases) == 0 {
			break
		}
		for _, phase := range phases {
			phase.cancel()
		}
		for _, phase := range phases {
			phase.collectMu.Lock()
			if phase.collected {
				phase.collectMu.Unlock()
				continue
			}
			if !phase.drained {
				phase.result = <-phase.done
				phase.drained = true
			}
			res := phase.result
			var accounting *providerAccountingError
			if !errors.As(res, &accounting) && providerStopRefusal(res) {
				res = nil
			}
			colErr := p.collectProvider(phase)
			phase.collectMu.Unlock()
			result = errors.Join(result, res, colErr)
			if colErr != nil {
				return result
			}
		}
	}
	return result
}

// Retain the first required accounting failure after collection in bounded memory.
// Its durable job pause remains the operational record; this is shutdown health.
func (p *ProviderCoordinator) rememberAccountingFailure(e error) {
	var accounting *providerAccountingError
	if errors.As(e, &accounting) {
		p.accountingFailure.CompareAndSwap(nil, accounting)
		// A later unsafe failure must not hide behind an earlier safe diagnostic.
		if !accounting.restartSafe {
			p.accountingUnsafe.CompareAndSwap(nil, accounting)
		}
	}
}

// This wrapper is created only for an already collected, durably settled error
// with positive owned-drain evidence. Active Stop errors remain unwrapped.
type providerShutdownDiagnostic struct{ cause *providerAccountingError }

func (e *providerShutdownDiagnostic) Error() string { return e.cause.Error() }
func (e *providerShutdownDiagnostic) Unwrap() error { return e.cause }

// ProviderRestartDiagnostics permits only entire trees of typed historical
// diagnostics. A joined current drain, storage, endpoint or output leaf refuses.
func ProviderRestartDiagnostics(cause error) bool {
	if cause == nil {
		return false
	}
	if _, ok := cause.(*providerShutdownDiagnostic); ok {
		return true
	}
	if many, ok := cause.(interface{ Unwrap() []error }); ok {
		children := many.Unwrap()
		if len(children) == 0 {
			return false
		}
		for _, e := range children {
			if !ProviderRestartDiagnostics(e) {
				return false
			}
		}
		return true
	}
	if one, ok := cause.(interface{ Unwrap() error }); ok {
		return ProviderRestartDiagnostics(one.Unwrap())
	}
	return false
}

// Preserve the existing benign set, but require every joined leaf to qualify.
// An independent current I/O error cannot disappear beside cancellation/refusal.
func providerStopRefusal(cause error) bool {
	if cause == nil {
		return false
	}
	if many, ok := cause.(interface{ Unwrap() []error }); ok {
		children := many.Unwrap()
		if len(children) == 0 {
			return false
		}
		for _, e := range children {
			if !providerStopRefusal(e) {
				return false
			}
		}
		return true
	}
	if one, ok := cause.(interface{ Unwrap() error }); ok {
		return providerStopRefusal(one.Unwrap())
	}
	return cause == context.Canceled || cause == domain.ErrTransition || ProviderAuthorityRefusal(cause)
}
