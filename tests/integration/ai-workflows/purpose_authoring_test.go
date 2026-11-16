// Real-SQLite authoring composition through the existing services. These cases
// make no provider calls and do not certify the actual-host or Reader campaign.
package aiworkflows_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/foundation"
	config "haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

type authoringMaterial struct {
	w        *world
	service  *importer.Authoring
	checkout string
	view     importer.AuthoringView
	root     string
}

func openMaterial(w *world, project string) *authoringMaterial {
	m := &authoringMaterial{w: w, service: &importer.Authoring{Core: w.imports, Profile: w.writer.Profile, Instance: id()}, checkout: GinkgoT().TempDir()}
	r, e := m.service.Request(w.ctx, w.owner, id(), m.checkout, importer.AuthoringRequest{Action: "open", ProjectID: project})
	Expect(e).NotTo(HaveOccurred())
	Expect(json.Unmarshal(r.Body, &m.view)).To(Succeed())
	m.root = m.view.AbsolutePath
	Expect(m.root).To(Equal(filepath.Join(w.writer.Profile.DataDir, "storage", "provider-spool", project, m.view.WorkID)))
	return m
}

func (m *authoringMaterial) reopen() {
	oldWork, oldRoot := m.view.WorkID, m.root
	// Publication advances the binding. Select its actual current receipt state
	// before explicitly reopening; the pre-publication Release is historical.
	r, e := m.service.Request(m.w.ctx, m.w.owner, id(), m.checkout, importer.AuthoringRequest{Action: "show", WorkID: oldWork})
	Expect(e).NotTo(HaveOccurred())
	Expect(json.Unmarshal(r.Body, &m.view)).To(Succeed())
	r, e = m.service.Request(m.w.ctx, m.w.owner, id(), m.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: oldWork, Precondition: &m.view.Precondition})
	Expect(e).NotTo(HaveOccurred())
	Expect(json.Unmarshal(r.Body, &m.view)).To(Succeed())
	Expect(m.view.WorkID).To(Equal(oldWork))
	Expect(m.view.AbsolutePath).To(Equal(oldRoot))
}

func authoredTree(label string, references []map[string]any) map[string][]byte {
	page := "<!doctype html><h1>purpose composition " + label + "</h1><a href=\"nested/details.html\">Details</a>"
	for _, ref := range references {
		page += "<p><a data-haeryong-reference=\"" + ref["id"].(string) + "\">Exact retained material</a></p>"
	}
	return map[string][]byte{
		"read.html":           []byte(page + "<script src=\"assets/app.js\"></script>"),
		"nested/details.html": []byte("<h1>" + label + "</h1><a href=\"../read.html\">Back</a>"),
		"assets/app.js":       []byte("globalThis.composition=true"),
		"original.bin":        {0, 255, 128, 10},
	}
}

func exactReference(name string, target domain.Version) map[string]any {
	return map[string]any{"id": name, "document_id": target.DocumentID, "version_id": target.ID,
		"page_path": "read.html", "region_id": nil,
		"from": map[string]any{"page_path": "read.html", "region_id": nil}, "relation": "preserves exact history"}
}

