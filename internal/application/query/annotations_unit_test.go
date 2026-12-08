package query_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type noteBarrierStore struct {
	app.Store
	entered chan domain.Pin
	release chan struct{}
}

type noteBarrierTx struct {
	app.WriteTx
	barrier *noteBarrierStore
}

func (s *noteBarrierStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error { return fn(&noteBarrierTx{WriteTx: tx, barrier: s}) })
}

func (t *noteBarrierTx) AcquirePin(pin domain.Pin) error {
	if pin.Kind == "annotation_history" {
		t.barrier.entered <- pin
		<-t.barrier.release
	}
	return t.WriteTx.AcquirePin(pin)
}

func annotationSealedBody(f *fixture, target map[string]any) string {
	GinkgoHelper()
	r, e := f.core.Create(ctx, f.token, key(GinkgoT()), importer.CreateRequest{Purpose: "body", InputMode: "object", Target: encodedNote(target)})
	Expect(e).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	text := "identical note object"
	length := int64(len(text))
	ack, e := f.core.Put(ctx, f.token, created.ID, importer.Chunk{Path: "_input", Kind: "file", Hash: hash(text), Length: &length, Final: true}, strings.NewReader(text))
	Expect(e).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, e = f.core.Complete(ctx, f.token, created.ID, key(GinkgoT()), cp)
	Expect(e).NotTo(HaveOccurred())
	var sealed struct {
		ID string `json:"job_id"`
	}
	Expect(json.Unmarshal(r.Body, &sealed)).To(Succeed())
	Expect(f.core.Process(ctx, sealed.ID)).To(Succeed())
	return created.ID
}

func annotationBoundContext(f *fixture, page, render string) string {
	GinkgoHelper()
	r, e := f.core.CreateContext(ctx, f.token, key(GinkgoT()), importer.ContextQuery{VersionID: f.version, PagePath: &page, RenderInstanceID: &render, Input: "direct", MediaType: "text/plain"}, strings.NewReader("identical context bytes"))
	Expect(e).NotTo(HaveOccurred())
	var result struct {
		ID string `json:"context_ref"`
	}
	Expect(json.Unmarshal(r.Body, &result)).To(Succeed())
	return result.ID
}

func noteOwnerSession(f *fixture) string {
	GinkgoHelper()
	p, e := f.auth.CreatePairing(ctx, "http://127.0.0.1:9270", "another note owner", "test")
	Expect(e).NotTo(HaveOccurred())
	_, e = f.auth.Decide(ctx, f.token, domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: key(GinkgoT()), Action: "approve"})
	Expect(e).NotTo(HaveOccurred())
	poll, e := f.auth.Poll(ctx, p.ID, p.PollingSecret, p.Origin)
	Expect(e).NotTo(HaveOccurred())
	return poll.Token
}

func annotationReaderToken(f *fixture) string {
	GinkgoHelper()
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
	return token
}

func annotationMemCounts(f *fixture) map[string]int {
	GinkgoHelper()
	var counts map[string]int
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		histCount := 0
		for _, h := range f.store.Query.AnnotationHistory {
			histCount += len(h)
		}
		counts = map[string]int{
			"annotations":        len(f.store.Query.Annotations),
			"annotation_history": histCount,
			"revisit_flags":      len(f.store.Query.Revisits),
			"contexts":           len(f.store.Query.Contexts),
			"object_pins":        len(f.store.Ops.Pins),
			"object_references":  len(f.store.Ops.ObjectRefs),
			"events":             len(f.store.Ops.Events),
			"operation_receipts": len(f.store.Ops.Receipts),
		}
		return nil
	})).To(Succeed())
	return counts
}

