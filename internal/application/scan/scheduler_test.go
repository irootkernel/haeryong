package scan

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type fakeSchedulerStore struct {
	mu          sync.Mutex
	authState   domain.AuthState
	hold        *domain.RecoveryHold
	library     domain.Library
	cfg         domain.Configuration
	projects    map[string]domain.Project
	docs        map[string][]domain.Document
	versions    map[string]domain.Version
	schedules   map[string]domain.MaintenanceScheduleState
	occurrences map[string]domain.ScheduleOccurrence
	jobs        map[string]domain.Job
	runs        map[string]domain.ScanRun
	receipts    map[string]domain.Receipt
}

func newFakeSchedulerStore() *fakeSchedulerStore {
	cfgRaw := app.DefaultConfiguration()
	return &fakeSchedulerStore{
		authState: domain.AuthState{
			OwnerID:   "11111111-1111-4111-8111-111111111111",
			LibraryID: "22222222-2222-4222-8222-222222222222",
			AuthEpoch: "epoch-1",
		},
		library: domain.Library{
			ID:                "22222222-2222-4222-8222-222222222222",
			ProfileID:         "prof-1",
			SchemaRevision:    28,
			RuntimeGeneration: "gen-1",
			AuthEpoch:         "epoch-1",
			StreamEpoch:       "stream-1",
			UnfiledProjectID:  "proj-1",
		},
		cfg: domain.Configuration{
			Revision: 1,
			Value:    cfgRaw,
		},
		projects: map[string]domain.Project{
			"proj-1": {
				ID:                  "proj-1",
				Name:                "Project One",
				Lifecycle:           "active",
				Revision:            1,
				PermissionsRevision: 1,
			},
			"proj-2": {
				ID:                  "proj-2",
				Name:                "Project Two",
				Lifecycle:           "active",
				Revision:            1,
				PermissionsRevision: 1,
			},
		},
		docs: map[string][]domain.Document{
			"proj-1": {
				{
					ID:              "doc-1",
					ProjectID:       "proj-1",
					Title:           "Doc 1",
					Lifecycle:       "active",
					LatestVersionID: "ver-1",
					Revision:        1,
				},
			},
			"proj-2": {
				{
					ID:              "doc-2",
					ProjectID:       "proj-2",
					Title:           "Doc 2",
					Lifecycle:       "active",
					LatestVersionID: "ver-2",
					Revision:        1,
				},
			},
		},
		versions: map[string]domain.Version{
			"ver-1": {
				ID:           "ver-1",
				DocumentID:   "doc-1",
				ContentSetID: "cs-1",
				ManifestSHA:  "manifest-1",
			},
			"ver-2": {
				ID:           "ver-2",
				DocumentID:   "doc-2",
				ContentSetID: "cs-2",
				ManifestSHA:  "manifest-2",
			},
		},
		schedules:   map[string]domain.MaintenanceScheduleState{},
		occurrences: map[string]domain.ScheduleOccurrence{},
		jobs:        map[string]domain.Job{},
		runs:        map[string]domain.ScanRun{},
		receipts:    map[string]domain.Receipt{},
	}
}

type fakeSchedulerTx struct {
	app.WriteTx
	s *fakeSchedulerStore
}

func (s *fakeSchedulerStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return fn(&fakeSchedulerTx{s: s})
}

func (s *fakeSchedulerStore) Health(context.Context) (domain.Health, error) {
	return domain.Health{Library: s.library}, nil
}
func (s *fakeSchedulerStore) ReferencedObjects(context.Context, string, int) ([]domain.Object, error) {
	return nil, nil
}
func (s *fakeSchedulerStore) Project(_ context.Context, id string) (domain.Project, error) {
	p, ok := s.projects[id]
	if !ok {
		return domain.Project{}, domain.ErrNotFound
	}
	return p, nil
}
func (s *fakeSchedulerStore) Document(context.Context, string) (domain.Document, error) {
	return domain.Document{}, domain.ErrNotFound
}
func (s *fakeSchedulerStore) Version(context.Context, string) (domain.Version, error) {
	return domain.Version{}, domain.ErrNotFound
}
func (s *fakeSchedulerStore) Page(context.Context, string, string) (domain.Page, error) {
	return domain.Page{}, domain.ErrNotFound
}
func (s *fakeSchedulerStore) Region(context.Context, string, string, string) (domain.Region, error) {
	return domain.Region{}, domain.ErrNotFound
}
func (s *fakeSchedulerStore) Evidence(context.Context, string, string) (domain.Evidence, error) {
	return domain.Evidence{}, domain.ErrNotFound
}
func (s *fakeSchedulerStore) Configuration(context.Context) (domain.Configuration, error) {
	return s.cfg, nil
}
func (s *fakeSchedulerStore) Receipt(_ context.Context, k domain.OperationKey) (domain.Receipt, error) {
	r, ok := s.receipts[k.PrincipalID+"|"+k.OperationID]
	if !ok {
		return domain.Receipt{}, domain.ErrNotFound
	}
	return r, nil
}
func (s *fakeSchedulerStore) Job(_ context.Context, id string) (domain.Job, error) {
	j, ok := s.jobs[id]
	if !ok {
		return domain.Job{}, domain.ErrNotFound
	}
	return j, nil
}
func (s *fakeSchedulerStore) Upload(context.Context, string) (domain.Upload, error) {
	return domain.Upload{}, domain.ErrNotFound
}
func (s *fakeSchedulerStore) Resource(context.Context, string, string) (domain.Resource, error) {
	return domain.Resource{}, domain.ErrNotFound
}
func (s *fakeSchedulerStore) Events(context.Context, string, int64, int) ([]domain.Event, error) {
	return nil, nil
}
func (s *fakeSchedulerStore) Entries(context.Context, string, string, int) ([]domain.Entry, error) {
	return nil, nil
}
func (s *fakeSchedulerStore) Ranges(context.Context, string, string, int64, int) ([]domain.UploadRange, error) {
	return nil, nil
}

