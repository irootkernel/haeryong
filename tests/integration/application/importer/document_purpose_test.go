package importer_test

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/adapters/foundation"
	appauth "haeryong.local/haeryong/internal/application/auth"
	config "haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
)

func purposeMetadata(purpose *string) io.Reader {
	if purpose == nil {
		return nil
	}
	raw, err := json.Marshal(map[string]any{"document": map[string]any{"purpose": *purpose}})
	Expect(err).NotTo(HaveOccurred())
	return bytes.NewReader(raw)
}
func purposeImport(f *fixture, document, base *string, purpose *string) domain.Version {
	r, err := f.core.Import(ctx, f.token, keyUUID(), importer.ImportRequest{UploadID: f.sealed(GinkgoT(), document, "complete unchanged purpose payload"), DocumentID: document, DocumentPresent: true, BaseVersionID: base, BasePresent: base != nil, Metadata: purposeMetadata(purpose)})
	Expect(err).NotTo(HaveOccurred())
	job := decoded(GinkgoT(), r)["job_id"]
	Expect(f.core.Process(ctx, job)).To(Succeed())
	j, err := f.store.Job(ctx, job)
	Expect(err).NotTo(HaveOccurred())
	var result map[string]any
	Expect(json.Unmarshal(j.Result, &result)).To(Succeed())
	v, err := f.store.Version(ctx, result["version_id"].(string))
	Expect(err).NotTo(HaveOccurred())
	return v
}
func renamePurposeProject(f *fixture, name string) {
	// Exercise the existing authenticated owner configuration plan/commit engine.
	settings := config.New(f.store, f.auth, nil)
	current, err := settings.Read(ctx, f.token)
	Expect(err).NotTo(HaveOccurred())
	response, err := settings.Plan(ctx, f.token, keyUUID(), config.PlanRequest{Scope: config.Scope{Kind: "project", ProjectID: f.project}, ExpectedRevision: current.ConfigRevision, Changes: map[string]any{"name": name}})
	Expect(err).NotTo(HaveOccurred())
	var plan domain.ConfigurationPlan
	Expect(json.Unmarshal(response.Body, &plan)).To(Succeed())
	_, err = settings.Commit(ctx, f.token, plan.ID, "", config.CommitRequest{ExpectedRevision: current.ConfigRevision, Confirmed: true})
	Expect(err).NotTo(HaveOccurred())
	project, err := f.store.Project(ctx, f.project)
	Expect(err).NotTo(HaveOccurred())
	Expect(project.Name).To(Equal(name))
}

