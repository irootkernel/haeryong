package query_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	config "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/recovery"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type memConfigPaths struct{}

func (memConfigPaths) Canonical(p string, _ bool) (string, error) { return filepath.Clean(p), nil }

var _ = It("CR1 G7 actual dispatcher advances real queued work throughout long phases and drains before exit", Label("integration"), func() {
	for _, kind := range []string{"backup", "export"} {
		f := newIntFixture()
		copyBytes := &fakeCopyBytes{store: f.store}
		core := recovery.New(f.store, f.auth, copyBytes)

		request := domain.CopyRequest{Action: "backup.create", Destination: "/mem/copy"}
		if kind == "export" {
			request = domain.CopyRequest{Action: "export.create", VersionID: f.version, Format: "zip", Destination: "/mem/copy", Records: []string{"notes"}}
		}
		r, err := core.Submit(ctx, f.token, key(), request)
		Expect(err).NotTo(HaveOccurred())
		var accepted domain.CopyResult
		Expect(json.Unmarshal(r.Body, &accepted)).To(Succeed())

		entered, release := make(chan struct{}), make(chan struct{})
		var held, unblock sync.Once
		copyBytes.processFn = func(turnCtx context.Context, jobID string) error {
			held.Do(func() { close(entered); <-release })
			return copyBytes.completeCopy(turnCtx, jobID)
		}

		runCtx, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() {
			done <- (work.Dispatcher{Store: f.store, Copies: core, Imports: f.imports}).Run(runCtx)
			close(done)
		}()
		DeferCleanup(func() {
			cancel()
			unblock.Do(func() { close(release) })
			Expect(<-done).To(Succeed())
		})

		Eventually(entered, 5*time.Second).Should(BeClosed(), kind)
		j, err := f.store.Job(ctx, accepted.JobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(j.AttemptGeneration).To(BeNumerically(">", 0))
		Expect(j.State).To(Equal("running"))

		// While the copy phase is held, an independent queued import seal completes.
		independent := pendingSealJob(f)
		Eventually(func() string {
			job, e := f.store.Job(ctx, independent)
			if e != nil {
				return e.Error()
			}
			return job.State
		}, 5*time.Second).Should(Equal("completed"), kind)

		// Cancel dispatcher context: it must wait for the held copy phase to drain before returning.
		cancel()
		select {
		case <-done:
			Fail("dispatcher returned before held phase drained")
		default:
		}
		unblock.Do(func() { close(release) })
		Expect(<-done).To(Succeed())
	}
})

var _ = It("CR1 G7 cancellation fences immediately but confirms stop and permits abandon only after drain", Label("integration"), func() {
	f := newIntFixture()
	copyBytes := &fakeCopyBytes{store: f.store}
	core := recovery.New(f.store, f.auth, copyBytes)

	response, err := core.Submit(ctx, f.token, key(), domain.CopyRequest{Action: "backup.create", Destination: "/mem/output"})
	Expect(err).NotTo(HaveOccurred())
	var accepted domain.CopyResult
	Expect(json.Unmarshal(response.Body, &accepted)).To(Succeed())

	entered, release := make(chan struct{}), make(chan struct{})
	var held, unblock sync.Once
	copyBytes.processFn = func(turnCtx context.Context, jobID string) error {
		_ = f.store.Write(ctx, func(tx app.WriteTx) error {
			set, e := tx.CopySet(accepted.ID)
			if e != nil {
				return e
			}
			set.Capturing = true
			return tx.PutCopySet(set)
		})
		held.Do(func() { close(entered); <-release })
		return turnCtx.Err()
	}

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- (work.Dispatcher{Store: f.store, Copies: core, Imports: f.imports}).Run(runCtx)
		close(done)
	}()
	DeferCleanup(func() {
		cancel()
		unblock.Do(func() { close(release) })
		Expect(<-done).To(Succeed())
	})

	Eventually(entered, 5*time.Second).Should(BeClosed())
	var cancelled domain.Job
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; cancelled, e = tx.CancelJob(accepted.JobID); return e })).To(Succeed())
	Expect(cancelled.State).To(Equal("cancelling"))

	_, err = core.Submit(ctx, f.token, key(), domain.CopyRequest{Action: "backup.abandon", ID: accepted.ID, Confirmed: true})
	Expect(err).To(MatchError(domain.ErrTransition))
	_, err = core.Submit(ctx, f.token, key(), domain.CopyRequest{Action: "backup.resume", ID: accepted.ID})
	Expect(err).To(MatchError(domain.ErrTransition))

	independent := pendingSealJob(f)
	Eventually(func() string { j, _ := f.store.Job(ctx, independent); return j.State }, 5*time.Second).Should(Equal("completed"))

	j, err := f.store.Job(ctx, accepted.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("cancelling"))
	var heldSet domain.CopySet
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; heldSet, e = tx.CopySet(accepted.ID); return e })).To(Succeed())
	Expect(heldSet.Capturing).To(BeTrue())

	unblock.Do(func() { close(release) })
	Eventually(func() string { j, _ := f.store.Job(ctx, accepted.JobID); return j.State }, 5*time.Second).Should(Equal("cancelled"))

	operation := key()
	Eventually(func() error {
		_, e := core.Submit(ctx, f.token, operation, domain.CopyRequest{Action: "backup.abandon", ID: accepted.ID, Confirmed: true})
		return e
	}, 5*time.Second).Should(Succeed())
	Expect(copyPinCount(f, accepted.ID)).To(Equal(0))
})

