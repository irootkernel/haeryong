package foundation_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpconfiguration "haeryong.local/haeryong/internal/adapters/http/configuration"
	"haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/retention"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

// memBackupRetirer implements retention.BackupRetirer and
// retention.ProtectedTreeObserver purely in memory over memfs + foundationStore.
type memBackupRetirer struct {
	store      *foundationStore
	fs         *memfs.MemFS
	identities map[string]string
	fault      func(phase string) error
}

func (m *memBackupRetirer) DiscoverProtectedTrees(context.Context) (domain.ProtectedTreesSummary, error) {
	return domain.ProtectedTreesSummary{Policy: "protected"}, nil
}

func (m *memBackupRetirer) createBackup(t GinkgoTInterface, f *fixture, dest, principalID string, completedAt time.Time) (string, domain.CopyResult, string) {
	GinkgoHelper()
	opID := key(t)
	setID := key(t)
	jobID := key(t)
	dir := path.Join(dest, setID)
	Expect(m.fs.MkdirAll(dir, 0700)).To(Succeed())
	Expect(m.fs.WriteFile(path.Join(dir, "manifest.json"), []byte(`{"set_id":"`+setID+`"}`), 0600)).To(Succeed())
	ident := key(t)
	m.identities[setID] = ident
	res := domain.CopyResult{OperationID: opID, ID: setID, JobID: jobID, State: "completed"}
	body, _ := json.Marshal(res)
	stamp := completedAt.UTC().Round(0).Format(time.RFC3339Nano)
	Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
		req := domain.Request{
			Key:    domain.OperationKey{PrincipalID: principalID, OperationID: opID},
			Method: "POST",
			Target: "/api/v1/copies",
			Body:   []byte(`{"action":"backup.create"}`),
		}
		if _, _, err := tx.ReserveOperation(req, nil); err != nil {
			return err
		}
		if err := tx.CompleteOperation(req.Key, domain.Response{Status: 202, Body: body}); err != nil {
			return err
		}
		scope, _ := json.Marshal(map[string]string{"principal_id": principalID, "copy_set_id": setID})
		if err := tx.CreateJob(domain.Job{ID: jobID, Kind: "backup", Scope: scope}); err != nil {
			return err
		}
		claimed, err := tx.ClaimJob(jobID)
		if err != nil {
			return err
		}
		if err := tx.FinishJob(jobID, claimed.AttemptGeneration, "", func(tx app.WriteTx) error {
			return tx.SetJobResult(jobID, body)
		}); err != nil {
			return err
		}
		lib, err := tx.Library()
		if err != nil {
			return err
		}
		return tx.PutCopySet(domain.CopySet{
			ID:               setID,
			OwnerID:          principalID,
			LibraryID:        lib.ID,
			Runtime:          lib.RuntimeGeneration,
			Kind:             "backup",
			Stage:            "complete",
			JobID:            jobID,
			Directory:        dir,
			Destination:      dest,
			CompletedAt:      stamp,
			ExpectedIndexSHA: ident,
		})
	})).To(Succeed())
	return opID, res, dir
}

