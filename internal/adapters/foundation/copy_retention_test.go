package foundation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/sys/unix"
	"haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/recovery"
	"haeryong.local/haeryong/internal/application/retention"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func retentionOwnerToken(f *fixture) string {
	GinkgoHelper()
	ctx := context.Background()
	a := auth.New(f.s)
	pair, e := a.CreatePairing(ctx, "http://127.0.0.1:9270", "retention foundation owner", "fixture")
	Expect(e).NotTo(HaveOccurred())
	opID, e := service.NewID()
	Expect(e).NotTo(HaveOccurred())
	_, e = a.BootstrapDecide(ctx, domain.PairingDecision{ID: pair.ID, Code: pair.Code, Origin: pair.Origin, ETag: pair.ETag, OperationID: opID, Action: "approve"})
	Expect(e).NotTo(HaveOccurred())
	polled, e := a.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
	Expect(e).NotTo(HaveOccurred())
	return polled.Token
}

func runBackupToDest(f *fixture, token, destination string) (string, string) {
	GinkgoHelper()
	ctx := context.Background()
	a := auth.New(f.s)
	opID, e := service.NewID()
	Expect(e).NotTo(HaveOccurred())
	r, e := recovery.New(f.s, a, f.s).Submit(ctx, token, opID, domain.CopyRequest{Action: "backup.create", Destination: destination})
	Expect(e).NotTo(HaveOccurred())
	var accepted domain.CopyResult
	Expect(json.Unmarshal(r.Body, &accepted)).To(Succeed())
	for i := 0; i < 300; i++ {
		Expect(f.s.ProcessCopy(ctx, accepted.JobID)).To(Succeed())
		j, e := f.s.Job(ctx, accepted.JobID)
		Expect(e).NotTo(HaveOccurred())
		if j.State == "completed" {
			return accepted.ID, filepath.Join(destination, accepted.ID)
		}
	}
	Fail("backup did not complete")
	return "", ""
}

