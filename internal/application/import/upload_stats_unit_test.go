package importer_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

func sha256HexUnit(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

var _ = It("TestUploadStatsDecoratesServiceViewsAndPaginatesPins", Label("unit"), func() {
	t := GinkgoT()
	f := newPureImportFixture(t)
	content := "shared bytes"
	upload := f.sealed(t, nil, content)
	hash := sha256HexUnit(content)

	for batch := 0; batch < 5; batch++ {
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			for i := 0; i < 15; i++ {
				kind := []string{"backup", "job", "future-owner"}[i%3]
				if e := tx.AcquirePin(domain.Pin{ID: key(t), Kind: kind, OwnerID: key(t), Hash: hash}); e != nil {
					return e
				}
			}
			return nil
		})).To(Succeed())
	}

	view, err := f.core.Upload(ctx, f.token, upload)
	Expect(err).NotTo(HaveOccurred())
	Expect(view.StagingBytes).To(Equal("12"), fmt.Sprint(view))
	Expect(view.PinSummary).To(Equal(map[string]int{"staging": 26, "adopted": 0, "active_work": 25, "recovery": 25}), fmt.Sprint(view))

	listed, err := f.core.Uploads(ctx, f.token, importer.UploadQuery{})
	Expect(err).NotTo(HaveOccurred())
	Expect(listed.Items).To(HaveLen(1))
	Expect(listed.Items[0].StagingBytes).To(Equal(view.StagingBytes))
	Expect(listed.Items[0].PinSummary).To(Equal(view.PinSummary))

	cursor := ""
	seen := map[string]struct{}{}
	total := 0
	for {
		page, err := f.core.Pins(ctx, f.token, upload, cursor)
		Expect(err).NotTo(HaveOccurred())
		for _, pin := range page.Items {
			Expect(seen).NotTo(HaveKey(pin.ID))
			seen[pin.ID] = struct{}{}
			Expect(pin.Hash).To(Equal(hash))
			total++
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	Expect(total).To(Equal(view.PinSummary["staging"] + view.PinSummary["adopted"] + view.PinSummary["active_work"] + view.PinSummary["recovery"]))
})