func (m *memBackupRetirer) ExpireBackupSet(
	ctx context.Context,
	target domain.CopySet,
	runJobID string,
	_ int64,
	liveConfigRev int64,
	liveDuration time.Duration,
	wallNow time.Time,
	checkClockTx func(tx app.WriteTx) (time.Time, bool, string, func(), error),
) (domain.BackupRetirementDecision, error) {
	dec := domain.BackupRetirementDecision{ConfigRevision: liveConfigRev, DecidedAt: wallNow}
	ts, err := time.Parse(time.RFC3339Nano, target.CompletedAt)
	if err != nil || wallNow.Before(ts.Add(liveDuration)) {
		dec.Outcome = "ineligible"
		dec.Reason = "not_yet_due"
		return dec, nil
	}
	var paused bool
	var pauseReason string
	var onCommit func()
	if err := m.store.Write(ctx, func(tx app.WriteTx) error {
		if checkClockTx != nil {
			_, p, r, commitFn, cErr := checkClockTx(tx)
			if cErr != nil {
				return cErr
			}
			paused, pauseReason, onCommit = p, r, commitFn
			if paused {
				return nil
			}
		}
		cs, err := tx.CopySet(target.ID)
		if err != nil {
			return err
		}
		cs.Stage = "expiring"
		cs.RetirementRunJobID = runJobID
		cs.RetirementConfigRevision = liveConfigRev
		return tx.SetCopySetRetirement(cs, "expiring")
	}); err != nil {
		return dec, err
	}
	if onCommit != nil {
		onCommit()
	}
	if paused {
		dec.Outcome = "paused"
		dec.Reason = pauseReason
		return dec, nil
	}
	if m.fault != nil {
		if fErr := m.fault("retirement_after_expiring_commit"); fErr != nil {
			return dec, fErr
		}
	}
	outcome, reason, err := m.ContinueBackupRetirement(ctx, domain.CopySet{
		ID:                       target.ID,
		Kind:                     target.Kind,
		Stage:                    "expiring",
		Directory:                target.Directory,
		Destination:              target.Destination,
		RetirementRunJobID:       runJobID,
		RetirementConfigRevision: liveConfigRev,
		ExpectedIndexSHA:         target.ExpectedIndexSHA,
	}, wallNow)
	dec.Outcome = outcome
	dec.Reason = reason
	dec.AuditRecorded = err == nil && (outcome == "expired" || outcome == "protected")
	return dec, err
}

func (m *memBackupRetirer) ContinueBackupRetirement(ctx context.Context, set domain.CopySet, wallNow time.Time) (string, string, error) {
	stamp := wallNow.UTC().Round(0).Format(time.RFC3339Nano)
	custodyDir := path.Join(set.Destination, "."+set.ID+".expiring")
	if set.Stage == "expiring" {
		if m.identities[set.ID] != set.ExpectedIndexSHA {
			if err := m.store.Write(ctx, func(tx app.WriteTx) error {
				cs, err := tx.CopySet(set.ID)
				if err != nil {
					return err
				}
				cs.Stage = "retirement_unavailable"
				cs.RetirementLastError = "target_identity_mismatch"
				if err := tx.SetCopySetRetirement(cs, "retirement_unavailable"); err != nil {
					return err
				}
				aid, _ := service.NewID()
				var jobPtr *string
				if cs.RetirementRunJobID != "" {
					v := cs.RetirementRunJobID
					jobPtr = &v
				}
				return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
					AuditID:           aid,
					JobID:             jobPtr,
					RunConfigRevision: cs.RetirementConfigRevision,
					Category:          "backups",
					TargetKind:        "backup",
					TargetID:          cs.ID,
					Outcome:           "protected",
					Reason:            "target_identity_mismatch",
					Detail:            []byte(`{"disposition":"reconciliation_required"}`),
					CreatedAt:         stamp,
				})
			}); err != nil {
				return "", "", err
			}
			return "protected", "target_identity_mismatch", nil
		}
		if err := m.fs.Rename(set.Directory, custodyDir); err != nil {
			return "", "", err
		}
		if err := m.store.Write(ctx, func(tx app.WriteTx) error {
			cs, err := tx.CopySet(set.ID)
			if err != nil {
				return err
			}
			cs.Stage = "retiring_custody"
			return tx.SetCopySetRetirement(cs, "retiring_custody")
		}); err != nil {
			return "", "", err
		}
		if m.fault != nil {
			if fErr := m.fault("retirement_after_custody_commit"); fErr != nil {
				return "", "", fErr
			}
		}
	}
	if err := m.fs.RemoveAll(custodyDir); err != nil {
		return "", "", err
	}
	if err := m.store.Write(ctx, func(tx app.WriteTx) error {
		cs, err := tx.CopySet(set.ID)
		if err != nil {
			return err
		}
		cs.Stage = "expired"
		if err := tx.SetCopySetRetirement(cs, "expired"); err != nil {
			return err
		}
		aid, _ := service.NewID()
		var jobPtr *string
		if cs.RetirementRunJobID != "" {
			v := cs.RetirementRunJobID
			jobPtr = &v
		}
		return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
			AuditID:           aid,
			JobID:             jobPtr,
			RunConfigRevision: cs.RetirementConfigRevision,
			Category:          "backups",
			TargetKind:        "backup",
			TargetID:          cs.ID,
			Outcome:           "expired",
			Reason:            "retention_expired",
			Detail:            []byte(`{}`),
			CreatedAt:         stamp,
		})
	}); err != nil {
		return "", "", err
	}
	return "expired", "retention_expired", nil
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

