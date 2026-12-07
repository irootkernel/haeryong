package query_test

import (
	"bytes"
	"encoding/json"
	"io"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

func noteBody(page *string, region *string, text string) []byte {
	return encodedNote(map[string]any{"page_path": page, "region_id": region, "page_query": "q=+%2F", "page_fragment": "part", "body": text, "body_ref": nil, "selected_text": "fallback", "context": map[string]any{"scenario": "original"}, "context_ref": nil})
}
func encodedNote(v any) []byte { raw, _ := json.Marshal(v); return raw }
func noteMutation(f *fixture, k, method, id, tag string, body []byte) (query.AnnotationView, error) {
	r, e := f.queries.AnnotationMutate(ctx, f.token, k, method, id, tag, body)
	var v query.AnnotationView
	if e == nil {
		e = json.Unmarshal(r.Body, &v)
	}
	return v, e
}

var _ = It("Annotations T-005-02-01 X19 C07 exact page anchors and original history", Label("unit"), func() {
	f := newFixture(GinkgoT())
	page, other, region := "hello.html", "pages/nested.html", "retry"
	a, e := noteMutation(f, key(GinkgoT()), "POST", f.version, "", noteBody(&page, &region, "first"))
	Expect(e).NotTo(HaveOccurred())
	b, e := noteMutation(f, key(GinkgoT()), "POST", f.version, "", noteBody(&other, &region, "second"))
	Expect(e).NotTo(HaveOccurred())
	Expect(a.Anchor.PagePath).To(Equal(&page))
	Expect(b.Anchor.PagePath).To(Equal(&other))
	Expect(a.Resolution.Status).To(Equal("unresolved"))
	// No region declarations are needed for a page note or whole-version note.
	raw := map[string]any{"page_path": nil, "region_id": nil, "page_query": "", "page_fragment": "", "body": "directory", "body_ref": nil, "selected_text": nil, "context": nil, "context_ref": nil}
	whole, e := noteMutation(f, key(GinkgoT()), "POST", f.version, "", encodedNote(raw))
	Expect(e).NotTo(HaveOccurred())
	Expect(whole.Anchor.PagePath).To(BeNil())
	first, e := f.queries.AnnotationList(ctx, f.token, f.version, query.Options{Limit: 1})
	Expect(e).NotTo(HaveOccurred())
	Expect(first.Items).To(HaveLen(1))
	Expect(first.NextCursor).NotTo(BeNil())
	next, e := f.queries.AnnotationList(ctx, f.token, f.version, query.Options{Limit: 1, Cursor: *first.NextCursor})
	Expect(e).NotTo(HaveOccurred())
	Expect(next.Items[0].AnnotationID).NotTo(Equal(first.Items[0].AnnotationID))
	// Reattachment is explicit and body-preserving; fallback context stays in old history.
	destination := domain.AnnotationAnchor{VersionID: f.version, PagePath: &other, PageQuery: "next=1", PageFragment: "next"}
	moved, e := noteMutation(f, key(GinkgoT()), "PATCH", a.AnnotationID, a.ETag, encodedNote(map[string]any{"action": "reattach", "anchor": destination, "selected_text": nil, "context": nil, "context_ref": nil}))
	Expect(e).NotTo(HaveOccurred())
	Expect(moved.Body).To(Equal(a.Body))
	Expect(moved.OriginalAnchor).To(Equal(a.Anchor))
	Expect(moved.Anchor).To(Equal(destination))
	h, e := f.queries.AnnotationHistory(ctx, f.token, a.AnnotationID, query.Options{})
	Expect(e).NotTo(HaveOccurred())
	Expect(h.Items).To(HaveLen(2))
	Expect(h.Items[0].Anchor).To(Equal(a.Anchor))
	Expect(h.Items[0].ContextRef).To(Equal(a.ContextRef))
	var contextBytes bytes.Buffer
	e = f.queries.ReadAnnotationObject(ctx, f.token, a.AnnotationID, 1, "context", func(_ domain.Object, _ string, r io.ReadSeeker) error { _, e := io.Copy(&contextBytes, r); return e })
	Expect(e).NotTo(HaveOccurred())
	Expect(contextBytes.String()).To(MatchJSON(`{"scenario":"original"}`))
	_, _, e = f.queries.AnnotationObject(ctx, f.token, a.AnnotationID, 2, "context")
	Expect(e).To(MatchError("not found: context_absent"))
	deleted, e := noteMutation(f, key(GinkgoT()), "DELETE", a.AnnotationID, moved.ETag, nil)
	Expect(e).NotTo(HaveOccurred())
	Expect(deleted.Body).To(BeNil())
	Expect(deleted.ContextRef).To(BeNil())
	h, e = f.queries.AnnotationHistory(ctx, f.token, a.AnnotationID, query.Options{})
	Expect(e).NotTo(HaveOccurred())
	Expect(h.Items).To(HaveLen(3))
	Expect(h.Items[0].Body).To(Equal(a.Body))
})
var _ = It("Revisit absent stored false filtering and Review independence", Label("unit"), func() {
	f := newFixture(GinkgoT())
	v, e := f.queries.RevisitGet(ctx, f.token, f.document)
	Expect(e).NotTo(HaveOccurred())
	Expect(v.Exists).To(BeFalse())
	response, e := f.queries.RevisitPut(ctx, f.token, key(GinkgoT()), f.document, "", true, []byte(`{"flag":false}`))
	Expect(e).NotTo(HaveOccurred())
	Expect(json.Unmarshal(response.Body, &v)).To(Succeed())
	Expect(v.Exists).To(BeTrue())
	Expect(v.ETag).NotTo(BeNil())
	_, e = f.queries.RevisitPut(ctx, f.token, key(GinkgoT()), f.document, *v.ETag, false, []byte(`{"flag":true}`))
	Expect(e).NotTo(HaveOccurred())
	list, e := f.queries.Documents(ctx, f.token, query.Options{Revisit: "true"})
	Expect(e).NotTo(HaveOccurred())
	Expect(list.Items).To(HaveLen(1))
	Expect(*list.Items[0].Revisit).To(BeTrue())
	r, e := f.queries.ReviewGet(ctx, f.token, f.version)
	Expect(e).NotTo(HaveOccurred())
	Expect(r.Exists).To(BeFalse())
})
var _ = It("Annotations and Revisit owner-only views receipts and batched event visibility", Label("unit"), func() {
	f := newFixture(GinkgoT())
	page := "hello.html"
	k := key(GinkgoT())
	n, e := noteMutation(f, k, "POST", f.version, "", noteBody(&page, nil, "private note"))
	Expect(e).NotTo(HaveOccurred())
	_, e = f.queries.RevisitPut(ctx, f.token, key(GinkgoT()), f.document, "", true, []byte(`{"flag":true}`))
	Expect(e).NotTo(HaveOccurred())
	token, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	principal := key(GinkgoT())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		state, e := tx.AuthState()
		if e != nil {
			return e
		}
		p, e := tx.Scope(f.project)
		if e != nil {
			return e
		}
		scope := domain.CredentialScope{Kind: "workflow", Actions: []string{"version.read", "project.read"}, ProjectIDs: []string{f.project}, VersionIDs: []string{f.version}}
		if e = tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: principal, BindingID: principal, Active: true, Scope: scope, Revision: 1}); e != nil {
			return e
		}
		return tx.PutScopedCredential(domain.ScopedCredential{ID: principal, PrincipalID: principal, TokenHash: sec.Verifier("workflow", token), AuthEpoch: state.AuthEpoch, Scope: scope, Permissions: map[string]int64{f.project: p.Project.PermissionsRevision}, ConfigRevision: p.ConfigRevision, CreatedAt: time.Now().UTC(), Revision: 1})
	})).To(Succeed())
	_, e = f.queries.AnnotationGet(ctx, token, n.AnnotationID)
	Expect(e).To(MatchError(domain.ErrDenied))
	_, e = f.queries.AnnotationList(ctx, token, f.version, query.Options{})
	Expect(e).To(MatchError(domain.ErrDenied))
	_, e = f.queries.RevisitGet(ctx, token, f.document)
	Expect(e).To(MatchError(domain.ErrDenied))
	_, e = f.queries.Documents(ctx, token, query.Options{Revisit: "true"})
	Expect(e).To(MatchError(domain.ErrDenied))
	doc, e := f.queries.Document(ctx, token, f.document)
	Expect(e).NotTo(HaveOccurred())
	Expect(doc.Revisit).To(BeNil())
	var epoch string
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; epoch, _, e = tx.EventHead(); return e })).To(Succeed())
	for _, caller := range []string{f.token, token} {
		events, e := f.auth.Events(ctx, caller, epoch, 0)
		Expect(e).NotTo(HaveOccurred())
		for _, event := range events {
			single, e := f.auth.FilterEvent(ctx, caller, event)
			Expect(e).NotTo(HaveOccurred())
			if caller == token {
				Expect(single.ResourceKind).NotTo(BeElementOf("annotation", "revisit"))
			}
		}
	}
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { return tx.TestTrashDocument(f.document) })).To(Succeed())
	_, e = f.auth.Operation(ctx, f.token, k)
	Expect(e).To(MatchError(domain.ErrNotFound))
	_, _, e = f.queries.AnnotationObject(ctx, f.token, n.AnnotationID, 1, "context")
	Expect(e).To(MatchError(domain.ErrNotFound))
	events, e := f.auth.Events(ctx, f.token, epoch, 0)
	Expect(e).NotTo(HaveOccurred())
	for _, event := range events {
		Expect(event.ResourceKind).NotTo(BeElementOf("annotation", "revisit"))
	}
})
