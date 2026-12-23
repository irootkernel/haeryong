package aiworkflows_test

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/application/generation"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/skills"
)

//go:embed testdata/use-haeryong-1.0.0.txt
var historicalV100Guidance []byte

func generationScope(w *world, job string) domain.ProviderScope {
	j, e := w.store.Job(w.ctx, job)
	Expect(e).NotTo(HaveOccurred())
	var scope domain.ProviderScope
	Expect(json.Unmarshal(j.Scope, &scope)).To(Succeed())
	Expect(scope.Invocation).NotTo(BeNil())
	Expect(scope.Invocation.Generation).NotTo(BeNil())
	return scope
}

var _ = It("T011SK01 an actually admitted 1.0.0 job keeps exact native guidance after package upgrade and completes saved bytes without Execute", Label("integration"), func() {
	// Exact original repository-owned v1.0.0 bytes, embedded solely as historical
	// test input without runtime OS disk reads.
	oldSum := sha256.Sum256(historicalV100Guidance)
	oldSHA := hex.EncodeToString(oldSum[:])
	Expect(oldSHA).To(Equal("8f2bb2069b74f81815e3795328a47f09fe54530a4d91326d9fe149d154356092"))
	oldPath := "/mem/owned-skills/" + oldSHA + "/use-haeryong/SKILL.md"
	old := domain.GenerationInvocation{SkillPath: oldPath, SkillSHA: oldSHA, SkillVersion: "1.0.0"}

	w := freshWorldWithSkill(&old)
	project := w.project("historical guidance")
	request := generation.Request{ContextRefs: contextrefs.Refs{"aq:gaori:run:skill-upgrade"}, ProjectID: project, DocumentPresent: true, Intent: "publish", Prompt: "Retain this ordinary full directory without inventing source evidence.", ProviderID: "codex"}
	key := id()
	accepted, e := w.generation.Start(w.ctx, w.owner, key, request)
	Expect(e).NotTo(HaveOccurred())
	Expect(accepted.Status).To(Equal(202))
	job := field(accepted, "job_id")
	before := generationScope(w, job)
	Expect(*before.Invocation.Generation).To(Equal(domain.GenerationInvocation{SkillPath: oldPath, SkillSHA: oldSHA, SkillVersion: "1.0.0", Intent: "publish"}))
	// ContextRefs must never leak into the provider scope payload.
	jRaw, e := w.store.Job(w.ctx, job)
	Expect(e).NotTo(HaveOccurred())
	Expect(string(jRaw.Scope)).NotTo(ContainSubstring("aq:gaori:run:skill-upgrade"))

	driver := &controlledDriver{
		store:  w.store,
		output: ordinaryArchive(),
		transport: func(a domain.ProviderAttempt) *domain.ProviderTransport {
			sc := generationScope(w, a.JobID)
			Expect(sc.Invocation.Generation.SkillVersion).To(Equal("1.0.0"))
			Expect(sc.Invocation.Generation.SkillSHA).To(Equal(oldSHA))
			Expect(sc.Invocation.Generation.DocumentPurpose).To(BeEmpty())
			binarySHA := codex.Declaration().BinarySHA
			if binarySHA == "" {
				binarySHA = strings.Repeat("a", 64)
			}
			return &domain.ProviderTransport{
				Provider:    codex.ProviderID,
				Version:     codex.Version,
				BinarySHA:   binarySHA,
				PreparedAt:  "2026-12-23T00:00:00Z",
				AuthMode:    "chatgpt",
				Approval:    "never",
				LocalClosed: true,
				Generation: &domain.GenerationTransport{
					SkillVersion:           sc.Invocation.Generation.SkillVersion,
					SkillSHA:               sc.Invocation.Generation.SkillSHA,
					AdmittedSkillPath:      sc.Invocation.Generation.SkillPath,
					NativeSkillPath:        "/mem/native/" + a.ID + "/.agents/skills/use-haeryong/SKILL.md",
					SkillDiscovered:        true,
					SkillInputAcknowledged: true,
				},
			}
		},
	}
	first := w.coordinator(driver)
	preparationFailure := errors.New("controlled saved-result interruption before importer preparation")
	first.Prepare = func(context.Context, domain.ProviderAttempt) error { return preparationFailure }
	Expect(first.Process(w.ctx, job)).To(MatchError(preparationFailure))
	Expect(errors.Is(first.StopProviders(), preparationFailure)).To(BeTrue())
	saved := attempt(w, job)
	Expect(saved.State).To(Equal("result_saved"))
	Expect(saved.ResultHash).NotTo(BeEmpty())
	Expect(saved.Transport).NotTo(BeNil())
	Expect(saved.Transport.Generation).NotTo(BeNil())
	native := *saved.Transport.Generation
	Expect(native.SkillVersion).To(Equal(old.SkillVersion))
	Expect(native.SkillSHA).To(Equal(old.SkillSHA))
	Expect(native.AdmittedSkillPath).To(Equal(oldPath))
	Expect(native.NativeSkillPath).NotTo(Equal(oldPath))
	Expect(native.SkillDiscovered).To(BeTrue())
	Expect(native.SkillInputAcknowledged).To(BeTrue())
	Expect(saved.Transport.LocalClosed).To(BeTrue())
	Expect(saved.Transport.Disclosure).To(BeEmpty())
	_, inputs := typedAttemptSnapshot(w, job)
	Expect(inputs[saved.ID]).To(BeEmpty())

	w.reopen() // Upgrade to current embedded owned skill and normal reopen.
	current, e := skills.Owned()
	Expect(e).NotTo(HaveOccurred())
	Expect(current.Version).To(Equal("1.4.1"))
	Expect(current.SHA256).NotTo(Equal(oldSHA))
	Expect(w.generation.Skill.SkillSHA).To(Equal(current.SHA256))
	Expect(w.generation.Skill.SkillPath).NotTo(Equal(oldPath))
	replayed, e := w.generation.Start(w.ctx, w.owner, key, request)
	Expect(e).NotTo(HaveOccurred())
	Expect(replayed).To(Equal(accepted))
	Expect(generationScope(w, job)).To(Equal(before))

	w.resume(job, "continue")
	continuation := w.coordinator(nil) // Any repeated Execute cannot succeed.
	Expect(continuation.Process(w.ctx, job)).To(Succeed())
	Expect(continuation.StopProviders()).To(Succeed())
	final := attempt(w, job)
	Expect(final.ID).To(Equal(saved.ID))
	Expect(final.ResultHash).To(Equal(saved.ResultHash))
	Expect(*final.Transport.Generation).To(Equal(native))
	version := completedVersion(w, job)
	Expect(version.DocumentPurpose).To(BeEmpty())
	assertDirectory(w, version.ID)
	Expect(driver.entries.Load()).To(Equal(int32(1)))

	purpose := "plan"
	fresh := request
	fresh.DocumentPurpose = &purpose
	newAccepted, e := w.generation.Start(w.ctx, w.owner, id(), fresh)
	Expect(e).NotTo(HaveOccurred())
	newJob := field(newAccepted, "job_id")
	Expect(newJob).NotTo(Equal(job))
	newScope := generationScope(w, newJob)
	Expect(newScope.Invocation.Generation.SkillSHA).To(Equal(current.SHA256))
	Expect(newScope.Invocation.Generation.SkillVersion).To(Equal(current.Version))
	Expect(newScope.Invocation.Generation.SkillPath).To(Equal(w.generation.Skill.SkillPath))
	Expect(newScope.Invocation.Generation.DocumentPurpose).To(Equal("plan"))
	Expect(attempt(w, job).Transport.Generation.SkillSHA).To(Equal(oldSHA))
	Expect(driver.entries.Load()).To(Equal(int32(1)))
	AddReportEntry("in-memory owned-guidance upgrade", map[string]any{"old_skill_version": old.SkillVersion, "old_skill_sha256": oldSHA, "new_skill_version": current.Version, "new_skill_sha256": current.SHA256, "saved_result_sha256": saved.ResultHash, "original_execute_count": 1, "continuation_execute_count": 0, "new_admission_execute_count": 0})
})
