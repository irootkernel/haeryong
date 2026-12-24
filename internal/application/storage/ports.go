// Package storage defines application storage ports without leaking SQL handles.
package storage

import (
	"context"
	"encoding/json"
	"time"

	"haeryong.local/haeryong/internal/domain"
)

type Store interface {
	Write(context.Context, func(WriteTx) error) error
	Health(context.Context) (domain.Health, error)
	ReferencedObjects(context.Context, string, int) ([]domain.Object, error)
	Project(context.Context, string) (domain.Project, error)
	Document(context.Context, string) (domain.Document, error)
	Version(context.Context, string) (domain.Version, error)
	Page(context.Context, string, string) (domain.Page, error)
	Region(context.Context, string, string, string) (domain.Region, error)
	Evidence(context.Context, string, string) (domain.Evidence, error)
	Configuration(context.Context) (domain.Configuration, error)
	Receipt(context.Context, domain.OperationKey) (domain.Receipt, error)
	Job(context.Context, string) (domain.Job, error)
	Upload(context.Context, string) (domain.Upload, error)
	Resource(context.Context, string, string) (domain.Resource, error)
	Events(context.Context, string, int64, int) ([]domain.Event, error)
	Entries(context.Context, string, string, int) ([]domain.Entry, error)
	Ranges(context.Context, string, string, int64, int) ([]domain.UploadRange, error)
}

