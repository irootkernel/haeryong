package importer_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"golang.org/x/text/unicode/norm"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	auth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type pinObserverStore struct {
	*storagetest.MemoryStore
	mu             sync.Mutex
	acquired       []domain.Pin
	released       []string
	failNextCommit error
}

func (s *pinObserverStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.MemoryStore.Write(ctx, func(tx app.WriteTx) error {
		return fn(&pinObserverTx{WriteTx: tx, parent: s})
	})
}

func (s *pinObserverStore) Put(ctx context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	return s.MemoryStore.Put(ctx, r, func(tx app.WriteTx, o domain.Object) error {
		if commit == nil {
			return nil
		}
		return commit(&pinObserverTx{WriteTx: tx, parent: s}, o)
	})
}

type pinObserverTx struct {
	app.WriteTx
	parent *pinObserverStore
}

func (t *pinObserverTx) AcquirePin(p domain.Pin) error {
	t.parent.mu.Lock()
	t.parent.acquired = append(t.parent.acquired, p)
	t.parent.mu.Unlock()
	return t.WriteTx.AcquirePin(p)
}

func (t *pinObserverTx) ReleasePin(id string) error {
	t.parent.mu.Lock()
	t.parent.released = append(t.parent.released, id)
	t.parent.mu.Unlock()
	return t.WriteTx.ReleasePin(id)
}

func (t *pinObserverTx) FinalizeImport(i domain.ImportIntent, v domain.Version) error {
	t.parent.mu.Lock()
	err := t.parent.failNextCommit
	t.parent.failNextCommit = nil
	t.parent.mu.Unlock()
	if err != nil {
		return err
	}
	return t.WriteTx.FinalizeImport(i, v)
}

func zipArchiveFromEntries(entries map[string]string) []byte {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	for name, content := range entries {
		w, err := z.Create(name)
		Expect(err).NotTo(HaveOccurred())
		if !strings.HasSuffix(name, "/") {
			_, err = w.Write([]byte(content))
			Expect(err).NotTo(HaveOccurred())
		}
	}
	Expect(z.Close()).To(Succeed())
	return out.Bytes()
}

type stagedDraftEntry struct {
	Path       string
	Kind       string
	Body       string
	LinkTarget string
}

func pureDraftUploadEntries(f *pureImportFixture, draft string, doc *string, entries []stagedDraftEntry) string {
	t := GinkgoT()
	t.Helper()
	target := encodedTest(map[string]any{"project_id": f.project, "document_id": doc, "draft_id": draft})
	r, err := f.core.Create(ctx, f.token, key(t), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: target})
	Expect(err).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	var cp domain.Checkpoint
	for _, entry := range entries {
		chunk := importer.Chunk{Path: entry.Path, Kind: entry.Kind, Final: true}
		var reader *bytes.Reader
		switch entry.Kind {
		case "file":
			data := []byte(entry.Body)
			size := int64(len(data))
			chunk.Hash = sha256HexUnit(entry.Body)
			chunk.Length = &size
			reader = bytes.NewReader(data)
		case "symlink":
			chunk.LinkTarget = entry.LinkTarget
			reader = bytes.NewReader(nil)
		default:
			reader = bytes.NewReader(nil)
		}
		ack, err := f.core.Put(ctx, f.token, created.ID, chunk, reader)
		Expect(err).NotTo(HaveOccurred())
		cp = ack.Checkpoint
	}
	cp.Generation++
	cp.Complete = true
	r, err = f.core.Complete(ctx, f.token, created.ID, key(t), cp)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.core.Process(ctx, decoded(t, r)["job_id"])).To(Succeed())
	return created.ID
}

func issueDraftScopedToken(f *pureImportFixture, draftID string, actions ...string) string {
	t := GinkgoT()
	t.Helper()
	token, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	p := domain.WorkflowPrincipal{
		ID: key(t), BindingID: key(t), Active: true,
		Scope: domain.CredentialScope{
			Kind:       "workflow",
			ProjectIDs: []string{f.project},
			DraftIDs:   []string{draftID},
			Actions:    actions,
		},
	}
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.PutWorkflowPrincipal(p); err != nil {
			return err
		}
		l, err := tx.Library()
		if err != nil {
			return err
		}
		scope, err := tx.Scope(f.project)
		if err != nil {
			return err
		}
		return tx.PutScopedCredential(domain.ScopedCredential{
			ID:             key(t),
			PrincipalID:    p.ID,
			TokenHash:      sec.Verifier("workflow", token),
			AuthEpoch:      l.AuthEpoch,
			ConfigRevision: scope.ConfigRevision,
			Scope:          p.Scope,
			CreatedAt:      time.Now().UTC(),
			Permissions:    map[string]int64{f.project: scope.Project.PermissionsRevision},
		})
	})).To(Succeed())
	return token
}

