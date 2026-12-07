package source_test

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	importer "haeryong.local/haeryong/internal/application/import"
	appsource "haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("restart sweeps resolve crashed staged checks (S11)", Label("integration"), func() {
	t := GinkgoT()

	It("settles a real crash after reservation: the reservation pin and the open intent", func() {
		f := newReopenFixture(t)
		f.reader.blobs[gitRevision+"\x00pkg/main.go"] = "package main\n\nfunc main() {}\n"
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"pkg/main.go","line_start":3,"line_end":3}`, "", nil)
		f.configure(gitMapping(t.TempDir()))
		key := "a1100000-0000-4000-8000-000000000001"
		// A referenced expectation pins its object to the intent from
		// reservation to commit (C6), so the crash leaves that pin.
		uploadID := stageBodyExpectation(t, &f.vFixture, importer.New(f.store, f.auth, f.store, staging.New()), key, "func main() {}\n")
		// The check parks in the source read after reservation; the store
		// closes underneath it like a process crash, so its settlement fails.
		parked, release := make(chan struct{}), make(chan struct{})
		f.reader.hook = func() {
			f.reader.hook = nil
			close(parked)
			<-release
		}
		f.crashDuring(key, []byte(`{"expected_excerpt_ref":{"upload_id":"`+uploadID+`"}}`), parked, release)
		f.expectCrashState(t, key)
		f.expectSwept(t, key)
	})

	It("settles a real crash with an in-flight read pin", func() {
		f := newReopenFixture(t)
		asset := "retained crash bytes\n"
		// The retained-snapshot read holds an intent-owned pin while it
		// streams; park inside that read after the pin was acquired.
		parked, release := make(chan struct{}), make(chan struct{})
		blocking := &blockingBytes{inner: f.store, park: func() { close(parked); <-release }}
		f.core = appsource.New(f.store, f.auth, blocking, f.reader)
		f.buildVersion(`{"id":"src","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"`+vsha([]byte(asset))+`","asset_path":"snap.bin"}`, `{"id":"ev","source_id":"src","capture_status":"verified","path":"snap.bin"}`, "snap.bin", []byte(asset))
		key := "a1100000-0000-4000-8000-000000000003"
		f.crashDuring(key, []byte(`{}`), parked, release)
		f.expectCrashState(t, key)
		f.expectSwept(t, key)
	})

	It("completes a receipt for a committed verification after restart", func() {
		f := newReopenFixture(t)
		f.reader.blobs[gitRevision+"\x00f.txt"] = "data\n"
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"f.txt"}`, "", nil)
		f.configure(gitMapping(t.TempDir()))
		key := "a1100000-0000-4000-8000-000000000002"
		response, e := f.core.Verify(context.Background(), f.token, f.version, "ev", key, []byte(`{}`))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(201))
		// A restart resolves nothing new but keeps the terminal receipt.
		f.restart(t)
		receipt, e := f.auth.Operation(context.Background(), f.token, key)
		Expect(e).NotTo(HaveOccurred())
		Expect(receipt.State).To(Equal("completed"))
	})
})

// G6: terminal receipts are preserved and checked against the result rows.
var _ = Describe("recover receipt consistency (G6)", Label("integration"), func() {
	t := GinkgoT()

	It("keeps a consistent terminal receipt and resolves its reopened intent", func() {
		f := newReopenFixture(t)
		f.reader.blobs[gitRevision+"\x00f.txt"] = "data\n"
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"f.txt"}`, "", nil)
		f.configure(gitMapping(t.TempDir()))
		principal := ownerPrincipal(&f.vFixture)
		// A settled 412 (a configuration change between reservation and
		// commit) and a completed 201, each with its intent reopened: the
		// crash-between-result-and-intent state.
		failed := "a1600000-0000-4000-8000-000000000001"
		f.reader.hook = func() {
			f.reader.hook = nil
			bumpConfig(t, &f.vFixture)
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
			Expect(f.intentOpen(f.store, key)).To(BeTrue())
		}
		Expect(f.core.Recover(context.Background())).To(Succeed())
		for key, state := range map[string]string{failed: "failed", completed: "completed"} {
			receipt, e := f.auth.Operation(context.Background(), f.token, key)
			Expect(e).NotTo(HaveOccurred())
			Expect(receipt.State).To(Equal(stored[key].State), "the terminal receipt is kept")
			Expect(receipt.Response.Status).To(Equal(stored[key].Response.Status))
			Expect(receipt.Response.Body).To(Equal(stored[key].Response.Body))
			Expect(f.intentOpen(f.store, key)).To(BeFalse(), "the reopened intent is resolved")
			var intent domain.CheckIntent
			Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
				var e error
				intent, e = tx.CheckIntentByOperation(principal, key)
				return e
			})).To(Succeed())
			Expect(intent.State).To(Equal(state))
		}
	})

	It("names the intent for a contradictory completed receipt without a verification row", func() {
		f := newReopenFixture(t)
		key := "a1600000-0000-4000-8000-000000000002"
		intentID := "a1600000-0000-4000-8000-0000000000f1"
		principal := ownerPrincipal(&f.vFixture)
		// A completed receipt with NO verification row: a contradiction.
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
		Expect(err.Error()).To(ContainSubstring(intentID), "the error names the intent")
		Expect(f.intentOpen(f.store, key)).To(BeTrue(), "the contradiction is not resolved silently")
	})
})