// Ordinary resumable upload/seal, not a synthetic content set or intent row.
// The metadata consumer is explicitly bound to the same draft and operation.
func sealAuthoringInput(w *world, purpose, mode string, target any, files map[string][]byte) (string, *importer.ObjectRef) {
	r, e := w.imports.Create(w.ctx, w.owner, id(), importer.CreateRequest{Purpose: purpose, InputMode: mode, Target: raw(target)})
	Expect(e).NotTo(HaveOccurred())
	upload := field(r, "upload_id")
	paths := make([]string, 0, len(files))
	for path := range files {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	var cp domain.Checkpoint
	var metadata *importer.ObjectRef
	for _, path := range paths {
		body := files[path]
		size := int64(len(body))
		hash := fmt.Sprintf("%x", sha256.Sum256(body))
		ack, e := w.imports.Put(w.ctx, w.owner, upload, importer.Chunk{Path: path, Kind: "file", Hash: hash, Length: &size, Final: true}, bytes.NewReader(body))
		Expect(e).NotTo(HaveOccurred())
		cp = ack.Checkpoint
		metadata = &importer.ObjectRef{ID: upload, Hash: hash, Size: fmt.Sprint(size), MediaType: "application/json"}
	}
	cp.Generation++
	cp.Complete = true
	r, e = w.imports.Complete(w.ctx, w.owner, upload, id(), cp)
	Expect(e).NotTo(HaveOccurred())
	Expect(w.imports.Process(w.ctx, field(r, "job_id"))).To(Succeed())
	return upload, metadata
}

func (m *authoringMaterial) ready(purpose, label string, references []map[string]any) (domain.DraftView, map[string][]byte) {
	files := authoredTree(label, references)
	entries, e := os.ReadDir(m.root)
	Expect(e).NotTo(HaveOccurred())
	for _, entry := range entries {
		Expect(os.RemoveAll(filepath.Join(m.root, entry.Name()))).To(Succeed())
	}
	for path, body := range files {
		dest := filepath.Join(m.root, filepath.FromSlash(path))
		Expect(os.MkdirAll(filepath.Dir(dest), 0700)).To(Succeed())
		Expect(os.WriteFile(dest, body, 0600)).To(Succeed())
	}
	digest, e := importer.AuthoringDigest(m.w.ctx, m.root)
	Expect(e).NotTo(HaveOccurred())
	r, e := m.service.Request(m.w.ctx, m.w.owner, id(), m.checkout, importer.AuthoringRequest{Action: "submit", Precondition: &m.view.Precondition, SubmittedDigest: digest, DocumentPurpose: &purpose})
	Expect(e).NotTo(HaveOccurred())
	var saved struct {
		Work  importer.AuthoringView `json:"work"`
		Draft domain.DraftView       `json:"draft"`
	}
	Expect(json.Unmarshal(r.Body, &saved)).To(Succeed())
	m.view = saved.Work
	draft := saved.Draft
	Expect(draft.CandidateOrigin).To(Equal("local_authoring"))
	j, e := m.w.auth.Job(m.w.ctx, m.w.owner, draft.JobID)
	Expect(e).NotTo(HaveOccurred())
	Expect(j.Kind).To(Equal("local_authoring"))
	var result struct {
		ProviderExecuteCount int `json:"provider_execute_count"`
	}
	Expect(json.Unmarshal(j.Result, &result)).To(Succeed())
	Expect(result.ProviderExecuteCount).To(BeZero())
	attempts, _ := typedAttemptSnapshot(m.w, draft.JobID)
	Expect(attempts).To(BeEmpty())

	// Plain Submit preserves purpose but does not inherit supplied references.
	// Enrich this exact saved candidate using the existing complete Replace route.
	if len(references) > 0 {
		upload, _ := sealAuthoringInput(m.w, "result", "directory", map[string]any{"project_id": draft.ProjectID, "document_id": draft.DocumentID, "draft_id": draft.ID}, files)
		operation := id()
		metadata := raw(map[string]any{"document": map[string]any{"purpose": purpose}, "content": map[string]any{"default_page": "read.html"}, "references": references})
		_, ref := sealAuthoringInput(m.w, "metadata", "object", map[string]any{"action": "draft_replace", "operation_id": operation, "draft_id": draft.ID}, map[string][]byte{"_input": metadata})
		_, e = m.w.imports.ReplaceDraft(m.w.ctx, m.w.owner, operation, draft.ID, draft.ETag, upload, ref)
		Expect(e).NotTo(HaveOccurred())
		draft, e = m.w.imports.Draft(m.w.ctx, m.w.owner, draft.ID)
		Expect(e).NotTo(HaveOccurred())
		stale := m.view
		_, e = m.service.Request(m.w.ctx, m.w.owner, id(), m.checkout, importer.AuthoringRequest{Action: "release", WorkID: stale.WorkID, Precondition: &stale.Precondition})
		Expect(e).To(MatchError(domain.ErrPrecondition))
		r, e = m.service.Request(m.w.ctx, m.w.owner, id(), m.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: m.view.WorkID})
		Expect(e).NotTo(HaveOccurred())
		Expect(json.Unmarshal(r.Body, &m.view)).To(Succeed())
		after, e := importer.AuthoringDigest(m.w.ctx, m.root)
		Expect(e).NotTo(HaveOccurred())
		Expect(after).To(Equal(digest))
	}
	r, e = m.service.Request(m.w.ctx, m.w.owner, id(), m.checkout, importer.AuthoringRequest{Action: "release", WorkID: m.view.WorkID, Precondition: &m.view.Precondition})
	Expect(e).NotTo(HaveOccurred())
	Expect(json.Unmarshal(r.Body, &m.view)).To(Succeed())
	Expect(draft.DocumentPurpose).To(Equal(purpose))
	Expect(draft.State).To(Equal("ready"))
	Expect(draft.PublishedVersionID).To(BeNil())
	return draft, files
}