func (t *fakeSchedulerTx) AuthState() (domain.AuthState, error)        { return t.s.authState, nil }
func (t *fakeSchedulerTx) RecoveryHold() (*domain.RecoveryHold, error) { return t.s.hold, nil }
func (t *fakeSchedulerTx) Library() (domain.Library, error)            { return t.s.library, nil }
func (t *fakeSchedulerTx) Configuration() (domain.Configuration, error) {
	return t.s.cfg, nil
}
func (t *fakeSchedulerTx) Scope(pid string) (domain.ScopeState, error) {
	p, ok := t.s.projects[pid]
	if !ok {
		return domain.ScopeState{}, domain.ErrNotFound
	}
	return domain.ScopeState{Project: p, ConfigRevision: t.s.cfg.Revision}, nil
}
func (t *fakeSchedulerTx) QueryProjects(_ domain.CredentialScope, afterUpdated, afterID string, _ int) ([]domain.QueryProject, error) {
	if afterUpdated != "" || afterID != "" {
		return nil, nil
	}
	out := make([]domain.QueryProject, 0, len(t.s.projects))
	for _, p := range t.s.projects {
		out = append(out, domain.QueryProject{Project: p, UpdatedAt: "2026-11-18T00:00:00Z"})
	}
	return out, nil
}
func (t *fakeSchedulerTx) ProjectDocumentsAll(pid string) ([]domain.Document, error) {
	return t.s.docs[pid], nil
}
func (t *fakeSchedulerTx) Document(docID string) (domain.Document, error) {
	for _, list := range t.s.docs {
		for _, d := range list {
			if d.ID == docID {
				return d, nil
			}
		}
	}
	return domain.Document{}, domain.ErrNotFound
}
func (t *fakeSchedulerTx) PublishedVersion(verID string) (domain.Version, error) {
	v, ok := t.s.versions[verID]
	if !ok {
		return domain.Version{}, domain.ErrNotFound
	}
	return v, nil
}
func (t *fakeSchedulerTx) CountVersionInventory(string, string, string, string) (int, int, int, int, error) {
	return 1, 1, 1, 0, nil
}
func (t *fakeSchedulerTx) VersionSources(string) ([]domain.Source, error) {
	return nil, nil
}
func (t *fakeSchedulerTx) SourceCaptures(string) ([]domain.TargetSet, error) {
	return nil, nil
}
func (t *fakeSchedulerTx) VerificationCaptures(string, string) ([]domain.TargetSet, error) {
	return nil, nil
}
func (t *fakeSchedulerTx) FindingOwnerRevisions(string) (map[string]int64, error) {
	return map[string]int64{}, nil
}
func (t *fakeSchedulerTx) UpsertMaintenanceSchedule(s domain.MaintenanceScheduleState) error {
	t.s.schedules[s.ScheduleKey] = s
	return nil
}
func (t *fakeSchedulerTx) MaintenanceSchedule(key string) (domain.MaintenanceScheduleState, bool, error) {
	s, ok := t.s.schedules[key]
	return s, ok, nil
}
func (t *fakeSchedulerTx) MaintenanceSchedules() ([]domain.MaintenanceScheduleState, error) {
	out := make([]domain.MaintenanceScheduleState, 0, len(t.s.schedules))
	if lib, ok := t.s.schedules["library"]; ok {
		out = append(out, lib)
	}
	for k, v := range t.s.schedules {
		if k != "library" {
			out = append(out, v)
		}
	}
	return out, nil
}
func (t *fakeSchedulerTx) DeleteStaleMaintenanceSchedules(activeKeys []string) error {
	keep := map[string]bool{}
	for _, k := range activeKeys {
		keep[k] = true
	}
	for k := range t.s.schedules {
		if !keep[k] {
			delete(t.s.schedules, k)
		}
	}
	return nil
}
func (t *fakeSchedulerTx) RecordScheduleOccurrence(occ domain.ScheduleOccurrence) error {
	t.s.occurrences[occ.OccurrenceID] = occ
	return nil
}
func (t *fakeSchedulerTx) ScheduleOccurrence(id string) (domain.ScheduleOccurrence, bool, error) {
	o, ok := t.s.occurrences[id]
	return o, ok, nil
}
func (t *fakeSchedulerTx) ScheduleOccurrences(key string, _ int) ([]domain.ScheduleOccurrence, error) {
	var out []domain.ScheduleOccurrence
	for _, o := range t.s.occurrences {
		if key == "" || o.ScheduleKey == key {
			out = append(out, o)
		}
	}
	return out, nil
}
func (t *fakeSchedulerTx) ReserveOperation(req domain.Request, norm func() ([]byte, error)) (domain.Receipt, bool, error) {
	k := req.Key.PrincipalID + "|" + req.Key.OperationID
	if existing, ok := t.s.receipts[k]; ok {
		return existing, true, nil
	}
	nb, err := norm()
	if err != nil {
		return domain.Receipt{}, false, err
	}
	r := domain.Receipt{
		Key:           req.Key,
		Original:      req,
		Normalization: nb,
		State:         "accepted",
	}
	t.s.receipts[k] = r
	return r, false, nil
}
func (t *fakeSchedulerTx) CompleteOperation(key domain.OperationKey, resp domain.Response) error {
	k := key.PrincipalID + "|" + key.OperationID
	r := t.s.receipts[k]
	r.State = "completed"
	r.Response = &resp
	t.s.receipts[k] = r
	return nil
}
func (t *fakeSchedulerTx) ReconcileOperation(domain.OperationKey) error { return nil }
func (t *fakeSchedulerTx) ActiveCoalescedScan(scopeHash string) (domain.Job, bool, error) {
	for id, run := range t.s.runs {
		if run.ScopeHash == scopeHash {
			if j, ok := t.s.jobs[id]; ok && j.State != "completed" && j.State != "failed" && j.State != "cancelled" {
				return j, true, nil
			}
		}
	}
	return domain.Job{}, false, nil
}
func (t *fakeSchedulerTx) CreateJob(j domain.Job) error {
	if j.State == "" {
		j.State = "queued"
	}
	t.s.jobs[j.ID] = j
	return nil
}
func (t *fakeSchedulerTx) CreateScanRun(run domain.ScanRun, _ []domain.ScanCapturedVersion) error {
	t.s.runs[run.JobID] = run
	return nil
}
func (t *fakeSchedulerTx) ScanRun(jobID string) (domain.ScanRun, error) {
	r, ok := t.s.runs[jobID]
	if !ok {
		return domain.ScanRun{}, domain.ErrNotFound
	}
	return r, nil
}
func (t *fakeSchedulerTx) SaveScanReportSnapshot(jobID string, rep domain.ScanReport) error {
	r, ok := t.s.runs[jobID]
	if !ok {
		return domain.ErrNotFound
	}
	r.Report = rep
	t.s.runs[jobID] = r
	return nil
}
func (t *fakeSchedulerTx) PutTargetSet(domain.TargetSet) error { return nil }
func (t *fakeSchedulerTx) Object(string) (domain.Object, error) {
	return domain.Object{}, domain.ErrNotFound
}
func (t *fakeSchedulerTx) AcquirePin(domain.Pin) error { return nil }
func (t *fakeSchedulerTx) CoverageSetsByVersion(string, string) ([]domain.CoverageSet, error) {
	return nil, nil
}

