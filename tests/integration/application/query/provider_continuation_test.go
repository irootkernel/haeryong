package query_test

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type noopContinuationDriver struct {
	executes, lookups int
}

func (d *noopContinuationDriver) Execute(context.Context, domain.ProviderAttempt, []domain.ProviderInput, func() error, func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.executes++
	return work.ProviderOutcome{State: "outcome_unknown"}, nil
}
func (*noopContinuationDriver) Cancel(context.Context, domain.ProviderAttempt) error { return nil }
func (d *noopContinuationDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	d.lookups++
	return work.ProviderOutcome{State: "cancelled", Reason: "cancel_confirmed"}, nil
}

type continuationReadBoundary struct {
	*intMemStore
	resultHash  string
	beforeClaim func() error
	returned    chan struct{}
}

func (b continuationReadBoundary) Read(ctx context.Context, o domain.Object, pin domain.Pin, consume func(io.ReadSeeker) error) error {
	if o.Hash == b.resultHash && b.returned != nil {
		defer close(b.returned)
	}
	return b.intMemStore.Read(ctx, o, pin, func(reader io.ReadSeeker) error {
		if o.Hash == b.resultHash && b.beforeClaim != nil {
			if e := b.beforeClaim(); e != nil {
				return e
			}
		}
		return consume(reader)
	})
}

func seedSavedProviderAttempt(f *intFixture) (domain.ProviderAttempt, domain.Object, domain.Object) {
	GinkgoHelper()
	sourceObj, err := f.store.Put(ctx, strings.NewReader("exact captured continuation source"), func(app.WriteTx, domain.Object) error { return nil })
	Expect(err).NotTo(HaveOccurred())
	job, attempt, targetID, readID := key(), key(), key(), key()
	var a domain.ProviderAttempt
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		owner, e := tx.AuthState()
		if e != nil {
			return e
		}
		lib, e := tx.Library()
		if e != nil {
			return e
		}
		project, e := tx.Scope(f.project)
		if e != nil {
			return e
		}
		if e = tx.PutTargetSet(domain.TargetSet{ID: targetID, ProjectID: f.project, RequestedSelection: []byte(`{"kind":"pinned"}`), TargetsJSON: []byte(`[]`), CapturedAt: "fixture"}); e != nil {
			return e
		}
		if e = tx.PutCapturedRead(domain.CapturedRead{ID: readID, TargetSetID: targetID, Basis: "project_source", SourceJSON: []byte(`{}`), LocationJSON: []byte(`{}`), BytesSHA: sourceObj.Hash, ConfigRevision: 1, PermissionsRevision: project.Project.PermissionsRevision, CreatedAt: "fixture"}); e != nil {
			return e
		}
		target, _ := json.Marshal(map[string]string{"project_id": f.project})
		scope, _ := json.Marshal(domain.ProviderScope{PrincipalID: owner.OwnerID, AuthEpoch: owner.AuthEpoch, Target: target, TargetSetID: targetID, ReadIDs: []string{readID}, RequestSHA: strings.Repeat("f", 64)})
		if e = tx.CreateJob(domain.Job{ID: job, Kind: "question", Scope: scope, Permissions: map[string]int64{f.project: project.Project.PermissionsRevision}}); e != nil {
			return e
		}
		j, e := tx.ClaimJob(job)
		if e != nil {
			return e
		}
		a = domain.ProviderAttempt{ID: attempt, JobID: job, Generation: j.AttemptGeneration, State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: strings.Repeat("f", 64), TargetSetID: targetID}
		if e = tx.PrepareProviderAttempt(a, []domain.ProviderInput{{AttemptID: attempt, ReadID: readID, Hash: sourceObj.Hash}}); e != nil {
			return e
		}
		if e = tx.DispatchProviderAttempt(attempt); e != nil {
			return e
		}
		return tx.ObserveProviderAttempt(attempt, "running", "saved-turn", "saved-thread", "")
	})).To(Succeed())
	resultObj, err := f.store.Put(ctx, strings.NewReader("complete retained result"), func(tx app.WriteTx, o domain.Object) error { return tx.SaveProviderResult(attempt, o) })
	Expect(err).NotTo(HaveOccurred())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { return tx.PauseProviderJob(job, "saved_result_requires_continuation") })).To(Succeed())
	return a, sourceObj, resultObj
}

func pinCountByKind(f *intFixture, kind, ownerID string) int {
	GinkgoHelper()
	count := 0
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		for _, p := range f.store.Ops.Pins {
			if p.Kind == kind && (ownerID == "" || p.OwnerID == ownerID) {
				count++
			}
		}
		return nil
	})).To(Succeed())
	return count
}

