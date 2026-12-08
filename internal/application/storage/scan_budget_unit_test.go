package storage_test

import (
	"context"
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("Scan stop intent and finding auto-draft fence contracts", Label("unit"), func() {
	It("PutScanStopIntent preserves first effective stop cause and rejects invalid reasons or corrupt payloads", func() {
		ctx := context.Background()
		store := storagetest.New()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(app.PutScanStopIntent(tx, "", domain.ScanStopIntent{Reason: "cancelled"})).To(MatchError(domain.ErrInvalidTarget))
			Expect(app.PutScanStopIntent(tx, "scan-1", domain.ScanStopIntent{Reason: "bogus"})).To(MatchError(domain.ErrInvalidTarget))

			first := domain.ScanStopIntent{
				Reason:          "authority_revoked",
				TriggeredAt:     "2026-12-08T00:00:00Z",
				ConfigRevision:  7,
				OwnerGeneration: 3,
				Phase:           "draining",
			}
			Expect(app.PutScanStopIntent(tx, "scan-1", first)).To(Succeed())
			Expect(app.HasScanStopIntent(tx, "scan-1")).To(BeTrue())

			// Subsequent update with a different reason/timestamp preserves the original cutoff identity.
			second := domain.ScanStopIntent{
				Reason:          "cancelled",
				TriggeredAt:     "2026-12-08T01:00:00Z",
				ConfigRevision:  99,
				OwnerGeneration: 88,
				Phase:           "complete",
			}
			Expect(app.PutScanStopIntent(tx, "scan-1", second)).To(Succeed())

			got, ok, err := app.ScanStopIntent(tx, "scan-1")
			Expect(err).NotTo(HaveOccurred())
			Expect(ok).To(BeTrue())
			Expect(got.Reason).To(Equal("authority_revoked"))
			Expect(got.TriggeredAt).To(Equal("2026-12-08T00:00:00Z"))
			Expect(got.ConfigRevision).To(Equal(int64(7)))
			Expect(got.OwnerGeneration).To(Equal(int64(3)))
			Expect(got.Phase).To(Equal("complete"))

			// Malformed stored payload fails closed with ErrContentIntegrity.
			_, err = tx.MutateResource(domain.Resource{
				Kind:  app.ScanStopIntentResourceKind,
				ID:    "scan-corrupt",
				Value: json.RawMessage(`{"reason":"unknown_cause"}`),
			}, 0, "resource.updated")
			Expect(err).NotTo(HaveOccurred())
			_, ok, err = app.ScanStopIntent(tx, "scan-corrupt")
			Expect(ok).To(BeTrue())
			Expect(err).To(MatchError(domain.ErrContentIntegrity))
			Expect(app.HasScanStopIntent(tx, "scan-corrupt")).To(BeFalse())
			return nil
		})).To(Succeed())
	})

	It("FenceFindingAutoDraft durably fences pending findings idempotently and rejects empty IDs", func() {
		ctx := context.Background()
		store := storagetest.New()

		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(app.FenceFindingAutoDraft(tx, "  ", "narrowed", 2)).To(MatchError(domain.ErrInvalidTarget))

			f := domain.Finding{ID: "finding-1", Reason: "open"}
			fenced, err := app.IsFindingAutoDraftFenced(tx, f)
			Expect(err).NotTo(HaveOccurred())
			Expect(fenced).To(BeFalse())

			Expect(app.FenceFindingAutoDraft(tx, "finding-1", "", 5)).To(Succeed())
			// Idempotent repeat does not error or conflict.
			Expect(app.FenceFindingAutoDraft(tx, "finding-1", "other", 6)).To(Succeed())

			fenced, err = app.IsFindingAutoDraftFenced(tx, f)
			Expect(err).NotTo(HaveOccurred())
			Expect(fenced).To(BeTrue())

			// Inline policy_narrowed reason also reports fenced without needing a resource row.
			fencedInline, err := app.IsFindingAutoDraftFenced(tx, domain.Finding{ID: "finding-2", Reason: "policy_narrowed"})
			Expect(err).NotTo(HaveOccurred())
			Expect(fencedInline).To(BeTrue())
			return nil
		})).To(Succeed())
	})
})
