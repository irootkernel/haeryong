package source_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

func codexAdmission(f *vFixture, job string, inv domain.ProviderInvocation, reads *[]domain.SourceCaptureRead) source.CaptureAdmission {
	return func(tx app.WriteTx, c domain.SourceCapture) error {
		var e error
		*reads, e = tx.SourceCaptureReads(c.ID, "", 64)
		if e != nil {
			return e
		}
		ids := []string{}
		captured := []domain.CapturedRead{}
		for _, read := range *reads {
			ids = append(ids, read.ID)
			r, e := tx.CapturedRead(read.ID)
			if e != nil {
				return e
			}
			captured = append(captured, r)
		}
		owner, e := tx.AuthState()
		if e != nil {
			return e
		}
		target, _ := json.Marshal(map[string]string{"project_id": f.project})
		hash, e := codex.SemanticRequestSHA(owner.OwnerID, target, inv, captured)
		if e != nil {
			return e
		}
		scope, _ := json.Marshal(domain.ProviderScope{ProviderID: "codex", PrincipalID: owner.OwnerID, AuthEpoch: owner.AuthEpoch, Target: target, TargetSetID: c.TargetSetID, ReadIDs: ids, RequestSHA: hash, Invocation: &inv})
		if e = tx.CreateJob(domain.Job{ID: job, Kind: "question", Scope: scope, ConfigRevision: c.ConfigRevision, Permissions: map[string]int64{f.project: c.PermissionsRevision}}); e != nil {
			return e
		}
		return tx.AttachSourceInputs(job, ids)
	}
}

type lookupFaultStore struct {
	*storagetest.MemoryStore
	failLookup    atomic.Bool
	failReconcile atomic.Bool
}
type lookupFaultTx struct {
	app.WriteTx
	owner *lookupFaultStore
}

var errControlledAudit = errors.New("controlled required audit failure")

func (s *lookupFaultStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.MemoryStore.Write(ctx, func(tx app.WriteTx) error { return fn(lookupFaultTx{tx, s}) })
}
func (t lookupFaultTx) RecordProviderLookup(id, carrier string, v domain.ProviderLookup) error {
	if t.owner.failLookup.Load() {
		return errControlledAudit
	}
	return t.WriteTx.RecordProviderLookup(id, carrier, v)
}
func (t lookupFaultTx) CompleteProviderReconciliation(job, attempt string) error {
	if t.owner.failReconcile.Load() {
		return errControlledAudit
	}
	key := job + "\x00" + attempt
	if intent, ok := t.owner.MemoryStore.Provider.ReconcileIntents[key]; ok && intent.State == "executing" {
		delete(t.owner.MemoryStore.Provider.ReconcileIntents, key)
	}
	return nil
}

type scriptableProviderDriver struct {
	execFn      func(ctx context.Context, a domain.ProviderAttempt, in []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error)
	reconcileFn func(ctx context.Context, a domain.ProviderAttempt, allowed bool) (work.ProviderOutcome, error)
	execCalls   atomic.Int32
	reconCalls  atomic.Int32
}

func (d *scriptableProviderDriver) Execute(ctx context.Context, a domain.ProviderAttempt, in []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.execCalls.Add(1)
	return d.execFn(ctx, a, in, send, ack)
}
func (d *scriptableProviderDriver) Cancel(context.Context, domain.ProviderAttempt) error { return nil }
func (d *scriptableProviderDriver) Reconcile(ctx context.Context, a domain.ProviderAttempt, allowed bool) (work.ProviderOutcome, error) {
	d.reconCalls.Add(1)
	if d.reconcileFn == nil {
		return work.ProviderOutcome{State: "outcome_unknown", LocalClosed: true}, nil
	}
	return d.reconcileFn(ctx, a, allowed)
}

