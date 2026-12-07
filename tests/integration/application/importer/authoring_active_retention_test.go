package importer_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/retention"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func confirmAuthoringRetention(f *authoringFixture, retChanges map[string]any) int64 {
	GinkgoHelper()
	cfgSvc := configuration.New(f.store, f.auth, nil)
	cur, err := f.store.Configuration(ctx)
	Expect(err).NotTo(HaveOccurred())
	pr, err := cfgSvc.Plan(ctx, f.token, key(GinkgoT()), configuration.PlanRequest{
		Scope:            configuration.Scope{Kind: "library"},
		ExpectedRevision: cur.Revision,
		Changes:          map[string]any{"retention": retChanges},
	})
	Expect(err).NotTo(HaveOccurred())
	var plan struct {
		PlanID string `json:"plan_id"`
	}
	Expect(json.Unmarshal(pr.Body, &plan)).To(Succeed())
	cr, err := cfgSvc.Commit(ctx, f.token, plan.PlanID, plan.PlanID, configuration.CommitRequest{
		ExpectedRevision: cur.Revision,
		Confirmed:        true,
	})
	Expect(err).NotTo(HaveOccurred())
	var committed struct {
		ConfigRevision int64 `json:"config_revision"`
	}
	Expect(json.Unmarshal(cr.Body, &committed)).To(Succeed())
	return committed.ConfigRevision
}

func seedAgedTrashedAuthoringDoc(f *authoringFixture, clk *retention.FakeClock) string {
	GinkgoHelper()
	docID := key(GinkgoT())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		return tx.CreateDocument(domain.Document{ID: docID, ProjectID: f.project, Title: "aged-trash-" + docID})
	})).To(Succeed())
	trashedAt := clk.WallNow().UTC().Round(0).Format(time.RFC3339Nano)
	f.execSQL("UPDATE documents SET lifecycle='trash', previous_lifecycle='active', trashed_at='" + trashedAt + "', revision=revision+1, trash_generation=trash_generation+1 WHERE document_id='" + docID + "'")
	// Advance fake clock comfortably past 1m retention window without exceeding 15m forward jump tolerance.
	clk.Advance(2 * time.Minute)
	return docID
}