var _ = It("T011P01 import admission freezes every purpose and project name through rename replay revision restart export and protected recovery", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	saved := []domain.Version{}
	for index, purpose := range []string{"plan", "result_report", "decision_request", "investigation", "explanation", ""} {
		selected, err := f.store.Project(ctx, f.project)
		Expect(err).NotTo(HaveOccurred())
		var supplied *string
		if purpose != "" {
			supplied = &purpose
		}
		upload := f.sealed(GinkgoT(), nil, "complete unchanged purpose payload")
		key := keyUUID()
		refs := contextrefs.Refs{"aq:gaori:run:second", "aq:gul:session:first"}
		request := func() importer.ImportRequest {
			return importer.ImportRequest{ContextRefs: refs, UploadID: upload, DocumentPresent: true, Metadata: purposeMetadata(supplied)}
		}
		response, err := f.core.Import(ctx, f.token, key, request())
		Expect(err).NotTo(HaveOccurred())
		job := decoded(GinkgoT(), response)["job_id"]
		var intent domain.ImportIntent
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; intent, err = tx.ImportIntent(job); return err })).To(Succeed())
		Expect(intent.ContextRefs).To(Equal(refs))
		Expect(intent.DocumentPurpose).To(Equal(purpose))
		Expect(intent.ProjectNameSnapshot).To(Equal(selected.Name))
		receipt, err := f.store.Receipt(ctx, domain.OperationKey{PrincipalID: intent.PrincipalID, OperationID: key})
		Expect(err).NotTo(HaveOccurred())
		var normalization map[string]any
		Expect(json.Unmarshal(receipt.Normalization, &normalization)).To(Succeed())
		Expect(normalization["project_name_snapshot"]).To(Equal(selected.Name))
		Expect(normalization).To(Equal(func() map[string]any {
			var value map[string]any
			Expect(json.Unmarshal(intent.Normalization, &value)).To(Succeed())
			return value
		}()))
		if purpose == "" {
			Expect(normalization).NotTo(HaveKey("document_purpose"))
		} else {
			Expect(normalization["document_purpose"]).To(Equal(purpose))
		}
		renamePurposeProject(f, fmt.Sprintf("Renamed %d", index))
		replay, err := f.core.Import(ctx, f.token, key, request())
		Expect(err).NotTo(HaveOccurred())
		Expect(replay).To(Equal(response))
		Expect(f.core.Process(ctx, job)).To(Succeed())
		v, err := f.store.Version(ctx, intent.VersionID)
		Expect(err).NotTo(HaveOccurred())
		Expect(v.ContextRefs).To(Equal(refs))
		Expect(v.DocumentPurpose).To(Equal(purpose))
		Expect(v.ProjectNameSnapshot).To(Equal(selected.Name))
		before := v
		next := purposeImport(f, &v.DocumentID, &v.ID, nil)
		Expect(next.DocumentPurpose).To(Equal(purpose))
		Expect(next.ProjectNameSnapshot).To(Equal(fmt.Sprintf("Renamed %d", index)))
		Expect(next.DocumentID).To(Equal(v.DocumentID))
		Expect(next.PayloadSHA).To(Equal(v.PayloadSHA))
		old, err := f.store.Version(ctx, v.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(old).To(Equal(before))
		q := query.New(f.store, f.auth, f.store)
		view, err := q.Version(ctx, f.token, v.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(view.DocumentPurpose).To(Equal(purpose))
		Expect(view.ProjectNameSnapshot).To(Equal(selected.Name))
		destination := filepath.Join(GinkgoT().TempDir(), "export")
		questionCopy(f, domain.CopyRequest{Action: "export.create", VersionID: v.ID, Format: "directory", Destination: destination, Records: []string{"references"}})
		indexBytes, err := os.ReadFile(filepath.Join(destination, "export-index.json"))
		Expect(err).NotTo(HaveOccurred())
		var exported struct {
			Versions []domain.CopyVersion `json:"versions"`
		}
		Expect(json.Unmarshal(indexBytes, &exported)).To(Succeed())
		Expect(exported.Versions).To(HaveLen(1))
		Expect(exported.Versions[0].ContextRefs).To(Equal(refs))
		if index == 0 {
			zipPath := filepath.Join(GinkgoT().TempDir(), "export.zip")
			questionCopy(f, domain.CopyRequest{Action: "export.create", VersionID: v.ID, Format: "zip",
				Destination: zipPath, Records: []string{"references"}})
			z, err := zip.OpenReader(zipPath)
			Expect(err).NotTo(HaveOccurred())
			indexFile, err := z.Open("export-index.json")
			Expect(err).NotTo(HaveOccurred())
			zipped, err := io.ReadAll(indexFile)
			Expect(err).NotTo(HaveOccurred())
			Expect(indexFile.Close()).To(Succeed())
			Expect(z.Close()).To(Succeed())
			Expect(zipped).To(MatchJSON(indexBytes))
		}
		raw, err := os.ReadFile(filepath.Join(destination, "metadata", "versions", v.ID, "manifest.json"))
		Expect(err).NotTo(HaveOccurred())
		// The public field names deliberately differ from private Go storage names.
		var value map[string]any
		Expect(json.Unmarshal(raw, &value)).To(Succeed())
		// Full emitted shapes retained for the separately labelled contract
		// observation; the public E2E validates delivered manifest bytes itself.
		AddReportEntry("T011 emitted import contract shapes", map[string]any{"normalization_context": normalization, "generated_metadata": value})
		document := value["document"].(map[string]any)
		Expect(document["project_name_snapshot"]).To(Equal(selected.Name))
		if purpose == "" {
			Expect(document).NotTo(HaveKey("purpose"))
		} else {
			Expect(document["purpose"]).To(Equal(purpose))
		}
		payload, err := os.ReadFile(filepath.Join(destination, "payload", "hello.html"))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(payload)).To(Equal("complete unchanged purpose payload"))
		saved = append(saved, v, next)
	}
	Expect(f.closeStore()).To(Succeed())
	f.store = foundation.New(nil)
	_, closeStore, err := f.store.Prepare(ctx, f.profile)
	Expect(err).NotTo(HaveOccurred())
	f.closeStore = closeStore
	f.auth = appauth.New(f.store)
	f.core = importer.New(f.store, f.auth, f.store, staging.New())
	for _, want := range saved {
		got, err := f.store.Version(ctx, want.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(want))
	}
	backup := questionCopy(f, domain.CopyRequest{Action: "backup.create", Destination: filepath.Join(GinkgoT().TempDir(), "backup")})
	_, err = foundation.VerifyBackup(ctx, backup.Directory)
	Expect(err).NotTo(HaveOccurred())
	selection := service.Selection{Profile: "restored-purpose", DataDir: filepath.Join(GinkgoT().TempDir(), "restored")}
	_, err = service.Initialize(selection)
	Expect(err).NotTo(HaveOccurred())
	plan, err := foundation.PlanRestore(ctx, selection, backup.Directory)
	Expect(err).NotTo(HaveOccurred())
	_, err = foundation.ApplyRestore(ctx, selection, plan.ID, config.Validate, keyUUID())
	Expect(err).NotTo(HaveOccurred())
	writer, err := service.OpenWriter(selection)
	Expect(err).NotTo(HaveOccurred())
	defer writer.Close()
	restored := foundation.New(nil)
	_, closer, err := restored.Prepare(ctx, writer.Profile)
	Expect(err).NotTo(HaveOccurred())
	defer closer()
	for _, want := range saved {
		got, err := restored.Version(ctx, want.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(want))
	}
})

