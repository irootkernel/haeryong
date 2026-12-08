package source_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpsource "haeryong.local/haeryong/internal/adapters/http/source"
	config "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type memCaptureFiles struct {
	mu      sync.RWMutex
	files   map[string]map[string][]byte
	removed map[string]bool
	opens   int
	after   func()
}

func newMemCaptureFiles() *memCaptureFiles {
	return &memCaptureFiles{
		files:   map[string]map[string][]byte{},
		removed: map[string]bool{},
	}
}

func (m *memCaptureFiles) set(root, rel string, body []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.removed, root)
	if m.files[root] == nil {
		m.files[root] = map[string][]byte{}
	}
	m.files[root][rel] = append([]byte(nil), body...)
}

func (m *memCaptureFiles) removeRoot(root string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.files, root)
	m.removed[root] = true
}

func (m *memCaptureFiles) Open(_ context.Context, root, rel string) (io.ReadCloser, error) {
	m.mu.Lock()
	if m.removed[root] {
		m.mu.Unlock()
		return nil, os.ErrNotExist
	}
	body, ok := m.files[root][rel]
	if !ok {
		m.mu.Unlock()
		return nil, os.ErrNotExist
	}
	copied := append([]byte(nil), body...)
	m.opens++
	fn := m.after
	m.mu.Unlock()
	if fn != nil {
		fn()
	}
	return io.NopCloser(bytes.NewReader(copied)), nil
}

type funcCaptureFiles struct {
	open func(context.Context, string, string) (io.ReadCloser, error)
}

func (r funcCaptureFiles) Open(ctx context.Context, root, path string) (io.ReadCloser, error) {
	return r.open(ctx, root, path)
}

type fakeSelectionGitReader struct {
	mu         sync.Mutex
	refs       map[string]string
	blobs      map[string]map[string][]byte
	offline    bool
	reads      int
	afterFirst func()
}

func (r *fakeSelectionGitReader) ResolveRevision(_ context.Context, _, rev string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.offline {
		return source.ErrInvalidRoot
	}
	if _, ok := r.blobs[rev]; !ok {
		return source.ErrObjectMissing
	}
	return nil
}

func (r *fakeSelectionGitReader) ResolveHead(_ context.Context, _ string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.offline {
		return "", source.ErrInvalidRoot
	}
	if rev, ok := r.refs["HEAD"]; ok {
		return rev, nil
	}
	return "", source.ErrObjectMissing
}

func (r *fakeSelectionGitReader) ResolveRef(_ context.Context, _, sel string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.offline {
		return "", source.ErrInvalidRoot
	}
	if rev, ok := r.refs[sel]; ok {
		return rev, nil
	}
	if _, ok := r.blobs[sel]; ok {
		return sel, nil
	}
	return "", source.ErrObjectMissing
}

func (r *fakeSelectionGitReader) ChangedPaths(_ context.Context, _, _, _ string, _ []string) ([]string, error) {
	return nil, nil
}

func (r *fakeSelectionGitReader) ReadBlob(_ context.Context, _, rev, rel string) (io.ReadCloser, error) {
	r.mu.Lock()
	if r.offline {
		r.mu.Unlock()
		return nil, source.ErrInvalidRoot
	}
	body, ok := r.blobs[rev][rel]
	if !ok {
		r.mu.Unlock()
		return nil, source.ErrObjectMissing
	}
	copied := append([]byte(nil), body...)
	r.reads++
	reads := r.reads
	fn := r.afterFirst
	r.mu.Unlock()
	if reads == 1 && fn != nil {
		fn()
	}
	return io.NopCloser(bytes.NewReader(copied)), nil
}

type countedUnitBytes struct {
	source.CaptureBytes
	reads int
}

func (b *countedUnitBytes) Read(ctx context.Context, o domain.Object, p domain.Pin, consume func(io.ReadSeeker) error) error {
	b.reads++
	return b.CaptureBytes.Read(ctx, o, p, consume)
}

func unitManagedFixture(retention string) (*vFixture, *memCaptureFiles, string, string) {
	f := newVerificationFixture(GinkgoT())
	h, e := f.store.Health(context.Background())
	Expect(e).NotTo(HaveOccurred())
	f.project = h.Library.UnfiledProjectID
	root := "/mem/managed-source/" + sid()
	id := "managed-source"
	mapping, _ := json.Marshal(domain.ManagedSourceMapping{SourceID: id, Kind: "files", RootPath: root, RetentionMode: retention, ProviderIDs: []string{"codex"}})
	f.configure(string(mapping))
	files := newMemCaptureFiles()
	f.core.Files = files
	return f, files, root, id
}

func unitCaptureID(r domain.Response) string {
	var v map[string]any
	Expect(json.Unmarshal(r.Body, &v)).To(Succeed())
	return v["capture_id"].(string)
}

func unitUpdateConfig(f *vFixture, change func(map[string]any)) {
	GinkgoHelper()
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		c, e := tx.Configuration()
		if e != nil {
			return e
		}
		var v map[string]any
		if e = json.Unmarshal(c.Value, &v); e != nil {
			return e
		}
		change(v)
		c.Value, _ = json.Marshal(v)
		return tx.SetConfiguration(c, c.Revision)
	})).To(Succeed())
}

