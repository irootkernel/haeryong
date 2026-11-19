package scan

import (
	"context"
	"encoding/json"
	"fmt"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appauth "haeryong.local/haeryong/internal/application/auth"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"sort"
	"strings"
	"time"
)

// The embedded port fails if a report accidentally invokes a source/provider or
// mutating method. Only this metadata read closure is supplied by the fixture.
type reportTestTx struct {
	app.WriteTx
	job           domain.Job
	run           domain.ScanRun
	library       domain.Library
	project       domain.Project
	cvs           []domain.ScanCapturedVersion
	items         []domain.JobItem
	findings      []domain.Finding
	links         []domain.GenerationLink
	drafts        map[string]domain.Draft
	reviews       map[string]domain.Review
	sets          []domain.CoverageSet
	units         []domain.RequiredUnit
	contributions []domain.AssessmentUnit
	attempts      map[string]string
	hidden        map[string]bool
	jobReads      int
	latest        map[string]string
	bases         map[string]domain.FindingDecisionBasis
	choice        domain.FindingDecision
	memberReads   int
	unitReads     int
	batchReads    int
}

func (t *reportTestTx) AuthState() (domain.AuthState, error) {
	return domain.AuthState{OwnerID: "owner", LibraryID: "lib", AuthEpoch: "epoch"}, nil
}
func (t *reportTestTx) SessionByHash(string) (domain.Session, error) {
	return domain.Session{ID: "session", PrincipalID: "owner", LibraryID: "lib", AuthEpoch: "epoch"}, nil
}
func (t *reportTestTx) Library() (domain.Library, error)       { return t.library, nil }
func (t *reportTestTx) Job(string) (domain.Job, error)         { t.jobReads++; return t.job, nil }
func (t *reportTestTx) ScanRun(string) (domain.ScanRun, error) { return t.run, nil }
func (t *reportTestTx) SaveScanReportSnapshot(_ string, r domain.ScanReport) error {
	t.run.Report = r
	raw, _ := json.Marshal(r)
	t.job.Result = raw
	return nil
}
func (t *reportTestTx) Scope(string) (domain.ScopeState, error) {
	return domain.ScopeState{Project: t.project}, nil
}
func (t *reportTestTx) Document(id string) (domain.Document, error) {
	if t.hidden[id] {
		return domain.Document{}, domain.ErrNotFound
	}
	return domain.Document{ID: id, ProjectID: "p", Lifecycle: "active", LatestVersionID: t.latest[id]}, nil
}
func (t *reportTestTx) PublishedVersion(id string) (domain.Version, error) {
	if t.hidden[id] {
		return domain.Version{}, domain.ErrNotFound
	}
	return domain.Version{ID: id, DocumentID: "d-" + id}, nil
}
func (t *reportTestTx) TombstonedVersion(id string) (bool, error) { return t.hidden[id], nil }
func (t *reportTestTx) ScanCapturedVersions(_ string, after, n int) ([]domain.ScanCapturedVersion, error) {
	t.memberReads++
	out := []domain.ScanCapturedVersion{}
	for _, v := range t.cvs {
		if v.VersionOrdinal > after && len(out) < n {
			out = append(out, v)
		}
	}
	return out, nil
}
func (t *reportTestTx) JobItems(_ string, after, n int) ([]domain.JobItem, error) {
	out := []domain.JobItem{}
	for _, v := range t.items {
		if v.Ordinal > after && len(out) < n {
			out = append(out, v)
		}
	}
	return out, nil
}
func (t *reportTestTx) JobFindings(f domain.FindingFilter, at, id string) ([]domain.Finding, error) {
	out := []domain.Finding{}
	for _, v := range t.findings {
		if (v.CreatedAt > at || v.CreatedAt == at && v.ID > id) && len(out) < f.Limit {
			out = append(out, v)
		}
	}
	return out, nil
}
func (t *reportTestTx) Finding(id string) (domain.Finding, error) {
	for _, v := range t.findings {
		if v.ID == id {
			return v, nil
		}
	}
	return domain.Finding{}, domain.ErrNotFound
}
func (t *reportTestTx) GenerationLinks(_ string, after string, n int) ([]domain.GenerationLink, error) {
	out := []domain.GenerationLink{}
	for _, v := range t.links {
		if v.DraftID > after && len(out) < n {
			out = append(out, v)
		}
	}
	return out, nil
}
func (t *reportTestTx) Draft(id string) (domain.Draft, error) { return t.drafts[id], nil }
func (t *reportTestTx) Review(_, id string) (domain.Review, error) {
	v, ok := t.reviews[id]
	if !ok {
		return v, domain.ErrNotFound
	}
	return v, nil
}
func (t *reportTestTx) MaintenanceAttempts(string) (map[string]string, error) { return t.attempts, nil }
func (t *reportTestTx) FindingDecisionBasis(id string) (domain.FindingDecisionBasis, bool, error) {
	v, ok := t.bases[id]
	return v, ok, nil
}
func (t *reportTestTx) FindingDecision(string) (domain.FindingDecision, bool, error) {
	return t.choice, true, nil
}
func (t *reportTestTx) ScanFindingSummary(string) (domain.ScanFindingSummary, error) {
	v := domain.ScanFindingSummary{Total: len(t.findings)}
	for _, f := range t.findings {
		switch f.Status {
		case "proposed":
			v.Proposed++
		case "applied":
			v.Applied++
		case "rejected":
			v.Rejected++
		case "stale":
			v.Stale++
		case "blocked":
			v.Blocked++
		case "undone":
			v.Undone++
		}
	}
	return v, nil
}
func (t *reportTestTx) MaintenanceAssessmentUnits(_, version string) ([]domain.AssessmentUnit, error) {
	t.unitReads++
	if version != "v" {
		return nil, nil
	}
	return t.contributions, nil
}
func (t *reportTestTx) MaintenanceAssessmentUnitsByVersion(string) (map[string][]domain.AssessmentUnit, error) {
	t.batchReads++
	out := map[string][]domain.AssessmentUnit{}
	if len(t.contributions) > 0 {
		out["v"] = t.contributions
	}
	return out, nil
}
func (t *reportTestTx) CoverageSetsByVersion(string, string) ([]domain.CoverageSet, error) {
	return t.sets, nil
}
func (t *reportTestTx) MaintenanceIntentsByScan(string) ([]domain.MaintenanceIntent, error) {
	return nil, nil
}
func (t *reportTestTx) RequiredUnits(set, kind, page, region string, n int) ([]domain.RequiredUnit, error) {
	out := []domain.RequiredUnit{}
	after := kind + "\x00" + page + "\x00" + region
	for _, v := range t.units {
		if v.CoverageSetID == set && v.Kind+"\x00"+v.PagePath+"\x00"+v.RegionID > after && len(out) < n {
			out = append(out, v)
		}
	}
	return out, nil
}

