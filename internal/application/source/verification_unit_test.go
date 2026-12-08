package source_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsource "haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

type crashableSourceStore struct {
	*storagetest.MemoryStore
	closed atomic.Bool
}

var errSimulatedStoreClosed = errors.New("simulated store closed")

func (s *crashableSourceStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	if s.closed.Load() {
		return errSimulatedStoreClosed
	}
	return s.MemoryStore.Write(ctx, fn)
}

type blockingReadBytes struct {
	inner appsource.Bytes
	park  func()
}

func (b *blockingReadBytes) Read(ctx context.Context, object domain.Object, pin domain.Pin, consume func(io.ReadSeeker) error) error {
	return b.inner.Read(ctx, object, pin, func(r io.ReadSeeker) error {
		if b.park != nil {
			fn := b.park
			b.park = nil
			fn()
		}
		return consume(r)
	})
}

func intentOpenInStore(store app.Store, key string) bool {
	open := false
	Expect(store.Write(context.Background(), func(tx app.WriteTx) error {
		intents, e := tx.OpenCheckIntents()
		if e != nil {
			return e
		}
		for _, intent := range intents {
			if intent.OperationID == key {
				open = true
			}
		}
		return nil
	})).To(Succeed())
	return open
}

var _ = Describe("evidence verification retained bytes and recovery", Label("unit"), func() {
	It("reads snapshot-kind evidence from retained bytes and splits corrupt from missing", func() {
		t := GinkgoT()
		asset := "retained exact bytes\n"
		f := newVerificationFixture(t)
		f.buildVersion(`{"id":"src","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"`+vsha([]byte(asset))+`","asset_path":"snap.bin"}`, `{"id":"ev","source_id":"src","capture_status":"verified","path":"snap.bin"}`, "snap.bin", []byte(asset))
		response, e := f.verify("30000000-0000-4000-8000-000000000001", `{"expected_bytes_sha256":"`+vsha([]byte(asset))+`"}`)
		Expect(e).NotTo(HaveOccurred())
		Expect(outcome(t, response)["outcome"]).To(Equal("matched"))

		// Missing retained object is an honest unavailable fact.
		f2 := newVerificationFixture(t)
		f2.buildVersion(`{"id":"src","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"`+vsha([]byte(asset))+`","asset_path":"snap.bin"}`, `{"id":"ev","source_id":"src","capture_status":"verified","path":"snap.bin"}`, "snap.bin", []byte(asset))
		var object domain.Object
		Expect(f2.store.Write(context.Background(), func(tx app.WriteTx) error {
			entry, e := tx.QueryEntry("14141414-1414-4141-8141-141414141414", "snap.bin")
			if e != nil {
				return e
			}
			object = domain.Object{Hash: entry.Hash, Size: entry.Size}
			return nil
		})).To(Succeed())
		f2.store.DeleteObject(object.Hash)
		response, e = f2.verify("30000000-0000-4000-8000-000000000002", "")
		Expect(e).NotTo(HaveOccurred())
		Expect(outcome(t, response)["reason"]).To(Equal("missing_retained_bytes"))

		// Corrupt retained object withholds payload with integrity reason.
		f3 := newVerificationFixture(t)
		f3.buildVersion(`{"id":"src","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"`+vsha([]byte(asset))+`","asset_path":"snap.bin"}`, `{"id":"ev","source_id":"src","capture_status":"verified","path":"snap.bin"}`, "snap.bin", []byte(asset))
		var again domain.Object
		Expect(f3.store.Write(context.Background(), func(tx app.WriteTx) error {
			entry, e := tx.QueryEntry("14141414-1414-4141-8141-141414141414", "snap.bin")
			if e != nil {
				return e
			}
			again = domain.Object{Hash: entry.Hash, Size: entry.Size}
			return nil
		})).To(Succeed())
		f3.store.CorruptObject(again.Hash, bytes.Repeat([]byte("x"), int(again.Size)))
		response, e = f3.verify("30000000-0000-4000-8000-000000000003", "")
		Expect(e).NotTo(HaveOccurred())
		Expect(outcome(t, response)["reason"]).To(Equal("retained_bytes_corrupt"))
	})

	It("settles an interrupted check with an in-flight read pin on Recover", func() {
		t := GinkgoT()
		f := newVerificationFixture(t)
		cs := &crashableSourceStore{MemoryStore: f.store}
		asset := "retained crash bytes\n"
		parked, release := make(chan struct{}), make(chan struct{})
		blocking := &blockingReadBytes{inner: f.store, park: func() { close(parked); <-release }}
		f.core = appsource.New(cs, f.auth, blocking, f.reader)
		f.buildVersion(`{"id":"src","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"`+vsha([]byte(asset))+`","asset_path":"snap.bin"}`, `{"id":"ev","source_id":"src","capture_status":"verified","path":"snap.bin"}`, "snap.bin", []byte(asset))
		key := "a1100000-0000-4000-8000-000000000003"
		done := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			_, e := f.core.Verify(context.Background(), f.token, f.version, "ev", key, []byte(`{}`))
			done <- e
		}()
		<-parked
		Expect(intentOpenInStore(f.store, key)).To(BeTrue())
		pins, _, e := f.store.SourceCheckObservations(context.Background())
		Expect(e).NotTo(HaveOccurred())
		Expect(pins).To(BeNumerically(">=", 1))
		cs.closed.Store(true)
		f.store.SetStore(cs)
		close(release)
		Expect(<-done).To(HaveOccurred())
		f.store.SetStore(f.store)
		cs.closed.Store(false)
		f.store.SimulateRestart()
		Expect(f.core.Recover(context.Background())).To(Succeed())
		Expect(intentOpenInStore(f.store, key)).To(BeFalse())
		pins, _, e = f.store.SourceCheckObservations(context.Background())
		Expect(e).NotTo(HaveOccurred())
		Expect(pins).To(Equal(0))
		receipt, e := f.auth.Operation(context.Background(), f.token, key)
		Expect(e).NotTo(HaveOccurred())
		Expect(receipt.State).To(Equal("failed"))
		Expect(string(receipt.Response.Body)).To(ContainSubstring("interrupted_before_commit"))
	})

	It("keeps a committed verification receipt intact across restart and Recover", func() {
		t := GinkgoT()
		f := newVerificationFixture(t)
		f.reader.blobs[gitRevision+"\x00f.txt"] = "data\n"
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"f.txt"}`, "", nil)
		f.configure(gitMapping("/mem/repo"))
		key := "a1100000-0000-4000-8000-000000000002"
		response, e := f.core.Verify(context.Background(), f.token, f.version, "ev", key, []byte(`{}`))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(201))
		f.store.SimulateRestart()
		Expect(f.core.Recover(context.Background())).To(Succeed())
		receipt, e := f.auth.Operation(context.Background(), f.token, key)
		Expect(e).NotTo(HaveOccurred())
		Expect(receipt.State).To(Equal("completed"))
	})

	It("keeps a consistent terminal receipt and resolves its reopened intent (G6)", func() {
		t := GinkgoT()
		f := newVerificationFixture(t)
		f.reader.blobs[gitRevision+"\x00f.txt"] = "data\n"
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"f.txt"}`, "", nil)
		f.configure(gitMapping("/mem/repo"))
		principal := ownerPrincipal(f)
		failed := "a1600000-0000-4000-8000-000000000001"
		f.reader.hook = func() {
			f.reader.hook = nil
			Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
				cfg, e := tx.Configuration()
				if e != nil {
					return e
				}
				return tx.SetConfiguration(domain.Configuration{Revision: cfg.Revision, Value: cfg.Value, Actor: "bump"}, cfg.Revision)
			})).To(Succeed())
		}
		response, e := f.core.Verify(context.Background(), f.token, f.version, "ev", failed, []byte(`{}`))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(412))
		completed := "a1600000-0000-4000-8000-000000000003"
		response, e = f.core.Verify(context.Background(), f.token, f.version, "ev", completed, []byte(`{}`))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(201))
		stored := map[string]domain.Receipt{}
		for _, key := range []string{failed, completed} {
			receipt, e := f.auth.Operation(context.Background(), f.token, key)
			Expect(e).NotTo(HaveOccurred())
			stored[key] = receipt
			Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
				return tx.TestReopenIntent(key, principal)
			})).To(Succeed())
			Expect(intentOpenInStore(f.store, key)).To(BeTrue())
		}
		Expect(f.core.Recover(context.Background())).To(Succeed())
		for key, state := range map[string]string{failed: "failed", completed: "completed"} {
			receipt, e := f.auth.Operation(context.Background(), f.token, key)
			Expect(e).NotTo(HaveOccurred())
			Expect(receipt.State).To(Equal(stored[key].State))
			Expect(receipt.Response.Status).To(Equal(stored[key].Response.Status))
			Expect(receipt.Response.Body).To(Equal(stored[key].Response.Body))
			Expect(intentOpenInStore(f.store, key)).To(BeFalse())
			var intent domain.CheckIntent
			Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
				var e error
				intent, e = tx.CheckIntentByOperation(principal, key)
				return e
			})).To(Succeed())
			Expect(intent.State).To(Equal(state))
		}
	})

	It("names the intent for a contradictory completed receipt without a verification row (G6)", func() {
		t := GinkgoT()
		f := newVerificationFixture(t)
		key := "a1600000-0000-4000-8000-000000000002"
		intentID := "a1600000-0000-4000-8000-0000000000f1"
		principal := ownerPrincipal(f)
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			if _, existing, e := tx.ReserveOperation(domain.Request{Key: domain.OperationKey{PrincipalID: principal, OperationID: key}, Method: "POST", Target: appsource.CanonicalTarget("v", "e")}, nil); e != nil || existing {
				return e
			}
			if e := tx.CompleteOperation(domain.OperationKey{PrincipalID: principal, OperationID: key}, domain.Response{Status: 201, Body: []byte(`{"data":{}}`)}); e != nil {
				return e
			}
			return tx.PutCheckIntent(domain.CheckIntent{ID: intentID, OperationID: key, PrincipalID: principal, Kind: "verification", CanonicalTarget: []byte(`{"route":"/x"}`), ConfigRevision: 1, PermissionsRevision: 1, State: "open", CreatedAt: "2026-01-01T00:00:00.000Z"})
		})).To(Succeed())
		err := f.core.Recover(context.Background())
		Expect(err).To(MatchError(appsource.ErrRecoveryContradiction))
		Expect(err.Error()).To(ContainSubstring(intentID))
		Expect(intentOpenInStore(f.store, key)).To(BeTrue())
	})
})
