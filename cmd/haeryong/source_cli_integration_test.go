package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	client "haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpconfig "haeryong.local/haeryong/internal/adapters/http/configuration"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	httpsource "haeryong.local/haeryong/internal/adapters/http/source"
	v1 "haeryong.local/haeryong/internal/adapters/http/v1"
	appauth "haeryong.local/haeryong/internal/application/auth"
	config "haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	appsource "haeryong.local/haeryong/internal/application/source"
	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

// memPathResolver implements config.Paths purely in memory.
type memPathResolver struct{}

func (memPathResolver) Canonical(raw string, _ bool) (string, error) {
	cleaned := path.Clean(filepath.ToSlash(raw))
	if !strings.HasPrefix(cleaned, "/") {
		return "", errors.New("absolute path required")
	}
	return cleaned, nil
}

// memGitReader implements appsource.Reader purely in memory with zero git subprocesses.
type memGitReader struct {
	mu      sync.RWMutex
	seq     int
	heads   map[string]string
	commits map[string]map[string]map[string]string // root -> rev -> path -> content
}

func newMemGitReader() *memGitReader {
	return &memGitReader{
		heads:   map[string]string{},
		commits: map[string]map[string]map[string]string{},
	}
}

func (g *memGitReader) Commit(root string, files map[string]string) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seq++
	prev := g.heads[root]
	snap := map[string]string{}
	if prev != "" {
		for k, v := range g.commits[root][prev] {
			snap[k] = v
		}
	}
	for k, v := range files {
		snap[k] = v
	}
	keys := make([]string, 0, len(snap))
	for k := range snap {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	_, _ = fmt.Fprintf(h, "%s:%d:%s\x00", root, g.seq, prev)
	for _, k := range keys {
		_, _ = fmt.Fprintf(h, "%s=%s\x00", k, snap[k])
	}
	rev := hex.EncodeToString(h.Sum(nil))[:40]
	if g.commits[root] == nil {
		g.commits[root] = map[string]map[string]string{}
	}
	g.commits[root][rev] = snap
	g.heads[root] = rev
	return rev
}

func (g *memGitReader) ResolveRevision(_ context.Context, root, revision string) error {
	g.mu.RLock()
	defer g.mu.RUnlock()
	revs, ok := g.commits[root]
	if !ok {
		return appsource.ErrInvalidRoot
	}
	if _, ok := revs[revision]; !ok {
		return appsource.ErrObjectMissing
	}
	return nil
}

func (g *memGitReader) ResolveHead(_ context.Context, root string) (string, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	rev, ok := g.heads[root]
	if !ok {
		return "", appsource.ErrInvalidRoot
	}
	return rev, nil
}

func (g *memGitReader) ChangedPaths(_ context.Context, root, base, tip string, cited []string) ([]string, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	revs, ok := g.commits[root]
	if !ok {
		return nil, appsource.ErrInvalidRoot
	}
	baseFiles, ok1 := revs[base]
	tipFiles, ok2 := revs[tip]
	if !ok1 || !ok2 {
		return nil, appsource.ErrObjectMissing
	}
	paths := cited
	if len(paths) == 0 {
		seen := map[string]bool{}
		for p := range baseFiles {
			seen[p] = true
		}
		for p := range tipFiles {
			seen[p] = true
		}
		for p := range seen {
			paths = append(paths, p)
		}
	}
	changed := []string{}
	for _, p := range paths {
		b1, okB := baseFiles[p]
		b2, okT := tipFiles[p]
		if okB != okT || b1 != b2 {
			changed = append(changed, p)
		}
	}
	sort.Strings(changed)
	return changed, nil
}

func (g *memGitReader) ReadBlob(_ context.Context, root, revision, filePath string) (io.ReadCloser, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	revs, ok := g.commits[root]
	if !ok {
		return nil, appsource.ErrInvalidRoot
	}
	files, ok := revs[revision]
	if !ok {
		return nil, appsource.ErrObjectMissing
	}
	body, ok := files[filePath]
	if !ok {
		return nil, appsource.ErrObjectMissing
	}
	return io.NopCloser(strings.NewReader(body)), nil
}