type reportTestStore struct {
	app.Store
	tx *reportTestTx
}

func (s reportTestStore) Write(_ context.Context, fn func(app.WriteTx) error) error { return fn(s.tx) }

func newReportTest() (*Service, *reportTestTx, string) {
	t := &reportTestTx{library: domain.Library{ID: "lib", RuntimeGeneration: "runtime"}, project: domain.Project{ID: "p", Lifecycle: "active", PermissionsRevision: 1}, drafts: map[string]domain.Draft{}, reviews: map[string]domain.Review{}, attempts: map[string]string{}, hidden: map[string]bool{}}
	t.run = domain.ScanRun{JobID: "scan", ScopeHash: "fixed", UpdatedAt: "before", Report: domain.ScanReport{Captured: domain.ScanDenominator{Versions: 321}}}
	raw, _ := json.Marshal(t.run.Report)
	t.job = domain.Job{ID: "scan", Kind: "scan", Revision: 1, State: "completed", Result: raw}
	store := reportTestStore{tx: t}
	a := appauth.New(store)
	s := &Service{Store: store, Auth: a, Now: func() time.Time { return time.Date(2026, 11, 11, 1, 2, 3, 0, time.UTC) }}
	return s, t, strings.Repeat("a", 64)
}

var _ = It("T06REPORT preserves every source-less excluded hidden and unattempted ordinal beyond one batch", Label("unit"), func() {
	s, tx, token := newReportTest()
	for i := 1; i <= 321; i++ {
		v := fmt.Sprintf("v%03d", i)
		reason := ""
		if i%3 == 0 {
			reason = "source_missing"
		}
		if i%5 == 0 {
			tx.hidden[v] = true
		}
		tx.cvs = append(tx.cvs, domain.ScanCapturedVersion{VersionOrdinal: i, ProjectID: "p", DocumentID: "d-" + v, VersionID: v, UnitCount: 2, ExclusionReason: reason, EnumState: "pending"})
		tx.items = append(tx.items, domain.JobItem{Ordinal: i, ProjectID: "p", DocumentID: "d-" + v, VersionID: v, UnitKind: "page", PagePath: "private.html", State: "skipped", Reason: "run_budget_exhausted"})
	}
	ctx := context.Background()
	seen := 0
	o := MaintenancePageOptions{Limit: 17}
	for {
		p, e := s.JobMembers(ctx, token, "scan", o)
		Expect(e).NotTo(HaveOccurred())
		for _, r := range p.Items {
			seen++
			Expect(r.Ordinal).To(Equal(seen))
			Expect(r.RequiredUnits).To(Equal(2))
			if seen%5 == 0 {
				Expect(r.Availability).To(Equal("unavailable"))
				Expect(r.VersionID).To(BeNil())
				Expect(r.Coverage).To(MatchJSON("null"))
			} else {
				Expect(r.VersionID).NotTo(BeNil())
			}
		}
		if p.NextCursor == nil {
			break
		}
		o.Cursor = *p.NextCursor
	}
	Expect(seen).To(Equal(321))
	seen = 0
	o = MaintenancePageOptions{Limit: 19}
	for {
		p, e := s.JobItems(ctx, token, "scan", o)
		Expect(e).NotTo(HaveOccurred())
		for _, r := range p.Items {
			seen++
			Expect(r.Ordinal).To(Equal(seen))
			if seen%5 == 0 {
				Expect(r.PagePath).To(BeNil())
				Expect(r.Reason).To(BeNil())
			} else {
				Expect(*r.Reason).To(Equal("run_budget_exhausted"))
			}
		}
		if p.NextCursor == nil {
			break
		}
		o.Cursor = *p.NextCursor
	}
	Expect(seen).To(Equal(321))
})