var _ = It("T00902-U1 evaluates 5-field cron in IANA timezones with 1h/30m DST transitions, 3000-day horizon, and exact >4096 missed counts", Label("unit"), func() {
	ctx := context.Background()

	// 1. America/New_York (1h DST): spring-forward skip on 2026-03-08 02:30 -> 2026-03-09 02:30 EDT (06:30Z).
	nyLoc, err := time.LoadLocation("America/New_York")
	Expect(err).NotTo(HaveOccurred())
	nySpringSpec, err := ParseCronExpression("30 2 * * *")
	Expect(err).NotTo(HaveOccurred())
	beforeSpringNY := time.Date(2026, 3, 8, 6, 0, 0, 0, time.UTC) // 2026-03-08 01:00 EST
	dueSpringNY, found, err := NextCronDueAfter(ctx, nySpringSpec, nyLoc, beforeSpringNY)
	Expect(err).NotTo(HaveOccurred())
	Expect(found).To(BeTrue())
	Expect(dueSpringNY).To(Equal(time.Date(2026, 3, 9, 6, 30, 0, 0, time.UTC)))

	// 2. America/New_York (1h DST): fall-back repeated wall time 2026-11-01 01:30 selects earliest UTC instant (05:30Z) once,
	//    and next due after 05:30Z or 06:00Z skips the second 01:30 (06:30Z) and advances to 2026-11-02 01:30 EST (06:30Z).
	nyFallSpec, err := ParseCronExpression("30 1 * * *")
	Expect(err).NotTo(HaveOccurred())
	beforeFallNY := time.Date(2026, 11, 1, 5, 0, 0, 0, time.UTC) // 2026-11-01 01:00 EDT
	dueFallNY1, found, err := NextCronDueAfter(ctx, nyFallSpec, nyLoc, beforeFallNY)
	Expect(err).NotTo(HaveOccurred())
	Expect(found).To(BeTrue())
	Expect(dueFallNY1).To(Equal(time.Date(2026, 11, 1, 5, 30, 0, 0, time.UTC)))

	dueFallNY2, found, err := NextCronDueAfter(ctx, nyFallSpec, nyLoc, dueFallNY1)
	Expect(err).NotTo(HaveOccurred())
	Expect(found).To(BeTrue())
	Expect(dueFallNY2).To(Equal(time.Date(2026, 11, 2, 6, 30, 0, 0, time.UTC)))

	dueFallNYMid, found, err := NextCronDueAfter(ctx, nyFallSpec, nyLoc, time.Date(2026, 11, 1, 6, 0, 0, 0, time.UTC))
	Expect(err).NotTo(HaveOccurred())
	Expect(found).To(BeTrue())
	Expect(dueFallNYMid).To(Equal(time.Date(2026, 11, 2, 6, 30, 0, 0, time.UTC)))

	// 3. Australia/Lord_Howe (30m DST): spring-forward skip on 2026-10-04 02:15 (02:00 -> 02:30 gap) -> 2026-10-05 02:15 +11:00 (2026-10-04T15:15:00Z).
	lhLoc, err := time.LoadLocation("Australia/Lord_Howe")
	Expect(err).NotTo(HaveOccurred())
	lhSpringSpec, err := ParseCronExpression("15 2 * * *")
	Expect(err).NotTo(HaveOccurred())
	beforeSpringLH := time.Date(2026, 10, 3, 15, 0, 0, 0, time.UTC) // 2026-10-04 01:30 +10:30
	dueSpringLH, found, err := NextCronDueAfter(ctx, lhSpringSpec, lhLoc, beforeSpringLH)
	Expect(err).NotTo(HaveOccurred())
	Expect(found).To(BeTrue())
	Expect(dueSpringLH).To(Equal(time.Date(2026, 10, 4, 15, 15, 0, 0, time.UTC)))

	// 4. Australia/Lord_Howe (30m DST): fall-back repeated wall time 2026-04-05 01:45 (02:00 +11:00 -> 01:30 +10:30)
	//    selects earliest actual UTC instant (2026-04-04T14:45:00Z) once, skipping 2026-04-04T15:15:00Z.
	lhFallSpec, err := ParseCronExpression("45 1 * * *")
	Expect(err).NotTo(HaveOccurred())
	beforeFallLH := time.Date(2026, 4, 4, 14, 30, 0, 0, time.UTC)
	dueFallLH1, found, err := NextCronDueAfter(ctx, lhFallSpec, lhLoc, beforeFallLH)
	Expect(err).NotTo(HaveOccurred())
	Expect(found).To(BeTrue())
	Expect(dueFallLH1).To(Equal(time.Date(2026, 4, 4, 14, 45, 0, 0, time.UTC)))

	dueFallLH2, found, err := NextCronDueAfter(ctx, lhFallSpec, lhLoc, dueFallLH1)
	Expect(err).NotTo(HaveOccurred())
	Expect(found).To(BeTrue())
	Expect(dueFallLH2).To(Equal(time.Date(2026, 4, 5, 15, 15, 0, 0, time.UTC)))

	// 5. 2096-02-29 -> 2104-02-29 (8-year non-leap century gap = 2,922 days within 3,000-day horizon).
	leapSpec, err := ParseCronExpression("0 0 29 2 *")
	Expect(err).NotTo(HaveOccurred())
	after2096Leap := time.Date(2096, 2, 29, 0, 0, 0, 0, time.UTC)
	due2104Leap, found, err := NextCronDueAfter(ctx, leapSpec, time.UTC, after2096Leap)
	Expect(err).NotTo(HaveOccurred())
	Expect(found).To(BeTrue())
	Expect(due2104Leap).To(Equal(time.Date(2104, 2, 29, 0, 0, 0, 0, time.UTC)))

	// 6. Unreachable date '0 0 30 2 *' terminates cleanly within 3,000-day horizon with found == false.
	impossibleSpec, err := ParseCronExpression("0 0 30 2 *")
	Expect(err).NotTo(HaveOccurred())
	_, foundImpossible, err := NextCronDueAfter(ctx, impossibleSpec, time.UTC, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	Expect(err).NotTo(HaveOccurred())
	Expect(foundImpossible).To(BeFalse())

	// 7. DOM/DOW union when both are non-wild vs intersection when either is '*'.
	// 2026-11-18 is Wednesday (dow=3). "0 12 20 11 3" matches 2026-11-18 (dow=3) AND 2026-11-20 (dom=20).
	unionSpec, err := ParseCronExpression("0 12 20 11 3")
	Expect(err).NotTo(HaveOccurred())
	uDue1, found, err := NextCronDueAfter(ctx, unionSpec, time.UTC, time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC))
	Expect(err).NotTo(HaveOccurred())
	Expect(found).To(BeTrue())
	Expect(uDue1).To(Equal(time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)))
	uDue2, found, err := NextCronDueAfter(ctx, unionSpec, time.UTC, uDue1)
	Expect(err).NotTo(HaveOccurred())
	Expect(found).To(BeTrue())
	Expect(uDue2).To(Equal(time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)))

	// 8. EE Issue 2 regression: exact calendar missed-occurrence counting > 4,096 across multi-day window (10,000 minutes = 10,001 occurrences, 10,000 coalesced).
	// Span is ~6.94 days, exercising both interior 24h days (where the old remaining>24h / 4096 cap failed) and boundary minutes.
	firstDue := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	nowAfter10000m := firstDue.Add(10000 * time.Minute)
	elapsed, nextDue, foundNext, err := CountDueSteps(ctx, "calendar", 0, "* * * * *", "UTC", firstDue, firstDue, nowAfter10000m)
	Expect(err).NotTo(HaveOccurred())
	Expect(foundNext).To(BeTrue())
	Expect(elapsed).To(Equal(10001))
	Expect(nextDue).To(Equal(nowAfter10000m.Add(time.Minute)))

	// 9. EE-T02-R01 regression: preserve TASK-009-01 admitted cron grammar (N/step starting at N within field range,
	//    */step with step > field span selecting first member, and math.MaxInt steps without integer overflow).
	offsetStepSpec, err := ParseCronExpression("5/15 * * * *")
	Expect(err).NotTo(HaveOccurred())
	for m := 0; m < 60; m++ {
		expectedMatch := m == 5 || m == 20 || m == 35 || m == 50
		Expect(offsetStepSpec.Minutes[m]).To(Equal(expectedMatch), fmt.Sprintf("minute %d match for 5/15", m))
	}
	tBase := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	d1, ok, err := NextCronDueAfter(ctx, offsetStepSpec, time.UTC, tBase)
	Expect(err).NotTo(HaveOccurred())
	Expect(ok).To(BeTrue())
	Expect(d1).To(Equal(time.Date(2026, 11, 18, 0, 5, 0, 0, time.UTC)))
	d2, ok, err := NextCronDueAfter(ctx, offsetStepSpec, time.UTC, d1)
	Expect(err).NotTo(HaveOccurred())
	Expect(ok).To(BeTrue())
	Expect(d2).To(Equal(time.Date(2026, 11, 18, 0, 20, 0, 0, time.UTC)))

	wideStepSpec, err := ParseCronExpression("*/61 * * * *")
	Expect(err).NotTo(HaveOccurred())
	Expect(wideStepSpec.Minutes[0]).To(BeTrue())
	for m := 1; m < 60; m++ {
		Expect(wideStepSpec.Minutes[m]).To(BeFalse(), fmt.Sprintf("minute %d should be false for */61", m))
	}
	dWide, ok, err := NextCronDueAfter(ctx, wideStepSpec, time.UTC, tBase)
	Expect(err).NotTo(HaveOccurred())
	Expect(ok).To(BeTrue())
	Expect(dWide).To(Equal(time.Date(2026, 11, 18, 1, 0, 0, 0, time.UTC)))

	hugeStepExpr := fmt.Sprintf("5/%d 3/%d 10/%d 2/%d 4/%d", math.MaxInt, math.MaxInt, math.MaxInt, math.MaxInt, math.MaxInt)
	hugeStepSpec, err := ParseCronExpression(hugeStepExpr)
	Expect(err).NotTo(HaveOccurred())
	Expect(hugeStepSpec.Minutes[5]).To(BeTrue())
	Expect(hugeStepSpec.Minutes[6]).To(BeFalse())
	Expect(hugeStepSpec.Hours[3]).To(BeTrue())
	Expect(hugeStepSpec.DaysOfMonth[10]).To(BeTrue())
	Expect(hugeStepSpec.Months[2]).To(BeTrue())
	Expect(hugeStepSpec.DaysOfWeek[4]).To(BeTrue())

	for _, invalidCron := range []string{
		"+5 * * * *",
		"*/0 * * * *",
		"*/99999999999999999999999999999 * * * *",
		"5/-1 * * * *",
		"10-5 * * * *",
		"60 * * * *",
	} {
		_, err := ParseCronExpression(invalidCron)
		Expect(err).To(HaveOccurred(), fmt.Sprintf("expected error for invalid cron %q", invalidCron))
	}
})

