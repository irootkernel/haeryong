package storagetest_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("panics loudly on unimplemented BaseStore and BaseWriteTx methods", Label("unit"), func() {
	base := &storagetest.BaseStore{}
	Expect(func() { _, _ = base.Health(context.Background()) }).To(PanicWith("storagetest: unimplemented Store.Health"))
	Expect(func() { _ = base.Write(context.Background(), func(storage.WriteTx) error { return nil }) }).To(PanicWith("storagetest: unimplemented Store.Write (NewTx is nil)"))

	tx := &storagetest.BaseWriteTx{}
	Expect(func() { _, _ = tx.Library() }).To(PanicWith("storagetest: unimplemented WriteTx.Library"))
	Expect(func() { _, _ = tx.ScanRun("j1") }).To(PanicWith("storagetest: unimplemented WriteTx.ScanRun"))
})

var _ = It("serializes MemoryStore writes with atomic rollback on error and race safety", Label("unit"), func() {
	store := storagetest.New()
	ctx := context.Background()

	// Failed transaction rolls back every mutation.
	sentinel := errors.New("abort tx")
	err := store.Write(ctx, func(tx storage.WriteTx) error {
		Expect(tx.CreateProject(domain.Project{ID: "p-rollback", Name: "Temp"})).To(Succeed())
		return sentinel
	})
	Expect(err).To(MatchError(sentinel))
	_, err = store.Project(ctx, "p-rollback")
	Expect(err).To(MatchError(domain.ErrNotFound))

	// Panic inside Write also rolls back every mutation before re-panicking.
	Expect(func() {
		_ = store.Write(ctx, func(tx storage.WriteTx) error {
			Expect(tx.CreateProject(domain.Project{ID: "p-panic", Name: "TempPanic"})).To(Succeed())
			panic("boom tx")
		})
	}).To(PanicWith("boom tx"))
	_, err = store.Project(ctx, "p-panic")
	Expect(err).To(MatchError(domain.ErrNotFound))

	// Concurrent writes remain race-free under -race.
	var wg sync.WaitGroup
	for i := range 16 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			_ = store.Write(ctx, func(tx storage.WriteTx) error {
				_, e := tx.MutateResource(domain.Resource{Kind: "counter", ID: storagetest.NewUUID(), Value: []byte(`{}`)}, 0, "resource.invalidated")
				return e
			})
		}(i)
	}
	wg.Wait()
	health, err := store.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	events, err := store.Events(ctx, health.Library.StreamEpoch, 0, 256)
	Expect(err).NotTo(HaveOccurred())
	Expect(events).To(HaveLen(16))
})

var _ = It("verifies SHA-256, releases read pins on corruption, and enforces write faults in MemoryBytes", Label("unit"), func() {
	store := storagetest.New()
	ctx := context.Background()

	// Write fault prevents object creation.
	store.SetWriteFault(func() error { return syscall.ENOSPC })
	_, err := store.Put(ctx, bytes.NewReader([]byte("blocked")), nil)
	Expect(errors.Is(err, syscall.ENOSPC)).To(BeTrue())
	store.SetWriteFault(nil)

	// Successful Put + Read verifies exact bytes and leaves zero lingering read pins.
	payload := []byte("immutable verified bytes")
	obj, err := store.Put(ctx, bytes.NewReader(payload), nil)
	Expect(err).NotTo(HaveOccurred())
	Expect(obj.Size).To(Equal(int64(len(payload))))

	var got []byte
	Expect(store.Read(ctx, obj, domain.Pin{Kind: "read", OwnerID: "reader-1"}, func(r io.ReadSeeker) error {
		var e error
		got, e = io.ReadAll(r)
		return e
	})).To(Succeed())
	Expect(got).To(Equal(payload))
	Expect(store.PinCount()).To(BeZero())

	// Corruption fails with ErrContentIntegrity and still releases the read pin.
	store.CorruptObject(obj.Hash, bytes.Repeat([]byte("!"), len(payload)))
	err = store.Read(ctx, obj, domain.Pin{Kind: "read", OwnerID: "reader-2"}, func(io.ReadSeeker) error {
		Fail("consume must not run on corrupted bytes")
		return nil
	})
	Expect(errors.Is(err, domain.ErrContentIntegrity)).To(BeTrue())
	Expect(store.PinCount()).To(BeZero())

	// Owner session helper issues valid token.
	tok, sess := store.AddOwnerSession("unit", time.Now())
	Expect(tok).NotTo(BeEmpty())
	Expect(sess.ID).NotTo(BeEmpty())
})

