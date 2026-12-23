package sqlite

import (
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("sqlite provider transport pure helpers", Label("unit"), func() {
	It("enforces generation and question transport monotonic merge, conflict detection, and object extraction", func() {
		sha1 := strings.Repeat("a", 64)
		sha2 := strings.Repeat("b", 64)
		prompt := &domain.ProviderText{Hash: sha1, Size: 12}

		base := &domain.GenerationTransport{
			Format:          "directory_zip",
			SkillSHA:        sha1,
			SkillVersion:    "v1",
			SkillDiscovered: true,
			Prompt:          prompt,
			References:      []domain.GenerationReference{{ObjectHash: sha2, Size: 34}},
		}
		next := *base
		next.SkillInputAcknowledged = true
		next.PublicFinalSHA = sha2
		next.PublicFinalSize = 99
		next.CapturedAt = "2026-12-08T00:00:00Z"

		merged, conflict := mergeGenerationTransport(base, &next)
		Expect(conflict).To(BeFalse())
		Expect(merged.SkillInputAcknowledged).To(BeTrue())
		Expect(merged.PublicFinalSHA).To(Equal(sha2))
		Expect(merged.CapturedAt).To(Equal("2026-12-08T00:00:00Z"))

		divergent := *merged
		divergent.PublicFinalSHA = sha1
		_, conflict = mergeGenerationTransport(merged, &divergent)
		Expect(conflict).To(BeTrue())

		objs := generationTransportObjects(base)
		Expect(objs).To(Equal([]domain.ProviderText{
			{Hash: sha1, Size: 12},
			{Hash: sha2, Size: 34},
		}))
		Expect(generationTransportObjects(nil)).To(BeEmpty())

		qOld := &domain.QuestionTransport{QuestionID: "q1", SourceMode: "explanation_only", PromptInputAcknowledged: true}
		qAdvance := &domain.QuestionTransport{QuestionID: "q1", SourceMode: "explanation_only", PromptInputAcknowledged: true, ExplanationInputAcknowledged: true}
		qRegress := &domain.QuestionTransport{QuestionID: "q1", SourceMode: "explanation_only", PromptInputAcknowledged: false}
		qDrifted := &domain.QuestionTransport{QuestionID: "q2", SourceMode: "explanation_only", PromptInputAcknowledged: true}

		Expect(questionTransportAdvance(nil, nil)).To(BeTrue())
		Expect(questionTransportAdvance(qOld, nil)).To(BeFalse())
		Expect(questionTransportAdvance(qOld, qAdvance)).To(BeTrue())
		Expect(questionTransportAdvance(qOld, qRegress)).To(BeFalse())
		Expect(questionTransportAdvance(qOld, qDrifted)).To(BeFalse())

		Expect(terminal("completed")).To(BeTrue())
		Expect(terminal("failed")).To(BeTrue())
		Expect(terminal("cancelled")).To(BeTrue())
		Expect(terminal("queued")).To(BeFalse())
		Expect(terminal("running")).To(BeFalse())
	})
})