var _ = It("T06REPORT rejects cross-resource filter permission runtime and library cursor reuse", Label("unit"), func() {
	s, tx, token := newReportTest()
	for i := 1; i <= 2; i++ {
		tx.cvs = append(tx.cvs, domain.ScanCapturedVersion{VersionOrdinal: i, ProjectID: "p", DocumentID: "d-v", VersionID: "v"})
	}
	p, e := s.JobMembers(context.Background(), token, "scan", MaintenancePageOptions{Limit: 1})
	Expect(e).NotTo(HaveOccurred())
	Expect(p.NextCursor).NotTo(BeNil())
	o := MaintenancePageOptions{Limit: 1, Cursor: *p.NextCursor}
	_, e = s.JobItems(context.Background(), token, "scan", o)
	Expect(e).To(HaveOccurred())
	o.Impact = "reviewed"
	_, e = s.JobMembers(context.Background(), token, "scan", o)
	Expect(e).To(HaveOccurred())
	o.Impact = ""
	for _, change := range []func(){func() { tx.project.PermissionsRevision++ }, func() { tx.library.RuntimeGeneration = "other" }, func() { tx.library.ID = "other" }, func() { tx.hidden["v"] = true }} {
		change()
		_, e = s.JobMembers(context.Background(), token, "scan", o)
		Expect(e).To(HaveOccurred())
	}
})