var _ = It("T011P02 optional purpose rejects malformed values and forged names without changing immutable content evidence or Review", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	purpose := "plan"
	v := purposeImport(f, nil, nil, &purpose)
	q := query.New(f.store, f.auth, f.store)
	_, err := q.ReviewPut(ctx, f.token, keyUUID(), v.ID, "", true, []byte(`{"action":"complete","state":"reviewed"}`))
	Expect(err).NotTo(HaveOccurred())
	beforeReview, err := q.ReviewGet(ctx, f.token, v.ID)
	Expect(err).NotTo(HaveOccurred())
	for _, metadata := range []string{`{"document":{"purpose":""}}`, `{"document":{"purpose":"PLAN"}}`, `{"document":{"purpose":null}}`, `{"document":{"purpose":12}}`, `{"document":{"project_name_snapshot":"forged"}}`, `{"document":{"purpose":"plan","project_id":"` + keyUUID() + `"}}`} {
		_, err := f.core.Import(ctx, f.token, keyUUID(), importer.ImportRequest{UploadID: f.sealed(GinkgoT(), &v.DocumentID, "never published"), DocumentID: &v.DocumentID, DocumentPresent: true, BaseVersionID: &v.ID, BasePresent: true, Metadata: bytes.NewBufferString(metadata)})
		Expect(err).To(HaveOccurred())
		got, err := f.store.Version(ctx, v.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(v))
		doc, err := f.store.Document(ctx, v.DocumentID)
		Expect(err).NotTo(HaveOccurred())
		Expect(doc.LatestVersionID).To(Equal(v.ID))
		afterReview, err := q.ReviewGet(ctx, f.token, v.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(afterReview).To(Equal(beforeReview))
	}
	request := importer.ImportRequest{UploadID: f.sealed(GinkgoT(), nil, "one key"), DocumentPresent: true, Metadata: purposeMetadata(&purpose)}
	key := keyUUID()
	response, err := f.core.Import(ctx, f.token, key, request)
	Expect(err).NotTo(HaveOccurred())
	other := "result_report"
	request.Metadata = purposeMetadata(&other)
	_, err = f.core.Import(ctx, f.token, key, request)
	Expect(err).To(MatchError(domain.ErrConflict))
	Expect(f.core.Process(ctx, decoded(GinkgoT(), response)["job_id"])).To(Succeed())
})

var _ = It("T011P03 authenticated HTTP generation admission and service draft replacement publication retain purpose and admission project label without a second Execute", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	handler := generationHTTP(f)
	for _, purpose := range []string{"plan", "result_report", "decision_request", "investigation", "explanation"} {
		project, err := f.store.Project(ctx, f.project)
		Expect(err).NotTo(HaveOccurred())
		request := map[string]any{"project_id": f.project, "document_id": nil, "intent": "draft", "document_purpose": purpose, "provider_id": "codex", "prompt": "Create useful complete material", "source_selection": map[string]any{"selections": []any{}}}
		body, _ := json.Marshal(request)
		key := keyUUID()
		response := generationHTTPRequest(handler, f, "POST", "/api/v1/generations", key, "", body)
		Expect(response.Code).To(Equal(202), response.Body.String())
		var accepted struct {
			Data struct {
				JobID   string `json:"job_id"`
				DraftID string `json:"draft_id"`
			}
		}
		Expect(json.Unmarshal(response.Body.Bytes(), &accepted)).To(Succeed())
		renamePurposeProject(f, "generation renamed "+purpose)
		replay := generationHTTPRequest(handler, f, "POST", "/api/v1/generations", key, "", body)
		Expect(replay.Code).To(Equal(202))
		var replayed struct {
			Data struct {
				JobID   string `json:"job_id"`
				DraftID string `json:"draft_id"`
			}
		}
		Expect(json.Unmarshal(replay.Body.Bytes(), &replayed)).To(Succeed())
		Expect(replayed.Data).To(Equal(accepted.Data))
		request["document_purpose"] = "investigation"
		if purpose == "investigation" {
			request["document_purpose"] = "plan"
		}
		changed, _ := json.Marshal(request)
		conflict := generationHTTPRequest(handler, f, "POST", "/api/v1/generations", key, "", changed)
		Expect(conflict.Code).To(Equal(409), conflict.Body.String())
		driver := &generationDriver{data: generationArchive()}
		provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
		Expect(provider.Process(ctx, accepted.Data.JobID)).To(Succeed())
		draft, err := f.core.Draft(ctx, f.token, accepted.Data.DraftID)
		Expect(err).NotTo(HaveOccurred())
		Expect(draft.DocumentPurpose).To(Equal(purpose))
		Expect(draft.ProjectNameSnapshot).To(Equal(project.Name))
		get := generationHTTPRequest(handler, f, "GET", "/api/v1/drafts/"+draft.ID, "", "", nil)
		Expect(get.Code).To(Equal(200), get.Body.String())
		var public struct{ Data domain.DraftView }
		Expect(json.Unmarshal(get.Body.Bytes(), &public)).To(Succeed())
		Expect(public.Data).To(Equal(draft))
		Expect(get.Header().Get("ETag")).To(Equal(draft.ETag))
		replaced, err := f.core.ReplaceDraft(ctx, f.token, keyUUID(), draft.ID, draft.ETag, draftUpload(f, draft.ID, nil, "whole replacement"), nil)
		Expect(err).NotTo(HaveOccurred())
		_ = replaced
		draft, err = f.core.Draft(ctx, f.token, draft.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(draft.DocumentPurpose).To(Equal(purpose))
		Expect(draft.ProjectNameSnapshot).To(Equal(project.Name))
		history := generationHTTPRequest(handler, f, "GET", "/api/v1/drafts/"+draft.ID+"/history", "", "", nil)
		Expect(history.Code).To(Equal(200), history.Body.String())
		var snapshots struct {
			Data struct{ Items []domain.DraftView }
		}
		Expect(json.Unmarshal(history.Body.Bytes(), &snapshots)).To(Succeed())
		Expect(snapshots.Data.Items).NotTo(BeEmpty())
		for _, snapshot := range snapshots.Data.Items {
			Expect(snapshot.DocumentPurpose).To(Equal(purpose))
			Expect(snapshot.ProjectNameSnapshot).To(Equal(project.Name))
		}
		_, err = f.core.PublishDraft(ctx, f.token, keyUUID(), draft.ID, draft.ETag)
		Expect(err).NotTo(HaveOccurred())
		published, err := f.core.Draft(ctx, f.token, draft.ID)
		Expect(err).NotTo(HaveOccurred())
		v, err := f.store.Version(ctx, *published.PublishedVersionID)
		Expect(err).NotTo(HaveOccurred())
		Expect(v.DocumentPurpose).To(Equal(purpose))
		Expect(v.ProjectNameSnapshot).To(Equal(project.Name))
		Expect(driver.calls.Load()).To(Equal(int32(1)))
	}
	for _, purpose := range []any{"", nil, "wrong", 3} {
		request := map[string]any{"project_id": f.project, "document_id": nil, "intent": "draft", "document_purpose": purpose, "provider_id": "codex", "prompt": "invalid purpose", "source_selection": map[string]any{"selections": []any{}}}
		raw, _ := json.Marshal(request)
		response := generationHTTPRequest(handler, f, "POST", "/api/v1/generations", keyUUID(), "", raw)
		Expect(response.Code).To(Equal(400), response.Body.String())
	}
})

