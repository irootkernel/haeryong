package sqlite

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite metadata scope helpers", Label("unit"), func() {
	It("encodes scopeValues deterministically", func() {
		owner, read, projs, vers := scopeValues(domain.CredentialScope{
			Kind:       "workflow",
			Actions:    []string{"project.read", "version.read"},
			ProjectIDs: []string{"p1"},
			VersionIDs: []string{"v1"},
		})
		Expect(owner).To(BeFalse())
		Expect(read).To(BeTrue())
		Expect(projs).To(Equal(`["p1"]`))
		Expect(vers).To(Equal(`["v1"]`))
	})
})
