package source_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	importer "haeryong.local/haeryong/internal/application/import"
	appsource "haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("evidence verification retained bytes", Label("integration"), func() {
	t := GinkgoT()

	It("reads snapshot-kind evidence from retained bytes and splits corrupt from missing", func() {
		asset := "retained exact bytes\n"
		f := newVerificationFixture(t)
		f.buildVersion(`{"id":"src","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"`+vsha([]byte(asset))+`","asset_path":"snap.bin"}`, `{"id":"ev","source_id":"src","capture_status":"verified","path":"snap.bin"}`, "snap.bin", []byte(asset))
		response, e := f.verify("30000000-0000-4000-8000-000000000001", `{"expected_bytes_sha256":"`+vsha([]byte(asset))+`"}`)
		Expect(e).NotTo(HaveOccurred())
		Expect(outcome(t, response)["outcome"]).To(Equal("matched"))

		// A missing retained object is an honest unavailable fact.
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
		Expect(os.Remove(filepath.Join(f2.dataDir, "storage", "objects", object.Hash))).To(Succeed())
		response, e = f2.verify("30000000-0000-4000-8000-000000000002", "")
		Expect(e).NotTo(HaveOccurred())
		Expect(outcome(t, response)["reason"]).To(Equal("missing_retained_bytes"))

		// A corrupt retained object withholds payload with the integrity
		// reason, never a success-shaped view.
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
		Expect(os.WriteFile(filepath.Join(f3.dataDir, "storage", "objects", again.Hash), bytes.Repeat([]byte("x"), int(again.Size)), 0600)).To(Succeed())
		response, e = f3.verify("30000000-0000-4000-8000-000000000003", "")
		Expect(e).NotTo(HaveOccurred())
		Expect(outcome(t, response)["reason"]).To(Equal("retained_bytes_corrupt"))
	})
})

// D3: adoption survives an upload abandoned mid-check.
var _ = Describe("expectation adoption resilience", Label("integration"), func() {
	t := GinkgoT()
	It("adopts from the reserved hash when the upload is abandoned mid-check and leaves no pin", func() {
		f := newVerificationFixture(t)
		core := importer.New(f.store, f.auth, f.store, staging.New())
		blob := "package main\n\nfunc main() {}\n"
		f.reader.blobs[gitRevision+"\x00pkg/main.go"] = blob
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"pkg/main.go","line_start":3,"line_end":3}`, "", nil)
		f.configure(gitMapping(t.TempDir()))
		key := "95000000-0000-4000-8000-000000000001"
		uploadID := stageBodyExpectation(t, f, core, key, "func main() {}\n")
		// Abandon the upload after the seal, before the check completes.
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
		first := outcome(t, response)
		Expect(first["outcome"]).To(Equal("matched"))
		var stored domain.CitationVerification
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			row, e := tx.LatestVerification(f.version, "ev")
			if e != nil {
				return e
			}
			stored = row
			return nil
		})).To(Succeed())
		Expect(stored.ExpectedExcerptRef).NotTo(BeEmpty(), "the expectation reference is recorded")
		pins, refs, e := f.store.SourceCheckObservations(context.Background())
		Expect(e).NotTo(HaveOccurred())
		Expect(pins).To(Equal(0), "no intent pin is left behind")
		Expect(refs).To(Equal(1), "the expectation object stays referenced")
	})
})

var errFoundationStorageFailure = errors.New("database disk image is malformed")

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
	return domain.Object{}, errFoundationStorageFailure
}

// G10: an invalid-UTF-8 referenced expectation settles 400 with real SQLite
// pin/intent cleanup.
var _ = It("TestInvalidUTF8ReferenceSettles400", Label("integration"), func() {
	t := GinkgoT()
	f := newVerificationFixture(t)
	core := importer.New(f.store, f.auth, f.store, staging.New())
	blob := "package main\n\nfunc main() {}\n"
	f.reader.blobs[gitRevision+"\x00pkg/main.go"] = blob
	f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"pkg/main.go","line_start":3,"line_end":3}`, "", nil)
	f.configure(gitMapping(t.TempDir()))
	key := "a1700000-0000-4000-8000-000000000003"
	// Stage a sealed body expectation that is NOT valid UTF-8.
	uploadID := stageBodyExpectationAs(t, f, core, f.token, key, []byte("func main() {}\n\xff\xfe"))
	response, e := f.core.Verify(context.Background(), f.token, f.version, "ev", key, []byte(`{"expected_excerpt_ref":{"upload_id":"`+uploadID+`"}}`))
	Expect(e).NotTo(HaveOccurred())
	Expect(response.Status).To(Equal(400))
	Expect(errorCode(t, response)).To(Equal("INVALID_REQUEST"))
	receipt, e := f.auth.Operation(context.Background(), f.token, key)
	Expect(e).NotTo(HaveOccurred())
	Expect(receipt.State).To(Equal("failed"))
	Expect(receipt.Response.Status).To(Equal(400), "the stored failed receipt")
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
	Expect(intent.State).To(Equal("failed"), "the intent is resolved")
	Expect(rows).To(Equal(0), "no verification row")
	pins, _, e := f.store.SourceCheckObservations(context.Background())
	Expect(e).NotTo(HaveOccurred())
	Expect(pins).To(Equal(0), "the intent pin is released")
})

// G10: a failed lookup of the referenced expectation object rolls the whole
// SQLite reservation transaction back: no receipt, no intent and no pin.
var _ = It("TestExpectationObjectLookupFailureRollsBackReservation", Label("integration"), func() {
	t := GinkgoT()
	f := newVerificationFixture(t)
	core := importer.New(f.store, f.auth, f.store, staging.New())
	f.reader.blobs[gitRevision+"\x00pkg/main.go"] = "package main\n\nfunc main() {}\n"
	f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"pkg/main.go","line_start":3,"line_end":3}`, "", nil)
	f.configure(gitMapping(t.TempDir()))
	key := "a1700000-0000-4000-8000-000000000006"
	uploadID := stageBodyExpectationAs(t, f, core, f.token, key, []byte("func main() {}\n"))
	f.core = appsource.New(objectFailingStore{Store: f.store}, f.auth, f.store, f.reader)
	_, e := f.verify(key, `{"expected_excerpt_ref":{"upload_id":"`+uploadID+`"}}`)
	Expect(e).To(MatchError(errFoundationStorageFailure), "the lookup failure is returned, not skipped")
	_, e = f.auth.Operation(context.Background(), f.token, key)
	Expect(e).To(MatchError(domain.ErrNotFound), "no receipt survives the rolled-back reservation")
	principal := ownerPrincipal(f)
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		_, e := tx.CheckIntentByOperation(principal, key)
		return e
	})).To(MatchError(domain.ErrNotFound), "no intent")
	pins, _, e := f.store.SourceCheckObservations(context.Background())
	Expect(e).NotTo(HaveOccurred())
	Expect(pins).To(Equal(0), "no pin")
})