var _ = It("T06REPORT counts distinct linked retries actual attempts and exact Reviewed impact provenance without transfer", Label("unit"), func() {
	s, tx, token := newReportTest()
	tx.cvs = []domain.ScanCapturedVersion{{VersionOrdinal: 1, ProjectID: "p", DocumentID: "d-v", VersionID: "v"}}
	for i, kind := range []string{"new_version_proposal", "new_document_proposal", "related_explanation", "freshness_assessment", "new_version_proposal"} {
		fid := fmt.Sprintf("f%d", i)
		status := "proposed"
		if i == 4 {
			status = "rejected"
		}
		f := domain.Finding{ID: fid, Kind: kind, JobID: "scan", ProjectID: "p", VersionID: nullableStr("v"), Status: status, CreatedAt: fid, Proposal: json.RawMessage(`{}`)}
		if i == 3 {
			f.Evidence = json.RawMessage(`{"units":[{"discrepancy":"changed claim","citations":[{}]}]}`)
		}
		tx.findings = append(tx.findings, f)
	}
	for i, admission := range []string{"scan_policy", "owner_selected", "owner_retry"} {
		id := fmt.Sprintf("draft%d", i)
		tx.links = append(tx.links, domain.GenerationLink{DraftLineage: domain.DraftLineage{FindingID: "f0", AdmissionKind: admission}, DraftID: id})
		tx.drafts[id] = domain.Draft{ID: id, ProjectID: "p", DocumentID: nullableStr("d-v"), BaseVersionID: nullableStr("v"), State: []string{"failed", "published", "rejected"}[i]}
	}
	tx.attempts = map[string]string{"auto": "scan_policy", "explicit": "owner_selected", "retry": "owner_retry"}
	at := "2026-11-11T01:00:00Z"
	tx.reviews["v"] = domain.Review{State: "reviewed", Revision: 7, ReviewedAt: &at}
	c, impact, e := maintenanceCurrent(tx, domain.Session{PrincipalID: "owner", Scope: domain.CredentialScope{Kind: "owner"}}, tx.run, at)
	Expect(e).NotTo(HaveOccurred())
	Expect(c.Drafts).To(Equal(3))
	Expect(c.DraftsByState["published"]).To(Equal(1))
	Expect(c.ProviderAttempts).To(Equal(3))
	Expect(c.AutomaticAttempts).To(Equal(1))
	Expect(c.ExplicitAttempts).To(Equal(2))
	Expect(c.Usage).To(MatchJSON("null"))
	Expect(c.AffectedReviewedVersions).To(Equal(1))
	Expect(impact["v"]).To(HaveLen(4))
	for _, p := range impact["v"] {
		Expect(p.ReviewRevision).To(Equal(int64(7)))
		Expect(p.ReviewedAt).To(Equal(&at))
		Expect(valueOrEmpty(p.FindingID)).NotTo(BeElementOf("f1", "f2", "f4"))
	}
	Expect(tx.reviews).To(HaveLen(1))
	run := tx.run
	Expect(CaptureMaintenanceSnapshot(tx, &run, 5, at, true)).To(Succeed())
	before := string(tx.job.Result)
	tx.reviews["v"] = domain.Review{State: "unreviewed", Revision: 8}
	c, impact, e = maintenanceCurrent(tx, domain.Session{PrincipalID: "owner", Scope: domain.CredentialScope{Kind: "owner"}}, tx.run, at)
	Expect(e).NotTo(HaveOccurred())
	Expect(c.AffectedReviewedVersions).To(BeZero())
	Expect(impact).To(BeEmpty())
	Expect(c.Drafts).To(Equal(3))
	r, e := s.MaintenanceReport(context.Background(), token, "scan")
	Expect(e).NotTo(HaveOccurred())
	Expect(r.RunSnapshot.AffectedReviewedVersions).To(Equal(1))
	Expect(r.Current.AffectedReviewedVersions).To(BeZero())
	Expect(string(tx.job.Result)).To(Equal(before))
	Expect(tx.reviews).To(HaveLen(1))
})