func draftHTTPRequest(handler http.Handler, token, method, target, opKey, etag string, body []byte) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:9270"+target, bytes.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+token)
	if opKey != "" {
		r.Header.Set("Idempotency-Key", opKey)
	}
	if etag != "" {
		r.Header.Set("If-Match", etag)
	}
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, r)
	return w
}

var _ = Describe("TASK-018-01 DraftView projection, default_page precedence, and POST draft reject", Label("unit"), func() {
	It("computes DraftView ETag before projecting title/default_page, preserves draft-files cursor parity, and omits empty metadata", func() {
		t := GinkgoT()
		base := domain.Draft{
			ID:        key(t),
			ProjectID: key(t),
			JobID:     key(t),
			State:     "ready",
			Intent:    "draft",
			Revision:  2,
			CreatedAt: "2026-12-17T00:00:00Z",
			UpdatedAt: "2026-12-17T00:01:00Z",
		}
		withoutMeta := domain.ViewDraft(base)
		withMeta := base
		withMeta.Metadata = []byte(`{"document":{"title":"Projected Plan"},"content":{"default_page":"index.html"}}`)
		projected := domain.ViewDraft(withMeta)

		Expect(projected.ETag).To(Equal(withoutMeta.ETag))
		Expect(domain.DraftValidator(withMeta)).To(Equal(domain.DraftValidator(base)))
		Expect(projected.Title).To(Equal("Projected Plan"))
		Expect(projected.DefaultPage).NotTo(BeNil())
		Expect(*projected.DefaultPage).To(Equal("index.html"))

		// Empty/nil metadata and whitespace-only default_page omit projected fields without altering ETag.
		rawWithout, err := json.Marshal(withoutMeta)
		Expect(err).NotTo(HaveOccurred())
		var decodedWithout map[string]any
		Expect(json.Unmarshal(rawWithout, &decodedWithout)).To(Succeed())
		Expect(decodedWithout).NotTo(HaveKey("title"))
		Expect(decodedWithout).NotTo(HaveKey("default_page"))

		whitespaceMeta := base
		whitespaceMeta.Metadata = []byte(`{"document":{"title":"Whitespace Default"},"content":{"default_page":"   \t  "}}`)
		wsView := domain.ViewDraft(whitespaceMeta)
		Expect(wsView.ETag).To(Equal(withoutMeta.ETag))
		Expect(wsView.Title).To(Equal("Whitespace Default"))
		Expect(wsView.DefaultPage).To(BeNil())
		rawWS, err := json.Marshal(wsView)
		Expect(err).NotTo(HaveOccurred())
		var decodedWS map[string]any
		Expect(json.Unmarshal(rawWS, &decodedWS)).To(Succeed())
		Expect(decodedWS).NotTo(HaveKey("default_page"))

		// Verify draft-files cursor binding and ETag remain intact for a ready authored draft.
		f := newPureAuthoringFixture(t)
		f.write("a-guide.html", "<!doctype html><h1>Guide</h1>")
		f.write("index.html", "<!doctype html><h1>Home</h1>")
		resp, err := f.submit(key(t))
		Expect(err).NotTo(HaveOccurred())
		draft := f.saved(resp)
		filesPage, err := f.core.DraftFiles(ctx, f.token, draft.ID, draft.Revision, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(filesPage.Items).To(HaveLen(2))
		Expect(filesPage.ETag).To(HavePrefix(`"draft-files-`))
		// Confirm the stored draft ETag matches a metadata-stripped copy of the same draft.
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			stored, err := tx.Draft(draft.ID)
			if err != nil {
				return err
			}
			stripped := stored
			stripped.Metadata = nil
			Expect(domain.DraftValidator(stored)).To(Equal(domain.DraftValidator(stripped)))
			return nil
		})).To(Succeed())
	})

	It("enforces locked default_page precedence across authoring submit", func() {
		t := GinkgoT()

		// a-guide.html + index.html -> root index.html wins over alphabetically earlier HTML.
		f1 := newPureAuthoringFixture(t)
		f1.write("a-guide.html", "<!doctype html><h1>Guide</h1>")
		f1.write("index.html", "<!doctype html><h1>Home</h1>")
		resp, err := f1.submit(key(t))
		Expect(err).NotTo(HaveOccurred())
		d1 := f1.saved(resp)
		Expect(d1.Title).To(Equal("local plan"))
		Expect(d1.DefaultPage).To(Equal(strTest("index.html")))

		got, err := f1.core.Draft(ctx, f1.token, d1.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(got.Title).To(Equal("local plan"))
		Expect(got.DefaultPage).To(Equal(strTest("index.html")))
		Expect(got.ETag).To(Equal(d1.ETag))

		page, err := f1.core.DraftPage(ctx, f1.token, f1.project, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Items).To(HaveLen(1))
		Expect(page.Items[0].Title).To(Equal("local plan"))
		Expect(page.Items[0].DefaultPage).To(Equal(strTest("index.html")))

		// Uppercase INDEX.html and nested sub/index.html are NOT Tier-2 root index.html.
		f2 := newPureAuthoringFixture(t)
		f2.write("00-first.html", "<!doctype html><h1>First</h1>")
		f2.write("INDEX.html", "<!doctype html><h1>Upper</h1>")
		f2.write("sub/index.html", "<!doctype html><h1>Nested</h1>")
		resp, err = f2.submit(key(t))
		Expect(err).NotTo(HaveOccurred())
		Expect(f2.saved(resp).DefaultPage).To(Equal(strTest("00-first.html")))

		// Symlink named index.html is ignored for Tier 2 and Tier 3.
		f3 := newPureAuthoringFixture(t)
		f3.write("real.html", "<!doctype html><h1>Real</h1>")
		Expect(f3.fsys.Symlink("real.html", path.Join(f3.view.AbsolutePath, "index.html"))).To(Succeed())
		resp, err = f3.submit(key(t))
		Expect(err).NotTo(HaveOccurred())
		Expect(f3.saved(resp).DefaultPage).To(Equal(strTest("real.html")))

		// Directory named index.html is ignored for Tier 2.
		f4 := newPureAuthoringFixture(t)
		f4.write("index.html/nested.html", "<!doctype html><h1>Nested</h1>")
		f4.write("a-first.html", "<!doctype html><h1>First</h1>")
		resp, err = f4.submit(key(t))
		Expect(err).NotTo(HaveOccurred())
		Expect(f4.saved(resp).DefaultPage).To(Equal(strTest("a-first.html")))

		// HTML-free candidate omits default_page.
		f5 := newPureAuthoringFixture(t)
		f5.write("notes.txt", "plain text only")
		f5.write("data.json", `{"ok":true}`)
		resp, err = f5.submit(key(t))
		Expect(err).NotTo(HaveOccurred())
		d5 := f5.saved(resp)
		Expect(d5.DefaultPage).To(BeNil())
	})

	It("enforces locked default_page precedence on drafts replace, falls through on invalid author default_page, and preserves validated fallback across PublishDraft", func() {
		t := GinkgoT()

		// 1. Valid author content.default_page wins over root index.html; NFD resolves to exact stored NFC path.
		f := newPureImportFixture(t)
		g, _ := pureReadyGeneration(f, nil, nil)
		before, err := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(err).NotTo(HaveOccurred())

		nfcName := norm.NFC.String("café.html")
		nfdName := norm.NFD.String("café.html")
		Expect(nfcName).NotTo(Equal(nfdName))

		upload := pureDraftUploadEntries(f, g.DraftID, nil, []stagedDraftEntry{
			{Path: "index.html", Kind: "file", Body: "<h1>Index</h1>"},
			{Path: nfcName, Kind: "file", Body: "<h1>Cafe</h1>"},
		})
		opKey := key(t)
		metaRaw, err := json.Marshal(map[string]any{
			"schema_version": "1.0",
			"document":       map[string]any{"title": "NFC Replaced"},
			"content":        map[string]any{"default_page": nfdName},
		})
		Expect(err).NotTo(HaveOccurred())
		metaRef := pureDraftMetadata(f, g.DraftID, opKey, string(metaRaw))
		_, err = f.core.ReplaceDraft(ctx, f.token, opKey, g.DraftID, before.ETag, upload, metaRef)
		Expect(err).NotTo(HaveOccurred())
		after, err := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(err).NotTo(HaveOccurred())
		Expect(after.Title).To(Equal("NFC Replaced"))
		Expect(after.DefaultPage).To(Equal(strTest(nfcName)))

		// 2. Invalid author content.default_page (nonexistent, directory, symlink, non-HTML, invalid path)
		// falls through to root index.html and survives PublishDraft without being clobbered.
		for _, tc := range []struct {
			name        string
			authored    string
			entries     []stagedDraftEntry
			wantDefault *string
		}{
			{
				name:     "nonexistent falls through to index.html",
				authored: "missing.html",
				entries: []stagedDraftEntry{
					{Path: "a-guide.html", Kind: "file", Body: "<h1>A</h1>"},
					{Path: "index.html", Kind: "file", Body: "<h1>Home</h1>"},
				},
				wantDefault: strTest("index.html"),
			},
			{
				name:     "directory falls through to first alphabetical HTML",
				authored: "docs",
				entries: []stagedDraftEntry{
					{Path: "docs", Kind: "directory"},
					{Path: "alpha.html", Kind: "file", Body: "<h1>Alpha</h1>"},
					{Path: "zeta.html", Kind: "file", Body: "<h1>Zeta</h1>"},
				},
				wantDefault: strTest("alpha.html"),
			},
			{
				name:     "symlink falls through to ordinary HTML",
				authored: "link.html",
				entries: []stagedDraftEntry{
					{Path: "link.html", Kind: "symlink", LinkTarget: "real.html"},
					{Path: "real.html", Kind: "file", Body: "<h1>Real</h1>"},
				},
				wantDefault: strTest("real.html"),
			},
			{
				name:     "non-HTML file falls through to ordinary HTML",
				authored: "notes.txt",
				entries: []stagedDraftEntry{
					{Path: "notes.txt", Kind: "file", Body: "hello"},
					{Path: "page.htm", Kind: "file", Body: "<h1>Page</h1>"},
				},
				wantDefault: strTest("page.htm"),
			},
			{
				name:     "invalid author default_page on HTML-free candidate resolves to nil",
				authored: "missing.html",
				entries: []stagedDraftEntry{
					{Path: "notes.txt", Kind: "file", Body: "plain"},
				},
				wantDefault: nil,
			},
		} {
			fx := newPureImportFixture(t)
			gx, _ := pureReadyGeneration(fx, nil, nil)
			cur, err := fx.core.Draft(ctx, fx.token, gx.DraftID)
			Expect(err).NotTo(HaveOccurred(), tc.name)
			up := pureDraftUploadEntries(fx, gx.DraftID, nil, tc.entries)
			rk := key(t)
			raw, err := json.Marshal(map[string]any{
				"schema_version": "1.0",
				"document":       map[string]any{"title": tc.name},
				"content":        map[string]any{"default_page": tc.authored},
			})
			Expect(err).NotTo(HaveOccurred(), tc.name)
			ref := pureDraftMetadata(fx, gx.DraftID, rk, string(raw))
			_, err = fx.core.ReplaceDraft(ctx, fx.token, rk, gx.DraftID, cur.ETag, up, ref)
			Expect(err).NotTo(HaveOccurred(), tc.name)

			replaced, err := fx.core.Draft(ctx, fx.token, gx.DraftID)
			Expect(err).NotTo(HaveOccurred(), tc.name)
			Expect(replaced.DefaultPage).To(Equal(tc.wantDefault), tc.name)

			// PublishDraft MUST preserve the validated fallback across parseMetadata.
			_, err = fx.core.PublishDraft(ctx, fx.token, key(t), gx.DraftID, replaced.ETag)
			Expect(err).NotTo(HaveOccurred(), tc.name)
			pub, err := fx.core.Draft(ctx, fx.token, gx.DraftID)
			Expect(err).NotTo(HaveOccurred(), tc.name)
			ver, err := fx.store.Version(ctx, *pub.PublishedVersionID)
			Expect(err).NotTo(HaveOccurred(), tc.name)
			Expect(ver.DefaultPage).To(Equal(tc.wantDefault), tc.name)
		}
	})

	It("enforces locked default_page precedence across generation preparation", func() {
		t := GinkgoT()
		for _, tc := range []struct {
			name    string
			entries map[string]string
			want    *string
		}{
			{
				name: "prefers root index.html over a-guide.html",
				entries: map[string]string{
					"a-guide.html": "<h1>Guide</h1>",
					"index.html":   "<h1>Home</h1>",
				},
				want: strTest("index.html"),
			},
			{
				name: "uppercase INDEX.html and nested sub/index.html fall through to first alphabetical HTML",
				entries: map[string]string{
					"00-first.html":  "<h1>First</h1>",
					"INDEX.html":     "<h1>Upper</h1>",
					"sub/index.html": "<h1>Nested</h1>",
				},
				want: strTest("00-first.html"),
			},
			{
				name: "HTML-free generation omits default_page",
				entries: map[string]string{
					"notes.txt":     "plain",
					"assets/app.js": "console.log(1);",
				},
				want: nil,
			},
		} {
			f := newPureImportFixture(t)
			g := pureGenerationJob(f, "draft", nil, nil)
			driver := &generationDriver{data: zipArchiveFromEntries(tc.entries)}
			p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
			Expect(p.Process(ctx, g.JobID)).To(Succeed(), tc.name)
			draft, err := f.core.Draft(ctx, f.token, g.DraftID)
			Expect(err).NotTo(HaveOccurred(), tc.name)
			Expect(draft.DefaultPage).To(Equal(tc.want), tc.name)
			Expect(draft.Title).To(Equal("complete generated explanation"), tc.name)
		}
	})

	It("enforces POST /api/v1/drafts/{id}/reject authorization, closed body, If-Match, and distinct route receipt identity", func() {
		t := GinkgoT()
		f := newPureImportFixture(t)
		handler, err := httpauth.New(
			f.auth,
			httpauth.Policy{Hosts: []string{"127.0.0.1:9270"}, Origins: []string{"http://127.0.0.1:9270"}},
			httpimports.NewDrafts(f.core),
		)
		Expect(err).NotTo(HaveOccurred())

		g1, _ := pureReadyGeneration(f, nil, nil)
		d1, err := f.core.Draft(ctx, f.token, g1.DraftID)
		Expect(err).NotTo(HaveOccurred())

		// draft.publish-only credential is denied 403 on POST /drafts/{id}/reject.
		publishOnlyToken := issueDraftScopedToken(f, g1.DraftID, "draft.publish")
		denied := draftHTTPRequest(handler, publishOnlyToken, http.MethodPost, "/api/v1/drafts/"+g1.DraftID+"/reject", key(t), d1.ETag, []byte(`{}`))
		Expect(denied.Code).To(Equal(http.StatusForbidden), denied.Body.String())

		// Closed {} body validation and If-Match enforcement.
		writeToken := issueDraftScopedToken(f, g1.DraftID, "draft.write")
		Expect(draftHTTPRequest(handler, writeToken, http.MethodPost, "/api/v1/drafts/"+g1.DraftID+"/reject", key(t), "", []byte(`{}`)).Code).To(Equal(428))
		Expect(draftHTTPRequest(handler, writeToken, http.MethodPost, "/api/v1/drafts/"+g1.DraftID+"/reject", key(t), d1.ETag, []byte(`{"action":"reject"}`)).Code).To(Equal(400))
		Expect(draftHTTPRequest(handler, writeToken, http.MethodPost, "/api/v1/drafts/"+g1.DraftID+"/reject", key(t), `"draft-0000000000000000000000000000000000000000000000000000000000000000"`, []byte(`{}`)).Code).To(Equal(412))

		// draft.write credential succeeds on POST /drafts/{id}/reject with 200 OK DraftView + ETag.
		postKey := key(t)
		okResp := draftHTTPRequest(handler, writeToken, http.MethodPost, "/api/v1/drafts/"+g1.DraftID+"/reject", postKey, d1.ETag, []byte(`{}`))
		Expect(okResp.Code).To(Equal(http.StatusOK), okResp.Body.String())
		var postEnv struct {
			Data importer.DraftView `json:"data"`
		}
		Expect(json.Unmarshal(okResp.Body.Bytes(), &postEnv)).To(Succeed())
		Expect(postEnv.Data.State).To(Equal("rejected"))
		Expect(okResp.Header().Get("ETag")).To(Equal(postEnv.Data.ETag))

		// Operation receipt records the true POST /api/v1/drafts/{id}/reject route identity.
		receipt, err := f.auth.Operation(ctx, writeToken, postKey)
		Expect(err).NotTo(HaveOccurred())
		Expect(receipt.Original.Method).To(Equal(http.MethodPost))
		Expect(receipt.Original.Target).To(Equal("/api/v1/drafts/" + g1.DraftID + "/reject"))

		// Cross-route idempotency key reuse on PATCH /api/v1/drafts/{id} returns 409 OPERATION_CONFLICT.
		crossConflict := draftHTTPRequest(handler, writeToken, http.MethodPatch, "/api/v1/drafts/"+g1.DraftID, postKey, d1.ETag, []byte(`{"action":"reject"}`))
		Expect(crossConflict.Code).To(Equal(http.StatusConflict), crossConflict.Body.String())
		Expect(crossConflict.Body.String()).To(ContainSubstring("OPERATION_CONFLICT"))

		// Reverse cross-route conflict: PATCH first, then POST .../reject with same key -> 409 OPERATION_CONFLICT.
		g2, _ := pureReadyGeneration(f, nil, nil)
		d2, err := f.core.Draft(ctx, f.token, g2.DraftID)
		Expect(err).NotTo(HaveOccurred())
		patchKey := key(t)
		patchOK := draftHTTPRequest(handler, f.token, http.MethodPatch, "/api/v1/drafts/"+g2.DraftID, patchKey, d2.ETag, []byte(`{"action":"reject"}`))
		Expect(patchOK.Code).To(Equal(http.StatusOK), patchOK.Body.String())
		reverseConflict := draftHTTPRequest(handler, f.token, http.MethodPost, "/api/v1/drafts/"+g2.DraftID+"/reject", patchKey, d2.ETag, []byte(`{}`))
		Expect(reverseConflict.Code).To(Equal(http.StatusConflict), reverseConflict.Body.String())
		Expect(reverseConflict.Body.String()).To(ContainSubstring("OPERATION_CONFLICT"))

		// Direct service-level cross-route error check confirms domain.ErrConflict.
		_, err = f.core.RejectDraftPost(ctx, f.token, patchKey, g2.DraftID, d2.ETag)
		Expect(errors.Is(err, domain.ErrConflict)).To(BeTrue())
	})

	It("F-01 reconciles a pre-upgrade ready draft with invalid stored default_page across Version.DefaultPage, Version.Metadata, and ManifestSHA while leaving draft metadata untouched", func() {
		t := GinkgoT()
		f := newPureImportFixture(t)
		g, _ := pureReadyGeneration(f, nil, nil)
		before, err := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(err).NotTo(HaveOccurred())

		upload := pureDraftUploadEntries(f, g.DraftID, nil, []stagedDraftEntry{
			{Path: "a-guide.html", Kind: "file", Body: "<h1>Guide</h1>"},
			{Path: "index.html", Kind: "file", Body: "<h1>Home</h1>"},
		})
		rk := key(t)
		rawMeta := `{"schema_version":"1.0","document":{"title":"Legacy Replacement"},"content":{"default_page":"missing.html"}}`
		ref := pureDraftMetadata(f, g.DraftID, rk, rawMeta)
		_, err = f.core.ReplaceDraft(ctx, f.token, rk, g.DraftID, before.ETag, upload, ref)
		Expect(err).NotTo(HaveOccurred())

		// Simulate a pre-upgrade ready draft whose stored Metadata and ManifestSHA
		// still carry the unvalidated "missing.html" default_page.
		var legacyMeta []byte
		var legacyManifestSHA string
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			d, err := tx.Draft(g.DraftID)
			if err != nil {
				return err
			}
			var metaMap map[string]any
			Expect(json.Unmarshal(d.Metadata, &metaMap)).To(Succeed())
			metaMap["content"].(map[string]any)["default_page"] = "missing.html"
			legacyMeta, err = json.Marshal(metaMap)
			Expect(err).NotTo(HaveOccurred())
			d.Metadata = legacyMeta
			return tx.UpdateDraft(d, d.Revision)
		})).To(Succeed())
		legacyObj, err := f.store.Put(ctx, bytes.NewReader(legacyMeta), func(tx app.WriteTx, o domain.Object) error {
			d, err := tx.Draft(g.DraftID)
			if err != nil {
				return err
			}
			d.ManifestSHA = o.Hash
			legacyManifestSHA = o.Hash
			return tx.UpdateDraft(d, d.Revision)
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(legacyObj.Hash).To(Equal(legacyManifestSHA))

		cur, err := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(err).NotTo(HaveOccurred())
		Expect(cur.DefaultPage).To(Equal(strTest("missing.html")))

		// PublishDraft must reconcile DefaultPage, Metadata, and ManifestSHA to "index.html"
		// without mutating the draft record's original Metadata or ManifestSHA, and must
		// acquire distinct per-call crash-reclaimable metadata-request:<uuid> import pins
		// (never derived from key) that are cleanly released on return (F-06).
		obs := &pinObserverStore{MemoryStore: f.store, failNextCommit: errors.New("controlled publish retry")}
		obsCore := importer.New(obs, auth.New(obs), obs, staging.New())
		sameKey := key(t)
		_, err = obsCore.PublishDraft(ctx, f.token, sameKey, g.DraftID, cur.ETag)
		Expect(err).To(HaveOccurred())
		_, err = obsCore.PublishDraft(ctx, f.token, sameKey, g.DraftID, cur.ETag)
		Expect(err).NotTo(HaveOccurred())

		var manifestPins []domain.Pin
		for _, p := range obs.acquired {
			if p.Kind == "import" && strings.HasPrefix(p.ID, "metadata-request:") {
				manifestPins = append(manifestPins, p)
			}
		}
		Expect(manifestPins).To(HaveLen(2))
		Expect(manifestPins[0].ID).NotTo(Equal(manifestPins[1].ID))
		for _, p := range manifestPins {
			Expect(p.ID).To(HavePrefix("metadata-request:"))
			Expect(p.ID).NotTo(ContainSubstring(sameKey))
			Expect(obs.released).To(ContainElement(p.ID))
		}

		pubDraft, err := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(err).NotTo(HaveOccurred())
		Expect(pubDraft.State).To(Equal("published"))
		Expect(pubDraft.PublishedVersionID).NotTo(BeNil())

		ver, err := f.store.Version(ctx, *pubDraft.PublishedVersionID)
		Expect(err).NotTo(HaveOccurred())
		Expect(ver.DefaultPage).To(Equal(strTest("index.html")))
		Expect(ver.ManifestSHA).NotTo(Equal(legacyManifestSHA))

		var verMeta struct {
			Content struct {
				DefaultPage *string `json:"default_page"`
			} `json:"content"`
		}
		Expect(json.Unmarshal(ver.Metadata, &verMeta)).To(Succeed())
		Expect(verMeta.Content.DefaultPage).To(Equal(strTest("index.html")))

		var manifestObj domain.Object
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			var err error
			manifestObj, err = tx.Object(ver.ManifestSHA)
			if err != nil {
				return err
			}
			storedDraft, err := tx.Draft(g.DraftID)
			if err != nil {
				return err
			}
			Expect([]byte(storedDraft.Metadata)).To(Equal(legacyMeta))
			Expect(storedDraft.ManifestSHA).To(Equal(legacyManifestSHA))
			return nil
		})).To(Succeed())
		Expect(f.store.Read(ctx, manifestObj, domain.Pin{Kind: "test", OwnerID: ver.ID}, func(r io.ReadSeeker) error {
			raw, err := io.ReadAll(r)
			if err != nil {
				return err
			}
			var manifest struct {
				Content struct {
					DefaultPage *string `json:"default_page"`
				} `json:"content"`
			}
			Expect(json.Unmarshal(raw, &manifest)).To(Succeed())
			Expect(manifest.Content.DefaultPage).To(Equal(strTest("index.html")))
			return nil
		})).To(Succeed())
	})
})