var _ = It("T00902-U2 preserves interval basis across unrelated config_revision changes, enforces library scope ceiling and Phase 2-to-Phase 3 scope shrink, and respects the representable RFC3339 timestamp boundary", Label("unit"), func() {
	ctx := context.Background()

	// 1a. EE Issue 3 regression: interval_seconds = 9223372037 (> math.MaxInt64/1e9) does not overflow time.Duration negative.
	basis := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	hugeInterval := int64(9223372037)
	hugeDue, err := NextIntervalDueAfter(basis, basis, hugeInterval)
	Expect(err).NotTo(HaveOccurred())
	Expect(hugeDue.After(basis)).To(BeTrue())
	Expect(hugeDue.Unix() - basis.Unix()).To(Equal(hugeInterval))

	elapsedHuge, nextHuge, foundHuge, err := CountDueSteps(ctx, "interval", hugeInterval, "", "UTC", basis, hugeDue, hugeDue.Add(10*time.Second))
	Expect(err).NotTo(HaveOccurred())
	Expect(foundHuge).To(BeTrue())
	Expect(elapsedHuge).To(Equal(1))
	Expect(nextHuge.Unix() - hugeDue.Unix()).To(Equal(hugeInterval))

	// 1b. Representable persisted RFC3339 timestamp boundary (year <= 9999 vs year > 9999):
	//     - 250,000,000,000s (~7,922 years, landing in year 9948 <= 9999) persists a valid 4-digit RFC3339 NextDueAt,
	//       reparses at scheduler.go:750 when due, triggers the scan, and sets NextDueAt = nil because the second step (year 17870) exceeds year 9999.
	//     - 1,000,000,000,000s (~31,709 years, landing in year 33735 > 9999) returns ErrNoMatchWithinHorizon and records
	//       NextDueAt = nil, LastOutcome = "skipped_no_match_within_horizon" instead of persisting an unparseable 5-digit year.
	_, errBeyondRFC3339 := NextIntervalDueAfter(basis, basis, 1_000_000_000_000)
	Expect(errBeyondRFC3339).To(MatchError(ErrNoMatchWithinHorizon))

	nearMaxInterval := int64(250_000_000_000) // 2026 + ~7922y = year 9948 <= 9999
	nearMaxDue, err := NextIntervalDueAfter(basis, basis, nearMaxInterval)
	Expect(err).NotTo(HaveOccurred())
	Expect(nearMaxDue.Year()).To(BeNumerically("<=", 9999))
	elapsedNearMax, _, foundNextAfterNearMax, err := CountDueSteps(ctx, "interval", nearMaxInterval, "", "UTC", basis, nearMaxDue, nearMaxDue.Add(time.Second))
	Expect(err).NotTo(HaveOccurred())
	Expect(elapsedNearMax).To(Equal(1))
	Expect(foundNextAfterNearMax).To(BeFalse(), "second step beyond year 9999 must report foundNext=false rather than a 5-digit year")

	// 2. Obligation 4 + EE Issue 1 regression:
	//    Configure library with scope="selected_projects", project_ids=["proj-1"], interval=300s,
	//    while proj-2 (outside library selected_projects) has a saved schedule override.
	store := newFakeSchedulerStore()
	var cfgMap map[string]any
	Expect(json.Unmarshal(store.cfg.Value, &cfgMap)).To(Succeed())
	maint := cfgMap["maintenance"].(map[string]any)
	maint["scope"] = "selected_projects"
	maint["project_ids"] = []any{"proj-1"}
	maint["auto_apply"].(map[string]any)["freshness_assessment"] = "disabled"
	maint["schedule"] = map[string]any{
		"mode":             "interval",
		"interval_seconds": 300,
		"cron":             nil,
		"timezone":         "UTC",
	}
	cfgMap["projects"] = map[string]any{
		"proj-2": map[string]any{
			"maintenance": map[string]any{
				"schedule": map[string]any{
					"mode":             "interval",
					"interval_seconds": 120,
					"cron":             nil,
					"timezone":         "UTC",
				},
			},
		},
	}
	raw1, _ := json.Marshal(cfgMap)
	store.cfg = domain.Configuration{Revision: 2, Value: raw1}

	t0 := time.Date(2026, 11, 18, 1, 0, 0, 0, time.UTC)
	nowVal := t0
	svc := New(store, nil, nil, nil)
	svc.Now = func() time.Time { return nowVal }

	Expect(svc.SyncSchedules(ctx)).To(Succeed())
	// proj-2 is NOT in library selected_projects (["proj-1"]), so project:proj-2 is NOT scheduled!
	Expect(store.schedules).To(HaveKey("library"))
	Expect(store.schedules).NotTo(HaveKey("project:proj-2"))

	libSched1 := store.schedules["library"]
	Expect(libSched1.ConfigRevision).To(Equal(int64(2)))
	Expect(libSched1.BasisAt).To(Equal(t0.Format(time.RFC3339Nano)))
	Expect(libSched1.NextDueAt).NotTo(BeNil())
	Expect(*libSched1.NextDueAt).To(Equal(t0.Add(300 * time.Second).Format(time.RFC3339Nano)))

	// Advance clock by 120s and bump config_revision to 3 with an unrelated change (max_run_seconds=900).
	nowVal = t0.Add(120 * time.Second)
	maint["max_run_seconds"] = 900
	raw2, _ := json.Marshal(cfgMap)
	store.cfg = domain.Configuration{Revision: 3, Value: raw2}
	Expect(svc.SyncSchedules(ctx)).To(Succeed())

	libSched2 := store.schedules["library"]
	Expect(libSched2.ConfigRevision).To(Equal(int64(3)))
	// BasisAt and NextDueAt are preserved unchanged because spec_hash did not change!
	Expect(libSched2.BasisAt).To(Equal(libSched1.BasisAt))
	Expect(*libSched2.NextDueAt).To(Equal(*libSched1.NextDueAt))

	// Now change interval_seconds from 300 to 600 at revision 4 -> BasisAt and NextDueAt recompute from nowVal.
	maint["schedule"].(map[string]any)["interval_seconds"] = 600
	raw3, _ := json.Marshal(cfgMap)
	store.cfg = domain.Configuration{Revision: 4, Value: raw3}
	Expect(svc.SyncSchedules(ctx)).To(Succeed())
	libSched3 := store.schedules["library"]
	Expect(libSched3.ConfigRevision).To(Equal(int64(4)))
	Expect(libSched3.BasisAt).To(Equal(nowVal.Format(time.RFC3339Nano)))
	Expect(*libSched3.NextDueAt).To(Equal(nowVal.Add(600 * time.Second).Format(time.RFC3339Nano)))

	// 3. Service-level representable RFC3339 boundary check:
	//    (a) interval_seconds = 1,000,000,000,000 (year 33735 > 9999) records NextDueAt = nil, LastOutcome = "skipped_no_match_within_horizon"
	//        instead of persisting a 5-digit year that would fail time.Parse(time.RFC3339Nano).
	maint["schedule"].(map[string]any)["interval_seconds"] = int64(1_000_000_000_000)
	rawBeyond, _ := json.Marshal(cfgMap)
	store.cfg = domain.Configuration{Revision: 5, Value: rawBeyond}
	Expect(svc.SyncSchedules(ctx)).To(Succeed())
	Expect(store.schedules["library"].NextDueAt).To(BeNil())
	Expect(store.schedules["library"].LastOutcome).To(Equal("skipped_no_match_within_horizon"))
	Expect(store.schedules["library"].UncheckedReason).To(Equal("no_match_within_horizon"))

	//    (b) interval_seconds = 250,000,000,000 (year 9948 <= 9999) persists a valid 4-digit RFC3339 NextDueAt,
	//        reparses cleanly at EvaluateSchedules when nowVal advances to dueTime+1s, admits the job, and sets NextDueAt = nil.
	maint["schedule"].(map[string]any)["interval_seconds"] = nearMaxInterval
	rawNearMax, _ := json.Marshal(cfgMap)
	store.cfg = domain.Configuration{Revision: 6, Value: rawNearMax}
	Expect(svc.SyncSchedules(ctx)).To(Succeed())
	Expect(store.schedules["library"].NextDueAt).NotTo(BeNil())
	nearMaxDueParsed, parseErr := time.Parse(time.RFC3339Nano, *store.schedules["library"].NextDueAt)
	Expect(parseErr).NotTo(HaveOccurred())
	Expect(nearMaxDueParsed.Year()).To(Equal(9949))
	svc.RecordPollTick(nearMaxDueParsed.Add(-time.Second))
	nowVal = nearMaxDueParsed.Add(time.Second)
	Expect(svc.EvaluateSchedules(ctx)).To(Succeed())
	Expect(store.schedules["library"].LastOutcome).To(Equal("triggered"))
	Expect(store.schedules["library"].NextDueAt).To(BeNil(), "next step after year 9948 exceeds year 9999 and must become nil")
	Expect(store.jobs).To(HaveLen(1))

	// 4. Phase 2 -> Phase 3 scope shrink race regression (EE recheck item 1):
	//    Start with library selected_projects=["proj-1", "proj-2"] and project:proj-2 override (interval=120s).
	//    When project:proj-2 enters Phase 2 (OnSchedulePhase2), shrink library selected_projects to ["proj-1"] before Phase 3 commits.
	//    Phase 3 must reject the stale scope and never admit a scan job for proj-2!
	tRace := time.Date(2026, 11, 18, 5, 0, 0, 0, time.UTC)
	nowVal = tRace
	maint["project_ids"] = []any{"proj-1", "proj-2"}
	maint["schedule"].(map[string]any)["interval_seconds"] = 300
	rawRaceInit, _ := json.Marshal(cfgMap)
	store.cfg = domain.Configuration{Revision: 7, Value: rawRaceInit}
	Expect(svc.SyncSchedules(ctx)).To(Succeed())
	Expect(store.schedules).To(HaveKey("project:proj-2"))

	jobsBeforeRace := len(store.jobs)
	phase2Shrunk := false
	svc.OnSchedulePhase2 = func(_ context.Context, schedKey, _ string) {
		if schedKey == "project:proj-2" && !phase2Shrunk {
			phase2Shrunk = true
			store.mu.Lock()
			maint["project_ids"] = []any{"proj-1"}
			shrunkBytes, _ := json.Marshal(cfgMap)
			store.cfg = domain.Configuration{Revision: 8, Value: shrunkBytes}
			store.mu.Unlock()
		}
	}
	defer func() { svc.OnSchedulePhase2 = nil }()

	svc.RecordPollTick(tRace.Add(119 * time.Second))
	nowVal = tRace.Add(121 * time.Second)
	Expect(svc.EvaluateSchedules(ctx)).To(Succeed())
	Expect(phase2Shrunk).To(BeTrue())
	Expect(len(store.jobs)).To(Equal(jobsBeforeRace), "Phase 2-to-Phase 3 library scope shrink must prevent project:proj-2 from admitting a scan job")
	Expect(store.schedules).NotTo(HaveKey("project:proj-2"), "project:proj-2 must be removed after library scope shrinks to [proj-1]")

	// 5. EE-T02-R01 stored calendar cron compatibility: previously admitted '5/15 * * * *' and '*/61 * * * *'
	//    sync and evaluate cleanly at runtime without bricking startup or status reads.
	maint["schedule"] = map[string]any{
		"mode":             "calendar",
		"interval_seconds": nil,
		"cron":             "5/15 * * * *",
		"timezone":         "UTC",
	}
	cfgMap["projects"].(map[string]any)["proj-1"] = map[string]any{
		"maintenance": map[string]any{
			"schedule": map[string]any{
				"mode":             "calendar",
				"interval_seconds": nil,
				"cron":             "*/61 * * * *",
				"timezone":         "UTC",
			},
		},
	}
	rawCronCompat, _ := json.Marshal(cfgMap)
	store.cfg = domain.Configuration{Revision: 9, Value: rawCronCompat}
	nowVal = time.Date(2026, 11, 18, 6, 0, 0, 0, time.UTC)
	Expect(svc.SyncSchedules(ctx)).To(Succeed())
	Expect(*store.schedules["library"].NextDueAt).To(Equal("2026-11-18T06:05:00Z"))
	Expect(*store.schedules["project:proj-1"].NextDueAt).To(Equal("2026-11-18T07:00:00Z"))

	// 6. CO working concern regression: guard non-job outcome writes (skipped_empty_scope, skipped_no_targets, failed_admission)
	//    in the same durable writer transaction against stale config_revision, replaced/removed schedule SpecHash,
	//    mismatched firstDueStr, and active recovery_hold, while preserving authoritative non-job outcomes for unchanged schedules.
	staleSched := store.schedules["library"]
	staleSpec := configuredScheduleSpec{
		ScheduleKey:    "library",
		ScopeKind:      "library",
		SpecHash:       staleSched.SpecHash,
		TargetProjects: nil, // empty scope
	}
	staleDueUTC, err := time.Parse(time.RFC3339Nano, *staleSched.NextDueAt)
	Expect(err).NotTo(HaveOccurred())

	// Advance persisted library schedule in store to Revision 10 (interval 600s) before stale empty-scope evaluateDueSchedule writes.
	maint["schedule"] = map[string]any{
		"mode":             "interval",
		"interval_seconds": 600,
		"cron":             nil,
		"timezone":         "UTC",
	}
	delete(cfgMap["projects"].(map[string]any), "proj-1")
	rawNewerRev, _ := json.Marshal(cfgMap)
	store.cfg = domain.Configuration{Revision: 10, Value: rawNewerRev}
	Expect(svc.SyncSchedules(ctx)).To(Succeed())
	newerLibSched := store.schedules["library"]
	Expect(newerLibSched.ConfigRevision).To(Equal(int64(10)))
	occCountBeforeStale := len(store.occurrences)

	// (a) Stale empty-scope evaluation from Revision 9 must NOT overwrite Revision 10 schedule or record an obsolete occurrence.
	admittedStale, err := svc.evaluateDueSchedule(ctx, staleSched, staleSpec, staleDueUTC, staleDueUTC.Add(time.Second), true, staleDueUTC)
	Expect(err).NotTo(HaveOccurred())
	Expect(admittedStale).To(BeFalse())
	Expect(len(store.occurrences)).To(Equal(occCountBeforeStale))
	Expect(store.schedules["library"]).To(Equal(newerLibSched))

	// (b) When recovery_hold becomes active before a non-job outcome commits, it must NOT overwrite schedule state or record an occurrence.
	maint["project_ids"] = []any{}
	rawEmptyRev11, _ := json.Marshal(cfgMap)
	store.cfg = domain.Configuration{Revision: 11, Value: rawEmptyRev11}
	Expect(svc.SyncSchedules(ctx)).To(Succeed())
	rev11Sched := store.schedules["library"]
	rev11DueUTC, err := time.Parse(time.RFC3339Nano, *rev11Sched.NextDueAt)
	Expect(err).NotTo(HaveOccurred())
	rev11EmptySpec := configuredScheduleSpec{
		ScheduleKey:    "library",
		ScopeKind:      "library",
		SpecHash:       rev11Sched.SpecHash,
		TargetProjects: nil,
	}
	store.hold = &domain.RecoveryHold{ID: "hold-race", State: "pending_review"}
	admittedHold, err := svc.evaluateDueSchedule(ctx, rev11Sched, rev11EmptySpec, rev11DueUTC, rev11DueUTC.Add(time.Second), true, rev11DueUTC)
	Expect(err).NotTo(HaveOccurred())
	Expect(admittedHold).To(BeFalse())
	Expect(len(store.occurrences)).To(Equal(occCountBeforeStale))
	Expect(store.schedules["library"]).To(Equal(rev11Sched))

	// (c) Once recovery_hold is cleared and Revision 11 remains current/unchanged, empty-scope evaluation authoritatively records skipped_empty_scope.
	store.hold = nil
	admittedUnchanged, err := svc.evaluateDueSchedule(ctx, rev11Sched, rev11EmptySpec, rev11DueUTC, rev11DueUTC.Add(time.Second), true, rev11DueUTC)
	Expect(err).NotTo(HaveOccurred())
	Expect(admittedUnchanged).To(BeFalse())
	Expect(len(store.occurrences)).To(Equal(occCountBeforeStale + 1))
	Expect(store.schedules["library"].LastOutcome).To(Equal("skipped_empty_scope"))

	// 7. EE-T02-C01-R01 (T02-RESULT-C02) regression: same-revision, same-row-count project roster expansion
	//    and contraction under all_allowed_projects reconcile SpecHash via syncSchedulesTx in EvaluateSchedules,
	//    preserving timing BasisAt, advancing NextDueAt, and admitting exactly one occurrence/job with the live project scope.
	p2Orig := store.projects["proj-2"]
	p2Archived := p2Orig
	p2Archived.Lifecycle = "archived"
	store.projects["proj-2"] = p2Archived

	tRoster0 := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	nowVal = tRoster0
	maint["scope"] = "all_allowed_projects"
	maint["project_ids"] = []any{}
	maint["schedule"] = map[string]any{
		"mode":             "interval",
		"interval_seconds": 60,
		"cron":             nil,
		"timezone":         "UTC",
	}
	cfgMap["projects"] = map[string]any{}
	rawRev12, _ := json.Marshal(cfgMap)
	store.cfg = domain.Configuration{Revision: 12, Value: rawRev12}
	Expect(svc.SyncSchedules(ctx)).To(Succeed())
	Expect(store.schedules).To(HaveLen(1))
	initRev12Sched := store.schedules["library"]
	Expect(initRev12Sched.ConfigRevision).To(Equal(int64(12)))
	Expect(initRev12Sched.BasisAt).To(Equal("2026-11-18T08:00:00Z"))
	Expect(*initRev12Sched.NextDueAt).To(Equal("2026-11-18T08:01:00Z"))

	// (a) Same-revision, same-count project roster expansion (activate proj-2 and register proj-3 while Revision stays 12 and schedule rows stay 1):
	store.projects["proj-2"] = p2Orig
	store.projects["proj-3"] = domain.Project{
		ID:                  "proj-3",
		Name:                "Project Three",
		Lifecycle:           "active",
		Revision:            1,
		PermissionsRevision: 1,
	}
	store.docs["proj-3"] = []domain.Document{
		{
			ID:              "doc-3",
			ProjectID:       "proj-3",
			Title:           "Doc 3",
			Lifecycle:       "active",
			LatestVersionID: "ver-3",
			Revision:        1,
		},
	}
	store.versions["ver-3"] = domain.Version{
		ID:           "ver-3",
		DocumentID:   "doc-3",
		ContentSetID: "cs-3",
		ManifestSHA:  "manifest-3",
	}

	occBeforeExpand := len(store.occurrences)
	jobsBeforeExpand := len(store.jobs)
	svc.RecordPollTick(tRoster0.Add(64 * time.Second))
	nowVal = tRoster0.Add(65 * time.Second)
	Expect(svc.EvaluateSchedules(ctx)).To(Succeed())

	Expect(store.schedules).To(HaveLen(1))
	expandedSched := store.schedules["library"]
	Expect(expandedSched.ConfigRevision).To(Equal(int64(12)))
	Expect(expandedSched.BasisAt).To(Equal("2026-11-18T08:00:00Z"))
	Expect(expandedSched.NextDueAt).NotTo(BeNil())
	Expect(*expandedSched.NextDueAt).To(Equal("2026-11-18T08:02:00Z"))
	Expect(expandedSched.LastOutcome).To(Equal("triggered"))
	Expect(expandedSched.SpecHash).NotTo(Equal(initRev12Sched.SpecHash))
	Expect(len(store.occurrences)).To(Equal(occBeforeExpand + 1))
	Expect(len(store.jobs)).To(Equal(jobsBeforeExpand + 1))
	Expect(expandedSched.LastJobID).NotTo(BeNil())
	expandedJobID := *expandedSched.LastJobID
	Expect(store.runs[expandedJobID].RequestedScope.ProjectIDs).To(Equal([]string{"proj-1", "proj-2", "proj-3"}))

	// Complete the expanded job so the next due evaluation starts a fresh job instead of coalescing into an active one.
	completedExpandedJob := store.jobs[expandedJobID]
	completedExpandedJob.State = "completed"
	store.jobs[expandedJobID] = completedExpandedJob

	// (b) Same-revision, same-count project roster contraction (archive proj-2 and proj-3 while Revision stays 12 and schedule rows stay 1):
	store.projects["proj-2"] = p2Archived
	p3Archived := store.projects["proj-3"]
	p3Archived.Lifecycle = "archived"
	store.projects["proj-3"] = p3Archived

	occBeforeContract := len(store.occurrences)
	jobsBeforeContract := len(store.jobs)
	svc.RecordPollTick(tRoster0.Add(124 * time.Second))
	nowVal = tRoster0.Add(125 * time.Second)
	Expect(svc.EvaluateSchedules(ctx)).To(Succeed())

	Expect(store.schedules).To(HaveLen(1))
	contractedSched := store.schedules["library"]
	Expect(contractedSched.ConfigRevision).To(Equal(int64(12)))
	Expect(contractedSched.BasisAt).To(Equal("2026-11-18T08:00:00Z"))
	Expect(contractedSched.NextDueAt).NotTo(BeNil())
	Expect(*contractedSched.NextDueAt).To(Equal("2026-11-18T08:03:00Z"))
	Expect(contractedSched.LastOutcome).To(Equal("triggered"))
	Expect(contractedSched.SpecHash).To(Equal(initRev12Sched.SpecHash))
	Expect(len(store.occurrences)).To(Equal(occBeforeContract + 1))
	Expect(len(store.jobs)).To(Equal(jobsBeforeContract + 1))
	Expect(contractedSched.LastJobID).NotTo(BeNil())
	contractedJobID := *contractedSched.LastJobID
	Expect(contractedJobID).NotTo(Equal(expandedJobID))
	Expect(store.runs[contractedJobID].RequestedScope.ProjectIDs).To(Equal([]string{"proj-1"}))

	// 8. Linked C02 pendingGap preservation regression (based on Gaori 20261118T011506 scratch reproduction):
	//    (a) When a same-revision active project roster change occurs during Phase 2 after an unobserved_poll_gap,
	//        the first pass commits zero stale jobs/occurrences while preserving pendingGap for the same occurrenceID,
	//        and the next pass commits one current-scope job with 3 missed slots and the original unobserved_poll_gap
	//        (never downgrading to scheduler_delayed), then releases pendingGap on completion.
	gapStore := newFakeSchedulerStore()
	var gapCfgMap map[string]any
	Expect(json.Unmarshal(gapStore.cfg.Value, &gapCfgMap)).To(Succeed())
	gapMaint := gapCfgMap["maintenance"].(map[string]any)
	gapMaint["scope"] = "all_allowed_projects"
	gapMaint["auto_apply"].(map[string]any)["freshness_assessment"] = "disabled"
	gapMaint["schedule"] = map[string]any{
		"mode": "interval", "interval_seconds": 60, "cron": nil, "timezone": "UTC",
	}
	gapRawCfg, err := json.Marshal(gapCfgMap)
	Expect(err).NotTo(HaveOccurred())
	gapStore.cfg = domain.Configuration{Revision: 2, Value: gapRawCfg}
	gapP1 := gapStore.projects["proj-1"]
	gapP2 := gapStore.projects["proj-2"]
	gapP2Archived := gapP2
	gapP2Archived.Lifecycle = "archived"
	gapStore.projects["proj-2"] = gapP2Archived

	gapStart := time.Date(2026, 11, 18, 8, 0, 0, 0, time.UTC)
	gapNow := gapStart
	gapSvc := New(gapStore, nil, nil, nil)
	gapSvc.Now = func() time.Time { return gapNow }
	Expect(gapSvc.SyncSchedules(ctx)).To(Succeed())
	gapInitialDue := *gapStore.schedules["library"].NextDueAt
	gapSvc.RecordPollTick(gapStart.Add(5 * time.Second))
	gapChanged := false
	gapSvc.OnSchedulePhase2 = func(context.Context, string, string) {
		if !gapChanged {
			gapStore.projects["proj-2"] = gapP2
			gapChanged = true
		}
	}

	gapNow = gapStart.Add(185 * time.Second)
	Expect(gapSvc.EvaluateSchedules(ctx)).To(Succeed())
	Expect(gapChanged).To(BeTrue())
	Expect(gapStore.jobs).To(BeEmpty())
	Expect(gapStore.occurrences).To(BeEmpty())
	Expect(*gapStore.schedules["library"].NextDueAt).To(Equal(gapInitialDue))
	Expect(gapSvc.pendingGap).To(HaveLen(1))

	gapNow = gapNow.Add(time.Second)
	Expect(gapSvc.EvaluateSchedules(ctx)).To(Succeed())
	Expect(gapStore.jobs).To(HaveLen(1))
	Expect(gapStore.occurrences).To(HaveLen(1))
	Expect(gapStore.schedules).To(HaveLen(1))
	gapSchedule := gapStore.schedules["library"]
	Expect(*gapSchedule.NextDueAt).To(Equal(gapStart.Add(240 * time.Second).Format(time.RFC3339Nano)))
	gapOccurrence := gapStore.occurrences[*gapSchedule.LastOccurrenceID]
	Expect(gapOccurrence.ConfigRevision).To(Equal(int64(2)))
	Expect(gapOccurrence.ScheduledDueAt).To(Equal(gapInitialDue))
	Expect(gapOccurrence.MissedDueCount).To(Equal(3))
	Expect(gapOccurrence.CoalescedMissedCount).To(Equal(2))
	Expect(gapStore.runs[*gapSchedule.LastJobID].RequestedScope.ProjectIDs).To(Equal([]string{"proj-1", "proj-2"}))
	Expect(gapOccurrence.UncheckedReason).To(Equal("unobserved_poll_gap"))
	Expect(gapOccurrence.UncheckedFromAt).To(Equal(gapStart.Add(5 * time.Second).Format(time.RFC3339Nano)))
	Expect(gapOccurrence.UncheckedToAt).To(Equal(gapNow.Format(time.RFC3339Nano)))
	Expect(gapSvc.pendingGap).To(BeEmpty())

	//    (b) Analogous stale empty-scope non-job branch: if evaluateDueSchedule enters the empty-scope path after an
	//        unobserved_poll_gap while a project becomes active at the same revision before recordNonJobOutcome commits,
	//        pendingGap is preserved for the same occurrenceID, the next pass admits the job with unobserved_poll_gap,
	//        and a superseded occurrence (when config_revision changes) is released cleanly.
	gapSvc.OnSchedulePhase2 = nil
	completedGapJob := gapStore.jobs[*gapSchedule.LastJobID]
	completedGapJob.State = "completed"
	gapStore.jobs[*gapSchedule.LastJobID] = completedGapJob

	gapP1Archived := gapP1
	gapP1Archived.Lifecycle = "archived"
	gapStore.projects["proj-1"] = gapP1Archived
	gapStore.projects["proj-2"] = gapP2Archived
	gapNow = gapStart.Add(200 * time.Second)
	Expect(gapSvc.SyncSchedules(ctx)).To(Succeed())
	emptySchedSnap := gapStore.schedules["library"]
	emptySpecSnap := configuredScheduleSpec{
		ScheduleKey:    "library",
		ScopeKind:      "library",
		SpecHash:       emptySchedSnap.SpecHash,
		TargetProjects: nil,
	}
	secondDueUTC, err := time.Parse(time.RFC3339Nano, *emptySchedSnap.NextDueAt)
	Expect(err).NotTo(HaveOccurred())

	// Activate proj-1 at the same Revision 2 before the stale empty-scope evaluateDueSchedule writes.
	gapStore.projects["proj-1"] = gapP1
	prevPollBeforeEmptyGap := gapStart.Add(205 * time.Second)
	gapSvc.RecordPollTick(prevPollBeforeEmptyGap)
	gapNow = gapStart.Add(359 * time.Second) // 2 due slots elapsed (240s, 300s) across a 154s poll gap
	admittedFromStaleEmpty, err := gapSvc.evaluateDueSchedule(ctx, emptySchedSnap, emptySpecSnap, secondDueUTC, gapNow, true, prevPollBeforeEmptyGap)
	Expect(err).NotTo(HaveOccurred())
	Expect(admittedFromStaleEmpty).To(BeFalse())
	Expect(gapStore.occurrences).To(HaveLen(1), "stale empty-scope branch must not record skipped_empty_scope after proj-1 became active")
	Expect(gapSvc.pendingGap).To(HaveLen(1), "same-occurrence pendingGap must be preserved when empty-scope skip aborts on live roster growth")

	// Next EvaluateSchedules pass at +360s (3 due slots: 240s, 300s, 360s) syncs SpecHash and admits the scan job
	// with refreshed ToAt and counts (MissedDueCount=3, CoalescedMissedCount=2) and preserved FromAt/Reason!
	gapNow = gapStart.Add(360 * time.Second)
	Expect(gapSvc.EvaluateSchedules(ctx)).To(Succeed())
	Expect(gapStore.occurrences).To(HaveLen(2))
	gapScheduleAfterEmptyRetry := gapStore.schedules["library"]
	gapOcc2 := gapStore.occurrences[*gapScheduleAfterEmptyRetry.LastOccurrenceID]
	Expect(gapOcc2.Outcome).To(Equal("triggered"))
	Expect(gapOcc2.UncheckedReason).To(Equal("unobserved_poll_gap"))
	Expect(gapOcc2.UncheckedFromAt).To(Equal(prevPollBeforeEmptyGap.Format(time.RFC3339Nano)))
	Expect(gapOcc2.UncheckedToAt).To(Equal(gapNow.Format(time.RFC3339Nano)))
	Expect(gapOcc2.MissedDueCount).To(Equal(3))
	Expect(gapOcc2.CoalescedMissedCount).To(Equal(2))
	Expect(gapSvc.pendingGap).To(BeEmpty())

	//    (c) Superseded pendingGap cleanup: if an unconsumed pendingGap entry exists for an older revision/due,
	//        the next EvaluateSchedules schedule-snapshot sweep prunes it.
	gapSvc.pendingGap["superseded-occ-id"] = &domain.ScheduleUncheckedWindow{
		ScheduleKey: "library",
		Reason:      "unobserved_poll_gap",
	}
	gapStore.cfg = domain.Configuration{Revision: 3, Value: gapRawCfg}
	gapNow = gapStart.Add(370 * time.Second)
	Expect(gapSvc.EvaluateSchedules(ctx)).To(Succeed())
	Expect(gapSvc.pendingGap).To(BeEmpty())
})