func unitSeedScopedSourceReader(f *vFixture) string {
	GinkgoHelper()
	token, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	principal := sid()
	scope := domain.CredentialScope{Kind: "workflow", Actions: []string{"version.read", "source.read"}, ProjectIDs: []string{f.project}, VersionIDs: []string{f.version}}
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		if e := tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: principal, BindingID: principal, Active: true, Scope: scope, Revision: 1}); e != nil {
			return e
		}
		if e := tx.PutWorkflowSelection(domain.WorkflowSelection{BindingID: principal, PrincipalID: principal, ProjectID: f.project, ProviderID: "codex", SourceSelection: []byte(`{}`)}, 0); e != nil {
			return e
		}
		l, e := tx.Library()
		if e != nil {
			return e
		}
		p, e := tx.Scope(f.project)
		if e != nil {
			return e
		}
		return tx.PutScopedCredential(domain.ScopedCredential{
			ID:                principal,
			PrincipalID:       principal,
			TokenHash:         sec.Verifier("workflow", token),
			AuthEpoch:         l.AuthEpoch,
			Scope:             scope,
			MutationProjectID: f.project,
			Permissions:       map[string]int64{f.project: p.Project.PermissionsRevision},
			ConfigRevision:    p.ConfigRevision,
			CreatedAt:         time.Now().UTC().Truncate(time.Millisecond),
			Revision:          1,
		})
	})).To(Succeed())
	return token
}

