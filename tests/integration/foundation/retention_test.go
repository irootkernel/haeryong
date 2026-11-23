package foundation_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/foundation"
	"haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/recovery"
	"haeryong.local/haeryong/internal/application/retention"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func privateFoundationBackupDir(t GinkgoTInterface) string {
	GinkgoHelper()
	if st, err := os.Stat("/private/tmp"); err == nil && st.IsDir() {
		root, err := os.MkdirTemp("/private/tmp", "haeryong-fnd-ret-*")
		if err == nil {
			Expect(os.Chmod(root, 0o700)).To(Succeed())
			DeferCleanup(func() { _ = os.RemoveAll(root) })
			dest := filepath.Join(root, "backups")
			Expect(os.MkdirAll(dest, 0o700)).To(Succeed())
			Expect(os.Chmod(dest, 0o700)).To(Succeed())
			return dest
		}
	}
	dest := filepath.Join(t.TempDir(), "backups")
	Expect(os.MkdirAll(dest, 0o700)).To(Succeed())
	Expect(os.Chmod(dest, 0o700)).To(Succeed())
	return dest
}

func foundationCommitRetention(t GinkgoTInterface, f *fixture, retChanges map[string]any) int64 {
	GinkgoHelper()
	cfgSvc := configuration.New(f.store, f.auth, nil)
	cur, err := f.store.Configuration(f.ctx)
	Expect(err).NotTo(HaveOccurred())
	pr, err := cfgSvc.Plan(f.ctx, f.token, key(t), configuration.PlanRequest{
		Scope:            configuration.Scope{Kind: "library"},
		ExpectedRevision: cur.Revision,
		Changes:          map[string]any{"retention": retChanges},
	})
	Expect(err).NotTo(HaveOccurred())
	var plan struct {
		PlanID string `json:"plan_id"`
	}
	Expect(json.Unmarshal(pr.Body, &plan)).To(Succeed())
	cr, err := cfgSvc.Commit(f.ctx, f.token, plan.PlanID, plan.PlanID, configuration.CommitRequest{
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

func foundationCreateBackup(t GinkgoTInterface, f *fixture, dest string) (string, domain.CopyResult, string) {
	GinkgoHelper()
	rec := recovery.New(f.store, f.auth, f.store)
	opID := key(t)
	r, err := rec.Submit(f.ctx, f.token, opID, domain.CopyRequest{Action: "backup.create", Destination: dest})
	Expect(err).NotTo(HaveOccurred())
	var res domain.CopyResult
	Expect(json.Unmarshal(r.Body, &res)).To(Succeed())
	for i := 0; i < 300; i++ {
		Expect(f.store.ProcessCopy(f.ctx, res.JobID)).To(Succeed())
		j, jErr := f.store.Job(f.ctx, res.JobID)
		Expect(jErr).NotTo(HaveOccurred())
		if j.State == "completed" {
			return opID, res, filepath.Join(dest, res.ID)
		}
	}
	Fail("backup did not complete")
	return "", res, ""
}

func foundationAgeBackup(f *fixture, setID string, completedAt time.Time) {
	GinkgoHelper()
	Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
		set, err := tx.CopySet(setID)
		if err != nil {
			return err
		}
		set.CompletedAt = completedAt.UTC().Round(0).Format(time.RFC3339Nano)
		return tx.PutCopySet(set)
	})).To(Succeed())
}

func foundationPublishDoc(t GinkgoTInterface, f *fixture, html string) {
	GinkgoHelper()
	upload := f.create(t)
	cp := f.put(t, upload, []byte(html))
	seal := f.complete(t, upload, cp, key(t))
	Expect(f.core.Process(f.ctx, seal)).To(Succeed())
	impResp, err := f.core.Import(f.ctx, f.token, key(t), importer.ImportRequest{UploadID: upload, DocumentPresent: true, VersionID: key(t)})
	Expect(err).NotTo(HaveOccurred())
	impJob := responseID(t, impResp, "job_id")
	Expect(f.core.Process(f.ctx, impJob)).To(Succeed())
}