func retentionHTTPClient(f *fixture, coord *retention.Coordinator) *http.Client {
	cfgSvc := configuration.New(f.store, f.auth, nil)
	cfgSvc.RetentionStatus = coord.Status
	cfgSvc.RetentionEligibility = coord.Eligibility
	cfgSvc.RetentionAudit = coord.Audit
	authHandler, err := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{"127.0.0.1:9270"}, Origins: []string{"http://127.0.0.1:9270"}}, httpconfiguration.New(cfgSvc))
	Expect(err).NotTo(HaveOccurred())
	return &http.Client{Transport: memnet.HandlerRoundTripper(authHandler)}
}

func inMemoryGetJSON(client *http.Client, token, reqPath string, out any) (int, []byte) {
	req, err := http.NewRequest(http.MethodGet, "http://127.0.0.1:9270"+reqPath, nil)
	Expect(err).NotTo(HaveOccurred())
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	Expect(err).NotTo(HaveOccurred())
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())
	if out != nil && resp.StatusCode == http.StatusOK {
		var envelope struct {
			Data json.RawMessage `json:"data"`
		}
		Expect(json.Unmarshal(body, &envelope)).To(Succeed())
		if len(envelope.Data) > 0 {
			Expect(json.Unmarshal(envelope.Data, out)).To(Succeed())
		} else {
			Expect(json.Unmarshal(body, out)).To(Succeed())
		}
	}
	return resp.StatusCode, body
}