// Each callback is a short serialized write transaction. Files are streamed and
// synced before entry; only atomic publication/directory sync may run inside it.
type WriteTx interface {
	Providers() *domain.ProviderRegistry
	PutCockpitRequestAudit(domain.CockpitRequestAudit) error
	AuthoringTx
	ManagerTx
	AssessmentTx
	ScanTx
	SourceCaptureTx
	ProviderTx
	GenerationTx
	QuestionTx
	CopyTx
	RetentionTx
	PurgeImpact(string) ([]domain.LifecycleItem, error)
	StartPurge(domain.LifecyclePlan, domain.LifecycleResult) error
	PurgeIntent(string) (domain.PurgeIntent, error)
	ContinuePurge(string, int64, int64) (domain.Job, error)
	PurgeStep(string, int64, int) (bool, error)
	PurgeCandidates(string, int) ([]domain.Object, error)
	PurgeCandidateDone(string, string) error
	PausePurge(string, int64, string, string) error
	FinishPurge(string, int64) error
	TombstonedVersion(string) (bool, error)

	LifecycleDocument(string) (domain.LifecycleDocument, error)
	LifecycleImpact(string) ([]domain.LifecycleItem, error)
	PutLifecyclePlan(domain.LifecyclePlan, []domain.LifecycleItem) error
	LifecyclePlan(string) (domain.LifecyclePlan, error)
	LifecycleItems(string) ([]domain.LifecycleItem, error)
	CommitLifecycle(domain.LifecyclePlan, domain.LifecycleResult, string) error
	TrashDocuments(string, string, int) ([]domain.TrashItem, error)

	ReviewTx
	ReferenceTx
	SearchReadTx
	SearchTx
	QueryReadTx
	CredentialsTx
	ConfigurationTx
	WorkJobs(int) ([]domain.Job, error)
	StageEntry(domain.Entry) error
	DraftTarget(string) (domain.DraftTarget, error)
	AnnotationTarget(string) (domain.AnnotationTarget, error)
	Page(string, string) (domain.Page, error)
	Library() (domain.Library, error)
	Upload(string) (domain.Upload, error)
	Uploads(string, string, bool, int) ([]domain.Upload, error)
	UploadEntries(string, string, int) ([]domain.UploadEntry, error)
	Ranges(string, string, int64, int) ([]domain.UploadRange, error)
	UploadPins(string, string, int) ([]domain.Pin, error)
	UploadStats(string) (domain.UploadStats, error)
	PutUploadEntry(domain.UploadEntry) error
	TransferDigest(string) (string, error)
	UploadComplete(string) error
	TouchUpload(string, string) error
	SetSealOperation(string, string) error
	ContentSet(string) (string, bool, error)
	Entries(string, string, int) ([]domain.Entry, error)
	SealContentSetDigest(string, string) error
	PutUploadObject(string, string) error
	PutImportIntent(domain.ImportIntent) error
	FinalizeImport(domain.ImportIntent, domain.Version) error
	DiscardContentSet(string) error
	PinContentSet(string, string) error
	ReleaseOwnerPins(string, string) error
	ImportIntent(string) (domain.ImportIntent, error)
	SetJobResult(string, []byte) error
	ConfigureJobScope(domain.Job) error
	ReclaimAbandonedUpload(string) error
	CreateMetadataIndex(domain.MetadataIndex) error
	MetadataIndex(string) (domain.MetadataIndex, error)
	CompleteMetadataIndex(string) error
	ReleaseMetadataPreparation(string) error
	LinkMetadataIndex(string, string) error
	PutImportMetadata(string, string, string, []byte) error
	ImportMetadata(string, string, string, int) ([]domain.Resource, error)
	ValidateImportMetadata(string, string) (string, error)
	PublishedVersion(string) (domain.Version, error)

	Receipt(domain.OperationKey) (domain.Receipt, error)
	Events(string, int64, int) ([]domain.Event, error)
	EventHead() (string, int64, error)
	Document(string) (domain.Document, error)
	Version(string) (domain.Version, error)
	AuthState() (domain.AuthState, error)
	SessionByHash(string) (domain.Session, error)
	SessionByID(string) (domain.Session, error)
	Sessions() ([]domain.Session, error)
	PutSession(domain.Session) error
	Pairing(string) (domain.Pairing, error)
	Pairings(bool) ([]domain.Pairing, error)
	PairingStats(string, int64, string) (int, int, error)
	PutPairing(domain.Pairing) error
	AuthAudit(string, string, string) error
	Job(string) (domain.Job, error)
	JobRow(string) (domain.Job, error)
	Jobs() ([]domain.Job, error)

	Scope(string) (domain.ScopeState, error)
	ReserveOperation(domain.Request, func() ([]byte, error)) (domain.Receipt, bool, error)
	CompleteOperation(domain.OperationKey, domain.Response) error
	ReconcileOperation(domain.OperationKey) error
	MutateResource(domain.Resource, int64, string) (domain.Resource, error)
	CreateProject(domain.Project) error
	CreateDocument(domain.Document) error
	CreateContentSet(string, string) error
	SealContentSet(string) error
	PutEntry(domain.Entry) error
	PutVersion(domain.Version) error
	PutPage(domain.Page) error
	PutRegion(domain.Region) error
	PutSource(domain.Source) error
	PutEvidence(domain.Evidence) error
	LinkRegionEvidence(string, string, string, string) error
	SetConfiguration(domain.Configuration, int64) error
	PublishVersion(string, int64) error
	Object(string) (domain.Object, error)
	PutDurableObject(domain.Object) error
	AcquirePin(domain.Pin) error
	ReleasePin(string) error
	Adopt(domain.Reference, string) error
	AdoptUploadObject(string, string, []byte, domain.Reference, string) error
	ReserveGC(string, string) (domain.GCReservation, error)
	FinishGC(domain.GCReservation) error
	CreateJob(domain.Job) error
	ClaimJob(string) (domain.Job, error)
	CancelJob(string) (domain.Job, error)
	ConfirmStop(string, int64) error
	ReconcileJob(string) error
	RetryJob(string, string) (domain.Job, error)
	FinishJob(string, int64, string, func(WriteTx) error) error
	CreateUpload(domain.Upload) error
	RecordRange(domain.UploadRange, int64, string) (domain.Checkpoint, error)
	CompleteCheckpoint(string, int64, string) (domain.Checkpoint, error)
	CompleteUpload(string, domain.Checkpoint, string) (domain.Response, error)
	FinishSeal(string, int64, string) error
	AbandonUpload(string) error

	// Personal reader state and sealed contexts read inside the same
	// serialized transaction as their authority checks.
	ResourceRow(kind, id string) (domain.Resource, error)
	PutContext(domain.ContextRecord) error
	Context(string) (domain.ContextRecord, error)
	Annotation(string) (domain.Annotation, error)
	AnnotationRevision(string, int64) (domain.Annotation, error)
	Annotations(owner, version, after string, limit int) ([]domain.Annotation, error)
	AnnotationHistory(id string, after int64, limit int) ([]domain.Annotation, error)
	SaveAnnotation(domain.Annotation) error
	Revisit(owner, document string) (domain.Revisit, error)
	SaveRevisit(domain.Revisit, string, string) error
	QueryRevisitDocuments(owner, project, lifecycle, review, flag, purpose, afterUpdated, afterID string, limit int, refFilter ...string) ([]domain.QueryDocument, error)

	// Source-target capture, verification and staged-check records
	// (TASK-004-01). Writes are append-only except check-intent state.
	PutTargetSet(domain.TargetSet) error
	PutCapturedRead(domain.CapturedRead) error
	CapturedRead(string) (domain.CapturedRead, error)
	PutVerification(domain.CitationVerification) error
	PutCheckIntent(domain.CheckIntent) error
	CheckIntent(string) (domain.CheckIntent, error)
	CheckIntentByOperation(principalID, operationID string) (domain.CheckIntent, error)
	OpenCheckIntents() ([]domain.CheckIntent, error)
	ResolveCheckIntent(id, state, reason, resolvedAt string) error
	ReleaseCheckIntentPins(intentID string) error
	CleanupCheckIntentPins() error
	TestTrashDocument(id string) error
	TestReplaceEvidence(version, evidence string, metadata []byte) error
	TestReopenIntent(operationID, principalID string) error
	TestReopenResolveFail(operationID string) error
	VerificationByOperation(principalID, operationID string) (domain.CitationVerification, bool, error)
	Verifications(versionID, evidenceID, afterCheckedAt, afterID string, limit int) ([]domain.CitationVerification, error)
	LatestVerification(versionID, evidenceID string) (domain.CitationVerification, error)
	LatestEvidenceObservation(versionID, sourceID string) (domain.SourceObservation, error)
	SourceCaptures(projectID string) ([]domain.TargetSet, error)
	RegisterProject(domain.Project) error

	// Observation runs, per-source rows, coverage sets, units and triggers
	// (TASK-004-01 M3). Observation/trigger/coverage writes are append-only.
	PutObservationRun(domain.ObservationRun) error
	PutSourceObservation(domain.SourceObservation) error
	PutReassessmentTrigger(domain.ReassessmentTrigger) error
	PutCoverageSet(domain.CoverageSet) error
	PutRequiredUnit(domain.RequiredUnit) error
	ObservationRunsByVersion(versionID string) ([]domain.ObservationRun, error)
	ObservationRunByID(runID string) (domain.ObservationRun, error)
	ObservationRunByTargetSet(targetSetID string) (domain.ObservationRun, bool, error)
	ObservationsByRun(runID string) ([]domain.SourceObservation, error)
	ObservationsByOperation(principalID, operationID string) ([]domain.SourceObservation, error)
	ObservationRunForOperation(principalID, operationID string) (domain.ObservationRun, bool, error)
	TriggersByTargetSet(versionID, targetSetID string) ([]domain.ReassessmentTrigger, error)
	CoverageSetByRun(runID string) (domain.CoverageSet, error)
	CoverageSetByID(id string) (domain.CoverageSet, error)
	RequiredUnits(coverageSetID, afterKind, afterPage, afterRegion string, limit int) ([]domain.RequiredUnit, error)
	TargetSetByID(id string) (domain.TargetSet, error)
	VersionCapture(versionID, targetSetID string) (domain.TargetSet, error)
	VerificationCaptures(versionID, projectID string) ([]domain.TargetSet, error)
	VersionSources(versionID string) ([]domain.Source, error)
	VersionEvidence(versionID string) ([]domain.Evidence, error)
	VersionPages(versionID string) ([]domain.Page, error)
	VersionRegion(versionID, pagePath, regionID string) (domain.Region, error)
	VersionRegionEvidence(versionID string) ([]domain.RegionEvidence, error)
	LatestObservationBySource(projectID string) ([]domain.SourceStatus, error)
	// AppendEvent appends one transactional-outbox event inside the caller's
	// transaction (the sqlite adapter's appendEvent).
	AppendEvent(resourceKind, id, kind string, revision int64, body []byte) error
}

