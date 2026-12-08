package importer

import (
	"bufio"
	"context"
	"errors"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("document.purpose import metadata parsing", Label("unit"), func() {
	It("accepts all five canonical purposes and omitted purpose and rejects invalid purpose values with PACKAGE_INVALID", func() {
		svc := &Service{}
		ctx := context.Background()

		for _, purpose := range []string{"plan", "result_report", "decision_request", "investigation", "explanation"} {
			var version domain.Version
			raw := `{"document":{"purpose":"` + purpose + `"}}`
			err := svc.parseMetadata(ctx, bufio.NewReader(strings.NewReader(raw)), domain.ImportIntent{}, &version, nil)
			Expect(err).NotTo(HaveOccurred(), purpose)
			Expect(version.DocumentPurpose).To(Equal(purpose))
		}

		var omitted domain.Version
		Expect(svc.parseMetadata(ctx, bufio.NewReader(strings.NewReader(`{"document":{"title":"Unclassified"}}`)), domain.ImportIntent{}, &omitted, nil)).To(Succeed())
		Expect(omitted.DocumentPurpose).To(BeEmpty())

		for _, invalid := range []string{
			`{"document":{"purpose":"not_a_purpose"}}`,
			`{"document":{"purpose":""}}`,
			`{"document":{"purpose":"PLAN"}}`,
			`{"document":{"purpose":null}}`,
			`{"document":{"purpose":42}}`,
		} {
			var version domain.Version
			err := svc.parseMetadata(ctx, bufio.NewReader(strings.NewReader(invalid)), domain.ImportIntent{}, &version, nil)
			Expect(errors.Is(err, ErrPackageInvalid)).To(BeTrue(), invalid)
			var metaErr *MetadataError
			Expect(errors.As(err, &metaErr)).To(BeTrue(), invalid)
			Expect(metaErr.Pointer).To(Equal("/document/purpose"), invalid)
		}
	})
})