var _ = Describe("provider coordinator, capture, and recovery composition", Label("integration"), func() {
	It("C03W4COMPOSE completed summary survives failed full retrieval and cold restart recovers exact output without another turn", func() {
		for _, lookupAuditFailure := range []bool{false, true} {
			f, root, id := managedFixture("selected_snapshot")
			ctx := context.Background()
			f.files.set(root, "source.txt", []byte("completed recovery source"))
			job := sid()
			var reads []domain.SourceCaptureRead
			inv := domain.ProviderInvocation{Prompt: "Read only the supplied source", CWD: root}
			request := managedRequest(id, "source.txt")
			request.ProviderID = "codex"
			response, e := f.core.CaptureAndAdmit(ctx, f.token, sid(), f.project, request, codexAdmission(f, job, inv, &reads))
			Expect(e).NotTo(HaveOccurred())
			Expect(response.Status).To(Equal(201))

			var released atomic.Bool
			faults := &lookupFaultStore{MemoryStore: f.store}
			driver := &scriptableProviderDriver{
				execFn: func(_ context.Context, _ domain.ProviderAttempt, in []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
					if e := send(); e != nil {
						return work.ProviderOutcome{LocalClosed: true}, e
					}
					in[0].ObservedOrigin = "daemon_supplied"
					if e := ack(work.ProviderProgress{RequestID: "owned-turn", SessionID: "owned-thread", Observed: in}); e != nil {
						return work.ProviderOutcome{LocalClosed: true}, e
					}
					return work.ProviderOutcome{
						State:       "outcome_unknown",
						Reason:      "result_retrieval_pending",
						RequestID:   "owned-turn",
						SessionID:   "owned-thread",
						LocalClosed: true,
						Transport: &domain.ProviderTransport{
							Provider: "codex",
							Version:  codex.Version,
							BinarySHA: func() string {
								if h := codex.Declaration().BinarySHA; h != "" {
									return h
								}
								return strings.Repeat("a", 64)
							}(),
							PreparedAt:   "2026-12-08T09:00:00Z",
							AuthMode:     "chatgpt",
							Approval:     "never",
							BackendState: "completed",
							LocalClosed:  true,
						},
					}, nil
				},
				reconcileFn: func(_ context.Context, _ domain.ProviderAttempt, _ bool) (work.ProviderOutcome, error) {
					if !released.Load() {
						return work.ProviderOutcome{
							State:       "outcome_unknown",
							Reason:      "result_retrieval_pending",
							RequestID:   "owned-turn",
							SessionID:   "owned-thread",
							LocalClosed: true,
							Lookup:      &domain.ProviderLookup{BackendState: "completed", LocalClosed: true, ObservedAt: "2026-12-08T09:00:02Z"},
						}, nil
					}
					return work.ProviderOutcome{
						State:              "result_saved",
						CompletionObserved: true,
						RequestID:          "owned-turn",
						SessionID:          "owned-thread",
						LocalClosed:        true,
						Lookup:             &domain.ProviderLookup{BackendState: "completed", LocalClosed: true, ObservedAt: "2026-12-08T09:00:03Z"},
						Body:               io.NopCloser(strings.NewReader("complete recovered public answer")),
					}, nil
				},
			}
			p := work.ProviderCoordinator{Store: faults, Bytes: f.store, Driver: driver}
			Expect(p.Process(ctx, job)).To(Succeed())
			var attempt domain.ProviderAttempt
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				rows, e := tx.ProviderAttempts(job)
				if e == nil {
					attempt = rows[0]
				}
				return e
			})).To(Succeed())
			Expect(attempt.State).To(Equal("outcome_unknown"))
			Expect(attempt.Reason).To(Equal("result_retrieval_pending"))
			Expect(attempt.Transport.BackendState).To(Equal("completed"))
			Expect(attempt.ResultHash).To(BeEmpty())

			// Simulate cold restart and second transient retrieval + optional audit fault.
			f.store.SimulateRestart()
			faults.failLookup.Store(lookupAuditFailure)
			current, e := f.store.Job(ctx, job)
			Expect(e).NotTo(HaveOccurred())
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				_, e := tx.ResumeProviderJob(job, current.AttemptGeneration, "reconcile_only")
				return e
			})).To(Succeed())
			e = p.Process(ctx, job)
			if lookupAuditFailure {
				Expect(e).To(HaveOccurred())
			} else {
				Expect(e).NotTo(HaveOccurred())
			}
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				actual, e := tx.ProviderAttempt(attempt.ID)
				if e == nil {
					Expect(actual.Reason).To(Equal("result_retrieval_pending"))
					Expect(actual.State).To(Equal("outcome_unknown"))
				}
				return e
			})).To(Succeed())

			faults.failLookup.Store(false)
			released.Store(true)
			current, e = f.store.Job(ctx, job)
			Expect(e).NotTo(HaveOccurred())
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				_, e := tx.ResumeProviderJob(job, current.AttemptGeneration, "reconcile_only")
				return e
			})).To(Succeed())
			Expect(p.Process(ctx, job)).To(Succeed())
			var result domain.Object
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				actual, e := tx.ProviderAttempt(attempt.ID)
				if e != nil {
					return e
				}
				Expect(actual.State).To(Equal("result_saved"))
				result, e = tx.Object(actual.ResultHash)
				return e
			})).To(Succeed())
			Expect(f.store.Read(ctx, result, domain.Pin{Kind: "provider_continuation", OwnerID: attempt.ID}, func(r io.ReadSeeker) error {
				body, e := io.ReadAll(r)
				Expect(string(body)).To(Equal("complete recovered public answer"))
				return e
			})).To(Succeed())
			Expect(driver.execCalls.Load()).To(Equal(int32(1)))
			beforeCont := driver.reconCalls.Load()
			current, e = f.store.Job(ctx, job)
			Expect(e).NotTo(HaveOccurred())
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				_, e := tx.ResumeProviderJob(job, current.AttemptGeneration, "continue")
				return e
			})).To(Succeed())
			Expect(p.Process(ctx, job)).To(Succeed())
			Expect(driver.execCalls.Load()).To(Equal(int32(1)))
			Expect(driver.reconCalls.Load()).To(Equal(beforeCont))
		}
	})

	It("C03COMPOSE EOF pauses durable work and exact-ID reconciliation recovers output even under secondary lookup audit failure without resending", func() {
		for _, auditFailure := range []bool{false, true} {
			f, root, id := managedFixture("selected_snapshot")
			ctx := context.Background()
			f.files.set(root, "source.txt", []byte("production fault fixture"))
			job := sid()
			var reads []domain.SourceCaptureRead
			inv := domain.ProviderInvocation{Prompt: "Read only the supplied source", CWD: root}
			request := managedRequest(id, "source.txt")
			request.ProviderID = "codex"
			response, e := f.core.CaptureAndAdmit(ctx, f.token, sid(), f.project, request, codexAdmission(f, job, inv, &reads))
			Expect(e).NotTo(HaveOccurred())
			Expect(response.Status).To(Equal(201))

			var completed atomic.Bool
			faults := &lookupFaultStore{MemoryStore: f.store}
			driver := &scriptableProviderDriver{
				execFn: func(_ context.Context, _ domain.ProviderAttempt, in []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
					if e := send(); e != nil {
						return work.ProviderOutcome{LocalClosed: true}, e
					}
					in[0].ObservedOrigin = "daemon_supplied"
					if e := ack(work.ProviderProgress{RequestID: "owned-turn", SessionID: "owned-thread", Observed: in}); e != nil {
						return work.ProviderOutcome{LocalClosed: true}, e
					}
					return work.ProviderOutcome{
						State:       "outcome_unknown",
						Reason:      "transport_eof",
						RequestID:   "owned-turn",
						SessionID:   "owned-thread",
						LocalClosed: true,
						Transport: &domain.ProviderTransport{Provider: "codex", Version: codex.Version, BinarySHA: func() string {
							if h := codex.Declaration().BinarySHA; h != "" {
								return h
							}
							return strings.Repeat("a", 64)
						}(), PreparedAt: "2026-12-08T09:00:00Z", AuthMode: "chatgpt", Approval: "never", BackendState: "inProgress", LocalClosed: true},
					}, nil
				},
				reconcileFn: func(_ context.Context, _ domain.ProviderAttempt, _ bool) (work.ProviderOutcome, error) {
					if !completed.Load() {
						return work.ProviderOutcome{
							State:       "outcome_unknown",
							Reason:      "in_progress",
							RequestID:   "owned-turn",
							SessionID:   "owned-thread",
							LocalClosed: true,
							Lookup:      &domain.ProviderLookup{BackendState: "inProgress", LocalClosed: true, ObservedAt: "2026-12-08T09:00:02Z"},
						}, nil
					}
					return work.ProviderOutcome{
						State:              "result_saved",
						CompletionObserved: true,
						RequestID:          "owned-turn",
						SessionID:          "owned-thread",
						LocalClosed:        true,
						Lookup:             &domain.ProviderLookup{BackendState: "completed", LocalClosed: true, ObservedAt: "2026-12-08T09:00:03Z"},
						Body:               io.NopCloser(bytes.NewReader([]byte("recovered complete output"))),
					}, nil
				},
			}
			coordinator := &work.ProviderCoordinator{Store: faults, Bytes: f.store, Driver: driver}
			Expect(coordinator.Process(ctx, job)).To(Succeed())
			current, e := f.store.Job(ctx, job)
			Expect(e).NotTo(HaveOccurred())
			Expect(current.State).To(Equal("paused"))
			Expect(current.Error).To(Equal("outcome_unknown"))
			Expect(coordinator.Process(ctx, job)).NotTo(Succeed())

			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				_, e := tx.ResumeProviderJob(job, current.AttemptGeneration, "reconcile_only")
				return e
			})).To(Succeed())
			Expect(coordinator.Process(ctx, job)).To(Succeed())
			var attemptID string
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				rows, e := tx.ProviderAttempts(job)
				if e != nil {
					return e
				}
				attemptID = rows[0].ID
				Expect(rows[0].Transport.LastLookup).NotTo(BeNil())
				Expect(rows[0].Transport.LastLookup.BackendState).To(Equal("inProgress"))
				return nil
			})).To(Succeed())

			completed.Store(true)
			faults.failLookup.Store(auditFailure)
			current, e = f.store.Job(ctx, job)
			Expect(e).NotTo(HaveOccurred())
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				_, e := tx.ResumeProviderJob(job, current.AttemptGeneration, "reconcile_only")
				return e
			})).To(Succeed())
			e = coordinator.Process(ctx, job)
			if auditFailure {
				Expect(e).To(HaveOccurred())
			} else {
				Expect(e).NotTo(HaveOccurred())
			}
			var saved domain.ProviderAttempt
			var output domain.Object
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				var e error
				saved, e = tx.ProviderAttempt(attemptID)
				if e != nil {
					return e
				}
				output, e = tx.Object(saved.ResultHash)
				return e
			})).To(Succeed())
			Expect(saved.State).To(Equal("result_saved"))
			Expect(f.store.Read(ctx, output, domain.Pin{Kind: "provider_continuation", OwnerID: saved.ID}, func(r io.ReadSeeker) error {
				data, e := io.ReadAll(r)
				Expect(string(data)).To(Equal("recovered complete output"))
				return e
			})).To(Succeed())
			current, e = f.store.Job(ctx, job)
			Expect(e).NotTo(HaveOccurred())
			Expect(current.State).To(Equal("paused"))
			if auditFailure {
				Expect(current.Error).To(Equal("provider_accounting_unavailable"))
			} else {
				Expect(current.Error).To(Equal("saved_result_requires_continuation"))
			}
			Expect(driver.execCalls.Load()).To(Equal(int32(1)))
			faults.failLookup.Store(false)
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				_, e := tx.ResumeProviderJob(job, current.AttemptGeneration, "continue")
				return e
			})).To(Succeed())
			Expect(coordinator.Process(ctx, job)).To(Succeed())
			Expect(driver.execCalls.Load()).To(Equal(int32(1)))
		}
	})

	It("C03L6 pre-send setup failures and reconciliation accounting faults preserve exact no-send facts and restart diagnostics", func() {
		ctx := context.Background()
		// 1. Setup timeout / caller cancel before send() preserves prepared no-dispatch attempt.
		for _, mode := range []string{"internal_timeout", "caller_cancel"} {
			f, root, id := managedFixture("selected_snapshot")
			f.files.set(root, "source.txt", []byte("late setup source"))
			job := sid()
			var reads []domain.SourceCaptureRead
			inv := domain.ProviderInvocation{Prompt: "Use supplied source only", CWD: root}
			request := managedRequest(id, "source.txt")
			request.ProviderID = "codex"
			_, e := f.core.CaptureAndAdmit(ctx, f.token, sid(), f.project, request, codexAdmission(f, job, inv, &reads))
			Expect(e).NotTo(HaveOccurred())
			driver := &scriptableProviderDriver{
				execFn: func(_ context.Context, _ domain.ProviderAttempt, _ []domain.ProviderInput, _ func() error, _ func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
					if mode == "internal_timeout" {
						return work.ProviderOutcome{Reason: "setup_timeout", LocalClosed: true}, context.DeadlineExceeded
					}
					return work.ProviderOutcome{Reason: "dispatch_not_authorized", LocalClosed: true}, context.Canceled
				},
			}
			p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver}
			Expect(p.Process(ctx, job)).To(Succeed())
			Expect(p.StopProviders()).To(Succeed())
			j, e := f.store.Job(ctx, job)
			Expect(e).NotTo(HaveOccurred())
			Expect(j.State).To(Equal("paused"))
			if mode == "internal_timeout" {
				Expect(j.Error).To(Equal("setup_timeout"))
			} else {
				Expect(j.Error).To(Equal("dispatch_not_authorized"))
			}
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
				rows, e := tx.ProviderAttempts(job)
				if e != nil {
					return e
				}
				Expect(rows).To(HaveLen(1))
				Expect(rows[0].State).To(Equal("prepared"))
				Expect(rows[0].MayHaveDispatched).To(BeFalse())
				Expect(rows[0].RequestID).To(BeEmpty())
				return nil
			})).To(Succeed())
		}

		// 2. No-observation reconciliation carrying required accounting failure reports restart diagnostics.
		f, root, id := managedFixture("selected_snapshot")
		f.files.set(root, "source.txt", []byte("late setup source"))
		job := sid()
		var reads []domain.SourceCaptureRead
		inv := domain.ProviderInvocation{Prompt: "Use supplied source only", CWD: root}
		request := managedRequest(id, "source.txt")
		request.ProviderID = "codex"
		_, e := f.core.CaptureAndAdmit(ctx, f.token, sid(), f.project, request, codexAdmission(f, job, inv, &reads))
		Expect(e).NotTo(HaveOccurred())
		faults := &lookupFaultStore{MemoryStore: f.store}
		driver := &scriptableProviderDriver{
			execFn: func(_ context.Context, _ domain.ProviderAttempt, in []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
				if e := send(); e != nil {
					return work.ProviderOutcome{LocalClosed: true}, e
				}
				in[0].ObservedOrigin = "daemon_supplied"
				_ = ack(work.ProviderProgress{RequestID: "fixture-turn", SessionID: "fixture-thread", Observed: in})
				return work.ProviderOutcome{State: "outcome_unknown", Reason: "transport_eof", RequestID: "fixture-turn", SessionID: "fixture-thread", LocalClosed: true}, nil
			},
			reconcileFn: func(_ context.Context, _ domain.ProviderAttempt, _ bool) (work.ProviderOutcome, error) {
				return work.ProviderOutcome{State: "outcome_unknown", Reason: "lookup_unavailable", LocalClosed: true}, nil
			},
		}
		p := &work.ProviderCoordinator{Store: faults, Bytes: f.store, Driver: driver}
		Expect(p.Process(ctx, job)).To(Succeed())
		j, e := f.store.Job(ctx, job)
		Expect(e).NotTo(HaveOccurred())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, e := tx.ResumeProviderJob(job, j.AttemptGeneration, "reconcile_only")
			return e
		})).To(Succeed())
		faults.failReconcile.Store(true)
		Expect(p.Process(ctx, job)).To(HaveOccurred())
		stopped := p.StopProviders()
		Expect(errors.Is(stopped, errControlledAudit)).To(BeTrue())
		Expect(work.ProviderRestartDiagnostics(stopped)).To(BeTrue())
	})
})
