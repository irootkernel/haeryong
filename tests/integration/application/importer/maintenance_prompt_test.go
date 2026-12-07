package importer_test

import (
	"context"
	"encoding/json"
	"io"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type automaticPromptCapture struct {
	*generationDriver
	f      *fixture
	prompt string
}

func (d *automaticPromptCapture) Execute(c context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, ack func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	job, err := d.f.store.Job(c, a.JobID)
	Expect(err).NotTo(HaveOccurred())
	var scope domain.ProviderScope
	Expect(json.Unmarshal(job.Scope, &scope)).To(Succeed())
	Expect(scope.Invocation).NotTo(BeNil())
	Expect(scope.Invocation.PromptRef).NotTo(BeNil())
	var object domain.Object
	Expect(d.f.store.Write(c, func(tx app.WriteTx) error {
		var err error
		object, err = tx.Object(scope.Invocation.PromptRef.Hash)
		return err
	})).To(Succeed())
	Expect(d.f.store.Read(c, object, domain.Pin{Kind: "read", OwnerID: a.ID}, func(reader io.ReadSeeker) error {
		body, err := io.ReadAll(reader)
		d.prompt = string(body)
		return err
	})).To(Succeed())
	return d.generationDriver.Execute(c, a, inputs, send, ack)
}

var _ = It("T806PROMPT01 automatic draft dispatch supplies actual retained prompt bytes with real field newlines to the controlled provider", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	_, worker, finding := findingGenerationFixture(f, "draft", "new_version_proposal")
	Expect(worker.Process(ctx, finding.JobID)).To(Succeed())
	var links []domain.GenerationLink
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		links, err = tx.GenerationLinks(finding.JobID, "", 256)
		return err
	})).To(Succeed())
	Expect(links).To(HaveLen(1))
	Expect(links[0].AdmissionKind).To(Equal("scan_policy"))
	driver := &automaticPromptCapture{generationDriver: &generationDriver{data: generationArchive()}, f: f}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(provider.Process(ctx, links[0].JobID)).To(Succeed())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	Expect(driver.prompt).To(ContainSubstring(string(finding.Proposal) + "\nReason: " + finding.Rationale + "\nLimitations: " + finding.Uncertainty))
	Expect(driver.prompt).NotTo(ContainSubstring("\\nReason:"))
	draft, err := f.core.Draft(ctx, f.token, links[0].DraftID)
	Expect(err).NotTo(HaveOccurred())
	Expect(draft.State).To(Equal("ready"))
})