func buildProductionBinary(t GinkgoTInterface) string {
	GinkgoHelper()
	binary := filepath.Join(t.TempDir(), "haeryong")
	build := exec.Command("go", "build", "-race", "-o", binary, "../../../cmd/haeryong")
	out, err := build.CombinedOutput()
	Expect(err).NotTo(HaveOccurred(), "production build: %v %s", err, out)
	return binary
}

func freeLocalPort(t GinkgoTInterface) int {
	GinkgoHelper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	Expect(err).NotTo(HaveOccurred())
	port := ln.Addr().(*net.TCPAddr).Port
	Expect(ln.Close()).To(Succeed())
	return port
}

var _ = Describe("T00905 Production Daemon Retention Continuation & Public Unavailable Surfaces", Label("persistence"), func() {
	It("T00905-DAEMON-1 continues originating-sweep committed backup custody across real production daemon restart with policy disabled while preserving uncommitted set, backup job, and exact receipt bytes (EEP-T05-03)", func() {
		t := GinkgoT()
		f := newFixture(t)
		foundationPublishDoc(t, f, "<html><body>EEP-T05-03 daemon continuation payload</body></html>")

		principal, err := f.auth.Authenticate(f.ctx, f.token)
		Expect(err).NotTo(HaveOccurred())
		dest := privateFoundationBackupDir(t)

		// Create 3 real verified backups: bCustody (to commit into custody), bUncommitted (aged, stays untouched), bFallback (fresh).
		opCustody, resCustody, _ := foundationCreateBackup(t, f, dest)
		_, resUncommitted, dirUncommitted := foundationCreateBackup(t, f, dest)
		_, _, dirFallback := foundationCreateBackup(t, f, dest)

		now := time.Now().UTC().Round(0)
		foundationAgeBackup(f, resCustody.ID, now.Add(-3*time.Hour))
		foundationAgeBackup(f, resUncommitted.ID, now.Add(-2*time.Hour))

		// Snapshot original backup job and exact persisted operation_receipts bytes before retention touches anything.
		jobBefore, err := f.store.Job(f.ctx, resCustody.JobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jobBefore.State).To(Equal("completed"))
		receiptBefore, err := f.store.Receipt(f.ctx, domain.OperationKey{PrincipalID: principal.PrincipalID, OperationID: opCustody})
		Expect(err).NotTo(HaveOccurred())
		Expect(receiptBefore.Response).NotTo(BeNil())
		origReceiptBody := append([]byte(nil), receiptBefore.Response.Body...)

		// Confirm finite policy and run a REAL originating retention sweep hitting retirement_after_custody_commit
		// on the first aged set (whichever set_id iterates first: ensure bCustody commits into retiring_custody).
		foundationCommitRetention(t, f, map[string]any{
			"auto_purge_enabled": true,
			"backups":            "30m",
		})
		// Keep bUncommitted temporarily fresh until bCustody reaches retiring_custody so bCustody is deterministically the committed set,
		// then age bUncommitted BEFORE disabling policy and restarting the production daemon!
		foundationAgeBackup(f, resUncommitted.ID, now.Add(-5*time.Minute))

		coord := retention.New(f.store, f.auth, f.store, f.store, retention.NewRealClock())
		coord.PollInterval = 0
		sweepJobID, err := coord.AdmitSweep(f.ctx, "manual")
		Expect(err).NotTo(HaveOccurred())
		Expect(sweepJobID).NotTo(BeEmpty())

		f.store.CopyFault = func(phase string) error {
			if phase == "retirement_after_custody_commit" {
				return errors.New("controlled crash after custody commit")
			}
			return nil
		}
		Expect(coord.Process(f.ctx, sweepJobID)).To(HaveOccurred())
		f.store.CopyFault = nil

		// Confirm bCustody is in retiring_custody bound to the real originating sweepJobID.
		var custodySet domain.CopySet
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			var cErr error
			custodySet, cErr = tx.CopySet(resCustody.ID)
			return cErr
		})).To(Succeed())
		Expect(custodySet.Stage).To(Equal("retiring_custody"))
		Expect(custodySet.RetirementRunJobID).To(Equal(sweepJobID))
		custodyDir := filepath.Join(dest, "."+resCustody.ID+".expiring")
		Expect(custodyDir).To(BeADirectory())

		// Make the second uncommitted backup aged, terminate the originating sweep cleanly, and disable auto_purge_enabled!
		foundationAgeBackup(f, resUncommitted.ID, now.Add(-2*time.Hour))
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			jRow, cErr := tx.CancelJob(sweepJobID)
			if cErr != nil {
				return cErr
			}
			if jRow.State != "cancelled" {
				return tx.ConfirmStop(sweepJobID, jRow.AttemptGeneration)
			}
			return nil
		})).To(Succeed())
		sweepTerm, err := f.store.Job(f.ctx, sweepJobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(sweepTerm.State).To(Equal("cancelled"))

		foundationCommitRetention(t, f, map[string]any{"auto_purge_enabled": false})

		// Close store and start the REAL unmodified production haeryong daemon on the same runtime!
		f.close(t)
		binary := buildProductionBinary(t)
		daemon := startProductionDaemon(t, binary, f.selection, freeLocalPort(t))

		// Wait for the live production daemon's dispatcher to finish custody continuation even with policy OFF!
		Eventually(func() bool {
			_, statErr := os.Stat(custodyDir)
			if !os.IsNotExist(statErr) {
				return false
			}
			var audit domain.RetentionAuditPage
			code := daemonJSON(t, daemon.id.Endpoint, f.token, "GET", "/api/v1/retention/audit?category=backups&limit=50", "", nil, &audit)
			if code != 200 {
				return false
			}
			for _, item := range audit.Items {
				if item.TargetID == resCustody.ID && item.Outcome == "expired" {
					return true
				}
			}
			return false
		}, 20*time.Second, 150*time.Millisecond).Should(BeTrue(), "production daemon must finish committed custody continuation after restart with policy disabled")

		// Verify original backup job via live HTTP API is unchanged, and uncommitted set + fallback remain intact!
		var httpJob domain.Job
		Expect(daemonJSON(t, daemon.id.Endpoint, f.token, "GET", "/api/v1/jobs/"+resCustody.JobID, "", nil, &httpJob)).To(Equal(200))
		Expect(httpJob.State).To(Equal("completed"))
		Expect(httpJob.Revision).To(Equal(jobBefore.Revision))

		var httpOp struct {
			OperationID string `json:"operation_id"`
			State       string `json:"state"`
		}
		Expect(daemonJSON(t, daemon.id.Endpoint, f.token, "GET", "/api/v1/operations/"+opCustody, "", nil, &httpOp)).To(Equal(200))
		Expect(httpOp.OperationID).To(Equal(opCustody))
		Expect(httpOp.State).To(Equal("completed"))

		Expect(dirUncommitted).To(BeADirectory(), "second uncommitted aged backup must remain untouched with policy disabled")
		_, err = foundation.VerifyBackup(context.Background(), dirUncommitted)
		Expect(err).NotTo(HaveOccurred())
		_, err = foundation.VerifyBackup(context.Background(), dirFallback)
		Expect(err).NotTo(HaveOccurred())

		// Stop production daemon, reopen store, and verify exact DB state & byte-identical operation receipt!
		daemon.kill(t)
		f.reopen(t)
		var afterCustody, afterUncommitted domain.CopySet
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			var cErr error
			afterCustody, cErr = tx.CopySet(resCustody.ID)
			if cErr != nil {
				return cErr
			}
			afterUncommitted, cErr = tx.CopySet(resUncommitted.ID)
			return cErr
		})).To(Succeed())
		Expect(afterCustody.Stage).To(Equal("expired"))
		Expect(afterUncommitted.Stage).To(Equal("complete"))

		receiptAfter, err := f.store.Receipt(f.ctx, domain.OperationKey{PrincipalID: principal.PrincipalID, OperationID: opCustody})
		Expect(err).NotTo(HaveOccurred())
		Expect(receiptAfter.Response).NotTo(BeNil())
		Expect(receiptAfter.Response.Body).To(Equal(origReceiptBody), "original backup operation receipt bytes must stay byte-identical")
	})

	It("T00905-DAEMON-2 exposes actually-produced retirement_unavailable across real HTTP and CLI surfaces with exact reason and zero raw host path disclosure", func() {
		t := GinkgoT()
		f := newFixture(t)
		foundationPublishDoc(t, f, "<html><body>Public unavailable surface payload</body></html>")

		health, err := f.store.Health(f.ctx)
		Expect(err).NotTo(HaveOccurred())
		dest := privateFoundationBackupDir(t)

		_, resTarget, dirTarget := foundationCreateBackup(t, f, dest)
		_, _, dirFallback := foundationCreateBackup(t, f, dest)

		now := time.Now().UTC().Round(0)
		foundationAgeBackup(f, resTarget.ID, now.Add(-3*time.Hour))
		foundationCommitRetention(t, f, map[string]any{
			"auto_purge_enabled": true,
			"backups":            "30m",
		})

		// Run real originating sweep until logical complete -> expiring commit, then simulate crash.
		coord := retention.New(f.store, f.auth, f.store, f.store, retention.NewRealClock())
		coord.PollInterval = 0
		sweepJobID, err := coord.AdmitSweep(f.ctx, "manual")
		Expect(err).NotTo(HaveOccurred())
		f.store.CopyFault = func(phase string) error {
			if phase == "retirement_after_expiring_commit" {
				return errors.New("crash after expiring commit")
			}
			return nil
		}
		Expect(coord.Process(f.ctx, sweepJobID)).To(HaveOccurred())
		f.store.CopyFault = nil

		// Replace dirTarget with a brand-new inode holding identical bytes on the SAME private filesystem -> triggers real guarded
		// target_identity_mismatch -> stage='retirement_unavailable' when the real production daemon continues!
		movedAway := filepath.Join(filepath.Dir(dest), "moved-"+resTarget.ID)
		Expect(os.Rename(dirTarget, movedAway)).To(Succeed())
		Expect(os.CopyFS(dirTarget, os.DirFS(movedAway))).To(Succeed())

		// Terminate sweep and disable policy so continuation alone produces retirement_unavailable.
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			jRow, cErr := tx.CancelJob(sweepJobID)
			if cErr != nil {
				return cErr
			}
			if jRow.State != "cancelled" {
				return tx.ConfirmStop(sweepJobID, jRow.AttemptGeneration)
			}
			return nil
		})).To(Succeed())
		foundationCommitRetention(t, f, map[string]any{"auto_purge_enabled": false})

		f.close(t)
		binary := buildProductionBinary(t)
		daemon := startProductionDaemon(t, binary, f.selection, freeLocalPort(t))

		// Poll real public HTTP /api/v1/status until daemon continuation actually produces retirement_unavailable!
		Eventually(func() int {
			var status struct {
				Retention domain.RetentionStatusSummary `json:"retention"`
			}
			if daemonJSON(t, daemon.id.Endpoint, f.token, "GET", "/api/v1/status", "", nil, &status) != 200 {
				return 0
			}
			return status.Retention.RetirementUnavailableCount
		}, 20*time.Second, 150*time.Millisecond).Should(Equal(1), "production daemon continuation must actually produce retirement_unavailable")

		// Verify public HTTP /api/v1/status, /api/v1/retention/eligibility, and /api/v1/retention/audit
		// raw response bytes disclose ZERO raw host backup paths before decoding typed assertions!
		var rawStatus json.RawMessage
		Expect(daemonJSON(t, daemon.id.Endpoint, f.token, "GET", "/api/v1/status", "", nil, &rawStatus)).To(Equal(200))
		Expect(strings.Contains(string(rawStatus), dest)).To(BeFalse(), "HTTP status raw data must never disclose raw host backup path")
		var statusObj struct {
			Retention domain.RetentionStatusSummary `json:"retention"`
		}
		Expect(json.Unmarshal(rawStatus, &statusObj)).To(Succeed())
		Expect(statusObj.Retention.RetirementUnavailableCount).To(Equal(1))

		var rawElig json.RawMessage
		Expect(daemonJSON(t, daemon.id.Endpoint, f.token, "GET", "/api/v1/retention/eligibility", "", nil, &rawElig)).To(Equal(200))
		Expect(strings.Contains(string(rawElig), dest)).To(BeFalse(), "HTTP eligibility raw data must never disclose raw host backup path")
		var elig domain.RetentionEligibilityReport
		Expect(json.Unmarshal(rawElig, &elig)).To(Succeed())
		Expect(elig.UnavailableRetirements).To(HaveLen(1))
		Expect(elig.UnavailableRetirements[0].SetID).To(Equal(resTarget.ID))
		Expect(elig.UnavailableRetirements[0].Stage).To(Equal("retirement_unavailable"))
		Expect(elig.UnavailableRetirements[0].Disposition).To(Equal("reconciliation_required"))
		Expect(elig.UnavailableRetirements[0].Reason).To(Equal("target_identity_mismatch"))

		var rawAudit json.RawMessage
		Expect(daemonJSON(t, daemon.id.Endpoint, f.token, "GET", "/api/v1/retention/audit?category=backups&limit=50", "", nil, &rawAudit)).To(Equal(200))
		Expect(strings.Contains(string(rawAudit), dest)).To(BeFalse(), "HTTP audit raw data must never disclose raw host backup path")
		var audit domain.RetentionAuditPage
		Expect(json.Unmarshal(rawAudit, &audit)).To(Succeed())
		foundUnavailAudit := false
		for _, item := range audit.Items {
			if item.TargetID == resTarget.ID && item.Outcome == "protected" && item.Reason == "target_identity_mismatch" {
				foundUnavailAudit = true
			}
		}
		Expect(foundUnavailAudit).To(BeTrue(), "HTTP retention audit must record target_identity_mismatch")

		// Verify real CLI `haeryong retention status|eligibility|audit --json` exposes the exact same truth without raw host paths!
		caller := filepath.Join(t.TempDir(), "cli-caller")
		Expect(os.Mkdir(caller, 0o700)).To(Succeed())
		credential := filepath.Join(caller, "credential.json")
		encodedCred, _ := json.Marshal(client.Credential{
			Endpoint:  daemon.id.Endpoint,
			Profile:   f.selection.Profile,
			LibraryID: health.Library.ID,
			Token:     f.token,
		})
		Expect(os.WriteFile(credential, encodedCred, 0o600)).To(Succeed())

		runCLI := func(sub ...string) []byte {
			args := append([]string{"retention"}, sub...)
			args = append(args, "--profile", f.selection.Profile, "--client-dir", caller, "--credential", credential, "--json")
			cmd := exec.Command(binary, args...)
			var stderr bytes.Buffer
			cmd.Stderr = &stderr
			out, cErr := cmd.Output()
			Expect(cErr).NotTo(HaveOccurred(), "cli %v failed: %s", sub, stderr.String())
			Expect(strings.Contains(string(out), dest)).To(BeFalse(), "CLI %v must never disclose raw host backup path", sub)
			return out
		}

		var cliStatus struct {
			Data domain.RetentionStatusSummary `json:"data"`
		}
		Expect(json.Unmarshal(runCLI("status"), &cliStatus)).To(Succeed())
		Expect(cliStatus.Data.RetirementUnavailableCount).To(Equal(1))

		var cliElig struct {
			Data domain.RetentionEligibilityReport `json:"data"`
		}
		Expect(json.Unmarshal(runCLI("eligibility"), &cliElig)).To(Succeed())
		Expect(cliElig.Data.UnavailableRetirements).To(HaveLen(1))
		Expect(cliElig.Data.UnavailableRetirements[0].SetID).To(Equal(resTarget.ID))
		Expect(cliElig.Data.UnavailableRetirements[0].Reason).To(Equal("target_identity_mismatch"))
		Expect(cliElig.Data.UnavailableRetirements[0].Disposition).To(Equal("reconciliation_required"))

		var cliAudit struct {
			Data domain.RetentionAuditPage `json:"data"`
		}
		Expect(json.Unmarshal(runCLI("audit", "--category", "backups"), &cliAudit)).To(Succeed())
		foundCLIAudit := false
		for _, item := range cliAudit.Data.Items {
			if item.TargetID == resTarget.ID && item.Outcome == "protected" && item.Reason == "target_identity_mismatch" {
				foundCLIAudit = true
			}
		}
		Expect(foundCLIAudit).To(BeTrue(), "CLI retention audit must expose target_identity_mismatch")

		// Replacement directory was NEVER deleted and healthy fallback verifies intact!
		Expect(dirTarget).To(BeADirectory())
		_, err = foundation.VerifyBackup(context.Background(), dirFallback)
		Expect(err).NotTo(HaveOccurred())
	})
})
