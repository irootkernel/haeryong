package knowledge_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	auth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/search"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type corpusBaseFixture struct {
	store   *knowledgeStore
	core    *importer.Service
	auth    *auth.Service
	token   string
	project string
}

func newCorpusBaseFixture(t GinkgoTInterface) *corpusBaseFixture {
	GinkgoHelper()
	ctx := context.Background()
	store := newKnowledgeStore()
	f := &corpusBaseFixture{store: store}
	f.auth = auth.New(f.store)
	f.core = importer.New(f.store, f.auth, f.store, staging.New())
	h, e := f.store.Health(ctx)
	Expect(e).NotTo(HaveOccurred())
	f.project = h.Library.UnfiledProjectID
	p, e := f.auth.CreatePairing(ctx, "http://127.0.0.1:9270", "corpus fixture", "test")
	Expect(e).NotTo(HaveOccurred())
	_, e = f.auth.BootstrapDecide(ctx, domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: corpusKey(t), Action: "approve"})
	Expect(e).NotTo(HaveOccurred())
	poll, e := f.auth.Poll(ctx, p.ID, p.PollingSecret, p.Origin)
	Expect(e).NotTo(HaveOccurred())
	f.token = poll.Token
	return f
}

func (f *corpusBaseFixture) reopen(t GinkgoTInterface) {
	GinkgoHelper()
	f.store.SimulateRestart()
	f.auth = auth.New(f.store)
	f.core = importer.New(f.store, f.auth, f.store, staging.New())
}

func corpusKey(t GinkgoTInterface) string {
	GinkgoHelper()
	id, e := service.NewID()
	Expect(e).NotTo(HaveOccurred())
	return id
}

func corpusEncoded(value any) []byte { b, _ := json.Marshal(value); return b }

func corpusDecoded(t GinkgoTInterface, r domain.Response) map[string]string {
	GinkgoHelper()
	var values map[string]json.RawMessage
	Expect(json.Unmarshal(r.Body, &values)).To(Succeed())
	delete(values, "context_refs")
	out := make(map[string]string, len(values))
	for name, raw := range values {
		var value string
		Expect(json.Unmarshal(raw, &value)).To(Succeed())
		out[name] = value
	}
	return out
}

func (f *corpusBaseFixture) imported(t GinkgoTInterface, upload, version string) (string, string) {
	GinkgoHelper()
	r, e := f.core.Import(context.Background(), f.token, corpusKey(t), importer.ImportRequest{UploadID: upload, DocumentPresent: true, VersionID: version})
	Expect(e).NotTo(HaveOccurred(), func() string { return fmt.Sprint(e) })
	job := corpusDecoded(t, r)["job_id"]
	Expect(f.core.Process(context.Background(), job)).To(Succeed())
	j, e := f.store.Job(context.Background(), job)
	Expect(e).NotTo(HaveOccurred())
	var result map[string]any
	Expect(json.Unmarshal(j.Result, &result)).To(Succeed())
	return result["document_id"].(string), result["version_id"].(string)
}

var inMemorySampleTrees = map[string]map[string]string{
	"mulgae": {
		"assets/recovery.js":      "globalThis.mulgae=true;",
		"assets/style.css":        "body{color:#111}",
		"recovery/compose.html":   `<!doctype html><html><body><section id="M11"><h2>Compose source verification</h2><p>Mulgae verifies source provenance across compose stages.</p></section><section id="M12"><p>Second source region for pagination.</p></section><section id="M13"><p>Third source region for cursor continuity.</p></section></body></html>`,
		"recovery/inventory.html": `<!doctype html><html><body><section id="M21"><h2>Inventory source map</h2><p>Inventory retains source artifacts and manifests.</p></section></body></html>`,
	},
	"gaori": {
		"assets/gaori/illustrations.js": "globalThis.gaori=true;",
		"assets/style.css":              "body{color:#222}",
		"gaori/lifecycle.html":          `<!doctype html><html><body><section id="G12"><h2>Lifecycle source await_run</h2><p>Gaori tracks await_run source checkpoints.</p></section></body></html>`,
		"gaori/outcomes.html":           `<!doctype html><html><body><section id="G21"><h2>Outcomes source summary</h2><p>Outcomes preserve source reports.</p></section></body></html>`,
	},
}