var _ = It("T00902-U3 confines scheduledOwnerAuthority and classifies unchecked windows across service_stopped, unobserved_poll_gap (elapsedSteps=1 and >=2), scheduler_delayed, and on-time ticks", Label("unit"), func() {
	ctx := context.Background()
	store := newFakeSchedulerStore()
	tx := &fakeSchedulerTx{s: store}

	validAuth := scheduledOwnerAuthority{
		ownerID:   store.authState.OwnerID,
		authEpoch: store.authState.AuthEpoch,
		scope:     domain.CredentialScope{Kind: "owner"},
	}
	validReq := domain.Request{
		Key:    domain.OperationKey{PrincipalID: store.authState.OwnerID, OperationID: "occ-1"},
		Method: "POST",
		Target: "/api/v1/scans",
	}
	Expect(validAuth.Authorize(ctx, validReq)).To(Succeed())
	Expect(validAuth.AuthorizeWrite(ctx, tx, validReq)).To(Succeed())

	// Reject empty owner/epoch, workflow scope, wrong principal, empty opID, wrong method/route.
	Expect((scheduledOwnerAuthority{}).Authorize(ctx, validReq)).To(MatchError(domain.ErrDenied))
	Expect((scheduledOwnerAuthority{ownerID: store.authState.OwnerID, authEpoch: "epoch-1", scope: domain.CredentialScope{Kind: "workflow"}}).Authorize(ctx, validReq)).To(MatchError(domain.ErrDenied))
	Expect(validAuth.Authorize(ctx, domain.Request{Key: domain.OperationKey{PrincipalID: "other", OperationID: "occ-1"}, Method: "POST", Target: "/api/v1/scans"})).To(MatchError(domain.ErrDenied))
	Expect(validAuth.Authorize(ctx, domain.Request{Key: domain.OperationKey{PrincipalID: store.authState.OwnerID, OperationID: ""}, Method: "POST", Target: "/api/v1/scans"})).To(MatchError(domain.ErrDenied))
	Expect(validAuth.Authorize(ctx, domain.Request{Key: validReq.Key, Method: "GET", Target: "/api/v1/scans"})).To(MatchError(domain.ErrDenied))
	Expect(validAuth.Authorize(ctx, domain.Request{Key: validReq.Key, Method: "POST", Target: "/api/v1/generations"})).To(MatchError(domain.ErrDenied))

	// Reject stale auth_epoch in AuthorizeWrite.
	staleAuth := scheduledOwnerAuthority{
		ownerID:   store.authState.OwnerID,
		authEpoch: "stale-epoch",
		scope:     domain.CredentialScope{Kind: "owner"},
	}
	Expect(staleAuth.AuthorizeWrite(ctx, tx, validReq)).To(MatchError(domain.ErrDenied))

	// Reject active unreviewed RecoveryHold in AuthorizeWrite with ErrPrecondition.
	store.hold = &domain.RecoveryHold{ID: "hold-1", State: "pending_review"}
	Expect(validAuth.AuthorizeWrite(ctx, tx, validReq)).To(MatchError(domain.ErrPrecondition))
	store.hold = &domain.RecoveryHold{ID: "hold-1", State: "reviewed"}
	Expect(validAuth.AuthorizeWrite(ctx, tx, validReq)).To(Succeed())

	// Unchecked window classification checks.
	svc := New(store, nil, nil, nil)
	lastChecked := "2026-11-18T00:00:00Z"
	sched := domain.MaintenanceScheduleState{
		ScheduleKey:   "library",
		BasisAt:       "2026-11-18T00:00:00Z",
		LastCheckedAt: &lastChecked,
	}
	firstDue := time.Date(2026, 11, 18, 0, 1, 0, 0, time.UTC)

	// (1) Startup reconciliation (startupReconciled=false) with elapsedSteps=1 and elapsedSteps=3 -> service_stopped.
	wStop1 := svc.classifyUncheckedWindow(false, time.Time{}, sched, firstDue, firstDue.Add(2*time.Second), 1)
	Expect(wStop1).NotTo(BeNil())
	Expect(wStop1.Reason).To(Equal("service_stopped"))
	Expect(wStop1.FromAt).To(Equal(lastChecked))
	Expect(wStop1.FirstMissedDueAt).To(Equal(firstDue.Format(time.RFC3339Nano)))
	Expect(wStop1.MissedDueCount).To(Equal(1))
	Expect(wStop1.CoalescedMissedCount).To(Equal(0))

	wStop3 := svc.classifyUncheckedWindow(false, time.Time{}, sched, firstDue, firstDue.Add(2*time.Minute+5*time.Second), 3)
	Expect(wStop3).NotTo(BeNil())
	Expect(wStop3.Reason).To(Equal("service_stopped"))
	Expect(wStop3.MissedDueCount).To(Equal(3))
	Expect(wStop3.CoalescedMissedCount).To(Equal(2))

	// (2) Ordinary on-time single tick (startupReconciled=true, tickGap=1s<=5s, overdueLag=1s<=5s, elapsedSteps=1) -> nil.
	prevTick := firstDue
	wOnTime := svc.classifyUncheckedWindow(true, prevTick, sched, firstDue, firstDue.Add(time.Second), 1)
	Expect(wOnTime).To(BeNil())

	// (3) Inter-tick observation/sleep/clock gap across ONE boundary (elapsedSteps=1, tickGap=20s>5s) -> unobserved_poll_gap with missed=1, coalesced=0, from_at=prevPoll.UTC().
	prevBeforeGap := firstDue.Add(-10 * time.Second)
	nowAfterGap1 := firstDue.Add(10 * time.Second)
	wGap1 := svc.classifyUncheckedWindow(true, prevBeforeGap, sched, firstDue, nowAfterGap1, 1)
	Expect(wGap1).NotTo(BeNil())
	Expect(wGap1.Reason).To(Equal("unobserved_poll_gap"))
	Expect(wGap1.FromAt).To(Equal(prevBeforeGap.Format(time.RFC3339Nano)))
	Expect(wGap1.FirstMissedDueAt).To(Equal(firstDue.Format(time.RFC3339Nano)))
	Expect(wGap1.ToAt).To(Equal(nowAfterGap1.Format(time.RFC3339Nano)))
	Expect(wGap1.MissedDueCount).To(Equal(1))
	Expect(wGap1.CoalescedMissedCount).To(Equal(0))

	// (4) Inter-tick observation gap across MULTIPLE boundaries (elapsedSteps=4, tickGap=4m>5s) -> unobserved_poll_gap with missed=4, coalesced=3.
	nowAfterGap4 := firstDue.Add(3*time.Minute + 30*time.Second)
	wGap4 := svc.classifyUncheckedWindow(true, prevBeforeGap, sched, firstDue, nowAfterGap4, 4)
	Expect(wGap4).NotTo(BeNil())
	Expect(wGap4.Reason).To(Equal("unobserved_poll_gap"))
	Expect(wGap4.MissedDueCount).To(Equal(4))
	Expect(wGap4.CoalescedMissedCount).To(Equal(3))

	// (5) Continuous polling (tickGap=1s<=5s) but evaluation delayed past overdueLatencyTolerance (overdueLag=12s>5s) -> scheduler_delayed.
	nowDelayed := firstDue.Add(12 * time.Second)
	prevContinuous := nowDelayed.Add(-time.Second)
	wDelayed := svc.classifyUncheckedWindow(true, prevContinuous, sched, firstDue, nowDelayed, 1)
	Expect(wDelayed).NotTo(BeNil())
	Expect(wDelayed.Reason).To(Equal("scheduler_delayed"))
	Expect(wDelayed.FromAt).To(Equal(firstDue.Format(time.RFC3339Nano)))
})

