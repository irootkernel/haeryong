package sqlite

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/retention"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type dueTestImportProcessor struct {
	s       *Store
	doneJob chan string
}

func (p *dueTestImportProcessor) Process(c context.Context, jobID string) error {
	if err := p.s.Write(c, func(tx app.WriteTx) error {
		j, err := tx.ClaimJob(jobID)
		if err != nil {
			return err
		}
		return tx.FinishJob(jobID, j.AttemptGeneration, "", nil)
	}); err != nil {
		return err
	}
	select {
	case p.doneJob <- jobID:
	default:
	}
	return nil
}

type protectedBackupStub struct {
	calls int
}

func (b *protectedBackupStub) ExpireBackupSet(_ context.Context, _ domain.CopySet, _ string, _ int64, liveConfigRev int64, _ time.Duration, wallNow time.Time, _ func(tx app.WriteTx) (time.Time, bool, string, func(), error)) (domain.BackupRetirementDecision, error) {
	b.calls++
	return domain.BackupRetirementDecision{
		Outcome:        "protected",
		Reason:         "last_verified_backup",
		ConfigRevision: liveConfigRev,
		DecidedAt:      wallNow,
	}, nil
}

func (b *protectedBackupStub) ContinueBackupRetirement(_ context.Context, _ domain.CopySet, _ time.Time) (string, string, error) {
	return "skipped", "noop", nil
}

type countingContinueBackupStub struct {
	continueCalls atomic.Int32
}

func (b *countingContinueBackupStub) ExpireBackupSet(_ context.Context, _ domain.CopySet, _ string, _ int64, liveConfigRev int64, _ time.Duration, wallNow time.Time, _ func(tx app.WriteTx) (time.Time, bool, string, func(), error)) (domain.BackupRetirementDecision, error) {
	return domain.BackupRetirementDecision{Outcome: "skipped", Reason: "noop", ConfigRevision: liveConfigRev, DecidedAt: wallNow}, nil
}

func (b *countingContinueBackupStub) ContinueBackupRetirement(_ context.Context, _ domain.CopySet, _ time.Time) (string, string, error) {
	b.continueCalls.Add(1)
	return "skipped", "noop", nil
}