var _ = It("T06REPORT keeps legacy unknown and freezes all measured terminal totals across later owner state", Label("unit"), func() {
	s, tx, token := newReportTest()
	ctx := context.Background()
	legacy, e := s.MaintenanceReport(ctx, token, "scan")
	Expect(e).NotTo(HaveOccurred())
	Expect(legacy.SnapshotBasis.Kind).To(Equal("legacy_unmeasured"))
	Expect(legacy.SnapshotBasis.AsOf).To(BeNil())
	Expect(legacy.SnapshotBasis.MetricKnown["drafts"]).To(BeFalse())
	Expect(legacy.RunSnapshot.Captured.Versions).To(Equal(321))
	tx.attempts["auto"] = "scan_policy"
	run := tx.run
	Expect(CaptureMaintenanceSnapshot(tx, &run, 9, "2026-11-11T01:00:00Z", true)).To(Succeed())
	tx.run = run
	raw, _ := json.Marshal(run.Report)
	tx.job.Result = raw
	before := string(raw)
	tx.attempts["explicit"] = "owner_retry"
	next := run
	next.Report.ProviderAttempts = 99
	Expect(CaptureMaintenanceSnapshot(tx, &next, 10, "later", true)).To(Succeed())
	Expect(next.Report.ProviderAttempts).To(Equal(1))
	r, e := s.MaintenanceReport(ctx, token, "scan")
	Expect(e).NotTo(HaveOccurred())
	Expect(r.RunSnapshot.ProviderAttempts).To(Equal(1))
	Expect(r.Current.ProviderAttempts).To(Equal(2))
	Expect(r.SnapshotBasis.RunRevision).To(Equal(int64(9)))
	Expect(string(tx.job.Result)).To(Equal(before))
	Expect(r.MembersURL).To(Equal("/api/v1/jobs/scan/members"))
})

var _ = It("T06REPORT coverage matches full target kind page region tuples and never borrows another target", Label("unit"), func() {
	_, tx, _ := newReportTest()
	tx.sets = []domain.CoverageSet{{ID: "full", TargetSetID: "target", Origin: "freshness:scan", UnitKind: "region"}}
	tx.units = []domain.RequiredUnit{{CoverageSetID: "full", TargetSetID: "target", Kind: "region", PagePath: "a.html", RegionID: "same"}, {CoverageSetID: "full", TargetSetID: "target", Kind: "region", PagePath: "b.html", RegionID: "same"}}
	sort.Slice(tx.units, func(i, j int) bool { return tx.units[i].PagePath < tx.units[j].PagePath })
	tx.contributions = []domain.AssessmentUnit{{TargetSetID: "target", Kind: "region", PagePath: "a.html", RegionID: "same", Outcome: "assessed"}, {TargetSetID: "other", Kind: "region", PagePath: "b.html", RegionID: "same", Outcome: "assessed"}}
	raw, e := memberCoverage(tx, "scan", "v")
	Expect(e).NotTo(HaveOccurred())
	var v map[string]any
	Expect(json.Unmarshal(raw, &v)).To(Succeed())
	Expect(v["eligible"]).To(Equal(float64(2)))
	Expect(v["assessed"]).To(Equal(float64(1)))
	Expect(v["complete"]).To(BeFalse())
	Expect(v["units_url"]).To(ContainSubstring("coverage_set_id=full"))
})

var _ = It("T06REPORT denies absent credentials before disclosing job existence", Label("unit"), func() {
	s, tx, _ := newReportTest()
	_, e := s.MaintenanceReport(context.Background(), "", "missing")
	Expect(e).To(HaveOccurred())
	Expect(tx.jobReads).To(BeZero())
})

var _ = It("T06REPORT snapshot counts actual overlay identities once while retaining every finding row", Label("unit"), func() {
	_, tx, _ := newReportTest()
	for i := 0; i < 302; i++ {
		id := fmt.Sprintf("f%04d", i)
		tx.findings = append(tx.findings, domain.Finding{ID: id, CreatedAt: id, Kind: "related_explanation", Status: "applied", AppliedRef: json.RawMessage(`{"overlay_id":"one-effect"}`)})
	}
	run := tx.run
	Expect(snapshotFindingCounts(tx, &run)).To(Succeed())
	Expect(run.Report.Findings.Total).To(Equal(302))
	Expect(run.Report.Findings.Applied).To(Equal(302))
	Expect(run.Report.Overlays.Applied).To(Equal(1))
})