var _ = It("T011P04 finding-bound maintenance revision inherits the selected plan purpose without manufacturing result-report classification", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	gen, _, finding := findingGenerationFixtureWithPurpose(f, "disabled", "new_version_proposal", "plan")
	input := selectedGeneration(f, finding)
	response, err := gen.Start(ctx, f.token, keyUUID(), input)
	Expect(err).NotTo(HaveOccurred())
	accepted := decoded(GinkgoT(), response)
	driver := &generationDriver{data: generationArchive()}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(provider.Process(ctx, accepted["job_id"])).To(Succeed())
	draft, err := f.core.Draft(ctx, f.token, accepted["draft_id"])
	Expect(err).NotTo(HaveOccurred())
	Expect(draft.DocumentPurpose).To(Equal("plan"))
	Expect(draft.Lineage).NotTo(BeNil())
	var g domain.GenerationIntent
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; g, e = tx.GenerationIntent(accepted["job_id"]); return e })).To(Succeed())
	Expect(g.DocumentPurpose).To(Equal("plan"))
})

var _ = It("T011P05 a pre-extension saved generation remains unclassified without inventing a producing-time project name", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	g := generationJob(f, "draft", nil, nil)
	renamePurposeProject(f, "later name is not historical evidence")
	driver := &generationDriver{data: generationArchive()}
	p := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(p.Process(ctx, g.JobID)).To(Succeed())
	draft, err := f.core.Draft(ctx, f.token, g.DraftID)
	Expect(err).NotTo(HaveOccurred())
	Expect(draft.DocumentPurpose).To(BeEmpty())
	Expect(draft.ProjectNameSnapshot).To(BeEmpty())
	_, err = f.core.PublishDraft(ctx, f.token, keyUUID(), draft.ID, draft.ETag)
	Expect(err).NotTo(HaveOccurred())
	v, err := f.store.Version(ctx, g.VersionID)
	Expect(err).NotTo(HaveOccurred())
	Expect(v.DocumentPurpose).To(BeEmpty())
	Expect(v.ProjectNameSnapshot).To(BeEmpty())
	Expect(driver.calls.Load()).To(Equal(int32(1)))
	var summary map[string]any
	Expect(json.Unmarshal(v.Metadata, &summary)).To(Succeed())
	Expect(summary["document"]).NotTo(HaveKey("purpose"))
	Expect(summary["document"]).NotTo(HaveKey("project_name_snapshot"))
})

