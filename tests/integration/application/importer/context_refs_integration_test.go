package importer_test

import (
	"encoding/json"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

var _ = It("T-014-05-01/02/07 import refs survive same-key concurrency, restart and explicit-version dedup with exact current filters", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	f.imported(t, f.sealed(t, nil, "<html>earlier</html>"), key(t))
	input := importer.ImportRequest{
		DocumentPresent: true, VersionID: key(t), UploadID: f.sealed(t, nil, "<html>exact</html>"),
		ContextRefs: contextrefs.Refs{"aq:gaori:run:second", "aq:gul:session:first"},
	}
	op := key(t)
	ctxWithHeader := contextrefs.WithHeader(ctx, contextrefs.Refs{input.ContextRefs[0], "aq:gul:session:header"})
	accepted, err := f.core.Import(ctxWithHeader, f.token, op, input)
	Expect(err).NotTo(HaveOccurred())
	refs := contextrefs.Refs{input.ContextRefs[0], input.ContextRefs[1], "aq:gul:session:header"}

	var batch sync.WaitGroup
	for _, other := range []contextrefs.Refs{nil, {"aq:gul:session:replay"}} {
		batch.Go(func() {
			defer GinkgoRecover()
			changed := input
			changed.ContextRefs = other
			replay, err := f.core.Import(ctx, f.token, op, changed)
			Expect(err).NotTo(HaveOccurred())
			Expect(replay.Body).To(Equal(accepted.Body))
		})
	}
	batch.Wait()

	jobID := decoded(t, accepted)["job_id"]
	Expect(f.core.Process(ctx, jobID)).To(Succeed())
	job, err := f.auth.Job(ctx, f.token, jobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(job.ContextRefs).To(Equal(refs))
	var result struct {
		Document string `json:"document_id"`
	}
	Expect(json.Unmarshal(job.Result, &result)).To(Succeed())
	snapshot, err := f.store.Version(ctx, input.VersionID)
	Expect(err).NotTo(HaveOccurred())
	Expect(snapshot.ContextRefs).To(Equal(refs))

	f.reopen(t)
	after, err := f.store.Version(ctx, input.VersionID)
	Expect(err).NotTo(HaveOccurred())
	Expect(after).To(Equal(snapshot))

	input.ContextRefs = nil
	replayed, err := f.core.Import(ctx, f.token, op, input)
	Expect(err).NotTo(HaveOccurred())
	Expect(replayed.Body).To(Equal(accepted.Body))

	version := input.VersionID
	input.UploadID = f.sealed(t, &result.Document, "<html>exact</html>")
	input.DocumentID, input.BaseVersionID = &result.Document, &version
	input.BasePresent = true
	dedup, err := f.core.Import(ctx, f.token, key(t), input)
	Expect(err).NotTo(HaveOccurred())
	Expect(dedup.Status).To(Equal(200))
	var hit struct {
		Version string           `json:"version_id"`
		Refs    contextrefs.Refs `json:"context_refs"`
	}
	Expect(json.Unmarshal(dedup.Body, &hit)).To(Succeed())
	Expect(hit.Version).To(Equal(version))
	Expect(hit.Refs).To(Equal(refs))

	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		saved, err := tx.ImportIntent(jobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(saved.ContextRefs).To(Equal(refs))
		Expect(string(saved.Normalization)).NotTo(ContainSubstring(refs[0]))
		return nil
	})).To(Succeed())

	later := importer.ImportRequest{
		DocumentPresent: true, UploadID: f.sealed(t, nil, "<html>later</html>"),
		ContextRefs: contextrefs.Refs{refs[1]},
	}
	laterResponse, err := f.core.Import(ctx, f.token, key(t), later)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(t, laterResponse)["job_id"])).To(Succeed())

	q := query.New(f.store, f.auth, f.store)
	page, err := q.Documents(ctx, f.token, query.Options{ContextRef: refs[1], Limit: 1, Revisit: "false"})
	Expect(err).NotTo(HaveOccurred())
	Expect(page.Items).To(HaveLen(1))
	Expect(page.Items[0].ID).To(Equal(result.Document))
	Expect(page.Items[0].ContextRefs).To(Equal(refs))
	Expect(page.NextCursor).NotTo(BeNil())
	next, err := q.Documents(ctx, f.token, query.Options{ContextRef: refs[1], Limit: 1, Revisit: "false", Cursor: *page.NextCursor})
	Expect(err).NotTo(HaveOccurred())
	Expect(next.Items).To(HaveLen(1))
	Expect(next.Items[0].ID).NotTo(Equal(result.Document))
	_, err = q.Documents(ctx, f.token, query.Options{ContextRef: refs[2], Limit: 1, Revisit: "false", Cursor: *page.NextCursor})
	Expect(err).To(HaveOccurred())
	near, err := q.Documents(ctx, f.token, query.Options{ContextRef: refs[1] + "x", Limit: 1})
	Expect(err).NotTo(HaveOccurred())
	Expect(near.Items).To(BeEmpty())

	jobs, err := f.auth.Jobs(ctx, f.token, refs[2])
	Expect(err).NotTo(HaveOccurred())
	Expect(jobs).To(HaveLen(1))
	Expect(jobs[0].ID).To(Equal(jobID))
	_, err = f.core.Import(ctx, f.token, key(t), importer.ImportRequest{ContextRefs: contextrefs.Refs{"bad"}})
	Expect(err).To(HaveOccurred())
})