func confirmRetentionPolicy(f *fixture, token string, retChanges map[string]any) int64 {
	GinkgoHelper()
	ctx := context.Background()
	cfgSvc := configuration.New(f.s, auth.New(f.s), nil)
	cur, err := f.s.Configuration(ctx)
	Expect(err).NotTo(HaveOccurred())
	planOp, _ := service.NewID()
	pr, err := cfgSvc.Plan(ctx, token, planOp, configuration.PlanRequest{
		Scope:            configuration.Scope{Kind: "library"},
		ExpectedRevision: cur.Revision,
		Changes:          map[string]any{"retention": retChanges},
	})
	Expect(err).NotTo(HaveOccurred())
	var plan struct {
		PlanID string `json:"plan_id"`
	}
	Expect(json.Unmarshal(pr.Body, &plan)).To(Succeed())
	cr, err := cfgSvc.Commit(ctx, token, plan.PlanID, plan.PlanID, configuration.CommitRequest{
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

func setBackupCompletedAt(f *fixture, setID string, ts time.Time) {
	GinkgoHelper()
	Expect(f.s.Write(context.Background(), func(tx app.WriteTx) error {
		set, err := tx.CopySet(setID)
		if err != nil {
			return err
		}
		set.CompletedAt = ts.UTC().Round(0).Format(time.RFC3339Nano)
		return tx.PutCopySet(set)
	})).To(Succeed())
}

// privateBackupScratch selects an ownership-enforcing local temporary directory
// for positive backup-custody tests even when Common injects TMPDIR on a noowners
// external volume (R5 portability). Existing noowners refusal stays active.
func privateBackupScratch(t GinkgoTInterface) string {
	GinkgoHelper()
	tryRoot := func(base string, cleanup bool) (string, error) {
		if base == "" {
			return "", errors.New("empty root")
		}
		resolvedBase, err := filepath.EvalSymlinks(base)
		if err != nil {
			return "", err
		}
		var dir string
		if cleanup {
			dir, err = os.MkdirTemp(resolvedBase, "haeryong-t05-priv-*")
			if err != nil {
				return "", err
			}
			t.Cleanup(func() { _ = os.RemoveAll(dir) })
		} else {
			dir = resolvedBase
		}
		dest := filepath.Join(dir, "backups")
		if err := os.MkdirAll(dest, 0700); err != nil {
			return "", err
		}
		if err := os.Chmod(dest, 0700); err != nil {
			return "", err
		}
		if cleanup {
			_ = os.Chmod(dir, 0700)
		}
		fd, _, resolvedDest, err := verifyPrivateDestinationNamespace(dest)
		if err != nil {
			return "", err
		}
		_ = unix.Close(fd)
		return resolvedDest, nil
	}

	if dest, err := tryRoot(t.TempDir(), false); err == nil {
		return dest
	}
	candidates := []string{"/private/tmp", "/tmp"}
	if cacheDir, err := os.UserCacheDir(); err == nil && cacheDir != "" {
		candidates = append(candidates, cacheDir)
	}
	var lastErr error
	for _, root := range candidates {
		if dest, err := tryRoot(root, true); err == nil {
			return dest
		} else {
			lastErr = err
		}
	}
	Fail(fmt.Sprintf("no ownership-enforcing private temporary directory available for positive backup custody test (last error: %v)", lastErr))
	return ""
}

func getCopySet(f *fixture, setID string) domain.CopySet {
	GinkgoHelper()
	var out domain.CopySet
	Expect(f.s.Write(context.Background(), func(tx app.WriteTx) error {
		var err error
		out, err = tx.CopySet(setID)
		return err
	})).To(Succeed())
	return out
}

var _ = Describe("T00905 Foundation Guarded Backup Retirement, Export Overlap, Recovery & Protected Trees", Label("persistence"), func() {
	It("T00905-P1 backup completion is never opportunistic, refuses checksum-coherent wrong-owned fallback, keeps last verified fallback, and retires older verified backup safely", func() {
		ctx := context.Background()
		f := newFixture(GinkgoT(), nil)
		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)
		f.s.SetClock(clk)
		f.publish("backup payload alpha", "alpha")

		token := retentionOwnerToken(f)
		rev := confirmRetentionPolicy(f, token, map[string]any{
			"auto_purge_enabled": true,
			"backups":            "1h",
		})

		dest := privateBackupScratch(GinkgoT())

		// Backup 1 (oldest)
		id1, dir1 := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, id1, baseTime.Add(-4*time.Hour))

		// Sole backup MUST be protected (last_verified_backup)
		dec, err := f.s.ExpireBackupSet(ctx, getCopySet(f, id1), "", 0, rev, time.Hour, baseTime, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(dec.Outcome).To(Equal("protected"))
		Expect(dec.Reason).To(Equal("last_verified_backup"))
		_, statErr := os.Stat(dir1)
		Expect(statErr).NotTo(HaveOccurred())

		// Backup 2 created while auto_purge_enabled=true -> MUST NOT opportunistically delete Backup 1!
		id2, dir2 := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, id2, baseTime.Add(-2*time.Hour))
		_, statErr = os.Stat(dir1)
		Expect(statErr).NotTo(HaveOccurred(), "ProcessCopy must never opportunistically delete older backups")
		Expect(getCopySet(f, id1).Stage).To(Equal("complete"))

		// EEP-T05-01: Coherent, checksum-valid backup from a different profile/library swapped into dir2 MUST be refused as fallback!
		fOther := newFixture(GinkgoT(), nil)
		fOther.publish("foreign profile payload", "foreign")
		tokenOther := retentionOwnerToken(fOther)
		otherDest := privateBackupScratch(GinkgoT())
		otherID, otherDir := runBackupToDest(fOther, tokenOther, otherDest)
		_, err = VerifyBackup(ctx, otherDir)
		Expect(err).NotTo(HaveOccurred(), "foreign backup itself must be checksum-coherent")

		// Point a copy of dir2 at the checksum-coherent foreign backup (different origin_profile_id/library_id/set_id)
		savedDir2 := filepath.Join(privateBackupScratch(GinkgoT()), "saved-"+id2)
		Expect(os.Rename(dir2, savedDir2)).To(Succeed())
		Expect(os.CopyFS(dir2, os.DirFS(otherDir))).To(Succeed())
		// Even if a foreign backup has completely valid checksums, verifyBackupAt + manifestMatchesBackupRow MUST refuse it as fallback!
		_ = otherID
		dec, err = f.s.ExpireBackupSet(ctx, getCopySet(f, id1), "", 0, rev, time.Hour, baseTime, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(dec.Outcome).To(Equal("protected"))
		Expect(dec.Reason).To(Equal("last_verified_backup"))
		_, statErr = os.Stat(dir1)
		Expect(statErr).NotTo(HaveOccurred())

		// Also verify a checksum-coherent backup from fOther placed at a matching set_id/path with foreign library_id fails fallback ownership binding:
		Expect(os.RemoveAll(dir2)).To(Succeed())
		Expect(os.Rename(savedDir2, dir2)).To(Succeed())

		// Corrupt Backup 2 manifest on disk -> Backup 2 is NOT a valid fallback, so Backup 1 MUST still be protected!
		manifest2Path := filepath.Join(dir2, "manifest.json")
		origManifest2, err := os.ReadFile(manifest2Path)
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(manifest2Path, []byte(`{"corrupt":true}`), 0600)).To(Succeed())

		dec, err = f.s.ExpireBackupSet(ctx, getCopySet(f, id1), "", 0, rev, time.Hour, baseTime, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(dec.Outcome).To(Equal("protected"))
		Expect(dec.Reason).To(Equal("last_verified_backup"))
		_, statErr = os.Stat(dir1)
		Expect(statErr).NotTo(HaveOccurred())

		// Restore Backup 2 manifest -> now Backup 2 verifies via locked FD and matches row, so Backup 1 retires cleanly!
		Expect(os.WriteFile(manifest2Path, origManifest2, 0600)).To(Succeed())
		dec, err = f.s.ExpireBackupSet(ctx, getCopySet(f, id1), "", 0, rev, time.Hour, baseTime, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(dec.Outcome).To(Equal("expired"))
		Expect(dec.Reason).To(Equal("authorized_backup_retired"))
		_, statErr = os.Stat(dir1)
		Expect(os.IsNotExist(statErr)).To(BeTrue())
		Expect(getCopySet(f, id1).Stage).To(Equal("expired"))
		// Backup 2 stays completely intact and verifiable!
		_, err = VerifyBackup(ctx, dir2)
		Expect(err).NotTo(HaveOccurred())
	})

	It("T00905-P3 refuses uncontrolled permissions, FIFO nonblocking passive check, byte-identical replacement, cross-profile export/sidecar overlap, and AbandonCopy Tier-1 lock while allowing sibling export", func() {
		ctx := context.Background()
		f := newFixture(GinkgoT(), nil)
		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)
		f.s.SetClock(clk)
		f.publish("overlap and replacement payload", "overlap")
		token := retentionOwnerToken(f)
		rev := confirmRetentionPolicy(f, token, map[string]any{
			"auto_purge_enabled": true,
			"backups":            "1h",
		})

		// 1. Uncontrolled 0775 parent directory refused before any mutation
		sharedDest := filepath.Join(privateBackupScratch(GinkgoT()), "group-writable-backups")
		Expect(os.MkdirAll(sharedDest, 0700)).To(Succeed())
		idShared1, dirShared1 := runBackupToDest(f, token, sharedDest)
		_, _ = runBackupToDest(f, token, sharedDest)
		setBackupCompletedAt(f, idShared1, baseTime.Add(-4*time.Hour))
		Expect(os.Chmod(sharedDest, 0775)).To(Succeed())
		dec, err := f.s.ExpireBackupSet(ctx, getCopySet(f, idShared1), "", 0, rev, time.Hour, baseTime, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(dec.Outcome).To(Equal("protected"))
		Expect(dec.Reason).To(Equal("destination_namespace_uncontrolled"))
		_, statErr := os.Stat(dirShared1)
		Expect(statErr).NotTo(HaveOccurred())
		Expect(os.Chmod(sharedDest, 0700)).To(Succeed())

		// 1b. EE-T05-C1-R03: Pre-existing FIFO marker in a UUID-shaped destination ancestor NEVER blocks CheckCopyTargetOverlapPassive!
		fifoBase := privateBackupScratch(GinkgoT())
		fifoUUID, _ := service.NewID()
		fifoDir := filepath.Join(fifoBase, fifoUUID)
		Expect(os.MkdirAll(fifoDir, 0700)).To(Succeed())
		Expect(unix.Mkfifo(filepath.Join(fifoDir, "manifest.json"), 0600)).To(Succeed())
		Expect(unix.Mkfifo(filepath.Join(fifoDir, "COMPLETE.json"), 0600)).To(Succeed())
		fifoDone := make(chan error, 1)
		go func() {
			fifoDone <- f.s.CheckCopyTargetOverlapPassive(filepath.Join(fifoDir, "export-out"))
		}()
		select {
		case fifoErr := <-fifoDone:
			Expect(fifoErr).NotTo(HaveOccurred(), "FIFO marker is not a regular backup manifest and must not block or hang")
		case <-time.After(2 * time.Second):
			Fail("CheckCopyTargetOverlapPassive blocked on pre-existing FIFO marker")
		}

		// 2. Second profile export targeting inside a backup set directory is specifically refused with ErrConflict (TE-T05-C1-E6 / EEP-T05-02)!
		dest := filepath.Join(privateBackupScratch(GinkgoT()), "guarded-backups")
		Expect(os.MkdirAll(dest, 0700)).To(Succeed())
		id1, dir1 := runBackupToDest(f, token, dest)
		id2, dir2 := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, id1, baseTime.Add(-4*time.Hour))
		setBackupCompletedAt(f, id2, baseTime.Add(-2*time.Hour))

		f2 := newFixture(GinkgoT(), nil)
		h2, err := f2.s.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		docID, _ := service.NewID()
		verID, _ := service.NewID()
		setID, _ := service.NewID()
		manifestObj := f2.publish(`{"schema_version":"1.0","viewer_profile":"html_js_v1","source_basis":"unverified","document":{"id":"`+docID+`","project_id":"`+h2.Library.UnfiledProjectID+`","title":"Sibling Export Doc"},"version":{"id":"`+verID+`","base_version_id":null,"source_intent":null,"created_at":"2026-11-20T00:00:00Z"},"content":{"default_page":null,"payload_sha256":"`+app.EmptyInventorySHA256+`","inventory":"/api/v1/versions/`+verID+`/files"}}`, "p2-man")
		Expect(f2.s.Write(ctx, func(tx app.WriteTx) error {
			if err := tx.CreateDocument(domain.Document{ID: docID, ProjectID: h2.Library.UnfiledProjectID, Title: "Sibling Export Doc"}); err != nil {
				return err
			}
			if err := tx.CreateContentSet(setID, app.EmptyInventorySHA256); err != nil {
				return err
			}
			if err := tx.SealContentSet(setID); err != nil {
				return err
			}
			if err := tx.Adopt(domain.Reference{Kind: "version_manifest", ID: verID, Hash: manifestObj.Hash}, "p2-man"); err != nil {
				return err
			}
			if err := tx.PutVersion(domain.Version{ID: verID, DocumentID: docID, ContentSetID: setID, Title: "Sibling Export Doc", ViewerProfile: "html_js_v1", SourceBasis: "unverified", PayloadSHA: app.EmptyInventorySHA256, ManifestSHA: manifestObj.Hash}); err != nil {
				return err
			}
			return tx.PublishVersion(verID, 1)
		})).To(Succeed())
		token2 := retentionOwnerToken(f2)
		rec2 := recovery.New(f2.s, auth.New(f2.s), f2.s)

		// Direct nested target inside backup dir2 -> exact ErrConflict, zero writes
		nestedTarget := filepath.Join(dir2, "export-inside-backup")
		opOverlap, _ := service.NewID()
		_, err = rec2.Submit(ctx, token2, opOverlap, domain.CopyRequest{
			Action:      "export.plan",
			ProjectID:   h2.Library.UnfiledProjectID,
			Format:      "directory",
			Destination: nestedTarget,
		})
		Expect(err).To(MatchError(domain.ErrConflict))
		_, statErr = os.Stat(nestedTarget)
		Expect(os.IsNotExist(statErr)).To(BeTrue())

		// Direct target equal to backup dir2 -> exact ErrConflict
		opOverlap2, _ := service.NewID()
		_, err = rec2.Submit(ctx, token2, opOverlap2, domain.CopyRequest{
			Action:      "export.plan",
			ProjectID:   h2.Library.UnfiledProjectID,
			Format:      "directory",
			Destination: dir2,
		})
		Expect(err).To(MatchError(domain.ErrConflict))

		// Sidecar MetadataDestination colliding inside backup dir2 -> exact ErrConflict, zero writes
		sidecarTarget := filepath.Join(dir2, "sidecar-inside-backup")
		opOverlap3, _ := service.NewID()
		_, err = rec2.Submit(ctx, token2, opOverlap3, domain.CopyRequest{
			Action:              "export.plan",
			ProjectID:           h2.Library.UnfiledProjectID,
			Format:              "directory",
			Destination:         filepath.Join(dest, "clean-export-sidecar-test"),
			MetadataDestination: sidecarTarget,
		})
		Expect(err).To(MatchError(domain.ErrConflict))
		_, statErr = os.Stat(sidecarTarget)
		Expect(os.IsNotExist(statErr)).To(BeTrue())

		// Guarded outside-SQLite check also specifically rejects targeting inside dir2 with ErrConflict
		_, guardErr := f2.s.AcquireCopyTargetGuard(ctx, filepath.Join(dir2, "nested-export"))
		Expect(guardErr).To(MatchError(domain.ErrConflict))

		// Re-verify fallback dir2 integrity after all refused overlap attempts
		_, err = VerifyBackup(ctx, dir2)
		Expect(err).NotTo(HaveOccurred())

		// TO1 F-01: AbandonCopy acquires Tier-1 LOCK_EX on base and removes only verified non-symlink .<id>.incomplete
		abandonID, _ := service.NewID()
		abandonStage := filepath.Join(dest, "."+abandonID+".incomplete")
		Expect(os.MkdirAll(filepath.Join(abandonStage, "objects"), 0700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(abandonStage, "partial.bin"), []byte("partial"), 0600)).To(Succeed())
		Expect(f.s.AbandonCopy(domain.CopySet{
			ID:          abandonID,
			Kind:        "backup",
			Destination: dest,
			Directory:   abandonStage,
		})).To(Succeed())
		_, statErr = os.Stat(abandonStage)
		Expect(os.IsNotExist(statErr)).To(BeTrue())
		// AbandonCopy inside a managed backup root is refused with ErrConflict
		Expect(f.s.AbandonCopy(domain.CopySet{
			ID:          abandonID,
			Kind:        "backup",
			Destination: dir2,
			Directory:   filepath.Join(dir2, "."+abandonID+".incomplete"),
		})).To(MatchError(domain.ErrConflict))

		// Nonoverlapping sibling export in the same parent waits cleanly while retirement holds parentFD!
		// Uses bounded select against retDone + timeout so goroutine wait can NEVER hang (R5).
		siblingDest := filepath.Join(dest, "sibling-export-dir")
		enteredCutpoint := make(chan struct{})
		releaseCutpoint := make(chan struct{})
		var releaseOnce sync.Once
		releaseNow := func() { releaseOnce.Do(func() { close(releaseCutpoint) }) }
		defer releaseNow()

		f.s.CopyFault = func(phase string) error {
			if phase == "retirement_after_identity_check" {
				close(enteredCutpoint)
				<-releaseCutpoint
			}
			return nil
		}
		retDone := make(chan struct{})
		var retDec domain.BackupRetirementDecision
		var retErr error
		go func() {
			defer close(retDone)
			retDec, retErr = f.s.ExpireBackupSet(ctx, getCopySet(f, id1), "", 0, rev, time.Hour, baseTime, nil)
		}()
		select {
		case <-enteredCutpoint:
		case <-retDone:
			Fail(fmt.Sprintf("ExpireBackupSet exited before retirement_after_identity_check cutpoint: outcome=%q reason=%q err=%v", retDec.Outcome, retDec.Reason, retErr))
		case <-time.After(15 * time.Second):
			Fail("timed out waiting for retirement_after_identity_check cutpoint")
		}

		// While retirement holds parentFD LOCK_EX, VerifyBackup on dir2 and sibling export serialize cleanly!
		verifyDone := make(chan error, 1)
		go func() {
			_, vErr := VerifyBackup(ctx, dir2)
			verifyDone <- vErr
		}()
		exportDone := make(chan error, 1)
		go func() {
			opPlan, _ := service.NewID()
			pr, err := rec2.Submit(ctx, token2, opPlan, domain.CopyRequest{
				Action:      "export.plan",
				ProjectID:   h2.Library.UnfiledProjectID,
				Format:      "directory",
				Destination: siblingDest,
			})
			if err != nil {
				exportDone <- err
				return
			}
			var planRes domain.CopyResult
			_ = json.Unmarshal(pr.Body, &planRes)
			planID := planRes.PlanID
			if planID == "" {
				planID = planRes.ID
			}
			opCreate, _ := service.NewID()
			r, err := rec2.Submit(ctx, token2, opCreate, domain.CopyRequest{
				Action: "export.create",
				ID:     planID,
			})
			if err != nil {
				exportDone <- err
				return
			}
			var res domain.CopyResult
			_ = json.Unmarshal(r.Body, &res)
			for i := 0; i < 300; i++ {
				if err := f2.s.ProcessCopy(ctx, res.JobID); err != nil {
					exportDone <- err
					return
				}
				j, err := f2.s.Job(ctx, res.JobID)
				if err != nil {
					exportDone <- err
					return
				}
				if j.State == "completed" {
					exportDone <- nil
					return
				}
			}
			exportDone <- errors.New("sibling export did not complete")
		}()
		time.Sleep(80 * time.Millisecond)
		releaseNow()
		select {
		case <-retDone:
		case <-time.After(15 * time.Second):
			Fail("timed out waiting for ExpireBackupSet completion")
		}
		f.s.CopyFault = nil
		Expect(retErr).NotTo(HaveOccurred())
		Expect(retDec.Outcome).To(Equal("expired"))
		Expect(retDec.Reason).To(Equal("authorized_backup_retired"))
		select {
		case vErr := <-verifyDone:
			Expect(vErr).To(Succeed())
		case <-time.After(15 * time.Second):
			Fail("timed out waiting for serialized VerifyBackup completion")
		}
		select {
		case expErr := <-exportDone:
			Expect(expErr).To(Succeed())
		case <-time.After(15 * time.Second):
			Fail("timed out waiting for sibling export completion")
		}
		_, statErr = os.Stat(siblingDest)
		Expect(statErr).NotTo(HaveOccurred())
		_, statErr = os.Stat(dir1)
		Expect(os.IsNotExist(statErr)).To(BeTrue())

		// 3. Byte-identical replacement directory after expiring commit is refused on (dev, ino) mismatch!
		id3, dir3 := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, id3, baseTime.Add(-3*time.Hour))
		f.s.CopyFault = func(phase string) error {
			if phase == "retirement_after_expiring_commit" {
				return errors.New("simulated crash after expiring commit")
			}
			return nil
		}
		_, err = f.s.ExpireBackupSet(ctx, getCopySet(f, id3), "", 0, rev, time.Hour, baseTime, nil)
		Expect(err).To(HaveOccurred())
		f.s.CopyFault = nil
		Expect(getCopySet(f, id3).Stage).To(Equal("expiring"))

		// Replace dir3 with a brand-new inode holding identical bytes
		movedAway := filepath.Join(privateBackupScratch(GinkgoT()), "moved-orig-"+id3)
		Expect(os.Rename(dir3, movedAway)).To(Succeed())
		Expect(os.CopyFS(dir3, os.DirFS(movedAway))).To(Succeed())

		out, reason, err := f.s.ContinueBackupRetirement(ctx, getCopySet(f, id3), baseTime.Add(5*time.Second))
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(Equal("protected"))
		Expect(reason).To(Equal("target_identity_mismatch"))
		Expect(getCopySet(f, id3).Stage).To(Equal("retirement_unavailable"))
		// Replacement directory was NEVER deleted!
		_, statErr = os.Stat(dir3)
		Expect(statErr).NotTo(HaveOccurred())
	})

	It("T00905-P3 fault recovery handles pre-custody missing, partial custody deletion, post-unlink reconciliation, 9th due row progress past 8 skipped rows, genuine reopen restart continuation, and post-verification clock re-sample", func() {
		ctx := context.Background()
		f := newFixture(GinkgoT(), nil)
		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)
		f.s.SetClock(clk)
		f.publish("fault recovery payload", "faults")
		token := retentionOwnerToken(f)
		rev := confirmRetentionPolicy(f, token, map[string]any{
			"auto_purge_enabled": true,
			"backups":            "1h",
		})

		dest := filepath.Join(privateBackupScratch(GinkgoT()), "fault-backups")
		Expect(os.MkdirAll(dest, 0700)).To(Succeed())

		// Fallback backup that stays intact throughout
		fbID, _ := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, fbID, baseTime.Add(-10*time.Minute))

		// Case A: Pre-custody missing target -> retirement_unavailable (NEVER expired!)
		idMissing, dirMissing := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, idMissing, baseTime.Add(-4*time.Hour))
		f.s.CopyFault = func(phase string) error {
			if phase == "retirement_after_expiring_commit" {
				return errors.New("crash after expiring")
			}
			return nil
		}
		_, _ = f.s.ExpireBackupSet(ctx, getCopySet(f, idMissing), "", 0, rev, time.Hour, baseTime, nil)
		f.s.CopyFault = nil
		Expect(os.RemoveAll(dirMissing)).To(Succeed())
		out, reason, err := f.s.ContinueBackupRetirement(ctx, getCopySet(f, idMissing), baseTime.Add(time.Second))
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(Equal("protected"))
		Expect(reason).To(Equal("pre_custody_target_missing"))
		Expect(getCopySet(f, idMissing).Stage).To(Equal("retirement_unavailable"))

		// Case B: R1 post-verification clock re-sample at retirement_after_identity_check!
		idClockTest, dirClockTest := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, idClockTest, baseTime.Add(-2*time.Hour))
		coordClock := retention.New(f.s, auth.New(f.s), f.s, f.s, clk)
		coordClock.PollInterval = 0
		paused, _, err := coordClock.EvaluateClock(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(paused).To(BeFalse())

		// (b1) Backward wall jump during verification makes target within_retention_window -> aborted cleanly
		f.s.CopyFault = func(phase string) error {
			if phase == "retirement_after_identity_check" {
				clk.JumpWall(-90 * time.Minute)
			}
			return nil
		}
		// Run via coordinator sweep so checkClockTx is wired!
		sweepJobID, err := coordClock.AdmitSweep(ctx, "scheduled")
		Expect(err).NotTo(HaveOccurred())
		Expect(sweepJobID).NotTo(BeEmpty())
		Expect(coordClock.Process(ctx, sweepJobID)).To(Succeed())
		f.s.CopyFault = nil
		Expect(getCopySet(f, idClockTest).Stage).To(Equal("complete"))
		_, statErr := os.Stat(dirClockTest)
		Expect(statErr).NotTo(HaveOccurred())

		// Restore wall clock to baseTime+5s, then test (b2): forward wall jump >15m during verification pauses clock & preserves target!
		clk.SetWall(baseTime.Add(5 * time.Second))
		coordClock.ResetClockBaseline()
		f.s.CopyFault = func(phase string) error {
			if phase == "retirement_after_identity_check" {
				clk.JumpWall(2 * time.Hour)
			}
			return nil
		}
		sweepJobID2, err := coordClock.AdmitSweep(ctx, "scheduled")
		Expect(err).NotTo(HaveOccurred())
		Expect(sweepJobID2).NotTo(BeEmpty())
		Expect(coordClock.Process(ctx, sweepJobID2)).To(Succeed())
		f.s.CopyFault = nil
		Expect(getCopySet(f, idClockTest).Stage).To(Equal("complete"))
		_, statErr = os.Stat(dirClockTest)
		Expect(statErr).NotTo(HaveOccurred())
		stPaused, err := coordClock.Status(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(stPaused.Clock.Paused).To(BeTrue())
		Expect(stPaused.Clock.Reason).To(Equal("suspected_forward_clock_jump"))

		// Reconcile clock cleanly before continuing remaining fault cases
		reconcileOp, _ := service.NewID()
		_, err = coordClock.ReconcileClock(ctx, token, reconcileOp, retention.ReconcileClockRequest{
			ExpectedConfigRevision: stPaused.ConfigRevision,
			Confirmed:              true,
		})
		Expect(err).NotTo(HaveOccurred())
		nowT := clk.WallNow()

		// Case C: Pre-unlink custody missing (CustodyUnlinkStarted=false) -> retirement_unavailable!
		idPreUnlink, _ := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, idPreUnlink, nowT.Add(-4*time.Hour))
		f.s.CopyFault = func(phase string) error {
			if phase == "retirement_after_custody_commit" {
				return errors.New("crash before unlink start")
			}
			return nil
		}
		_, _ = f.s.ExpireBackupSet(ctx, getCopySet(f, idPreUnlink), "", 0, rev, time.Hour, nowT, nil)
		f.s.CopyFault = nil
		Expect(os.RemoveAll(filepath.Join(dest, "."+idPreUnlink+".expiring"))).To(Succeed())
		out, reason, err = f.s.ContinueBackupRetirement(ctx, getCopySet(f, idPreUnlink), nowT.Add(time.Second))
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(Equal("protected"))
		Expect(reason).To(Equal("post_custody_target_missing_before_unlink"))
		Expect(getCopySet(f, idPreUnlink).Stage).To(Equal("retirement_unavailable"))

		// Case D: Crash AFTER unlink (CustodyUnlinkStarted=true) -> reconciles cleanly to expired!
		idPostUnlink, _ := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, idPostUnlink, nowT.Add(-4*time.Hour))
		f.s.CopyFault = func(phase string) error {
			if phase == "retirement_after_unlink_before_expired_commit" {
				return errors.New("crash after unlink before expired commit")
			}
			return nil
		}
		_, _ = f.s.ExpireBackupSet(ctx, getCopySet(f, idPostUnlink), "", 0, rev, time.Hour, nowT, nil)
		f.s.CopyFault = nil
		setPost := getCopySet(f, idPostUnlink)
		Expect(setPost.Stage).To(Equal("retiring_custody"))
		Expect(setPost.CustodyUnlinkStarted).To(BeTrue())
		out, reason, err = f.s.ContinueBackupRetirement(ctx, setPost, nowT.Add(2*time.Second))
		Expect(err).NotTo(HaveOccurred())
		Expect(out).To(Equal("expired"))
		Expect(reason).To(Equal("post_custody_unlink_reconciled"))
		Expect(getCopySet(f, idPostUnlink).Stage).To(Equal("expired"))

		// Case E: EE-T05-C1-R02 + EEP-T05-03:
		// (1) Insert 8 skipped/backed-off/foreign-runtime expiring rows with smaller IDs before a 9th due retiring_custody row;
		// (2) Keep a second uncommitted aged eligible backup set;
		// (3) Disable auto_purge_enabled;
		// (4) Close and REOPEN the physical SQLite/Foundation Store (same runtime_generation!) and verify PollCommittedRetirements
		//     finishes the 9th due set while leaving the uncommitted eligible set complete and original backup job untouched!
		idPartial, _ := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, idPartial, nowT.Add(-4*time.Hour))
		backupJobBefore, err := f.s.Job(ctx, getCopySet(f, idPartial).JobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(backupJobBefore.State).To(Equal("completed"))

		idSecondUncommitted, dirSecondUncommitted := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, idSecondUncommitted, nowT.Add(-5*time.Hour))

		f.s.CopyFault = func(phase string) error {
			if phase == "retirement_after_custody_commit" {
				return errors.New("crash after custody commit")
			}
			return nil
		}
		_, _ = f.s.ExpireBackupSet(ctx, getCopySet(f, idPartial), "", 0, rev, time.Hour, nowT, nil)
		f.s.CopyFault = nil
		Expect(getCopySet(f, idPartial).Stage).To(Equal("retiring_custody"))
		// Remove manifest.json inside custody dir to prove continuation relies strictly on (dev, ino)
		custodyDir := filepath.Join(dest, "."+idPartial+".expiring")
		Expect(os.Remove(filepath.Join(custodyDir, "manifest.json"))).To(Succeed())

		// Insert 8 lexicographically earlier skipped rows (4 foreign runtime + 4 backed-off future retry)
		Expect(f.s.Write(ctx, func(tx app.WriteTx) error {
			lib, err := tx.Library()
			if err != nil {
				return err
			}
			owner, err := tx.AuthState()
			if err != nil {
				return err
			}
			for i := 0; i < 8; i++ {
				fakeID := fmt.Sprintf("00000000-0000-4000-8000-0000000000%02d", i)
				cs := domain.CopySet{
					ID:          fakeID,
					Kind:        "backup",
					Stage:       "expiring",
					LibraryID:   lib.ID,
					OwnerID:     owner.OwnerID,
					Runtime:     lib.RuntimeGeneration,
					Destination: dest,
					Directory:   filepath.Join(dest, fakeID),
				}
				if i < 4 {
					cs.Runtime = "foreign-runtime-gen"
				} else {
					cs.RetirementNextRetryAt = nowT.Add(10 * time.Minute).Format(time.RFC3339Nano)
				}
				if err := tx.PutCopySet(cs); err != nil {
					return err
				}
			}
			return nil
		})).To(Succeed())

		// Disable auto_purge_enabled BEFORE close/reopen restart!
		confirmRetentionPolicy(f, token, map[string]any{"auto_purge_enabled": false})

		// Genuine Store Close + Reopen preserving same runtime_generation
		f.reopen()
		f.s.SetClock(clk)
		clk.Advance(5 * time.Second)

		coordRestart := retention.New(f.s, auth.New(f.s), f.s, f.s, clk)
		coordRestart.PollInterval = 0
		Expect(coordRestart.PollCommittedRetirements(ctx)).To(Succeed())

		var partialAfter, uncommittedAfter domain.CopySet
		Expect(f.s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			partialAfter, err = tx.CopySet(idPartial)
			if err != nil {
				return err
			}
			uncommittedAfter, err = tx.CopySet(idSecondUncommitted)
			return err
		})).To(Succeed())
		Expect(partialAfter.Stage).To(Equal("expired"), "9th due committed set must complete past 8 skipped rows after reopen even with policy disabled")
		_, statErr = os.Stat(custodyDir)
		Expect(os.IsNotExist(statErr)).To(BeTrue())
		Expect(uncommittedAfter.Stage).To(Equal("complete"), "second uncommitted aged backup must stay untouched when policy is disabled")
		_, statErr = os.Stat(dirSecondUncommitted)
		Expect(statErr).NotTo(HaveOccurred())

		backupJobAfter, err := f.s.Job(ctx, backupJobBefore.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(backupJobAfter.State).To(Equal("completed"))
		Expect(backupJobAfter.Revision).To(Equal(backupJobBefore.Revision))
	})

	It("T00905-P4 discovers all four protected authoring and recovery tree classes as indefinite_protected and preserves every byte across enabled retention sweep and GC", func() {
		ctx := context.Background()
		f := newFixture(GinkgoT(), nil)
		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)
		f.s.SetClock(clk)
		token := retentionOwnerToken(f)
		confirmRetentionPolicy(f, token, map[string]any{
			"auto_purge_enabled":   true,
			"trash":                "1s",
			"backups":              "1s",
			"completed_job_detail": "1s",
			"diagnostic_data":      "1s",
		})

		// Seed an aged trashed document so AdmitSweep("scheduled") positively runs a real sweep!
		h, err := f.s.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		trashedDocID, _ := service.NewID()
		Expect(f.s.Write(ctx, func(tx app.WriteTx) error {
			if err := tx.CreateDocument(domain.Document{ID: trashedDocID, ProjectID: h.Library.UnfiledProjectID, Title: "Sweep Trigger Doc"}); err != nil {
				return err
			}
			if err := tx.TestTrashDocument(trashedDocID); err != nil {
				return err
			}
			return nil
		})).To(Succeed())

		dataDir := f.selectProfile.DataDir
		// Class 1: open_or_conflicted_authoring_roots
		spoolDir := filepath.Join(dataDir, "storage", "provider-spool", "proj-1", "work-spool-1")
		Expect(os.MkdirAll(spoolDir, 0700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(spoolDir, "draft.html"), []byte("spool bytes"), 0600)).To(Succeed())

		// Class 2 & 3: unresolved_install_journals + retained_displaced_trees
		displacedDir := filepath.Join(dataDir, "storage", "authoring-retained", "displaced-1")
		Expect(os.MkdirAll(displacedDir, 0700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(displacedDir, "index.html"), []byte("retained displaced bytes"), 0600)).To(Succeed())

		workID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		Expect(f.s.Write(ctx, func(tx app.WriteTx) error {
			owner, err := tx.AuthState()
			if err != nil {
				return err
			}
			return tx.PutAuthoringWork(domain.AuthoringWork{
				ID:          workID,
				ProjectID:   h.Library.UnfiledProjectID,
				PrincipalID: owner.OwnerID,
				Revision:    1,
				Runtime:     h.Library.RuntimeGeneration,
				Installing:  "install-journal-1",
				Displaced:   displacedDir,
			}, 0)
		})).To(Succeed())

		// Class 4: restore_prior_trees
		restorePriorDir := filepath.Join(dataDir, ".restore-plan-1.prior")
		Expect(os.MkdirAll(restorePriorDir, 0700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(restorePriorDir, "marker"), []byte("restore prior"), 0600)).To(Succeed())

		// Discover protected trees
		summary, err := f.s.DiscoverProtectedTrees(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(summary.Policy).To(Equal("indefinite_protected"))
		Expect(summary.TotalCount).To(BeNumerically(">=", 4))
		countsByClass := map[string]int{}
		for _, cls := range summary.Classes {
			Expect(cls.Policy).To(Equal("indefinite_protected"))
			countsByClass[cls.Class] = cls.Count
		}
		Expect(countsByClass["open_or_conflicted_authoring_roots"]).To(BeNumerically(">=", 1))
		Expect(countsByClass["unresolved_install_journals"]).To(BeNumerically(">=", 1))
		Expect(countsByClass["retained_displaced_trees"]).To(BeNumerically(">=", 1))
		Expect(countsByClass["restore_prior_trees"]).To(BeNumerically(">=", 1))

		// Advance clock so trashed doc is aged past 1s -> real enabled sweep MUST admit and run!
		clk.Advance(10 * time.Second)
		coord := retention.New(f.s, auth.New(f.s), f.s, f.s, clk)
		coord.PollInterval = 0
		jobID, err := coord.AdmitSweep(ctx, "scheduled")
		Expect(err).NotTo(HaveOccurred())
		Expect(jobID).NotTo(BeEmpty(), "enabled sweep must actually run against eligible work")
		Expect(coord.Process(ctx, jobID)).To(Succeed())

		// Also run real object GC over an unpinned object in the store
		stagedObj, err := f.s.Objects.Stage(ctx, strings.NewReader("unreferenced-gc-payload"))
		Expect(err).NotTo(HaveOccurred())
		gcPinID, _ := service.NewID()
		gcObj, err := f.s.Publish(ctx, stagedObj, domain.Pin{ID: gcPinID, Kind: "test", OwnerID: "gc-owner"})
		Expect(err).NotTo(HaveOccurred())
		Expect(f.s.Write(ctx, func(tx app.WriteTx) error {
			return tx.ReleasePin(gcPinID)
		})).To(Succeed())
		Expect(f.s.Collect(ctx, gcObj)).To(Succeed())

		// Verify exact bytes of all protected tree files survive untouched!
		gotSpool, err := os.ReadFile(filepath.Join(spoolDir, "draft.html"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(gotSpool)).To(Equal("spool bytes"))

		gotDisplaced, err := os.ReadFile(filepath.Join(displacedDir, "index.html"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(gotDisplaced)).To(Equal("retained displaced bytes"))

		gotRestore, err := os.ReadFile(filepath.Join(restorePriorDir, "marker"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(gotRestore)).To(Equal("restore prior"))

		// Authoring work install journal row survives intact
		Expect(f.s.Write(ctx, func(tx app.WriteTx) error {
			rows, err := tx.AuthoringWorksForProtectedTrees()
			Expect(err).NotTo(HaveOccurred())
			Expect(rows).NotTo(BeEmpty())
			Expect(rows[0].Installing).To(Equal("install-journal-1"))
			return nil
		})).To(Succeed())
	})

	It("T00905-P5 attributes post-verify backup policy refusals to exact deciding config revision (EE-T05-C2-R02) and blocks previously admitted overlapping peer exports at resumed staging and publication (EEP-T05-02)", func() {
		ctx := context.Background()
		f := newFixture(GinkgoT(), nil)
		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)
		f.s.SetClock(clk)
		f.publish("post-verify revision and overlap payload", "p5")
		token := retentionOwnerToken(f)

		dest := filepath.Join(privateBackupScratch(GinkgoT()), "p5-backups")
		Expect(os.MkdirAll(dest, 0700)).To(Succeed())

		targetID, targetDir := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, targetID, baseTime.Add(-2*time.Hour))
		fbID, fbDir := runBackupToDest(f, token, dest)
		setBackupCompletedAt(f, fbID, baseTime.Add(-10*time.Minute))

		coord := retention.New(f.s, auth.New(f.s), f.s, f.s, clk)
		coord.PollInterval = 0

		runCutpointPolicyChange := func(initial map[string]any, atCutpoint func() (int64, error)) (string, int64) {
			confirmRetentionPolicy(f, token, initial)
			clk.Advance(2 * time.Second)
			jobID, err := coord.AdmitSweep(ctx, "manual")
			Expect(err).NotTo(HaveOccurred())
			Expect(jobID).NotTo(BeEmpty())

			var updatedRev int64
			fired := false
			f.s.CopyFault = func(phase string) error {
				if phase == "retirement_after_identity_check" && !fired {
					fired = true
					var cErr error
					updatedRev, cErr = atCutpoint()
					return cErr
				}
				return nil
			}
			Expect(coord.Process(ctx, jobID)).To(Succeed())
			f.s.CopyFault = nil
			Expect(fired).To(BeTrue(), "must reach retirement_after_identity_check cutpoint")
			Expect(getCopySet(f, targetID).Stage).To(Equal("complete"))
			_, statErr := os.Stat(targetDir)
			Expect(statErr).NotTo(HaveOccurred(), "refused target backup must remain intact on disk")
			return jobID, updatedRev
		}

		// 1a. EE-T05-C2-R02: Ordinary confirmed duration lengthening (1h -> 6h) at post-identity cutpoint
		//     must record exact deciding newRev and reason=duration_lengthened_ineligible in durable audit!
		jobLen, revLen := runCutpointPolicyChange(
			map[string]any{"auto_purge_enabled": true, "backups": "1h"},
			func() (int64, error) {
				r := confirmRetentionPolicy(f, token, map[string]any{"auto_purge_enabled": true, "backups": "6h"})
				return r, nil
			},
		)
		var auditLen []domain.RetentionAuditEntry
		Expect(f.s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			auditLen, err = tx.RetentionAudit("backups", jobLen, "", "", 50)
			return err
		})).To(Succeed())
		foundLen := false
		for _, a := range auditLen {
			if a.TargetID == targetID && a.Reason == "duration_lengthened_ineligible" {
				Expect(a.Outcome).To(Equal("skipped"))
				Expect(a.RunConfigRevision).To(Equal(revLen), "durable audit must carry exact post-verify deciding config revision")
				foundLen = true
			}
		}
		Expect(foundLen).To(BeTrue(), "expected duration_lengthened_ineligible audit row with exact deciding revision")

		// 1b. Ordinary confirmed switch to backups="indefinite" at post-identity cutpoint
		jobIndef, revIndef := runCutpointPolicyChange(
			map[string]any{"auto_purge_enabled": true, "backups": "1h"},
			func() (int64, error) {
				r := confirmRetentionPolicy(f, token, map[string]any{"auto_purge_enabled": true, "backups": "indefinite"})
				return r, nil
			},
		)
		var auditIndef []domain.RetentionAuditEntry
		Expect(f.s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			auditIndef, err = tx.RetentionAudit("backups", jobIndef, "", "", 50)
			return err
		})).To(Succeed())
		foundIndef := false
		for _, a := range auditIndef {
			if a.TargetID == targetID && a.Reason == "category_indefinite" {
				Expect(a.Outcome).To(Equal("skipped"))
				Expect(a.RunConfigRevision).To(Equal(revIndef))
				foundIndef = true
			}
		}
		Expect(foundIndef).To(BeTrue(), "expected category_indefinite audit row with exact deciding revision")

		// 1c. Ordinary confirmed disablement (auto_purge_enabled=false) at post-identity cutpoint
		jobDis, revDis := runCutpointPolicyChange(
			map[string]any{"auto_purge_enabled": true, "backups": "1h"},
			func() (int64, error) {
				r := confirmRetentionPolicy(f, token, map[string]any{"auto_purge_enabled": false})
				return r, nil
			},
		)
		var auditDis []domain.RetentionAuditEntry
		Expect(f.s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			auditDis, err = tx.RetentionAudit("backups", jobDis, "", "", 50)
			return err
		})).To(Succeed())
		foundDis := false
		for _, a := range auditDis {
			if a.TargetID == jobDis && a.Reason == "auto_purge_disabled" {
				Expect(a.Outcome).To(Equal("skipped"))
				Expect(a.RunConfigRevision).To(Equal(revDis), "halt audit must attribute refusal to exact post-verify deciding revision")
				foundDis = true
			}
		}
		Expect(foundDis).To(BeTrue(), "expected auto_purge_disabled halt audit row with exact deciding revision")

		// 1d. Late sweep cancellation at post-identity cutpoint preserves target with zero deletion
		confirmRetentionPolicy(f, token, map[string]any{"auto_purge_enabled": true, "backups": "1h"})
		clk.Advance(2 * time.Second)
		jobCancel, err := coord.AdmitSweep(ctx, "manual")
		Expect(err).NotTo(HaveOccurred())
		cancelFired := false
		f.s.CopyFault = func(phase string) error {
			if phase == "retirement_after_identity_check" && !cancelFired {
				cancelFired = true
				return f.s.Write(ctx, func(tx app.WriteTx) error {
					_, cErr := tx.CancelJob(jobCancel)
					return cErr
				})
			}
			return nil
		}
		Expect(coord.Process(ctx, jobCancel)).To(Succeed())
		f.s.CopyFault = nil
		Expect(cancelFired).To(BeTrue())
		Expect(getCopySet(f, targetID).Stage).To(Equal("complete"))
		_, statErr := os.Stat(targetDir)
		Expect(statErr).NotTo(HaveOccurred())

		// 2. EEP-T05-02: Real local peer profile (f2) with previously admitted overlapping exports
		//    blocked at BOTH resumed staging (capture_barrier) and publication (export_verified) cutpoints!
		f2 := newFixture(GinkgoT(), nil)
		h2, err := f2.s.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		p2DocID, _ := service.NewID()
		p2VerID, _ := service.NewID()
		p2SetID, _ := service.NewID()
		p2Manifest := f2.publish(`{"schema_version":"1.0","viewer_profile":"html_js_v1","source_basis":"unverified","document":{"id":"`+p2DocID+`","project_id":"`+h2.Library.UnfiledProjectID+`","title":"Peer Overlap Doc"},"version":{"id":"`+p2VerID+`","base_version_id":null,"source_intent":null,"created_at":"2026-11-20T00:00:00Z"},"content":{"default_page":null,"payload_sha256":"`+app.EmptyInventorySHA256+`","inventory":"/api/v1/versions/`+p2VerID+`/files"}}`, "p5-peer-man")
		Expect(f2.s.Write(ctx, func(tx app.WriteTx) error {
			if err := tx.CreateDocument(domain.Document{ID: p2DocID, ProjectID: h2.Library.UnfiledProjectID, Title: "Peer Overlap Doc"}); err != nil {
				return err
			}
			if err := tx.CreateContentSet(p2SetID, app.EmptyInventorySHA256); err != nil {
				return err
			}
			if err := tx.SealContentSet(p2SetID); err != nil {
				return err
			}
			if err := tx.Adopt(domain.Reference{Kind: "version_manifest", ID: p2VerID, Hash: p2Manifest.Hash}, "p5-peer-man"); err != nil {
				return err
			}
			if err := tx.PutVersion(domain.Version{ID: p2VerID, DocumentID: p2DocID, ContentSetID: p2SetID, Title: "Peer Overlap Doc", ViewerProfile: "html_js_v1", SourceBasis: "unverified", PayloadSHA: app.EmptyInventorySHA256, ManifestSHA: p2Manifest.Hash}); err != nil {
				return err
			}
			return tx.PublishVersion(p2VerID, 1)
		})).To(Succeed())
		token2 := retentionOwnerToken(f2)
		rec2 := recovery.New(f2.s, auth.New(f2.s), f2.s)
		auth2 := auth.New(f2.s)

		// Move verified fallback fbDir aside temporarily so peer f2 can genuinely admit export plans
		// targeting paths inside fbDir before fbDir occupies that path (proving post-admission guards).
		stagedAside := filepath.Join(privateBackupScratch(GinkgoT()), "aside-"+fbID)
		Expect(os.Rename(fbDir, stagedAside)).To(Succeed())
		fbRestored := false
		restoreFB := func() {
			if !fbRestored {
				fbRestored = true
				Expect(os.Rename(stagedAside, fbDir)).To(Succeed())
			}
		}
		defer func() {
			if !fbRestored {
				_ = os.Rename(stagedAside, fbDir)
			}
		}()

		admitPeerExport := func(expDest, metaDest string) (string, domain.CopyResult, []byte) {
			Expect(os.MkdirAll(filepath.Dir(expDest), 0700)).To(Succeed())
			if metaDest != "" {
				Expect(os.MkdirAll(filepath.Dir(metaDest), 0700)).To(Succeed())
			}
			opPlan, _ := service.NewID()
			pr, pErr := rec2.Submit(ctx, token2, opPlan, domain.CopyRequest{
				Action:              "export.plan",
				ProjectID:           h2.Library.UnfiledProjectID,
				Format:              "directory",
				Destination:         expDest,
				MetadataDestination: metaDest,
			})
			Expect(pErr).NotTo(HaveOccurred())
			var planRes domain.CopyResult
			Expect(json.Unmarshal(pr.Body, &planRes)).To(Succeed())
			planID := planRes.PlanID
			if planID == "" {
				planID = planRes.ID
			}
			opCreate, _ := service.NewID()
			cr, cErr := rec2.Submit(ctx, token2, opCreate, domain.CopyRequest{
				Action: "export.create",
				ID:     planID,
			})
			Expect(cErr).NotTo(HaveOccurred())
			var createRes domain.CopyResult
			Expect(json.Unmarshal(cr.Body, &createRes)).To(Succeed())
			opBefore, oErr := auth2.Operation(ctx, token2, opCreate)
			Expect(oErr).NotTo(HaveOccurred())
			return opCreate, createRes, append([]byte(nil), opBefore.Response.Body...)
		}

		// Sub-case 2a: Previously admitted overlapping export interrupted at capture_barrier (before staging mkdir),
		//              reopened on restart, and resumed after real verified backup fbDir occupies the ancestor!
		stageDest := filepath.Join(fbDir, "objects", "export-out")
		opStage, resStage, receiptStageBefore := admitPeerExport(stageDest, "")
		stageCtx, cancelStage := context.WithCancel(ctx)
		f2.s.CopyFault = func(phase string) error {
			if phase == "capture_barrier" {
				cancelStage()
				return context.Canceled
			}
			return nil
		}
		Expect(f2.s.ProcessCopy(stageCtx, resStage.JobID)).To(MatchError(context.Canceled))
		f2.s.CopyFault = nil
		f2.reopen()
		auth2 = auth.New(f2.s)
		rec2 = recovery.New(f2.s, auth2, f2.s)

		// Remove temporary empty placeholder dirs so fbDir can occupy the exact backup path cleanly.
		Expect(os.RemoveAll(fbDir)).To(Succeed())
		restoreFB()

		// Resume the previously admitted peer export -> AcquireCopyTargetGuard before staging MUST refuse with ErrConflict!
		Expect(f2.s.ProcessCopy(ctx, resStage.JobID)).To(MatchError(domain.ErrConflict))
		_, statErr = os.Stat(stageDest)
		Expect(os.IsNotExist(statErr)).To(BeTrue(), "resumed staging must write zero bytes inside managed backup root")
		opStageAfter, err := auth2.Operation(ctx, token2, opStage)
		Expect(err).NotTo(HaveOccurred())
		Expect(opStageAfter.Response.Body).To(Equal(receiptStageBefore), "original peer operation receipt must stay byte-identical")
		_, err = VerifyBackup(ctx, fbDir)
		Expect(err).NotTo(HaveOccurred(), "protected fallback backup must verify intact after refused resumed staging")

		// Sub-case 2b: Previously admitted export reaches publication cutpoint (export_verified, PublicationReady=true)
		//              with separate MetadataDestination overlapping fbDir, is interrupted and reopened, then resumed!
		fbRestored = false
		Expect(os.Rename(fbDir, stagedAside)).To(Succeed())
		pubOutDest := filepath.Join(privateBackupScratch(GinkgoT()), "pub-export-out")
		pubMetaDest := filepath.Join(fbDir, "meta-overlap")
		opPub, resPub, receiptPubBefore := admitPeerExport(pubOutDest, pubMetaDest)

		pubCtx, cancelPub := context.WithCancel(ctx)
		f2.s.CopyFault = func(phase string) error {
			if phase == "export_verified" {
				cancelPub()
				return context.Canceled
			}
			return nil
		}
		reachedPub := false
		for i := 0; i < 300; i++ {
			pErr := f2.s.ProcessCopy(pubCtx, resPub.JobID)
			if errors.Is(pErr, context.Canceled) {
				reachedPub = true
				break
			}
			Expect(pErr).NotTo(HaveOccurred())
		}
		Expect(reachedPub).To(BeTrue(), "peer export must reach export_verified publication cutpoint")
		f2.s.CopyFault = nil
		f2.reopen()
		auth2 = auth.New(f2.s)

		// Replace temporary placeholder fbDir with the real verified backup fbDir, then resume publication!
		Expect(os.RemoveAll(fbDir)).To(Succeed())
		restoreFB()

		Expect(f2.s.ProcessCopy(ctx, resPub.JobID)).To(MatchError(domain.ErrConflict))
		_, statErr = os.Stat(pubMetaDest)
		Expect(os.IsNotExist(statErr)).To(BeTrue(), "refused publication must not write sidecar into managed backup root")
		_, statErr = os.Stat(pubOutDest)
		Expect(os.IsNotExist(statErr)).To(BeTrue(), "refused publication must not publish payload when sidecar overlaps backup root")
		opPubAfter, err := auth2.Operation(ctx, token2, opPub)
		Expect(err).NotTo(HaveOccurred())
		Expect(opPubAfter.Response.Body).To(Equal(receiptPubBefore))
		_, err = VerifyBackup(ctx, fbDir)
		Expect(err).NotTo(HaveOccurred(), "protected fallback backup must verify intact after refused publication")
	})
})