var _ = It("T011P06 identical explicit versions converge after rename and changed inherited defaults without rewriting history or Review", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	plan, report := "plan", "result_report"
	first := purposeImport(f, nil, nil, &plan)
	inherited := purposeImport(f, &first.DocumentID, &first.ID, nil)
	latest := purposeImport(f, &first.DocumentID, &inherited.ID, &report)
	q := query.New(f.store, f.auth, f.store)
	_, err := q.ReviewPut(ctx, f.token, keyUUID(), inherited.ID, "", true, []byte(`{"action":"complete","state":"reviewed"}`))
	Expect(err).NotTo(HaveOccurred())
	review, err := q.ReviewGet(ctx, f.token, inherited.ID)
	Expect(err).NotTo(HaveOccurred())
	before, err := f.store.Document(ctx, first.DocumentID)
	Expect(err).NotTo(HaveOccurred())
	renamePurposeProject(f, "current project name")
	for _, original := range []domain.Version{first, inherited, latest} {
		var supplied *string
		if original.ID == first.ID {
			supplied = &plan
		}
		if original.ID == latest.ID {
			supplied = &report
		}
		request := func() importer.ImportRequest {
			return importer.ImportRequest{UploadID: f.sealed(GinkgoT(), &first.DocumentID, "complete unchanged purpose payload"), DocumentID: &first.DocumentID, DocumentPresent: true, VersionID: original.ID, BaseVersionID: &latest.ID, BasePresent: true, Metadata: purposeMetadata(supplied)}
		}
		key := keyUUID()
		originalRequest := request()
		response, err := f.core.Import(ctx, f.token, key, originalRequest)
		Expect(err).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(200))
		Expect(decoded(GinkgoT(), response)).To(Equal(map[string]string{"version_id": original.ID, "document_id": first.DocumentID}))
		changed := originalRequest
		changed.Metadata = purposeMetadata(&report)
		if supplied != nil && *supplied == report {
			changed.Metadata = purposeMetadata(&plan)
		}
		_, err = f.core.Import(ctx, f.token, keyUUID(), changed)
		Expect(err).To(MatchError(importer.ErrImmutableConflict))
		_, err = f.core.Import(ctx, f.token, key, changed)
		Expect(err).To(MatchError(domain.ErrConflict))
		got, err := f.store.Version(ctx, original.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(original)) // Includes manifest object/hash, payload and evidence.
	}
	after, err := f.store.Document(ctx, first.DocumentID)
	Expect(err).NotTo(HaveOccurred())
	Expect(after).To(Equal(before))
	afterReview, err := q.ReviewGet(ctx, f.token, inherited.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(afterReview).To(Equal(review))
	next := purposeImport(f, &first.DocumentID, &latest.ID, nil)
	Expect(next.ProjectNameSnapshot).To(Equal("current project name"))
	Expect(next.DocumentPurpose).To(Equal(report))
	stale := importer.ImportRequest{UploadID: f.sealed(GinkgoT(), &first.DocumentID, "complete unchanged purpose payload"), DocumentID: &first.DocumentID, DocumentPresent: true, VersionID: first.ID, BaseVersionID: &latest.ID, BasePresent: true, Metadata: purposeMetadata(&plan)}
	_, err = f.core.Import(ctx, f.token, keyUUID(), stale)
	Expect(err).To(MatchError(importer.ErrVersionConflict))
})

var _ = It("T011P07 a consistently pre-extension import publishes an absent snapshot and permits identical explicit reimport", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	operation := keyUUID()
	response, err := f.core.Import(ctx, f.token, operation, importer.ImportRequest{UploadID: f.sealed(GinkgoT(), nil, "complete unchanged purpose payload"), DocumentPresent: true})
	Expect(err).NotTo(HaveOccurred())
	job := decoded(GinkgoT(), response)["job_id"]
	// Reproduce a saved pre-extension operation before publication: both its
	// normalization and intent omit the added fields. The production writer then
	// creates a matching legacy manifest and NULL columns, never a mismatched row.
	db, err := sql.Open("sqlite", "file:"+f.dbPath+"?mode=rw")
	Expect(err).NotTo(HaveOccurred())
	_, err = db.Exec(`UPDATE import_intents SET value=json_set(json_remove(value,'$.DocumentPurpose','$.ProjectNameSnapshot'),'$.Normalization',json_remove(json_extract(value,'$.Normalization'),'$.document_purpose','$.project_name_snapshot')) WHERE job_id=?`, job)
	Expect(err).NotTo(HaveOccurred())
	_, err = db.Exec(`UPDATE operation_receipts SET normalization_context=json_remove(normalization_context,'$.document_purpose','$.project_name_snapshot') WHERE operation_id=?`, operation)
	Expect(err).NotTo(HaveOccurred())
	Expect(db.Close()).To(Succeed())
	Expect(f.core.Process(ctx, job)).To(Succeed())
	var intent domain.ImportIntent
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; intent, err = tx.ImportIntent(job); return err })).To(Succeed())
	v, err := f.store.Version(ctx, intent.VersionID)
	Expect(err).NotTo(HaveOccurred())
	Expect(v.DocumentPurpose).To(BeEmpty())
	Expect(v.ProjectNameSnapshot).To(BeEmpty())
	var metadata map[string]any
	Expect(json.Unmarshal(v.Metadata, &metadata)).To(Succeed())
	Expect(metadata["document"]).NotTo(HaveKey("purpose"))
	Expect(metadata["document"]).NotTo(HaveKey("project_name_snapshot"))
	before, err := f.store.Document(ctx, v.DocumentID)
	Expect(err).NotTo(HaveOccurred())
	response, err = f.core.Import(ctx, f.token, keyUUID(), importer.ImportRequest{UploadID: f.sealed(GinkgoT(), &v.DocumentID, "complete unchanged purpose payload"), DocumentID: &v.DocumentID, DocumentPresent: true, VersionID: v.ID, BaseVersionID: &v.ID, BasePresent: true})
	Expect(err).NotTo(HaveOccurred())
	Expect(response.Status).To(Equal(200))
	got, err := f.store.Version(ctx, v.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(got).To(Equal(v))
	after, err := f.store.Document(ctx, v.DocumentID)
	Expect(err).NotTo(HaveOccurred())
	Expect(after).To(Equal(before))
})