var _ = It("Annotations T-005-02-02 concurrent CAS replay and rollback of history pins events receipts", Label("unit"), func() {
	f := newFixture(GinkgoT())
	faults := &queryFaultStore{Store: f.store}
	f.queries.Store = faults

	page := "hello.html"
	body := noteBody(&page, nil, "base")
	k := key(GinkgoT())
	var group sync.WaitGroup
	results := make([]query.AnnotationView, 2)
	errs := make([]error, 2)
	for i := range results {
		group.Add(1)
		go func(idx int) {
			defer group.Done()
			results[idx], errs[idx] = noteMutation(f, k, "POST", f.version, "", body)
		}(i)
	}
	group.Wait()
	Expect(errs).To(Equal([]error{nil, nil}))
	Expect(results[0]).To(Equal(results[1]))

	n := results[0]
	edit := encodedNote(map[string]any{"action": "edit", "body": "new", "body_ref": nil, "selected_text": nil, "context": nil, "context_ref": nil})
	saved, e := noteMutation(f, key(GinkgoT()), "PATCH", n.AnnotationID, n.ETag, edit)
	Expect(e).NotTo(HaveOccurred())
	_, e = noteMutation(f, key(GinkgoT()), "PATCH", n.AnnotationID, n.ETag, edit)
	var conflict *query.PersonalConflict
	Expect(errors.As(e, &conflict)).To(BeTrue())
	Expect(*conflict.ETag).To(Equal(saved.ETag))

	replay, e := noteMutation(f, k, "POST", f.version, "", body)
	Expect(e).NotTo(HaveOccurred())
	Expect(replay).To(Equal(n))

	actor, e := f.auth.Authenticate(ctx, f.token)
	Expect(e).NotTo(HaveOccurred())

	for _, point := range []string{"pin:annotation_history", "save_annotation", "event:annotation", "complete_operation"} {
		faults.failAt = point
		failedKey := key(GinkgoT())
		_, e = noteMutation(f, failedKey, "POST", f.version, "", body)
		Expect(e).To(HaveOccurred(), point)

		faults.failAt = ""
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			_, rErr := tx.Receipt(domain.OperationKey{PrincipalID: actor.PrincipalID, OperationID: failedKey})
			Expect(rErr).To(MatchError(domain.ErrNotFound))
			Expect(f.store.Query.Annotations).To(HaveLen(1))
			Expect(f.store.Query.AnnotationHistory[n.AnnotationID]).To(HaveLen(2))
			for _, pin := range f.store.Ops.Pins {
				Expect(pin.Kind).NotTo(Equal("context_prepare"))
			}
			return nil
		})).To(Succeed())
	}

	// Adopted context cannot be collected when its renderer preparation is gone.
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		c, e := tx.Context(*n.ContextRef)
		if e != nil {
			return e
		}
		_, e = tx.ReserveGC(c.Object.Hash, "collect")
		return e
	})).To(MatchError(domain.ErrPinned))
})

var _ = It("Annotations Save context lifetime wins a concurrent collection reservation", Label("unit"), func() {
	f := newFixture(GinkgoT())
	barrier := &noteBarrierStore{Store: f.store, entered: make(chan domain.Pin, 1), release: make(chan struct{})}
	f.queries.Store = barrier

	page := "hello.html"
	saved := make(chan error, 1)
	go func() {
		_, e := noteMutation(f, key(GinkgoT()), "POST", f.version, "", noteBody(&page, nil, "race"))
		saved <- e
	}()
	pin := <-barrier.entered
	started := make(chan struct{})
	collected := make(chan error, 1)
	go func() {
		close(started)
		collected <- f.store.Collect(ctx, domain.Object{Hash: pin.Hash})
	}()
	<-started
	close(barrier.release)
	Expect(<-saved).To(Succeed())
	Expect(<-collected).To(MatchError(domain.ErrPinned))

	rows, e := f.queries.AnnotationList(ctx, f.token, f.version, query.Options{})
	Expect(e).NotTo(HaveOccurred())
	Expect(rows.Items).To(HaveLen(1))
	var result bytes.Buffer
	e = f.queries.ReadAnnotationObject(ctx, f.token, rows.Items[0].AnnotationID, 1, "context", func(_ domain.Object, _ string, r io.ReadSeeker) error {
		_, e := io.Copy(&result, r)
		return e
	})
	Expect(e).NotTo(HaveOccurred())
	Expect(result.String()).To(MatchJSON(`{"scenario":"original"}`))
})