var _ = It("PA58 last continue never dispatches when saved bytes or inputs vanish and stale read callbacks cannot change a newer owner", Label("integration"), func() {
	for _, change := range []string{"missing-result", "corrupt-result", "missing-input", "corrupt-input", "permissions", "assignment", "cancel"} {
		f := newIntFixture()
		a, sourceObj, resultObj := seedSavedProviderAttempt(f)
		job, attempt := a.JobID, a.ID

		resume := func(decision string) error {
			return f.store.Write(ctx, func(tx app.WriteTx) error {
				j, e := tx.Job(job)
				if e != nil {
					return e
				}
				_, e = tx.ResumeProviderJob(job, j.AttemptGeneration, decision)
				return e
			})
		}
		Expect(resume("retry")).To(Succeed())
		nilDriver := work.ProviderCoordinator{Store: f.store}
		Expect(nilDriver.Process(ctx, job)).To(Succeed())
		Expect(resume("continue")).To(Succeed())
		expected, err := f.store.Job(ctx, job)
		Expect(err).NotTo(HaveOccurred())

		d := &noopContinuationDriver{}
		applies := 0
		boundary := continuationReadBoundary{intMemStore: f.store, resultHash: resultObj.Hash}
		if strings.Contains(change, "result") || strings.Contains(change, "input") {
			object := resultObj
			if strings.Contains(change, "input") {
				object = sourceObj
			}
			if strings.HasPrefix(change, "missing") {
				f.store.DeleteObject(object.Hash)
			} else {
				f.store.CorruptObject(object.Hash, []byte("corrupted bytes"))
			}
		} else {
			boundary.beforeClaim = func() error {
				return f.store.Write(ctx, func(tx app.WriteTx) error {
					switch change {
					case "assignment":
						_, e := tx.ClaimJob(job)
						return e
					case "cancel":
						_, e := tx.CancelJob(job)
						return e
					default:
						p, e := tx.Scope(f.project)
						if e != nil {
							return e
						}
						return tx.ApplyProjectConfiguration(f.project, "", "", true, p.Project.PermissionsRevision)
					}
				})
			}
		}

		p := work.ProviderCoordinator{Store: f.store, Bytes: boundary, Driver: d, Apply: func(app.WriteTx, domain.ProviderAttempt) error { applies++; return nil }}
		if change == "assignment" {
			boundary.returned = make(chan struct{})
			p.Bytes = boundary
			Expect(p.ScheduleProvider(ctx, job)).To(Succeed())
			Eventually(boundary.returned, 5*time.Second).Should(BeClosed())
			probe := key()
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { return tx.CreateJob(domain.Job{ID: probe, Kind: "import"}) })).To(Succeed())
			Eventually(func() error {
				if e := p.PollProvider(ctx); e != nil {
					return e
				}
				return p.ScheduleProvider(ctx, probe)
			}, 5*time.Second).Should(MatchError(domain.ErrTransition))
			Expect(p.StopProviders()).To(Succeed())
		} else {
			Expect(p.Process(ctx, job)).NotTo(Succeed())
		}

		j, err := f.store.Job(ctx, job)
		Expect(err).NotTo(HaveOccurred())
		Expect(applies).To(BeZero(), change)
		Expect(d.executes).To(BeZero(), change)
		Expect(d.lookups).To(BeZero(), change)
		Expect(j.Result).To(BeEmpty(), change)
		switch change {
		case "assignment":
			Expect(j.State).To(Equal("running"))
			Expect(j.AttemptGeneration).To(Equal(expected.AttemptGeneration + 1))
		case "cancel":
			Expect(j.State).To(Equal("cancelled"))
			Expect(j.CancelRequested).To(BeTrue())
		default:
			Expect(j.State).To(Equal("paused"), change)
			Expect(j.AttemptGeneration).To(Equal(expected.AttemptGeneration))
			want := "saved_result_unavailable"
			switch change {
			case "missing-input":
				want = "captured_input_unavailable"
			case "corrupt-input":
				want = "captured_input_invalid"
			case "permissions":
				want = "authority_reconciliation_required"
			}
			Expect(j.Error).To(Equal(want), change)
		}
		Expect(pinCountByKind(f, "provider_attempt", attempt)).To(BeNumerically(">=", 1), change)
	}
})