// sourceCommandFixture mounts the real HTTP/source/config/query/import adapters
// purely in memory via memWorld + memnet + storagetest + memGitReader.
type sourceCommandFixture struct {
	w       *memWorld
	git     *memGitReader
	store   *storagetest.MemoryStore
	auth    *appauth.Service
	source  *appsource.Service
	handler http.Handler
	base    string
	token   string
	session domain.Session
	sel     service.Selection
}

func newSourceCommandFixture(t GinkgoTInterface) sourceCommandFixture {
	t.Helper()
	ctx := context.Background()
	w := newMemWorld()
	s := w.Selection()
	store := storagetest.New()
	auth := appauth.New(store)
	imports := importer.New(store, auth, store, staging.New())
	configuration := config.New(store, auth, memPathResolver{})
	git := newMemGitReader()
	sourceCore := appsource.New(store, auth, store, git)
	workerCtx, stopWorker := context.WithCancel(context.Background())
	workerDone := make(chan error, 1)
	go func() { workerDone <- imports.Run(workerCtx) }()
	DeferCleanup(func() {
		stopWorker()
		err := <-workerDone
		if err != nil && !errors.Is(err, context.Canceled) {
			Fail("seal worker failed: " + err.Error())
		}
	})
	base := w.NextOrigin()
	endpoint, err := url.Parse(base)
	Expect(err).NotTo(HaveOccurred())
	handler, e := httpauth.New(auth, httpauth.Policy{Hosts: []string{endpoint.Host}, Origins: []string{base}}, productRoutes{httpsource.New(sourceCore), httpconfig.New(configuration), v1.New(query.New(store, auth, store), nil, nil), httpimports.New(imports)})
	Expect(e).NotTo(HaveOccurred())
	w.BindHandler(base, handler)
	pair, e := auth.CreatePairing(ctx, base, "source command owner", "fixture")
	Expect(e).NotTo(HaveOccurred())
	id, _ := service.NewID()
	_, e = auth.BootstrapDecide(ctx, domain.PairingDecision{ID: pair.ID, Code: pair.Code, Origin: pair.Origin, ETag: pair.ETag, OperationID: id, Action: "approve"})
	Expect(e).NotTo(HaveOccurred())
	poll, e := auth.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
	Expect(e).NotTo(HaveOccurred())
	session, e := auth.Authenticate(ctx, poll.Token)
	Expect(e).NotTo(HaveOccurred())
	return sourceCommandFixture{w: w, git: git, store: store, auth: auth, source: sourceCore, handler: handler, base: base, token: poll.Token, session: session, sel: s}
}

