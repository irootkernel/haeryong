package work_test

import (
	"context"
	"encoding/json"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type fakeWorkClock struct {
	mu      sync.Mutex
	now     time.Time
	tickCh  chan time.Time
	ticks   atomic.Int32
	lastDur time.Duration
	stopped atomic.Bool
}

func newFakeWorkClock(start time.Time) *fakeWorkClock {
	return &fakeWorkClock{
		now:    start,
		tickCh: make(chan time.Time),
	}
}

func (c *fakeWorkClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeWorkClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	now := c.now
	c.mu.Unlock()
	c.ticks.Add(1)
	c.tickCh <- now
}

func (c *fakeWorkClock) NewTicker(d time.Duration) (<-chan time.Time, func()) {
	c.mu.Lock()
	c.lastDur = d
	c.mu.Unlock()
	return c.tickCh, func() { c.stopped.Store(true) }
}

func (c *fakeWorkClock) After(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.mu.Lock()
	c.lastDur = d
	ch <- c.now.Add(d)
	c.mu.Unlock()
	return ch
}

type emptyJobsTx struct{ app.WriteTx }

func (emptyJobsTx) WorkJobs(int) ([]domain.Job, error) { return nil, nil }

type countingJobsStore struct {
	app.Store
	calls atomic.Int32
	onHit func(int32)
}

func (s *countingJobsStore) Write(_ context.Context, fn func(app.WriteTx) error) error {
	n := s.calls.Add(1)
	if s.onHit != nil {
		s.onHit(n)
	}
	return fn(emptyJobsTx{})
}

type cancelGraceStore struct {
	app.Store
	job     domain.Job
	attempt domain.ProviderAttempt
	mu      sync.Mutex
}

func (s *cancelGraceStore) Job(context.Context, string) (domain.Job, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.job, nil
}

func (s *cancelGraceStore) Write(_ context.Context, fn func(app.WriteTx) error) error {
	return fn(&cancelGraceTx{parent: s})
}

type cancelGraceTx struct {
	app.WriteTx
	parent *cancelGraceStore
}

func (t *cancelGraceTx) Job(string) (domain.Job, error) {
	t.parent.mu.Lock()
	defer t.parent.mu.Unlock()
	return t.parent.job, nil
}

func (t *cancelGraceTx) NextProviderReconciliation(string) (string, error) {
	return "", nil
}

func (t *cancelGraceTx) ProviderAttempts(string) ([]domain.ProviderAttempt, error) {
	return nil, nil
}

func (t *cancelGraceTx) ClaimJob(string) (domain.Job, error) {
	t.parent.mu.Lock()
	defer t.parent.mu.Unlock()
	t.parent.job.State = "running"
	return t.parent.job, nil
}

func (t *cancelGraceTx) Library() (domain.Library, error) {
	return domain.Library{RuntimeGeneration: "rt-1"}, nil
}

func (t *cancelGraceTx) PrepareProviderAttempt(a domain.ProviderAttempt, _ []domain.ProviderInput) error {
	t.parent.mu.Lock()
	defer t.parent.mu.Unlock()
	t.parent.attempt = a
	return nil
}

func (t *cancelGraceTx) ProviderAttempt(id string) (domain.ProviderAttempt, error) {
	t.parent.mu.Lock()
	defer t.parent.mu.Unlock()
	if t.parent.attempt.ID == id {
		return t.parent.attempt, nil
	}
	return domain.ProviderAttempt{ID: id, JobID: t.parent.job.ID, State: "dispatching"}, nil
}

func (t *cancelGraceTx) ConfirmStop(string, int64) error { return nil }

func (t *cancelGraceTx) DispatchProviderAttempt(string) error { return nil }

func (t *cancelGraceTx) ObserveProviderAttempt(string, string, string, string, string) error {
	return nil
}

func (t *cancelGraceTx) PauseProviderJob(string, string) error { return nil }

func (t *cancelGraceTx) RecordProviderTransport(string, domain.ProviderTransport) error {
	return nil
}

type graceDriver struct {
	dispatched   chan struct{}
	cancelCalled chan struct{}
	ctxCanceled  chan struct{}
}

func (d *graceDriver) Execute(ctx context.Context, _ domain.ProviderAttempt, _ []domain.ProviderInput, send func() error, _ func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	if err := send(); err != nil {
		return work.ProviderOutcome{LocalClosed: true}, err
	}
	close(d.dispatched)
	<-ctx.Done()
	close(d.ctxCanceled)
	return work.ProviderOutcome{State: "outcome_unknown", Reason: "transport_unknown", LocalClosed: true}, nil
}

func (d *graceDriver) Cancel(context.Context, domain.ProviderAttempt) error {
	select {
	case <-d.cancelCalled:
	default:
		close(d.cancelCalled)
	}
	return domain.ErrReconciliation
}

func (d *graceDriver) Reconcile(context.Context, domain.ProviderAttempt, bool) (work.ProviderOutcome, error) {
	return work.ProviderOutcome{State: "outcome_unknown", LocalClosed: true}, nil
}

var _ = Describe("work Clock and CancelGrace seams", Label("unit"), func() {
	It("advances Dispatcher.Run deterministically on FakeClock ticks with custom PollInterval", func() {
		clk := newFakeWorkClock(time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC))
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		st := &countingJobsStore{onHit: func(n int32) {
			if n >= 3 {
				cancel()
			}
		}}
		d := work.Dispatcher{Store: st, Clock: clk, PollInterval: 17 * time.Millisecond}

		done := make(chan error, 1)
		go func() { done <- d.Run(ctx) }()

		Eventually(st.calls.Load).Should(Equal(int32(1)))
		clk.Advance(17 * time.Millisecond)
		Eventually(st.calls.Load).Should(Equal(int32(2)))
		clk.Advance(17 * time.Millisecond)
		Eventually(done).Should(Receive(BeNil()))
		Expect(clk.lastDur).To(Equal(17 * time.Millisecond))
		Expect(clk.stopped.Load()).To(BeTrue())
	})

	It("enforces ProviderCoordinator CancelGrace boundary deterministically under FakeClock", func() {
		clk := newFakeWorkClock(time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC))
		st := &cancelGraceStore{
			job: domain.Job{ID: "job-1", Kind: "question", State: "queued", AttemptGeneration: 1, Scope: json.RawMessage(`{}`)},
		}
		drv := &graceDriver{
			dispatched:   make(chan struct{}),
			cancelCalled: make(chan struct{}),
			ctxCanceled:  make(chan struct{}),
		}
		coord := &work.ProviderCoordinator{
			Store:        st,
			Driver:       drv,
			Clock:        clk,
			PollInterval: 10 * time.Millisecond,
			CancelGrace:  3 * time.Second,
		}

		done := make(chan error, 1)
		go func() { done <- coord.Process(context.Background(), "job-1") }()

		Eventually(drv.dispatched).Should(BeClosed())
		st.mu.Lock()
		st.job.CancelRequested = true
		st.mu.Unlock()

		// First tick records registrationDeadline = now + 3s and invokes Cancel (ErrReconciliation).
		clk.Advance(0)
		Eventually(drv.cancelCalled).Should(BeClosed())
		// Advance to 2s (strictly before 3s CancelGrace, proving the custom field is honored).
		// Because tickCh is unbuffered, the second zero-duration Advance only proceeds after
		// the 2s loop iteration has completely returned without cancelling callCtx.
		clk.Advance(2 * time.Second)
		clk.Advance(0)
		select {
		case <-drv.ctxCanceled:
			Fail("callCtx cancelled before CancelGrace elapsed")
		default:
		}
		// At CancelGrace boundary (3s): callCtx must cancel immediately.
		clk.Advance(1 * time.Second)
		Eventually(drv.ctxCanceled).Should(BeClosed())
		Eventually(done).Should(Receive())
	})
})