func corpusImportWithReader(f *corpusBaseFixture, name, marker string, readTree func(name, relative string) []byte) (string, string, string) {
	t := GinkgoT()
	target := corpusEncoded(map[string]any{"project_id": f.project, "document_id": nil})
	created, e := f.core.Create(context.Background(), f.token, corpusKey(t), importer.CreateRequest{Purpose: "result", InputMode: "directory", SelectionName: name, Target: target})
	Expect(e).NotTo(HaveOccurred())
	var creation struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(created.Body, &creation)).To(Succeed())
	upload := creation.ID
	var cp domain.Checkpoint
	count := 0
	paths := map[string][]string{
		"mulgae": {"assets/recovery.js", "assets/style.css", "recovery/compose.html", "recovery/inventory.html"},
		"gaori":  {"assets/gaori/illustrations.js", "assets/style.css", "gaori/lifecycle.html", "gaori/outcomes.html"},
	}[name]
	for _, relative := range paths {
		data := readTree(name, relative)
		if marker != "" && strings.HasSuffix(relative, ".html") {
			data = append(data, []byte("<p>"+marker+"</p>")...)
		}
		hash := sha256.Sum256(data)
		length := int64(len(data))
		ack, e := f.core.Put(context.Background(), f.token, upload, importer.Chunk{Path: filepath.ToSlash(relative), Kind: "file", Hash: hex.EncodeToString(hash[:]), Length: &length, Final: true}, bytes.NewReader(data))
		if e != nil {
			Fail(e.Error())
		}
		cp = ack.Checkpoint
		count++
	}
	Expect(count).To(Equal(4))
	cp.Generation++
	cp.Complete = true
	accepted, e := f.core.Complete(context.Background(), f.token, upload, corpusKey(t), cp)
	Expect(e).NotTo(HaveOccurred())
	Expect(f.core.Process(context.Background(), corpusDecoded(t, accepted)["job_id"])).To(Succeed())
	doc, version := f.imported(t, upload, "")
	var index domain.SearchIndex
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error { var e error; index, e = tx.SearchIndex(version); return e })).To(Succeed())
	return doc, version, index.JobID
}

func inMemoryTreeReader(name, relative string) []byte {
	return []byte(inMemorySampleTrees[name][relative])
}

func corpusFinish(f *corpusBaseFixture, job string) {
	w := search.NewWorker(f.store, f.store)
	w.NewSpool = newMemSpool
	for turns := 0; turns < 100; turns++ {
		j, e := f.store.Job(context.Background(), job)
		Expect(e).NotTo(HaveOccurred())
		if j.State == "completed" {
			return
		}
		Expect(w.Process(context.Background(), job)).To(Succeed())
	}
	Fail("sample index did not finish")
}

func corpusToken(f *corpusBaseFixture, scope domain.CredentialScope) string {
	token, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	id := corpusKey(GinkgoT())
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		state, e := tx.AuthState()
		if e != nil {
			return e
		}
		if e = tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: id, BindingID: id, Active: true, Scope: scope, Revision: 1}); e != nil {
			return e
		}
		config, e := tx.Configuration()
		if e != nil {
			return e
		}
		permissions := map[string]int64{}
		for _, p := range scope.ProjectIDs {
			x, e := tx.Scope(p)
			if e != nil {
				return e
			}
			permissions[p] = x.Project.PermissionsRevision
		}
		return tx.PutScopedCredential(domain.ScopedCredential{ID: id, PrincipalID: id, TokenHash: sec.Verifier("workflow", token), AuthEpoch: state.AuthEpoch, Scope: scope, Permissions: permissions, ConfigRevision: config.Revision, CreatedAt: time.Now().UTC().Truncate(time.Millisecond), Revision: 1})
	})).To(Succeed())
	return token
}

type corpusObservation struct {
	name, version string
	before, after query.SearchPage
}

type corpusFixture struct {
	f                                      *corpusBaseFixture
	allowed, deniedProject, scoped, denied string
	versions                               []string
	documents                              map[string]string
	byName                                 map[string]string
	observations                           []corpusObservation
	q                                      *query.Service
}