var _ = Describe("T00905 In-Memory Retention Coordinator Continuation & HTTP Unavailable Surfaces", Label("integration"), func() {
	It("T00905-DAEMON-1 in-memory coordinator continues committed backup custody across restart with policy disabled while preserving uncommitted set, backup job, and receipt bytes (EEP-T05-03)", func() {
		t := GinkgoT()
		now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
		clock := retention.NewFakeClock(now)

		f := newFixture(t)
		f.store.clock = clock.WallNow
		foundationPublishDoc(t, f, "<html><body>EEP-T05-03 daemon continuation payload</body></html>")

		principal, err := f.auth.Authenticate(f.ctx, f.token)
		Expect(err).NotTo(HaveOccurred())
		dest := "/mem/private/backups"
		Expect(f.fs.MkdirAll(dest, 0700)).To(Succeed())

		retirer := &memBackupRetirer{store: f.store, fs: f.fs, identities: map[string]string{}}
		opCustody, resCustody, _ := retirer.createBackup(t, f, dest, principal.PrincipalID, now.Add(-3*time.Hour))
		_, resUncommitted, dirUncommitted := retirer.createBackup(t, f, dest, principal.PrincipalID, now.Add(-5*time.Minute))
		_, _, dirFallback := retirer.createBackup(t, f, dest, principal.PrincipalID, now)

		jobBefore, err := f.store.Job(f.ctx, resCustody.JobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jobBefore.State).To(Equal("completed"))
		receiptBefore, err := f.store.Receipt(f.ctx, domain.OperationKey{PrincipalID: principal.PrincipalID, OperationID: opCustody})
		Expect(err).NotTo(HaveOccurred())
		Expect(receiptBefore.Response).NotTo(BeNil())
		origReceiptBody := append([]byte(nil), receiptBefore.Response.Body...)

		foundationCommitRetention(t, f, map[string]any{
			"auto_purge_enabled": true,
			"backups":            "30m",
		})

		coord := retention.New(f.store, f.auth, retirer, retirer, clock)
		coord.PollInterval = 0
		sweepJobID, err := coord.AdmitSweep(f.ctx, "manual")
		Expect(err).NotTo(HaveOccurred())
		Expect(sweepJobID).NotTo(BeEmpty())

		retirer.fault = func(phase string) error {
			if phase == "retirement_after_custody_commit" {
				return errors.New("controlled crash after custody commit")
			}
			return nil
		}
		Expect(coord.Process(f.ctx, sweepJobID)).To(HaveOccurred())
		retirer.fault = nil

		var custodySet domain.CopySet
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			var cErr error
			custodySet, cErr = tx.CopySet(resCustody.ID)
			return cErr
		})).To(Succeed())
		Expect(custodySet.Stage).To(Equal("retiring_custody"))
		Expect(custodySet.RetirementRunJobID).To(Equal(sweepJobID))
		custodyDir := path.Join(dest, "."+resCustody.ID+".expiring")
		_, err = f.fs.Stat(custodyDir)
		Expect(err).NotTo(HaveOccurred())

		// Age the uncommitted backup, terminate originating sweep, disable policy, and restart.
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

		// Simulate daemon restart and run committed retirement continuation with policy OFF.
		f.reopen(t)
		restarted := retention.New(f.store, f.auth, retirer, retirer, clock)
		restarted.PollInterval = 0
		Expect(restarted.PollCommittedRetirements(f.ctx)).To(Succeed())

		_, statErr := f.fs.Stat(custodyDir)
		Expect(statErr).To(HaveOccurred(), "custody directory must be removed by continuation")

		client := retentionHTTPClient(f, restarted)
		var audit domain.RetentionAuditPage
		code, _ := inMemoryGetJSON(client, f.token, "/api/v1/retention/audit?category=backups&limit=50", &audit)
		Expect(code).To(Equal(http.StatusOK))
		foundExpired := false
		for _, item := range audit.Items {
			if item.TargetID == resCustody.ID && item.Outcome == "expired" {
				foundExpired = true
			}
		}
		Expect(foundExpired).To(BeTrue(), "retention audit must record expired custody set")

		var httpJob domain.Job
		code, _ = inMemoryGetJSON(client, f.token, "/api/v1/jobs/"+resCustody.JobID, &httpJob)
		Expect(code).To(Equal(http.StatusOK))
		Expect(httpJob.State).To(Equal("completed"))
		Expect(httpJob.Revision).To(Equal(jobBefore.Revision))

		var httpOp struct {
			OperationID string `json:"operation_id"`
			State       string `json:"state"`
		}
		code, _ = inMemoryGetJSON(client, f.token, "/api/v1/operations/"+opCustody, &httpOp)
		Expect(code).To(Equal(http.StatusOK))
		Expect(httpOp.OperationID).To(Equal(opCustody))
		Expect(httpOp.State).To(Equal("completed"))

		_, err = f.fs.Stat(path.Join(dirUncommitted, "manifest.json"))
		Expect(err).NotTo(HaveOccurred(), "second uncommitted aged backup must remain untouched with policy disabled")
		_, err = f.fs.Stat(path.Join(dirFallback, "manifest.json"))
		Expect(err).NotTo(HaveOccurred())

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

	It("T00905-DAEMON-2 exposes retirement_unavailable across in-memory HTTP surfaces with exact reason and zero raw host path disclosure", func() {
		t := GinkgoT()
		now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
		clock := retention.NewFakeClock(now)

		f := newFixture(t)
		f.store.clock = clock.WallNow
		foundationPublishDoc(t, f, "<html><body>Public unavailable surface payload</body></html>")

		principal, err := f.auth.Authenticate(f.ctx, f.token)
		Expect(err).NotTo(HaveOccurred())
		dest := "/mem/private/backups"
		Expect(f.fs.MkdirAll(dest, 0700)).To(Succeed())

		retirer := &memBackupRetirer{store: f.store, fs: f.fs, identities: map[string]string{}}
		_, resTarget, dirTarget := retirer.createBackup(t, f, dest, principal.PrincipalID, now.Add(-3*time.Hour))
		_, _, dirFallback := retirer.createBackup(t, f, dest, principal.PrincipalID, now)

		foundationCommitRetention(t, f, map[string]any{
			"auto_purge_enabled": true,
			"backups":            "30m",
		})

		coord := retention.New(f.store, f.auth, retirer, retirer, clock)
		coord.PollInterval = 0
		sweepJobID, err := coord.AdmitSweep(f.ctx, "manual")
		Expect(err).NotTo(HaveOccurred())
		retirer.fault = func(phase string) error {
			if phase == "retirement_after_expiring_commit" {
				return errors.New("crash after expiring commit")
			}
			return nil
		}
		Expect(coord.Process(f.ctx, sweepJobID)).To(HaveOccurred())
		retirer.fault = nil

		// Simulate target directory inode replacement before continuation runs.
		retirer.identities[resTarget.ID] = key(t)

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

		f.reopen(t)
		restarted := retention.New(f.store, f.auth, retirer, retirer, clock)
		restarted.PollInterval = 0
		Expect(restarted.PollCommittedRetirements(f.ctx)).To(Succeed())

		client := retentionHTTPClient(f, restarted)

		var statusObj struct {
			Retention domain.RetentionStatusSummary `json:"retention"`
		}
		code, rawStatus := inMemoryGetJSON(client, f.token, "/api/v1/status", &statusObj)
		Expect(code).To(Equal(http.StatusOK))
		Expect(strings.Contains(string(rawStatus), dest)).To(BeFalse(), "HTTP status raw data must never disclose raw host backup path")
		Expect(statusObj.Retention.RetirementUnavailableCount).To(Equal(1))

		var elig domain.RetentionEligibilityReport
		code, rawElig := inMemoryGetJSON(client, f.token, "/api/v1/retention/eligibility", &elig)
		Expect(code).To(Equal(http.StatusOK))
		Expect(strings.Contains(string(rawElig), dest)).To(BeFalse(), "HTTP eligibility raw data must never disclose raw host backup path")
		Expect(elig.UnavailableRetirements).To(HaveLen(1))
		Expect(elig.UnavailableRetirements[0].SetID).To(Equal(resTarget.ID))
		Expect(elig.UnavailableRetirements[0].Stage).To(Equal("retirement_unavailable"))
		Expect(elig.UnavailableRetirements[0].Disposition).To(Equal("reconciliation_required"))
		Expect(elig.UnavailableRetirements[0].Reason).To(Equal("target_identity_mismatch"))

		var audit domain.RetentionAuditPage
		code, rawAudit := inMemoryGetJSON(client, f.token, "/api/v1/retention/audit?category=backups&limit=50", &audit)
		Expect(code).To(Equal(http.StatusOK))
		Expect(strings.Contains(string(rawAudit), dest)).To(BeFalse(), "HTTP audit raw data must never disclose raw host backup path")
		foundUnavailAudit := false
		for _, item := range audit.Items {
			if item.TargetID == resTarget.ID && item.Outcome == "protected" && item.Reason == "target_identity_mismatch" {
				foundUnavailAudit = true
			}
		}
		Expect(foundUnavailAudit).To(BeTrue(), "HTTP retention audit must record target_identity_mismatch")

		_, err = f.fs.Stat(path.Join(dirTarget, "manifest.json"))
		Expect(err).NotTo(HaveOccurred(), "replacement directory was never deleted")
		_, err = f.fs.Stat(path.Join(dirFallback, "manifest.json"))
		Expect(err).NotTo(HaveOccurred())
	})
})