var _ = It("T00902-U4 enforces single-flight PollSchedules concurrency <= 1 and settles cleanly on StopSchedules when Phase 2 is blocked on a barrier", Label("unit"), func() {
	ctx := context.Background()
	store := newFakeSchedulerStore()
	var cfgMap map[string]any
	Expect(json.Unmarshal(store.cfg.Value, &cfgMap)).To(Succeed())
	maint := cfgMap["maintenance"].(map[string]any)
	maint["scope"] = "selected_projects"
	maint["project_ids"] = []any{"proj-1"}
	maint["auto_apply"].(map[string]any)["freshness_assessment"] = "disabled"
	maint["schedule"] = map[string]any{
		"mode":             "interval",
		"interval_seconds": 60,
		"cron":             nil,
		"timezone":         "UTC",
	}
	raw, _ := json.Marshal(cfgMap)
	store.cfg = domain.Configuration{Revision: 2, Value: raw}

	t0 := time.Date(2026, 11, 18, 2, 0, 0, 0, time.UTC)
	nowVal := t0
	svc := New(store, nil, nil, nil)
	svc.Now = func() time.Time { return nowVal }
	Expect(svc.SyncSchedules(ctx)).To(Succeed())

	initialDue := *store.schedules["library"].NextDueAt

	// Advance clock past next_due_at so the library schedule is due.
	nowVal = t0.Add(65 * time.Second)

	phase2Entered := make(chan struct{})
	phase2Exited := make(chan struct{})
	var activePhase2 atomic.Int32
	var maxConcurrent atomic.Int32
	var totalPhase2Calls atomic.Int32

	svc.OnSchedulePhase2 = func(pCtx context.Context, _, _ string) {
		cur := activePhase2.Add(1)
		totalPhase2Calls.Add(1)
		for {
			prev := maxConcurrent.Load()
			if cur <= prev || maxConcurrent.CompareAndSwap(prev, cur) {
				break
			}
		}
		select {
		case <-phase2Entered:
		default:
			close(phase2Entered)
		}
		<-pCtx.Done()
		activePhase2.Add(-1)
		close(phase2Exited)
	}

	// First PollSchedules launches the single-flight worker and returns immediately.
	Expect(svc.PollSchedules(ctx)).To(Succeed())
	Eventually(phase2Entered, 2*time.Second).Should(BeClosed())

	// Subsequent PollSchedules ticks while Phase 2 is blocked return immediately and do NOT spawn a second worker.
	for i := 0; i < 5; i++ {
		nowVal = nowVal.Add(2 * time.Second)
		Expect(svc.PollSchedules(ctx)).To(Succeed())
	}
	Expect(maxConcurrent.Load()).To(Equal(int32(1)))
	Expect(totalPhase2Calls.Load()).To(Equal(int32(1)))

	// StopSchedules cancels the in-flight worker and waits for it to settle cleanly.
	Expect(svc.StopSchedules()).To(Succeed())
	Expect(phase2Exited).To(BeClosed())
	Expect(activePhase2.Load()).To(Equal(int32(0)))

	// Because Phase 3 was not reached before StopSchedules, next_due_at and schedule_occurrences remain uncommitted.
	Expect(*store.schedules["library"].NextDueAt).To(Equal(initialDue))
	Expect(store.occurrences).To(BeEmpty())
})
