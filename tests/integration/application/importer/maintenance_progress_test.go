package importer_test

import (
	"encoding/json"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/scan"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("T806LIVE51 fixed 51-version source-less scan makes terminal progress through the real worker and existing derived dispatcher", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	for i := 0; i < 51; i++ {
		f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "<html><body>Owned offline page.</body></html>"), keyUUID())
	}
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var v map[string]any
		if e = json.Unmarshal(cfg.Value, &v); e != nil {
			return e
		}
		policy := v["maintenance"].(map[string]any)
		auto := policy["auto_apply"].(map[string]any)
		auto["related_explanation"] = "disabled"
		auto["topic_assignment"] = "disabled"
		policy["content_generation"] = "disabled"
		cfg.Value, _ = json.Marshal(v)
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
	request := domain.ScanRequest{ProjectID: f.project, Depth: "full_scope", SourceMode: "pinned"}
	raw, _ := json.Marshal(request)
	accepted, e := scan.New(f.store, f.auth, f.store, nil).StartScan(ctx, f.token, keyUUID(), raw, request)
	Expect(e).NotTo(HaveOccurred())
	var response struct {
		ID string `json:"job_id"`
	}
	Expect(json.Unmarshal(accepted.Body, &response)).To(Succeed())
	id := response.ID
	Expect(id).NotTo(BeEmpty())
	worker := scan.NewWorker(f.store, f.store)
	deadline := time.Now().Add(300 * time.Second)
	lastProgress := time.Now()
	lastTerminal := -1
	lastEnum := -1
	lastUnits := -1
	for turn := 0; turn < 2000; turn++ {
		job, e := f.store.Job(ctx, id)
		Expect(e).NotTo(HaveOccurred())
		if job.State == "completed" {
			var report domain.ScanReport
			Expect(json.Unmarshal(job.Result, &report)).To(Succeed())
			Expect(report.Captured.Documents).To(Equal(51))
			Expect(report.Captured.Versions).To(Equal(51))
			Expect(report.EnumerationComplete).To(BeTrue())
			Expect(report.SnapshotBasis.Kind).To(Equal("terminal"))
			return
		}
		Expect(job.State).NotTo(Or(Equal("failed"), Equal("cancelled"), Equal("paused_waiting")), "scan unexpectedly stopped: %s", job.Error)
		var run domain.ScanRun
		var items []domain.JobItem
		var work []domain.Job
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			var e error
			run, e = tx.ScanRun(id)
			if e != nil {
				return e
			}
			items, e = tx.JobItems(id, 0, 256)
			if e != nil {
				return e
			}
			work, e = tx.WorkJobs(256)
			return e
		})).To(Succeed())
		terminalItems := 0
		for _, item := range items {
			switch item.State {
			case "completed", "skipped", "failed", "blocked", "cancelled":
				terminalItems++
			}
		}
		Expect(terminalItems).To(BeNumerically(">=", lastTerminal), "terminal work regressed")
		if terminalItems > lastTerminal || run.EnumVersionOrdinal > lastEnum || run.Denominator.TotalUnits > lastUnits {
			lastProgress = time.Now()
		}
		lastTerminal, lastEnum, lastUnits = terminalItems, run.EnumVersionOrdinal, run.Denominator.TotalUnits
		if time.Since(lastProgress) > 60*time.Second || !time.Now().Before(deadline) {
			summary := map[string]int{}
			for _, item := range items {
				summary[item.State+":"+item.Stage+":"+item.UnitKind+":"+item.Reason]++
			}
			jobs := []string{}
			for _, j := range work {
				jobs = append(jobs, j.Kind+":"+j.State+":"+j.Error)
			}
			detail, _ := json.Marshal([]any{run.Stage, run.EnumVersionOrdinal, summary, jobs, run.Report})
			Fail("51-member scan exceeded 300s overall or 60s without monotonic item/enumeration progress: " + string(detail))
		}
		scanGenerationTurn(f, worker, id)
	}
	Fail("fixed roster scan exceeded bounded turns")
})
