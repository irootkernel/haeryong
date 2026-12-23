package sqlite

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite scoped credential decode helpers", Label("unit"), func() {
	It("decodeCredentialScope roundtrips hidden MutationProjectID", func() {
		var decoded domain.ScopedCredential
		Expect(decodeCredentialScope([]byte(`{"kind":"workflow","project_ids":["p1"],"mutation_project_id":"p1"}`), &decoded)).To(Succeed())
		Expect(decoded.Scope.Kind).To(Equal("workflow"))
		Expect(decoded.MutationProjectID).To(Equal("p1"))
	})
})
