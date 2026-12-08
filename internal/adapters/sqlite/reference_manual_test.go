//go:build manual_references

package sqlite

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/references"
	"haeryong.local/haeryong/internal/application/search"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"io"
	"math/rand/v2"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"
)

type searchBytes struct {
	filesMu sync.RWMutex
	files   map[string]string
	fail    error
	onRead  func(string)
}

func (b *searchBytes) Read(_ context.Context, o domain.Object, _ domain.Pin, consume func(io.ReadSeeker) error) error {
	if b.onRead != nil {
		b.onRead(o.Hash)
	}
	if b.fail != nil {
		return b.fail
	}
	b.filesMu.RLock()
	raw := b.files[o.Hash]
	b.filesMu.RUnlock()
	return consume(strings.NewReader(raw))
}

type searchObserved struct {
	app.Store
	afterBody func()
	saw       bool
}
type searchObservedTx struct {
	app.WriteTx
	owner *searchObserved
}

func (t searchObservedTx) PutSearchChunk(c domain.SearchChunk) error {
	err := t.WriteTx.PutSearchChunk(c)
	if err == nil && c.Part == "body" {
		t.owner.saw = true
	}
	return err
}
func (s *searchObserved) Write(ctx context.Context, f func(app.WriteTx) error) error {
	err := s.Store.Write(ctx, func(tx app.WriteTx) error { return f(searchObservedTx{tx, s}) })
	if err == nil && s.saw && s.afterBody != nil {
		s.saw = false
		f := s.afterBody
		s.afterBody = nil
		f()
	}
	return err
}

func workerSeed(s *Store) (string, *searchBytes) {
	bytes := &searchBytes{files: map[string]string{}}
	h, err := s.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.CreateDocument(domain.Document{ID: "worker-doc", ProjectID: h.Library.UnfiledProjectID, Title: "Worker"}); err != nil {
			return err
		}
		if err := tx.CreateContentSet("worker-set", digest([]byte("inventory"))); err != nil {
			return err
		}
		for _, path := range []string{"a.html", "b.html", "untouched.bin"} {
			text := "<html><title>Authored</title><p id='retry'>readSource 한국어 " + strings.Repeat("tail ", 10000) + " EOF-" + path + "</p></html>"
			hash := digest([]byte(text))
			bytes.files[hash] = text
			if err := tx.PutDurableObject(domain.Object{Hash: hash, Size: int64(len(text)), State: "ready"}); err != nil {
				return err
			}
			if err := tx.PutEntry(domain.Entry{ContentSetID: "worker-set", Path: path, Kind: "file", Hash: hash, Size: int64(len(text))}); err != nil {
				return err
			}
		}
		if err := tx.SealContentSet("worker-set"); err != nil {
			return err
		}
		if err := tx.PutVersion(domain.Version{ID: "worker-version", DocumentID: "worker-doc", ContentSetID: "worker-set", Title: "Worker", ViewerProfile: "html_js_v1", SourceBasis: "unverified"}); err != nil {
			return err
		}
		for _, path := range []string{"a.html", "b.html"} {
			if err := tx.PutPage(domain.Page{VersionID: "worker-version", Path: path, Metadata: []byte(`{"label":"SuppliedLabel"}`)}); err != nil {
				return err
			}
			if err := tx.PutRegion(domain.Region{VersionID: "worker-version", PagePath: path, ID: "retry"}); err != nil {
				return err
			}
		}
		return tx.PublishVersion("worker-version", 1)
	})).To(Succeed())
	var index domain.SearchIndex
	Expect(s.Write(ctx, func(tx app.WriteTx) error { var err error; index, err = tx.SearchIndex("worker-version"); return err })).To(Succeed())
	return index.JobID, bytes
}
func driveSearch(s *Store, w *search.Worker, id string) domain.Job {
	for turn := 0; turn < 100; turn++ {
		j, err := s.Job(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		if terminal(j.State) {
			return j
		}
		Expect(w.Process(ctx, id)).To(Succeed())
	}
	Fail("derived work failed to settle")
	return domain.Job{}
}
func searchCount(s *Store, query string, args ...any) int {
	var n int
	Expect(s.db.QueryRowContext(ctx, query, args...).Scan(&n)).To(Succeed())
	return n
}
func toExtract(s *Store, w *search.Worker, id string) {
	for i := 0; i < 20; i++ {
		var index domain.SearchIndex
		Expect(s.Write(ctx, func(tx app.WriteTx) error { var e error; index, e = tx.SearchIndex("worker-version"); return e })).To(Succeed())
		if index.DiscoveryComplete {
			return
		}
		Expect(w.Process(ctx, id)).To(Succeed())
	}
	Fail("inventory failed to advance")
}

func searchID() string { id, e := service.NewID(); Expect(e).NotTo(HaveOccurred()); return id }
func seedSearchTree(s *Store, project, doc, base string, files map[string]string, metadata ...func(app.WriteTx, string) error) (string, string, *searchBytes) {
	v, set := searchID(), searchID()
	b := &searchBytes{files: map[string]string{}}
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if doc == "" {
			doc = searchID()
			if e := tx.CreateDocument(domain.Document{ID: doc, ProjectID: project, Title: "Control"}); e != nil {
				return e
			}
		}
		if e := tx.CreateContentSet(set, digest([]byte(set))); e != nil {
			return e
		}
		for path, text := range files {
			hash := digest([]byte(text))
			b.files[hash] = text
			if e := tx.PutDurableObject(domain.Object{Hash: hash, Size: int64(len(text)), State: "ready"}); e != nil {
				return e
			}
			if e := tx.PutEntry(domain.Entry{ContentSetID: set, Path: path, Kind: "file", Hash: hash, Size: int64(len(text))}); e != nil {
				return e
			}
		}
		if e := tx.SealContentSet(set); e != nil {
			return e
		}
		if e := tx.PutVersion(domain.Version{ID: v, DocumentID: doc, BaseVersionID: base, ContentSetID: set, Title: "Control", ViewerProfile: "html_js_v1", SourceBasis: "unverified"}); e != nil {
			return e
		}
		for path := range files {
			if strings.HasSuffix(path, ".html") {
				if e := tx.PutPage(domain.Page{VersionID: v, Path: path}); e != nil {
					return e
				}
			}
		}
		for _, apply := range metadata {
			if e := apply(tx, v); e != nil {
				return e
			}
		}
		d, e := tx.Document(doc)
		if e != nil {
			return e
		}
		return tx.PublishVersion(v, d.Revision)
	})).To(Succeed())
	return v, doc, b
}
func finishSearch(s *Store, v string, b *searchBytes) {
	var index domain.SearchIndex
	Expect(s.Write(ctx, func(tx app.WriteTx) error { var e error; index, e = tx.SearchIndex(v); return e })).To(Succeed())
	Expect(driveSearch(s, search.NewWorker(s, b), index.JobID).State).To(Equal("completed"))
}
func searchToken(s *Store, scope domain.CredentialScope) string {
	token, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	id := searchID()
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		a, e := tx.AuthState()
		if e != nil {
			return e
		}
		if e = tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: id, BindingID: id, Active: true, Scope: scope, Revision: 1}); e != nil {
			return e
		}
		permissions := map[string]int64{}
		var config int64
		for _, p := range scope.ProjectIDs {
			x, e := tx.Scope(p)
			if e != nil {
				return e
			}
			permissions[p] = x.Project.PermissionsRevision
			config = x.ConfigRevision
		}
		if config == 0 {
			c, e := tx.Configuration()
			if e != nil {
				return e
			}
			config = c.Revision
		}
		return tx.PutScopedCredential(domain.ScopedCredential{ID: id, PrincipalID: id, TokenHash: sec.Verifier("workflow", token), AuthEpoch: a.AuthEpoch, Scope: scope, Permissions: permissions, ConfigRevision: config, CreatedAt: time.Now().UTC().Truncate(time.Millisecond), Revision: 1})
	})).To(Succeed())
	return token
}
func searchFixture() (*Store, *appauth.Service, string, string) {
	s, a, _, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), a, "search owner")
	h, e := s.Health(ctx)
	Expect(e).NotTo(HaveOccurred())
	return s, a, owner.Token, h.Library.UnfiledProjectID
}
func runSearch(q *query.Service, token, text, kind string) query.SearchPage {
	out, e := q.Search(ctx, token, query.SearchOptions{Options: query.Options{Kind: kind}, Text: text})
	Expect(e).NotTo(HaveOccurred())
	return out
}
func paths(hits []query.SearchHit) []string {
	out := []string{}
	for _, h := range hits {
		if h.PagePath != nil {
			out = append(out, *h.PagePath)
		}
	}
	return out
}