var _ = It("Annotations RR1-F3 receipt identity retains body operation target and context binding on create and edit", Label("unit"), func() {
	for _, action := range []string{"create", "edit"} {
		f := newFixture(GinkgoT())
		page := "hello.html"
		operation := key(GinkgoT())
		method, target, tag := "POST", f.version, ""
		raw := map[string]any{"page_path": page, "region_id": nil, "page_query": "", "page_fragment": "", "body": nil, "body_ref": nil, "selected_text": nil, "context": nil, "context_ref": nil}
		binding := map[string]any{"operation_id": operation, "action": "annotation_create", "version_id": f.version, "page_path": page}
		if action == "edit" {
			base, e := noteMutation(f, key(GinkgoT()), "POST", f.version, "", noteBody(&page, nil, "base"))
			Expect(e).NotTo(HaveOccurred())
			method, target, tag = "PATCH", base.AnnotationID, base.ETag
			raw = map[string]any{"action": "edit", "body": nil, "body_ref": nil, "selected_text": nil, "context": nil, "context_ref": nil}
			binding = map[string]any{"operation_id": operation, "action": "annotation_edit", "annotation_id": target}
		}
		first, alternate := annotationSealedBody(f, binding), annotationSealedBody(f, binding)
		wrongOperation := map[string]any{}
		for k, v := range binding {
			wrongOperation[k] = v
		}
		wrongOperation["operation_id"] = key(GinkgoT())
		wrongTarget := map[string]any{}
		for k, v := range binding {
			wrongTarget[k] = v
		}
		if action == "create" {
			wrongTarget["page_path"] = "pages/nested.html"
		} else {
			other, e := noteMutation(f, key(GinkgoT()), "POST", f.version, "", noteBody(&page, nil, "other"))
			Expect(e).NotTo(HaveOccurred())
			wrongTarget["annotation_id"] = other.AnnotationID
		}
		wrongHandles := []string{annotationSealedBody(f, wrongOperation), annotationSealedBody(f, wrongTarget)}
		render := key(GinkgoT())
		contextID, contextAlternate := annotationBoundContext(f, page, render), annotationBoundContext(f, page, render)

		otherToken := noteOwnerSession(f)
		otherSessionCtxResp, e := f.core.CreateContext(ctx, otherToken, key(GinkgoT()), importer.ContextQuery{VersionID: f.version, PagePath: &page, RenderInstanceID: &render, Input: "direct", MediaType: "text/plain"}, strings.NewReader("identical context bytes"))
		Expect(e).NotTo(HaveOccurred())
		var otherSessionCtx struct {
			Ref string `json:"context_ref"`
		}
		Expect(json.Unmarshal(otherSessionCtxResp.Body, &otherSessionCtx)).To(Succeed())
		wrongContexts := []string{annotationBoundContext(f, "pages/nested.html", render), annotationBoundContext(f, page, key(GinkgoT())), otherSessionCtx.Ref}

		raw["body_ref"], raw["context_ref"] = map[string]string{"upload_id": first}, contextID
		saved, e := noteMutation(f, operation, method, target, tag, encodedNote(raw))
		Expect(e).NotTo(HaveOccurred())
		before := annotationMemCounts(f)

		raw["body_ref"], raw["context_ref"] = map[string]string{"upload_id": alternate}, contextAlternate
		replay, e := noteMutation(f, operation, method, target, tag, encodedNote(raw))
		Expect(e).NotTo(HaveOccurred())
		Expect(replay).To(Equal(saved))
		Expect(annotationMemCounts(f)).To(Equal(before))

		raw["body"], raw["body_ref"] = "identical note object", nil
		inlineReplay, e := noteMutation(f, operation, method, target, tag, encodedNote(raw))
		Expect(e).NotTo(HaveOccurred())
		Expect(inlineReplay).To(Equal(saved))
		Expect(annotationMemCounts(f)).To(Equal(before))

		raw["body"] = nil
		for _, wrong := range wrongHandles {
			raw["body_ref"] = map[string]string{"upload_id": wrong}
			_, e = noteMutation(f, operation, method, target, tag, encodedNote(raw))
			Expect(e).To(MatchError(domain.ErrConflict))
			Expect(annotationMemCounts(f)).To(Equal(before))
		}
		raw["body_ref"] = map[string]string{"upload_id": alternate}
		for _, wrong := range wrongContexts {
			raw["context_ref"] = wrong
			_, e = noteMutation(f, operation, method, target, tag, encodedNote(raw))
			Expect(e).To(MatchError(domain.ErrConflict))
			Expect(annotationMemCounts(f)).To(Equal(before))
		}
		current, e := f.queries.AnnotationGet(ctx, f.token, saved.AnnotationID)
		Expect(e).NotTo(HaveOccurred())
		Expect(current.Revision).To(Equal(saved.Revision))
		Expect(current.ETag).To(Equal(saved.ETag))
	}
})

