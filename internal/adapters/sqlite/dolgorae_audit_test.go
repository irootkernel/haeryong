package sqlite

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("Dolgorae session audit transport merge (T-012-05-03, T-012-05-08)", Label("unit"), func() {
	It("keeps pre-turn gate evaluations immutable while merging post-session exit proof and purge", func() {
		old := &domain.DolgoraeSessionAudit{
			TransportID: domain.TransportDolgorae,
			DriverID:    domain.DolgoraeDriverAgy,
			SessionKind: domain.SessionKindWorkspaceWriting,
			GatesPassed: true,
			Gates:       []domain.DolgoraeGateOutcome{{Gate: domain.GateNetworkAccess, Outcome: "approved_unverified", Evidence: domain.EvidenceUnverified}},
		}
		next := *old
		next.DenialFollowUp = true
		next.ExitProof = &domain.DolgoraeExitProof{LeaderExit: true, PGIDEmpty: "empty", WorkspaceCaptureAllowed: true}
		next.Purge = &domain.DolgoraePurgeResult{Attempted: true, Confirmed: true, PurgedAt: "2026-12-24T00:00:00Z"}

		merged, ok := mergeDolgoraeAudit(old, &next)
		Expect(ok).To(BeTrue())
		Expect(merged.DenialFollowUp).To(BeTrue())
		Expect(merged.ExitProof.WorkspaceCaptureAllowed).To(BeTrue())
		Expect(merged.Purge.Confirmed).To(BeTrue())

		// Mutating pre-turn gate verdict is refused.
		tampered := *merged
		tampered.GatesPassed = false
		_, ok = mergeDolgoraeAudit(merged, &tampered)
		Expect(ok).To(BeFalse())

		// Flipping exit proof from refused to allowed is refused.
		deniedEP := *old
		deniedEP.ExitProof = &domain.DolgoraeExitProof{LeaderExit: false, PGIDEmpty: "unknown", WorkspaceCaptureAllowed: false}
		allowedEP := *old
		allowedEP.ExitProof = &domain.DolgoraeExitProof{LeaderExit: true, PGIDEmpty: "empty", WorkspaceCaptureAllowed: true}
		_, ok = mergeDolgoraeAudit(&deniedEP, &allowedEP)
		Expect(ok).To(BeFalse())
	})
})