// RetentionTx owns durable confirmation, clock/sweep state, guarded timed trash
// admission, disposable sweep-cursor trimming, diagnostic prefix trimming, and
// audit/eligibility queries (TASK-009-05).
type RetentionTx interface {
	WallNow() time.Time
	RecordRetentionConfirmation(domain.RetentionConfirmation) error
	RetentionConfirmation(configRevision int64, ownerID string) (domain.RetentionConfirmation, bool, error)
	ConfirmedRetentionPolicy() (domain.ConfirmedRetentionEvaluation, error)
	RetentionState() (domain.RetentionState, error)
	SaveRetentionState(domain.RetentionState) error
	CreateRetentionRun(domain.Job, domain.RetentionRun) error
	RetentionRun(jobID string) (domain.RetentionRun, error)
	ActiveRetentionRun() (domain.RetentionRun, domain.Job, bool, error)
	UpdateRetentionRun(domain.RetentionRun) error
	UpdateRetentionRunCursor(jobID string, cursor []byte) error
	FinishRetentionRun(jobID string, generation int64, failure string, summary []byte) error
	PauseRetentionRun(jobID string, generation int64, pauseReason string) error
	DisposeClockPausedRetentionRuns(reason string) (int, error)
	AppendRetentionAudit(domain.RetentionAuditEntry) error
	RetentionAudit(category, jobID, afterCreatedAt, afterID string, limit int) ([]domain.RetentionAuditEntry, error)
	TrashPurgeBlocked(documentID string) (bool, string, error)
	StartTimedTrashPurge(documentID string, expectedRevision int64, runJobID string, runGeneration int64, configRevision int64, initialCutoff, wallNow time.Time) (domain.PurgeIntent, bool, string, error)
	TrimCompletedRetentionRunDetail(cutoff, wallNow time.Time, limit int) ([]string, error)
	TrimDiagnosticEventsPrefix(cutoff, wallNow time.Time, limit int) (int64, int64, error)
	TrimRetentionAudit(cutoff, wallNow time.Time, limit int) (int64, error)
	TrimCockpitRequestAudit(cutoff time.Time, limit int) (int64, error)
	CountRetentionEligibility(wallNow time.Time, policy domain.RetentionPolicy) (domain.RetentionEligibilityCounts, error)
	ProbeRetentionDueWork(wallNow time.Time, policy domain.RetentionPolicy, cursor domain.RetentionDueProbeCursor, pageLimit int) (domain.RetentionDueProbeResult, error)
	AuthoringWorksForProtectedTrees() ([]domain.ProtectedTreeDBRow, error)
}