var _ = It("Annotations RR2-A-1 inline and saved context representations share stored binding on create and edit", Label("unit"), func() {
	for _, action := range []string{"create", "edit"} {
		f := newFixture(GinkgoT())
		page, other := "hello.html", "pages/nested.html"
		operation := key(GinkgoT())
		method, target, tag := "POST", f.version, ""
		raw := map[string]any{"page_path": page, "region_id": nil, "page_query": "", "page_fragment": "", "body": "same note", "body_ref": nil, "selected_text": nil, "context": map[string]any{"scenario": "equivalent"}, "context_ref": nil}
		if action == "edit" {
			base, e := noteMutation(f, key(GinkgoT()), "POST", f.version, "", noteBody(&page, nil, "base"))
			Expect(e).NotTo(HaveOccurred())
			method, target, tag = "PATCH", base.AnnotationID, base.ETag
			delete(raw, "page_path")
			delete(raw, "region_id")
			delete(raw, "page_query")
			delete(raw, "page_fragment")
			raw["action"] = "edit"
		}
		saved, e := noteMutation(f, operation, method, target, tag, encodedNote(raw))
		Expect(e).NotTo(HaveOccurred())
		Expect(saved.ContextRef).NotTo(BeNil())

		var stored domain.ContextRecord
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; stored, err = tx.Context(*saved.ContextRef); return err })).To(Succeed())

		equivalent := map[string]any{}
		for k, v := range raw {
			equivalent[k] = v
		}
		equivalent["context"], equivalent["context_ref"] = nil, *saved.ContextRef
		replay, e := noteMutation(f, operation, method, target, tag, encodedNote(equivalent))
		Expect(e).NotTo(HaveOccurred())
		Expect(replay).To(Equal(saved))

		moved, e := noteMutation(f, key(GinkgoT()), "PATCH", saved.AnnotationID, saved.ETag, encodedNote(map[string]any{"action": "reattach", "anchor": domain.AnnotationAnchor{VersionID: f.version, PagePath: &other}, "selected_text": nil, "context": nil, "context_ref": nil}))
		Expect(e).NotTo(HaveOccurred())

		another := noteOwnerSession(f)
		wrong := stored
		wrong.ID = key(GinkgoT())
		wrong.PagePath = &other
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error { return tx.PutContext(wrong) })).To(Succeed())

		before := annotationMemCounts(f)
		r, e := f.queries.AnnotationMutate(ctx, another, operation, method, target, tag, encodedNote(raw))
		Expect(e).NotTo(HaveOccurred())
		var after query.AnnotationView
		Expect(json.Unmarshal(r.Body, &after)).To(Succeed())
		Expect(after).To(Equal(saved))

		replay, e = noteMutation(f, operation, method, target, tag, encodedNote(equivalent))
		Expect(e).NotTo(HaveOccurred())
		Expect(replay).To(Equal(saved))

		different := map[string]any{}
		for k, v := range equivalent {
			different[k] = v
		}
		different["context_ref"] = wrong.ID
		_, e = noteMutation(f, operation, method, target, tag, encodedNote(different))
		Expect(e).To(MatchError(domain.ErrConflict))

		different["context"], different["context_ref"] = map[string]any{"scenario": "different"}, nil
		_, e = noteMutation(f, operation, method, target, tag, encodedNote(different))
		Expect(e).To(MatchError(domain.ErrConflict))
		Expect(annotationMemCounts(f)).To(Equal(before))

		current, e := f.queries.AnnotationGet(ctx, f.token, saved.AnnotationID)
		Expect(e).NotTo(HaveOccurred())
		Expect(current.ETag).To(Equal(moved.ETag))
	}
})