func admitPurposeGeneration(f *fixture, intent string, document, base, purpose *string) domain.GenerationIntent {
	request := map[string]any{"project_id": f.project, "document_id": document, "intent": intent, "provider_id": "codex", "prompt": "Create useful complete material", "source_selection": map[string]any{"selections": []any{}}}
	if base != nil {
		request["base_version_id"] = *base
	}
	if purpose != nil {
		request["document_purpose"] = *purpose
	}
	body, err := json.Marshal(request)
	Expect(err).NotTo(HaveOccurred())
	response := generationHTTPRequest(generationHTTP(f), f, "POST", "/api/v1/generations", keyUUID(), "", body)
	Expect(response.Code).To(Equal(202), response.Body.String())
	var accepted struct {
		Data struct {
			JobID string `json:"job_id"`
		}
	}
	Expect(json.Unmarshal(response.Body.Bytes(), &accepted)).To(Succeed())
	var g domain.GenerationIntent
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		g, err = tx.GenerationIntent(accepted.Data.JobID)
		return err
	})).To(Succeed())
	return g
}

var _ = It("T011P08 explicit revision generation and replacement purposes override inheritance while retaining snapshot and independent version state", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	plan, report, investigation, decision := "plan", "result_report", "investigation", "decision_request"
	base := purposeImport(f, nil, nil, &plan)
	q := query.New(f.store, f.auth, f.store)
	_, err := q.ReviewPut(ctx, f.token, keyUUID(), base.ID, "", true, []byte(`{"action":"complete","state":"reviewed"}`))
	Expect(err).NotTo(HaveOccurred())
	review, err := q.ReviewGet(ctx, f.token, base.ID)
	Expect(err).NotTo(HaveOccurred())
	revised := purposeImport(f, &base.DocumentID, &base.ID, &report)
	Expect(revised.DocumentPurpose).To(Equal(report))
	Expect(revised.SourceBasis).To(Equal(base.SourceBasis))
	project, err := f.store.Project(ctx, f.project)
	Expect(err).NotTo(HaveOccurred())
	g := admitPurposeGeneration(f, "draft", &base.DocumentID, &revised.ID, &investigation)
	Expect(g.DocumentPurpose).To(Equal(investigation))
	Expect(g.ProjectNameSnapshot).To(Equal(project.Name))
	renamePurposeProject(f, "renamed after revision generation admission")
	driver := &generationDriver{data: generationArchive()}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(provider.Process(ctx, g.JobID)).To(Succeed())
	draft, err := f.core.Draft(ctx, f.token, g.DraftID)
	Expect(err).NotTo(HaveOccurred())
	Expect(draft.DocumentPurpose).To(Equal(investigation))
	Expect(draft.Intent).To(Equal("draft"))
	operation := keyUUID()
	metadata := draftMetadata(f, draft.ID, operation, `{"document":{"purpose":"`+decision+`"}}`)
	_, err = f.core.ReplaceDraft(ctx, f.token, operation, draft.ID, draft.ETag, draftUpload(f, draft.ID, &base.DocumentID, "explicit decision replacement"), metadata)
	Expect(err).NotTo(HaveOccurred())
	replacement, err := f.core.Draft(ctx, f.token, draft.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(replacement.DocumentPurpose).To(Equal(decision))
	Expect(replacement.ProjectNameSnapshot).To(Equal(project.Name))
	Expect(replacement.BaseVersionID).To(Equal(&revised.ID))
	beforePublish, err := f.store.Document(ctx, base.DocumentID)
	Expect(err).NotTo(HaveOccurred())
	Expect(beforePublish.LatestVersionID).To(Equal(revised.ID))
	_, err = f.core.PublishDraft(ctx, f.token, keyUUID(), replacement.ID, replacement.ETag)
	Expect(err).NotTo(HaveOccurred())
	published, err := f.core.Draft(ctx, f.token, replacement.ID)
	Expect(err).NotTo(HaveOccurred())
	v, err := f.store.Version(ctx, *published.PublishedVersionID)
	Expect(err).NotTo(HaveOccurred())
	Expect(v.DocumentPurpose).To(Equal(decision))
	Expect(v.ProjectNameSnapshot).To(Equal(project.Name))
	Expect(v.SourceBasis).To(Equal("unverified"))
	got, err := f.store.Version(ctx, base.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(got).To(Equal(base))
	afterReview, err := q.ReviewGet(ctx, f.token, base.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(afterReview).To(Equal(review))
	newReview, err := q.ReviewGet(ctx, f.token, v.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(newReview.Value.State).To(Equal("unreviewed"))
	Expect(driver.calls.Load()).To(Equal(int32(1)))
})

var _ = It("T011P09 post-extension absent and classified generation preserve ready intent draft and published exports through restart and protected recovery", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	classified := "explanation"
	absent := admitPurposeGeneration(f, "draft", nil, nil, nil)
	saved := admitPurposeGeneration(f, "draft", nil, nil, &classified)
	published := admitPurposeGeneration(f, "publish", nil, nil, &classified)
	driver := &generationDriver{data: generationArchive()}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	for _, g := range []domain.GenerationIntent{absent, saved, published} {
		Expect(provider.Process(ctx, g.JobID)).To(Succeed())
	}
	draft, err := f.core.Draft(ctx, f.token, absent.DraftID)
	Expect(err).NotTo(HaveOccurred())
	Expect(draft.DocumentPurpose).To(BeEmpty())
	Expect(draft.ProjectNameSnapshot).NotTo(BeEmpty())
	get := generationHTTPRequest(generationHTTP(f), f, "GET", "/api/v1/drafts/"+draft.ID, "", "", nil)
	Expect(get.Code).To(Equal(200), get.Body.String())
	var public struct{ Data map[string]any }
	Expect(json.Unmarshal(get.Body.Bytes(), &public)).To(Succeed())
	Expect(public.Data).NotTo(HaveKey("document_purpose"))
	Expect(public.Data["project_name_snapshot"]).To(Equal(absent.ProjectNameSnapshot))
	_, err = f.core.ReplaceDraft(ctx, f.token, keyUUID(), draft.ID, draft.ETag, draftUpload(f, draft.ID, nil, "absent purpose replacement"), nil)
	Expect(err).NotTo(HaveOccurred())
	draft, err = f.core.Draft(ctx, f.token, draft.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(draft.DocumentPurpose).To(BeEmpty())
	Expect(draft.ProjectNameSnapshot).To(Equal(absent.ProjectNameSnapshot))
	_, err = f.core.PublishDraft(ctx, f.token, keyUUID(), draft.ID, draft.ETag)
	Expect(err).NotTo(HaveOccurred())
	draft, err = f.core.Draft(ctx, f.token, draft.ID)
	Expect(err).NotTo(HaveOccurred())
	versions := []domain.Version{}
	for _, id := range []string{*draft.PublishedVersionID, published.VersionID} {
		v, err := f.store.Version(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		versions = append(versions, v)
		destination := filepath.Join(GinkgoT().TempDir(), "generated-export")
		questionCopy(f, domain.CopyRequest{Action: "export.create", VersionID: id, Format: "directory", Destination: destination, Records: []string{"references"}})
		manifest, err := os.ReadFile(filepath.Join(destination, "metadata", "versions", id, "manifest.json"))
		Expect(err).NotTo(HaveOccurred())
		var value map[string]any
		Expect(json.Unmarshal(manifest, &value)).To(Succeed())
		AddReportEntry("T011 emitted generation manifest", value)
		document := value["document"].(map[string]any)
		Expect(document["project_name_snapshot"]).To(Equal(v.ProjectNameSnapshot))
		if v.DocumentPurpose == "" {
			Expect(document).NotTo(HaveKey("purpose"))
		} else {
			Expect(document["purpose"]).To(Equal(classified))
		}
		path, want := "new/only.html", "absent purpose replacement"
		if id == published.VersionID {
			path, want = "read.html", "<html>read.html</html>"
		}
		payload, err := os.ReadFile(filepath.Join(destination, "payload", filepath.FromSlash(path)))
		Expect(err).NotTo(HaveOccurred())
		Expect(string(payload)).To(Equal(want))
	}
	var savedIntent domain.GenerationIntent
	var savedDraft domain.Draft
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		var err error
		savedIntent, err = tx.GenerationIntent(saved.JobID)
		if err != nil {
			return err
		}
		savedDraft, err = tx.Draft(saved.DraftID)
		return err
	})).To(Succeed())
	Expect(savedDraft.State).To(Equal("ready"))
	Expect(savedDraft.DocumentPurpose).To(Equal(classified))
	Expect(savedIntent.DocumentPurpose).To(Equal(classified))
	Expect(f.closeStore()).To(Succeed())
	f.store = foundation.New(nil)
	_, closeStore, err := f.store.Prepare(ctx, f.profile)
	Expect(err).NotTo(HaveOccurred())
	f.closeStore = closeStore
	f.auth = appauth.New(f.store)
	f.core = importer.New(f.store, f.auth, f.store, staging.New())
	assertRetained := func(store app.Store) {
		for _, want := range versions {
			got, err := store.Version(ctx, want.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(got).To(Equal(want))
		}
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			got, err := tx.GenerationIntent(saved.JobID)
			if err != nil {
				return err
			}
			Expect(got).To(Equal(savedIntent))
			candidate, err := tx.Draft(saved.DraftID)
			if err != nil {
				return err
			}
			Expect(candidate).To(Equal(savedDraft))
			return nil
		})).To(Succeed())
	}
	assertRetained(f.store)
	backup := questionCopy(f, domain.CopyRequest{Action: "backup.create", Destination: filepath.Join(GinkgoT().TempDir(), "generation-backup")})
	_, err = foundation.VerifyBackup(ctx, backup.Directory)
	Expect(err).NotTo(HaveOccurred())
	selection := service.Selection{Profile: "restored-generation-purpose", DataDir: filepath.Join(GinkgoT().TempDir(), "restored")}
	_, err = service.Initialize(selection)
	Expect(err).NotTo(HaveOccurred())
	plan, err := foundation.PlanRestore(ctx, selection, backup.Directory)
	Expect(err).NotTo(HaveOccurred())
	_, err = foundation.ApplyRestore(ctx, selection, plan.ID, config.Validate, keyUUID())
	Expect(err).NotTo(HaveOccurred())
	writer, err := service.OpenWriter(selection)
	Expect(err).NotTo(HaveOccurred())
	defer writer.Close()
	restored := foundation.New(nil)
	_, closer, err := restored.Prepare(ctx, writer.Profile)
	Expect(err).NotTo(HaveOccurred())
	defer closer()
	assertRetained(restored)
	Expect(driver.calls.Load()).To(Equal(int32(3)))
})