var _ = It("T06REPORT automatic admission refusal keeps an otherwise current owner update in Reviewed impact without changing the blocked finding", Label("unit"), func() {
	_, tx, _ := newReportTest()
	tx.latest = map[string]string{"d-v": "v"}
	tx.bases = map[string]domain.FindingDecisionBasis{"f": {Key: "key", OwnerRevision: 3}}
	tx.choice = domain.FindingDecision{Revision: 3}
	tx.run.PermissionsRevisions = map[string]int64{"p": 1}
	tx.reviews["v"] = domain.Review{State: "reviewed", Revision: 2}
	f := domain.Finding{ID: "f", JobID: "scan", Kind: "new_version_proposal", ProjectID: "p", DocumentID: nullableStr("d-v"), VersionID: nullableStr("v"), Status: "blocked", Proposal: json.RawMessage(`{"origin_unit":{"project_id":"p","document_id":"d-v","version_id":"v"}}`)}
	for _, reason := range []string{"generation_admission_refused", "generation_unavailable", "provider_attempt_budget_exhausted", "run_budget_exhausted", "quota_exhausted", "provider_budget_exhausted", "usage_not_allowed", "source_authority_changed"} {
		f.Reason = reason
		tx.findings = []domain.Finding{f}
		counts, impacts, err := maintenanceCurrent(tx, domain.Session{PrincipalID: "owner", Scope: domain.CredentialScope{Kind: "owner"}}, tx.run, "2026-11-12T00:00:00Z")
		Expect(err).NotTo(HaveOccurred())
		if reason == "source_authority_changed" {
			Expect(counts.AffectedReviewedVersions).To(BeZero())
		} else {
			Expect(counts.AffectedReviewedVersions).To(Equal(1))
			Expect(impacts["v"]).To(HaveLen(1))
			Expect(impacts["v"][0].Kind).To(Equal("actionable_new_version"))
		}
		Expect(tx.findings[0]).To(Equal(f))
	}
})

type budgetStatusTestTx struct {
	app.WriteTx
	sentCount int
	children  map[string]domain.Job
	attempts  map[string][]domain.ProviderAttempt
}

func (t *budgetStatusTestTx) ScanProviderAttemptCount(string, string) (int, error) {
	return t.sentCount, nil
}
func (t *budgetStatusTestTx) MaintenanceIntentsByScan(string) ([]domain.MaintenanceIntent, error) {
	out := make([]domain.MaintenanceIntent, 0, len(t.children))
	for id := range t.children {
		out = append(out, domain.MaintenanceIntent{JobID: id, ScanJobID: "scan", ItemID: "item-" + id})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].JobID < out[j].JobID })
	return out, nil
}
func (t *budgetStatusTestTx) GenerationLinks(string, string, int) ([]domain.GenerationLink, error) {
	return nil, nil
}
func (t *budgetStatusTestTx) Job(id string) (domain.Job, error) {
	j, ok := t.children[id]
	if !ok {
		return domain.Job{}, domain.ErrNotFound
	}
	return j, nil
}
func (t *budgetStatusTestTx) ProviderAttempts(id string) ([]domain.ProviderAttempt, error) {
	return t.attempts[id], nil
}