func publishMaterial(w *world, draft domain.DraftView) domain.Version {
	operation := id()
	r, e := w.imports.PublishDraft(w.ctx, w.owner, operation, draft.ID, draft.ETag)
	Expect(e).NotTo(HaveOccurred())
	replay, e := w.imports.PublishDraft(w.ctx, w.owner, operation, draft.ID, draft.ETag)
	Expect(e).NotTo(HaveOccurred())
	Expect(replay).To(Equal(r))
	v, e := w.store.Version(w.ctx, field(r, "published_version_id"))
	Expect(e).NotTo(HaveOccurred())
	drainAuthoringIndexes(w)
	return v
}

func drainAuthoringIndexes(w *world) {
	router := work.NewMaintenance(w.store, w.store)
	for turn := 0; turn < 300; turn++ {
		var jobs []domain.Job
		Expect(w.store.Write(w.ctx, func(tx app.WriteTx) error { var e error; jobs, e = tx.WorkJobs(32); return e })).To(Succeed())
		if len(jobs) == 0 {
			return
		}
		for _, job := range jobs {
			Expect(router.Process(w.ctx, job.ID)).To(Succeed())
		}
	}
	Fail("bounded derived work did not finish")
}

func assertAuthoredTree(w *world, version string, expected map[string][]byte) {
	files := map[string]bool{}
	cursor := ""
	for {
		page, e := w.query.Files(w.ctx, w.owner, version, query.Options{Limit: 2, Cursor: cursor})
		Expect(e).NotTo(HaveOccurred())
		for _, entry := range page.Items {
			if entry.Kind != "file" {
				continue
			}
			body, exists := expected[entry.Path]
			Expect(exists).To(BeTrue(), entry.Path)
			Expect(files).NotTo(HaveKey(entry.Path))
			files[entry.Path] = true
			assertReaderBytes(w, w.owner, version, entry.Path, body)
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	Expect(files).To(HaveLen(len(expected)))
}

type personalBasis struct {
	note                                query.AnnotationView
	review                              query.ReviewView
	noteHistory, reviewHistory, context []byte
}

func recordPersonalBasis(w *world, version domain.Version) personalBasis {
	r, e := w.query.AnnotationMutate(w.ctx, w.owner, id(), "POST", version.ID, "", raw(map[string]any{
		"page_path": "read.html", "region_id": nil, "page_query": "mode=prior", "page_fragment": "old",
		"body": "Recorded before this material's successor", "body_ref": nil, "selected_text": "purpose composition",
		"context": "Retained context before successor publication", "context_ref": nil}))
	Expect(e).NotTo(HaveOccurred())
	var note query.AnnotationView
	Expect(json.Unmarshal(r.Body, &note)).To(Succeed())
	_, e = w.query.ReviewPut(w.ctx, w.owner, id(), version.ID, "", true, raw(query.ReviewRequest{Action: "start", State: "reviewing"}))
	Expect(e).NotTo(HaveOccurred())
	review, e := w.query.ReviewGet(w.ctx, w.owner, version.ID)
	Expect(e).NotTo(HaveOccurred())
	_, e = w.query.ReviewPut(w.ctx, w.owner, id(), version.ID, *review.ETag, false, raw(query.ReviewRequest{Action: "complete", State: "reviewed"}))
	Expect(e).NotTo(HaveOccurred())
	return readPersonalBasis(w, version.ID, note.AnnotationID)
}

func readPersonalBasis(w *world, version, note string) personalBasis {
	var basis personalBasis
	var e error
	basis.note, e = w.query.AnnotationGet(w.ctx, w.owner, note)
	Expect(e).NotTo(HaveOccurred())
	basis.review, e = w.query.ReviewGet(w.ctx, w.owner, version)
	Expect(e).NotTo(HaveOccurred())
	nh, e := w.query.AnnotationHistory(w.ctx, w.owner, note, query.Options{})
	Expect(e).NotTo(HaveOccurred())
	basis.noteHistory = raw(nh)
	rh, e := w.query.ReviewHistory(w.ctx, w.owner, version, query.Options{})
	Expect(e).NotTo(HaveOccurred())
	Expect(rh.Items).To(HaveLen(2))
	basis.reviewHistory = raw(rh)
	var context bytes.Buffer
	Expect(w.query.ReadAnnotationObject(w.ctx, w.owner, note, basis.note.Revision, "context", func(_ domain.Object, _ string, r io.ReadSeeker) error { _, e := io.Copy(&context, r); return e })).To(Succeed())
	basis.context = context.Bytes()
	Expect(basis.context).To(Equal([]byte("Retained context before successor publication")))
	return basis
}

func independentPersonalState(w *world, version string) {
	notes, e := w.query.AnnotationList(w.ctx, w.owner, version, query.Options{})
	Expect(e).NotTo(HaveOccurred())
	Expect(notes.Items).To(BeEmpty())
	review, e := w.query.ReviewGet(w.ctx, w.owner, version)
	Expect(e).NotTo(HaveOccurred())
	Expect(review.Exists).To(BeFalse())
	Expect(review.Value.State).To(Equal("unreviewed"))
}

func assertExactEdges(w *world, version string, expected []map[string]any) {
	seen, cursor := map[string]bool{}, ""
	for {
		page, e := w.query.References(w.ctx, w.owner, version, query.Options{Limit: 1, Cursor: cursor})
		Expect(e).NotTo(HaveOccurred())
		Expect(page.Materialization.State).To(Equal("ready"))
		for _, row := range page.Items {
			Expect(seen).NotTo(HaveKey(row.ID))
			seen[row.ID] = true
			var target map[string]any
			Expect(json.Unmarshal(raw(row.Target), &target)).To(Succeed())
			var want map[string]any
			for _, ref := range expected {
				if ref["id"] == row.ID {
					want = ref
				}
			}
			Expect(want).NotTo(BeNil())
			Expect(target["version_id"]).To(Equal(want["version_id"]))
			Expect(target["document_id"]).To(Equal(want["document_id"]))
			Expect(row.Resolution).To(Equal("resolved"))
			resolved, e := w.query.ResolveReference(w.ctx, w.owner, version, row.ID, query.ReferenceOptions{})
			Expect(e).NotTo(HaveOccurred())
			Expect(resolved).To(Equal(row))
			back, e := w.query.Backlinks(w.ctx, w.owner, want["version_id"].(string), query.BacklinkOptions{Options: query.Options{Limit: 1}})
			Expect(e).NotTo(HaveOccurred())
			found := false
			for {
				for _, edge := range back.Items {
					if edge.From.VersionID == version && edge.ReferenceID == row.ID {
						found = true
					}
				}
				if back.NextCursor == nil {
					break
				}
				back, e = w.query.Backlinks(w.ctx, w.owner, want["version_id"].(string), query.BacklinkOptions{Options: query.Options{Limit: 1, Cursor: *back.NextCursor}})
				Expect(e).NotTo(HaveOccurred())
			}
			Expect(found).To(BeTrue(), row.ID)
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	Expect(seen).To(HaveLen(len(expected)))
}

var _ = It("T011WF01 real plan and separate report revisions preserve pre-existing personal histories and exact canonical links through reopen", Label("persistence"), func() {
	w := freshWorld()
	project := w.project("Purpose composition")
	plan := openMaterial(w, project)
	draft, p1files := plan.ready("plan", "P1", nil)
	p1 := publishMaterial(w, draft)
	plan.reopen()
	p2refs := []map[string]any{exactReference("original-plan", p1)}
	draft, p2files := plan.ready("plan", "P2", p2refs)
	p2 := publishMaterial(w, draft)
	// These mutations and snapshots happen BEFORE any P3 creation, not after.
	p2personal := recordPersonalBasis(w, p2)
	plan.reopen()
	Expect(plan.view.BaseVersionID).To(Equal(&p2.ID))
	p3refs := append(append([]map[string]any{}, p2refs...), exactReference("prior-plan", p2))
	draft, p3files := plan.ready("plan", "P3", p3refs)
	p3 := publishMaterial(w, draft)
	Expect(p3.DocumentID).To(Equal(p2.DocumentID))
	Expect(p3.Sequence).To(Equal(p2.Sequence + 1))
	report := openMaterial(w, project)
	r1refs := []map[string]any{exactReference("planned", p1), exactReference("revised-plan", p2)}
	draft, r1files := report.ready("result_report", "R1", r1refs)
	r1 := publishMaterial(w, draft)
	Expect(r1.DocumentID).NotTo(Equal(p3.DocumentID))
	// The report's records also genuinely predate its next ready candidate.
	r1personal := recordPersonalBasis(w, r1)
	report.reopen()
	r2refs := append(append([]map[string]any{}, r1refs...), exactReference("executed-plan", p3))
	draft, r2files := report.ready("result_report", "R2", r2refs)
	r2 := publishMaterial(w, draft)
	Expect(r2.DocumentID).To(Equal(r1.DocumentID))
	Expect(r2.BaseVersionID).To(Equal(r1.ID))
	Expect(r2.Sequence).To(Equal(r1.Sequence + 1))
	w.close()
	w.open()
	for version, files := range map[string]map[string][]byte{p1.ID: p1files, p2.ID: p2files, p3.ID: p3files, r1.ID: r1files, r2.ID: r2files} {
		assertAuthoredTree(w, version, files)
	}
	Expect(readPersonalBasis(w, p2.ID, p2personal.note.AnnotationID)).To(Equal(p2personal))
	Expect(readPersonalBasis(w, r1.ID, r1personal.note.AnnotationID)).To(Equal(r1personal))
	independentPersonalState(w, p3.ID)
	independentPersonalState(w, r2.ID)
	assertExactEdges(w, p2.ID, p2refs)
	assertExactEdges(w, p3.ID, p3refs)
	assertExactEdges(w, r1.ID, r1refs)
	assertExactEdges(w, r2.ID, r2refs)
	for purpose, version := range map[string]string{"plan": p3.ID, "result_report": r2.ID} {
		page, e := w.query.Documents(w.ctx, w.owner, query.Options{Project: project, Purpose: purpose, Limit: 1})
		Expect(e).NotTo(HaveOccurred())
		Expect(page.Items).To(HaveLen(1))
		Expect(page.NextCursor).To(BeNil())
		Expect(page.Items[0].PurposeVersionID).To(Equal(version))
	}
	hits, e := w.query.Search(w.ctx, w.owner, query.SearchOptions{Options: query.Options{Project: project, Purpose: "plan", Kind: "page", Limit: 20}, Text: "composition", Versions: "all"})
	Expect(e).NotTo(HaveOccurred())
	found := map[string]bool{}
	for _, hit := range hits.Items {
		found[hit.VersionID] = true
		Expect(hit.DocumentPurpose).To(Equal("plan"))
	}
	Expect(found).To(Equal(map[string]bool{p1.ID: true, p2.ID: true, p3.ID: true}))
	AddReportEntry("ordered old-record preservation", map[string]any{"plan_old": p2.ID, "plan_successor": p3.ID, "plan_note": p2personal.note.AnnotationID, "report_old": r1.ID, "report_successor": r2.ID, "report_note": r1personal.note.AnnotationID, "record_setup": "normal mutations before each successor", "provider_calls": 0})
})

var _ = It("T011WF02 protected restore keeps purpose-aware saved revision and nonempty old records while invalidating the old authoring identity", Label("persistence"), func() {
	w := freshWorld()
	project := w.project("Saved authoring recovery")
	plan := openMaterial(w, project)
	draft, pfiles := plan.ready("plan", "retained plan", nil)
	p := publishMaterial(w, draft)
	report := openMaterial(w, project)
	refs := []map[string]any{exactReference("exact-plan", p)}
	draft, r1files := report.ready("result_report", "R1 before backup", refs)
	r1 := publishMaterial(w, draft)
	personal := recordPersonalBasis(w, r1)
	report.reopen()
	draft, savedFiles := report.ready("result_report", "R2 saved not published", refs)
	Expect(draft.BaseVersionID).To(Equal(&r1.ID))
	originalHistory, e := w.imports.DraftHistory(w.ctx, w.owner, draft.ID, 0)
	Expect(e).NotTo(HaveOccurred())
	oldSelection, oldOwner := report.view, w.owner
	oldLibrary := typedLibrarySnapshot(w)
	backup := completeBackup(w)
	Expect(os.WriteFile(filepath.Join(report.root, "unsaved.txt"), []byte("excluded mutable bytes"), 0600)).To(Succeed())
	w.close()
	restore, e := foundation.PlanRestore(w.ctx, w.selection, backup.Directory)
	Expect(e).NotTo(HaveOccurred())
	_, e = foundation.ApplyRestore(w.ctx, w.selection, restore.ID, config.Validate)
	Expect(e).NotTo(HaveOccurred())
	w.open()
	_, e = w.auth.Authenticate(w.ctx, oldOwner)
	Expect(e).To(HaveOccurred())
	w.bootstrap()
	reviewRestoredChoices(w)
	Expect(typedLibrarySnapshot(w).RuntimeGeneration).NotTo(Equal(oldLibrary.RuntimeGeneration))
	service := &importer.Authoring{Core: w.imports, Profile: w.writer.Profile, Instance: id()}
	_, e = service.Request(w.ctx, w.owner, id(), report.checkout, importer.AuthoringRequest{Action: "submit", Precondition: &oldSelection.Precondition, SubmittedDigest: oldSelection.Precondition.Digest})
	Expect(e).To(MatchError(domain.ErrPrecondition))
	r, e := service.Request(w.ctx, w.owner, id(), report.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: oldSelection.WorkID})
	Expect(e).NotTo(HaveOccurred())
	var fresh importer.AuthoringView
	Expect(json.Unmarshal(r.Body, &fresh)).To(Succeed())
	Expect(fresh.WorkID).To(Equal(oldSelection.WorkID))
	Expect(fresh.AbsolutePath).To(Equal(report.root))
	Expect(fresh.DocumentID).To(Equal(&r1.DocumentID))
	Expect(fresh.BaseVersionID).To(Equal(&r1.ID))
	Expect(fresh.Precondition.Runtime).NotTo(Equal(oldSelection.Precondition.Runtime))
	for path, expected := range savedFiles {
		body, e := os.ReadFile(filepath.Join(fresh.AbsolutePath, path))
		Expect(e).NotTo(HaveOccurred())
		Expect(body).To(Equal(expected))
	}
	_, e = os.Stat(filepath.Join(fresh.AbsolutePath, "unsaved.txt"))
	Expect(os.IsNotExist(e)).To(BeTrue())
	current, e := w.imports.Draft(w.ctx, w.owner, draft.ID)
	Expect(e).NotTo(HaveOccurred())
	Expect(current).To(Equal(draft))
	history, e := w.imports.DraftHistory(w.ctx, w.owner, draft.ID, 0)
	Expect(e).NotTo(HaveOccurred())
	Expect(history).To(Equal(originalHistory))
	Expect(readPersonalBasis(w, r1.ID, personal.note.AnnotationID)).To(Equal(personal))
	assertAuthoredTree(w, p.ID, pfiles)
	assertAuthoredTree(w, r1.ID, r1files)
	assertExactEdges(w, r1.ID, refs)
	document, e := w.query.Document(w.ctx, w.owner, r1.DocumentID)
	Expect(e).NotTo(HaveOccurred())
	Expect(document.LatestVersionID).To(Equal(&r1.ID))
	r2 := publishMaterial(w, current)
	Expect(r2.DocumentID).To(Equal(r1.DocumentID))
	Expect(r2.DocumentPurpose).To(Equal("result_report"))
	Expect(r2.ProjectNameSnapshot).To(Equal(draft.ProjectNameSnapshot))
	assertAuthoredTree(w, r2.ID, savedFiles)
	assertExactEdges(w, r2.ID, refs)
	Expect(readPersonalBasis(w, r1.ID, personal.note.AnnotationID)).To(Equal(personal))
	independentPersonalState(w, r2.ID)
	versions, e := w.query.Versions(w.ctx, w.owner, r1.DocumentID, query.Options{})
	Expect(e).NotTo(HaveOccurred())
	Expect(versions.Items).To(HaveLen(2))
	AddReportEntry("saved-only authoring recovery", map[string]any{"restore_id": restore.ID, "work_id": fresh.WorkID, "saved_draft_id": draft.ID, "old_version": r1.ID, "published_version": r2.ID, "unsaved_bytes_backed_up": false, "provider_calls": 0})
})