func corpusSetup(exhaustive bool, readTree func(name, relative string) []byte) *corpusFixture {
	f := newCorpusBaseFixture(GinkgoT())
	s := &corpusFixture{f: f, allowed: f.project, deniedProject: corpusKey(GinkgoT()), documents: map[string]string{}, byName: map[string]string{}}
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
		return tx.CreateProject(domain.Project{ID: s.deniedProject, Name: "SC19 denied"})
	})).To(Succeed())
	for _, name := range []string{"mulgae", "gaori"} {
		f.project = s.allowed
		if !exhaustive && name == "gaori" {
			f.project = s.deniedProject
		}
		doc, version, job := corpusImportWithReader(f, name, "", readTree)
		s.documents[name] = doc
		s.byName[name] = version
		s.versions = append(s.versions, version)
		worker := search.NewWorker(f.store, f.store)
		worker.NewSpool = newMemSpool
		partial := false
		var lastJob domain.Job
		for turns := 0; turns < 30; turns++ {
			Expect(worker.Process(context.Background(), job)).To(Succeed())
			j, e := f.store.Job(context.Background(), job)
			Expect(e).NotTo(HaveOccurred())
			lastJob = j
			var progress struct {
				Done  string `json:"pages_done"`
				Total string `json:"pages_total"`
			}
			Expect(json.Unmarshal(j.Result, &progress)).To(Succeed())
			if progress.Done == "1" && progress.Total == "2" {
				partial = true
				break
			}
		}
		Expect(partial).To(BeTrue(), "last job state=%s result=%s", lastJob.State, string(lastJob.Result))
		before, e := query.New(f.store, f.auth, nil).Search(context.Background(), f.token, query.SearchOptions{Text: "sc19-no-match-unique", Options: query.Options{Project: f.project}})
		Expect(e).NotTo(HaveOccurred())
		f.reopen(GinkgoT())
		corpusFinish(f, job)
		after, e := query.New(f.store, f.auth, nil).Search(context.Background(), f.token, query.SearchOptions{Text: "sc19-no-match-unique", Options: query.Options{Project: f.project}})
		Expect(e).NotTo(HaveOccurred())
		s.observations = append(s.observations, corpusObservation{name, version, before, after})
	}
	f.project = s.allowed
	readable := s.versions
	if !exhaustive {
		readable = []string{s.byName["mulgae"]}
	}
	s.scoped = corpusToken(f, domain.CredentialScope{Kind: "workflow", Actions: []string{"version.read"}, ProjectIDs: []string{s.allowed}, VersionIDs: readable})
	s.denied = corpusToken(f, domain.CredentialScope{Kind: "workflow", Actions: []string{"job.read"}, ProjectIDs: []string{s.allowed}, VersionIDs: readable})
	s.q = query.New(f.store, f.auth, nil)
	return s
}

func corpusSpecs(exhaustive bool, readTree func(name, relative string) []byte, verify func(*corpusFixture)) {
	var s *corpusFixture
	BeforeAll(func() { s = corpusSetup(exhaustive, readTree) })
	It("SC19 deterministic checkpoint interruption reports partial separately from zero then completes both sample trees", func() {
		Expect(s.observations).To(HaveLen(2))
		observations := []any{}
		for _, row := range s.observations {
			Expect(row.before.Items).To(BeEmpty())
			Expect(row.before.Index.State).To(BeElementOf("pending", "partial"))
			Expect(row.before.Index.HTMLPending).NotTo(Equal("0"))
			Expect(row.after.Items).To(BeEmpty())
			Expect(row.after.Index.State).To(Equal("complete"))
			Expect(row.after.Index.HTMLPending).To(Equal("0"))
			observations = append(observations, map[string]any{"sample": row.name, "version": row.version, "partial": row.before.Index, "complete": row.after.Index})
		}
		AddReportEntry("SC19_partial", ReportEntryVisibilityFailureOrVerbose, observations)
	})
	if exhaustive {
		It("SC19 named-project owner-default scoped and denied variants exclude F10 and trash sample canaries including cursor and events", func() { verify(s) })
	} else {
		It("SC19 lean actual sample preserves scoped cursor and masks F10 trash bytes counts snippets and events", func() { verify(s) })
	}
}

var _ = Describe("SC19 real sample seeded variants", Ordered, Label("integration"), func() {
	corpusSpecs(false, inMemoryTreeReader, corpusLean)
})

