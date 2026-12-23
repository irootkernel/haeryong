package sqlite

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite context, reference, and transport pure helpers", Label("unit"), func() {
	It("encodes firstContextRef, visibleVersionArgs, referenceLimit, and transportOwnedObjects", func() {
		Expect(firstContextRef(nil)).To(Equal(""))
		Expect(firstContextRef([]string{"ref:a", "ref:b"})).To(Equal("ref:a"))
		args := visibleVersionArgs(domain.CredentialScope{Kind: "workflow", Actions: []string{"version.read"}, ProjectIDs: []string{"p1"}, VersionIDs: []string{"v1"}})
		Expect(args).To(Equal([]any{false, true, `["p1"]`, `["v1"]`}))

		Expect(referenceLimit(0)).To(Equal(64))
		Expect(referenceLimit(65)).To(Equal(64))
		Expect(referenceLimit(10)).To(Equal(10))

		sha1 := strings.Repeat("1", 64)
		sha2 := strings.Repeat("2", 64)
		sha3 := strings.Repeat("3", 64)
		objs := transportOwnedObjects(&domain.ProviderTransport{
			Question: &domain.QuestionTransport{
				Text:        domain.ProviderText{Hash: sha1, Size: 5},
				Explanation: domain.GenerationReference{ObjectHash: sha2, Size: 10},
				Context:     &domain.QuestionContext{Hash: sha3, Size: 15},
			},
		})
		Expect(objs).To(Equal([]domain.ProviderText{
			{Hash: sha1, Size: 5},
			{Hash: sha2, Size: 10},
			{Hash: sha3, Size: 15},
		}))
		Expect(transportOwnedObjects(nil)).To(BeNil())
	})
})