type inlineContextRaceStore struct {
	app.Store
	operation string
	mu        sync.Mutex
	arrived   int
	ready     chan struct{}
}

type inlineContextRaceTx struct {
	app.WriteTx
	operation string
	missed    bool
}

func (t *inlineContextRaceTx) Receipt(k domain.OperationKey) (domain.Receipt, error) {
	r, e := t.WriteTx.Receipt(k)
	if k.OperationID == t.operation && errors.Is(e, domain.ErrNotFound) {
		t.missed = true
	}
	return r, e
}

func (s *inlineContextRaceStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	var probe *inlineContextRaceTx
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		probe = &inlineContextRaceTx{WriteTx: tx, operation: s.operation}
		return fn(probe)
	})
	if err == nil && probe.missed {
		s.mu.Lock()
		s.arrived++
		if s.arrived == 2 {
			close(s.ready)
		}
		s.mu.Unlock()
		select {
		case <-s.ready:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return err
}

var _ = It("Annotations RR2-A-1 concurrent inline sessions replay the first committed implicit binding", Label("unit"), func() {
	f := newFixture(GinkgoT())
	another := noteOwnerSession(f)
	operation := key(GinkgoT())
	observed := &inlineContextRaceStore{Store: f.store, operation: operation, ready: make(chan struct{})}
	queries := query.New(observed, f.auth, f.store)

	body := noteBody(nil, nil, "concurrent inline")
	var raw map[string]any
	Expect(json.Unmarshal(body, &raw)).To(Succeed())
	raw["page_query"], raw["page_fragment"] = "", ""
	body = encodedNote(raw)

	responses := make([]domain.Response, 2)
	errs := make([]error, 2)
	var group sync.WaitGroup
	for i, token := range []string{f.token, another} {
		group.Add(1)
		go func(idx int, tok string) {
			defer group.Done()
			responses[idx], errs[idx] = queries.AnnotationMutate(ctx, tok, operation, "POST", f.version, "", body)
		}(i, token)
	}
	group.Wait()
	Expect(errs).To(Equal([]error{nil, nil}))
	Expect(responses[0]).To(Equal(responses[1]))
	Expect(observed.arrived).To(Equal(2))

	notes, e := f.queries.AnnotationList(ctx, f.token, f.version, query.Options{})
	Expect(e).NotTo(HaveOccurred())
	Expect(notes.Items).To(HaveLen(1))
	history, e := f.queries.AnnotationHistory(ctx, f.token, notes.Items[0].AnnotationID, query.Options{})
	Expect(e).NotTo(HaveOccurred())
	Expect(history.Items).To(HaveLen(1))
})

var _ = It("Annotations Revisit EE1-1 active archived writes and exact blocked lifecycle with no durable mutation", Label("unit"), func() {
	for _, life := range []string{"active", "archived", "trash", "purged"} {
		f := newFixture(GinkgoT())
		page, other := "hello.html", "pages/nested.html"
		noteKey := key(GinkgoT())
		originalBody := noteBody(&page, nil, "saved note")
		edit, e := noteMutation(f, noteKey, "POST", f.version, "", originalBody)
		Expect(e).NotTo(HaveOccurred())
		move, e := noteMutation(f, key(GinkgoT()), "POST", f.version, "", noteBody(&page, nil, "move"))
		Expect(e).NotTo(HaveOccurred())
		remove, e := noteMutation(f, key(GinkgoT()), "POST", f.version, "", noteBody(&page, nil, "delete"))
		Expect(e).NotTo(HaveOccurred())

		revisitKey := key(GinkgoT())
		r, e := f.queries.RevisitPut(ctx, f.token, revisitKey, f.document, "", true, []byte(`{"flag":false}`))
		Expect(e).NotTo(HaveOccurred())
		var revisit query.RevisitView
		Expect(json.Unmarshal(r.Body, &revisit)).To(Succeed())

		reader := annotationReaderToken(f)
		switch life {
		case "archived":
			lifecycleCommit(f, lifecyclePlan(f, "archive"))
		case "trash":
			lifecycleCommit(f, lifecyclePlan(f, "trash"))
		case "purged":
			lifecycleCommit(f, lifecyclePlan(f, "trash"))
			lifecycleCommit(f, lifecyclePlan(f, "purge"))
		}

		before := annotationMemCounts(f)
		type mutation struct {
			name, method, id, etag string
			body                   []byte
		}
		calls := []mutation{
			{"create", "POST", f.version, "", noteBody(&page, nil, "new inline context")},
			{"edit", "PATCH", edit.AnnotationID, edit.ETag, encodedNote(map[string]any{"action": "edit", "body": "edited", "body_ref": nil, "selected_text": nil, "context": "new edit context", "context_ref": nil})},
			{"reattach", "PATCH", move.AnnotationID, move.ETag, encodedNote(map[string]any{"action": "reattach", "anchor": domain.AnnotationAnchor{VersionID: f.version, PagePath: &other}, "selected_text": nil, "context": "new move context", "context_ref": nil})},
			{"delete", "DELETE", remove.AnnotationID, remove.ETag, nil},
		}
		blocked := life == "trash" || life == "purged"
		for _, call := range calls {
			_, err := noteMutation(f, key(GinkgoT()), call.method, call.id, call.etag, call.body)
			if blocked {
				var transition *query.Transition
				Expect(errors.As(err, &transition)).To(BeTrue(), call.name)
				Expect(transition.Lifecycle).To(Equal(life))
				Expect(annotationMemCounts(f)).To(Equal(before), call.name)
			} else {
				Expect(err).NotTo(HaveOccurred(), call.name)
			}
		}

		_, err := f.queries.RevisitPut(ctx, f.token, key(GinkgoT()), f.document, *revisit.ETag, false, []byte(`{"flag":true}`))
		if blocked {
			var transition *query.Transition
			Expect(errors.As(err, &transition)).To(BeTrue())
			Expect(transition.Lifecycle).To(Equal(life))
			Expect(annotationMemCounts(f)).To(Equal(before))
		} else {
			Expect(err).NotTo(HaveOccurred())
		}

		// Valid reader credential receives nondisclosing write error independent of lifecycle.
		before = annotationMemCounts(f)
		for _, call := range calls {
			for _, target := range []string{call.id, key(GinkgoT())} {
				_, err := f.queries.AnnotationMutate(ctx, reader, key(GinkgoT()), call.method, target, call.etag, call.body)
				Expect(err).To(MatchError(domain.ErrNotFound))
				Expect(annotationMemCounts(f)).To(Equal(before))
			}
		}
		for _, doc := range []string{f.document, key(GinkgoT())} {
			_, err := f.queries.RevisitPut(ctx, reader, key(GinkgoT()), doc, *revisit.ETag, false, []byte(`{"flag":true}`))
			Expect(err).To(MatchError(domain.ErrNotFound))
			Expect(annotationMemCounts(f)).To(Equal(before))
		}
		for _, call := range calls {
			_, err := noteMutation(f, key(GinkgoT()), call.method, key(GinkgoT()), call.etag, call.body)
			Expect(err).To(MatchError(domain.ErrNotFound))
			Expect(annotationMemCounts(f)).To(Equal(before))
		}
		if blocked {
			_, err = f.queries.AnnotationGet(ctx, f.token, edit.AnnotationID)
			Expect(err).To(MatchError(domain.ErrNotFound))
			_, err = f.queries.RevisitGet(ctx, f.token, f.document)
			Expect(err).To(MatchError(domain.ErrNotFound))
			_, err = f.queries.AnnotationMutate(ctx, f.token, noteKey, "POST", f.version, "", originalBody)
			Expect(err).To(MatchError(domain.ErrNotFound))
			_, err = f.auth.Operation(ctx, f.token, noteKey)
			Expect(err).To(MatchError(domain.ErrNotFound))
			_, err = f.queries.RevisitPut(ctx, f.token, revisitKey, f.document, "", true, []byte(`{"flag":false}`))
			Expect(err).To(MatchError(domain.ErrNotFound))
			_, err = f.auth.Operation(ctx, f.token, revisitKey)
			Expect(err).To(MatchError(domain.ErrNotFound))
			Expect(annotationMemCounts(f)).To(Equal(before))
		}
	}
})