var _ = It("TestActualCLIProjectsRegisterReplayAndInvalid", Label("integration"), func() {
	t := GinkgoT()
	f := newSourceCommandFixture(t)
	_, flags := f.w.CallerProfile(f.sel, f.session, f.token, f.base)

	out := wCLI(f.w, 0, append([]string{"projects", "register", "--name", "CLI Project"}, flags...)...)
	var registered struct {
		Data struct {
			Result struct {
				ProjectID string `json:"project_id"`
				ETag      string `json:"etag"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &registered)).NotTo(HaveOccurred(), string(out))
	Expect(registered.Data.Result.ProjectID).NotTo(BeEmpty())
	Expect(registered.Data.Result.ETag).NotTo(BeEmpty())

	// Invalid names fail closed without touching the registry.
	wCLI(f.w, 2, append([]string{"projects", "register", "--name", " "}, flags...)...)

	// A second, distinct registration creates another project.
	out = wCLI(f.w, 0, append([]string{"projects", "register", "--name", "Second"}, flags...)...)
	var second struct {
		Data struct {
			Result struct {
				ProjectID string `json:"project_id"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &second)).NotTo(HaveOccurred(), string(out))
	Expect(second.Data.Result.ProjectID).NotTo(Equal(registered.Data.Result.ProjectID))
})

var _ = It("TestActualCLIEvidenceVerifyLargeExpectationStagesAndRecovers", Label("integration"), func() {
	t := GinkgoT()
	f := newSourceCommandFixture(t)
	ctx := context.Background()

	repo := f.w.MemDir()
	blob := "package main\n\nfunc main() {}\n"
	revision := f.git.Commit(repo, map[string]string{"pkg/main.go": blob})

	root, flags := f.w.CallerProfile(f.sel, f.session, f.token, f.base)
	out := wCLI(f.w, 0, append([]string{"projects", "register", "--name", "Repo Project"}, flags...)...)
	var registered struct {
		Data struct {
			Result struct {
				ProjectID string `json:"project_id"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &registered)).NotTo(HaveOccurred(), string(out))
	project := registered.Data.Result.ProjectID
	repoID := "80000000-0000-4000-8000-000000000001"
	Expect(f.store.Write(ctx, func(tx storage.WriteTx) error {
		current, e := tx.Configuration()
		if e != nil {
			return e
		}
		var cfg map[string]any
		Expect(json.Unmarshal(current.Value, &cfg)).NotTo(HaveOccurred())
		cfg["projects"].(map[string]any)[project] = map[string]any{"sources": []any{map[string]any{"source_id": "git-1", "kind": "git", "root_path": repo, "repo_id": repoID, "retention_mode": "reference_only", "provider_ids": []string{}}}}
		raw, e := json.Marshal(cfg)
		if e != nil {
			return e
		}
		return tx.SetConfiguration(domain.Configuration{Revision: current.Revision, Value: raw, Actor: "fixture"}, current.Revision)
	})).To(Succeed())

	version := "81000000-0000-4000-8000-000000000001"
	document := "82000000-0000-4000-8000-000000000002"
	set := "83000000-0000-4000-8000-000000000003"
	zero := "0000000000000000000000000000000000000000000000000000000000000000"
	Expect(f.store.Write(ctx, func(tx storage.WriteTx) error {
		if e := tx.CreateDocument(domain.Document{ID: document, ProjectID: project, Title: "Doc"}); e != nil {
			return e
		}
		if e := tx.CreateContentSet(set, zero); e != nil {
			return e
		}
		if e := tx.SealContentSet(set); e != nil {
			return e
		}
		if e := tx.PutVersion(domain.Version{ID: version, DocumentID: document, ContentSetID: set, Title: "Doc", ViewerProfile: "html_js_v1", SourceBasis: "evidence_recorded", PayloadSHA: zero, ManifestSHA: zero}); e != nil {
			return e
		}
		sourceMeta := fmt.Sprintf(`{"id":"src","kind":"git","retention_mode":"reference_only","repo_id":%q,"object_format":"sha1","exact_revision":"%s"}`, repoID, revision)
		if e := tx.PutSource(domain.Source{VersionID: version, ID: "src", Metadata: json.RawMessage(sourceMeta)}); e != nil {
			return e
		}
		if e := tx.PutEvidence(domain.Evidence{VersionID: version, ID: "ev", SourceID: "src", Metadata: json.RawMessage(`{"id":"ev","source_id":"src","capture_status":"reference_only","path":"pkg/main.go","line_start":3,"line_end":3}`)}); e != nil {
			return e
		}
		d, e := tx.QueryDocument(document)
		if e != nil {
			return e
		}
		return tx.PublishVersion(version, d.Revision)
	})).To(Succeed())

	// A large expectation (>64KiB) must stage through purpose=body and seal
	// (D1: completion at generation+1), then verify against the pinned line.
	expectation := "func main() {}\n" + strings.Repeat("// trailing context line padding the expectation past the inline bound\n", 1300)
	Expect(len(expectation)).To(BeNumerically(">", 65536))
	file := path.Join(f.w.MemDir(), "expectation.txt")
	Expect(f.w.fs.WriteFile(file, []byte(expectation), 0o600)).To(Succeed())
	key := "84000000-0000-4000-8000-000000000004"
	out = wCLI(f.w, 0, append([]string{"evidence", "verify", "--version", version, "--evidence", "ev", "--expected-excerpt-file", file, "--operation-id", key}, flags...)...)
	var verified struct {
		Data struct {
			Result struct {
				Outcome string `json:"outcome"`
				Reason  string `json:"reason"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &verified)).NotTo(HaveOccurred(), string(out))
	Expect(verified.Data.Result.Outcome).To(Equal("mismatch"), "the padded expectation cannot equal the three-line bounded excerpt: "+verified.Data.Result.Reason)

	// D2: the journal retained the staging identities for the consumer key.
	journal := f.w.ReadJournal(root, key)
	Expect(journal.Result.UploadID).NotTo(BeEmpty())
	Expect(journal.Result.CreateKey).NotTo(Equal(key))
	Expect(journal.Result.CompleteKey).NotTo(Equal(key))
	Expect(journal.Result.Checkpoint.Complete).To(BeTrue())

	// A rerun with the same consumer key and expectation replays the same
	// terminal check without creating a new upload (D2).
	uploadBefore := journal.Result.UploadID
	rerun := wCLI(f.w, 0, append([]string{"evidence", "verify", "--version", version, "--evidence", "ev", "--expected-excerpt-file", file, "--operation-id", key}, flags...)...)
	var replayed struct {
		Data struct {
			Result struct {
				Outcome string `json:"outcome"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(rerun, &replayed)).NotTo(HaveOccurred(), string(rerun))
	Expect(replayed.Data.Result.Outcome).To(Equal("mismatch"))
	var uploads int
	Expect(f.store.Write(ctx, func(tx storage.WriteTx) error {
		rows, e := tx.Uploads("", "", false, 100)
		if e != nil {
			return e
		}
		uploads = len(rows)
		return nil
	})).To(Succeed())
	Expect(uploads).To(Equal(1), "the rerun reused the staged upload "+uploadBefore)
})

// interruptingProxy forwards to the fixture handler via memnet but interrupts
// matching requests with io.ErrUnexpectedEOF before forwarding, leaving the CLI
// journal mid-flight with zero TCP sockets.
type interruptingProxy struct {
	inner     http.Handler
	host      string
	killPath  string
	method    string
	mu        sync.Mutex
	remaining int
}

func (p *interruptingProxy) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Method == p.method && strings.Contains(r.URL.Path, p.killPath) {
		p.mu.Lock()
		kill := p.remaining > 0
		if kill {
			p.remaining--
		}
		p.mu.Unlock()
		if kill {
			return nil, io.ErrUnexpectedEOF
		}
	}
	clone := r.Clone(r.Context())
	clone.Host = p.host
	clone.URL.Host = p.host
	return memnet.HandlerRoundTripper(p.inner).RoundTrip(clone)
}

// expectationFixture bundles the fixture state shared by the interrupt cases.
type expectationFixture struct {
	f             sourceCommandFixture
	scopedProject string
	scopedVersion string
	flags         []string
	repo          string
	version       string
	project       string
	filePath      string
	key           string
	sharedRoot    string
}

func newExpectationFixture(t GinkgoTInterface) *expectationFixture {
	t.Helper()
	f := newSourceCommandFixture(t)
	ctx := context.Background()
	repo := f.w.MemDir()
	blob := "package main\n\nfunc main() {}\n"
	revision := f.git.Commit(repo, map[string]string{"pkg/main.go": blob})
	_, flags := f.w.CallerProfile(f.sel, f.session, f.token, f.base)
	out := wCLI(f.w, 0, append([]string{"projects", "register", "--name", "Interrupt Project"}, flags...)...)
	var registered struct {
		Data struct {
			Result struct {
				ProjectID string `json:"project_id"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &registered)).NotTo(HaveOccurred(), string(out))
	project := registered.Data.Result.ProjectID
	repoID := "86000000-0000-4000-8000-000000000001"
	Expect(f.store.Write(ctx, func(tx storage.WriteTx) error {
		current, e := tx.Configuration()
		if e != nil {
			return e
		}
		var cfg map[string]any
		Expect(json.Unmarshal(current.Value, &cfg)).NotTo(HaveOccurred())
		cfg["projects"].(map[string]any)[project] = map[string]any{"sources": []any{map[string]any{"source_id": "git-1", "kind": "git", "root_path": repo, "repo_id": repoID, "retention_mode": "reference_only", "provider_ids": []string{}}}}
		raw, e := json.Marshal(cfg)
		if e != nil {
			return e
		}
		return tx.SetConfiguration(domain.Configuration{Revision: current.Revision, Value: raw, Actor: "fixture"}, current.Revision)
	})).To(Succeed())
	version := "87000000-0000-4000-8000-000000000001"
	document := "88000000-0000-4000-8000-000000000002"
	set := "89000000-0000-4000-8000-000000000003"
	zero := "0000000000000000000000000000000000000000000000000000000000000000"
	Expect(f.store.Write(ctx, func(tx storage.WriteTx) error {
		if e := tx.CreateDocument(domain.Document{ID: document, ProjectID: project, Title: "Doc"}); e != nil {
			return e
		}
		if e := tx.CreateContentSet(set, zero); e != nil {
			return e
		}
		if e := tx.SealContentSet(set); e != nil {
			return e
		}
		if e := tx.PutVersion(domain.Version{ID: version, DocumentID: document, ContentSetID: set, Title: "Doc", ViewerProfile: "html_js_v1", SourceBasis: "evidence_recorded", PayloadSHA: zero, ManifestSHA: zero}); e != nil {
			return e
		}
		sourceMeta := fmt.Sprintf(`{"id":"src","kind":"git","retention_mode":"reference_only","repo_id":%q,"object_format":"sha1","exact_revision":"%s"}`, repoID, revision)
		if e := tx.PutSource(domain.Source{VersionID: version, ID: "src", Metadata: json.RawMessage(sourceMeta)}); e != nil {
			return e
		}
		if e := tx.PutEvidence(domain.Evidence{VersionID: version, ID: "ev", SourceID: "src", Metadata: json.RawMessage(`{"id":"ev","source_id":"src","capture_status":"reference_only","path":"pkg/main.go","line_start":3,"line_end":3}`)}); e != nil {
			return e
		}
		d, e := tx.QueryDocument(document)
		if e != nil {
			return e
		}
		return tx.PublishVersion(version, d.Revision)
	})).To(Succeed())
	expectation := "func main() {}\n" + strings.Repeat("// trailing context line padding the expectation past the inline bound\n", 1300)
	file := path.Join(f.w.MemDir(), "expectation.txt")
	Expect(f.w.fs.WriteFile(file, []byte(expectation), 0o600)).To(Succeed())
	return &expectationFixture{f: f, scopedProject: project, scopedVersion: version, flags: flags, repo: repo, version: version, project: project, filePath: file, key: "8a000000-0000-4000-8000-000000000001"}
}

func (e *expectationFixture) callerRoot(t GinkgoTInterface, base string) (root, credential string, flags []string) {
	t.Helper()
	if e.sharedRoot == "" {
		e.sharedRoot = path.Join(e.f.w.MemDir(), "caller")
		Expect(e.f.w.fs.MkdirAll(e.sharedRoot, 0o700)).To(Succeed())
	}
	root = e.sharedRoot
	credential = path.Join(root, "credential-"+strings.Map(func(r rune) rune {
		if r == ':' || r == '/' {
			return '-'
		}
		return r
	}, base)+".json")
	raw, merr := json.Marshal(client.Credential{Endpoint: base, Profile: e.f.sel.Profile, LibraryID: e.f.session.LibraryID, Token: e.f.token})
	Expect(merr).NotTo(HaveOccurred())
	Expect(e.f.w.fs.WriteFile(credential, raw, 0o600)).To(Succeed())
	return root, credential, []string{"--profile", e.f.sel.Profile, "--client-dir", root, "--credential", credential, "--json"}
}

func (e *expectationFixture) runAgainst(t GinkgoTInterface, base string, expectExit int) []byte {
	t.Helper()
	_, _, flags := e.callerRoot(t, base)
	return wCLI(e.f.w, expectExit, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev", "--expected-excerpt-file", e.filePath, "--operation-id", e.key}, flags...)...)
}

func (e *expectationFixture) counts(t GinkgoTInterface) (uploads, verifications int) {
	t.Helper()
	Expect(e.f.store.Write(context.Background(), func(tx storage.WriteTx) error {
		rows, err := tx.Uploads("", "", false, 100)
		if err != nil {
			return err
		}
		uploads = len(rows)
		history, err := tx.Verifications(e.version, "ev", "", "", 100)
		if err != nil {
			return err
		}
		verifications = len(history)
		return nil
	})).To(Succeed())
	return uploads, verifications
}

var _ = It("TestActualCLIExpectationInterruptedAfterCreateResumesSameUpload", Label("integration"), func() {
	t := GinkgoT()
	e := newExpectationFixture(t)
	fixtureURL, parseErr := url.Parse(e.f.base)
	Expect(parseErr).NotTo(HaveOccurred())
	proxy := &interruptingProxy{inner: e.f.handler, host: fixtureURL.Host, killPath: "/uploads/", method: http.MethodPut, remaining: 3}
	frontURL := e.f.w.RegisterTransport(proxy)
	// First run: the chunk request is severed after the journaled create.
	e.runAgainst(t, frontURL, 5)
	uploads, verifications := e.counts(t)
	Expect(uploads).To(Equal(1), "the interrupted run created exactly one upload")
	Expect(verifications).To(Equal(0))
	// Rerun against the real fixture through the SAME caller profile.
	_, _, rerunFlags := e.callerRoot(t, e.f.base)
	out := wCLI(e.f.w, 0, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev", "--expected-excerpt-file", e.filePath, "--operation-id", e.key}, rerunFlags...)...)
	var verified struct {
		Data struct {
			Result struct {
				Outcome string `json:"outcome"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &verified)).NotTo(HaveOccurred(), string(out))
	Expect(verified.Data.Result.Outcome).To(Equal("mismatch"))
	uploads, verifications = e.counts(t)
	Expect(uploads).To(Equal(1), "the rerun reused the staged upload")
	Expect(verifications).To(Equal(1), "exactly one verification exists")
})

var _ = It("TestActualCLIExpectationInterruptedBeforeFinalPostReplaysConsumerKey", Label("integration"), func() {
	t := GinkgoT()
	e := newExpectationFixture(t)
	fixtureURL, parseErr := url.Parse(e.f.base)
	Expect(parseErr).NotTo(HaveOccurred())
	proxy := &interruptingProxy{inner: e.f.handler, host: fixtureURL.Host, killPath: "/source-evidence-verifications", method: http.MethodPost, remaining: 3}
	frontURL := e.f.w.RegisterTransport(proxy)
	// First run: the seal completes; the final verification POST is severed.
	e.runAgainst(t, frontURL, 5)
	uploads, verifications := e.counts(t)
	Expect(uploads).To(Equal(1), "the staging completed before the interruption")
	Expect(verifications).To(Equal(0), "no verification was recorded")
	// Rerun through the SAME caller profile: the sealed upload is reused.
	_, _, rerunFlags := e.callerRoot(t, e.f.base)
	out := wCLI(e.f.w, 0, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev", "--expected-excerpt-file", e.filePath, "--operation-id", e.key}, rerunFlags...)...)
	var verified struct {
		Data struct {
			Result struct {
				Outcome string `json:"outcome"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &verified)).NotTo(HaveOccurred(), string(out))
	Expect(verified.Data.Result.Outcome).To(Equal("mismatch"))
	uploads, verifications = e.counts(t)
	Expect(uploads).To(Equal(1), "no new upload appeared")
	Expect(verifications).To(Equal(1), "exactly one verification exists")
})

func (f *sourceCommandFixture) ReadConfigurationForTest(t GinkgoTInterface, into any) error {
	t.Helper()
	return readSourceConfiguration(f.store, into)
}

func readSourceConfiguration(store storage.Store, into any) error {
	configuration, e := store.Configuration(context.Background())
	if e != nil {
		return e
	}
	raw, _ := json.Marshal(map[string]any{"configuration": json.RawMessage(configuration.Value)})
	return json.Unmarshal(raw, into)
}

func (f *sourceCommandFixture) seedScopedSourceWith(t GinkgoTInterface, project, version string) string {
	t.Helper()
	token, e := sec.Secret()
	ExpectWithOffset(1, e).NotTo(HaveOccurred())
	principal := "94000000-0000-4000-8000-000000000040"
	scope := domain.CredentialScope{Kind: "workflow", Actions: []string{"version.read", "source.read"}, ProjectIDs: []string{project}, VersionIDs: []string{version}}
	ExpectWithOffset(1, f.store.Write(context.Background(), func(tx storage.WriteTx) error {
		state, e := tx.AuthState()
		if e != nil {
			return e
		}
		if e := tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: principal, BindingID: principal, Active: true, Scope: scope, Revision: 1}); e != nil {
			return e
		}
		p, e := tx.Scope(project)
		if e != nil {
			return e
		}
		return tx.PutScopedCredential(domain.ScopedCredential{ID: principal, PrincipalID: principal, TokenHash: sec.Verifier("workflow", token), AuthEpoch: state.AuthEpoch, Scope: scope, Permissions: map[string]int64{project: p.Project.PermissionsRevision}, ConfigRevision: p.ConfigRevision, CreatedAt: time.Now().UTC().Truncate(time.Millisecond), Revision: 1})
	})).To(Succeed())
	return token
}