type referenceWorld struct {
	s         *Store
	writer    *service.LockedProfile
	bytes     *searchBytes
	n         int
	wantError error
}

func (f *referenceWorld) id() string { f.n++; return fmt.Sprintf("a0000000-0000-4000-8000-%012d", f.n) }
func (f *referenceWorld) publish(refs []any, body string) string {
	return f.publishVersion(refs, body, "")
}
func (f *referenceWorld) publishVersion(refs []any, body, base string) string {
	return f.publishTree(refs, body, base, nil, nil)
}
func (f *referenceWorld) publishTree(refs []any, body, base string, entries []domain.Entry, pages []string) string {
	GinkgoHelper()
	version, document, set := f.id(), f.id(), f.id()
	if refs == nil {
		refs = []any{}
	}
	raw, _ := json.Marshal(map[string]any{"schema_version": "1.0", "viewer_profile": "html_js_v1", "references": refs})
	manifest, page := digest(raw), digest([]byte(body))
	f.bytes.files[manifest] = string(raw)
	f.bytes.files[page] = body
	h, err := f.s.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	revision := int64(1)
	if base != "" {
		v, err := f.s.Version(ctx, base)
		Expect(err).NotTo(HaveOccurred())
		document = v.DocumentID
		d, err := f.s.Document(ctx, document)
		Expect(err).NotTo(HaveOccurred())
		revision = d.Revision
	}
	writeErr := f.s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.CreateContentSet(set, digest(nil)); err != nil {
			return err
		}
		for _, o := range []domain.Object{{Hash: manifest, Size: int64(len(raw)), State: "ready"}, {Hash: page, Size: int64(len(body)), State: "ready"}} {
			if err := tx.PutDurableObject(o); err != nil {
				return err
			}
		}
		if err := tx.PutEntry(domain.Entry{ContentSetID: set, Path: "page.html", Kind: "file", Hash: page, Size: int64(len(body))}); err != nil {
			return err
		}
		for _, entry := range entries {
			entry.ContentSetID = set
			if entry.Kind == "file" {
				entry.Hash = page
				entry.Size = int64(len(body))
			}
			if err := tx.PutEntry(entry); err != nil {
				return err
			}
		}
		if err := tx.SealContentSet(set); err != nil {
			return err
		}
		metadataID := ""
		if len(pages) > 0 {
			metadataID = f.id()
			if err := tx.CreateMetadataIndex(domain.MetadataIndex{ID: metadataID, PrincipalID: "system", Hash: manifest, ContentSetID: set}); err != nil {
				return err
			}
			for _, name := range pages {
				raw, _ := json.Marshal(map[string]any{"page_path": name, "label": "Explicit HTML page"})
				if err := tx.PutImportMetadata(metadataID, "pages", name, raw); err != nil {
					return err
				}
			}
		}
		return tx.FinalizeImport(domain.ImportIntent{JobID: metadataID, NewDocument: base == "", DocumentID: document, ProjectID: h.Library.UnfiledProjectID, DocumentRevision: revision, Title: "References"}, domain.Version{ID: version, DocumentID: document, BaseVersionID: base, ContentSetID: set, ManifestSHA: manifest, PayloadSHA: digest(nil), Title: "References", ViewerProfile: "html_js_v1", SourceBasis: "unverified"})
	})
	if f.wantError != nil {
		Expect(writeErr).To(MatchError(f.wantError))
	} else {
		Expect(writeErr).To(Succeed())
	}
	return version
}
func (f *referenceWorld) declaration(target, id string) map[string]any {
	GinkgoHelper()
	v, err := f.s.Version(ctx, target)
	Expect(err).NotTo(HaveOccurred())
	return map[string]any{"id": id, "document_id": v.DocumentID, "version_id": target, "page_path": "page.html", "region_id": "retry", "from": map[string]any{"page_path": "page.html", "region_id": "retry"}}
}
func (f *referenceWorld) job(version, kind string) domain.Job {
	GinkgoHelper()
	var id string
	Expect(f.s.db.QueryRow(`SELECT job_id FROM derived_work WHERE version_id=? AND work_kind=? ORDER BY extractor_revision DESC LIMIT 1`, version, kind).Scan(&id)).To(Succeed())
	j, err := f.s.Job(ctx, id)
	Expect(err).NotTo(HaveOccurred())
	return j
}
func (f *referenceWorld) run(version, kind string) {
	GinkgoHelper()
	var p work.Processor
	if kind == "search" {
		p = search.NewWorker(f.s, f.bytes)
	} else {
		p = references.NewWorker(f.s, f.bytes)
	}
	id := f.job(version, kind).ID
	for i := 0; i < 100; i++ {
		j, err := f.s.Job(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		if j.State == "completed" {
			return
		}
		Expect(j.State).NotTo(Or(Equal("failed"), Equal("cancelled")))
		Expect(p.Process(ctx, id)).To(Succeed())
	}
	Fail("reference fixture did not reach terminal checkpoint")
}
func (f *referenceWorld) hold(version string) {
	GinkgoHelper()
	p := search.NewWorker(f.s, f.bytes)
	id := f.job(version, "search").ID
	for i := 0; i < 30; i++ {
		var index domain.SearchIndex
		Expect(f.s.Write(ctx, func(tx app.WriteTx) error { var err error; index, err = tx.SearchIndex(version); return err })).To(Succeed())
		if index.DiscoveryComplete {
			return
		}
		Expect(p.Process(ctx, id)).To(Succeed())
	}
	Fail("fixture did not reach held page EOF")
}

func (f *referenceWorld) edge(source, id string) (e domain.AuthoredEdge, err error) {
	err = f.s.Write(ctx, func(tx app.WriteTx) error { var err error; e, err = tx.AuthoredEdge(source, id); return err })
	return
}
func (f *referenceWorld) restart() {
	GinkgoHelper()
	Expect(f.s.Close()).To(Succeed())
	f.s = New(nil)
	state, _, err := f.s.Prepare(ctx, f.writer.Profile)
	Expect(err).NotTo(HaveOccurred())
	Expect(state.Ready).To(BeTrue())
}

// Barrier wrapping uses the public typed port and yields AFTER Write returns.
// It independently checks the durable row immediately before resolution begins.
type referenceBarrier struct {
	app.Store
	source, id           string
	before               func()
	after                func()
	observed, checkpoint bool
}
type referenceBarrierTx struct {
	app.WriteTx
	b *referenceBarrier
}

func (t referenceBarrierTx) AuthoredReference(v, id string) (domain.AuthoredReference, error) {
	if v == t.b.source && id == t.b.id {
		t.b.observed = true
	}
	return t.WriteTx.AuthoredReference(v, id)
}
func (t referenceBarrierTx) PutDerivedWork(w domain.DerivedWork) error {
	if w.WorkKind == "references" {
		var c struct{ Phase, After string }
		if json.Unmarshal([]byte(w.AfterPath), &c) == nil && c.Phase == "outgoing" && c.After == t.b.id {
			t.b.checkpoint = true
		}
	}
	return t.WriteTx.PutDerivedWork(w)
}
func (b *referenceBarrier) Write(ctx context.Context, apply func(app.WriteTx) error) error {
	err := b.Store.Write(ctx, func(tx app.WriteTx) error { return apply(referenceBarrierTx{tx, b}) })
	if b.observed && b.before != nil {
		b.observed = false
		b.before()
	}
	if err == nil && b.checkpoint && b.after != nil {
		b.checkpoint = false
		f := b.after
		b.after = nil
		f()
	}
	return err
}

func referenceRowsSnapshot(s *Store) []byte {
	GinkgoHelper()
	snapshot := map[string][][]any{}
	for _, name := range []string{"authored_references", "reference_materializations", "authored_edges", "derived_work", "jobs", "events"} {
		rows, err := s.db.Query("SELECT * FROM " + name + " ORDER BY rowid")
		Expect(err).NotTo(HaveOccurred())
		cols, err := rows.Columns()
		Expect(err).NotTo(HaveOccurred())
		for rows.Next() {
			values := make([]any, len(cols))
			ptrs := make([]any, len(cols))
			for i := range values {
				ptrs[i] = &values[i]
			}
			Expect(rows.Scan(ptrs...)).To(Succeed())
			snapshot[name] = append(snapshot[name], values)
		}
		Expect(rows.Err()).To(Succeed())
		Expect(rows.Close()).To(Succeed())
	}
	raw, err := json.Marshal(snapshot)
	Expect(err).NotTo(HaveOccurred())
	return raw
}
func referenceHead(s *Store) (string, int64) {
	GinkgoHelper()
	var epoch string
	var seq int64
	Expect(s.Write(ctx, func(tx app.WriteTx) error { var err error; epoch, seq, err = tx.EventHead(); return err })).To(Succeed())
	return epoch, seq
}
func referenceHTTP(h *httpv1.Handler, method, token, target string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	r.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

var _ = Describe("RF03 manual reference variants", Label("manual_references"), func() {
	It("RF03 manual_references rejects malformed query IDs, stale permissions and hidden anchors", func() {
		// Exhaustive lifecycle/anchor variants share the existing read projection fixture
		// rather than repeating the canonical import/transfer workload.
		s, a, _, _ := authFixture(GinkgoT())
		_, poll := pairOwner(GinkgoT(), a, "manual references")
		f := &referenceWorld{s: s, bytes: &searchBytes{files: map[string]string{}}}
		q := query.New(s, a, f.bytes)
		targetBody := "<p id='dup'>one</p><p id='dup'>two</p>"
		target := f.publishTree(nil, targetBody, "", []domain.Entry{{Path: "Ångström.html", Kind: "file"}, {Path: "Ångström.html", Kind: "file"}}, nil)
		f.run(target, "search")
		f.run(target, "references")
		refs := []any{}
		for i, region := range []string{"dup", "missing"} {
			r := f.declaration(target, fmt.Sprint(i))
			r["region_id"] = region
			delete(r, "from")
			refs = append(refs, r)
		}
		r := f.declaration(target, "ambiguous-path")
		r["page_path"] = "Ångström.html"
		r["region_id"] = nil
		delete(r, "from")
		refs = append(refs, r)
		same := f.declaration(target, "same")
		same["region_id"] = "dup"
		same["from"] = map[string]any{"page_path": "page.html", "region_id": "left"}
		refs = append(refs, same)
		sourceBody := "<section id='left'><a data-haeryong-reference='0'>one</a><a id='child-one' data-haeryong-reference='same'>same</a><a id='child-two' data-haeryong-reference='same'>same</a></section><section id='right'><a data-haeryong-reference='0'>two</a></section>"
		source := f.publishTree(refs, sourceBody, "", []domain.Entry{{Path: "other.html", Kind: "file"}}, nil)
		f.run(source, "search")
		f.run(source, "references")
		list, err := q.References(ctx, poll.Token, source, query.Options{})
		Expect(err).NotTo(HaveOccurred())
		Expect(*list.Items[0].Reason).To(Equal("anchor_ambiguous"))
		Expect(*list.Items[1].Reason).To(Equal("anchor_missing"))
		page := "page.html"
		bound, err := q.ResolveReference(ctx, poll.Token, source, "0", query.ReferenceOptions{Page: &page})
		Expect(err).NotTo(HaveOccurred())
		Expect(*bound.Reason).To(Equal("ambiguous_reference_context"))
		Expect(bound.Target).To(BeNil())
		Expect(bound.EdgeID).To(BeNil())
		region := "left"
		sameRow, err := q.ResolveReference(ctx, poll.Token, source, "same", query.ReferenceOptions{Page: &page, Region: &region})
		Expect(err).NotTo(HaveOccurred())
		Expect(*sameRow.Reason).To(Equal("anchor_ambiguous"), "identical page/region placements share one declaration")
		Expect(*list.Items[2].Reason).To(Equal("ambiguous_path"))
		_, err = q.ResolveReference(ctx, poll.Token, source, "ambiguous-path", query.ReferenceOptions{})
		var invalid *query.ReferenceInvalid
		Expect(err).To(BeAssignableToTypeOf(invalid))
		h := httpv1.New(q, nil, nil)
		base := "/api/v1/versions/" + source + "/references"
		for _, suffix := range []string{"?limit=0", "?limit=201", "?cursor=bad", "?unknown=x", "?limit=1&limit=2", "/resolve", "/resolve?reference_id=0&region_id=r", "/resolve?reference_id=0&reference_id=1", "/resolve?reference_id=%FF", "/resolve?reference_id=0&page_path=../bad", "/resolve?reference_id=0&page_path="} {
			for _, method := range []string{"GET", "HEAD"} {
				w := referenceHTTP(h, method, poll.Token, base+suffix)
				Expect(w.Code).To(Equal(400), suffix)
				if method == "HEAD" {
					Expect(w.Body.Len()).To(BeZero())
				} else {
					Expect(w.Body.String()).To(ContainSubstring("pointer"))
				}
			}
		}
		token := searchToken(s, domain.CredentialScope{Kind: "workflow", Actions: []string{"version.read"}, ProjectIDs: []string{func() string {
			h, e := s.Health(ctx)
			Expect(e).NotTo(HaveOccurred())
			return h.Library.UnfiledProjectID
		}()}, VersionIDs: []string{source}})
		_, err = s.db.Exec(`UPDATE search_units SET input_hash=? WHERE version_id=? AND kind='page'`, digest([]byte("contradictory immutable input")), target)
		Expect(err).NotTo(HaveOccurred())
		visible, err := q.ResolveReference(ctx, poll.Token, source, "0", query.ReferenceOptions{})
		Expect(err).NotTo(HaveOccurred())
		Expect(*visible.Reason).To(Equal("anchor_drift"))
		Expect(visible.ReaderURL).NotTo(BeNil())
		masked, err := q.References(ctx, token, source, query.Options{})
		Expect(err).NotTo(HaveOccurred())
		for _, row := range masked.Items {
			Expect(*row.Reason).To(Equal("target_unavailable"))
			Expect(row.Target).To(BeNil())
		}
		targetVersion, err := s.Version(ctx, target)
		Expect(err).NotTo(HaveOccurred())
		_, err = s.db.Exec(`UPDATE documents SET lifecycle='trash' WHERE document_id=?`, targetVersion.DocumentID)
		Expect(err).NotTo(HaveOccurred())
		_, err = q.ResolveReference(ctx, poll.Token, source, "0", query.ReferenceOptions{})
		Expect(err).To(MatchError(domain.ErrNotFound))
		_, err = s.db.Exec(`UPDATE documents SET lifecycle='active' WHERE document_id=?`, targetVersion.DocumentID)
		Expect(err).NotTo(HaveOccurred())
		_, err = s.db.Exec(`UPDATE projects SET permissions_revision=permissions_revision+1`)
		Expect(err).NotTo(HaveOccurred())
		_, err = q.References(ctx, token, source, query.Options{})
		Expect(err).To(MatchError(domain.ErrDenied))
	})

})

// Observe actual target eligibility/structure reads without changing SQL.

func referenceCoverage() map[string]string {
	out := map[string]string{}
	add := func(actor, state, source string, surfaces ...string) {
		for _, surface := range surfaces {
			out[actor+"|"+state+"|"+surface] = source
		}
	}
	const projection = "reference_events_test.go RF02-READONLY/RF03 pending-ready-denied"
	add("owner", "active", projection, "list", "head-list", "head-resolve")
	add("source-only", "active", projection, "list", "resolve", "head-list", "head-resolve")
	add("source+target", "active", projection, "list", "resolve", "head-list", "head-resolve")
	add("missing-read", "active", projection, "list", "head-list")
	add("owner", "archived", "reference_events_test.go RF03 seeded archive/trash/history", "resolve")
	add("owner", "trash", "reference_events_test.go RF03 seeded archive/trash/history", "list", "resolve")
	add("owner", "purged-edge", "reference_events_test.go RF03 no-prior-GET historical", "resolve", "head-resolve")
	add("source+target", "purged-edge", "reference_events_test.go RF03 no-prior-GET historical", "resolve", "head-resolve")
	add("source-only", "purged-edge", "reference_events_test.go RF03 historical source-only", "resolve")
	add("owner", "purged-no-edge", "reference_events_test.go RF03 historical no edge", "resolve")
	add("source-only", "active", "reference_events_test.go RF03-E paired live/replay", "event-live", "event-replay")
	add("owner", "active", "reference_events_test.go RF03-E authorized target subscriber", "event-live")
	add("source+target", "active", "reference_events_test.go RF03-E authorized target subscriber", "event-live")
	add("stale", "active", "reference_events_test.go existing manual_references stale grant", "list")
	return out
}

// Success envelopes require every contract member, including CLI error:null.
func matrixSuccess(raw []byte, cli bool) error {
	var actual map[string]any
	if err := json.Unmarshal(raw, &actual); err != nil {
		return fmt.Errorf("invalid success JSON: %w", err)
	}
	requestID, ok := actual["request_id"].(string)
	id, err := uuid.Parse(requestID)
	if !ok || err != nil || id.String() != requestID {
		return fmt.Errorf("success request_id is not a canonical UUID")
	}
	data, present := actual["data"]
	want := map[string]any{"data": data, "request_id": requestID}
	if cli {
		want["error"] = nil
	}
	if !present || !reflect.DeepEqual(actual, want) {
		return fmt.Errorf("success envelope differs from exact contract (CLI %t)", cli)
	}
	return nil
}

// Fixture declarations and the registry define every member, never observed output.
func matrixReferenceData(raw []byte, resolve bool, resolution, document, version, edge string) error {
	view := map[string]any{
		"id": "pin", "from": map[string]any{"page_path": "page.html", "region_id": "retry"},
		"relation": nil, "label": nil, "resolution": resolution, "reason": nil,
		"edge_id": nil, "target": nil, "reader_url": nil,
	}
	switch resolution {
	case "resolved":
		view["label"] = "F10RegionLabelCanary"
		view["edge_id"] = edge
		view["target"] = map[string]any{
			"document_id": document, "version_id": version, "page_path": "page.html", "region_id": "retry",
			"requested_path": "page.html", "resolved_path": "page.html", "page_query": "", "page_fragment": "",
		}
		view["reader_url"] = "/documents/" + document + "/versions/" + version + "?page=" + url.QueryEscape("page.html") + "#region=" + url.QueryEscape("retry")
	case "unavailable":
		// The closed unavailable branch permits no private diagnostic reason.
		view["reason"] = "target_unavailable"
	case "tombstoned":
		view["target"] = map[string]any{"document_id": document, "version_id": version}
	default:
		return fmt.Errorf("unexpected fixture resolution %q", resolution)
	}
	var want any = view
	if !resolve {
		live := "0"
		if resolution == "resolved" {
			live = "1"
		}
		want = map[string]any{"counts": map[string]any{"edge_count": live, "referenced_document_count": live}, "items": []any{view}, "next_cursor": nil, "materialization": map[string]any{"state": "ready", "reason": nil}}
	}
	var actual any
	if err := json.Unmarshal(raw, &actual); err != nil {
		return fmt.Errorf("invalid reference data JSON: %w", err)
	}
	if !reflect.DeepEqual(actual, want) {
		return fmt.Errorf("reference data differs from exact %s projection (resolve %t)", resolution, resolve)
	}
	return nil
}

func matrixVisibleEvent(event domain.Event, version string, revision int64) error {
	if event.Kind != "references.updated" || event.ResourceKind != "version" || event.ResourceID != version || len(event.Body) != 0 || event.Revision != revision {
		return fmt.Errorf("visible event violates independent materialization contract for version %s", version)
	}
	return nil
}

// Check both wire spelling and JSON semantics with the same hidden-data set.
func matrixHiddenData(raw []byte, hidden []string) error {
	check := func(text string) error {
		for _, value := range hidden {
			if value != "" && strings.Contains(text, value) {
				return fmt.Errorf("hidden response data leak")
			}
		}
		return nil
	}
	if err := check(string(raw)); err != nil {
		return err
	}
	if !json.Valid(raw) {
		return nil // Response shape/JSON validity is checked separately.
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	// Tokens visit every nested key and string, including repeated members.
	for {
		value, err := decoder.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if text, ok := value.(string); ok {
			if err := check(text); err != nil {
				return err
			}
		}
	}
}

// Exact object equality closes every envelope member and requires all fields,
// including null data and false retryable (which struct zero values can hide).
func matrixError(raw []byte, cli bool, status int, document, version string) error {
	var actual map[string]any
	if err := json.Unmarshal(raw, &actual); err != nil {
		return fmt.Errorf("invalid error JSON: %w", err)
	}
	requestID, ok := actual["request_id"].(string)
	id, err := uuid.Parse(requestID)
	if !ok || err != nil || id.String() != requestID {
		return fmt.Errorf("error request_id is not a canonical UUID")
	}
	code := map[int]string{403: "FORBIDDEN", 404: "NOT_FOUND", 410: "TARGET_GONE"}[status]
	want := map[string]any{"request_id": requestID}
	if cli {
		// docs/contracts/cli.md and cmd/haeryong/main.go own this exit mapping.
		exit := map[int]int{403: 3, 404: 3, 410: 4}[status]
		want["data"] = nil
		want["error"] = map[string]any{"code": map[int]string{3: "DENIED", 4: "CONFLICT", 5: "UNAVAILABLE"}[exit], "message": code}
	} else {
		details := map[string]any{}
		if status == 410 {
			details = map[string]any{"document_id": document, "version_id": version}
		}
		want["error"] = map[string]any{"code": code, "message": code, "details": details, "retryable": false}
	}
	if !reflect.DeepEqual(actual, want) {
		return fmt.Errorf("error envelope differs from exact contract for status %d (CLI %t)", status, cli)
	}
	return nil
}

type referenceMatrixRow struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Expected any    `json:"expected"`
	Actual   any    `json:"actual"`
	Miss     string `json:"miss,omitempty"`
}

var _ = Describe("RF12 exhaustive reference authority surfaces", Label("manual_references"), func() {
	It("evaluates only the predeclared remainder of the canonical authority/lifecycle surface matrix", func() {
		actors := []string{"owner", "source-only", "source+target", "missing-read", "stale", "denied-project"}
		states := []string{"active", "archived", "trash", "purged-edge", "purged-no-edge", "unknown"}
		surfaces := []string{"list", "resolve", "head-list", "head-resolve", "cli-list", "cli-resolve", "event-replay", "event-live"}
		coverage := referenceCoverage()
		rows := []referenceMatrixRow{}
		for _, actor := range actors {
			for _, state := range states {
				for _, surface := range surfaces {
					id := actor + "|" + state + "|" + surface
					if coverage[id] == "" {
						rows = append(rows, referenceMatrixRow{ID: id, Status: "not-run"})
					}
				}
			}
		}
		proof := map[string]any{"label": "manual_references", "seeded": true, "canonical_layers": false, "coverage": coverage, "predeclared_rows": len(rows), "rows": rows, "complete": false,
			"scope": "Exhaustive remaining surfaces; canonical RF03-C/E cover paired cursor/event noninterference and canonical RF02 covers publisher-independent edge creation. All remaining cells also assert byte-identical reference/job/checkpoint/outbox state."}
		path := os.Getenv("HAERYONG_REFERENCE_MATRIX_RECEIPT")
		Expect(path).NotTo(BeEmpty(), "explicit manual driver receipt is required")
		save := func() {
			raw, e := json.MarshalIndent(proof, "", "  ")
			Expect(e).NotTo(HaveOccurred())
			Expect(os.WriteFile(path, raw, 0600)).To(Succeed())
		}
		save()
		s, a, w, _ := authFixture(GinkgoT())
		defer s.Close()
		_, poll := pairOwner(GinkgoT(), a, "reference exhaustive matrix")
		f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}, n: rand.IntN(1 << 30)}
		health, e := s.Health(ctx)
		Expect(e).NotTo(HaveOccurred())
		sourceProject := health.Library.UnfiledProjectID
		targetProject := searchID()
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			return tx.CreateProject(domain.Project{ID: targetProject, Name: "F10 denied project"})
		})).To(Succeed())
		sources, targets, documents, edges := map[string]string{}, map[string]string{}, map[string]string{}, map[string]string{}
		allVersions, sourceVersions := []string{}, []string{}
		const targetBody = "<section id='retry'>F10BodyCanary</section>"
		const sourceBody = "<section id='retry'><a data-haeryong-reference='pin'>Public source</a></section>"
		for _, state := range states {
			target, document := searchID(), searchID()
			if state != "unknown" {
				target = f.publish(nil, targetBody)
				f.run(target, "search")
				f.run(target, "references")
				v, err := s.Version(ctx, target)
				Expect(err).NotTo(HaveOccurred())
				document = v.DocumentID
				_, err = s.db.Exec(`UPDATE documents SET project_id=?,title='F10TitleCanary' WHERE document_id=?`, targetProject, document)
				Expect(err).NotTo(HaveOccurred())
				_, err = s.db.Exec(`UPDATE document_versions SET title_snapshot='F10TitleCanary' WHERE version_id=?`, target)
				Expect(err).NotTo(HaveOccurred())
			}
			targets[state], documents[state] = target, document
			if state == "purged-no-edge" {
				_, err := s.db.Exec(`UPDATE documents SET lifecycle='purged' WHERE document_id=?`, document)
				Expect(err).NotTo(HaveOccurred())
			}
			declaration := map[string]any{"id": "pin", "document_id": document, "version_id": target, "page_path": "page.html", "region_id": "retry", "label": "F10RegionLabelCanary", "from": map[string]any{"page_path": "page.html", "region_id": "retry"}}
			source := f.publish([]any{declaration}, sourceBody)
			f.run(source, "search")
			f.run(source, "references")
			sources[state] = source
			edge, err := f.edge(source, "pin")
			if state == "purged-no-edge" || state == "unknown" {
				Expect(err).To(MatchError(domain.ErrNotFound))
			} else {
				Expect(err).NotTo(HaveOccurred())
				edges[state] = edge.ID
			}
			// The historical edge is asserted before any GET/list/CLI, then purge is seeded.
			lifecycle := state
			if state == "purged-edge" {
				lifecycle = "purged"
			}
			if lifecycle == "archived" || lifecycle == "trash" || lifecycle == "purged" {
				_, err = s.db.Exec(`UPDATE documents SET lifecycle=? WHERE document_id=?`, lifecycle, document)
				Expect(err).NotTo(HaveOccurred())
			}
			sourceVersions = append(sourceVersions, source)
			allVersions = append(allVersions, source, target)
		}
		proof["identities"] = map[string]any{"sources": sources, "targets": targets, "target_documents": documents, "source_project": sourceProject, "target_project": targetProject, "canonical_edges": edges}
		proof["payload_hashes"] = map[string]string{"source": digest([]byte(sourceBody)), "target": digest([]byte(targetBody))}
		tokens := map[string]string{"owner": poll.Token}
		for _, actor := range actors[1:] {
			projects, versions, actions := []string{sourceProject, targetProject}, allVersions, []string{"version.read"}
			if actor == "source-only" {
				versions = sourceVersions
			}
			if actor == "denied-project" {
				projects = []string{sourceProject}
			}
			if actor == "missing-read" {
				actions = []string{"job.read"}
			}
			tokens[actor] = searchToken(s, domain.CredentialScope{Kind: "workflow", Actions: actions, ProjectIDs: projects, VersionIDs: versions})
		}
		// Only this credential's captured grant is stale; other matrix readers keep
		// their real current revisions and do not acquire authority from the seed.
		stale, _ := json.Marshal(map[string]int64{sourceProject: 999999})
		_, e = s.db.Exec(`UPDATE scoped_credentials SET permissions=? WHERE token_hash=?`, stale, sec.Verifier("workflow", tokens["stale"]))
		Expect(e).NotTo(HaveOccurred())
		q := query.New(s, a, f.bytes)
		handler := httpv1.New(q, nil, nil)
		server := httptest.NewUnstartedServer(nil)
		base := "http://" + server.Listener.Addr().String()
		endpoint, e := url.Parse(base)
		Expect(e).NotTo(HaveOccurred())
		server.Config.Handler, e = httpauth.New(a, httpauth.Policy{Hosts: []string{endpoint.Host}, Origins: []string{base}}, handler)
		Expect(e).NotTo(HaveOccurred())
		server.Start()
		defer server.Close()
		binary := os.Getenv("HAERYONG_REFERENCE_MATRIX_BINARY")
		Expect(binary).NotTo(BeEmpty())
		cliRoot := GinkgoT().TempDir()
		credentials := map[string]string{}
		for actor, token := range tokens {
			raw, _ := json.Marshal(map[string]string{"endpoint": server.URL, "profile": "matrix", "library_id": health.Library.ID, "token": token})
			p := filepath.Join(cliRoot, actor+".json")
			Expect(os.WriteFile(p, raw, 0600)).To(Succeed())
			credentials[actor] = p
		}
		epoch, _ := referenceHead(s)
		events := []domain.Event{}
		after := int64(0)
		for {
			batch, err := s.Events(ctx, epoch, after, 64)
			Expect(err).NotTo(HaveOccurred())
			if len(batch) == 0 {
				break
			}
			events = append(events, batch...)
			after = batch[len(batch)-1].Sequence
		}
		eventByVersion := map[string]domain.Event{}
		for _, event := range events {
			if event.Kind == "references.updated" {
				eventByVersion[event.ResourceID] = event
			}
		}
		// Nonexistent targets have no target event. Source-only readiness still has
		// exactly its own real persisted event and conveys no target-derived count.
		misses := 0
		for i := range rows {
			row := &rows[i]
			parts := strings.Split(row.ID, "|")
			actor, state, surface := parts[0], parts[1], parts[2]
			token, source, target := tokens[actor], sources[state], targets[state]
			denied := actor == "missing-read" || actor == "stale"
			authorized := actor == "owner" || actor == "source+target"
			resolution, resolveStatus := "unavailable", 404
			if authorized && (state == "active" || state == "archived") {
				resolution, resolveStatus = "resolved", 200
			}
			if authorized && state == "purged-edge" {
				resolution, resolveStatus = "tombstoned", 410
			}
			listStatus := 200
			if denied {
				listStatus, resolveStatus = 403, 403
			}
			row.Expected = map[string]any{"source_version": source, "target_version": target, "resolution": resolution, "list_status": listStatus, "resolve_status": resolveStatus, "reference_state_unchanged": true}
			before := referenceRowsSnapshot(s)
			err := func() error {
				base := "/api/v1/versions/" + source + "/references"
				resolve := strings.Contains(surface, "resolve")
				status := listStatus
				if resolve {
					base += "/resolve?reference_id=pin"
					status = resolveStatus
				}
				var raw, responseRaw []byte
				if strings.HasPrefix(surface, "event-") {
					if actor == "stale" {
						if surface == "event-live" {
							_, err := a.FilterEvent(ctx, token, eventByVersion[source])
							if !errors.Is(err, domain.ErrDenied) {
								return fmt.Errorf("stale live auth: %v", err)
							}
						} else {
							_, err := a.Events(ctx, token, epoch, 0)
							if !errors.Is(err, domain.ErrDenied) {
								return fmt.Errorf("stale replay auth: %v", err)
							}
						}
						row.Actual = map[string]any{"auth_denied": true}
						return nil
					}
					projected := []domain.Event{}
					originals := []domain.Event{}
					if surface == "event-live" {
						for _, id := range []string{source, target} {
							event, ok := eventByVersion[id]
							if !ok {
								continue
							}
							value, err := a.FilterEvent(ctx, token, event)
							if err != nil {
								return err
							}
							projected = append(projected, value)
							originals = append(originals, event)
						}
					} else {
						after := int64(0)
						for {
							batch, err := a.Events(ctx, token, epoch, after)
							if err != nil {
								return err
							}
							if len(batch) == 0 {
								break
							}
							for _, value := range batch {
								for _, id := range []string{source, target} {
									original, ok := eventByVersion[id]
									if ok && original.Sequence == value.Sequence {
										projected = append(projected, value)
										originals = append(originals, original)
									}
								}
							}
							after = batch[len(batch)-1].Sequence
						}
					}
					row.Actual = projected
					expectedCount := 1
					if state != "unknown" {
						expectedCount = 2
					}
					if len(projected) != expectedCount {
						return fmt.Errorf("event membership %d, expected %d", len(projected), expectedCount)
					}
					seen := map[int64]bool{}
					for i, event := range projected {
						original := originals[i]
						if seen[original.Sequence] {
							return fmt.Errorf("duplicate projected event sequence %d", original.Sequence)
						}
						seen[original.Sequence] = true
						visible := !denied && original.Sequence == eventByVersion[source].Sequence || authorized && (state == "active" || state == "archived") && original.Sequence == eventByVersion[target].Sequence
						want := original
						if !visible {
							want = domain.Event{StreamEpoch: original.StreamEpoch, Sequence: original.Sequence, ResourceKind: "library", Kind: "library.invalidated"}
						} else {
							version := source
							if original.Sequence == eventByVersion[target].Sequence {
								version = target
							}
							// Read current materialization independently of the stored event.
							var materialization domain.ReferenceMaterialization
							if err := s.Write(ctx, func(tx app.WriteTx) error {
								var err error
								materialization, err = tx.ReferenceMaterialization(version)
								return err
							}); err != nil {
								return err
							}
							if err := matrixVisibleEvent(event, version, materialization.Revision); err != nil {
								return err
							}
						}
						if !reflect.DeepEqual(event, want) {
							return fmt.Errorf("event differs from exact persisted or masked projection (sequence %d, visible %t)", original.Sequence, visible)
						}
					}
					return nil
				}
				if strings.HasPrefix(surface, "cli-") {
					args := []string{"references", "list", "--version", source}
					if resolve {
						args = []string{"references", "resolve", "--version", source, "--reference-id", "pin"}
					}
					args = append(args, "--profile", "matrix", "--client-dir", filepath.Join(cliRoot, actor), "--credential", credentials[actor], "--json")
					commandCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
					defer cancel()
					out, err := exec.CommandContext(commandCtx, binary, args...).Output()
					exit := 0
					if err != nil {
						var failure *exec.ExitError
						if !errors.As(err, &failure) {
							return fmt.Errorf("CLI failed before execution")
						}
						exit = failure.ExitCode()
					}
					expected := 0
					if status == 403 {
						expected = 3
					}
					if status == 404 {
						expected = 3
					}
					if status == 410 {
						expected = 4
					}
					row.Actual = map[string]any{"exit": exit, "response": string(out)}
					if exit != expected {
						return fmt.Errorf("CLI exit %d, expected %d", exit, expected)
					}
					var envelope map[string]json.RawMessage
					if json.Unmarshal(out, &envelope) != nil {
						return fmt.Errorf("CLI invalid JSON")
					}
					responseRaw = out
					raw = envelope["data"]
					if status != 200 {
						raw = out
					}
					row.Expected.(map[string]any)["cli_command"] = []string{"haeryong", "references", strings.TrimPrefix(surface, "cli-"), "--version", "<source-version>", "--credential", "<redacted>"}
				} else {
					method := "GET"
					if strings.HasPrefix(surface, "head-") {
						method = "HEAD"
					}
					response := referenceHTTP(handler, method, token, base)
					raw = response.Body.Bytes()
					responseRaw = raw
					row.Actual = map[string]any{"status": response.Code, "body": string(raw)}
					if response.Code != status {
						return fmt.Errorf("HTTP %d, expected %d", response.Code, status)
					}
					if method == "HEAD" {
						if len(raw) != 0 {
							return fmt.Errorf("HEAD has body")
						}
						return nil
					}
					var envelope map[string]json.RawMessage
					if json.Unmarshal(raw, &envelope) != nil {
						return fmt.Errorf("HTTP invalid JSON")
					}
					if status == 200 {
						raw = envelope["data"]
					}
				}
				hidden := []string{}
				if resolution != "resolved" || denied {
					hidden = append(hidden, "F10TitleCanary", "F10BodyCanary", "F10RegionLabelCanary", edges[state])
				}
				if resolution == "unavailable" || denied {
					hidden = append(hidden, target, documents[state], targetProject)
				}
				if err := matrixHiddenData(responseRaw, hidden); err != nil {
					return err
				}
				if status != 200 {
					return matrixError(raw, strings.HasPrefix(surface, "cli-"), status, documents[state], target)
				}
				if err := matrixSuccess(responseRaw, strings.HasPrefix(surface, "cli-")); err != nil {
					return err
				}
				return matrixReferenceData(raw, resolve, resolution, documents[state], target, edges[state])
			}()
			if !bytes.Equal(referenceRowsSnapshot(s), before) {
				err = fmt.Errorf("read changed references/materialization/edge/job/checkpoint/outbox state")
			}
			row.Status = "pass"
			if err != nil {
				row.Status = "fail"
				row.Miss = err.Error()
				misses++
			}
			proof["rows"] = rows
			save()
		}
		proof["misses"] = misses
		proof["complete"] = misses == 0
		save()
		AddReportEntry("manual_references coverage and exhaustive remainder", ReportEntryVisibilityFailureOrVerbose, map[string]any{"canonical_cells": len(coverage), "remaining_cells": len(rows), "misses": misses})
		Expect(misses).To(BeZero(), "all predeclared rows were evaluated and retained before this assertion")
	})
})