var _ = Describe("T00905 Bounded Scheduled Due-Work Probe & Populated No-Work Fairness", Label("integration"), func() {
	It("T00905-DUE-1 proves exact SQLite index-seek plans, bounds physical rows on populated no-work histories, rotates past skipped/expired/trimmed pages, preserves independent writer progress, and keeps exact public reporting", func() {
		_, writer := profile(GinkgoT())
		s := openStore(GinkgoT(), writer, nil)

		// 0. Assert actual SQLite EXPLAIN QUERY PLAN on the live migrated rev-29 schema
		//    confirms every keyset probe statement uses exact index SEARCH (zero TEMP B-TREE).
		explainCases := []struct {
			name      string
			sql       string
			args      []any
			wantSub   string
			forbidSub []string
		}{
			{
				name:    "next_epoch",
				sql:     `SELECT stream_epoch FROM events WHERE stream_epoch>? ORDER BY stream_epoch ASC, sequence ASC LIMIT 1`,
				args:    []any{"e1"},
				wantSub: "USING COVERING INDEX events_by_epoch_seq (stream_epoch>?)",
			},
			{
				name:    "event_head",
				sql:     `SELECT sequence,created_at FROM events WHERE stream_epoch=? ORDER BY sequence ASC LIMIT 1`,
				args:    []any{"e1"},
				wantSub: "USING INDEX events_by_epoch_seq (stream_epoch=?)",
			},
			{
				name:    "event_latest",
				sql:     `SELECT coalesce(max(sequence),0) FROM events WHERE stream_epoch=?`,
				args:    []any{"e1"},
				wantSub: "USING COVERING INDEX events_by_epoch_seq (stream_epoch=?)",
			},
			{
				name:    "audit_page",
				sql:     `SELECT audit_id,job_id,category,created_at FROM retention_audit WHERE (created_at,audit_id)>(?,?) ORDER BY created_at ASC, audit_id ASC LIMIT ?`,
				args:    []any{"2026-01-01T00:00:00Z", "a1", 8},
				wantSub: "USING INDEX retention_audit_by_time ((created_at,audit_id)>(?,?))",
			},
			{
				name:    "audit_latest_category",
				sql:     `SELECT audit_id FROM retention_audit WHERE category=? ORDER BY created_at DESC, audit_id DESC LIMIT 1`,
				args:    []any{"trash"},
				wantSub: "USING COVERING INDEX retention_audit_by_category_time (category=?)",
			},
			{
				name:    "backup_page",
				sql:     `SELECT set_id,stage,value FROM copy_sets WHERE kind='backup' AND set_id>? ORDER BY set_id ASC LIMIT ?`,
				args:    []any{"s1", 8},
				wantSub: "USING INDEX copy_sets_kind (kind=? AND set_id>?)",
			},
			{
				name:    "trash_page",
				sql:     `SELECT document_id,trashed_at FROM documents WHERE lifecycle='trash' AND document_id>? ORDER BY document_id ASC LIMIT ?`,
				args:    []any{"d1", 8},
				wantSub: "USING INDEX lifecycle_trash (lifecycle=? AND document_id>?)",
			},
			{
				name:    "trash_purge_intent",
				sql:     `SELECT 1 FROM purge_intents WHERE document_id=? LIMIT 1`,
				args:    []any{"d1"},
				wantSub: "SEARCH purge_intents USING COVERING INDEX",
			},
			{
				name:    "detail_page",
				sql:     `SELECT r.job_id,r.cursor_json,j.kind,j.state,j.finished_at FROM retention_runs r JOIN jobs j ON j.job_id=r.job_id WHERE r.job_id>? ORDER BY r.job_id ASC LIMIT ?`,
				args:    []any{"j1", 8},
				wantSub: "SEARCH r USING INDEX sqlite_autoindex_retention_runs_1 (job_id>?)",
			},
			{
				name:      "detail_hold_pin_covering",
				sql:       probeDetailHoldAndPinSQL,
				args:      []any{"j1", "j1"},
				wantSub:   "SEARCH p USING COVERING INDEX object_pins_by_owner (owner_kind=? AND owner_id=?)",
				forbidSub: []string{"SCAN p"},
			},
			{
				name:      "committed_due_nonempty_now",
				sql:       dueCommittedBackupRetirementsSQL,
				args:      []any{"rt1", "lib1", "own1", "2026-11-20T12:00:00.000000000Z", 8},
				wantSub:   "SEARCH copy_sets USING INDEX copy_sets_committed_retirement_due (<expr>=? AND <expr>=? AND <expr>=? AND <expr><?",
				forbidSub: []string{"copy_sets_kind", "SCAN copy_sets"},
			},
			{
				name:      "committed_due_empty_now",
				sql:       dueCommittedBackupRetirementsEmptyNowSQL,
				args:      []any{"rt1", "lib1", "own1", 8},
				wantSub:   "SEARCH copy_sets USING INDEX copy_sets_committed_retirement_due (<expr>=? AND <expr>=? AND <expr>=? AND <expr><?",
				forbidSub: []string{"copy_sets_kind", "SCAN copy_sets"},
			},
		}
		for _, tc := range explainCases {
			rows, qErr := s.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+tc.sql, tc.args...)
			Expect(qErr).NotTo(HaveOccurred(), tc.name)
			var details []string
			for rows.Next() {
				var id, parent, notused int
				var detail string
				Expect(rows.Scan(&id, &parent, &notused, &detail)).To(Succeed())
				details = append(details, detail)
			}
			Expect(rows.Err()).NotTo(HaveOccurred())
			rows.Close()
			joined := strings.Join(details, " | ")
			Expect(joined).To(ContainSubstring(tc.wantSub), "unexpected EXPLAIN for %s: %s", tc.name, joined)
			Expect(joined).NotTo(ContainSubstring("TEMP B-TREE"), "temp b-tree forbidden for %s: %s", tc.name, joined)
			for _, bad := range tc.forbidSub {
				Expect(joined).NotTo(ContainSubstring(bad), "forbidden plan token %q for %s: %s", bad, tc.name, joined)
			}
		}

		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)
		s.SetClock(clk)

		token, ownerID := bootstrapOwnerToken(s)
		cfgSvc := configuration.New(s, auth.New(s), nil)
		rev := commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{
				"auto_purge_enabled":   true,
				"trash":                "1h",
				"backups":              "1h",
				"completed_job_detail": "1h",
				"diagnostic_data":      "1h",
			},
		})
		Expect(rev).To(BeNumerically(">=", 2))

		h, err := s.Health(ctx)
		Expect(err).NotTo(HaveOccurred())

		// Populate a large no-work history across all four categories including
		// non-matching physical rows (expired backups and already-trimmed runs):
		// - 48 fresh (within 1h window) trashed docs
		// - 24 expired + 24 foreign-runtime complete backups (48 physical rows)
		// - 24 already-trimmed terminal retention_runs (empty cursor_json)
		// - 48 protected retention_audit rows (bound to last_run_job_id)
		const skippedPerCat = 48
		lastRunID, _ := service.NewID()
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			freshStamp := baseTime.Add(-5 * time.Minute).Format(time.RFC3339Nano)
			oldStamp := baseTime.Add(-3 * time.Hour).Format(time.RFC3339Nano)

			for i := 0; i < skippedPerCat; i++ {
				docID := fmt.Sprintf("00000000-0000-4000-8000-00000001%04d", i)
				if err := tx.CreateDocument(domain.Document{ID: docID, ProjectID: h.Library.UnfiledProjectID, Title: docID}); err != nil {
					return err
				}
				if err := wt.exec(`UPDATE documents SET lifecycle='trash',previous_lifecycle='active',trashed_at=?,revision=revision+1,trash_generation=trash_generation+1 WHERE document_id=?`, freshStamp, docID); err != nil {
					return err
				}
			}

			for i := 0; i < skippedPerCat; i++ {
				setID := fmt.Sprintf("00000000-0000-4000-8000-00000002%04d", i)
				stage := "complete"
				rt := "foreign-runtime-gen"
				if i < 24 {
					stage = "expired"
					rt = h.Library.RuntimeGeneration
				}
				if err := tx.PutCopySet(domain.CopySet{
					ID:          setID,
					Kind:        "backup",
					Stage:       stage,
					LibraryID:   h.Library.ID,
					OwnerID:     ownerID,
					Runtime:     rt,
					CompletedAt: oldStamp,
				}); err != nil {
					return err
				}
			}

			for i := 0; i < 24; i++ {
				runID := fmt.Sprintf("00000000-0000-4000-8000-00000003%04d", i)
				if err := tx.CreateRetentionRun(
					domain.Job{
						ID:             runID,
						Kind:           "lifecycle",
						Scope:          []byte(`{"lifecycle_kind":"retention_sweep"}`),
						ConfigRevision: rev,
						State:          "queued",
					},
					domain.RetentionRun{
						JobID:             runID,
						RuntimeGeneration: h.Library.RuntimeGeneration,
						ConfigRevision:    rev,
						OwnerID:           ownerID,
						TriggerKind:       "manual",
						Stage:             "complete",
						CursorJSON:        []byte(`{"custom_preserved":true}`),
						SummaryJSON:       []byte(`{}`),
						StartedAt:         oldStamp,
						UpdatedAt:         oldStamp,
					},
				); err != nil {
					return err
				}
				if err := wt.exec(`UPDATE jobs SET state='completed',finished_at=? WHERE job_id=?`, oldStamp, runID); err != nil {
					return err
				}
				if err := wt.exec(`UPDATE retention_runs SET active_slot=NULL,finished_at=? WHERE job_id=?`, oldStamp, runID); err != nil {
					return err
				}
			}

			// Create a terminal retention run and point retention_state.last_run_job_id at it
			// so all 48 aged audit rows attached to lastRunID are protected.
			if err := tx.CreateRetentionRun(
				domain.Job{
					ID:             lastRunID,
					Kind:           "lifecycle",
					Scope:          []byte(`{"lifecycle_kind":"retention_sweep"}`),
					ConfigRevision: rev,
					State:          "queued",
				},
				domain.RetentionRun{
					JobID:             lastRunID,
					RuntimeGeneration: h.Library.RuntimeGeneration,
					ConfigRevision:    rev,
					OwnerID:           ownerID,
					TriggerKind:       "manual",
					Stage:             "complete",
					CursorJSON:        []byte(`{}`),
					SummaryJSON:       []byte(`{}`),
					StartedAt:         freshStamp,
					UpdatedAt:         freshStamp,
				},
			); err != nil {
				return err
			}
			if err := wt.exec(`UPDATE jobs SET state='completed',finished_at=? WHERE job_id=?`, freshStamp, lastRunID); err != nil {
				return err
			}
			if err := wt.exec(`UPDATE retention_runs SET active_slot=NULL,finished_at=? WHERE job_id=?`, freshStamp, lastRunID); err != nil {
				return err
			}
			st, err := tx.RetentionState()
			if err != nil {
				return err
			}
			st.LastRunJobID = lastRunID
			st.LastObservedWallAt = baseTime.Format(time.RFC3339Nano)
			st.UpdatedAt = baseTime.Format(time.RFC3339Nano)
			if err := tx.SaveRetentionState(st); err != nil {
				return err
			}

			for i := 0; i < skippedPerCat; i++ {
				if err := tx.AppendRetentionAudit(domain.RetentionAuditEntry{
					JobID:             &lastRunID,
					RunConfigRevision: rev,
					Category:          "trash",
					TargetKind:        "document",
					TargetID:          fmt.Sprintf("protected-%03d", i),
					Outcome:           "skipped",
					Reason:            "within_retention_window",
					CreatedAt:         baseTime.Add(-4*time.Hour + time.Duration(i)*time.Second).Format(time.RFC3339Nano),
				}); err != nil {
					return err
				}
			}
			return nil
		})).To(Succeed())

		// 1. Direct ProbeRetentionDueWork stays strictly within its bounded physical-row budget (<=16)
		//    and advances cursors across every populated category without admitting empty work.
		var cur domain.RetentionDueProbeCursor
		for step := 0; step < 16; step++ {
			var probe domain.RetentionDueProbeResult
			Expect(s.Write(ctx, func(tx app.WriteTx) error {
				eval, err := tx.ConfirmedRetentionPolicy()
				if err != nil {
					return err
				}
				probe, err = tx.ProbeRetentionDueWork(clk.WallNow(), eval.Policy, cur, 16)
				return err
			})).To(Succeed())
			Expect(probe.HasDue).To(BeFalse(), "populated no-work library must not report due work")
			Expect(probe.ScannedRows).To(BeNumerically("<=", 16), "each scheduled probe tx must stay strictly bounded")
			cur = probe.NextCursor
		}

		// 2. Scheduled Coordinator polling on populated no-work admits ZERO sweeps while allowing
		//    independent concurrent Store.Write progress cleanly.
		coord := retention.New(s, auth.New(s), nil, nil, clk)
		coord.PollInterval = 0

		var wg sync.WaitGroup
		writerCompleted := make(chan int, 1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			doneCount := 0
			for i := 0; i < 10; i++ {
				docID, _ := service.NewID()
				if err := s.Write(ctx, func(tx app.WriteTx) error {
					return tx.CreateDocument(domain.Document{ID: docID, ProjectID: h.Library.UnfiledProjectID, Title: "independent-writer"})
				}); err == nil {
					doneCount++
				}
			}
			writerCompleted <- doneCount
		}()
		for i := 0; i < 16; i++ {
			Expect(coord.PollRetention(ctx)).To(Succeed())
		}
		wg.Wait()
		Expect(<-writerCompleted).To(Equal(10), "independent writer must make continuous progress alongside scheduled retention polling")

		var sweepCount int
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			return wt.tx.QueryRowContext(wt.ctx, `SELECT count(*) FROM retention_runs WHERE trigger_kind='scheduled'`).Scan(&sweepCount)
		})).To(Succeed())
		Expect(sweepCount).To(Equal(0), "no-work populated polling must never create empty scheduled sweeps")

		// 3. Public exact reporting (Eligibility) still reports exact full counts across all populated rows!
		report, err := coord.Eligibility(ctx)
		Expect(err).NotTo(HaveOccurred())
		byCat := map[string]domain.RetentionCategoryEligibility{}
		for _, c := range report.Categories {
			byCat[c.Category] = c
		}
		Expect(byCat["trash"].IneligibleCount).To(Equal(skippedPerCat))
		Expect(byCat["trash"].EligibleCount).To(Equal(0))
		Expect(byCat["backups"].ProtectedCount).To(Equal(24))
		Expect(byCat["backups"].EligibleCount).To(Equal(0))
		Expect(byCat["diagnostic_data"].ProtectedCount).To(BeNumerically(">=", skippedPerCat))
		Expect(byCat["diagnostic_data"].EligibleCount).To(Equal(0))

		// 4. Fair discovery past skipped pages: insert ONE aged due Trash document AFTER all 48
		//    fresh skipped Trash docs, and verify bounded rotating scheduled polling discovers and
		//    admits it within a finite number of bounded polls!
		dueDocID := "ffffffff-ffff-4fff-8fff-ffffffffffff"
		dueVerID, _ := service.NewID()
		seedTrashedDoc(s, dueDocID, dueVerID, baseTime.Add(-3*time.Hour))

		var admitted string
		for i := 0; i < 24 && admitted == ""; i++ {
			admitted, err = coord.AdmitSweep(ctx, "scheduled")
			Expect(err).NotTo(HaveOccurred())
		}
		Expect(admitted).NotTo(BeEmpty(), "rotating bounded probe must advance past 48 skipped rows and discover later due trash item")

		Expect(coord.Process(ctx, admitted)).To(Succeed())
		var dueDoc domain.Document
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			dueDoc, err = tx.Document(dueDocID)
			return err
		})).To(Succeed())
		Expect(dueDoc.Lifecycle).To(Equal("purged"))

		// 5. Fair discovery for a later due completed_job_detail row past 24 already-trimmed rows!
		dueDetailID := "ffffffff-ffff-4fff-8fff-ffffffff0001"
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			oldStamp := baseTime.Add(-3 * time.Hour).Format(time.RFC3339Nano)
			if err := tx.CreateRetentionRun(
				domain.Job{
					ID:             dueDetailID,
					Kind:           "lifecycle",
					Scope:          []byte(`{"lifecycle_kind":"retention_sweep"}`),
					ConfigRevision: rev,
					State:          "queued",
				},
				domain.RetentionRun{
					JobID:             dueDetailID,
					RuntimeGeneration: h.Library.RuntimeGeneration,
					ConfigRevision:    rev,
					OwnerID:           ownerID,
					TriggerKind:       "manual",
					Stage:             "complete",
					CursorJSON:        []byte(`{"stage_cursor":{"stage":"complete"},"batch_trace":[{"ok":true}]}`),
					SummaryJSON:       []byte(`{}`),
					StartedAt:         oldStamp,
					UpdatedAt:         oldStamp,
				},
			); err != nil {
				return err
			}
			if err := wt.exec(`UPDATE retention_runs SET active_slot=NULL,finished_at=? WHERE job_id=?`, oldStamp, dueDetailID); err != nil {
				return err
			}
			return wt.exec(`UPDATE jobs SET state='completed',finished_at=? WHERE job_id=?`, oldStamp, dueDetailID)
		})).To(Succeed())

		admittedDetail := ""
		for i := 0; i < 24 && admittedDetail == ""; i++ {
			admittedDetail, err = coord.AdmitSweep(ctx, "scheduled")
			Expect(err).NotTo(HaveOccurred())
		}
		Expect(admittedDetail).NotTo(BeEmpty(), "rotating bounded probe must discover due detail row past 24 already-trimmed rows")
		Expect(coord.Process(ctx, admittedDetail)).To(Succeed())

		// 6. Fair discovery for a later due diagnostic_data audit row past 48 protected rows!
		agedAuditID := "00000000-0000-4000-8000-00000000aa01"
		newerAuditID := "00000000-0000-4000-8000-00000000aa02"
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			if err := tx.AppendRetentionAudit(domain.RetentionAuditEntry{
				AuditID:           agedAuditID,
				RunConfigRevision: rev,
				Category:          "backups",
				TargetKind:        "backup_set",
				TargetID:          "old-set",
				Outcome:           "skipped",
				Reason:            "within_retention_window",
				CreatedAt:         baseTime.Add(-5 * time.Hour).Format(time.RFC3339Nano),
			}); err != nil {
				return err
			}
			return tx.AppendRetentionAudit(domain.RetentionAuditEntry{
				AuditID:           newerAuditID,
				RunConfigRevision: rev,
				Category:          "backups",
				TargetKind:        "backup_set",
				TargetID:          "newer-set",
				Outcome:           "skipped",
				Reason:            "within_retention_window",
				CreatedAt:         baseTime.Add(-2 * time.Minute).Format(time.RFC3339Nano),
			})
		})).To(Succeed())

		admittedAudit := ""
		for i := 0; i < 24 && admittedAudit == ""; i++ {
			admittedAudit, err = coord.AdmitSweep(ctx, "scheduled")
			Expect(err).NotTo(HaveOccurred())
		}
		Expect(admittedAudit).NotTo(BeEmpty(), "rotating bounded probe must discover due audit row past 48 protected audit rows")
		Expect(coord.Process(ctx, admittedAudit)).To(Succeed())

		// 7. Bounded zero-mutation cooldown across MULTIPLE rotating protected backup candidates (A & B):
		//    seed THREE owned complete backups (two aged A & B plus one fresh C) with a stub that
		//    protects every backup at execution (0 mutations). Verify A/B rotation does NOT defeat
		//    the 30s backoff, a DIFFERENT newly-due category (trash) breaks through immediately,
		//    and a confirmed policy revision update resets backoff cleanly!
		stub := &protectedBackupStub{}
		coordCD := retention.New(s, auth.New(s), stub, nil, clk)
		coordCD.PollInterval = 0
		coordCD.NoProgressCooldown = 30 * time.Second
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			for idx, age := range []time.Duration{5 * time.Hour, 4 * time.Hour, 5 * time.Minute} {
				setID := fmt.Sprintf("ffffffff-ffff-4fff-8fff-ffffffffb00%d", idx)
				if err := tx.PutCopySet(domain.CopySet{
					ID:          setID,
					Kind:        "backup",
					Stage:       "complete",
					LibraryID:   h.Library.ID,
					OwnerID:     ownerID,
					Runtime:     h.Library.RuntimeGeneration,
					CompletedAt: baseTime.Add(-age).Format(time.RFC3339Nano),
				}); err != nil {
					return err
				}
			}
			return nil
		})).To(Succeed())

		admittedB := ""
		for i := 0; i < 32 && admittedB == ""; i++ {
			admittedB, err = coordCD.AdmitSweep(ctx, "scheduled")
			Expect(err).NotTo(HaveOccurred())
		}
		Expect(admittedB).NotTo(BeEmpty())
		Expect(coordCD.Process(ctx, admittedB)).To(Succeed())
		Expect(stub.calls).To(Equal(2), "single zero-mutation sweep evaluated both aged backup candidates A and B")

		// Within 30s cooldown at unchanged policy revision, rotating across both protected
		// backups A and B must NOT re-admit any scheduled sweep!
		for i := 0; i < 32; i++ {
			again, err := coordCD.AdmitSweep(ctx, "scheduled")
			Expect(err).NotTo(HaveOccurred())
			Expect(again).To(BeEmpty(), "cooldown must suppress rotating A/B protected backup candidates at unchanged policy")
		}

		// A DIFFERENT newly-due category (trash) MUST break through immediately even during backup cooldown!
		otherDueDoc := "ffffffff-ffff-4fff-8fff-fffffffffff9"
		otherDueVer, _ := service.NewID()
		seedTrashedDoc(s, otherDueDoc, otherDueVer, baseTime.Add(-3*time.Hour))
		admittedOther := ""
		for i := 0; i < 24 && admittedOther == ""; i++ {
			admittedOther, err = coordCD.AdmitSweep(ctx, "scheduled")
			Expect(err).NotTo(HaveOccurred())
		}
		Expect(admittedOther).NotTo(BeEmpty(), "a different newly-due category must not be starved by backup no-progress cooldown")
		Expect(coordCD.Process(ctx, admittedOther)).To(Succeed())

		// Confirmed policy revision change MUST reset cooldown immediately without waiting 30s!
		commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{
				"auto_purge_enabled":   true,
				"trash":                "1h",
				"backups":              "2h",
				"completed_job_detail": "1h",
				"diagnostic_data":      "1h",
			},
		})
		admittedAfterRev := ""
		for i := 0; i < 32 && admittedAfterRev == ""; i++ {
			admittedAfterRev, err = coordCD.AdmitSweep(ctx, "scheduled")
			Expect(err).NotTo(HaveOccurred())
		}
		Expect(admittedAfterRev).NotTo(BeEmpty(), "confirmed policy update must reset no-progress cooldown immediately")
	})

	It("T00905-DUE-2 runs Trash blocker checks on a cancellable read-only snapshot off Store.mu and off the dispatcher inline tick so aged blocked Trash never stalls independent writers or dispatcher progress or causes empty sweeps", func() {
		_, writer := profile(GinkgoT())
		s := openStore(GinkgoT(), writer, nil)

		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)
		s.SetClock(clk)

		token, _ := bootstrapOwnerToken(s)
		cfgSvc := configuration.New(s, auth.New(s), nil)
		rev := commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{
				"auto_purge_enabled": true,
				"trash":              "1h",
			},
		})
		h, err := s.Health(ctx)
		Expect(err).NotTo(HaveOccurred())

		// Seed 8 AGED trashed documents that are genuinely blocked by active running generation jobs
		// targeting (docID, verID), exercising the exact TrashPurgeBlocked / source_job_contexts path!
		blockedDocs := make([]string, 0, 8)
		for i := 0; i < 8; i++ {
			docID := fmt.Sprintf("00000000-0000-4000-8000-00000009%04d", i)
			verID := fmt.Sprintf("00000000-0000-4000-8000-0000000a%04d", i)
			seedTrashedDoc(s, docID, verID, baseTime.Add(-4*time.Hour))
			blockedDocs = append(blockedDocs, docID)

			genJobID, _ := service.NewID()
			Expect(s.Write(ctx, func(tx app.WriteTx) error {
				wt := tx.(*writeTx)
				scope := jsonBytes(map[string]any{
					"target": map[string]any{"document_id": docID, "version_id": verID},
				})
				return wt.exec(`INSERT INTO jobs(job_id,kind,state,attempt_generation,cancel_requested,error,scope,config_revision,permissions_revisions,revision) VALUES(?,'generation','running',1,0,'',?,?,?,1)`, genJobID, scope, rev, []byte(`{}`))
			})).To(Succeed())
		}

		// Hold the read-only Trash blocker check inside Coordinator while running a real
		// work.Dispatcher and prove BOTH an independent bounded-context Store.Write AND
		// an independent queued job dispatched by work.Dispatcher complete concurrently!
		coord := retention.New(s, auth.New(s), nil, nil, clk)
		coord.PollInterval = 10 * time.Millisecond

		entered := make(chan struct{})
		release := make(chan struct{})
		var enteredOnce, releaseOnce sync.Once
		releaseNow := func() { releaseOnce.Do(func() { close(release) }) }
		defer releaseNow()

		coord.Fault = func(stage string) error {
			if stage == "trash_ro_blocker_check" {
				enteredOnce.Do(func() { close(entered) })
				<-release
			}
			return nil
		}

		impProc := &dueTestImportProcessor{s: s, doneJob: make(chan string, 4)}
		dispCtx, cancelDisp := context.WithCancel(ctx)
		dispDone := make(chan error, 1)
		dispStopped := false
		stopDisp := func() {
			if dispStopped {
				return
			}
			dispStopped = true
			cancelDisp()
			releaseNow()
			Eventually(dispDone, 5*time.Second).Should(Receive(BeNil()))
		}
		go func() {
			defer GinkgoRecover()
			disp := work.Dispatcher{Store: s, Imports: impProc, Retention: coord}
			dispDone <- disp.Run(dispCtx)
		}()
		defer stopDisp()

		// Wait until ScheduleRetentionPoll enters the out-of-Store.mu read-only blocker check.
		Eventually(entered, 5*time.Second).Should(BeClosed(), "scheduled poll must reach out-of-writer read-only blocker check on aged blocked Trash")

		// While the read-only blocker check is held:
		// 1) Independent Store.Write with bounded context commits immediately (Store.mu is NOT held!).
		indepDocID, _ := service.NewID()
		indepJobID, _ := service.NewID()
		writeCtx, cancelWrite := context.WithTimeout(ctx, 2*time.Second)
		defer cancelWrite()
		Expect(s.Write(writeCtx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			if err := tx.CreateDocument(domain.Document{ID: indepDocID, ProjectID: h.Library.UnfiledProjectID, Title: "concurrent-writer"}); err != nil {
				return err
			}
			return wt.exec(`INSERT INTO jobs(job_id,kind,state,attempt_generation,cancel_requested,error,scope,config_revision,permissions_revisions,revision) VALUES(?,'import','queued',1,0,'',?,?,?,1)`, indepJobID, []byte(`{}`), rev, []byte(`{}`))
		})).To(Succeed())

		// 2) Serial work.Dispatcher STILL dispatches and completes the independent queued job while
		//    retention's read-only blocker check is held on its single nonblocking turn!
		Eventually(impProc.doneJob, 5*time.Second).Should(Receive(Equal(indepJobID)), "dispatcher inline tick must keep advancing independent queued work while read-only retention check is held")

		// Release the held cutpoint and cleanly drain/stop the dispatcher once.
		stopDisp()

		// Deterministically probe across ALL 8 aged blocked Trash candidates via AdmitSweep("scheduled")
		// and verify ZERO empty retention sweeps are admitted!
		coord.Fault = nil
		coord.PollInterval = 0
		for i := 0; i < 16; i++ {
			id, aErr := coord.AdmitSweep(ctx, "scheduled")
			Expect(aErr).NotTo(HaveOccurred())
			Expect(id).To(BeEmpty(), "aged blocked Trash documents must never admit empty scheduled sweeps")
		}

		var sweepCount int
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			return wt.tx.QueryRowContext(wt.ctx, `SELECT count(*) FROM retention_runs WHERE trigger_kind='scheduled'`).Scan(&sweepCount)
		})).To(Succeed())
		Expect(sweepCount).To(Equal(0), "aged blocked Trash documents must produce zero empty scheduled sweeps")

		// Now seed ONE genuinely unblocked aged Trash doc after the 8 blocked docs and confirm
		// bounded scheduled admission discovers it via the read-only check + short fence and purges it!
		unblockedDocID := "ffffffff-ffff-4fff-8fff-ffffffff0099"
		unblockedVerID, _ := service.NewID()
		seedTrashedDoc(s, unblockedDocID, unblockedVerID, baseTime.Add(-4*time.Hour))

		admitted := ""
		for i := 0; i < 20 && admitted == ""; i++ {
			admitted, err = coord.AdmitSweep(ctx, "scheduled")
			Expect(err).NotTo(HaveOccurred())
		}
		Expect(admitted).NotTo(BeEmpty(), "unblocked aged Trash doc past 8 blocked aged docs must be discovered and admitted")
		Expect(coord.Process(ctx, admitted)).To(Succeed())

		docAfter, err := s.Document(ctx, unblockedDocID)
		Expect(err).NotTo(HaveOccurred())
		Expect(docAfter.Lifecycle).To(Equal("purged"))
		for _, bID := range blockedDocs {
			bd, err := s.Document(ctx, bID)
			Expect(err).NotTo(HaveOccurred())
			Expect(bd.Lifecycle).To(Equal("trash"), "blocked aged Trash doc must remain protected")
		}
	})

	It("T00905-DUE-3 bounds committed backup due selection and negative/positive job-pin lookup on populated histories with strict index seeks, quiet no-due dispatch, empty-now semantics, ninth-row progression, and strict rev-29 declaration validation", func() {
		_, writer := profile(GinkgoT())
		s := openStore(GinkgoT(), writer, nil)

		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		nowStr := baseTime.Format(time.RFC3339Nano)
		clk := retention.NewFakeClock(baseTime)
		s.SetClock(clk)

		token, ownerID := bootstrapOwnerToken(s)
		cfgSvc := configuration.New(s, auth.New(s), nil)
		rev := commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{
				"auto_purge_enabled":   true,
				"trash":                "indefinite",
				"backups":              "indefinite",
				"completed_job_detail": "1h",
				"diagnostic_data":      "indefinite",
			},
		})
		h, err := s.Health(ctx)
		Expect(err).NotTo(HaveOccurred())

		// 1. Assert exact Go-driver statement planner for both nonempty-now and empty-now
		//    committed retirement queries plus negative/positive covering job-pin EXISTS.
		type planCheck struct {
			name      string
			sql       string
			args      []any
			wantSubs  []string
			forbidSub []string
		}
		for _, pc := range []planCheck{
			{
				name: "committed_due_nonempty_now",
				sql:  dueCommittedBackupRetirementsSQL,
				args: []any{h.Library.RuntimeGeneration, h.Library.ID, ownerID, baseTime.Format(canonicalUTCNanoLayout), 8},
				wantSubs: []string{
					"SEARCH copy_sets USING INDEX copy_sets_committed_retirement_due (<expr>=? AND <expr>=? AND <expr>=? AND <expr><?",
				},
				forbidSub: []string{"TEMP B-TREE", "SCAN copy_sets", "copy_sets_kind"},
			},
			{
				name: "committed_due_empty_now",
				sql:  dueCommittedBackupRetirementsEmptyNowSQL,
				args: []any{h.Library.RuntimeGeneration, h.Library.ID, ownerID, 8},
				wantSubs: []string{
					"SEARCH copy_sets USING INDEX copy_sets_committed_retirement_due (<expr>=? AND <expr>=? AND <expr>=? AND <expr><?",
				},
				forbidSub: []string{"TEMP B-TREE", "SCAN copy_sets", "copy_sets_kind"},
			},
			{
				name: "detail_hold_and_pin_covering",
				sql:  probeDetailHoldAndPinSQL,
				args: []any{"nonexistent-job-id", "nonexistent-job-id"},
				wantSubs: []string{
					"SEARCH h USING COVERING INDEX sqlite_autoindex_resource_revisions_1 (resource_kind=? AND resource_id=?)",
					"SEARCH p USING COVERING INDEX object_pins_by_owner (owner_kind=? AND owner_id=?)",
				},
				forbidSub: []string{"TEMP B-TREE", "SCAN p"},
			},
			{
				name: "scan_provider_attempt_pins_ordered",
				sql:  `SELECT pin_id,content_hash FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='provider_attempt' AND owner_id=? AND pin_id!=? ORDER BY pin_id ASC LIMIT ?`,
				args: []any{"a:", "a;", "att-1", "att-1:result", 64},
				wantSubs: []string{
					"SEARCH object_pins USING INDEX object_pins_by_owner (owner_kind=? AND owner_id=? AND pin_id>? AND pin_id<?)",
				},
				forbidSub: []string{"TEMP B-TREE", "SCAN object_pins"},
			},
			{
				name: "scan_provider_orphan_pins_ordered",
				sql:  `SELECT pin_id,content_hash FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='provider_orphan' AND owner_id=? AND pin_id!=? AND NOT (pin_id>=? AND pin_id<?) ORDER BY pin_id ASC LIMIT ?`,
				args: []any{"o:", "o;", "orp-1", "orp-1:result", "orp-1:result:", "orp-1:result;", 64},
				wantSubs: []string{
					"SEARCH object_pins USING INDEX object_pins_by_owner (owner_kind=? AND owner_id=? AND pin_id>? AND pin_id<?)",
				},
				forbidSub: []string{"TEMP B-TREE", "SCAN object_pins"},
			},
			{
				name: "scan_job_input_pins_ordered",
				sql:  `SELECT pin_id,content_hash FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='job_input' AND owner_id=? ORDER BY pin_id ASC LIMIT ?`,
				args: []any{"j:", "j;", "job-1", 64},
				wantSubs: []string{
					"SEARCH object_pins USING INDEX object_pins_by_owner (owner_kind=? AND owner_id=? AND pin_id>? AND pin_id<?)",
				},
				forbidSub: []string{"TEMP B-TREE", "SCAN object_pins"},
			},
			{
				name: "scan_job_pins_ordered",
				sql:  `SELECT pin_id,content_hash FROM object_pins WHERE pin_id>? AND owner_kind='job' AND owner_id=? ORDER BY pin_id ASC LIMIT ?`,
				args: []any{"", "scan-1", 64},
				wantSubs: []string{
					"SEARCH object_pins USING INDEX object_pins_by_owner (owner_kind=? AND owner_id=? AND pin_id>?)",
				},
				forbidSub: []string{"TEMP B-TREE", "SCAN object_pins"},
			},
		} {
			rows, qErr := s.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+pc.sql, pc.args...)
			Expect(qErr).NotTo(HaveOccurred(), pc.name)
			var details []string
			for rows.Next() {
				var id, parent, notused int
				var detail string
				Expect(rows.Scan(&id, &parent, &notused, &detail)).To(Succeed())
				details = append(details, detail)
			}
			Expect(rows.Err()).NotTo(HaveOccurred())
			rows.Close()
			joined := strings.Join(details, " | ")
			for _, want := range pc.wantSubs {
				Expect(joined).To(ContainSubstring(want), "unexpected EXPLAIN for %s: %s", pc.name, joined)
			}
			for _, bad := range pc.forbidSub {
				Expect(joined).NotTo(ContainSubstring(bad), "forbidden plan token %q for %s: %s", bad, pc.name, joined)
			}
		}

		// 2. Seed populated non-due copy_sets history ahead of any due IDs:
		//    - 32 expired + 16 complete same-runtime backups + 8 exports
		//    - 24 foreign-runtime / foreign-library / foreign-owner committed sets
		//    - 24 same-runtime/library/owner committed sets with future retry timestamps
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			oldStamp := baseTime.Add(-3 * time.Hour).Format(time.RFC3339Nano)
			for i := 0; i < 32; i++ {
				if err := tx.PutCopySet(domain.CopySet{
					ID:          fmt.Sprintf("00000000-0000-4000-8000-00000100%04d", i),
					Kind:        "backup",
					Stage:       "expired",
					LibraryID:   h.Library.ID,
					OwnerID:     ownerID,
					Runtime:     h.Library.RuntimeGeneration,
					CompletedAt: oldStamp,
				}); err != nil {
					return err
				}
			}
			for i := 0; i < 16; i++ {
				if err := tx.PutCopySet(domain.CopySet{
					ID:          fmt.Sprintf("00000000-0000-4000-8000-00000101%04d", i),
					Kind:        "backup",
					Stage:       "complete",
					LibraryID:   h.Library.ID,
					OwnerID:     ownerID,
					Runtime:     h.Library.RuntimeGeneration,
					CompletedAt: oldStamp,
				}); err != nil {
					return err
				}
			}
			for i := 0; i < 8; i++ {
				if err := tx.PutCopySet(domain.CopySet{
					ID:        fmt.Sprintf("00000000-0000-4000-8000-00000102%04d", i),
					Kind:      "export",
					Stage:     "expiring",
					LibraryID: h.Library.ID,
					OwnerID:   ownerID,
					Runtime:   h.Library.RuntimeGeneration,
				}); err != nil {
					return err
				}
			}
			for i := 0; i < 24; i++ {
				cs := domain.CopySet{
					ID:        fmt.Sprintf("00000000-0000-4000-8000-00000103%04d", i),
					Kind:      "backup",
					Stage:     "retiring_custody",
					LibraryID: h.Library.ID,
					OwnerID:   ownerID,
					Runtime:   h.Library.RuntimeGeneration,
				}
				switch {
				case i < 8:
					cs.Runtime = "foreign-runtime"
				case i < 16:
					cs.LibraryID = "foreign-library"
				default:
					cs.OwnerID = "foreign-owner"
				}
				if err := tx.PutCopySet(cs); err != nil {
					return err
				}
			}
			for i := 0; i < 24; i++ {
				stage := "expiring"
				if i%2 == 1 {
					stage = "retiring_custody"
				}
				if err := tx.PutCopySet(domain.CopySet{
					ID:                    fmt.Sprintf("00000000-0000-4000-8000-00000104%04d", i),
					Kind:                  "backup",
					Stage:                 stage,
					LibraryID:             h.Library.ID,
					OwnerID:               ownerID,
					Runtime:               h.Library.RuntimeGeneration,
					RetirementNextRetryAt: baseTime.Add(time.Duration(i+1) * time.Minute).Format(time.RFC3339Nano),
				}); err != nil {
					return err
				}
			}
			return nil
		})).To(Succeed())

		// 3. On populated no-due history: nonempty-now returns 0 rows, empty-now returns
		//    the first 8 same-runtime/library/owner committed rows in (retry_at, set_id) order,
		//    and ScheduleCommittedRetirements stays completely quiet while ordinary queued
		//    work on work.Dispatcher advances cleanly.
		var dueNow, dueEmpty []domain.CopySet
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			dueNow, err = tx.DueCommittedBackupRetirements(nowStr, 8)
			if err != nil {
				return err
			}
			dueEmpty, err = tx.DueCommittedBackupRetirements("", 8)
			return err
		})).To(Succeed())
		Expect(dueNow).To(BeEmpty(), "populated foreign/ineligible/future rows must return zero due committed sets")
		Expect(dueEmpty).To(HaveLen(8), "empty-now semantics must still return same-runtime committed sets up to limit")
		for i, cs := range dueEmpty {
			Expect(cs.ID).To(Equal(fmt.Sprintf("00000000-0000-4000-8000-00000104%04d", i)))
			Expect(cs.Runtime).To(Equal(h.Library.RuntimeGeneration))
			Expect(cs.LibraryID).To(Equal(h.Library.ID))
			Expect(cs.OwnerID).To(Equal(ownerID))
		}

		stubCont := &countingContinueBackupStub{}
		coordQuiet := retention.New(s, auth.New(s), stubCont, nil, clk)
		coordQuiet.PollInterval = time.Hour
		impProc := &dueTestImportProcessor{s: s, doneJob: make(chan string, 2)}
		queuedJobID, _ := service.NewID()
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			return tx.(*writeTx).exec(`INSERT INTO jobs(job_id,kind,state,attempt_generation,cancel_requested,error,scope,config_revision,permissions_revisions,revision) VALUES(?,'import','queued',1,0,'',?,?,?,1)`, queuedJobID, []byte(`{}`), rev, []byte(`{}`))
		})).To(Succeed())
		dispCtx, cancelDisp := context.WithCancel(ctx)
		dispDone := make(chan error, 1)
		dispStopped := false
		stopDisp := func() {
			if dispStopped {
				return
			}
			dispStopped = true
			cancelDisp()
			Eventually(dispDone, 5*time.Second).Should(Receive(BeNil()))
		}
		go func() {
			defer GinkgoRecover()
			disp := work.Dispatcher{Store: s, Imports: impProc, Retention: coordQuiet}
			dispDone <- disp.Run(dispCtx)
		}()
		defer stopDisp()
		Eventually(impProc.doneJob, 5*time.Second).Should(Receive(Equal(queuedJobID)), "ordinary queued work must advance cleanly alongside quiet no-due committed-retirement polling")
		stopDisp()
		Expect(stubCont.continueCalls.Load()).To(Equal(int32(0)), "no-due committed-retirement polling must stay quiet")

		// 4. Seed 9 due same-runtime/library/owner committed sets lexicographically BEHIND all
		//    104 populated non-due rows, exercising missing retry stamp, explicit blank "",
		//    past retry timestamps, exact-now boundary, RecoveryHold gating, and 9th-row discovery!
		ninthBackupJobID, _ := service.NewID()
		ninthReceiptOpID := "op-backup-ninth-receipt"
		origReceiptBytes := []byte(`{"set_id":"ffffffff-ffff-4fff-8fff-ffffffffd008","immutable":true}`)
		dueIDs := make([]string, 9)
		for i := 0; i < 9; i++ {
			dueIDs[i] = fmt.Sprintf("ffffffff-ffff-4fff-8fff-ffffffffd00%d", i)
		}
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			if err := tx.CreateJob(domain.Job{
				ID:             ninthBackupJobID,
				Kind:           "backup",
				Scope:          []byte(`{"kind":"backup"}`),
				ConfigRevision: rev,
			}); err != nil {
				return err
			}
			if err := wt.exec(`UPDATE jobs SET state='completed',finished_at=?,revision=3 WHERE job_id=?`, baseTime.Add(-2*time.Hour).Format(time.RFC3339Nano), ninthBackupJobID); err != nil {
				return err
			}
			if err := wt.exec(`INSERT INTO operation_receipts(principal_id,operation_id,request_fingerprint,original_request,normalization_context,state,original_status,result) VALUES(?,?,'fp-ninth','{}','{}','completed',200,?)`, ownerID, ninthReceiptOpID, origReceiptBytes); err != nil {
				return err
			}
			retryVals := []string{
				"", // 0: missing via omitempty -> ''
				"", // 1: explicit blank "" -> ''
				baseTime.Add(-5 * time.Minute).Format(time.RFC3339Nano),
				baseTime.Add(-4 * time.Minute).Format(time.RFC3339Nano),
				baseTime.Add(-3 * time.Minute).Format(time.RFC3339Nano),
				baseTime.Add(-2 * time.Minute).Format(time.RFC3339Nano),
				baseTime.Add(-1 * time.Minute).Format(time.RFC3339Nano),
				nowStr, // 7: exact now boundary
				nowStr, // 8: 9th due row (same exact now, higher set_id)
			}
			for i := 0; i < 9; i++ {
				stage := "expiring"
				if i%2 == 0 {
					stage = "retiring_custody"
				}
				cs := domain.CopySet{
					ID:                    dueIDs[i],
					Kind:                  "backup",
					Stage:                 stage,
					LibraryID:             h.Library.ID,
					OwnerID:               ownerID,
					Runtime:               h.Library.RuntimeGeneration,
					RetirementNextRetryAt: retryVals[i],
				}
				if i == 8 {
					cs.JobID = ninthBackupJobID
				}
				if i == 1 {
					// Insert with explicit blank "retirement_next_retry_at":"" in JSON (not omitted).
					rawMap := map[string]any{
						"ID":                       cs.ID,
						"Kind":                     cs.Kind,
						"Stage":                    cs.Stage,
						"LibraryID":                cs.LibraryID,
						"OwnerID":                  cs.OwnerID,
						"Runtime":                  cs.Runtime,
						"retirement_next_retry_at": "",
					}
					if err := wt.exec(`INSERT INTO copy_sets VALUES(?,?,?,NULL,?)`, cs.ID, cs.Kind, cs.Stage, jsonBytes(rawMap)); err != nil {
						return err
					}
					continue
				}
				// Use raw INSERT so we never touch ninthBackupJobID's terminal state/revision.
				if err := wt.exec(`INSERT INTO copy_sets VALUES(?,?,?,?,?)`, cs.ID, cs.Kind, cs.Stage, nullable(cs.JobID), jsonBytes(cs)); err != nil {
					return err
				}
			}
			return nil
		})).To(Succeed())

		// Active unreviewed RecoveryHold blocks all due committed retirements; reviewed hold allows them.
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			if err := wt.exec(`INSERT INTO recovery_holds(singleton,value) VALUES(1,?)`, jsonBytes(domain.RecoveryHold{State: "pending"})); err != nil {
				return err
			}
			heldDue, err := tx.DueCommittedBackupRetirements(nowStr, 8)
			Expect(err).NotTo(HaveOccurred())
			Expect(heldDue).To(BeEmpty(), "active unreviewed recovery hold must suppress committed due retirements")
			return wt.exec(`UPDATE recovery_holds SET value=? WHERE singleton=1`, jsonBytes(domain.RecoveryHold{State: "reviewed"}))
		})).To(Succeed())

		var batch1 []domain.CopySet
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			batch1, err = tx.DueCommittedBackupRetirements(nowStr, 8)
			return err
		})).To(Succeed())
		Expect(batch1).To(HaveLen(8))
		for i := 0; i < 8; i++ {
			Expect(batch1[i].ID).To(Equal(dueIDs[i]), "deterministic (retry_at ASC, set_id ASC) order must place missing/blank first, then oldest past retry, up to 8th")
		}

		// Transition first 8 rows (4 to expired, 4 to future retry) -> actual 9th due row is returned next!
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			for i := 0; i < 8; i++ {
				cs := batch1[i]
				prevStage := cs.Stage
				if i < 4 {
					cs.Stage = "expired"
					cs.RetirementNextRetryAt = ""
				} else {
					cs.RetirementNextRetryAt = baseTime.Add(30 * time.Minute).Format(time.RFC3339Nano)
				}
				if err := tx.SetCopySetRetirement(cs, prevStage); err != nil {
					return err
				}
			}
			return nil
		})).To(Succeed())

		var batch2 []domain.CopySet
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			batch2, err = tx.DueCommittedBackupRetirements(nowStr, 8)
			return err
		})).To(Succeed())
		Expect(batch2).To(HaveLen(1))
		Expect(batch2[0].ID).To(Equal(dueIDs[8]), "9th due committed set must be found immediately after first 8 transition")

		// Verify original terminal backup job and operation receipt bytes stayed untouched.
		ninthJobAfter, err := s.Job(ctx, ninthBackupJobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(ninthJobAfter.State).To(Equal("completed"))
		Expect(ninthJobAfter.Revision).To(Equal(int64(3)))
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var gotReceipt []byte
			Expect(tx.(*writeTx).tx.QueryRowContext(ctx, `SELECT result FROM operation_receipts WHERE principal_id=? AND operation_id=?`, ownerID, ninthReceiptOpID).Scan(&gotReceipt)).To(Succeed())
			Expect(gotReceipt).To(Equal(origReceiptBytes))
			return nil
		})).To(Succeed())

		// 5. Negative AND positive job-pin lookup via covering index object_pins_by_owner
		//    across populated unrelated pins: pinned run stays protected, unpinned run is found due
		//    and trimmed, and all active pins survive intact!
		pinnedRunID := "00000000-0000-4000-8000-000008000001"
		unpinnedRunID := "00000000-0000-4000-8000-000008000002"
		pinHash := digest([]byte("populated-pin-object"))
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			if err := tx.PutDurableObject(domain.Object{Hash: pinHash, Size: 20, State: "ready"}); err != nil {
				return err
			}
			kinds := []string{"backup", "read", "draft", "job"}
			for i := 0; i < 64; i++ {
				if err := tx.AcquirePin(domain.Pin{
					ID:      fmt.Sprintf("pop-pin-%03d", i),
					Kind:    kinds[i%len(kinds)],
					OwnerID: fmt.Sprintf("other-owner-%03d", i),
					Hash:    pinHash,
				}); err != nil {
					return err
				}
			}
			oldStamp := baseTime.Add(-4 * time.Hour).Format(time.RFC3339Nano)
			for _, runID := range []string{pinnedRunID, unpinnedRunID} {
				if err := tx.CreateRetentionRun(
					domain.Job{
						ID:             runID,
						Kind:           "lifecycle",
						Scope:          []byte(`{"lifecycle_kind":"retention_sweep"}`),
						ConfigRevision: rev,
						State:          "queued",
					},
					domain.RetentionRun{
						JobID:             runID,
						RuntimeGeneration: h.Library.RuntimeGeneration,
						ConfigRevision:    rev,
						OwnerID:           ownerID,
						TriggerKind:       "manual",
						Stage:             "complete",
						CursorJSON:        []byte(`{"stage_cursor":"s1","batch_trace":[1],"keep_key":"ok"}`),
						SummaryJSON:       []byte(`{}`),
						StartedAt:         oldStamp,
						UpdatedAt:         oldStamp,
					},
				); err != nil {
					return err
				}
				if err := wt.exec(`UPDATE jobs SET state='completed',finished_at=? WHERE job_id=?`, oldStamp, runID); err != nil {
					return err
				}
				if err := wt.exec(`UPDATE retention_runs SET active_slot=NULL,finished_at=? WHERE job_id=?`, oldStamp, runID); err != nil {
					return err
				}
			}
			return tx.AcquirePin(domain.Pin{
				ID:      "pin-protecting-retention-run",
				Kind:    "job",
				OwnerID: pinnedRunID,
				Hash:    pinHash,
			})
		})).To(Succeed())

		var probeRes domain.RetentionDueProbeResult
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			eval, err := tx.ConfirmedRetentionPolicy()
			if err != nil {
				return err
			}
			probeRes, err = tx.ProbeRetentionDueWork(baseTime, eval.Policy, domain.RetentionDueProbeCursor{CategoryIndex: 2}, 16)
			return err
		})).To(Succeed())
		Expect(probeRes.HasDue).To(BeTrue(), "unpinned aged retention_run behind pinned run must be discovered")
		Expect(probeRes.DueCategory).To(Equal("completed_job_detail"))
		Expect(probeRes.DueKey).To(Equal("detail:" + unpinnedRunID))
		Expect(probeRes.ScannedRows).To(Equal(2))

		var trimmed []string
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var err error
			trimmed, err = tx.TrimCompletedRetentionRunDetail(baseTime.Add(-time.Hour), baseTime, 16)
			return err
		})).To(Succeed())
		Expect(trimmed).To(ConsistOf(unpinnedRunID))

		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			pinnedAfter, err := tx.RetentionRun(pinnedRunID)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(pinnedAfter.CursorJSON)).To(ContainSubstring("stage_cursor"), "job-pinned run must remain untrimmed")

			unpinnedAfter, err := tx.RetentionRun(unpinnedRunID)
			Expect(err).NotTo(HaveOccurred())
			var obj map[string]any
			Expect(json.Unmarshal(unpinnedAfter.CursorJSON, &obj)).To(Succeed())
			Expect(obj).NotTo(HaveKey("stage_cursor"))
			Expect(obj).NotTo(HaveKey("batch_trace"))
			Expect(obj["keep_key"]).To(Equal("ok"))

			var pinCount int
			Expect(tx.(*writeTx).tx.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE content_hash=?`, pinHash).Scan(&pinCount)).To(Succeed())
			Expect(pinCount).To(Equal(65), "all 64 unrelated pins plus the active job pin must survive intact")
			return nil
		})).To(Succeed())

		// 6. Strict rev-29 declaration validation refuses missing new indexes on startup.
		for _, idxName := range []string{"object_pins_by_owner", "copy_sets_committed_retirement_due", "events_by_epoch_seq"} {
			snapPath := filepath.Join(GinkgoT().TempDir(), "missing-"+idxName+".sqlite")
			Expect(s.SnapshotDatabase(ctx, snapPath)).To(Succeed())
			probeDB, oErr := openCopy(snapPath)
			Expect(oErr).NotTo(HaveOccurred())
			_, dErr := probeDB.Exec(`DROP INDEX ` + idxName)
			Expect(dErr).NotTo(HaveOccurred())
			Expect((&Store{db: probeDB}).validateTables(ctx, SchemaRevision)).To(MatchError("missing retention schema declaration"), "dropping %s must fail strict rev-29 declaration validation", idxName)
			Expect(probeDB.Close()).To(Succeed())
		}

		// 7. Mixed-fraction nanosecond-precise chronological retry ordering and unsupported
		//    nonblank timestamp rejection (EE-T05-C4-R02): future +1ns is excluded at whole-second
		//    now, .1Z is included at later .100001Z, equivalent .1Z/.100Z tie by set_id, empty-now
		//    returns chronological order, and unsupported nonblank timestamps are safely excluded.
		_, wFrac := profile(GinkgoT())
		sFrac := openStore(GinkgoT(), wFrac, nil)
		_, ownerFrac := bootstrapOwnerToken(sFrac)
		hFrac, err := sFrac.Health(ctx)
		Expect(err).NotTo(HaveOccurred())

		Expect(sFrac.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			insertRaw := func(id string, retryVal any, includeKey bool) error {
				m := map[string]any{
					"ID":        id,
					"Kind":      "backup",
					"Stage":     "retiring_custody",
					"LibraryID": hFrac.Library.ID,
					"OwnerID":   ownerFrac,
					"Runtime":   hFrac.Library.RuntimeGeneration,
				}
				if includeKey {
					m["retirement_next_retry_at"] = retryVal
				}
				return wt.exec(`INSERT INTO copy_sets VALUES(?,'backup','retiring_custody',NULL,?)`, id, jsonBytes(m))
			}
			// Seed 10 invalid-shaped calendar timestamps (earlier date prefixes & earlier set_ids)
			// to prove NONE of them consume LIMIT 8 eligibility slots before valid due successors.
			badCalStamps := []string{
				"2026-02-31T12:00:00Z",
				"2026-02-31T12:00:00.5Z",
				"2026-02-29T12:00:00Z",
				"2026-02-29T12:00:00.123Z",
				"2026-04-31T00:00:00Z",
				"2026-06-31T00:00:00Z",
				"2026-09-31T00:00:00Z",
				"2026-11-23T24:00:00Z",
				"2026-11-23T12:60:00Z",
				"2026-11-23T12:00:60Z",
			}
			for i, badStamp := range badCalStamps {
				if err := insertRaw(fmt.Sprintf("0000-bad-cal-%02d", i), badStamp, true); err != nil {
					return err
				}
			}
			// Insert valid mixed-fraction & other unsupported rows in scrambled order so index ordering is genuinely proven.
			for _, row := range []struct {
				id      string
				val     any
				include bool
			}{
				{"mf-92-bad-offset", "2026-11-23T12:00:00+09:00", true},
				{"mf-91-bad-text", "not-a-timestamp", true},
				{"mf-90-now-sentinel", "now", true},
				{"mf-08-later", "2026-11-23T12:00:00.100002Z", true},
				{"mf-07-over-tenth", "2026-11-23T12:00:00.100001Z", true},
				{"mf-06-same-tenth", "2026-11-23T12:00:00.100Z", true},
				{"mf-05-exact-tenth", "2026-11-23T12:00:00.1Z", true},
				{"mf-04-nano", "2026-11-23T12:00:00.000000001Z", true},
				{"mf-03-whole", "2026-11-23T12:00:00Z", true},
				{"mf-02-no-stamp", nil, false},
				{"mf-01-blank", "", true},
			} {
				if err := insertRaw(row.id, row.val, row.include); err != nil {
					return err
				}
			}
			return nil
		})).To(Succeed())

		queryDueIDs := func(nowArg string) []string {
			GinkgoHelper()
			var sets []domain.CopySet
			Expect(sFrac.Write(ctx, func(tx app.WriteTx) error {
				var qErr error
				sets, qErr = tx.DueCommittedBackupRetirements(nowArg, 8)
				return qErr
			})).To(Succeed())
			ids := make([]string, len(sets))
			for i, cs := range sets {
				ids[i] = cs.ID
			}
			return ids
		}

		Expect(queryDueIDs("2026-11-23T12:00:00Z")).To(Equal([]string{
			"mf-01-blank",
			"mf-02-no-stamp",
			"mf-03-whole",
		}), "future 1ns fractional retry must be excluded at whole-second now")

		Expect(queryDueIDs("2026-11-23T12:00:00.000000001Z")).To(Equal([]string{
			"mf-01-blank",
			"mf-02-no-stamp",
			"mf-03-whole",
			"mf-04-nano",
		}), "exact +1ns boundary must admit nano without later fractions")

		Expect(queryDueIDs("2026-11-23T12:00:00.1Z")).To(Equal([]string{
			"mf-01-blank",
			"mf-02-no-stamp",
			"mf-03-whole",
			"mf-04-nano",
			"mf-05-exact-tenth",
			"mf-06-same-tenth",
		}), "equivalent .1Z and .100Z stamps must both admit and tie-break by set_id")

		Expect(queryDueIDs("2026-11-23T12:00:00.100001Z")).To(Equal([]string{
			"mf-01-blank",
			"mf-02-no-stamp",
			"mf-03-whole",
			"mf-04-nano",
			"mf-05-exact-tenth",
			"mf-06-same-tenth",
			"mf-07-over-tenth",
		}), ".1Z row must be included at later .100001Z while .100002Z stays excluded")

		Expect(queryDueIDs("")).To(Equal([]string{
			"mf-01-blank",
			"mf-02-no-stamp",
			"mf-03-whole",
			"mf-04-nano",
			"mf-05-exact-tenth",
			"mf-06-same-tenth",
			"mf-07-over-tenth",
			"mf-08-later",
		}), "empty-now must return chronological order and exclude unsupported nonblank timestamps")

		for _, badNow := range []string{"now", "not-a-timestamp", "2026-11-23T12:00:00+09:00", "2026-02-31T12:00:00Z"} {
			Expect(sFrac.Write(ctx, func(tx app.WriteTx) error {
				_, qErr := tx.DueCommittedBackupRetirements(badNow, 8)
				return qErr
			})).To(HaveOccurred(), "unsupported nonblank now %q must fail closed", badNow)
		}
	})

	It("T-016-07 work.Dispatcher completes automatic retention sweep end-to-end on an expired Trash document", func() {
		_, writer := profile(GinkgoT())
		s := openStore(GinkgoT(), writer, nil)

		baseTime := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := retention.NewFakeClock(baseTime)
		s.SetClock(clk)

		token, _ := bootstrapOwnerToken(s)
		cfgSvc := configuration.New(s, auth.New(s), nil)
		commitRetentionConfig(s, cfgSvc, token, map[string]any{
			"retention": map[string]any{
				"auto_purge_enabled": true,
				"trash":              "1h",
			},
		})

		docID := "00000000-0000-4000-8000-000000099901"
		verID := "00000000-0000-4000-8000-0000000a9901"
		seedTrashedDoc(s, docID, verID, baseTime.Add(-4*time.Hour))

		coord := retention.New(s, auth.New(s), nil, nil, clk)
		coord.PollInterval = 10 * time.Millisecond
		purger := &work.Purger{Store: s, Now: clk.WallNow}

		dispCtx, cancelDisp := context.WithCancel(ctx)
		dispDone := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			disp := work.Dispatcher{Store: s, Purge: purger, Retention: coord}
			dispDone <- disp.Run(dispCtx)
		}()
		defer func() {
			cancelDisp()
			Eventually(dispDone, 5*time.Second).Should(Receive(BeNil()))
		}()

		// Dispatcher must automatically admit and complete the retention sweep and purge the expired Trash doc.
		Eventually(func(g Gomega) {
			doc, err := s.Document(ctx, docID)
			g.Expect(err).NotTo(HaveOccurred())
			g.Expect(doc.Lifecycle).To(Equal("purged"))

			page, err := coord.Audit(ctx, "trash", "", "", 20)
			g.Expect(err).NotTo(HaveOccurred())
			found := false
			for _, row := range page.Items {
				if row.TargetID == docID && row.Outcome == "purged" {
					found = true
					break
				}
			}
			g.Expect(found).To(BeTrue(), "expected purged audit row for %s: %+v", docID, page.Items)
		}, 10*time.Second, 50*time.Millisecond).Should(Succeed())
	})
})
