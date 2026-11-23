package retention

import (
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("T00905 Retention Policy, Clock & Status Units", Label("unit"), func() {
	It("T00905-U1 duration parsing keeps indefinite distinct and rejects zero or malformed values", func() {
		d, ok := ParseDuration("30s")
		Expect(ok).To(BeTrue())
		Expect(d).To(Equal(30 * time.Second))

		d, ok = ParseDuration("2w")
		Expect(ok).To(BeTrue())
		Expect(d).To(Equal(14 * 24 * time.Hour))

		for _, nonFinite := range []string{"", "indefinite", "0s", "0d", "-5m", "15y", "30"} {
			_, ok := ParseDuration(nonFinite)
			Expect(ok).To(BeFalse(), "expected %q to be non-finite/rejected", nonFinite)
		}
	})

	It("T00905-U2 FakeClock separates synchronized advance from isolated wall-clock forward and backward jumps", func() {
		start := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
		clk := NewFakeClock(start)
		Expect(clk.WallNow()).To(Equal(start))
		Expect(clk.MonoNow()).To(Equal(time.Duration(0)))

		clk.Advance(10 * time.Minute)
		Expect(clk.WallNow()).To(Equal(start.Add(10 * time.Minute)))
		Expect(clk.MonoNow()).To(Equal(10 * time.Minute))

		clk.JumpWall(-2 * time.Hour)
		Expect(clk.WallNow()).To(Equal(start.Add(10*time.Minute - 2*time.Hour)))
		Expect(clk.MonoNow()).To(Equal(10 * time.Minute))

		clk.JumpWall(3 * time.Hour)
		Expect(clk.WallNow()).To(Equal(start.Add(10*time.Minute + 1*time.Hour)))
		Expect(clk.MonoNow()).To(Equal(10 * time.Minute))

		realClk := NewRealClock()
		Expect(realClk.WallNow().Location()).To(Equal(time.UTC))
		Expect(realClk.MonoNow()).To(BeNumerically(">=", 0))
	})

	It("T00905-U3 audit cursor roundtrip rejects malformed inputs and ResetClockBaseline updates monotonic anchor", func() {
		cur := encodeAuditCursor("2026-11-23T01:02:03Z", "audit-123")
		dec, err := decodeAuditCursor(cur)
		Expect(err).NotTo(HaveOccurred())
		Expect(dec.CreatedAt).To(Equal("2026-11-23T01:02:03Z"))
		Expect(dec.AuditID).To(Equal("audit-123"))

		_, err = decodeAuditCursor("not-valid-base64!!!")
		Expect(err).To(MatchError(ErrInvalidRetention))

		start := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
		clk := NewFakeClock(start)
		coord := New(nil, nil, nil, nil, clk)
		clk.Advance(5 * time.Second)
		coord.ResetClockBaseline()
		Expect(coord.seenStart).To(BeTrue())
		Expect(coord.prevWall).To(Equal(start.Add(5 * time.Second)))
		Expect(coord.prevMono).To(Equal(5 * time.Second))
	})

	It("T00905-U4 buildStatusSummary keeps clock-paused active slot visible even after auto_purge_enabled is disabled", func() {
		eval := domain.ConfirmedRetentionEvaluation{
			ConfigRevision: 9,
			OwnerConfirmed: true,
			Authorized:     false,
			Reason:         "auto_purge_disabled",
			Policy: domain.RetentionPolicy{
				AutoPurgeEnabled:   false,
				Trash:              "7d",
				Backups:            "indefinite",
				CompletedJobDetail: "30d",
				DiagnosticData:     "14d",
			},
		}
		state := domain.RetentionState{
			ClockAnomalyPaused: true,
			ClockAnomalyReason: "wall_clock_backward",
			ClockAnomalyFromAt: "2026-11-23T05:00:00Z",
			ClockAnomalyToAt:   "2026-11-23T01:00:00Z",
			LastEvaluatedAt:    "2026-11-23T05:00:00Z",
		}
		activeRun := domain.RetentionRun{
			JobID:       "ret-job-1",
			Stage:       "paused",
			PauseReason: "clock_anomaly",
		}
		activeJob := domain.Job{
			ID:    "ret-job-1",
			State: "paused",
		}
		counts := domain.RetentionEligibilityCounts{
			BackupsPending: 1,
			BackupsUnavailable: []domain.BackupRetirementSummary{
				{SetID: "set-1", Stage: "retirement_unavailable", Disposition: "reconciliation_required", Reason: "pre_custody_target_missing"},
			},
		}
		summary := buildStatusSummary(eval, state, activeRun, activeJob, true, counts, 2)
		Expect(summary.Available).To(BeTrue())
		Expect(summary.AutoPurgeEnabled).To(BeFalse())
		Expect(summary.Paused).To(BeTrue())
		Expect(summary.Clock.Paused).To(BeTrue())
		Expect(summary.ActiveJobID).NotTo(BeNil())
		Expect(*summary.ActiveJobID).To(Equal("ret-job-1"))
		Expect(summary.ActiveJobState).NotTo(BeNil())
		Expect(*summary.ActiveJobState).To(Equal("paused"))
		Expect(summary.ActiveJobPauseReason).NotTo(BeNil())
		Expect(*summary.ActiveJobPauseReason).To(Equal("clock_anomaly"))
		Expect(summary.CommittedRetirementsPending).To(Equal(1))
		Expect(summary.RetirementUnavailableCount).To(Equal(1))
		Expect(summary.ProtectedTreesCount).To(Equal(2))
	})
})