var _ = Describe("managed source capture unit semantics", Label("unit"), func() {
	It("SCAP02 selected snapshots preserve exact streamed bytes offline without producing any input observation", func() {
		f, files, root, id := unitManagedFixture("selected_snapshot")
		body := strings.Repeat("arbitrary source\x00\xff\r\n", 1024)
		files.set(root, "file.unknown", []byte(body))
		r, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "file.unknown"))
		Expect(e).NotTo(HaveOccurred())
		view, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(r), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(view["complete"]).To(BeTrue())
		rows := view["items"].([]domain.SourceCaptureRead)
		Expect(rows).To(HaveLen(1))
		Expect(rows[0].Hash).To(Equal(vsha([]byte(body))))
		files.removeRoot(root)
		var got []byte
		Expect(f.core.ReadCaptured(context.Background(), f.token, rows[0].ID, func(_ domain.SourceCaptureRead, r io.ReadSeeker) error {
			var e error
			got, e = io.ReadAll(r)
			return e
		})).To(Succeed())
		Expect(got).To(Equal([]byte(body)))
		pinned := managedRequest(id, "file.unknown")
		pinned.SourceMode = "pinned"
		pinned.Selections[0].Paths[0].ReadID = rows[0].ID
		reused, e := f.core.Capture(context.Background(), f.token, sid(), f.project, pinned)
		Expect(e).NotTo(HaveOccurred())
		reusedView, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(reused), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(reusedView["complete"]).To(BeTrue())
		Expect(reusedView["items"].([]domain.SourceCaptureRead)[0].Hash).To(Equal(rows[0].Hash))
		Expect(f.store.Provider.Inputs).To(BeEmpty())
		r, e = f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "file.unknown"))
		Expect(e).NotTo(HaveOccurred())
		view, e = f.core.CaptureView(context.Background(), f.token, unitCaptureID(r), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(view["complete"]).To(BeFalse())
		Expect(view["target_set_id"]).To(BeNil())
	})

	It("SCAP03 detached policy change fails atomic publication and preserves the full selected denominator", func() {
		f, files, root, id := unitManagedFixture("reference_only")
		files.set(root, "one", []byte("one"))
		files.set(root, "two", []byte("two"))
		f.core.Fault = func(stage string) error {
			if stage == "capture_before_commit" {
				mapping, _ := json.Marshal(domain.ManagedSourceMapping{SourceID: id, Kind: "files", RootPath: root, RetentionMode: "reference_only", ProviderIDs: []string{}})
				f.configure(string(mapping))
			}
			return nil
		}
		key := sid()
		response, e := f.core.Capture(context.Background(), f.token, key, f.project, managedRequest(id, "one", "two"))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(412))
		owner, e := f.auth.Authenticate(context.Background(), f.token)
		Expect(e).NotTo(HaveOccurred())
		receipt, e := f.store.Receipt(context.Background(), domain.OperationKey{PrincipalID: owner.PrincipalID, OperationID: key})
		Expect(e).NotTo(HaveOccurred())
		var normalized map[string]string
		Expect(json.Unmarshal(receipt.Normalization, &normalized)).To(Succeed())
		view, e := f.core.CaptureView(context.Background(), f.token, normalized["capture_id"], "")
		Expect(e).NotTo(HaveOccurred())
		Expect(view["complete"]).To(BeFalse())
		Expect(view["target_set_id"]).To(BeNil())
		Expect(view["reason"]).To(Equal("config_changed"))
		rows := view["items"].([]domain.SourceCaptureRead)
		Expect(rows).To(HaveLen(2))
		paths := []string{}
		for _, r := range rows {
			var location struct {
				Path string `json:"path"`
			}
			Expect(json.Unmarshal(r.LocationJSON, &location)).To(Succeed())
			paths = append(paths, location.Path)
			Expect(r.Availability).To(Equal("unavailable"))
			Expect(r.Reason).To(Equal("capture_not_completed"))
		}
		Expect(paths).To(ConsistOf("one", "two"))
		denied := managedRequest(id, "one")
		denied.ProviderID = "codex"
		_, e = f.core.Capture(context.Background(), f.token, sid(), f.project, denied)
		Expect(e).To(MatchError(domain.ErrDenied))
	})

	It("SCAP05 Git current resolves once to immutable revision while pinned and metadata diff remain exact after branch motion and offline", func() {
		f, _, root, id := unitManagedFixture("selected_snapshot")
		oldRev := strings.Repeat("a", 40)
		newRev := strings.Repeat("b", 40)
		git := &fakeSelectionGitReader{
			refs: map[string]string{"selected": oldRev, "HEAD": oldRev},
			blobs: map[string]map[string][]byte{
				oldRev: {"file": []byte("old\x00bytes\r\n")},
				newRev: {"file": []byte("new bytes\n")},
			},
		}
		mapping, _ := json.Marshal(domain.ManagedSourceMapping{SourceID: id, Kind: "git", RootPath: root, RepoID: "fixture", RetentionMode: "selected_snapshot", ProviderIDs: []string{"codex"}})
		f.configure(string(mapping))
		f.core.Reader = git
		request := managedRequest(id, "file")
		request.Selections[0].Revision = "selected"
		first, e := f.core.Capture(context.Background(), f.token, sid(), f.project, request)
		Expect(e).NotTo(HaveOccurred())
		git.refs["selected"] = newRev
		git.refs["HEAD"] = newRev
		second, e := f.core.Capture(context.Background(), f.token, sid(), f.project, request)
		Expect(e).NotTo(HaveOccurred())
		request.SourceMode = "pinned"
		request.Selections[0].Revision = oldRev
		third, e := f.core.Capture(context.Background(), f.token, sid(), f.project, request)
		Expect(e).NotTo(HaveOccurred())
		view, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(first), "")
		Expect(e).NotTo(HaveOccurred())
		row := view["items"].([]domain.SourceCaptureRead)[0]
		Expect(string(row.SourceJSON)).To(ContainSubstring(oldRev))
		Expect(row.Hash).To(Equal(vsha([]byte("old\x00bytes\r\n"))))
		pinned, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(third), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(pinned["items"].([]domain.SourceCaptureRead)[0].Hash).To(Equal(row.Hash))
		git.offline = true
		diff, e := f.core.CompareCaptures(context.Background(), f.token, unitCaptureID(first), unitCaptureID(second), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(diff["changes"]).To(HaveLen(1))
		Expect(diff["semantic_verdict"]).To(BeNil())
		Expect(diff["next_cursor"]).To(BeNil())
		same, e := f.core.CompareCaptures(context.Background(), f.token, unitCaptureID(first), unitCaptureID(third), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(same["changes"]).To(BeEmpty())
		Expect(f.core.ReadCaptured(context.Background(), f.token, row.ID, func(_ domain.SourceCaptureRead, r io.ReadSeeker) error {
			body, e := io.ReadAll(r)
			Expect(body).To(Equal([]byte("old\x00bytes\r\n")))
			return e
		})).To(Succeed())
		unavailable, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "file"))
		Expect(e).NotTo(HaveOccurred())
		v, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(unavailable), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(v["complete"]).To(BeFalse())
		Expect(v["target_set_id"]).To(BeNil())
	})

	It("SCAP06 reference-only rereads exact approved bytes without incidental retention and revocation fences the consumer", func() {
		f, files, root, id := unitManagedFixture("reference_only")
		body := []byte("arbitrary file bytes\x00\xff")
		files.set(root, "file", body)
		r, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "file"))
		Expect(e).NotTo(HaveOccurred())
		view, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(r), "")
		Expect(e).NotTo(HaveOccurred())
		row := view["items"].([]domain.SourceCaptureRead)[0]
		Expect(row.Availability).To(Equal("unavailable"))
		Expect(row.Reason).To(Equal("not_retained"))
		var object domain.Object
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error { var e error; object, e = tx.Object(row.Hash); return e })).To(Succeed())
		Expect(f.store.Collect(context.Background(), object)).To(Succeed())
		Expect(f.core.ReadCaptured(context.Background(), f.token, row.ID, func(r domain.SourceCaptureRead, stream io.ReadSeeker) error {
			Expect(r.BytesOrigin).To(Equal("approved_source"))
			actual, e := io.ReadAll(stream)
			Expect(actual).To(Equal(body))
			return e
		})).To(Succeed())
		files.set(root, "file", []byte("different"))
		called := false
		e = f.core.ReadCaptured(context.Background(), f.token, row.ID, func(domain.SourceCaptureRead, io.ReadSeeker) error { called = true; return nil })
		Expect(e).To(MatchError(source.ErrSourceChanged))
		Expect(called).To(BeFalse())
		files.set(root, "file", body)
		e = f.core.ReadCaptured(context.Background(), f.token, row.ID, func(_ domain.SourceCaptureRead, stream io.ReadSeeker) error {
			f.configure(`{"source_id":"replacement","kind":"files","root_path":"` + root + `","retention_mode":"reference_only","provider_ids":[]}`)
			_, e := io.ReadAll(stream)
			return e
		})
		Expect(e).NotTo(Succeed())
	})

	It("SCAP07 incomplete selection preserves every path and reason and inspection/replay performs no new source reads", func() {
		f, files, root, id := unitManagedFixture("selected_snapshot")
		files.set(root, "present", []byte("actual selected bytes"))
		key := sid()
		request := managedRequest(id, "present", "missing")
		response, e := f.core.Capture(context.Background(), f.token, key, f.project, request)
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(201))
		capture := unitCaptureID(response)
		files.removeRoot(root)
		view, e := f.core.CaptureView(context.Background(), f.token, capture, "")
		Expect(e).NotTo(HaveOccurred())
		Expect(view["complete"]).To(BeFalse())
		Expect(view["target_set_id"]).To(BeNil())
		rows := view["items"].([]domain.SourceCaptureRead)
		Expect(rows).To(HaveLen(2))
		reasons := map[string]string{}
		for _, row := range rows {
			var loc struct {
				Path string `json:"path"`
			}
			Expect(json.Unmarshal(row.LocationJSON, &loc)).To(Succeed())
			reasons[loc.Path] = row.Reason
			Expect(row.Availability).To(Equal("unavailable"))
		}
		Expect(reasons["missing"]).To(Equal("missing_source"))
		Expect(reasons["present"]).To(Equal("capture_not_completed"))
		replay, e := f.core.Capture(context.Background(), f.token, key, f.project, request)
		Expect(e).NotTo(HaveOccurred())
		Expect(replay).To(Equal(response))
	})

	It("SCAP08 scoped capture views/reads/diffs and saved receipts hide foreign project/version and revoked source existence", func() {
		f, files, root, id := unitManagedFixture("selected_snapshot")
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"f.txt"}`, "", nil)
		mapping, _ := json.Marshal(domain.ManagedSourceMapping{SourceID: id, Kind: "files", RootPath: root, RetentionMode: "selected_snapshot", ProviderIDs: []string{}})
		f.configure(string(mapping))
		files.set(root, "secret", []byte("private snippet"))
		request := managedRequest(id, "secret")
		request.VersionID = f.version
		scoped := unitSeedScopedSourceReader(f)
		key := sid()
		r, e := f.core.Capture(context.Background(), scoped, key, f.project, request)
		Expect(e).NotTo(HaveOccurred())
		view, e := f.core.CaptureView(context.Background(), scoped, unitCaptureID(r), "")
		Expect(e).NotTo(HaveOccurred())
		read := view["items"].([]domain.SourceCaptureRead)[0]
		receipt, e := f.auth.Operation(context.Background(), scoped, key)
		Expect(e).NotTo(HaveOccurred())
		Expect(receipt.Response.Status).To(Equal(201))
		foreign := request
		foreign.VersionID = sid()
		_, e = f.core.Capture(context.Background(), scoped, sid(), f.project, foreign)
		Expect(e).To(MatchError(domain.ErrNotFound))
		f.configure(`{"source_id":"other","kind":"files","root_path":"` + root + `","retention_mode":"selected_snapshot","provider_ids":[]}`)
		hidden, e := f.core.CaptureView(context.Background(), scoped, unitCaptureID(r), "")
		Expect(e).To(MatchError(domain.ErrNotFound))
		Expect(hidden).To(BeNil())
		called := false
		e = f.core.ReadCaptured(context.Background(), scoped, read.ID, func(domain.SourceCaptureRead, io.ReadSeeker) error { called = true; return nil })
		Expect(e).To(MatchError(domain.ErrNotFound))
		Expect(called).To(BeFalse())
		_, e = f.core.CompareCaptures(context.Background(), scoped, unitCaptureID(r), unitCaptureID(r), "")
		Expect(e).To(MatchError(domain.ErrNotFound))
		_, e = f.auth.Operation(context.Background(), scoped, key)
		Expect(e).To(MatchError(domain.ErrNotFound))
	})

	It("SCAP14 branch movement between selected Git reads cannot retarget one capture and historical intent never forces current", func() {
		f, _, root, id := unitManagedFixture("selected_snapshot")
		oldRev := strings.Repeat("1", 40)
		newRev := strings.Repeat("2", 40)
		git := &fakeSelectionGitReader{
			refs: map[string]string{"selected": oldRev},
			blobs: map[string]map[string][]byte{
				oldRev: {"one": []byte("old one"), "two": []byte("old two")},
				newRev: {"one": []byte("new one"), "two": []byte("new two")},
			},
		}
		git.afterFirst = func() {
			git.mu.Lock()
			git.refs["selected"] = newRev
			git.mu.Unlock()
		}
		mapping, _ := json.Marshal(domain.ManagedSourceMapping{SourceID: id, Kind: "git", RootPath: root, RepoID: "fixture", RetentionMode: "selected_snapshot", ProviderIDs: []string{}})
		f.configure(string(mapping))
		f.core.Reader = git
		request := managedRequest(id, "one", "two")
		request.Selections[0].Revision = "selected"
		r, e := f.core.Capture(context.Background(), f.token, sid(), f.project, request)
		Expect(e).NotTo(HaveOccurred())
		view, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(r), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(view["complete"]).To(BeTrue())
		Expect(git.reads).To(Equal(2))
		for _, read := range view["items"].([]domain.SourceCaptureRead) {
			Expect(string(read.SourceJSON)).To(ContainSubstring(oldRev))
			var location struct {
				Path string `json:"path"`
			}
			Expect(json.Unmarshal(read.LocationJSON, &location)).To(Succeed())
			Expect(read.Hash).To(Equal(vsha([]byte("old " + location.Path))))
		}
		unitUpdateConfig(f, func(v map[string]any) {
			v["projects"].(map[string]any)[f.project].(map[string]any)["source_mode_default"] = "current"
		})
		request.SourceMode = ""
		request.SourceIntent = "historical"
		r, e = f.core.Capture(context.Background(), f.token, sid(), f.project, request)
		Expect(e).NotTo(HaveOccurred())
		view, e = f.core.CaptureView(context.Background(), f.token, unitCaptureID(r), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(view["complete"]).To(BeFalse())
		request.SourceMode = "current"
		r, e = f.core.Capture(context.Background(), f.token, sid(), f.project, request)
		Expect(e).NotTo(HaveOccurred())
		view, e = f.core.CaptureView(context.Background(), f.token, unitCaptureID(r), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(view["complete"]).To(BeTrue())
		for _, read := range view["items"].([]domain.SourceCaptureRead) {
			Expect(string(read.SourceJSON)).To(ContainSubstring(newRev))
		}
	})

	It("SCAP17 policy revocation during detached first read prevents later managed reads and preserves the original unconsumed denominator", func() {
		f, files, root, id := unitManagedFixture("reference_only")
		files.set(root, "one", []byte("one"))
		files.set(root, "two", []byte("two"))
		files.after = func() {
			files.mu.Lock()
			files.after = nil
			files.mu.Unlock()
			f.configure(`{"source_id":"replacement","kind":"files","root_path":"` + root + `","retention_mode":"reference_only","provider_ids":[]}`)
		}
		key := sid()
		response, e := f.core.Capture(context.Background(), f.token, key, f.project, managedRequest(id, "one", "two"))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(412))
		Expect(files.opens).To(Equal(1))
		owner := ownerPrincipal(f)
		receipt, e := f.store.Receipt(context.Background(), domain.OperationKey{PrincipalID: owner, OperationID: key})
		Expect(e).NotTo(HaveOccurred())
		var ids map[string]string
		Expect(json.Unmarshal(receipt.Normalization, &ids)).To(Succeed())
		var rows []domain.SourceCaptureRead
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			var e error
			rows, e = tx.SourceCaptureReads(ids["capture_id"], "", 64)
			return e
		})).To(Succeed())
		Expect(rows).To(HaveLen(2))
		Expect(rows).To(ContainElement(And(HaveField("Availability", "unavailable"), HaveField("Reason", "not_read"))))
		for _, r := range rows {
			Expect(r.Hash).To(BeEmpty())
		}
	})

	It("SCAP22 captured read and exact-byte diff inventories paginate without rereading offline sources or losing selected units", func() {
		f, files, root, id := unitManagedFixture("selected_snapshot")
		paths := []string{}
		for n := 0; n < 67; n++ {
			path := fmt.Sprintf("file-%03d", n)
			paths = append(paths, path)
			files.set(root, path, []byte("old "+path))
		}
		first, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, paths...))
		Expect(e).NotTo(HaveOccurred())
		for _, path := range paths {
			files.set(root, path, []byte("new "+path))
		}
		second, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, paths...))
		Expect(e).NotTo(HaveOccurred())
		files.removeRoot(root)
		page, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(first), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(page["items"]).To(HaveLen(64))
		cursor := page["next_cursor"].(string)
		last, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(first), cursor)
		Expect(e).NotTo(HaveOccurred())
		Expect(last["items"]).To(HaveLen(3))
		Expect(last["next_cursor"]).To(BeNil())
		diff, e := f.core.CompareCaptures(context.Background(), f.token, unitCaptureID(first), unitCaptureID(second), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(diff["changes"]).To(HaveLen(64))
		next := diff["next_cursor"].(string)
		tail, e := f.core.CompareCaptures(context.Background(), f.token, unitCaptureID(first), unitCaptureID(second), next)
		Expect(e).NotTo(HaveOccurred())
		Expect(tail["changes"]).To(HaveLen(3))
		Expect(tail["next_cursor"]).To(BeNil())
		seen := map[string]bool{}
		for _, p := range []map[string]any{diff, tail} {
			for _, row := range p["changes"].([]domain.SourceCaptureDelta) {
				key := string(row.Location)
				Expect(seen[key]).To(BeFalse())
				seen[key] = true
				Expect(row.Before.Hash).NotTo(Equal(row.After.Hash))
			}
		}
		Expect(seen).To(HaveLen(67))
		_, e = f.core.CompareCaptures(context.Background(), f.token, unitCaptureID(second), unitCaptureID(first), next)
		Expect(e).To(MatchError(domain.ErrInvalidTarget))
	})

	It("SCAP23 a pinned retained read cannot cross projects under a reused source ID/path and a broader provider disclosure choice", func() {
		f, files, root, id := unitManagedFixture("selected_snapshot")
		files.set(root, "file", []byte("project A source; never disclosed to codex"))
		mapping := domain.ManagedSourceMapping{SourceID: id, Kind: "files", RootPath: root, RetentionMode: "selected_snapshot", ProviderIDs: []string{}}
		raw, _ := json.Marshal(mapping)
		f.configure(string(raw))
		first, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "file"))
		Expect(e).NotTo(HaveOccurred())
		view, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(first), "")
		Expect(e).NotTo(HaveOccurred())
		read := view["items"].([]domain.SourceCaptureRead)[0]
		other := sid()
		otherRoot := "/mem/other-root/" + sid()
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			if e := tx.CreateProject(domain.Project{ID: other, Name: "Other scope"}); e != nil {
				return e
			}
			cfg, e := tx.Configuration()
			if e != nil {
				return e
			}
			var value map[string]any
			if e = json.Unmarshal(cfg.Value, &value); e != nil {
				return e
			}
			value["projects"].(map[string]any)[other] = map[string]any{"sources": []domain.ManagedSourceMapping{{SourceID: id, Kind: "files", RootPath: otherRoot, RetentionMode: "selected_snapshot", ProviderIDs: []string{"codex"}}}}
			cfg.Value, _ = json.Marshal(value)
			return tx.SetConfiguration(cfg, cfg.Revision)
		})).To(Succeed())
		counter := &countedUnitBytes{CaptureBytes: f.store}
		f.core.Bytes = counter
		request := managedRequest(id, "file")
		request.SourceMode = "pinned"
		request.ProviderID = "codex"
		request.Selections[0].Paths[0].ReadID = read.ID
		response, e := f.core.Capture(context.Background(), f.token, sid(), other, request)
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(403))
		Expect(counter.reads).To(BeZero())
		version, document, set := sid(), sid(), sid()
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			if e := tx.CreateDocument(domain.Document{ID: document, ProjectID: other, Title: "Scoped version"}); e != nil {
				return e
			}
			if e := tx.CreateContentSet(set, vsha(nil)); e != nil {
				return e
			}
			if e := tx.SealContentSet(set); e != nil {
				return e
			}
			if e := tx.PutVersion(domain.Version{ID: version, DocumentID: document, ContentSetID: set, Title: "Scoped version", ViewerProfile: "html_js_v1", SourceBasis: "unverified", PayloadSHA: vsha(nil), ManifestSHA: vsha(nil)}); e != nil {
				return e
			}
			return tx.PublishVersion(version, 1)
		})).To(Succeed())
		otherFixture := *f
		otherFixture.project = other
		otherFixture.version = version
		scoped := unitSeedScopedSourceReader(&otherFixture)
		request.VersionID = version
		handler := httpsource.New(f.core)
		var failures []map[string]any
		var requestIDs []string
		for _, readID := range []string{read.ID, sid()} {
			request.Selections[0].Paths[0].ReadID = readID
			raw, _ := json.Marshal(request)
			key := sid()
			req := httptest.NewRequest("POST", "/api/v1/projects/"+other+"/source-captures", strings.NewReader(string(raw)))
			req.Header.Set("Authorization", "Bearer "+scoped)
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Idempotency-Key", key)
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			Expect(rec.Code).To(Equal(404))
			var body map[string]any
			Expect(json.Unmarshal(rec.Body.Bytes(), &body)).To(Succeed())
			requestID, ok := body["request_id"].(string)
			Expect(ok).To(BeTrue())
			Expect(requestID).NotTo(BeEmpty())
			requestIDs = append(requestIDs, requestID)
			delete(body, "request_id")
			failures = append(failures, body)
			Expect(rec.Body.String()).NotTo(ContainSubstring(read.Hash))
			Expect(rec.Body.String()).NotTo(ContainSubstring("snapshot_sha256"))
		}
		Expect(failures[0]).To(Equal(failures[1]))
		Expect(requestIDs[0]).NotTo(Equal(requestIDs[1]))
		Expect(counter.reads).To(BeZero())
	})

	It("SCAP27 an accepted unconfigured capture has no aggregate deadline and survives lost caller context", func() {
		f, _, _, id := unitManagedFixture("selected_snapshot")
		caller, cancel := context.WithCancel(context.Background())
		defer cancel()
		calls := 0
		f.core.Files = funcCaptureFiles{open: func(ctx context.Context, _, _ string) (io.ReadCloser, error) {
			_, bounded := ctx.Deadline()
			Expect(bounded).To(BeFalse())
			cancel()
			Expect(ctx.Err()).NotTo(HaveOccurred())
			calls++
			return io.NopCloser(strings.NewReader("exact detached capture")), nil
		}}
		key := sid()
		result, e := f.core.Capture(caller, f.token, key, f.project, managedRequest(id, "one"))
		Expect(e).NotTo(HaveOccurred())
		Expect(result.Status).To(Equal(201))
		var c map[string]any
		Expect(json.Unmarshal(result.Body, &c)).To(Succeed())
		Expect(c["complete"]).To(BeTrue())
		replay, e := f.core.Capture(context.Background(), f.token, key, f.project, managedRequest(id, "one"))
		Expect(e).NotTo(HaveOccurred())
		Expect(replay).To(Equal(result))
		Expect(calls).To(Equal(1))
	})

	It("SCAP28 an incomplete capture view never labels unowned bytes as a retained snapshot", func() {
		f, files, root, id := unitManagedFixture("selected_snapshot")
		files.set(root, "one", []byte("captured before missing"))
		response, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "one", "missing"))
		Expect(e).NotTo(HaveOccurred())
		view, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(response), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(view["complete"]).To(BeFalse())
		rows := view["items"].([]domain.SourceCaptureRead)
		Expect(rows).To(HaveLen(2))
		for _, row := range rows {
			Expect(row.Availability).To(Equal("unavailable"))
			Expect(row.BytesOrigin).To(BeEmpty())
			Expect(row.ReadState).To(Equal("not_read_by_view"))
		}
	})

	It("SCAP29 metadata diffs use the same reference-only availability projection without source rereads", func() {
		f, files, root, id := unitManagedFixture("reference_only")
		files.set(root, "one", []byte("first"))
		first, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "one"))
		Expect(e).NotTo(HaveOccurred())
		files.set(root, "one", []byte("second"))
		second, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "one"))
		Expect(e).NotTo(HaveOccurred())
		files.removeRoot(root)
		diff, e := f.core.CompareCaptures(context.Background(), f.token, unitCaptureID(first), unitCaptureID(second), "")
		Expect(e).NotTo(HaveOccurred())
		changes := diff["changes"].([]domain.SourceCaptureDelta)
		Expect(changes).To(HaveLen(1))
		for _, row := range []*domain.SourceCaptureRead{changes[0].Before, changes[0].After} {
			Expect(row).NotTo(BeNil())
			Expect(row.Availability).To(Equal("unavailable"))
			Expect(row.CaptureAvailability).To(Equal("available"))
			Expect(row.Reason).To(Equal("not_retained"))
			Expect(row.BytesOrigin).To(BeEmpty())
			Expect(row.ReadState).To(Equal("not_read_by_view"))
		}
	})

	It("SCAP30 a settled post-reservation capture fault is nonretryable and replays the same terminal response", func() {
		f, files, root, id := unitManagedFixture("selected_snapshot")
		files.set(root, "one", []byte("captured bytes"))
		f.core.Fault = func(string) error { return context.DeadlineExceeded }
		key := sid()
		response, e := f.core.Capture(context.Background(), f.token, key, f.project, managedRequest(id, "one"))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(503))
		var body struct {
			Error struct {
				Code      string `json:"code"`
				Retryable bool   `json:"retryable"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(response.Body, &body)).To(Succeed())
		Expect(body.Error.Code).To(Equal("SERVICE_RECOVERING"))
		Expect(body.Error.Retryable).To(BeFalse())
		f.core.Fault = nil
		replay, e := f.core.Capture(context.Background(), f.token, key, f.project, managedRequest(id, "one"))
		Expect(e).NotTo(HaveOccurred())
		Expect(replay).To(Equal(response))
	})

	It("SCAP31 capture and replay do not emit an unsupported source observation event", func() {
		f, files, root, id := unitManagedFixture("selected_snapshot")
		files.set(root, "one", []byte("ordinary source"))
		h, e := f.store.Health(context.Background())
		Expect(e).NotTo(HaveOccurred())
		before, e := f.store.Events(context.Background(), h.Library.StreamEpoch, 0, 1000)
		Expect(e).NotTo(HaveOccurred())
		key := sid()
		first, e := f.core.Capture(context.Background(), f.token, key, f.project, managedRequest(id, "one"))
		Expect(e).NotTo(HaveOccurred())
		_, e = f.core.Capture(context.Background(), f.token, key, f.project, managedRequest(id, "one"))
		Expect(e).NotTo(HaveOccurred())
		Expect(first.Status).To(Equal(201))
		failed, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "missing"))
		Expect(e).NotTo(HaveOccurred())
		var incomplete map[string]any
		Expect(json.Unmarshal(failed.Body, &incomplete)).To(Succeed())
		Expect(incomplete["complete"]).To(BeFalse())
		after, e := f.store.Events(context.Background(), h.Library.StreamEpoch, 0, 1000)
		Expect(e).NotTo(HaveOccurred())
		Expect(after).To(Equal(before))
	})

	It("SCAP32 omitted modes consume remembered defaults while explicit and historical pinned preserve different exact bytes", func() {
		f, files, root, id := unitManagedFixture("selected_snapshot")
		files.set(root, "one", []byte("historical A"))
		original, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "one"))
		Expect(e).NotTo(HaveOccurred())
		view, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(original), "")
		Expect(e).NotTo(HaveOccurred())
		old := view["items"].([]domain.SourceCaptureRead)[0]
		files.set(root, "one", []byte("current B"))
		for _, choice := range []string{"remembered_current", "absent_default", "explicit_pinned", "historical"} {
			unitUpdateConfig(f, func(v map[string]any) {
				p := v["projects"].(map[string]any)[f.project].(map[string]any)
				delete(p, "source_mode_default")
				if choice != "absent_default" {
					p["source_mode_default"] = "current"
				}
			})
			request := managedRequest(id, "one")
			request.SourceMode = ""
			request.Selections[0].Paths[0].ReadID = old.ID
			expectedMode, expectedHash := "pinned", old.Hash
			if choice == "remembered_current" {
				expectedMode, expectedHash = "current", vsha([]byte("current B"))
			}
			if choice == "explicit_pinned" {
				request.SourceMode = "pinned"
			}
			if choice == "historical" {
				request.SourceIntent = "historical"
			}
			result, e := f.core.Capture(context.Background(), f.token, sid(), f.project, request)
			Expect(e).NotTo(HaveOccurred(), choice)
			current, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(result), "")
			Expect(e).NotTo(HaveOccurred())
			Expect(current["complete"]).To(BeTrue(), choice)
			selection := current["requested_selection"].(json.RawMessage)
			var resolved source.CaptureRequest
			Expect(json.Unmarshal(selection, &resolved)).To(Succeed())
			Expect(resolved.SourceMode).To(Equal(expectedMode), choice)
			Expect(current["items"].([]domain.SourceCaptureRead)[0].Hash).To(Equal(expectedHash), choice)
		}
	})

	It("SCAP33 explicit capture bounds settle terminally without converting a lost caller into cancellation", func() {
		f, _, _, id := unitManagedFixture("reference_only")
		f.core.CheckBound = 5 * time.Millisecond
		calls := 0
		f.core.Files = funcCaptureFiles{open: func(ctx context.Context, _, _ string) (io.ReadCloser, error) {
			calls++
			_, ok := ctx.Deadline()
			Expect(ok).To(BeTrue())
			<-ctx.Done()
			return nil, ctx.Err()
		}}
		key := sid()
		result, e := f.core.Capture(context.Background(), f.token, key, f.project, managedRequest(id, "one", "two"))
		Expect(e).NotTo(HaveOccurred())
		Expect(result.Status).To(Equal(503))
		var body struct {
			Error struct {
				Code      string            `json:"code"`
				Retryable bool              `json:"retryable"`
				Details   map[string]string `json:"details"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(result.Body, &body)).To(Succeed())
		Expect(body.Error.Code).To(Equal("SERVICE_RECOVERING"))
		Expect(body.Error.Retryable).To(BeFalse())
		Expect(body.Error.Details["reason"]).To(Equal("check_bound_exceeded"))
		Expect(calls).To(Equal(1))
		replay, e := f.core.Capture(context.Background(), f.token, key, f.project, managedRequest(id, "one", "two"))
		Expect(e).NotTo(HaveOccurred())
		Expect(replay).To(Equal(result))
		Expect(calls).To(Equal(1))
	})

	It("SCAP34 mid-read session revocation settles 401 before another selected read and records no supplied observation", func() {
		f, _, _, id := unitManagedFixture("reference_only")
		actor, e := f.auth.Authenticate(context.Background(), f.token)
		Expect(e).NotTo(HaveOccurred())
		calls := 0
		f.core.Files = funcCaptureFiles{open: func(context.Context, string, string) (io.ReadCloser, error) {
			calls++
			_, e := f.auth.Revoke(context.Background(), f.token, actor.ID)
			Expect(e).NotTo(HaveOccurred())
			return io.NopCloser(strings.NewReader("synthetic bytes before revoked commit")), nil
		}}
		key := sid()
		response, e := f.core.Capture(context.Background(), f.token, key, f.project, managedRequest(id, "one", "two"))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(401))
		Expect(calls).To(Equal(1))
		var body struct {
			Error struct {
				Code      string `json:"code"`
				Retryable bool   `json:"retryable"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(response.Body, &body)).To(Succeed())
		Expect(body.Error.Code).To(Equal("SESSION_REVOKED"))
		Expect(body.Error.Retryable).To(BeFalse())
		receipt, e := f.store.Receipt(context.Background(), domain.OperationKey{PrincipalID: actor.PrincipalID, OperationID: key})
		Expect(e).NotTo(HaveOccurred())
		Expect(receipt.Response).NotTo(BeNil())
		Expect(*receipt.Response).To(Equal(response))
		Expect(f.store.Source.SourceCaptureReads).To(HaveLen(2))
		capturePins := 0
		for _, p := range f.store.Ops.Pins {
			if p.Kind == "source_capture" {
				capturePins++
			}
		}
		Expect(capturePins).To(BeZero())
		Expect(f.store.Provider.Inputs).To(BeEmpty())
	})

	It("SCAP35 typed selected-source failures preserve each original reason without claiming complete capture", func() {
		f, _, _, id := unitManagedFixture("reference_only")
		failures := map[string]error{
			"invalid":    source.ErrInvalidLocation,
			"changed":    source.ErrSourceChanged,
			"unreadable": os.ErrPermission,
			"missing":    os.ErrNotExist,
			"protected":  source.ErrSourceDenied,
		}
		f.core.Files = funcCaptureFiles{open: func(_ context.Context, _, path string) (io.ReadCloser, error) { return nil, failures[path] }}
		response, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "invalid", "changed", "unreadable", "missing", "protected"))
		Expect(e).NotTo(HaveOccurred())
		view, e := f.core.CaptureView(context.Background(), f.token, unitCaptureID(response), "")
		Expect(e).NotTo(HaveOccurred())
		Expect(view["complete"]).To(BeFalse())
		Expect(view["target_set_id"]).To(BeNil())
		reasons := map[string]string{}
		for _, r := range view["items"].([]domain.SourceCaptureRead) {
			var loc struct {
				Path string `json:"path"`
			}
			Expect(json.Unmarshal(r.LocationJSON, &loc)).To(Succeed())
			reasons[loc.Path] = r.Reason
			Expect(r.Hash).To(BeEmpty())
			Expect(r.BytesOrigin).To(BeEmpty())
		}
		Expect(reasons).To(Equal(map[string]string{
			"invalid":    "location_invalid",
			"changed":    "source_changed",
			"unreadable": "source_unreadable",
			"missing":    "missing_source",
			"protected":  "source_denied",
		}))
		f.core.Files = funcCaptureFiles{open: func(context.Context, string, string) (io.ReadCloser, error) { return nil, syscall.ENOSPC }}
		resource, e := f.core.Capture(context.Background(), f.token, sid(), f.project, managedRequest(id, "resource"))
		Expect(e).NotTo(HaveOccurred())
		Expect(resource.Status).To(Equal(503))
		Expect(string(resource.Body)).To(ContainSubstring("RESOURCE_EXHAUSTED"))
		Expect(string(resource.Body)).To(ContainSubstring(`"retryable":false`))
	})

	It("SCAP42 lifetime cancellation and configuration restart settle cooperative accepted capture and release execution pins", func() {
		for _, mode := range []string{"protected_stop", "controlled_restart"} {
			f, _, root, _ := unitManagedFixture("reference_only")
			id := sid()
			f.configure(`{"source_id":"` + id + `","kind":"files","root_path":"` + root + `","repo_id":null,"retention_mode":"reference_only","provider_ids":[]}`)
			life, cancel := context.WithCancel(context.Background())
			defer cancel()
			f.core.Lifetime = life
			entered := make(chan struct{})
			var calls atomic.Int32
			body := "staged cooperative lifetime bytes"
			f.core.Files = funcCaptureFiles{open: func(ctx context.Context, _, _ string) (io.ReadCloser, error) {
				if calls.Add(1) == 1 {
					return io.NopCloser(strings.NewReader(body)), nil
				}
				close(entered)
				<-ctx.Done()
				return nil, ctx.Err()
			}}
			key := sid()
			type out struct {
				resp domain.Response
				err  error
			}
			done := make(chan out, 1)
			go func() {
				defer GinkgoRecover()
				r, e := f.core.Capture(context.Background(), f.token, key, f.project, managedRequest(id, "one", "two", "three"))
				done <- out{r, e}
			}()
			<-entered
			if mode == "protected_stop" {
				cancel()
			} else {
				cfgSvc := config.New(f.store, f.auth, nil)
				cfgSvc.Restart = cancel
				current, e := f.store.Configuration(context.Background())
				Expect(e).NotTo(HaveOccurred())
				choices, e := config.Decode(strings.NewReader(string(current.Value)), "json")
				Expect(e).NotTo(HaveOccurred())
				network := choices["network"].(map[string]any)
				network["listener"].(map[string]any)["port"] = json.Number("9272")
				network["allowed_origins"] = []any{"http://127.0.0.1:9272"}
				planned, e := cfgSvc.Plan(context.Background(), f.token, sid(), config.PlanRequest{Scope: config.Scope{Kind: "library"}, ExpectedRevision: current.Revision, Changes: choices})
				Expect(e).NotTo(HaveOccurred())
				var plan struct {
					ID string `json:"plan_id"`
				}
				Expect(json.Unmarshal(planned.Body, &plan)).To(Succeed())
				_, e = cfgSvc.Commit(context.Background(), f.token, plan.ID, "", config.CommitRequest{ExpectedRevision: current.Revision, Confirmed: true})
				Expect(e).NotTo(HaveOccurred())
			}
			got := <-done
			Expect(got.err).NotTo(HaveOccurred())
			Expect(got.resp.Status).To(Equal(503))
			Expect(calls.Load()).To(Equal(int32(2)))
			var envelope map[string]any
			Expect(json.Unmarshal(got.resp.Body, &envelope)).To(Succeed())
			stamp, ok := envelope["request_id"].(string)
			Expect(ok).To(BeTrue())
			Expect(stamp).NotTo(BeEmpty())
			Expect(envelope).To(Equal(map[string]any{
				"request_id": stamp,
				"error": map[string]any{
					"code":      "SERVICE_RECOVERING",
					"message":   "source check failed: interrupted_before_commit",
					"retryable": false,
					"details":   map[string]any{"reason": "interrupted_before_commit"},
				},
			}))
			f.store.SimulateRestart()
			actor := ownerPrincipal(f)
			receipt, e := f.store.Receipt(context.Background(), domain.OperationKey{PrincipalID: actor, OperationID: key})
			Expect(e).NotTo(HaveOccurred())
			Expect(*receipt.Response).To(Equal(got.resp))
			var ids map[string]string
			Expect(json.Unmarshal(receipt.Normalization, &ids)).To(Succeed())
			view, e := f.core.CaptureView(context.Background(), f.token, ids["capture_id"], "")
			Expect(e).NotTo(HaveOccurred())
			Expect(view["complete"]).To(BeFalse())
			Expect(view["target_set_id"]).To(BeNil())
			Expect(view["items"]).To(HaveLen(3))
			replay, e := f.core.Capture(context.Background(), f.token, key, f.project, managedRequest(id, "one", "two", "three"))
			Expect(e).NotTo(HaveOccurred())
			Expect(replay).To(Equal(got.resp))
			Expect(calls.Load()).To(Equal(int32(2)))
			Expect(f.store.Collect(context.Background(), domain.Object{Hash: vsha([]byte(body)), Size: int64(len(body))})).To(Succeed())
		}
	})
})