var _ = It("T-014-05-05 deduplicated import receipts hide refs from a workflow without exact version read", Label("integration"), func() {
	t := GinkgoT()
	f := newFixture(t)
	content := "<html>private attribution</html>"
	version := key(t)
	input := importer.ImportRequest{
		UploadID: f.sealed(t, nil, content), DocumentPresent: true, VersionID: version,
		ContextRefs: contextrefs.Refs{"aq:gul:session:private"},
	}
	accepted, err := f.core.Import(ctx, f.token, key(t), input)
	Expect(err).NotTo(HaveOccurred())
	jobID := decoded(t, accepted)["job_id"]
	Expect(f.core.Process(ctx, jobID)).To(Succeed())
	v, err := f.store.Version(ctx, version)
	Expect(err).NotTo(HaveOccurred())

	owner := f.token
	token, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	scope := domain.CredentialScope{Kind: "workflow", Actions: []string{"import.publish"}, ProjectIDs: []string{f.project}}
	principal, binding, credential := key(t), key(t), key(t)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		l, err := tx.Library()
		if err != nil {
			return err
		}
		p, err := tx.Scope(f.project)
		if err != nil {
			return err
		}
		if err = tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: principal, BindingID: binding, Active: true, Scope: scope}); err != nil {
			return err
		}
		if err = tx.PutWorkflowSelection(domain.WorkflowSelection{BindingID: binding, PrincipalID: principal, ProjectID: f.project}, 0); err != nil {
			return err
		}
		return tx.PutScopedCredential(domain.ScopedCredential{
			ID: credential, PrincipalID: principal, TokenHash: sec.Verifier("workflow", token),
			AuthEpoch: l.AuthEpoch, Scope: scope, MutationProjectID: f.project,
			Permissions:    map[string]int64{f.project: p.Project.PermissionsRevision},
			ConfigRevision: p.ConfigRevision, CreatedAt: time.Now().UTC().Truncate(time.Millisecond),
		})
	})).To(Succeed())

	f.token = token
	input.UploadID = f.sealed(t, &v.DocumentID, content)
	f.token = owner
	input.DocumentID, input.BaseVersionID, input.BasePresent = &v.DocumentID, &version, true
	op := key(t)
	for range 2 {
		got, err := f.core.Import(ctx, token, op, input)
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Status).To(Equal(200))
		Expect(string(got.Body)).To(ContainSubstring(`"context_refs":[]`))
		Expect(string(got.Body)).NotTo(ContainSubstring(input.ContextRefs[0]))
	}
	stored, err := f.store.Receipt(ctx, domain.OperationKey{PrincipalID: principal, OperationID: op})
	Expect(err).NotTo(HaveOccurred())
	Expect(string(stored.Response.Body)).To(ContainSubstring(`"context_refs":[]`))
	visible, err := f.auth.Operation(ctx, token, op)
	Expect(err).NotTo(HaveOccurred())
	Expect(visible.Response).To(Equal(stored.Response))
})