func purposeAdmissionCounts(f *fixture) []int {
	// This is explicitly internal persistence evidence, never black-box E2E.
	db, err := sql.Open("sqlite", "file:"+f.dbPath+"?mode=ro")
	Expect(err).NotTo(HaveOccurred())
	defer db.Close()
	out := make([]int, 4)
	Expect(db.QueryRow(`SELECT (SELECT count(*) FROM operation_receipts),(SELECT count(*) FROM jobs),(SELECT count(*) FROM drafts),(SELECT count(*) FROM document_versions)`).Scan(&out[0], &out[1], &out[2], &out[3])).To(Succeed())
	return out
}

var _ = It("T011P10 authenticated malformed and forged generation and invalid replacement preserve receipts jobs drafts publication evidence and Review", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	purpose := "plan"
	v := purposeImport(f, nil, nil, &purpose)
	q := query.New(f.store, f.auth, f.store)
	_, err := q.ReviewPut(ctx, f.token, keyUUID(), v.ID, "", true, []byte(`{"action":"complete","state":"reviewed"}`))
	Expect(err).NotTo(HaveOccurred())
	review, err := q.ReviewGet(ctx, f.token, v.ID)
	Expect(err).NotTo(HaveOccurred())
	g := admitPurposeGeneration(f, "draft", &v.DocumentID, &v.ID, &purpose)
	driver := &generationDriver{data: generationArchive()}
	provider := &work.ProviderCoordinator{Store: f.store, Bytes: f.store, Driver: driver, Prepare: f.core.PrepareGeneration, Apply: f.core.ApplyGeneration}
	Expect(provider.Process(ctx, g.JobID)).To(Succeed())
	draft, err := f.core.Draft(ctx, f.token, g.DraftID)
	Expect(err).NotTo(HaveOccurred())
	job, err := f.store.Job(ctx, g.JobID)
	Expect(err).NotTo(HaveOccurred())
	beforeDocument, err := f.store.Document(ctx, v.DocumentID)
	Expect(err).NotTo(HaveOccurred())
	assertUnchanged := func() {
		got, err := f.store.Version(ctx, v.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(v))
		document, err := f.store.Document(ctx, v.DocumentID)
		Expect(err).NotTo(HaveOccurred())
		Expect(document).To(Equal(beforeDocument))
		gotDraft, err := f.core.Draft(ctx, f.token, g.DraftID)
		Expect(err).NotTo(HaveOccurred())
		Expect(gotDraft).To(Equal(draft))
		gotJob, err := f.store.Job(ctx, g.JobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(gotJob).To(Equal(job))
		gotReview, err := q.ReviewGet(ctx, f.token, v.ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(gotReview).To(Equal(review))
	}
	handler := generationHTTP(f)
	for _, changes := range []map[string]any{{"document_purpose": ""}, {"document_purpose": nil}, {"document_purpose": "PLAN"}, {"document_purpose": 3}, {"project_name_snapshot": "forged owner label"}} {
		request := map[string]any{"project_id": f.project, "document_id": v.DocumentID, "base_version_id": v.ID, "intent": "draft", "provider_id": "codex", "prompt": "invalid admission", "source_selection": map[string]any{"selections": []any{}}}
		for key, value := range changes {
			request[key] = value
		}
		raw, err := json.Marshal(request)
		Expect(err).NotTo(HaveOccurred())
		before := purposeAdmissionCounts(f)
		response := generationHTTPRequest(handler, f, "POST", "/api/v1/generations", keyUUID(), "", raw)
		Expect(response.Code).To(Equal(400), response.Body.String())
		var failure struct{ Error struct{ Code string } }
		Expect(json.Unmarshal(response.Body.Bytes(), &failure)).To(Succeed())
		Expect(failure.Error.Code).To(Equal("INVALID_REQUEST"))
		Expect(purposeAdmissionCounts(f)).To(Equal(before))
		assertUnchanged()
	}
	for _, metadata := range []string{`{"document":{"purpose":""}}`, `{"document":{"purpose":null}}`, `{"document":{"purpose":"made_up"}}`, `{"document":{"purpose":3}}`, `{"document":{"project_name_snapshot":"forged"}}`} {
		upload := draftUpload(f, g.DraftID, &v.DocumentID, "invalid replacement must not publish")
		operation := keyUUID()
		ref := draftMetadata(f, g.DraftID, operation, metadata)
		before := purposeAdmissionCounts(f)
		_, err := f.core.ReplaceDraft(ctx, f.token, operation, g.DraftID, draft.ETag, upload, ref)
		Expect(err).To(MatchError(ContainSubstring("PACKAGE_INVALID")))
		Expect(purposeAdmissionCounts(f)).To(Equal(before))
		assertUnchanged()
	}
	Expect(driver.calls.Load()).To(Equal(int32(1)))
})
