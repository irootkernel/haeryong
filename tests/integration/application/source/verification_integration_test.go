package source_test

import (
	"context"
	"errors"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	importer "haeryong.local/haeryong/internal/application/import"
	appsource "haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var errStorageLookupFailure = errors.New("simulated storage lookup failure")

type objectFailingStore struct {
	app.Store
}

func (s objectFailingStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error { return fn(objectFailingTx{WriteTx: tx}) })
}

type objectFailingTx struct {
	app.WriteTx
}

func (objectFailingTx) Object(string) (domain.Object, error) {
	return domain.Object{}, errStorageLookupFailure
}

var _ = Describe("source verification and importer body expectation composition", Label("integration"), func() {
	It("D3 adopts from the reserved hash when the upload is abandoned mid-check and leaves no pin", func() {
		t := GinkgoT()
		f := newVerificationFixture(t)
		core := importer.New(f.store, f.auth, f.store, staging.New())
		blob := "package main\n\nfunc main() {}\n"
		f.reader.blobs[gitRevision+"\x00pkg/main.go"] = blob
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"pkg/main.go","line_start":3,"line_end":3}`, "", nil)
		f.configure(gitMapping("/mem/repo"))
		key := "95000000-0000-4000-8000-000000000001"
		uploadID := stageBodyExpectation(t, f, core, key, "func main() {}\n")
		f.core.Fault = func(stage string) error {
			if stage == "after_pins" {
				Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
					return tx.AbandonUpload(uploadID)
				})).To(Succeed())
			}
			return nil
		}
		response, e := f.core.Verify(context.Background(), f.token, f.version, "ev", key, []byte(`{"expected_excerpt_ref":{"upload_id":"`+uploadID+`"}}`))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(201))
		Expect(outcome(t, response)["outcome"]).To(Equal("matched"))
		var stored domain.CitationVerification
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			row, e := tx.LatestVerification(f.version, "ev")
			if e != nil {
				return e
			}
			stored = row
			return nil
		})).To(Succeed())
		Expect(stored.ExpectedExcerptRef).NotTo(BeEmpty())
		pins, refs, e := f.store.SourceCheckObservations(context.Background())
		Expect(e).NotTo(HaveOccurred())
		Expect(pins).To(Equal(0))
		Expect(refs).To(Equal(1))
	})

	It("G10 invalid UTF-8 referenced expectation settles 400 with pin and intent cleanup", func() {
		t := GinkgoT()
		f := newVerificationFixture(t)
		core := importer.New(f.store, f.auth, f.store, staging.New())
		blob := "package main\n\nfunc main() {}\n"
		f.reader.blobs[gitRevision+"\x00pkg/main.go"] = blob
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"pkg/main.go","line_start":3,"line_end":3}`, "", nil)
		f.configure(gitMapping("/mem/repo"))
		key := "a1700000-0000-4000-8000-000000000003"
		uploadID := stageBodyExpectationAs(t, f, core, f.token, key, []byte("func main() {}\n\xff\xfe"))
		response, e := f.core.Verify(context.Background(), f.token, f.version, "ev", key, []byte(`{"expected_excerpt_ref":{"upload_id":"`+uploadID+`"}}`))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(400))
		Expect(errorCode(t, response)).To(Equal("INVALID_REQUEST"))
		receipt, e := f.auth.Operation(context.Background(), f.token, key)
		Expect(e).NotTo(HaveOccurred())
		Expect(receipt.State).To(Equal("failed"))
		Expect(receipt.Response.Status).To(Equal(400))
		principal := ownerPrincipal(f)
		var intent domain.CheckIntent
		var rows int
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			var e error
			if intent, e = tx.CheckIntentByOperation(principal, key); e != nil {
				return e
			}
			history, e := tx.Verifications(f.version, "ev", "", "", 10)
			rows = len(history)
			return e
		})).To(Succeed())
		Expect(intent.State).To(Equal("failed"))
		Expect(rows).To(Equal(0))
		pins, _, e := f.store.SourceCheckObservations(context.Background())
		Expect(e).NotTo(HaveOccurred())
		Expect(pins).To(Equal(0))
	})

	It("G10 failed lookup of referenced expectation object rolls back reservation atomically", func() {
		t := GinkgoT()
		f := newVerificationFixture(t)
		core := importer.New(f.store, f.auth, f.store, staging.New())
		f.reader.blobs[gitRevision+"\x00pkg/main.go"] = "package main\n\nfunc main() {}\n"
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"pkg/main.go","line_start":3,"line_end":3}`, "", nil)
		f.configure(gitMapping("/mem/repo"))
		key := "a1700000-0000-4000-8000-000000000006"
		uploadID := stageBodyExpectationAs(t, f, core, f.token, key, []byte("func main() {}\n"))
		f.core = appsource.New(objectFailingStore{Store: f.store}, f.auth, f.store, f.reader)
		_, e := f.verify(key, `{"expected_excerpt_ref":{"upload_id":"`+uploadID+`"}}`)
		Expect(e).To(MatchError(errStorageLookupFailure))
		_, e = f.auth.Operation(context.Background(), f.token, key)
		Expect(e).To(MatchError(domain.ErrNotFound))
		principal := ownerPrincipal(f)
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			_, e := tx.CheckIntentByOperation(principal, key)
			return e
		})).To(MatchError(domain.ErrNotFound))
		pins, _, e := f.store.SourceCheckObservations(context.Background())
		Expect(e).NotTo(HaveOccurred())
		Expect(pins).To(Equal(0))
	})

	It("S11 settles a crash after reservation with referenced expectation pin and open intent", func() {
		t := GinkgoT()
		f := newVerificationFixture(t)
		cs := &crashableStore{MemoryStore: f.store}
		f.core = appsource.New(cs, f.auth, f.store, f.reader)
		f.reader.blobs[gitRevision+"\x00pkg/main.go"] = "package main\n\nfunc main() {}\n"
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"pkg/main.go","line_start":3,"line_end":3}`, "", nil)
		f.configure(gitMapping("/mem/repo"))
		key := "a1100000-0000-4000-8000-000000000001"
		uploadID := stageBodyExpectation(t, f, importer.New(f.store, f.auth, f.store, staging.New()), key, "func main() {}\n")
		parked, release := make(chan struct{}), make(chan struct{})
		f.reader.hook = func() {
			f.reader.hook = nil
			close(parked)
			<-release
		}
		done := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			_, e := f.core.Verify(context.Background(), f.token, f.version, "ev", key, []byte(`{"expected_excerpt_ref":{"upload_id":"`+uploadID+`"}}`))
			done <- e
		}()
		<-parked
		pins, _, e := f.store.SourceCheckObservations(context.Background())
		Expect(e).NotTo(HaveOccurred())
		Expect(pins).To(BeNumerically(">=", 1))
		cs.closed.Store(true)
		close(release)
		Expect(<-done).To(HaveOccurred())
		cs.closed.Store(false)
		f.store.SimulateRestart()
		Expect(f.core.Recover(context.Background())).To(Succeed())
		pins, _, e = f.store.SourceCheckObservations(context.Background())
		Expect(e).NotTo(HaveOccurred())
		Expect(pins).To(Equal(0))
		receipt, e := f.auth.Operation(context.Background(), f.token, key)
		Expect(e).NotTo(HaveOccurred())
		Expect(receipt.State).To(Equal("failed"))
		Expect(string(receipt.Response.Body)).To(ContainSubstring("interrupted_before_commit"))
	})
})
