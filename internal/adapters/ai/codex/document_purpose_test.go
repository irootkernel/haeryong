package codex

import (
	"encoding/json"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("T011ID01 semantic generation identity includes purpose and excludes runtime skill path", Label("unit"), func() {
	target := json.RawMessage(`{"project_id":"p","document_id":null,"intent":"draft"}`)
	invocation := domain.ProviderInvocation{Prompt: "same question", Generation: &domain.GenerationInvocation{Intent: "draft", SkillPath: "/private/first/SKILL.md", SkillSHA: "same-immutable-guidance", SkillVersion: "1.0.0", DocumentPurpose: "plan"}}
	original, err := SemanticRequestSHA("owner", target, invocation, nil)
	Expect(err).NotTo(HaveOccurred())
	invocation.Generation.SkillPath = "/private/second/SKILL.md"
	same, err := SemanticRequestSHA("owner", target, invocation, nil)
	Expect(err).NotTo(HaveOccurred())
	Expect(same).To(Equal(original))
	invocation.Generation.DocumentPurpose = "result_report"
	changed, err := SemanticRequestSHA("owner", target, invocation, nil)
	Expect(err).NotTo(HaveOccurred())
	Expect(changed).NotTo(Equal(original))
})
