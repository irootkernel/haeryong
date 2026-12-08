package importer_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httprenderer "haeryong.local/haeryong/internal/adapters/http/renderer"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	auth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

type impMemOriginFS struct {
	fs    *memfs.MemFS
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func newImpMemOriginFS() *impMemOriginFS {
	return &impMemOriginFS{fs: memfs.New(), locks: map[string]*sync.Mutex{}}
}

func (m *impMemOriginFS) Lstat(name string) (fs.FileInfo, error)     { return m.fs.Lstat(name) }
func (m *impMemOriginFS) ReadFile(name string) ([]byte, error)       { return m.fs.ReadFile(name) }
func (m *impMemOriginFS) ReadDir(name string) ([]fs.DirEntry, error) { return m.fs.ReadDir(name) }
func (m *impMemOriginFS) Remove(name string) error                   { return m.fs.Remove(name) }
func (m *impMemOriginFS) Rename(oldpath, newpath string) error       { return m.fs.Rename(oldpath, newpath) }
func (m *impMemOriginFS) Mkdir(name string, perm fs.FileMode) error  { return m.fs.Mkdir(name, perm) }
func (m *impMemOriginFS) OpenFile(name string, flag int, perm fs.FileMode) (origins.File, error) {
	f, err := m.fs.OpenFile(name, flag, perm)
	if err != nil {
		return nil, err
	}
	return f, nil
}
func (m *impMemOriginFS) SyncDir(dir string) error {
	f, err := m.fs.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func (m *impMemOriginFS) Lock(file origins.File) (func(), error) {
	named, ok := file.(interface{ Name() string })
	if !ok {
		return nil, &origins.Error{Reason: origins.ReasonPrivatePath}
	}
	key := named.Name()
	m.mu.Lock()
	l, ok := m.locks[key]
	if !ok {
		l = &sync.Mutex{}
		m.locks[key] = l
	}
	m.mu.Unlock()
	l.Lock()
	return l.Unlock, nil
}

type draftReadDelivery struct {
	Channel string                       `json:"version_id"`
	Session string                       `json:"session_id"`
	Origin  string                       `json:"render_origin"`
	Handoff struct{ URL, Secret string } `json:"handoff"`
}

func draftReadHTTP(f *fixture) (*render.Service, http.Handler) {
	GinkgoHelper()
	originFS := newImpMemOriginFS()
	Expect(originFS.fs.MkdirAll("/mem/origins", 0o700)).To(Succeed())
	renderer, err := render.New(f.store, f.auth, f.store, render.Options{
		Ledger: origins.NewManagerWithFS("/mem/origins", origins.Faults{}, originFS),
		Listen: func(network, address string) (net.Listener, error) {
			return memnet.NewPipeListenerWithAddr(network, address), nil
		},
	})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { Expect(renderer.Shutdown()).To(Succeed()) })
	lazy := render.NewLazy(func() (*render.Service, error) { return renderer, nil })
	h := (&httpv1.Handler{Render: lazy}).DraftPreviewHandler(f.core)
	guarded, err := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{"127.0.0.1:9270"}, Origins: []string{"http://127.0.0.1:9270"}}, h)
	Expect(err).NotTo(HaveOccurred())
	return renderer, guarded
}

func draftReadOpen(h http.Handler, token string, draft importer.DraftView, key string) draftReadDelivery {
	GinkgoHelper()
	w := draftReadRequest(h, token, "POST", "/api/v1/drafts/"+draft.ID+"/render-sessions", key, draft.ETag, []byte(`{"page_path":"read.html"}`))
	Expect(w.Code).To(Equal(201), w.Body.String())
	var response struct {
		Data draftReadDelivery `json:"data"`
	}
	Expect(json.Unmarshal(w.Body.Bytes(), &response)).To(Succeed())
	Expect(response.Data.Session).NotTo(BeEmpty())
	return response.Data
}