var _ = It("T00903 EP02 keeps cap-1 queued-to-sent-to-settled non-exhausted while in flight and marks exhausted only after settlement", Label("unit"), func() {
	btx := &budgetStatusTestTx{
		sentCount: 0,
		children: map[string]domain.Job{
			"c1": {ID: "c1", Kind: "maintenance", ParentID: "scan", State: "queued", AttemptGeneration: 1},
		},
		attempts: map[string][]domain.ProviderAttempt{},
	}
	// Stage 1: c1 is queued before send (cap=1): blocks a second child admission, allow c1 itself to send, not exhausted.
	sent, res, canAdmitOther, exhausted, err := app.ScanAttemptBudgetStatus(btx, "scan", "", "", 1)
	Expect(err).NotTo(HaveOccurred())
	Expect(sent).To(Equal(0))
	Expect(res).To(Equal(1))
	Expect(canAdmitOther).To(BeFalse())
	Expect(exhausted).To(BeFalse())

	_, _, canSendSelf, exhaustedSelf, err := app.ScanAttemptBudgetStatus(btx, "scan", "c1", "", 1)
	Expect(err).NotTo(HaveOccurred())
	Expect(canSendSelf).To(BeTrue())
	Expect(exhaustedSelf).To(BeFalse())

	// Stage 2: c1 crosses beforeSend (sentCount=1, running in flight): still NOT exhausted while awaiting settlement.
	btx.sentCount = 1
	btx.children["c1"] = domain.Job{ID: "c1", Kind: "maintenance", ParentID: "scan", State: "running", AttemptGeneration: 2}
	btx.attempts["c1"] = []domain.ProviderAttempt{{ID: "a1", JobID: "c1", Generation: 2, ApplyGeneration: 2, State: "running", MayHaveDispatched: true}}
	sent, res, canAdmitOther, exhausted, err = app.ScanAttemptBudgetStatus(btx, "scan", "", "", 1)
	Expect(err).NotTo(HaveOccurred())
	Expect(sent).To(Equal(1))
	Expect(res).To(Equal(0))
	Expect(canAdmitOther).To(BeFalse())
	Expect(exhausted).To(BeFalse())

	// Stage 3: c1 settles (completed): now settled budget exhaustion is true.
	btx.children["c1"] = domain.Job{ID: "c1", Kind: "maintenance", ParentID: "scan", State: "completed", AttemptGeneration: 2}
	btx.attempts["c1"] = []domain.ProviderAttempt{{ID: "a1", JobID: "c1", Generation: 2, ApplyGeneration: 2, State: "result_saved", MayHaveDispatched: true}}
	sent, res, canAdmitOther, exhausted, err = app.ScanAttemptBudgetStatus(btx, "scan", "", "", 1)
	Expect(err).NotTo(HaveOccurred())
	Expect(sent).To(Equal(1))
	Expect(res).To(Equal(0))
	Expect(canAdmitOther).To(BeFalse())
	Expect(exhausted).To(BeTrue())
})

var _ = It("T06REPORT current actionable impact refuses moved bases cancelled scans changed permission or rejected owner basis", Label("unit"), func() {
	_, tx, _ := newReportTest()
	tx.latest = map[string]string{"d-v": "v"}
	tx.bases = map[string]domain.FindingDecisionBasis{"f": {Key: "key", OwnerRevision: 3}}
	tx.choice = domain.FindingDecision{Revision: 3}
	run := tx.run
	run.PermissionsRevisions = map[string]int64{"p": 1}
	f := domain.Finding{ID: "f", ProjectID: "p", DocumentID: nullableStr("d-v"), VersionID: nullableStr("v"), Proposal: json.RawMessage(`{"origin_unit":{"project_id":"p","document_id":"d-v","version_id":"v"}}`)}
	ok, e := reportActionableUpdate(tx, run, f)
	Expect(e).NotTo(HaveOccurred())
	Expect(ok).To(BeTrue())
	tx.latest["d-v"] = "successor"
	ok, e = reportActionableUpdate(tx, run, f)
	Expect(e).NotTo(HaveOccurred())
	Expect(ok).To(BeFalse())
	tx.latest["d-v"] = "v"
	tx.choice.Action = "reject"
	ok, e = reportActionableUpdate(tx, run, f)
	Expect(e).NotTo(HaveOccurred())
	Expect(ok).To(BeFalse())
	tx.choice.Action = ""
	tx.project.PermissionsRevision++
	ok, e = reportActionableUpdate(tx, run, f)
	Expect(e).NotTo(HaveOccurred())
	Expect(ok).To(BeFalse())
	tx.project.PermissionsRevision--
	tx.job.CancelRequested = true
	ok, e = reportActionableUpdate(tx, run, f)
	Expect(e).NotTo(HaveOccurred())
	Expect(ok).To(BeFalse())
})