var _ = Describe("TASK-009-05 Dossier 3.6 item 5 live authoring lifecycles during enabled retention", Label("persistence"), func() {
	It("T00905-E8-1 preserves open authoring root across superseded lease takeover, RecoverSpool, and active retention sweep completing eligible trash purge", func() {
		f := newAuthoringFixture()
		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)
		f.store.SetClock(clk)

		f.write("overview.html", "unsaved local authoring bytes under superseded lease")
		f.write("assets/notes.txt", "protected local asset bytes")
		staleView := f.view

		// Takeover supersedes the original lease precondition (local-authoring leases use exact identity, not time TTL).
		taken, err := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: staleView.WorkID})
		Expect(err).NotTo(HaveOccurred())
		Expect(json.Unmarshal(taken.Body, &f.view)).To(Succeed())
		Expect(f.view.Precondition.Lease).NotTo(Equal(staleView.Precondition.Lease))

		// Confirm superseded lease precondition is rejected while the workspace root stays protected.
		digest, err := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
		Expect(err).NotTo(HaveOccurred())
		_, err = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{
			Action:          "submit",
			Precondition:    &staleView.Precondition,
			SubmittedDigest: digest,
		})
		Expect(err).To(MatchError(domain.ErrPrecondition))

		// Drop an abandoned provider spool artifact in the shared provider-spool scratch root
		// and run real codex.Driver.RecoverSpool alongside enabled retention.
		spoolRoot := filepath.Join(f.profile.DataDir, "storage", "provider-spool")
		abandonedSpool := filepath.Join(spoolRoot, "provider-output-abandoned-1")
		Expect(os.WriteFile(abandonedSpool, []byte("abandoned spool"), 0o600)).To(Succeed())
		drv := &codex.Driver{Scratch: spoolRoot}
		Expect(drv.RecoverSpool()).To(Succeed())
		_, statErr := os.Stat(abandonedSpool)
		Expect(os.IsNotExist(statErr)).To(BeTrue(), "RecoverSpool must clean abandoned provider-output-* spool files")

		confirmAuthoringRetention(f, map[string]any{
			"auto_purge_enabled":   true,
			"trash":                "1m",
			"backups":              "1m",
			"completed_job_detail": "1m",
			"diagnostic_data":      "1m",
		})
		trashedDoc := seedAgedTrashedAuthoringDoc(f, clk)

		coord := retention.New(f.store, f.auth, f.store, f.store, clk)
		coord.PollInterval = 0
		sweepJob, err := coord.AdmitSweep(ctx, "scheduled")
		Expect(err).NotTo(HaveOccurred())
		Expect(sweepJob).NotTo(BeEmpty())
		Expect(coord.Process(ctx, sweepJob)).To(Succeed())

		// Eligible trash document WAS actually purged while protected authoring bytes survived intact!
		docAfter, err := f.store.Document(ctx, trashedDoc)
		Expect(err).NotTo(HaveOccurred())
		Expect(docAfter.Lifecycle).To(Equal("purged"))

		gotOverview, err := os.ReadFile(filepath.Join(f.view.AbsolutePath, "overview.html"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(gotOverview)).To(Equal("unsaved local authoring bytes under superseded lease"))
		gotAsset, err := os.ReadFile(filepath.Join(f.view.AbsolutePath, "assets/notes.txt"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(gotAsset)).To(Equal("protected local asset bytes"))

		trees, err := f.store.DiscoverProtectedTrees(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(trees.Policy).To(Equal("indefinite_protected"))
		Expect(trees.TotalCount).To(BeNumerically(">=", 1))
	})

	It("T00905-E8-2 preserves interrupted install journal and displaced tree across physical store reopen, RecoverSpool, and enabled retention sweep completing eligible cleanup", func() {
		f := newAuthoringFixture()
		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)
		f.store.SetClock(clk)

		draft := readyAuthoringManaged(f)
		root := f.view.AbsolutePath

		// Trigger real interrupted install (commit rollback after rename -> Installing != "" & real Displaced tree).
		original := f.core.Store
		f.core.Store = &authoringInstallStore{
			Store:   original,
			work:    f.view.WorkID,
			mode:    "commit",
			failure: os.ErrPermission,
		}
		_, err := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{
			Action:            "materialize",
			WorkID:            f.view.WorkID,
			Precondition:      &f.view.Precondition,
			CandidateID:       draft.ID,
			CandidateRevision: draft.Revision,
		})
		Expect(err).To(HaveOccurred())
		f.core.Store = original

		var interrupted domain.AuthoringWork
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			var wErr error
			interrupted, wErr = tx.AuthoringWork(f.view.WorkID)
			return wErr
		})).To(Succeed())
		Expect(interrupted.Installing).NotTo(BeEmpty())
		Expect(interrupted.Displaced).To(BeADirectory())
		displacedDigestBefore, err := importer.AuthoringDigest(ctx, interrupted.Displaced)
		Expect(err).NotTo(HaveOccurred())
		rootDigestBefore, err := importer.AuthoringDigest(ctx, root)
		Expect(err).NotTo(HaveOccurred())

		// Real physical store close + reopen (runs startup Prepare + recoverAuthoringCaptures) + RecoverSpool!
		f.fixture.reopen(GinkgoT())
		f.a.Core = f.core
		f.store.SetClock(clk)

		drv := &codex.Driver{Scratch: filepath.Join(f.profile.DataDir, "storage", "provider-spool")}
		Expect(drv.RecoverSpool()).To(Succeed())

		confirmAuthoringRetention(f, map[string]any{
			"auto_purge_enabled":   true,
			"trash":                "1m",
			"backups":              "1m",
			"completed_job_detail": "1m",
			"diagnostic_data":      "1m",
		})
		trashedDoc := seedAgedTrashedAuthoringDoc(f, clk)

		// Protected tree discovery must report unresolved_install_journals + open_or_conflicted_authoring_roots.
		treesBefore, err := f.store.DiscoverProtectedTrees(ctx)
		Expect(err).NotTo(HaveOccurred())
		counts := map[string]int{}
		for _, cls := range treesBefore.Classes {
			counts[cls.Class] = cls.Count
		}
		Expect(counts["unresolved_install_journals"]).To(BeNumerically(">=", 1))
		Expect(counts["open_or_conflicted_authoring_roots"]).To(BeNumerically(">=", 1))

		// Run real enabled retention sweep -> eligible trash purged while install journal & displaced tree survive!
		coord := retention.New(f.store, f.auth, f.store, f.store, clk)
		coord.PollInterval = 0
		sweepJob, err := coord.AdmitSweep(ctx, "scheduled")
		Expect(err).NotTo(HaveOccurred())
		Expect(sweepJob).NotTo(BeEmpty())
		Expect(coord.Process(ctx, sweepJob)).To(Succeed())

		docAfter, err := f.store.Document(ctx, trashedDoc)
		Expect(err).NotTo(HaveOccurred())
		Expect(docAfter.Lifecycle).To(Equal("purged"))

		displacedDigestAfter, err := importer.AuthoringDigest(ctx, interrupted.Displaced)
		Expect(err).NotTo(HaveOccurred())
		Expect(displacedDigestAfter).To(Equal(displacedDigestBefore))
		rootDigestAfter, err := importer.AuthoringDigest(ctx, root)
		Expect(err).NotTo(HaveOccurred())
		Expect(rootDigestAfter).To(Equal(rootDigestBefore))

		// Explicit reopen still recovers the interrupted install cleanly with displaced tree intact!
		reopened, err := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{
			Action: "reopen",
			WorkID: f.view.WorkID,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(json.Unmarshal(reopened.Body, &f.view)).To(Succeed())
		Expect(filepath.Join(root, "read.html")).To(BeAnExistingFile())
		Expect(interrupted.Displaced).To(BeADirectory())
	})

	It("T00905-E8-3 preserves concurrent local Save and draft adoption with exact operation receipt while an active enabled retention sweep completes eligible cleanup", func() {
		f := newAuthoringFixture()
		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)
		f.store.SetClock(clk)

		f.write("overview.html", "concurrent save authoring bytes")
		f.write("assets/style.css", "body{color:navy}")

		confirmAuthoringRetention(f, map[string]any{
			"auto_purge_enabled":   true,
			"trash":                "1m",
			"backups":              "1m",
			"completed_job_detail": "1m",
			"diagnostic_data":      "1m",
		})
		trashedDoc := seedAgedTrashedAuthoringDoc(f, clk)

		coord := retention.New(f.store, f.auth, f.store, f.store, clk)
		coord.PollInterval = 0
		sweepJob, err := coord.AdmitSweep(ctx, "scheduled")
		Expect(err).NotTo(HaveOccurred())
		Expect(sweepJob).NotTo(BeEmpty())

		entered := make(chan struct{})
		release := make(chan struct{})
		var enteredOnce, releaseOnce sync.Once
		releaseNow := func() { releaseOnce.Do(func() { close(release) }) }
		defer releaseNow()

		coord.Fault = func(stage string) error {
			if stage == "trash_before_item" {
				enteredOnce.Do(func() { close(entered) })
				<-release
			}
			return nil
		}

		sweepDone := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			sweepDone <- coord.Process(ctx, sweepJob)
		}()

		select {
		case <-entered:
		case err := <-sweepDone:
			Fail("sweep finished before trash_before_item cutpoint: " + err.Error())
		case <-time.After(10 * time.Second):
			Fail("timed out waiting for active retention sweep cutpoint")
		}

		// While the active retention sweep is mid-flight, perform a real local Save (submit) + adoption (PublishDraft)!
		saveOp := key(GinkgoT())
		saveResp, err := f.submit(saveOp)
		Expect(err).NotTo(HaveOccurred())
		savedDraft := f.saved(saveResp)
		Expect(savedDraft.State).To(Equal("ready"))

		pubOp := key(GinkgoT())
		_, err = f.core.PublishDraft(ctx, f.token, pubOp, savedDraft.ID, savedDraft.ETag)
		Expect(err).NotTo(HaveOccurred())

		// Release the active retention sweep and confirm it completes eligible trash cleanup!
		releaseNow()
		select {
		case err := <-sweepDone:
			Expect(err).NotTo(HaveOccurred())
		case <-time.After(10 * time.Second):
			Fail("timed out waiting for active retention sweep completion")
		}

		docAfter, err := f.store.Document(ctx, trashedDoc)
		Expect(err).NotTo(HaveOccurred())
		Expect(docAfter.Lifecycle).To(Equal("purged"))

		// Verify concurrent Save/adoption draft, published version bytes, operation receipt, and workspace bytes all survived intact!
		publishedDraft, err := f.core.Draft(ctx, f.token, savedDraft.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(publishedDraft.PublishedVersionID).NotTo(BeNil())
		ver, err := f.store.Version(ctx, *publishedDraft.PublishedVersionID)
		Expect(err).NotTo(HaveOccurred())
		Expect(authoringFileBytes(f.fixture, ver.ContentSetID)).To(Equal(map[string]string{
			"overview.html":    "concurrent save authoring bytes",
			"assets/style.css": "body{color:navy}",
		}))

		receipt, err := f.auth.Operation(ctx, f.token, saveOp)
		Expect(err).NotTo(HaveOccurred())
		Expect(receipt.Response.Status).To(Equal(200))

		wsBytes, err := os.ReadFile(filepath.Join(f.view.AbsolutePath, "overview.html"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(wsBytes)).To(Equal("concurrent save authoring bytes"))
	})
})