var _ = It("PA75 continuation verifies exact bytes then atomically claims applies and releases every reader pin", Label("integration"), func() {
	f := newIntFixture()
	a, sourceObj, resultObj := seedSavedProviderAttempt(f)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		j, e := tx.Job(a.JobID)
		if e != nil {
			return e
		}
		_, e = tx.ResumeProviderJob(j.ID, j.AttemptGeneration, "continue")
		return e
	})).To(Succeed())
	before, err := f.store.Job(ctx, a.JobID)
	Expect(err).NotTo(HaveOccurred())

	d := &noopContinuationDriver{}
	applies := 0
	p := work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: d, Apply: func(_ app.WriteTx, got domain.ProviderAttempt) error {
		applies++
		Expect(got.ResultHash).To(Equal(resultObj.Hash))
		Expect(got.ID).To(Equal(a.ID))
		return nil
	}}
	Expect(p.Process(ctx, a.JobID)).To(Succeed())

	j, err := f.store.Job(ctx, a.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("completed"))
	Expect(j.AttemptGeneration).To(Equal(before.AttemptGeneration + 1))
	Expect(string(j.Result)).To(ContainSubstring(resultObj.Hash))
	Expect(applies).To(Equal(1))
	Expect(d.executes).To(BeZero())
	Expect(d.lookups).To(BeZero())

	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		got, e := tx.ProviderAttempt(a.ID)
		if e != nil {
			return e
		}
		Expect(got.Generation).To(Equal(a.Generation))
		Expect(got.RequestID).To(Equal("saved-turn"))
		Expect(got.SessionID).To(Equal("saved-thread"))
		Expect(got.Runtime).To(Equal(a.Runtime))
		Expect(got.ApplyGeneration).To(Equal(j.AttemptGeneration))
		return nil
	})).To(Succeed())

	var body []byte
	Expect(f.store.Read(ctx, resultObj, domain.Pin{Kind: "test_read", OwnerID: "exact-result"}, func(r io.ReadSeeker) error {
		var e error
		body, e = io.ReadAll(r)
		return e
	})).To(Succeed())
	Expect(string(body)).To(Equal("complete retained result"))
	Expect(pinCountByKind(f, "provider_continuation", "")).To(BeZero())
	Expect(f.store.Collect(ctx, sourceObj)).To(Succeed())
	Expect(f.store.Collect(ctx, resultObj)).To(MatchError(domain.ErrPinned))
})

var _ = It("PA76 normal preclaim context stop preserves queued reservation and read-pin cleanup", Label("integration"), func() {
	for _, stopPhase := range []bool{false, true} {
		f := newIntFixture()
		a, _, resultObj := seedSavedProviderAttempt(f)
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			j, e := tx.Job(a.JobID)
			if e != nil {
				return e
			}
			_, e = tx.ResumeProviderJob(j.ID, j.AttemptGeneration, "continue")
			return e
		})).To(Succeed())
		before, err := f.store.Job(ctx, a.JobID)
		Expect(err).NotTo(HaveOccurred())

		turn, cancel := context.WithCancel(ctx)
		entered := make(chan struct{})
		d := &noopContinuationDriver{}
		applies := 0
		boundary := continuationReadBoundary{
			intMemStore: f.store,
			resultHash:  resultObj.Hash,
			beforeClaim: func() error { close(entered); <-turn.Done(); return turn.Err() },
		}
		p := &work.ProviderCoordinator{Store: f.store, Bytes: boundary, Driver: d, Apply: func(app.WriteTx, domain.ProviderAttempt) error { applies++; return nil }}
		if stopPhase {
			Expect(p.ScheduleProvider(turn, a.JobID)).To(Succeed())
			Eventually(entered, 5*time.Second).Should(BeClosed())
			cancel()
			Expect(p.StopProviders()).To(Succeed())
		} else {
			done := make(chan error, 1)
			go func() { done <- p.Process(turn, a.JobID) }()
			Eventually(entered, 5*time.Second).Should(BeClosed())
			cancel()
			Eventually(done, 5*time.Second).Should(Receive(MatchError(context.Canceled)))
		}

		after, err := f.store.Job(ctx, a.JobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(after).To(Equal(before))
		Expect(pinCountByKind(f, "provider_continuation", "")).To(BeZero())
		Expect(d.executes).To(BeZero())
		Expect(d.lookups).To(BeZero())
		Expect(applies).To(BeZero())

		p.Bytes = f.store
		Expect(p.Process(ctx, a.JobID)).To(Succeed())
		Expect(applies).To(Equal(1))
		Expect(d.executes).To(BeZero())
	}
})
