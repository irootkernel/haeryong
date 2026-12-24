// Package storagetest provides race-safe, composable in-memory storage and byte
// fakes for unit and HTTP adapter integration tests without SQLite or foundation.
package storagetest

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// BaseStore embeds storage.Store and serializes Write calls with a mutex.
// Any unimplemented Store method panics loudly with its exact name rather than
// returning a silent zero value.
type BaseStore struct {
	storage.Store
	mu    sync.Mutex
	NewTx func() storage.WriteTx
}

// Lock acquires the store serialization mutex directly for test-only setup helpers.
func (s *BaseStore) Lock() { s.mu.Lock() }

// Unlock releases the store serialization mutex.
func (s *BaseStore) Unlock() { s.mu.Unlock() }

// Write serializes callbacks under the store mutex. Callers may supply NewTx or
// override Write on an outer embedding type.
func (s *BaseStore) Write(ctx context.Context, fn func(storage.WriteTx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.NewTx == nil {
		panic("storagetest: unimplemented Store.Write (NewTx is nil)")
	}
	return fn(s.NewTx())
}

func (*BaseStore) Health(context.Context) (domain.Health, error) {
	panic("storagetest: unimplemented Store.Health")
}
func (*BaseStore) ReferencedObjects(context.Context, string, int) ([]domain.Object, error) {
	panic("storagetest: unimplemented Store.ReferencedObjects")
}
func (*BaseStore) Project(context.Context, string) (domain.Project, error) {
	panic("storagetest: unimplemented Store.Project")
}
func (*BaseStore) Document(context.Context, string) (domain.Document, error) {
	panic("storagetest: unimplemented Store.Document")
}
func (*BaseStore) Version(context.Context, string) (domain.Version, error) {
	panic("storagetest: unimplemented Store.Version")
}
func (*BaseStore) Page(context.Context, string, string) (domain.Page, error) {
	panic("storagetest: unimplemented Store.Page")
}
func (*BaseStore) Region(context.Context, string, string, string) (domain.Region, error) {
	panic("storagetest: unimplemented Store.Region")
}
func (*BaseStore) Evidence(context.Context, string, string) (domain.Evidence, error) {
	panic("storagetest: unimplemented Store.Evidence")
}
func (*BaseStore) Configuration(context.Context) (domain.Configuration, error) {
	panic("storagetest: unimplemented Store.Configuration")
}
func (*BaseStore) Receipt(context.Context, domain.OperationKey) (domain.Receipt, error) {
	panic("storagetest: unimplemented Store.Receipt")
}
func (*BaseStore) Job(context.Context, string) (domain.Job, error) {
	panic("storagetest: unimplemented Store.Job")
}
func (*BaseStore) Upload(context.Context, string) (domain.Upload, error) {
	panic("storagetest: unimplemented Store.Upload")
}
func (*BaseStore) Resource(context.Context, string, string) (domain.Resource, error) {
	panic("storagetest: unimplemented Store.Resource")
}
func (*BaseStore) Events(context.Context, string, int64, int) ([]domain.Event, error) {
	panic("storagetest: unimplemented Store.Events")
}
func (*BaseStore) Entries(context.Context, string, string, int) ([]domain.Entry, error) {
	panic("storagetest: unimplemented Store.Entries")
}
func (*BaseStore) Ranges(context.Context, string, string, int64, int) ([]domain.UploadRange, error) {
	panic("storagetest: unimplemented Store.Ranges")
}

// BaseWriteTx embeds storage.WriteTx and panics loudly on every unimplemented
// method so test fakes fail immediately if a code path touches an unexpected port.
type BaseWriteTx struct {
	storage.WriteTx
}

func (*BaseWriteTx) Providers() *domain.ProviderRegistry { return nil }

func (*BaseWriteTx) PutCockpitRequestAudit(domain.CockpitRequestAudit) error {
	panic("storagetest: unimplemented WriteTx.PutCockpitRequestAudit")
}
func (*BaseWriteTx) BeginAuthoringCapture(string, string) error {
	panic("storagetest: unimplemented WriteTx.BeginAuthoringCapture")
}
func (*BaseWriteTx) EndAuthoringCapture(string) error {
	panic("storagetest: unimplemented WriteTx.EndAuthoringCapture")
}
func (*BaseWriteTx) AuthoringWork(string) (domain.AuthoringWork, error) {
	panic("storagetest: unimplemented WriteTx.AuthoringWork")
}
func (*BaseWriteTx) AuthoringByDocument(string) (domain.AuthoringWork, error) {
	panic("storagetest: unimplemented WriteTx.AuthoringByDocument")
}
func (*BaseWriteTx) AuthoringByOperation(string, string) (domain.AuthoringWork, error) {
	panic("storagetest: unimplemented WriteTx.AuthoringByOperation")
}
func (*BaseWriteTx) PutAuthoringWork(domain.AuthoringWork, int64) error {
	panic("storagetest: unimplemented WriteTx.PutAuthoringWork")
}
func (*BaseWriteTx) LocalDraftIntent(string) (domain.LocalDraftIntent, error) {
	panic("storagetest: unimplemented WriteTx.LocalDraftIntent")
}
func (*BaseWriteTx) CreateLocalDraftIntent(domain.LocalDraftIntent) error {
	panic("storagetest: unimplemented WriteTx.CreateLocalDraftIntent")
}
func (*BaseWriteTx) CreateManagerCredential(domain.ManagerCredential) error {
	panic("storagetest: unimplemented WriteTx.CreateManagerCredential")
}
func (*BaseWriteTx) ManagerCredentialByAttempt(string) (domain.ManagerCredential, error) {
	panic("storagetest: unimplemented WriteTx.ManagerCredentialByAttempt")
}
func (*BaseWriteTx) ManagerCredentialByHash(string) (domain.ManagerCredential, error) {
	panic("storagetest: unimplemented WriteTx.ManagerCredentialByHash")
}
func (*BaseWriteTx) BindManagerCredentialScanJob(string, string) error {
	panic("storagetest: unimplemented WriteTx.BindManagerCredentialScanJob")
}
func (*BaseWriteTx) RevokeManagerCredential(string) error {
	panic("storagetest: unimplemented WriteTx.RevokeManagerCredential")
}
func (*BaseWriteTx) AppendManagerToolCall(domain.ManagerToolCall) error {
	panic("storagetest: unimplemented WriteTx.AppendManagerToolCall")
}
func (*BaseWriteTx) ListManagerToolCalls(string, int64, int) ([]domain.ManagerToolCall, error) {
	panic("storagetest: unimplemented WriteTx.ListManagerToolCalls")
}
func (*BaseWriteTx) CreateManagerNote(domain.ManagerNote) error {
	panic("storagetest: unimplemented WriteTx.CreateManagerNote")
}
func (*BaseWriteTx) ManagerNote(string) (domain.ManagerNote, error) {
	panic("storagetest: unimplemented WriteTx.ManagerNote")
}
func (*BaseWriteTx) ListManagerNotes(domain.ManagerNoteFilter, string, string, int) ([]domain.ManagerNote, error) {
	panic("storagetest: unimplemented WriteTx.ListManagerNotes")
}
func (*BaseWriteTx) DeleteManagerNote(string, string) error {
	panic("storagetest: unimplemented WriteTx.DeleteManagerNote")
}
func (*BaseWriteTx) ListManagerProposals(domain.ManagerProposalFilter, string, string, int) ([]domain.Finding, error) {
	panic("storagetest: unimplemented WriteTx.ListManagerProposals")
}
func (*BaseWriteTx) ListFindingsByAttempt(string) ([]domain.Finding, error) {
	panic("storagetest: unimplemented WriteTx.ListFindingsByAttempt")
}
func (*BaseWriteTx) CountActiveManagerJobs() (int, error) {
	panic("storagetest: unimplemented WriteTx.CountActiveManagerJobs")
}
func (*BaseWriteTx) PutAssessment(domain.Assessment, []domain.AssessmentUnit) error {
	panic("storagetest: unimplemented WriteTx.PutAssessment")
}
func (*BaseWriteTx) AssessmentsByVersion(string, string, string, int) ([]domain.Assessment, error) {
	panic("storagetest: unimplemented WriteTx.AssessmentsByVersion")
}
func (*BaseWriteTx) CoverageSetsByVersion(string, string) ([]domain.CoverageSet, error) {
	panic("storagetest: unimplemented WriteTx.CoverageSetsByVersion")
}
func (*BaseWriteTx) CoverageSetsByVersionAfter(string, string, int) ([]domain.CoverageSet, error) {
	panic("storagetest: unimplemented WriteTx.CoverageSetsByVersionAfter")
}
func (*BaseWriteTx) LatestAssessmentUnit(string, string, domain.RequiredUnit) (domain.AssessmentUnit, bool, error) {
	panic("storagetest: unimplemented WriteTx.LatestAssessmentUnit")
}
func (*BaseWriteTx) ClearAssessmentTriggers(domain.Assessment) error {
	panic("storagetest: unimplemented WriteTx.ClearAssessmentTriggers")
}
func (*BaseWriteTx) FreshnessIntent(string, string) (domain.MaintenanceIntent, bool, error) {
	panic("storagetest: unimplemented WriteTx.FreshnessIntent")
}
func (*BaseWriteTx) BindFreshnessCoverage(*domain.MaintenanceIntent, string) error {
	panic("storagetest: unimplemented WriteTx.BindFreshnessCoverage")
}
func (*BaseWriteTx) SetFreshnessUnitReason(string, domain.RequiredUnit, string) error {
	panic("storagetest: unimplemented WriteTx.SetFreshnessUnitReason")
}
func (*BaseWriteTx) ManagementEffect(string) (domain.ManagementEffect, error) {
	panic("storagetest: unimplemented WriteTx.ManagementEffect")
}
func (*BaseWriteTx) ManagementEffectByKey(string) (domain.ManagementEffect, bool, error) {
	panic("storagetest: unimplemented WriteTx.ManagementEffectByKey")
}
func (*BaseWriteTx) ManagementLinkedFindings(string) ([]domain.FindingEffectLink, error) {
	panic("storagetest: unimplemented WriteTx.ManagementLinkedFindings")
}
func (*BaseWriteTx) SaveManagementLink(domain.FindingEffectLink) error {
	panic("storagetest: unimplemented WriteTx.SaveManagementLink")
}
func (*BaseWriteTx) FindingDecision(string) (domain.FindingDecision, bool, error) {
	panic("storagetest: unimplemented WriteTx.FindingDecision")
}
func (*BaseWriteTx) SaveFindingDecision(domain.FindingDecision, int64) error {
	panic("storagetest: unimplemented WriteTx.SaveFindingDecision")
}
func (*BaseWriteTx) FindingDecisionBasis(string) (domain.FindingDecisionBasis, bool, error) {
	panic("storagetest: unimplemented WriteTx.FindingDecisionBasis")
}
func (*BaseWriteTx) SaveFindingDecisionBasis(domain.FindingDecisionBasis) error {
	panic("storagetest: unimplemented WriteTx.SaveFindingDecisionBasis")
}
func (*BaseWriteTx) TargetOwnerRevision(string) (int64, error) {
	panic("storagetest: unimplemented WriteTx.TargetOwnerRevision")
}
func (*BaseWriteTx) FindingOwnerRevisions(string) (map[string]int64, error) {
	panic("storagetest: unimplemented WriteTx.FindingOwnerRevisions")
}
func (*BaseWriteTx) ReviseFinding(domain.Finding, int64) error {
	panic("storagetest: unimplemented WriteTx.ReviseFinding")
}
func (*BaseWriteTx) PutManagementEffect(domain.ManagementEffect) (domain.ManagementEffect, bool, error) {
	panic("storagetest: unimplemented WriteTx.PutManagementEffect")
}
func (*BaseWriteTx) ReviseManagementEffect(domain.ManagementEffect, int64) error {
	panic("storagetest: unimplemented WriteTx.ReviseManagementEffect")
}
func (*BaseWriteTx) ManagementEffects(domain.ManagementFilter, string, int) ([]domain.ManagementEffect, error) {
	panic("storagetest: unimplemented WriteTx.ManagementEffects")
}
func (*BaseWriteTx) LinkManagementFinding(domain.Finding, domain.ManagementEffect) error {
	panic("storagetest: unimplemented WriteTx.LinkManagementFinding")
}
func (*BaseWriteTx) ValidateManagementFinding(domain.Finding) error {
	panic("storagetest: unimplemented WriteTx.ValidateManagementFinding")
}
func (*BaseWriteTx) ActiveCoalescedScan(scopeHash string) (domain.Job, bool, error) {
	panic("storagetest: unimplemented WriteTx.ActiveCoalescedScan")
}
func (*BaseWriteTx) CreateScanRun(run domain.ScanRun, versions []domain.ScanCapturedVersion) error {
	panic("storagetest: unimplemented WriteTx.CreateScanRun")
}
func (*BaseWriteTx) ScanRun(jobID string) (domain.ScanRun, error) {
	panic("storagetest: unimplemented WriteTx.ScanRun")
}
func (*BaseWriteTx) UpdateScanRun(run domain.ScanRun) error {
	panic("storagetest: unimplemented WriteTx.UpdateScanRun")
}
func (*BaseWriteTx) SaveScanReportSnapshot(jobID string, report domain.ScanReport) error {
	panic("storagetest: unimplemented WriteTx.SaveScanReportSnapshot")
}
func (*BaseWriteTx) ScanCapturedVersions(jobID string, afterOrdinal, limit int) ([]domain.ScanCapturedVersion, error) {
	panic("storagetest: unimplemented WriteTx.ScanCapturedVersions")
}
func (*BaseWriteTx) ScanCapturedVersion(jobID string, ordinal int) (domain.ScanCapturedVersion, error) {
	panic("storagetest: unimplemented WriteTx.ScanCapturedVersion")
}
func (*BaseWriteTx) ScanCapturedVersionByID(jobID, versionID string) (domain.ScanCapturedVersion, error) {
	panic("storagetest: unimplemented WriteTx.ScanCapturedVersionByID")
}
func (*BaseWriteTx) UpdateScanCapturedVersion(v domain.ScanCapturedVersion) error {
	panic("storagetest: unimplemented WriteTx.UpdateScanCapturedVersion")
}
func (*BaseWriteTx) PutJobItem(item domain.JobItem) error {
	panic("storagetest: unimplemented WriteTx.PutJobItem")
}
func (*BaseWriteTx) JobItem(jobID, itemID string) (domain.JobItem, error) {
	panic("storagetest: unimplemented WriteTx.JobItem")
}
func (*BaseWriteTx) JobItems(jobID string, afterOrdinal, limit int) ([]domain.JobItem, error) {
	panic("storagetest: unimplemented WriteTx.JobItems")
}
func (*BaseWriteTx) JobItemsByState(jobID, state string, afterOrdinal, limit int) ([]domain.JobItem, error) {
	panic("storagetest: unimplemented WriteTx.JobItemsByState")
}
func (*BaseWriteTx) NextPendingJobItem(jobID string) (domain.JobItem, bool, error) {
	panic("storagetest: unimplemented WriteTx.NextPendingJobItem")
}
func (*BaseWriteTx) UpdateJobItem(item domain.JobItem) error {
	panic("storagetest: unimplemented WriteTx.UpdateJobItem")
}
func (*BaseWriteTx) SkipRemainingScanItems(jobID, reason string) error {
	panic("storagetest: unimplemented WriteTx.SkipRemainingScanItems")
}
func (*BaseWriteTx) ActiveDerivedWorkJob(versionID, workKind string) (domain.Job, bool, error) {
	panic("storagetest: unimplemented WriteTx.ActiveDerivedWorkJob")
}
func (*BaseWriteTx) RebuildScanReferences(scanJobID, itemID, versionID string) (string, error) {
	panic("storagetest: unimplemented WriteTx.RebuildScanReferences")
}
func (*BaseWriteTx) PutFinding(f domain.Finding) error {
	panic("storagetest: unimplemented WriteTx.PutFinding")
}
func (*BaseWriteTx) Finding(findingID string) (domain.Finding, error) {
	panic("storagetest: unimplemented WriteTx.Finding")
}
func (*BaseWriteTx) FindingByFingerprint(jobID, kind, fingerprint string) (domain.Finding, bool, error) {
	panic("storagetest: unimplemented WriteTx.FindingByFingerprint")
}
func (*BaseWriteTx) JobFindings(filter domain.FindingFilter, afterCreatedAt, afterID string) ([]domain.Finding, error) {
	panic("storagetest: unimplemented WriteTx.JobFindings")
}
func (*BaseWriteTx) ScanFindingSummary(jobID string) (domain.ScanFindingSummary, error) {
	panic("storagetest: unimplemented WriteTx.ScanFindingSummary")
}
func (*BaseWriteTx) ProjectDocumentsAll(projectID string) ([]domain.Document, error) {
	panic("storagetest: unimplemented WriteTx.ProjectDocumentsAll")
}
func (*BaseWriteTx) CountVersionInventory(versionID, contentSetID, pathPrefix, regionID string) (pages, regions, entries, sources int, err error) {
	panic("storagetest: unimplemented WriteTx.CountVersionInventory")
}
func (*BaseWriteTx) VersionPagesAfter(versionID, pathPrefix, afterPath string, limit int) ([]domain.Page, error) {
	panic("storagetest: unimplemented WriteTx.VersionPagesAfter")
}
func (*BaseWriteTx) VersionRegionsAfter(versionID, pagePath, regionID, afterRegion string, limit int) ([]domain.Region, error) {
	panic("storagetest: unimplemented WriteTx.VersionRegionsAfter")
}
func (*BaseWriteTx) SourceCaptureByTargetSet(targetSetID string) (domain.SourceCapture, bool, error) {
	panic("storagetest: unimplemented WriteTx.SourceCaptureByTargetSet")
}
func (*BaseWriteTx) VerificationsByTargetSet(versionID, targetSetID string) ([]domain.CitationVerification, error) {
	panic("storagetest: unimplemented WriteTx.VerificationsByTargetSet")
}
func (*BaseWriteTx) ScanTargetSetCommitted(projectID, versionID, targetSetID string) (bool, error) {
	panic("storagetest: unimplemented WriteTx.ScanTargetSetCommitted")
}
func (*BaseWriteTx) CreateMaintenanceJob(job domain.Job, intent domain.MaintenanceIntent) error {
	panic("storagetest: unimplemented WriteTx.CreateMaintenanceJob")
}
func (*BaseWriteTx) MaintenanceIntent(jobID string) (domain.MaintenanceIntent, error) {
	panic("storagetest: unimplemented WriteTx.MaintenanceIntent")
}
func (*BaseWriteTx) MaintenanceIntentByItem(scanJobID, itemID string) (domain.MaintenanceIntent, bool, error) {
	panic("storagetest: unimplemented WriteTx.MaintenanceIntentByItem")
}
func (*BaseWriteTx) MaintenanceIntentsByScan(scanJobID string) ([]domain.MaintenanceIntent, error) {
	panic("storagetest: unimplemented WriteTx.MaintenanceIntentsByScan")
}
func (*BaseWriteTx) UpdateMaintenanceIntent(intent domain.MaintenanceIntent) error {
	panic("storagetest: unimplemented WriteTx.UpdateMaintenanceIntent")
}
func (*BaseWriteTx) AdmitMaintenanceCapture(job domain.Job, intent domain.MaintenanceIntent) error {
	panic("storagetest: unimplemented WriteTx.AdmitMaintenanceCapture")
}
func (*BaseWriteTx) PauseMaintenanceCapture(jobID, reason string, limitations []domain.MaintenanceLimitation) error {
	panic("storagetest: unimplemented WriteTx.PauseMaintenanceCapture")
}
func (*BaseWriteTx) RecordPreparedMaintenanceOutput(jobID, attemptID string, outputJSON json.RawMessage) error {
	panic("storagetest: unimplemented WriteTx.RecordPreparedMaintenanceOutput")
}
func (*BaseWriteTx) ScanProviderAttemptCount(scanJobID, excludeAttemptID string) (int, error) {
	panic("storagetest: unimplemented WriteTx.ScanProviderAttemptCount")
}
func (*BaseWriteTx) ScanMaintenanceChildrenAfter(scanJobID, afterItemID string, afterRowID int64, limit int) ([]string, string, int64, error) {
	panic("storagetest: unimplemented WriteTx.ScanMaintenanceChildrenAfter")
}
func (*BaseWriteTx) ScanGenerationChildrenAfter(scanJobID, afterDraftID string, limit int) ([]string, string, error) {
	panic("storagetest: unimplemented WriteTx.ScanGenerationChildrenAfter")
}
func (*BaseWriteTx) RequestScanChildCancel(jobID string) (domain.Job, error) {
	panic("storagetest: unimplemented WriteTx.RequestScanChildCancel")
}
func (*BaseWriteTx) StepScanChildInspectCancelEvidence(jobID, subCursor string, limit int) (nextSubCursor string, done bool, used int, err error) {
	panic("storagetest: unimplemented WriteTx.StepScanChildInspectCancelEvidence")
}
func (*BaseWriteTx) StepScanCancelOrphans(scanJobID, afterAttemptID string, limit int) (nextAttemptID string, done bool, used int, err error) {
	panic("storagetest: unimplemented WriteTx.StepScanCancelOrphans")
}
func (*BaseWriteTx) StepScanChildSettleAndReleasePins(jobID, subCursor string, limit int) (nextSubCursor string, done bool, used int, err error) {
	panic("storagetest: unimplemented WriteTx.StepScanChildSettleAndReleasePins")
}
func (*BaseWriteTx) StepScanReleaseStandaloneOrphanPins(scanJobID, cursor string, limit int) (nextCursor string, done bool, used int, err error) {
	panic("storagetest: unimplemented WriteTx.StepScanReleaseStandaloneOrphanPins")
}
func (*BaseWriteTx) HandoffInterruptedScanDeadlinePins(scanJobID string) error {
	panic("storagetest: unimplemented WriteTx.HandoffInterruptedScanDeadlinePins")
}
func (*BaseWriteTx) StepScanDeadlinePinHandoff(afterScanJobID string, limit int) (nextScanJobID string, stepped bool, err error) {
	panic("storagetest: unimplemented WriteTx.StepScanDeadlinePinHandoff")
}
func (*BaseWriteTx) SetScanDeadlineRevokeReason(scanJobID, reason string) error {
	panic("storagetest: unimplemented WriteTx.SetScanDeadlineRevokeReason")
}
func (*BaseWriteTx) ScanDeadlineRevokeReason(scanJobID string) (string, error) {
	panic("storagetest: unimplemented WriteTx.ScanDeadlineRevokeReason")
}
func (*BaseWriteTx) ClearScanDeadlineRevokeReason(scanJobID string) error {
	panic("storagetest: unimplemented WriteTx.ClearScanDeadlineRevokeReason")
}
func (*BaseWriteTx) StepScanDeadlinePinVerify(scanJobID, path, region string, limit int) (done bool, used int, err error) {
	panic("storagetest: unimplemented WriteTx.StepScanDeadlinePinVerify")
}
func (*BaseWriteTx) SyncScanDeadlinePinMarker(scanJobID, path, region string) error {
	panic("storagetest: unimplemented WriteTx.SyncScanDeadlinePinMarker")
}
func (*BaseWriteTx) IsScanDeadlinePinChildBlocked(scanJobID, childJobID string) (bool, error) {
	panic("storagetest: unimplemented WriteTx.IsScanDeadlinePinChildBlocked")
}
func (*BaseWriteTx) StepScanDeadlinePinHoldsCleanup(scanJobID, afterHoldID string, limit int) (nextHoldID string, done bool, used int, err error) {
	panic("storagetest: unimplemented WriteTx.StepScanDeadlinePinHoldsCleanup")
}
func (*BaseWriteTx) ScanDeadlineCandidates(afterJobID string, limit int) ([]domain.Job, error) {
	panic("storagetest: unimplemented WriteTx.ScanDeadlineCandidates")
}
func (*BaseWriteTx) FinalizeExhaustedScanAfterReconcile(scanJobID string, expectedGeneration int64) error {
	panic("storagetest: unimplemented WriteTx.FinalizeExhaustedScanAfterReconcile")
}
func (*BaseWriteTx) ScanSearchText(versionID, pagePath, regionID string) (title string, headings []string, terms []string, body string, err error) {
	panic("storagetest: unimplemented WriteTx.ScanSearchText")
}
func (*BaseWriteTx) ScanCandidateUnits(scanJobID, focalVersionID, focalPagePath, focalRegionID string, terms, sourcePaths []string, limit int) (units []domain.CandidateTarget, skipped int, err error) {
	panic("storagetest: unimplemented WriteTx.ScanCandidateUnits")
}
func (*BaseWriteTx) UpsertMaintenanceSchedule(s domain.MaintenanceScheduleState) error {
	panic("storagetest: unimplemented WriteTx.UpsertMaintenanceSchedule")
}
func (*BaseWriteTx) MaintenanceSchedule(scheduleKey string) (domain.MaintenanceScheduleState, bool, error) {
	panic("storagetest: unimplemented WriteTx.MaintenanceSchedule")
}
func (*BaseWriteTx) MaintenanceSchedules() ([]domain.MaintenanceScheduleState, error) {
	panic("storagetest: unimplemented WriteTx.MaintenanceSchedules")
}
func (*BaseWriteTx) DeleteStaleMaintenanceSchedules(activeKeys []string) error {
	panic("storagetest: unimplemented WriteTx.DeleteStaleMaintenanceSchedules")
}
func (*BaseWriteTx) RecordScheduleOccurrence(occ domain.ScheduleOccurrence) error {
	panic("storagetest: unimplemented WriteTx.RecordScheduleOccurrence")
}
func (*BaseWriteTx) ScheduleOccurrence(occurrenceID string) (domain.ScheduleOccurrence, bool, error) {
	panic("storagetest: unimplemented WriteTx.ScheduleOccurrence")
}
func (*BaseWriteTx) ScheduleOccurrences(scheduleKey string, limit int) ([]domain.ScheduleOccurrence, error) {
	panic("storagetest: unimplemented WriteTx.ScheduleOccurrences")
}
func (*BaseWriteTx) SchedulerStatus() (domain.SchedulerStatus, error) {
	panic("storagetest: unimplemented WriteTx.SchedulerStatus")
}
func (*BaseWriteTx) CreateSourceCapture(domain.SourceCapture) error {
	panic("storagetest: unimplemented WriteTx.CreateSourceCapture")
}
func (*BaseWriteTx) SourceCapture(string) (domain.SourceCapture, error) {
	panic("storagetest: unimplemented WriteTx.SourceCapture")
}
func (*BaseWriteTx) PutSourceCaptureRead(domain.SourceCaptureRead) error {
	panic("storagetest: unimplemented WriteTx.PutSourceCaptureRead")
}
func (*BaseWriteTx) SourceCaptureRead(string) (domain.SourceCaptureRead, error) {
	panic("storagetest: unimplemented WriteTx.SourceCaptureRead")
}
func (*BaseWriteTx) SourceCaptureReads(string, string, int) ([]domain.SourceCaptureRead, error) {
	panic("storagetest: unimplemented WriteTx.SourceCaptureReads")
}
func (*BaseWriteTx) SourceCaptureDiff(string, string, string, string, int) ([]domain.SourceCaptureDelta, error) {
	panic("storagetest: unimplemented WriteTx.SourceCaptureDiff")
}
func (*BaseWriteTx) FinishSourceCapture(string, string, string) error {
	panic("storagetest: unimplemented WriteTx.FinishSourceCapture")
}
func (*BaseWriteTx) AttachSourceInputs(string, []string) error {
	panic("storagetest: unimplemented WriteTx.AttachSourceInputs")
}
func (*BaseWriteTx) RecordProviderTransport(string, domain.ProviderTransport) error {
	panic("storagetest: unimplemented WriteTx.RecordProviderTransport")
}
func (*BaseWriteTx) RecordProviderLookup(string, string, domain.ProviderLookup) error {
	panic("storagetest: unimplemented WriteTx.RecordProviderLookup")
}
func (*BaseWriteTx) GuardProviderPayload(string, string, bool) error {
	panic("storagetest: unimplemented WriteTx.GuardProviderPayload")
}
func (*BaseWriteTx) GuardProviderLookup(string, string) error {
	panic("storagetest: unimplemented WriteTx.GuardProviderLookup")
}
func (*BaseWriteTx) ProviderAttempt(string) (domain.ProviderAttempt, error) {
	panic("storagetest: unimplemented WriteTx.ProviderAttempt")
}
func (*BaseWriteTx) ProviderAttempts(string) ([]domain.ProviderAttempt, error) {
	panic("storagetest: unimplemented WriteTx.ProviderAttempts")
}
func (*BaseWriteTx) PrepareProviderAttempt(domain.ProviderAttempt, []domain.ProviderInput) error {
	panic("storagetest: unimplemented WriteTx.PrepareProviderAttempt")
}
func (*BaseWriteTx) AuthorizeProviderRetry(string, []string) error {
	panic("storagetest: unimplemented WriteTx.AuthorizeProviderRetry")
}
func (*BaseWriteTx) AuthorizeProviderReconciliation(string, []string) error {
	panic("storagetest: unimplemented WriteTx.AuthorizeProviderReconciliation")
}
func (*BaseWriteTx) CheckProviderPolicy(domain.ProviderAttempt) error {
	panic("storagetest: unimplemented WriteTx.CheckProviderPolicy")
}
func (*BaseWriteTx) ProviderInputs(string) ([]domain.ProviderInput, error) {
	panic("storagetest: unimplemented WriteTx.ProviderInputs")
}
func (*BaseWriteTx) DispatchProviderAttempt(string) error {
	panic("storagetest: unimplemented WriteTx.DispatchProviderAttempt")
}
func (*BaseWriteTx) ObserveProviderAttempt(string, string, string, string, string) error {
	panic("storagetest: unimplemented WriteTx.ObserveProviderAttempt")
}
func (*BaseWriteTx) ObserveProviderInput(string, string, string) error {
	panic("storagetest: unimplemented WriteTx.ObserveProviderInput")
}
func (*BaseWriteTx) SaveProviderResult(string, domain.Object) error {
	panic("storagetest: unimplemented WriteTx.SaveProviderResult")
}
func (*BaseWriteTx) ApplyProviderResult(string, func(storage.WriteTx) error) error {
	panic("storagetest: unimplemented WriteTx.ApplyProviderResult")
}
func (*BaseWriteTx) RebindProviderResult(string) error {
	panic("storagetest: unimplemented WriteTx.RebindProviderResult")
}
func (*BaseWriteTx) PauseProviderJob(string, string) error {
	panic("storagetest: unimplemented WriteTx.PauseProviderJob")
}
func (*BaseWriteTx) RequeueProviderJob(string, int64) error {
	panic("storagetest: unimplemented WriteTx.RequeueProviderJob")
}
func (*BaseWriteTx) NextProviderReconciliation(string) (string, error) {
	panic("storagetest: unimplemented WriteTx.NextProviderReconciliation")
}
func (*BaseWriteTx) ClaimProviderReconciliation(string, string) error {
	panic("storagetest: unimplemented WriteTx.ClaimProviderReconciliation")
}
func (*BaseWriteTx) CompleteProviderReconciliation(string, string) error {
	panic("storagetest: unimplemented WriteTx.CompleteProviderReconciliation")
}
func (*BaseWriteTx) AbandonProviderReconciliation(string, string, string, int64, string) error {
	panic("storagetest: unimplemented WriteTx.AbandonProviderReconciliation")
}
func (*BaseWriteTx) ResumeProviderJob(string, int64, string) (domain.Job, error) {
	panic("storagetest: unimplemented WriteTx.ResumeProviderJob")
}
func (*BaseWriteTx) CreateGenerationLink(domain.GenerationLink) error {
	panic("storagetest: unimplemented WriteTx.CreateGenerationLink")
}
func (*BaseWriteTx) GenerationLink(string) (domain.GenerationLink, error) {
	panic("storagetest: unimplemented WriteTx.GenerationLink")
}
func (*BaseWriteTx) GenerationLinks(string, string, int) ([]domain.GenerationLink, error) {
	panic("storagetest: unimplemented WriteTx.GenerationLinks")
}
func (*BaseWriteTx) GenerationSuccessor(string) (domain.GenerationLink, bool, error) {
	panic("storagetest: unimplemented WriteTx.GenerationSuccessor")
}
func (*BaseWriteTx) CreateGenerationIntent(domain.GenerationIntent) error {
	panic("storagetest: unimplemented WriteTx.CreateGenerationIntent")
}
func (*BaseWriteTx) GenerationIntent(string) (domain.GenerationIntent, error) {
	panic("storagetest: unimplemented WriteTx.GenerationIntent")
}
func (*BaseWriteTx) AdmitGeneration(domain.Job) error {
	panic("storagetest: unimplemented WriteTx.AdmitGeneration")
}
func (*BaseWriteTx) PrepareGenerationIntent(domain.GenerationIntent) error {
	panic("storagetest: unimplemented WriteTx.PrepareGenerationIntent")
}
func (*BaseWriteTx) CreateDraft(domain.Draft) error {
	panic("storagetest: unimplemented WriteTx.CreateDraft")
}
func (*BaseWriteTx) Draft(string) (domain.Draft, error) {
	panic("storagetest: unimplemented WriteTx.Draft")
}
func (*BaseWriteTx) Drafts(string, string, int, domain.CredentialScope) ([]domain.Draft, error) {
	panic("storagetest: unimplemented WriteTx.Drafts")
}
func (*BaseWriteTx) DraftHistory(string, int64, int) ([]domain.Draft, error) {
	panic("storagetest: unimplemented WriteTx.DraftHistory")
}
func (*BaseWriteTx) UpdateDraft(domain.Draft, int64) error {
	panic("storagetest: unimplemented WriteTx.UpdateDraft")
}
func (*BaseWriteTx) WorkflowSelection(string) (domain.WorkflowSelection, error) {
	panic("storagetest: unimplemented WriteTx.WorkflowSelection")
}
func (*BaseWriteTx) PutWorkflowSelection(domain.WorkflowSelection, int64) error {
	panic("storagetest: unimplemented WriteTx.PutWorkflowSelection")
}
func (*BaseWriteTx) WorkflowPrincipalByBinding(string) (domain.WorkflowPrincipal, error) {
	panic("storagetest: unimplemented WriteTx.WorkflowPrincipalByBinding")
}
func (*BaseWriteTx) CreateQuestion(domain.Question) error {
	panic("storagetest: unimplemented WriteTx.CreateQuestion")
}
func (*BaseWriteTx) Question(string) (domain.Question, error) {
	panic("storagetest: unimplemented WriteTx.Question")
}
func (*BaseWriteTx) QuestionByJob(string) (domain.Question, error) {
	panic("storagetest: unimplemented WriteTx.QuestionByJob")
}
func (*BaseWriteTx) Questions(owner, version, afterCreated, afterID string, limit int) ([]domain.Question, error) {
	panic("storagetest: unimplemented WriteTx.Questions")
}
func (*BaseWriteTx) AdmitQuestion(domain.Job) error {
	panic("storagetest: unimplemented WriteTx.AdmitQuestion")
}
func (*BaseWriteTx) QuestionCaptureUnavailable(string, []domain.QuestionLimitation) error {
	panic("storagetest: unimplemented WriteTx.QuestionCaptureUnavailable")
}
func (*BaseWriteTx) PrepareQuestionAnswer(string, domain.QuestionAnswer) error {
	panic("storagetest: unimplemented WriteTx.PrepareQuestionAnswer")
}
func (*BaseWriteTx) PutQuestionAnswer(domain.QuestionAnswer) error {
	panic("storagetest: unimplemented WriteTx.PutQuestionAnswer")
}
func (*BaseWriteTx) QuestionAnswer(string) (domain.QuestionAnswer, error) {
	panic("storagetest: unimplemented WriteTx.QuestionAnswer")
}
func (*BaseWriteTx) QuestionAnswerForAttempt(string, string) (domain.QuestionAnswer, error) {
	panic("storagetest: unimplemented WriteTx.QuestionAnswerForAttempt")
}
func (*BaseWriteTx) QuestionAnswers(question, afterCreated, afterID string, limit int) ([]domain.QuestionAnswer, error) {
	panic("storagetest: unimplemented WriteTx.QuestionAnswers")
}
func (*BaseWriteTx) LatestCompletedAnswer(string) (*domain.QuestionAnswer, error) {
	panic("storagetest: unimplemented WriteTx.LatestCompletedAnswer")
}
func (*BaseWriteTx) Verification(string) (domain.CitationVerification, error) {
	panic("storagetest: unimplemented WriteTx.Verification")
}
func (*BaseWriteTx) CopySet(string) (domain.CopySet, error) {
	panic("storagetest: unimplemented WriteTx.CopySet")
}
func (*BaseWriteTx) PutCopySet(domain.CopySet) error {
	panic("storagetest: unimplemented WriteTx.PutCopySet")
}
func (*BaseWriteTx) SetCopySetRetirement(domain.CopySet, string) error {
	panic("storagetest: unimplemented WriteTx.SetCopySetRetirement")
}
func (*BaseWriteTx) DueCommittedBackupRetirements(string, int) ([]domain.CopySet, error) {
	panic("storagetest: unimplemented WriteTx.DueCommittedBackupRetirements")
}
func (*BaseWriteTx) CopySets(string, string, int) ([]domain.CopySet, error) {
	panic("storagetest: unimplemented WriteTx.CopySets")
}
func (*BaseWriteTx) CaptureCopyVersions(string, domain.CopyRequest) error {
	panic("storagetest: unimplemented WriteTx.CaptureCopyVersions")
}
func (*BaseWriteTx) CopyVersions(string, string, int) ([]domain.CopyVersion, error) {
	panic("storagetest: unimplemented WriteTx.CopyVersions")
}
func (*BaseWriteTx) RecoveryHold() (*domain.RecoveryHold, error) {
	panic("storagetest: unimplemented WriteTx.RecoveryHold")
}
func (*BaseWriteTx) ReviewRecovery(string, []string) error {
	panic("storagetest: unimplemented WriteTx.ReviewRecovery")
}
func (*BaseWriteTx) CopyBackupStatus() (domain.BackupStatus, error) {
	panic("storagetest: unimplemented WriteTx.CopyBackupStatus")
}
func (*BaseWriteTx) WallNow() time.Time { panic("storagetest: unimplemented WriteTx.WallNow") }
func (*BaseWriteTx) RecordRetentionConfirmation(domain.RetentionConfirmation) error {
	panic("storagetest: unimplemented WriteTx.RecordRetentionConfirmation")
}
func (*BaseWriteTx) RetentionConfirmation(configRevision int64, ownerID string) (domain.RetentionConfirmation, bool, error) {
	panic("storagetest: unimplemented WriteTx.RetentionConfirmation")
}
func (*BaseWriteTx) ConfirmedRetentionPolicy() (domain.ConfirmedRetentionEvaluation, error) {
	panic("storagetest: unimplemented WriteTx.ConfirmedRetentionPolicy")
}
func (*BaseWriteTx) RetentionState() (domain.RetentionState, error) {
	panic("storagetest: unimplemented WriteTx.RetentionState")
}
func (*BaseWriteTx) SaveRetentionState(domain.RetentionState) error {
	panic("storagetest: unimplemented WriteTx.SaveRetentionState")
}
func (*BaseWriteTx) CreateRetentionRun(domain.Job, domain.RetentionRun) error {
	panic("storagetest: unimplemented WriteTx.CreateRetentionRun")
}
func (*BaseWriteTx) RetentionRun(jobID string) (domain.RetentionRun, error) {
	panic("storagetest: unimplemented WriteTx.RetentionRun")
}
func (*BaseWriteTx) ActiveRetentionRun() (domain.RetentionRun, domain.Job, bool, error) {
	panic("storagetest: unimplemented WriteTx.ActiveRetentionRun")
}
func (*BaseWriteTx) UpdateRetentionRun(domain.RetentionRun) error {
	panic("storagetest: unimplemented WriteTx.UpdateRetentionRun")
}
func (*BaseWriteTx) UpdateRetentionRunCursor(jobID string, cursor []byte) error {
	panic("storagetest: unimplemented WriteTx.UpdateRetentionRunCursor")
}
func (*BaseWriteTx) FinishRetentionRun(jobID string, generation int64, failure string, summary []byte) error {
	panic("storagetest: unimplemented WriteTx.FinishRetentionRun")
}
func (*BaseWriteTx) PauseRetentionRun(jobID string, generation int64, pauseReason string) error {
	panic("storagetest: unimplemented WriteTx.PauseRetentionRun")
}
func (*BaseWriteTx) DisposeClockPausedRetentionRuns(reason string) (int, error) {
	panic("storagetest: unimplemented WriteTx.DisposeClockPausedRetentionRuns")
}
func (*BaseWriteTx) AppendRetentionAudit(domain.RetentionAuditEntry) error {
	panic("storagetest: unimplemented WriteTx.AppendRetentionAudit")
}
func (*BaseWriteTx) RetentionAudit(category, jobID, afterCreatedAt, afterID string, limit int) ([]domain.RetentionAuditEntry, error) {
	panic("storagetest: unimplemented WriteTx.RetentionAudit")
}
func (*BaseWriteTx) TrashPurgeBlocked(documentID string) (bool, string, error) {
	panic("storagetest: unimplemented WriteTx.TrashPurgeBlocked")
}
func (*BaseWriteTx) StartTimedTrashPurge(documentID string, expectedRevision int64, runJobID string, runGeneration int64, configRevision int64, initialCutoff, wallNow time.Time) (domain.PurgeIntent, bool, string, error) {
	panic("storagetest: unimplemented WriteTx.StartTimedTrashPurge")
}
func (*BaseWriteTx) TrimCompletedRetentionRunDetail(cutoff, wallNow time.Time, limit int) ([]string, error) {
	panic("storagetest: unimplemented WriteTx.TrimCompletedRetentionRunDetail")
}
func (*BaseWriteTx) TrimDiagnosticEventsPrefix(cutoff, wallNow time.Time, limit int) (int64, int64, error) {
	panic("storagetest: unimplemented WriteTx.TrimDiagnosticEventsPrefix")
}
func (*BaseWriteTx) TrimRetentionAudit(cutoff, wallNow time.Time, limit int) (int64, error) {
	panic("storagetest: unimplemented WriteTx.TrimRetentionAudit")
}
func (*BaseWriteTx) TrimCockpitRequestAudit(cutoff time.Time, limit int) (int64, error) {
	panic("storagetest: unimplemented WriteTx.TrimCockpitRequestAudit")
}
func (*BaseWriteTx) CountRetentionEligibility(wallNow time.Time, policy domain.RetentionPolicy) (domain.RetentionEligibilityCounts, error) {
	panic("storagetest: unimplemented WriteTx.CountRetentionEligibility")
}
func (*BaseWriteTx) ProbeRetentionDueWork(wallNow time.Time, policy domain.RetentionPolicy, cursor domain.RetentionDueProbeCursor, pageLimit int) (domain.RetentionDueProbeResult, error) {
	panic("storagetest: unimplemented WriteTx.ProbeRetentionDueWork")
}
func (*BaseWriteTx) AuthoringWorksForProtectedTrees() ([]domain.ProtectedTreeDBRow, error) {
	panic("storagetest: unimplemented WriteTx.AuthoringWorksForProtectedTrees")
}
func (*BaseWriteTx) PurgeImpact(string) ([]domain.LifecycleItem, error) {
	panic("storagetest: unimplemented WriteTx.PurgeImpact")
}
func (*BaseWriteTx) StartPurge(domain.LifecyclePlan, domain.LifecycleResult) error {
	panic("storagetest: unimplemented WriteTx.StartPurge")
}
func (*BaseWriteTx) PurgeIntent(string) (domain.PurgeIntent, error) {
	panic("storagetest: unimplemented WriteTx.PurgeIntent")
}
func (*BaseWriteTx) ContinuePurge(string, int64, int64) (domain.Job, error) {
	panic("storagetest: unimplemented WriteTx.ContinuePurge")
}
func (*BaseWriteTx) PurgeStep(string, int64, int) (bool, error) {
	panic("storagetest: unimplemented WriteTx.PurgeStep")
}
func (*BaseWriteTx) PurgeCandidates(string, int) ([]domain.Object, error) {
	panic("storagetest: unimplemented WriteTx.PurgeCandidates")
}
func (*BaseWriteTx) PurgeCandidateDone(string, string) error {
	panic("storagetest: unimplemented WriteTx.PurgeCandidateDone")
}
func (*BaseWriteTx) PausePurge(string, int64, string, string) error {
	panic("storagetest: unimplemented WriteTx.PausePurge")
}
func (*BaseWriteTx) FinishPurge(string, int64) error {
	panic("storagetest: unimplemented WriteTx.FinishPurge")
}
func (*BaseWriteTx) TombstonedVersion(string) (bool, error) {
	panic("storagetest: unimplemented WriteTx.TombstonedVersion")
}
func (*BaseWriteTx) LifecycleDocument(string) (domain.LifecycleDocument, error) {
	panic("storagetest: unimplemented WriteTx.LifecycleDocument")
}
func (*BaseWriteTx) LifecycleImpact(string) ([]domain.LifecycleItem, error) {
	panic("storagetest: unimplemented WriteTx.LifecycleImpact")
}
func (*BaseWriteTx) PutLifecyclePlan(domain.LifecyclePlan, []domain.LifecycleItem) error {
	panic("storagetest: unimplemented WriteTx.PutLifecyclePlan")
}
func (*BaseWriteTx) LifecyclePlan(string) (domain.LifecyclePlan, error) {
	panic("storagetest: unimplemented WriteTx.LifecyclePlan")
}
func (*BaseWriteTx) LifecycleItems(string) ([]domain.LifecycleItem, error) {
	panic("storagetest: unimplemented WriteTx.LifecycleItems")
}
func (*BaseWriteTx) CommitLifecycle(domain.LifecyclePlan, domain.LifecycleResult, string) error {
	panic("storagetest: unimplemented WriteTx.CommitLifecycle")
}
func (*BaseWriteTx) TrashDocuments(string, string, int) ([]domain.TrashItem, error) {
	panic("storagetest: unimplemented WriteTx.TrashDocuments")
}
func (*BaseWriteTx) Review(owner, version string) (domain.Review, error) {
	panic("storagetest: unimplemented WriteTx.Review")
}
func (*BaseWriteTx) SaveReview(domain.Review, domain.ReviewEvent) error {
	panic("storagetest: unimplemented WriteTx.SaveReview")
}
func (*BaseWriteTx) ReviewHistory(owner, version string, after int64, limit int) ([]domain.ReviewEvent, error) {
	panic("storagetest: unimplemented WriteTx.ReviewHistory")
}
func (*BaseWriteTx) ReviewSummary(owner, document string) (domain.ReviewSummary, error) {
	panic("storagetest: unimplemented WriteTx.ReviewSummary")
}
func (*BaseWriteTx) QueryReviewDocuments(owner, project, lifecycle, review, purpose, afterUpdated, afterID string, limit int, refFilter ...string) ([]domain.QueryDocument, error) {
	panic("storagetest: unimplemented WriteTx.QueryReviewDocuments")
}
func (*BaseWriteTx) IncomingEdgeKeys(string, *string, *string, *domain.EdgeKey, int) ([]domain.EdgeKey, error) {
	panic("storagetest: unimplemented WriteTx.IncomingEdgeKeys")
}
func (*BaseWriteTx) OutgoingEdgeKeys(string, string, int) ([]domain.EdgeKey, error) {
	panic("storagetest: unimplemented WriteTx.OutgoingEdgeKeys")
}
func (*BaseWriteTx) CanonicalEdgeKeys(int64, int) ([]domain.EdgeKey, error) {
	panic("storagetest: unimplemented WriteTx.CanonicalEdgeKeys")
}
func (*BaseWriteTx) CanonicalEdgeKey(int64) (domain.EdgeKey, error) {
	panic("storagetest: unimplemented WriteTx.CanonicalEdgeKey")
}
func (*BaseWriteTx) ReferenceIndexDefinition() (string, error) {
	panic("storagetest: unimplemented WriteTx.ReferenceIndexDefinition")
}
func (*BaseWriteTx) HasIndexedEdge(domain.EdgeKey) (bool, error) {
	panic("storagetest: unimplemented WriteTx.HasIndexedEdge")
}
func (*BaseWriteTx) ReindexReferences() error {
	panic("storagetest: unimplemented WriteTx.ReindexReferences")
}
func (*BaseWriteTx) RebuildIndexes(string, string) ([]string, error) {
	panic("storagetest: unimplemented WriteTx.RebuildIndexes")
}
func (*BaseWriteTx) ReferenceLifecycle(string) (domain.ReferenceLifecycle, error) {
	panic("storagetest: unimplemented WriteTx.ReferenceLifecycle")
}
func (*BaseWriteTx) ClearReferenceData(string, int) (bool, error) {
	panic("storagetest: unimplemented WriteTx.ClearReferenceData")
}
func (*BaseWriteTx) EnqueueReferences(string, int64) (string, error) {
	panic("storagetest: unimplemented WriteTx.EnqueueReferences")
}
func (*BaseWriteTx) ReferenceSearchTerminal(string) (bool, error) {
	panic("storagetest: unimplemented WriteTx.ReferenceSearchTerminal")
}
func (*BaseWriteTx) ReferenceFence(string, int64) (domain.DerivedWork, error) {
	panic("storagetest: unimplemented WriteTx.ReferenceFence")
}
func (*BaseWriteTx) SuspendReferences(string, int64) error {
	panic("storagetest: unimplemented WriteTx.SuspendReferences")
}
func (*BaseWriteTx) ResumeReferences(string, int64) error {
	panic("storagetest: unimplemented WriteTx.ResumeReferences")
}
func (*BaseWriteTx) CompleteReferences(string) error {
	panic("storagetest: unimplemented WriteTx.CompleteReferences")
}
func (*BaseWriteTx) FailReferences(string) error {
	panic("storagetest: unimplemented WriteTx.FailReferences")
}
func (*BaseWriteTx) ReferenceProgress(string, string, string, int64, int64) error {
	panic("storagetest: unimplemented WriteTx.ReferenceProgress")
}
func (*BaseWriteTx) ReferenceAnchor(string, string, string) (domain.ReferenceAnchor, error) {
	panic("storagetest: unimplemented WriteTx.ReferenceAnchor")
}
func (*BaseWriteTx) PutReferenceMaterialization(domain.ReferenceMaterialization) error {
	panic("storagetest: unimplemented WriteTx.PutReferenceMaterialization")
}
func (*BaseWriteTx) ReferenceMaterialization(string) (domain.ReferenceMaterialization, error) {
	panic("storagetest: unimplemented WriteTx.ReferenceMaterialization")
}
func (*BaseWriteTx) PutAuthoredReference(storage.PreparedReference) error {
	panic("storagetest: unimplemented WriteTx.PutAuthoredReference")
}
func (*BaseWriteTx) AuthoredReference(string, string) (domain.AuthoredReference, error) {
	panic("storagetest: unimplemented WriteTx.AuthoredReference")
}
func (*BaseWriteTx) AuthoredReferences(string, string, int) ([]domain.AuthoredReference, error) {
	panic("storagetest: unimplemented WriteTx.AuthoredReferences")
}
func (*BaseWriteTx) IncomingReferences(string, string, string, int) ([]domain.AuthoredReference, error) {
	panic("storagetest: unimplemented WriteTx.IncomingReferences")
}
func (*BaseWriteTx) PutAuthoredEdge(domain.AuthoredEdge) error {
	panic("storagetest: unimplemented WriteTx.PutAuthoredEdge")
}
func (*BaseWriteTx) AuthoredEdge(string, string) (domain.AuthoredEdge, error) {
	panic("storagetest: unimplemented WriteTx.AuthoredEdge")
}
func (*BaseWriteTx) SearchCorpus(domain.SearchSelection) ([]domain.SearchVersionState, error) {
	panic("storagetest: unimplemented WriteTx.SearchCorpus")
}
func (*BaseWriteTx) SearchHighWater() (int64, error) {
	panic("storagetest: unimplemented WriteTx.SearchHighWater")
}
func (*BaseWriteTx) SearchSnapshotSlice(domain.SearchSelection, string, int64) (domain.SearchSnapshotSlice, error) {
	panic("storagetest: unimplemented WriteTx.SearchSnapshotSlice")
}
func (*BaseWriteTx) SearchReadStamp(domain.SearchSelection) (string, error) {
	panic("storagetest: unimplemented WriteTx.SearchReadStamp")
}
func (*BaseWriteTx) SearchAuthorityStamp(domain.Session) (string, error) {
	panic("storagetest: unimplemented WriteTx.SearchAuthorityStamp")
}
func (*BaseWriteTx) SearchCandidates(domain.SearchSelection, string, int64, int64) (domain.SearchSlice, error) {
	panic("storagetest: unimplemented WriteTx.SearchCandidates")
}
func (*BaseWriteTx) SearchAuditUnits(string, *domain.SearchUnit, int) ([]domain.SearchUnit, error) {
	panic("storagetest: unimplemented WriteTx.SearchAuditUnits")
}
func (*BaseWriteTx) SearchAuditUnit(domain.SearchUnit) (domain.SearchUnit, error) {
	panic("storagetest: unimplemented WriteTx.SearchAuditUnit")
}
func (*BaseWriteTx) SearchAuditChunks(int64, string, int, int) ([]int, error) {
	panic("storagetest: unimplemented WriteTx.SearchAuditChunks")
}
func (*BaseWriteTx) SearchAuditChunk(int64, string, int) (bool, error) {
	panic("storagetest: unimplemented WriteTx.SearchAuditChunk")
}
func (*BaseWriteTx) SearchAuditAnchors(string, string, string, int) ([]domain.PageAnchor, error) {
	panic("storagetest: unimplemented WriteTx.SearchAuditAnchors")
}
func (*BaseWriteTx) EnqueueSearch(string, int64) (string, error) {
	panic("storagetest: unimplemented WriteTx.EnqueueSearch")
}
func (*BaseWriteTx) SearchVersions(string, int) ([]string, error) {
	panic("storagetest: unimplemented WriteTx.SearchVersions")
}
func (*BaseWriteTx) SuspendSearch(string, int64) error {
	panic("storagetest: unimplemented WriteTx.SuspendSearch")
}
func (*BaseWriteTx) ResumeSearch(string, int64, bool) error {
	panic("storagetest: unimplemented WriteTx.ResumeSearch")
}
func (*BaseWriteTx) SearchFence(string, int64) (domain.DerivedWork, error) {
	panic("storagetest: unimplemented WriteTx.SearchFence")
}
func (*BaseWriteTx) SearchInventory(string, string, string, int) ([]domain.SearchInventoryItem, error) {
	panic("storagetest: unimplemented WriteTx.SearchInventory")
}
func (*BaseWriteTx) NextSearchPage(string) (domain.SearchUnit, error) {
	panic("storagetest: unimplemented WriteTx.NextSearchPage")
}
func (*BaseWriteTx) SearchRegionUnit(string, string, string) (domain.SearchUnit, error) {
	panic("storagetest: unimplemented WriteTx.SearchRegionUnit")
}
func (*BaseWriteTx) ClearSearchData(string, string, int) (bool, error) {
	panic("storagetest: unimplemented WriteTx.ClearSearchData")
}
func (*BaseWriteTx) DeleteDerivedVersion(string, int) (bool, error) {
	panic("storagetest: unimplemented WriteTx.DeleteDerivedVersion")
}
func (*BaseWriteTx) SearchProgress(string, string) error {
	panic("storagetest: unimplemented WriteTx.SearchProgress")
}
func (*BaseWriteTx) SearchIndexUpdated(string) error {
	panic("storagetest: unimplemented WriteTx.SearchIndexUpdated")
}
func (*BaseWriteTx) CompleteSearchPage(int64) error {
	panic("storagetest: unimplemented WriteTx.CompleteSearchPage")
}
func (*BaseWriteTx) FailSearch(string, string) error {
	panic("storagetest: unimplemented WriteTx.FailSearch")
}
func (*BaseWriteTx) FailSearchPage(string, int64, int64, string) error {
	panic("storagetest: unimplemented WriteTx.FailSearchPage")
}
func (*BaseWriteTx) PutDerivedWork(domain.DerivedWork) error {
	panic("storagetest: unimplemented WriteTx.PutDerivedWork")
}
func (*BaseWriteTx) DerivedWork(string) (domain.DerivedWork, error) {
	panic("storagetest: unimplemented WriteTx.DerivedWork")
}
func (*BaseWriteTx) PutSearchIndex(domain.SearchIndex) error {
	panic("storagetest: unimplemented WriteTx.PutSearchIndex")
}
func (*BaseWriteTx) SearchIndex(string) (domain.SearchIndex, error) {
	panic("storagetest: unimplemented WriteTx.SearchIndex")
}
func (*BaseWriteTx) PutSearchUnit(domain.SearchUnit) (int64, error) {
	panic("storagetest: unimplemented WriteTx.PutSearchUnit")
}
func (*BaseWriteTx) SearchUnit(int64) (domain.SearchUnit, error) {
	panic("storagetest: unimplemented WriteTx.SearchUnit")
}
func (*BaseWriteTx) PutSearchChunk(domain.SearchChunk) error {
	panic("storagetest: unimplemented WriteTx.PutSearchChunk")
}
func (*BaseWriteTx) MergeSearch(int, int) error {
	panic("storagetest: unimplemented WriteTx.MergeSearch")
}
func (*BaseWriteTx) PutPageAnchor(domain.PageAnchor) error {
	panic("storagetest: unimplemented WriteTx.PutPageAnchor")
}
func (*BaseWriteTx) PageAnchor(string, string, string) (domain.PageAnchor, error) {
	panic("storagetest: unimplemented WriteTx.PageAnchor")
}
func (*BaseWriteTx) MaintenanceAttempts(scan string) (map[string]string, error) {
	panic("storagetest: unimplemented WriteTx.MaintenanceAttempts")
}
func (*BaseWriteTx) MaintenanceAssessmentUnits(scan, version string) ([]domain.AssessmentUnit, error) {
	panic("storagetest: unimplemented WriteTx.MaintenanceAssessmentUnits")
}
func (*BaseWriteTx) MaintenanceAssessmentUnitsByVersion(scan string) (map[string][]domain.AssessmentUnit, error) {
	panic("storagetest: unimplemented WriteTx.MaintenanceAssessmentUnitsByVersion")
}
func (*BaseWriteTx) QueryProject(id string) (domain.QueryProject, error) {
	panic("storagetest: unimplemented WriteTx.QueryProject")
}
func (*BaseWriteTx) QueryDocument(id string) (domain.QueryDocument, error) {
	panic("storagetest: unimplemented WriteTx.QueryDocument")
}
func (*BaseWriteTx) QueryDocumentMetadata(scope domain.CredentialScope, document string) (domain.Version, error) {
	panic("storagetest: unimplemented WriteTx.QueryDocumentMetadata")
}
func (*BaseWriteTx) QueryProjects(scope domain.CredentialScope, afterUpdated, afterID string, limit int) ([]domain.QueryProject, error) {
	panic("storagetest: unimplemented WriteTx.QueryProjects")
}
func (*BaseWriteTx) QueryDocuments(scope domain.CredentialScope, project, lifecycle, purpose, afterUpdated, afterID string, limit int, refFilter ...string) ([]domain.QueryDocument, error) {
	panic("storagetest: unimplemented WriteTx.QueryDocuments")
}
func (*BaseWriteTx) QueryVersions(scope domain.CredentialScope, document string, afterSequence int64, limit int) ([]domain.Version, error) {
	panic("storagetest: unimplemented WriteTx.QueryVersions")
}
func (*BaseWriteTx) QueryEntry(contentSet, path string) (domain.Entry, error) {
	panic("storagetest: unimplemented WriteTx.QueryEntry")
}
func (*BaseWriteTx) QueryEntries(contentSet, after, directory, kind string, limit int) ([]domain.Entry, error) {
	panic("storagetest: unimplemented WriteTx.QueryEntries")
}
func (*BaseWriteTx) QuerySource(version, id string) (domain.Source, error) {
	panic("storagetest: unimplemented WriteTx.QuerySource")
}
func (*BaseWriteTx) QueryEvidence(version, id string) (domain.Evidence, error) {
	panic("storagetest: unimplemented WriteTx.QueryEvidence")
}
func (*BaseWriteTx) AuthorizedUploads(string, string, string, bool, int, domain.CredentialScope) ([]domain.Upload, error) {
	panic("storagetest: unimplemented WriteTx.AuthorizedUploads")
}
func (*BaseWriteTx) WorkflowPrincipal(string) (domain.WorkflowPrincipal, error) {
	panic("storagetest: unimplemented WriteTx.WorkflowPrincipal")
}
func (*BaseWriteTx) PutWorkflowPrincipal(domain.WorkflowPrincipal) error {
	panic("storagetest: unimplemented WriteTx.PutWorkflowPrincipal")
}
func (*BaseWriteTx) ScopedCredential(string) (domain.ScopedCredential, error) {
	panic("storagetest: unimplemented WriteTx.ScopedCredential")
}
func (*BaseWriteTx) ScopedCredentialByHash(string) (domain.ScopedCredential, error) {
	panic("storagetest: unimplemented WriteTx.ScopedCredentialByHash")
}
func (*BaseWriteTx) PutScopedCredential(domain.ScopedCredential) error {
	panic("storagetest: unimplemented WriteTx.PutScopedCredential")
}
func (*BaseWriteTx) StagingSummary() (domain.StagingSummary, error) {
	panic("storagetest: unimplemented WriteTx.StagingSummary")
}
func (*BaseWriteTx) Configuration() (domain.Configuration, error) {
	panic("storagetest: unimplemented WriteTx.Configuration")
}
func (*BaseWriteTx) ConfigurationPlan(string) (domain.ConfigurationPlan, error) {
	panic("storagetest: unimplemented WriteTx.ConfigurationPlan")
}
func (*BaseWriteTx) PutConfigurationPlan(domain.ConfigurationPlan) error {
	panic("storagetest: unimplemented WriteTx.PutConfigurationPlan")
}
func (*BaseWriteTx) ApplyProjectConfiguration(string, string, string, bool, int64) error {
	panic("storagetest: unimplemented WriteTx.ApplyProjectConfiguration")
}
func (*BaseWriteTx) WorkJobs(int) ([]domain.Job, error) {
	panic("storagetest: unimplemented WriteTx.WorkJobs")
}
func (*BaseWriteTx) StageEntry(domain.Entry) error {
	panic("storagetest: unimplemented WriteTx.StageEntry")
}
func (*BaseWriteTx) DraftTarget(string) (domain.DraftTarget, error) {
	panic("storagetest: unimplemented WriteTx.DraftTarget")
}
func (*BaseWriteTx) AnnotationTarget(string) (domain.AnnotationTarget, error) {
	panic("storagetest: unimplemented WriteTx.AnnotationTarget")
}
func (*BaseWriteTx) Page(string, string) (domain.Page, error) {
	panic("storagetest: unimplemented WriteTx.Page")
}
func (*BaseWriteTx) Library() (domain.Library, error) {
	panic("storagetest: unimplemented WriteTx.Library")
}
func (*BaseWriteTx) Upload(string) (domain.Upload, error) {
	panic("storagetest: unimplemented WriteTx.Upload")
}
func (*BaseWriteTx) Uploads(string, string, bool, int) ([]domain.Upload, error) {
	panic("storagetest: unimplemented WriteTx.Uploads")
}
func (*BaseWriteTx) UploadEntries(string, string, int) ([]domain.UploadEntry, error) {
	panic("storagetest: unimplemented WriteTx.UploadEntries")
}
func (*BaseWriteTx) Ranges(string, string, int64, int) ([]domain.UploadRange, error) {
	panic("storagetest: unimplemented WriteTx.Ranges")
}
func (*BaseWriteTx) UploadPins(string, string, int) ([]domain.Pin, error) {
	panic("storagetest: unimplemented WriteTx.UploadPins")
}
func (*BaseWriteTx) UploadStats(string) (domain.UploadStats, error) {
	panic("storagetest: unimplemented WriteTx.UploadStats")
}
func (*BaseWriteTx) PutUploadEntry(domain.UploadEntry) error {
	panic("storagetest: unimplemented WriteTx.PutUploadEntry")
}
func (*BaseWriteTx) TransferDigest(string) (string, error) {
	panic("storagetest: unimplemented WriteTx.TransferDigest")
}
func (*BaseWriteTx) UploadComplete(string) error {
	panic("storagetest: unimplemented WriteTx.UploadComplete")
}
func (*BaseWriteTx) TouchUpload(string, string) error {
	panic("storagetest: unimplemented WriteTx.TouchUpload")
}
func (*BaseWriteTx) SetSealOperation(string, string) error {
	panic("storagetest: unimplemented WriteTx.SetSealOperation")
}
func (*BaseWriteTx) ContentSet(string) (string, bool, error) {
	panic("storagetest: unimplemented WriteTx.ContentSet")
}
func (*BaseWriteTx) Entries(string, string, int) ([]domain.Entry, error) {
	panic("storagetest: unimplemented WriteTx.Entries")
}
func (*BaseWriteTx) SealContentSetDigest(string, string) error {
	panic("storagetest: unimplemented WriteTx.SealContentSetDigest")
}
func (*BaseWriteTx) PutUploadObject(string, string) error {
	panic("storagetest: unimplemented WriteTx.PutUploadObject")
}
func (*BaseWriteTx) PutImportIntent(domain.ImportIntent) error {
	panic("storagetest: unimplemented WriteTx.PutImportIntent")
}
func (*BaseWriteTx) FinalizeImport(domain.ImportIntent, domain.Version) error {
	panic("storagetest: unimplemented WriteTx.FinalizeImport")
}
func (*BaseWriteTx) DiscardContentSet(string) error {
	panic("storagetest: unimplemented WriteTx.DiscardContentSet")
}
func (*BaseWriteTx) PinContentSet(string, string) error {
	panic("storagetest: unimplemented WriteTx.PinContentSet")
}
func (*BaseWriteTx) ReleaseOwnerPins(string, string) error {
	panic("storagetest: unimplemented WriteTx.ReleaseOwnerPins")
}
func (*BaseWriteTx) ImportIntent(string) (domain.ImportIntent, error) {
	panic("storagetest: unimplemented WriteTx.ImportIntent")
}
func (*BaseWriteTx) SetJobResult(string, []byte) error {
	panic("storagetest: unimplemented WriteTx.SetJobResult")
}
func (*BaseWriteTx) ConfigureJobScope(domain.Job) error {
	panic("storagetest: unimplemented WriteTx.ConfigureJobScope")
}
func (*BaseWriteTx) ReclaimAbandonedUpload(string) error {
	panic("storagetest: unimplemented WriteTx.ReclaimAbandonedUpload")
}
func (*BaseWriteTx) CreateMetadataIndex(domain.MetadataIndex) error {
	panic("storagetest: unimplemented WriteTx.CreateMetadataIndex")
}
func (*BaseWriteTx) MetadataIndex(string) (domain.MetadataIndex, error) {
	panic("storagetest: unimplemented WriteTx.MetadataIndex")
}
func (*BaseWriteTx) CompleteMetadataIndex(string) error {
	panic("storagetest: unimplemented WriteTx.CompleteMetadataIndex")
}
func (*BaseWriteTx) ReleaseMetadataPreparation(string) error {
	panic("storagetest: unimplemented WriteTx.ReleaseMetadataPreparation")
}
func (*BaseWriteTx) LinkMetadataIndex(string, string) error {
	panic("storagetest: unimplemented WriteTx.LinkMetadataIndex")
}
func (*BaseWriteTx) PutImportMetadata(string, string, string, []byte) error {
	panic("storagetest: unimplemented WriteTx.PutImportMetadata")
}
func (*BaseWriteTx) ImportMetadata(string, string, string, int) ([]domain.Resource, error) {
	panic("storagetest: unimplemented WriteTx.ImportMetadata")
}
func (*BaseWriteTx) ValidateImportMetadata(string, string) (string, error) {
	panic("storagetest: unimplemented WriteTx.ValidateImportMetadata")
}
func (*BaseWriteTx) PublishedVersion(string) (domain.Version, error) {
	panic("storagetest: unimplemented WriteTx.PublishedVersion")
}
func (*BaseWriteTx) Receipt(domain.OperationKey) (domain.Receipt, error) {
	panic("storagetest: unimplemented WriteTx.Receipt")
}
func (*BaseWriteTx) Events(string, int64, int) ([]domain.Event, error) {
	panic("storagetest: unimplemented WriteTx.Events")
}
func (*BaseWriteTx) EventHead() (string, int64, error) {
	panic("storagetest: unimplemented WriteTx.EventHead")
}
func (*BaseWriteTx) Document(string) (domain.Document, error) {
	panic("storagetest: unimplemented WriteTx.Document")
}
func (*BaseWriteTx) Version(string) (domain.Version, error) {
	panic("storagetest: unimplemented WriteTx.Version")
}
func (*BaseWriteTx) AuthState() (domain.AuthState, error) {
	panic("storagetest: unimplemented WriteTx.AuthState")
}
func (*BaseWriteTx) SessionByHash(string) (domain.Session, error) {
	panic("storagetest: unimplemented WriteTx.SessionByHash")
}
func (*BaseWriteTx) SessionByID(string) (domain.Session, error) {
	panic("storagetest: unimplemented WriteTx.SessionByID")
}
func (*BaseWriteTx) Sessions() ([]domain.Session, error) {
	panic("storagetest: unimplemented WriteTx.Sessions")
}
func (*BaseWriteTx) PutSession(domain.Session) error {
	panic("storagetest: unimplemented WriteTx.PutSession")
}
func (*BaseWriteTx) Pairing(string) (domain.Pairing, error) {
	panic("storagetest: unimplemented WriteTx.Pairing")
}
func (*BaseWriteTx) Pairings(bool) ([]domain.Pairing, error) {
	panic("storagetest: unimplemented WriteTx.Pairings")
}
func (*BaseWriteTx) PairingStats(string, int64, string) (int, int, error) {
	panic("storagetest: unimplemented WriteTx.PairingStats")
}
func (*BaseWriteTx) PutPairing(domain.Pairing) error {
	panic("storagetest: unimplemented WriteTx.PutPairing")
}
func (*BaseWriteTx) AuthAudit(string, string, string) error {
	panic("storagetest: unimplemented WriteTx.AuthAudit")
}
func (*BaseWriteTx) Job(string) (domain.Job, error) { panic("storagetest: unimplemented WriteTx.Job") }
func (*BaseWriteTx) JobRow(string) (domain.Job, error) {
	panic("storagetest: unimplemented WriteTx.JobRow")
}
func (*BaseWriteTx) Jobs() ([]domain.Job, error) { panic("storagetest: unimplemented WriteTx.Jobs") }
func (*BaseWriteTx) Scope(string) (domain.ScopeState, error) {
	panic("storagetest: unimplemented WriteTx.Scope")
}
func (*BaseWriteTx) ReserveOperation(domain.Request, func() ([]byte, error)) (domain.Receipt, bool, error) {
	panic("storagetest: unimplemented WriteTx.ReserveOperation")
}
func (*BaseWriteTx) CompleteOperation(domain.OperationKey, domain.Response) error {
	panic("storagetest: unimplemented WriteTx.CompleteOperation")
}
func (*BaseWriteTx) ReconcileOperation(domain.OperationKey) error {
	panic("storagetest: unimplemented WriteTx.ReconcileOperation")
}
func (*BaseWriteTx) MutateResource(domain.Resource, int64, string) (domain.Resource, error) {
	panic("storagetest: unimplemented WriteTx.MutateResource")
}
func (*BaseWriteTx) CreateProject(domain.Project) error {
	panic("storagetest: unimplemented WriteTx.CreateProject")
}
func (*BaseWriteTx) CreateDocument(domain.Document) error {
	panic("storagetest: unimplemented WriteTx.CreateDocument")
}
func (*BaseWriteTx) CreateContentSet(string, string) error {
	panic("storagetest: unimplemented WriteTx.CreateContentSet")
}
func (*BaseWriteTx) SealContentSet(string) error {
	panic("storagetest: unimplemented WriteTx.SealContentSet")
}
func (*BaseWriteTx) PutEntry(domain.Entry) error {
	panic("storagetest: unimplemented WriteTx.PutEntry")
}
func (*BaseWriteTx) PutVersion(domain.Version) error {
	panic("storagetest: unimplemented WriteTx.PutVersion")
}
func (*BaseWriteTx) PutPage(domain.Page) error { panic("storagetest: unimplemented WriteTx.PutPage") }
func (*BaseWriteTx) PutRegion(domain.Region) error {
	panic("storagetest: unimplemented WriteTx.PutRegion")
}
func (*BaseWriteTx) PutSource(domain.Source) error {
	panic("storagetest: unimplemented WriteTx.PutSource")
}
func (*BaseWriteTx) PutEvidence(domain.Evidence) error {
	panic("storagetest: unimplemented WriteTx.PutEvidence")
}
func (*BaseWriteTx) LinkRegionEvidence(string, string, string, string) error {
	panic("storagetest: unimplemented WriteTx.LinkRegionEvidence")
}
func (*BaseWriteTx) SetConfiguration(domain.Configuration, int64) error {
	panic("storagetest: unimplemented WriteTx.SetConfiguration")
}
func (*BaseWriteTx) PublishVersion(string, int64) error {
	panic("storagetest: unimplemented WriteTx.PublishVersion")
}
func (*BaseWriteTx) Object(string) (domain.Object, error) {
	panic("storagetest: unimplemented WriteTx.Object")
}
func (*BaseWriteTx) PutDurableObject(domain.Object) error {
	panic("storagetest: unimplemented WriteTx.PutDurableObject")
}
func (*BaseWriteTx) AcquirePin(domain.Pin) error {
	panic("storagetest: unimplemented WriteTx.AcquirePin")
}
func (*BaseWriteTx) ReleasePin(string) error { panic("storagetest: unimplemented WriteTx.ReleasePin") }
func (*BaseWriteTx) Adopt(domain.Reference, string) error {
	panic("storagetest: unimplemented WriteTx.Adopt")
}
func (*BaseWriteTx) AdoptUploadObject(string, string, []byte, domain.Reference, string) error {
	panic("storagetest: unimplemented WriteTx.AdoptUploadObject")
}
func (*BaseWriteTx) ReserveGC(string, string) (domain.GCReservation, error) {
	panic("storagetest: unimplemented WriteTx.ReserveGC")
}
func (*BaseWriteTx) FinishGC(domain.GCReservation) error {
	panic("storagetest: unimplemented WriteTx.FinishGC")
}
func (*BaseWriteTx) CreateJob(domain.Job) error {
	panic("storagetest: unimplemented WriteTx.CreateJob")
}
func (*BaseWriteTx) ClaimJob(string) (domain.Job, error) {
	panic("storagetest: unimplemented WriteTx.ClaimJob")
}
func (*BaseWriteTx) CancelJob(string) (domain.Job, error) {
	panic("storagetest: unimplemented WriteTx.CancelJob")
}
func (*BaseWriteTx) ConfirmStop(string, int64) error {
	panic("storagetest: unimplemented WriteTx.ConfirmStop")
}
func (*BaseWriteTx) ReconcileJob(string) error {
	panic("storagetest: unimplemented WriteTx.ReconcileJob")
}
func (*BaseWriteTx) RetryJob(string, string) (domain.Job, error) {
	panic("storagetest: unimplemented WriteTx.RetryJob")
}
func (*BaseWriteTx) FinishJob(string, int64, string, func(storage.WriteTx) error) error {
	panic("storagetest: unimplemented WriteTx.FinishJob")
}
func (*BaseWriteTx) CreateUpload(domain.Upload) error {
	panic("storagetest: unimplemented WriteTx.CreateUpload")
}
func (*BaseWriteTx) RecordRange(domain.UploadRange, int64, string) (domain.Checkpoint, error) {
	panic("storagetest: unimplemented WriteTx.RecordRange")
}
func (*BaseWriteTx) CompleteCheckpoint(string, int64, string) (domain.Checkpoint, error) {
	panic("storagetest: unimplemented WriteTx.CompleteCheckpoint")
}
func (*BaseWriteTx) CompleteUpload(string, domain.Checkpoint, string) (domain.Response, error) {
	panic("storagetest: unimplemented WriteTx.CompleteUpload")
}
func (*BaseWriteTx) FinishSeal(string, int64, string) error {
	panic("storagetest: unimplemented WriteTx.FinishSeal")
}
func (*BaseWriteTx) AbandonUpload(string) error {
	panic("storagetest: unimplemented WriteTx.AbandonUpload")
}
func (*BaseWriteTx) ResourceRow(kind, id string) (domain.Resource, error) {
	panic("storagetest: unimplemented WriteTx.ResourceRow")
}
func (*BaseWriteTx) PutContext(domain.ContextRecord) error {
	panic("storagetest: unimplemented WriteTx.PutContext")
}
func (*BaseWriteTx) Context(string) (domain.ContextRecord, error) {
	panic("storagetest: unimplemented WriteTx.Context")
}
func (*BaseWriteTx) Annotation(string) (domain.Annotation, error) {
	panic("storagetest: unimplemented WriteTx.Annotation")
}
func (*BaseWriteTx) AnnotationRevision(string, int64) (domain.Annotation, error) {
	panic("storagetest: unimplemented WriteTx.AnnotationRevision")
}
func (*BaseWriteTx) Annotations(owner, version, after string, limit int) ([]domain.Annotation, error) {
	panic("storagetest: unimplemented WriteTx.Annotations")
}
func (*BaseWriteTx) AnnotationHistory(id string, after int64, limit int) ([]domain.Annotation, error) {
	panic("storagetest: unimplemented WriteTx.AnnotationHistory")
}
func (*BaseWriteTx) SaveAnnotation(domain.Annotation) error {
	panic("storagetest: unimplemented WriteTx.SaveAnnotation")
}
func (*BaseWriteTx) Revisit(owner, document string) (domain.Revisit, error) {
	panic("storagetest: unimplemented WriteTx.Revisit")
}
func (*BaseWriteTx) SaveRevisit(domain.Revisit, string, string) error {
	panic("storagetest: unimplemented WriteTx.SaveRevisit")
}
func (*BaseWriteTx) QueryRevisitDocuments(owner, project, lifecycle, review, flag, purpose, afterUpdated, afterID string, limit int, refFilter ...string) ([]domain.QueryDocument, error) {
	panic("storagetest: unimplemented WriteTx.QueryRevisitDocuments")
}
func (*BaseWriteTx) PutTargetSet(domain.TargetSet) error {
	panic("storagetest: unimplemented WriteTx.PutTargetSet")
}
func (*BaseWriteTx) PutCapturedRead(domain.CapturedRead) error {
	panic("storagetest: unimplemented WriteTx.PutCapturedRead")
}
func (*BaseWriteTx) CapturedRead(string) (domain.CapturedRead, error) {
	panic("storagetest: unimplemented WriteTx.CapturedRead")
}
func (*BaseWriteTx) PutVerification(domain.CitationVerification) error {
	panic("storagetest: unimplemented WriteTx.PutVerification")
}
func (*BaseWriteTx) PutCheckIntent(domain.CheckIntent) error {
	panic("storagetest: unimplemented WriteTx.PutCheckIntent")
}
func (*BaseWriteTx) CheckIntent(string) (domain.CheckIntent, error) {
	panic("storagetest: unimplemented WriteTx.CheckIntent")
}
func (*BaseWriteTx) CheckIntentByOperation(principalID, operationID string) (domain.CheckIntent, error) {
	panic("storagetest: unimplemented WriteTx.CheckIntentByOperation")
}
func (*BaseWriteTx) OpenCheckIntents() ([]domain.CheckIntent, error) {
	panic("storagetest: unimplemented WriteTx.OpenCheckIntents")
}
func (*BaseWriteTx) ResolveCheckIntent(id, state, reason, resolvedAt string) error {
	panic("storagetest: unimplemented WriteTx.ResolveCheckIntent")
}
func (*BaseWriteTx) ReleaseCheckIntentPins(intentID string) error {
	panic("storagetest: unimplemented WriteTx.ReleaseCheckIntentPins")
}
func (*BaseWriteTx) CleanupCheckIntentPins() error {
	panic("storagetest: unimplemented WriteTx.CleanupCheckIntentPins")
}
func (*BaseWriteTx) TestTrashDocument(id string) error {
	panic("storagetest: unimplemented WriteTx.TestTrashDocument")
}
func (*BaseWriteTx) TestReplaceEvidence(version, evidence string, metadata []byte) error {
	panic("storagetest: unimplemented WriteTx.TestReplaceEvidence")
}
func (*BaseWriteTx) TestReopenIntent(operationID, principalID string) error {
	panic("storagetest: unimplemented WriteTx.TestReopenIntent")
}
func (*BaseWriteTx) TestReopenResolveFail(operationID string) error {
	panic("storagetest: unimplemented WriteTx.TestReopenResolveFail")
}
func (*BaseWriteTx) VerificationByOperation(principalID, operationID string) (domain.CitationVerification, bool, error) {
	panic("storagetest: unimplemented WriteTx.VerificationByOperation")
}
func (*BaseWriteTx) Verifications(versionID, evidenceID, afterCheckedAt, afterID string, limit int) ([]domain.CitationVerification, error) {
	panic("storagetest: unimplemented WriteTx.Verifications")
}
func (*BaseWriteTx) LatestVerification(versionID, evidenceID string) (domain.CitationVerification, error) {
	panic("storagetest: unimplemented WriteTx.LatestVerification")
}
func (*BaseWriteTx) LatestEvidenceObservation(versionID, sourceID string) (domain.SourceObservation, error) {
	panic("storagetest: unimplemented WriteTx.LatestEvidenceObservation")
}
func (*BaseWriteTx) SourceCaptures(projectID string) ([]domain.TargetSet, error) {
	panic("storagetest: unimplemented WriteTx.SourceCaptures")
}
func (*BaseWriteTx) RegisterProject(domain.Project) error {
	panic("storagetest: unimplemented WriteTx.RegisterProject")
}
func (*BaseWriteTx) PutObservationRun(domain.ObservationRun) error {
	panic("storagetest: unimplemented WriteTx.PutObservationRun")
}
func (*BaseWriteTx) PutSourceObservation(domain.SourceObservation) error {
	panic("storagetest: unimplemented WriteTx.PutSourceObservation")
}
func (*BaseWriteTx) PutReassessmentTrigger(domain.ReassessmentTrigger) error {
	panic("storagetest: unimplemented WriteTx.PutReassessmentTrigger")
}
func (*BaseWriteTx) PutCoverageSet(domain.CoverageSet) error {
	panic("storagetest: unimplemented WriteTx.PutCoverageSet")
}
func (*BaseWriteTx) PutRequiredUnit(domain.RequiredUnit) error {
	panic("storagetest: unimplemented WriteTx.PutRequiredUnit")
}
func (*BaseWriteTx) ObservationRunsByVersion(versionID string) ([]domain.ObservationRun, error) {
	panic("storagetest: unimplemented WriteTx.ObservationRunsByVersion")
}
func (*BaseWriteTx) ObservationRunByID(runID string) (domain.ObservationRun, error) {
	panic("storagetest: unimplemented WriteTx.ObservationRunByID")
}
func (*BaseWriteTx) ObservationRunByTargetSet(targetSetID string) (domain.ObservationRun, bool, error) {
	panic("storagetest: unimplemented WriteTx.ObservationRunByTargetSet")
}
func (*BaseWriteTx) ObservationsByRun(runID string) ([]domain.SourceObservation, error) {
	panic("storagetest: unimplemented WriteTx.ObservationsByRun")
}
func (*BaseWriteTx) ObservationsByOperation(principalID, operationID string) ([]domain.SourceObservation, error) {
	panic("storagetest: unimplemented WriteTx.ObservationsByOperation")
}
func (*BaseWriteTx) ObservationRunForOperation(principalID, operationID string) (domain.ObservationRun, bool, error) {
	panic("storagetest: unimplemented WriteTx.ObservationRunForOperation")
}
func (*BaseWriteTx) TriggersByTargetSet(versionID, targetSetID string) ([]domain.ReassessmentTrigger, error) {
	panic("storagetest: unimplemented WriteTx.TriggersByTargetSet")
}
func (*BaseWriteTx) CoverageSetByRun(runID string) (domain.CoverageSet, error) {
	panic("storagetest: unimplemented WriteTx.CoverageSetByRun")
}
func (*BaseWriteTx) CoverageSetByID(id string) (domain.CoverageSet, error) {
	panic("storagetest: unimplemented WriteTx.CoverageSetByID")
}
func (*BaseWriteTx) RequiredUnits(coverageSetID, afterKind, afterPage, afterRegion string, limit int) ([]domain.RequiredUnit, error) {
	panic("storagetest: unimplemented WriteTx.RequiredUnits")
}
func (*BaseWriteTx) TargetSetByID(id string) (domain.TargetSet, error) {
	panic("storagetest: unimplemented WriteTx.TargetSetByID")
}
func (*BaseWriteTx) VersionCapture(versionID, targetSetID string) (domain.TargetSet, error) {
	panic("storagetest: unimplemented WriteTx.VersionCapture")
}
func (*BaseWriteTx) VerificationCaptures(versionID, projectID string) ([]domain.TargetSet, error) {
	panic("storagetest: unimplemented WriteTx.VerificationCaptures")
}
func (*BaseWriteTx) VersionSources(versionID string) ([]domain.Source, error) {
	panic("storagetest: unimplemented WriteTx.VersionSources")
}
func (*BaseWriteTx) VersionEvidence(versionID string) ([]domain.Evidence, error) {
	panic("storagetest: unimplemented WriteTx.VersionEvidence")
}
func (*BaseWriteTx) VersionPages(versionID string) ([]domain.Page, error) {
	panic("storagetest: unimplemented WriteTx.VersionPages")
}
func (*BaseWriteTx) VersionRegion(versionID, pagePath, regionID string) (domain.Region, error) {
	panic("storagetest: unimplemented WriteTx.VersionRegion")
}
func (*BaseWriteTx) VersionRegionEvidence(versionID string) ([]domain.RegionEvidence, error) {
	panic("storagetest: unimplemented WriteTx.VersionRegionEvidence")
}
func (*BaseWriteTx) LatestObservationBySource(projectID string) ([]domain.SourceStatus, error) {
	panic("storagetest: unimplemented WriteTx.LatestObservationBySource")
}
func (*BaseWriteTx) AppendEvent(resourceKind, id, kind string, revision int64, body []byte) error {
	panic("storagetest: unimplemented WriteTx.AppendEvent")
}