// AssessmentTx keeps fixed membership and immutable published contributions
// separate from the scan's candidate work ledger.
type AssessmentTx interface {
	PutAssessment(domain.Assessment, []domain.AssessmentUnit) error
	AssessmentsByVersion(string, string, string, int) ([]domain.Assessment, error)
	CoverageSetsByVersion(string, string) ([]domain.CoverageSet, error)
	CoverageSetsByVersionAfter(string, string, int) ([]domain.CoverageSet, error)
	LatestAssessmentUnit(string, string, domain.RequiredUnit) (domain.AssessmentUnit, bool, error)
	ClearAssessmentTriggers(domain.Assessment) error
	FreshnessIntent(string, string) (domain.MaintenanceIntent, bool, error)
	BindFreshnessCoverage(*domain.MaintenanceIntent, string) error
	SetFreshnessUnitReason(string, domain.RequiredUnit, string) error
}

type ScanTx interface {
	ManagementEffect(string) (domain.ManagementEffect, error)
	ManagementEffectByKey(string) (domain.ManagementEffect, bool, error)
	ManagementLinkedFindings(string) ([]domain.FindingEffectLink, error)
	SaveManagementLink(domain.FindingEffectLink) error
	FindingDecision(string) (domain.FindingDecision, bool, error)
	SaveFindingDecision(domain.FindingDecision, int64) error
	FindingDecisionBasis(string) (domain.FindingDecisionBasis, bool, error)
	SaveFindingDecisionBasis(domain.FindingDecisionBasis) error
	TargetOwnerRevision(string) (int64, error)
	FindingOwnerRevisions(string) (map[string]int64, error)
	ReviseFinding(domain.Finding, int64) error

	PutManagementEffect(domain.ManagementEffect) (domain.ManagementEffect, bool, error)
	ReviseManagementEffect(domain.ManagementEffect, int64) error
	ManagementEffects(domain.ManagementFilter, string, int) ([]domain.ManagementEffect, error)
	LinkManagementFinding(domain.Finding, domain.ManagementEffect) error
	ValidateManagementFinding(domain.Finding) error
	ActiveCoalescedScan(scopeHash string) (domain.Job, bool, error)
	CreateScanRun(run domain.ScanRun, versions []domain.ScanCapturedVersion) error
	ScanRun(jobID string) (domain.ScanRun, error)
	UpdateScanRun(run domain.ScanRun) error
	SaveScanReportSnapshot(jobID string, report domain.ScanReport) error
	ScanCapturedVersions(jobID string, afterOrdinal, limit int) ([]domain.ScanCapturedVersion, error)
	ScanCapturedVersion(jobID string, ordinal int) (domain.ScanCapturedVersion, error)
	ScanCapturedVersionByID(jobID, versionID string) (domain.ScanCapturedVersion, error)
	UpdateScanCapturedVersion(v domain.ScanCapturedVersion) error
	PutJobItem(item domain.JobItem) error
	JobItem(jobID, itemID string) (domain.JobItem, error)
	JobItems(jobID string, afterOrdinal, limit int) ([]domain.JobItem, error)
	JobItemsByState(jobID, state string, afterOrdinal, limit int) ([]domain.JobItem, error)
	NextPendingJobItem(jobID string) (domain.JobItem, bool, error)
	UpdateJobItem(item domain.JobItem) error
	SkipRemainingScanItems(jobID, reason string) error
	ActiveDerivedWorkJob(versionID, workKind string) (domain.Job, bool, error)
	RebuildScanReferences(scanJobID, itemID, versionID string) (string, error)
	PutFinding(f domain.Finding) error
	Finding(findingID string) (domain.Finding, error)
	FindingByFingerprint(jobID, kind, fingerprint string) (domain.Finding, bool, error)
	JobFindings(filter domain.FindingFilter, afterCreatedAt, afterID string) ([]domain.Finding, error)
	ScanFindingSummary(jobID string) (domain.ScanFindingSummary, error)
	ProjectDocumentsAll(projectID string) ([]domain.Document, error)
	CountVersionInventory(versionID, contentSetID, pathPrefix, regionID string) (pages, regions, entries, sources int, err error)
	VersionPagesAfter(versionID, pathPrefix, afterPath string, limit int) ([]domain.Page, error)
	VersionRegionsAfter(versionID, pagePath, regionID, afterRegion string, limit int) ([]domain.Region, error)
	SourceCaptureByTargetSet(targetSetID string) (domain.SourceCapture, bool, error)
	VerificationsByTargetSet(versionID, targetSetID string) ([]domain.CitationVerification, error)
	ScanTargetSetCommitted(projectID, versionID, targetSetID string) (bool, error)
	CreateMaintenanceJob(job domain.Job, intent domain.MaintenanceIntent) error
	MaintenanceIntent(jobID string) (domain.MaintenanceIntent, error)
	MaintenanceIntentByItem(scanJobID, itemID string) (domain.MaintenanceIntent, bool, error)
	MaintenanceIntentsByScan(scanJobID string) ([]domain.MaintenanceIntent, error)
	UpdateMaintenanceIntent(intent domain.MaintenanceIntent) error
	AdmitMaintenanceCapture(job domain.Job, intent domain.MaintenanceIntent) error
	PauseMaintenanceCapture(jobID, reason string, limitations []domain.MaintenanceLimitation) error
	RecordPreparedMaintenanceOutput(jobID, attemptID string, outputJSON json.RawMessage) error
	ScanProviderAttemptCount(scanJobID, excludeAttemptID string) (int, error)
	ScanMaintenanceChildrenAfter(scanJobID, afterItemID string, afterRowID int64, limit int) ([]string, string, int64, error)
	ScanGenerationChildrenAfter(scanJobID, afterDraftID string, limit int) ([]string, string, error)
	RequestScanChildCancel(jobID string) (domain.Job, error)
	StepScanChildInspectCancelEvidence(jobID, subCursor string, limit int) (nextSubCursor string, done bool, used int, err error)
	StepScanCancelOrphans(scanJobID, afterAttemptID string, limit int) (nextAttemptID string, done bool, used int, err error)
	StepScanChildSettleAndReleasePins(jobID, subCursor string, limit int) (nextSubCursor string, done bool, used int, err error)
	StepScanReleaseStandaloneOrphanPins(scanJobID, cursor string, limit int) (nextCursor string, done bool, used int, err error)
	HandoffInterruptedScanDeadlinePins(scanJobID string) error
	StepScanDeadlinePinHandoff(afterScanJobID string, limit int) (nextScanJobID string, stepped bool, err error)
	SetScanDeadlineRevokeReason(scanJobID, reason string) error
	ScanDeadlineRevokeReason(scanJobID string) (string, error)
	ClearScanDeadlineRevokeReason(scanJobID string) error
	StepScanDeadlinePinVerify(scanJobID, path, region string, limit int) (done bool, used int, err error)
	SyncScanDeadlinePinMarker(scanJobID, path, region string) error
	IsScanDeadlinePinChildBlocked(scanJobID, childJobID string) (bool, error)
	StepScanDeadlinePinHoldsCleanup(scanJobID, afterHoldID string, limit int) (nextHoldID string, done bool, used int, err error)
	ScanDeadlineCandidates(afterJobID string, limit int) ([]domain.Job, error)
	FinalizeExhaustedScanAfterReconcile(scanJobID string, expectedGeneration int64) error
	ScanSearchText(versionID, pagePath, regionID string) (title string, headings []string, terms []string, body string, err error)
	ScanCandidateUnits(scanJobID, focalVersionID, focalPagePath, focalRegionID string, terms, sourcePaths []string, limit int) (units []domain.CandidateTarget, skipped int, err error)
	UpsertMaintenanceSchedule(s domain.MaintenanceScheduleState) error
	MaintenanceSchedule(scheduleKey string) (domain.MaintenanceScheduleState, bool, error)
	MaintenanceSchedules() ([]domain.MaintenanceScheduleState, error)
	DeleteStaleMaintenanceSchedules(activeKeys []string) error
	RecordScheduleOccurrence(occ domain.ScheduleOccurrence) error
	ScheduleOccurrence(occurrenceID string) (domain.ScheduleOccurrence, bool, error)
	ScheduleOccurrences(scheduleKey string, limit int) ([]domain.ScheduleOccurrence, error)
	SchedulerStatus() (domain.SchedulerStatus, error)
}

// SourceReadStore exposes recorded source facts to read-only composers.
type SourceReadStore interface {
	Store
	SourceObservationSummaries(ctx context.Context) ([]domain.SourceStatus, error)
}