func draftReadFrame(renderer *render.Service, d draftReadDelivery) (*httprenderer.Handler, *http.Cookie) {
	GinkgoHelper()
	binding, found := renderer.BindingFor(d.Channel)
	Expect(found).To(BeTrue())
	h := &httprenderer.Handler{Core: renderer, Origin: d.Origin, Binding: binding}
	r := httptest.NewRequest("POST", d.Handoff.URL+"?page="+url.QueryEscape("/read.html"), strings.NewReader(url.Values{"secret": {d.Handoff.Secret}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	Expect(w.Code).To(Equal(200))
	Expect(w.Result().Cookies()).To(HaveLen(1))
	return h, w.Result().Cookies()[0]
}

func draftReadAsset(h http.Handler, d draftReadDelivery, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", d.Origin+"/assets/app.js", nil)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

var _ = It("T806SCOPE01 owner and existing exact draft-write/publish grants read sealed files and recover isolated preview receipts without published-version authority", Label("integration"), func() {
	for _, kind := range []string{"owner", "draft_write", "draft_publish"} {
		By(kind)
		f := newFixture(GinkgoT())
		g, _ := readyGeneration(f, nil, nil)
		draft, err := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(err).NotTo(HaveOccurred())
		renderer, h := draftReadHTTP(f)
		token := f.token
		if kind != "owner" {
			token = draftReadCredential(f, kind, draft.ID, nil).token
		}
		files := fmt.Sprintf("/api/v1/drafts/%s/files?revision=%d", draft.ID, draft.Revision)
		w := draftReadRequest(h, token, "GET", files, "", "", nil)
		Expect(w.Code).To(Equal(200), w.Body.String())
		Expect(w.Body.String()).To(ContainSubstring("nested/next.html"))
		w = draftReadRequest(h, token, "HEAD", files, "", "", nil)
		Expect(w.Code).To(Equal(200))
		Expect(w.Body.Len()).To(BeZero())
		w = draftReadRequest(h, token, "GET", fmt.Sprintf("/api/v1/drafts/%s/file?revision=%d&path=assets/app.js", draft.ID, draft.Revision), "", "", nil)
		Expect(w.Code).To(Equal(200))
		Expect(w.Body.String()).To(ContainSubstring("assets/app.js"))
		key := keyUUID()
		d := draftReadOpen(h, token, draft, key)
		Expect(d.Channel).NotTo(Equal(g.VersionID))
		_, err = f.store.Version(ctx, g.VersionID)
		Expect(errors.Is(err, domain.ErrNotFound)).To(BeTrue())
		replay := draftReadOpen(h, token, draft, key)
		Expect(replay).To(Equal(d))
		receipt := draftReadRequest(h, token, "GET", "/api/v1/operations/"+key, "", "", nil)
		Expect(receipt.Code).To(Equal(200), receipt.Body.String())
		Expect(receipt.Body.String()).To(ContainSubstring(d.Session))
		frame, cookie := draftReadFrame(renderer, d)
		Expect(draftReadAsset(frame, d, cookie).Code).To(Equal(200))
		control := "/api/v1/drafts/" + draft.ID + "/render-sessions/" + d.Session
		Expect(draftReadRequest(h, token, "POST", control+"/renew", "", "", []byte(`{}`)).Code).To(Equal(200))
		Expect(draftReadRequest(h, token, "DELETE", control, "", "", nil).Code).To(Equal(204))
		Expect(renderer.GuardDelivery(ctx, d.Channel, d.Session)).To(HaveOccurred())
	}
})

var _ = It("T806SCOPE02 version-read alone and wrong draft/project grants cannot disclose candidate inventory or open it; stale exact revision stays refused", Label("integration"), func() {
	f := newFixture(GinkgoT())
	g, _ := readyGeneration(f, nil, nil)
	other, _ := readyGeneration(f, nil, nil)
	draft, err := f.core.Draft(ctx, f.token, g.DraftID)
	Expect(err).NotTo(HaveOccurred())
	_, h := draftReadHTTP(f)
	wrongDraft := draftReadCredential(f, "draft_write", other.DraftID, nil)
	readOnly := draftReadCredential(f, "draft_publish", draft.ID, nil)
	wrongProject := draftReadCredential(f, "draft_write", draft.ID, nil)
	projectResult, err := source.New(f.store, f.auth, f.store, nil).Register(ctx, f.token, keyUUID(), "Other scoped project")
	Expect(err).NotTo(HaveOccurred())
	var project struct {
		ID string `json:"project_id"`
	}
	Expect(json.Unmarshal(projectResult.Body, &project)).To(Succeed())
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		p, err := tx.WorkflowPrincipal(readOnly.principal)
		if err != nil {
			return err
		}
		p.Scope.Actions = []string{"version.read"}
		if err := tx.PutWorkflowPrincipal(p); err != nil {
			return err
		}
		p, err = tx.WorkflowPrincipal(wrongProject.principal)
		if err != nil {
			return err
		}
		p.Scope.ProjectIDs = []string{project.ID}
		return tx.PutWorkflowPrincipal(p)
	})).To(Succeed())
	for _, actor := range []draftReadGrant{wrongDraft, readOnly, wrongProject} {
		for _, request := range []struct {
			method, suffix string
			body           []byte
		}{
			{"GET", fmt.Sprintf("/files?revision=%d", draft.Revision), nil},
			{"GET", fmt.Sprintf("/file?revision=%d&path=assets/app.js", draft.Revision), nil},
			{"POST", "/render-sessions", []byte(`{"page_path":"read.html"}`)},
		} {
			w := draftReadRequest(h, actor.token, request.method, "/api/v1/drafts/"+draft.ID+request.suffix, keyUUID(), draft.ETag, request.body)
			Expect(w.Code).To(BeElementOf(403, 404), w.Body.String())
			for _, private := range []string{draft.ID, f.project, "assets/app.js", *draft.PayloadSHA} {
				Expect(w.Body.String()).NotTo(ContainSubstring(private))
			}
		}
	}
	valid := draftReadCredential(f, "draft_publish", draft.ID, nil)
	w := draftReadRequest(h, valid.token, "GET", fmt.Sprintf("/api/v1/drafts/%s/files?revision=%d", draft.ID, draft.Revision+1), "", "", nil)
	Expect(w.Code).To(Equal(412))
	w = draftReadRequest(h, valid.token, "POST", "/api/v1/drafts/"+draft.ID+"/render-sessions", keyUUID(), `"draft-`+strings.Repeat("a", 64)+`"`, []byte(`{"page_path":"read.html"}`))
	Expect(w.Code).To(Equal(412))
	w = draftReadRequest(generationHTTP(f), valid.token, "POST", "/api/v1/generations", keyUUID(), "", []byte(`{"project_id":"`+f.project+`","document_id":null,"base_version_id":null,"intent":"draft","finding_id":"unknown-private-finding","expected_finding_revision":1,"prompt":"explicit","source_selection":{"selections":[]}}`))
	Expect(w.Code).To(Equal(403))
})

var _ = It("T806SCOPE03 revocation expiry and current binding restriction fence file chunks renderer assets renewal and saved receipt reads", Label("integration"), func() {
	for _, change := range []string{"revoke", "expiry", "action", "project"} {
		By(change)
		f := newFixture(GinkgoT())
		g, _ := readyGeneration(f, nil, nil)
		draft, err := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(err).NotTo(HaveOccurred())
		renderer, h := draftReadHTTP(f)
		expires := time.Now().Add(time.Hour)
		grant := draftReadCredential(f, "draft_publish", draft.ID, &expires)
		key := keyUUID()
		d := draftReadOpen(h, grant.token, draft, key)
		frame, cookie := draftReadFrame(renderer, d)
		Expect(draftReadAsset(frame, d, cookie).Code).To(Equal(200))
		Expect(f.core.ReadDraftFile(ctx, grant.token, draft.ID, draft.Revision, "assets/app.js", func(_ importer.ResolvedDraftFile, reader io.ReadSeeker) error {
			one := make([]byte, 1)
			n, err := reader.Read(one)
			Expect(err).NotTo(HaveOccurred())
			Expect(n).To(Equal(1))
			switch change {
			case "revoke":
				_, err = f.auth.RevokeWorkflowGrant(ctx, f.token, keyUUID(), grant.binding)
			case "expiry":
				f.auth.Now = func() time.Time { return expires.Add(time.Second) }
			default:
				err = f.store.Write(ctx, func(tx app.WriteTx) error {
					p, err := tx.WorkflowPrincipal(grant.principal)
					if err != nil {
						return err
					}
					if change == "action" {
						p.Scope.Actions = []string{"version.read"}
					} else {
						p.Scope.ProjectIDs = nil
					}
					return tx.PutWorkflowPrincipal(p)
				})
			}
			Expect(err).NotTo(HaveOccurred())
			n, err = reader.Read(one)
			Expect(n).To(BeZero())
			Expect(err).To(HaveOccurred())
			return err
		})).To(HaveOccurred())
		Expect(draftReadAsset(frame, d, cookie).Code).NotTo(Equal(200))
		Expect(renderer.GuardDelivery(ctx, d.Channel, d.Session)).To(HaveOccurred())
		control := "/api/v1/drafts/" + draft.ID + "/render-sessions/" + d.Session
		Expect(draftReadRequest(h, grant.token, "POST", control+"/renew", "", "", []byte(`{}`)).Code).NotTo(Equal(200))
		Expect(draftReadRequest(h, grant.token, "GET", "/api/v1/operations/"+key, "", "", nil).Code).NotTo(Equal(200))
		Expect(draftReadRequest(h, grant.token, "GET", fmt.Sprintf("/api/v1/drafts/%s/files?revision=%d", draft.ID, draft.Revision), "", "", nil).Code).NotTo(Equal(200))
		Expect(draftReadRequest(h, grant.token, "POST", "/api/v1/drafts/"+draft.ID+"/render-sessions", keyUUID(), draft.ETag, []byte(`{"page_path":"read.html"}`)).Code).NotTo(Equal(201))
	}
})

var _ = It("T806SCOPE04/PREVIEW01 current candidate lifecycle and reject fence exact grants, renderer delivery, and receipts while owned session close remains available after Trash", Label("integration"), func() {
	f := newFixture(GinkgoT())
	document, base := f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "old complete directory"), keyUUID())
	g, driver := readyGeneration(f, &document, &base)
	draft, err := f.core.Draft(ctx, f.token, g.DraftID)
	Expect(err).NotTo(HaveOccurred())
	files, err := f.core.DraftFiles(ctx, f.token, g.DraftID, draft.Revision, "")
	Expect(err).NotTo(HaveOccurred())
	Expect(files.Items).To(HaveLen(6))

	renderer, h := draftReadHTTP(f)
	grant := draftReadCredential(f, "draft_write", draft.ID, nil)
	key := keyUUID()
	d := draftReadOpen(h, grant.token, draft, key)
	frame, cookie := draftReadFrame(renderer, d)
	Expect(draftReadAsset(frame, d, cookie).Code).To(Equal(200))

	lifecycleRaceChange(f, document, "trash")
	Expect(draftReadAsset(frame, d, cookie).Code).NotTo(Equal(200))
	control := "/api/v1/drafts/" + draft.ID + "/render-sessions/" + d.Session
	Expect(draftReadRequest(h, grant.token, "POST", control+"/renew", "", "", []byte(`{}`)).Code).NotTo(Equal(200))
	Expect(draftReadRequest(h, grant.token, "GET", "/api/v1/operations/"+key, "", "", nil).Code).NotTo(Equal(200))
	Expect(draftReadRequest(h, grant.token, "GET", fmt.Sprintf("/api/v1/drafts/%s/files?revision=%d", draft.ID, draft.Revision), "", "", nil).Code).To(Equal(404))
	// A different principal cannot close even a known session tuple.
	Expect(draftReadRequest(h, f.token, "DELETE", control, "", "", nil).Code).NotTo(Equal(204))
	Expect(draftReadRequest(h, grant.token, "DELETE", control, "", "", nil).Code).To(Equal(204))

	lifecycleRaceChange(f, document, "restore")
	_, err = f.core.RejectDraft(ctx, f.token, keyUUID(), draft.ID, draft.ETag)
	Expect(err).NotTo(HaveOccurred())
	_, err = f.core.DraftFiles(ctx, f.token, draft.ID, draft.Revision, "")
	Expect(err).To(HaveOccurred())
	_, err = f.store.Version(ctx, g.VersionID)
	Expect(errors.Is(err, domain.ErrNotFound)).To(BeTrue())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
})