var _ = It("CR1 G7 queued cancellation retains resumable identity and a linked retry claims its actual generation", Label("integration"), func() {
	f := newIntFixture()
	copyBytes := &fakeCopyBytes{store: f.store}
	core := recovery.New(f.store, f.auth, copyBytes)

	operation := key()
	request := domain.CopyRequest{Action: "backup.create", Destination: "/mem/output"}
	response, err := core.Submit(ctx, f.token, operation, request)
	Expect(err).NotTo(HaveOccurred())
	var original domain.CopyResult
	Expect(json.Unmarshal(response.Body, &original)).To(Succeed())

	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		j, e := tx.CancelJob(original.JobID)
		if e != nil {
			return e
		}
		Expect(j.State).To(Equal("cancelled"))
		return nil
	})).To(Succeed())

	response, err = core.Submit(ctx, f.token, key(), domain.CopyRequest{Action: "backup.resume", ID: original.ID})
	Expect(err).NotTo(HaveOccurred())
	var retry domain.CopyResult
	Expect(json.Unmarshal(response.Body, &retry)).To(Succeed())
	Expect(retry.ID).To(Equal(original.ID))
	Expect(retry.JobID).NotTo(Equal(original.JobID))

	replay, err := core.Submit(ctx, f.token, operation, request)
	Expect(err).NotTo(HaveOccurred())
	var replayed domain.CopyResult
	Expect(json.Unmarshal(replay.Body, &replayed)).To(Succeed())
	Expect(replayed).To(Equal(original))

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- (work.Dispatcher{Store: f.store, Copies: core, Imports: f.imports}).Run(runCtx)
		close(done)
	}()
	DeferCleanup(func() { cancel(); Expect(<-done).To(Succeed()) })

	Eventually(func() string { j, _ := f.store.Job(ctx, retry.JobID); return j.State }, 5*time.Second).Should(Equal("completed"))
	j, err := f.store.Job(ctx, original.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("cancelled"))
	Expect(j.CancelRequested).To(BeTrue())
})

var _ = It("CR2 G7 actual access configuration change drains held export into durable failure retaining pins", Label("integration"), func() {
	f := newIntFixture()
	copyBytes := &fakeCopyBytes{store: f.store}
	core := recovery.New(f.store, f.auth, copyBytes)

	r, err := core.Submit(ctx, f.token, key(), domain.CopyRequest{Action: "export.create", VersionID: f.version, Format: "directory", Destination: "/mem/copy", Records: []string{"notes", "review"}})
	Expect(err).NotTo(HaveOccurred())
	var a domain.CopyResult
	Expect(json.Unmarshal(r.Body, &a)).To(Succeed())

	entered, release := make(chan struct{}), make(chan struct{})
	var held, unblock sync.Once
	copyBytes.processFn = func(turnCtx context.Context, jobID string) error {
		_ = f.store.Write(ctx, func(tx app.WriteTx) error {
			return tx.AcquirePin(domain.Pin{ID: "pin-" + a.ID, Kind: "backup", OwnerID: a.ID, Hash: hash("<html>main</html>")})
		})
		held.Do(func() { close(entered); <-release })
		return copyBytes.completeCopy(turnCtx, jobID)
	}

	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() {
		done <- (work.Dispatcher{Store: f.store, Copies: core, Imports: f.imports}).Run(runCtx)
		close(done)
	}()
	DeferCleanup(func() {
		cancel()
		unblock.Do(func() { close(release) })
		Expect(<-done).To(Succeed())
	})

	Eventually(entered, 5*time.Second).Should(BeClosed())
	independent := pendingSealJob(f)
	Eventually(func() string { j, _ := f.store.Job(ctx, independent); return j.State }, 5*time.Second).Should(Equal("completed"))

	configuration, err := f.store.Configuration(ctx)
	Expect(err).NotTo(HaveOccurred())
	authority := config.New(f.store, f.auth, memConfigPaths{})
	pr, err := authority.Plan(ctx, f.token, key(), config.PlanRequest{
		Scope:            config.Scope{Kind: "project", ProjectID: f.project},
		ExpectedRevision: configuration.Revision,
		Changes:          map[string]any{"output_destination": "/mem/new-dest"},
	})
	Expect(err).NotTo(HaveOccurred())
	var plan struct {
		ID string `json:"plan_id"`
	}
	Expect(json.Unmarshal(pr.Body, &plan)).To(Succeed())
	_, err = authority.Commit(ctx, f.token, plan.ID, "", config.CommitRequest{ExpectedRevision: configuration.Revision, Confirmed: true})
	Expect(err).NotTo(HaveOccurred())

	unblock.Do(func() { close(release) })
	Eventually(func() string {
		j, _ := f.store.Job(ctx, a.JobID)
		return j.State
	}, 5*time.Second).Should(Equal("failed"))

	var set domain.CopySet
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; set, e = tx.CopySet(a.ID); return e })).To(Succeed())
	Expect(set.Stage).To(Equal("failed"))
	Expect(copyPinCount(f, a.ID)).To(BeNumerically(">", 0))
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		jobs, e := tx.WorkJobs(64)
		Expect(jobs).NotTo(ContainElement(HaveField("ID", a.JobID)))
		return e
	})).To(Succeed())
})