func corpusLean(s *corpusFixture) {
	f, q := s.f, s.q
	hidden := s.byName["gaori"]
	marker := "await_run"
	options := query.SearchOptions{Text: "source", Options: query.Options{Kind: "region", Limit: 2}}
	readers := []struct{ name, token, project string }{{"owner-default-named-project", f.token, s.allowed}, {"scoped", s.scoped, ""}}
	baseline := map[string]query.SearchPage{}
	for _, reader := range readers {
		o := options
		o.Project = reader.project
		page, e := q.Search(context.Background(), reader.token, o)
		Expect(e).NotTo(HaveOccurred())
		Expect(page.NextCursor).NotTo(BeNil())
		Expect(page.TotalMatches).NotTo(Equal("0"))
		baseline[reader.name] = page
	}
	positive, e := q.Search(context.Background(), f.token, query.SearchOptions{Text: marker, Options: query.Options{Kind: "region"}})
	Expect(e).NotTo(HaveOccurred())
	Expect(positive.Items).NotTo(BeEmpty())
	Expect(positive.Items[0].VersionID).To(Equal(hidden))
	checkAbsent := func(token string) {
		page, e := q.Search(context.Background(), token, query.SearchOptions{Text: marker, Options: query.Options{Kind: "region"}})
		Expect(e).NotTo(HaveOccurred())
		Expect(page.Items).To(BeEmpty())
		Expect(page.TotalMatches).To(Equal("0"))
		Expect(page.NextCursor).To(BeNil())
		raw, _ := json.Marshal(page)
		Expect(string(raw)).NotTo(ContainSubstring(hidden))
		// The response echoes the caller's query; only returned content is protected.
		items, _ := json.Marshal(page.Items)
		Expect(string(items)).NotTo(ContainSubstring(marker))
	}
	checkAbsent(s.scoped) // F10 project denied, without a project filter masking the authorization check.
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error { return tx.TestTrashDocument(s.documents["gaori"]) })).To(Succeed())
	checkAbsent(f.token) // The same actual indexed sample is now hidden by default active lifecycle.
	checkAbsent(s.scoped)
	for _, reader := range readers {
		o := options
		o.Project = reader.project
		page, e := q.Search(context.Background(), reader.token, o)
		Expect(e).NotTo(HaveOccurred())
		Expect(page.TotalMatches).To(Equal(baseline[reader.name].TotalMatches))
		Expect(page.Index).To(Equal(baseline[reader.name].Index))
		Expect(page.Items).To(Equal(baseline[reader.name].Items))
		Expect(page.NextCursor).To(Equal(baseline[reader.name].NextCursor))
		raw, _ := json.Marshal(page)
		Expect(string(raw)).NotTo(ContainSubstring(hidden))
		Expect(string(raw)).NotTo(ContainSubstring(marker))
		payload, e := base64.RawURLEncoding.DecodeString(*page.NextCursor)
		Expect(e).NotTo(HaveOccurred())
		Expect(string(payload)).NotTo(ContainSubstring(hidden))
	}
	_, e = q.Search(context.Background(), s.denied, options)
	Expect(e).To(HaveOccurred())
	var epoch string
	Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error { var e error; epoch, _, e = tx.EventHead(); return e })).To(Succeed())
	checked := 0
	var after int64
	for {
		events, e := f.store.Events(context.Background(), epoch, after, 64)
		Expect(e).NotTo(HaveOccurred())
		if len(events) == 0 {
			break
		}
		after = events[len(events)-1].Sequence
		for _, event := range events {
			if event.ResourceID != hidden {
				continue
			}
			for _, token := range []string{f.token, s.scoped, s.denied} {
				visible, e := f.auth.FilterEvent(context.Background(), token, event)
				Expect(e).NotTo(HaveOccurred())
				Expect(visible.ResourceID).To(BeEmpty())
				Expect(visible.Body).To(BeEmpty())
				Expect(visible.Kind).To(Equal("library.invalidated"))
				checked++
			}
		}
	}
	Expect(checked).To(BeNumerically(">", 0))
	AddReportEntry("SC19_lean", ReportEntryVisibilityFailureOrVerbose, map[string]any{"imports": 2, "variants": 3, "event_checks": checked, "scope": "in-memory two-tree fixture as F10 then trash; full four-copy/15-query real-sample matrix is manual_sc19"})
}