var _ = It("T806SCOPE05 shared current-credential checks preserve published owner and workflow delivery and still end revoked delivery", Label("integration"), func() {
	for _, kind := range []string{"owner", "workflow"} {
		By(kind)
		f := newFixture(GinkgoT())
		_, version := f.imported(GinkgoT(), f.sealed(GinkgoT(), nil, "published read"), keyUUID())
		renderer, _ := draftReadHTTP(f)
		token := f.token
		binding := keyUUID()
		if kind == "workflow" {
			var err error
			token, err = sec.Secret()
			Expect(err).NotTo(HaveOccurred())
			_, err = f.auth.IssueWorkflowGrant(ctx, f.token, keyUUID(), auth.WorkflowGrantRequest{BindingID: binding, CredentialID: keyUUID(), TokenVerifier: sec.Verifier("workflow", token), Workflow: "generation", ProjectID: f.project, VersionIDs: []string{version}})
			Expect(err).NotTo(HaveOccurred())
		}
		key := keyUUID()
		opened, err := renderer.Open(ctx, token, key, version)
		Expect(err).NotTo(HaveOccurred())
		var d draftReadDelivery
		Expect(json.Unmarshal(opened.Body, &d)).To(Succeed())
		Expect(d.Channel).To(Equal(version))
		frame, cookie := draftReadFrame(renderer, d)
		r := httptest.NewRequest("GET", d.Origin+"/hello.html", nil)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		frame.ServeHTTP(w, r)
		Expect(w.Code).To(Equal(200))
		_, err = renderer.Renew(ctx, token, version, d.Session)
		Expect(err).NotTo(HaveOccurred())
		_, err = f.auth.Operation(ctx, token, key)
		Expect(err).NotTo(HaveOccurred())
		if kind == "workflow" {
			_, err = f.auth.RevokeWorkflowGrant(ctx, f.token, keyUUID(), binding)
			Expect(err).NotTo(HaveOccurred())
			Expect(renderer.GuardDelivery(ctx, version, d.Session)).To(HaveOccurred())
		} else {
			closed, err := renderer.Close(ctx, token, version, d.Session)
			Expect(err).NotTo(HaveOccurred())
			Expect(closed.Status).To(Equal(204))
		}
	}
})
