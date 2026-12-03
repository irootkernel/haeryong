package sqlite

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/auth"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("T-014-05-05 masks refs from hidden-target jobs on direct read, filter and receipt replay", Label("persistence"), func() {
	s, core, _, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), core, "context ref receipt")
	a, err := providerEmptyJob(s)
	Expect(err).NotTo(HaveOccurred())
	doc := id(GinkgoT())
	refs := contextrefs.Refs{"aq:haeryong:document:" + doc}
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		lib, err := tx.Library()
		Expect(err).NotTo(HaveOccurred())
		Expect(tx.CreateDocument(domain.Document{ID: doc, ProjectID: lib.UnfiledProjectID, Title: "private"})).To(Succeed())
		var scope domain.ProviderScope
		j, err := tx.Job(a.JobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(json.Unmarshal(j.Scope, &scope)).To(Succeed())
		scope.Target = jsonBytes(map[string]string{"project_id": lib.UnfiledProjectID, "document_id": doc})
		return tx.(*writeTx).exec("UPDATE jobs SET scope=?,context_refs=? WHERE job_id=?", jsonBytes(scope), string(jsonBytes(refs)), a.JobID)
	})).To(Succeed())
	a, err = providerPrepareEmpty(s, a)
	Expect(err).NotTo(HaveOccurred())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		Expect(tx.DispatchProviderAttempt(a.ID)).To(Succeed())
		Expect(tx.ObserveProviderAttempt(a.ID, "outcome_unknown", "request", "session", "transport_unknown")).To(Succeed())
		return tx.PauseProviderJob(a.JobID, "outcome_unknown")
	})).To(Succeed())
	before, err := core.Job(ctx, owner.Token, a.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(before.ContextRefs).To(Equal(refs))
	without := before
	without.ContextRefs = nil
	etag := auth.JobETag(before)
	Expect(auth.JobETag(without)).To(Equal(etag))
	key := id(GinkgoT())
	request := auth.ResumeJobRequest{Decision: "reconcile_only", ExpectedGeneration: before.AttemptGeneration}
	resumed, err := core.ResumeJob(ctx, owner.Token, a.JobID, key, etag, request)
	Expect(err).NotTo(HaveOccurred())
	Expect(string(resumed.Body)).To(ContainSubstring(refs[0]))
	Expect(s.Write(ctx, func(tx app.WriteTx) error { return tx.TestTrashDocument(doc) })).To(Succeed())
	hidden, err := core.Job(ctx, owner.Token, a.JobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(hidden.ContextRefs).To(Equal(contextrefs.Refs{}))
	matching, err := core.Jobs(ctx, owner.Token, refs[0])
	Expect(err).NotTo(HaveOccurred())
	Expect(matching).To(BeEmpty())
	replay, err := core.ResumeJob(ctx, owner.Token, a.JobID, key, etag, request)
	Expect(err).NotTo(HaveOccurred())
	Expect(replay.Headers["ETag"]).To(Equal(resumed.Headers["ETag"]))
	Expect(string(replay.Body)).To(ContainSubstring(`"context_refs":[]`))
	Expect(string(replay.Body)).NotTo(ContainSubstring(refs[0]))
	receipt, err := core.Operation(ctx, owner.Token, key)
	Expect(err).NotTo(HaveOccurred())
	Expect(receipt.Response.Body).To(Equal(replay.Body))
})