type downshiftNumericTestTx struct {
	app.WriteTx
}

func (downshiftNumericTestTx) Configuration() (domain.Configuration, error) {
	return domain.Configuration{Value: json.RawMessage(`{
		"maintenance": {
			"max_concurrent_ai_jobs": 3,
			"max_provider_attempts_per_run": 20,
			"max_run_seconds": 120
		},
		"projects": {
			"captured-sibling": {"maintenance": {
				"max_concurrent_ai_jobs": 1,
				"max_provider_attempts_per_run": 2,
				"max_run_seconds": 11
			}}
		}
	}`)}, nil
}

var _ = It("T00903 DOWN02 a child project's occupancy selection cannot narrow its parent's current numeric policy", Label("unit"), func() {
	run := domain.ScanRun{
		RequestedScope: domain.ScanRequestedScope{
			ProjectIDs: []string{"child-project", "captured-sibling"},
		},
		EffectivePolicy: domain.ScanPolicySnapshot{
			MaxConcurrentAIJobs: 3, MaxProviderAttemptsPerRun: 20, MaxRunSeconds: 120,
		},
	}
	tx := downshiftNumericTestTx{}
	childProjects, err := app.CapturedScanProjectIDs(tx, run, "child-project")
	Expect(err).NotTo(HaveOccurred())
	Expect(childProjects).To(Equal([]string{"child-project"}))
	concurrency, attempts, seconds, err := app.EffectiveScanNumericBounds(tx, run, childProjects...)
	Expect(err).NotTo(HaveOccurred())
	Expect([]int{concurrency, attempts, seconds}).To(Equal([]int{1, 2, 11}))
})

var _ = It("T00903 DOWN03 two admitted automatic reservations at cap two leave one legal send after the cap becomes one", Label("unit"), func() {
	tx := &budgetStatusTestTx{
		children: map[string]domain.Job{
			"first-child":  {ID: "first-child", Kind: "maintenance", ParentID: "scan", State: "running", AttemptGeneration: 2},
			"second-child": {ID: "second-child", Kind: "generation", ParentID: "scan", State: "running", AttemptGeneration: 2},
		},
		attempts: map[string][]domain.ProviderAttempt{},
	}
	// The fake has no generation lineage; model two otherwise equivalent maintenance children.
	job := tx.children["second-child"]
	job.Kind = "maintenance"
	tx.children[job.ID] = job
	_, _, first, _, firstErr := app.ScanAttemptBudgetStatus(tx, "scan", "first-child", "", 1)
	_, _, second, _, secondErr := app.ScanAttemptBudgetStatus(tx, "scan", "second-child", "", 1)
	Expect(firstErr).NotTo(HaveOccurred())
	Expect(secondErr).NotTo(HaveOccurred())
	Expect(first).To(BeTrue(), "the first eligible durable job may take the sole allowance")
	Expect(second).To(BeFalse(), "an oversubscribed sibling must wait")
	_, _, additional, _, err := app.ScanAttemptBudgetStatus(tx, "scan", "", "", 1)
	Expect(err).NotTo(HaveOccurred())
	Expect(additional).To(BeFalse(), "a new admission cannot displace existing reservations")
	tx.sentCount = 1
	tx.attempts["first-child"] = []domain.ProviderAttempt{{
		ID: "attempt-one", JobID: "first-child", Generation: 2, State: "running", MayHaveDispatched: true,
	}}
	_, _, second, exhausted, err := app.ScanAttemptBudgetStatus(tx, "scan", "second-child", "", 1)
	Expect(err).NotTo(HaveOccurred())
	Expect(second).To(BeFalse(), "the acknowledged first send consumed the allowance")
	Expect(exhausted).To(BeFalse(), "in-flight sent work still has to settle")
})