var _ = It("enforces fail-loud CompleteProviderReconciliation and runtime, generation, and reason bounds in AbandonProviderReconciliation", Label("unit"), func() {
	store := storagetest.New()
	ctx := context.Background()
	runtime := store.Auth.Library.RuntimeGeneration
	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		if err := tx.CreateJob(domain.Job{ID: "job-abandon-1", Kind: "maintenance", ConfigRevision: 1}); err != nil {
			return err
		}
		j := store.Ops.Jobs["job-abandon-1"]
		j.State = "reconciling"
		store.Ops.Jobs["job-abandon-1"] = j
		store.Provider.Attempts["att-1"] = domain.ProviderAttempt{ID: "att-1", JobID: "job-abandon-1", State: "running", Generation: 1}
		store.Provider.ByJob["job-abandon-1"] = []string{"att-1"}
		store.Provider.ReconcileIntents["job-abandon-1\x00att-1"] = storagetest.ReconcileIntent{JobID: "job-abandon-1", AttemptID: "att-1", State: "executing", Runtime: runtime}
		store.Ops.Resources["provider_reconciliation_authority\x00job-abandon-1"] = domain.Resource{Kind: "provider_reconciliation_authority", ID: "job-abandon-1", Value: []byte("{}")}
		return nil
	})).To(Succeed())

	// CompleteProviderReconciliation is unimplemented on memoryTx and panics loudly via BaseWriteTx while rolling back writes.
	Expect(func() {
		_ = store.Write(ctx, func(tx storage.WriteTx) error {
			Expect(tx.CreateProject(domain.Project{ID: "p-complete-panic", Name: "Temp"})).To(Succeed())
			return tx.CompleteProviderReconciliation("job-abandon-1", "att-1")
		})
	}).To(PanicWith("storagetest: unimplemented WriteTx.CompleteProviderReconciliation"))
	_, err := store.Project(ctx, "p-complete-panic")
	Expect(err).To(MatchError(domain.ErrNotFound))

	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		return tx.AbandonProviderReconciliation("job-abandon-1", "missing-att", runtime, 1, "provider_accounting_unavailable")
	})).To(MatchError(domain.ErrNotFound))
	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		return tx.AbandonProviderReconciliation("job-abandon-1", "att-1", "", 1, "provider_accounting_unavailable")
	})).To(MatchError(domain.ErrStaleWorker))
	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		return tx.AbandonProviderReconciliation("job-abandon-1", "att-1", "wrong-runtime", 1, "provider_accounting_unavailable")
	})).To(MatchError(domain.ErrStaleWorker))

	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		store.Auth.Library.RuntimeGeneration = "other-runtime"
		err := tx.AbandonProviderReconciliation("job-abandon-1", "att-1", runtime, 1, "provider_accounting_unavailable")
		store.Auth.Library.RuntimeGeneration = runtime
		return err
	})).To(MatchError(domain.ErrStaleWorker))
	Expect(store.Auth.Library.RuntimeGeneration).To(Equal(runtime))

	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		return tx.AbandonProviderReconciliation("job-abandon-1", "att-1", runtime, 99, "provider_accounting_unavailable")
	})).To(MatchError(domain.ErrStaleWorker))
	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		return tx.AbandonProviderReconciliation("job-abandon-1", "att-1", runtime, 1, "unexpected_reason")
	})).To(MatchError(domain.ErrInvalidTarget))
	Expect(store.Write(ctx, func(tx storage.WriteTx) error {
		return tx.AbandonProviderReconciliation("job-abandon-1", "att-1", runtime, 1, "provider_accounting_unavailable")
	})).To(Succeed())

	j, err := store.Job(ctx, "job-abandon-1")
	Expect(err).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("paused"))
	Expect(j.Error).To(Equal("provider_accounting_unavailable"))
	Expect(store.Provider.Attempts["att-1"].State).To(Equal("outcome_unknown"))
	Expect(store.Provider.ReconcileIntents).To(BeEmpty())
	_, hasAuthority := store.Ops.Resources["provider_reconciliation_authority\x00job-abandon-1"]
	Expect(hasAuthority).To(BeFalse())
})
