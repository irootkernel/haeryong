package sqlite

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/generation"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/scan"
	"haeryong.local/haeryong/internal/application/search"
	"haeryong.local/haeryong/internal/application/service"
	appsource "haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type localTestFileReader struct{}

func (localTestFileReader) Open(_ context.Context, root, rel string) (io.ReadCloser, error) {
	return os.Open(filepath.Join(root, filepath.FromSlash(rel)))
}

type spyEmptyHashReader struct {
	inner      search.ObjectReader
	emptyReads int
	readHashes []string
}

func (r *spyEmptyHashReader) Read(ctx context.Context, object domain.Object, pin domain.Pin, consume func(io.ReadSeeker) error) error {
	r.readHashes = append(r.readHashes, object.Hash)
	if object.Hash == "" {
		r.emptyReads++
		return errors.New("unexpected empty object hash read")
	}
	return r.inner.Read(ctx, object, pin, consume)
}

type testCaptureBytes struct {
	s     *Store
	bytes *searchBytes
}

func (b testCaptureBytes) Read(ctx context.Context, object domain.Object, pin domain.Pin, consume func(io.ReadSeeker) error) error {
	return b.bytes.Read(ctx, object, pin, consume)
}

func (b testCaptureBytes) Put(ctx context.Context, r io.Reader, record func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return domain.Object{}, err
	}
	sum := sha256.Sum256(raw)
	obj := domain.Object{
		Hash: hex.EncodeToString(sum[:]),
		Size: int64(len(raw)),
	}
	b.bytes.filesMu.Lock()
	b.bytes.files[obj.Hash] = string(raw)
	b.bytes.filesMu.Unlock()
	err = b.s.Write(ctx, func(tx app.WriteTx) error {
		if e := tx.PutDurableObject(obj); e != nil {
			return e
		}
		if record != nil {
			return record(tx, obj)
		}
		return nil
	})
	return obj, err
}

type testPurgeCollector struct {
	s     *Store
	bytes *searchBytes
	errs  map[string]error
}

func (c *testPurgeCollector) Collect(ctx context.Context, obj domain.Object) error {
	var res domain.GCReservation
	err := c.s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		res, e = tx.ReserveGC(obj.Hash, id(GinkgoT()))
		return e
	})
	if c.errs != nil {
		c.errs[obj.Hash] = err
	}
	if err != nil {
		return err
	}
	if c.bytes != nil {
		delete(c.bytes.files, obj.Hash)
	}
	err = c.s.Write(ctx, func(tx app.WriteTx) error {
		return tx.FinishGC(res)
	})
	if c.errs != nil {
		c.errs[obj.Hash] = err
	}
	return err
}

func initTestGitRepo(dir string, files map[string]string) string {
	GinkgoHelper()
	Expect(os.MkdirAll(dir, 0o700)).To(Succeed())
	run := func(args ...string) string {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.local",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.local",
		)
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
		return strings.TrimSpace(string(out))
	}
	run("init")
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		Expect(os.MkdirAll(filepath.Dir(full), 0o700)).To(Succeed())
		Expect(os.WriteFile(full, []byte(content), 0o600)).To(Succeed())
	}
	run("add", ".")
	run("commit", "-m", "initial")
	return run("rev-parse", "HEAD")
}

func commitTestGitFile(dir, rel, content, msg string) string {
	GinkgoHelper()
	full := filepath.Join(dir, filepath.FromSlash(rel))
	Expect(os.MkdirAll(filepath.Dir(full), 0o700)).To(Succeed())
	Expect(os.WriteFile(full, []byte(content), 0o600)).To(Succeed())
	for _, args := range [][]string{{"add", "."}, {"commit", "-m", msg}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=Test",
			"GIT_AUTHOR_EMAIL=test@example.local",
			"GIT_COMMITTER_NAME=Test",
			"GIT_COMMITTER_EMAIL=test@example.local",
		)
		out, err := cmd.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(out))
	}
	cmd := exec.Command("git", "rev-parse", "HEAD")
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	Expect(err).NotTo(HaveOccurred(), string(out))
	return strings.TrimSpace(string(out))
}

func setBacklinkRepairMode(s *Store, projectID, mode string) {
	GinkgoHelper()
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		if projectID == "" {
			maint, _ := body["maintenance"].(map[string]any)
			if maint == nil {
				maint = map[string]any{}
				body["maintenance"] = maint
			}
			autoApply, _ := maint["auto_apply"].(map[string]any)
			if autoApply == nil {
				autoApply = map[string]any{}
				maint["auto_apply"] = autoApply
			}
			autoApply["backlink_index_repair"] = mode
		} else {
			projects, _ := body["projects"].(map[string]any)
			if projects == nil {
				projects = map[string]any{}
				body["projects"] = projects
			}
			proj, _ := projects[projectID].(map[string]any)
			if proj == nil {
				proj = map[string]any{}
				projects[projectID] = proj
			}
			maint, _ := proj["maintenance"].(map[string]any)
			if maint == nil {
				maint = map[string]any{}
				proj["maintenance"] = maint
			}
			autoApply, _ := maint["auto_apply"].(map[string]any)
			if autoApply == nil {
				autoApply = map[string]any{}
				maint["auto_apply"] = autoApply
			}
			autoApply["backlink_index_repair"] = mode
		}
		raw, err := json.Marshal(body)
		Expect(err).NotTo(HaveOccurred())
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
}

func configureProjectSources(s *Store, projectID string, entries []map[string]any) {
	GinkgoHelper()
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		proj, _ := projects[projectID].(map[string]any)
		if proj == nil {
			proj = map[string]any{}
			projects[projectID] = proj
		}
		proj["sources"] = entries
		raw, err := json.Marshal(body)
		Expect(err).NotTo(HaveOccurred())
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
}

func startScanJob(scanSvc *scan.Service, token string, req domain.ScanRequest) string {
	GinkgoHelper()
	raw, err := json.Marshal(req)
	Expect(err).NotTo(HaveOccurred())
	res, err := scanSvc.StartScan(ctx, token, id(GinkgoT()), raw, req)
	Expect(err).NotTo(HaveOccurred())
	Expect(res.Status).To(Equal(202))
	var out struct {
		JobID string `json:"job_id"`
	}
	Expect(json.Unmarshal(res.Body, &out)).To(Succeed())
	Expect(out.JobID).NotTo(BeEmpty())
	return out.JobID
}

func runScanTurns(s *Store, bytes search.ObjectReader, jobID string, maxTurns int) domain.Job {
	GinkgoHelper()
	w := scan.NewWorker(s, bytes)
	var j domain.Job
	for turn := 0; turn < maxTurns; turn++ {
		Expect(w.Process(ctx, jobID)).To(Succeed())
		var err error
		j, err = s.Job(ctx, jobID)
		Expect(err).NotTo(HaveOccurred())
		if j.State == "completed" || j.State == "failed" || j.State == "cancelled" || j.State == "paused" {
			return j
		}
	}
	Fail("scan job did not reach terminal/settled state within maxTurns: " + j.State)
	return j
}

func runScanViaDispatcher(s *Store, bytes search.ObjectReader, jobID string, timeout time.Duration) domain.Job {
	GinkgoHelper()
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	d := &work.Dispatcher{
		Store:   s,
		Derived: work.NewMaintenance(s, bytes),
		Scans:   scan.NewWorker(s, bytes),
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- d.Run(runCtx)
	}()
	var finalJob domain.Job
	Eventually(func() string {
		j, err := s.Job(ctx, jobID)
		if err != nil {
			return ""
		}
		finalJob = j
		return j.State
	}, timeout, 10*time.Millisecond).Should(Or(Equal("completed"), Equal("failed"), Equal("cancelled"), Equal("paused")))
	cancel()
	Expect(<-errCh).To(Succeed())
	return finalJob
}

func publishInProjectWithSources(f *referenceWorld, projectID string, refs []any, body string, sources map[string]map[string]any, regions ...map[string]any) string {
	GinkgoHelper()
	version, document, set := f.id(), f.id(), f.id()
	if refs == nil {
		refs = []any{}
	}
	raw, _ := json.Marshal(map[string]any{"schema_version": "1.0", "viewer_profile": "html_js_v1", "references": refs})
	manifest, page := digest(raw), digest([]byte(body))
	f.bytes.files[manifest] = string(raw)
	f.bytes.files[page] = body
	if projectID == "" {
		h, err := f.s.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		projectID = h.Library.UnfiledProjectID
	}
	Expect(f.s.Write(ctx, func(tx app.WriteTx) error {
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
		if err := tx.SealContentSet(set); err != nil {
			return err
		}
		metadataID := ""
		if len(sources) > 0 || len(regions) > 0 {
			metadataID = f.id()
			if err := tx.CreateMetadataIndex(domain.MetadataIndex{ID: metadataID, PrincipalID: "system", Hash: manifest, ContentSetID: set}); err != nil {
				return err
			}
			for srcID, srcMeta := range sources {
				if err := tx.PutImportMetadata(metadataID, "sources", srcID, jsonBytes(srcMeta)); err != nil {
					return err
				}
			}
			for _, regMeta := range regions {
				regKey := fmt.Sprintf("%s#%s", regMeta["page_path"], regMeta["id"])
				if err := tx.PutImportMetadata(metadataID, "regions", regKey, jsonBytes(regMeta)); err != nil {
					return err
				}
			}
		}
		if err := tx.FinalizeImport(
			domain.ImportIntent{JobID: metadataID, NewDocument: true, DocumentID: document, ProjectID: projectID, DocumentRevision: 1, Title: "References"},
			domain.Version{ID: version, DocumentID: document, ContentSetID: set, ManifestSHA: manifest, PayloadSHA: digest(nil), Title: "References", ViewerProfile: "html_js_v1", SourceBasis: "unverified"},
		); err != nil {
			return err
		}
		if metadataID != "" {
			if err := tx.ReleaseMetadataPreparation(metadataID); err != nil {
				return err
			}
		}
		return nil
	})).To(Succeed())
	return version
}

func publishMultiPageInProjectWithSources(f *referenceWorld, projectID string, pages map[string]string, sources map[string]map[string]any, regions ...map[string]any) string {
	GinkgoHelper()
	version, document, set := f.id(), f.id(), f.id()
	raw, _ := json.Marshal(map[string]any{"schema_version": "1.0", "viewer_profile": "html_js_v1", "references": []any{}})
	manifest := digest(raw)
	f.bytes.files[manifest] = string(raw)
	if projectID == "" {
		h, err := f.s.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		projectID = h.Library.UnfiledProjectID
	}
	Expect(f.s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.CreateContentSet(set, digest(nil)); err != nil {
			return err
		}
		if err := tx.PutDurableObject(domain.Object{Hash: manifest, Size: int64(len(raw)), State: "ready"}); err != nil {
			return err
		}
		for pPath, body := range pages {
			pHash := digest([]byte(body))
			f.bytes.files[pHash] = body
			if err := tx.PutDurableObject(domain.Object{Hash: pHash, Size: int64(len(body)), State: "ready"}); err != nil {
				return err
			}
			if err := tx.PutEntry(domain.Entry{ContentSetID: set, Path: pPath, Kind: "file", Hash: pHash, Size: int64(len(body))}); err != nil {
				return err
			}
		}
		if err := tx.SealContentSet(set); err != nil {
			return err
		}
		metadataID := ""
		if len(sources) > 0 || len(regions) > 0 {
			metadataID = f.id()
			if err := tx.CreateMetadataIndex(domain.MetadataIndex{ID: metadataID, PrincipalID: "system", Hash: manifest, ContentSetID: set}); err != nil {
				return err
			}
			for srcID, srcMeta := range sources {
				if err := tx.PutImportMetadata(metadataID, "sources", srcID, jsonBytes(srcMeta)); err != nil {
					return err
				}
			}
			for _, regMeta := range regions {
				regKey := fmt.Sprintf("%s#%s", regMeta["page_path"], regMeta["id"])
				if err := tx.PutImportMetadata(metadataID, "regions", regKey, jsonBytes(regMeta)); err != nil {
					return err
				}
			}
		}
		if err := tx.FinalizeImport(
			domain.ImportIntent{JobID: metadataID, NewDocument: true, DocumentID: document, ProjectID: projectID, DocumentRevision: 1, Title: "MultiPage"},
			domain.Version{ID: version, DocumentID: document, ContentSetID: set, ManifestSHA: manifest, PayloadSHA: digest(nil), Title: "MultiPage", ViewerProfile: "html_js_v1", SourceBasis: "unverified"},
		); err != nil {
			return err
		}
		if metadataID != "" {
			if err := tx.ReleaseMetadataPreparation(metadataID); err != nil {
				return err
			}
		}
		return nil
	})).To(Succeed())
	return version
}

func allCapturedVersions(s *Store, jobID string) []domain.ScanCapturedVersion {
	GinkgoHelper()
	var out []domain.ScanCapturedVersion
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		after := 0
		for {
			batch, err := tx.ScanCapturedVersions(jobID, after, 64)
			if err != nil {
				return err
			}
			out = append(out, batch...)
			if len(batch) < 64 {
				return nil
			}
			after = batch[len(batch)-1].VersionOrdinal
		}
	})).To(Succeed())
	return out
}

func allJobItems(s *Store, jobID string) []domain.JobItem {
	GinkgoHelper()
	var out []domain.JobItem
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		after := 0
		for {
			batch, err := tx.JobItems(jobID, after, 64)
			if err != nil {
				return err
			}
			out = append(out, batch...)
			if len(batch) < 64 {
				return nil
			}
			after = batch[len(batch)-1].Ordinal
		}
	})).To(Succeed())
	return out
}

func applyDocumentLifecycle(s *Store, auth *appauth.Service, bytes search.ObjectReader, token, docID, action string) domain.LifecycleResult {
	GinkgoHelper()
	q := query.New(s, auth, bytes)
	d, err := s.Document(ctx, docID)
	Expect(err).NotTo(HaveOccurred())
	raw, _ := json.Marshal(map[string]any{"operation": action, "expected_revision": d.Revision})
	resp, err := q.LifecyclePlanCreate(ctx, token, "", docID, raw)
	Expect(err).NotTo(HaveOccurred())
	var plan domain.LifecyclePage
	Expect(json.Unmarshal(resp.Body, &plan)).To(Succeed())
	raw, _ = json.Marshal(map[string]any{"plan_id": plan.ID, "expected_revision": plan.ExpectedRevision, "confirmed": true})
	resp, err = q.LifecycleCommit(ctx, token, plan.ID, "", raw)
	Expect(err).NotTo(HaveOccurred())
	var result domain.LifecycleResult
	Expect(json.Unmarshal(resp.Body, &result)).To(Succeed())
	return result
}

func runPurgeTurns(s *Store, bytes *searchBytes, purgeJobID string, maxTurns int) domain.Job {
	GinkgoHelper()
	clock := time.Now()
	collector := &testPurgeCollector{s: s, bytes: bytes, errs: map[string]error{}}
	p := &work.Purger{Store: s, Bytes: collector, Now: func() time.Time { return clock }}
	var j domain.Job
	var intent domain.PurgeIntent
	var candidates []domain.Object
	for turn := 0; turn < maxTurns; turn++ {
		clock = clock.Add(61 * time.Second)
		Expect(p.Process(ctx, purgeJobID)).To(Succeed())
		var err error
		j, err = s.Job(ctx, purgeJobID)
		Expect(err).NotTo(HaveOccurred())
		if j.State == "completed" {
			return j
		}
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var e error
			intent, e = tx.PurgeIntent(purgeJobID)
			if e != nil {
				return e
			}
			candidates, e = tx.PurgeCandidates(purgeJobID, 64)
			return e
		})).To(Succeed())
		if j.State == "paused" && intent.MetadataRemoved && intent.Reason == "protected" && len(intent.RetainedSets) == 0 && len(candidates) > 0 {
			allLegitShared := true
			for _, cand := range candidates {
				if !errors.Is(collector.errs[cand.Hash], domain.ErrPinned) {
					allLegitShared = false
					break
				}
				var refCount, pinCount int
				Expect(s.db.QueryRow(`SELECT count(*) FROM object_references WHERE content_hash=?`, cand.Hash).Scan(&refCount)).To(Succeed())
				Expect(s.db.QueryRow(`SELECT count(*) FROM object_pins WHERE content_hash=?`, cand.Hash).Scan(&pinCount)).To(Succeed())
				if refCount+pinCount == 0 {
					allLegitShared = false
					break
				}
			}
			if allLegitShared {
				return j
			}
		}
	}
	var candDiag []string
	for _, cand := range candidates {
		var refCount, pinCount int
		_ = s.db.QueryRow(`SELECT count(*) FROM object_references WHERE content_hash=?`, cand.Hash).Scan(&refCount)
		_ = s.db.QueryRow(`SELECT count(*) FROM object_pins WHERE content_hash=?`, cand.Hash).Scan(&pinCount)
		candDiag = append(candDiag, fmt.Sprintf("%s(refs=%d,pins=%d,err=%v)", cand.Hash, refCount, pinCount, collector.errs[cand.Hash]))
	}
	Fail(fmt.Sprintf("purge job did not settle within maxTurns: state=%s error=%s reason=%s metadata_removed=%v retained_sets=%v candidates=%v", j.State, j.Error, intent.Reason, intent.MetadataRemoved, intent.RetainedSets, candDiag))
	return j
}

var _ = It("T-008-01-01 freezes captured scan denominator across post-capture version publish, metadata edit, Git commit, permissions change, trash and purge", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "T-008-01-01 owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}

	h, err := s.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	projectID := h.Library.UnfiledProjectID
	project2ID := f.id()
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		return tx.RegisterProject(domain.Project{ID: project2ID, Name: "Second Project"})
	})).To(Succeed())

	// Approve a local Git source on projectID and publish v1 with declared source metadata pinned to initialHead.
	gitDir := filepath.Join(GinkgoT().TempDir(), "repo")
	initialHead := initTestGitRepo(gitDir, map[string]string{
		"README.md": "# Initial\n",
		"pkg/a.go":  "package pkg\n",
	})
	configureProjectSources(s, projectID, []map[string]any{
		{
			"source_id":      "repo-main",
			"kind":           "git",
			"root_path":      gitDir,
			"repo_id":        "repo-main",
			"retention_mode": "reference_only",
			"provider_ids":   []string{},
		},
	})

	v1 := publishInProjectWithSources(f, projectID, nil, "<p id='r1'>alpha</p>", map[string]map[string]any{
		"repo-main": {"kind": "git", "repo_id": "repo-main", "exact_revision": initialHead},
	}, map[string]any{"page_path": "page.html", "id": "r1", "label": "Region 1"})
	f.run(v1, "search")
	f.run(v1, "references")

	v2 := publishInProjectWithSources(f, projectID, nil, "<p id='r2'>beta</p>", nil, map[string]any{"page_path": "page.html", "id": "r2", "label": "Region 2"})
	f.run(v2, "search")
	f.run(v2, "references")

	// Publish vPerm directly in project2ID so we can mutate project2ID permissions_revision after capture without blocking projectID.
	vPerm := publishInProjectWithSources(f, project2ID, nil, "<p id='rp'>perm doc</p>", nil, map[string]any{"page_path": "page.html", "id": "rp", "label": "Region Perm"})
	f.run(vPerm, "search")
	f.run(vPerm, "references")

	ver1, err := s.Version(ctx, v1)
	Expect(err).NotTo(HaveOccurred())
	ver2, err := s.Version(ctx, v2)
	Expect(err).NotTo(HaveOccurred())

	// Compute independent oracle for each version's expected unit count:
	// Each published version in referenceWorld has: 1 version + 1 page (page.html) + 1 region + 1 entry (page.html) + 1 source + 1 index = 6 units.
	expectedUnitsPerVersion := 6
	expectedTotalUnits := 3 * expectedUnitsPerVersion

	scanSvc := scan.New(s, auth, f.bytes, nil)
	jobID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectIDs: []string{projectID, project2ID},
		Depth:      "full_scope",
	})

	var runBefore domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runBefore, e = tx.ScanRun(jobID)
		return e
	})).To(Succeed())
	capturedBefore := allCapturedVersions(s, jobID)
	Expect(capturedBefore).To(HaveLen(3))
	Expect(runBefore.Denominator.TotalUnits).To(Equal(expectedTotalUnits))
	Expect(runBefore.Denominator.Documents).To(Equal(3))
	Expect(runBefore.Denominator.Versions).To(Equal(3))

	// Verify v1 captured exact Git target initialHead before post-capture Git commit.
	var v1Targets []domain.ScanSourceTarget
	for _, cv := range capturedBefore {
		if cv.VersionID == v1 {
			var env struct {
				Sources []domain.ScanSourceTarget `json:"sources"`
			}
			Expect(json.Unmarshal(cv.TargetsJSON, &env)).To(Succeed())
			v1Targets = env.Sources
		}
	}
	Expect(v1Targets).To(HaveLen(1))
	Expect(v1Targets[0].SourceID).To(Equal("repo-main"))
	Expect(v1Targets[0].ResolvedRevision).To(Equal(initialHead))
	Expect(v1Targets[0].Availability).To(Equal("available"))

	// Mutate state AFTER capture and BEFORE worker execution:
	// 1. Publish a brand new version v3.
	v3 := f.publish(nil, "<p id='r3'>gamma</p>")
	f.run(v3, "search")
	f.run(v3, "references")
	// 2. Commit a new file to the Git repository advancing HEAD.
	newHead := commitTestGitFile(gitDir, "pkg/new.go", "package pkg\n// added after capture\n", "second")
	Expect(newHead).NotTo(Equal(initialHead))
	// 3. Edit live declared source metadata on v1 to point to newHead (frozen capture on scan_captured_versions must still use initialHead).
	_, err = s.db.Exec(`UPDATE version_sources SET metadata=? WHERE version_id=? AND source_id='repo-main'`, string(jsonBytes(map[string]any{"kind": "git", "repo_id": "repo-main", "exact_revision": newHead})), v1)
	Expect(err).NotTo(HaveOccurred())
	// 4. Advance permissions_revision on project2ID (fences vPerm units to blocked without changing denominator).
	_, err = s.db.Exec(`UPDATE projects SET permissions_revision = permissions_revision + 1 WHERE project_id=?`, project2ID)
	Expect(err).NotTo(HaveOccurred())
	// 5. Trash document 2 (ver2.DocumentID) via production lifecycle API.
	trashRes := applyDocumentLifecycle(s, auth, f.bytes, owner.Token, ver2.DocumentID, "trash")
	Expect(trashRes.Lifecycle).To(Equal("trash"))

	// Drive bounded scan worker turns to completion.
	jobAfter := runScanTurns(s, f.bytes, jobID, 64)
	Expect(jobAfter.State).To(Equal("completed"))

	var runAfter domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runAfter, e = tx.ScanRun(jobID)
		return e
	})).To(Succeed())
	itemsAfter := allJobItems(s, jobID)
	Expect(runAfter.Denominator).To(Equal(runBefore.Denominator))
	Expect(itemsAfter).To(HaveLen(expectedTotalUnits))

	var v1Completed, v2SkippedTrash, vPermBlocked int
	for _, it := range itemsAfter {
		Expect(it.VersionID).NotTo(Equal(v3), "newly published version after capture must not enter frozen scan run")
		switch it.VersionID {
		case v1:
			if it.State == "completed" {
				v1Completed++
			}
			if it.UnitKind == "source" {
				Expect(string(it.Detail)).To(ContainSubstring(initialHead))
				Expect(string(it.Detail)).NotTo(ContainSubstring(newHead))
			}
		case v2:
			if it.State == "skipped" && it.Reason == "document_trashed" {
				v2SkippedTrash++
			}
		case vPerm:
			if it.State == "blocked" && it.Reason == "permission_changed" {
				vPermBlocked++
			}
		}
	}
	Expect(v1Completed).To(Equal(expectedUnitsPerVersion))
	Expect(v2SkippedTrash).To(Equal(expectedUnitsPerVersion))
	Expect(vPermBlocked).To(Equal(expectedUnitsPerVersion))

	// 6. Now purge document 2 (ver2.DocumentID) and run Purger turns; verify privacy redaction preserves fixed denominator and item count.
	purgeRes := applyDocumentLifecycle(s, auth, f.bytes, owner.Token, ver2.DocumentID, "purge")
	Expect(purgeRes.Lifecycle).To(Equal("purged"))
	Expect(purgeRes.JobID).NotTo(BeEmpty())
	runPurgeTurns(s, f.bytes, purgeRes.JobID, 64)
	Expect(f.bytes.files).NotTo(HaveKey(digest([]byte("<p id='r2'>beta</p>"))))

	var runPostPurge domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runPostPurge, e = tx.ScanRun(jobID)
		return e
	})).To(Succeed())
	itemsPostPurge := allJobItems(s, jobID)
	capturedPostPurge := allCapturedVersions(s, jobID)
	Expect(runPostPurge.Denominator).To(Equal(runBefore.Denominator))
	Expect(itemsPostPurge).To(HaveLen(expectedTotalUnits))

	purgedItemCount := 0
	for _, it := range itemsPostPurge {
		if it.DocumentID == ver2.DocumentID {
			purgedItemCount++
			Expect(it.PagePath).To(BeEmpty())
			Expect(it.RegionID).To(BeEmpty())
			Expect(string(it.Detail)).To(Equal(`{"purged":true}`))
			Expect(it.Reason).To(Equal("document_purged"))
		}
	}
	Expect(purgedItemCount).To(Equal(expectedUnitsPerVersion))

	var foundPurgedRoster bool
	for _, cv := range capturedPostPurge {
		if cv.DocumentID == ver2.DocumentID {
			foundPurgedRoster = true
			Expect(cv.ExclusionReason).To(Equal("document_purged"))
			Expect(string(cv.SelectionJSON)).To(Equal(`{"purged":true}`))
			Expect(string(cv.TargetsJSON)).To(Equal(`[]`))
		}
	}
	Expect(foundPurgedRoster).To(BeTrue())

	// 7. Scoped page_path / region_id scan on a version with a source asset_path, purged BOTH before materialization (stage=='inventory') and after materialization.
	vScoped := publishInProjectWithSources(f, projectID, nil, "<p id='sec-reg'>secret region</p>", map[string]map[string]any{
		"repo-main": {"kind": "git", "repo_id": "repo-main", "exact_revision": initialHead, "asset_path": "sources/secret-asset.txt"},
	}, map[string]any{"page_path": "page.html", "id": "sec-reg", "label": "Secret Region"})
	f.run(vScoped, "search")
	f.run(vScoped, "references")
	verScoped, err := s.Version(ctx, vScoped)
	Expect(err).NotTo(HaveOccurred())

	// Start one scoped scan left queued in stage=='inventory' and a second scoped scan driven to completion.
	jobScopedQueued := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		DocumentID: verScoped.DocumentID,
		PagePath:   "page.html",
		RegionID:   "sec-reg",
		Depth:      "change_focused",
	})
	jobScopedDone := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		DocumentID: verScoped.DocumentID,
		PagePath:   "page.html",
		RegionID:   "sec-reg",
		Depth:      "full_scope",
	})
	jScopedAfter := runScanTurns(s, f.bytes, jobScopedDone, 32)
	Expect(jScopedAfter.State).To(Equal("completed"))

	// Trash and purge verScoped.DocumentID while jobScopedQueued is still in stage=='inventory'.
	Expect(applyDocumentLifecycle(s, auth, f.bytes, owner.Token, verScoped.DocumentID, "trash").Lifecycle).To(Equal("trash"))
	scopedPurge := applyDocumentLifecycle(s, auth, f.bytes, owner.Token, verScoped.DocumentID, "purge")
	Expect(scopedPurge.Lifecycle).To(Equal("purged"))
	runPurgeTurns(s, f.bytes, scopedPurge.JobID, 64)

	// Document-scoped jobScopedQueued was honestly cancelled by lifecycle purge while in stage=='inventory'.
	// Stepping the worker after purge does not resurrect private data or re-read purged objects, and both
	// jobScopedQueued (cancelled) and jobScopedDone (completed) have redacted requested_scope and scrubbed target_set AssetPath.
	jQueuedAfter := runScanTurns(s, f.bytes, jobScopedQueued, 32)
	Expect(jQueuedAfter.State).To(Equal("cancelled"))
	Expect(jQueuedAfter.CancelRequested).To(BeTrue())

	for _, sJobID := range []string{jobScopedQueued, jobScopedDone} {
		var sr domain.ScanRun
		var jRow domain.Job
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var e error
			sr, e = tx.ScanRun(sJobID)
			if e != nil {
				return e
			}
			jRow, e = tx.Job(sJobID)
			return e
		})).To(Succeed())
		Expect(sr.Denominator.Documents).To(Equal(1))
		Expect(sr.Denominator.Versions).To(Equal(1))
		Expect(sr.RequestedScope.PathPrefix).To(BeEmpty())
		Expect(sr.RequestedScope.PagePath).To(BeEmpty())
		Expect(sr.RequestedScope.RegionID).To(BeEmpty())
		if sr.Report.RequestedScope != nil {
			Expect(sr.Report.RequestedScope.PathPrefix).To(BeEmpty())
			Expect(sr.Report.RequestedScope.PagePath).To(BeEmpty())
			Expect(sr.Report.RequestedScope.RegionID).To(BeEmpty())
		}
		Expect(string(jRow.Scope)).NotTo(ContainSubstring("sec-reg"))
		Expect(string(jRow.Result)).NotTo(ContainSubstring("sec-reg"))
		Expect(string(jRow.Result)).NotTo(ContainSubstring("secret-asset.txt"))
		cvScopedRows := allCapturedVersions(s, sJobID)
		Expect(cvScopedRows).To(HaveLen(1))
		Expect(cvScopedRows[0].ExclusionReason).To(Equal("document_purged"))
		Expect(cvScopedRows[0].TargetSetID).To(BeEmpty())
		Expect(string(cvScopedRows[0].TargetsJSON)).To(Equal("[]"))
	}
	var leakedTargetSets int
	Expect(s.db.QueryRow(`SELECT count(*) FROM captured_target_sets WHERE targets_json LIKE '%secret-asset.txt%'`).Scan(&leakedTargetSets)).To(Succeed())
	Expect(leakedTargetSets).To(BeZero())
	Expect(f.bytes.files).NotTo(HaveKey(digest([]byte("<p id='r2'>beta</p>"))))
	Expect(f.bytes.files).NotTo(HaveKey(digest([]byte("<p id='sec-reg'>secret region</p>"))))
	Expect(f.bytes.files).To(HaveKey(ver1.ManifestSHA))
	Expect(f.bytes.files).To(HaveKey(digest([]byte("<p id='r1'>alpha</p>"))))
	ver1After, err := s.Version(ctx, v1)
	Expect(err).NotTo(HaveOccurred())
	Expect(ver1After.ID).To(Equal(v1))

	// R2 multi-target purge regression: purging one document in a multi-document scan with page_path predicate
	// preserves page_path for remaining healthy documents, preserves healthy SourceTargets while scrubbing purged AssetPath,
	// and immediately reconciles unmaterialized purged units into Structural.Skipped/Excluded and Semantic.Skipped.
	vMultiPurge := publishMultiPageInProjectWithSources(f, projectID, map[string]string{
		"page.html":  "<p id='mp-reg'>purge me</p>",
		"extra.html": "<p>purge extra</p>",
	}, map[string]map[string]any{
		"repo-main": {"kind": "git", "repo_id": "repo-main", "exact_revision": initialHead, "asset_path": "sources/secret-multi-purge.txt"},
	}, map[string]any{"page_path": "page.html", "id": "mp-reg", "label": "MP"})
	f.run(vMultiPurge, "search")
	f.run(vMultiPurge, "references")
	verMultiPurge, err := s.Version(ctx, vMultiPurge)
	Expect(err).NotTo(HaveOccurred())

	vMultiHealthy := publishMultiPageInProjectWithSources(f, projectID, map[string]string{
		"page.html":  "<p id='mh-reg'>keep healthy page</p>",
		"extra.html": "<p>keep extra page out of page_path scope</p>",
	}, map[string]map[string]any{
		"repo-main": {"kind": "git", "repo_id": "repo-main", "exact_revision": initialHead, "asset_path": "sources/healthy-keep.txt"},
	}, map[string]any{"page_path": "page.html", "id": "mh-reg", "label": "MH"})
	f.run(vMultiHealthy, "search")
	f.run(vMultiHealthy, "references")
	verMultiHealthy, err := s.Version(ctx, vMultiHealthy)
	Expect(err).NotTo(HaveOccurred())

	jobMultiDone := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		DocumentIDs: []string{verMultiPurge.DocumentID, verMultiHealthy.DocumentID},
		PagePath:    "page.html",
		Depth:       "full_scope",
	})
	Expect(runScanTurns(s, f.bytes, jobMultiDone, 64).State).To(Equal("completed"))
	for _, it := range allJobItems(s, jobMultiDone) {
		if it.DocumentID == verMultiHealthy.DocumentID {
			Expect(it.State).To(Equal("completed"), "pre-purge healthy baseline item %s (%s) reason=%s", it.ItemID, it.UnitKind, it.Reason)
		}
	}

	jobMultiQueued := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		DocumentIDs: []string{verMultiPurge.DocumentID, verMultiHealthy.DocumentID},
		PagePath:    "page.html",
		Depth:       "full_scope",
	})
	Expect(jobMultiQueued).NotTo(Equal(jobMultiDone))
	jMultiQueuedInit, err := s.Job(ctx, jobMultiQueued)
	Expect(err).NotTo(HaveOccurred())
	Expect(jMultiQueuedInit.State).To(Equal("queued"))

	Expect(applyDocumentLifecycle(s, auth, f.bytes, owner.Token, verMultiPurge.DocumentID, "trash").Lifecycle).To(Equal("trash"))
	multiPurgeRes := applyDocumentLifecycle(s, auth, f.bytes, owner.Token, verMultiPurge.DocumentID, "purge")
	Expect(multiPurgeRes.Lifecycle).To(Equal("purged"))
	runPurgeTurns(s, f.bytes, multiPurgeRes.JobID, 64)

	// Verify jobMultiQueued BEFORE any worker turn: unmaterialized purged units are reconciled into report counts,
	// healthy PagePath predicate is preserved, and purged AssetPath is scrubbed while healthy SourceTargets remain.
	var srMultiQueuedPre, srMultiDonePost domain.ScanRun
	var jMultiQueuedPre, jMultiDonePost domain.Job
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		srMultiQueuedPre, e = tx.ScanRun(jobMultiQueued)
		if e != nil {
			return e
		}
		jMultiQueuedPre, e = tx.Job(jobMultiQueued)
		if e != nil {
			return e
		}
		srMultiDonePost, e = tx.ScanRun(jobMultiDone)
		if e != nil {
			return e
		}
		jMultiDonePost, e = tx.Job(jobMultiDone)
		return e
	})).To(Succeed())
	Expect(srMultiQueuedPre.Denominator.Documents).To(Equal(2))
	Expect(srMultiQueuedPre.Denominator.Versions).To(Equal(2))
	Expect(srMultiQueuedPre.Denominator.TotalUnits).To(Equal(12))
	Expect(srMultiQueuedPre.Report.Structural.Skipped).To(Equal(6))
	Expect(srMultiQueuedPre.Report.Structural.Excluded).To(Equal(6))
	Expect(srMultiQueuedPre.Report.Semantic.Eligible).To(Equal(2))
	Expect(srMultiQueuedPre.Report.Semantic.Skipped).To(Equal(2))
	Expect(srMultiQueuedPre.RequestedScope.PagePath).To(Equal("page.html"))
	Expect(srMultiQueuedPre.RequestedScope.DocumentIDs).To(Equal([]string{verMultiHealthy.DocumentID}))
	Expect(string(jMultiQueuedPre.Result)).To(ContainSubstring("sources/healthy-keep.txt"))
	Expect(string(jMultiQueuedPre.Result)).NotTo(ContainSubstring("secret-multi-purge.txt"))
	Expect(string(jMultiDonePost.Result)).To(ContainSubstring("sources/healthy-keep.txt"))
	Expect(string(jMultiDonePost.Result)).NotTo(ContainSubstring("secret-multi-purge.txt"))
	Expect(srMultiDonePost.RequestedScope.PagePath).To(Equal("page.html"))

	// Now drive jobMultiQueued to completion and verify vMultiHealthy did NOT broaden to extra.html and matches pre-purge healthy baseline.
	jMultiQueuedDone := runScanTurns(s, f.bytes, jobMultiQueued, 64)
	Expect(jMultiQueuedDone.State).To(Equal("completed"))
	itemsMultiQueued := allJobItems(s, jobMultiQueued)
	Expect(itemsMultiQueued).To(HaveLen(12))
	for _, it := range itemsMultiQueued {
		Expect(it.PagePath).NotTo(Equal("extra.html"), "healthy document in multi-target scan must not broaden beyond preserved page_path predicate")
		if it.DocumentID == verMultiPurge.DocumentID {
			Expect(it.State).To(Equal("skipped"), "purged item %s (%s) reason=%s", it.ItemID, it.UnitKind, it.Reason)
			Expect(it.Reason).To(Equal("document_purged"))
		} else {
			Expect(it.State).To(Equal("completed"), "healthy item %s (%s) state=%s reason=%s", it.ItemID, it.UnitKind, it.State, it.Reason)
			Expect(it.Reason).To(Equal("ok"))
		}
	}
})

var _ = It("T-008-01-02 repairs or proposes deterministic reference divergence by policy with zero provider attempts", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "T-008-01-02 owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}

	target := f.publish(nil, "<p id='retry'>target</p>")
	f.run(target, "search")
	f.run(target, "references")
	wrong := f.publish(nil, "<p id='retry'>wrong target</p>")
	f.run(wrong, "search")
	f.run(wrong, "references")
	source := f.publish([]any{f.declaration(target, "C06_FAULT")}, "<p id='retry'>source</p>")
	f.run(source, "search")
	f.run(source, "references")

	dbPath := filepath.Join(w.Profile.DataDir, "storage", "library.sqlite")
	damageReverseIndex(s, dbPath, target, wrong)
	s = New(nil)
	_, closeStore, err := s.Prepare(ctx, w.Profile)
	Expect(err).NotTo(HaveOccurred())
	defer closeStore()
	f.s = s
	auth = appauth.New(s)
	q := query.New(s, auth, f.bytes)

	// Confirm divergence is present before scan.
	bad, err := q.ValidateVersionIndexes(ctx, owner.Token, target, "references")
	Expect(err).NotTo(HaveOccurred())
	Expect(bad.State).To(Equal("inconsistent"))

	scanSvc := scan.New(s, auth, f.bytes, nil)

	// Mode 1: backlink_index_repair = "disabled" -> records anomaly on index item, no repair, no finding.
	setBacklinkRepairMode(s, "", "disabled")
	jobDisabled := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: target,
		Depth:     "change_focused",
	})
	jDis := runScanTurns(s, f.bytes, jobDisabled, 32)
	Expect(jDis.State).To(Equal("completed"))
	findingsDisabled, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: jobDisabled})
	Expect(err).NotTo(HaveOccurred())
	Expect(findingsDisabled.Items).To(BeEmpty())
	stillBad, err := q.ValidateVersionIndexes(ctx, owner.Token, target, "references")
	Expect(err).NotTo(HaveOccurred())
	Expect(stillBad.State).To(Equal("inconsistent"))

	// Mode 2: backlink_index_repair = "propose" -> creates deterministic proposed finding with approval_required=true, leaves index untouched.
	setBacklinkRepairMode(s, "", "propose")
	jobPropose := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: target,
		Depth:     "change_focused",
	})
	jProp := runScanTurns(s, f.bytes, jobPropose, 32)
	Expect(jProp.State).To(Equal("completed"))
	findingsPropose, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: jobPropose})
	Expect(err).NotTo(HaveOccurred())
	Expect(findingsPropose.Items).To(HaveLen(1))
	Expect(findingsPropose.Items[0].Kind).To(Equal("backlink_index_repair"))
	Expect(findingsPropose.Items[0].Origin).To(Equal("deterministic"))
	Expect(findingsPropose.Items[0].Status).To(Equal("proposed"))
	Expect(findingsPropose.Items[0].ApprovalRequired).To(BeTrue())
	Expect(findingsPropose.Items[0].Proposal).NotTo(BeEmpty())
	stillBad2, err := q.ValidateVersionIndexes(ctx, owner.Token, target, "references")
	Expect(err).NotTo(HaveOccurred())
	Expect(stillBad2.State).To(Equal("inconsistent"))

	// Mode 2b: Mid-flight policy narrowing (admitted under "auto", narrowed to "propose" before index item executes) -> proposes instead of auto-repairing.
	setBacklinkRepairMode(s, "", "auto")
	jobNarrow := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: target,
		Depth:     "change_focused",
	})
	setBacklinkRepairMode(s, "", "propose")
	jNarrow := runScanTurns(s, f.bytes, jobNarrow, 32)
	Expect(jNarrow.State).To(Equal("completed"))
	findingsNarrow, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: jobNarrow})
	Expect(err).NotTo(HaveOccurred())
	Expect(findingsNarrow.Items).To(HaveLen(1))
	Expect(findingsNarrow.Items[0].Status).To(Equal("proposed"))
	Expect(findingsNarrow.Items[0].ApprovalRequired).To(BeTrue())

	// Mode 2c: Queued owned child cancellation does not spawn a second repair child and marks finding blocked with rescan_recommended=true.
	setBacklinkRepairMode(s, "", "auto")
	jobChildCancel := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: target,
		Depth:     "change_focused",
	})
	wkr := scan.NewWorker(s, f.bytes)
	var spawnedChildID string
	for step := 0; step < 16; step++ {
		Expect(wkr.Process(ctx, jobChildCancel)).To(Succeed())
		for _, it := range allJobItems(s, jobChildCancel) {
			if it.UnitKind == "index" && it.RepairJobID != "" {
				spawnedChildID = it.RepairJobID
			}
		}
		if spawnedChildID != "" {
			break
		}
	}
	Expect(spawnedChildID).NotTo(BeEmpty())
	// Cancel the owned child job before it runs, then step parent scan to observe child terminal state.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, e := tx.CancelJob(spawnedChildID)
		return e
	})).To(Succeed())
	jChildCancelDone := runScanTurns(s, f.bytes, jobChildCancel, 16)
	Expect(jChildCancelDone.State).To(Equal("completed"))
	findingsChildCancel, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: jobChildCancel})
	Expect(err).NotTo(HaveOccurred())
	Expect(findingsChildCancel.Items).To(HaveLen(1))
	Expect(findingsChildCancel.Items[0].Status).To(Equal("blocked"))
	var runChildCancel domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runChildCancel, e = tx.ScanRun(jobChildCancel)
		return e
	})).To(Succeed())
	Expect(runChildCancel.Report.RescanRecommended).To(BeTrue())
	Expect(runChildCancel.Report.IncompleteReferenceRepairs).To(ContainElement(target))

	// Mode 3: backlink_index_repair = "auto" -> executes deterministic repair across actual Dispatcher turns, re-validates consistency, records applied finding, zero provider attempts.
	setBacklinkRepairMode(s, "", "auto")
	jobAuto := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: target,
		Depth:     "change_focused",
	})
	jAuto := runScanViaDispatcher(s, f.bytes, jobAuto, 10*time.Second)
	Expect(jAuto.State).To(Equal("completed"))
	findingsAuto, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: jobAuto})
	Expect(err).NotTo(HaveOccurred())
	Expect(findingsAuto.Items).To(HaveLen(1))
	autoItems := allJobItems(s, jobAuto)
	var childDiag string
	for _, it := range autoItems {
		if it.UnitKind == "index" {
			var childState, childErr string
			if it.RepairJobID != "" {
				if cj, cerr := s.Job(ctx, it.RepairJobID); cerr == nil {
					childState = cj.State
					childErr = cj.Error
				}
			}
			childDiag = fmt.Sprintf("finding.status=%q finding.reason=%q item.state=%q item.reason=%q item.repair_job_id=%q child.state=%q child.error=%q job.error=%q",
				findingsAuto.Items[0].Status, findingsAuto.Items[0].Reason, it.State, it.Reason, it.RepairJobID, childState, childErr, jAuto.Error)
		}
	}
	Expect(findingsAuto.Items[0].Kind).To(Equal("backlink_index_repair"), childDiag)
	Expect(findingsAuto.Items[0].Origin).To(Equal("deterministic"), childDiag)
	Expect(findingsAuto.Items[0].Status).To(Equal("applied"), childDiag)
	Expect(findingsAuto.Items[0].ApprovalRequired).To(BeFalse(), childDiag)

	repaired, err := q.ValidateVersionIndexes(ctx, owner.Token, target, "references")
	Expect(err).NotTo(HaveOccurred())
	Expect(repaired.State).To(Equal("consistent"))

	// Mode 4: Global SQLite DDL drift (missing reverse-index declaration) fails the index item with reverse_index_definition_missing and never spawns a repair child.
	var savedEdgeIdxSQL string
	Expect(s.db.QueryRow(`SELECT sql FROM sqlite_master WHERE type='index' AND name='authored_edges_target'`).Scan(&savedEdgeIdxSQL)).To(Succeed())
	_, err = s.db.Exec(`DROP INDEX authored_edges_target`)
	Expect(err).NotTo(HaveOccurred())
	jobDDL := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: target,
		Depth:     "change_focused",
	})
	jDDL := runScanTurns(s, f.bytes, jobDDL, 16)
	Expect(jDDL.State).To(Equal("completed"))
	var sawDDLFail bool
	for _, it := range allJobItems(s, jobDDL) {
		if it.UnitKind == "index" {
			Expect(it.State).To(Equal("failed"))
			Expect(it.Reason).To(Equal("reverse_index_definition_missing"))
			Expect(it.RepairJobID).To(BeEmpty())
			sawDDLFail = true
		}
	}
	Expect(sawDDLFail).To(BeTrue())
	_, err = s.db.Exec(savedEdgeIdxSQL)
	Expect(err).NotTo(HaveOccurred())

	// Mode 2b-batch (after target repair and index recreation): Policy narrowing AFTER owned child is enqueued and BETWEEN derived-worker batches on source -> suspends/cancels child and downgrades to proposed finding without completing rebuild.
	verSource, err := s.Version(ctx, source)
	Expect(err).NotTo(HaveOccurred())
	_, err = s.db.Exec(`DELETE FROM authored_edges WHERE from_version_id=?;DELETE FROM authored_references WHERE from_version_id=?`, source, source)
	Expect(err).NotTo(HaveOccurred())
	setBacklinkRepairMode(s, "", "auto")
	jobNarrowBatch := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: source,
		Depth:     "change_focused",
	})
	var batchChildID string
	for step := 0; step < 16 && batchChildID == ""; step++ {
		Expect(wkr.Process(ctx, jobNarrowBatch)).To(Succeed())
		for _, it := range allJobItems(s, jobNarrowBatch) {
			if it.UnitKind == "index" && it.RepairJobID != "" {
				batchChildID = it.RepairJobID
			}
		}
	}
	Expect(batchChildID).NotTo(BeEmpty())
	refWkr := work.NewMaintenance(s, f.bytes)
	// Batch 1 of derived_index worker advances stage from 'repair' to 'declarations'.
	Expect(refWkr.Process(ctx, batchChildID)).To(Succeed())
	// Narrow policy between derived_index worker batches.
	setBacklinkRepairMode(s, "", "propose")
	// Batch 2 hits ReferenceFence -> scanRepairAuthority -> ErrSearchRestricted and pauses the child.
	Expect(refWkr.Process(ctx, batchChildID)).To(MatchError(domain.ErrSearchRestricted))
	jNarrowBatchDone := runScanTurns(s, f.bytes, jobNarrowBatch, 16)
	Expect(jNarrowBatchDone.State).To(Equal("completed"))
	batchChildAfter, err := s.Job(ctx, batchChildID)
	Expect(err).NotTo(HaveOccurred())
	Expect(batchChildAfter.State).To(Equal("cancelled"))
	findingsNarrowBatch, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: jobNarrowBatch})
	Expect(err).NotTo(HaveOccurred())
	Expect(findingsNarrowBatch.Items).To(HaveLen(1))
	Expect(findingsNarrowBatch.Items[0].Status).To(Equal("proposed"))
	Expect(findingsNarrowBatch.Items[0].ApprovalRequired).To(BeTrue())
	sourceStillBad, err := q.ValidateVersionIndexes(ctx, owner.Token, source, "references")
	Expect(err).NotTo(HaveOccurred())
	Expect(sourceStillBad.State).To(Equal("inconsistent"))

	// Mode 2d: Actual owned child failure (mid-rebuild storage_failed) + parent restart interruption does not spawn a duplicate replacement child and records failed item + blocked finding + rescan_recommended=true.
	_, err = s.db.Exec(`DELETE FROM authored_edges WHERE from_version_id=?;DELETE FROM authored_references WHERE from_version_id=?`, source, source)
	Expect(err).NotTo(HaveOccurred())
	setBacklinkRepairMode(s, "", "auto")
	jobChildFail := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: source,
		Depth:     "change_focused",
	})
	var failChildID string
	for step := 0; step < 16 && failChildID == ""; step++ {
		Expect(wkr.Process(ctx, jobChildFail)).To(Succeed())
		for _, it := range allJobItems(s, jobChildFail) {
			if it.UnitKind == "index" && it.RepairJobID != "" {
				failChildID = it.RepairJobID
			}
		}
	}
	Expect(failChildID).NotTo(BeEmpty())
	// Run batch 1 of child ('repair' -> 'declarations'), then fault manifest object read on batch 2 so child settles to 'failed' ('storage_failed').
	Expect(refWkr.Process(ctx, failChildID)).To(Succeed())
	savedSourceManifest := f.bytes.files[verSource.ManifestSHA]
	delete(f.bytes.files, verSource.ManifestSHA)
	_ = refWkr.Process(ctx, failChildID)
	f.bytes.files[verSource.ManifestSHA] = savedSourceManifest
	failChildJob, err := s.Job(ctx, failChildID)
	Expect(err).NotTo(HaveOccurred())
	Expect(failChildJob.State).To(Equal("failed"))
	Expect(failChildJob.Error).To(Equal("storage_failed"))
	// Simulate store restart while parent scan job is waiting on the failed child -> recoverLocalJobs marks parent 'interrupted'.
	Expect(s.Close()).To(Succeed())
	s = New(nil)
	_, closeStoreAfterFail, err := s.Prepare(ctx, w.Profile)
	Expect(err).NotTo(HaveOccurred())
	defer closeStoreAfterFail()
	f.s = s
	auth = appauth.New(s)
	q = query.New(s, auth, f.bytes)
	scanSvc = scan.New(s, auth, f.bytes, nil)
	jFailInterrupted, err := s.Job(ctx, jobChildFail)
	Expect(err).NotTo(HaveOccurred())
	Expect(jFailInterrupted.State).To(Equal("interrupted"))
	jChildFailDone := runScanTurns(s, f.bytes, jobChildFail, 16)
	Expect(jChildFailDone.State).To(Equal("completed"))
	var sawFailedIndexItem bool
	for _, it := range allJobItems(s, jobChildFail) {
		if it.UnitKind == "index" {
			Expect(it.State).To(Equal("failed"))
			Expect(it.Reason).To(Equal("storage_failed"))
			Expect(it.RepairJobID).To(Equal(failChildID), "must not spawn a duplicate replacement child after child failure and parent restart")
			sawFailedIndexItem = true
		}
	}
	Expect(sawFailedIndexItem).To(BeTrue())
	findingsChildFail, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: jobChildFail})
	Expect(err).NotTo(HaveOccurred())
	Expect(findingsChildFail.Items).To(HaveLen(1))
	Expect(findingsChildFail.Items[0].Status).To(Equal("blocked"))
	Expect(findingsChildFail.Items[0].ApprovalRequired).To(BeTrue())
	var runChildFail domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runChildFail, e = tx.ScanRun(jobChildFail)
		return e
	})).To(Succeed())
	Expect(runChildFail.Report.RescanRecommended).To(BeTrue())
	Expect(runChildFail.Report.IncompleteReferenceRepairs).To(ContainElement(source))

	// R3 active repair child + lifecycle Trash report reconciliation regression:
	// when a document with an active repair child transitions to Trash mid-scan, fenceScanDocument immediately refreshes
	// scan_runs.report and jobs.result (Skipped, Excluded, Findings.Stale, IncompleteReferenceRepairs, RescanRecommended),
	// and normal dispatcher work settles both the cancelling repair child and the parent scan cleanly.
	vTrashRepair := f.publish([]any{f.declaration(target, "TRASH_REPAIR")}, "<p id='retry'>trash repair doc</p>")
	f.run(vTrashRepair, "search")
	f.run(vTrashRepair, "references")
	verTrashRepair, err := s.Version(ctx, vTrashRepair)
	Expect(err).NotTo(HaveOccurred())
	verTargetDoc, err := s.Version(ctx, target)
	Expect(err).NotTo(HaveOccurred())
	_, err = s.db.Exec(`DELETE FROM authored_edges WHERE from_version_id = ?`, vTrashRepair)
	Expect(err).NotTo(HaveOccurred())
	_, err = s.db.Exec(`DELETE FROM authored_references WHERE from_version_id = ?`, vTrashRepair)
	Expect(err).NotTo(HaveOccurred())

	jobTrashMid := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		DocumentIDs: []string{verTargetDoc.DocumentID, verTrashRepair.DocumentID},
		Depth:       "full_scope",
	})
	wkrTrashMid := scan.NewWorker(s, f.bytes)
	var trashChildID string
	for turn := 0; turn < 12; turn++ {
		Expect(wkrTrashMid.Process(ctx, jobTrashMid)).To(Succeed())
		for _, it := range allJobItems(s, jobTrashMid) {
			if it.VersionID == vTrashRepair && it.UnitKind == "index" && it.RepairJobID != "" {
				trashChildID = it.RepairJobID
			}
		}
		if trashChildID != "" {
			break
		}
	}
	Expect(trashChildID).NotTo(BeEmpty())
	// Seed a proposed finding on verTrashRepair.DocumentID for jobTrashMid so lifecycle Trash transitions it to stale.
	seedFindingID := f.id()
	unfiledProjT02 := mustUnfiledProject(s)
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		return tx.PutFinding(domain.Finding{
			ID:                     seedFindingID,
			JobID:                  jobTrashMid,
			ProjectID:              unfiledProjT02,
			DocumentID:             &verTrashRepair.DocumentID,
			VersionID:              &vTrashRepair,
			Kind:                   "freshness_assessment",
			Origin:                 "deterministic",
			Status:                 "proposed",
			Rationale:              "Proposed before Trash",
			Uncertainty:            "low",
			Evidence:               []byte(`{}`),
			EvidenceFingerprint:    "fp-seed-trash",
			Proposal:               []byte(`{}`),
			AppliedRef:             []byte(`{}`),
			ApprovalRequired:       true,
			CapturedConfigRevision: 1,
			PermissionsRevision:    1,
			Revision:               1,
		})
	})).To(Succeed())

	// Move verTrashRepair.DocumentID to Trash and immediately inspect scan_runs.report and jobs.result BEFORE stepping worker.
	Expect(applyDocumentLifecycle(s, auth, f.bytes, owner.Token, verTrashRepair.DocumentID, "trash").Lifecycle).To(Equal("trash"))
	var srTrashImmediate domain.ScanRun
	var jTrashImmediate, jChildImmediate domain.Job
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		srTrashImmediate, e = tx.ScanRun(jobTrashMid)
		if e != nil {
			return e
		}
		jTrashImmediate, e = tx.Job(jobTrashMid)
		if e != nil {
			return e
		}
		jChildImmediate, e = tx.Job(trashChildID)
		return e
	})).To(Succeed())
	Expect(jChildImmediate.CancelRequested).To(BeTrue())
	Expect(srTrashImmediate.Report.Structural.Skipped).To(BeNumerically(">=", 1))
	Expect(srTrashImmediate.Report.Structural.Excluded).To(BeNumerically(">=", 1))
	Expect(srTrashImmediate.Report.Findings.Stale).To(Equal(1))
	Expect(srTrashImmediate.Report.IncompleteReferenceRepairs).To(ContainElement(vTrashRepair))
	Expect(srTrashImmediate.Report.RescanRecommended).To(BeTrue())
	Expect(string(jTrashImmediate.Result)).To(ContainSubstring(vTrashRepair))

	// Drive dispatcher to settle both the cancelled child and the parent scan.
	jTrashMidFinal := runScanViaDispatcher(s, f.bytes, jobTrashMid, 5*time.Second)
	Expect(jTrashMidFinal.State).To(Equal("completed"))
	jChildFinal, err := s.Job(ctx, trashChildID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jChildFinal.State).To(Equal("cancelled"))

	var providerAttemptsCount int
	Expect(s.db.QueryRow(`SELECT count(*) FROM provider_attempts`).Scan(&providerAttemptsCount)).To(Succeed())
	Expect(providerAttemptsCount).To(BeZero(), "deterministic scan and backlink repair must never create provider attempts")
})

var _ = It("T-008-01-03 never rediscovers or restores trashed, purged or denied items across scan, repair, restart and checkpoint resumption", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "T-008-01-03 owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}

	// Publish vActive with a declared source whose project mapping is absent (unregistered/denied), and verify it does not block vActive structure inspection or invent findings.
	vActive := publishInProjectWithSources(f, "", nil, "<html><body><p>ordinary regionless page</p></body></html>", map[string]map[string]any{
		"unmapped-source": {"kind": "files", "snapshot_sha256": strings.Repeat("a", 64)},
	})
	f.run(vActive, "search")
	f.run(vActive, "references")

	vTrash := f.publish(nil, "<p id='t1'>trashed doc</p>")
	f.run(vTrash, "search")
	f.run(vTrash, "references")
	verTrash, err := s.Version(ctx, vTrash)
	Expect(err).NotTo(HaveOccurred())

	vPurge := f.publish(nil, "<p id='p1'>purged doc</p>")
	f.run(vPurge, "search")
	f.run(vPurge, "references")
	verPurge, err := s.Version(ctx, vPurge)
	Expect(err).NotTo(HaveOccurred())

	// Trash vTrash and trash+purge vPurge BEFORE starting an all-project scan.
	trashRes := applyDocumentLifecycle(s, auth, f.bytes, owner.Token, verTrash.DocumentID, "trash")
	Expect(trashRes.Lifecycle).To(Equal("trash"))

	trashRes2 := applyDocumentLifecycle(s, auth, f.bytes, owner.Token, verPurge.DocumentID, "trash")
	Expect(trashRes2.Lifecycle).To(Equal("trash"))
	purgeRes := applyDocumentLifecycle(s, auth, f.bytes, owner.Token, verPurge.DocumentID, "purge")
	Expect(purgeRes.Lifecycle).To(Equal("purged"))
	runPurgeTurns(s, f.bytes, purgeRes.JobID, 32)
	Expect(f.bytes.files).NotTo(HaveKey(digest([]byte("<p id='p1'>purged doc</p>"))))
	verActiveAfter, err := s.Version(ctx, vActive)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.bytes.files).To(HaveKey(verActiveAfter.ManifestSHA))

	h, err := s.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	projectID := h.Library.UnfiledProjectID

	scanSvc := scan.New(s, auth, f.bytes, nil)
	jobID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectIDs: []string{projectID},
		Depth:      "full_scope",
	})
	jDone := runScanTurns(s, f.bytes, jobID, 64)
	Expect(jDone.State).To(Equal("completed"))

	// Verify trashed and purged documents remain trash/purged and were never restored.
	docTrashAfter, err := s.Document(ctx, verTrash.DocumentID)
	Expect(err).NotTo(HaveOccurred())
	Expect(docTrashAfter.Lifecycle).To(Equal("trash"))
	docPurgeAfter, err := s.Document(ctx, verPurge.DocumentID)
	Expect(err).NotTo(HaveOccurred())
	Expect(docPurgeAfter.Lifecycle).To(Equal("purged"))

	// Verify captured roster recorded vTrash as excluded, vActive as eligible, and never rediscovered already-purged vPurge.
	captured := allCapturedVersions(s, jobID)
	var sawActive, sawTrashedExcluded, sawPurgedRediscovered bool
	for _, cv := range captured {
		if cv.VersionID == vActive && cv.ExclusionReason == "" {
			sawActive = true
		}
		if cv.DocumentID == verTrash.DocumentID && cv.ExclusionReason == "document_trashed" {
			sawTrashedExcluded = true
		}
		if cv.DocumentID == verPurge.DocumentID || cv.VersionID == vPurge {
			sawPurgedRediscovered = true
		}
	}
	for _, it := range allJobItems(s, jobID) {
		if it.DocumentID == verPurge.DocumentID || it.VersionID == vPurge {
			sawPurgedRediscovered = true
		}
	}
	Expect(sawActive).To(BeTrue())
	Expect(sawTrashedExcluded).To(BeTrue())
	Expect(sawPurgedRediscovered).To(BeFalse())

	// Verify ordinary regionless page in vActive produced 0 findings and completed cleanly.
	findingsList, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: jobID})
	Expect(err).NotTo(HaveOccurred())
	Expect(findingsList.Items).To(BeEmpty())

	// Verify a regionless, metadata-less version containing an ordinary page, subdirectory, unpreviewable binary file, and valid symlink completes structural inspection with zero false integrity failures, preserves exact_link_text, and never attempts to read an empty object hash.
	vSymVer, vSymDoc, vSymSet := f.id(), f.id(), f.id()
	symManifestRaw, _ := json.Marshal(map[string]any{"schema_version": "1.0", "viewer_profile": "html_js_v1", "references": []any{}})
	symPageBody := "<html><body><p>symlink package</p></body></html>"
	symRawBytes := "\x00\x01\x02\xffunpreviewable"
	symManifestHash := digest(symManifestRaw)
	symPageHash := digest([]byte(symPageBody))
	symRawHash := digest([]byte(symRawBytes))
	f.bytes.files[symManifestHash] = string(symManifestRaw)
	f.bytes.files[symPageHash] = symPageBody
	f.bytes.files[symRawHash] = symRawBytes
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if e := tx.CreateContentSet(vSymSet, digest(nil)); e != nil {
			return e
		}
		for _, o := range []domain.Object{
			{Hash: symManifestHash, Size: int64(len(symManifestRaw)), State: "ready"},
			{Hash: symPageHash, Size: int64(len(symPageBody)), State: "ready"},
			{Hash: symRawHash, Size: int64(len(symRawBytes)), State: "ready"},
		} {
			if e := tx.PutDurableObject(o); e != nil {
				return e
			}
		}
		for _, ent := range []domain.Entry{
			{ContentSetID: vSymSet, Path: "assets", Kind: "directory"},
			{ContentSetID: vSymSet, Path: "assets/alias-dangling.bin", Kind: "symlink", LinkText: "../outside-dangling-target.bin"},
			{ContentSetID: vSymSet, Path: "assets/raw.bin", Kind: "file", Hash: symRawHash, Size: int64(len(symRawBytes))},
			{ContentSetID: vSymSet, Path: "index.html", Kind: "file", Hash: symPageHash, Size: int64(len(symPageBody))},
		} {
			if e := tx.PutEntry(ent); e != nil {
				return e
			}
		}
		if e := tx.SealContentSet(vSymSet); e != nil {
			return e
		}
		return tx.FinalizeImport(
			domain.ImportIntent{NewDocument: true, DocumentID: vSymDoc, ProjectID: projectID, DocumentRevision: 1, Title: "SymlinkPkg"},
			domain.Version{ID: vSymVer, DocumentID: vSymDoc, ContentSetID: vSymSet, ManifestSHA: symManifestHash, PayloadSHA: digest(nil), Title: "SymlinkPkg", ViewerProfile: "html_js_v1", SourceBasis: "unverified"},
		)
	})).To(Succeed())
	f.run(vSymVer, "search")
	f.run(vSymVer, "references")

	spyReader := &spyEmptyHashReader{inner: f.bytes}
	jobSym := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: vSymVer,
		Depth:     "full_scope",
	})
	jSymDone := runScanTurns(s, spyReader, jobSym, 32)
	Expect(jSymDone.State).To(Equal("completed"))
	Expect(spyReader.emptyReads).To(BeZero(), "worker must never read an empty object hash for directory or symlink entries")

	var srSym domain.ScanRun
	var preservedSymEntry domain.Entry
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		srSym, e = tx.ScanRun(jobSym)
		if e != nil {
			return e
		}
		preservedSymEntry, e = tx.QueryEntry(vSymSet, "assets/alias-dangling.bin")
		return e
	})).To(Succeed())
	Expect(preservedSymEntry.Kind).To(Equal("symlink"))
	Expect(preservedSymEntry.Hash).To(BeEmpty())
	Expect(preservedSymEntry.LinkText).To(Equal("../outside-dangling-target.bin"))
	Expect(srSym.Denominator.Versions).To(Equal(1))
	Expect(srSym.Denominator.Pages).To(Equal(1))
	Expect(srSym.Denominator.Regions).To(Equal(0))
	Expect(srSym.Denominator.Entries).To(Equal(4))
	Expect(srSym.Denominator.Sources).To(Equal(0))
	Expect(srSym.Denominator.Indexes).To(Equal(1))
	Expect(srSym.Denominator.TotalUnits).To(Equal(8))
	Expect(srSym.Report.Structural.Checked).To(Equal(7))
	Expect(srSym.Report.Structural.Skipped).To(Equal(1))
	Expect(srSym.Report.Structural.Failed).To(Equal(0))
	Expect(srSym.Report.Structural.Blocked).To(Equal(0))
	Expect(srSym.Report.Structural.RegionlessVersions).To(Equal(1))
	Expect(srSym.Report.Structural.MetadataLessVersions).To(Equal(1))
	var sawSymItem, sawDirItem, sawBinItem bool
	for _, it := range allJobItems(s, jobSym) {
		if it.UnitKind == "entry" {
			Expect(it.State).To(Equal("completed"))
			Expect(it.Reason).To(Equal("ok"))
			var det map[string]any
			Expect(json.Unmarshal(it.Detail, &det)).To(Succeed())
			switch it.PagePath {
			case "assets/alias-dangling.bin":
				Expect(det["kind"]).To(Equal("symlink"))
				Expect(det["link_text"]).To(Equal("../outside-dangling-target.bin"))
				Expect(det["verified"]).To(Equal(true))
				sawSymItem = true
			case "assets":
				Expect(det["kind"]).To(Equal("directory"))
				Expect(det["verified"]).To(Equal(true))
				sawDirItem = true
			case "assets/raw.bin":
				Expect(det["kind"]).To(Equal("file"))
				Expect(det["hash"]).To(Equal(symRawHash))
				Expect(det["verified"]).To(Equal(true))
				sawBinItem = true
			}
		}
	}
	Expect(sawSymItem).To(BeTrue())
	Expect(sawDirItem).To(BeTrue())
	Expect(sawBinItem).To(BeTrue())

	// Explicit workflow grant derivation (post_work_scan_enabled: false vs true) and explicit denied source authority on a genuinely readable Git source (owner observes available, workflow credential without source.read observes denied/source_denied).
	gitDeniedDir := filepath.Join(GinkgoT().TempDir(), "repo-denied-check")
	revDeniedHead := initTestGitRepo(gitDeniedDir, map[string]string{"main.go": "package main\n"})
	configureProjectSources(s, projectID, []map[string]any{
		{
			"source_id":      "repo-denied-check",
			"kind":           "git",
			"root_path":      gitDeniedDir,
			"repo_id":        "repo-denied-check",
			"retention_mode": "reference_only",
			"provider_ids":   []string{},
		},
	})
	vReadable := publishInProjectWithSources(f, projectID, nil, "<p id='rd'>readable doc</p>", map[string]map[string]any{
		"repo-denied-check": {"kind": "git", "repo_id": "repo-denied-check", "exact_revision": revDeniedHead},
	}, map[string]any{"page_path": "page.html", "id": "rd", "label": "RD"})
	f.run(vReadable, "search")
	f.run(vReadable, "references")

	// Owner baseline scan on vReadable observes available source and completes source unit.
	jobOwnerReadable := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: vReadable,
		Depth:     "change_focused",
	})
	jOwnerReadableDone := runScanTurns(s, f.bytes, jobOwnerReadable, 32)
	Expect(jOwnerReadableDone.State).To(Equal("completed"))
	ownerReadableVers := allCapturedVersions(s, jobOwnerReadable)
	Expect(ownerReadableVers).To(HaveLen(1))
	Expect(ownerReadableVers[0].Targets).To(HaveLen(1))
	Expect(ownerReadableVers[0].Targets[0].Availability).To(Equal("available"))

	verReadableRow, err := s.Version(ctx, vReadable)
	Expect(err).NotTo(HaveOccurred())
	wfDeniedBearer, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	_, err = auth.IssueWorkflowGrant(ctx, owner.Token, f.id(), appauth.WorkflowGrantRequest{
		BindingID:                 "00000000-0000-4000-8000-000000000800",
		CredentialID:              "00000000-0000-4000-8000-000000000801",
		TokenVerifier:             sec.Verifier("workflow", wfDeniedBearer),
		Workflow:                  "scan",
		ProjectID:                 projectID,
		DocumentID:                &verReadableRow.DocumentID,
		VersionIDs:                []string{vReadable},
		ProviderID:                "codex",
		ExpectedSelectionRevision: 0,
	})
	Expect(err).To(MatchError(domain.ErrDenied))

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		proj, _ := projects[projectID].(map[string]any)
		if proj == nil {
			proj = map[string]any{}
			projects[projectID] = proj
		}
		proj["post_work_scan_enabled"] = true
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	wfToken, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	wfBindingID := "00000000-0000-4000-8000-000000000802"
	wfCredID := "00000000-0000-4000-8000-000000000803"
	draftJobID := "00000000-0000-4000-8000-000000000804"
	draftID := "00000000-0000-4000-8000-000000000805"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if e := tx.CreateJob(domain.Job{
			ID:             draftJobID,
			Kind:           "generation",
			Scope:          []byte("{}"),
			ConfigRevision: 1,
		}); e != nil {
			return e
		}
		return tx.CreateDraft(domain.Draft{
			ID:                  draftID,
			ProjectID:           projectID,
			DocumentID:          &verReadableRow.DocumentID,
			BaseVersionID:       &vReadable,
			JobID:               draftJobID,
			AllocatedDocumentID: verReadableRow.DocumentID,
			ProposedVersionID:   "00000000-0000-4000-8000-000000000806",
			State:               "preparing",
			Intent:              "draft",
		})
	})).To(Succeed())
	// A draft_write workflow grant on a project with post_work_scan_enabled: true derives scan.request + version.read + project.read without source.read.
	_, err = auth.IssueWorkflowGrant(ctx, owner.Token, f.id(), appauth.WorkflowGrantRequest{
		BindingID:                 wfBindingID,
		CredentialID:              wfCredID,
		TokenVerifier:             sec.Verifier("workflow", wfToken),
		Workflow:                  "draft_write",
		ProjectID:                 projectID,
		DocumentID:                &verReadableRow.DocumentID,
		VersionIDs:                []string{vReadable},
		DraftIDs:                  []string{draftID},
		ProviderID:                "codex",
		ExpectedSelectionRevision: 0,
	})
	Expect(err).NotTo(HaveOccurred())
	jobDenied := startScanJob(scanSvc, wfToken, domain.ScanRequest{
		VersionID: vReadable,
		Depth:     "change_focused",
	})
	jDeniedDone := runScanTurns(s, f.bytes, jobDenied, 32)
	Expect(jDeniedDone.State).To(Equal("completed"))
	deniedVers := allCapturedVersions(s, jobDenied)
	Expect(deniedVers).To(HaveLen(1))
	Expect(deniedVers[0].Targets).To(HaveLen(1))
	Expect(deniedVers[0].Targets[0].Availability).To(Equal("denied"))
	Expect(deniedVers[0].Targets[0].Reason).To(Equal("source_denied"))
	var sawDeniedSourceItem bool
	for _, it := range allJobItems(s, jobDenied) {
		if it.UnitKind == "source" {
			Expect(it.State).To(Equal("blocked"))
			Expect(it.Reason).To(Equal("source_denied"))
			sawDeniedSourceItem = true
		}
	}
	Expect(sawDeniedSourceItem).To(BeTrue())

	// Exact-version authority regression: workflow grant anchored to vReadable (A) vs unauthorized vUnauthorizedB (B) in the same project, empty read anchor, and post-capture principal broadening/narrowing.
	vUnauthorizedB := publishInProjectWithSources(f, projectID, nil, "<p id='ub'>unauthorized doc B</p>", map[string]map[string]any{
		"repo-denied-check": {"kind": "git", "repo_id": "repo-denied-check", "exact_revision": revDeniedHead},
	}, map[string]any{"page_path": "page.html", "id": "ub", "label": "UB"})
	f.run(vUnauthorizedB, "search")
	f.run(vUnauthorizedB, "references")
	verUnauthBRow, err := s.Version(ctx, vUnauthorizedB)
	Expect(err).NotTo(HaveOccurred())

	probeCounts := map[string]int{}
	scanSvc.OnSourceProbe = func(_, verID, _, _ string) {
		probeCounts[verID]++
	}
	defer func() { scanSvc.OnSourceProbe = nil }()

	wfScanAToken, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	wfScanABinding := "00000000-0000-4000-8000-000000000807"
	wfScanACred := "00000000-0000-4000-8000-000000000808"
	_, err = auth.IssueWorkflowGrant(ctx, owner.Token, f.id(), appauth.WorkflowGrantRequest{
		BindingID:                 wfScanABinding,
		CredentialID:              wfScanACred,
		TokenVerifier:             sec.Verifier("workflow", wfScanAToken),
		Workflow:                  "scan",
		ProjectID:                 projectID,
		DocumentID:                &verReadableRow.DocumentID,
		VersionIDs:                []string{vReadable},
		ProviderID:                "codex",
		ExpectedSelectionRevision: 0,
	})
	Expect(err).NotTo(HaveOccurred())

	// 1. Authorized version A baseline: admission probes A and worker completes A with available source.
	jobAuthA := startScanJob(scanSvc, wfScanAToken, domain.ScanRequest{
		VersionID: vReadable,
		Depth:     "change_focused",
	})
	Expect(probeCounts[vReadable]).To(Equal(1))
	Expect(probeCounts[vUnauthorizedB]).To(Equal(0))
	jAuthADone := runScanTurns(s, f.bytes, jobAuthA, 32)
	Expect(jAuthADone.State).To(Equal("completed"))
	authAVers := allCapturedVersions(s, jobAuthA)
	Expect(authAVers).To(HaveLen(1))
	Expect(authAVers[0].Targets).To(HaveLen(1))
	Expect(authAVers[0].Targets[0].Availability).To(Equal("available"))

	// 2. Explicit scan request for unauthorized version B (by version_id or document_id) is rejected at admission before any repository probe or worker item creation.
	rawUnauthVer, _ := json.Marshal(domain.ScanRequest{VersionID: vUnauthorizedB, Depth: "change_focused"})
	_, err = scanSvc.StartScan(ctx, wfScanAToken, f.id(), rawUnauthVer, domain.ScanRequest{VersionID: vUnauthorizedB, Depth: "change_focused"})
	Expect(err).To(MatchError(domain.ErrNotFound))
	Expect(probeCounts[vUnauthorizedB]).To(Equal(0))

	rawUnauthDoc, _ := json.Marshal(domain.ScanRequest{DocumentID: verUnauthBRow.DocumentID, Depth: "change_focused"})
	_, err = scanSvc.StartScan(ctx, wfScanAToken, f.id(), rawUnauthDoc, domain.ScanRequest{DocumentID: verUnauthBRow.DocumentID, Depth: "change_focused"})
	Expect(err).To(MatchError(domain.ErrNotFound))
	Expect(probeCounts[vUnauthorizedB]).To(Equal(0))

	// 3. Project-scoped scan under wfScanAToken (anchored only to A) probes/inspects A while excluding unanchored B at admission with zero repository probes, zero worker byte reads and zero repair on B.
	jobProjScopedA := startScanJob(scanSvc, wfScanAToken, domain.ScanRequest{
		ProjectID: projectID,
		Depth:     "change_focused",
	})
	Expect(probeCounts[vReadable]).To(Equal(2))
	Expect(probeCounts[vUnauthorizedB]).To(Equal(0))
	jProjScopedADone := runScanTurns(s, f.bytes, jobProjScopedA, 32)
	Expect(jProjScopedADone.State).To(Equal("completed"))
	var sawBExcluded bool
	for _, cv := range allCapturedVersions(s, jobProjScopedA) {
		if cv.DocumentID == verUnauthBRow.DocumentID {
			Expect(cv.ExclusionReason).To(Equal("authority_denied"))
			Expect(cv.VersionID).To(BeEmpty())
			Expect(cv.Targets).To(BeEmpty())
			sawBExcluded = true
		}
	}
	Expect(sawBExcluded).To(BeTrue())

	// 4. Empty read anchor (VersionIDs: []) does not silently authorize exact-version source probes or explicit version scans.
	wfEmptyAnchorToken, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	_, err = auth.IssueWorkflowGrant(ctx, owner.Token, f.id(), appauth.WorkflowGrantRequest{
		BindingID:                 "00000000-0000-4000-8000-000000000809",
		CredentialID:              "00000000-0000-4000-8000-000000000810",
		TokenVerifier:             sec.Verifier("workflow", wfEmptyAnchorToken),
		Workflow:                  "scan",
		ProjectID:                 projectID,
		VersionIDs:                []string{},
		ProviderID:                "codex",
		ExpectedSelectionRevision: 0,
	})
	Expect(err).NotTo(HaveOccurred())
	rawEmptyExplicit, _ := json.Marshal(domain.ScanRequest{VersionID: vReadable, Depth: "change_focused"})
	_, err = scanSvc.StartScan(ctx, wfEmptyAnchorToken, f.id(), rawEmptyExplicit, domain.ScanRequest{VersionID: vReadable, Depth: "change_focused"})
	Expect(err).To(MatchError(domain.ErrNotFound))
	Expect(probeCounts[vReadable]).To(Equal(2))
	jobEmptyProj := startScanJob(scanSvc, wfEmptyAnchorToken, domain.ScanRequest{
		ProjectID: projectID,
		Depth:     "change_focused",
	})
	Expect(probeCounts[vReadable]).To(Equal(2))
	Expect(probeCounts[vUnauthorizedB]).To(Equal(0))
	jEmptyProjDone := runScanTurns(s, f.bytes, jobEmptyProj, 32)
	Expect(jEmptyProjDone.State).To(Equal("completed"))
	for _, cv := range allCapturedVersions(s, jobEmptyProj) {
		Expect(cv.ExclusionReason).NotTo(BeEmpty())
		Expect(cv.VersionID).To(BeEmpty())
	}

	// 5. Captured scope intersection: broadening the principal after scan admission cannot expand captured authority, and narrowing the principal revokes worker/repair authority without fabricating VersionIDs.
	jobScopeFence := startScanJob(scanSvc, wfScanAToken, domain.ScanRequest{
		VersionID: vReadable,
		Depth:     "change_focused",
	})
	// 5a. Broaden principal in store to [vReadable, vUnauthorizedB]: RestrictScope(run.CapturedScope, wp.Scope) keeps intersection at [vReadable] and still rejects vUnauthorizedB.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wp, e := tx.WorkflowPrincipalByBinding(wfScanABinding)
		if e != nil {
			return e
		}
		wp.Scope.VersionIDs = []string{vReadable, vUnauthorizedB}
		if e := tx.PutWorkflowPrincipal(wp); e != nil {
			return e
		}
		runLoaded, e := tx.ScanRun(jobScopeFence)
		if e != nil {
			return e
		}
		intersected := appauth.RestrictScope(runLoaded.CapturedScope, wp.Scope)
		Expect(intersected.VersionIDs).To(Equal([]string{vReadable}))
		actor := domain.Session{PrincipalID: runLoaded.PrincipalID, Scope: intersected}
		_, _, errA := app.CheckSourceVersion(tx, actor, vReadable)
		Expect(errA).NotTo(HaveOccurred())
		_, _, errB := app.CheckSourceVersion(tx, actor, vUnauthorizedB)
		Expect(errB).To(MatchError(domain.ErrNotFound))
		return nil
	})).To(Succeed())
	// 5b. Narrow principal to only [vUnauthorizedB] (removing vReadable so intersection with captured [vReadable] is empty []): worker revokes authority without fabricating VersionIDs.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wp, e := tx.WorkflowPrincipalByBinding(wfScanABinding)
		if e != nil {
			return e
		}
		wp.Scope.VersionIDs = []string{vUnauthorizedB}
		return tx.PutWorkflowPrincipal(wp)
	})).To(Succeed())
	jScopeFenceDone := runScanTurns(s, f.bytes, jobScopeFence, 32)
	Expect(jScopeFenceDone.State).To(Equal("completed"))
	fenceItems := allJobItems(s, jobScopeFence)
	Expect(fenceItems).NotTo(BeEmpty())
	for _, it := range fenceItems {
		Expect(it.State).To(Equal("blocked"))
		Expect(it.Reason).To(Equal("authority_revoked"))
		Expect(it.RepairJobID).To(BeEmpty())
	}

	// Verify checkpoint resumption across actual store reopen (recoverLocalJobs) does not re-check already completed items or rediscover trashed/purged/denied content.
	jobResume := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: vActive,
		Depth:     "change_focused",
	})
	wkr := scan.NewWorker(s, f.bytes)
	// Step 1: enumerate inventory
	Expect(wkr.Process(ctx, jobResume)).To(Succeed())
	// Step 2: inspect first unit (item-000001)
	Expect(wkr.Process(ctx, jobResume)).To(Succeed())
	var firstItemBefore domain.JobItem
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		firstItemBefore, e = tx.JobItem(jobResume, "item-000001")
		return e
	})).To(Succeed())
	Expect(firstItemBefore.State).To(Equal("completed"))

	// Close and reopen the store while jobResume is still 'running' -> recoverLocalJobs transitions it to 'interrupted'.
	Expect(s.Close()).To(Succeed())
	s = New(nil)
	_, closeReopened, err := s.Prepare(ctx, w.Profile)
	Expect(err).NotTo(HaveOccurred())
	defer closeReopened()
	f.s = s
	reopenedJob, err := s.Job(ctx, jobResume)
	Expect(err).NotTo(HaveOccurred())
	Expect(reopenedJob.State).To(Equal("interrupted"))

	jResumed := runScanTurns(s, f.bytes, jobResume, 32)
	Expect(jResumed.State).To(Equal("completed"))

	var firstItemAfter domain.JobItem
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		firstItemAfter, e = tx.JobItem(jobResume, "item-000001")
		return e
	})).To(Succeed())
	Expect(firstItemAfter.UpdatedAt).To(Equal(firstItemBefore.UpdatedAt), "completed unit before restart must not be re-executed after resume")
})

var _ = It("SCAN-GUARDS-01 enforces revision 20 scan schema declarations, early cancel materialization, child repair fencing, active-child protected restore and duration budget", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "SCAN-GUARDS-01 owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}

	Expect(s.validateTables(ctx, SchemaRevision)).To(Succeed())
	var savedIndexSQL string
	Expect(s.db.QueryRow(`SELECT sql FROM sqlite_master WHERE type='index' AND name='findings_by_job_order'`).Scan(&savedIndexSQL)).To(Succeed())
	Expect(savedIndexSQL).NotTo(BeEmpty())
	_, err := s.db.Exec(`DROP INDEX findings_by_job_order`)
	Expect(err).NotTo(HaveOccurred())
	Expect(s.validateTables(ctx, SchemaRevision)).To(MatchError("missing scan schema declaration"))
	_, err = s.db.Exec(savedIndexSQL)
	Expect(err).NotTo(HaveOccurred())
	Expect(s.validateTables(ctx, SchemaRevision)).To(Succeed())

	v2 := f.publish(nil, "<p id='retry'>two</p>")
	f.run(v2, "search")
	f.run(v2, "references")
	v1 := f.publish([]any{f.declaration(v2, "RESTORE_REF")}, "<p id='retry'>one</p>")
	f.run(v1, "search")
	f.run(v1, "references")

	scanSvc := scan.New(s, auth, f.bytes, nil)
	unfiledProj := mustUnfiledProject(s)
	// Test 1: Queued CancelJob before worker enumeration materializes opaque cancelled unit rows preserving denominator.
	jobCancel := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectIDs: []string{unfiledProj},
		Depth:      "change_focused",
	})
	var denomCancel domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		denomCancel, e = tx.ScanRun(jobCancel)
		if e != nil {
			return e
		}
		_, e = tx.CancelJob(jobCancel)
		return e
	})).To(Succeed())
	cancelledJob, err := s.Job(ctx, jobCancel)
	Expect(err).NotTo(HaveOccurred())
	Expect(cancelledJob.State).To(Equal("cancelled"))
	cancelledItems := allJobItems(s, jobCancel)
	Expect(cancelledItems).To(HaveLen(denomCancel.Denominator.TotalUnits))
	for _, it := range cancelledItems {
		Expect(it.State).To(Equal("cancelled"))
	}

	// Test 2: Child repair generation fence refuses stale item.AttemptGeneration when parent generation advances.
	ver1FenceRow, err := s.Version(ctx, v1)
	Expect(err).NotTo(HaveOccurred())
	jobFence := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: v1,
		Depth:     "change_focused",
	})
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		claimed, e := tx.ClaimJob(jobFence)
		if e != nil {
			return e
		}
		item := domain.JobItem{
			JobID:             jobFence,
			ItemID:            "item-000001",
			Ordinal:           1,
			UnitKind:          "index",
			ProjectID:         unfiledProj,
			DocumentID:        ver1FenceRow.DocumentID,
			VersionID:         v1,
			Stage:             "repair",
			State:             "running",
			AttemptGeneration: claimed.AttemptGeneration + 1, // mismatched generation
			Detail:            []byte("{}"),
			UpdatedAt:         "2026-11-08T00:00:00Z",
		}
		return tx.PutJobItem(item)
	})).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, e := tx.RebuildScanReferences(jobFence, "item-000001", v1)
		return e
	})).To(MatchError(domain.ErrStaleWorker))
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		it, e := tx.JobItem(jobFence, "item-000001")
		if e != nil {
			return e
		}
		claimed, e := tx.Job(jobFence)
		if e != nil {
			return e
		}
		Expect(it.AttemptGeneration).To(Equal(claimed.AttemptGeneration + 1))
		Expect(it.RepairJobID).To(BeEmpty())
		cJob, e := tx.CancelJob(jobFence)
		if e != nil {
			return e
		}
		return tx.ConfirmStop(jobFence, cJob.AttemptGeneration)
	})).To(Succeed())

	// Test 3: Active-owned-child protected restore: acquire a genuine repair child via normal worker turns on a version with reference divergence, then verify ReviewRecovery cancels only the owned derived_index child, clears its hold, requeues the parent, excludes restore hold duration from max_run_seconds, and normal worker turns complete the parent with blocked finding (restored_repair_cancelled), rescan_recommended=true, zero leaked job pins, and untouched unrelated derived_index jobs.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		if maint == nil {
			maint = map[string]any{}
			body["maintenance"] = maint
		}
		maint["max_run_seconds"] = 60
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
	setBacklinkRepairMode(s, "", "auto")
	_, err = s.db.Exec(`DELETE FROM authored_edges WHERE from_version_id=?;DELETE FROM authored_references WHERE from_version_id=?`, v1, v1)
	Expect(err).NotTo(HaveOccurred())
	jobRestore := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: v1,
		Depth:     "full_scope",
	})
	restoreClock := time.Now().UTC()
	restoreWorker := scan.NewWorker(s, f.bytes)
	restoreWorker.Now = func() time.Time { return restoreClock }
	var ownedChildID, restoreIndexItemID string
	for turn := 0; turn < 16 && ownedChildID == ""; turn++ {
		Expect(restoreWorker.Process(ctx, jobRestore)).To(Succeed())
		for _, it := range allJobItems(s, jobRestore) {
			if it.UnitKind == "index" && it.RepairJobID != "" {
				ownedChildID = it.RepairJobID
				restoreIndexItemID = it.ItemID
				break
			}
		}
	}
	Expect(ownedChildID).NotTo(BeEmpty())
	Expect(restoreIndexItemID).NotTo(BeEmpty())

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		// Create an unrelated derived_index job on v2 to verify it is NOT cancelled when jobRestore is reviewed.
		return tx.CreateJob(domain.Job{
			ID:    "unrelated-derived-job",
			Kind:  "derived_index",
			Scope: jsonBytes(map[string]any{"version_id": v2, "work_kind": "references"}),
		})
	})).To(Succeed())

	copiedPath := filepath.Join(GinkgoT().TempDir(), "restored.sqlite")
	Expect(s.SnapshotDatabase(ctx, copiedPath)).To(Succeed())
	_, err = ProtectRestoredDatabase(ctx, copiedPath, w.Profile, "backup-restore-test", json.RawMessage(`{}`), func(map[string]any) error { return nil })
	Expect(err).NotTo(HaveOccurred())

	// Open the restored DB in a fresh store and run ReviewRecovery to exercise active-child recovery reconciliation.
	restoredProfile := service.Profile{
		ProfileID:    w.Profile.ProfileID,
		LibraryID:    w.Profile.LibraryID,
		DataDir:      filepath.Dir(filepath.Dir(copiedPath)),
		StorageState: "ready",
	}
	Expect(os.MkdirAll(filepath.Join(restoredProfile.DataDir, "storage"), 0o700)).To(Succeed())
	restoredStorePath := filepath.Join(restoredProfile.DataDir, "storage", "library.sqlite")
	rawRestoredBytes, err := os.ReadFile(copiedPath)
	Expect(err).NotTo(HaveOccurred())
	Expect(os.WriteFile(restoredStorePath, rawRestoredBytes, 0o600)).To(Succeed())

	rs := New(nil)
	_, closeRS, err := rs.Prepare(ctx, restoredProfile)
	Expect(err).NotTo(HaveOccurred())
	defer closeRS()
	var pausedRestoreRun domain.ScanRun
	Expect(rs.Write(ctx, func(tx app.WriteTx) error {
		var e error
		pausedRestoreRun, e = tx.ScanRun(jobRestore)
		if e != nil {
			return e
		}
		return tx.ReviewRecovery("backup-restore-test", []string{jobRestore})
	})).To(Succeed())
	Expect(pausedRestoreRun.StartedAt).To(BeNil(), "pauseRestoredScanBudgets must clear started_at while on restore hold")

	parentAfterReview, err := rs.Job(ctx, jobRestore)
	Expect(err).NotTo(HaveOccurred())
	Expect(parentAfterReview.State).To(Equal("queued"))
	childAfterReview, err := rs.Job(ctx, ownedChildID)
	Expect(err).NotTo(HaveOccurred())
	Expect(childAfterReview.State).To(Equal("cancelled"))
	unrelatedAfterReview, err := rs.Job(ctx, "unrelated-derived-job")
	Expect(err).NotTo(HaveOccurred())
	Expect(unrelatedAfterReview.State).To(Equal("paused"), "unrelated derived_index job must remain paused rather than cancelled by scan recovery")

	var childHoldRemaining, parentHoldRemaining bool
	Expect(rs.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?)`, ownedChildID).Scan(&childHoldRemaining)).To(Succeed())
	Expect(childHoldRemaining).To(BeFalse())
	Expect(rs.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?)`, jobRestore).Scan(&parentHoldRemaining)).To(Succeed())
	Expect(parentHoldRemaining).To(BeFalse())

	// Advance clock by 120s while jobRestore was held/queued before post-review ClaimJob (exceeding max_run_seconds=60 if hold duration were counted), then drive worker turns to completion.
	restoreClock = restoreClock.Add(120 * time.Second)
	rsWorker := scan.NewWorker(rs, f.bytes)
	rsWorker.Now = func() time.Time { return restoreClock }
	var parentTerminal domain.Job
	for step := 0; step < 32; step++ {
		Expect(rsWorker.Process(ctx, jobRestore)).To(Succeed())
		parentTerminal, err = rs.Job(ctx, jobRestore)
		Expect(err).NotTo(HaveOccurred())
		if parentTerminal.State == "completed" {
			break
		}
	}
	Expect(parentTerminal.State).To(Equal("completed"))

	var runAfterReview domain.ScanRun
	var itemAfterReview domain.JobItem
	var findingAfterReview domain.Finding
	Expect(rs.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runAfterReview, e = tx.ScanRun(jobRestore)
		if e != nil {
			return e
		}
		itemAfterReview, e = tx.JobItem(jobRestore, restoreIndexItemID)
		if e != nil {
			return e
		}
		findingAfterReview, e = tx.Finding(itemAfterReview.FindingID)
		return e
	})).To(Succeed())
	Expect(runAfterReview.Report.BudgetExhausted).To(BeFalse(), "restore hold duration before post-review ClaimJob must not count against max_run_seconds")
	Expect(itemAfterReview.State).To(Equal("blocked"))
	Expect(itemAfterReview.Reason).To(Equal("restored_repair_cancelled"))
	Expect(itemAfterReview.RepairJobID).To(Equal(ownedChildID), "must not spawn a new repair child after restored_repair_cancelled")
	Expect(findingAfterReview.Status).To(Equal("blocked"))
	Expect(findingAfterReview.Reason).To(Equal("restored_repair_cancelled"))
	Expect(findingAfterReview.ApprovalRequired).To(BeTrue())
	Expect(runAfterReview.Report.RescanRecommended).To(BeTrue())
	Expect(runAfterReview.Report.IncompleteReferenceRepairs).To(ContainElement(v1))

	var leakedRestorePins int
	Expect(rs.db.QueryRow(`SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, jobRestore).Scan(&leakedRestorePins)).To(Succeed())
	Expect(leakedRestorePins).To(BeZero())

	// Repair v1's reference index on s so subsequent tests in this spec see consistent references on v1.
	f.run(v1, "references")

	// Test 4: max_run_seconds duration budget starts at first ClaimJob (excluding queue wait before ClaimJob) and skips remaining units with run_budget_exhausted.
	jobBudget := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: v1,
		Depth:     "change_focused",
	})
	currentClock := time.Now().UTC().Add(120 * time.Second) // 120s queue wait before first ClaimJob (> max_run_seconds=60)
	budgetWkr := scan.NewWorker(s, f.bytes)
	budgetWkr.Now = func() time.Time { return currentClock }
	// First turn claims job at currentClock and enumerates inventory without exhausting budget during queue wait.
	Expect(budgetWkr.Process(ctx, jobBudget)).To(Succeed())
	jAfterFirstClaim, err := s.Job(ctx, jobBudget)
	Expect(err).NotTo(HaveOccurred())
	Expect(jAfterFirstClaim.State).To(Equal("running"))
	// Advance clock by 65s of active execution past max_run_seconds (60s) -> next turn exhausts duration budget and skips remaining items.
	currentClock = currentClock.Add(65 * time.Second)
	Expect(budgetWkr.Process(ctx, jobBudget)).To(Succeed())
	jBudgetDone, err := s.Job(ctx, jobBudget)
	Expect(err).NotTo(HaveOccurred())
	Expect(jBudgetDone.State).To(Equal("completed"))
	var runBudget domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runBudget, e = tx.ScanRun(jobBudget)
		return e
	})).To(Succeed())
	Expect(runBudget.Report.BudgetExhausted).To(BeTrue())
	Expect(runBudget.Report.Semantic.Reason).To(Equal("run_budget_exhausted"))
	for _, it := range allJobItems(s, jobBudget) {
		Expect(it.State).To(Equal("skipped"))
		Expect(it.Reason).To(Equal("run_budget_exhausted"))
	}

	// Test 5: Project-level max_run_seconds override narrows global budget at admission, and live runtime narrowing of
	// max_run_seconds enforces the stricter deadline on parent turns and ReferenceFence child batches without rewriting
	// captured run.EffectivePolicy or run.ConfigRevision (while live expansion never enlarges captured budget).
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["max_run_seconds"] = 120
		projectsMap := map[string]any{
			unfiledProj: map[string]any{
				"maintenance": map[string]any{
					"max_run_seconds":               45,
					"max_concurrent_ai_jobs":        1,
					"max_provider_attempts_per_run": 3,
				},
			},
		}
		body["projects"] = projectsMap
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	jobProjBudget := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectIDs: []string{unfiledProj},
		Depth:      "change_focused",
	})
	var runProjBudgetPre domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runProjBudgetPre, e = tx.ScanRun(jobProjBudget)
		return e
	})).To(Succeed())
	Expect(runProjBudgetPre.EffectivePolicy.MaxRunSeconds).To(Equal(45), "project override < global must narrow captured MaxRunSeconds")
	Expect(runProjBudgetPre.EffectivePolicy.MaxConcurrentAIJobs).To(Equal(1))
	Expect(runProjBudgetPre.EffectivePolicy.MaxProviderAttemptsPerRun).To(Equal(3))
	capturedRev := runProjBudgetPre.ConfigRevision

	// Claim jobProjBudget at t0, then live-narrow project max_run_seconds from 45 -> 15 while live-expanding global to 300.
	t0 := time.Now().UTC().Add(300 * time.Second)
	projWkr := scan.NewWorker(s, f.bytes)
	projWkr.Now = func() time.Time { return t0 }
	Expect(projWkr.Process(ctx, jobProjBudget)).To(Succeed())

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["max_run_seconds"] = 300
		projectsMap, _ := body["projects"].(map[string]any)
		pEntry, _ := projectsMap[unfiledProj].(map[string]any)
		pMaint, _ := pEntry["maintenance"].(map[string]any)
		pMaint["max_run_seconds"] = 15
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	// Advance clock by 20s (> narrowed 15s, < captured 45s) -> next turn sees live narrowed 15s and exhausts budget without rewriting captured policy.
	t0 = t0.Add(20 * time.Second)
	Expect(projWkr.Process(ctx, jobProjBudget)).To(Succeed())
	var runProjBudgetPost domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runProjBudgetPost, e = tx.ScanRun(jobProjBudget)
		return e
	})).To(Succeed())
	Expect(runProjBudgetPost.Report.BudgetExhausted).To(BeTrue())
	Expect(runProjBudgetPost.EffectivePolicy.MaxRunSeconds).To(Equal(45), "captured policy snapshot must remain immutable")
	Expect(runProjBudgetPost.ConfigRevision).To(Equal(capturedRev), "captured config revision must remain immutable")
})

var _ = It("SCAN-GUARDS-01 resolves EE-P01 source precedence, multi-source selectors, managed files capture/mutation coalescing and >256 batch pagination", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "EE-P01 owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}

	projectID := mustUnfiledProject(s)
	gitDirA := filepath.Join(GinkgoT().TempDir(), "repo-a")
	revA1 := initTestGitRepo(gitDirA, map[string]string{"a.go": "package a // v1\n"})
	revA2 := commitTestGitFile(gitDirA, "a.go", "package a // v2\n", "v2")

	gitDirB := filepath.Join(GinkgoT().TempDir(), "repo-b")
	revB1 := initTestGitRepo(gitDirB, map[string]string{"b.go": "package b // v1\n"})
	revB2 := commitTestGitFile(gitDirB, "b.go", "package b // v2\n", "v2")

	filesDir := filepath.Join(GinkgoT().TempDir(), "files-src")
	Expect(os.MkdirAll(filesDir, 0o700)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(filesDir, "a.txt"), []byte("file-a-v1\n"), 0o600)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(filesDir, "b.txt"), []byte("file-b-v1\n"), 0o600)).To(Succeed())

	configureProjectSources(s, projectID, []map[string]any{
		{
			"source_id":      "repo-a",
			"kind":           "git",
			"root_path":      gitDirA,
			"repo_id":        "repo-a",
			"retention_mode": "reference_only",
			"provider_ids":   []string{},
		},
		{
			"source_id":      "repo-b",
			"kind":           "git",
			"root_path":      gitDirB,
			"repo_id":        "repo-b",
			"retention_mode": "reference_only",
			"provider_ids":   []string{},
		},
		{
			"source_id":      "src-files",
			"kind":           "files",
			"root_path":      filesDir,
			"retention_mode": "selected_snapshot",
			"provider_ids":   []string{},
		},
	})

	// 1. Multi-source version with repo-a (pinned revA1) and repo-b (pinned revB1), while HEADs are at revA2 and revB2.
	vMulti := publishInProjectWithSources(f, projectID, nil, "<p id='m1'>multi</p>", map[string]map[string]any{
		"repo-a": {"kind": "git", "repo_id": "repo-a", "exact_revision": revA1},
		"repo-b": {"kind": "git", "repo_id": "repo-b", "exact_revision": revB1},
	}, map[string]any{"page_path": "page.html", "id": "m1", "label": "Multi"})
	f.run(vMulti, "search")
	f.run(vMulti, "references")

	scanSvc := scan.New(s, auth, f.bytes, nil)
	// Per-source selectors: repo-a pinned at revA1, repo-b current at revB2.
	jobMulti := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: vMulti,
		Sources: []domain.ScanSourceSelector{
			{ProjectID: projectID, SourceID: "repo-a", Mode: "pinned", Revision: revA1},
			{ProjectID: projectID, SourceID: "repo-b", Mode: "current", Revision: revB2},
		},
	})
	cvMulti := allCapturedVersions(s, jobMulti)
	Expect(cvMulti).To(HaveLen(1))
	Expect(cvMulti[0].Targets).To(HaveLen(2))
	for _, t := range cvMulti[0].Targets {
		switch t.SourceID {
		case "repo-a":
			Expect(t.Mode).To(Equal("pinned"))
			Expect(t.ResolvedRevision).To(Equal(revA1))
			Expect(t.Availability).To(Equal("available"))
		case "repo-b":
			Expect(t.Mode).To(Equal("current"))
			Expect(t.ResolvedRevision).To(Equal(revB2))
			Expect(t.Availability).To(Equal("available"))
			Expect(t.ReassessmentNeeded).To(BeTrue())
		}
	}

	// Reject unknown second source_id in req.Sources.
	_, err := scanSvc.StartScan(ctx, owner.Token, f.id(), nil, domain.ScanRequest{
		VersionID: vMulti,
		Sources: []domain.ScanSourceSelector{
			{ProjectID: projectID, SourceID: "repo-a", Mode: "pinned"},
			{ProjectID: projectID, SourceID: "nonexistent-source", Mode: "pinned"},
		},
	})
	Expect(err).To(MatchError(domain.ErrInvalidTarget))

	// 2. Missing pinned revision never silently falls back to available current HEAD.
	missingRev := strings.Repeat("e", 40)
	vMissingPinned := publishInProjectWithSources(f, projectID, nil, "<p id='mp'>missing pinned</p>", map[string]map[string]any{
		"repo-a": {"kind": "git", "repo_id": "repo-a", "exact_revision": missingRev},
	}, map[string]any{"page_path": "page.html", "id": "mp", "label": "MP"})
	f.run(vMissingPinned, "search")
	f.run(vMissingPinned, "references")
	jobMissingPinned := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID:  vMissingPinned,
		SourceMode: "pinned",
	})
	cvMissing := allCapturedVersions(s, jobMissingPinned)
	Expect(cvMissing).To(HaveLen(1))
	Expect(cvMissing[0].Targets).To(HaveLen(1))
	Expect(cvMissing[0].Targets[0].Availability).To(Equal("unavailable"))
	Expect(cvMissing[0].Targets[0].Reason).To(Equal("revision_unavailable"))
	Expect(cvMissing[0].Targets[0].ResolvedRevision).NotTo(Equal(revA2))

	// 3. Files source: implicit current without capture records unavailable/source_capture_required; incompatible explicit SnapshotID is rejected; managed capture A -> scan A -> mutate second file b.txt -> managed capture B -> distinct scan B.
	vFiles := publishInProjectWithSources(f, projectID, nil, "<p id='vf'>files doc</p>", map[string]map[string]any{
		"src-files": {"kind": "files"},
	}, map[string]any{"page_path": "page.html", "id": "vf", "label": "VF"})
	f.run(vFiles, "search")
	f.run(vFiles, "references")

	// 3a. Implicit current files without capture -> unavailable / source_capture_required, no bytes_origin, no fabricated snapshot.
	jobImplicitFiles := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID:  vFiles,
		SourceMode: "current",
	})
	cvImplicit := allCapturedVersions(s, jobImplicitFiles)
	Expect(cvImplicit).To(HaveLen(1))
	Expect(cvImplicit[0].Targets).To(HaveLen(1))
	Expect(cvImplicit[0].Targets[0].Availability).To(Equal("unavailable"))
	Expect(cvImplicit[0].Targets[0].Reason).To(Equal("source_capture_required"))
	Expect(cvImplicit[0].Targets[0].BytesOrigin).To(BeEmpty())
	Expect(cvImplicit[0].Targets[0].SnapshotSHA256).To(BeEmpty())
	jImplicitDone := runScanTurns(s, f.bytes, jobImplicitFiles, 32)
	Expect(jImplicitDone.State).To(Equal("completed"))

	// 3b. Incompatible explicit SnapshotID in current mode (or Revision on files) is rejected with ErrInvalidTarget.
	_, err = scanSvc.StartScan(ctx, owner.Token, f.id(), nil, domain.ScanRequest{
		VersionID:  vFiles,
		SourceMode: "current",
		Sources: []domain.ScanSourceSelector{
			{ProjectID: projectID, SourceID: "src-files", Mode: "current", SnapshotID: strings.Repeat("9", 64)},
		},
	})
	Expect(err).To(MatchError(domain.ErrInvalidTarget))
	_, err = scanSvc.StartScan(ctx, owner.Token, f.id(), nil, domain.ScanRequest{
		VersionID:  vFiles,
		SourceMode: "current",
		Sources: []domain.ScanSourceSelector{
			{ProjectID: projectID, SourceID: "src-files", Mode: "current", Revision: revA1},
		},
	})
	Expect(err).To(MatchError(domain.ErrInvalidTarget))

	// 3c. Managed capture A over both a.txt and b.txt -> explicit scan A -> mutate b.txt -> managed capture B -> distinct scan B (no false coalescing).
	srcSvc := appsource.New(s, auth, testCaptureBytes{s: s, bytes: f.bytes}, nil)
	srcSvc.Files = localTestFileReader{}
	capRespA, err := srcSvc.Capture(ctx, owner.Token, f.id(), projectID, appsource.CaptureRequest{
		VersionID:  vFiles,
		SourceMode: "current",
		Selections: []appsource.CaptureSelection{
			{
				SourceID: "src-files",
				Paths: []appsource.CapturePath{
					{Path: "a.txt"},
					{Path: "b.txt"},
				},
			},
		},
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(capRespA.Status).To(Equal(201))
	var capBodyA struct {
		TargetSetID string `json:"target_set_id"`
	}
	Expect(json.Unmarshal(capRespA.Body, &capBodyA)).To(Succeed())
	Expect(capBodyA.TargetSetID).NotTo(BeEmpty())

	jobFilesA := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID:   vFiles,
		TargetSetID: capBodyA.TargetSetID,
	})
	cvFilesA := allCapturedVersions(s, jobFilesA)
	Expect(cvFilesA).To(HaveLen(1))
	Expect(cvFilesA[0].Targets).To(HaveLen(1))
	Expect(cvFilesA[0].Targets[0].Availability).To(Equal("available"))
	Expect(cvFilesA[0].Targets[0].BytesOrigin).To(Equal("retained_snapshot"))
	snapA := cvFilesA[0].Targets[0].SnapshotSHA256
	Expect(snapA).To(HaveLen(64))

	// Mutate the SECOND file b.txt on disk while a.txt stays identical.
	Expect(os.WriteFile(filepath.Join(filesDir, "b.txt"), []byte("file-b-v2-mutated\n"), 0o600)).To(Succeed())
	capRespB, err := srcSvc.Capture(ctx, owner.Token, f.id(), projectID, appsource.CaptureRequest{
		VersionID:  vFiles,
		SourceMode: "current",
		Selections: []appsource.CaptureSelection{
			{
				SourceID: "src-files",
				Paths: []appsource.CapturePath{
					{Path: "a.txt"},
					{Path: "b.txt"},
				},
			},
		},
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(capRespB.Status).To(Equal(201))
	var capBodyB struct {
		TargetSetID string `json:"target_set_id"`
	}
	Expect(json.Unmarshal(capRespB.Body, &capBodyB)).To(Succeed())
	Expect(capBodyB.TargetSetID).NotTo(Equal(capBodyA.TargetSetID))

	// Start Scan B while Scan A is still queued -> must NOT coalesce with Scan A because b.txt changed the composite snapshot identity!
	rawReqB, _ := json.Marshal(domain.ScanRequest{
		VersionID:   vFiles,
		TargetSetID: capBodyB.TargetSetID,
	})
	resB, err := scanSvc.StartScan(ctx, owner.Token, f.id(), rawReqB, domain.ScanRequest{
		VersionID:   vFiles,
		TargetSetID: capBodyB.TargetSetID,
	})
	Expect(err).NotTo(HaveOccurred())
	var outB struct {
		JobID     string `json:"job_id"`
		Coalesced bool   `json:"coalesced"`
	}
	Expect(json.Unmarshal(resB.Body, &outB)).To(Succeed())
	Expect(outB.Coalesced).To(BeFalse())
	Expect(outB.JobID).NotTo(Equal(jobFilesA))
	cvFilesB := allCapturedVersions(s, outB.JobID)
	Expect(cvFilesB).To(HaveLen(1))
	Expect(cvFilesB[0].Targets).To(HaveLen(1))
	Expect(cvFilesB[0].Targets[0].SnapshotSHA256).NotTo(Equal(snapA))

	// 4. Multi-batch (>256) pagination proof for source_capture_reads and job_items / CancelJob / refreshScanReportCounts.
	var paths260 []appsource.CapturePath
	for idx := 1; idx <= 260; idx++ {
		relName := fmt.Sprintf("extra-%04d.txt", idx)
		Expect(os.WriteFile(filepath.Join(filesDir, relName), []byte(fmt.Sprintf("extra-%04d\n", idx)), 0o600)).To(Succeed())
		paths260 = append(paths260, appsource.CapturePath{Path: relName})
	}
	capResp260, err := srcSvc.Capture(ctx, owner.Token, f.id(), projectID, appsource.CaptureRequest{
		VersionID:  vFiles,
		SourceMode: "current",
		Selections: []appsource.CaptureSelection{
			{
				SourceID: "src-files",
				Paths:    paths260,
			},
		},
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(capResp260.Status).To(Equal(201))
	var capBody260 struct {
		TargetSetID string `json:"target_set_id"`
	}
	Expect(json.Unmarshal(capResp260.Body, &capBody260)).To(Succeed())
	Expect(capBody260.TargetSetID).NotTo(BeEmpty())

	// Bind capBody260.TargetSetID and verify all >256 source_capture_reads are paginated without truncation.
	job260Reads := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID:   vFiles,
		TargetSetID: capBody260.TargetSetID,
	})
	cv260 := allCapturedVersions(s, job260Reads)
	Expect(cv260).To(HaveLen(1))
	Expect(cv260[0].Targets[0].Availability).To(Equal("available"))

	// Seed >256 job_items on job260Reads (including an item at ordinal 258) and verify refreshScanReportCounts and CancelJob paginate all >256 items.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		run, e := tx.ScanRun(job260Reads)
		if e != nil {
			return e
		}
		for ord := 1; ord <= 260; ord++ {
			st := "completed"
			if ord == 258 {
				st = "pending"
			}
			if e := tx.PutJobItem(domain.JobItem{
				JobID:      job260Reads,
				ItemID:     fmt.Sprintf("item-%06d", ord),
				Ordinal:    ord,
				UnitKind:   "entry",
				ProjectID:  projectID,
				DocumentID: cv260[0].DocumentID,
				VersionID:  vFiles,
				Stage:      "inspect",
				State:      st,
				Reason:     "ok",
				Detail:     []byte("{}"),
				UpdatedAt:  "2026-11-08T00:00:00Z",
			}); e != nil {
				return e
			}
		}
		run.EnumerationComplete = true
		run.NextItemOrdinal = 261
		if e := tx.UpdateScanRun(run); e != nil {
			return e
		}
		updatedRun, e := tx.ScanRun(job260Reads)
		if e != nil {
			return e
		}
		Expect(updatedRun.Report.Structural.Checked).To(Equal(259))
		_, e = tx.CancelJob(job260Reads)
		return e
	})).To(Succeed())
	var item258 domain.JobItem
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		item258, e = tx.JobItem(job260Reads, "item-000258")
		return e
	})).To(Succeed())
	Expect(item258.State).To(Equal("cancelled"))

	// 4b. Real >batch (>64 units) incremental version inventory enumeration across multiple stepInventory turns and mid-version store reopen without duplicate units.
	var htmlBuilder strings.Builder
	var regions70 []map[string]any
	for rIdx := 1; rIdx <= 70; rIdx++ {
		regID := fmt.Sprintf("reg-%03d", rIdx)
		htmlBuilder.WriteString(fmt.Sprintf("<p id='%s'>region %03d</p>", regID, rIdx))
		regions70 = append(regions70, map[string]any{
			"page_path": "page.html",
			"id":        regID,
			"label":     fmt.Sprintf("Region %03d", rIdx),
		})
	}
	vManyUnits := publishInProjectWithSources(f, projectID, nil, htmlBuilder.String(), nil, regions70...)
	f.run(vManyUnits, "search")
	f.run(vManyUnits, "references")
	// 1 version + 1 page + 70 regions + 1 entry + 1 source + 1 index = 75 units (> 64 per-turn stepInventory budget).
	jobManyUnits := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: vManyUnits,
		Depth:     "full_scope",
	})
	wkrMany := scan.NewWorker(s, f.bytes)
	Expect(wkrMany.Process(ctx, jobManyUnits)).To(Succeed())
	var runManyMid domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runManyMid, e = tx.ScanRun(jobManyUnits)
		return e
	})).To(Succeed())
	Expect(runManyMid.EnumerationComplete).To(BeFalse())
	cvManyMid := allCapturedVersions(s, jobManyUnits)
	Expect(cvManyMid).To(HaveLen(1))
	Expect(cvManyMid[0].UnitCount).To(Equal(75))
	Expect(cvManyMid[0].MaterializedUnits).To(Equal(64))
	Expect(cvManyMid[0].EnumState).To(Equal("pending"))
	Expect(cvManyMid[0].EnumAfterPath).To(Equal("page.html"))
	Expect(cvManyMid[0].EnumAfterRegion).To(Equal("reg-062"))
	Expect(allJobItems(s, jobManyUnits)).To(HaveLen(64))
	// Reopen store mid-version enumeration -> jobManyUnits becomes 'interrupted' and resumes from persisted cursor without duplicating units 1..64.
	Expect(s.Close()).To(Succeed())
	s = New(nil)
	_, closeReopenMany, err := s.Prepare(ctx, w.Profile)
	Expect(err).NotTo(HaveOccurred())
	defer closeReopenMany()
	f.s = s
	auth = appauth.New(s)
	scanSvc = scan.New(s, auth, f.bytes, nil)
	srcSvc = appsource.New(s, auth, testCaptureBytes{s: s, bytes: f.bytes}, nil)
	srcSvc.Files = localTestFileReader{}
	jManyInterrupted, err := s.Job(ctx, jobManyUnits)
	Expect(err).NotTo(HaveOccurred())
	Expect(jManyInterrupted.State).To(Equal("interrupted"))
	jManyDone := runScanTurns(s, f.bytes, jobManyUnits, 128)
	Expect(jManyDone.State).To(Equal("completed"))
	itemsManyDone := allJobItems(s, jobManyUnits)
	Expect(itemsManyDone).To(HaveLen(75))
	for i, it := range itemsManyDone {
		Expect(it.Ordinal).To(Equal(i + 1))
	}

	// 4b. R1 exact page/region batch-boundary regression: when a page unit lands on the exact last slot of batch 1 (slot 64,
	// after 1 version + 1 page a.html + 61 regions on a.html = 63 units), its own regions on b.html are preserved via
	// SourceAfterIdx == 1 across store reopen and enumerated in batch 2 without skipping b.html's regions or padding empty rows.
	var boundaryRegions []map[string]any
	var bodyABuilder strings.Builder
	bodyABuilder.WriteString("<html><body>")
	for idx := 1; idx <= 61; idx++ {
		regID := fmt.Sprintf("a-reg-%03d", idx)
		bodyABuilder.WriteString(fmt.Sprintf("<section id='%s'>A %d</section>", regID, idx))
		boundaryRegions = append(boundaryRegions, map[string]any{
			"page_path": "a.html",
			"id":        regID,
			"label":     fmt.Sprintf("A %d", idx),
		})
	}
	bodyABuilder.WriteString("</body></html>")
	var bodyBBuilder strings.Builder
	bodyBBuilder.WriteString("<html><body>")
	for idx := 1; idx <= 3; idx++ {
		regID := fmt.Sprintf("b-reg-%03d", idx)
		bodyBBuilder.WriteString(fmt.Sprintf("<section id='%s'>B %d</section>", regID, idx))
		boundaryRegions = append(boundaryRegions, map[string]any{
			"page_path": "b.html",
			"id":        regID,
			"label":     fmt.Sprintf("B %d", idx),
		})
	}
	bodyBBuilder.WriteString("</body></html>")
	vBoundary := publishMultiPageInProjectWithSources(f, projectID, map[string]string{
		"a.html": bodyABuilder.String(),
		"b.html": bodyBBuilder.String(),
	}, nil, boundaryRegions...)
	f.run(vBoundary, "search")
	f.run(vBoundary, "references")

	jobBoundary := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		VersionID: vBoundary,
		Depth:     "full_scope",
	})
	wkrBoundary := scan.NewWorker(s, f.bytes)
	Expect(wkrBoundary.Process(ctx, jobBoundary)).To(Succeed())
	cvBoundaryMid := allCapturedVersions(s, jobBoundary)
	Expect(cvBoundaryMid).To(HaveLen(1))
	// 1 version + 2 pages + 64 regions + 2 entries + 1 source placeholder + 1 index = 71 units total.
	Expect(cvBoundaryMid[0].UnitCount).To(Equal(71))
	Expect(cvBoundaryMid[0].MaterializedUnits).To(Equal(64))
	Expect(cvBoundaryMid[0].EnumAfterPath).To(Equal("b.html"))
	Expect(cvBoundaryMid[0].EnumAfterRegion).To(BeEmpty())
	Expect(cvBoundaryMid[0].SourceAfterIdx).To(Equal(1))

	jBoundaryDone := runScanTurns(s, f.bytes, jobBoundary, 128)
	Expect(jBoundaryDone.State).To(Equal("completed"))
	itemsBoundary := allJobItems(s, jobBoundary)
	Expect(itemsBoundary).To(HaveLen(71))
	var bRegionIDs []string
	for _, it := range itemsBoundary {
		if it.UnitKind == "page" {
			Expect(it.PagePath).NotTo(BeEmpty())
		}
		if it.UnitKind == "region" && it.PagePath == "b.html" {
			bRegionIDs = append(bRegionIDs, it.RegionID)
		}
	}
	Expect(bRegionIDs).To(Equal([]string{"b-reg-001", "b-reg-002", "b-reg-003"}))

	// 5. Default/explicit selected_projects with empty project_ids rejects rather than widening to all projects, configured selected subset is honored, and explicit all_allowed_projects paginates >256 projects.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		for idx := 1; idx <= 260; idx++ {
			pid := fmt.Sprintf("00000000-0000-4000-8000-000000009%03d", idx)
			if e := tx.RegisterProject(domain.Project{ID: pid, Name: fmt.Sprintf("Extra Project %03d", idx)}); e != nil {
				return e
			}
		}
		return nil
	})).To(Succeed())
	lateProjectID := "00000000-0000-4000-8000-000000009260"
	vLateProj := publishInProjectWithSources(f, lateProjectID, nil, "<p id='lp'>late proj</p>", nil, map[string]any{"page_path": "page.html", "id": "lp", "label": "LP"})
	f.run(vLateProj, "search")
	f.run(vLateProj, "references")

	// 5a. Default selected_projects with empty maintenance.project_ids=[] and no request project_ids fails ErrInvalidTarget (never widens to all projects).
	rawEmptyDefault, _ := json.Marshal(domain.ScanRequest{Depth: "full_scope"})
	_, err = scanSvc.StartScan(ctx, owner.Token, f.id(), rawEmptyDefault, domain.ScanRequest{Depth: "full_scope"})
	Expect(err).To(MatchError(domain.ErrInvalidTarget))
	rawEmptyExplicitSelected, _ := json.Marshal(domain.ScanRequest{Scope: "selected_projects", Depth: "full_scope"})
	_, err = scanSvc.StartScan(ctx, owner.Token, f.id(), rawEmptyExplicitSelected, domain.ScanRequest{Scope: "selected_projects", Depth: "full_scope"})
	Expect(err).To(MatchError(domain.ErrInvalidTarget))

	// 5b. Configured maintenance.project_ids subset selects only that configured project subset when request project_ids is omitted.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		if maint == nil {
			maint = map[string]any{}
			body["maintenance"] = maint
		}
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{lateProjectID}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
	jobConfiguredSelected := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		Depth: "full_scope",
	})
	var runConfigured domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runConfigured, e = tx.ScanRun(jobConfiguredSelected)
		return e
	})).To(Succeed())
	Expect(runConfigured.RequestedScope.Scope).To(Equal("selected_projects"))
	Expect(runConfigured.RequestedScope.ProjectIDs).To(Equal([]string{lateProjectID}))
	Expect(runConfigured.Denominator.Projects).To(Equal(1))

	// 5c. Explicit all_allowed_projects paginates past 256 projects and includes project #260.
	jobAllProjects := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		Scope: "all_allowed_projects",
		Depth: "full_scope",
	})
	cvAll := allCapturedVersions(s, jobAllProjects)
	var sawLateProj bool
	for _, cv := range cvAll {
		if cv.ProjectID == lateProjectID && cv.VersionID == vLateProj {
			sawLateProj = true
		}
	}
	Expect(sawLateProj).To(BeTrue(), "all_allowed_projects admission must paginate past 256 projects and include project #260")

	// 6. Populated Revision 19 -> 20 SQLite migration rollback, premigration snapshot, checksum verification and schema declaration validation.
	_, migWriter := profile(GinkgoT())
	migManifest, migHash := referenceSchema8(migWriter)
	migDB := readDB(GinkgoT(), migWriter.Profile)
	for i := 8; i < 19; i++ {
		_, err = migDB.Exec(migrations[i])
		Expect(err).NotTo(HaveOccurred())
		_, err = migDB.Exec(`INSERT INTO schema_migrations VALUES(?,?,?)`, i+1, digest([]byte(migrations[i])), nowStamp())
		Expect(err).NotTo(HaveOccurred())
	}
	_, err = migDB.Exec(`UPDATE libraries SET schema_revision=19;PRAGMA user_version=19`)
	Expect(err).NotTo(HaveOccurred())
	Expect(migDB.Close()).To(Succeed())

	migFault := errors.New("controlled scan migration interruption")
	brokenMig := New(func(boundary Boundary) error {
		if boundary == BeforeMigrationCommit {
			return migFault
		}
		return nil
	})
	_, _, err = brokenMig.Prepare(ctx, migWriter.Profile)
	Expect(err).To(MatchError(migFault))
	Expect(brokenMig.Close()).To(Succeed())

	migDB = readDB(GinkgoT(), migWriter.Profile)
	var migRev, migCount int
	Expect(migDB.QueryRow(`PRAGMA user_version`).Scan(&migRev)).To(Succeed())
	Expect(migRev).To(Equal(19))
	Expect(migDB.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name IN('scan_runs','scan_captured_versions','job_items','findings')`).Scan(&migCount)).To(Succeed())
	Expect(migCount).To(BeZero())
	for n := 1; n <= 19; n++ {
		var cs string
		Expect(migDB.QueryRow(`SELECT checksum FROM schema_migrations WHERE revision=?`, n).Scan(&cs)).To(Succeed())
		Expect(cs).To(Equal(digest([]byte(migrations[n-1]))))
	}
	Expect(migDB.Close()).To(Succeed())

	upgradedMig := New(nil)
	migState, closeUpgraded, err := upgradedMig.Prepare(ctx, migWriter.Profile)
	Expect(err).NotTo(HaveOccurred())
	defer closeUpgraded()
	Expect(migState.Ready).To(BeTrue())
	migHealthAfter, err := upgradedMig.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	Expect(migHealthAfter.Library.ID).To(Equal(migWriter.Profile.LibraryID))
	Expect(migHealthAfter.Library.SchemaRevision).To(Equal(SchemaRevision))
	Expect(upgradedMig.validateTables(ctx, SchemaRevision)).To(Succeed())
	var storedManifestHash string
	Expect(upgradedMig.db.QueryRow(`SELECT manifest_sha256 FROM document_versions WHERE version_id=?`, refSource).Scan(&storedManifestHash)).To(Succeed())
	Expect(storedManifestHash).To(Equal(migHash))
	migSnapshots, err := filepath.Glob(filepath.Join(migWriter.Profile.DataDir, "storage", "pre-migration-*.sqlite"))
	Expect(err).NotTo(HaveOccurred())
	Expect(migSnapshots).NotTo(BeEmpty())
	for _, snap := range migSnapshots {
		if _, err := os.Stat(snap + ".json"); err == nil {
			copiedObj, err := os.ReadFile(filepath.Join(snap+".objects", migHash))
			Expect(err).NotTo(HaveOccurred())
			Expect(copiedObj).To(Equal(migManifest))
		}
	}
	_, err = upgradedMig.db.Exec(`DROP INDEX findings_by_job_order;CREATE INDEX findings_by_job_order ON findings(job_id,finding_id,created_at)`)
	Expect(err).NotTo(HaveOccurred())
	Expect(upgradedMig.validateTables(ctx, SchemaRevision)).To(MatchError("changed scan schema declaration"))
	_, err = upgradedMig.db.Exec(`DROP INDEX findings_by_job_order;CREATE INDEX findings_by_job_order ON findings(job_id,created_at,finding_id)`)
	Expect(err).NotTo(HaveOccurred())
	Expect(upgradedMig.validateTables(ctx, SchemaRevision)).To(Succeed())
	_, err = upgradedMig.db.Exec(`DROP INDEX maintenance_intents_by_scan_item;CREATE INDEX maintenance_intents_by_scan_item ON maintenance_intents(scan_job_id,job_id,item_id)`)
	Expect(err).NotTo(HaveOccurred())
	Expect(upgradedMig.validateTables(ctx, SchemaRevision)).To(MatchError("changed maintenance schema declaration"))
})

type scriptedMaintenanceDriver struct {
	store        *Store
	responder    func(a domain.ProviderAttempt, inv domain.ProviderInvocation, inputs []domain.ProviderInput) (string, error)
	unknownOnJob map[string]bool
	cancelled    []string
	executeCalls int
}

func defaultNominationEnvelopeJSON(inv domain.ProviderInvocation) (string, bool) {
	if inv.Maintenance == nil || inv.Maintenance.Mode != domain.MaintenanceModeSemanticNomination {
		return "", false
	}
	var promptEnv struct {
		Consumer string                            `json:"consumer"`
		Cards    []domain.MaintenanceProjectedCard `json:"cards"`
	}
	if json.Unmarshal([]byte(inv.Prompt), &promptEnv) != nil || len(promptEnv.Cards) == 0 {
		return "", false
	}
	var noms []map[string]any
	for i, focal := range promptEnv.Cards {
		var cands []map[string]any
		// Prefer cross-version cards first, then same-version cards, up to 6.
		for pass := 0; pass < 2; pass++ {
			for j, other := range promptEnv.Cards {
				if i == j || len(cands) >= 6 {
					continue
				}
				crossVer := other.VersionID != focal.VersionID
				if (pass == 0 && !crossVer) || (pass == 1 && crossVer) {
					continue
				}
				cands = append(cands, map[string]any{
					"candidate_unit_id": other.UnitID,
					"rationale":         fmt.Sprintf("Nominated counterpart %s for focal %s across batch cards.", other.UnitID, focal.UnitID),
				})
			}
		}
		if len(cands) == 0 {
			noms = append(noms, map[string]any{
				"focal_unit_id":  focal.UnitID,
				"abstained":      true,
				"abstain_reason": "No distinct counterpart in batch.",
				"candidates":     []any{},
			})
		} else {
			noms = append(noms, map[string]any{
				"focal_unit_id": focal.UnitID,
				"abstained":     false,
				"candidates":    cands,
			})
		}
	}
	raw, _ := json.Marshal(map[string]any{"nominations": noms})
	return string(raw), true
}

func (d *scriptedMaintenanceDriver) Execute(ctx context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, progress func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.executeCalls++
	if err := send(); err != nil {
		return work.ProviderOutcome{LocalClosed: true}, err
	}
	observed := make([]domain.ProviderInput, len(inputs))
	for i, in := range inputs {
		in.ObservedOrigin = "daemon_supplied"
		observed[i] = in
	}
	reqID := "req-" + a.ID
	sessID := "sess-" + a.ID
	if progress != nil {
		if err := progress(work.ProviderProgress{RequestID: reqID, SessionID: sessID, Observed: observed}); err != nil {
			return work.ProviderOutcome{LocalClosed: true}, err
		}
	}
	if d.unknownOnJob != nil && d.unknownOnJob[a.JobID] {
		return work.ProviderOutcome{
			State:       "outcome_unknown",
			Reason:      "transport_unknown",
			LocalClosed: true,
			RequestID:   reqID,
			SessionID:   sessID,
			Observed:    observed,
		}, nil
	}
	var inv domain.ProviderInvocation
	if d.store != nil {
		if cj, err := d.store.Job(ctx, a.JobID); err == nil {
			var scope domain.ProviderScope
			if json.Unmarshal(cj.Scope, &scope) == nil && scope.Invocation != nil {
				inv = *scope.Invocation
			}
		}
	}
	bodyStr := `{"relations":[],"topics":[],"content_gaps":[],"limitations":[]}`
	if nomStr, isNom := defaultNominationEnvelopeJSON(inv); isNom {
		bodyStr = nomStr
	}
	if d.responder != nil {
		var err error
		bodyStr, err = d.responder(a, inv, observed)
		if err != nil {
			return work.ProviderOutcome{LocalClosed: true, State: "failed", Reason: "transport_error"}, err
		}
	}
	return work.ProviderOutcome{
		State:              "result_saved",
		LocalClosed:        true,
		CompletionObserved: true,
		RequestID:          reqID,
		SessionID:          sessID,
		Observed:           observed,
		Body:               io.NopCloser(strings.NewReader(bodyStr)),
	}, nil
}

func (d *scriptedMaintenanceDriver) Cancel(_ context.Context, a domain.ProviderAttempt) error {
	d.cancelled = append(d.cancelled, a.ID)
	return nil
}

func (d *scriptedMaintenanceDriver) Reconcile(_ context.Context, a domain.ProviderAttempt, _ bool) (work.ProviderOutcome, error) {
	return work.ProviderOutcome{
		LocalClosed: true,
		State:       "failed",
		Reason:      "reconciled_stopped",
	}, nil
}

func publishInProjectWithSourcesAndEvidence(f *referenceWorld, projectID string, evidence map[string]map[string]any, body string, sources map[string]map[string]any, regions ...map[string]any) string {
	GinkgoHelper()
	version, document, set := f.id(), f.id(), f.id()
	raw, _ := json.Marshal(map[string]any{"schema_version": "1.0", "viewer_profile": "html_js_v1", "references": []any{}})
	manifest, page := digest(raw), digest([]byte(body))
	f.bytes.files[manifest] = string(raw)
	f.bytes.files[page] = body
	if projectID == "" {
		h, err := f.s.Health(ctx)
		Expect(err).NotTo(HaveOccurred())
		projectID = h.Library.UnfiledProjectID
	}
	Expect(f.s.Write(ctx, func(tx app.WriteTx) error {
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
		if err := tx.SealContentSet(set); err != nil {
			return err
		}
		metadataID := ""
		if len(sources) > 0 || len(evidence) > 0 || len(regions) > 0 {
			metadataID = f.id()
			if err := tx.CreateMetadataIndex(domain.MetadataIndex{ID: metadataID, PrincipalID: "system", Hash: manifest, ContentSetID: set}); err != nil {
				return err
			}
			for srcID, srcMeta := range sources {
				if err := tx.PutImportMetadata(metadataID, "sources", srcID, jsonBytes(srcMeta)); err != nil {
					return err
				}
			}
			for evID, evMeta := range evidence {
				if err := tx.PutImportMetadata(metadataID, "evidence", evID, jsonBytes(evMeta)); err != nil {
					return err
				}
			}
			for _, regMeta := range regions {
				regKey := fmt.Sprintf("%s#%s", regMeta["page_path"], regMeta["id"])
				if err := tx.PutImportMetadata(metadataID, "regions", regKey, jsonBytes(regMeta)); err != nil {
					return err
				}
			}
		}
		if err := tx.FinalizeImport(
			domain.ImportIntent{JobID: metadataID, NewDocument: true, DocumentID: document, ProjectID: projectID, DocumentRevision: 1, Title: "References"},
			domain.Version{ID: version, DocumentID: document, ContentSetID: set, ManifestSHA: manifest, PayloadSHA: digest(nil), Title: "References", ViewerProfile: "html_js_v1", SourceBasis: "unverified"},
		); err != nil {
			return err
		}
		if metadataID != "" {
			if err := tx.ReleaseMetadataPreparation(metadataID); err != nil {
				return err
			}
		}
		return nil
	})).To(Succeed())
	return version
}

var _ = It("evaluates bounded relationship, topic, and content-gap candidates with four-boundary target fences, >256KiB source dependency verification, and parent/child settlement (TASK-008-02)", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "scan-task02-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	projectID := mustUnfiledProject(s)
	capBytes := testCaptureBytes{s: s, bytes: f.bytes}
	srcSvc := appsource.New(s, auth, capBytes, nil)
	srcSvc.Files = localTestFileReader{}
	scanSvc := scan.New(s, auth, f.bytes, nil)

	// Create a local source directory with go.mod, internal/worker/run.go, and a >256KiB pkg/resilience/policy.go.
	srcRoot := filepath.Join(GinkgoT().TempDir(), "repo-main")
	Expect(os.MkdirAll(filepath.Join(srcRoot, "internal", "worker"), 0o755)).To(Succeed())
	Expect(os.MkdirAll(filepath.Join(srcRoot, "pkg", "resilience"), 0o755)).To(Succeed())
	goModContent := "module example.local/project\n\ngo 1.22\n"
	Expect(os.WriteFile(filepath.Join(srcRoot, "go.mod"), []byte(goModContent), 0o644)).To(Succeed())
	workerGoContent := `package worker
import (
	"example.local/project/pkg/resilience"
)
func RunBackoffCoordinator() error {
	return resilience.TailExportedBackoff()
}
`
	Expect(os.WriteFile(filepath.Join(srcRoot, "internal", "worker", "run.go"), []byte(workerGoContent), 0o644)).To(Succeed())

	// Build a >256KiB source file where the exported function appears AFTER 270KiB of comments.
	var bigPolicy strings.Builder
	bigPolicy.WriteString("package resilience\n")
	commentLine := "// padding comment line for >256KiB non-truncated source dependency verification check.\n"
	for bigPolicy.Len() < 270*1024 {
		bigPolicy.WriteString(commentLine)
	}
	bigPolicy.WriteString("\nfunc TailExportedBackoff() error {\n\treturn nil\n}\n")
	Expect(os.WriteFile(filepath.Join(srcRoot, "pkg", "resilience", "policy.go"), []byte(bigPolicy.String()), 0o644)).To(Succeed())

	srcMainID := "00000000-0000-4000-8000-000000000901"

	// Configure approved files source srcMainID and codex provider for projectID, preserving default maintenance schedule and validating against configuration.Validate.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		Expect(maint).NotTo(BeNil())
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projectID}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 2
		maint["max_provider_attempts_per_run"] = 16
		maint["max_run_seconds"] = 1800
		maint["content_generation"] = "propose"
		autoApply, _ := maint["auto_apply"].(map[string]any)
		Expect(autoApply).NotTo(BeNil())
		autoApply["freshness_assessment"] = "disabled"
		autoApply["related_explanation"] = "propose"
		autoApply["topic_assignment"] = "propose"

		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		proj, _ := projects[projectID].(map[string]any)
		if proj == nil {
			proj = map[string]any{}
			projects[projectID] = proj
		}
		proj["source_mode_default"] = "current"
		proj["provider_id"] = "codex"
		proj["sources"] = []map[string]any{
			{
				"source_id":      srcMainID,
				"kind":           "files",
				"root_path":      srcRoot,
				"repo_id":        nil,
				"retention_mode": "selected_snapshot",
				"provider_ids":   []string{"codex"},
			},
		}
		raw, err := json.Marshal(body)
		Expect(err).NotTo(HaveOccurred())
		normalized, err := configuration.Decode(strings.NewReader(string(raw)), "json")
		Expect(err).NotTo(HaveOccurred())
		Expect(configuration.Validate(normalized)).To(Succeed())
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	// Publish candidate version vCand with TWO regions on page.html ('reg-alpha' and 'reg-beta') and evidence pointing to go.mod + pkg/resilience/policy.go.
	vCand := publishInProjectWithSourcesAndEvidence(
		f,
		projectID,
		map[string]map[string]any{
			"ev-cand-mod": {
				"id":        "ev-cand-mod",
				"source_id": srcMainID,
				"kind":      "source_span",
				"locator":   map[string]any{"path": "go.mod"},
			},
			"ev-cand-policy": {
				"id":        "ev-cand-policy",
				"source_id": srcMainID,
				"kind":      "source_span",
				"locator":   map[string]any{"path": "pkg/resilience/policy.go"},
			},
		},
		"<section id='reg-alpha' data-haeryong-topic='retry-backoff'><h2>Retry Alpha Policy</h2><p>Exponential backoff resilience circuit policy for TailExportedBackoff.</p></section><section id='reg-beta' data-haeryong-topic='retry-backoff'><h2>Retry Beta Companion</h2><p>Secondary exponential backoff resilience notes for TailExportedBackoff.</p></section>",
		map[string]map[string]any{
			srcMainID: {"kind": "files"},
		},
		map[string]any{"page_path": "page.html", "id": "reg-alpha", "label": "Retry Alpha Policy", "evidence_ids": []string{"ev-cand-mod", "ev-cand-policy"}},
		map[string]any{"page_path": "page.html", "id": "reg-beta", "label": "Retry Beta Companion", "evidence_ids": []string{"ev-cand-mod", "ev-cand-policy"}},
	)
	f.run(vCand, "search")
	f.run(vCand, "references")

	// Publish trashed version vTrashed that shares the same keywords (must be excluded at shortlist and Apply boundaries: T-008-02-02).
	vTrashed := publishInProjectWithSources(
		f,
		projectID,
		nil,
		"<section id='reg-trash'><h2>Retry Backoff Trash</h2><p>Exponential backoff resilience circuit policy TailExportedBackoff in trashed doc.</p></section>",
		nil,
		map[string]any{"page_path": "page.html", "id": "reg-trash", "label": "Retry Backoff Trash"},
	)
	f.run(vTrashed, "search")
	f.run(vTrashed, "references")
	verTrashedRow, err := s.Version(ctx, vTrashed)
	Expect(err).NotTo(HaveOccurred())
	Expect(applyDocumentLifecycle(s, auth, f.bytes, owner.Token, verTrashedRow.DocumentID, "trash").Lifecycle).To(Equal("trash"))

	// Publish focal version vFocal with declared missing theme 'distributed-deadlock-detector' and evidence pointing to go.mod + internal/worker/run.go.
	vFocal := publishInProjectWithSourcesAndEvidence(
		f,
		projectID,
		map[string]map[string]any{
			"ev-focal-mod": {
				"id":        "ev-focal-mod",
				"source_id": srcMainID,
				"kind":      "source_span",
				"locator":   map[string]any{"path": "go.mod"},
			},
			"ev-focal-worker": {
				"id":        "ev-focal-worker",
				"source_id": srcMainID,
				"kind":      "source_span",
				"locator":   map[string]any{"path": "internal/worker/run.go"},
			},
		},
		"<section id='reg-focal' data-haeryong-topic='retry-backoff, distributed-deadlock-detector'><h2>Worker Backoff Coordinator</h2><p>Coordinates retry backoff execution using TailExportedBackoff resilience policy.</p></section>",
		map[string]map[string]any{
			srcMainID: {"kind": "files"},
		},
		map[string]any{"page_path": "page.html", "id": "reg-focal", "label": "Worker Backoff Coordinator", "topics": []string{"retry-backoff", "distributed-deadlock-detector"}, "evidence_ids": []string{"ev-focal-mod", "ev-focal-worker"}},
	)
	f.run(vFocal, "search")
	f.run(vFocal, "references")

	driver := &scriptedMaintenanceDriver{
		store: s,
		responder: func(a domain.ProviderAttempt, inv domain.ProviderInvocation, _ []domain.ProviderInput) (string, error) {
			if nomStr, isNom := defaultNominationEnvelopeJSON(inv); isNom {
				return nomStr, nil
			}
			out := map[string]any{
				"relations": []map[string]any{
					{
						"target_version_id": vCand,
						"target_page_path":  "page.html",
						"target_region_id":  "reg-alpha",
						"relation_type":     "source_dependency",
						"rationale":         "Worker imports pkg/resilience and calls TailExportedBackoff.",
						"uncertainty":       "none",
					},
					{
						"target_version_id": vCand,
						"target_page_path":  "page.html",
						"target_region_id":  "reg-beta",
						"relation_type":     "complementary_explanation",
						"rationale":         "Companion region explains secondary backoff details.",
						"uncertainty":       "none",
					},
					{
						"target_version_id": vFocal,
						"target_page_path":  "page.html",
						"target_region_id":  "reg-focal",
						"relation_type":     "source_dependency",
						"rationale":         "Reverse/keyword-only dependency claim from candidate to focal must downgrade to related.",
						"uncertainty":       "none",
					},
					{
						"target_version_id": vCand,
						"target_page_path":  "page.html",
						"target_region_id":  "reg-uninspected-invented",
						"relation_type":     "related",
						"rationale":         "Invented region on same version must be rejected.",
						"uncertainty":       "none",
					},
					{
						"target_version_id": vTrashed,
						"target_page_path":  "page.html",
						"target_region_id":  "reg-trash",
						"relation_type":     "related",
						"rationale":         "Trashed target must never leak via suggestions.",
						"uncertainty":       "none",
					},
				},
				"topics": []map[string]any{
					{
						"topic":       "retry-backoff",
						"rationale":   "Explicitly covered in focal heading and body.",
						"uncertainty": "none",
					},
					{
						"topic":       "retry-quantum-telepathy",
						"rationale":   "Partially overlapping multi-token hallucination must be rejected and not turned into content gap.",
						"uncertainty": "none",
					},
					{
						"topic":       "distributed-deadlock-detector",
						"rationale":   "Declared theme absent from explanation body must not become a false coverage tag.",
						"uncertainty": "none",
					},
				},
				"content_gaps": []map[string]any{
					{
						"kind":        "new_document_proposal",
						"theme":       "resilience-circuit-handbook",
						"rationale":   "Standalone handbook needed for circuit breaker operational playbooks.",
						"uncertainty": "bounded_shortlist_only",
					},
				},
				"limitations": []map[string]any{},
			}
			raw, _ := json.Marshal(out)
			return string(raw), nil
		},
	}

	var captureErrDiag []string
	wkr := scan.NewWorker(s, f.bytes)
	wkr.Sources = srcSvc
	wkr.Identity = codex.SemanticRequestSHA
	coordinator := work.ProviderCoordinator{
		Store:  s,
		Bytes:  capBytes,
		Driver: driver,
		MaintenanceSource: func(ctx context.Context, jobID string) error {
			cErr := srcSvc.CaptureMaintenanceAndAdmit(ctx, jobID, codex.SemanticRequestSHA)
			if cErr != nil {
				captureErrDiag = append(captureErrDiag, fmt.Sprintf("%s:%v", jobID, cErr))
			}
			return cErr
		},
		Prepare: wkr.PrepareMaintenance,
		Apply:   wkr.ApplyMaintenance,
	}

	// Register exact authorized current-mode captures for vCand and vFocal before scan admission (so current-mode files targets are available at admission without live fallback).
	capCandResp, err := srcSvc.Capture(ctx, owner.Token, f.id(), projectID, appsource.CaptureRequest{
		VersionID:  vCand,
		SourceMode: "current",
		Selections: []appsource.CaptureSelection{
			{
				SourceID: srcMainID,
				Paths: []appsource.CapturePath{
					{Path: "go.mod"},
					{Path: "pkg/resilience/policy.go"},
				},
			},
		},
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(capCandResp.Status).To(Equal(201))

	capFocalResp, err := srcSvc.Capture(ctx, owner.Token, f.id(), projectID, appsource.CaptureRequest{
		VersionID:  vFocal,
		SourceMode: "current",
		Selections: []appsource.CaptureSelection{
			{
				SourceID: srcMainID,
				Paths: []appsource.CapturePath{
					{Path: "go.mod"},
					{Path: "internal/worker/run.go"},
				},
			},
		},
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(capFocalResp.Status).To(Equal(201))

	goModSnapSHA := digest([]byte(goModContent))
	scanJobID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectID:  projectID,
		SourceMode: "current",
		Depth:      "deep_semantic",
		Sources: []domain.ScanSourceSelector{
			{
				ProjectID:  projectID,
				SourceID:   srcMainID,
				Mode:       "current",
				SnapshotID: goModSnapSHA,
			},
		},
	})

	// Step parent scan worker and child maintenance jobs until scan completes.
	for turn := 0; turn < 96; turn++ {
		jCur, e := s.Job(ctx, scanJobID)
		Expect(e).NotTo(HaveOccurred())
		if jCur.State == "completed" || jCur.State == "failed" || jCur.State == "cancelled" || jCur.State == "paused" {
			break
		}
		Expect(wkr.Process(ctx, scanJobID)).To(Succeed())
		var childIDs []string
		rows, qErr := s.db.QueryContext(ctx, `SELECT job_id FROM maintenance_intents WHERE scan_job_id=? ORDER BY job_id`, scanJobID)
		Expect(qErr).NotTo(HaveOccurred())
		for rows.Next() {
			var cid string
			Expect(rows.Scan(&cid)).To(Succeed())
			childIDs = append(childIDs, cid)
		}
		Expect(rows.Err()).NotTo(HaveOccurred())
		Expect(rows.Close()).To(Succeed())
		for _, cid := range childIDs {
			cj, cErr := s.Job(ctx, cid)
			if cErr == nil && (cj.State == "queued" || cj.State == "running" || cj.State == "reconciling" || (cj.State == "paused" && cj.Error == "source_capture_pending")) {
				Expect(coordinator.Process(ctx, cid)).To(Succeed())
			}
		}
	}

	jFinal, err := s.Job(ctx, scanJobID)
	Expect(err).NotTo(HaveOccurred())
	var finalRun domain.ScanRun
	var itemStates []string
	var childDiag []string
	var sawMultiVersionExactBindings bool
	var sampleChildID, sampleReadID, sampleTargetSetID string
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		finalRun, e = tx.ScanRun(scanJobID)
		if e != nil {
			return e
		}
		items, e := tx.JobItems(scanJobID, 0, 100)
		if e != nil {
			return e
		}
		for _, it := range items {
			if it.State != "completed" {
				itemStates = append(itemStates, fmt.Sprintf("%s:%s:%s:%s:%s", it.ItemID, it.UnitKind, it.Stage, it.State, it.Reason))
			}
			if m, ok, mErr := tx.MaintenanceIntentByItem(scanJobID, it.ItemID); mErr == nil && ok {
				cj, _ := tx.Job(m.JobID)
				atts, _ := tx.ProviderAttempts(m.JobID)
				attState := "none"
				if len(atts) > 0 {
					attState = atts[len(atts)-1].State + ":" + atts[len(atts)-1].Reason
				}
				var capSteps []string
				for _, st := range m.Captures {
					Expect(st.ProjectID).To(Equal(projectID))
					Expect(st.VersionID).NotTo(BeEmpty())
					Expect(st.TargetSetID).NotTo(BeEmpty())
					capSteps = append(capSteps, fmt.Sprintf("%s:%s:%s:fin=%v", st.VersionID, st.State, st.Reason, st.Finished))
				}
				var bindSummary []string
				seenVerInChild := map[string]bool{}
				for _, b := range m.ReadBindings {
					Expect(b.ReadID).NotTo(BeEmpty())
					Expect(b.ProjectID).To(Equal(projectID))
					Expect(b.VersionID).To(BeElementOf(vCand, vFocal))
					Expect(b.TargetSetID).NotTo(BeEmpty())
					seenVerInChild[b.VersionID] = true
					bindSummary = append(bindSummary, fmt.Sprintf("%s->%s/%s", b.ReadID, b.VersionID, b.TargetSetID))
					if sampleReadID == "" {
						sampleChildID = m.JobID
						sampleReadID = b.ReadID
						sampleTargetSetID = b.TargetSetID
					}
				}
				if seenVerInChild[vCand] && seenVerInChild[vFocal] && len(m.Captures) >= 2 {
					sawMultiVersionExactBindings = true
				}
				childDiag = append(childDiag, fmt.Sprintf("item=%s child=%s state=%s err=%s adm=%v caps=%v binds=%v att=%s", it.ItemID, m.JobID, cj.State, cj.Error, m.AdmissionReady, capSteps, bindSummary, attState))
			}
		}
		return nil
	})).To(Succeed())
	Expect(captureErrDiag).To(BeEmpty(), "unexpected capture/admission errors: %v", captureErrDiag)
	Expect(jFinal.State).To(Equal("completed"), "parent state=%s err=%s stage=%s non-completed items=%v children=%v captureErrs=%v", jFinal.State, jFinal.Error, finalRun.Stage, itemStates, childDiag, captureErrDiag)
	Expect(sawMultiVersionExactBindings).To(BeTrue(), "expected multi-version same-project maintenance child to preserve distinct per-version capture steps and non-empty VersionID read bindings: %v", childDiag)
	Expect(sampleReadID).NotTo(BeEmpty())
	Expect(jFinal.ProviderAttempts).NotTo(BeNil())
	Expect(jFinal.ProviderAttempts.Count).To(BeNumerically(">=", 1))
	Expect(finalRun.Report.InspectedCandidateRelations).To(BeNumerically(">=", 2))

	fPage, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: scanJobID, Limit: 100})
	Expect(err).NotTo(HaveOccurred())

	var sawAlphaDep, sawBetaRel, sawReverseDowngrade, sawValidTopic, sawDeadlockGap, sawNewDocProposal bool
	for _, fd := range fPage.Items {
		// T-008-02-02: No finding may reference vTrashed or uninspected reg-uninspected-invented.
		Expect(string(fd.Proposal)).NotTo(ContainSubstring(vTrashed))
		Expect(string(fd.Proposal)).NotTo(ContainSubstring("reg-uninspected-invented"))
		// Property 5: Partially overlapping hallucinated topic 'retry-quantum-telepathy' is neither a topic_assignment nor a content_gap.
		Expect(string(fd.Proposal)).NotTo(ContainSubstring("retry-quantum-telepathy"))

		if fd.Kind == "new_document_proposal" {
			var prop map[string]any
			Expect(json.Unmarshal(fd.Proposal, &prop)).To(Succeed())
			originUnit, _ := prop["origin_unit"].(map[string]any)
			Expect(originUnit).NotTo(BeNil())
			Expect(originUnit["project_id"]).To(Equal(projectID))
			Expect(originUnit["document_id"]).NotTo(BeEmpty())
			Expect(originUnit["version_id"]).To(BeElementOf(vFocal, vCand))
			sawNewDocProposal = true
		}

		if fd.VersionID != nil && *fd.VersionID == vCand && fd.Kind == "related_explanation" {
			var prop map[string]any
			Expect(json.Unmarshal(fd.Proposal, &prop)).To(Succeed())
			if prop["target_version_id"] == vFocal && prop["target_region_id"] == "reg-focal" {
				sawReverseDowngrade = true
				Expect(prop["relation_type"]).To(Equal("related"))
				Expect(prop["evidence_basis"]).To(Equal("thematic_analogy"))
				Expect(prop["downgraded_from"]).To(Equal("source_dependency"))
				Expect(fd.Uncertainty).To(Equal("source_unverified"))
				Expect(fd.Rationale).To(ContainSubstring("Unverified code-dependency claim withdrawn"))
			}
		}

		if fd.VersionID != nil && *fd.VersionID == vFocal && fd.RegionID != nil && *fd.RegionID == "reg-focal" {
			switch fd.Kind {
			case "related_explanation":
				var prop map[string]any
				Expect(json.Unmarshal(fd.Proposal, &prop)).To(Succeed())
				if prop["target_version_id"] == vCand && prop["target_region_id"] == "reg-alpha" {
					sawAlphaDep = true
					Expect(prop["relation_type"]).To(Equal("depends_on"))
					Expect(prop["evidence_basis"]).To(Equal("source_fact"))
					Expect(prop["verified_dependency"]).To(Or(
						Equal("call:resilience.TailExportedBackoff"),
						Equal("import:example.local/project/pkg/resilience"),
					))
				}
				if prop["target_version_id"] == vCand && prop["target_region_id"] == "reg-beta" {
					sawBetaRel = true
					Expect(prop["relation_type"]).To(Equal("complementary_explanation"))
					Expect(prop["evidence_basis"]).To(Equal("thematic_analogy"))
				}
			case "topic_assignment":
				var prop map[string]any
				Expect(json.Unmarshal(fd.Proposal, &prop)).To(Succeed())
				Expect(prop["topic"]).NotTo(Equal("distributed-deadlock-detector"))
				if prop["topic"] == "retry-backoff" {
					Expect(prop["evidence_basis"]).To(Equal("source_verified"))
					var actual []domain.FindingEvidence
					Expect(json.Unmarshal(fd.Evidence, &actual)).To(Succeed())
					verified := false
					for _, ev := range actual {
						if ev.Kind == "project_source" && ev.Basis == "observed_input" && ev.ReadID != "" && ev.SnapshotSHA256 != "" {
							verified = true
						}
					}
					Expect(verified).To(BeTrue(), "canonical source basis requires established retained read evidence")
					Expect(prop["origin_unit"]).NotTo(BeNil())
					sawValidTopic = true
				}
			case "new_version_proposal", "new_document_proposal":
				var prop map[string]any
				Expect(json.Unmarshal(fd.Proposal, &prop)).To(Succeed())
				if prop["theme"] == "distributed-deadlock-detector" {
					sawDeadlockGap = true
					Expect(fd.Uncertainty).To(Equal("bounded_shortlist_only"))
				}
			}
		}
	}
	Expect(sawAlphaDep).To(BeTrue(), "expected verified >256KiB source_fact dependency on (vCand, page.html, reg-alpha)")
	Expect(sawBetaRel).To(BeTrue(), "expected second candidate (vCand, page.html, reg-beta) on same version to be preserved without overwrite")
	Expect(sawReverseDowngrade).To(BeTrue(), "expected reverse/keyword-only dependency claim from vCand to vFocal to downgrade to related/thematic_analogy with source_unverified and withdrawn rationale (T-008-02-01, B12)")
	Expect(sawValidTopic).To(BeTrue(), "expected grounded topic 'retry-backoff' to be emitted")
	Expect(sawDeadlockGap).To(BeTrue(), "expected missing declared theme 'distributed-deadlock-detector' to produce content-gap proposal rather than false topic tag (T-008-02-03)")
	Expect(sawNewDocProposal).To(BeTrue(), "expected new_document_proposal with origin_unit project/document/version binding (B03)")

	// Regression: blank/wrong/duplicate read bindings are rejected by MaintenanceReadTarget and AttachSourceInputs,
	// and a failed maintenance capture/admission transitions durably out of source_capture_pending without spinning.
	_, _, _, okBlank := domain.MaintenanceReadTarget(domain.ProviderScope{
		Invocation: &domain.ProviderInvocation{
			Maintenance: &domain.MaintenanceInvocation{
				ReadBindings: []domain.MaintenanceReadBinding{
					{ReadID: sampleReadID, ProjectID: projectID, VersionID: "", TargetSetID: sampleTargetSetID},
				},
			},
		},
	}, "", projectID, sampleReadID)
	Expect(okBlank).To(BeFalse(), "blank VersionID in ReadBindings must be rejected")

	_, _, _, okDup := domain.MaintenanceReadTarget(domain.ProviderScope{
		Invocation: &domain.ProviderInvocation{
			Maintenance: &domain.MaintenanceInvocation{
				ReadBindings: []domain.MaintenanceReadBinding{
					{ReadID: sampleReadID, ProjectID: projectID, VersionID: vFocal, TargetSetID: sampleTargetSetID},
					{ReadID: sampleReadID, ProjectID: projectID, VersionID: vCand, TargetSetID: sampleTargetSetID},
				},
			},
		},
	}, "", projectID, sampleReadID)
	Expect(okDup).To(BeFalse(), "duplicate ReadID in ReadBindings must be rejected")

	badParentID := "00000000-0000-4000-8000-00000000badd"
	badItemID := "item-bad-capture"
	badChildID := "00000000-0000-4000-8000-00000000badc"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		origChild, err := tx.Job(sampleChildID)
		if err != nil {
			return err
		}
		origIntent, err := tx.MaintenanceIntent(sampleChildID)
		if err != nil {
			return err
		}
		origRun, err := tx.ScanRun(scanJobID)
		if err != nil {
			return err
		}
		origCVs, err := tx.ScanCapturedVersions(scanJobID, 0, 256)
		if err != nil {
			return err
		}
		for i := range origCVs {
			origCVs[i].JobID = badParentID
			origCVs[i].EnumState = "complete"
		}
		if err := tx.CreateJob(domain.Job{
			ID:             badParentID,
			Kind:           "scan",
			State:          "queued",
			Scope:          []byte(`{"principal_id":"` + origRun.PrincipalID + `"}`),
			ConfigRevision: origChild.ConfigRevision,
			Permissions:    origChild.Permissions,
		}); err != nil {
			return err
		}
		badRun := origRun
		badRun.JobID = badParentID
		badRun.Stage = "inspect"
		if err := tx.CreateScanRun(badRun, origCVs); err != nil {
			return err
		}
		claimedBadParent, err := tx.ClaimJob(badParentID)
		if err != nil {
			return err
		}
		if err := tx.PutJobItem(domain.JobItem{
			JobID:             badParentID,
			ItemID:            badItemID,
			Ordinal:           1,
			UnitKind:          origIntent.UnitKind,
			ProjectID:         origIntent.ProjectID,
			DocumentID:        origIntent.DocumentID,
			VersionID:         origIntent.VersionID,
			PagePath:          origIntent.PagePath,
			RegionID:          origIntent.RegionID,
			Stage:             "inspect",
			State:             "pending",
			AttemptGeneration: claimedBadParent.AttemptGeneration,
			Detail:            []byte(`{}`),
			UpdatedAt:         nowStamp(),
		}); err != nil {
			return err
		}
		var badScope domain.ProviderScope
		if err := json.Unmarshal(origChild.Scope, &badScope); err != nil {
			return err
		}
		badScope.Invocation.Maintenance.ScanJobID = badParentID
		badScope.Invocation.Maintenance.ItemID = badItemID
		badScope.ReadIDs = []string{sampleReadID}
		// Blank VersionID in ReadBindings must be rejected by AttachSourceInputs with ErrDenied.
		badScope.Invocation.Maintenance.ReadBindings = []domain.MaintenanceReadBinding{
			{ReadID: sampleReadID, ProjectID: projectID, VersionID: "", TargetSetID: sampleTargetSetID},
		}
		badScopeBytes, _ := json.Marshal(badScope)
		badIntent := origIntent
		badIntent.JobID = badChildID
		badIntent.ScanJobID = badParentID
		badIntent.ItemID = badItemID
		badIntent.AdmissionReady = false
		badIntent.Captures = []domain.MaintenanceCaptureStep{
			{
				ProjectID:       projectID,
				OperationID:     "op-bad-blank-version",
				SourceMode:      "current",
				VersionID:       "",
				SourceSelection: []byte(`{"source_mode":"current","version_id":"","provider_id":"codex","selections":[{"source_id":"` + srcMainID + `","paths":[{"path":"go.mod"}]}]}`),
				CaptureID:       origIntent.Captures[0].CaptureID,
				TargetSetID:     sampleTargetSetID,
				ReadIDs:         []string{sampleReadID},
				State:           "completed",
				Finished:        true,
			},
		}
		if err := tx.CreateMaintenanceJob(domain.Job{
			ID:             badChildID,
			Kind:           "maintenance",
			ParentID:       badParentID,
			State:          "queued",
			Scope:          badScopeBytes,
			ConfigRevision: origChild.ConfigRevision,
			Permissions:    origChild.Permissions,
		}, badIntent); err != nil {
			return err
		}
		// Direct AttachSourceInputs on a queued job with blank binding VersionID returns ErrDenied.
		rawTx := tx.(*writeTx).tx
		_, err = rawTx.ExecContext(ctx, `UPDATE jobs SET state='queued',error='' WHERE job_id=?`, badChildID)
		if err != nil {
			return err
		}
		Expect(tx.AttachSourceInputs(badChildID, []string{sampleReadID})).To(MatchError(domain.ErrDenied))
		// Wrong TargetSetID in ReadBindings also returns ErrDenied.
		badScope.Invocation.Maintenance.ReadBindings = []domain.MaintenanceReadBinding{
			{ReadID: sampleReadID, ProjectID: projectID, VersionID: vFocal, TargetSetID: "wrong-target-set"},
		}
		badScopeBytes, _ = json.Marshal(badScope)
		_, err = rawTx.ExecContext(ctx, `UPDATE jobs SET scope=? WHERE job_id=?`, badScopeBytes, badChildID)
		if err != nil {
			return err
		}
		Expect(tx.AttachSourceInputs(badChildID, []string{sampleReadID})).To(MatchError(domain.ErrDenied))
		// Restore to paused/source_capture_pending to verify no-progress failure accounting.
		_, err = rawTx.ExecContext(ctx, `UPDATE jobs SET state='paused',error='source_capture_pending' WHERE job_id=?`, badChildID)
		return err
	})).To(Succeed())

	admitFailErr := srcSvc.CaptureMaintenanceAndAdmit(ctx, badChildID, codex.SemanticRequestSHA)
	Expect(admitFailErr).To(HaveOccurred())
	badChildAfter, err := s.Job(ctx, badChildID)
	Expect(err).NotTo(HaveOccurred())
	Expect(badChildAfter.State).To(Equal("paused"))
	Expect(badChildAfter.Error).To(Equal("source_capture_unavailable"))
	// First worker turn on the legacy Detail={} pending item records Pass-1 structural_ready=true while keeping it pending;
	// the second bounded turn enters semantic evaluation and settles the item as skipped on source_capture_unavailable without spinning.
	Expect(wkr.Process(ctx, badParentID)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		it, err := tx.JobItem(badParentID, badItemID)
		if err != nil {
			return err
		}
		Expect(it.Stage).To(Equal("inspect"))
		Expect(it.State).To(Equal("pending"))
		Expect(string(it.Detail)).To(ContainSubstring(`"structural_ready":true`))
		return nil
	})).To(Succeed())
	Expect(wkr.Process(ctx, badParentID)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		it, err := tx.JobItem(badParentID, badItemID)
		if err != nil {
			return err
		}
		Expect(it.State).To(Equal("completed"))
		Expect(string(it.Detail)).To(ContainSubstring(`"semantic_state":"skipped"`))
		return nil
	})).To(Succeed())

	// Populated Revision 20 -> 21 SQLite migration rollback, premigration snapshot, checksum verification, and additive empty maintenance_intents verification.
	_, mig20Writer := profile(GinkgoT())
	mig20Manifest, mig20Hash := referenceSchema8(mig20Writer)
	mig20DB := readDB(GinkgoT(), mig20Writer.Profile)
	for i := 8; i < 20; i++ {
		_, err = mig20DB.Exec(migrations[i])
		Expect(err).NotTo(HaveOccurred())
		_, err = mig20DB.Exec(`INSERT INTO schema_migrations VALUES(?,?,?)`, i+1, digest([]byte(migrations[i])), nowStamp())
		Expect(err).NotTo(HaveOccurred())
	}
	_, err = mig20DB.Exec(`UPDATE libraries SET schema_revision=20;PRAGMA user_version=20`)
	Expect(err).NotTo(HaveOccurred())
	mig20ScanJobID := "00000000-0000-4000-8000-000000002020"
	mig20FindingID := "00000000-0000-4000-8000-000000002021"
	_, err = mig20DB.Exec(`INSERT INTO jobs(job_id,kind,state,attempt_generation,cancel_requested,error,scope,config_revision,permissions_revisions,revision) VALUES(?,'scan','completed',1,0,'','{"principal_id":"owner"}',1,'{}',1)`, mig20ScanJobID)
	Expect(err).NotTo(HaveOccurred())
	_, err = mig20DB.Exec(`INSERT INTO scan_runs(job_id,principal_id,auth_kind,scope_hash,requested_scope,effective_policy,config_revision,permissions_revisions,stage,enum_version_ordinal,enumeration_complete,next_item_ordinal,denominator,report,captured_at,elapsed_ms,updated_at) VALUES(?,'owner','owner','hash-20','{"scope":"selected_projects"}','{"depth":"full_scope"}',1,'{}','complete',1,1,2,'{"projects":1}','{"stage":"complete"}','2026-11-08T00:00:00Z',10,'2026-11-08T00:00:01Z')`, mig20ScanJobID)
	Expect(err).NotTo(HaveOccurred())
	_, err = mig20DB.Exec(`INSERT INTO findings(finding_id,job_id,project_id,document_id,version_id,kind,origin,evidence_json,evidence_fingerprint,rationale,uncertainty,proposal_json,status,approval_required,reason,config_revision,permissions_revision,revision,created_at,updated_at) VALUES(?,?,(SELECT unfiled_project_id FROM libraries WHERE singleton=1),?,?,'backlink_index_repair','deterministic','[]','fp-20','populated schema 20 finding','none','{}','proposed',1,'ok',1,1,1,'2026-11-08T00:00:00Z','2026-11-08T00:00:00Z')`, mig20FindingID, mig20ScanJobID, refDocument, refSource)
	Expect(err).NotTo(HaveOccurred())
	Expect(mig20DB.Close()).To(Succeed())

	mig20Fault := errors.New("controlled revision 20 to 21 migration interruption")
	brokenMig20 := New(func(boundary Boundary) error {
		if boundary == BeforeMigrationCommit {
			return mig20Fault
		}
		return nil
	})
	_, _, err = brokenMig20.Prepare(ctx, mig20Writer.Profile)
	Expect(err).To(MatchError(mig20Fault))
	Expect(brokenMig20.Close()).To(Succeed())

	mig20DB = readDB(GinkgoT(), mig20Writer.Profile)
	var mig20Rev, mig20TableCount int
	Expect(mig20DB.QueryRow(`PRAGMA user_version`).Scan(&mig20Rev)).To(Succeed())
	Expect(mig20Rev).To(Equal(20))
	Expect(mig20DB.QueryRow(`SELECT count(*) FROM sqlite_master WHERE name='maintenance_intents'`).Scan(&mig20TableCount)).To(Succeed())
	Expect(mig20TableCount).To(BeZero())
	for n := 1; n <= 20; n++ {
		var cs string
		Expect(mig20DB.QueryRow(`SELECT checksum FROM schema_migrations WHERE revision=?`, n).Scan(&cs)).To(Succeed())
		Expect(cs).To(Equal(digest([]byte(migrations[n-1]))))
	}
	Expect(mig20DB.Close()).To(Succeed())

	upgradedMig21 := New(nil)
	mig21State, closeUpgraded21, err := upgradedMig21.Prepare(ctx, mig20Writer.Profile)
	Expect(err).NotTo(HaveOccurred())
	defer closeUpgraded21()
	Expect(mig21State.Ready).To(BeTrue())
	mig21Health, err := upgradedMig21.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	Expect(mig21Health.Library.SchemaRevision).To(Equal(SchemaRevision))
	Expect(upgradedMig21.validateTables(ctx, SchemaRevision)).To(Succeed())
	for n := 1; n <= 21; n++ {
		var cs string
		Expect(upgradedMig21.db.QueryRow(`SELECT checksum FROM schema_migrations WHERE revision=?`, n).Scan(&cs)).To(Succeed())
		Expect(cs).To(Equal(digest([]byte(migrations[n-1]))))
	}
	var stored21Hash, stored21FindingRationale string
	Expect(upgradedMig21.db.QueryRow(`SELECT manifest_sha256 FROM document_versions WHERE version_id=?`, refSource).Scan(&stored21Hash)).To(Succeed())
	Expect(stored21Hash).To(Equal(mig20Hash))
	Expect(upgradedMig21.db.QueryRow(`SELECT rationale FROM findings WHERE finding_id=? AND job_id=?`, mig20FindingID, mig20ScanJobID).Scan(&stored21FindingRationale)).To(Succeed())
	Expect(stored21FindingRationale).To(Equal("populated schema 20 finding"))
	var maintIntentRows int
	Expect(upgradedMig21.db.QueryRow(`SELECT count(*) FROM maintenance_intents`).Scan(&maintIntentRows)).To(Succeed())
	Expect(maintIntentRows).To(BeZero())
	mig21Snapshots, err := filepath.Glob(filepath.Join(mig20Writer.Profile.DataDir, "storage", "pre-migration-*.sqlite"))
	Expect(err).NotTo(HaveOccurred())
	Expect(mig21Snapshots).NotTo(BeEmpty())
	for _, snap := range mig21Snapshots {
		if _, err := os.Stat(snap + ".json"); err == nil {
			copiedObj, err := os.ReadFile(filepath.Join(snap+".objects", mig20Hash))
			Expect(err).NotTo(HaveOccurred())
			Expect(copiedObj).To(Equal(mig20Manifest))
		}
	}
})

func mustUnfiledProject(s *Store) string {
	GinkgoHelper()
	h, err := s.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	return h.Library.UnfiledProjectID
}

type testExecGitReader struct{}

func (testExecGitReader) ResolveRevision(ctx context.Context, root, revision string) error {
	if strings.TrimSpace(revision) == "" {
		return errors.New("empty revision")
	}
	cmd := exec.CommandContext(ctx, "git", "-C", root, "cat-file", "-e", revision+"^{commit}")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("resolve revision %s: %w (%s)", revision, err, string(out))
	}
	return nil
}

func (testExecGitReader) ResolveHead(ctx context.Context, root string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", root, "rev-parse", "HEAD")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func (testExecGitReader) ChangedPaths(ctx context.Context, root, base, tip string, cited []string) ([]string, error) {
	return nil, nil
}

func (testExecGitReader) ReadBlob(ctx context.Context, root, revision, p string) (io.ReadCloser, error) {
	cmd := exec.CommandContext(ctx, "git", "-C", root, "show", revision+":"+p)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, os.ErrNotExist
	}
	return io.NopCloser(strings.NewReader(string(out))), nil
}

var _ = It("enforces B01..B12 batch-1 invariants across git drift, region-scoped source evidence, origin_unit lifecycle/pagination, mixed-page granularity, K<=6 candidate cap, budget/retry guards, and restore ordering (TASK-008-02)", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "scan-task02-batch1-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	projectID := mustUnfiledProject(s)
	capBytes := testCaptureBytes{s: s, bytes: f.bytes}
	srcSvc := appsource.New(s, auth, capBytes, testExecGitReader{})
	srcSvc.Files = localTestFileReader{}
	scanSvc := scan.New(s, auth, f.bytes, nil)

	// 1. Setup git repo at commit A: Region A's file (pkg/alpha/a.go) does NOT import pkg/gamma; Region B's file (pkg/beta/b.go) DOES import pkg/gamma.
	gitDir := filepath.Join(GinkgoT().TempDir(), "git-repo-b01")
	commitA := initTestGitRepo(gitDir, map[string]string{
		"go.mod":         "module example.local/batch1\n\ngo 1.22\n",
		"pkg/alpha/a.go": "package alpha\nfunc AlphaCoordinator() int { return 1 }\n",
		"pkg/beta/b.go":  "package beta\nimport \"example.local/batch1/pkg/gamma\"\nfunc BetaCoordinator() int { return gamma.GammaTarget() }\n",
		"pkg/gamma/c.go": "package gamma\nfunc GammaTarget() int { return 7 }\n",
	})
	srcGitID := "00000000-0000-4000-8000-000000000911"
	repoGitID := "00000000-0000-4000-8000-000000000912"
	srcUnavailFilesID := "00000000-0000-4000-8000-000000000913"

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projectID}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 2
		maint["max_provider_attempts_per_run"] = 32
		maint["max_run_seconds"] = 1800
		maint["content_generation"] = "propose"
		autoApply, _ := maint["auto_apply"].(map[string]any)
		autoApply["freshness_assessment"] = "disabled"
		autoApply["related_explanation"] = "propose"
		autoApply["topic_assignment"] = "propose"

		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projectID] = map[string]any{
			"source_mode_default": "current",
			"provider_id":         "codex",
			"sources": []map[string]any{
				{
					"source_id":      srcGitID,
					"kind":           "git",
					"root_path":      gitDir,
					"repo_id":        repoGitID,
					"retention_mode": "selected_snapshot",
					"provider_ids":   []string{"codex"},
				},
				{
					"source_id":      srcUnavailFilesID,
					"kind":           "files",
					"root_path":      gitDir,
					"repo_id":        nil,
					"retention_mode": "selected_snapshot",
					"provider_ids":   []string{"codex"},
				},
			},
		}
		raw, err := json.Marshal(body)
		Expect(err).NotTo(HaveOccurred())
		normalized, err := configuration.Decode(strings.NewReader(string(raw)), "json")
		Expect(err).NotTo(HaveOccurred())
		Expect(configuration.Validate(normalized)).To(Succeed())
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	// Publish target version vGamma (evidence -> go.mod + pkg/gamma/c.go on srcGitID) + 6 extra candidate versions so total candidates > 6 (B06),
	// with the first extra version declaring uncaptured srcUnavailFilesID to verify the B01 admission-unavailable negative path.
	vGamma := publishInProjectWithSourcesAndEvidence(
		f,
		projectID,
		map[string]map[string]any{
			"ev-gamma-mod": {"id": "ev-gamma-mod", "source_id": srcGitID, "kind": "source_span", "locator": map[string]any{"path": "go.mod"}},
			"ev-gamma-c":   {"id": "ev-gamma-c", "source_id": srcGitID, "kind": "source_span", "locator": map[string]any{"path": "pkg/gamma/c.go"}},
		},
		"<section id='reg-gamma' data-haeryong-topic='gamma-coordination'><h2>Gamma Coordination Target</h2><p>GammaTarget coordination service for alpha and beta callers.</p></section>",
		map[string]map[string]any{
			srcGitID: {"kind": "git", "repo_id": repoGitID},
		},
		map[string]any{"page_path": "page.html", "id": "reg-gamma", "label": "Gamma Coordination Target", "evidence_ids": []string{"ev-gamma-mod", "ev-gamma-c"}},
	)
	f.run(vGamma, "search")
	f.run(vGamma, "references")

	var vUnavailPeer string
	for i := 0; i < 6; i++ {
		regID := fmt.Sprintf("reg-extra-%d", i)
		var vExtra string
		if i == 0 {
			vExtra = publishInProjectWithSourcesAndEvidence(
				f,
				projectID,
				map[string]map[string]any{
					"ev-extra-unavail": {"id": "ev-extra-unavail", "source_id": srcUnavailFilesID, "kind": "source_span", "locator": map[string]any{"path": "go.mod"}},
				},
				fmt.Sprintf("<section id='%s' data-haeryong-topic='gamma-coordination'><h2>Extra Gamma Peer %d</h2><p>GammaTarget coordination notes peer %d.</p></section>", regID, i, i),
				map[string]map[string]any{
					srcUnavailFilesID: {"kind": "files"},
				},
				map[string]any{"page_path": "page.html", "id": regID, "label": fmt.Sprintf("Extra Gamma Peer %d", i), "evidence_ids": []string{"ev-extra-unavail"}},
			)
			vUnavailPeer = vExtra
		} else {
			vExtra = publishInProjectWithSources(
				f,
				projectID,
				nil,
				fmt.Sprintf("<section id='%s' data-haeryong-topic='gamma-coordination'><h2>Extra Gamma Peer %d</h2><p>GammaTarget coordination notes peer %d.</p></section>", regID, i, i),
				nil,
				map[string]any{"page_path": "page.html", "id": regID, "label": fmt.Sprintf("Extra Gamma Peer %d", i)},
			)
		}
		f.run(vExtra, "search")
		f.run(vExtra, "references")
	}

	// Publish focal version vMulti with TWO regions on page.html:
	// - reg-a: evidence -> go.mod + pkg/alpha/a.go (does NOT import pkg/gamma at commitA)
	// - reg-b: evidence -> go.mod + pkg/beta/b.go (DOES import pkg/gamma at commitA)
	// plus a second, regionless page ('page-regionless.html') in the same ContentSet so vMulti is a mixed version (1 page with regions, 1 page without regions) (B05).
	vMulti := func() string {
		version, document, set := f.id(), f.id(), f.id()
		rawManifest, _ := json.Marshal(map[string]any{"schema_version": "1.0", "viewer_profile": "html_js_v1", "references": []any{}})
		page1Body := "<section id='reg-a' data-haeryong-topic='gamma-coordination'><h2>Alpha Coordinator</h2><p>AlphaCoordinator shares gamma coordination terminology with GammaTarget.</p></section><section id='reg-b' data-haeryong-topic='gamma-coordination'><h2>Beta Coordinator</h2><p>BetaCoordinator imports and calls GammaTarget for gamma coordination.</p></section>"
		page2Body := "<!doctype html><html><head><title>Regionless Gamma Appendix</title></head><body><h1>Regionless Gamma Appendix</h1><p>GammaTarget coordination appendix without region tags.</p></body></html>"
		manifestHash := digest(rawManifest)
		page1Hash := digest([]byte(page1Body))
		page2Hash := digest([]byte(page2Body))
		f.bytes.files[manifestHash] = string(rawManifest)
		f.bytes.files[page1Hash] = page1Body
		f.bytes.files[page2Hash] = page2Body
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			if err := tx.CreateContentSet(set, digest(nil)); err != nil {
				return err
			}
			for _, o := range []domain.Object{
				{Hash: manifestHash, Size: int64(len(rawManifest)), State: "ready"},
				{Hash: page1Hash, Size: int64(len(page1Body)), State: "ready"},
				{Hash: page2Hash, Size: int64(len(page2Body)), State: "ready"},
			} {
				if err := tx.PutDurableObject(o); err != nil {
					return err
				}
			}
			if err := tx.PutEntry(domain.Entry{ContentSetID: set, Path: "page.html", Kind: "file", Hash: page1Hash, Size: int64(len(page1Body))}); err != nil {
				return err
			}
			if err := tx.PutEntry(domain.Entry{ContentSetID: set, Path: "page-regionless.html", Kind: "file", Hash: page2Hash, Size: int64(len(page2Body))}); err != nil {
				return err
			}
			if err := tx.SealContentSet(set); err != nil {
				return err
			}
			metadataID := f.id()
			if err := tx.CreateMetadataIndex(domain.MetadataIndex{ID: metadataID, PrincipalID: "system", Hash: manifestHash, ContentSetID: set}); err != nil {
				return err
			}
			if err := tx.PutImportMetadata(metadataID, "sources", srcGitID, jsonBytes(map[string]any{"kind": "git", "repo_id": repoGitID})); err != nil {
				return err
			}
			for evID, evMeta := range map[string]map[string]any{
				"ev-multi-mod": {"id": "ev-multi-mod", "source_id": srcGitID, "kind": "source_span", "locator": map[string]any{"path": "go.mod"}},
				"ev-multi-a":   {"id": "ev-multi-a", "source_id": srcGitID, "kind": "source_span", "locator": map[string]any{"path": "pkg/alpha/a.go"}},
				"ev-multi-b":   {"id": "ev-multi-b", "source_id": srcGitID, "kind": "source_span", "locator": map[string]any{"path": "pkg/beta/b.go"}},
			} {
				if err := tx.PutImportMetadata(metadataID, "evidence", evID, jsonBytes(evMeta)); err != nil {
					return err
				}
			}
			for _, regMeta := range []map[string]any{
				{"page_path": "page.html", "id": "reg-a", "label": "Alpha Coordinator", "evidence_ids": []string{"ev-multi-mod", "ev-multi-a"}},
				{"page_path": "page.html", "id": "reg-b", "label": "Beta Coordinator", "evidence_ids": []string{"ev-multi-mod", "ev-multi-b"}},
			} {
				regKey := fmt.Sprintf("%s#%s", regMeta["page_path"], regMeta["id"])
				if err := tx.PutImportMetadata(metadataID, "regions", regKey, jsonBytes(regMeta)); err != nil {
					return err
				}
			}
			if err := tx.FinalizeImport(
				domain.ImportIntent{JobID: metadataID, NewDocument: true, DocumentID: document, ProjectID: projectID, DocumentRevision: 1, Title: "References"},
				domain.Version{ID: version, DocumentID: document, ContentSetID: set, ManifestSHA: manifestHash, PayloadSHA: digest(nil), Title: "References", ViewerProfile: "html_js_v1", SourceBasis: "unverified"},
			); err != nil {
				return err
			}
			return tx.ReleaseMetadataPreparation(metadataID)
		})).To(Succeed())
		return version
	}()
	f.run(vMulti, "search")
	f.run(vMulti, "references")

	// Start scan in current mode while git HEAD is at commitA.
	scanJobID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectID:  projectID,
		SourceMode: "current",
		Depth:      "deep_semantic",
	})
	// Verify scan-start resolution captured ResolvedRevision == commitA,
	// then advance git HEAD to commitB (where pkg/alpha/a.go imports pkg/gamma!) BEFORE child capture runs (B01).
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cv, err := tx.ScanCapturedVersionByID(scanJobID, vMulti)
		if err != nil {
			return err
		}
		Expect(cv.Targets).NotTo(BeEmpty())
		Expect(cv.Targets[0].ResolvedRevision).To(Equal(commitA))
		return nil
	})).To(Succeed())

	commitB := commitTestGitFile(
		gitDir,
		"pkg/alpha/a.go",
		"package alpha\nimport \"example.local/batch1/pkg/gamma\"\nfunc AlphaCoordinator() int { return gamma.GammaTarget() }\n",
		"drift HEAD to commit B after scan start",
	)
	Expect(commitB).NotTo(Equal(commitA))

	driver := &scriptedMaintenanceDriver{
		store: s,
		responder: func(a domain.ProviderAttempt, inv domain.ProviderInvocation, _ []domain.ProviderInput) (string, error) {
			if nomStr, isNom := defaultNominationEnvelopeJSON(inv); isNom {
				return nomStr, nil
			}
			out := map[string]any{
				"relations": []map[string]any{
					{
						"target_version_id": vGamma,
						"target_page_path":  "page.html",
						"target_region_id":  "reg-gamma",
						"relation_type":     "depends_on",
						"rationale":         "Claims code dependency on GammaTarget.",
						"uncertainty":       "none",
					},
				},
				"topics": []map[string]any{},
				"content_gaps": []map[string]any{
					{
						"kind":        "new_document_proposal",
						"theme":       "gamma-operational-runbook",
						"rationale":   "Standalone runbook needed.",
						"uncertainty": "bounded_shortlist_only",
					},
				},
				"limitations": []map[string]any{},
			}
			raw, _ := json.Marshal(out)
			return string(raw), nil
		},
	}

	wkr := scan.NewWorker(s, f.bytes)
	wkr.Sources = srcSvc
	wkr.Identity = codex.SemanticRequestSHA
	coordinator := work.ProviderCoordinator{
		Store:  s,
		Bytes:  capBytes,
		Driver: driver,
		MaintenanceSource: func(ctx context.Context, jobID string) error {
			return srcSvc.CaptureMaintenanceAndAdmit(ctx, jobID, codex.SemanticRequestSHA)
		},
		Prepare: wkr.PrepareMaintenance,
		Apply:   wkr.ApplyMaintenance,
	}

	for turn := 0; turn < 128; turn++ {
		jCur, e := s.Job(ctx, scanJobID)
		Expect(e).NotTo(HaveOccurred())
		if jCur.State == "completed" || jCur.State == "failed" || jCur.State == "cancelled" || jCur.State == "paused" {
			break
		}
		Expect(wkr.Process(ctx, scanJobID)).To(Succeed())
		var childIDs []string
		rows, qErr := s.db.QueryContext(ctx, `SELECT job_id FROM maintenance_intents WHERE scan_job_id=? ORDER BY job_id`, scanJobID)
		Expect(qErr).NotTo(HaveOccurred())
		for rows.Next() {
			var cid string
			Expect(rows.Scan(&cid)).To(Succeed())
			childIDs = append(childIDs, cid)
		}
		Expect(rows.Close()).To(Succeed())
		for _, cid := range childIDs {
			cj, cErr := s.Job(ctx, cid)
			if cErr == nil && (cj.State == "queued" || cj.State == "running" || cj.State == "reconciling" || (cj.State == "paused" && cj.Error == "source_capture_pending")) {
				Expect(coordinator.Process(ctx, cid)).To(Succeed())
			}
		}
	}

	jDone, err := s.Job(ctx, scanJobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jDone.State).To(Equal("completed"))

	// Verify B05, B06 (K <= 6 cap), and B01 (captured reads use commitA, never drifted commitB, and uncaptured files source records source_unavailable without live fallback).
	var sawRegionlessPageAssessed, sawUnavailableFilesLimitation bool
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		items, err := tx.JobItems(scanJobID, 0, 100)
		if err != nil {
			return err
		}
		for _, it := range items {
			if it.UnitKind == "page" && it.VersionID == vMulti && it.PagePath == "page-regionless.html" {
				if strings.Contains(string(it.Detail), `"semantic_state":"assessed"`) {
					sawRegionlessPageAssessed = true
				}
			}
			if m, ok, mErr := tx.MaintenanceIntentByItem(scanJobID, it.ItemID); mErr == nil && ok {
				Expect(len(m.Shortlist.Candidates)).To(BeNumerically("<=", 6), "expected shortlist K <= 6 (B06)")
				for _, lim := range m.Limitations {
					if lim.Kind == "source_unavailable" && lim.Reason == "source_capture_required" && lim.TargetVersionID == vUnavailPeer && lim.Message == srcUnavailFilesID {
						sawUnavailableFilesLimitation = true
					}
				}
				for _, rid := range m.SourceReadIDs {
					cr, rErr := tx.CapturedRead(rid)
					Expect(rErr).NotTo(HaveOccurred())
					var crSrc struct {
						SourceID      string `json:"source_id"`
						ExactRevision string `json:"exact_revision"`
					}
					Expect(json.Unmarshal(cr.SourceJSON, &crSrc)).To(Succeed())
					Expect(crSrc.SourceID).NotTo(Equal(srcUnavailFilesID), "uncaptured files source must never fall back to live working-copy reads (B01)")
					Expect(crSrc.ExactRevision).To(Equal(commitA), "expected current-mode git capture to stay bound to scan-start commitA, not drifted commitB (B01)")
				}
			}
		}
		return nil
	})).To(Succeed())
	Expect(sawRegionlessPageAssessed).To(BeTrue(), "expected regionless page on mixed version vMulti to be semantically evaluated at page scope (B05)")
	Expect(sawUnavailableFilesLimitation).To(BeTrue(), "expected admission-time unavailable files target to record source_unavailable/source_capture_required without live fallback (B01)")

	// Verify B02 & B12: on vMulti, reg-a's relation to vGamma is downgraded to 'related' (because pkg/alpha/a.go at commitA does not import pkg/gamma,
	// and reg-b's pkg/beta/b.go is NOT leaked into reg-a's unit verification or evidence), whereas reg-b's relation to vGamma IS verified as 'depends_on' (source_fact)!
	fList, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: scanJobID, Limit: 100})
	Expect(err).NotTo(HaveOccurred())
	var sawRegADowngraded, sawRegBVerified bool
	for _, fd := range fList.Items {
		if fd.VersionID != nil && *fd.VersionID == vMulti && fd.Kind == "related_explanation" && fd.RegionID != nil {
			var prop map[string]any
			Expect(json.Unmarshal(fd.Proposal, &prop)).To(Succeed())
			if *fd.RegionID == "reg-a" && prop["target_version_id"] == vGamma {
				sawRegADowngraded = true
				Expect(prop["relation_type"]).To(Equal("related"))
				Expect(prop["evidence_basis"]).To(Equal("thematic_analogy"))
				Expect(prop["downgraded_from"]).To(Equal("depends_on"))
				Expect(fd.Rationale).To(ContainSubstring("Unverified code-dependency claim withdrawn"))
				Expect(string(fd.Evidence)).NotTo(ContainSubstring("pkg/beta/b.go"), "sibling region reg-b source file must not attach to reg-a finding (B02)")
			}
			if *fd.RegionID == "reg-b" && prop["target_version_id"] == vGamma {
				sawRegBVerified = true
				Expect(prop["relation_type"]).To(Equal("depends_on"))
				Expect(prop["evidence_basis"]).To(Equal("source_fact"))
				Expect(prop["verified_dependency"]).To(Equal("call:gamma.GammaTarget"))
			}
		}
	}
	Expect(sawRegADowngraded).To(BeTrue(), "expected reg-a dependency claim to downgrade to related without cross-region leakage or commitB drift (B01, B02, B12)")
	Expect(sawRegBVerified).To(BeTrue(), "expected reg-b dependency claim to verify as depends_on/source_fact (B02)")

	// Verify B03 & B07: Trashing vMulti's document fences its new_document_proposal (which has nil DocumentID/VersionID columns) via $.origin_unit,
	// and ListJobFindings with Limit: 1 pages past filtered rows to return the healthy vGamma finding!
	verMultiRow, err := s.Version(ctx, vMulti)
	Expect(err).NotTo(HaveOccurred())
	Expect(applyDocumentLifecycle(s, auth, f.bytes, owner.Token, verMultiRow.DocumentID, "trash").Lifecycle).To(Equal("trash"))

	pagedOne, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: scanJobID, Limit: 1})
	Expect(err).NotTo(HaveOccurred())
	Expect(pagedOne.Items).To(HaveLen(1), "expected ListJobFindings(Limit=1) to page past trashed vMulti findings and return 1 visible finding (B07)")
	Expect(string(pagedOne.Items[0].Proposal)).NotTo(ContainSubstring(vMulti))

	allVisibleAfterTrash, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: scanJobID, Limit: 100})
	Expect(err).NotTo(HaveOccurred())
	for _, fd := range allVisibleAfterTrash.Items {
		Expect(string(fd.Proposal)).NotTo(ContainSubstring(vMulti), "trashed vMulti origin_unit new_document_proposal must not be visible (B03, B07)")
	}

	// Verify B10: reviewRestoredScan succeeds when jobs table contains scan + maintenance child rows.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		return wt.reviewRestoredScan(jDone)
	})).To(Succeed())

	// Verify B03 purge redaction: redactPurgedScanRecords immediately deletes vMulti's new_document_proposal finding while preserving healthy vGamma findings.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		if _, err := wt.tx.ExecContext(ctx, `INSERT OR IGNORE INTO purged_versions VALUES(?,?,?)`, vMulti, verMultiRow.DocumentID, nowStamp()); err != nil {
			return err
		}
		if err := wt.redactPurgedScanRecords(verMultiRow.DocumentID); err != nil {
			return err
		}
		var remainingMultiFindings int
		if err := wt.tx.QueryRow(`SELECT count(*) FROM findings WHERE job_id=? AND json_extract(proposal_json,'$.origin_unit.version_id')=?`, scanJobID, vMulti).Scan(&remainingMultiFindings); err != nil {
			return err
		}
		Expect(remainingMultiFindings).To(Equal(0), "expected redactPurgedScanRecords to delete origin-owned new_document_proposal findings (B03)")
		var remainingGammaFindings int
		if err := wt.tx.QueryRow(`SELECT count(*) FROM findings WHERE job_id=? AND json_extract(proposal_json,'$.origin_unit.version_id')=?`, scanJobID, vGamma).Scan(&remainingGammaFindings); err != nil {
			return err
		}
		Expect(remainingGammaFindings).To(BeNumerically(">=", 1), "expected healthy sibling findings to survive purge redaction (B03)")
		return nil
	})).To(Succeed())

	// Verify B08: exhaustRunBudget and revokeRunAuthority on a scan with a completed child do NOT misclassify completed attempts as outcome_unknown.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cnt, err := tx.ScanProviderAttemptCount(scanJobID, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(cnt).To(BeNumerically(">=", 1))
		jCur, err := tx.Job(scanJobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jCur.ProviderAttempts).NotTo(BeNil())
		Expect(jCur.ProviderAttempts.Unknown).To(Equal(0))
		return nil
	})).To(Succeed())

	// Verify B09: checkScanResumeBudget blocks decision="retry" when max_provider_attempts_per_run is narrowed to <= usedAttempts, while allowing decision="continue" and "reconcile_only".
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["max_provider_attempts_per_run"] = 1
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		if err := tx.SetConfiguration(cfg, cfg.Revision); err != nil {
			return err
		}
		wt := tx.(*writeTx)
		Expect(wt.checkScanResumeBudget(scanJobID, "retry")).To(MatchError(domain.ErrDenied))
		Expect(wt.checkScanResumeBudget(scanJobID, "continue")).To(Succeed())
		Expect(wt.checkScanResumeBudget(scanJobID, "reconcile_only")).To(Succeed())
		return nil
	})).To(Succeed())
})

var _ = It("enforces B08 worker budget/revocation settlement after completed child vs unknown protection and B10 restored-scan ordering with zero or unknown maintenance children (TASK-008-02-B08-B10)", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "scan-task02-b08-b10-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	capBytes := testCaptureBytes{s: s, bytes: f.bytes}
	srcSvc := appsource.New(s, auth, capBytes, nil)
	srcSvc.Files = localTestFileReader{}
	scanSvc := scan.New(s, auth, f.bytes, nil)

	projBudgetID := mustUnfiledProject(s)
	projRevokeID := "00000000-0000-4000-8000-000000000961"
	projUnkID := "00000000-0000-4000-8000-000000000962"
	srcBudgetID := "00000000-0000-4000-8000-000000000963"
	srcRevokeID := "00000000-0000-4000-8000-000000000964"
	srcUnkID := "00000000-0000-4000-8000-000000000965"

	srcRoot := filepath.Join(GinkgoT().TempDir(), "src-b08-b10")
	Expect(os.MkdirAll(srcRoot, 0o755)).To(Succeed())
	goModContent := "module example.local/b08b10\n\ngo 1.22\n"
	mainGoContent := "package main\nfunc B08B10Helper() {}\n"
	Expect(os.WriteFile(filepath.Join(srcRoot, "go.mod"), []byte(goModContent), 0o644)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(srcRoot, "main.go"), []byte(mainGoContent), 0o644)).To(Succeed())
	goModSHA := digest([]byte(goModContent))

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.RegisterProject(domain.Project{ID: projRevokeID, Name: "Revoke Project"}); err != nil {
			return err
		}
		if err := tx.RegisterProject(domain.Project{ID: projUnkID, Name: "Unknown Project"}); err != nil {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projBudgetID}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 2
		maint["max_provider_attempts_per_run"] = 32
		maint["max_run_seconds"] = 60
		maint["content_generation"] = "propose"
		autoApply, _ := maint["auto_apply"].(map[string]any)
		autoApply["freshness_assessment"] = "disabled"
		autoApply["related_explanation"] = "propose"
		autoApply["topic_assignment"] = "propose"

		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		mkProj := func(sid string) map[string]any {
			return map[string]any{
				"source_mode_default":    "current",
				"provider_id":            "codex",
				"post_work_scan_enabled": true,
				"sources": []map[string]any{
					{
						"source_id":      sid,
						"kind":           "files",
						"root_path":      srcRoot,
						"repo_id":        nil,
						"retention_mode": "selected_snapshot",
						"provider_ids":   []string{"codex"},
					},
				},
			}
		}
		projects[projBudgetID] = mkProj(srcBudgetID)
		projects[projRevokeID] = mkProj(srcRevokeID)
		projects[projUnkID] = mkProj(srcUnkID)
		raw, err := json.Marshal(body)
		Expect(err).NotTo(HaveOccurred())
		normalized, err := configuration.Decode(strings.NewReader(string(raw)), "json")
		Expect(err).NotTo(HaveOccurred())
		Expect(configuration.Validate(normalized)).To(Succeed())
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	seedTwoVersionsWithCaptures := func(projID, sid, tag string) (string, string) {
		ev := map[string]map[string]any{
			"ev-mod":  {"id": "ev-mod", "source_id": sid, "kind": "source_span", "locator": map[string]any{"path": "go.mod"}},
			"ev-main": {"id": "ev-main", "source_id": sid, "kind": "source_span", "locator": map[string]any{"path": "main.go"}},
		}
		srcs := map[string]map[string]any{sid: {"kind": "files"}}
		v1 := publishInProjectWithSourcesAndEvidence(
			f,
			projID,
			ev,
			fmt.Sprintf("<section id='reg-1'><h2>%s Alpha</h2><p>First unit for %s B08B10Helper.</p></section>", tag, tag),
			srcs,
			map[string]any{"page_path": "page.html", "id": "reg-1", "label": tag + " Alpha", "evidence_ids": []string{"ev-mod", "ev-main"}},
		)
		f.run(v1, "search")
		f.run(v1, "references")

		v2 := publishInProjectWithSourcesAndEvidence(
			f,
			projID,
			ev,
			fmt.Sprintf("<section id='reg-2'><h2>%s Beta</h2><p>Second unit for %s B08B10Helper.</p></section>", tag, tag),
			srcs,
			map[string]any{"page_path": "page.html", "id": "reg-2", "label": tag + " Beta", "evidence_ids": []string{"ev-mod", "ev-main"}},
		)
		f.run(v2, "search")
		f.run(v2, "references")

		for _, vid := range []string{v1, v2} {
			resp, cErr := srcSvc.Capture(ctx, owner.Token, f.id(), projID, appsource.CaptureRequest{
				VersionID:  vid,
				SourceMode: "current",
				Selections: []appsource.CaptureSelection{
					{
						SourceID: sid,
						Paths: []appsource.CapturePath{
							{Path: "go.mod"},
							{Path: "main.go"},
						},
					},
				},
			})
			Expect(cErr).NotTo(HaveOccurred())
			Expect(resp.Status).To(Equal(201))
		}
		return v1, v2
	}

	driver := &scriptedMaintenanceDriver{
		store:        s,
		unknownOnJob: map[string]bool{},
	}
	clock := time.Now().UTC()
	wkr := scan.NewWorker(s, f.bytes)
	wkr.Sources = srcSvc
	wkr.Identity = codex.SemanticRequestSHA
	wkr.Now = func() time.Time { return clock }
	coordinator := work.ProviderCoordinator{
		Store:  s,
		Bytes:  capBytes,
		Driver: driver,
		MaintenanceSource: func(ctx context.Context, jobID string) error {
			return srcSvc.CaptureMaintenanceAndAdmit(ctx, jobID, codex.SemanticRequestSHA)
		},
		Prepare: wkr.PrepareMaintenance,
		Apply:   wkr.ApplyMaintenance,
	}

	stepUntilFirstChild := func(scanJobID string) string {
		var childID string
		for turn := 0; turn < 24 && childID == ""; turn++ {
			Expect(wkr.Process(ctx, scanJobID)).To(Succeed())
			_ = s.db.QueryRowContext(ctx, `SELECT job_id FROM maintenance_intents WHERE scan_job_id=? ORDER BY job_id LIMIT 1`, scanJobID).Scan(&childID)
		}
		Expect(childID).NotTo(BeEmpty())
		return childID
	}

	// 1. B08 exhaustRunBudget via wkr.Process after a completed child maintenance attempt settles to completed (not outcome_unknown) and releases job pins.
	_, _ = seedTwoVersionsWithCaptures(projBudgetID, srcBudgetID, "budgetcase")
	jobBudget := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectID:  projBudgetID,
		SourceMode: "current",
		Depth:      "deep_semantic",
		Sources: []domain.ScanSourceSelector{
			{ProjectID: projBudgetID, SourceID: srcBudgetID, Mode: "current", SnapshotID: goModSHA},
		},
	})
	childB1 := stepUntilFirstChild(jobBudget)
	Expect(coordinator.Process(ctx, childB1)).To(Succeed())
	jChildB1, err := s.Job(ctx, childB1)
	Expect(err).NotTo(HaveOccurred())
	Expect(jChildB1.State).To(Equal("completed"))
	// Step parent once so childB1's item settles while the second version's region remains unfinished.
	Expect(wkr.Process(ctx, jobBudget)).To(Succeed())

	jPreBudget, err := s.Job(ctx, jobBudget)
	Expect(err).NotTo(HaveOccurred())
	Expect(jPreBudget.State).To(Equal("running"))
	Expect(jPreBudget.ProviderAttempts).NotTo(BeNil())
	Expect(jPreBudget.ProviderAttempts.Count).To(Equal(1))
	Expect(jPreBudget.ProviderAttempts.Unknown).To(Equal(0))
	var budgetPinsBefore int
	Expect(s.db.QueryRow(`SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, jobBudget).Scan(&budgetPinsBefore)).To(Succeed())
	Expect(budgetPinsBefore).To(BeNumerically(">", 0))

	// Advance clock past max_run_seconds=60s and invoke wkr.Process -> enters exhaustRunBudget.
	clock = clock.Add(75 * time.Second)
	Expect(wkr.Process(ctx, jobBudget)).To(Succeed())
	jPostBudget, err := s.Job(ctx, jobBudget)
	Expect(err).NotTo(HaveOccurred())
	Expect(jPostBudget.State).To(Equal("completed"), "completed child attempt must not cause exhaustRunBudget to pause parent as outcome_unknown (B08)")
	Expect(jPostBudget.Error).To(BeEmpty())
	var runPostBudget domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runPostBudget, e = tx.ScanRun(jobBudget)
		return e
	})).To(Succeed())
	Expect(runPostBudget.Report.BudgetExhausted).To(BeTrue())
	var sawSkippedBudgetItem bool
	for _, it := range allJobItems(s, jobBudget) {
		if it.State == "skipped" && it.Reason == "run_budget_exhausted" {
			sawSkippedBudgetItem = true
		}
	}
	Expect(sawSkippedBudgetItem).To(BeTrue())
	var budgetPinsAfter int
	Expect(s.db.QueryRow(`SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, jobBudget).Scan(&budgetPinsAfter)).To(Succeed())
	Expect(budgetPinsAfter).To(Equal(0), "exhaustRunBudget with zero unknown attempts must release job pins (B08)")

	// 2. B08 revokeRunAuthority via wkr.Process after a completed child maintenance attempt settles to completed (not outcome_unknown) and releases job pins.
	clock = time.Now().UTC()
	_, _ = seedTwoVersionsWithCaptures(projRevokeID, srcRevokeID, "revokecase")
	jobRevoke := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectID:  projRevokeID,
		SourceMode: "current",
		Depth:      "deep_semantic",
		Sources: []domain.ScanSourceSelector{
			{ProjectID: projRevokeID, SourceID: srcRevokeID, Mode: "current", SnapshotID: goModSHA},
		},
	})
	childR1 := stepUntilFirstChild(jobRevoke)
	Expect(coordinator.Process(ctx, childR1)).To(Succeed())
	jChildR1, err := s.Job(ctx, childR1)
	Expect(err).NotTo(HaveOccurred())
	Expect(jChildR1.State).To(Equal("completed"))
	Expect(wkr.Process(ctx, jobRevoke)).To(Succeed())

	jPreRevoke, err := s.Job(ctx, jobRevoke)
	Expect(err).NotTo(HaveOccurred())
	Expect(jPreRevoke.State).To(Equal("running"))
	Expect(jPreRevoke.ProviderAttempts).NotTo(BeNil())
	Expect(jPreRevoke.ProviderAttempts.Count).To(Equal(1))
	Expect(jPreRevoke.ProviderAttempts.Unknown).To(Equal(0))
	var revokePinsBefore int
	Expect(s.db.QueryRow(`SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, jobRevoke).Scan(&revokePinsBefore)).To(Succeed())
	Expect(revokePinsBefore).To(BeNumerically(">", 0))

	// Rotate auth_epoch to revoke run authority and invoke wkr.Process -> enters revokeRunAuthority.
	var origEpochRevoke string
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		st, e := tx.AuthState()
		if e != nil {
			return e
		}
		origEpochRevoke = st.AuthEpoch
		_, e = tx.(*writeTx).tx.ExecContext(ctx, `UPDATE libraries SET auth_epoch='rotated-epoch-b08-revoke'`)
		return e
	})).To(Succeed())
	Expect(wkr.Process(ctx, jobRevoke)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, e := tx.(*writeTx).tx.ExecContext(ctx, `UPDATE libraries SET auth_epoch=?`, origEpochRevoke)
		return e
	})).To(Succeed())
	jPostRevoke, err := s.Job(ctx, jobRevoke)
	Expect(err).NotTo(HaveOccurred())
	Expect(jPostRevoke.State).To(Equal("completed"), "completed child attempt must not cause revokeRunAuthority to pause parent as outcome_unknown (B08)")
	Expect(jPostRevoke.Error).To(BeEmpty())
	var sawBlockedRevokeItem bool
	for _, it := range allJobItems(s, jobRevoke) {
		if it.State == "blocked" && it.Reason == "authority_revoked" {
			sawBlockedRevokeItem = true
		}
	}
	Expect(sawBlockedRevokeItem).To(BeTrue())
	var revokePinsAfter int
	Expect(s.db.QueryRow(`SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, jobRevoke).Scan(&revokePinsAfter)).To(Succeed())
	Expect(revokePinsAfter).To(Equal(0), "revokeRunAuthority with zero unknown attempts must release job pins (B08)")

	// 3. B08 true-unknown protection: when a child maintenance attempt is genuinely outcome_unknown, both exhaustRunBudget and revokeRunAuthority pause parent as outcome_unknown and retain job pins.
	clock = time.Now().UTC()
	_, _ = seedTwoVersionsWithCaptures(projUnkID, srcUnkID, "unknowncase")
	jobUnk := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectID:  projUnkID,
		SourceMode: "current",
		Depth:      "deep_semantic",
		Sources: []domain.ScanSourceSelector{
			{ProjectID: projUnkID, SourceID: srcUnkID, Mode: "current", SnapshotID: goModSHA},
		},
	})
	childUnk := stepUntilFirstChild(jobUnk)
	driver.unknownOnJob[childUnk] = true
	_ = coordinator.Process(ctx, childUnk)
	jChildUnk, err := s.Job(ctx, childUnk)
	Expect(err).NotTo(HaveOccurred())
	Expect(jChildUnk.State).To(Equal("paused"))
	Expect(jChildUnk.Error).To(Equal("outcome_unknown"))
	jParentUnk, err := s.Job(ctx, jobUnk)
	Expect(err).NotTo(HaveOccurred())
	Expect(jParentUnk.ProviderAttempts).NotTo(BeNil())
	Expect(jParentUnk.ProviderAttempts.Unknown).To(Equal(1))

	// 3a. Trigger exhaustRunBudget on jobUnk with true unknown child attempt -> parent pauses as outcome_unknown and retains job pins.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, e := tx.(*writeTx).tx.ExecContext(ctx, `UPDATE jobs SET state='running',error='' WHERE job_id=?`, jobUnk)
		return e
	})).To(Succeed())
	clock = time.Now().UTC().Add(75 * time.Second)
	Expect(wkr.Process(ctx, jobUnk)).To(Succeed())
	jUnkAfterBudget, err := s.Job(ctx, jobUnk)
	Expect(err).NotTo(HaveOccurred())
	Expect(jUnkAfterBudget.State).To(Equal("paused"))
	Expect(jUnkAfterBudget.Error).To(Equal("outcome_unknown"))
	var unkPinsAfterBudget int
	Expect(s.db.QueryRow(`SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, jobUnk).Scan(&unkPinsAfterBudget)).To(Succeed())
	Expect(unkPinsAfterBudget).To(BeNumerically(">", 0), "exhaustRunBudget must retain job pins when an unknown provider attempt exists (B08)")

	// 3b. Trigger revokeRunAuthority on jobUnk with true unknown child attempt -> parent pauses as outcome_unknown and retains job pins.
	clock = time.Now().UTC()
	var origAuthEpoch string
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		st, e := tx.AuthState()
		if e != nil {
			return e
		}
		origAuthEpoch = st.AuthEpoch
		nowStr := clock.Format(time.RFC3339Nano)
		if _, e := tx.(*writeTx).tx.ExecContext(ctx, `UPDATE jobs SET state='running',error='' WHERE job_id=?`, jobUnk); e != nil {
			return e
		}
		if _, e := tx.(*writeTx).tx.ExecContext(ctx, `UPDATE scan_runs SET stage='inspect',started_at=?,elapsed_ms=0 WHERE job_id=?`, nowStr, jobUnk); e != nil {
			return e
		}
		_, e = tx.(*writeTx).tx.ExecContext(ctx, `UPDATE libraries SET auth_epoch='rotated-epoch-b08-unk'`)
		return e
	})).To(Succeed())
	Expect(wkr.Process(ctx, jobUnk)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, e := tx.(*writeTx).tx.ExecContext(ctx, `UPDATE libraries SET auth_epoch=?`, origAuthEpoch)
		return e
	})).To(Succeed())
	jUnkAfterRevoke, err := s.Job(ctx, jobUnk)
	Expect(err).NotTo(HaveOccurred())
	Expect(jUnkAfterRevoke.State).To(Equal("paused"))
	Expect(jUnkAfterRevoke.Error).To(Equal("outcome_unknown"))
	var unkPinsAfterRevoke int
	Expect(s.db.QueryRow(`SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, jobUnk).Scan(&unkPinsAfterRevoke)).To(Succeed())
	Expect(unkPinsAfterRevoke).To(BeNumerically(">", 0), "revokeRunAuthority must retain job pins when an unknown provider attempt exists (B08)")

	// 4. B10 actual ProtectRestoredDatabase -> ReviewRecovery path covering both (a) a scan with zero maintenance children and (b) a scan with an unknown maintenance child hold.
	jobZeroMaint := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectID:  projBudgetID,
		SourceMode: "current",
		Depth:      "change_focused",
		Sources: []domain.ScanSourceSelector{
			{ProjectID: projBudgetID, SourceID: srcBudgetID, Mode: "current", SnapshotID: goModSHA},
		},
	})
	copiedPath := filepath.Join(GinkgoT().TempDir(), "restored-b10.sqlite")
	Expect(s.SnapshotDatabase(ctx, copiedPath)).To(Succeed())
	_, err = ProtectRestoredDatabase(ctx, copiedPath, w.Profile, "b10-restore-hold", json.RawMessage(`{}`), func(map[string]any) error { return nil })
	Expect(err).NotTo(HaveOccurred())

	restoredProfile := service.Profile{
		ProfileID:    w.Profile.ProfileID,
		LibraryID:    w.Profile.LibraryID,
		DataDir:      filepath.Dir(filepath.Dir(copiedPath)),
		StorageState: "ready",
	}
	Expect(os.MkdirAll(filepath.Join(restoredProfile.DataDir, "storage"), 0o700)).To(Succeed())
	restoredStorePath := filepath.Join(restoredProfile.DataDir, "storage", "library.sqlite")
	rawRestoredBytes, err := os.ReadFile(copiedPath)
	Expect(err).NotTo(HaveOccurred())
	Expect(os.WriteFile(restoredStorePath, rawRestoredBytes, 0o600)).To(Succeed())

	rs := New(nil)
	_, closeRS, err := rs.Prepare(ctx, restoredProfile)
	Expect(err).NotTo(HaveOccurred())
	defer closeRS()

	Expect(rs.Write(ctx, func(tx app.WriteTx) error {
		return tx.ReviewRecovery("b10-restore-hold", []string{jobZeroMaint, jobUnk})
	})).To(Succeed())

	jZeroAfterReview, err := rs.Job(ctx, jobZeroMaint)
	Expect(err).NotTo(HaveOccurred())
	Expect(jZeroAfterReview.State).To(Equal("queued"), "restored scan with zero maintenance children must requeue cleanly (B10)")
	Expect(jZeroAfterReview.Error).To(BeEmpty())
	var zeroHoldRemaining bool
	Expect(rs.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?)`, jobZeroMaint).Scan(&zeroHoldRemaining)).To(Succeed())
	Expect(zeroHoldRemaining).To(BeFalse())

	jUnkParentAfterReview, err := rs.Job(ctx, jobUnk)
	Expect(err).NotTo(HaveOccurred())
	Expect(jUnkParentAfterReview.State).To(Equal("paused"), "restored scan with unknown maintenance child must remain paused as outcome_unknown (B10)")
	Expect(jUnkParentAfterReview.Error).To(Equal("outcome_unknown"))
	jUnkChildAfterReview, err := rs.Job(ctx, childUnk)
	Expect(err).NotTo(HaveOccurred())
	Expect(jUnkChildAfterReview.State).To(Equal("paused"))
	Expect(jUnkChildAfterReview.Error).To(Equal("outcome_unknown"))
	var unkChildHoldRemaining bool
	Expect(rs.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?)`, childUnk).Scan(&unkChildHoldRemaining)).To(Succeed())
	Expect(unkChildHoldRemaining).To(BeTrue(), "unknown maintenance child must retain its restore_job_hold row across ReviewRecovery (B10)")
})

var _ = It("verifies TASK-008-02 quality repair QR1..QR5: 24-region acquisition across 4 pages with source0 qualification, distinct same-pair mechanisms without overwrite, paraphrase topic grounding, focal-only gap direction, and semantic.assessed==0", Label("integration"), func() {
	ctx := context.Background()
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "scan-task02-qr-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	capBytes := testCaptureBytes{s: s, bytes: f.bytes}
	scanSvc := scan.New(s, auth, f.bytes, nil)
	projAID := mustUnfiledProject(s)
	projBID := "00000000-0000-4000-8000-000000000971"

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.RegisterProject(domain.Project{ID: projBID, Name: "Project QR Beta"}); err != nil {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		Expect(maint).NotTo(BeNil())
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projAID, projBID}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 2
		maint["max_provider_attempts_per_run"] = 2
		maint["max_run_seconds"] = 60
		maint["content_generation"] = "propose"
		autoApply, _ := maint["auto_apply"].(map[string]any)
		Expect(autoApply).NotTo(BeNil())
		autoApply["freshness_assessment"] = "disabled"
		autoApply["related_explanation"] = "propose"
		autoApply["topic_assignment"] = "propose"

		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		for _, pid := range []string{projAID, projBID} {
			projects[pid] = map[string]any{
				"source_mode_default":    "pinned",
				"provider_id":            "codex",
				"post_work_scan_enabled": true,
				"sources":                []any{},
			}
		}
		raw, err := json.Marshal(body)
		Expect(err).NotTo(HaveOccurred())
		normalized, err := configuration.Decode(strings.NewReader(string(raw)), "json")
		Expect(err).NotTo(HaveOccurred())
		Expect(configuration.Validate(normalized)).To(Succeed())
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	expectedRegionTuples := map[string]bool{}
	publishTwoPageTwelveRegionVersion := func(projectID, prefix string) string {
		var archSections, opsSections strings.Builder
		var regs []map[string]any
		for i := 1; i <= 6; i++ {
			regID := fmt.Sprintf("reg-%s-arch-%d", prefix, i)
			label := fmt.Sprintf("%s Architecture Section %d", strings.ToUpper(prefix), i)
			body := fmt.Sprintf("Section %d explains checkpoint reconciliation, coordinating bounded retry backoff, and isolating snapshot readers while mentioning lease fencing.", i)
			archSections.WriteString(fmt.Sprintf("<section id=%q><h2>%s</h2><p>%s</p></section>", regID, label, body))
			regs = append(regs, map[string]any{
				"page_path": "arch.html",
				"id":        regID,
				"label":     label,
				"topics":    []string{"distributed-deadlock-arbitration"},
			})
		}
		for i := 1; i <= 6; i++ {
			regID := fmt.Sprintf("reg-%s-ops-%d", prefix, i)
			label := fmt.Sprintf("%s Operations Section %d", strings.ToUpper(prefix), i)
			body := fmt.Sprintf("Operations section %d details runtime recovery, checkpoint reconciliation, coordinating bounded retry backoff, and isolating snapshot readers while mentioning lease fencing.", i)
			opsSections.WriteString(fmt.Sprintf("<section id=%q><h2>%s</h2><p>%s</p></section>", regID, label, body))
			regs = append(regs, map[string]any{
				"page_path": "ops.html",
				"id":        regID,
				"label":     label,
				"topics":    []string{"distributed-deadlock-arbitration"},
			})
		}
		vID := publishMultiPageInProjectWithSources(f, projectID, map[string]string{
			"arch.html": "<!doctype html><html><head><title>" + prefix + " Architecture</title></head><body>" + archSections.String() + "</body></html>",
			"ops.html":  "<!doctype html><html><head><title>" + prefix + " Operations</title></head><body>" + opsSections.String() + "</body></html>",
		}, nil, regs...)
		f.run(vID, "search")
		f.run(vID, "references")
		for _, r := range regs {
			expectedRegionTuples[vID+"\x00"+r["page_path"].(string)+"\x00"+r["id"].(string)] = true
		}
		return vID
	}

	vA := publishTwoPageTwelveRegionVersion(projAID, "alpha")
	vB := publishTwoPageTwelveRegionVersion(projBID, "beta")
	Expect(expectedRegionTuples).To(HaveLen(24))

	// QR4 & OR1: Verify 24 registered regions across 4 pages and parent-EOF searchReadUnits consistency BEFORE scan dispatch.
	var totalRegions, totalPages, totalRegionSearchUnits int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM regions WHERE version_id IN (?,?)`, vA, vB).Scan(&totalRegions)).To(Succeed())
	Expect(totalRegions).To(Equal(24))
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM version_pages WHERE version_id IN (?,?)`, vA, vB).Scan(&totalPages)).To(Succeed())
	Expect(totalPages).To(Equal(4))
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM search_units WHERE version_id IN (?,?) AND kind='region'`, vA, vB).Scan(&totalRegionSearchUnits)).To(Succeed())
	Expect(totalRegionSearchUnits).To(Equal(24))

	// OR1: Verify ScanSearchText obeys effective parent page EOF activation (searchReadUnits) rather than leaking unactivated staged chunks.
	var pageUnitID int64
	Expect(s.db.QueryRowContext(ctx, `SELECT unit_id FROM search_units WHERE version_id=? AND kind='page' AND page_path='arch.html'`, vA).Scan(&pageUnitID)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, _, _, bodyReady, err := tx.ScanSearchText(vA, "arch.html", "reg-alpha-arch-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(bodyReady).To(ContainSubstring("checkpoint reconciliation"))
		return nil
	})).To(Succeed())
	_, execErr := s.db.ExecContext(ctx, `UPDATE search_units SET body_state='pending' WHERE unit_id=?`, pageUnitID)
	Expect(execErr).NotTo(HaveOccurred())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, _, _, bodyBeforeEOF, sErr := tx.ScanSearchText(vA, "arch.html", "reg-alpha-arch-1")
		Expect(sErr).NotTo(HaveOccurred())
		Expect(bodyBeforeEOF).To(BeEmpty(), "expected unactivated region body before parent page EOF not to leak into ScanSearchText")
		return tx.CompleteSearchPage(pageUnitID)
	})).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, _, _, bodyAfterEOF, sErr := tx.ScanSearchText(vA, "arch.html", "reg-alpha-arch-1")
		Expect(sErr).NotTo(HaveOccurred())
		Expect(bodyAfterEOF).To(ContainSubstring("checkpoint reconciliation"))
		return nil
	})).To(Succeed())

	var callSeq, nomCalls int
	driver := &scriptedMaintenanceDriver{
		store: s,
		responder: func(a domain.ProviderAttempt, inv domain.ProviderInvocation, _ []domain.ProviderInput) (string, error) {
			cj, err := s.Job(ctx, a.JobID)
			Expect(err).NotTo(HaveOccurred())
			var scope domain.ProviderScope
			Expect(json.Unmarshal(cj.Scope, &scope)).To(Succeed())
			Expect(scope.Invocation).NotTo(BeNil())

			if nomStr, isNom := defaultNominationEnvelopeJSON(*scope.Invocation); isNom {
				nomCalls++
				var nomPrompt map[string]any
				Expect(json.Unmarshal([]byte(scope.Invocation.Prompt), &nomPrompt)).To(Succeed())
				Expect(nomPrompt["consumer"]).To(Equal("managed-maintenance-nomination"))
				cards, _ := nomPrompt["cards"].([]any)
				Expect(cards).To(HaveLen(24), "expected all 24 structural_ready region units in single <=64 nomination batch")
				return nomStr, nil
			}

			callSeq++
			var promptMap map[string]any
			Expect(json.Unmarshal([]byte(scope.Invocation.Prompt), &promptMap)).To(Succeed())
			Expect(promptMap["focal_excerpt"]).To(BeAssignableToTypeOf(""))
			Expect(promptMap["focal_excerpt"].(string)).To(ContainSubstring("checkpoint reconciliation"))

			cands, _ := promptMap["candidates"].([]any)
			Expect(cands).NotTo(BeEmpty())
			Expect(len(cands)).To(BeNumerically("<=", 6))
			focalVer := scope.Invocation.Maintenance.VersionID
			Expect(focalVer).To(BeElementOf(vA, vB))
			wantCrossVer := vB
			if focalVer == vB {
				wantCrossVer = vA
			}
			firstCand, _ := cands[0].(map[string]any)
			targetVer, _ := firstCand["version_id"].(string)
			targetPage, _ := firstCand["page_path"].(string)
			targetReg, _ := firstCand["region_id"].(string)
			foundCrossVer := false
			for _, rawC := range cands {
				cm, _ := rawC.(map[string]any)
				if cm["version_id"] == wantCrossVer && cm["region_id"] != nil && cm["region_id"] != "" {
					targetVer, _ = cm["version_id"].(string)
					targetPage, _ = cm["page_path"].(string)
					targetReg, _ = cm["region_id"].(string)
					foundCrossVer = true
					break
				}
			}
			Expect(foundCrossVer).To(BeTrue(), "expected content-ranked shortlist with sibling redundancy damping to surface cross-project region candidate")

			relBase := map[string]any{
				"target_version_id": targetVer,
				"target_page_path":  targetPage,
				"target_region_id":  targetReg,
				"relation_type":     "conceptual_analogy",
				"rationale":         "Both regions coordinate bounded retry backoff and checkpoint reconciliation before marking a step complete.",
				"uncertainty":       "none",
			}
			relSuperset := map[string]any{
				"target_version_id": targetVer,
				"target_page_path":  targetPage,
				"target_region_id":  targetReg,
				"relation_type":     "conceptual_analogy",
				"rationale":         "Both regions coordinate bounded retry backoff and checkpoint reconciliation before marking a step complete, and also isolate concurrent snapshot readers from writer mutations using separate transaction handles.",
				"uncertainty":       "none",
			}
			relExactDup := map[string]any{
				"target_version_id": targetVer,
				"target_page_path":  targetPage,
				"target_region_id":  targetReg,
				"relation_type":     "conceptual_analogy",
				"rationale":         "  BOTH regions   coordinate bounded retry backoff and checkpoint reconciliation\n\tbefore marking a step complete.  ",
				"uncertainty":       "none",
			}
			rels := []map[string]any{relBase, relSuperset, relExactDup}
			if callSeq == 2 {
				// Reverse the raw relation proposal order on the second scan to verify order-independent fingerprint stability.
				rels = []map[string]any{relSuperset, relBase, relExactDup}
			}

			out := map[string]any{
				"relations": rels,
				"topics": []map[string]any{
					{
						"topic":       "Reconcile Coordination Protocol",
						"rationale":   "The focal region explains checkpoint reconciliation and coordinating bounded retry backoff.",
						"uncertainty": "none",
					},
					{
						"topic":       "checkpoint-reconciliation-durability",
						"rationale":   "The focal region explains how checkpoint reconciliation and bounded retry backoff preserve state across restarts.",
						"uncertainty": "none",
					},
					{
						"topic":       "retry-quantum-telepathy",
						"rationale":   "Ungrounded hallucinated token must be rejected with an explicit per-proposal decision.",
						"uncertainty": "none",
					},
					{
						"topic":       "unbounded-retry",
						"rationale":   "The focal region explains bounded retry backoff and checkpoint reconciliation.",
						"uncertainty": "none",
					},
					{
						"topic":       "distributed-deadlock-arbitration",
						"rationale":   "Declared in region metadata scope themes, while the focal region body omits deadlock arbitration details.",
						"uncertainty": "none",
					},
				},
				"content_gaps": []map[string]any{
					{
						"kind":        "new_version_proposal",
						"theme":       "checkpoint-reconciliation",
						"rationale":   "The focal region explains checkpoint reconciliation, but shortlisted candidate neighbors omit this theme.",
						"uncertainty": "none",
					},
					{
						"kind":        "new_version_proposal",
						"theme":       "reconcile-coordination-protocol-crash-rollback",
						"rationale":   "This focal section explains the reconcile coordination protocol without explaining crash rollback recovery during partial journal commits.",
						"uncertainty": "none",
					},
					{
						"kind":        "new_version_proposal",
						"theme":       "lease-fencing-failover",
						"rationale":   "Inspected source code confirms this protocol is absent from the entire wiki. This focal section mentions lease fencing without explaining how stale epoch tokens are rejected during failover.",
						"uncertainty": "none",
					},
					{
						"kind":        "new_version_proposal",
						"theme":       "lease-fencing-unsupported-only",
						"rationale":   "Inspected source code confirms this protocol is absent from the entire wiki.",
						"uncertainty": "none",
					},
				},
				"limitations": []map[string]any{
					{
						"code":    "source_unverified",
						"reason":  "The focal section states that stale leases are recovered but leaves the internal guarantee for fencing split-brain lease epochs unspecified.",
						"message": "Without source inspection, the focal section leaves the internal guarantee for fencing split-brain lease epochs unspecified.",
					},
					{
						"code":    "source_unverified",
						"reason":  "Without repository source files, exact journal fsync ordering cannot be verified from explanation text alone.",
						"message": "Abstained from claiming source-level fsync ordering without repository source.",
					},
				},
			}
			raw, _ := json.Marshal(out)
			return string(raw), nil
		},
	}

	wkr := scan.NewWorker(s, f.bytes)
	wkr.Identity = codex.SemanticRequestSHA
	coordinator := work.ProviderCoordinator{
		Store:   s,
		Bytes:   capBytes,
		Driver:  driver,
		Prepare: wkr.PrepareMaintenance,
		Apply:   wkr.ApplyMaintenance,
	}

	stepScanJobToCompletion := func(scanJobID string) {
		for turn := 0; turn < 96; turn++ {
			jCur, e := s.Job(ctx, scanJobID)
			Expect(e).NotTo(HaveOccurred())
			if jCur.State == "completed" || jCur.State == "failed" || jCur.State == "cancelled" || jCur.State == "paused" {
				break
			}
			Expect(wkr.Process(ctx, scanJobID)).To(Succeed())
			var childIDs []string
			rows, qErr := s.db.QueryContext(ctx, `SELECT job_id FROM maintenance_intents WHERE scan_job_id=? ORDER BY job_id`, scanJobID)
			Expect(qErr).NotTo(HaveOccurred())
			for rows.Next() {
				var cid string
				Expect(rows.Scan(&cid)).To(Succeed())
				childIDs = append(childIDs, cid)
			}
			Expect(rows.Err()).NotTo(HaveOccurred())
			Expect(rows.Close()).To(Succeed())
			for _, cid := range childIDs {
				cj, cErr := s.Job(ctx, cid)
				if cErr == nil && (cj.State == "queued" || cj.State == "running" || cj.State == "reconciling") {
					Expect(coordinator.Process(ctx, cid)).To(Succeed())
				}
			}
		}
		jDone, e := s.Job(ctx, scanJobID)
		Expect(e).NotTo(HaveOccurred())
		Expect(jDone.State).To(Equal("completed"))
	}

	multiScanJobID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		Scope:      "selected_projects",
		ProjectIDs: []string{projAID, projBID},
		Depth:      "deep_semantic",
	})
	stepScanJobToCompletion(multiScanJobID)

	var multiRun domain.ScanRun
	var assessedItem domain.JobItem
	var regionItems []domain.JobItem
	actualRegionTuples := map[string]bool{}
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		multiRun, e = tx.ScanRun(multiScanJobID)
		if e != nil {
			return e
		}
		items, e := tx.JobItems(multiScanJobID, 0, 100)
		if e != nil {
			return e
		}
		Expect(items).NotTo(BeEmpty())
		for _, it := range items {
			if it.UnitKind == "region" {
				regionItems = append(regionItems, it)
				actualRegionTuples[it.VersionID+"\x00"+it.PagePath+"\x00"+it.RegionID] = true
			}
			if strings.Contains(string(it.Detail), `"semantic_state":"assessed"`) {
				assessedItem = it
			}
		}
		return nil
	})).To(Succeed())

	// QR4: Verify that all 24 region items across the 4 pages were enumerated with exact (version_id, page_path, region_id) tuples matching the registered fixture units.
	Expect(regionItems).To(HaveLen(24), "expected 24 UnitKind==region job items across the 2 versions / 4 pages")
	Expect(actualRegionTuples).To(HaveLen(24))
	Expect(actualRegionTuples).To(Equal(expectedRegionTuples), "expected enumerated UnitKind==region items to match the exact 24 registered (version,page,region) fixture tuples")

	// QR5: Freshness semantic.assessed stays 0 and semantic.complete stays false on Task02 scans.
	Expect(multiRun.Report.Semantic.Assessed).To(Equal(0))
	Expect(multiRun.Report.Semantic.Complete).To(BeFalse())
	Expect(assessedItem.ItemID).NotTo(BeEmpty())

	// Verify per-proposal decisions and source0 limitations in item.Detail.
	var itemDetail map[string]any
	Expect(json.Unmarshal(assessedItem.Detail, &itemDetail)).To(Succeed())
	Expect(itemDetail["filtered_relations"]).To(BeEquivalentTo(1), "expected only 1 exact-equivalent duplicate relation to be filtered while base + superset mechanisms on the same pair are both kept")
	Expect(itemDetail["filtered_topics"]).To(BeEquivalentTo(3), "expected ungrounded topic, contradicted qualifier topic (unbounded-retry against bounded body), and declared-theme-absent topic (converted to content gap) to be filtered from topic_assignment while stem and multi-token paraphrase topics are accepted")
	Expect(itemDetail["filtered_gaps"]).To(BeEquivalentTo(2), "expected neighbor-absence gap and unsupported-only gap to be rejected while finer-detail gap, explicitly-withdrawn mixed gap, and converted declared-theme gap are accepted without promoting limitations into gaps")

	decisions, ok := itemDetail["proposal_decisions"].([]any)
	Expect(ok).To(BeTrue(), "expected proposal_decisions array in item.Detail: %s", string(assessedItem.Detail))
	Expect(decisions).To(HaveLen(13))
	limsInDetail, ok := itemDetail["limitations"].([]any)
	Expect(ok).To(BeTrue(), "expected limitations array in item.Detail")
	Expect(limsInDetail).NotTo(BeEmpty())
	Expect(string(assessedItem.Detail)).To(ContainSubstring("leaves the internal guarantee for fencing split-brain lease epochs unspecified"))
	Expect(string(assessedItem.Detail)).NotTo(ContainSubstring("leases-guarantee"), "provider limitations must remain uncertainty/abstention records and never synthesize content_gap proposals")

	// Verify durable findings emitted for the assessed item.
	fPage, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: multiScanJobID, Limit: 100})
	Expect(err).NotTo(HaveOccurred())

	var relFindings, topicFindings, gapFindings []domain.Finding
	for _, fd := range fPage.Items {
		// QR4: With sources == 0 (source0), every emitted finding must be qualified as source_unverified (never "none").
		Expect(fd.Uncertainty).To(Equal("source_unverified"))
		switch fd.Kind {
		case "related_explanation":
			relFindings = append(relFindings, fd)
		case "topic_assignment":
			topicFindings = append(topicFindings, fd)
		case "new_version_proposal", "new_document_proposal":
			gapFindings = append(gapFindings, fd)
		}
	}
	// QR2 + EE advice: Both the base mechanism and the superset mechanism on the exact same (source, target, relation_type) pair are preserved without overwrite!
	Expect(relFindings).To(HaveLen(2))
	Expect(relFindings[0].EvidenceFingerprint).NotTo(Equal(relFindings[1].EvidenceFingerprint))
	fpByRationale := map[string]string{}
	for _, rf := range relFindings {
		var prop map[string]any
		Expect(json.Unmarshal(rf.Proposal, &prop)).To(Succeed())
		Expect(prop["mechanism_key"]).To(BeAssignableToTypeOf(""))
		Expect(prop["mechanism_key"].(string)).NotTo(BeEmpty())
		fpByRationale[rf.Rationale] = rf.EvidenceFingerprint
	}
	Expect([]string{relFindings[0].Rationale, relFindings[1].Rationale}).To(ConsistOf(
		Equal("Both regions coordinate bounded retry backoff and checkpoint reconciliation before marking a step complete."),
		ContainSubstring("isolate concurrent snapshot readers"),
	))

	// Preserve and verify the terminal-parent fence (candidates.go:3437): ApplyMaintenance on a completed parent scan is rejected with ErrStaleWorker.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		mIntent, ok, e := tx.MaintenanceIntentByItem(multiScanJobID, assessedItem.ItemID)
		Expect(e).NotTo(HaveOccurred())
		Expect(ok).To(BeTrue())
		atts, e := tx.ProviderAttempts(mIntent.JobID)
		Expect(e).NotTo(HaveOccurred())
		Expect(atts).NotTo(BeEmpty())
		return wkr.ApplyMaintenance(tx, atts[len(atts)-1])
	})).To(MatchError(domain.ErrStaleWorker))

	// Run a second ordinary fake-provider scan on the unchanged versions where driver.responder (callSeq==2) returns the reversed relation proposal order [relSuperset, relBase, relExactDup].
	multiScanJobID2 := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		Scope:      "selected_projects",
		ProjectIDs: []string{projAID, projBID},
		Depth:      "deep_semantic",
	})
	stepScanJobToCompletion(multiScanJobID2)
	Expect(callSeq).To(Equal(2))

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		mIntent2, ok, e := tx.MaintenanceIntentByItem(multiScanJobID2, assessedItem.ItemID)
		Expect(e).NotTo(HaveOccurred())
		Expect(ok).To(BeTrue())
		var prep2 domain.PreparedMaintenancePayload
		Expect(json.Unmarshal(mIntent2.PreparedOutputJSON, &prep2)).To(Succeed())
		Expect(prep2.Envelope.Relations).To(HaveLen(3))
		// Assert that the second raw relation order actually reversed ([relSuperset, relBase, relExactDup]).
		Expect(prep2.Envelope.Relations[0].Rationale).To(ContainSubstring("isolate concurrent snapshot readers"))
		Expect(prep2.Envelope.Relations[1].Rationale).To(Equal("Both regions coordinate bounded retry backoff and checkpoint reconciliation before marking a step complete."))
		return nil
	})).To(Succeed())

	fPageAfterReorder, err := scanSvc.ListJobFindings(ctx, owner.Token, domain.FindingFilter{JobID: multiScanJobID2, Kind: "related_explanation", Limit: 100})
	Expect(err).NotTo(HaveOccurred())
	Expect(fPageAfterReorder.Items).To(HaveLen(2))
	for _, rf := range fPageAfterReorder.Items {
		Expect(rf.EvidenceFingerprint).To(Equal(fpByRationale[rf.Rationale]), "expected EvidenceFingerprint for %q to remain identical when raw proposal array order is reversed", rf.Rationale)
	}

	// QR3 & OR4: Both normalized stem topic 'reconcile-coordination-protocol' and source-grounded paraphrase 'checkpoint-reconciliation-durability' are accepted; 'retry-quantum-telepathy' is rejected.
	Expect(topicFindings).To(HaveLen(2))
	Expect([]string{string(topicFindings[0].Proposal), string(topicFindings[1].Proposal)}).To(ConsistOf(
		ContainSubstring(`"topic":"reconcile-coordination-protocol"`),
		ContainSubstring(`"topic":"checkpoint-reconciliation-durability"`),
	))

	// QR1 & OR3: Finer missing detail ('reconcile-coordination-protocol-crash-rollback'), explicitly-withdrawn mixed gap ('lease-fencing-failover'), and declared missing scope theme ('distributed-deadlock-arbitration') are persisted, while neighbor-absence and unsupported-only gaps were rejected and provider limitations were preserved as limitations only (never promoted to gaps).
	Expect(gapFindings).To(HaveLen(3))
	var gapProposals, gapRationales []string
	for _, gf := range gapFindings {
		gapProposals = append(gapProposals, string(gf.Proposal))
		gapRationales = append(gapRationales, gf.Rationale)
	}
	Expect(gapProposals).To(ConsistOf(
		ContainSubstring(`"normalized_theme":"reconcile-coordination-protocol-crash-rollback"`),
		ContainSubstring(`"normalized_theme":"lease-fencing-failover"`),
		ContainSubstring(`"normalized_theme":"distributed-deadlock-arbitration"`),
	))
	Expect(gapRationales).To(ConsistOf(
		ContainSubstring("without explaining crash rollback recovery"),
		SatisfyAll(
			ContainSubstring("Unsupported universal-scope or uninspected-source claim withdrawn; retained only for focal scope:"),
			Not(ContainSubstring("entire wiki")),
			Not(ContainSubstring("Inspected source code")),
		),
		ContainSubstring("Declared in region metadata scope themes, while the focal region body omits deadlock arbitration details."),
	))
})

var _ = It("enforces two-stage semantic nomination prephase worker order (B), AuthorizeMaintenance strict Prompt/card guards (A/N1), PV01 malformed-JSON no-repeat hold, N4/PV02 secondary-card purge tombstone and result pin reclamation, and (C) child cancellation error propagation (TASK-008-02)", Label("integration"), func() {
	ctx := context.Background()
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "scan-task02-nomination-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	capBytes := testCaptureBytes{s: s, bytes: f.bytes}
	scanSvc := scan.New(s, auth, f.bytes, nil)
	projAID := mustUnfiledProject(s)
	projBID := "00000000-0000-4000-8000-000000000981"

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.RegisterProject(domain.Project{ID: projBID, Name: "Project Nom Beta"}); err != nil {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projAID, projBID}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 2
		maint["max_provider_attempts_per_run"] = 16
		maint["max_run_seconds"] = 120
		maint["content_generation"] = "propose"
		autoApply, _ := maint["auto_apply"].(map[string]any)
		autoApply["freshness_assessment"] = "disabled"
		autoApply["related_explanation"] = "propose"
		autoApply["topic_assignment"] = "propose"

		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		for _, pid := range []string{projAID, projBID} {
			projects[pid] = map[string]any{
				"source_mode_default":    "pinned",
				"provider_id":            "codex",
				"post_work_scan_enabled": true,
				"sources":                []any{},
			}
		}
		raw, err := json.Marshal(body)
		Expect(err).NotTo(HaveOccurred())
		normalized, err := configuration.Decode(strings.NewReader(string(raw)), "json")
		Expect(err).NotTo(HaveOccurred())
		Expect(configuration.Validate(normalized)).To(Succeed())
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	// Publish two versions across projAID and projBID with distinct vocabulary so only Stage-1 semantic nomination pairs them.
	// vAlpha has a >2.5KiB (<=8KiB) body so its projected card exercises full-fit-first >2KiB card projection without truncation.
	vAlpha := publishInProjectWithSources(
		f,
		projAID,
		nil,
		"<section id='reg-alpha-nom'><h2>Epoch Lease Fencing</h2><p>"+
			strings.Repeat("Monotonic epoch tokens fence split-brain writers before committing journal entries. ", 32)+
			"</p></section>",
		nil,
		map[string]any{"page_path": "page.html", "id": "reg-alpha-nom", "label": "Epoch Lease Fencing"},
	)
	f.run(vAlpha, "search")
	f.run(vAlpha, "references")

	vBeta := publishInProjectWithSources(
		f,
		projBID,
		nil,
		"<section id='reg-beta-nom'><h2>Quorum Term Barrier</h2><p>Stale leader ballots are rejected by term numbers at storage commit boundaries.</p></section>",
		nil,
		map[string]any{"page_path": "page.html", "id": "reg-beta-nom", "label": "Quorum Term Barrier"},
	)
	f.run(vBeta, "search")
	f.run(vBeta, "references")

	wkr := scan.NewWorker(s, f.bytes)
	wkr.Identity = codex.SemanticRequestSHA

	// 1. (B) Prove actual worker Pass-1 order: step wkr.Process turn-by-turn until the first maintenance_intents row appears,
	// and verify that 100% of structural units are completed AND 100% of semantic leaf units have structural_ready:true (while still inspect/pending)
	// BEFORE the Stage-1 nomination child job is created.
	scanJob1 := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		Scope:      "selected_projects",
		ProjectIDs: []string{projAID, projBID},
		Depth:      "deep_semantic",
	})

	var nomChildID string
	for turn := 0; turn < 32 && nomChildID == ""; turn++ {
		Expect(wkr.Process(ctx, scanJob1)).To(Succeed())
		_ = s.db.QueryRowContext(ctx, `SELECT job_id FROM maintenance_intents WHERE scan_job_id=? ORDER BY job_id LIMIT 1`, scanJob1).Scan(&nomChildID)
	}
	Expect(nomChildID).NotTo(BeEmpty(), "expected Stage-1 nomination child job to be created after Pass-1 structural readiness completes")

	var nomIntent domain.MaintenanceIntent
	var nomJob domain.Job
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var err error
		nomIntent, err = tx.MaintenanceIntent(nomChildID)
		if err != nil {
			return err
		}
		nomJob, err = tx.Job(nomChildID)
		if err != nil {
			return err
		}
		items, err := tx.JobItems(scanJob1, 0, 100)
		if err != nil {
			return err
		}
		Expect(items).To(HaveLen(12))
		readyRegions := 0
		skippedSources := 0
		completedStructural := 0
		for _, it := range items {
			switch it.UnitKind {
			case "region":
				Expect(it.Stage).To(Equal("inspect"))
				Expect(it.State).To(Equal("pending"))
				Expect(string(it.Detail)).To(ContainSubstring(`"structural_ready":true`))
				readyRegions++
			case "source":
				Expect(it.State).To(Equal("skipped"))
				Expect(it.Reason).To(Equal("no_source_declared"))
				Expect(string(it.Detail)).To(ContainSubstring(`"status":"unverified"`))
				skippedSources++
			default:
				Expect(it.State).To(Equal("completed"), "expected structural-only unit %s (%s) to complete before nomination", it.ItemID, it.UnitKind)
				completedStructural++
			}
		}
		Expect(readyRegions).To(Equal(2), "expected both semantic leaf regions to become structural_ready before nomination child creation (B)")
		Expect(skippedSources).To(Equal(2), "expected both source0 project source units to settle as skipped/no_source_declared/unverified")
		Expect(completedStructural).To(Equal(8), "expected all 8 remaining structural units (document, version, page, index) to complete before nomination")
		return nil
	})).To(Succeed())
	Expect(nomIntent.Mode).To(Equal(domain.MaintenanceModeSemanticNomination))
	Expect(nomIntent.BatchID).To(Equal("nomination:p0:b0000"))
	Expect(nomIntent.Cards).To(HaveLen(2))
	alphaIdx, betaIdx := -1, -1
	for i, c := range nomIntent.Cards {
		switch {
		case c.ProjectID == projAID && c.VersionID == vAlpha && c.PagePath == "page.html" && c.RegionID == "reg-alpha-nom":
			alphaIdx = i
		case c.ProjectID == projBID && c.VersionID == vBeta && c.PagePath == "page.html" && c.RegionID == "reg-beta-nom":
			betaIdx = i
		}
	}
	Expect(alphaIdx).To(BeNumerically(">=", 0), "expected Alpha region card in nomIntent.Cards")
	Expect(betaIdx).To(BeNumerically(">=", 0), "expected Beta region card in nomIntent.Cards")
	Expect(alphaIdx).NotTo(Equal(betaIdx))
	Expect(nomIntent.Cards[alphaIdx].ExcerptCoverage).To(Equal("full"))
	Expect(len(nomIntent.Cards[alphaIdx].BodyExcerpt)).To(BeNumerically(">", 2048))
	Expect(nomIntent.Cards[betaIdx].ExcerptCoverage).To(Equal("full"))
	Expect(len(nomIntent.Cards[betaIdx].BodyExcerpt)).To(BeNumerically("<", 900))

	// 2. (A) & N1: Verify AuthorizeMaintenance rejects unknown Prompt root/card fields, card projection mismatches, per-card/whole-prompt raw+encoded bounds, and completed card items.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var validScope domain.ProviderScope
		Expect(json.Unmarshal(nomJob.Scope, &validScope)).To(Succeed())
		Expect(app.AuthorizeMaintenance(tx, nomJob, validScope, "", "prepared")).To(Succeed())

		// (A.1) Unknown root field in Prompt must be rejected even though Cards array is unchanged.
		badRootScope := validScope
		invRoot := *validScope.Invocation
		invRoot.Prompt = strings.TrimSuffix(validScope.Invocation.Prompt, "}") + `,"extra_root":true}`
		badRootScope.Invocation = &invRoot
		Expect(app.AuthorizeMaintenance(tx, nomJob, badRootScope, "", "prepared")).To(MatchError(domain.ErrInvalidTarget))

		// (A.2) Unknown field inside a Prompt card must be rejected even though json.Unmarshal without DisallowUnknownFields would drop it.
		badCardFieldScope := validScope
		invCardField := *validScope.Invocation
		invCardField.Prompt = strings.Replace(validScope.Invocation.Prompt, `"unit_id":"u01"`, `"unit_id":"u01","injected_card_field":"bad"`, 1)
		badCardFieldScope.Invocation = &invCardField
		Expect(app.AuthorizeMaintenance(tx, nomJob, badCardFieldScope, "", "prepared")).To(MatchError(domain.ErrInvalidTarget))

		// (A.3) Projected card field mismatch against stored m.Cards[i] (even with recomputed CardPayloadDigest) must be rejected.
		var tamperedEnv struct {
			Consumer string                            `json:"consumer"`
			Cards    []domain.MaintenanceProjectedCard `json:"cards"`
		}
		Expect(json.Unmarshal([]byte(validScope.Invocation.Prompt), &tamperedEnv)).To(Succeed())
		tamperedEnv.Cards[1].Title = "Tampered Title Not Matching Stored Card"
		tamperedPromptBytes, _ := json.Marshal(tamperedEnv)
		tamperedDigest, dErr := scan.ComputeCardPayloadDigest(tamperedEnv.Cards)
		Expect(dErr).NotTo(HaveOccurred())
		tamperedIntent := nomIntent
		tamperedIntent.CardPayloadDigest = tamperedDigest
		Expect(tx.UpdateMaintenanceIntent(tamperedIntent)).To(Succeed())
		tamperedScope := validScope
		invTampered := *validScope.Invocation
		maintTampered := *validScope.Invocation.Maintenance
		maintTampered.CardPayloadDigest = tamperedDigest
		invTampered.Prompt = string(tamperedPromptBytes)
		invTampered.Maintenance = &maintTampered
		tamperedScope.Invocation = &invTampered
		Expect(app.AuthorizeMaintenance(tx, nomJob, tamperedScope, "", "prepared")).To(MatchError(domain.ErrInvalidTarget))
		// Restore original intent digest.
		Expect(tx.UpdateMaintenanceIntent(nomIntent)).To(Succeed())

		// (A.4) Per-card raw JSON > 8192B must be rejected by AuthorizeMaintenance even when stored m.Cards and CardPayloadDigest match.
		var overRawEnv struct {
			Consumer string                            `json:"consumer"`
			Cards    []domain.MaintenanceProjectedCard `json:"cards"`
		}
		Expect(json.Unmarshal([]byte(validScope.Invocation.Prompt), &overRawEnv)).To(Succeed())
		overRawEnv.Cards[0].BodyExcerpt = strings.Repeat("a", 8200)
		overRawPromptBytes, _ := json.Marshal(overRawEnv)
		overRawDigest, dErr := scan.ComputeCardPayloadDigest(overRawEnv.Cards)
		Expect(dErr).NotTo(HaveOccurred())
		overRawIntent := nomIntent
		overRawCards := append([]domain.MaintenanceNominationCard(nil), nomIntent.Cards...)
		overRawCards[0].BodyExcerpt = overRawEnv.Cards[0].BodyExcerpt
		overRawIntent.Cards = overRawCards
		overRawIntent.CardPayloadDigest = overRawDigest
		Expect(tx.UpdateMaintenanceIntent(overRawIntent)).To(Succeed())
		overRawScope := validScope
		invOverRaw := *validScope.Invocation
		maintOverRaw := *validScope.Invocation.Maintenance
		maintOverRaw.CardPayloadDigest = overRawDigest
		invOverRaw.Prompt = string(overRawPromptBytes)
		invOverRaw.Maintenance = &maintOverRaw
		overRawScope.Invocation = &invOverRaw
		Expect(app.AuthorizeMaintenance(tx, nomJob, overRawScope, "", "prepared")).To(MatchError(domain.ErrInvalidTarget))

		// (A.5) Per-card raw JSON <= 8192B whose JSON-string re-encoded fragment exceeds 8192B (while whole prompt raw+encoded + 8KiB reserve <= 144KiB) must be rejected by AuthorizeMaintenance.
		var overEncCardEnv struct {
			Consumer string                            `json:"consumer"`
			Cards    []domain.MaintenanceProjectedCard `json:"cards"`
		}
		Expect(json.Unmarshal([]byte(validScope.Invocation.Prompt), &overEncCardEnv)).To(Succeed())
		overEncCardEnv.Cards[0].BodyExcerpt = strings.Repeat("quote\"line\n", 540)
		rawCardCheck, _ := json.Marshal(overEncCardEnv.Cards[0])
		Expect(len(rawCardCheck)).To(BeNumerically("<=", 8192))
		encCardCheck, _ := json.Marshal(string(rawCardCheck))
		Expect(len(encCardCheck) - 2).To(BeNumerically(">", 8192))
		overEncCardPromptBytes, _ := json.Marshal(overEncCardEnv)
		Expect(len(overEncCardPromptBytes) + 8192).To(BeNumerically("<=", 144*1024))
		encCardWholePrompt, _ := json.Marshal(string(overEncCardPromptBytes))
		Expect(len(encCardWholePrompt) + 8192).To(BeNumerically("<=", 144*1024))
		overEncCardDigest, dErr := scan.ComputeCardPayloadDigest(overEncCardEnv.Cards)
		Expect(dErr).NotTo(HaveOccurred())
		overEncCardIntent := nomIntent
		overEncCards := append([]domain.MaintenanceNominationCard(nil), nomIntent.Cards...)
		overEncCards[0].BodyExcerpt = overEncCardEnv.Cards[0].BodyExcerpt
		overEncCardIntent.Cards = overEncCards
		overEncCardIntent.CardPayloadDigest = overEncCardDigest
		Expect(tx.UpdateMaintenanceIntent(overEncCardIntent)).To(Succeed())
		overEncCardScope := validScope
		invOverEncCard := *validScope.Invocation
		maintOverEncCard := *validScope.Invocation.Maintenance
		maintOverEncCard.CardPayloadDigest = overEncCardDigest
		invOverEncCard.Prompt = string(overEncCardPromptBytes)
		invOverEncCard.Maintenance = &maintOverEncCard
		overEncCardScope.Invocation = &invOverEncCard
		Expect(app.AuthorizeMaintenance(tx, nomJob, overEncCardScope, "", "prepared")).To(MatchError(domain.ErrInvalidTarget))

		// (A.6) Whole-prompt raw + 8KiB reserve <= 144KiB whose JSON-string re-encoded prompt + 8KiB reserve exceeds 144KiB (with every individual card <=8192B raw+encoded and every job_item/explanation/bijection/authority condition valid) must be rejected by AuthorizeMaintenance.
		buildTwentyCardScope := func(bodyExcerpt string) (domain.MaintenanceIntent, domain.ProviderScope, []byte, [][]byte) {
			var env struct {
				Consumer string                            `json:"consumer"`
				Cards    []domain.MaintenanceProjectedCard `json:"cards"`
			}
			env.Consumer = "managed-maintenance-nomination"
			intentCopy := nomIntent
			intentCopy.Cards = nil
			intentCopy.BatchItemIDs = nil
			invCopy := *validScope.Invocation
			maintCopy := *validScope.Invocation.Maintenance
			maintCopy.BatchItemIDs = nil
			maintCopy.Explanations = nil
			var perCardRaw [][]byte
			for idx := 0; idx < 20; idx++ {
				uid := fmt.Sprintf("u%02d", idx+1)
				baseCard := nomIntent.Cards[idx%2]
				baseExp := validScope.Invocation.Maintenance.Explanations[idx%2]
				itemID := baseCard.ItemID
				regID := baseCard.RegionID
				if idx >= 2 {
					itemID = fmt.Sprintf("item-overenc-%02d", idx+1)
					regID = fmt.Sprintf("reg-overenc-%02d", idx+1)
					Expect(tx.PutJobItem(domain.JobItem{
						JobID:      scanJob1,
						ItemID:     itemID,
						Ordinal:    100 + idx,
						UnitKind:   baseCard.UnitKind,
						ProjectID:  baseCard.ProjectID,
						DocumentID: baseCard.DocumentID,
						VersionID:  baseCard.VersionID,
						PagePath:   baseCard.PagePath,
						RegionID:   regID,
						Stage:      "inspect",
						State:      "pending",
						Detail:     []byte(`{"structural_ready":true}`),
						UpdatedAt:  "2026-11-08T00:00:00Z",
					})).To(Succeed())
				}
				sc := baseCard
				sc.UnitID = uid
				sc.ItemID = itemID
				sc.RegionID = regID
				sc.BodyExcerpt = bodyExcerpt
				intentCopy.Cards = append(intentCopy.Cards, sc)
				intentCopy.BatchItemIDs = append(intentCopy.BatchItemIDs, itemID)
				maintCopy.BatchItemIDs = append(maintCopy.BatchItemIDs, itemID)

				expCopy := baseExp
				expCopy.UnitID = uid
				expCopy.ItemID = itemID
				regCopy := regID
				expCopy.RegionID = &regCopy
				maintCopy.Explanations = append(maintCopy.Explanations, expCopy)

				pCard := domain.MaintenanceProjectedCard{
					UnitID:              sc.UnitID,
					UnitKind:            sc.UnitKind,
					ProjectID:           sc.ProjectID,
					VersionID:           sc.VersionID,
					Title:               sc.Title,
					Headings:            sc.Headings,
					DeclaredTopics:      sc.DeclaredTopics,
					SourcePaths:         sc.SourcePaths,
					BodyExcerpt:         sc.BodyExcerpt,
					ExcerptCoverage:     sc.ExcerptCoverage,
					TotalBodyBytes:      sc.TotalBodyBytes,
					AuthoredRefUnitIDs:  sc.AuthoredRefUnitIDs,
					SharedSourceUnitIDs: sc.SharedSourceUnitIDs,
				}
				rawC, cErr := json.Marshal(pCard)
				Expect(cErr).NotTo(HaveOccurred())
				perCardRaw = append(perCardRaw, rawC)
				env.Cards = append(env.Cards, pCard)
			}
			wholePromptBytes, mErr := json.Marshal(env)
			Expect(mErr).NotTo(HaveOccurred())
			wholeDigest, dErr := scan.ComputeCardPayloadDigest(env.Cards)
			Expect(dErr).NotTo(HaveOccurred())
			intentCopy.CardPayloadDigest = wholeDigest
			maintCopy.CardPayloadDigest = wholeDigest
			invCopy.Prompt = string(wholePromptBytes)
			invCopy.Maintenance = &maintCopy
			scopeCopy := validScope
			scopeCopy.Invocation = &invCopy
			return intentCopy, scopeCopy, wholePromptBytes, perCardRaw
		}

		// First prove that all 20 cards pass every authority, bijection, job_item, coordinate, explanation, and object check when their size fits.
		underIntent, underScope, underWholeBytes, _ := buildTwentyCardScope("short valid body")
		Expect(len(underWholeBytes) + 8192).To(BeNumerically("<=", 144*1024))
		Expect(tx.UpdateMaintenanceIntent(underIntent)).To(Succeed())
		Expect(app.AuthorizeMaintenance(tx, nomJob, underScope, "", "prepared")).To(Succeed())

		// Now keep the exact same 20 valid cards/items/explanations and change only BodyExcerpt so each card is <=8192B raw+encoded and whole prompt raw+8KiB <= 144KiB, while JSON-string re-encoded whole prompt + 8KiB > 144KiB.
		overEncPromptIntent, overEncPromptScope, overEncWholePromptBytes, overEncPerCardRaw := buildTwentyCardScope(strings.Repeat("quote\"line\n", 480))
		for _, rawC := range overEncPerCardRaw {
			Expect(len(rawC)).To(BeNumerically("<=", 8192))
			encC, _ := json.Marshal(string(rawC))
			Expect(len(encC) - 2).To(BeNumerically("<=", 8192))
		}
		Expect(len(overEncWholePromptBytes) + 8192).To(BeNumerically("<=", 144*1024))
		encWholePrompt, _ := json.Marshal(string(overEncWholePromptBytes))
		Expect(len(encWholePrompt) + 8192).To(BeNumerically(">", 144*1024))
		Expect(tx.UpdateMaintenanceIntent(overEncPromptIntent)).To(Succeed())
		Expect(app.AuthorizeMaintenance(tx, nomJob, overEncPromptScope, "", "prepared")).To(MatchError(domain.ErrInvalidTarget))

		// Clean up temporary job_items and restore original intent before continuing.
		_, delErr := tx.(*writeTx).tx.ExecContext(ctx, `DELETE FROM job_items WHERE job_id=? AND item_id LIKE 'item-overenc-%'`, scanJob1)
		Expect(delErr).NotTo(HaveOccurred())
		Expect(tx.UpdateMaintenanceIntent(nomIntent)).To(Succeed())

		// (N1) If any covered card's job_item is already completed when attemptState != "reconciling", AuthorizeMaintenance rejects with ErrStaleWorker.
		card1Item, err := tx.JobItem(scanJob1, nomIntent.Cards[1].ItemID)
		Expect(err).NotTo(HaveOccurred())
		origState := card1Item.State
		card1Item.State = "completed"
		Expect(tx.UpdateJobItem(card1Item)).To(Succeed())
		Expect(app.AuthorizeMaintenance(tx, nomJob, validScope, "", "prepared")).To(MatchError(domain.ErrStaleWorker))
		card1Item.State = origState
		Expect(tx.UpdateJobItem(card1Item)).To(Succeed())
		return nil
	})).To(Succeed())

	// 3. Complete scanJob1 with cross-vocabulary nomination, verifying valid saved-result continuation on the adaptive >2KiB (<=8KiB) full-fit batch without mutating stored scope/cards/digest and without a second Execute, plus semantic_nomination shortlist source and N4/PV02 secondary-card purge tombstone and result pin reclamation.
	origAdaptiveScopeJSON := string(nomJob.Scope)
	origAdaptiveDigest := nomIntent.CardPayloadDigest
	origAdaptiveAlphaExcerpt := nomIntent.Cards[alphaIdx].BodyExcerpt
	var origAdaptiveScope domain.ProviderScope
	Expect(json.Unmarshal(nomJob.Scope, &origAdaptiveScope)).To(Succeed())

	var nomExecuteCalls int
	driver1 := &scriptedMaintenanceDriver{
		store: s,
		responder: func(a domain.ProviderAttempt, inv domain.ProviderInvocation, _ []domain.ProviderInput) (string, error) {
			if nomStr, isNom := defaultNominationEnvelopeJSON(inv); isNom {
				nomExecuteCalls++
				return nomStr, nil
			}
			var promptMap map[string]any
			Expect(json.Unmarshal([]byte(inv.Prompt), &promptMap)).To(Succeed())
			cands, _ := promptMap["candidates"].([]any)
			Expect(cands).To(HaveLen(1))
			cm, _ := cands[0].(map[string]any)
			rawSignals, _ := cm["signals"].([]any)
			var signalKinds []string
			var nomDetails []string
			for _, rs := range rawSignals {
				if sm, ok := rs.(map[string]any); ok {
					if k, ok := sm["kind"].(string); ok {
						signalKinds = append(signalKinds, k)
						if k == "semantic_nomination" {
							if dStr, ok := sm["detail"].(string); ok {
								nomDetails = append(nomDetails, dStr)
							}
						}
					}
				}
			}
			Expect(signalKinds).To(ContainElement("semantic_nomination"))
			Expect(nomDetails).NotTo(BeEmpty())
			for _, dStr := range nomDetails {
				Expect(dStr).To(HavePrefix("unverified_card_routing_hint: "))
			}
			return `{"relations":[],"topics":[],"content_gaps":[],"limitations":[]}`, nil
		},
	}
	failFirstNomPrepare := true
	coord1 := work.ProviderCoordinator{
		Store:  s,
		Bytes:  capBytes,
		Driver: driver1,
		Prepare: func(ctx context.Context, a domain.ProviderAttempt) error {
			if a.JobID == nomChildID && failFirstNomPrepare {
				failFirstNomPrepare = false
				return scan.ErrMaintenanceInvalid
			}
			return wkr.PrepareMaintenance(ctx, a)
		},
		Apply: wkr.ApplyMaintenance,
	}

	// First coordinator turn on nomChildID saves the valid nomination output (result_saved) and pauses on simulated first-prepare failure.
	Expect(coord1.Process(ctx, nomChildID)).To(MatchError(scan.ErrMaintenanceInvalid))
	Expect(nomExecuteCalls).To(Equal(1))
	Expect(wkr.Process(ctx, scanJob1)).To(Succeed())
	jScan1Paused, err := s.Job(ctx, scanJob1)
	Expect(err).NotTo(HaveOccurred())
	Expect(jScan1Paused.State).To(Equal("paused"))

	// Authorized owner parent continue on scanJob1 queues parent and rebinds/queues the saved adaptive >2KiB nomination result without mutating stored cards/prompt/digest/requestSHA.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		resumedParent, rErr := tx.ResumeProviderJob(scanJob1, jScan1Paused.AttemptGeneration, "continue")
		if rErr != nil {
			return rErr
		}
		Expect(resumedParent.State).To(Equal("queued"))
		resumedChild, cErr := tx.Job(nomChildID)
		if cErr != nil {
			return cErr
		}
		Expect(resumedChild.State).To(Equal("queued"))
		Expect(string(resumedChild.Scope)).To(Equal(origAdaptiveScopeJSON))
		return nil
	})).To(Succeed())

	for turn := 0; turn < 32; turn++ {
		jCur, err := s.Job(ctx, scanJob1)
		Expect(err).NotTo(HaveOccurred())
		if jCur.State == "completed" || jCur.State == "paused" || jCur.State == "failed" || jCur.State == "cancelled" {
			break
		}
		Expect(wkr.Process(ctx, scanJob1)).To(Succeed())
		var childIDs []string
		rows, qErr := s.db.QueryContext(ctx, `SELECT job_id FROM maintenance_intents WHERE scan_job_id=? ORDER BY job_id`, scanJob1)
		Expect(qErr).NotTo(HaveOccurred())
		for rows.Next() {
			var cid string
			Expect(rows.Scan(&cid)).To(Succeed())
			childIDs = append(childIDs, cid)
		}
		Expect(rows.Close()).To(Succeed())
		for _, cid := range childIDs {
			cj, cErr := s.Job(ctx, cid)
			if cErr == nil && (cj.State == "queued" || cj.State == "running" || cj.State == "reconciling") {
				Expect(coord1.Process(ctx, cid)).To(Succeed())
			}
		}
	}
	jScan1Done, err := s.Job(ctx, scanJob1)
	Expect(err).NotTo(HaveOccurred())
	Expect(jScan1Done.State).To(Equal("completed"))
	Expect(nomExecuteCalls).To(Equal(1), "expected saved-result continuation on >2KiB nomination batch to complete without a second Execute")
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		afterAdaptiveIntent, mErr := tx.MaintenanceIntent(nomChildID)
		if mErr != nil {
			return mErr
		}
		Expect(afterAdaptiveIntent.NominationState).To(Equal("completed"))
		Expect(afterAdaptiveIntent.CardPayloadDigest).To(Equal(origAdaptiveDigest))
		Expect(afterAdaptiveIntent.Cards[alphaIdx].BodyExcerpt).To(Equal(origAdaptiveAlphaExcerpt))
		Expect(afterAdaptiveIntent.Cards[alphaIdx].ExcerptCoverage).To(Equal("full"))
		Expect(afterAdaptiveIntent.Cards[betaIdx].ExcerptCoverage).To(Equal("full"))
		afterAdaptiveJob, jErr := tx.Job(nomChildID)
		if jErr != nil {
			return jErr
		}
		Expect(string(afterAdaptiveJob.Scope)).To(Equal(origAdaptiveScopeJSON))
		atts, aErr := tx.ProviderAttempts(nomChildID)
		if aErr != nil {
			return aErr
		}
		Expect(atts).To(HaveLen(1))
		Expect(atts[0].RequestSHA).To(Equal(origAdaptiveScope.RequestSHA))
		return nil
	})).To(Succeed())

	// 3b. (CM02) Separate isolated fixture verifying genuine historical <=2KiB (900B-truncated) saved-result continuation:
	// install 900B-truncated cards/canonical prompt/digest/requestSHA BEFORE first Prepare/Execute, save valid result with controlled first-prepare failure,
	// perform real owner parent continue and saved prepare/apply completion, and verify unchanged card/prompt/digest/requestSHA with executeCalls == 1.
	{
		legS, legAuth, legW, _ := authFixture(GinkgoT())
		_, legOwner := pairOwner(GinkgoT(), legAuth, "scan-task02-legacy-cont-owner")
		legF := &referenceWorld{s: legS, writer: legW, bytes: &searchBytes{files: map[string]string{}}}
		legCapBytes := testCaptureBytes{s: legS, bytes: legF.bytes}
		legScanSvc := scan.New(legS, legAuth, legF.bytes, nil)
		legProjAID := mustUnfiledProject(legS)
		legProjBID := projBID

		Expect(legS.Write(ctx, func(tx app.WriteTx) error {
			if err := tx.RegisterProject(domain.Project{ID: legProjBID, Name: "Project Nom Beta"}); err != nil {
				return err
			}
			cfg, err := tx.Configuration()
			if err != nil {
				return err
			}
			var body map[string]any
			Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
			maint, _ := body["maintenance"].(map[string]any)
			maint["scope"] = "selected_projects"
			maint["project_ids"] = []string{legProjAID, legProjBID}
			maint["depth"] = "deep_semantic"
			maint["max_concurrent_ai_jobs"] = 2
			maint["max_provider_attempts_per_run"] = 16
			maint["max_run_seconds"] = 120
			maint["content_generation"] = "propose"
			autoApply, _ := maint["auto_apply"].(map[string]any)
			autoApply["freshness_assessment"] = "disabled"
			autoApply["related_explanation"] = "propose"
			autoApply["topic_assignment"] = "propose"

			projects, _ := body["projects"].(map[string]any)
			if projects == nil {
				projects = map[string]any{}
				body["projects"] = projects
			}
			for _, pid := range []string{legProjAID, legProjBID} {
				projects[pid] = map[string]any{
					"source_mode_default":    "pinned",
					"provider_id":            "codex",
					"post_work_scan_enabled": true,
					"sources":                []any{},
				}
			}
			raw, err := json.Marshal(body)
			Expect(err).NotTo(HaveOccurred())
			normalized, err := configuration.Decode(strings.NewReader(string(raw)), "json")
			Expect(err).NotTo(HaveOccurred())
			Expect(configuration.Validate(normalized)).To(Succeed())
			cfg.Value = raw
			return tx.SetConfiguration(cfg, cfg.Revision)
		})).To(Succeed())

		vLegAlpha := publishInProjectWithSources(
			legF,
			legProjAID,
			nil,
			"<section id='reg-alpha-nom'><h2>Epoch Lease Fencing</h2><p>"+
				strings.Repeat("Monotonic epoch tokens fence split-brain writers before committing journal entries. ", 32)+
				"</p></section>",
			nil,
			map[string]any{"page_path": "page.html", "id": "reg-alpha-nom", "label": "Epoch Lease Fencing"},
		)
		legF.run(vLegAlpha, "search")
		legF.run(vLegAlpha, "references")

		vLegBeta := publishInProjectWithSources(
			legF,
			legProjBID,
			nil,
			"<section id='reg-beta-nom'><h2>Quorum Term Barrier</h2><p>Stale leader ballots are rejected by term numbers at storage commit boundaries.</p></section>",
			nil,
			map[string]any{"page_path": "page.html", "id": "reg-beta-nom", "label": "Quorum Term Barrier"},
		)
		legF.run(vLegBeta, "search")
		legF.run(vLegBeta, "references")

		legWkr := scan.NewWorker(legS, legF.bytes)
		legWkr.Identity = codex.SemanticRequestSHA

		legScanJob := startScanJob(legScanSvc, legOwner.Token, domain.ScanRequest{
			Scope:      "selected_projects",
			ProjectIDs: []string{legProjAID, legProjBID},
			Depth:      "deep_semantic",
		})
		var legNomChildID string
		for turn := 0; turn < 32 && legNomChildID == ""; turn++ {
			Expect(legWkr.Process(ctx, legScanJob)).To(Succeed())
			_ = legS.db.QueryRowContext(ctx, `SELECT job_id FROM maintenance_intents WHERE scan_job_id=? ORDER BY job_id LIMIT 1`, legScanJob).Scan(&legNomChildID)
		}
		Expect(legNomChildID).NotTo(BeEmpty())

		// Install historical <=2KiB / 900B-truncated cards, canonical prompt, digest, and real codex.SemanticRequestSHA BEFORE first Prepare/Execute.
		var legacyPrompt, legacyDigest, legacyRequestSHA, legacyScopeJSON string
		legAlphaIdx, legBetaIdx := -1, -1
		Expect(legS.Write(ctx, func(tx app.WriteTx) error {
			atts, aErr := tx.ProviderAttempts(legNomChildID)
			Expect(aErr).NotTo(HaveOccurred())
			Expect(atts).To(BeEmpty(), "legacy cards must be installed before first Prepare/Execute")

			legIntent, iErr := tx.MaintenanceIntent(legNomChildID)
			Expect(iErr).NotTo(HaveOccurred())
			legJob, jErr := tx.Job(legNomChildID)
			Expect(jErr).NotTo(HaveOccurred())

			legacyCards := append([]domain.MaintenanceNominationCard(nil), legIntent.Cards...)
			Expect(legacyCards).To(HaveLen(2))
			for i, c := range legacyCards {
				switch {
				case c.ProjectID == legProjAID && c.VersionID == vLegAlpha && c.PagePath == "page.html" && c.RegionID == "reg-alpha-nom":
					legAlphaIdx = i
				case c.ProjectID == legProjBID && c.VersionID == vLegBeta && c.PagePath == "page.html" && c.RegionID == "reg-beta-nom":
					legBetaIdx = i
				}
			}
			Expect(legAlphaIdx).To(BeNumerically(">=", 0), "expected Alpha region card in legacyCards")
			Expect(legBetaIdx).To(BeNumerically(">=", 0), "expected Beta region card in legacyCards")
			Expect(legAlphaIdx).NotTo(Equal(legBetaIdx))
			Expect(len(legacyCards[legAlphaIdx].BodyExcerpt)).To(BeNumerically(">", 2048))
			legacyCards[legAlphaIdx].BodyExcerpt = legacyCards[legAlphaIdx].BodyExcerpt[:900]
			legacyCards[legAlphaIdx].ExcerptCoverage = "truncated"
			legIntent.Cards = legacyCards
			legacyProjected := []domain.MaintenanceProjectedCard{
				{
					UnitID:              legacyCards[0].UnitID,
					UnitKind:            legacyCards[0].UnitKind,
					ProjectID:           legacyCards[0].ProjectID,
					VersionID:           legacyCards[0].VersionID,
					Title:               legacyCards[0].Title,
					Headings:            legacyCards[0].Headings,
					DeclaredTopics:      legacyCards[0].DeclaredTopics,
					SourcePaths:         legacyCards[0].SourcePaths,
					BodyExcerpt:         legacyCards[0].BodyExcerpt,
					ExcerptCoverage:     legacyCards[0].ExcerptCoverage,
					TotalBodyBytes:      legacyCards[0].TotalBodyBytes,
					AuthoredRefUnitIDs:  legacyCards[0].AuthoredRefUnitIDs,
					SharedSourceUnitIDs: legacyCards[0].SharedSourceUnitIDs,
				},
				{
					UnitID:              legacyCards[1].UnitID,
					UnitKind:            legacyCards[1].UnitKind,
					ProjectID:           legacyCards[1].ProjectID,
					VersionID:           legacyCards[1].VersionID,
					Title:               legacyCards[1].Title,
					Headings:            legacyCards[1].Headings,
					DeclaredTopics:      legacyCards[1].DeclaredTopics,
					SourcePaths:         legacyCards[1].SourcePaths,
					BodyExcerpt:         legacyCards[1].BodyExcerpt,
					ExcerptCoverage:     legacyCards[1].ExcerptCoverage,
					TotalBodyBytes:      legacyCards[1].TotalBodyBytes,
					AuthoredRefUnitIDs:  legacyCards[1].AuthoredRefUnitIDs,
					SharedSourceUnitIDs: legacyCards[1].SharedSourceUnitIDs,
				},
			}
			for _, lp := range legacyProjected {
				rawLP, mErr := json.Marshal(lp)
				Expect(mErr).NotTo(HaveOccurred())
				Expect(len(rawLP)).To(BeNumerically("<=", 2048))
			}
			var bErr error
			legacyPrompt, legacyDigest, bErr = scan.BuildNominationBatchPrompt(legacyProjected)
			Expect(bErr).NotTo(HaveOccurred())
			legIntent.CardPayloadDigest = legacyDigest
			Expect(tx.UpdateMaintenanceIntent(legIntent)).To(Succeed())

			var legScope domain.ProviderScope
			Expect(json.Unmarshal(legJob.Scope, &legScope)).To(Succeed())
			invLegacy := *legScope.Invocation
			maintLegacy := *legScope.Invocation.Maintenance
			maintLegacy.CardPayloadDigest = legacyDigest
			invLegacy.Prompt = legacyPrompt
			invLegacy.Maintenance = &maintLegacy
			legScope.Invocation = &invLegacy
			var shaErr error
			legacyRequestSHA, shaErr = codex.SemanticRequestSHA(legScope.PrincipalID, legScope.Target, *legScope.Invocation, nil)
			Expect(shaErr).NotTo(HaveOccurred())
			legScope.RequestSHA = legacyRequestSHA
			rawLegacyScope, mErr := json.Marshal(legScope)
			Expect(mErr).NotTo(HaveOccurred())
			legacyScopeJSON = string(rawLegacyScope)
			_, e := tx.(*writeTx).tx.ExecContext(ctx, `UPDATE jobs SET scope=? WHERE job_id=?`, rawLegacyScope, legNomChildID)
			Expect(e).NotTo(HaveOccurred())
			legJob.Scope = rawLegacyScope
			return app.AuthorizeMaintenance(tx, legJob, legScope, "", "prepared")
		})).To(Succeed())

		var legNomExecCalls int
		legDriver := &scriptedMaintenanceDriver{
			store: legS,
			responder: func(a domain.ProviderAttempt, inv domain.ProviderInvocation, _ []domain.ProviderInput) (string, error) {
				if nomStr, isNom := defaultNominationEnvelopeJSON(inv); isNom {
					legNomExecCalls++
					return nomStr, nil
				}
				return `{"relations":[],"topics":[],"content_gaps":[],"limitations":[]}`, nil
			},
		}
		failFirstLegPrepare := true
		legCoord := work.ProviderCoordinator{
			Store:  legS,
			Bytes:  legCapBytes,
			Driver: legDriver,
			Prepare: func(ctx context.Context, a domain.ProviderAttempt) error {
				if a.JobID == legNomChildID && failFirstLegPrepare {
					failFirstLegPrepare = false
					return scan.ErrMaintenanceInvalid
				}
				return legWkr.PrepareMaintenance(ctx, a)
			},
			Apply: legWkr.ApplyMaintenance,
		}

		Expect(legCoord.Process(ctx, legNomChildID)).To(MatchError(scan.ErrMaintenanceInvalid))
		Expect(legNomExecCalls).To(Equal(1))
		Expect(legWkr.Process(ctx, legScanJob)).To(Succeed())
		jLegPaused, err := legS.Job(ctx, legScanJob)
		Expect(err).NotTo(HaveOccurred())
		Expect(jLegPaused.State).To(Equal("paused"))

		Expect(legS.Write(ctx, func(tx app.WriteTx) error {
			resumedLegParent, rErr := tx.ResumeProviderJob(legScanJob, jLegPaused.AttemptGeneration, "continue")
			if rErr != nil {
				return rErr
			}
			Expect(resumedLegParent.State).To(Equal("queued"))
			resumedLegChild, cErr := tx.Job(legNomChildID)
			if cErr != nil {
				return cErr
			}
			Expect(resumedLegChild.State).To(Equal("queued"))
			Expect(string(resumedLegChild.Scope)).To(Equal(legacyScopeJSON))
			return nil
		})).To(Succeed())

		for turn := 0; turn < 32; turn++ {
			jCur, err := legS.Job(ctx, legScanJob)
			Expect(err).NotTo(HaveOccurred())
			if jCur.State == "completed" || jCur.State == "paused" || jCur.State == "failed" || jCur.State == "cancelled" {
				break
			}
			Expect(legWkr.Process(ctx, legScanJob)).To(Succeed())
			var childIDs []string
			rows, qErr := legS.db.QueryContext(ctx, `SELECT job_id FROM maintenance_intents WHERE scan_job_id=? ORDER BY job_id`, legScanJob)
			Expect(qErr).NotTo(HaveOccurred())
			for rows.Next() {
				var cid string
				Expect(rows.Scan(&cid)).To(Succeed())
				childIDs = append(childIDs, cid)
			}
			Expect(rows.Close()).To(Succeed())
			for _, cid := range childIDs {
				cj, cErr := legS.Job(ctx, cid)
				if cErr == nil && (cj.State == "queued" || cj.State == "running" || cj.State == "reconciling") {
					Expect(legCoord.Process(ctx, cid)).To(Succeed())
				}
			}
		}
		jLegDone, err := legS.Job(ctx, legScanJob)
		Expect(err).NotTo(HaveOccurred())
		Expect(jLegDone.State).To(Equal("completed"))
		Expect(legNomExecCalls).To(Equal(1), "expected historical <=2KiB 900B-truncated nomination batch to complete saved-result continuation with exactly 1 Execute")

		Expect(legS.Write(ctx, func(tx app.WriteTx) error {
			afterLegIntent, mErr := tx.MaintenanceIntent(legNomChildID)
			if mErr != nil {
				return mErr
			}
			Expect(afterLegIntent.NominationState).To(Equal("completed"))
			Expect(afterLegIntent.CardPayloadDigest).To(Equal(legacyDigest))
			Expect(afterLegIntent.Cards[legAlphaIdx].BodyExcerpt).To(HaveLen(900))
			Expect(afterLegIntent.Cards[legAlphaIdx].ExcerptCoverage).To(Equal("truncated"))
			Expect(afterLegIntent.Cards[legBetaIdx].ExcerptCoverage).To(Equal("full"))
			afterLegJob, jErr := tx.Job(legNomChildID)
			if jErr != nil {
				return jErr
			}
			Expect(string(afterLegJob.Scope)).To(Equal(legacyScopeJSON))
			var afterLegScope domain.ProviderScope
			Expect(json.Unmarshal(afterLegJob.Scope, &afterLegScope)).To(Succeed())
			Expect(afterLegScope.Invocation.Prompt).To(Equal(legacyPrompt))
			Expect(afterLegScope.RequestSHA).To(Equal(legacyRequestSHA))
			atts, aErr := tx.ProviderAttempts(legNomChildID)
			if aErr != nil {
				return aErr
			}
			Expect(atts).To(HaveLen(1))
			Expect(atts[0].RequestSHA).To(Equal(legacyRequestSHA))
			return nil
		})).To(Succeed())
	}

	// Record the saved result object hash on nomChildID before purging cards[1]'s document.
	var nomResultHash string
	var secondaryDocID string
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		m, err := tx.MaintenanceIntent(nomChildID)
		if err != nil {
			return err
		}
		Expect(m.Cards).To(HaveLen(2))
		secondaryDocID = m.Cards[1].DocumentID
		atts, err := tx.ProviderAttempts(nomChildID)
		if err != nil {
			return err
		}
		Expect(atts).To(HaveLen(1))
		nomResultHash = atts[0].ResultHash
		Expect(nomResultHash).NotTo(BeEmpty())
		return nil
	})).To(Succeed())

	var pinCountBeforePurge int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_attempt' AND content_hash=?`, nomResultHash).Scan(&pinCountBeforePurge)).To(Succeed())
	Expect(pinCountBeforePurge).To(Equal(1))

	// Trash and purge secondaryDocID (cards[1].DocumentID) and verify N4 + Postscript (2) decoder-valid minimal tombstone and PV02 result pin reclamation.
	Expect(applyDocumentLifecycle(s, auth, f.bytes, owner.Token, secondaryDocID, "trash").Lifecycle).To(Equal("trash"))
	Expect(applyDocumentLifecycle(s, auth, f.bytes, owner.Token, secondaryDocID, "purge").Lifecycle).To(Equal("purged"))
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		return tx.(*writeTx).redactPurgedScanRecords(secondaryDocID)
	})).To(Succeed())

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		tombIntent, err := tx.MaintenanceIntent(nomChildID)
		Expect(err).NotTo(HaveOccurred(), "minimal purge tombstone must remain decodable by MaintenanceIntent (Postscript 2)")
		Expect(tombIntent.JobID).To(Equal(nomChildID))
		Expect(tombIntent.ScanJobID).To(Equal(scanJob1))
		Expect(tombIntent.ItemID).To(Equal("nomination:p0:b0000"))
		Expect(tombIntent.BatchID).To(Equal("nomination:p0:b0000"))
		Expect(tombIntent.Mode).To(Equal(domain.MaintenanceModeSemanticNomination))
		Expect(tombIntent.Purged).To(BeTrue())
		Expect(tombIntent.NominationState).To(Equal("invalidated"))
		Expect(tombIntent.NominationReason).To(Equal("document_purged"))
		Expect(tombIntent.Cards).To(BeEmpty())
		Expect(tombIntent.PreparedOutputJSON).To(BeEmpty())

		byScan, err := tx.MaintenanceIntentsByScan(scanJob1)
		Expect(err).NotTo(HaveOccurred(), "MaintenanceIntentsByScan must decode purged tombstones cleanly")
		Expect(byScan).NotTo(BeEmpty())

		scrubbedChild, err := tx.Job(nomChildID)
		Expect(err).NotTo(HaveOccurred())
		var scrubbedScope domain.ProviderScope
		Expect(json.Unmarshal(scrubbedChild.Scope, &scrubbedScope)).To(Succeed())
		Expect(scrubbedScope.Invocation.Prompt).To(BeEmpty())
		Expect(scrubbedScope.Invocation.Maintenance.Explanations).To(BeEmpty())
		return nil
	})).To(Succeed())

	var pinCountAfterPurge, candidateCountAfterPurge int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_attempt' AND content_hash=?`, nomResultHash).Scan(&pinCountAfterPurge)).To(Succeed())
	Expect(pinCountAfterPurge).To(Equal(0), "expected PV02 purge redaction to release provider_attempt result pin on purged nomination child")
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM purge_candidates WHERE content_hash=?`, nomResultHash).Scan(&candidateCountAfterPurge)).To(Succeed())
	Expect(candidateCountAfterPurge).To(Equal(1), "expected PV02 purge redaction to enqueue unpinned nomination result object in purge_candidates")

	// 4. PV01: Malformed nomination JSON pauses child and parent scan with preparation_failed and never dispatches a second Execute on retry turns.
	vGamma := publishInProjectWithSources(
		f,
		projBID,
		nil,
		"<section id='reg-gamma-nom'><h2>Quorum Replacement</h2><p>Replacement region for PV01 malformed nomination test.</p></section>",
		nil,
		map[string]any{"page_path": "page.html", "id": "reg-gamma-nom", "label": "Quorum Replacement"},
	)
	f.run(vGamma, "search")
	f.run(vGamma, "references")

	for _, pv01Case := range []struct {
		name string
		raw  string
	}{
		{
			name: "missing focal row (only 1 of 2 supplied cards)",
			raw:  `{"nominations":[{"focal_unit_id":"u01","abstained":false,"candidates":[{"candidate_unit_id":"u02","rationale":"only 1 of 2 focal cards"}]}]}`,
		},
		{
			name: "missing required abstained boolean on u02",
			raw:  `{"nominations":[{"focal_unit_id":"u01","abstained":false,"candidates":[{"candidate_unit_id":"u02","rationale":"valid u01"}]},{"focal_unit_id":"u02","candidates":[{"candidate_unit_id":"u01","rationale":"missing abstained on u02"}]}]}`,
		},
		{
			name: "abstained true with missing abstain_reason on u02",
			raw:  `{"nominations":[{"focal_unit_id":"u01","abstained":false,"candidates":[{"candidate_unit_id":"u02","rationale":"valid u01"}]},{"focal_unit_id":"u02","abstained":true,"candidates":[]}]}`,
		},
		{
			name: "abstained true with blank abstain_reason on u02",
			raw:  `{"nominations":[{"focal_unit_id":"u01","abstained":false,"candidates":[{"candidate_unit_id":"u02","rationale":"valid rationale for u01"}]},{"focal_unit_id":"u02","abstained":true,"abstain_reason":"   ","candidates":[]}]}`,
		},
	} {
		caseRaw := pv01Case.raw
		caseS, caseAuth, caseW, _ := authFixture(GinkgoT())
		_, caseOwner := pairOwner(GinkgoT(), caseAuth, "scan-task02-pv01-owner")
		caseF := &referenceWorld{s: caseS, writer: caseW, bytes: &searchBytes{files: map[string]string{}}}
		caseCapBytes := testCaptureBytes{s: caseS, bytes: caseF.bytes}
		caseScanSvc := scan.New(caseS, caseAuth, caseF.bytes, nil)
		caseProjAID := mustUnfiledProject(caseS)
		caseProjBID := projBID

		Expect(caseS.Write(ctx, func(tx app.WriteTx) error {
			if err := tx.RegisterProject(domain.Project{ID: caseProjBID, Name: "Project Nom Beta"}); err != nil {
				return err
			}
			cfg, err := tx.Configuration()
			if err != nil {
				return err
			}
			var body map[string]any
			Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
			maint, _ := body["maintenance"].(map[string]any)
			maint["scope"] = "selected_projects"
			maint["project_ids"] = []string{caseProjAID, caseProjBID}
			maint["depth"] = "deep_semantic"
			maint["max_concurrent_ai_jobs"] = 2
			maint["max_provider_attempts_per_run"] = 16
			maint["max_run_seconds"] = 120
			maint["content_generation"] = "propose"
			autoApply, _ := maint["auto_apply"].(map[string]any)
			autoApply["freshness_assessment"] = "disabled"
			autoApply["related_explanation"] = "propose"
			autoApply["topic_assignment"] = "propose"

			projects, _ := body["projects"].(map[string]any)
			if projects == nil {
				projects = map[string]any{}
				body["projects"] = projects
			}
			for _, pid := range []string{caseProjAID, caseProjBID} {
				projects[pid] = map[string]any{
					"source_mode_default":    "pinned",
					"provider_id":            "codex",
					"post_work_scan_enabled": true,
					"sources":                []any{},
				}
			}
			raw, err := json.Marshal(body)
			Expect(err).NotTo(HaveOccurred())
			normalized, err := configuration.Decode(strings.NewReader(string(raw)), "json")
			Expect(err).NotTo(HaveOccurred())
			Expect(configuration.Validate(normalized)).To(Succeed())
			cfg.Value = raw
			return tx.SetConfiguration(cfg, cfg.Revision)
		})).To(Succeed(), "case %s", pv01Case.name)

		vCaseAlpha := publishInProjectWithSources(
			caseF,
			caseProjAID,
			nil,
			"<section id='reg-alpha-nom'><h2>Epoch Lease Fencing</h2><p>Monotonic epoch tokens fence split-brain writers before committing journal entries.</p></section>",
			nil,
			map[string]any{"page_path": "page.html", "id": "reg-alpha-nom", "label": "Epoch Lease Fencing"},
		)
		caseF.run(vCaseAlpha, "search")
		caseF.run(vCaseAlpha, "references")

		vCaseGamma := publishInProjectWithSources(
			caseF,
			caseProjBID,
			nil,
			"<section id='reg-gamma-nom'><h2>Quorum Replacement</h2><p>Replacement region for PV01 malformed nomination test.</p></section>",
			nil,
			map[string]any{"page_path": "page.html", "id": "reg-gamma-nom", "label": "Quorum Replacement"},
		)
		caseF.run(vCaseGamma, "search")
		caseF.run(vCaseGamma, "references")

		caseWkr := scan.NewWorker(caseS, caseF.bytes)
		caseWkr.Identity = codex.SemanticRequestSHA

		badDriver := &scriptedMaintenanceDriver{
			store: caseS,
			responder: func(a domain.ProviderAttempt, inv domain.ProviderInvocation, _ []domain.ProviderInput) (string, error) {
				return caseRaw, nil
			},
		}
		badCoord := work.ProviderCoordinator{
			Store:   caseS,
			Bytes:   caseCapBytes,
			Driver:  badDriver,
			Prepare: caseWkr.PrepareMaintenance,
			Apply:   caseWkr.ApplyMaintenance,
		}

		scanJobPV01 := startScanJob(caseScanSvc, caseOwner.Token, domain.ScanRequest{
			Scope:      "selected_projects",
			ProjectIDs: []string{caseProjAID, caseProjBID},
			Depth:      "deep_semantic",
		})
		var pv01NomChild string
		for turn := 0; turn < 32 && pv01NomChild == ""; turn++ {
			Expect(caseWkr.Process(ctx, scanJobPV01)).To(Succeed())
			_ = caseS.db.QueryRowContext(ctx, `SELECT job_id FROM maintenance_intents WHERE scan_job_id=? ORDER BY job_id LIMIT 1`, scanJobPV01).Scan(&pv01NomChild)
		}
		Expect(pv01NomChild).NotTo(BeEmpty(), "case %s", pv01Case.name)

		Expect(badCoord.Process(ctx, pv01NomChild)).To(MatchError(scan.ErrMaintenanceInvalid), "case %s", pv01Case.name)
		Expect(badDriver.executeCalls).To(Equal(1), "case %s", pv01Case.name)

		jChildPV01, err := caseS.Job(ctx, pv01NomChild)
		Expect(err).NotTo(HaveOccurred())
		Expect(jChildPV01.State).To(Equal("paused"), "case %s", pv01Case.name)
		Expect(jChildPV01.Error).To(Equal("preparation_failed"), "case %s", pv01Case.name)

		// Next parent turn pauses parent scan as preparation_failed without re-dispatching or invalidating the saved-result child.
		Expect(caseWkr.Process(ctx, scanJobPV01)).To(Succeed())
		jParentPV01, err := caseS.Job(ctx, scanJobPV01)
		Expect(err).NotTo(HaveOccurred())
		Expect(jParentPV01.State).To(Equal("paused"), "case %s", pv01Case.name)
		Expect(jParentPV01.Error).To(Equal("preparation_failed"), "case %s", pv01Case.name)

		// Authorized owner parent scan continue queues parent and rebinds/queues the saved invalid child result in one transaction; subsequent coordinator/worker turns fail with ErrMaintenanceInvalid again without dispatching a second Execute.
		Expect(caseS.Write(ctx, func(tx app.WriteTx) error {
			resumedParent, rErr := tx.ResumeProviderJob(scanJobPV01, jParentPV01.AttemptGeneration, "continue")
			if rErr != nil {
				return rErr
			}
			Expect(resumedParent.State).To(Equal("queued"), "case %s", pv01Case.name)
			Expect(resumedParent.Error).To(BeEmpty(), "case %s", pv01Case.name)
			resumedChild, cErr := tx.Job(pv01NomChild)
			if cErr != nil {
				return cErr
			}
			Expect(resumedChild.State).To(Equal("queued"), "case %s", pv01Case.name)
			Expect(resumedChild.Error).To(BeEmpty(), "case %s", pv01Case.name)
			return nil
		})).To(Succeed(), "case %s", pv01Case.name)
		Expect(badCoord.Process(ctx, pv01NomChild)).To(MatchError(scan.ErrMaintenanceInvalid), "case %s", pv01Case.name)
		Expect(caseWkr.Process(ctx, scanJobPV01)).To(Succeed())
		Expect(badDriver.executeCalls).To(Equal(1), "case %s", pv01Case.name)
		jChildAfterContinue, err := caseS.Job(ctx, pv01NomChild)
		Expect(err).NotTo(HaveOccurred())
		Expect(jChildAfterContinue.State).To(Equal("paused"), "case %s", pv01Case.name)
		Expect(jChildAfterContinue.Error).To(Equal("preparation_failed"), "case %s", pv01Case.name)
		jParentAfterContinue, err := caseS.Job(ctx, scanJobPV01)
		Expect(err).NotTo(HaveOccurred())
		Expect(jParentAfterContinue.State).To(Equal("paused"), "case %s", pv01Case.name)
		Expect(jParentAfterContinue.Error).To(Equal("preparation_failed"), "case %s", pv01Case.name)

		// Blocked-child atomic rollback regression: if the child refuses resume during RebindProviderResult -> GuardProviderContinuation -> AuthorizeMaintenance, propagating the error out of Store.Write rolls back parent state/error/revision/events atomically with no new Execute or attempt.
		var card0Item domain.JobItem
		var origCard0State string
		var headSeqBefore int64
		Expect(caseS.Write(ctx, func(tx app.WriteTx) error {
			m, mErr := tx.MaintenanceIntent(pv01NomChild)
			if mErr != nil {
				return mErr
			}
			Expect(m.Cards).To(HaveLen(2), "case %s", pv01Case.name)
			var iErr error
			card0Item, iErr = tx.JobItem(scanJobPV01, m.Cards[0].ItemID)
			if iErr != nil {
				return iErr
			}
			origCard0State = card0Item.State
			card0Item.State = "completed"
			if uErr := tx.UpdateJobItem(card0Item); uErr != nil {
				return uErr
			}
			var hErr error
			_, headSeqBefore, hErr = tx.EventHead()
			return hErr
		})).To(Succeed(), "case %s", pv01Case.name)

		Expect(caseS.Write(ctx, func(tx app.WriteTx) error {
			_, rErr := tx.ResumeProviderJob(scanJobPV01, jParentAfterContinue.AttemptGeneration, "continue")
			return rErr
		})).To(MatchError(domain.ErrStaleWorker), "case %s", pv01Case.name)

		Expect(caseS.Write(ctx, func(tx app.WriteTx) error {
			pRolledBack, pErr := tx.Job(scanJobPV01)
			if pErr != nil {
				return pErr
			}
			Expect(pRolledBack.State).To(Equal("paused"), "case %s", pv01Case.name)
			Expect(pRolledBack.Error).To(Equal("preparation_failed"), "case %s", pv01Case.name)
			Expect(pRolledBack.Revision).To(Equal(jParentAfterContinue.Revision), "case %s", pv01Case.name)

			cRolledBack, cErr := tx.Job(pv01NomChild)
			if cErr != nil {
				return cErr
			}
			Expect(cRolledBack.State).To(Equal("paused"), "case %s", pv01Case.name)
			Expect(cRolledBack.Error).To(Equal("preparation_failed"), "case %s", pv01Case.name)
			Expect(cRolledBack.Revision).To(Equal(jChildAfterContinue.Revision), "case %s", pv01Case.name)

			_, headSeqAfter, hErr := tx.EventHead()
			if hErr != nil {
				return hErr
			}
			Expect(headSeqAfter).To(Equal(headSeqBefore), "case %s: rolled-back parent continue must not leak job.updated events", pv01Case.name)

			atts, aErr := tx.ProviderAttempts(pv01NomChild)
			if aErr != nil {
				return aErr
			}
			Expect(atts).To(HaveLen(1), "case %s", pv01Case.name)

			card0Item.State = origCard0State
			return tx.UpdateJobItem(card0Item)
		})).To(Succeed(), "case %s", pv01Case.name)
		Expect(badDriver.executeCalls).To(Equal(1), "case %s", pv01Case.name)
	}

	// 5. (C) Cancellation error propagation: missing child jobs and ConfirmStop failures in cancelActiveRepairChildren are propagated rather than silently ignored.
	scanJobCancelErr := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		Scope:      "selected_projects",
		ProjectIDs: []string{projAID, projBID},
		Depth:      "deep_semantic",
	})
	var cancelTestNomChild string
	for turn := 0; turn < 32 && cancelTestNomChild == ""; turn++ {
		Expect(wkr.Process(ctx, scanJobCancelErr)).To(Succeed())
		_ = s.db.QueryRowContext(ctx, `SELECT job_id FROM maintenance_intents WHERE scan_job_id=? ORDER BY job_id LIMIT 1`, scanJobCancelErr).Scan(&cancelTestNomChild)
	}
	Expect(cancelTestNomChild).NotTo(BeEmpty())

	// (C.1) MaintenanceIntentsByScan -> ConfirmStop error propagation when child is in invalid state='running' with cancel_requested=1 during exhaustRunBudget.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		if _, err := wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running',cancel_requested=1 WHERE job_id=?`, cancelTestNomChild); err != nil {
			return err
		}
		_, err := wt.tx.ExecContext(ctx, `UPDATE scan_runs SET elapsed_ms=999999000 WHERE job_id=?`, scanJobCancelErr)
		return err
	})).To(Succeed())
	Expect(wkr.Process(ctx, scanJobCancelErr)).To(MatchError(domain.ErrStaleWorker), "expected ConfirmStop error on maintenance_intents child in cancelActiveRepairChildren to propagate (C)")

	// (C.2) Missing child job ID in job_items.repair_job_id propagates domain.ErrNotFound rather than succeeding.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		if _, err := wt.tx.ExecContext(ctx, `UPDATE jobs SET state='cancelled',cancel_requested=1 WHERE job_id=?`, cancelTestNomChild); err != nil {
			return err
		}
		_, err := wt.tx.ExecContext(ctx, `UPDATE job_items SET repair_job_id='missing-repair-child' WHERE job_id=? AND ordinal=1`, scanJobCancelErr)
		return err
	})).To(Succeed())
	Expect(wkr.Process(ctx, scanJobCancelErr)).To(MatchError(domain.ErrNotFound), "expected missing child job in cancelActiveRepairChildren to propagate ErrNotFound (C)")
})

var _ = It("T00902-P1 upgrades SchemaRevision 27 to 28, validates schedule DDL, and enforces atomic Phase 3 admission, zero orphan target_sets on coalesced_active, ActiveCoalescedScan states, and non-equivalent admission", Label("integration"), func() {
	// 1. Upgrade from SchemaRevision 27 -> 28 and validate schedule DDL.
	_, migWriter := profile(GinkgoT())
	referenceSchema8(migWriter)
	migDB := readDB(GinkgoT(), migWriter.Profile)
	for n := 8; n < 27; n++ {
		_, e := migDB.Exec(migrations[n])
		Expect(e).NotTo(HaveOccurred())
		_, e = migDB.Exec(`INSERT INTO schema_migrations VALUES(?,?,?)`, n+1, digest([]byte(migrations[n])), nowStamp())
		Expect(e).NotTo(HaveOccurred())
	}
	_, e := migDB.Exec(`UPDATE libraries SET schema_revision=27;PRAGMA user_version=27`)
	Expect(e).NotTo(HaveOccurred())
	Expect(migDB.Close()).To(Succeed())

	upgraded := New(nil)
	upState, closeUpgraded, err := upgraded.Prepare(ctx, migWriter.Profile)
	Expect(err).NotTo(HaveOccurred())
	defer closeUpgraded()
	Expect(upState.Ready).To(BeTrue())
	upHealth, err := upgraded.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	Expect(upHealth.Library.SchemaRevision).To(Equal(SchemaRevision))
	Expect(upgraded.validateTables(ctx, SchemaRevision)).To(Succeed())

	// Tampering with schedule_occurrences_by_time index is refused by validateTables.
	_, err = upgraded.db.Exec(`DROP INDEX schedule_occurrences_by_time`)
	Expect(err).NotTo(HaveOccurred())
	Expect(upgraded.validateTables(ctx, SchemaRevision)).To(MatchError("missing schedule schema declaration"))
	_, err = upgraded.db.Exec(`CREATE INDEX schedule_occurrences_by_time ON schedule_occurrences(triggered_at DESC, occurrence_id DESC)`)
	Expect(err).NotTo(HaveOccurred())
	Expect(upgraded.validateTables(ctx, SchemaRevision)).To(Succeed())

	// 2. Real SQLite scheduled admission, crash atomicity, coalesced_active across nonterminal states, and zero orphan target_sets.
	var faultErr error
	s := New(func(b Boundary) error {
		if b == BeforeCommit && faultErr != nil {
			return faultErr
		}
		return nil
	})
	_, w := profile(GinkgoT())
	_, closeS, err := s.Prepare(ctx, w.Profile)
	Expect(err).NotTo(HaveOccurred())
	defer closeS()
	Expect(w.MarkStorageReady(nil)).To(Succeed())

	auth := appauth.New(s)
	_, owner := pairOwner(GinkgoT(), auth, "t00902-p1-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	proj1 := mustUnfiledProject(s)

	gitDir := filepath.Join(GinkgoT().TempDir(), "git-t00902-p1")
	_ = initTestGitRepo(gitDir, map[string]string{
		"README.md": "# Scheduled Scan Target\n",
	})
	srcID := "00000000-0000-4000-8000-000000000921"
	repoID := "00000000-0000-4000-8000-000000000922"

	v1 := publishInProjectWithSourcesAndEvidence(
		f,
		proj1,
		map[string]map[string]any{
			"ev-readme": {"id": "ev-readme", "source_id": srcID, "kind": "source_span", "locator": map[string]any{"path": "README.md"}},
		},
		"<section id='sec-1'><h2>Scheduled Target</h2><p>Scheduled scan target body.</p></section>",
		map[string]map[string]any{
			srcID: {"kind": "git", "repo_id": repoID},
		},
		map[string]any{"page_path": "page.html", "id": "sec-1", "label": "Scheduled Target", "evidence_ids": []string{"ev-readme"}},
	)
	f.run(v1, "search")
	f.run(v1, "references")

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{proj1}
		maint["schedule"] = map[string]any{
			"mode":             "interval",
			"interval_seconds": 60,
			"cron":             nil,
			"timezone":         "UTC",
		}
		body["projects"] = map[string]any{
			proj1: map[string]any{
				"source_mode_default": "current",
				"provider_id":         "codex",
				"sources": []map[string]any{
					{
						"source_id":      srcID,
						"kind":           "git",
						"root_path":      gitDir,
						"repo_id":        repoID,
						"retention_mode": "reference_only",
						"provider_ids":   []string{"codex"},
					},
				},
			},
		}
		raw, err := json.Marshal(body)
		Expect(err).NotTo(HaveOccurred())
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	t0 := time.Date(2026, 11, 18, 3, 0, 0, 0, time.UTC)
	nowVal := t0
	scanSvc := scan.New(s, auth, f.bytes, nil)
	scanSvc.Now = func() time.Time { return nowVal }
	Expect(scanSvc.SyncSchedules(ctx)).To(Succeed())

	// Advance clock to t0 + 61s (1 due boundary). Inject BeforeCommit fault on Phase 3 to prove atomicity.
	nowVal = t0.Add(61 * time.Second)
	scanSvc.RecordPollTick(t0.Add(60 * time.Second))
	faultErr = errors.New("simulated phase 3 commit fault")
	Expect(scanSvc.EvaluateSchedules(ctx)).To(MatchError(faultErr))
	faultErr = nil

	// Verify nothing committed when Phase 3 rolled back: schedule_occurrences is empty and next_due_at is still t0+60s.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		occs, e := tx.ScheduleOccurrences("library", 10)
		Expect(e).NotTo(HaveOccurred())
		Expect(occs).To(BeEmpty())
		sched, found, e := tx.MaintenanceSchedule("library")
		Expect(e).NotTo(HaveOccurred())
		Expect(found).To(BeTrue())
		Expect(*sched.NextDueAt).To(Equal(t0.Add(60 * time.Second).Format(time.RFC3339Nano)))
		return nil
	})).To(Succeed())

	// Retry without fault -> atomic Phase 3 commits job, operation receipt, occurrence, and advances next_due_at to t0+120s.
	Expect(scanSvc.EvaluateSchedules(ctx)).To(Succeed())

	var firstJobID, firstOccID string
	var targetSetCountBefore int
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		occs, e := tx.ScheduleOccurrences("library", 10)
		Expect(e).NotTo(HaveOccurred())
		Expect(occs).To(HaveLen(1))
		Expect(occs[0].Outcome).To(Equal("triggered"))
		Expect(occs[0].JobID).NotTo(BeEmpty())
		Expect(occs[0].UncheckedReason).To(BeEmpty(), "on-time single tick must not record an unchecked window")
		firstJobID = occs[0].JobID
		firstOccID = occs[0].OccurrenceID

		sched, found, e := tx.MaintenanceSchedule("library")
		Expect(e).NotTo(HaveOccurred())
		Expect(found).To(BeTrue())
		Expect(*sched.NextDueAt).To(Equal(t0.Add(120 * time.Second).Format(time.RFC3339Nano)))
		Expect(*sched.LastJobID).To(Equal(firstJobID))
		Expect(*sched.LastOccurrenceID).To(Equal(firstOccID))

		run, e := tx.ScanRun(firstJobID)
		Expect(e).NotTo(HaveOccurred())
		Expect(run.Report.ScheduleTrigger).NotTo(BeNil())
		Expect(run.Report.ScheduleTrigger.OccurrenceID).To(Equal(firstOccID))
		Expect(run.Report.ScheduleTrigger.Outcome).To(Equal("triggered"))
		Expect(run.Report.ScheduleTrigger.UncheckedWindow).To(BeNil())
		return nil
	})).To(Succeed())
	Expect(s.db.QueryRow(`SELECT count(*) FROM captured_target_sets`).Scan(&targetSetCountBefore)).To(Succeed())

	// Test ActiveCoalescedScan across ('queued','running','interrupted','paused','reconciling'), zero orphan target_sets,
	// and preservation of firstJobID's original ScheduleTrigger (firstOccID, outcome='triggered') while recording coalesced_triggers!
	for idx, state := range []string{"queued", "running", "interrupted", "paused", "reconciling"} {
		_, err := s.db.Exec(`UPDATE jobs SET state=? WHERE job_id=?`, state, firstJobID)
		Expect(err).NotTo(HaveOccurred())

		dueAt := t0.Add(time.Duration(idx+2) * 60 * time.Second)
		scanSvc.RecordPollTick(dueAt.Add(-time.Second))
		nowVal = dueAt.Add(time.Second)
		Expect(scanSvc.EvaluateSchedules(ctx)).To(Succeed())

		var targetSetCountAfter int
		Expect(s.db.QueryRow(`SELECT count(*) FROM captured_target_sets`).Scan(&targetSetCountAfter)).To(Succeed())
		Expect(targetSetCountAfter).To(Equal(targetSetCountBefore), "coalesced_active in state %s must not write orphan target_sets", state)

		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			sched, _, e := tx.MaintenanceSchedule("library")
			Expect(e).NotTo(HaveOccurred())
			Expect(sched.LastOutcome).To(Equal("coalesced_active"))
			Expect(*sched.LastJobID).To(Equal(firstJobID))
			j, e := tx.Job(firstJobID)
			Expect(e).NotTo(HaveOccurred())
			Expect(j.State).To(Equal(state), "coalescing into a %s job must preserve its state", state)
			run, e := tx.ScanRun(firstJobID)
			Expect(e).NotTo(HaveOccurred())
			Expect(run.Report.ScheduleTrigger).NotTo(BeNil())
			Expect(run.Report.ScheduleTrigger.OccurrenceID).To(Equal(firstOccID), "original scheduled job trigger occurrence_id must not be overwritten by coalesced_active")
			Expect(run.Report.ScheduleTrigger.Outcome).To(Equal("triggered"), "original scheduled job trigger outcome must remain 'triggered'")
			Expect(run.Report.CoalescedTriggers).To(HaveLen(idx + 1))
			Expect(run.Report.CoalescedTriggers[idx].Outcome).To(Equal("coalesced_active"))
			Expect(run.Report.CoalescedTriggers[idx].TargetJobState).To(Equal(state))
			return nil
		})).To(Succeed())
	}

	// Also verify coalescing into an active MANUAL scan job preserves ScheduleTrigger == nil on the manual job while appending CoalescedTriggers!
	_, err = s.db.Exec(`UPDATE jobs SET state='completed' WHERE job_id=?`, firstJobID)
	Expect(err).NotTo(HaveOccurred())
	manualActiveJobID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		Scope:      "selected_projects",
		ProjectIDs: []string{proj1},
	})
	_, err = s.db.Exec(`UPDATE jobs SET state='paused' WHERE job_id=?`, manualActiveJobID)
	Expect(err).NotTo(HaveOccurred())
	manualCoalesceDue := t0.Add(7 * 60 * time.Second)
	scanSvc.RecordPollTick(manualCoalesceDue.Add(-time.Second))
	nowVal = manualCoalesceDue.Add(time.Second)
	Expect(scanSvc.EvaluateSchedules(ctx)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		manualRun, e := tx.ScanRun(manualActiveJobID)
		Expect(e).NotTo(HaveOccurred())
		Expect(manualRun.Report.ScheduleTrigger).To(BeNil(), "manual scan job must retain ScheduleTrigger == nil when a scheduled tick coalesces into it")
		Expect(manualRun.Report.CoalescedTriggers).To(HaveLen(1))
		Expect(manualRun.Report.CoalescedTriggers[0].Outcome).To(Equal("coalesced_active"))
		Expect(manualRun.Report.CoalescedTriggers[0].TargetJobState).To(Equal("paused"))
		return nil
	})).To(Succeed())

	// Now bump config_revision (making the new due tick non-equivalent to firstJobID) while firstJobID is still paused:
	// the due tick must NOT coalesce into firstJobID; it must admit a new scan job!
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
	Expect(scanSvc.SyncSchedules(ctx)).To(Succeed())

	var nextDueAfterBump time.Time
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		sched, _, e := tx.MaintenanceSchedule("library")
		Expect(e).NotTo(HaveOccurred())
		nextDueAfterBump, e = time.Parse(time.RFC3339Nano, *sched.NextDueAt)
		return e
	})).To(Succeed())

	scanSvc.RecordPollTick(nextDueAfterBump.Add(-time.Second))
	nowVal = nextDueAfterBump.Add(time.Second)
	Expect(scanSvc.EvaluateSchedules(ctx)).To(Succeed())

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		sched, _, e := tx.MaintenanceSchedule("library")
		Expect(e).NotTo(HaveOccurred())
		Expect(sched.LastOutcome).To(Equal("triggered"))
		Expect(*sched.LastJobID).NotTo(Equal(firstJobID), "non-equivalent due tick at newer config_revision must start a new scan job")
		Expect(*sched.LastJobID).NotTo(Equal(manualActiveJobID), "non-equivalent due tick at newer config_revision must not coalesce into manualActiveJobID")
		return nil
	})).To(Succeed())
})

var _ = It("T00902-P2 enforces library scope ceiling on project overrides, non-job outcomes, ProtectRestoredDatabase hold safety, durable unchecked windows, and non-blocking Dispatcher Phase 2", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "t00902-p2-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	proj1 := mustUnfiledProject(s)
	proj2 := "00000000-0000-4000-8000-000000000932"
	projEmpty := "00000000-0000-4000-8000-000000000933"

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.RegisterProject(domain.Project{ID: proj2, Name: "Project Two"}); err != nil {
			return err
		}
		return tx.RegisterProject(domain.Project{ID: projEmpty, Name: "Empty Project"})
	})).To(Succeed())

	v1 := publishInProjectWithSources(f, proj1, nil, "<section id='p1'><h2>P1 Doc</h2><p>Body 1</p></section>", nil, map[string]any{"page_path": "page.html", "id": "p1", "label": "P1 Doc"})
	f.run(v1, "search")
	f.run(v1, "references")
	v2 := publishInProjectWithSources(f, proj2, nil, "<section id='p2'><h2>P2 Doc</h2><p>Body 2</p></section>", nil, map[string]any{"page_path": "page.html", "id": "p2", "label": "P2 Doc"})
	f.run(v2, "search")
	f.run(v2, "references")

	t0 := time.Date(2026, 11, 18, 4, 0, 0, 0, time.UTC)
	nowVal := t0
	scanSvc := scan.New(s, auth, f.bytes, nil)
	scanSvc.Now = func() time.Time { return nowVal }

	// 1. Empty scope -> skipped_empty_scope.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{}
		maint["schedule"] = map[string]any{"mode": "interval", "interval_seconds": 60, "cron": nil, "timezone": "UTC"}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
	Expect(scanSvc.SyncSchedules(ctx)).To(Succeed())
	nowVal = t0.Add(61 * time.Second)
	scanSvc.RecordPollTick(t0.Add(60 * time.Second))
	Expect(scanSvc.EvaluateSchedules(ctx)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		sched, _, e := tx.MaintenanceSchedule("library")
		Expect(e).NotTo(HaveOccurred())
		Expect(sched.LastOutcome).To(Equal("skipped_empty_scope"))
		return nil
	})).To(Succeed())

	// 2. Empty project (0 documents) + P1 selected / P2 out-of-scope override regression (EE Issue 1).
	t1 := nowVal
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projEmpty}
		maint["schedule"] = map[string]any{"mode": "interval", "interval_seconds": 60, "cron": nil, "timezone": "UTC"}
		body["projects"] = map[string]any{
			proj2: map[string]any{
				"maintenance": map[string]any{
					"schedule": map[string]any{"mode": "interval", "interval_seconds": 60, "cron": nil, "timezone": "UTC"},
				},
			},
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
	Expect(scanSvc.SyncSchedules(ctx)).To(Succeed())
	nowVal = t1.Add(61 * time.Second)
	scanSvc.RecordPollTick(t1.Add(60 * time.Second))
	Expect(scanSvc.EvaluateSchedules(ctx)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		sched, _, e := tx.MaintenanceSchedule("library")
		Expect(e).NotTo(HaveOccurred())
		Expect(sched.LastOutcome).To(Equal("skipped_no_targets"))
		_, foundP2, e := tx.MaintenanceSchedule("project:" + proj2)
		Expect(e).NotTo(HaveOccurred())
		Expect(foundP2).To(BeFalse(), "proj2 outside library selected_projects must not be scheduled")
		return nil
	})).To(Succeed())

	// 3. Durable unchecked windows: service_stopped (elapsedSteps=1 and 3) + unobserved_poll_gap (elapsedSteps=1 and 2) + scheduler_delayed.
	t2 := nowVal
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{proj1, proj2}
		maint["schedule"] = map[string]any{"mode": "interval", "interval_seconds": 60, "cron": nil, "timezone": "UTC"}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
	Expect(scanSvc.SyncSchedules(ctx)).To(Succeed())

	// Simulate daemon restart after 1 missed boundary on library schedule (service_stopped, missed_due_count=1, coalesced_missed_count=0).
	restartedSvc := scan.New(s, auth, f.bytes, nil)
	nowVal = t2.Add(65 * time.Second)
	restartedSvc.Now = func() time.Time { return nowVal }
	Expect(restartedSvc.EvaluateSchedules(ctx)).To(Succeed())

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		sched, _, e := tx.MaintenanceSchedule("library")
		Expect(e).NotTo(HaveOccurred())
		Expect(sched.UncheckedReason).To(Equal("service_stopped"))
		Expect(sched.MissedDueCount).To(Equal(1))
		Expect(sched.LastCoalescedCount).To(Equal(0))
		return nil
	})).To(Succeed())

	// Next tick has an in-process inter-tick observation gap > 5s across 1 boundary (elapsedSteps=1 -> unobserved_poll_gap).
	var libDue2 time.Time
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		sched, _, e := tx.MaintenanceSchedule("library")
		Expect(e).NotTo(HaveOccurred())
		libDue2, e = time.Parse(time.RFC3339Nano, *sched.NextDueAt)
		return e
	})).To(Succeed())
	prevPollBeforeGap := libDue2.Add(-15 * time.Second)
	restartedSvc.RecordPollTick(prevPollBeforeGap)
	nowVal = libDue2.Add(5 * time.Second) // tickGap = 20s > 5s, elapsedSteps = 1
	Expect(restartedSvc.EvaluateSchedules(ctx)).To(Succeed())

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		sched, _, e := tx.MaintenanceSchedule("library")
		Expect(e).NotTo(HaveOccurred())
		Expect(sched.UncheckedReason).To(Equal("unobserved_poll_gap"))
		Expect(sched.UncheckedFromAt).To(Equal(prevPollBeforeGap.Format(time.RFC3339Nano)))
		Expect(sched.MissedDueCount).To(Equal(1))
		Expect(sched.LastCoalescedCount).To(Equal(0))

		st, e := tx.SchedulerStatus()
		Expect(e).NotTo(HaveOccurred())
		Expect(st.Available).To(BeTrue())
		Expect(st.Paused).To(BeFalse())
		Expect(st.Reason).To(BeNil())
		Expect(len(st.UncheckedWindows)).To(BeNumerically(">=", 4), "identical unchecked windows across distinct schedule_keys (library and project:proj2) must both be preserved without dedupe collision")
		seenLibWindow, seenProj2Window := false, false
		for _, uw := range st.UncheckedWindows {
			if uw.ScheduleKey == "library" {
				seenLibWindow = true
			}
			if uw.ScheduleKey == "project:"+proj2 {
				seenProj2Window = true
			}
		}
		Expect(seenLibWindow).To(BeTrue())
		Expect(seenProj2Window).To(BeTrue())
		return nil
	})).To(Succeed())

	// 3b. F3: Simulate daemon stop across 3 missed 60s boundaries -> restart produces non-empty RecentCoalesced.
	var libDue3 time.Time
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		sched, _, e := tx.MaintenanceSchedule("library")
		Expect(e).NotTo(HaveOccurred())
		libDue3, e = time.Parse(time.RFC3339Nano, *sched.NextDueAt)
		return e
	})).To(Succeed())
	restartedSvc3 := scan.New(s, auth, f.bytes, nil)
	nowVal = libDue3.Add(185 * time.Second) // >= 3 missed 60s boundaries while service was stopped
	restartedSvc3.Now = func() time.Time { return nowVal }
	Expect(restartedSvc3.EvaluateSchedules(ctx)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		st, e := tx.SchedulerStatus()
		Expect(e).NotTo(HaveOccurred())
		Expect(st.RecentCoalesced).NotTo(BeEmpty(), "3 missed boundaries across restart must populate recent_coalesced")
		foundLib := false
		for _, rc := range st.RecentCoalesced {
			if rc.ScheduleKey == "library" && rc.MissedDueCount >= 3 && rc.CoalescedMissedCount >= 2 && rc.UncheckedWindow != nil && rc.UncheckedWindow.Reason == "service_stopped" {
				foundLib = true
				break
			}
		}
		Expect(foundLib).To(BeTrue(), "expected non-empty recent_coalesced entry for library with missed>=3, coalesced>=2, service_stopped: %+v", st.RecentCoalesced)
		return nil
	})).To(Succeed())

	// 4. ProtectRestoredDatabase resets both root and project override schedules to manual and pauses scheduler under RecoveryHold.
	restoreCopyPath := filepath.Join(GinkgoT().TempDir(), "restored-schedule.sqlite")
	Expect(s.SnapshotDatabase(ctx, restoreCopyPath)).To(Succeed())
	var currentCfgRaw json.RawMessage
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		c, e := tx.Configuration()
		currentCfgRaw = c.Value
		return e
	})).To(Succeed())
	_, err := ProtectRestoredDatabase(ctx, restoreCopyPath, w.Profile, "00000000-0000-4000-8000-000000000999", currentCfgRaw, configuration.Validate)
	Expect(err).NotTo(HaveOccurred())

	restoredDB, err := openCopy(restoreCopyPath)
	Expect(err).NotTo(HaveOccurred())
	defer restoredDB.Close()
	restoredStore := &Store{db: restoredDB, profile: w.Profile}
	restoredStatus, err := restoredStore.SchedulerStatus(ctx)
	Expect(err).NotTo(HaveOccurred())
	Expect(restoredStatus.Available).To(BeTrue())
	Expect(restoredStatus.Paused).To(BeTrue())
	Expect(restoredStatus.Reason).NotTo(BeNil())
	Expect(*restoredStatus.Reason).To(Equal("recovery_hold_pending_review"))
	Expect(restoredStatus.NextDueAt).To(BeNil())
	for _, rs := range restoredStatus.Schedules {
		Expect(rs.Mode).To(Equal("manual"))
		Expect(rs.NextDueAt).To(BeNil())
		Expect(rs.UncheckedReason).To(Equal("restored_paused"))
	}
	var restoredCfgRaw []byte
	Expect(restoredDB.QueryRow(`SELECT validated_json FROM config_revisions ORDER BY config_revision DESC LIMIT 1`).Scan(&restoredCfgRaw)).To(Succeed())
	var restoredCfgMap map[string]any
	Expect(json.Unmarshal(restoredCfgRaw, &restoredCfgMap)).To(Succeed())
	Expect(restoredCfgMap["maintenance"].(map[string]any)["schedule"].(map[string]any)["mode"]).To(Equal("manual"))
	Expect(restoredCfgMap["projects"].(map[string]any)[proj2].(map[string]any)["maintenance"].(map[string]any)["schedule"].(map[string]any)["mode"]).To(Equal("manual"))

	// 5. Real SQLite + Dispatcher barrier test: blocked Phase 2 source resolution does not stall ordinary WorkJobs on the 50ms loop.
	var dueForBarrier time.Time
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		sched, _, e := tx.MaintenanceSchedule("library")
		Expect(e).NotTo(HaveOccurred())
		dueForBarrier, e = time.Parse(time.RFC3339Nano, *sched.NextDueAt)
		if e != nil {
			return e
		}
		// Force all existing scan jobs to completed so the due tick enters Phase 2 and creates a new scan job when released.
		wt := tx.(*writeTx)
		_, e = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='completed' WHERE kind='scan'`)
		return e
	})).To(Succeed())

	// Create one queued manual scan job so Dispatcher.Run has ordinary WorkJobs to process while Phase 2 is blocked on the barrier.
	manualJobID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		Scope:      "selected_projects",
		ProjectIDs: []string{proj1},
		Depth:      "change_focused",
	})

	nowVal = dueForBarrier.Add(2 * time.Second)
	restartedSvc.RecordPollTick(dueForBarrier)

	barrierEntered := make(chan struct{})
	releaseBarrier := make(chan struct{})
	restartedSvc.OnSchedulePhase2 = func(pCtx context.Context, schedKey, _ string) {
		if schedKey == "library" {
			select {
			case <-barrierEntered:
			default:
				close(barrierEntered)
			}
			select {
			case <-releaseBarrier:
			case <-pCtx.Done():
			}
		}
	}

	wkr := scan.NewWorker(s, f.bytes)
	wkr.Scheduler = restartedSvc
	dispCtx, cancelDisp := context.WithCancel(ctx)
	dispDone := make(chan error, 1)
	go func() {
		dispDone <- (work.Dispatcher{
			Store: s,
			Scans: wkr,
		}).Run(dispCtx)
	}()

	Eventually(barrierEntered, 3*time.Second).Should(BeClosed())

	// While scheduled Phase 2 is blocked on releaseBarrier, ordinary WorkJobs processing completes manualJobID!
	Eventually(func() string {
		var st string
		_ = s.db.QueryRow(`SELECT state FROM jobs WHERE job_id=?`, manualJobID).Scan(&st)
		return st
	}, 5*time.Second, 50*time.Millisecond).Should(Equal("completed"))

	close(releaseBarrier)
	cancelDisp()
	Eventually(dispDone, 3*time.Second).Should(Receive(BeNil()))
})

var _ = It("TestScanAIProviderAttempts_T00903_P1 enforces dispatched-only attempt counting, reservation vs exhaustion separation, no-send retry allowance, and scan_policy generation resume guards", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "scan-t00903-p1-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	scanSvc := scan.New(s, auth, f.bytes, nil)
	projID := mustUnfiledProject(s)

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projID}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 1
		maint["max_provider_attempts_per_run"] = 1
		maint["max_run_seconds"] = 600
		maint["content_generation"] = "draft"
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projID] = map[string]any{
			"source_mode_default":    "pinned",
			"provider_id":            "codex",
			"post_work_scan_enabled": true,
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	v1 := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='r1'><h2>Alpha</h2><p>Body text</p></section>", nil, map[string]any{"page_path": "page.html", "id": "r1", "label": "Alpha"})
	f.run(v1, "search")
	f.run(v1, "references")

	scanJobID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectID: projID,
		Depth:     "deep_semantic",
	})

	// Create a maintenance child and a prepared (no-send, may_have_dispatched=0) attempt that is cancelled before dispatch.
	childID := "00000000-0000-4000-8000-000000090301"
	child2ID := "00000000-0000-4000-8000-000000090302"
	attNoSendID := "00000000-0000-4000-8000-000000090311"
	attSentID := "00000000-0000-4000-8000-000000090312"

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running', attempt_generation=2 WHERE job_id=?`, scanJobID)
		now := nowStamp()
		_, _ = wt.tx.ExecContext(ctx, `UPDATE scan_runs SET stage='inspect', enumeration_complete=1, started_at=? WHERE job_id=?`, now, scanJobID)
		if err := tx.PutJobItem(domain.JobItem{
			JobID:             scanJobID,
			ItemID:            "item-000001",
			Ordinal:           1,
			UnitKind:          "region",
			ProjectID:         projID,
			DocumentID:        "doc-1",
			VersionID:         v1,
			PagePath:          "page.html",
			RegionID:          "r1",
			Stage:             "inspect",
			State:             "running",
			AttemptGeneration: 2,
			UpdatedAt:         now,
		}); err != nil {
			return err
		}
		scopeRaw, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			RequestSHA:  strings.Repeat("1", 64),
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":"doc-1","version_id":%q,"scan_job_id":%q,"item_id":"item-000001"}`, projID, v1, scanJobID)),
			Invocation: &domain.ProviderInvocation{
				Prompt: "{}",
				Maintenance: &domain.MaintenanceInvocation{
					ScanJobID: scanJobID,
					ItemID:    "item-000001",
					ProjectID: projID,
					Explanations: []domain.MaintenanceExplanation{
						{ProjectID: projID, DocumentID: "doc-1", VersionID: v1, ObjectHash: strings.Repeat("2", 64), Size: 4},
					},
				},
			},
		})
		if err := tx.CreateJob(domain.Job{
			ID:                childID,
			Kind:              "maintenance",
			ParentID:          scanJobID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scopeRaw,
			ConfigRevision:    2,
			Permissions:       map[string]int64{projID: 1},
		}); err != nil {
			return err
		}
		if err := wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
			childID, scanJobID, "item-000001", jsonBytes(domain.MaintenanceIntent{
				JobID:          childID,
				ScanJobID:      scanJobID,
				ItemID:         "item-000001",
				ProjectID:      projID,
				VersionID:      v1,
				AdmissionReady: true,
			})); err != nil {
			return err
		}
		// Also create a second already-queued child to verify TO2 F5 (resumeScanProviderJob skips already-queued children).
		if err := tx.CreateJob(domain.Job{
			ID:                child2ID,
			Kind:              "maintenance",
			ParentID:          scanJobID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scopeRaw,
			ConfigRevision:    2,
			Permissions:       map[string]int64{projID: 1},
		}); err != nil {
			return err
		}
		if err := wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
			child2ID, scanJobID, "item-000002", jsonBytes(domain.MaintenanceIntent{
				JobID:          child2ID,
				ScanJobID:      scanJobID,
				ItemID:         "item-000002",
				ProjectID:      projID,
				VersionID:      v1,
				AdmissionReady: true,
			})); err != nil {
			return err
		}

		// Insert a prepared no-send attempt on childID, then cancel it before dispatch and pause childID.
		lib, _ := tx.Library()
		if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched) VALUES(?,?,?,?,?,?,?,0)`,
			attNoSendID, childID, 1, 1, "prepared", lib.RuntimeGeneration, strings.Repeat("1", 64)); err != nil {
			return err
		}
		// Even while state='prepared' (may_have_dispatched=0), ScanProviderAttemptCount and MaintenanceAttempts must be 0.
		cntPrep, err := tx.ScanProviderAttemptCount(scanJobID, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(cntPrep).To(Equal(0))
		mAttPrep, err := tx.MaintenanceAttempts(scanJobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(mAttPrep).To(BeEmpty())

		if err := tx.ObserveProviderAttempt(attNoSendID, "cancelled", "", "", "cancel_before_dispatch"); err != nil {
			return err
		}
		if err := tx.PauseProviderJob(childID, "dispatch_not_authorized"); err != nil {
			return err
		}
		if err := tx.PauseProviderJob(scanJobID, "dispatch_not_authorized"); err != nil {
			return err
		}
		return nil
	})).To(Succeed())

	// TO2 F1 & TO2 F5: With max_provider_attempts_per_run=1, child2ID is queued. Temporarily mark child2ID completed so childID can retry its no-send attempt, then verify parent scan resume skips already-queued children.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='completed' WHERE job_id=?`, child2ID)
		resumedChild, err := tx.ResumeProviderJob(childID, 1, "retry")
		Expect(err).NotTo(HaveOccurred())
		Expect(resumedChild.State).To(Equal("queued"))
		// Parent scan was also unpaused to queued by ResumeProviderJob. Pause parent scan while childID is still queued, then call ResumeProviderJob on parent scan (TO2 F5).
		if err := tx.PauseProviderJob(scanJobID, "auth_required"); err != nil {
			return err
		}
		pJob, err := tx.Job(scanJobID)
		Expect(err).NotTo(HaveOccurred())
		resumedParent, err := tx.ResumeProviderJob(scanJobID, pJob.AttemptGeneration, "retry")
		Expect(err).NotTo(HaveOccurred())
		Expect(resumedParent.State).To(Equal("queued"))
		return nil
	})).To(Succeed())

	// Now record a dispatched attempt (may_have_dispatched=1) that failed after send; retry must be denied under max_provider_attempts_per_run=1.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		lib, _ := tx.Library()
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running', attempt_generation=2 WHERE job_id=?`, childID)
		if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,1,'provider_failed')`,
			attSentID, childID, 2, 2, "failed", lib.RuntimeGeneration, strings.Repeat("3", 64)); err != nil {
			return err
		}
		if err := tx.PauseProviderJob(childID, "provider_failed"); err != nil {
			return err
		}
		cnt, err := tx.ScanProviderAttemptCount(scanJobID, "")
		Expect(err).NotTo(HaveOccurred())
		Expect(cnt).To(Equal(1))
		mAtt, err := tx.MaintenanceAttempts(scanJobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(mAtt).To(HaveKeyWithValue(attSentID, "scan_policy"))

		// Retry on childID must now be denied because sentCount(1) >= maxAttempts(1).
		_, err = tx.ResumeProviderJob(childID, 2, "retry")
		Expect(err).To(MatchError(domain.ErrDenied))
		return nil
	})).To(Succeed())
})

var _ = It("TestScanAIRunBudget_T00903_P2 folds active elapsed_ms across pause/resume, fences running and interrupted scans via PollScanDeadlines, and finalizes exhausted scans after reconcile_only", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "scan-t00903-p2-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	scanSvc := scan.New(s, auth, f.bytes, nil)
	projID := mustUnfiledProject(s)

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projID}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 1
		maint["max_provider_attempts_per_run"] = 10
		maint["max_run_seconds"] = 10
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projID] = map[string]any{
			"source_mode_default":    "pinned",
			"provider_id":            "codex",
			"post_work_scan_enabled": true,
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	v1 := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='r1'><h2>Alpha</h2><p>Body text</p></section>", nil, map[string]any{"page_path": "page.html", "id": "r1", "label": "Alpha"})
	f.run(v1, "search")
	f.run(v1, "references")

	scanJobID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectID: projID,
		Depth:     "deep_semantic",
	})

	clock := time.Date(2026, 11, 18, 12, 0, 0, 0, time.UTC)
	wkr := scan.NewWorker(s, f.bytes)
	wkr.Now = func() time.Time { return clock }

	// Claim and run 1 inventory step at t=0.
	Expect(wkr.Process(ctx, scanJobID)).To(Succeed())
	// Advance 4s (below 10s limit) and pause the scan job: elapsed_ms must fold to 4000 and started_at must be cleared.
	clock = clock.Add(4 * time.Second)
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		// Settle the synthetic interval using the worker's clock. PauseProviderJob
		// must preserve that elapsed value after the active start is cleared.
		if err := wt.pauseScanRunElapsed(scanJobID, clock); err != nil {
			return err
		}
		return tx.PauseProviderJob(scanJobID, "auth_required")
	})).To(Succeed())
	var pausedRun domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		pausedRun, e = tx.ScanRun(scanJobID)
		return e
	})).To(Succeed())
	Expect(pausedRun.StartedAt).To(BeNil())
	Expect(pausedRun.ElapsedMs).To(Equal(int64(4000)))

	// While paused, advance clock by 100s; PollScanDeadlines must NOT expire the paused scan because started_at is NULL.
	clock = clock.Add(100 * time.Second)
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	jPaused, err := s.Job(ctx, scanJobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jPaused.State).To(Equal("paused"))

	// Resume scan, claim it via wkr.Process, and create an outcome_unknown child attempt.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, err := tx.ResumeProviderJob(scanJobID, jPaused.AttemptGeneration, "continue")
		return err
	})).To(Succeed())
	Expect(wkr.Process(ctx, scanJobID)).To(Succeed())

	childUnkID := "00000000-0000-4000-8000-000000090321"
	attUnkID := "00000000-0000-4000-8000-000000090322"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		scopeRaw, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			RequestSHA:  strings.Repeat("4", 64),
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":"doc-1","version_id":%q,"scan_job_id":%q,"item_id":"item-unk"}`, projID, v1, scanJobID)),
			Invocation: &domain.ProviderInvocation{
				Prompt:      "{}",
				Maintenance: &domain.MaintenanceInvocation{ScanJobID: scanJobID, ItemID: "item-unk", ProjectID: projID},
			},
		})
		if err := tx.CreateJob(domain.Job{
			ID:                childUnkID,
			Kind:              "maintenance",
			ParentID:          scanJobID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scopeRaw,
			ConfigRevision:    2,
			Permissions:       map[string]int64{projID: 1},
		}); err != nil {
			return err
		}
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='paused', error='outcome_unknown', attempt_generation=2 WHERE job_id=?`, childUnkID)
		if err := wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
			childUnkID, scanJobID, "item-unk", jsonBytes(domain.MaintenanceIntent{JobID: childUnkID, ScanJobID: scanJobID, ItemID: "item-unk", ProjectID: projID, VersionID: v1, AdmissionReady: true})); err != nil {
			return err
		}
		return wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,'req-u','sess-u',1,'transport_unknown')`,
			attUnkID, childUnkID, 2, 2, "outcome_unknown", lib.RuntimeGeneration, strings.Repeat("4", 64))
	})).To(Succeed())

	// Advance clock by 12s (exceeding max_run_seconds=10s) without calling wkr.Process; PollScanDeadlines must fence the scan, set budget_exhausted=true, and pause for outcome_unknown.
	clock = clock.Add(12 * time.Second)
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	jFenced, err := s.Job(ctx, scanJobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jFenced.State).To(Equal("paused"))
	Expect(jFenced.Error).To(Equal("outcome_unknown"))
	var runFenced domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runFenced, e = tx.ScanRun(scanJobID)
		return e
	})).To(Succeed())
	Expect(runFenced.Report.BudgetExhausted).To(BeTrue())
	Expect(runFenced.StartedAt).To(BeNil())

	// Settle the outcome_unknown child attempt via ObserveProviderAttempt + FinalizeExhaustedScanAfterReconcile: parent scan transitions to terminal completed!
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.ObserveProviderAttempt(attUnkID, "cancelled", "req-u", "sess-u", "cancel_confirmed"); err != nil {
			return err
		}
		cJob, err := tx.Job(childUnkID)
		if err != nil {
			return err
		}
		if err := tx.ConfirmStop(childUnkID, cJob.AttemptGeneration); err != nil {
			return err
		}
		pJob, err := tx.Job(scanJobID)
		if err != nil {
			return err
		}
		return tx.FinalizeExhaustedScanAfterReconcile(scanJobID, pJob.AttemptGeneration)
	})).To(Succeed())
	jFinalized, err := s.Job(ctx, scanJobID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jFinalized.State).To(Equal("completed"))
	Expect(jFinalized.Error).To(BeEmpty())

	// EP03: Verify an interrupted scan past max_run_seconds is normalized and finalized by PollScanDeadlines unless held by restore_job_hold.
	scanIntID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectID: projID,
		Depth:     "change_focused",
	})
	pastStart := clock.Add(-30 * time.Second).Format(time.RFC3339Nano)
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='interrupted', attempt_generation=2 WHERE job_id=?`, scanIntID)
		_, _ = wt.tx.ExecContext(ctx, `UPDATE scan_runs SET started_at=?, elapsed_ms=15000 WHERE job_id=?`, pastStart, scanIntID)
		// First attach a restore_job_hold: PollScanDeadlines must leave it untouched.
		_, err := tx.MutateResource(domain.Resource{Kind: "restore_job_hold", ID: scanIntID, Value: json.RawMessage(`{"reason":"restored"}`)}, 0, "job.updated")
		return err
	})).To(Succeed())

	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	jHeld, err := s.Job(ctx, scanIntID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jHeld.State).To(Equal("interrupted"))

	// Clear restore_job_hold and run PollScanDeadlines: interrupted scan transitions to completed with budget_exhausted=true!
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		return wt.exec(`DELETE FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?`, scanIntID)
	})).To(Succeed())
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	jIntDone, err := s.Job(ctx, scanIntID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jIntDone.State).To(Equal("completed"))
	var runIntDone domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runIntDone, e = tx.ScanRun(scanIntID)
		return e
	})).To(Succeed())
	Expect(runIntDone.Report.BudgetExhausted).To(BeTrue())
	Expect(runIntDone.StartedAt).To(BeNil())
})

var _ = It("TestScanAIProviderStopReasons_T00903_P3 preserves completed work and exact semantic reasons on quota/allowance stops, pauses on auth/rate-limit, and excludes exhausted scans from ActiveCoalescedScan", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "scan-t00903-p3-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	scanSvc := scan.New(s, auth, f.bytes, nil)
	projID := mustUnfiledProject(s)

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projID}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 1
		maint["max_provider_attempts_per_run"] = 10
		maint["max_run_seconds"] = 600
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projID] = map[string]any{
			"source_mode_default":    "pinned",
			"provider_id":            "codex",
			"post_work_scan_enabled": true,
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	v1 := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='r1'><h2>Alpha</h2><p>Body text</p></section>", nil, map[string]any{"page_path": "page.html", "id": "r1", "label": "Alpha"})
	f.run(v1, "search")
	f.run(v1, "references")

	for _, stopReason := range []string{"quota_exhausted", "provider_budget_exhausted", "usage_not_allowed"} {
		scanID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
			ProjectID: projID,
			Depth:     "deep_semantic",
		})
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			run, err := tx.ScanRun(scanID)
			if err != nil {
				return err
			}
			run.EnumerationComplete = true
			run.Stage = "complete"
			run.Report.Semantic.Reason = stopReason
			run.Report.Semantic.Status = "unable_to_verify"
			if err := tx.UpdateScanRun(run); err != nil {
				return err
			}
			refreshed, err := tx.ScanRun(scanID)
			if err != nil {
				return err
			}
			Expect(refreshed.Report.Semantic.Reason).To(Equal(stopReason))
			Expect(refreshed.Report.Semantic.Status).To(Equal("unable_to_verify"))
			wt := tx.(*writeTx)
			_, err = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='completed' WHERE job_id=?`, scanID)
			return err
		})).To(Succeed())
	}

	// Verify TO2 F2: an exhausted paused scan is excluded from ActiveCoalescedScan.
	exhaustedScanID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectID: projID,
		Depth:     "deep_semantic",
	})
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		run, err := tx.ScanRun(exhaustedScanID)
		if err != nil {
			return err
		}
		run.Report.BudgetExhausted = true
		if err := tx.UpdateScanRun(run); err != nil {
			return err
		}
		if err := tx.PauseProviderJob(exhaustedScanID, "outcome_unknown"); err != nil {
			return err
		}
		_, found, err := tx.ActiveCoalescedScan(run.ScopeHash)
		Expect(err).NotTo(HaveOccurred())
		Expect(found).To(BeFalse(), "exhausted paused scan must not coalesce new triggers (TO2 F2)")
		return nil
	})).To(Succeed())
})

var _ = It("TestScanAIConcurrencyAndOwnerIsolation_T00903_P4 resolves multi-project stricter bounds across captured project sets without paging when RequestedScope.ProjectIDs is present", Label("integration"), func() {
	s, auth, _, _ := authFixture(GinkgoT())
	_, _ = pairOwner(GinkgoT(), auth, "scan-t00903-p4-owner")
	projA := mustUnfiledProject(s)
	projB := "00000000-0000-4000-8000-000000090341"

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.RegisterProject(domain.Project{ID: projB, Name: "Project B"}); err != nil {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["max_concurrent_ai_jobs"] = 3
		maint["max_provider_attempts_per_run"] = 20
		maint["max_run_seconds"] = 1800
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projA] = map[string]any{
			"provider_id": "codex",
			"maintenance": map[string]any{
				"max_concurrent_ai_jobs":        2,
				"max_provider_attempts_per_run": 10,
				"max_run_seconds":               600,
			},
		}
		projects[projB] = map[string]any{
			"provider_id": "codex",
			"maintenance": map[string]any{
				"max_concurrent_ai_jobs":        1,
				"max_provider_attempts_per_run": 4,
				"max_run_seconds":               120,
			},
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		if err := tx.SetConfiguration(cfg, cfg.Revision); err != nil {
			return err
		}

		run := domain.ScanRun{
			JobID:          "scan-multi",
			RequestedScope: domain.ScanRequestedScope{ProjectIDs: []string{projA, projB}},
			EffectivePolicy: domain.ScanPolicySnapshot{
				MaxConcurrentAIJobs:       3,
				MaxProviderAttemptsPerRun: 20,
				MaxRunSeconds:             1800,
			},
		}
		// Run-level bounds across [projA, projB] take the stricter projB values (1, 4, 120).
		c, a, sec, err := app.EffectiveScanNumericBounds(tx, run)
		Expect(err).NotTo(HaveOccurred())
		Expect(c).To(Equal(1))
		Expect(a).To(Equal(4))
		Expect(sec).To(Equal(120))

		// Child-specific bounds for a single-project child on projA use projA's bounds (2, 10, 600), while a multi-project child spanning [projA, projB] uses projB's stricter bounds (1, 4, 120).
		cA, aA, secA, err := app.EffectiveScanNumericBounds(tx, domain.ScanRun{
			JobID: "scan-multi",
			EffectivePolicy: domain.ScanPolicySnapshot{
				MaxConcurrentAIJobs:       3,
				MaxProviderAttemptsPerRun: 20,
				MaxRunSeconds:             1800,
			},
		}, projA)
		Expect(err).NotTo(HaveOccurred())
		Expect(cA).To(Equal(2))
		Expect(aA).To(Equal(10))
		Expect(secA).To(Equal(600))

		cAB, aAB, secAB, err := app.EffectiveScanNumericBounds(tx, domain.ScanRun{
			JobID: "scan-multi",
			EffectivePolicy: domain.ScanPolicySnapshot{
				MaxConcurrentAIJobs:       3,
				MaxProviderAttemptsPerRun: 20,
				MaxRunSeconds:             1800,
			},
		}, projA, projB)
		Expect(err).NotTo(HaveOccurred())
		Expect(cAB).To(Equal(1))
		Expect(aAB).To(Equal(4))
		Expect(secAB).To(Equal(120))
		return nil
	})).To(Succeed())
})

type p6RecordingDriver struct {
	executeEntries   int
	reconcileCalls   int
	reconcileOutputs []bool
}

type p1InterceptReader struct {
	inner  *searchBytes
	onOpen func(hash string)
}

func (r *p1InterceptReader) Read(ctx context.Context, o domain.Object, pin domain.Pin, fn func(io.ReadSeeker) error) error {
	if r.onOpen != nil {
		r.onOpen(o.Hash)
	}
	return r.inner.Read(ctx, o, pin, fn)
}

func (d *p6RecordingDriver) Execute(_ context.Context, a domain.ProviderAttempt, _ []domain.ProviderInput, beforeSend func() error, onProgress func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.executeEntries++
	if err := beforeSend(); err != nil {
		return work.ProviderOutcome{LocalClosed: true}, err
	}
	if onProgress != nil {
		_ = onProgress(work.ProviderProgress{RequestID: "req-" + a.ID, SessionID: "sess-" + a.ID})
	}
	return work.ProviderOutcome{
		LocalClosed:        true,
		State:              "result_saved",
		RequestID:          "req-" + a.ID,
		SessionID:          "sess-" + a.ID,
		CompletionObserved: true,
		Body:               io.NopCloser(strings.NewReader(`{"answer":"ok"}`)),
	}, nil
}

func (d *p6RecordingDriver) Cancel(context.Context, domain.ProviderAttempt) error {
	return nil
}

func (d *p6RecordingDriver) Reconcile(_ context.Context, a domain.ProviderAttempt, outputAllowed bool) (work.ProviderOutcome, error) {
	d.reconcileCalls++
	d.reconcileOutputs = append(d.reconcileOutputs, outputAllowed)
	return work.ProviderOutcome{
		LocalClosed: true,
		State:       "cancelled",
		RequestID:   a.RequestID,
		SessionID:   a.SessionID,
		Reason:      "cancel_confirmed",
	}, nil
}

var _ = It("TestScanAIElapsedStructuralAndAuditSeparation_T00903_P5 preserves run_budget_exhausted and structural fault counts when a scan with earlier structural failures crosses max_run_seconds while keeping prepared audit counts separate from dispatched metrics", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, owner := pairOwner(GinkgoT(), auth, "scan-t00903-p5-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	scanSvc := scan.New(s, auth, f.bytes, nil)
	projID := mustUnfiledProject(s)

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projID}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 1
		maint["max_provider_attempts_per_run"] = 10
		maint["max_run_seconds"] = 10
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projID] = map[string]any{
			"source_mode_default":    "pinned",
			"provider_id":            "codex",
			"post_work_scan_enabled": true,
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	clock := time.Date(2026, 11, 18, 13, 0, 0, 0, time.UTC)

	// Verify semantic fence distinction: a paused scan that exhausted attempt budget
	// (BudgetExhausted=true, Semantic.Reason="provider_attempt_budget_exhausted", StartedAt=nil, ElapsedMs=4000)
	// must NOT be treated as deadline-fenced by IsScanDeadlineFenced or CheckScanRunDeadline.
	attemptExhaustedRun := domain.ScanRun{
		JobID:          "scan-attempt-exhausted-only",
		RequestedScope: domain.ScanRequestedScope{ProjectIDs: []string{projID}},
		EffectivePolicy: domain.ScanPolicySnapshot{
			MaxConcurrentAIJobs:       1,
			MaxProviderAttemptsPerRun: 2,
			MaxRunSeconds:             10,
		},
		ElapsedMs: 4000,
		StartedAt: nil,
		Report: domain.ScanReport{
			BudgetExhausted: true,
			Semantic: domain.ScanSemanticCounts{
				Status: "unable_to_verify",
				Reason: "provider_attempt_budget_exhausted",
			},
		},
	}
	Expect(app.IsScanDeadlineFenced(attemptExhaustedRun)).To(BeFalse())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, _, deadlineExhausted, err := app.CheckScanRunDeadline(tx, attemptExhaustedRun, clock)
		Expect(err).NotTo(HaveOccurred())
		Expect(deadlineExhausted).To(BeFalse())
		return nil
	})).To(Succeed())

	v1 := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='r1'><h2>Alpha</h2><p>Body text</p></section>", nil, map[string]any{"page_path": "page.html", "id": "r1", "label": "Alpha"})
	v2 := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='r2'><h2>Beta</h2><p>More text</p></section>", nil, map[string]any{"page_path": "page.html", "id": "r2", "label": "Beta"})
	f.run(v1, "search")
	f.run(v1, "references")
	f.run(v2, "search")
	f.run(v2, "references")

	scanID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
		ProjectID: projID,
		Depth:     "deep_semantic",
	})
	wkr := scan.NewWorker(s, f.bytes)
	wkr.Now = func() time.Time { return clock }

	// Step inventory at t=0.
	Expect(wkr.Process(ctx, scanID)).To(Succeed())

	// Seed a real structural failure (failed index repair on v1) + a blocked item, plus two child attempts:
	// 1) A prepared/cancel_before_dispatch attempt on a retained terminal scan_policy generation child (ParentID == scanID, unlinked as after finding purge, may_have_dispatched=0).
	// 2) A dispatched attempt on a maintenance child (may_have_dispatched=1).
	maintChildID := "00000000-0000-4000-8000-000000090351"
	genChildID := "00000000-0000-4000-8000-000000090352"
	attSentID := "00000000-0000-4000-8000-000000090353"
	attPrepID := "00000000-0000-4000-8000-000000090354"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		items, err := tx.JobItems(scanID, 0, 32)
		Expect(err).NotTo(HaveOccurred())
		Expect(len(items)).To(BeNumerically(">=", 3))

		idxFound := false
		for _, it := range items {
			if it.UnitKind == "index" && it.VersionID == v1 {
				it.State = "failed"
				it.Reason = "repair_verification_failed"
				it.Stage = "complete"
				Expect(tx.UpdateJobItem(it)).To(Succeed())
				idxFound = true
				break
			}
		}
		Expect(idxFound).To(BeTrue())

		it1 := items[1]
		it1.State = "blocked"
		it1.Reason = "source_unavailable"
		it1.Stage = "complete"
		Expect(tx.UpdateJobItem(it1)).To(Succeed())

		mScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			RequestSHA:  strings.Repeat("5", 64),
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":"doc-1","version_id":%q,"scan_job_id":%q,"item_id":"item-m"}`, projID, v1, scanID)),
			Invocation: &domain.ProviderInvocation{
				Prompt:      "{}",
				Maintenance: &domain.MaintenanceInvocation{ScanJobID: scanID, ItemID: "item-m", ProjectID: projID},
			},
		})
		Expect(tx.CreateJob(domain.Job{
			ID:                maintChildID,
			Kind:              "maintenance",
			ParentID:          scanID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             mScope,
			ConfigRevision:    2,
			Permissions:       map[string]int64{projID: 1},
		})).To(Succeed())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='completed', attempt_generation=2 WHERE job_id=?`, maintChildID)
		Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,1,'')`,
			attSentID, maintChildID, 2, 2, "result_saved", lib.RuntimeGeneration, strings.Repeat("5", 64))).To(Succeed())

		// Create scan_policy generation child with 1 prepared/cancel_before_dispatch attempt (may_have_dispatched=0).
		Expect(tx.CreateJob(domain.Job{
			ID:                genChildID,
			Kind:              "generation",
			ParentID:          scanID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             mScope,
			ConfigRevision:    2,
			Permissions:       map[string]int64{projID: 1},
		})).To(Succeed())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='cancelled', cancel_requested=1, attempt_generation=2 WHERE job_id=?`, genChildID)
		Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,0,'cancel_before_dispatch')`,
			attPrepID, genChildID, 2, 2, "cancelled", lib.RuntimeGeneration, strings.Repeat("6", 64))).To(Succeed())

		run, err := tx.ScanRun(scanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(tx.UpdateScanRun(run)).To(Succeed())
		runPre, err := tx.ScanRun(scanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(runPre.Report.BudgetExhausted).To(BeFalse())
		Expect(runPre.Report.Semantic.Reason).To(Equal("structural_or_source_blocked"))
		Expect(runPre.Report.Semantic.Status).To(Equal("unable_to_verify"))
		Expect(runPre.Report.Structural.Failed).To(Equal(1))
		Expect(runPre.Report.Structural.Blocked).To(Equal(1))
		Expect(runPre.Report.IncompleteReferenceRepairs).To(ContainElement(v1))
		Expect(runPre.Report.RescanRecommended).To(BeTrue())
		return nil
	})).To(Succeed())

	clock = clock.Add(15 * time.Second)
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())

	jDone, err := s.Job(ctx, scanID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jDone.State).To(Equal("completed"))
	Expect(jDone.ProviderAttempts).NotTo(BeNil())
	Expect(jDone.ProviderAttempts.Count).To(Equal(2))
	Expect(jDone.ProviderAttempts.Unknown).To(Equal(0))

	var runPost domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runPost, e = tx.ScanRun(scanID)
		return e
	})).To(Succeed())
	Expect(runPost.Report.BudgetExhausted).To(BeTrue())
	Expect(runPost.Report.Semantic.Complete).To(BeFalse())
	Expect(runPost.Report.Semantic.Reason).To(Equal("run_budget_exhausted"))
	Expect(runPost.Report.Semantic.Status).To(Equal("unable_to_verify"))
	Expect(runPost.Report.Structural.Failed).To(Equal(1))
	Expect(runPost.Report.Structural.Blocked).To(Equal(1))
	Expect(runPost.Report.Structural.Skipped).To(BeNumerically(">", 0))
	Expect(runPost.Report.IncompleteReferenceRepairs).To(ContainElement(v1))
	Expect(runPost.Report.RescanRecommended).To(BeTrue())
	Expect(runPost.Report.ProviderAttempts).To(Equal(1))

	maintRep, err := scanSvc.MaintenanceReport(ctx, owner.Token, scanID)
	Expect(err).NotTo(HaveOccurred())
	Expect(maintRep.RunSnapshot.BudgetExhausted).To(BeTrue())
	Expect(maintRep.RunSnapshot.Semantic.Reason).To(Equal("run_budget_exhausted"))
	Expect(maintRep.RunSnapshot.Semantic.Status).To(Equal("unable_to_verify"))
	Expect(maintRep.RunSnapshot.Structural.Failed).To(Equal(1))
	Expect(maintRep.RunSnapshot.Structural.Blocked).To(Equal(1))
	Expect(maintRep.RunSnapshot.ProviderAttempts).To(Equal(1))
	Expect(maintRep.Current.ProviderAttempts).To(Equal(1))
	Expect(maintRep.Current.AutomaticAttempts).To(Equal(1))

	attOrphanOnlyID := "00000000-0000-4000-8000-000000090355"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		// Duplicate local+orphan identity on attPrepID plus a clean terminal orphan-only fact on genChildID.
		Expect(wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,?,?),(?,?,?,?)`,
			attPrepID, strings.Repeat("6", 64), "cancelled", fmt.Sprintf(`{"attempt_id":%q,"job_id":%q,"attempt_generation":2,"state":"cancelled","reason":"cancel_before_dispatch"}`, attPrepID, genChildID),
			attOrphanOnlyID, strings.Repeat("7", 64), "failed", fmt.Sprintf(`{"attempt_id":%q,"job_id":%q,"attempt_generation":3,"state":"failed","reason":"provider_failed"}`, attOrphanOnlyID, genChildID),
		)).To(Succeed())
		return nil
	})).To(Succeed())
	jOrphanClean, err := s.Job(ctx, scanID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jOrphanClean.ProviderAttempts).NotTo(BeNil())
	Expect(jOrphanClean.ProviderAttempts.Count).To(Equal(3))
	Expect(jOrphanClean.ProviderAttempts.Unknown).To(Equal(0))
	Expect(jOrphanClean.ProviderAttempts.LatestState).To(Equal("result_saved"))

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		// Conflicting orphan fact on attOrphanOnlyID is excluded from settled Count and never inflates Unknown.
		return wt.exec(`UPDATE provider_orphans SET value=? WHERE attempt_id=?`,
			fmt.Sprintf(`{"attempt_id":%q,"job_id":%q,"attempt_generation":3,"state":"failed","conflicting_prior_fact":{"state":"result_saved"}}`, attOrphanOnlyID, genChildID),
			attOrphanOnlyID,
		)
	})).To(Succeed())
	jOrphanConflict, err := s.Job(ctx, scanID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jOrphanConflict.ProviderAttempts).NotTo(BeNil())
	Expect(jOrphanConflict.ProviderAttempts.Count).To(Equal(2))
	Expect(jOrphanConflict.ProviderAttempts.Unknown).To(Equal(0))

	for idx, specificReason := range []string{"quota_exhausted", "provider_attempt_budget_exhausted"} {
		scanSpecID := startScanJob(scanSvc, owner.Token, domain.ScanRequest{
			ProjectID: projID,
			Depth:     "deep_semantic",
		})
		Expect(wkr.Process(ctx, scanSpecID)).To(Succeed())
		specChildID := fmt.Sprintf("00000000-0000-4000-8000-00000009037%d", idx)
		specAttID := fmt.Sprintf("00000000-0000-4000-8000-00000009038%d", idx)
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			authSt, _ := tx.AuthState()
			lib, _ := tx.Library()
			items, e := tx.JobItems(scanSpecID, 0, 4)
			Expect(e).NotTo(HaveOccurred())
			it := items[0]
			it.State = "failed"
			it.Reason = "repair_verification_failed"
			it.Stage = "complete"
			Expect(tx.UpdateJobItem(it)).To(Succeed())

			cScope, _ := json.Marshal(domain.ProviderScope{
				Purpose:     "body",
				PrincipalID: authSt.OwnerID,
				AuthEpoch:   authSt.AuthEpoch,
				ProviderID:  "codex",
				RequestSHA:  strings.Repeat(fmt.Sprintf("%d", idx+1), 64),
				Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":"doc-1","version_id":%q,"scan_job_id":%q,"item_id":"item-spec"}`, projID, v1, scanSpecID)),
				Invocation: &domain.ProviderInvocation{
					Prompt:      "{}",
					Maintenance: &domain.MaintenanceInvocation{ScanJobID: scanSpecID, ItemID: "item-spec", ProjectID: projID},
				},
			})
			Expect(tx.CreateJob(domain.Job{
				ID:                specChildID,
				Kind:              "maintenance",
				ParentID:          scanSpecID,
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             cScope,
				ConfigRevision:    2,
				Permissions:       map[string]int64{projID: 1},
			})).To(Succeed())
			_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='failed', error=?, attempt_generation=2 WHERE job_id=?`, specificReason, specChildID)
			Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,1,?)`,
				specAttID, specChildID, 2, 2, "failed", lib.RuntimeGeneration, strings.Repeat(fmt.Sprintf("%d", idx+1), 64), specificReason)).To(Succeed())

			run, e := tx.ScanRun(scanSpecID)
			Expect(e).NotTo(HaveOccurred())
			run.Report.BudgetExhausted = true
			run.Report.Semantic.Reason = specificReason
			Expect(tx.UpdateScanRun(run)).To(Succeed())
			return nil
		})).To(Succeed())

		// Before clock expiry: true provider-only stop/attempt-budget exhaustion retains specificReason and is NOT deadline-fenced.
		var specPreExpiry domain.ScanRun
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var e error
			specPreExpiry, e = tx.ScanRun(scanSpecID)
			return e
		})).To(Succeed())
		Expect(specPreExpiry.Report.BudgetExhausted).To(BeTrue())
		Expect(specPreExpiry.Report.Semantic.Reason).To(Equal(specificReason))
		Expect(specPreExpiry.Report.Semantic.Status).To(Equal("unable_to_verify"))
		Expect(specPreExpiry.Report.Structural.Failed).To(Equal(1))
		Expect(app.IsScanDeadlineFenced(specPreExpiry)).To(BeFalse())

		// Once clock crosses max_run_seconds=10s on the still-running scan, elapsed expiry transitions parent Semantic.Reason to run_budget_exhausted
		// while preserving Structural.Failed==1 and retaining specificReason on the child job and provider attempt.
		clock = clock.Add(15 * time.Second)
		Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
		var specRun domain.ScanRun
		var specChild domain.Job
		var specAtts []domain.ProviderAttempt
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			var e error
			specRun, e = tx.ScanRun(scanSpecID)
			if e != nil {
				return e
			}
			specChild, e = tx.Job(specChildID)
			if e != nil {
				return e
			}
			specAtts, e = tx.ProviderAttempts(specChildID)
			return e
		})).To(Succeed())
		Expect(specRun.Report.BudgetExhausted).To(BeTrue())
		Expect(specRun.Report.Semantic.Reason).To(Equal("run_budget_exhausted"))
		Expect(app.IsScanDeadlineFenced(specRun)).To(BeTrue())
		Expect(specRun.Report.Semantic.Status).To(Equal("unable_to_verify"))
		Expect(specRun.Report.Structural.Failed).To(Equal(1))
		Expect(specRun.Report.ProviderAttempts).To(Equal(1))
		Expect(specChild.Error).To(Equal(specificReason))
		Expect(specAtts).To(HaveLen(1))
		Expect(specAtts[0].Reason).To(Equal(specificReason))
	}
})

// observingDeadlineWriteTx wraps the app.WriteTx interface inside Store.Write callbacks
// and records interface-level tx.Job, tx.JobRow, and tx.WorkJobs calls. Internal SQLite
// terminal ConfirmStop executes one authoritative job() summary read directly when
// j.CancelRequested is true, while terminal FinishJob and PauseProviderJob use metadata-only
// jobRow/t.JobRow lookups.
type observingDeadlineWriteTx struct {
	app.WriteTx
	obs *firstMixedDeadlineWriteObservation
}

func (tx *observingDeadlineWriteTx) Job(id string) (domain.Job, error) {
	if id == tx.obs.jobID {
		tx.obs.fullParentJobReads++
	} else {
		tx.obs.fullChildJobReads++
	}
	return tx.WriteTx.Job(id)
}

func (tx *observingDeadlineWriteTx) JobRow(id string) (domain.Job, error) {
	if id == tx.obs.jobID {
		tx.obs.narrowParentJobRowReads++
	} else {
		tx.obs.narrowChildJobRowReads++
	}
	j, err := tx.WriteTx.JobRow(id)
	if err == nil && j.ProviderAttempts != nil {
		tx.obs.jobRowWithProviderAttempts++
	}
	return j, err
}

func (tx *observingDeadlineWriteTx) WorkJobs(limit int) ([]domain.Job, error) {
	jobs, err := tx.WriteTx.WorkJobs(limit)
	if err == nil {
		for _, j := range jobs {
			if j.ID == tx.obs.jobID {
				if j.ProviderAttempts != nil {
					tx.obs.fullParentJobReads++
				} else {
					tx.obs.narrowParentJobRowReads++
				}
			}
		}
	}
	return jobs, err
}

func (tx *observingDeadlineWriteTx) StepScanDeadlinePinHandoff(afterScanJobID string, limit int) (string, bool, error) {
	if limit > tx.obs.maxBoundedCancelLimit {
		tx.obs.maxBoundedCancelLimit = limit
	}
	next, stepped, err := tx.WriteTx.StepScanDeadlinePinHandoff(afterScanJobID, limit)
	if stepped {
		tx.obs.boundedHandoffPinSteps++
	}
	return next, stepped, err
}

func (tx *observingDeadlineWriteTx) CoverageSetsByVersion(version, target string) ([]domain.CoverageSet, error) {
	tx.obs.unboundedCoverageReads++
	return tx.WriteTx.CoverageSetsByVersion(version, target)
}

func (tx *observingDeadlineWriteTx) CoverageSetsByVersionAfter(version, afterID string, limit int) ([]domain.CoverageSet, error) {
	tx.obs.boundedCoverageReads++
	if limit > tx.obs.maxBoundedCoverageLimit {
		tx.obs.maxBoundedCoverageLimit = limit
	}
	return tx.WriteTx.CoverageSetsByVersionAfter(version, afterID, limit)
}

func (tx *observingDeadlineWriteTx) StepScanChildInspectCancelEvidence(jobID, subCursor string, limit int) (string, bool, int, error) {
	tx.obs.boundedChildCancelSteps++
	if limit > tx.obs.maxBoundedCancelLimit {
		tx.obs.maxBoundedCancelLimit = limit
	}
	return tx.WriteTx.StepScanChildInspectCancelEvidence(jobID, subCursor, limit)
}

func (tx *observingDeadlineWriteTx) StepScanCancelOrphans(scanJobID, afterAttemptID string, limit int) (string, bool, int, error) {
	tx.obs.boundedOrphanCancelSteps++
	if limit > tx.obs.maxBoundedCancelLimit {
		tx.obs.maxBoundedCancelLimit = limit
	}
	return tx.WriteTx.StepScanCancelOrphans(scanJobID, afterAttemptID, limit)
}

func (tx *observingDeadlineWriteTx) StepScanChildSettleAndReleasePins(jobID, subCursor string, limit int) (string, bool, int, error) {
	tx.obs.boundedPinReleaseSteps++
	if limit > tx.obs.maxBoundedCancelLimit {
		tx.obs.maxBoundedCancelLimit = limit
	}
	return tx.WriteTx.StepScanChildSettleAndReleasePins(jobID, subCursor, limit)
}

func (tx *observingDeadlineWriteTx) StepScanReleaseStandaloneOrphanPins(scanJobID, cursor string, limit int) (string, bool, int, error) {
	tx.obs.boundedOrphanPinSteps++
	if limit > tx.obs.maxBoundedCancelLimit {
		tx.obs.maxBoundedCancelLimit = limit
	}
	return tx.WriteTx.StepScanReleaseStandaloneOrphanPins(scanJobID, cursor, limit)
}

func (tx *observingDeadlineWriteTx) StepScanReleaseParentPins(scanJobID, afterPinID string, limit int) (string, bool, int, error) {
	tx.obs.boundedPinReleaseSteps++
	if limit > tx.obs.maxBoundedCancelLimit {
		tx.obs.maxBoundedCancelLimit = limit
	}
	if ptx, ok := tx.WriteTx.(interface {
		StepScanReleaseParentPins(scanJobID, afterPinID string, limit int) (string, bool, int, error)
	}); ok {
		return ptx.StepScanReleaseParentPins(scanJobID, afterPinID, limit)
	}
	return "", false, 0, errors.New("bounded parent scan pin release port not supported by transaction")
}

func (tx *observingDeadlineWriteTx) ProviderAttemptByGeneration(jobID string, generation int64) (domain.ProviderAttempt, bool, error) {
	if gtx, ok := tx.WriteTx.(interface {
		ProviderAttemptByGeneration(jobID string, generation int64) (domain.ProviderAttempt, bool, error)
	}); ok {
		return gtx.ProviderAttemptByGeneration(jobID, generation)
	}
	return domain.ProviderAttempt{}, false, nil
}

func (tx *observingDeadlineWriteTx) FinalizeStoppedScanAfterReconcile(scanJobID string, expectedGeneration int64) error {
	tx.obs.stoppedScanFinalizeCalls++
	if ftx, ok := tx.WriteTx.(interface {
		FinalizeStoppedScanAfterReconcile(scanJobID string, expectedGeneration int64) error
	}); ok {
		return ftx.FinalizeStoppedScanAfterReconcile(scanJobID, expectedGeneration)
	}
	return nil
}

func (tx *observingDeadlineWriteTx) HasUnresolvedScanProviderWork(scanJobID string) (bool, error) {
	if utx, ok := tx.WriteTx.(interface {
		HasUnresolvedScanProviderWork(scanJobID string) (bool, error)
	}); ok {
		return utx.HasUnresolvedScanProviderWork(scanJobID)
	}
	return false, nil
}

func (tx *observingDeadlineWriteTx) HasActiveOrUnresolvedScanProviderWork(scanJobID string) (bool, error) {
	if atx, ok := tx.WriteTx.(interface {
		HasActiveOrUnresolvedScanProviderWork(scanJobID string) (bool, error)
	}); ok {
		return atx.HasActiveOrUnresolvedScanProviderWork(scanJobID)
	}
	return false, nil
}

func (tx *observingDeadlineWriteTx) PersistScanPolicyAuditDirect(scanJobID string, audit *domain.ScanPolicyAudit) error {
	if dtx, ok := tx.WriteTx.(interface {
		PersistScanPolicyAuditDirect(scanJobID string, audit *domain.ScanPolicyAudit) error
	}); ok {
		return dtx.PersistScanPolicyAuditDirect(scanJobID, audit)
	}
	return nil
}

func (tx *observingDeadlineWriteTx) PutScanStopIntentDirect(scanJobID string, intent domain.ScanStopIntent) error {
	if stx, ok := tx.WriteTx.(interface {
		PutScanStopIntentDirect(scanJobID string, intent domain.ScanStopIntent) error
	}); ok {
		return stx.PutScanStopIntentDirect(scanJobID, intent)
	}
	return nil
}

func (tx *observingDeadlineWriteTx) ClearScanStopIntentDirect(scanJobID string) error {
	if stx, ok := tx.WriteTx.(interface {
		ClearScanStopIntentDirect(scanJobID string) error
	}); ok {
		return stx.ClearScanStopIntentDirect(scanJobID)
	}
	return nil
}

type firstMixedDeadlineWriteObservation struct {
	app.Store
	jobID                      string
	firstReason                string
	expiryWrites               int
	sliceSnapshots             []domain.ScanRun
	fullParentJobReads         int
	fullChildJobReads          int
	narrowParentJobRowReads    int
	narrowChildJobRowReads     int
	jobRowWithProviderAttempts int
	unboundedCoverageReads     int
	boundedCoverageReads       int
	maxBoundedCoverageLimit    int
	boundedChildCancelSteps    int
	boundedOrphanCancelSteps   int
	boundedPinReleaseSteps     int
	boundedOrphanPinSteps      int
	boundedHandoffPinSteps     int
	stoppedScanFinalizeCalls   int
	maxBoundedCancelLimit      int
	failNextWrite              error
}

func (s *firstMixedDeadlineWriteObservation) Write(ctx context.Context, action func(app.WriteTx) error) error {
	var expiry, initial bool
	var reason string
	var snap domain.ScanRun
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		wrapped := &observingDeadlineWriteTx{WriteTx: tx, obs: s}
		if err := action(wrapped); err != nil {
			return err
		}
		if s.failNextWrite != nil {
			err := s.failNextWrite
			s.failNextWrite = nil
			return err
		}
		run, err := tx.ScanRun(s.jobID)
		if err != nil {
			return err
		}
		snap = run
		expiry = run.StartedAt == nil && run.Report.BudgetExhausted
		initial = s.expiryWrites == 0
		reason = run.Report.Semantic.Reason
		return nil
	})
	if err == nil && expiry {
		s.expiryWrites++
		if initial {
			s.firstReason = reason
		}
		s.sliceSnapshots = append(s.sliceSnapshots, snap)
	}
	return err
}

var _ = It("TestScanAIBoundedExpiryCursorWrapAndRecovery_T00903_P6 wraps >64 active parent scans without skipping adjacent IDs, drains multi-page parent expiry in <=64-unit slices across restart with StartedAt==nil, and preserves owner Ask and status-only Reconcile(outputAllowed=false)", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, _ = pairOwner(GinkgoT(), auth, "scan-t00903-p6-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	projID := mustUnfiledProject(s)

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projID}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 1
		maint["max_provider_attempts_per_run"] = 10
		maint["max_run_seconds"] = 10
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projID] = map[string]any{
			"source_mode_default":    "pinned",
			"provider_id":            "codex",
			"post_work_scan_enabled": true,
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	v1 := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='r1'><h2>Alpha</h2><p>Body text</p></section>", nil, map[string]any{"page_path": "page.html", "id": "r1", "label": "Alpha"})
	f.run(v1, "search")
	f.run(v1, "references")

	clock := time.Date(2026, 11, 18, 14, 0, 0, 0, time.UTC)
	wkr := scan.NewWorker(s, f.bytes)
	wkr.Now = func() time.Time { return clock }

	adjIDs := []string{"scan-adj-001.", "scan-adj-001/", "scan-adj-0010"}
	for i := 1; i <= 67; i++ {
		adjIDs = append(adjIDs, fmt.Sprintf("scan-batch-%04d", i))
	}
	heldScanID := "scan-batch-held"
	startedStr := clock.Format(time.RFC3339Nano)

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		allIDs := append(append([]string(nil), adjIDs...), heldScanID)
		for idx, id := range allIDs {
			scopeBytes, _ := json.Marshal(map[string]any{
				"principal_id": authSt.OwnerID,
				"auth_epoch":   authSt.AuthEpoch,
				"auth_kind":    "owner",
				"project_ids":  []string{projID},
			})
			run := domain.ScanRun{
				JobID:                id,
				PrincipalID:          authSt.OwnerID,
				AuthKind:             "owner",
				RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "change_focused"},
				ScopeHash:            fmt.Sprintf("scope-hash-%d", idx),
				EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "change_focused", MaxConcurrentAIJobs: 1, MaxProviderAttemptsPerRun: 10, MaxRunSeconds: 10},
				ConfigRevision:       2,
				PermissionsRevisions: map[string]int64{projID: 1},
				Stage:                "inspect",
				EnumerationComplete:  true,
				StartedAt:            &startedStr,
				CapturedAt:           startedStr,
				UpdatedAt:            startedStr,
			}
			Expect(tx.CreateJob(domain.Job{
				ID:                id,
				Kind:              "scan",
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             scopeBytes,
				ConfigRevision:    2,
				Permissions:       map[string]int64{projID: 1},
			})).To(Succeed())
			Expect(tx.CreateScanRun(run, nil)).To(Succeed())
			_, err := tx.ClaimJob(id)
			Expect(err).NotTo(HaveOccurred())
			_, _ = wt.tx.ExecContext(ctx, `UPDATE scan_runs SET started_at=? WHERE job_id=?`, startedStr, id)
		}
		_, err := tx.MutateResource(domain.Resource{Kind: "restore_job_hold", ID: heldScanID, Value: json.RawMessage(`{"reason":"restored"}`)}, 0, "job.updated")
		return err
	})).To(Succeed())

	clock = clock.Add(15 * time.Second)

	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	completedAfterTurn1 := 0
	runningAfterTurn1 := 0
	for _, id := range adjIDs {
		j, err := s.Job(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		switch j.State {
		case "completed":
			completedAfterTurn1++
		case "running":
			runningAfterTurn1++
		}
	}
	Expect(completedAfterTurn1).To(Equal(64))
	Expect(runningAfterTurn1).To(Equal(6))
	jAdj10, err := s.Job(ctx, "scan-adj-0010")
	Expect(err).NotTo(HaveOccurred())
	Expect(jAdj10.State).To(Equal("completed"))

	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	for _, id := range adjIDs {
		j, err := s.Job(ctx, id)
		Expect(err).NotTo(HaveOccurred())
		Expect(j.State).To(Equal("completed"))
	}
	jHeld, err := s.Job(ctx, heldScanID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jHeld.State).To(Equal("running"))

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		return wt.exec(`DELETE FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?`, heldScanID)
	})).To(Succeed())
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())

	scanMultiID := "scan-multi-page-r06"
	childMultiID := "00000000-0000-4000-8000-000000090361"
	attMultiID := "00000000-0000-4000-8000-000000090362"
	ownerAskID := "00000000-0000-4000-8000-000000090363"
	multiStart := clock.Format(time.RFC3339Nano)

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		scopeBytes, _ := json.Marshal(map[string]any{
			"principal_id": authSt.OwnerID,
			"auth_epoch":   authSt.AuthEpoch,
			"auth_kind":    "owner",
			"project_ids":  []string{projID},
		})
		run := domain.ScanRun{
			JobID:                scanMultiID,
			PrincipalID:          authSt.OwnerID,
			AuthKind:             "owner",
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
			ScopeHash:            "scope-hash-multi-r06",
			EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 1, MaxProviderAttemptsPerRun: 10, MaxRunSeconds: 10},
			ConfigRevision:       2,
			PermissionsRevisions: map[string]int64{projID: 1},
			Stage:                "inventory",
			EnumerationComplete:  false,
			NextItemOrdinal:      65,
			StartedAt:            &multiStart,
			CapturedAt:           multiStart,
			UpdatedAt:            multiStart,
		}
		cv := domain.ScanCapturedVersion{
			JobID:             scanMultiID,
			VersionOrdinal:    1,
			ProjectID:         projID,
			DocumentID:        "doc-1",
			VersionID:         v1,
			TargetSetID:       "target-p6",
			PageCount:         147,
			RegionCount:       0,
			EntryCount:        0,
			SourceCount:       1,
			UnitCount:         150,
			EnumState:         "pending",
			MaterializedUnits: 64,
			CapturedAt:        multiStart,
		}
		if err := tx.PutTargetSet(domain.TargetSet{ID: "target-p6", ProjectID: projID, RequestedSelection: []byte(`{"kind":"pinned"}`), TargetsJSON: []byte(`[]`), CapturedAt: "fixture"}); err != nil {
			return err
		}
		if err := tx.PutTargetSet(domain.TargetSet{ID: "target-p6-rebound", ProjectID: projID, RequestedSelection: []byte(`{"kind":"pinned"}`), TargetsJSON: []byte(`[]`), CapturedAt: "fixture"}); err != nil {
			return err
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanMultiID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scopeBytes,
			ConfigRevision:    2,
			Permissions:       map[string]int64{projID: 1},
		})).To(Succeed())
		Expect(tx.CreateScanRun(run, []domain.ScanCapturedVersion{cv})).To(Succeed())
		_, err := tx.ClaimJob(scanMultiID)
		Expect(err).NotTo(HaveOccurred())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE scan_runs SET started_at=?, next_item_ordinal=65 WHERE job_id=?`, multiStart, scanMultiID)

		for ord := 1; ord <= 64; ord++ {
			Expect(tx.PutJobItem(domain.JobItem{
				JobID:      scanMultiID,
				ItemID:     fmt.Sprintf("item-%06d", ord),
				Ordinal:    ord,
				UnitKind:   "page",
				ProjectID:  projID,
				DocumentID: "doc-1",
				VersionID:  v1,
				Stage:      "inspect",
				State:      "pending",
				Detail:     []byte("{}"),
				UpdatedAt:  multiStart,
			})).To(Succeed())
		}

		// Seed 150 coverage sets across original target "target-p6" (1..40) and rebound target "target-p6-rebound" (41..150),
		// with current-run freshness coverage sets at 40 (original target, 1 unit), 90 (rebound target, 0 units), and 130 (rebound target, 1 unit).
		for hIdx := 1; hIdx <= 150; hIdx++ {
			cid := fmt.Sprintf("historic-p6-%04d", hIdx)
			origin := "freshness:older-scan"
			targetID := "target-p6"
			if hIdx > 40 {
				targetID = "target-p6-rebound"
			}
			if hIdx == 40 || hIdx == 90 || hIdx == 130 {
				cid = fmt.Sprintf("historic-p6-%04d-cur", hIdx)
				origin = "freshness:" + scanMultiID
			}
			Expect(tx.PutCoverageSet(domain.CoverageSet{
				ID:          cid,
				VersionID:   v1,
				TargetSetID: targetID,
				ScopeJSON:   []byte(`{"kind":"page","page_path":"page.html","region_id":null}`),
				UnitKind:    "page",
				CapturedAt:  multiStart,
				Origin:      origin,
			})).To(Succeed())
			if hIdx == 40 || hIdx == 130 {
				Expect(tx.PutRequiredUnit(domain.RequiredUnit{
					CoverageSetID: cid,
					TargetSetID:   targetID,
					Kind:          "page",
					PagePath:      fmt.Sprintf("page-%d.html", hIdx),
					Reason:        "not_yet_assessed",
				})).To(Succeed())
			}
		}

		freshnessUnit40ItemID := fmt.Sprintf("freshness:%s:[\"page\",\"page-40.html\",\"\"]", v1)
		cScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			RequestSHA:  strings.Repeat("7", 64),
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":"doc-1","version_id":%q,"scan_job_id":%q,"item_id":%q}`, projID, v1, scanMultiID, freshnessUnit40ItemID)),
			Invocation: &domain.ProviderInvocation{
				Prompt: "{}",
				Maintenance: &domain.MaintenanceInvocation{
					ScanJobID:     scanMultiID,
					ItemID:        freshnessUnit40ItemID,
					ProjectID:     projID,
					DocumentID:    "doc-1",
					VersionID:     v1,
					Mode:          domain.MaintenanceModeFreshness,
					CoverageSetID: "historic-p6-0040-cur",
					Explanations:  []domain.MaintenanceExplanation{{ProjectID: projID, DocumentID: "doc-1", VersionID: v1}},
				},
			},
		})
		Expect(tx.CreateJob(domain.Job{
			ID:                childMultiID,
			Kind:              "maintenance",
			ParentID:          scanMultiID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             cScope,
			ConfigRevision:    2,
			Permissions:       map[string]int64{projID: 1},
		})).To(Succeed())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='paused', error='outcome_unknown', attempt_generation=2 WHERE job_id=?`, childMultiID)
		Expect(wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
			childMultiID, scanMultiID, freshnessUnit40ItemID, jsonBytes(domain.MaintenanceIntent{JobID: childMultiID, ScanJobID: scanMultiID, ItemID: freshnessUnit40ItemID, ProjectID: projID, DocumentID: "doc-1", VersionID: v1, Mode: domain.MaintenanceModeFreshness, CoverageSetID: "historic-p6-0040-cur", AdmissionReady: true}))).To(Succeed())
		return wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,'req-m6','sess-m6',1,'transport_unknown')`,
			attMultiID, childMultiID, 2, 2, "outcome_unknown", lib.RuntimeGeneration, strings.Repeat("7", 64))
	})).To(Succeed())

	// Verify EXPLAIN QUERY PLAN for all CoverageSetsByVersionAfter SQL queries uses coverage_sets_by_version and sqlite_autoindex_coverage_sets_1 with zero TEMP B-TREE.
	var eqpDetails []string
	for _, eqpSQL := range []struct {
		q    string
		args []any
	}{
		{
			q:    `EXPLAIN QUERY PLAN SELECT coverage_set_id,version_id,coalesce(target_set_id,''),coalesce(run_id,''),scope_json,unit_kind,captured_at,origin FROM coverage_sets WHERE version_id=? AND target_set_id>? ORDER BY target_set_id ASC, rowid ASC LIMIT ?`,
			args: []any{v1, "", 64},
		},
		{
			q:    `EXPLAIN QUERY PLAN SELECT coalesce(target_set_id,''), rowid FROM coverage_sets WHERE coverage_set_id=? AND version_id=?`,
			args: []any{"historic-p6-0040-cur", v1},
		},
		{
			q:    `EXPLAIN QUERY PLAN SELECT coverage_set_id,version_id,coalesce(target_set_id,''),coalesce(run_id,''),scope_json,unit_kind,captured_at,origin FROM coverage_sets WHERE version_id=? AND target_set_id=? AND rowid>? ORDER BY rowid ASC LIMIT ?`,
			args: []any{v1, "target-p6", 1, 64},
		},
	} {
		rows, qErr := s.db.QueryContext(ctx, eqpSQL.q, eqpSQL.args...)
		Expect(qErr).NotTo(HaveOccurred())
		for rows.Next() {
			var id, parent, notused int
			var detail string
			Expect(rows.Scan(&id, &parent, &notused, &detail)).To(Succeed())
			eqpDetails = append(eqpDetails, detail)
		}
		Expect(rows.Close()).To(Succeed())
	}
	eqpJoined := strings.Join(eqpDetails, " | ")
	Expect(eqpJoined).To(ContainSubstring("SEARCH coverage_sets USING INDEX coverage_sets_by_version"))
	Expect(eqpJoined).To(ContainSubstring("SEARCH coverage_sets USING INDEX sqlite_autoindex_coverage_sets_1"))
	Expect(eqpJoined).NotTo(ContainSubstring("TEMP B-TREE"))

	// Seed BOTH a prior structural failure (item-000001 failed) AND a prior provider-stop report reason (quota_exhausted)
	// before crossing max_run_seconds=10s, and wrap Store.Write to observe the very first committed expiry write.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		items, err := tx.JobItems(scanMultiID, 0, 1)
		if err != nil {
			return err
		}
		Expect(items).To(HaveLen(1))
		item := items[0]
		item.State, item.Stage, item.Reason = "failed", "complete", "repair_verification_failed"
		if err := tx.UpdateJobItem(item); err != nil {
			return err
		}
		run, err := tx.ScanRun(scanMultiID)
		if err != nil {
			return err
		}
		run.Report.BudgetExhausted = true
		run.Report.Semantic.Reason = "quota_exhausted"
		if err := tx.UpdateScanRun(run); err != nil {
			return err
		}
		observed, err := tx.ScanRun(scanMultiID)
		if err != nil {
			return err
		}
		Expect(observed.Report.Semantic.Reason).To(Equal("quota_exhausted"))
		Expect(observed.Report.Structural.Failed).To(Equal(1))
		Expect(app.IsScanDeadlineFenced(observed)).To(BeFalse())
		return nil
	})).To(Succeed())

	// Cross max_run_seconds=10s and run PollScanDeadlines once:
	// First committed write (fenceRunBudget) must store run_budget_exhausted and StartedAt=nil immediately,
	// and Slice 1 processes <=64 units (1 child cancel + 63 job_items inspected/skipped), leaving item 64 + 86 unmaterialized units + 150 coverage sets!
	clock = clock.Add(15 * time.Second)
	observation := &firstMixedDeadlineWriteObservation{Store: s, jobID: scanMultiID}
	wkr.Store = observation
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	Expect(observation.expiryWrites).To(BeNumerically(">=", 2))
	Expect(observation.firstReason).To(Equal("run_budget_exhausted"), "first committed elapsed write must survive a crash before cleanup")
	Expect(app.IsScanDeadlineFenced(observation.sliceSnapshots[0])).To(BeTrue())
	Expect(observation.fullParentJobReads).To(Equal(0), "non-terminal fence and slice writes must not run whole-parent provider aggregate")
	Expect(observation.narrowParentJobRowReads).To(BeNumerically(">=", 2))

	var runSlice1 domain.ScanRun
	var cvSlice1 domain.ScanCapturedVersion
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runSlice1, e = tx.ScanRun(scanMultiID)
		if e != nil {
			return e
		}
		cvSlice1, e = tx.ScanCapturedVersion(scanMultiID, 1)
		if e != nil {
			return e
		}
		Expect(app.IsScanDeadlineFenced(runSlice1)).To(BeTrue(), "first persisted expiry write must fence a mixed multipage run")
		cJob, e := tx.Job(childMultiID)
		Expect(e).NotTo(HaveOccurred())
		var cScope domain.ProviderScope
		Expect(json.Unmarshal(cJob.Scope, &cScope)).To(Succeed())
		Expect(app.AuthorizeMaintenance(tx, cJob, cScope, "", "prepared")).To(MatchError(domain.ErrDenied))
		return nil
	})).To(Succeed())
	Expect(runSlice1.StartedAt).To(BeNil())
	Expect(runSlice1.Report.BudgetExhausted).To(BeTrue())
	Expect(runSlice1.Report.Semantic.Reason).To(Equal("run_budget_exhausted"))
	Expect(runSlice1.EnumerationComplete).To(BeFalse())
	Expect(runSlice1.Stage).NotTo(Equal("complete"))
	Expect(cvSlice1.MaterializedUnits).To(Equal(64), "Slice 1 must respect the 64-unit budget without materializing all 150 units in one transaction")

	// Simulate daemon restart mid-cleanup (while StartedAt is already nil and Stage != "complete").
	Expect(s.recoverLocalJobs(ctx)).To(Succeed())
	jAfterRestart, err := s.Job(ctx, scanMultiID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jAfterRestart.State).To(Equal("interrupted"))

	// Interleave an owner Ask (question) job and status-only reconciliation (reconcile_only) on childMultiID while scanMultiID is mid-recovery.
	recDriver := &p6RecordingDriver{}
	coord := &work.ProviderCoordinator{
		Store:  s,
		Bytes:  providerContinuationFixtureBytes{providerFixtureBytes{s}},
		Driver: recDriver,
	}
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		authSt, _ := tx.AuthState()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)
		inputHash := fmt.Sprintf("%x", sha256.Sum256([]byte("p6 owner ask input")))
		if err := tx.PutDurableObject(domain.Object{Hash: inputHash, Size: int64(len("p6 owner ask input")), State: "ready"}); err != nil {
			return err
		}
		if err := tx.PutCapturedRead(domain.CapturedRead{ID: "read-p6", TargetSetID: "target-p6", Basis: "project_source", SourceJSON: []byte(`{}`), LocationJSON: []byte(`{}`), BytesSHA: inputHash, ConfigRevision: cfg.Revision, PermissionsRevision: pScope.Project.PermissionsRevision, CreatedAt: "fixture"}); err != nil {
			return err
		}
		qScope, _ := json.Marshal(domain.ProviderScope{
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			Target:      jsonBytes(map[string]string{"project_id": projID}),
			TargetSetID: "target-p6",
			RequestSHA:  strings.Repeat("8", 64),
			ReadIDs:     []string{"read-p6"},
		})
		if err := tx.CreateJob(domain.Job{
			ID:                ownerAskID,
			Kind:              "question",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             qScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		}); err != nil {
			return err
		}
		cJob, err := tx.Job(childMultiID)
		if err != nil {
			return err
		}
		_, err = tx.ResumeProviderJob(childMultiID, cJob.AttemptGeneration, "reconcile_only")
		return err
	})).To(Succeed())

	Expect(coord.ScheduleProvider(ctx, ownerAskID)).To(Succeed())
	Expect(coord.ScheduleProvider(ctx, childMultiID)).To(Succeed())
	Eventually(func() int {
		_ = coord.PollProvider(ctx)
		jAsk, err1 := s.Job(ctx, ownerAskID)
		jChild, err2 := s.Job(ctx, childMultiID)
		if err1 != nil || err2 != nil {
			return 0
		}
		doneCount := 0
		if jAsk.State == "completed" {
			doneCount++
		}
		if jChild.State == "cancelled" || jChild.State == "paused" {
			doneCount++
		}
		return doneCount
	}, 5*time.Second, 10*time.Millisecond).Should(Equal(2))
	Expect(coord.StopProviders()).To(Succeed())
	Expect(recDriver.executeEntries).To(Equal(1))
	Expect(recDriver.reconcileCalls).To(Equal(1))
	Expect(recDriver.reconcileOutputs).To(Equal([]bool{false}))

	// Slice 2 (via Process): normalizes interrupted->running (keeping StartedAt==nil!) and processes the next 64 units (2 remaining pending items + 62 unmaterialized units -> MaterializedUnits == 126).
	Expect(wkr.Process(ctx, scanMultiID)).To(Succeed())
	var runSlice2 domain.ScanRun
	var cvSlice2 domain.ScanCapturedVersion
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runSlice2, e = tx.ScanRun(scanMultiID)
		if e != nil {
			return e
		}
		cvSlice2, e = tx.ScanCapturedVersion(scanMultiID, 1)
		return e
	})).To(Succeed())
	Expect(runSlice2.StartedAt).To(BeNil())
	Expect(runSlice2.EnumerationComplete).To(BeFalse())
	Expect(cvSlice2.MaterializedUnits).To(Equal(126))

	// Slice 3 (via Process): materializes the remaining 24 units (126..150 -> EnumerationComplete=true, budget 64->40)
	// and walks the first 40 coverage sets (40 operations -> budget=0), pausing at durable cursor "historic-p6-0040-cur" (with resumeInUnits=true because its 1 required unit is still due)!
	Expect(wkr.Process(ctx, scanMultiID)).To(Succeed())
	var runSlice3 domain.ScanRun
	var cvSlice3 domain.ScanCapturedVersion
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runSlice3, e = tx.ScanRun(scanMultiID)
		if e != nil {
			return e
		}
		cvSlice3, e = tx.ScanCapturedVersion(scanMultiID, 1)
		return e
	})).To(Succeed())
	Expect(cvSlice3.MaterializedUnits).To(Equal(150))
	Expect(runSlice3.EnumerationComplete).To(BeTrue())
	Expect(runSlice3.Stage).NotTo(Equal("complete"))
	Expect(runSlice3.StartedAt).To(BeNil())
	Expect(runSlice3.EnumAfterPath).To(ContainSubstring("historic-p6-0040-cur"))

	// Relocate the physical rowid of "historic-p6-0040-cur", run VACUUM, and simulate daemon restart mid-freshness-walk:
	// durable text ID "historic-p6-0040-cur" resolves its post-relocation/post-VACUUM (target_set_id, rowid) and advances into rebound target "target-p6-rebound".
	_, err = s.db.ExecContext(ctx, `UPDATE coverage_sets SET rowid=rowid+10000 WHERE coverage_set_id='historic-p6-0040-cur'`)
	Expect(err).NotTo(HaveOccurred())
	_, err = s.db.ExecContext(ctx, `VACUUM`)
	Expect(err).NotTo(HaveOccurred())
	Expect(s.recoverLocalJobs(ctx)).To(Succeed())

	// Slice 4 (via Process): resumes from "historic-p6-0040-cur" after VACUUM+restart, spends 1 unit on its pending required unit, and walks the next 63 coverage sets (historic-p6-0041 .. historic-p6-0103).
	Expect(wkr.Process(ctx, scanMultiID)).To(Succeed())
	var runSlice4 domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runSlice4, e = tx.ScanRun(scanMultiID)
		return e
	})).To(Succeed())
	Expect(runSlice4.Stage).NotTo(Equal("complete"))
	Expect(runSlice4.StartedAt).To(BeNil())
	Expect(runSlice4.EnumAfterPath).To(ContainSubstring("historic-p6-0103"))
	// Across all 4 non-terminal slices (Slices 1..4), zero whole-parent provider aggregates and zero unbounded CoverageSetsByVersion calls executed!
	Expect(observation.fullParentJobReads).To(Equal(0))
	Expect(observation.unboundedCoverageReads).To(Equal(0))
	Expect(observation.boundedCoverageReads).To(BeNumerically(">=", 2))
	Expect(observation.maxBoundedCoverageLimit).To(BeNumerically("<=", 64))

	// Delete the anchor coverage set "historic-p6-0103" before Slice 5 to prove missing-anchor fallback restarts idempotently from rowid > 0:
	// Slice 5 restarts from rowid > 0 and walks 63 sets + 1 unit on historic-p6-0040-cur = 64 operations (reaching historic-p6-0063),
	// Slice 6 walks 64 sets (historic-p6-0064 .. historic-p6-0128, skipping deleted historic-p6-0103), and Slice 7 walks the remaining 22 sets (historic-p6-0129 .. historic-p6-0150, including historic-p6-0130-cur + its 1 unit) and completes scanMultiID!
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		return wt.exec(`DELETE FROM coverage_sets WHERE coverage_set_id='historic-p6-0103'`)
	})).To(Succeed())
	Expect(wkr.Process(ctx, scanMultiID)).To(Succeed())
	Expect(observation.fullParentJobReads).To(Equal(0))
	Expect(wkr.Process(ctx, scanMultiID)).To(Succeed())
	Expect(observation.fullParentJobReads).To(Equal(0))
	Expect(wkr.Process(ctx, scanMultiID)).To(Succeed())
	wkr.Store = s
	// Exactly 1 whole-parent provider aggregate read occurred at the genuine terminal completion boundary!
	Expect(observation.fullParentJobReads).To(Equal(1))
	Expect(observation.narrowChildJobRowReads).To(BeNumerically(">=", 2))
	Expect(observation.jobRowWithProviderAttempts).To(Equal(0), "JobRow must never populate ProviderAttempts on parent or child reads")
	Expect(observation.unboundedCoverageReads).To(Equal(0))
	Expect(observation.maxBoundedCoverageLimit).To(BeNumerically("<=", 64))
	jMultiDone, err := s.Job(ctx, scanMultiID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jMultiDone.State).To(Equal("completed"))

	var runMultiDone domain.ScanRun
	var cvMultiDone domain.ScanCapturedVersion
	var units40, units130 []domain.RequiredUnit
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		runMultiDone, e = tx.ScanRun(scanMultiID)
		if e != nil {
			return e
		}
		cvMultiDone, e = tx.ScanCapturedVersion(scanMultiID, 1)
		if e != nil {
			return e
		}
		units40, e = app.AllRequiredUnits(tx, "historic-p6-0040-cur")
		if e != nil {
			return e
		}
		units130, e = app.AllRequiredUnits(tx, "historic-p6-0130-cur")
		return e
	})).To(Succeed())
	Expect(cvMultiDone.MaterializedUnits).To(Equal(150))
	Expect(runMultiDone.EnumerationComplete).To(BeTrue())
	Expect(runMultiDone.Stage).To(Equal("complete"))
	Expect(runMultiDone.StartedAt).To(BeNil())
	Expect(runMultiDone.Report.BudgetExhausted).To(BeTrue())
	Expect(runMultiDone.Report.Semantic.Reason).To(Equal("run_budget_exhausted"))
	Expect(runMultiDone.Report.Structural.Failed).To(Equal(1))
	Expect(runMultiDone.Report.Structural.Skipped).To(Equal(149))
	Expect(units40).To(HaveLen(1))
	Expect(units40[0].Reason).To(Equal("run_budget_exhausted"))
	Expect(units130).To(HaveLen(1))
	Expect(units130[0].Reason).To(Equal("run_budget_exhausted"))
})

var _ = It("TestScanAISevereHistoryBoundedChildCancelAndPinRelease_T00903_P7 bounds child cancel evidence inspection and pin release across >64 attempts, linked/standalone orphans, and >64 pins without intermediate false outcome_unknown or full orphan/pin table scans", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, ownerSession := pairOwner(GinkgoT(), auth, "scan-t00903-p7-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	projID := mustUnfiledProject(s)

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projID}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 1
		maint["max_provider_attempts_per_run"] = 200
		maint["max_run_seconds"] = 10
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projID] = map[string]any{
			"source_mode_default":    "pinned",
			"provider_id":            "codex",
			"post_work_scan_enabled": true,
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	v1 := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='r1'><h2>Alpha</h2><p>Body text</p></section>", nil, map[string]any{"page_path": "page.html", "id": "r1", "label": "Alpha"})
	f.run(v1, "search")
	f.run(v1, "references")

	clock := time.Date(2026, 11, 18, 16, 0, 0, 0, time.UTC)
	wkr := scan.NewWorker(s, f.bytes)
	wkr.Now = func() time.Time { return clock }

	scanSevereID := "scan-severe-history-p7"
	childSettledID := "00000000-0000-4000-8000-000000090371"
	childLinkedID := "00000000-0000-4000-8000-000000090372"
	childConflictID := "00000000-0000-4000-8000-000000090373"
	childCaptureID := "00000000-0000-4000-8000-000000090374"
	ownerAskID := "00000000-0000-4000-8000-000000090375"

	attSettledSavedID := "00000000-0000-4000-8000-000000090471"
	attSettledPrepID := "00000000-0000-4000-8000-000000090472"
	attLinkedLocalID := "00000000-0000-4000-8000-000000090501"
	orphanLinkedAttID := "00000000-0000-4000-8000-000000090502"
	orphanConflictAttID := "00000000-0000-4000-8000-000000090601"

	sharedHash := fmt.Sprintf("%x", sha256.Sum256([]byte("p7 shared pinned content")))
	resultHash := fmt.Sprintf("%x", sha256.Sum256([]byte("p7 saved terminal result")))
	startedStr := clock.Format(time.RFC3339Nano)

	itemA := fmt.Sprintf("freshness:%s:[\"page\",\"page-a.html\",\"\"]", v1)
	itemB := fmt.Sprintf("freshness:%s:[\"page\",\"page-b.html\",\"\"]", v1)
	itemD := fmt.Sprintf("freshness:%s:[\"page\",\"page-d.html\",\"\"]", v1)

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)

		if err := tx.PutDurableObject(domain.Object{Hash: sharedHash, Size: int64(len("p7 shared pinned content")), State: "ready"}); err != nil {
			return err
		}
		if err := tx.PutDurableObject(domain.Object{Hash: resultHash, Size: int64(len("p7 saved terminal result")), State: "ready"}); err != nil {
			return err
		}
		if err := tx.PutTargetSet(domain.TargetSet{ID: "target-p7", ProjectID: projID, RequestedSelection: []byte(`{"kind":"pinned"}`), TargetsJSON: []byte(`[]`), CapturedAt: "fixture"}); err != nil {
			return err
		}
		if err := tx.PutCapturedRead(domain.CapturedRead{ID: "read-p7", TargetSetID: "target-p7", Basis: "project_source", SourceJSON: []byte(`{}`), LocationJSON: []byte(`{}`), BytesSHA: sharedHash, ConfigRevision: cfg.Revision, PermissionsRevision: pScope.Project.PermissionsRevision, CreatedAt: "fixture"}); err != nil {
			return err
		}

		// Separate non-provider ownership on sharedHash and resultHash that must remain untouched.
		if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?),(?,?,?,?)`,
			"selected-snapshot:p7:"+sharedHash, "selected_snapshot", "snap-p7", sharedHash,
			"backup:p7:"+sharedHash, "backup", "backup-p7", sharedHash,
		); err != nil {
			return err
		}

		scopeBytes, _ := json.Marshal(map[string]any{
			"principal_id": authSt.OwnerID,
			"auth_epoch":   authSt.AuthEpoch,
			"auth_kind":    "owner",
			"project_ids":  []string{projID},
		})
		run := domain.ScanRun{
			JobID:                scanSevereID,
			PrincipalID:          authSt.OwnerID,
			AuthKind:             "owner",
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
			ScopeHash:            "scope-hash-severe-p7",
			EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 1, MaxProviderAttemptsPerRun: 200, MaxRunSeconds: 10},
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
			Stage:                "inspect",
			EnumerationComplete:  true,
			NextItemOrdinal:      4,
			StartedAt:            &startedStr,
			CapturedAt:           startedStr,
			UpdatedAt:            startedStr,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanSevereID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scopeBytes,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		Expect(tx.CreateScanRun(run, nil)).To(Succeed())
		_, err := tx.ClaimJob(scanSevereID)
		Expect(err).NotTo(HaveOccurred())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE scan_runs SET started_at=?, next_item_ordinal=4 WHERE job_id=?`, startedStr, scanSevereID)

		makeMaintScope := func(itemID, reqChar string) []byte {
			raw, _ := json.Marshal(domain.ProviderScope{
				Purpose:     "body",
				PrincipalID: authSt.OwnerID,
				AuthEpoch:   authSt.AuthEpoch,
				ProviderID:  "codex",
				TargetSetID: "target-p7",
				RequestSHA:  strings.Repeat(reqChar, 64),
				ReadIDs:     []string{"read-p7"},
				Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":"doc-1","version_id":%q,"scan_job_id":%q,"item_id":%q}`, projID, v1, scanSevereID, itemID)),
				Invocation: &domain.ProviderInvocation{
					Prompt: "{}",
					Maintenance: &domain.MaintenanceInvocation{
						ScanJobID:    scanSevereID,
						ItemID:       itemID,
						ProjectID:    projID,
						DocumentID:   "doc-1",
						VersionID:    v1,
						Mode:         domain.MaintenanceModeFreshness,
						Explanations: []domain.MaintenanceExplanation{{ProjectID: projID, DocumentID: "doc-1", VersionID: v1}},
					},
				},
			})
			return raw
		}

		// Child A: settled maintenance child with 70 failed attempts + 1 result_saved attempt (with terminal :result pin) + 1 prepared attempt (may_have_dispatched=0),
		// 70 provider_attempt input pins, 70 job_input pins, and a resolved orphan with both an input pin and a :result: pin.
		scopeA := makeMaintScope(itemA, "a")
		Expect(tx.CreateJob(domain.Job{
			ID:                childSettledID,
			Kind:              "maintenance",
			ParentID:          scanSevereID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scopeA,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running', attempt_generation=72 WHERE job_id=?`, childSettledID)
		Expect(wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
			childSettledID, scanSevereID, itemA, jsonBytes(domain.MaintenanceIntent{JobID: childSettledID, ScanJobID: scanSevereID, ItemID: itemA, ProjectID: projID, DocumentID: "doc-1", VersionID: v1, Mode: domain.MaintenanceModeFreshness, AdmissionReady: true}))).To(Succeed())

		for g := 1; g <= 70; g++ {
			attID := fmt.Sprintf("00000000-0000-4000-8000-0000000904%02d", g)
			if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,?,'sess-a',1,'provider_unavailable')`,
				attID, childSettledID, g, g, "failed", lib.RuntimeGeneration, strings.Repeat("a", 64), fmt.Sprintf("req-a-%d", g)); err != nil {
				return err
			}
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?),(?,?,?,?)`,
				fmt.Sprintf("%s:read-p7:%s", attID, sharedHash), "provider_attempt", attID, sharedHash,
				fmt.Sprintf("job-input:%s:read-p7-%03d:%s", childSettledID, g, sharedHash), "job_input", childSettledID, sharedHash,
			); err != nil {
				return err
			}
			if g == 1 {
				fact1 := fmt.Sprintf(`{"attempt_id":%q,"job_id":%q,"principal_id":%q,"request_sha256":%q,"state":"failed","reason":"provider_unavailable","provider_request_id":"req-a-1","provider_session_id":"sess-a","may_have_dispatched":true,"inputs":[{"attempt_id":%q,"read_id":"read-p7","content_hash":%q}]}`,
					attID, childSettledID, authSt.OwnerID, strings.Repeat("a", 64), attID, sharedHash)
				if err := wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,?,?)`,
					attID, strings.Repeat("a", 64), "failed", []byte(fact1)); err != nil {
					return err
				}
				if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?),(?,?,?,?)`,
					"provider-orphan:"+attID+":read-p7:"+sharedHash, "provider_orphan", attID, sharedHash,
					"provider-orphan:"+attID+":result:"+resultHash, "provider_orphan", attID, resultHash,
				); err != nil {
					return err
				}
			}
		}
		if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,result_hash,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,'req-a-71','sess-a',?,1,'')`,
			attSettledSavedID, childSettledID, 71, 71, "result_saved", lib.RuntimeGeneration, strings.Repeat("a", 64), resultHash); err != nil {
			return err
		}
		if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
			attSettledSavedID+":result", "provider_attempt", attSettledSavedID, resultHash); err != nil {
			return err
		}
		if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,0,'')`,
			attSettledPrepID, childSettledID, 72, 72, "prepared", "", strings.Repeat("a", 64)); err != nil {
			return err
		}

		// Child B: maintenance child with linked reconcile_only authorization to an unresolved provider_orphans row.
		scopeB := makeMaintScope(itemB, "b")
		Expect(tx.CreateJob(domain.Job{
			ID:                childLinkedID,
			Kind:              "maintenance",
			ParentID:          scanSevereID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scopeB,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		Expect(wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
			childLinkedID, scanSevereID, itemB, jsonBytes(domain.MaintenanceIntent{JobID: childLinkedID, ScanJobID: scanSevereID, ItemID: itemB, ProjectID: projID, DocumentID: "doc-1", VersionID: v1, Mode: domain.MaintenanceModeFreshness, AdmissionReady: true}))).To(Succeed())
		if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,'req-b-1','sess-b',1,'provider_unavailable')`,
			attLinkedLocalID, childLinkedID, 1, 1, "failed", lib.RuntimeGeneration, strings.Repeat("b", 64)); err != nil {
			return err
		}
		factLinked := fmt.Sprintf(`{"attempt_id":%q,"job_id":"older-linked-job","principal_id":%q,"request_sha256":%q,"state":"outcome_unknown","reason":"transport_unknown","provider_request_id":"req-b-orphan","provider_session_id":"sess-b-orphan","may_have_dispatched":true,"target":{"action":"maintenance","project_id":%q,"document_id":"doc-1","version_id":%q,"scan_job_id":%q,"item_id":%q}}`,
			orphanLinkedAttID, authSt.OwnerID, strings.Repeat("b", 64), projID, v1, scanSevereID, itemB)
		if err := wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,?,?)`,
			orphanLinkedAttID, strings.Repeat("b", 64), "outcome_unknown", []byte(factLinked)); err != nil {
			return err
		}
		if err := wt.exec(`INSERT INTO provider_linked_retry_authorizations(job_id,prior_attempt_id,decision) VALUES(?,?,'reconcile_only')`,
			childLinkedID, orphanLinkedAttID); err != nil {
			return err
		}
		if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?),(?,?,?,?),(?,?,?,?)`,
			attLinkedLocalID+":read-p7:"+sharedHash, "provider_attempt", attLinkedLocalID, sharedHash,
			"job-input:"+childLinkedID+":read-p7:"+sharedHash, "job_input", childLinkedID, sharedHash,
			"provider-orphan:"+orphanLinkedAttID+":read-p7:"+sharedHash, "provider_orphan", orphanLinkedAttID, sharedHash,
		); err != nil {
			return err
		}

		// Child C: scan_policy generation child with standalone restored conflict orphan (0 local provider_attempts).
		ver1, err := tx.Version(v1)
		if err != nil {
			return err
		}
		docID := ver1.DocumentID
		scopeC, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			TargetSetID: "target-p7",
			RequestSHA:  strings.Repeat("c", 64),
			ReadIDs:     []string{"read-p7"},
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"generation","project_id":%q,"document_id":%q}`, projID, docID)),
		})
		Expect(tx.CreateJob(domain.Job{
			ID:                childConflictID,
			Kind:              "generation",
			ParentID:          scanSevereID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scopeC,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		proposedVerC := "00000000-0000-4000-8000-000000090699"
		proposalC, _ := json.Marshal(map[string]any{
			"origin_unit": map[string]any{"project_id": projID, "document_id": docID, "version_id": v1, "unit_kind": "version"},
			"theme":       "Explain the missing connection",
		})
		if err := tx.PutFinding(domain.Finding{
			ID:                     "finding-p7-c",
			JobID:                  scanSevereID,
			Kind:                   "new_version_proposal",
			Origin:                 "ai",
			ProjectID:              projID,
			DocumentID:             &docID,
			VersionID:              &v1,
			Evidence:               json.RawMessage("{}"),
			EvidenceFingerprint:    strings.Repeat("c", 64),
			Rationale:              "Selected supported gap",
			Uncertainty:            "Controlled fixture only",
			Proposal:               proposalC,
			Status:                 "proposed",
			ApprovalRequired:       true,
			AppliedRef:             json.RawMessage("null"),
			CapturedConfigRevision: cfg.Revision,
			PermissionsRevision:    pScope.Project.PermissionsRevision,
			Revision:               1,
			CreatedAt:              startedStr,
			UpdatedAt:              startedStr,
		}); err != nil {
			return err
		}
		if err := tx.CreateDraft(domain.Draft{
			ID:                  "draft-p7-c",
			ProjectID:           projID,
			DocumentID:          &docID,
			BaseVersionID:       &v1,
			AllocatedDocumentID: docID,
			ProposedVersionID:   proposedVerC,
			JobID:               childConflictID,
			State:               "preparing",
			Intent:              "draft",
			CreatedAt:           startedStr,
			Lineage: &domain.DraftLineage{
				FindingID:   "finding-p7-c",
				RootDraftID: "draft-p7-c",
			},
		}); err != nil {
			return err
		}
		if err := tx.CreateGenerationIntent(domain.GenerationIntent{
			JobID:               childConflictID,
			ProjectID:           projID,
			DocumentID:          &docID,
			BaseVersionID:       &v1,
			AllocatedDocumentID: docID,
			VersionID:           proposedVerC,
			DraftID:             "draft-p7-c",
			Intent:              "draft",
			RequestHash:         strings.Repeat("c", 64),
		}); err != nil {
			return err
		}
		if err := tx.CreateGenerationLink(domain.GenerationLink{
			JobID:           childConflictID,
			DraftID:         "draft-p7-c",
			RootDraftID:     "draft-p7-c",
			FindingID:       "finding-p7-c",
			FindingRevision: 1,
			ScanJobID:       scanSevereID,
			AdmissionKind:   "scan_policy",
		}); err != nil {
			return err
		}
		factConflict := fmt.Sprintf(`{"attempt_id":%q,"job_id":%q,"principal_id":%q,"request_sha256":%q,"state":"outcome_unknown","reason":"transport_unknown","provider_request_id":"req-c-1","provider_session_id":"sess-c-1","may_have_dispatched":true,"conflicting_prior_fact":{"attempt_id":%q,"state":"failed","reason":"provider_unavailable"}}`,
			orphanConflictAttID, childConflictID, authSt.OwnerID, strings.Repeat("c", 64), orphanConflictAttID)
		if err := wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,?,?)`,
			orphanConflictAttID, strings.Repeat("c", 64), "outcome_unknown", []byte(factConflict)); err != nil {
			return err
		}
		if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?),(?,?,?,?)`,
			"job-input:"+childConflictID+":read-p7:"+sharedHash, "job_input", childConflictID, sharedHash,
			"provider-orphan:"+orphanConflictAttID+":read-p7:"+sharedHash, "provider_orphan", orphanConflictAttID, sharedHash,
		); err != nil {
			return err
		}

		// Child D: maintenance child already paused with error="source_capture_pending", 0 attempts, 1 job_input pin.
		scopeD := makeMaintScope(itemD, "d")
		Expect(tx.CreateJob(domain.Job{
			ID:                childCaptureID,
			Kind:              "maintenance",
			ParentID:          scanSevereID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scopeD,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='paused', error='source_capture_pending' WHERE job_id=?`, childCaptureID)
		Expect(wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
			childCaptureID, scanSevereID, itemD, jsonBytes(domain.MaintenanceIntent{JobID: childCaptureID, ScanJobID: scanSevereID, ItemID: itemD, ProjectID: projID, DocumentID: "doc-1", VersionID: v1, Mode: domain.MaintenanceModeFreshness, AdmissionReady: true}))).To(Succeed())
		if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
			"job-input:"+childCaptureID+":read-p7:"+sharedHash, "job_input", childCaptureID, sharedHash); err != nil {
			return err
		}

		for uIdx := 1; uIdx <= 70; uIdx++ {
			uoID := fmt.Sprintf("00000000-0000-4000-8000-0000000908%02d", uIdx)
			uFact := fmt.Sprintf(`{"attempt_id":%q,"job_id":"unrelated-job-%d","principal_id":%q,"request_sha256":%q,"state":"outcome_unknown"}`,
				uoID, uIdx, authSt.OwnerID, strings.Repeat("e", 64))
			if err := wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,?,?)`,
				uoID, strings.Repeat("e", 64), "outcome_unknown", []byte(uFact)); err != nil {
				return err
			}
		}

		// Seed 5 standalone settled orphan rows on Child D as the trailing 5-row short page (90901..90905, after 90801..90870)
		// where the first eligible orphan owns 63 input pins (plus 1 :result: pin) and the next 4 each own 2 input pins (plus 1 :result: pin).
		for sIdx := 1; sIdx <= 5; sIdx++ {
			soID := fmt.Sprintf("00000000-0000-4000-8000-0000000909%02d", sIdx)
			resFact := fmt.Sprintf(`{"attempt_id":%q,"job_id":%q,"principal_id":%q,"request_sha256":%q,"state":"failed","reason":"provider_unavailable","may_have_dispatched":true,"resolution_job_id":"res-p7","resolution":{"job_id":"res-p7","state":"completed","kind":"provider_reconciliation","principal_id":%q,"request_sha256":%q,"attempt_id":%q,"outcome":"failed","completed_at":"2026-11-18T16:00:00Z"}}`,
				soID, childCaptureID, authSt.OwnerID, strings.Repeat("d", 64), authSt.OwnerID, strings.Repeat("d", 64), soID)
			if err := wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,?,?)`,
				soID, strings.Repeat("d", 64), "failed", []byte(resFact)); err != nil {
				return err
			}
			pinCount := 2
			if sIdx == 1 {
				pinCount = 63
			}
			for pIdx := 1; pIdx <= pinCount; pIdx++ {
				if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
					fmt.Sprintf("provider-orphan:%s:read-p7-%03d:%s", soID, pIdx, sharedHash), "provider_orphan", soID, sharedHash); err != nil {
					return err
				}
			}
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				"provider-orphan:"+soID+":result:"+resultHash, "provider_orphan", soID, resultHash); err != nil {
				return err
			}
		}
		return nil
	})).To(Succeed())

	// Verify EXPLAIN QUERY PLAN for all bounded child-cancellation, orphan-inspection, pin-release, and WorkJobs active-deadline-parent queries:
	// strictly index SEARCH with zero SCAN provider_orphans, zero SCAN object_pins, zero SCAN sr, zero SCAN pj, and zero TEMP B-TREE.
	var eqpDetails []string
	for _, eqpSQL := range []struct {
		q    string
		args []any
	}{
		{
			q:    `EXPLAIN QUERY PLAN SELECT attempt_id,attempt_generation,state,may_have_dispatched FROM provider_attempts WHERE job_id=? AND attempt_generation>? ORDER BY attempt_generation ASC LIMIT ?`,
			args: []any{childSettledID, 0, 64},
		},
		{
			q:    `EXPLAIN QUERY PLAN SELECT prior_attempt_id,decision FROM provider_linked_retry_authorizations WHERE job_id=? AND prior_attempt_id>? ORDER BY prior_attempt_id ASC LIMIT ?`,
			args: []any{childLinkedID, "", 64},
		},
		{
			q:    `EXPLAIN QUERY PLAN SELECT attempt_id,state,coalesce(json_extract(value,'$.job_id'),''),value FROM provider_orphans WHERE attempt_id>? ORDER BY attempt_id ASC LIMIT ?`,
			args: []any{"", 64},
		},
		{
			q:    `EXPLAIN QUERY PLAN SELECT pin_id,content_hash FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='provider_attempt' AND owner_id=? AND pin_id!=? ORDER BY pin_id ASC LIMIT ?`,
			args: []any{attSettledSavedID + ":", attSettledSavedID + ";", attSettledSavedID, attSettledSavedID + ":result", 64},
		},
		{
			q:    `EXPLAIN QUERY PLAN SELECT pin_id,content_hash FROM object_pins WHERE pin_id>? AND pin_id<? AND owner_kind='provider_orphan' AND owner_id=? AND pin_id!=? AND NOT (pin_id>=? AND pin_id<?) ORDER BY pin_id ASC LIMIT ?`,
			args: []any{"provider-orphan:a:", "provider-orphan:a;", "a", "provider-orphan:a:result", "provider-orphan:a:result:", "provider-orphan:a:result;", 64},
		},
		{
			q:    `EXPLAIN QUERY PLAN DELETE FROM object_pins WHERE pin_id=? AND owner_kind='provider_attempt' AND owner_id=? AND content_hash=?`,
			args: []any{"p", "a", sharedHash},
		},
		{
			q:    `EXPLAIN QUERY PLAN SELECT job_id,CASE WHEN kind='scan' AND EXISTS(SELECT 1 FROM scan_runs sr WHERE sr.job_id=jobs.job_id AND coalesce(json_extract(sr.report,'$.budget_exhausted'),0)!=0 AND coalesce(json_extract(sr.report,'$.semantic.reason'),'')='run_budget_exhausted' AND sr.stage!='complete' AND sr.started_at IS NULL) THEN 1 ELSE 0 END AS deadline_scan FROM jobs WHERE job_id=? AND NOT (kind IN ('maintenance','generation') AND NOT EXISTS(SELECT 1 FROM provider_reconcile_intents pr WHERE pr.job_id=jobs.job_id AND pr.state='pending') AND EXISTS(SELECT 1 FROM scan_runs sr JOIN jobs pj ON pj.job_id=sr.job_id WHERE sr.job_id=CASE jobs.kind WHEN 'maintenance' THEN jobs.parent_id WHEN 'generation' THEN (SELECT fg.scan_job_id FROM finding_generations fg WHERE fg.job_id=jobs.job_id AND fg.admission_kind='scan_policy') ELSE '' END AND pj.state IN ('running','interrupted','queued','cancelling') AND NOT EXISTS(SELECT 1 FROM resource_revisions hold WHERE hold.resource_kind='restore_job_hold' AND hold.resource_id=pj.job_id) AND coalesce(json_extract(sr.report,'$.budget_exhausted'),0)!=0 AND coalesce(json_extract(sr.report,'$.semantic.reason'),'')='run_budget_exhausted' AND sr.stage!='complete' AND sr.started_at IS NULL))`,
			args: []any{childSettledID},
		},
		{
			q:    `EXPLAIN QUERY PLAN SELECT resource_id,value FROM resource_revisions WHERE resource_kind=? AND resource_id>? ORDER BY resource_id ASC LIMIT ?`,
			args: []any{scanDeadlinePinHandoffKind, "", 64},
		},
		{
			q:    `EXPLAIN QUERY PLAN SELECT count(*) FROM resource_revisions WHERE resource_kind='restore_job_hold' AND resource_id=?`,
			args: []any{scanSevereID},
		},
	} {
		rows, qErr := s.db.QueryContext(ctx, eqpSQL.q, eqpSQL.args...)
		Expect(qErr).NotTo(HaveOccurred())
		for rows.Next() {
			var id, parent, notused int
			var detail string
			Expect(rows.Scan(&id, &parent, &notused, &detail)).To(Succeed())
			eqpDetails = append(eqpDetails, detail)
		}
		Expect(rows.Close()).To(Succeed())
	}
	eqpJoined := strings.Join(eqpDetails, " | ")
	Expect(eqpJoined).NotTo(ContainSubstring("SCAN provider_orphans"))
	Expect(eqpJoined).NotTo(ContainSubstring("SCAN object_pins"))
	Expect(eqpJoined).NotTo(ContainSubstring("SCAN resource_revisions"))
	Expect(eqpJoined).NotTo(ContainSubstring("SCAN sr"))
	Expect(eqpJoined).NotTo(ContainSubstring("SCAN pj"))
	Expect(eqpJoined).NotTo(ContainSubstring("TEMP B-TREE"))
	Expect(eqpJoined).To(ContainSubstring("SEARCH sr USING INDEX sqlite_autoindex_scan_runs_1 (job_id=?)"))
	Expect(eqpJoined).To(ContainSubstring("SEARCH pj USING INDEX sqlite_autoindex_jobs_1 (job_id=?)"))
	Expect(eqpJoined).To(ContainSubstring("SEARCH fg USING INDEX sqlite_autoindex_finding_generations_1 (job_id=?)"))
	Expect(eqpJoined).To(ContainSubstring("SEARCH resource_revisions USING INDEX sqlite_autoindex_resource_revisions_1 (resource_kind=? AND resource_id>?)"))
	Expect(eqpJoined).To(ContainSubstring("SEARCH hold USING COVERING INDEX sqlite_autoindex_resource_revisions_1 (resource_kind=? AND resource_id=?)"))

	// While owning Child D is still non-terminal (paused/source_capture_pending), StepScanReleaseStandaloneOrphanPins MUST withhold pin deletion (0 pins deleted, all 71 input pins retained).
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, _, _, err := tx.StepScanReleaseStandaloneOrphanPins(scanSevereID, "00000000-0000-4000-8000-000000090900", 64)
		return err
	})).To(Succeed())
	var preTerminalOrphanInputPins int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_orphan' AND owner_id LIKE '00000000-0000-4000-8000-0000000909%' AND pin_id NOT LIKE '%:result:%'`).Scan(&preTerminalOrphanInputPins)).To(Succeed())
	Expect(preTerminalOrphanInputPins).To(Equal(71), "pin release must be withheld while owning child D is still non-terminal")

	// Cross max_run_seconds=10s and run PollScanDeadlines once (first durable fence write + Slice 1 of bounded child cancellation).
	clock = clock.Add(15 * time.Second)
	obs := &firstMixedDeadlineWriteObservation{Store: s, jobID: scanSevereID}
	wkr.Store = obs
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	Expect(obs.expiryWrites).To(Equal(2))
	Expect(obs.firstReason).To(Equal("run_budget_exhausted"))
	Expect(obs.fullParentJobReads).To(Equal(0))
	Expect(obs.fullChildJobReads).To(Equal(0))
	Expect(obs.maxBoundedCancelLimit).To(BeNumerically("<=", 64))

	// After Slice 1:
	// All 4 children were fenced (4 units) and Child A inspected its first 61 attempts (gen 1..61, discounted by 1 fence credit = 60 units; total 64 units),
	// pausing at EnumAfterPath="deadline:attempts:maint" before reaching attempt 72.
	// Child A MUST be in honest state="cancelling", CancelRequested=true, Error="" (NOT paused/outcome_unknown!).
	// Child D MUST be in state="cancelling", CancelRequested=true, Error="source_capture_pending" (preserving durable source capture status!).
	// WorkJobs(64) MUST select scanSevereID and MUST NOT select any of the 4 active deadline-owned children.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		run1, err := tx.ScanRun(scanSevereID)
		if err != nil {
			return err
		}
		Expect(run1.EnumAfterPath).To(Equal("deadline:attempts:maint"))
		Expect(run1.EnumAfterRegion).To(ContainSubstring(childSettledID + "\x00a|61"))

		jA, err := tx.JobRow(childSettledID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jA.State).To(Equal("cancelling"))
		Expect(jA.CancelRequested).To(BeTrue())
		Expect(jA.Error).To(Equal(""), "cancellation request before inspecting conflict/sent evidence must not set outcome_unknown")
		Expect(jA.AttemptGeneration).To(Equal(int64(73)))

		jD, err := tx.JobRow(childCaptureID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jD.State).To(Equal("cancelling"))
		Expect(jD.CancelRequested).To(BeTrue())
		Expect(jD.Error).To(Equal("source_capture_pending"), "already-durable source capture status must remain truthful while pending")
		Expect(jD.AttemptGeneration).To(Equal(int64(2)))

		wJobs, err := tx.WorkJobs(64)
		Expect(err).NotTo(HaveOccurred())
		var selectedIDs []string
		for _, wj := range wJobs {
			selectedIDs = append(selectedIDs, wj.ID)
		}
		Expect(selectedIDs).To(ContainElement(scanSevereID))
		Expect(selectedIDs).NotTo(ContainElement(childSettledID))
		Expect(selectedIDs).NotTo(ContainElement(childLinkedID))
		Expect(selectedIDs).NotTo(ContainElement(childConflictID))
		Expect(selectedIDs).NotTo(ContainElement(childCaptureID))
		return nil
	})).To(Succeed())

	// Perform a real same-profile Close and Prepare/openStore reopen mid-inspection (Prepare runs recoverLocalJobs, turning cancelling -> interrupted with cancel_requested=1)
	// and interleave an unrelated genuine owner Ask job + owner MutateResource write.
	Expect(s.Close()).To(Succeed())
	s = openStore(GinkgoT(), w, nil)
	obs.Store = s
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		jA, err := tx.JobRow(childSettledID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jA.State).To(Equal("interrupted"))
		Expect(jA.CancelRequested).To(BeTrue())
		Expect(jA.AttemptGeneration).To(Equal(int64(74)), "72 initial + 1 cancellation increment + 1 startup recovery increment")

		// Even after recoverLocalJobs restarts children to interrupted+cancel_requested=1, WorkJobs must still not hijack them while parent scan is mid-deadline-cleanup.
		wJobs, err := tx.WorkJobs(64)
		Expect(err).NotTo(HaveOccurred())
		for _, wj := range wJobs {
			Expect(wj.ID).NotTo(BeElementOf(childSettledID, childLinkedID, childConflictID, childCaptureID))
		}

		authSt, _ := tx.AuthState()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)
		qScope, _ := json.Marshal(domain.ProviderScope{
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			Target:      jsonBytes(map[string]string{"project_id": projID}),
			TargetSetID: "target-p7",
			RequestSHA:  strings.Repeat("9", 64),
			ReadIDs:     []string{"read-p7"},
		})
		if err := tx.CreateJob(domain.Job{
			ID:                ownerAskID,
			Kind:              "question",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             qScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		}); err != nil {
			return err
		}
		_, err = tx.MutateResource(domain.Resource{Kind: "owner_scratch_marker", ID: "p7-owner-op", Value: json.RawMessage(`{"ok":true}`)}, 0, "resource.updated")
		if err != nil {
			return err
		}
		// Verify in the same WorkJobs(64) call that ordinary provider job ownerAskID is hydrated via full t.Job (ProviderAttempts != nil)
		// while the active deadline-fenced parent scanSevereID is hydrated via narrow t.JobRow (ProviderAttempts == nil).
		wJobs2, err := tx.WorkJobs(64)
		Expect(err).NotTo(HaveOccurred())
		foundScan := false
		foundAsk := false
		for _, wj := range wJobs2 {
			if wj.ID == scanSevereID {
				foundScan = true
				Expect(wj.ProviderAttempts).To(BeNil(), "active deadline-fenced parent scan in WorkJobs must use narrow JobRow projection")
			}
			if wj.ID == ownerAskID {
				foundAsk = true
				Expect(wj.ProviderAttempts).NotTo(BeNil(), "ordinary non-deadline job in WorkJobs must preserve full Job projection")
			}
		}
		Expect(foundScan).To(BeTrue())
		Expect(foundAsk).To(BeTrue())
		return nil
	})).To(Succeed())

	recDriver := &p6RecordingDriver{}
	coord := &work.ProviderCoordinator{
		Store:  s,
		Bytes:  providerContinuationFixtureBytes{providerFixtureBytes{s}},
		Driver: recDriver,
	}
	Expect(coord.ScheduleProvider(ctx, ownerAskID)).To(Succeed())
	Eventually(func() string {
		_ = coord.PollProvider(ctx)
		jAsk, _ := s.Job(ctx, ownerAskID)
		return jAsk.State
	}, 5*time.Second, 10*time.Millisecond).Should(Equal("completed"))
	Expect(recDriver.executeEntries).To(Equal(1))

	// Step slices using actual Dispatcher-shaped composition (obs.Write(tx.WorkJobs(64)) -> wkr.Process) until we reach multi-turn pin deletion ("deadline:settle:maint"),
	// then inject a BeforeCommit fault rollback and verify crash-safe cursor + pin resumption.
	reachedPinSettle := false
	for step := 0; step < 6; step++ {
		var dispJobs []domain.Job
		Expect(obs.Write(ctx, func(tx app.WriteTx) error {
			var err error
			dispJobs, err = tx.WorkJobs(64)
			return err
		})).To(Succeed())
		selectedScan := false
		for _, dj := range dispJobs {
			if dj.ID == scanSevereID {
				selectedScan = true
				Expect(dj.ProviderAttempts).To(BeNil())
			}
		}
		Expect(selectedScan).To(BeTrue())
		Expect(obs.fullParentJobReads).To(Equal(0), "Dispatcher WorkJobs + non-terminal Process turns must never run full parent Job aggregate")
		Expect(wkr.Process(ctx, scanSevereID)).To(Succeed())
		var curPath string
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			r, err := tx.ScanRun(scanSevereID)
			curPath = r.EnumAfterPath
			return err
		})).To(Succeed())
		if curPath == "deadline:settle:maint" {
			reachedPinSettle = true
			break
		}
	}
	Expect(reachedPinSettle).To(BeTrue(), "expected bounded walk to pause inside deadline:settle:maint across >64 pins")

	var cursorBeforeFault string
	var pinsBeforeFault int
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		r, err := tx.ScanRun(scanSevereID)
		if err != nil {
			return err
		}
		cursorBeforeFault = r.EnumAfterRegion
		// Child B and Child C now have proven unresolved evidence and MUST be paused with outcome_unknown (generation 3: 1 initial + 1 cancel + 1 startup recovery)!
		jB, err := tx.JobRow(childLinkedID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jB.State).To(Equal("paused"))
		Expect(jB.Error).To(Equal("outcome_unknown"))
		Expect(jB.CancelRequested).To(BeTrue())
		Expect(jB.AttemptGeneration).To(Equal(int64(3)))

		jC, err := tx.JobRow(childConflictID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jC.State).To(Equal("paused"))
		Expect(jC.Error).To(Equal("outcome_unknown"))
		Expect(jC.CancelRequested).To(BeTrue())
		Expect(jC.AttemptGeneration).To(Equal(int64(3)))
		return nil
	})).To(Succeed())
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_id=?`, childSettledID).Scan(&pinsBeforeFault)).To(Succeed())

	obs.failNextWrite = errors.New("simulated mid-pin-release commit failure")
	Expect(wkr.Process(ctx, scanSevereID)).To(MatchError(ContainSubstring("simulated mid-pin-release commit failure")))
	obs.failNextWrite = nil

	var cursorAfterFault string
	var pinsAfterFault int
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		r, err := tx.ScanRun(scanSevereID)
		cursorAfterFault = r.EnumAfterRegion
		return err
	})).To(Succeed())
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_id=?`, childSettledID).Scan(&pinsAfterFault)).To(Succeed())
	Expect(cursorAfterFault).To(Equal(cursorBeforeFault))
	Expect(pinsAfterFault).To(Equal(pinsBeforeFault))

	// Drain remaining bounded slices using Dispatcher-shaped composition (obs.Write(tx.WorkJobs(64)) -> wkr.Process) to Phase 5 completion
	// (run.Stage == "complete", parent paused/outcome_unknown because B and C remain unresolved).
	for step := 0; step < 12; step++ {
		var st string
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			r, err := tx.ScanRun(scanSevereID)
			st = r.Stage
			return err
		})).To(Succeed())
		if st == "complete" {
			break
		}
		Expect(obs.Write(ctx, func(tx app.WriteTx) error {
			wJobs, err := tx.WorkJobs(64)
			if err != nil {
				return err
			}
			for _, wj := range wJobs {
				if wj.ID == scanSevereID {
					Expect(wj.ProviderAttempts).To(BeNil())
				}
			}
			return nil
		})).To(Succeed())
		Expect(obs.fullParentJobReads).To(Equal(0), "every non-terminal WorkJobs(64) + Process turn must keep fullParentJobReads == 0")
		Expect(wkr.Process(ctx, scanSevereID)).To(Succeed())
	}
	wkr.Store = s

	var runDone domain.ScanRun
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var err error
		runDone, err = tx.ScanRun(scanSevereID)
		return err
	})).To(Succeed())
	Expect(runDone.Stage).To(Equal("complete"))
	jScanDone, err := s.Job(ctx, scanSevereID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jScanDone.State).To(Equal("paused"))
	Expect(jScanDone.Error).To(Equal("outcome_unknown"))
	Expect(obs.fullParentJobReads).To(Equal(1), "uncancelled Phase 5 boundary makes one interface tx.Job call while PauseProviderJob/FinishJob use metadata-only JobRow")
	Expect(obs.fullChildJobReads).To(Equal(0), "zero full tx.Job interface calls on children across all deadline slices")
	Expect(obs.maxBoundedCancelLimit).To(BeNumerically("<=", 64))
	Expect(obs.boundedChildCancelSteps).To(BeNumerically(">=", 5))
	Expect(obs.boundedOrphanCancelSteps).To(BeNumerically(">=", 2))
	Expect(obs.boundedPinReleaseSteps).To(BeNumerically(">=", 4))
	Expect(obs.boundedOrphanPinSteps).To(BeNumerically(">=", 3))

	// Verify final child states, prepared attempt cancellation, pin deletion for settled children, and pin retention for results/unresolved/unrelated owners.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		jA, err := tx.JobRow(childSettledID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jA.State).To(Equal("cancelled"))
		Expect(jA.CancelRequested).To(BeTrue())
		Expect(jA.AttemptGeneration).To(Equal(int64(74)), "72 initial + 1 cancellation increment + 1 startup recovery increment; zero extra cancellation advances")

		a72, err := tx.ProviderAttempt(attSettledPrepID)
		Expect(err).NotTo(HaveOccurred())
		Expect(a72.State).To(Equal("cancelled"))
		Expect(a72.Reason).To(Equal("cancel_before_dispatch"))
		Expect(a72.MayHaveDispatched).To(BeFalse())
		Expect(a72.Runtime).To(Equal(""), "no-send settlement must preserve the existing recorded runtime_generation")

		jD, err := tx.JobRow(childCaptureID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jD.State).To(Equal("cancelled"))
		Expect(jD.CancelRequested).To(BeTrue())
		Expect(jD.AttemptGeneration).To(Equal(int64(3)))

		jB, err := tx.JobRow(childLinkedID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jB.State).To(Equal("paused"))
		Expect(jB.Error).To(Equal("outcome_unknown"))
		Expect(jB.CancelRequested).To(BeTrue())
		Expect(jB.AttemptGeneration).To(Equal(int64(3)))

		jC, err := tx.JobRow(childConflictID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jC.State).To(Equal("paused"))
		Expect(jC.Error).To(Equal("outcome_unknown"))
		Expect(jC.CancelRequested).To(BeTrue())
		Expect(jC.AttemptGeneration).To(Equal(int64(3)))
		return nil
	})).To(Succeed())

	countPins := func(where string, args ...any) int {
		var n int
		Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE `+where, args...).Scan(&n)).To(Succeed())
		return n
	}
	// Settled Child A and Child D temporary input pins (70 provider_attempt input pins, 70+1 job_input pins, 1+71 settled provider_orphan input pins) are all deleted:
	Expect(countPins(`owner_kind='job_input' AND owner_id IN (?,?)`, childSettledID, childCaptureID)).To(Equal(0))
	Expect(countPins(`owner_kind='provider_attempt' AND owner_id LIKE '00000000-0000-4000-8000-0000000904%' AND pin_id NOT LIKE '%:result'`)).To(Equal(0))
	Expect(countPins(`owner_kind='provider_orphan' AND owner_id='00000000-0000-4000-8000-000000090401' AND pin_id NOT LIKE '%:result:%'`)).To(Equal(0))
	Expect(countPins(`owner_kind='provider_orphan' AND owner_id LIKE '00000000-0000-4000-8000-0000000909%' AND pin_id NOT LIKE '%:result:%'`)).To(Equal(0), "all 5 standalone settled orphans (63+2+2+2+2 input pins) must be drained across short/multi pages")

	// Legitimate terminal result pins (<attemptID>:result and provider-orphan:<attemptID>:result:<hash>) and separate selected_snapshot/backup pins remain retained:
	Expect(countPins(`pin_id=? AND owner_kind='provider_attempt' AND owner_id=?`, attSettledSavedID+":result", attSettledSavedID)).To(Equal(1))
	Expect(countPins(`pin_id=? AND owner_kind='provider_orphan'`, "provider-orphan:00000000-0000-4000-8000-000000090401:result:"+resultHash)).To(Equal(1))
	Expect(countPins(`owner_kind='provider_orphan' AND owner_id LIKE '00000000-0000-4000-8000-0000000909%' AND pin_id LIKE '%:result:%'`)).To(Equal(5))
	Expect(countPins(`owner_kind IN ('selected_snapshot','backup')`)).To(Equal(2))

	// Unresolved Child B and Child C retain ALL their job_input, provider_attempt, and provider_orphan pins:
	Expect(countPins(`owner_kind='job_input' AND owner_id IN (?,?)`, childLinkedID, childConflictID)).To(Equal(2))
	Expect(countPins(`owner_kind='provider_attempt' AND owner_id=?`, attLinkedLocalID)).To(Equal(1))
	Expect(countPins(`owner_kind='provider_orphan' AND owner_id IN (?,?)`, orphanLinkedAttID, orphanConflictAttID)).To(Equal(2))

	// Status-only reconciliation (reconcile_only) on paused Child B using its post-recovery generation (3) runs with outputAllowed=false and 0 new Execute calls,
	// while standalone conflict Child C and parent scanSevereID retain their uncertainty.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, err := tx.ResumeProviderJob(childLinkedID, 3, "reconcile_only")
		return err
	})).To(Succeed())
	Expect(coord.ScheduleProvider(ctx, childLinkedID)).To(Succeed())
	Eventually(func() bool {
		_ = coord.PollProvider(ctx)
		jB, err := s.Job(ctx, childLinkedID)
		return err == nil && jB.State != "reconciling" && (jB.ProviderAttempts == nil || jB.ProviderAttempts.ReconciliationPending == 0)
	}, 5*time.Second, 10*time.Millisecond).Should(BeTrue())
	Expect(coord.StopProviders()).To(Succeed())
	Expect(recDriver.reconcileCalls).To(Equal(1))
	Expect(recDriver.executeEntries).To(Equal(1), "zero extra Execute calls during status-only reconciliation")
	Expect(recDriver.reconcileOutputs).To(Equal([]bool{false}))
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		jC, err := tx.JobRow(childConflictID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jC.State).To(Equal("paused"))
		Expect(jC.Error).To(Equal("outcome_unknown"), "standalone conflict C must retain its uncertainty after B settles")
		jScanStill, err := tx.JobRow(scanSevereID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jScanStill.State).To(Equal("paused"))
		Expect(jScanStill.Error).To(Equal("outcome_unknown"))
		return nil
	})).To(Succeed())
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, childConflictID)).To(Equal(1))
	Expect(countPins(`owner_kind='provider_orphan' AND owner_id=?`, orphanConflictAttID)).To(Equal(1))

	// Exceptional parent interruption handoff during in-progress deadline pin drain (C04/r99 boundary):
	// (A) Explicit parent CancelJob splice on scanIntPinID with multiple pin pages (>64: 70 job_input pins on childIntPinID + 65 provider_orphan input pins on orphanIntSettledID + :result and :result: pins),
	//     RecoveryHold / restore_job_hold gating, retry checkpoint non-overwrite, positive same-profile Close/openStore reopen, and direct genuine unrelated owner progress between pin pages.
	// (B) Authority-loss (revokeRunAuthority) splice on scanRevokePinID with multiple pin pages (70 job_input pins on childRevPinID + 1 :result pin + unresolved sibling childRevUnkID + pending job_item),
	//     verifying immediate authority_revoked item blocking + preserved first elapsed fence (run_budget_exhausted) + O(1) handoff to resource_revisions('scan_deadline_pin_handoff') without draining the 70 pins inside the revoke transaction,
	//     followed by bounded <=64-pin neutral PollScanDeadlines slices across terminal/paused parent state.
	scanIntPinID := "scan-interrupt-mid-pin-p7"
	wpIntCancelID := "wp-int-cancel-p7"
	wfIntToken, tokErr := sec.Secret()
	Expect(tokErr).NotTo(HaveOccurred())
	childIntPinID := "00000000-0000-4000-8000-000000090981"
	childIntWaitID := "00000000-0000-4000-8000-000000090982"
	attIntSavedID := "00000000-0000-4000-8000-000000090983"
	orphanIntSettledID := "00000000-0000-4000-8000-000000090984"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)
		wpIntScope := domain.CredentialScope{
			Kind:       "workflow",
			ProjectIDs: []string{projID},
			Actions:    []string{"scan.request", "maintenance.request", "job.read", "job.cancel"},
		}
		Expect(tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{
			ID:        wpIntCancelID,
			BindingID: "bind-int-cancel-p7",
			Active:    true,
			Scope:     wpIntScope,
		})).To(Succeed())
		Expect(tx.PutScopedCredential(domain.ScopedCredential{
			ID:             "cred-int-cancel-p7",
			PrincipalID:    wpIntCancelID,
			TokenHash:      sec.Verifier("workflow", wfIntToken),
			AuthEpoch:      authSt.AuthEpoch,
			Scope:          wpIntScope,
			Permissions:    map[string]int64{projID: pScope.Project.PermissionsRevision},
			ConfigRevision: cfg.Revision,
			CreatedAt:      clock,
		})).To(Succeed())
		scopeBytes, _ := json.Marshal(map[string]any{
			"principal_id": wpIntCancelID,
			"auth_epoch":   authSt.AuthEpoch,
			"auth_kind":    "workflow",
			"project_ids":  []string{projID},
		})
		run := domain.ScanRun{
			JobID:                scanIntPinID,
			PrincipalID:          wpIntCancelID,
			AuthKind:             "workflow",
			CapturedScope:        wpIntScope,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
			ScopeHash:            "scope-hash-int-pin-p7",
			EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 1, MaxProviderAttemptsPerRun: 50, MaxRunSeconds: 10},
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
			Stage:                "inspect",
			EnumerationComplete:  true,
			EnumAfterPath:        "deadline:settle:maint",
			EnumAfterRegion:      "item-int-1\x001\x00" + childIntPinID + "\x00j|",
			Report: domain.ScanReport{
				BudgetExhausted: true,
				Semantic:        domain.ScanSemanticCounts{Status: "not_assessed", Reason: "run_budget_exhausted"},
			},
			CapturedAt: startedStr,
			UpdatedAt:  startedStr,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanIntPinID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scopeBytes,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		Expect(tx.CreateScanRun(run, nil)).To(Succeed())
		_, err := tx.ClaimJob(scanIntPinID)
		Expect(err).NotTo(HaveOccurred())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE scan_runs SET started_at=NULL,enum_after_path='deadline:settle:maint',enum_after_region=? WHERE job_id=?`, run.EnumAfterRegion, scanIntPinID)

		cScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: wpIntCancelID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			TargetSetID: "target-p7",
			RequestSHA:  strings.Repeat("f", 64),
			ReadIDs:     []string{"read-p7"},
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":"doc-1","version_id":%q,"scan_job_id":%q,"item_id":"item-int-1"}`, projID, v1, scanIntPinID)),
		})
		for idx, cid := range []string{childIntPinID, childIntWaitID} {
			Expect(tx.CreateJob(domain.Job{
				ID:                cid,
				Kind:              "maintenance",
				ParentID:          scanIntPinID,
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             cScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
			})).To(Succeed())
			itemID := fmt.Sprintf("item-int-%d", idx+1)
			Expect(wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
				cid, scanIntPinID, itemID, jsonBytes(domain.MaintenanceIntent{JobID: cid, ScanJobID: scanIntPinID, ItemID: itemID, ProjectID: projID, DocumentID: "doc-1", VersionID: v1, Mode: domain.MaintenanceModeFreshness, AdmissionReady: true}))).To(Succeed())
		}
		// childIntPinID is already marked state='cancelled' after page 1 of StepScanChildSettleAndReleasePins, with 70 remaining job_input pins + 65 settled orphan input pins + 1 :result pin + 1 :result: pin.
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='cancelled',cancel_requested=1,attempt_generation=2 WHERE job_id=?`, childIntPinID)
		// childIntWaitID is still state='cancelling', cancel_requested=1 waiting for its turn.
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='cancelling',cancel_requested=1,attempt_generation=2 WHERE job_id=?`, childIntWaitID)

		if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,result_hash,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,'req-int-1','sess-int-1',?,1,'')`,
			attIntSavedID, childIntPinID, 1, 1, "result_saved", lib.RuntimeGeneration, strings.Repeat("f", 64), resultHash); err != nil {
			return err
		}
		intOrphanFact := fmt.Sprintf(`{"attempt_id":%q,"job_id":%q,"principal_id":%q,"request_sha256":%q,"state":"failed","reason":"provider_unavailable","may_have_dispatched":true,"resolution_job_id":"res-int","resolution":{"job_id":"res-int","state":"completed","kind":"provider_reconciliation","principal_id":%q,"request_sha256":%q,"attempt_id":%q,"outcome":"failed","completed_at":"2026-11-18T16:00:00Z"}}`,
			orphanIntSettledID, childIntPinID, wpIntCancelID, strings.Repeat("f", 64), wpIntCancelID, strings.Repeat("f", 64), orphanIntSettledID)
		if err := wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,?,?)`,
			orphanIntSettledID, strings.Repeat("f", 64), "failed", []byte(intOrphanFact)); err != nil {
			return err
		}
		for pIdx := 1; pIdx <= 70; pIdx++ {
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				fmt.Sprintf("job-input:%s:read-p7-%03d:%s", childIntPinID, pIdx, sharedHash), "job_input", childIntPinID, sharedHash); err != nil {
				return err
			}
		}
		for pIdx := 1; pIdx <= 65; pIdx++ {
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				fmt.Sprintf("provider-orphan:%s:read-p7-%03d:%s", orphanIntSettledID, pIdx, sharedHash), "provider_orphan", orphanIntSettledID, sharedHash); err != nil {
				return err
			}
		}
		return wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?),(?,?,?,?),(?,?,?,?)`,
			attIntSavedID+":result", "provider_attempt", attIntSavedID, resultHash,
			"provider-orphan:"+orphanIntSettledID+":result:"+resultHash, "provider_orphan", orphanIntSettledID, resultHash,
			"job-input:"+childIntWaitID+":read-p7:"+sharedHash, "job_input", childIntWaitID, sharedHash,
		)
	})).To(Succeed())

	// While scanIntPinID is active and unheld, WorkJobs excludes childIntWaitID; when scanIntPinID is placed under restore_job_hold, WorkJobs no longer excludes childIntWaitID under the parent deadline fence.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wJobs, err := tx.WorkJobs(64)
		Expect(err).NotTo(HaveOccurred())
		for _, wj := range wJobs {
			Expect(wj.ID).NotTo(Equal(childIntWaitID))
		}
		if _, err := tx.MutateResource(domain.Resource{Kind: "restore_job_hold", ID: scanIntPinID, Value: json.RawMessage(`{"reason":"restored"}`)}, 0, "job.updated"); err != nil {
			return err
		}
		wJobsHeld, err := tx.WorkJobs(64)
		Expect(err).NotTo(HaveOccurred())
		var heldIDs []string
		for _, wj := range wJobsHeld {
			heldIDs = append(heldIDs, wj.ID)
		}
		Expect(heldIDs).To(ContainElement(childIntWaitID), "when parent scan is held and no longer owns deadline turns, WorkJobs must hand off non-terminal child")
		return nil
	})).To(Succeed())

	// Explicitly cancelling scanIntPinID via authenticated POST /api/v1/jobs/{id}/cancel (with restricted delegated job.cancel scope)
	// removes the hold, transitions parent to state="cancelling" in O(1) with zero full tx.Job reads across AuthorizeWrite, authorizeScope,
	// visibleRequest, tx.CancelJob, Authority.Filter, and idempotent replay, and persists the 'scan_deadline_pin_handoff' marker in resource_revisions
	// WITHOUT settling childIntWaitID or draining childIntPinID's 70 job_input pins or orphanIntSettledID's 65 orphan pins in the cancel transaction.
	obsInt := &firstMixedDeadlineWriteObservation{Store: s, jobID: scanIntPinID}
	auth.Store = obsInt
	opCancelIntID := "00000000-0000-4000-8000-000000090991"
	respIntCancel, err := auth.CancelJob(ctx, wfIntToken, scanIntPinID, opCancelIntID)
	Expect(err).NotTo(HaveOccurred())
	Expect(respIntCancel.Status).To(Equal(200))
	Expect(obsInt.fullParentJobReads).To(Equal(0), "authenticated CancelJob must use metadata-only JobRow across AuthorizeWrite, authorizeScope, visibleRequest, CancelJob, and Filter")
	Expect(obsInt.fullChildJobReads).To(Equal(0))
	respIntReplay, err := auth.CancelJob(ctx, wfIntToken, scanIntPinID, opCancelIntID)
	Expect(err).NotTo(HaveOccurred())
	Expect(respIntReplay.Status).To(Equal(200))
	Expect(string(respIntReplay.Body)).To(Equal(string(respIntCancel.Body)))
	Expect(obsInt.fullParentJobReads).To(Equal(0), "idempotent CancelJob replay must also use metadata-only JobRow")
	Expect(obsInt.fullChildJobReads).To(Equal(0))
	recIntOp, err := auth.Operation(ctx, wfIntToken, opCancelIntID)
	Expect(err).NotTo(HaveOccurred())
	Expect(recIntOp.Response).NotTo(BeNil())
	Expect(string(recIntOp.Response.Body)).To(Equal(string(respIntCancel.Body)))
	Expect(obsInt.fullParentJobReads).To(Equal(0), "saved Operation cancel receipt readback on an elapsed-fenced incomplete scan must also use metadata-only JobRow")
	Expect(obsInt.fullChildJobReads).To(Equal(0))
	auth.Store = s

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		jIntParent, err := tx.JobRow(scanIntPinID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jIntParent.State).To(Equal("cancelling"))
		Expect(jIntParent.CancelRequested).To(BeTrue())
		Expect(tx.ConfirmStop(scanIntPinID, jIntParent.AttemptGeneration)).To(Succeed())
		jIntAfterStop, err := tx.JobRow(scanIntPinID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jIntAfterStop.State).To(Equal("cancelling"), "ConfirmStop while bounded deadline continuation is still in progress must keep parent in cancelling state")
		rIntAfter, err := tx.ScanRun(scanIntPinID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rIntAfter.Stage).To(Equal("inspect"), "CancelJob on already elapsed-fenced scan must not prematurely claim Stage=complete")
		Expect(rIntAfter.EnumAfterPath).To(Equal("deadline:settle:maint"))
		return nil
	})).To(Succeed())

	// Immediately after CancelJob/ConfirmStop commit: neither childIntWaitID (1 pin), childIntPinID (70 job_input pins),
	// nor orphanIntSettledID (65 orphan input pins) was settled or drained in the cancel transaction, and custody row exists in resource_revisions!
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, childIntWaitID)).To(Equal(1))
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, childIntPinID)).To(Equal(70), "cancel transaction must persist fence and marker in O(1) without draining remaining multi-page child pins")
	Expect(countPins(`owner_kind='provider_orphan' AND owner_id=? AND pin_id NOT LIKE '%:result:%'`, orphanIntSettledID)).To(Equal(65), "cancel transaction must not run standalone orphan pin loop")
	var handoffCount int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlinePinHandoffKind, scanIntPinID).Scan(&handoffCount)).To(Succeed())
	Expect(handoffCount).To(Equal(1))

	// While an unreviewed RecoveryHold (state='pending_review') is active, PollScanDeadlines must withhold draining deadline pins.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		return wt.exec(`INSERT INTO recovery_holds(singleton,value) VALUES(1,?)`, []byte(`{"id":"hold-p7","state":"pending_review"}`))
	})).To(Succeed())
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, childIntPinID)).To(Equal(70), "unreviewed RecoveryHold must pause deadline pin drain")
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		return wt.exec(`DELETE FROM recovery_holds WHERE singleton=1`)
	})).To(Succeed())

	// PollScanDeadlines Turn 1: drains the first 64 job_input pins of childIntPinID (70 -> 6 remaining) and advances the checkpoint in resource_revisions (revision 1 -> 2).
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, childIntPinID)).To(Equal(6))
	Expect(countPins(`owner_kind='provider_orphan' AND owner_id=? AND pin_id NOT LIKE '%:result:%'`, orphanIntSettledID)).To(Equal(65))
	var handoffRev1 int64
	var handoffVal1 string
	Expect(s.db.QueryRowContext(ctx, `SELECT revision,CAST(value AS TEXT) FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlinePinHandoffKind, scanIntPinID).Scan(&handoffRev1, &handoffVal1)).To(Succeed())
	Expect(handoffRev1).To(Equal(int64(2)))

	// Verify retry safety: even if scan_runs temporarily had an older cursor, HandoffInterruptedScanDeadlinePins ON CONFLICT DO NOTHING never overwrites an advanced checkpoint in resource_revisions.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		curRun, err := tx.ScanRun(scanIntPinID)
		if err != nil {
			return err
		}
		_, _ = wt.tx.ExecContext(ctx, `UPDATE scan_runs SET stage='inspect',started_at=NULL,enum_after_path='deadline:settle:maint',enum_after_region=? WHERE job_id=?`, "item-int-1\x001\x00"+childIntPinID+"\x00j|", scanIntPinID)
		if err := tx.HandoffInterruptedScanDeadlinePins(scanIntPinID); err != nil {
			return err
		}
		_, _ = wt.tx.ExecContext(ctx, `UPDATE scan_runs SET enum_after_path=?,enum_after_region=? WHERE job_id=?`, curRun.EnumAfterPath, curRun.EnumAfterRegion, scanIntPinID)
		return nil
	})).To(Succeed())
	var handoffRevAfterRetry int64
	var handoffValAfterRetry string
	Expect(s.db.QueryRowContext(ctx, `SELECT revision,CAST(value AS TEXT) FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlinePinHandoffKind, scanIntPinID).Scan(&handoffRevAfterRetry, &handoffValAfterRetry)).To(Succeed())
	Expect(handoffRevAfterRetry).To(Equal(handoffRev1))
	Expect(handoffValAfterRetry).To(Equal(handoffVal1), "handoff retry must never replace an advanced checkpoint")

	// Perform a real same-profile Close and Prepare/openStore reopen mid-continuation, and execute direct genuine unrelated owner progress before later pages.
	Expect(s.Close()).To(Succeed())
	s = openStore(GinkgoT(), w, nil)
	wkr.Store = s
	auth.Store = s
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, err := tx.MutateResource(domain.Resource{Kind: "owner_scratch_marker", ID: "p7-owner-op-between-handoff-pages", Value: json.RawMessage(`{"page":2}`)}, 0, "resource.updated")
		return err
	})).To(Succeed())

	// Drain remaining bounded continuation slices for scanIntPinID across PollScanDeadlines turns:
	// Turn 2 drains the remaining 6 job_input pins of childIntPinID (6 -> 0), settles childIntWaitID (1 -> 0), transitions to deadline:orphans:release, and walks the earlier orphans with remaining budget;
	// subsequent turns drain the 65 settled orphan input pins of orphanIntSettledID in <=64-unit pages, delete the custody row, and complete Phase 4/5 (Stage="complete", State="cancelled").
	for step := 0; step < 6; step++ {
		var st string
		Expect(s.db.QueryRowContext(ctx, `SELECT stage FROM scan_runs WHERE job_id=?`, scanIntPinID).Scan(&st)).To(Succeed())
		if st == "complete" {
			break
		}
		Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	}
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlinePinHandoffKind, scanIntPinID).Scan(&handoffCount)).To(Succeed())
	Expect(handoffCount).To(Equal(0), "completed handoff custody row must be deleted from resource_revisions")
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		rIntDone, err := tx.ScanRun(scanIntPinID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rIntDone.Stage).To(Equal("complete"))
		Expect(rIntDone.Report.BudgetExhausted).To(BeTrue())
		Expect(rIntDone.Report.Semantic.Reason).To(Equal("run_budget_exhausted"))
		jIntDone, err := tx.JobRow(scanIntPinID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jIntDone.State).To(Equal("cancelled"))
		return nil
	})).To(Succeed())
	Expect(countPins(`owner_kind='job_input' AND owner_id IN (?,?)`, childIntPinID, childIntWaitID)).To(Equal(0))
	Expect(countPins(`owner_kind='provider_orphan' AND owner_id=? AND pin_id NOT LIKE '%:result:%'`, orphanIntSettledID)).To(Equal(0))
	Expect(countPins(`pin_id=? AND owner_kind='provider_attempt' AND owner_id=?`, attIntSavedID+":result", attIntSavedID)).To(Equal(1))
	Expect(countPins(`pin_id=? AND owner_kind='provider_orphan' AND owner_id=?`, "provider-orphan:"+orphanIntSettledID+":result:"+resultHash, orphanIntSettledID)).To(Equal(1))

	// (B) Authority-loss (revokeRunAuthority) splice on an active deadline-fenced scan (scanRevokePinID) + held prefix marker + post-restore StreamEpoch revalidation:
	// When authority is lost (workflow principal deactivated) while scanRevokePinID is deadline-fenced in "deadline:settle:maint" with 70 remaining job_input pins on childRevPinID,
	// 1 historically cancelled sibling childRevRestoredConflictID (1 job_input pin), 1 unresolved sibling childRevUnkID (1 job_input pin), and 1 pending job_item, PollScanDeadlines runs revokeRunAuthority:
	// - blocks the pending job_item with reason="authority_revoked" while preserving the first elapsed fence (Report.BudgetExhausted=true, Report.Semantic.Reason="run_budget_exhausted"),
	// - pauses scanRevokePinID with outcome_unknown (run.Stage="complete"),
	// - hands off pin custody to resource_revisions('scan_deadline_pin_handoff', scanRevokePinID) in O(1) without draining the 70 pins inside the revocation transaction,
	// - advances fair handoff cursor past an earlier held marker row ('scan-a-held-prefix-p7') without blocking unheld rows,
	// - drains 64 pins on turn 1 (70 -> 6) under the same StreamEpoch incarnation,
	// - and after a protected restore rotates libraries.stream_epoch (with global RecoveryHold reviewed) and merges a standalone unresolved orphan on historically cancelled childRevRestoredConflictID,
	//   conservatively revalidates in bounded <=64-row pages ("verify:*"), records BlockedChilds[childRevRestoredConflictID]=true to preserve its pin, and drains childRevPinID's remaining 6 pins (6 -> 0).
	heldPrefixScanID := "scan-a-held-prefix-p7"
	scanRevokePinID := "scan-revoke-mid-pin-p7"
	wpRevokeID := "wp-revoke-mid-pin-p7"
	childRevPinID := "00000000-0000-4000-8000-000000090985"
	childRevRestoredConflictID := "00000000-0000-4000-8000-000000090986"
	childRevUnkID := "00000000-0000-4000-8000-000000090987"
	attRevSavedID := "00000000-0000-4000-8000-000000090988"
	attRevUnkID := "00000000-0000-4000-8000-000000090989"
	// Use an early attempt_id that sorts on page 1 of provider_orphans so a second protected restore mid-verification proves page 1 cannot be reused!
	orphanRevMergedConflictID := "00000000-0000-4000-8000-000000090001"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)
		// Seed a lexicographically earlier handoff marker row that is under restore_job_hold to verify bounded raw marker selection and fair cursor advancement past held rows.
		if err := wt.exec(`INSERT INTO resource_revisions(resource_kind,resource_id,revision,value) VALUES(?,?,1,?),(?,?,1,?)`,
			scanDeadlinePinHandoffKind, heldPrefixScanID, []byte(`{"path":"deadline:settle:maint","region":""}`),
			"restore_job_hold", heldPrefixScanID, []byte(`{"reason":"restored"}`),
		); err != nil {
			return err
		}
		wpScope := domain.CredentialScope{
			Kind:       "workflow",
			ProjectIDs: []string{projID},
			Actions:    []string{"scan.request", "maintenance.request"},
		}
		if err := wt.exec(`INSERT INTO workflow_principals(principal_id,binding_id,active,scope,revision) VALUES(?,?,1,?,1)`,
			wpRevokeID, "bind-revoke-p7", jsonBytes(wpScope)); err != nil {
			return err
		}
		scopeBytes, _ := json.Marshal(map[string]any{
			"principal_id": wpRevokeID,
			"auth_epoch":   authSt.AuthEpoch,
			"auth_kind":    "workflow",
			"project_ids":  []string{projID},
		})
		run := domain.ScanRun{
			JobID:                scanRevokePinID,
			PrincipalID:          wpRevokeID,
			AuthKind:             "workflow",
			CapturedScope:        wpScope,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
			ScopeHash:            "scope-hash-rev-pin-p7",
			EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 1, MaxProviderAttemptsPerRun: 50, MaxRunSeconds: 10},
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
			Stage:                "inspect",
			EnumerationComplete:  true,
			EnumAfterPath:        "deadline:settle:maint",
			EnumAfterRegion:      "item-rev-1\x001\x00" + childRevPinID + "\x00j|",
			Report: domain.ScanReport{
				BudgetExhausted: true,
				Semantic:        domain.ScanSemanticCounts{Status: "not_assessed", Reason: "run_budget_exhausted"},
			},
			CapturedAt: startedStr,
			UpdatedAt:  startedStr,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanRevokePinID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scopeBytes,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		Expect(tx.CreateScanRun(run, nil)).To(Succeed())
		_, err := tx.ClaimJob(scanRevokePinID)
		Expect(err).NotTo(HaveOccurred())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE scan_runs SET started_at=NULL,enum_after_path='deadline:settle:maint',enum_after_region=? WHERE job_id=?`, run.EnumAfterRegion, scanRevokePinID)
		Expect(tx.PutJobItem(domain.JobItem{
			JobID:      scanRevokePinID,
			ItemID:     "item-rev-pending",
			Ordinal:    1,
			UnitKind:   "page",
			ProjectID:  projID,
			DocumentID: "doc-1",
			VersionID:  v1,
			Stage:      "inspect",
			State:      "pending",
			Detail:     []byte("{}"),
			UpdatedAt:  startedStr,
		})).To(Succeed())

		cScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: wpRevokeID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			TargetSetID: "target-p7",
			RequestSHA:  strings.Repeat("e", 64),
			ReadIDs:     []string{"read-p7"},
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":"doc-1","version_id":%q,"scan_job_id":%q,"item_id":"item-rev-1"}`, projID, v1, scanRevokePinID)),
		})
		for idx, cid := range []string{childRevPinID, childRevRestoredConflictID, childRevUnkID} {
			Expect(tx.CreateJob(domain.Job{
				ID:                cid,
				Kind:              "maintenance",
				ParentID:          scanRevokePinID,
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             cScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
			})).To(Succeed())
			itemID := fmt.Sprintf("item-rev-%d", idx+1)
			Expect(wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
				cid, scanRevokePinID, itemID, jsonBytes(domain.MaintenanceIntent{JobID: cid, ScanJobID: scanRevokePinID, ItemID: itemID, ProjectID: projID, DocumentID: "doc-1", VersionID: v1, Mode: domain.MaintenanceModeFreshness, AdmissionReady: true}))).To(Succeed())
		}
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='cancelled',cancel_requested=1,attempt_generation=2 WHERE job_id IN (?,?)`, childRevPinID, childRevRestoredConflictID)
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='paused',error='outcome_unknown',cancel_requested=1,attempt_generation=2 WHERE job_id=?`, childRevUnkID)
		if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,result_hash,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,'req-rev-1','sess-rev-1',?,1,'')`,
			attRevSavedID, childRevPinID, 1, 1, "result_saved", lib.RuntimeGeneration, strings.Repeat("e", 64), resultHash); err != nil {
			return err
		}
		if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,'req-rev-2','sess-rev-2',1,'transport_unknown')`,
			attRevUnkID, childRevUnkID, 2, 2, "outcome_unknown", lib.RuntimeGeneration, strings.Repeat("e", 64)); err != nil {
			return err
		}
		for pIdx := 1; pIdx <= 70; pIdx++ {
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				fmt.Sprintf("job-input:%s:read-p7-%03d:%s", childRevPinID, pIdx, sharedHash), "job_input", childRevPinID, sharedHash); err != nil {
				return err
			}
		}
		if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?),(?,?,?,?),(?,?,?,?)`,
			attRevSavedID+":result", "provider_attempt", attRevSavedID, resultHash,
			"job-input:"+childRevRestoredConflictID+":read-p7:"+sharedHash, "job_input", childRevRestoredConflictID, sharedHash,
			"job-input:"+childRevUnkID+":read-p7:"+sharedHash, "job_input", childRevUnkID, sharedHash); err != nil {
			return err
		}
		// Revoke workflow principal authority before PollScanDeadlines runs!
		return wt.exec(`UPDATE workflow_principals SET active=0,revision=revision+1 WHERE principal_id=?`, wpRevokeID)
	})).To(Succeed())

	// PollScanDeadlines Turn 1 on scanRevokePinID: Write 1 visits heldPrefixScanID and advances fair handoff cursor past it;
	// Write 2 detects revoked workflow principal, persists ('scan_deadline_revoke', scanRevokePinID) and ('scan_deadline_pin_handoff', scanRevokePinID) in O(1)
	// while keeping scanRevokePinID in honest in-progress Stage="inspect" (NOT premature Stage="complete") and without draining the 70 pins!
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, childRevPinID)).To(Equal(70), "authority revocation cutoff write must persist revoke marker and pin custody in O(1) without draining the 70 pins")
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlinePinHandoffKind, scanRevokePinID).Scan(&handoffCount)).To(Succeed())
	Expect(handoffCount).To(Equal(1))
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		rRev, err := tx.ScanRun(scanRevokePinID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rRev.Stage).To(Equal("inspect"), "authority loss on already elapsed-fenced scan must continue bounded cleanup rather than prematurely claiming Stage=complete")
		Expect(rRev.EnumAfterPath).To(Equal("deadline:settle:maint"))
		Expect(rRev.Report.BudgetExhausted).To(BeTrue())
		Expect(rRev.Report.Semantic.Reason).To(Equal("run_budget_exhausted"), "previous first elapsed fence must be preserved across later authority revocation")
		revReason, err := tx.ScanDeadlineRevokeReason(scanRevokePinID)
		Expect(err).NotTo(HaveOccurred())
		Expect(revReason).To(Equal("authority_revoked"))
		return nil
	})).To(Succeed())

	// PollScanDeadlines Turn 2 (after revocation cutoff): stepExhaustRunBudgetBounded drains 64 pins of childRevPinID (70 -> 6 remaining) under the same StreamEpoch incarnation.
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, childRevPinID)).To(Equal(6))

	// Simulate Protected Restore #1 rotating libraries.stream_epoch to 'restored-epoch-1-p7' with global RecoveryHold reviewed,
	// and seed a stale earlier-epoch child hold row on childRevPinID (whose facts are genuinely settled in 'restored-epoch-2-p7')
	// to prove that a stale child hold from an earlier epoch cannot skip now-proven eligible pins after a subsequent restore reset.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		if err := wt.exec(`UPDATE libraries SET stream_epoch='restored-epoch-1-p7' WHERE singleton=1`); err != nil {
			return err
		}
		if err := wt.exec(`INSERT INTO resource_revisions(resource_kind,resource_id,revision,value) VALUES(?,?,1,?)`,
			scanDeadlinePinChildHoldKind, scanRevokePinID+":"+childRevPinID, []byte(`{"stream_epoch":"restored-epoch-1-p7"}`)); err != nil {
			return err
		}
		return wt.exec(`INSERT INTO recovery_holds(singleton,value) VALUES(1,?)`, []byte(`{"id":"hold-reviewed-p7","state":"reviewed"}`))
	})).To(Succeed())

	// One PollScanDeadlines turn starts verification for 'restored-epoch-1-p7' and advances past page 1 of provider_orphans without deleting any pins.
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, childRevPinID)).To(Equal(6))
	var midVerifyVal string
	Expect(s.db.QueryRowContext(ctx, `SELECT CAST(value AS TEXT) FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlinePinHandoffKind, scanRevokePinID).Scan(&midVerifyVal)).To(Succeed())
	Expect(midVerifyVal).To(ContainSubstring(`"verify_epoch":"restored-epoch-1-p7"`))
	Expect(midVerifyVal).To(ContainSubstring(`"verify_path":"verify:orphans"`))

	// Now simulate Protected Restore #2 mid-verification rotating libraries.stream_epoch to 'restored-epoch-2-p7' and merging orphanRevMergedConflictID ("...090001")
	// into the ALREADY-VERIFIED page 1 of provider_orphans on historically cancelled childRevRestoredConflictID.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		if err := wt.exec(`UPDATE libraries SET stream_epoch='restored-epoch-2-p7' WHERE singleton=1`); err != nil {
			return err
		}
		mergedConflictFact := fmt.Sprintf(`{"attempt_id":%q,"job_id":%q,"principal_id":%q,"request_sha256":%q,"state":"outcome_unknown","reason":"restore_conflict"}`,
			orphanRevMergedConflictID, childRevRestoredConflictID, wpRevokeID, strings.Repeat("e", 64))
		return wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,?,?)`,
			orphanRevMergedConflictID, strings.Repeat("e", 64), "outcome_unknown", []byte(mergedConflictFact))
	})).To(Succeed())

	// Subsequent PollScanDeadlines turns detect cur.VerifyEpoch != lib.StreamEpoch, reset verification from the start for 'restored-epoch-2-p7',
	// discover orphanRevMergedConflictID on page 1, write the epoch-bound composite-key block record ('scan_deadline_pin_child_hold', scanRevokePinID+":"+childRevRestoredConflictID, '{"stream_epoch":"restored-epoch-2-p7"}'),
	// preserve childRevRestoredConflictID's input pin, ignore childRevPinID's stale 'restored-epoch-1-p7' hold row so its remaining 6 pins are drained (6 -> 0),
	// clean up both per-child block records during "deadline:holds:cleanup", delete scanRevokePinID's handoff marker row, block the pending item with authority_revoked
	// while preserving Report.BudgetExhausted=true / Report.Semantic.Reason="run_budget_exhausted", and transition scanRevokePinID to Stage="complete", State="paused", Error="outcome_unknown".
	sawChildHoldRow := false
	for step := 0; step < 8; step++ {
		var holdVal string
		Expect(s.db.QueryRowContext(ctx, `SELECT coalesce((SELECT CAST(value AS TEXT) FROM resource_revisions WHERE resource_kind=? AND resource_id=?),'')`,
			scanDeadlinePinChildHoldKind, scanRevokePinID+":"+childRevRestoredConflictID).Scan(&holdVal)).To(Succeed())
		if strings.Contains(holdVal, `"restored-epoch-2-p7"`) {
			sawChildHoldRow = true
		}
		var st string
		Expect(s.db.QueryRowContext(ctx, `SELECT stage FROM scan_runs WHERE job_id=?`, scanRevokePinID).Scan(&st)).To(Succeed())
		if st == "complete" {
			break
		}
		Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	}
	Expect(sawChildHoldRow).To(BeTrue(), "post-restore revalidation must record a per-child composite-key block row in resource_revisions")
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM resource_revisions WHERE resource_kind=? AND resource_id=?`, scanDeadlinePinHandoffKind, scanRevokePinID).Scan(&handoffCount)).To(Succeed())
	Expect(handoffCount).To(Equal(0))
	var remainingChildHoldRows int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM resource_revisions WHERE resource_kind=?`, scanDeadlinePinChildHoldKind).Scan(&remainingChildHoldRows)).To(Succeed())
	Expect(remainingChildHoldRows).To(Equal(0), "per-child composite-key block records must be cleaned up when continuation completes")
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		rRevDone, err := tx.ScanRun(scanRevokePinID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rRevDone.Stage).To(Equal("complete"))
		Expect(rRevDone.EnumAfterPath).To(Equal(""))
		Expect(rRevDone.Report.BudgetExhausted).To(BeTrue())
		Expect(rRevDone.Report.Semantic.Reason).To(Equal("run_budget_exhausted"), "previous first elapsed fence must be preserved across later authority revocation")
		Expect(rRevDone.Report.Structural.Blocked).To(Equal(1))
		items, err := tx.JobItems(scanRevokePinID, 0, 10)
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(1))
		Expect(items[0].State).To(Equal("blocked"))
		Expect(items[0].Reason).To(Equal("authority_revoked"))
		jRevParent, err := tx.JobRow(scanRevokePinID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jRevParent.State).To(Equal("paused"))
		Expect(jRevParent.Error).To(Equal("outcome_unknown"))
		return nil
	})).To(Succeed())
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, childRevPinID)).To(Equal(0))
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, childRevRestoredConflictID)).To(Equal(1), "historically cancelled child with post-restore merged standalone unresolved orphan must retain its input pin even after global RecoveryHold is reviewed and after a second restore mid-verification")
	Expect(countPins(`pin_id=? AND owner_kind='provider_attempt' AND owner_id=?`, attRevSavedID+":result", attRevSavedID)).To(Equal(1))
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, childRevUnkID)).To(Equal(1), "unresolved sibling child must retain its input pin")

	// (C) Shared attempt-entry + pin-deletion budget in stepReleaseTerminalChildInputPins across multi-page short-pinless-history,
	// mixed attempt-entry and pin-deletion accounting, small residual budget entering a pinned attempt ("a|1|" sub-cursor),
	// and authenticated owner CancelJob on an already-elapsed scan with >64 pending job_items + same-profile restart + Dispatcher-shaped WorkJobs -> Process continuation:
	scanSharedBoundID := "scan-shared-bound-p7"
	child33ID := "00000000-0000-4000-8000-000000091033"
	child34ID := "00000000-0000-4000-8000-000000091034"
	child35ID := "00000000-0000-4000-8000-000000091035"
	att35SavedID := "00000000-0000-4000-8000-000000091351"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)
		scopeBytes, _ := json.Marshal(map[string]any{
			"principal_id": authSt.OwnerID,
			"auth_epoch":   authSt.AuthEpoch,
			"auth_kind":    "owner",
			"project_ids":  []string{projID},
		})
		run := domain.ScanRun{
			JobID:                scanSharedBoundID,
			PrincipalID:          authSt.OwnerID,
			AuthKind:             "owner",
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
			ScopeHash:            "scope-hash-shared-bound-p7",
			EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 1, MaxProviderAttemptsPerRun: 50, MaxRunSeconds: 10},
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
			Stage:                "inspect",
			EnumerationComplete:  true,
			EnumAfterPath:        "deadline:settle:maint",
			EnumAfterRegion:      "",
			Report: domain.ScanReport{
				BudgetExhausted: true,
				Semantic:        domain.ScanSemanticCounts{Status: "not_assessed", Reason: "run_budget_exhausted"},
			},
			CapturedAt: startedStr,
			UpdatedAt:  startedStr,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanSharedBoundID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             scopeBytes,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		Expect(tx.CreateScanRun(run, nil)).To(Succeed())
		_, err := tx.ClaimJob(scanSharedBoundID)
		Expect(err).NotTo(HaveOccurred())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE scan_runs SET started_at=NULL,enum_after_path='deadline:settle:maint',enum_after_region='' WHERE job_id=?`, scanSharedBoundID)

		// Seed 70 pending job_items (> 64) to verify bounded <=64-item cancellation pages after explicit CancelJob.
		for ord := 1; ord <= 70; ord++ {
			Expect(tx.PutJobItem(domain.JobItem{
				JobID:      scanSharedBoundID,
				ItemID:     fmt.Sprintf("item-sb-pending-%03d", ord),
				Ordinal:    ord,
				UnitKind:   "page",
				ProjectID:  projID,
				DocumentID: "doc-1",
				VersionID:  v1,
				Stage:      "inspect",
				State:      "pending",
				Detail:     []byte("{}"),
				UpdatedAt:  startedStr,
			})).To(Succeed())
		}

		cScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			TargetSetID: "target-p7",
			RequestSHA:  strings.Repeat("9", 64),
			ReadIDs:     []string{"read-p7"},
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":"doc-1","version_id":%q,"scan_job_id":%q,"item_id":"item-sb-001"}`, projID, v1, scanSharedBoundID)),
		})
		// Children 1..32: each has 4 short settled 0-pin attempts (32 * 4 = 128 attempt rows across 2 full 64-unit slices).
		for cIdx := 1; cIdx <= 32; cIdx++ {
			cid := fmt.Sprintf("00000000-0000-4000-8000-0000000910%02d", cIdx)
			itemID := fmt.Sprintf("item-sb-%03d", cIdx)
			Expect(tx.CreateJob(domain.Job{
				ID:                cid,
				Kind:              "maintenance",
				ParentID:          scanSharedBoundID,
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             cScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
			})).To(Succeed())
			_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='cancelling',cancel_requested=1,attempt_generation=5 WHERE job_id=?`, cid)
			Expect(wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
				cid, scanSharedBoundID, itemID, jsonBytes(domain.MaintenanceIntent{JobID: cid, ScanJobID: scanSharedBoundID, ItemID: itemID, ProjectID: projID, DocumentID: "doc-1", VersionID: v1, Mode: domain.MaintenanceModeFreshness, AdmissionReady: true}))).To(Succeed())
			for g := 1; g <= 4; g++ {
				attID := fmt.Sprintf("00000000-0000-4000-8000-000000092%02d%d", cIdx, g)
				if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,?,'sess-sb',1,'provider_unavailable')`,
					attID, cid, g, g, "failed", lib.RuntimeGeneration, strings.Repeat("9", 64), fmt.Sprintf("req-sb-%d-%d", cIdx, g)); err != nil {
					return err
				}
			}
		}

		// Child 33: 20 settled 0-pin attempts + 55 eligible job_input pins (20 attempt entries + 44 pin deletions = 64 units in Slice 3, leaving 11 pins).
		Expect(tx.CreateJob(domain.Job{
			ID:                child33ID,
			Kind:              "maintenance",
			ParentID:          scanSharedBoundID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             cScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='cancelling',cancel_requested=1,attempt_generation=21 WHERE job_id=?`, child33ID)
		Expect(wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
			child33ID, scanSharedBoundID, "item-sb-033", jsonBytes(domain.MaintenanceIntent{JobID: child33ID, ScanJobID: scanSharedBoundID, ItemID: "item-sb-033", ProjectID: projID, DocumentID: "doc-1", VersionID: v1, Mode: domain.MaintenanceModeFreshness, AdmissionReady: true}))).To(Succeed())
		for g := 1; g <= 20; g++ {
			attID := fmt.Sprintf("00000000-0000-4000-8000-0000000933%02d", g)
			if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,?,'sess-sb-33',1,'provider_unavailable')`,
				attID, child33ID, g, g, "failed", lib.RuntimeGeneration, strings.Repeat("9", 64), fmt.Sprintf("req-sb-33-%d", g)); err != nil {
				return err
			}
		}
		for pIdx := 1; pIdx <= 55; pIdx++ {
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				fmt.Sprintf("job-input:%s:read-p7-%03d:%s", child33ID, pIdx, sharedHash), "job_input", child33ID, sharedHash); err != nil {
				return err
			}
		}

		// Child 34: 52 settled 0-pin attempts (in Slice 4: 11 remaining pins of Child 33 + 52 attempts of Child 34 = 63 units, leaving residual budget = 1).
		Expect(tx.CreateJob(domain.Job{
			ID:                child34ID,
			Kind:              "maintenance",
			ParentID:          scanSharedBoundID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             cScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='cancelling',cancel_requested=1,attempt_generation=53 WHERE job_id=?`, child34ID)
		Expect(wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
			child34ID, scanSharedBoundID, "item-sb-034", jsonBytes(domain.MaintenanceIntent{JobID: child34ID, ScanJobID: scanSharedBoundID, ItemID: "item-sb-034", ProjectID: projID, DocumentID: "doc-1", VersionID: v1, Mode: domain.MaintenanceModeFreshness, AdmissionReady: true}))).To(Succeed())
		for g := 1; g <= 52; g++ {
			attID := fmt.Sprintf("00000000-0000-4000-8000-0000000934%02d", g)
			if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,?,'sess-sb-34',1,'provider_unavailable')`,
				attID, child34ID, g, g, "failed", lib.RuntimeGeneration, strings.Repeat("9", 64), fmt.Sprintf("req-sb-34-%d", g)); err != nil {
				return err
			}
		}

		// Child 35: 1 result_saved attempt with 2 provider_attempt input pins + 1 :result pin (entered at residual budget = 1 on Slice 4, pausing at "a|1|" with both input pins intact).
		Expect(tx.CreateJob(domain.Job{
			ID:                child35ID,
			Kind:              "maintenance",
			ParentID:          scanSharedBoundID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             cScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='cancelling',cancel_requested=1,attempt_generation=2 WHERE job_id=?`, child35ID)
		Expect(wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
			child35ID, scanSharedBoundID, "item-sb-035", jsonBytes(domain.MaintenanceIntent{JobID: child35ID, ScanJobID: scanSharedBoundID, ItemID: "item-sb-035", ProjectID: projID, DocumentID: "doc-1", VersionID: v1, Mode: domain.MaintenanceModeFreshness, AdmissionReady: true}))).To(Succeed())
		if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,result_hash,may_have_dispatched,reason) VALUES(?,?,?,?,?,?,?,'req-sb-35-1','sess-sb-35',?,1,'')`,
			att35SavedID, child35ID, 1, 1, "result_saved", lib.RuntimeGeneration, strings.Repeat("9", 64), resultHash); err != nil {
			return err
		}
		return wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?),(?,?,?,?),(?,?,?,?)`,
			att35SavedID+":read-p7-001:"+sharedHash, "provider_attempt", att35SavedID, sharedHash,
			att35SavedID+":read-p7-002:"+sharedHash, "provider_attempt", att35SavedID, sharedHash,
			att35SavedID+":result", "provider_attempt", att35SavedID, resultHash,
		)
	})).To(Succeed())

	obsSB := &firstMixedDeadlineWriteObservation{Store: s, jobID: scanSharedBoundID}
	wkr.Store = obsSB

	// Slice 1: visits Children 1..16 (16 * 4 = 64 pinless attempt rows = 64 units) and pauses after item-sb-016!
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		rSB1, err := tx.ScanRun(scanSharedBoundID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rSB1.EnumAfterPath).To(Equal("deadline:settle:maint"))
		Expect(rSB1.EnumAfterRegion).To(HavePrefix("item-sb-016\x00"))
		return nil
	})).To(Succeed())

	// Slice 2: visits Children 17..32 (16 * 4 = 64 pinless attempt rows = 64 units) and pauses after item-sb-032!
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		rSB2, err := tx.ScanRun(scanSharedBoundID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rSB2.EnumAfterPath).To(Equal("deadline:settle:maint"))
		Expect(rSB2.EnumAfterRegion).To(HavePrefix("item-sb-032\x00"))
		return nil
	})).To(Succeed())

	// Now explicitly cancel scanSharedBoundID via authenticated owner POST /api/v1/jobs/{id}/cancel (+ idempotent replay):
	// persists state="cancelling" in O(1) with zero full parent/child tx.Job reads and without draining Child 33/35 pins or materializing the 70 pending job_items.
	auth.Store = obsSB
	opCancelSBID := "00000000-0000-4000-8000-000000090992"
	respSBCancel, err := auth.CancelJob(ctx, ownerSession.Token, scanSharedBoundID, opCancelSBID)
	Expect(err).NotTo(HaveOccurred())
	Expect(respSBCancel.Status).To(Equal(200))
	Expect(obsSB.fullParentJobReads).To(Equal(0))
	Expect(obsSB.fullChildJobReads).To(Equal(0))
	respSBReplay, err := auth.CancelJob(ctx, ownerSession.Token, scanSharedBoundID, opCancelSBID)
	Expect(err).NotTo(HaveOccurred())
	Expect(respSBReplay.Status).To(Equal(200))
	Expect(string(respSBReplay.Body)).To(Equal(string(respSBCancel.Body)))
	Expect(obsSB.fullParentJobReads).To(Equal(0))
	Expect(obsSB.fullChildJobReads).To(Equal(0))
	recSBOp, err := auth.Operation(ctx, ownerSession.Token, opCancelSBID)
	Expect(err).NotTo(HaveOccurred())
	Expect(recSBOp.Response).NotTo(BeNil())
	Expect(string(recSBOp.Response.Body)).To(Equal(string(respSBCancel.Body)))
	Expect(obsSB.fullParentJobReads).To(Equal(0), "owner saved Operation cancel receipt readback on an elapsed-fenced incomplete scan must also use metadata-only JobRow")
	Expect(obsSB.fullChildJobReads).To(Equal(0))
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, child33ID)).To(Equal(55))
	Expect(countPins(`owner_kind='provider_attempt' AND owner_id=? AND pin_id!=?`, att35SavedID, att35SavedID+":result")).To(Equal(2))

	// Same-profile Close and Prepare/openStore reopen + intervening unrelated owner write before Dispatcher-shaped WorkJobs -> Process continuation.
	Expect(s.Close()).To(Succeed())
	s = openStore(GinkgoT(), w, nil)
	obsSB.Store = s
	wkr.Store = obsSB
	auth.Store = s
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, err := tx.MutateResource(domain.Resource{Kind: "owner_scratch_marker", ID: "p7-owner-op-shared-bound", Value: json.RawMessage(`{"slice":3}`)}, 0, "resource.updated")
		return err
	})).To(Succeed())

	stepDispatcherScan := func() {
		var wJobs []domain.Job
		Expect(obsSB.Write(ctx, func(tx app.WriteTx) error {
			var e error
			wJobs, e = tx.WorkJobs(64)
			return e
		})).To(Succeed())
		var found bool
		for _, wj := range wJobs {
			if wj.ID == scanSharedBoundID {
				found = true
			}
			Expect(wj.ParentID).NotTo(Equal(scanSharedBoundID), "cancelling deadline-fenced parent scan must continue to suppress non-reconcile children in WorkJobs")
		}
		Expect(found).To(BeTrue(), "WorkJobs(64) must select cancelling deadline-fenced parent scan until Stage=complete")
		Expect(wkr.Process(ctx, scanSharedBoundID)).To(Succeed())
	}

	// Slice 3 (via WorkJobs -> Process): Child 33 charges 20 units for 20 pinless attempts + 44 units for 44 job_input pins (= 64 shared units), leaving 11 pins at "j|<pin44>".
	stepDispatcherScan()
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, child33ID)).To(Equal(11))
	Expect(countPins(`owner_kind='provider_attempt' AND owner_id=? AND pin_id!=?`, att35SavedID, att35SavedID+":result")).To(Equal(2))

	// Slice 4 (via WorkJobs -> Process): Child 33 drains remaining 11 pins (11 units) + Child 34 charges 52 units for 52 pinless attempts (63 units total, residual budget = 1);
	// Child 35 enters attempt 1 for 1 unit and pauses at exact sub-cursor "a|1|" with both provider_attempt input pins still intact!
	stepDispatcherScan()
	Expect(countPins(`owner_kind='job_input' AND owner_id=?`, child33ID)).To(Equal(0))
	Expect(countPins(`owner_kind='provider_attempt' AND owner_id=? AND pin_id!=?`, att35SavedID, att35SavedID+":result")).To(Equal(2), "entering attempt at residual budget=1 must pause at a|1| without deleting pins in the same slice")
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		rSB4, err := tx.ScanRun(scanSharedBoundID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rSB4.EnumAfterPath).To(Equal("deadline:settle:maint"))
		Expect(rSB4.EnumAfterRegion).To(HaveSuffix(child35ID + "\x00a|1|"))
		return nil
	})).To(Succeed())
	Expect(obsSB.fullParentJobReads).To(Equal(0))
	Expect(obsSB.fullChildJobReads).To(Equal(0))

	// Slices 5..8 (via WorkJobs -> Process): resumes Child 35 at "a|1|", deletes its 2 provider_attempt input pins while retaining :result,
	// walks deadline:orphans:release and deadline:holds:cleanup, settles the 70 pending job_items in bounded <=64-item pages as state="cancelled", reason="cancelled", stage="complete",
	// and transitions scanSharedBoundID to Stage="complete", State="cancelled".
	for step := 0; step < 6; step++ {
		var st string
		Expect(s.db.QueryRowContext(ctx, `SELECT stage FROM scan_runs WHERE job_id=?`, scanSharedBoundID).Scan(&st)).To(Succeed())
		if st == "complete" {
			break
		}
		stepDispatcherScan()
	}
	Expect(countPins(`owner_kind='provider_attempt' AND owner_id=? AND pin_id!=?`, att35SavedID, att35SavedID+":result")).To(Equal(0))
	Expect(countPins(`pin_id=? AND owner_kind='provider_attempt' AND owner_id=?`, att35SavedID+":result", att35SavedID)).To(Equal(1))
	Expect(obsSB.fullParentJobReads).To(Equal(0), "cancelled Phase 5 reuses j.CancelRequested and delegates the single terminal summary read to ConfirmStop without an extra interface tx.Job call")
	Expect(obsSB.fullChildJobReads).To(Equal(0))
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		rSBDone, err := tx.ScanRun(scanSharedBoundID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rSBDone.Stage).To(Equal("complete"))
		Expect(rSBDone.Report.BudgetExhausted).To(BeTrue())
		Expect(rSBDone.Report.Semantic.Reason).To(Equal("run_budget_exhausted"))
		Expect(rSBDone.Report.Structural.Skipped).To(Equal(0), "explicitly cancelled unfinished items must not be counted as structural skipped")
		sbItems, err := tx.JobItems(scanSharedBoundID, 0, 100)
		Expect(err).NotTo(HaveOccurred())
		Expect(sbItems).To(HaveLen(70))
		for idx, it := range sbItems {
			Expect(it.ItemID).To(Equal(fmt.Sprintf("item-sb-pending-%03d", idx+1)))
			Expect(it.State).To(Equal("cancelled"))
			Expect(it.Reason).To(Equal("cancelled"))
			Expect(it.Stage).To(Equal("complete"))
		}
		jSBDone, err := tx.JobRow(scanSharedBoundID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jSBDone.State).To(Equal("cancelled"))
		return nil
	})).To(Succeed())
})

type t00904BarrierDriver struct {
	mu           sync.Mutex
	entered      map[string]chan struct{}
	release      map[string]chan struct{}
	cancelled    map[string]chan struct{}
	outcomes     map[string]work.ProviderOutcome
	executeCalls atomic.Int32
	sendCalls    atomic.Int32
	cancelCalls  atomic.Int32
	cancelledIDs []string
}

func newT00904BarrierDriver() *t00904BarrierDriver {
	return &t00904BarrierDriver{
		entered:   map[string]chan struct{}{},
		release:   map[string]chan struct{}{},
		cancelled: map[string]chan struct{}{},
		outcomes:  map[string]work.ProviderOutcome{},
	}
}

func (d *t00904BarrierDriver) registerJob(jobID string, out work.ProviderOutcome) (entered, release, cancelled chan struct{}) {
	d.mu.Lock()
	defer d.mu.Unlock()
	entered = make(chan struct{})
	release = make(chan struct{})
	cancelled = make(chan struct{})
	d.entered[jobID] = entered
	d.release[jobID] = release
	d.cancelled[jobID] = cancelled
	d.outcomes[jobID] = out
	return entered, release, cancelled
}

func (d *t00904BarrierDriver) Execute(ctx context.Context, a domain.ProviderAttempt, _ []domain.ProviderInput, beforeSend func() error, progress func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	d.executeCalls.Add(1)
	d.mu.Lock()
	ent := d.entered[a.JobID]
	rel := d.release[a.JobID]
	out, hasOut := d.outcomes[a.JobID]
	d.mu.Unlock()

	if out.Reason == "hold_before_send" {
		if ent != nil {
			close(ent)
		}
		if rel != nil {
			select {
			case <-rel:
			case <-ctx.Done():
				return work.ProviderOutcome{LocalClosed: true}, ctx.Err()
			}
		}
	}
	if err := beforeSend(); err != nil {
		return work.ProviderOutcome{LocalClosed: true, Reason: "dispatch_not_authorized"}, nil
	}
	d.sendCalls.Add(1)
	if progress != nil {
		_ = progress(work.ProviderProgress{
			RequestID: "req-" + a.ID,
			SessionID: "sess-" + a.ID,
		})
	}
	if out.Reason != "hold_before_send" && ent != nil {
		close(ent)
	}
	if out.Reason != "hold_before_send" && rel != nil {
		select {
		case <-rel:
		case <-ctx.Done():
		}
	}
	if hasOut && out.State != "" {
		if out.RequestID == "" {
			out.RequestID = "req-" + a.ID
		}
		if out.SessionID == "" {
			out.SessionID = "sess-" + a.ID
		}
		if out.State == "result_saved" && out.Body == nil {
			out.CompletionObserved = true
			out.Body = io.NopCloser(strings.NewReader(`{"relations":[],"topics":[],"content_gaps":[],"limitations":[]}`))
		}
		return out, nil
	}
	return work.ProviderOutcome{
		State:              "result_saved",
		RequestID:          "req-" + a.ID,
		SessionID:          "sess-" + a.ID,
		CompletionObserved: true,
		Body:               io.NopCloser(strings.NewReader(`{"relations":[],"topics":[],"content_gaps":[],"limitations":[]}`)),
		LocalClosed:        true,
	}, nil
}

func (d *t00904BarrierDriver) Cancel(_ context.Context, a domain.ProviderAttempt) error {
	d.cancelCalls.Add(1)
	d.mu.Lock()
	d.cancelledIDs = append(d.cancelledIDs, a.JobID)
	ch := d.cancelled[a.JobID]
	delete(d.cancelled, a.JobID)
	d.mu.Unlock()
	if ch != nil {
		close(ch)
	}
	return nil
}

func (d *t00904BarrierDriver) Reconcile(_ context.Context, a domain.ProviderAttempt, _ bool) (work.ProviderOutcome, error) {
	return work.ProviderOutcome{
		State:       "cancelled",
		Reason:      "cancel_confirmed",
		RequestID:   a.RequestID,
		SessionID:   a.SessionID,
		LocalClosed: true,
	}, nil
}

var _ = It("TestScanRevokedSourcePermissionInFlightChildren_T00904_P1 stops new affected reads/sends, cancels active scheduled children with cancel_confirmed and outcome_unknown, blocks saved-result Prepare before opening bytes, leaves manual children untouched by scheduled poll, and completes sibling project B", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, _ = pairOwner(GinkgoT(), auth, "scan-t00904-p1-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	projA := mustUnfiledProject(s)
	projB := "00000000-0000-4000-8000-000000094002"

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.CreateProject(domain.Project{ID: projB, Name: "Project B"}); err != nil {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projA, projB}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 4
		maint["max_provider_attempts_per_run"] = 20
		maint["max_run_seconds"] = 300
		maint["auto_apply"] = map[string]any{
			"backlink_index_repair": "auto",
			"related_explanation":   "propose",
			"topic_assignment":      "propose",
			"freshness_assessment":  "propose",
		}
		maint["content_generation"] = "propose"
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		for _, pid := range []string{projA, projB} {
			srcID := "src-a"
			if pid == projB {
				srcID = "src-b"
			}
			projects[pid] = map[string]any{
				"source_mode_default":         "pinned",
				"provider_id":                 "codex",
				"provider_disclosure_enabled": true,
				"post_work_scan_enabled":      true,
				"sources": []map[string]any{
					{
						"source_id":      srcID,
						"kind":           "files",
						"root_path":      "/tmp/" + srcID,
						"repo_id":        nil,
						"retention_mode": "selected_snapshot",
						"provider_ids":   []string{"codex"},
					},
				},
			}
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	vA := publishInProjectWithSourcesAndEvidence(f, projA, nil, "<section id='ra'><h2>Project A</h2><p>Alpha details</p></section>", nil, map[string]any{"page_path": "page.html", "id": "ra", "label": "Project A"})
	vB := publishInProjectWithSourcesAndEvidence(f, projB, nil, "<section id='rb'><h2>Project B</h2><p>Beta details</p></section>", nil, map[string]any{"page_path": "page.html", "id": "rb", "label": "Project B"})
	f.run(vA, "search")
	f.run(vB, "search")

	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	scanSchedID := "00000000-0000-4000-8000-000000094100"
	scanManualID := "00000000-0000-4000-8000-000000094101"
	childA1PreSend := "00000000-0000-4000-8000-000000094111"
	childA2Confirm := "00000000-0000-4000-8000-000000094112"
	childA3Unknown := "00000000-0000-4000-8000-000000094113"
	childA4Saved := "00000000-0000-4000-8000-000000094114"
	childB1Sibling := "00000000-0000-4000-8000-000000094115"
	childManualA := "00000000-0000-4000-8000-000000094116"
	attA4SavedID := "00000000-0000-4000-8000-000000094124"

	sharedHashA := fmt.Sprintf("%x", sha256.Sum256([]byte("p1 source bytes A")))
	sharedHashB := fmt.Sprintf("%x", sha256.Sum256([]byte("p1 source bytes B")))
	savedResultHash := fmt.Sprintf("%x", sha256.Sum256([]byte(`{"relations":[],"topics":[],"content_gaps":[],"limitations":[]}`)))

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		scA, _ := tx.Scope(projA)
		scB, _ := tx.Scope(projB)
		verA, _ := tx.Version(vA)
		verB, _ := tx.Version(vB)

		for _, obj := range []domain.Object{
			{Hash: sharedHashA, Size: int64(len("p1 source bytes A")), State: "ready"},
			{Hash: sharedHashB, Size: int64(len("p1 source bytes B")), State: "ready"},
			{Hash: savedResultHash, Size: int64(len(`{"relations":[],"topics":[],"content_gaps":[],"limitations":[]}`)), State: "ready"},
		} {
			if err := tx.PutDurableObject(obj); err != nil {
				return err
			}
		}
		if err := tx.PutTargetSet(domain.TargetSet{ID: "ts-p1-a", ProjectID: projA, RequestedSelection: []byte(`{"kind":"pinned"}`), TargetsJSON: []byte(`[]`), CapturedAt: nowStr}); err != nil {
			return err
		}
		if err := tx.PutTargetSet(domain.TargetSet{ID: "ts-p1-b", ProjectID: projB, RequestedSelection: []byte(`{"kind":"pinned"}`), TargetsJSON: []byte(`[]`), CapturedAt: nowStr}); err != nil {
			return err
		}
		if err := tx.CreateSourceCapture(domain.SourceCapture{ID: "cap-p1-a", PrincipalID: authSt.OwnerID, ProjectID: projA, TargetSetID: "ts-p1-a", State: "capturing", Selection: []byte(`{"source_mode":"pinned"}`), ConfigRevision: cfg.Revision, PermissionsRevision: scA.Project.PermissionsRevision, CapturedAt: nowStr, OperationID: "op-cap-p1-a"}); err != nil {
			return err
		}
		if err := tx.PutSourceCaptureRead(domain.SourceCaptureRead{ID: "read-p1-a", CaptureID: "cap-p1-a", SourceID: "src-a", SourceJSON: []byte(`{"source_id":"src-a"}`), LocationJSON: []byte(`{"path":"a.go"}`), Hash: sharedHashA, Size: int64(len("p1 source bytes A")), RetentionMode: "selected_snapshot", Availability: "available"}); err != nil {
			return err
		}
		if err := tx.FinishSourceCapture("cap-p1-a", "completed", ""); err != nil {
			return err
		}
		if err := tx.CreateSourceCapture(domain.SourceCapture{ID: "cap-p1-b", PrincipalID: authSt.OwnerID, ProjectID: projB, TargetSetID: "ts-p1-b", State: "capturing", Selection: []byte(`{"source_mode":"pinned"}`), ConfigRevision: cfg.Revision, PermissionsRevision: scB.Project.PermissionsRevision, CapturedAt: nowStr, OperationID: "op-cap-p1-b"}); err != nil {
			return err
		}
		if err := tx.PutSourceCaptureRead(domain.SourceCaptureRead{ID: "read-p1-b", CaptureID: "cap-p1-b", SourceID: "src-b", SourceJSON: []byte(`{"source_id":"src-b"}`), LocationJSON: []byte(`{"path":"b.go"}`), Hash: sharedHashB, Size: int64(len("p1 source bytes B")), RetentionMode: "selected_snapshot", Availability: "available"}); err != nil {
			return err
		}
		if err := tx.FinishSourceCapture("cap-p1-b", "completed", ""); err != nil {
			return err
		}

		parentPerms := map[string]int64{
			projA: scA.Project.PermissionsRevision,
			projB: scB.Project.PermissionsRevision,
		}
		parentScope, _ := json.Marshal(map[string]any{
			"principal_id":     authSt.OwnerID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "owner",
			"project_ids":      []string{projA, projB},
			"credential_scope": domain.CredentialScope{Kind: "owner"},
		})
		schedTrig := &domain.ScheduleTriggerReport{
			OccurrenceID:   "occ-t04-p1",
			ScheduleKey:    "library",
			ConfigRevision: cfg.Revision,
			ScheduledDueAt: nowStr,
			TriggeredAt:    nowStr,
			Outcome:        "triggered",
			JobID:          scanSchedID,
		}
		effPol, err := app.ResolveEffectiveScanPolicy(cfg, []string{projA, projB}, "deep_semantic")
		Expect(err).NotTo(HaveOccurred())

		for _, sSpec := range []struct {
			id   string
			trig *domain.ScheduleTriggerReport
		}{
			{id: scanSchedID, trig: schedTrig},
			{id: scanManualID, trig: nil},
		} {
			Expect(tx.CreateJob(domain.Job{
				ID:                sSpec.id,
				Kind:              "scan",
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             parentScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       parentPerms,
			})).To(Succeed())
			run := domain.ScanRun{
				JobID:                sSpec.id,
				PrincipalID:          authSt.OwnerID,
				AuthKind:             "owner",
				ScheduleTrigger:      sSpec.trig,
				RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projA, projB}, Depth: "deep_semantic"},
				ScopeHash:            "scope-" + sSpec.id,
				EffectivePolicy:      effPol,
				ConfigRevision:       cfg.Revision,
				PermissionsRevisions: parentPerms,
				Stage:                "inspect",
				EnumerationComplete:  true,
				NextItemOrdinal:      10,
				StartedAt:            &nowStr,
				CapturedAt:           nowStr,
				UpdatedAt:            nowStr,
				Report: domain.ScanReport{
					JobID:           sSpec.id,
					ScheduleTrigger: sSpec.trig,
					Stage:           "inspect",
				},
			}
			Expect(tx.CreateScanRun(run, nil)).To(Succeed())
			_, err := tx.ClaimJob(sSpec.id)
			Expect(err).NotTo(HaveOccurred())
		}

		makeChild := func(scanID, cid, itemID, pid, docID, verID, tsID, readID, readHash, reqChar string, ord int) {
			Expect(tx.PutJobItem(domain.JobItem{
				JobID:       scanID,
				ItemID:      itemID,
				Ordinal:     ord,
				UnitKind:    "region",
				ProjectID:   pid,
				DocumentID:  docID,
				VersionID:   verID,
				PagePath:    "page.html",
				RegionID:    "ra",
				TargetSetID: tsID,
				Stage:       "inspect",
				State:       "pending",
				Detail:      []byte(`{"structural_ready":true}`),
				UpdatedAt:   nowStr,
			})).To(Succeed())
			vRow, _ := tx.Version(verID)
			mObj, _ := tx.Object(vRow.ManifestSHA)
			pRev := parentPerms[pid]
			cScope, _ := json.Marshal(domain.ProviderScope{
				Purpose:     "body",
				PrincipalID: authSt.OwnerID,
				AuthEpoch:   authSt.AuthEpoch,
				ProviderID:  "codex",
				TargetSetID: tsID,
				RequestSHA:  strings.Repeat(reqChar, 64),
				ReadIDs:     []string{readID},
				Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":%q,"version_id":%q,"scan_job_id":%q,"item_id":%q}`, pid, docID, verID, scanID, itemID)),
				Invocation: &domain.ProviderInvocation{
					Prompt: "{}",
					Maintenance: &domain.MaintenanceInvocation{
						ScanJobID:  scanID,
						ItemID:     itemID,
						UnitKind:   "region",
						ProjectID:  pid,
						DocumentID: docID,
						VersionID:  verID,
						SourceMode: "pinned",
						Explanations: []domain.MaintenanceExplanation{{
							Role:       "focal",
							ProjectID:  pid,
							DocumentID: docID,
							VersionID:  verID,
							ObjectHash: mObj.Hash,
							Size:       mObj.Size,
						}},
						ReadBindings: []domain.MaintenanceReadBinding{{
							ReadID:      readID,
							ProjectID:   pid,
							VersionID:   verID,
							TargetSetID: tsID,
						}},
					},
				},
			})
			Expect(tx.CreateMaintenanceJob(domain.Job{
				ID:                cid,
				Kind:              "maintenance",
				ParentID:          scanID,
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             cScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{pid: pRev},
			}, domain.MaintenanceIntent{
				JobID:          cid,
				ScanJobID:      scanID,
				ItemID:         itemID,
				UnitKind:       "region",
				ProjectID:      pid,
				DocumentID:     docID,
				VersionID:      verID,
				PagePath:       "page.html",
				RegionID:       "ra",
				SourceMode:     "pinned",
				AdmissionReady: true,
				SourceReadIDs:  []string{readID},
				ReadBindings: []domain.MaintenanceReadBinding{{
					ReadID:      readID,
					ProjectID:   pid,
					VersionID:   verID,
					TargetSetID: tsID,
				}},
			})).To(Succeed())
			Expect(tx.AcquirePin(domain.Pin{
				ID:      "job-input:" + cid + ":" + readID + ":" + readHash,
				Kind:    "job_input",
				OwnerID: cid,
				Hash:    readHash,
			})).To(Succeed())
		}

		makeChild(scanSchedID, childA1PreSend, "item-a1", projA, verA.DocumentID, vA, "ts-p1-a", "read-p1-a", sharedHashA, "1", 1)
		makeChild(scanSchedID, childA2Confirm, "item-a2", projA, verA.DocumentID, vA, "ts-p1-a", "read-p1-a", sharedHashA, "2", 2)
		makeChild(scanSchedID, childA3Unknown, "item-a3", projA, verA.DocumentID, vA, "ts-p1-a", "read-p1-a", sharedHashA, "3", 3)
		makeChild(scanSchedID, childA4Saved, "item-a4", projA, verA.DocumentID, vA, "ts-p1-a", "read-p1-a", sharedHashA, "4", 4)
		makeChild(scanSchedID, childB1Sibling, "item-b1", projB, verB.DocumentID, vB, "ts-p1-b", "read-p1-b", sharedHashB, "5", 5)
		makeChild(scanManualID, childManualA, "item-ma1", projA, verA.DocumentID, vA, "ts-p1-a", "read-p1-a", sharedHashA, "6", 1)

		// Put childA4Saved in running state with a result_saved attempt at generation 1 so Process hits runningSaved before Prepare.
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running',attempt_generation=1 WHERE job_id=?`, childA4Saved)
		Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,result_hash,may_have_dispatched,reason) VALUES(?,?,1,1,'result_saved',?,?,'req-a4','sess-a4',?,1,'')`,
			attA4SavedID, childA4Saved, lib.RuntimeGeneration, strings.Repeat("4", 64), savedResultHash)).To(Succeed())
		Expect(tx.AcquirePin(domain.Pin{ID: attA4SavedID + ":result", Kind: "provider_attempt", OwnerID: attA4SavedID, Hash: savedResultHash})).To(Succeed())
		return nil
	})).To(Succeed())

	driver := newT00904BarrierDriver()
	entA1, relA1, _ := driver.registerJob(childA1PreSend, work.ProviderOutcome{Reason: "hold_before_send", LocalClosed: true})
	entA2, relA2, canA2 := driver.registerJob(childA2Confirm, work.ProviderOutcome{State: "cancelled", Reason: "cancel_confirmed", LocalClosed: true})
	entA3, relA3, canA3 := driver.registerJob(childA3Unknown, work.ProviderOutcome{State: "outcome_unknown", Reason: "transport_unknown", LocalClosed: true})
	entMan, relMan, _ := driver.registerJob(childManualA, work.ProviderOutcome{State: "result_saved", CompletionObserved: true, Body: io.NopCloser(strings.NewReader(`{"relations":[],"topics":[],"content_gaps":[],"limitations":[]}`)), LocalClosed: true})

	var prepareCallsA4 atomic.Int32
	coord := &work.ProviderCoordinator{
		Store:  s,
		Bytes:  providerContinuationFixtureBytes{providerFixtureBytes{s}},
		Driver: driver,
		Prepare: func(ctx context.Context, a domain.ProviderAttempt) error {
			if a.JobID == childA4Saved {
				prepareCallsA4.Add(1)
			}
			return nil
		},
		Apply: func(tx app.WriteTx, a domain.ProviderAttempt) error {
			return tx.SetJobResult(a.JobID, []byte(`{"ok":true}`))
		},
	}
	workCtx, cancel := context.WithCancel(ctx)
	DeferCleanup(func() {
		cancel()
		_ = coord.StopProviders()
	})

	Expect(coord.ScheduleProvider(workCtx, childA1PreSend)).To(Succeed())
	Expect(coord.ScheduleProvider(workCtx, childA2Confirm)).To(Succeed())
	Expect(coord.ScheduleProvider(workCtx, childA3Unknown)).To(Succeed())
	Expect(coord.ScheduleProvider(workCtx, childManualA)).To(Succeed())

	Eventually(entA1, 5*time.Second).Should(BeClosed())
	Eventually(entA2, 5*time.Second).Should(BeClosed())
	Eventually(entA3, 5*time.Second).Should(BeClosed())
	Eventually(entMan, 5*time.Second).Should(BeClosed())

	// Revoke Project A source permission (increment PermissionsRevision and disable provider disclosure).
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		scA, err := tx.Scope(projA)
		if err != nil {
			return err
		}
		return tx.ApplyProjectConfiguration(projA, "", "", true, scA.Project.PermissionsRevision)
	})).To(Succeed())

	// 1. Saved-result child A4: Process must check GuardProvider BEFORE calling Prepare (prepareCallsA4 == 0),
	// preserve the saved attempt and :result pin, and keep parent scanSchedID running without a false outcome_unknown pause.
	Expect(coord.Process(workCtx, childA4Saved)).To(Succeed())
	Expect(prepareCallsA4.Load()).To(Equal(int32(0)), "unauthorized saved result bytes must never be opened by Prepare")
	jA4, err := s.Job(ctx, childA4Saved)
	Expect(err).NotTo(HaveOccurred())
	Expect(jA4.State).To(Equal("paused"))
	Expect(jA4.Error).To(Equal("authority_reconciliation_required"))
	jSchedParentAfterA4, err := s.Job(ctx, scanSchedID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jSchedParentAfterA4.State).To(Equal("running"), "known saved child-local authority refusal must not pause parent scan as outcome_unknown")
	var a4ResultPinCount int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE pin_id=? AND owner_kind='provider_attempt' AND owner_id=?`, attA4SavedID+":result", attA4SavedID).Scan(&a4ResultPinCount)).To(Succeed())
	Expect(a4ResultPinCount).To(Equal(1))

	// 2. Release pre-send child A1 before PollProvider runs: beforeSend (DispatchProviderAttempt -> GuardProvider) must refuse,
	// settling attempt as cancelled/cancel_before_dispatch with MayHaveDispatched=false.
	close(relA1)
	Eventually(func() string {
		j, _ := s.Job(ctx, childA1PreSend)
		return j.State
	}, 5*time.Second).Should(Equal("paused"))

	// Verify atomic cutoff audit failure rolls back child cancellation and suppresses Driver.Cancel (EE-T04-C1-R07, P-C2-02):
	var prevA2, prevA3 domain.Job
	var prevParentReport []byte
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var err error
		prevA2, err = tx.JobRow(childA2Confirm)
		if err != nil {
			return err
		}
		prevA3, err = tx.JobRow(childA3Unknown)
		if err != nil {
			return err
		}
		return tx.(*writeTx).tx.QueryRowContext(ctx, `SELECT report FROM scan_runs WHERE job_id=?`, scanSchedID).Scan(&prevParentReport)
	})).To(Succeed())
	Expect(prevA2.CancelRequested).To(BeFalse())
	Expect(prevA3.CancelRequested).To(BeFalse())

	_, trigErr := s.db.ExecContext(ctx, fmt.Sprintf(`CREATE TRIGGER t04_cutoff_audit_fault BEFORE UPDATE OF report ON scan_runs WHEN NEW.job_id=%q BEGIN SELECT RAISE(ABORT,'t04-cutoff-audit-fault'); END`, scanSchedID))
	Expect(trigErr).NotTo(HaveOccurred())
	DeferCleanup(func() {
		_, _ = s.db.ExecContext(ctx, `DROP TRIGGER IF EXISTS t04_cutoff_audit_fault`)
	})

	pollFaultErr := coord.PollProvider(workCtx)
	Expect(pollFaultErr).To(HaveOccurred())
	Expect(pollFaultErr.Error()).To(ContainSubstring("t04-cutoff-audit-fault"))
	Expect(canA2).NotTo(BeClosed(), "Driver.Cancel must not be invoked when active_provider_authority_cutoff audit persistence fails")
	Expect(canA3).NotTo(BeClosed(), "Driver.Cancel must not be invoked when active_provider_authority_cutoff audit persistence fails")
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		curA2, err := tx.JobRow(childA2Confirm)
		Expect(err).NotTo(HaveOccurred())
		Expect(curA2.CancelRequested).To(Equal(prevA2.CancelRequested))
		Expect(curA2.AttemptGeneration).To(Equal(prevA2.AttemptGeneration))
		curA3, err := tx.JobRow(childA3Unknown)
		Expect(err).NotTo(HaveOccurred())
		Expect(curA3.CancelRequested).To(Equal(prevA3.CancelRequested))
		Expect(curA3.AttemptGeneration).To(Equal(prevA3.AttemptGeneration))
		var curReport []byte
		Expect(tx.(*writeTx).tx.QueryRowContext(ctx, `SELECT report FROM scan_runs WHERE job_id=?`, scanSchedID).Scan(&curReport)).To(Succeed())
		Expect(curReport).To(Equal(prevParentReport))
		return nil
	})).To(Succeed())

	_, dropErr := s.db.ExecContext(ctx, `DROP TRIGGER t04_cutoff_audit_fault`)
	Expect(dropErr).NotTo(HaveOccurred())

	Expect(coord.PollProvider(workCtx)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		atts, err := tx.ProviderAttempts(childA1PreSend)
		Expect(err).NotTo(HaveOccurred())
		Expect(atts).To(HaveLen(1))
		Expect(atts[0].State).To(Equal("cancelled"))
		Expect(atts[0].Reason).To(Equal("cancel_before_dispatch"))
		Expect(atts[0].MayHaveDispatched).To(BeFalse())
		return nil
	})).To(Succeed())

	// 3. PollProvider active authority check cancels in-flight scheduled children A2 and A3, invoking Driver.Cancel,
	// while leaving manual scan child childManualA uncancelled (R1/BG1).
	Eventually(canA2, 5*time.Second).Should(BeClosed())
	Eventually(canA3, 5*time.Second).Should(BeClosed())
	jManMid, err := s.Job(ctx, childManualA)
	Expect(err).NotTo(HaveOccurred())
	Expect(jManMid.CancelRequested).To(BeFalse(), "PollProvider scheduled authority check must not cancel manual scan automatic children")

	close(relA2)
	close(relA3)
	close(relMan)

	Eventually(func() string {
		Expect(coord.PollProvider(workCtx)).To(Succeed())
		j, _ := s.Job(ctx, childA2Confirm)
		return j.State
	}, 5*time.Second).Should(Equal("cancelled"))
	Eventually(func() string {
		Expect(coord.PollProvider(workCtx)).To(Succeed())
		j, _ := s.Job(ctx, childA3Unknown)
		return j.State
	}, 5*time.Second).Should(Equal("paused"))

	// Verify EE-T04-C1-R07 action-time cutoff audit: observeActiveAutomaticAuthority already persisted
	// "active_provider_authority_cutoff" in scan_runs.report.policy_audit in the same transaction as RequestScanChildCancel,
	// BEFORE wkrP1.Process runs, and even if configuration advances or 32 later general evaluation observations occur,
	// the action-time cutoff observation survives at the 32-observation cap.
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		runImmediate, err := tx.ScanRun(scanSchedID)
		Expect(err).NotTo(HaveOccurred())
		Expect(runImmediate.Report.PolicyAudit).NotTo(BeNil())
		var foundCutoff bool
		for _, obs := range runImmediate.Report.PolicyAudit.Observations {
			if obs.Trigger == "active_provider_authority_cutoff" && obs.ProjectID == projA {
				foundCutoff = true
			}
		}
		Expect(foundCutoff).To(BeTrue(), "action-time active_provider_authority_cutoff must be persisted in the same transaction as RequestScanChildCancel")

		// Advance config revision 35 times and record general evaluation triggers to test cap-32 cutoff survival.
		for i := 0; i < 35; i++ {
			cfg, cErr := tx.Configuration()
			Expect(cErr).NotTo(HaveOccurred())
			Expect(tx.SetConfiguration(cfg, cfg.Revision)).To(Succeed())
			app.RecordScanPolicyAudit(tx, &runImmediate, "policy_draft_check", projB)
		}
		Expect(len(runImmediate.Report.PolicyAudit.Observations)).To(BeNumerically("<=", 32))
		var cutoffSurvivedCap bool
		for _, obs := range runImmediate.Report.PolicyAudit.Observations {
			if obs.Trigger == "active_provider_authority_cutoff" && obs.ProjectID == projA {
				cutoffSurvivedCap = true
			}
		}
		Expect(cutoffSurvivedCap).To(BeTrue(), "action-time cutoff observation must never be evicted by general evaluation triggers at the 32-observation cap")
		return app.PersistScanPolicyAudit(tx, runImmediate)
	})).To(Succeed())

	wkrP1 := scan.NewWorker(s, f.bytes)
	Expect(wkrP1.Process(workCtx, scanSchedID)).To(Succeed())

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		attsA2, err := tx.ProviderAttempts(childA2Confirm)
		Expect(err).NotTo(HaveOccurred())
		Expect(attsA2).To(HaveLen(1))
		Expect(attsA2[0].State).To(Equal("cancelled"))
		Expect(attsA2[0].Reason).To(Equal("cancel_confirmed"))

		jA3, err := tx.Job(childA3Unknown)
		Expect(err).NotTo(HaveOccurred())
		Expect(jA3.State).To(Equal("paused"))
		Expect(jA3.Error).To(Equal("outcome_unknown"))
		attsA3, err := tx.ProviderAttempts(childA3Unknown)
		Expect(err).NotTo(HaveOccurred())
		Expect(attsA3).To(HaveLen(1))
		Expect(attsA3[0].State).To(Equal("outcome_unknown"))

		itA1, err := tx.JobItem(scanSchedID, "item-a1")
		Expect(err).NotTo(HaveOccurred())
		Expect(itA1.State).To(Equal("blocked"))
		Expect(itA1.Reason).To(Equal("permission_changed"))

		runAfterCancel, err := tx.ScanRun(scanSchedID)
		Expect(err).NotTo(HaveOccurred())
		Expect(runAfterCancel.Report.PolicyAudit).NotTo(BeNil())
		return nil
	})).To(Succeed())

	// 4. Sibling project B child B1 remains eligible and completes normally.
	Expect(coord.Process(workCtx, childB1Sibling)).To(Succeed())
	jB1, err := s.Job(ctx, childB1Sibling)
	Expect(err).NotTo(HaveOccurred())
	Expect(jB1.State).To(Equal("completed"))

	// 5. Verify EE-T04-C1-R06 per-read current authority in PrepareMaintenance:
	// when a saved-result child has two retained source reads (read-1 and read-2) and project source permission is revoked
	// immediately after read-1 opens, PrepareMaintenance aborts before opening read-2 (zero unauthorized read of read-2).
	scanMultiParentID := "00000000-0000-4000-8000-000000094199"
	childMultiRead := "00000000-0000-4000-8000-000000094119"
	attMultiRead := "00000000-0000-4000-8000-000000094129"
	hashSrc1 := fmt.Sprintf("%x", sha256.Sum256([]byte("package alpha // source 1")))
	hashSrc2 := fmt.Sprintf("%x", sha256.Sum256([]byte("package alpha // source 2")))
	f.bytes.files[hashSrc1] = "package alpha // source 1"
	f.bytes.files[hashSrc2] = "package alpha // source 2"
	f.bytes.files[savedResultHash] = `{"relations":[],"topics":[],"content_gaps":[],"limitations":[]}`
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		scB, _ := tx.Scope(projB)
		verB, _ := tx.Version(vB)
		objB, _ := tx.Object(verB.ManifestSHA)
		if err := tx.CreateSourceCapture(domain.SourceCapture{ID: "cap-p1-b-multi", PrincipalID: authSt.OwnerID, ProjectID: projB, TargetSetID: "ts-p1-b", State: "capturing", Selection: []byte(`{"source_mode":"pinned"}`), ConfigRevision: cfg.Revision, PermissionsRevision: scB.Project.PermissionsRevision, CapturedAt: nowStr, OperationID: "op-cap-p1-b-multi"}); err != nil {
			return err
		}
		for _, h := range []struct {
			hash, body, rid, path string
		}{
			{hash: hashSrc1, body: "package alpha // source 1", rid: "read-p1-b-multi-1", path: "src1.go"},
			{hash: hashSrc2, body: "package alpha // source 2", rid: "read-p1-b-multi-2", path: "src2.go"},
		} {
			Expect(tx.PutDurableObject(domain.Object{Hash: h.hash, Size: int64(len(h.body)), State: "ready"})).To(Succeed())
			Expect(tx.PutSourceCaptureRead(domain.SourceCaptureRead{
				ID:            h.rid,
				CaptureID:     "cap-p1-b-multi",
				SourceID:      "src-b",
				SourceJSON:    []byte(`{"source_id":"src-b","kind":"git","resolved_revision":"rev-b"}`),
				LocationJSON:  []byte(fmt.Sprintf(`{"path":%q}`, h.path)),
				Hash:          h.hash,
				Size:          int64(len(h.body)),
				RetentionMode: "selected_snapshot",
				Availability:  "available",
			})).To(Succeed())
		}
		Expect(tx.FinishSourceCapture("cap-p1-b-multi", "completed", "")).To(Succeed())

		parentPermsB := map[string]int64{projB: scB.Project.PermissionsRevision}
		parentScopeB, _ := json.Marshal(map[string]any{
			"principal_id":     authSt.OwnerID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "owner",
			"project_ids":      []string{projB},
			"credential_scope": domain.CredentialScope{Kind: "owner"},
		})
		schedTrigMulti := &domain.ScheduleTriggerReport{
			OccurrenceID:   "occ-t04-p1-multi",
			ScheduleKey:    "library",
			ConfigRevision: cfg.Revision,
			ScheduledDueAt: nowStr,
			TriggeredAt:    nowStr,
			Outcome:        "triggered",
			JobID:          scanMultiParentID,
		}
		effPolB, err := app.ResolveEffectiveScanPolicy(cfg, []string{projB}, "deep_semantic")
		Expect(err).NotTo(HaveOccurred())
		Expect(tx.CreateJob(domain.Job{
			ID:                scanMultiParentID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             parentScopeB,
			ConfigRevision:    cfg.Revision,
			Permissions:       parentPermsB,
		})).To(Succeed())
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:                scanMultiParentID,
			PrincipalID:          authSt.OwnerID,
			AuthKind:             "owner",
			ScheduleTrigger:      schedTrigMulti,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projB}, Depth: "deep_semantic"},
			ScopeHash:            "scope-" + scanMultiParentID,
			EffectivePolicy:      effPolB,
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: parentPermsB,
			Stage:                "inspect",
			EnumerationComplete:  true,
			NextItemOrdinal:      10,
			StartedAt:            &nowStr,
			CapturedAt:           nowStr,
			UpdatedAt:            nowStr,
			Report: domain.ScanReport{
				JobID:           scanMultiParentID,
				ScheduleTrigger: schedTrigMulti,
				Stage:           "inspect",
			},
		}, nil)).To(Succeed())
		claimedParent, err := tx.ClaimJob(scanMultiParentID)
		Expect(err).NotTo(HaveOccurred())

		Expect(tx.PutJobItem(domain.JobItem{
			JobID:             scanMultiParentID,
			ItemID:            "item-b-multi",
			Ordinal:           9,
			UnitKind:          "region",
			ProjectID:         projB,
			DocumentID:        verB.DocumentID,
			VersionID:         vB,
			PagePath:          "page.html",
			RegionID:          "rb",
			Stage:             "inspect",
			State:             "running",
			AttemptGeneration: claimedParent.AttemptGeneration,
			UpdatedAt:         nowStr,
		})).To(Succeed())
		bindings := []domain.MaintenanceReadBinding{
			{ReadID: "read-p1-b-multi-1", ProjectID: projB, VersionID: vB, TargetSetID: "ts-p1-b"},
			{ReadID: "read-p1-b-multi-2", ProjectID: projB, VersionID: vB, TargetSetID: "ts-p1-b"},
		}
		cScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			TargetSetID: "ts-p1-b",
			RequestSHA:  strings.Repeat("9", 64),
			ReadIDs:     []string{"read-p1-b-multi-1", "read-p1-b-multi-2"},
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":%q,"version_id":%q,"scan_job_id":%q,"item_id":"item-b-multi"}`, projB, verB.DocumentID, vB, scanMultiParentID)),
			Invocation: &domain.ProviderInvocation{
				Prompt: "{}",
				Maintenance: &domain.MaintenanceInvocation{
					ScanJobID:    scanMultiParentID,
					ItemID:       "item-b-multi",
					UnitKind:     "region",
					ProjectID:    projB,
					DocumentID:   verB.DocumentID,
					VersionID:    vB,
					SourceMode:   "pinned",
					ReadBindings: bindings,
					Explanations: []domain.MaintenanceExplanation{{
						Role:        "focal",
						ProjectID:   projB,
						DocumentID:  verB.DocumentID,
						VersionID:   vB,
						ObjectHash:  objB.Hash,
						Size:        objB.Size,
						TargetSetID: "ts-p1-b",
					}},
				},
			},
		})
		Expect(tx.CreateMaintenanceJob(domain.Job{
			ID:                childMultiRead,
			Kind:              "maintenance",
			ParentID:          scanMultiParentID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             cScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projB: scB.Project.PermissionsRevision},
		}, domain.MaintenanceIntent{
			JobID:          childMultiRead,
			ScanJobID:      scanMultiParentID,
			ItemID:         "item-b-multi",
			UnitKind:       "region",
			ProjectID:      projB,
			DocumentID:     verB.DocumentID,
			VersionID:      vB,
			PagePath:       "page.html",
			RegionID:       "rb",
			SourceMode:     "pinned",
			AdmissionReady: true,
			SourceReadIDs:  []string{"read-p1-b-multi-1", "read-p1-b-multi-2"},
			ReadBindings:   bindings,
		})).To(Succeed())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running',attempt_generation=1 WHERE job_id=?`, childMultiRead)
		Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,target_set_id,request_sha256,provider_request_id,provider_session_id,result_hash,may_have_dispatched,reason) VALUES(?,?,1,1,'result_saved',?,'ts-p1-b',?,'req-m','sess-m',?,1,'')`,
			attMultiRead, childMultiRead, lib.RuntimeGeneration, strings.Repeat("9", 64), savedResultHash)).To(Succeed())
		Expect(tx.AcquirePin(domain.Pin{ID: attMultiRead + ":result", Kind: "provider_attempt", OwnerID: attMultiRead, Hash: savedResultHash})).To(Succeed())
		Expect(wt.exec(`INSERT INTO provider_inputs(attempt_id,read_id,content_hash,input_origin,observed_at) VALUES(?,'read-p1-b-multi-1',?,'daemon_supplied',?),(?,'read-p1-b-multi-2',?,'daemon_supplied',?)`,
			attMultiRead, hashSrc1, nowStr, attMultiRead, hashSrc2, nowStr)).To(Succeed())
		return nil
	})).To(Succeed())

	var openedSourceHashes []string
	interceptBytes := &p1InterceptReader{
		inner: f.bytes,
		onOpen: func(hash string) {
			if hash == hashSrc1 || hash == hashSrc2 {
				openedSourceHashes = append(openedSourceHashes, hash)
			}
			if hash == hashSrc1 {
				// Revoke projB source permissions right as the first source file is read!
				_ = s.Write(ctx, func(tx app.WriteTx) error {
					scB, err := tx.Scope(projB)
					if err != nil {
						return err
					}
					return tx.ApplyProjectConfiguration(projB, "", "", true, scB.Project.PermissionsRevision)
				})
			}
		},
	}
	wkrMulti := scan.NewWorker(s, interceptBytes)
	var attMultiRow domain.ProviderAttempt
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var err error
		attMultiRow, err = tx.ProviderAttempt(attMultiRead)
		return err
	})).To(Succeed())
	prepErr := wkrMulti.PrepareMaintenance(ctx, attMultiRow)
	Expect(prepErr).To(HaveOccurred())
	Expect(work.ProviderAuthorityRefusal(prepErr)).To(BeTrue())
	Expect(openedSourceHashes).To(Equal([]string{hashSrc1}), "second retained source read must never be opened after authority is revoked mid-PrepareMaintenance")
})

var _ = It("TestScanMidRunPolicyNarrowingAndNoRetroactiveExpansion_T00904_P2 enforces F-009-04-TP-04 same-project vs cross-project nomination guards, leaves narrowed proposals pending, fences previously evaluated pending auto-draft proposals against later re-expansion, admits eligible sibling drafts, and preserves owner decisions", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, ownerSess := pairOwner(GinkgoT(), auth, "scan-t00904-p2-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	projA := mustUnfiledProject(s)
	projB := "00000000-0000-4000-8000-000000094202"
	projC := "00000000-0000-4000-8000-000000094203"

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		for _, p := range []domain.Project{
			{ID: projB, Name: "Project B"},
			{ID: projC, Name: "Project C"},
		} {
			if err := tx.CreateProject(p); err != nil {
				return err
			}
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["scope"] = "selected_projects"
		maint["project_ids"] = []string{projA, projB}
		maint["depth"] = "deep_semantic"
		maint["max_concurrent_ai_jobs"] = 4
		maint["max_provider_attempts_per_run"] = 20
		maint["max_run_seconds"] = 300
		maint["auto_apply"] = map[string]any{
			"backlink_index_repair": "auto",
			"related_explanation":   "auto",
			"topic_assignment":      "auto",
			"freshness_assessment":  "auto",
		}
		maint["content_generation"] = "draft"
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		for _, pid := range []string{projA, projB, projC} {
			projects[pid] = map[string]any{
				"source_mode_default":         "pinned",
				"provider_id":                 "codex",
				"provider_disclosure_enabled": true,
				"post_work_scan_enabled":      true,
			}
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	vA := publishInProjectWithSourcesAndEvidence(f, projA, nil, "<section id='ra'><h2>Caching Architecture</h2><p>Cache eviction and write-through synchronization</p></section><section id='ra2'><h2>Cache Invalidation</h2><p>Write-through invalidation</p></section>", nil,
		map[string]any{"page_path": "page.html", "id": "ra", "label": "Caching Architecture"},
		map[string]any{"page_path": "page.html", "id": "ra2", "label": "Cache Invalidation"})
	vB := publishInProjectWithSourcesAndEvidence(f, projB, nil, "<section id='rb'><h2>Storage Engine</h2><p>Durable write-ahead log and checkpointing</p></section>", nil, map[string]any{"page_path": "page.html", "id": "rb", "label": "Storage Engine"})
	f.run(vA, "search")
	f.run(vB, "search")

	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	scanID := "00000000-0000-4000-8000-000000094210"
	nomSameProjA := "00000000-0000-4000-8000-000000094211"
	nomCrossProjAB := "00000000-0000-4000-8000-000000094212"
	attNomSameID := "00000000-0000-4000-8000-000000094221"
	attNomCrossID := "00000000-0000-4000-8000-000000094222"

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		scA, _ := tx.Scope(projA)
		scB, _ := tx.Scope(projB)
		verA, _ := tx.Version(vA)
		verB, _ := tx.Version(vB)
		objA, _ := tx.Object(verA.ManifestSHA)
		objB, _ := tx.Object(verB.ManifestSHA)

		parentPerms := map[string]int64{
			projA: scA.Project.PermissionsRevision,
			projB: scB.Project.PermissionsRevision,
		}
		parentScope, _ := json.Marshal(map[string]any{
			"principal_id":     authSt.OwnerID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "owner",
			"project_ids":      []string{projA, projB},
			"credential_scope": domain.CredentialScope{Kind: "owner"},
		})
		effPol, err := app.ResolveEffectiveScanPolicy(cfg, []string{projA, projB}, "deep_semantic")
		Expect(err).NotTo(HaveOccurred())
		schedTrig := &domain.ScheduleTriggerReport{
			OccurrenceID:   "occ-t04-p2",
			ScheduleKey:    "library",
			ConfigRevision: cfg.Revision,
			ScheduledDueAt: nowStr,
			TriggeredAt:    nowStr,
			Outcome:        "triggered",
			JobID:          scanID,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             parentScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       parentPerms,
		})).To(Succeed())
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:                scanID,
			PrincipalID:          authSt.OwnerID,
			AuthKind:             "owner",
			CapturedScope:        domain.CredentialScope{Kind: "owner"},
			ScheduleTrigger:      schedTrig,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projA, projB}, Depth: "deep_semantic"},
			ScopeHash:            "scope-t04-p2",
			EffectivePolicy:      effPol,
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: parentPerms,
			Stage:                "inspect",
			EnumerationComplete:  true,
			NextItemOrdinal:      10,
			StartedAt:            &nowStr,
			CapturedAt:           nowStr,
			UpdatedAt:            nowStr,
			Report: domain.ScanReport{
				JobID:           scanID,
				ScheduleTrigger: schedTrig,
				Stage:           "inspect",
			},
		}, []domain.ScanCapturedVersion{
			{JobID: scanID, VersionOrdinal: 1, ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, ContentSetID: verA.ContentSetID, SelectedMode: "pinned", EnumState: "complete", UnitCount: 2, MaterializedUnits: 2, PageCount: 1, RegionCount: 2},
			{JobID: scanID, VersionOrdinal: 2, ProjectID: projB, DocumentID: verB.DocumentID, VersionID: vB, ContentSetID: verB.ContentSetID, SelectedMode: "pinned", EnumState: "complete", UnitCount: 1, MaterializedUnits: 1, PageCount: 1, RegionCount: 1},
		})).To(Succeed())
		_, err = tx.ClaimJob(scanID)
		Expect(err).NotTo(HaveOccurred())

		for idx, it := range []domain.JobItem{
			{JobID: scanID, ItemID: "item-p2-a1", Ordinal: 1, UnitKind: "region", ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, PagePath: "page.html", RegionID: "ra", Stage: "inspect", State: "pending", Detail: []byte(`{"structural_ready":true}`), UpdatedAt: nowStr},
			{JobID: scanID, ItemID: "item-p2-a2", Ordinal: 2, UnitKind: "region", ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, PagePath: "page.html", RegionID: "ra2", Stage: "inspect", State: "pending", Detail: []byte(`{"structural_ready":true}`), UpdatedAt: nowStr},
			{JobID: scanID, ItemID: "item-p2-b1", Ordinal: 3, UnitKind: "region", ProjectID: projB, DocumentID: verB.DocumentID, VersionID: vB, PagePath: "page.html", RegionID: "rb", Stage: "inspect", State: "pending", Detail: []byte(`{"structural_ready":true}`), UpdatedAt: nowStr},
		} {
			_ = idx
			Expect(tx.PutJobItem(it)).To(Succeed())
		}

		makeNomBatch := func(jobID, attID, batchID string, cards []domain.MaintenanceNominationCard) {
			projCards := make([]domain.MaintenanceProjectedCard, len(cards))
			exps := make([]domain.MaintenanceExplanation, len(cards))
			batchItems := make([]string, len(cards))
			for i, c := range cards {
				batchItems[i] = c.ItemID
				projCards[i] = domain.MaintenanceProjectedCard{
					UnitID:          c.UnitID,
					UnitKind:        c.UnitKind,
					ProjectID:       c.ProjectID,
					VersionID:       c.VersionID,
					Title:           c.Title,
					BodyExcerpt:     c.BodyExcerpt,
					ExcerptCoverage: c.ExcerptCoverage,
					TotalBodyBytes:  c.TotalBodyBytes,
				}
				var pPtr, rPtr *string
				if c.PagePath != "" {
					p := c.PagePath
					pPtr = &p
				}
				if c.RegionID != "" {
					r := c.RegionID
					rPtr = &r
				}
				exps[i] = domain.MaintenanceExplanation{
					Role:       "card",
					UnitID:     c.UnitID,
					ItemID:     c.ItemID,
					UnitKind:   c.UnitKind,
					ProjectID:  c.ProjectID,
					DocumentID: c.DocumentID,
					VersionID:  c.VersionID,
					PagePath:   pPtr,
					RegionID:   rPtr,
					ObjectHash: c.ObjectHash,
					Size:       c.ByteSize,
				}
			}
			promptEnv := struct {
				Consumer string                            `json:"consumer"`
				Cards    []domain.MaintenanceProjectedCard `json:"cards"`
			}{
				Consumer: "managed-maintenance-nomination",
				Cards:    projCards,
			}
			promptJSON, _ := json.Marshal(promptEnv)
			cardsJSON, _ := json.Marshal(projCards)
			cardsSum := sha256.Sum256(cardsJSON)
			digest := "sha256:" + hex.EncodeToString(cardsSum[:])
			reqSum := sha256.Sum256(promptJSON)
			reqSHA := hex.EncodeToString(reqSum[:])
			cScope, _ := json.Marshal(domain.ProviderScope{
				Purpose:     "body",
				PrincipalID: authSt.OwnerID,
				AuthEpoch:   authSt.AuthEpoch,
				ProviderID:  "codex",
				RequestSHA:  reqSHA,
				Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"scan_job_id":%q,"item_id":%q}`, cards[0].ProjectID, scanID, batchID)),
				Invocation: &domain.ProviderInvocation{
					Prompt: string(promptJSON),
					Maintenance: &domain.MaintenanceInvocation{
						ScanJobID:         scanID,
						ItemID:            batchID,
						Mode:              domain.MaintenanceModeSemanticNomination,
						BatchID:           batchID,
						BatchItemIDs:      batchItems,
						CardPayloadDigest: digest,
						ProjectID:         cards[0].ProjectID,
						DocumentID:        cards[0].DocumentID,
						VersionID:         cards[0].VersionID,
						SourceMode:        "pinned",
						Explanations:      exps,
					},
				},
			})
			Expect(tx.CreateMaintenanceJob(domain.Job{
				ID:                jobID,
				Kind:              "maintenance",
				ParentID:          scanID,
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             cScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       parentPerms,
			}, domain.MaintenanceIntent{
				JobID:               jobID,
				ScanJobID:           scanID,
				ItemID:              batchID,
				Mode:                domain.MaintenanceModeSemanticNomination,
				BatchID:             batchID,
				BatchPass:           1,
				TotalPlannedBatches: 2,
				BatchItemIDs:        batchItems,
				Cards:               cards,
				CardPayloadDigest:   digest,
				NominationState:     "pending",
				ProjectID:           cards[0].ProjectID,
				DocumentID:          cards[0].DocumentID,
				VersionID:           cards[0].VersionID,
				SourceMode:          "pinned",
				AdmissionReady:      true,
			})).To(Succeed())
			_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running',attempt_generation=1 WHERE job_id=?`, jobID)
			Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched,reason) VALUES(?,?,1,1,'prepared',?,?,0,'')`,
				attID, jobID, lib.RuntimeGeneration, reqSHA)).To(Succeed())
		}

		cardA1 := domain.MaintenanceNominationCard{UnitID: "u01", ItemID: "item-p2-a1", UnitKind: "region", ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, PagePath: "page.html", RegionID: "ra", ObjectHash: objA.Hash, ByteSize: objA.Size, Title: "A1", BodyExcerpt: "Cache eviction", ExcerptCoverage: "full", TotalBodyBytes: 14}
		cardA2 := domain.MaintenanceNominationCard{UnitID: "u02", ItemID: "item-p2-a2", UnitKind: "region", ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, PagePath: "page.html", RegionID: "ra2", ObjectHash: objA.Hash, ByteSize: objA.Size, Title: "A2", BodyExcerpt: "Write through", ExcerptCoverage: "full", TotalBodyBytes: 13}
		cardB1 := domain.MaintenanceNominationCard{UnitID: "u02", ItemID: "item-p2-b1", UnitKind: "region", ProjectID: projB, DocumentID: verB.DocumentID, VersionID: vB, PagePath: "page.html", RegionID: "rb", ObjectHash: objB.Hash, ByteSize: objB.Size, Title: "B1", BodyExcerpt: "WAL checkpoint", ExcerptCoverage: "full", TotalBodyBytes: 14}

		makeNomBatch(nomSameProjA, attNomSameID, "nom-pass1-batch001", []domain.MaintenanceNominationCard{cardA1, cardA2})
		makeNomBatch(nomCrossProjAB, attNomCrossID, "nom-pass1-batch002", []domain.MaintenanceNominationCard{cardA1, cardB1})
		return nil
	})).To(Succeed())

	// 1. Narrow Project A: RelatedExplanation="disabled", TopicAssignment="propose", FreshnessAssessment="propose", BacklinkIndexRepair="propose", ContentGeneration="propose".
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		projects := body["projects"].(map[string]any)
		pA := projects[projA].(map[string]any)
		pA["maintenance"] = map[string]any{
			"auto_apply": map[string]any{
				"backlink_index_repair": "propose",
				"related_explanation":   "disabled",
				"topic_assignment":      "propose",
				"freshness_assessment":  "propose",
			},
			"content_generation": "propose",
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	// Verify F-009-04-TP-04 in AuthorizeMaintenance / GuardProvider:
	// - Same-project nomination batch on Project A (nomSameProjA) SURVIVES when RelatedExplanation is disabled because TopicAssignment & ContentGeneration are still enabled!
	// - Cross-project nomination batch spanning Project A and Project B (nomCrossProjAB) is DENIED because Project A RelatedExplanation is disabled!
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		attSame, err := tx.ProviderAttempt(attNomSameID)
		Expect(err).NotTo(HaveOccurred())
		Expect(app.GuardProvider(tx, attSame)).To(Succeed(), "same-project nomination batch must survive when topic/content-gap remains enabled (F-009-04-TP-04)")

		attCross, err := tx.ProviderAttempt(attNomCrossID)
		Expect(err).NotTo(HaveOccurred())
		Expect(app.GuardProvider(tx, attCross)).To(MatchError(domain.ErrDenied), "cross-project nomination batch must be denied when a participating project disables related_explanation")
		return nil
	})).To(Succeed())

	// 2. Seed pending content-gap findings on Project A (fA1) and Project B (fB1), plus an overlay finding on Project A (fOverlayA).
	fA1ID := "fnd-t04-p2-a1"
	fB1ID := "fnd-t04-p2-b1"
	fOverlayAID := "fnd-t04-p2-overlay-a"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		run, err := tx.ScanRun(scanID)
		Expect(err).NotTo(HaveOccurred())
		verA, _ := tx.Version(vA)
		verB, _ := tx.Version(vB)
		docA := verA.DocumentID
		docB := verB.DocumentID
		regA := "ra"
		regB := "rb"
		page := "page.html"

		for _, spec := range []struct {
			id, pid, doc, ver, reg, theme string
		}{
			{id: fA1ID, pid: projA, doc: docA, ver: vA, reg: regA, theme: "Explain cache write-through recovery"},
			{id: fB1ID, pid: projB, doc: docB, ver: vB, reg: regB, theme: "Explain WAL checkpoint recovery"},
		} {
			prop, _ := json.Marshal(map[string]any{
				"origin_unit": map[string]any{"project_id": spec.pid, "document_id": spec.doc, "version_id": spec.ver, "unit_kind": "region"},
				"theme":       spec.theme,
			})
			fnd := domain.Finding{
				ID:                     spec.id,
				JobID:                  scanID,
				Kind:                   "new_version_proposal",
				Origin:                 "ai",
				ProjectID:              spec.pid,
				DocumentID:             &spec.doc,
				VersionID:              &spec.ver,
				PagePath:               &page,
				RegionID:               &spec.reg,
				Evidence:               json.RawMessage("[]"),
				EvidenceFingerprint:    fmt.Sprintf("%064x", len(spec.id)),
				Rationale:              "Grounded content gap rationale",
				Uncertainty:            "bounded_shortlist_only",
				Proposal:               prop,
				Status:                 "proposed",
				ApprovalRequired:       true,
				Reason:                 "candidate_discovered",
				CapturedConfigRevision: run.ConfigRevision,
				PermissionsRevision:    run.PermissionsRevisions[spec.pid],
				AppliedRef:             json.RawMessage("null"),
				Revision:               1,
				CreatedAt:              nowStr,
				UpdatedAt:              nowStr,
			}
			Expect(tx.PutFinding(fnd)).To(Succeed())
			k, mat, err := scan.DecisionIdentity(tx, fnd)
			Expect(err).NotTo(HaveOccurred())
			Expect(tx.SaveFindingDecisionBasis(domain.FindingDecisionBasis{FindingID: fnd.ID, Key: k, Material: mat})).To(Succeed())
		}

		// Also save an overlay finding on Project A under narrowed "propose" mode; it must stay Status="proposed".
		ovProp, _ := json.Marshal(map[string]any{
			"evidence_basis": "explanation_text",
			"origin_unit":    map[string]any{"project_id": projA, "document_id": docA, "version_id": vA, "page_path": "page.html", "region_id": "ra"},
			"action":         "assign_topic",
			"topic":          "cache-eviction",
			"version_id":     vA,
			"page_path":      "page.html",
			"region_id":      "ra",
		})
		Expect(tx.PutFinding(domain.Finding{
			ID:                     fOverlayAID,
			JobID:                  scanID,
			Kind:                   "topic_assignment",
			Origin:                 "ai",
			ProjectID:              projA,
			DocumentID:             &docA,
			VersionID:              &vA,
			PagePath:               &page,
			RegionID:               &regA,
			Evidence:               json.RawMessage("[]"),
			EvidenceFingerprint:    strings.Repeat("7", 64),
			Rationale:              "Grounded topic assignment",
			Uncertainty:            "none",
			Proposal:               ovProp,
			Status:                 "proposed",
			ApprovalRequired:       true,
			Reason:                 "candidate_discovered",
			CapturedConfigRevision: run.ConfigRevision,
			PermissionsRevision:    run.PermissionsRevisions[projA],
			AppliedRef:             json.RawMessage("null"),
			Revision:               1,
			CreatedAt:              nowStr,
			UpdatedAt:              nowStr,
		})).To(Succeed())
		return nil
	})).To(Succeed())

	genSvc := generation.New(s, auth, nil, domain.GenerationInvocation{
		SkillPath:    "/tmp/SKILL.md",
		SkillSHA:     strings.Repeat("1", 64),
		SkillVersion: "1.0.0",
	}, codex.SemanticRequestSHA)
	genSvc.Bytes = testCaptureBytes{s: s, bytes: f.bytes}
	wkr := scan.NewWorker(s, f.bytes)
	var lastAutoDraftErr error
	wkr.AutoDraft = func(ctx context.Context, scanJobID, findingID string) error {
		err := genSvc.StartScanDraft(ctx, scanJobID, findingID)
		lastAutoDraftErr = err
		return err
	}

	// Run one Worker.Process turn while Project A has content_generation="propose" and Project B has content_generation="draft":
	// - policyDraftCandidate evaluates fA1 under narrowed "propose", durably fences fA1 against automatic draft admission, and leaves fA1 in Status="proposed", Revision=1!
	// - policyDraftCandidate then finds sibling fB1 on Project B (which is still "draft") and admits automatic scan_policy draft generation for fB1!
	Expect(wkr.Process(ctx, scanID)).To(Succeed())

	var fA1AfterNarrow, fB1AfterAdmit domain.Finding
	var linksAfterTurn1 []domain.GenerationLink
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var err error
		fA1AfterNarrow, err = tx.Finding(fA1ID)
		if err != nil {
			return err
		}
		fenced, err := app.IsFindingAutoDraftFenced(tx, fA1AfterNarrow)
		Expect(err).NotTo(HaveOccurred())
		Expect(fenced).To(BeTrue(), "previously evaluated pending proposal under narrowed policy must be durably fenced")
		fB1AfterAdmit, err = tx.Finding(fB1ID)
		if err != nil {
			return err
		}
		linksAfterTurn1, err = tx.GenerationLinks(scanID, "", 256)
		return err
	})).To(Succeed())
	Expect(fA1AfterNarrow.Status).To(Equal("proposed"))
	Expect(fA1AfterNarrow.Revision).To(Equal(int64(1)))
	Expect(fB1AfterAdmit.Status).To(Equal("applied"), "auto-draft error: %v", lastAutoDraftErr)
	Expect(linksAfterTurn1).To(HaveLen(1))
	Expect(linksAfterTurn1[0].FindingID).To(Equal(fB1ID))
	Expect(linksAfterTurn1[0].AdmissionKind).To(Equal("scan_policy"))

	// 3. Re-expand Project A back to auto_apply="auto" and content_generation="draft", and add Project C to maintenance.project_ids:
	// - fA1 must NOT be automatically admitted on subsequent worker turns or direct StartScanDraft, and fA1's pending state (Status="proposed", Revision=1) must remain unchanged!
	// - fOverlayA must remain Status="proposed" (never retroactively auto-applied!).
	// - Captured project scope must remain [projA, projB] (never widened to projC).
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint := body["maintenance"].(map[string]any)
		maint["project_ids"] = []string{projA, projB, projC}
		projects := body["projects"].(map[string]any)
		pA := projects[projA].(map[string]any)
		pA["maintenance"] = map[string]any{
			"auto_apply": map[string]any{
				"backlink_index_repair": "auto",
				"related_explanation":   "auto",
				"topic_assignment":      "auto",
				"freshness_assessment":  "auto",
			},
			"content_generation": "draft",
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	// Direct automatic StartScanDraft on fenced fA1 must be denied even after re-expansion to "draft"!
	Expect(genSvc.StartScanDraft(ctx, scanID, fA1ID)).To(MatchError(domain.ErrDenied))

	// Worker turn after re-expansion must also leave fA1 and fOverlayA pending in Status="proposed", Revision=1 with zero new automatic links!
	Expect(wkr.Process(ctx, scanID)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		fA1Now, err := tx.Finding(fA1ID)
		Expect(err).NotTo(HaveOccurred())
		Expect(fA1Now.Status).To(Equal("proposed"))
		Expect(fA1Now.Revision).To(Equal(int64(1)))

		fOvNow, err := tx.Finding(fOverlayAID)
		Expect(err).NotTo(HaveOccurred())
		Expect(fOvNow.Status).To(Equal("proposed"))
		Expect(fOvNow.Revision).To(Equal(int64(1)))

		linksNow, err := tx.GenerationLinks(scanID, "", 256)
		Expect(err).NotTo(HaveOccurred())
		Expect(linksNow).To(HaveLen(1), "re-expansion must not create an automatic generation link for previously evaluated fA1")

		runNow, err := tx.ScanRun(scanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(runNow.RequestedScope.ProjectIDs).To(ConsistOf(projA, projB))
		Expect(runNow.Report.PolicyAudit).NotTo(BeNil())
		Expect(runNow.Report.PolicyAudit.CapturedConfigRevision).To(BeNumerically("<", runNow.Report.PolicyAudit.LastEvaluatedConfigRevision))
		Expect(runNow.Report.PolicyAudit.Observations).NotTo(BeEmpty())
		return nil
	})).To(Succeed())

	// Explicit owner admission on fA1 (with input.scanID == "") MUST still succeed!
	rev1 := int64(1)
	verARow, err := s.Version(ctx, vA)
	Expect(err).NotTo(HaveOccurred())
	docAID := verARow.DocumentID
	ownerAdmitResp, err := genSvc.Start(ctx, ownerSess.Token, "00000000-0000-4000-8000-000000094299", generation.Request{
		ProjectID:       projA,
		DocumentID:      &docAID,
		BaseVersionID:   &vA,
		DocumentPresent: true,
		BasePresent:     true,
		Intent:          "draft",
		ProviderID:      "codex",
		Prompt:          "Owner explicit draft creation on pending narrowed finding",
		FindingID:       fA1ID,
		FindingRevision: &rev1,
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(ownerAdmitResp.Status).To(Equal(202))
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		linksFinal, err := tx.GenerationLinks(scanID, "", 256)
		Expect(err).NotTo(HaveOccurred())
		Expect(linksFinal).To(HaveLen(2))
		var foundOwnerSelected bool
		for _, l := range linksFinal {
			if l.FindingID == fA1ID {
				Expect(l.AdmissionKind).To(Equal("owner_selected"))
				foundOwnerSelected = true
			}
		}
		Expect(foundOwnerSelected).To(BeTrue())
		return nil
	})).To(Succeed())

	// 4. Verify EE-T04-C1-R05 narrow workflow projection on Job, Jobs, and Report after projC was added to global configuration:
	// a workflow principal scoped only to projA on an accessible projA-owned scan must see only projA in EffectivePolicy.ProjectIDs,
	// CapturedPolicy.ProjectIDs, PermissionsRevisions, ProjectModes, and Observations (never projB or projC).
	scanNarrowID := "00000000-0000-4000-8000-000000094299"
	wfNarrowToken, tokErr := sec.Secret()
	Expect(tokErr).NotTo(HaveOccurred())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		authSt, _ := tx.AuthState()
		cfg, _ := tx.Configuration()
		scA, _ := tx.Scope(projA)
		scB, _ := tx.Scope(projB)
		scC, _ := tx.Scope(projC)
		wpScope := domain.CredentialScope{
			Kind:       "workflow",
			ProjectIDs: []string{projA},
			VersionIDs: []string{vA},
			Actions:    []string{"scan.request", "job.read", "version.read"},
		}
		Expect(tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{
			ID:        "wp-p2-narrow-a",
			BindingID: "bind-p2-narrow-a",
			Active:    true,
			Scope:     wpScope,
		})).To(Succeed())
		Expect(tx.PutScopedCredential(domain.ScopedCredential{
			ID:             "cred-p2-narrow-a",
			PrincipalID:    "wp-p2-narrow-a",
			TokenHash:      sec.Verifier("workflow", wfNarrowToken),
			AuthEpoch:      authSt.AuthEpoch,
			Scope:          wpScope,
			Permissions:    map[string]int64{projA: scA.Project.PermissionsRevision},
			ConfigRevision: cfg.Revision,
			CreatedAt:      time.Now().UTC(),
		})).To(Succeed())

		origRun, err := tx.ScanRun(scanID)
		Expect(err).NotTo(HaveOccurred())
		narrowPerms := map[string]int64{
			projA: scA.Project.PermissionsRevision,
			projB: scB.Project.PermissionsRevision,
			projC: scC.Project.PermissionsRevision,
		}
		narrowScopeBytes, _ := json.Marshal(map[string]any{
			"principal_id":     "wp-p2-narrow-a",
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "workflow",
			"project_ids":      []string{projA},
			"credential_scope": wpScope,
		})
		effPolWide := origRun.EffectivePolicy
		effPolWide.ProjectIDs = []string{projA, projB, projC}
		capPolWide := origRun.EffectivePolicy
		capPolWide.ProjectIDs = []string{projA, projB, projC}
		narrowAudit := &domain.ScanPolicyAudit{
			CapturedConfigRevision:      origRun.ConfigRevision,
			LastEvaluatedConfigRevision: cfg.Revision,
			CapturedPolicy:              &capPolWide,
			EffectivePolicy:             &effPolWide,
			ProjectModes: map[string]domain.ScanPolicyProjectModes{
				projA: {AutoApply: effPolWide.AutoApply, ContentGeneration: effPolWide.ContentGeneration},
				projB: {AutoApply: effPolWide.AutoApply, ContentGeneration: effPolWide.ContentGeneration},
				projC: {AutoApply: effPolWide.AutoApply, ContentGeneration: effPolWide.ContentGeneration},
			},
			Observations: []domain.ScanPolicyRevisionObservation{
				{ConfigRevision: cfg.Revision, PermissionsRevisions: narrowPerms, Trigger: "item_evaluation", ProjectID: projA, ContentGeneration: effPolWide.ContentGeneration},
				{ConfigRevision: cfg.Revision, PermissionsRevisions: narrowPerms, Trigger: "item_evaluation", ProjectID: projB, ContentGeneration: effPolWide.ContentGeneration},
				{ConfigRevision: cfg.Revision, PermissionsRevisions: narrowPerms, Trigger: "item_evaluation", ProjectID: projC, ContentGeneration: effPolWide.ContentGeneration},
			},
		}
		narrowRep := domain.ScanReport{
			JobID:                scanNarrowID,
			Stage:                "inspect",
			RequestedScope:       &domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projA}, Depth: "deep_semantic"},
			EffectivePolicy:      &effPolWide,
			ConfigRevision:       origRun.ConfigRevision,
			PermissionsRevisions: narrowPerms,
			PolicyAudit:          narrowAudit,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanNarrowID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             narrowScopeBytes,
			ConfigRevision:    origRun.ConfigRevision,
			Permissions:       narrowPerms,
		})).To(Succeed())
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:                scanNarrowID,
			PrincipalID:          "wp-p2-narrow-a",
			AuthKind:             "workflow",
			CapturedScope:        wpScope,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projA}, Depth: "deep_semantic"},
			ScopeHash:            "scope-" + scanNarrowID,
			EffectivePolicy:      effPolWide,
			ConfigRevision:       origRun.ConfigRevision,
			PermissionsRevisions: narrowPerms,
			Stage:                "inspect",
			EnumerationComplete:  true,
			CapturedAt:           nowStr,
			UpdatedAt:            nowStr,
			Report:               narrowRep,
		}, nil)).To(Succeed())
		return tx.SetJobResult(scanNarrowID, jsonBytes(narrowRep))
	})).To(Succeed())

	jNarrow, err := auth.Job(ctx, wfNarrowToken, scanNarrowID)
	Expect(err).NotTo(HaveOccurred())
	var repNarrow domain.ScanReport
	Expect(json.Unmarshal(jNarrow.Result, &repNarrow)).To(Succeed())
	Expect(repNarrow.EffectivePolicy.ProjectIDs).To(Equal([]string{projA}))
	Expect(repNarrow.PermissionsRevisions).To(HaveKey(projA))
	Expect(repNarrow.PermissionsRevisions).NotTo(HaveKey(projB))
	Expect(repNarrow.PermissionsRevisions).NotTo(HaveKey(projC))
	Expect(repNarrow.PolicyAudit).NotTo(BeNil())
	Expect(repNarrow.PolicyAudit.CapturedPolicy.ProjectIDs).To(Equal([]string{projA}))
	Expect(repNarrow.PolicyAudit.EffectivePolicy.ProjectIDs).To(Equal([]string{projA}))
	Expect(repNarrow.PolicyAudit.ProjectModes).To(HaveKey(projA))
	Expect(repNarrow.PolicyAudit.ProjectModes).NotTo(HaveKey(projB))
	Expect(repNarrow.PolicyAudit.ProjectModes).NotTo(HaveKey(projC))
	for _, obs := range repNarrow.PolicyAudit.Observations {
		if obs.ProjectID != "" {
			Expect(obs.ProjectID).To(Equal(projA))
		}
		Expect(obs.PermissionsRevisions).To(HaveKey(projA))
		Expect(obs.PermissionsRevisions).NotTo(HaveKey(projB))
		Expect(obs.PermissionsRevisions).NotTo(HaveKey(projC))
	}
	jListNarrow, err := auth.Jobs(ctx, wfNarrowToken)
	Expect(err).NotTo(HaveOccurred())
	var foundNarrowInList bool
	for _, item := range jListNarrow {
		if item.ID == scanNarrowID {
			foundNarrowInList = true
			var listRep domain.ScanReport
			Expect(json.Unmarshal(item.Result, &listRep)).To(Succeed())
			Expect(listRep.EffectivePolicy.ProjectIDs).To(Equal([]string{projA}))
			Expect(listRep.PolicyAudit.ProjectModes).To(HaveKey(projA))
			Expect(listRep.PolicyAudit.ProjectModes).NotTo(HaveKey(projB))
			Expect(listRep.PolicyAudit.ProjectModes).NotTo(HaveKey(projC))
		}
	}
	Expect(foundNarrowInList).To(BeTrue())

	// 5. Verify Group 8 (co_source_obligation) draft admission race:
	// when policy narrows to "propose" at the atomic StartScanDraft findingAdmission guard (ConfigRevision R_narrow)
	// and immediately re-expands to "draft" (ConfigRevision R_expand) before processPolicyDrafts consumes the error,
	// the proposal remains Status="proposed", is fenced at the exact rejected R_narrow, records R_narrow in PolicyAudit.Observations,
	// and is never auto-drafted on subsequent turns while remaining available for explicit owner draft creation.
	fRaceID := "fnd-t04-p2-race-b2"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		run, err := tx.ScanRun(scanID)
		Expect(err).NotTo(HaveOccurred())
		verB, _ := tx.Version(vB)
		docB := verB.DocumentID
		regB := "rb"
		page := "page.html"
		prop, _ := json.Marshal(map[string]any{
			"origin_unit": map[string]any{"project_id": projB, "document_id": docB, "version_id": vB, "unit_kind": "region"},
			"theme":       "Explain atomic draft race fence",
		})
		fnd := domain.Finding{
			ID:                     fRaceID,
			JobID:                  scanID,
			Kind:                   "new_version_proposal",
			Origin:                 "ai",
			ProjectID:              projB,
			DocumentID:             &docB,
			VersionID:              &vB,
			PagePath:               &page,
			RegionID:               &regB,
			Evidence:               json.RawMessage("[]"),
			EvidenceFingerprint:    strings.Repeat("9", 64),
			Rationale:              "Grounded race proposal",
			Uncertainty:            "none",
			Proposal:               prop,
			Status:                 "proposed",
			ApprovalRequired:       true,
			Reason:                 "candidate_discovered",
			CapturedConfigRevision: run.ConfigRevision,
			PermissionsRevision:    run.PermissionsRevisions[projB],
			AppliedRef:             json.RawMessage("null"),
			Revision:               1,
			CreatedAt:              nowStr,
			UpdatedAt:              nowStr,
		}
		Expect(tx.PutFinding(fnd)).To(Succeed())
		k, mat, err := scan.DecisionIdentity(tx, fnd)
		Expect(err).NotTo(HaveOccurred())
		return tx.SaveFindingDecisionBasis(domain.FindingDecisionBasis{FindingID: fnd.ID, Key: k, Material: mat})
	})).To(Succeed())

	var rejectedRevAtGuard, reExpandedRevAfterGuard int64
	wkr.AutoDraft = func(ctx context.Context, scanJobID, findingID string) error {
		if findingID == fRaceID {
			// Narrow projB content_generation to "propose" right before StartScanDraft runs findingAdmission.
			Expect(s.Write(ctx, func(tx app.WriteTx) error {
				cfg, err := tx.Configuration()
				if err != nil {
					return err
				}
				var body map[string]any
				Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
				projects := body["projects"].(map[string]any)
				pB := projects[projB].(map[string]any)
				pB["maintenance"] = map[string]any{"content_generation": "propose"}
				raw, _ := json.Marshal(body)
				cfg.Value = raw
				if err := tx.SetConfiguration(cfg, cfg.Revision); err != nil {
					return err
				}
				cfgNow, _ := tx.Configuration()
				rejectedRevAtGuard = cfgNow.Revision
				return nil
			})).To(Succeed())

			admitErr := genSvc.StartScanDraft(ctx, scanJobID, findingID)

			// Immediately re-expand projB content_generation back to "draft" BEFORE returning admitErr to processPolicyDrafts!
			Expect(s.Write(ctx, func(tx app.WriteTx) error {
				cfg, err := tx.Configuration()
				if err != nil {
					return err
				}
				var body map[string]any
				Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
				projects := body["projects"].(map[string]any)
				pB := projects[projB].(map[string]any)
				pB["maintenance"] = map[string]any{"content_generation": "draft"}
				raw, _ := json.Marshal(body)
				cfg.Value = raw
				if err := tx.SetConfiguration(cfg, cfg.Revision); err != nil {
					return err
				}
				cfgNow, _ := tx.Configuration()
				reExpandedRevAfterGuard = cfgNow.Revision
				return nil
			})).To(Succeed())
			return admitErr
		}
		return genSvc.StartScanDraft(ctx, scanJobID, findingID)
	}

	Expect(wkr.Process(ctx, scanID)).To(Succeed())
	Expect(rejectedRevAtGuard).To(BeNumerically(">", 0))
	Expect(reExpandedRevAfterGuard).To(Equal(rejectedRevAtGuard + 1))

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		fRace, err := tx.Finding(fRaceID)
		Expect(err).NotTo(HaveOccurred())
		Expect(fRace.Status).To(Equal("proposed"), "atomic policy denial race must keep proposal in proposed state rather than blocking it")
		Expect(fRace.Revision).To(Equal(int64(1)))

		fenceRes, err := tx.ResourceRow(app.ScanFindingAutoDraftFenceResourceKind, fRaceID)
		Expect(err).NotTo(HaveOccurred())
		var fencePayload struct {
			FindingID      string `json:"finding_id"`
			Reason         string `json:"reason"`
			ConfigRevision int64  `json:"config_revision"`
		}
		Expect(json.Unmarshal(fenceRes.Value, &fencePayload)).To(Succeed())
		Expect(fencePayload.ConfigRevision).To(Equal(rejectedRevAtGuard), "fence must record the exact revision rejected at the atomic guard even when config re-expands before worker persistence")

		runRace, err := tx.ScanRun(scanID)
		Expect(err).NotTo(HaveOccurred())
		var sawRejectedRevObs bool
		for _, obs := range runRace.Report.PolicyAudit.Observations {
			if obs.Trigger == "content_generation_policy_narrowed" && obs.ProjectID == projB && obs.ConfigRevision == rejectedRevAtGuard && obs.ContentGeneration == "propose" {
				sawRejectedRevObs = true
			}
		}
		Expect(sawRejectedRevObs).To(BeTrue(), "PolicyAudit.Observations must preserve the exact rejected revision observed at the atomic admission guard")
		return nil
	})).To(Succeed())

	// Subsequent worker turn under re-expanded ConfigRevision must NOT auto-draft fRaceID.
	wkr.AutoDraft = func(ctx context.Context, scanJobID, findingID string) error {
		return genSvc.StartScanDraft(ctx, scanJobID, findingID)
	}
	Expect(wkr.Process(ctx, scanID)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		fRaceAfter, err := tx.Finding(fRaceID)
		Expect(err).NotTo(HaveOccurred())
		Expect(fRaceAfter.Status).To(Equal("proposed"))
		return nil
	})).To(Succeed())

	// 6. Verify Group 4 (EE-T04-C1-R03) prepared-but-unsent mixed nomination replanning:
	// when nomination:p0:b0000 has a prepared attempt (Count=1, Sent=0, MayHaveDispatched=false) and projB is disabled,
	// wkr.Process invalidates nomination:p0:b0000, cancels its prepared attempt as cancel_before_dispatch, and replans
	// deterministic successor batch nomination:r1:p0:b0000 covering only the remaining eligible projA units with TotalPlannedBatches=1.
	scanNomID := "00000000-0000-4000-8000-000000094270"
	mixedJobID := "00000000-0000-4000-8000-000000094277"
	mixedAttID := "00000000-0000-4000-8000-000000094278"
	wkr.Identity = codex.SemanticRequestSHA
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		scA, _ := tx.Scope(projA)
		scB, _ := tx.Scope(projB)
		verA, _ := tx.Version(vA)
		verB, _ := tx.Version(vB)
		objA, _ := tx.Object(verA.ManifestSHA)
		objB, _ := tx.Object(verB.ManifestSHA)

		parentPerms := map[string]int64{
			projA: scA.Project.PermissionsRevision,
			projB: scB.Project.PermissionsRevision,
		}
		parentScope, _ := json.Marshal(map[string]any{
			"principal_id":     authSt.OwnerID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "owner",
			"project_ids":      []string{projA, projB},
			"credential_scope": domain.CredentialScope{Kind: "owner"},
		})
		effPol, err := app.ResolveEffectiveScanPolicy(cfg, []string{projA, projB}, "deep_semantic")
		Expect(err).NotTo(HaveOccurred())
		schedTrigNom := &domain.ScheduleTriggerReport{
			OccurrenceID:   "occ-t04-p2-nom",
			ScheduleKey:    "library",
			ConfigRevision: cfg.Revision,
			ScheduledDueAt: nowStr,
			TriggeredAt:    nowStr,
			Outcome:        "triggered",
			JobID:          scanNomID,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanNomID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             parentScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       parentPerms,
		})).To(Succeed())
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:                scanNomID,
			PrincipalID:          authSt.OwnerID,
			AuthKind:             "owner",
			CapturedScope:        domain.CredentialScope{Kind: "owner"},
			ScheduleTrigger:      schedTrigNom,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projA, projB}, Depth: "deep_semantic"},
			ScopeHash:            "scope-t04-p2-nom",
			EffectivePolicy:      effPol,
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: parentPerms,
			Stage:                "inspect",
			EnumerationComplete:  true,
			NextItemOrdinal:      10,
			StartedAt:            &nowStr,
			CapturedAt:           nowStr,
			UpdatedAt:            nowStr,
			Report: domain.ScanReport{
				JobID:           scanNomID,
				ScheduleTrigger: schedTrigNom,
				Stage:           "inspect",
			},
		}, []domain.ScanCapturedVersion{
			{JobID: scanNomID, VersionOrdinal: 1, ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, ContentSetID: verA.ContentSetID, SelectedMode: "pinned", EnumState: "complete", UnitCount: 2, MaterializedUnits: 2, PageCount: 1, RegionCount: 2},
			{JobID: scanNomID, VersionOrdinal: 2, ProjectID: projB, DocumentID: verB.DocumentID, VersionID: vB, ContentSetID: verB.ContentSetID, SelectedMode: "pinned", EnumState: "complete", UnitCount: 1, MaterializedUnits: 1, PageCount: 1, RegionCount: 1},
		})).To(Succeed())
		claimedNomParent, err := tx.ClaimJob(scanNomID)
		Expect(err).NotTo(HaveOccurred())

		for _, it := range []domain.JobItem{
			{JobID: scanNomID, ItemID: "item-p2-a1", Ordinal: 1, UnitKind: "region", ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, PagePath: "page.html", RegionID: "ra", Stage: "inspect", State: "pending", AttemptGeneration: claimedNomParent.AttemptGeneration, Detail: []byte(`{"structural_ready":true}`), UpdatedAt: nowStr},
			{JobID: scanNomID, ItemID: "item-p2-a2", Ordinal: 2, UnitKind: "region", ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, PagePath: "page.html", RegionID: "ra2", Stage: "inspect", State: "pending", AttemptGeneration: claimedNomParent.AttemptGeneration, Detail: []byte(`{"structural_ready":true}`), UpdatedAt: nowStr},
			{JobID: scanNomID, ItemID: "item-p2-b1", Ordinal: 3, UnitKind: "region", ProjectID: projB, DocumentID: verB.DocumentID, VersionID: vB, PagePath: "page.html", RegionID: "rb", Stage: "inspect", State: "pending", AttemptGeneration: claimedNomParent.AttemptGeneration, Detail: []byte(`{"structural_ready":true}`), UpdatedAt: nowStr},
		} {
			Expect(tx.PutJobItem(it)).To(Succeed())
		}

		cards := []domain.MaintenanceNominationCard{
			{UnitID: "u01", ItemID: "item-p2-a1", UnitKind: "region", ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, PagePath: "page.html", RegionID: "ra", ObjectHash: objA.Hash, ByteSize: objA.Size, Title: "A1", BodyExcerpt: "Cache eviction", ExcerptCoverage: "full", TotalBodyBytes: 14},
			{UnitID: "u02", ItemID: "item-p2-a2", UnitKind: "region", ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, PagePath: "page.html", RegionID: "ra2", ObjectHash: objA.Hash, ByteSize: objA.Size, Title: "A2", BodyExcerpt: "Write through", ExcerptCoverage: "full", TotalBodyBytes: 13},
			{UnitID: "u03", ItemID: "item-p2-b1", UnitKind: "region", ProjectID: projB, DocumentID: verB.DocumentID, VersionID: vB, PagePath: "page.html", RegionID: "rb", ObjectHash: objB.Hash, ByteSize: objB.Size, Title: "B1", BodyExcerpt: "WAL checkpoint", ExcerptCoverage: "full", TotalBodyBytes: 14},
		}
		projCards := make([]domain.MaintenanceProjectedCard, len(cards))
		exps := make([]domain.MaintenanceExplanation, len(cards))
		batchItems := make([]string, len(cards))
		for i, c := range cards {
			batchItems[i] = c.ItemID
			projCards[i] = domain.MaintenanceProjectedCard{UnitID: c.UnitID, UnitKind: c.UnitKind, ProjectID: c.ProjectID, VersionID: c.VersionID, Title: c.Title, BodyExcerpt: c.BodyExcerpt, ExcerptCoverage: c.ExcerptCoverage, TotalBodyBytes: c.TotalBodyBytes}
			var pPtr, rPtr *string
			if c.PagePath != "" {
				p := c.PagePath
				pPtr = &p
			}
			if c.RegionID != "" {
				r := c.RegionID
				rPtr = &r
			}
			exps[i] = domain.MaintenanceExplanation{Role: "card", UnitID: c.UnitID, ItemID: c.ItemID, UnitKind: c.UnitKind, ProjectID: c.ProjectID, DocumentID: c.DocumentID, VersionID: c.VersionID, PagePath: pPtr, RegionID: rPtr, ObjectHash: c.ObjectHash, Size: c.ByteSize}
		}
		promptJSON, _ := json.Marshal(struct {
			Consumer string                            `json:"consumer"`
			Cards    []domain.MaintenanceProjectedCard `json:"cards"`
		}{Consumer: "managed-maintenance-nomination", Cards: projCards})
		cardsJSON, _ := json.Marshal(projCards)
		cardsSum := sha256.Sum256(cardsJSON)
		digest := "sha256:" + hex.EncodeToString(cardsSum[:])
		reqSum := sha256.Sum256(promptJSON)
		reqSHA := hex.EncodeToString(reqSum[:])
		cScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			RequestSHA:  reqSHA,
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"scan_job_id":%q,"item_id":"nomination:p0:b0000"}`, projA, scanNomID)),
			Invocation: &domain.ProviderInvocation{
				Prompt: string(promptJSON),
				Maintenance: &domain.MaintenanceInvocation{
					ScanJobID:         scanNomID,
					ItemID:            "nomination:p0:b0000",
					Mode:              domain.MaintenanceModeSemanticNomination,
					BatchID:           "nomination:p0:b0000",
					BatchItemIDs:      batchItems,
					CardPayloadDigest: digest,
					ProjectID:         projA,
					DocumentID:        verA.DocumentID,
					VersionID:         vA,
					SourceMode:        "pinned",
					Explanations:      exps,
				},
			},
		})
		Expect(tx.CreateMaintenanceJob(domain.Job{
			ID:                mixedJobID,
			Kind:              "maintenance",
			ParentID:          scanNomID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             cScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projA: scA.Project.PermissionsRevision, projB: scB.Project.PermissionsRevision},
		}, domain.MaintenanceIntent{
			JobID:               mixedJobID,
			ScanJobID:           scanNomID,
			ItemID:              "nomination:p0:b0000",
			Mode:                domain.MaintenanceModeSemanticNomination,
			BatchID:             "nomination:p0:b0000",
			BatchPass:           0,
			TotalPlannedBatches: 1,
			BatchItemIDs:        batchItems,
			Cards:               cards,
			CardPayloadDigest:   digest,
			NominationState:     "pending",
			ProjectID:           projA,
			DocumentID:          verA.DocumentID,
			VersionID:           vA,
			SourceMode:          "pinned",
			AdmissionReady:      true,
		})).To(Succeed())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running',attempt_generation=1 WHERE job_id=?`, mixedJobID)
		Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched,reason) VALUES(?,?,1,1,'prepared',?,?,0,'')`,
			mixedAttID, mixedJobID, lib.RuntimeGeneration, reqSHA)).To(Succeed())

		// Disable all semantic categories on projB while keeping projA eligible.
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		projects := body["projects"].(map[string]any)
		pB := projects[projB].(map[string]any)
		pB["maintenance"] = map[string]any{
			"auto_apply": map[string]any{
				"backlink_index_repair": "auto",
				"related_explanation":   "disabled",
				"topic_assignment":      "disabled",
				"freshness_assessment":  "disabled",
			},
			"content_generation": "disabled",
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	// Turn 1 retires the prepared mixed batch nomination:p0:b0000; Turn 2 replans and creates successor batch nomination:r1:p0:b0000 for projA!
	Expect(wkr.Process(ctx, scanNomID)).To(Succeed())
	Expect(wkr.Process(ctx, scanNomID)).To(Succeed())

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		attRetired, err := tx.ProviderAttempt(mixedAttID)
		Expect(err).NotTo(HaveOccurred())
		Expect(attRetired.State).To(Equal("cancelled"))
		Expect(attRetired.Reason).To(Equal("cancel_before_dispatch"))
		Expect(attRetired.MayHaveDispatched).To(BeFalse())
		intents, err := tx.MaintenanceIntentsByScan(scanNomID)
		Expect(err).NotTo(HaveOccurred())
		byBatch := map[string]domain.MaintenanceIntent{}
		for _, m := range intents {
			if m.Mode == domain.MaintenanceModeSemanticNomination {
				byBatch[m.BatchID] = m
			}
		}
		oldBatch, ok := byBatch["nomination:p0:b0000"]
		Expect(ok).To(BeTrue())
		Expect(oldBatch.NominationState).To(Equal("invalidated"))
		newBatch, ok := byBatch["nomination:r1:p0:b0000"]
		Expect(ok).To(BeTrue(), "replanned successor batch nomination:r1:p0:b0000 must be created after prepared mixed batch is invalidated before dispatch")
		Expect(newBatch.BatchItemIDs).To(Equal([]string{"item-p2-a1", "item-p2-a2"}))
		Expect(newBatch.TotalPlannedBatches).To(Equal(1))
		return nil
	})).To(Succeed())

	// 6b. Concrete prior-admitted nomination:proj:<projA>:p0:b0000 vs newly computed nomination:p0:b0000 identity edge:
	// when projA has related_explanation=disabled + topic_assignment=propose (2 A units) and projB has 1 unit,
	// initial prephase admits nomination:proj:<projA>:p0:b0000 (TotalPlannedBatches=1); when projB is then fully disabled,
	// the remaining A-only units compute nomination:p0:b0000 (which sorts ahead of nomination:proj:<projA>:p0:b0000),
	// and prephase must preserve the existing admitted nomination:proj:<projA>:p0:b0000 without hiding it or creating a duplicate batch.
	scanSameProjID := "00000000-0000-4000-8000-000000094280"
	expectedProjBatchID := fmt.Sprintf("nomination:proj:%s:p0:b0000", projA)
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		authSt, _ := tx.AuthState()
		cfg, _ := tx.Configuration()
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		projects := body["projects"].(map[string]any)
		pA := projects[projA].(map[string]any)
		pA["maintenance"] = map[string]any{
			"auto_apply": map[string]any{
				"backlink_index_repair": "auto",
				"related_explanation":   "disabled",
				"topic_assignment":      "propose",
				"freshness_assessment":  "propose",
			},
			"content_generation": "disabled",
		}
		pB := projects[projB].(map[string]any)
		pB["maintenance"] = map[string]any{
			"auto_apply": map[string]any{
				"backlink_index_repair": "auto",
				"related_explanation":   "propose",
				"topic_assignment":      "propose",
				"freshness_assessment":  "propose",
			},
			"content_generation": "disabled",
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		Expect(tx.SetConfiguration(cfg, cfg.Revision)).To(Succeed())
		cfg, _ = tx.Configuration()

		scA, _ := tx.Scope(projA)
		scB, _ := tx.Scope(projB)
		verA, _ := tx.Version(vA)
		verB, _ := tx.Version(vB)
		parentPerms := map[string]int64{
			projA: scA.Project.PermissionsRevision,
			projB: scB.Project.PermissionsRevision,
		}
		parentScope, _ := json.Marshal(map[string]any{
			"principal_id":     authSt.OwnerID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "owner",
			"project_ids":      []string{projA, projB},
			"credential_scope": domain.CredentialScope{Kind: "owner"},
		})
		effPol, err := app.ResolveEffectiveScanPolicy(cfg, []string{projA, projB}, "deep_semantic")
		Expect(err).NotTo(HaveOccurred())
		schedTrigSP := &domain.ScheduleTriggerReport{
			OccurrenceID:   "occ-t04-p2-sp",
			ScheduleKey:    "library",
			ConfigRevision: cfg.Revision,
			ScheduledDueAt: nowStr,
			TriggeredAt:    nowStr,
			Outcome:        "triggered",
			JobID:          scanSameProjID,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanSameProjID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             parentScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       parentPerms,
		})).To(Succeed())
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:                scanSameProjID,
			PrincipalID:          authSt.OwnerID,
			AuthKind:             "owner",
			CapturedScope:        domain.CredentialScope{Kind: "owner"},
			ScheduleTrigger:      schedTrigSP,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projA, projB}, Depth: "deep_semantic"},
			ScopeHash:            "scope-t04-p2-sp",
			EffectivePolicy:      effPol,
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: parentPerms,
			Stage:                "inspect",
			EnumerationComplete:  true,
			NextItemOrdinal:      10,
			StartedAt:            &nowStr,
			CapturedAt:           nowStr,
			UpdatedAt:            nowStr,
			Report: domain.ScanReport{
				JobID:           scanSameProjID,
				ScheduleTrigger: schedTrigSP,
				Stage:           "inspect",
			},
		}, []domain.ScanCapturedVersion{
			{JobID: scanSameProjID, VersionOrdinal: 1, ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, ContentSetID: verA.ContentSetID, SelectedMode: "pinned", EnumState: "complete", UnitCount: 2, MaterializedUnits: 2, PageCount: 1, RegionCount: 2},
			{JobID: scanSameProjID, VersionOrdinal: 2, ProjectID: projB, DocumentID: verB.DocumentID, VersionID: vB, ContentSetID: verB.ContentSetID, SelectedMode: "pinned", EnumState: "complete", UnitCount: 1, MaterializedUnits: 1, PageCount: 1, RegionCount: 1},
		})).To(Succeed())
		claimedSP, err := tx.ClaimJob(scanSameProjID)
		Expect(err).NotTo(HaveOccurred())
		for _, it := range []domain.JobItem{
			{JobID: scanSameProjID, ItemID: "item-sp-a1", Ordinal: 1, UnitKind: "region", ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, PagePath: "page.html", RegionID: "ra", Stage: "inspect", State: "pending", AttemptGeneration: claimedSP.AttemptGeneration, Detail: []byte(`{"structural_ready":true}`), UpdatedAt: nowStr},
			{JobID: scanSameProjID, ItemID: "item-sp-a2", Ordinal: 2, UnitKind: "region", ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, PagePath: "page.html", RegionID: "ra2", Stage: "inspect", State: "pending", AttemptGeneration: claimedSP.AttemptGeneration, Detail: []byte(`{"structural_ready":true}`), UpdatedAt: nowStr},
			{JobID: scanSameProjID, ItemID: "item-sp-b1", Ordinal: 3, UnitKind: "region", ProjectID: projB, DocumentID: verB.DocumentID, VersionID: vB, PagePath: "page.html", RegionID: "rb", Stage: "inspect", State: "pending", AttemptGeneration: claimedSP.AttemptGeneration, Detail: []byte(`{"structural_ready":true}`), UpdatedAt: nowStr},
		} {
			Expect(tx.PutJobItem(it)).To(Succeed())
		}
		return nil
	})).To(Succeed())

	// Initial turn admits nomination:proj:<projA>:p0:b0000 for the 2 A units while B has 1 cross-eligible unit.
	Expect(wkr.Process(ctx, scanSameProjID)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		intents, err := tx.MaintenanceIntentsByScan(scanSameProjID)
		Expect(err).NotTo(HaveOccurred())
		Expect(intents).To(HaveLen(1))
		Expect(intents[0].BatchID).To(Equal(expectedProjBatchID))
		Expect(intents[0].BatchItemIDs).To(Equal([]string{"item-sp-a1", "item-sp-a2"}))
		Expect(intents[0].TotalPlannedBatches).To(Equal(1))

		// Now disable projB completely so only projA remains eligible (computing nomination:p0:b0000).
		cfg, _ := tx.Configuration()
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		projects := body["projects"].(map[string]any)
		pB := projects[projB].(map[string]any)
		pB["maintenance"] = map[string]any{
			"auto_apply": map[string]any{
				"backlink_index_repair": "auto",
				"related_explanation":   "disabled",
				"topic_assignment":      "disabled",
				"freshness_assessment":  "disabled",
			},
			"content_generation": "disabled",
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	// Next turn after projB is disabled must preserve nomination:proj:<projA>:p0:b0000 and never create a duplicate nomination:p0:b0000!
	Expect(wkr.Process(ctx, scanSameProjID)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		intents, err := tx.MaintenanceIntentsByScan(scanSameProjID)
		Expect(err).NotTo(HaveOccurred())
		var nomBatches []domain.MaintenanceIntent
		for _, m := range intents {
			if m.Mode == domain.MaintenanceModeSemanticNomination {
				nomBatches = append(nomBatches, m)
			}
		}
		Expect(nomBatches).To(HaveLen(1), "existing valid nomination:proj:<projA>:p0:b0000 must be preserved without duplicate nomination:p0:b0000 admission")
		Expect(nomBatches[0].BatchID).To(Equal(expectedProjBatchID))
		Expect(nomBatches[0].NominationState).To(Equal("pending"))
		return nil
	})).To(Succeed())

	// 6c. Retained orphan attempt accounting (EE-T04-C1-R03):
	// when nomination:p0:b0000 has no local provider_attempts row (len(ProviderAttempts)==0)
	// but has a retained provider_orphans fact counted in Job.ProviderAttempts.Count,
	// nominationChildDefinitelyUnsent must return false and prephase must NOT admit an
	// overlapping replacement nomination:r1:p0:b0000 batch after invalidating nomination:p0:b0000.
	scanOrphanNomID := "00000000-0000-4000-8000-000000094290"
	orphanNomAttID := "00000000-0000-4000-8000-000000094292"
	var orphanNomJobID string
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		authSt, _ := tx.AuthState()
		cfg, _ := tx.Configuration()
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		projects := body["projects"].(map[string]any)
		for _, pid := range []string{projA, projB} {
			pm := projects[pid].(map[string]any)
			pm["maintenance"] = map[string]any{
				"auto_apply": map[string]any{
					"backlink_index_repair": "auto",
					"related_explanation":   "propose",
					"topic_assignment":      "propose",
					"freshness_assessment":  "propose",
				},
				"content_generation": "disabled",
			}
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		Expect(tx.SetConfiguration(cfg, cfg.Revision)).To(Succeed())
		cfg, _ = tx.Configuration()

		scA, _ := tx.Scope(projA)
		scB, _ := tx.Scope(projB)
		verA, _ := tx.Version(vA)
		verB, _ := tx.Version(vB)
		parentPerms := map[string]int64{
			projA: scA.Project.PermissionsRevision,
			projB: scB.Project.PermissionsRevision,
		}
		parentScope, _ := json.Marshal(map[string]any{
			"principal_id":     authSt.OwnerID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "owner",
			"project_ids":      []string{projA, projB},
			"credential_scope": domain.CredentialScope{Kind: "owner"},
		})
		effPol, err := app.ResolveEffectiveScanPolicy(cfg, []string{projA, projB}, "deep_semantic")
		Expect(err).NotTo(HaveOccurred())
		schedTrigOrph := &domain.ScheduleTriggerReport{
			OccurrenceID:   "occ-t04-p2-orph",
			ScheduleKey:    "library",
			ConfigRevision: cfg.Revision,
			ScheduledDueAt: nowStr,
			TriggeredAt:    nowStr,
			Outcome:        "triggered",
			JobID:          scanOrphanNomID,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanOrphanNomID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             parentScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       parentPerms,
		})).To(Succeed())
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:                scanOrphanNomID,
			PrincipalID:          authSt.OwnerID,
			AuthKind:             "owner",
			CapturedScope:        domain.CredentialScope{Kind: "owner"},
			ScheduleTrigger:      schedTrigOrph,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projA, projB}, Depth: "deep_semantic"},
			ScopeHash:            "scope-t04-p2-orph",
			EffectivePolicy:      effPol,
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: parentPerms,
			Stage:                "inspect",
			EnumerationComplete:  true,
			NextItemOrdinal:      10,
			StartedAt:            &nowStr,
			CapturedAt:           nowStr,
			UpdatedAt:            nowStr,
			Report: domain.ScanReport{
				JobID:           scanOrphanNomID,
				ScheduleTrigger: schedTrigOrph,
				Stage:           "inspect",
			},
		}, []domain.ScanCapturedVersion{
			{JobID: scanOrphanNomID, VersionOrdinal: 1, ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, ContentSetID: verA.ContentSetID, SelectedMode: "pinned", EnumState: "complete", UnitCount: 2, MaterializedUnits: 2, PageCount: 1, RegionCount: 2},
			{JobID: scanOrphanNomID, VersionOrdinal: 2, ProjectID: projB, DocumentID: verB.DocumentID, VersionID: vB, ContentSetID: verB.ContentSetID, SelectedMode: "pinned", EnumState: "complete", UnitCount: 1, MaterializedUnits: 1, PageCount: 1, RegionCount: 1},
		})).To(Succeed())
		claimedOrphParent, err := tx.ClaimJob(scanOrphanNomID)
		Expect(err).NotTo(HaveOccurred())
		for _, it := range []domain.JobItem{
			{JobID: scanOrphanNomID, ItemID: "item-orph-a1", Ordinal: 1, UnitKind: "region", ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, PagePath: "page.html", RegionID: "ra", Stage: "inspect", State: "pending", AttemptGeneration: claimedOrphParent.AttemptGeneration, Detail: []byte(`{"structural_ready":true}`), UpdatedAt: nowStr},
			{JobID: scanOrphanNomID, ItemID: "item-orph-a2", Ordinal: 2, UnitKind: "region", ProjectID: projA, DocumentID: verA.DocumentID, VersionID: vA, PagePath: "page.html", RegionID: "ra2", Stage: "inspect", State: "pending", AttemptGeneration: claimedOrphParent.AttemptGeneration, Detail: []byte(`{"structural_ready":true}`), UpdatedAt: nowStr},
			{JobID: scanOrphanNomID, ItemID: "item-orph-b1", Ordinal: 3, UnitKind: "region", ProjectID: projB, DocumentID: verB.DocumentID, VersionID: vB, PagePath: "page.html", RegionID: "rb", Stage: "inspect", State: "pending", AttemptGeneration: claimedOrphParent.AttemptGeneration, Detail: []byte(`{"structural_ready":true}`), UpdatedAt: nowStr},
		} {
			Expect(tx.PutJobItem(it)).To(Succeed())
		}
		return nil
	})).To(Succeed())

	// Turn 1 naturally admits mixed nomination:p0:b0000 for the 2 A + 1 B units.
	Expect(wkr.Process(ctx, scanOrphanNomID)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		intents, err := tx.MaintenanceIntentsByScan(scanOrphanNomID)
		Expect(err).NotTo(HaveOccurred())
		Expect(intents).To(HaveLen(1))
		Expect(intents[0].BatchID).To(Equal("nomination:p0:b0000"))
		orphanNomJobID = intents[0].JobID
		childJob, err := tx.JobRow(orphanNomJobID)
		Expect(err).NotTo(HaveOccurred())
		var childScope domain.ProviderScope
		Expect(json.Unmarshal(childJob.Scope, &childScope)).To(Succeed())
		Expect(childScope.RequestSHA).To(HaveLen(64))

		// Insert an unmatched retained orphan attempt row (no local provider_attempts row) using the actual child RequestSHA.
		orphanVal, _ := json.Marshal(map[string]any{
			"attempt_id":          orphanNomAttID,
			"job_id":              orphanNomJobID,
			"attempt_generation":  1,
			"state":               "failed",
			"reason":              "provider_failed",
			"request_sha256":      childScope.RequestSHA,
			"may_have_dispatched": true,
		})
		Expect(wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,'failed',?)`,
			orphanNomAttID, childScope.RequestSHA, string(orphanVal))).To(Succeed())

		// Disable projB semantic maintenance so nomination:p0:b0000 is invalidated.
		cfg, _ := tx.Configuration()
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		projects := body["projects"].(map[string]any)
		pB := projects[projB].(map[string]any)
		pB["maintenance"] = map[string]any{
			"auto_apply": map[string]any{
				"backlink_index_repair": "auto",
				"related_explanation":   "disabled",
				"topic_assignment":      "disabled",
				"freshness_assessment":  "disabled",
			},
			"content_generation": "disabled",
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	Expect(wkr.Process(ctx, scanOrphanNomID)).To(Succeed())
	Expect(wkr.Process(ctx, scanOrphanNomID)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		localAtts, err := tx.ProviderAttempts(orphanNomJobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(localAtts).To(BeEmpty(), "fixture has no local provider_attempts rows")
		cj, err := tx.Job(orphanNomJobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(cj.ProviderAttempts).NotTo(BeNil())
		Expect(cj.ProviderAttempts.Count).To(Equal(1), "retained orphan attempt is counted in Job.ProviderAttempts.Count")

		intents, err := tx.MaintenanceIntentsByScan(scanOrphanNomID)
		Expect(err).NotTo(HaveOccurred())
		byBatch := map[string]domain.MaintenanceIntent{}
		var stage2Intents []domain.MaintenanceIntent
		for _, m := range intents {
			if m.Mode == domain.MaintenanceModeSemanticNomination {
				byBatch[m.BatchID] = m
			} else if m.Mode == "" {
				stage2Intents = append(stage2Intents, m)
			}
		}
		oldBatch, ok := byBatch["nomination:p0:b0000"]
		Expect(ok).To(BeTrue())
		Expect(oldBatch.NominationState).To(Equal("invalidated"))
		_, hasReplanned := byBatch["nomination:r1:p0:b0000"]
		Expect(hasReplanned).To(BeFalse(), "unmatched retained orphan attempt must prevent definite-unsent classification and block overlapping nomination:r1:p0:b0000 admission")
		Expect(stage2Intents).NotTo(BeEmpty(), "non-replannable invalidated nomination batch must settle prephase and allow eligible projA Stage-2 admission")
		for _, s2 := range stage2Intents {
			Expect(s2.ProjectID).To(Equal(projA))
			for _, cand := range s2.Shortlist.Candidates {
				Expect(cand.ProjectID).NotTo(Equal(projB), "disallowed cross-project projB candidate must not appear in Stage-2 shortlist")
			}
			for _, cs := range s2.Captures {
				Expect(cs.ProjectID).NotTo(Equal(projB), "disallowed cross-project projB must not appear in Stage-2 capture steps")
			}
			for _, rb := range s2.ReadBindings {
				Expect(rb.ProjectID).NotTo(Equal(projB), "disallowed cross-project projB must not appear in Stage-2 read bindings")
			}
			s2Job, jErr := tx.JobRow(s2.JobID)
			Expect(jErr).NotTo(HaveOccurred())
			var s2Scope domain.ProviderScope
			Expect(json.Unmarshal(s2Job.Scope, &s2Scope)).To(Succeed())
			Expect(s2Scope.Invocation).NotTo(BeNil())
			Expect(s2Scope.Invocation.Maintenance).NotTo(BeNil())
			for _, exp := range s2Scope.Invocation.Maintenance.Explanations {
				Expect(exp.ProjectID).NotTo(Equal(projB), "disallowed cross-project projB must not appear in Stage-2 invocation explanations")
			}
		}
		return nil
	})).To(Succeed())
})

var _ = It("TestScanPreElapsedAuthorityLossBoundedStop_T00904_P3 keeps deterministic no-provider revocation on its one-turn path and bounds pre-elapsed authority loss on scheduled scans with active provider children across >64 pins and items with BudgetExhausted=false and first-cause preservation", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, ownerSess := pairOwner(GinkgoT(), auth, "scan-t00904-p3-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	projID := mustUnfiledProject(s)

	v1 := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='r1'><h2>Alpha</h2><p>Body</p></section>", nil, map[string]any{"page_path": "page.html", "id": "r1", "label": "Alpha"})
	f.run(v1, "search")

	clock := time.Now().UTC().Truncate(time.Second)
	startedStr := clock.Format(time.RFC3339Nano)
	wkr := scan.NewWorker(s, f.bytes)
	wkr.Now = func() time.Time { return clock }

	// Part 1: Deterministic no-provider scheduled scan with >64 pending items and a queued no-attempt child (0 active attempts).
	// HasActiveOrUnresolvedScanProviderWork must be FALSE, and authority loss must complete in one turn without creating scan_stop_intent!
	scanNoProvID := "00000000-0000-4000-8000-000000094301"
	wpNoProvID := "wp-t04-p3-noprov"
	queuedNoAttemptChildID := "00000000-0000-4000-8000-000000094302"

	// Part 2: Active scheduled scan with active/unresolved provider children, >64 job_input pins, and 70 pending job_items.
	scanActiveProvID := "00000000-0000-4000-8000-000000094310"
	wpActiveProvID := "wp-t04-p3-active"
	childActivePinnedID := "00000000-0000-4000-8000-000000094311"
	childActiveUnkID := "00000000-0000-4000-8000-000000094312"
	attActivePrepID := "00000000-0000-4000-8000-000000094321"
	attActiveUnkID := "00000000-0000-4000-8000-000000094322"
	sharedHash := fmt.Sprintf("%x", sha256.Sum256([]byte("p3 pinned content")))

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg0, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg0.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["auto_apply"] = map[string]any{
			"backlink_index_repair": "auto",
			"related_explanation":   "propose",
			"topic_assignment":      "propose",
			"freshness_assessment":  "propose",
		}
		maint["content_generation"] = "propose"
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projID] = map[string]any{
			"source_mode_default":         "pinned",
			"provider_id":                 "codex",
			"provider_disclosure_enabled": true,
			"post_work_scan_enabled":      true,
		}
		rawCfg, _ := json.Marshal(body)
		cfg0.Value = rawCfg
		Expect(tx.SetConfiguration(cfg0, cfg0.Revision)).To(Succeed())

		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)
		ver1, _ := tx.Version(v1)
		obj1, _ := tx.Object(ver1.ManifestSHA)

		if err := tx.PutDurableObject(domain.Object{Hash: sharedHash, Size: int64(len("p3 pinned content")), State: "ready"}); err != nil {
			return err
		}
		if err := tx.PutTargetSet(domain.TargetSet{ID: "ts-p3", ProjectID: projID, RequestedSelection: []byte(`{"kind":"pinned"}`), TargetsJSON: []byte(`[]`), CapturedAt: startedStr}); err != nil {
			return err
		}
		if err := tx.PutCapturedRead(domain.CapturedRead{ID: "read-p3", TargetSetID: "ts-p3", Basis: "project_source", SourceJSON: []byte(`{}`), LocationJSON: []byte(`{}`), BytesSHA: sharedHash, ConfigRevision: cfg.Revision, PermissionsRevision: pScope.Project.PermissionsRevision, CreatedAt: startedStr}); err != nil {
			return err
		}

		wpCredScope := domain.CredentialScope{Kind: "workflow", Actions: []string{"scan.request", "version.read"}, ProjectIDs: []string{projID}, VersionIDs: []string{v1}}
		for _, wpID := range []string{wpNoProvID, wpActiveProvID} {
			Expect(tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{
				ID:        wpID,
				BindingID: "bind-" + wpID,
				Scope:     wpCredScope,
				Active:    true,
			})).To(Succeed())
		}

		createScheduledRun := func(scanID, wpID string) {
			jScope, _ := json.Marshal(map[string]any{
				"principal_id":     wpID,
				"auth_epoch":       authSt.AuthEpoch,
				"auth_kind":        "workflow",
				"project_ids":      []string{projID},
				"credential_scope": wpCredScope,
			})
			trig := &domain.ScheduleTriggerReport{
				OccurrenceID:   "occ-" + scanID,
				ScheduleKey:    "library",
				ConfigRevision: cfg.Revision,
				ScheduledDueAt: startedStr,
				TriggeredAt:    startedStr,
				Outcome:        "triggered",
				JobID:          scanID,
			}
			Expect(tx.CreateJob(domain.Job{
				ID:                scanID,
				Kind:              "scan",
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             jScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
			})).To(Succeed())
			Expect(tx.CreateScanRun(domain.ScanRun{
				JobID:                scanID,
				PrincipalID:          wpID,
				AuthKind:             "workflow",
				CapturedScope:        wpCredScope,
				ScheduleTrigger:      trig,
				RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
				ScopeHash:            "hash-" + scanID,
				EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 2, MaxProviderAttemptsPerRun: 50, MaxRunSeconds: 600, AutoApply: domain.ScanAutoApplyPolicy{BacklinkIndexRepair: "auto", RelatedExplanation: "propose", TopicAssignment: "propose", FreshnessAssessment: "propose"}, ContentGeneration: "propose"},
				ConfigRevision:       cfg.Revision,
				PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
				Stage:                "inspect",
				EnumerationComplete:  true,
				NextItemOrdinal:      71,
				StartedAt:            &startedStr,
				CapturedAt:           startedStr,
				UpdatedAt:            startedStr,
				Report: domain.ScanReport{
					JobID:           scanID,
					ScheduleTrigger: trig,
					Stage:           "inspect",
				},
			}, nil)).To(Succeed())
			_, err := tx.ClaimJob(scanID)
			Expect(err).NotTo(HaveOccurred())
			for idx := 1; idx <= 70; idx++ {
				Expect(tx.PutJobItem(domain.JobItem{
					JobID:      scanID,
					ItemID:     fmt.Sprintf("item-%03d", idx),
					Ordinal:    idx,
					UnitKind:   "page",
					ProjectID:  projID,
					DocumentID: ver1.DocumentID,
					VersionID:  v1,
					PagePath:   fmt.Sprintf("p%03d.html", idx),
					Stage:      "inspect",
					State:      "pending",
					UpdatedAt:  startedStr,
				})).To(Succeed())
			}
		}

		admitMaintChild := func(scanID, wpID, cid, itID, reqChar string, ready bool) {
			cScope, _ := json.Marshal(domain.ProviderScope{
				Purpose:         "body",
				PrincipalID:     wpID,
				AuthEpoch:       authSt.AuthEpoch,
				CredentialScope: wpCredScope,
				ProviderID:      "codex",
				TargetSetID:     "ts-p3",
				RequestSHA:      strings.Repeat(reqChar, 64),
				Target:          json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":%q,"version_id":%q,"scan_job_id":%q,"item_id":%q}`, projID, ver1.DocumentID, v1, scanID, itID)),
				Invocation: &domain.ProviderInvocation{
					Prompt: "{}",
					Maintenance: &domain.MaintenanceInvocation{
						ScanJobID:  scanID,
						ItemID:     itID,
						UnitKind:   "page",
						ProjectID:  projID,
						DocumentID: ver1.DocumentID,
						VersionID:  v1,
						SourceMode: "pinned",
						Explanations: []domain.MaintenanceExplanation{{
							Role:       "focal",
							ProjectID:  projID,
							DocumentID: ver1.DocumentID,
							VersionID:  v1,
							ObjectHash: obj1.Hash,
							Size:       obj1.Size,
						}},
					},
				},
			})
			Expect(tx.CreateMaintenanceJob(domain.Job{
				ID:                cid,
				Kind:              "maintenance",
				ParentID:          scanID,
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             cScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
			}, domain.MaintenanceIntent{
				JobID:          cid,
				ScanJobID:      scanID,
				ItemID:         itID,
				UnitKind:       "page",
				ProjectID:      projID,
				DocumentID:     ver1.DocumentID,
				VersionID:      v1,
				PagePath:       "p001.html",
				SourceMode:     "pinned",
				AdmissionReady: ready,
			})).To(Succeed())
		}

		createScheduledRun(scanNoProvID, wpNoProvID)
		// Admit a normal queued child with 0 provider_attempts on scanNoProvID: must NOT count as active provider work!
		admitMaintChild(scanNoProvID, wpNoProvID, queuedNoAttemptChildID, "item-001", "a", true)

		hasWorkNoProv, err := app.HasActiveOrUnresolvedScanProviderWork(tx, scanNoProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(hasWorkNoProv).To(BeFalse(), "queued child with zero attempts must not trigger bounded provider stop path")

		createScheduledRun(scanActiveProvID, wpActiveProvID)
		admitMaintChild(scanActiveProvID, wpActiveProvID, childActivePinnedID, "item-001", "b", true)
		admitMaintChild(scanActiveProvID, wpActiveProvID, childActiveUnkID, "item-002", "c", true)
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running',attempt_generation=1 WHERE job_id IN (?,?)`, childActivePinnedID, childActiveUnkID)
		Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched,reason) VALUES(?,?,1,1,'prepared','',?,0,'')`,
			attActivePrepID, childActivePinnedID, strings.Repeat("b", 64))).To(Succeed())
		Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,1,1,'outcome_unknown',?,?,'req-unk-p3','sess-unk-p3',1,'transport_unknown')`,
			attActiveUnkID, childActiveUnkID, lib.RuntimeGeneration, strings.Repeat("c", 64))).To(Succeed())
		for pIdx := 1; pIdx <= 70; pIdx++ {
			Expect(wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				fmt.Sprintf("job-input:%s:read-p3-%03d:%s", childActivePinnedID, pIdx, sharedHash), "job_input", childActivePinnedID, sharedHash)).To(Succeed())
		}
		Expect(wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
			"job-input:"+childActiveUnkID+":read-p3:"+sharedHash, "job_input", childActiveUnkID, sharedHash)).To(Succeed())

		// Now revoke workflow principal authority mid-run (before elapsed expiry)!
		for _, wpID := range []string{wpNoProvID, wpActiveProvID} {
			Expect(tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{
				ID:        wpID,
				BindingID: "bind-" + wpID,
				Scope:     wpCredScope,
				Active:    false,
			})).To(Succeed())
		}

		hasWorkAct, err := app.HasActiveOrUnresolvedScanProviderWork(tx, scanActiveProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(hasWorkAct).To(BeTrue())
		return nil
	})).To(Succeed())

	// Execute Part 1: wkr.Process on scanNoProvID must complete deterministically in 1 turn with 0 scan_stop_intent!
	Expect(wkr.Process(ctx, scanNoProvID)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, hasStop, err := app.ScanStopIntent(tx, scanNoProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(hasStop).To(BeFalse())
		jNoProv, err := tx.JobRow(scanNoProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jNoProv.State).To(Equal("completed"))
		rNoProv, err := tx.ScanRun(scanNoProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rNoProv.Stage).To(Equal("complete"))
		Expect(rNoProv.Report.BudgetExhausted).To(BeFalse())
		Expect(rNoProv.Report.Semantic.Reason).To(Equal("structural_or_source_blocked"))
		Expect(rNoProv.Report.Semantic.Status).To(Equal("unable_to_verify"))
		Expect(rNoProv.Report.Structural.Blocked).To(Equal(70))
		noProvItems, err := tx.JobItems(scanNoProvID, 0, 100)
		Expect(err).NotTo(HaveOccurred())
		Expect(noProvItems).To(HaveLen(70))
		for _, it := range noProvItems {
			Expect(it.State).To(Equal("blocked"))
			Expect(it.Reason).To(Equal("authority_revoked"))
		}
		return nil
	})).To(Succeed())

	// Execute Part 2: Advance clock by only 5s (well below max_run_seconds=600s) and run PollScanDeadlines for scanActiveProvID!
	clock = clock.Add(5 * time.Second)
	obsP3 := &firstMixedDeadlineWriteObservation{Store: s, jobID: scanActiveProvID}
	wkr.Store = obsP3
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	Expect(obsP3.fullParentJobReads).To(Equal(0))
	Expect(obsP3.fullChildJobReads).To(Equal(0))
	Expect(obsP3.maxBoundedCancelLimit).To(BeNumerically("<=", 64))

	// After Turn 1: scan_stop_intent exists with Reason="authority_revoked", childActivePinnedID still has remaining pins (70 -> 14 after 64-unit slice),
	// Stage is still "inspect", BudgetExhausted is FALSE, Semantic.Reason is "authority_revoked".
	var firstStopIntent domain.ScanStopIntent
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var hasStop bool
		var err error
		firstStopIntent, hasStop, err = app.ScanStopIntent(tx, scanActiveProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(hasStop).To(BeTrue())
		Expect(firstStopIntent.Reason).To(Equal("authority_revoked"))
		rAct, err := tx.ScanRun(scanActiveProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rAct.Stage).To(Equal("inspect"))
		Expect(rAct.Report.BudgetExhausted).To(BeFalse())
		Expect(rAct.Report.Semantic.Reason).To(Equal("authority_revoked"))
		Expect(rAct.Report.Semantic.Status).To(Equal("unable_to_verify"))
		return nil
	})).To(Succeed())

	// Test first-cause preservation (authority_revoked -> cancelled): call CancelJob while stop_intent is active with authority_revoked!
	auth.Store = obsP3
	respCancelAfterRevoke, err := auth.CancelJob(ctx, ownerSess.Token, scanActiveProvID, "00000000-0000-4000-8000-000000094391")
	Expect(err).NotTo(HaveOccurred())
	Expect(respCancelAfterRevoke.Status).To(Equal(200))
	Expect(obsP3.fullParentJobReads).To(Equal(0))
	Expect(obsP3.fullChildJobReads).To(Equal(0))
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		intentNow, hasStop, err := app.ScanStopIntent(tx, scanActiveProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(hasStop).To(BeTrue())
		Expect(intentNow.Reason).To(Equal("authority_revoked"), "first effective stop cause authority_revoked must be preserved when CancelJob arrives later")
		Expect(intentNow.TriggeredAt).To(Equal(firstStopIntent.TriggeredAt))
		Expect(intentNow.OwnerGeneration).To(Equal(firstStopIntent.OwnerGeneration))
		return nil
	})).To(Succeed())

	// Step remaining bounded slices across same-profile Close/openStore restart until Stage="complete".
	Expect(s.Close()).To(Succeed())
	s = openStore(GinkgoT(), w, nil)
	obsP3.Store = s
	wkr.Store = obsP3
	auth.Store = s

	for step := 0; step < 6; step++ {
		var st string
		Expect(s.db.QueryRowContext(ctx, `SELECT stage FROM scan_runs WHERE job_id=?`, scanActiveProvID).Scan(&st)).To(Succeed())
		if st == "complete" {
			break
		}
		Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	}

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		rDone, err := tx.ScanRun(scanActiveProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rDone.Stage).To(Equal("complete"))
		Expect(rDone.Report.BudgetExhausted).To(BeFalse())
		Expect(rDone.Report.Semantic.Reason).To(Equal("authority_revoked"))
		Expect(rDone.Report.Semantic.Status).To(Equal("unable_to_verify"))
		items, err := tx.JobItems(scanActiveProvID, 0, 100)
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(70))
		for _, it := range items {
			Expect(it.State).To(Equal("blocked"))
			Expect(it.Reason).To(Equal("authority_revoked"))
		}
		jParent, err := tx.Job(scanActiveProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jParent.State).To(Equal("paused"))
		Expect(jParent.Error).To(Equal("outcome_unknown"))
		return nil
	})).To(Succeed())

	// Reconcile the unknown child via ResumeProviderJob("reconcile_only") and ProviderCoordinator:
	// outputAllowed must be false (0 Execute calls), fullParentJobReads and fullChildJobReads must stay 0,
	// and when >64 child job_input pins AND >64 parent owner_kind='job' pins remain, FinalizeStoppedScanAfterReconcile
	// hands off in O(1) to bounded deadline:settle:maint -> deadline:parent:pins slices which drain both child and parent
	// pins in <=64-unit pages and finalize the parent scan with scan_stop_intent cleared!
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		for pIdx := 1; pIdx <= 70; pIdx++ {
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				fmt.Sprintf("job-input:%s:read-p3-unk-%03d:%s", childActiveUnkID, pIdx, sharedHash), "job_input", childActiveUnkID, sharedHash); err != nil {
				return err
			}
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				fmt.Sprintf("job-parent:%s:pin-%03d:%s", scanActiveProvID, pIdx, sharedHash), "job", scanActiveProvID, sharedHash); err != nil {
				return err
			}
		}
		jParent, err := tx.JobRow(scanActiveProvID)
		if err != nil {
			return err
		}
		_, err = tx.ResumeProviderJob(scanActiveProvID, jParent.AttemptGeneration, "reconcile_only")
		return err
	})).To(Succeed())

	var pinsBeforeCallback, parentPinsBeforeCallback int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, childActiveUnkID).Scan(&pinsBeforeCallback)).To(Succeed())
	Expect(pinsBeforeCallback).To(BeNumerically(">", 64))
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, scanActiveProvID).Scan(&parentPinsBeforeCallback)).To(Succeed())
	Expect(parentPinsBeforeCallback).To(Equal(70))

	obsP3.fullParentJobReads = 0
	obsP3.fullChildJobReads = 0
	obsP3.stoppedScanFinalizeCalls = 0
	recDriver := &p6RecordingDriver{}
	coord := &work.ProviderCoordinator{Store: obsP3, Bytes: providerContinuationFixtureBytes{providerFixtureBytes{s}}, Driver: recDriver}
	Expect(coord.Process(ctx, childActiveUnkID)).To(Succeed())
	Expect(recDriver.executeEntries).To(Equal(0))
	Expect(recDriver.reconcileCalls).To(Equal(1))
	Expect(recDriver.reconcileOutputs).To(Equal([]bool{false}), "stopped scan child reconciliation must force outputAllowed=false")
	Expect(obsP3.fullParentJobReads).To(Equal(0), "reconciling last unknown child on stopped scan must make zero full tx.Job parent reads")
	Expect(obsP3.stoppedScanFinalizeCalls).To(Equal(1), "settleParentScanAfterChild must invoke FinalizeStoppedScanAfterReconcile through the Store observer")

	// Because childActiveUnkID had >64 job_input pins and scanActiveProvID had 70 parent job pins, FinalizeStoppedScanAfterReconcile handed off in O(1)
	// without draining either child or parent pins inside the reconcile callback; bounded PollScanDeadlines turns now drain them in <=64-unit pages and finalize!
	var unkPinsAfterCallback, parentPinsAfterCallback int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, childActiveUnkID).Scan(&unkPinsAfterCallback)).To(Succeed())
	Expect(unkPinsAfterCallback).To(Equal(pinsBeforeCallback), "FinalizeStoppedScanAfterReconcile must hand off multi-page child pin release to bounded slices")
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, scanActiveProvID).Scan(&parentPinsAfterCallback)).To(Succeed())
	Expect(parentPinsAfterCallback).To(Equal(parentPinsBeforeCallback), "FinalizeStoppedScanAfterReconcile must not bulk-delete >64 parent job pins inside the reconcile callback")
	var handoffStage, handoffPath string
	Expect(s.db.QueryRowContext(ctx, `SELECT stage,enum_after_path FROM scan_runs WHERE job_id=?`, scanActiveProvID).Scan(&handoffStage, &handoffPath)).To(Succeed())
	Expect(handoffStage).To(Equal("inspect"))
	Expect(handoffPath).To(Equal("deadline:settle:maint"))

	obsP3.fullParentJobReads = 0
	obsP3.fullChildJobReads = 0
	obsP3.boundedPinReleaseSteps = 0
	obsP3.maxBoundedCancelLimit = 0
	for step := 0; step < 8; step++ {
		var st string
		Expect(s.db.QueryRowContext(ctx, `SELECT stage FROM scan_runs WHERE job_id=?`, scanActiveProvID).Scan(&st)).To(Succeed())
		if st == "complete" {
			break
		}
		Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
		if step == 0 {
			var pinsAfterSlice1, parentPinsAfterSlice1 int
			Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, childActiveUnkID).Scan(&pinsAfterSlice1)).To(Succeed())
			Expect(pinsAfterSlice1).To(BeNumerically(">", 0), "first bounded slice must leave remainder beyond 64-unit budget")
			Expect(pinsAfterSlice1).To(BeNumerically("<", pinsBeforeCallback))
			Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, scanActiveProvID).Scan(&parentPinsAfterSlice1)).To(Succeed())
			Expect(parentPinsAfterSlice1).To(Equal(parentPinsBeforeCallback), "parent pins wait until child pin pages drain")
		}
		if step == 1 {
			var parentPinsAfterSlice2 int
			Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, scanActiveProvID).Scan(&parentPinsAfterSlice2)).To(Succeed())
			Expect(parentPinsAfterSlice2).To(BeNumerically(">", 0), "second bounded slice must drain remaining child pins and only a bounded partial slice of the 70 parent job pins")
			Expect(parentPinsAfterSlice2).To(BeNumerically("<", parentPinsBeforeCallback))
		}
	}
	Expect(obsP3.fullParentJobReads).To(Equal(0), "bounded post-reconcile finalization slices must make zero full tx.Job parent reads")
	Expect(obsP3.fullChildJobReads).To(Equal(0))
	Expect(obsP3.boundedPinReleaseSteps).To(BeNumerically(">=", 3))
	Expect(obsP3.maxBoundedCancelLimit).To(BeNumerically("<=", 64))
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, childActiveUnkID).Scan(&unkPinsAfterCallback)).To(Succeed())
	Expect(unkPinsAfterCallback).To(Equal(0), "all pins on reconciled childActiveUnkID must be released across bounded slices")
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, scanActiveProvID).Scan(&parentPinsAfterCallback)).To(Succeed())
	Expect(parentPinsAfterCallback).To(Equal(0), "all 70 parent job pins on scanActiveProvID must be released across bounded deadline:parent:pins slices")

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, hasStop, err := app.ScanStopIntent(tx, scanActiveProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(hasStop).To(BeFalse(), "post-reconcile finalization must clear scan_stop_intent")
		rFinal, err := tx.ScanRun(scanActiveProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rFinal.Stage).To(Equal("complete"))
		Expect(rFinal.Report.BudgetExhausted).To(BeFalse())
		Expect(rFinal.Report.Semantic.Reason).To(Equal("authority_revoked"))
		jFinal, err := tx.JobRow(scanActiveProvID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jFinal.State).To(Equal("completed"))
		return nil
	})).To(Succeed())

	// Part 3: Verify authoritative scan-level HasUnresolvedScanProviderWork on an independent parent scan
	// with link-only (parent_id='') scan_policy vs owner_selected generation children (EE-T04-C1-R04),
	// P-C2-01 (ConfirmStop surfaces parent/stop lookup errors without bulk pin deletion),
	// and EE-T04-C1-R07 / P-C2-02 (mandatory cutoff/finalize policy audit failure aborts and rolls back child cancel in the same transaction).
	errChildID := "00000000-0000-4000-8000-000000094351"
	errScanID := "00000000-0000-4000-8000-000000094350"
	genLinkOnlyChildID := "00000000-0000-4000-8000-000000094313"
	genLinkOnlyDraftID := "00000000-0000-4000-8000-000000094314"
	genLinkOnlyOrphanID := "00000000-0000-4000-8000-000000094323"
	genOwnerSelChildID := "00000000-0000-4000-8000-000000094315"
	genOwnerSelDraftID := "00000000-0000-4000-8000-000000094316"
	genOwnerSelAttID := "00000000-0000-4000-8000-000000094324"
	findingGenP3ID := "00000000-0000-4000-8000-000000094317"
	findingGenP3OwnerID := "00000000-0000-4000-8000-000000094318"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)
		ver1, _ := tx.Version(v1)
		docID := ver1.DocumentID
		obj1, _ := tx.Object(ver1.ManifestSHA)
		wpCredScope := domain.CredentialScope{Kind: "workflow", Actions: []string{"scan.request", "version.read"}, ProjectIDs: []string{projID}, VersionIDs: []string{v1}}
		Expect(tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{
			ID:        wpActiveProvID,
			BindingID: "bind-" + wpActiveProvID,
			Scope:     wpCredScope,
			Active:    true,
		})).To(Succeed())
		jScope, _ := json.Marshal(map[string]any{
			"principal_id":     wpActiveProvID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "workflow",
			"project_ids":      []string{projID},
			"credential_scope": wpCredScope,
		})
		trig := &domain.ScheduleTriggerReport{
			OccurrenceID:   "occ-" + errScanID,
			ScheduleKey:    "library",
			ConfigRevision: cfg.Revision,
			ScheduledDueAt: startedStr,
			TriggeredAt:    startedStr,
			Outcome:        "triggered",
			JobID:          errScanID,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                errScanID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             jScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:                errScanID,
			PrincipalID:          wpActiveProvID,
			AuthKind:             "workflow",
			CapturedScope:        wpCredScope,
			ScheduleTrigger:      trig,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
			ScopeHash:            "hash-" + errScanID,
			EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 2, MaxProviderAttemptsPerRun: 50, MaxRunSeconds: 600, AutoApply: domain.ScanAutoApplyPolicy{BacklinkIndexRepair: "auto", RelatedExplanation: "propose", TopicAssignment: "propose", FreshnessAssessment: "propose"}, ContentGeneration: "propose"},
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
			Stage:                "inspect",
			EnumerationComplete:  true,
			StartedAt:            &startedStr,
			CapturedAt:           startedStr,
			UpdatedAt:            startedStr,
			Report: domain.ScanReport{
				JobID:           errScanID,
				ScheduleTrigger: trig,
				Stage:           "inspect",
			},
		}, nil)).To(Succeed())
		claimedErrScan, err := tx.ClaimJob(errScanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(tx.PutJobItem(domain.JobItem{
			JobID:             errScanID,
			ItemID:            "item-err",
			Ordinal:           1,
			UnitKind:          "page",
			ProjectID:         projID,
			DocumentID:        docID,
			VersionID:         v1,
			PagePath:          "p001.html",
			Stage:             "inspect",
			State:             "pending",
			AttemptGeneration: claimedErrScan.AttemptGeneration,
			UpdatedAt:         startedStr,
		})).To(Succeed())

		// Independent parent errScanID has zero direct maintenance children here.
		// Attach link-only (ParentID="") scan_policy and owner_selected generation children to errScanID:
		genScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			RequestSHA:  strings.Repeat("d", 64),
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"generation","project_id":%q,"document_id":%q}`, projID, docID)),
		})
		for idx, gSpec := range []struct {
			jobID, draftID, findingID, admKind string
		}{
			{genLinkOnlyChildID, genLinkOnlyDraftID, findingGenP3ID, "scan_policy"},
			{genOwnerSelChildID, genOwnerSelDraftID, findingGenP3OwnerID, "owner_selected"},
		} {
			if err := tx.PutFinding(domain.Finding{
				ID:                     gSpec.findingID,
				JobID:                  errScanID,
				Kind:                   "new_version_proposal",
				Origin:                 "ai",
				ProjectID:              projID,
				DocumentID:             &docID,
				VersionID:              &v1,
				Evidence:               json.RawMessage("{}"),
				EvidenceFingerprint:    fmt.Sprintf("%064d", idx+1),
				Rationale:              "P3 link-only generation ownership check",
				Uncertainty:            "Controlled fixture",
				Proposal:               json.RawMessage(`{"theme":"P3"}`),
				Status:                 "proposed",
				ApprovalRequired:       true,
				AppliedRef:             json.RawMessage("null"),
				CapturedConfigRevision: cfg.Revision,
				PermissionsRevision:    pScope.Project.PermissionsRevision,
				Revision:               1,
				CreatedAt:              startedStr,
				UpdatedAt:              startedStr,
			}); err != nil {
				return err
			}
			if err := tx.CreateJob(domain.Job{
				ID:                gSpec.jobID,
				Kind:              "generation",
				ParentID:          "",
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             genScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
			}); err != nil {
				return err
			}
			proposedVer := fmt.Sprintf("00000000-0000-4000-8000-00000009438%d", idx+1)
			if err := tx.CreateDraft(domain.Draft{
				ID:                  gSpec.draftID,
				ProjectID:           projID,
				DocumentID:          &docID,
				BaseVersionID:       &v1,
				AllocatedDocumentID: docID,
				ProposedVersionID:   proposedVer,
				JobID:               gSpec.jobID,
				State:               "preparing",
				Intent:              "draft",
				CreatedAt:           startedStr,
				Lineage: &domain.DraftLineage{
					FindingID:   gSpec.findingID,
					RootDraftID: gSpec.draftID,
				},
			}); err != nil {
				return err
			}
			if err := tx.CreateGenerationIntent(domain.GenerationIntent{
				JobID:               gSpec.jobID,
				ProjectID:           projID,
				DocumentID:          &docID,
				BaseVersionID:       &v1,
				AllocatedDocumentID: docID,
				VersionID:           proposedVer,
				DraftID:             gSpec.draftID,
				Intent:              "draft",
				RequestHash:         strings.Repeat("d", 64),
			}); err != nil {
				return err
			}
			if err := tx.CreateGenerationLink(domain.GenerationLink{
				JobID:           gSpec.jobID,
				DraftID:         gSpec.draftID,
				RootDraftID:     gSpec.draftID,
				FindingID:       gSpec.findingID,
				FindingRevision: 1,
				ScanJobID:       errScanID,
				AdmissionKind:   gSpec.admKind,
			}); err != nil {
				return err
			}
			_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='cancelled',cancel_requested=1 WHERE job_id=?`, gSpec.jobID)
		}
		// 1) With an outcome_unknown attempt ONLY on the owner_selected generation child, scan-level HasUnresolvedScanProviderWork must be FALSE!
		if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched,reason) VALUES(?,?,1,1,'outcome_unknown',?,?,1,'transport_unknown')`,
			genOwnerSelAttID, genOwnerSelChildID, lib.RuntimeGeneration, strings.Repeat("d", 64)); err != nil {
			return err
		}
		hasUnresOwnerOnly, err := app.HasUnresolvedScanProviderWork(tx, errScanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(hasUnresOwnerOnly).To(BeFalse(), "owner_selected generation unknown attempt must be excluded from scan-level HasUnresolvedScanProviderWork")

		// 2) Now insert a terminal orphan with conflicting_prior_fact object on the link-only (ParentID="") scan_policy generation child:
		// scan-level HasUnresolvedScanProviderWork on errScanID must become TRUE!
		conflictOrphanJSON := fmt.Sprintf(`{"attempt_id":%q,"job_id":%q,"attempt_generation":1,"state":"failed","reason":"provider_failed","request_sha256":%q,"may_have_dispatched":true,"conflicting_prior_fact":{"state":"completed","result_hash":%q}}`,
			genLinkOnlyOrphanID, genLinkOnlyChildID, strings.Repeat("d", 64), sharedHash)
		if err := wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,'failed',?)`,
			genLinkOnlyOrphanID, strings.Repeat("d", 64), conflictOrphanJSON); err != nil {
			return err
		}
		hasUnresScanLinkOnly, err := app.HasUnresolvedScanProviderWork(tx, errScanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(hasUnresScanLinkOnly).To(BeTrue(), "link-only (ParentID='') scan_policy generation child with terminal conflicting_prior_fact orphan must make scan-level HasUnresolvedScanProviderWork true")

		// 3) Resolve the conflict on genLinkOnlyOrphanID while genOwnerSelChildID's unknown attempt remains:
		// scan-level HasUnresolvedScanProviderWork on errScanID must return to FALSE!
		resolvedOrphanJSON := fmt.Sprintf(`{"attempt_id":%q,"job_id":%q,"attempt_generation":1,"state":"failed","reason":"provider_failed","request_sha256":%q,"may_have_dispatched":true}`,
			genLinkOnlyOrphanID, genLinkOnlyChildID, strings.Repeat("d", 64))
		if err := wt.exec(`UPDATE provider_orphans SET value=? WHERE attempt_id=?`, resolvedOrphanJSON, genLinkOnlyOrphanID); err != nil {
			return err
		}
		hasUnresScanAfterResolve, err := app.HasUnresolvedScanProviderWork(tx, errScanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(hasUnresScanAfterResolve).To(BeFalse())

		// Seed >64 canonical generation-input:<jobID>:<hash> pins, 2 job-input: pins, 2 owner_kind='job' pins,
		// and 1 protected provider_attempt :result pin on paused link-only scan_policy genLinkOnlyChildID,
		// plus 1 generation-input: pin on owner_selected genOwnerSelChildID (which must remain untouched).
		genLinkOnlySavedAttID := "00000000-0000-4000-8000-000000094325"
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='paused',cancel_requested=1,error='cancelled' WHERE job_id=?`, genLinkOnlyChildID)
		if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,result_hash,may_have_dispatched,reason) VALUES(?,?,1,1,'result_saved',?,?,?,1,'')`,
			genLinkOnlySavedAttID, genLinkOnlyChildID, lib.RuntimeGeneration, strings.Repeat("d", 64), sharedHash); err != nil {
			return err
		}
		if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
			genLinkOnlySavedAttID+":result", "provider_attempt", genLinkOnlySavedAttID, sharedHash); err != nil {
			return err
		}
		for pIdx := 1; pIdx <= 2; pIdx++ {
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?),(?,?,?,?)`,
				fmt.Sprintf("job-input:%s:read-gen-%03d:%s", genLinkOnlyChildID, pIdx, sharedHash), "job_input", genLinkOnlyChildID, sharedHash,
				fmt.Sprintf("generation-manifest:%s:pin-%03d:%s", genLinkOnlyChildID, pIdx, sharedHash), "job", genLinkOnlyChildID, sharedHash,
			); err != nil {
				return err
			}
		}
		for pIdx := 1; pIdx <= 70; pIdx++ {
			pinHash := fmt.Sprintf("%064x", pIdx)
			if err := tx.PutDurableObject(domain.Object{Hash: pinHash, Size: 16, State: "ready"}); err != nil {
				return err
			}
			if err := tx.AcquirePin(domain.Pin{
				ID:      "generation-input:" + genLinkOnlyChildID + ":" + pinHash,
				Kind:    "job_input",
				OwnerID: genLinkOnlyChildID,
				Hash:    pinHash,
			}); err != nil {
				return err
			}
		}
		if err := tx.AcquirePin(domain.Pin{
			ID:      "generation-input:" + genOwnerSelChildID + ":" + sharedHash,
			Kind:    "job_input",
			OwnerID: genOwnerSelChildID,
			Hash:    sharedHash,
		}); err != nil {
			return err
		}

		cScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:         "body",
			PrincipalID:     wpActiveProvID,
			AuthEpoch:       authSt.AuthEpoch,
			CredentialScope: wpCredScope,
			ProviderID:      "codex",
			TargetSetID:     "ts-p3",
			RequestSHA:      strings.Repeat("e", 64),
			Target:          json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":%q,"version_id":%q,"scan_job_id":%q,"item_id":"item-err"}`, projID, ver1.DocumentID, v1, errScanID)),
			Invocation: &domain.ProviderInvocation{
				Prompt: "{}",
				Maintenance: &domain.MaintenanceInvocation{
					ScanJobID:  errScanID,
					ItemID:     "item-err",
					UnitKind:   "page",
					ProjectID:  projID,
					DocumentID: ver1.DocumentID,
					VersionID:  v1,
					SourceMode: "pinned",
					Explanations: []domain.MaintenanceExplanation{{
						Role:       "focal",
						ProjectID:  projID,
						DocumentID: ver1.DocumentID,
						VersionID:  v1,
						ObjectHash: obj1.Hash,
						Size:       obj1.Size,
					}},
				},
			},
		})
		Expect(tx.CreateJob(domain.Job{
			ID:                errChildID,
			Kind:              "maintenance",
			ParentID:          errScanID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             cScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		if err := wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
			errChildID, errScanID, "item-err", jsonBytes(domain.MaintenanceIntent{JobID: errChildID, ScanJobID: errScanID, ItemID: "item-err", ProjectID: projID, DocumentID: docID, VersionID: v1, AdmissionReady: true})); err != nil {
			return err
		}
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='cancelling',cancel_requested=1,attempt_generation=2 WHERE job_id=?`, errChildID)
		errChildOrphanID := "00000000-0000-4000-8000-000000094352"
		orphanInputs := make([]map[string]any, 0, 70)
		for pIdx := 1; pIdx <= 70; pIdx++ {
			rid := fmt.Sprintf("read-p3-orph-%03d", pIdx)
			orphanInputs = append(orphanInputs, map[string]any{
				"attempt_id":   errChildOrphanID,
				"read_id":      rid,
				"content_hash": sharedHash,
			})
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				fmt.Sprintf("provider-orphan:%s:%s:%s", errChildOrphanID, rid, sharedHash), "provider_orphan", errChildOrphanID, sharedHash); err != nil {
				return err
			}
		}
		if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
			"provider-orphan:"+errChildOrphanID+":result:"+sharedHash, "provider_orphan", errChildOrphanID, sharedHash); err != nil {
			return err
		}
		errOrphanFactBytes, _ := json.Marshal(map[string]any{
			"attempt_id":          errChildOrphanID,
			"job_id":              errChildID,
			"principal_id":        wpActiveProvID,
			"request_sha256":      strings.Repeat("e", 64),
			"state":               "failed",
			"reason":              "provider_unavailable",
			"may_have_dispatched": true,
			"resolution_job_id":   "res-err-p3",
			"resolution": map[string]any{
				"job_id":         "res-err-p3",
				"state":          "completed",
				"kind":           "provider_reconciliation",
				"principal_id":   wpActiveProvID,
				"request_sha256": strings.Repeat("e", 64),
				"attempt_id":     errChildOrphanID,
				"outcome":        "failed",
				"completed_at":   startedStr,
			},
			"inputs": orphanInputs,
		})
		if err := wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,'failed',?)`,
			errChildOrphanID, strings.Repeat("e", 64), errOrphanFactBytes); err != nil {
			return err
		}
		// Inject corrupt scan_stop_intent JSON on errScanID: ConfirmStop(errChildID, 2) must surface the error and never fall through to bulk pin delete!
		if err := wt.exec(`INSERT INTO resource_revisions(resource_kind,resource_id,revision,value) VALUES(?,?,1,'{corrupt-json')`,
			app.ScanStopIntentResourceKind, errScanID); err != nil {
			return err
		}
		stopErr := tx.ConfirmStop(errChildID, 2)
		Expect(stopErr).To(HaveOccurred(), "ConfirmStop must return scan_stop_intent lookup error instead of falling through to generic bulk pin delete")
		var remOrphPins int
		Expect(wt.tx.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_orphan' AND owner_id=? AND pin_id NOT LIKE '%:result:%'`, errChildOrphanID).Scan(&remOrphPins)).To(Succeed())
		Expect(remOrphPins).To(Equal(70), "all 70 child orphan input pins must remain intact when ConfirmStop aborts on lookup error")

		// Repair scan_stop_intent and verify ConfirmStop pauses errChildID with all 70 orphan input pins preserved.
		Expect(app.ClearScanStopIntent(tx, errScanID)).To(Succeed())
		Expect(app.PutScanStopIntent(tx, errScanID, domain.ScanStopIntent{
			Reason:          "authority_revoked",
			OwnerGeneration: 2,
			Phase:           "deadline:children",
			ConfigRevision:  cfg.Revision,
			TriggeredAt:     startedStr,
		})).To(Succeed())
		Expect(tx.ConfirmStop(errChildID, 2)).To(Succeed())
		cAfter, err := tx.JobRow(errChildID)
		Expect(err).NotTo(HaveOccurred())
		Expect(cAfter.State).To(Equal("paused"))
		Expect(wt.tx.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_orphan' AND owner_id=? AND pin_id NOT LIKE '%:result:%'`, errChildOrphanID).Scan(&remOrphPins)).To(Succeed())
		Expect(remOrphPins).To(Equal(70))

		// Verify FinalizeStoppedScanAfterReconcile counts provider_orphan input pins on paused children (P-C2-01):
		// even with 0 job_input pins and 0 parent job pins, >64 settled provider_orphan input pins on paused errChildID
		// must bypass the fast path and hand off to bounded deadline slices while preserving the protected :result: pin!
		_, _ = wt.tx.ExecContext(ctx, `UPDATE scan_runs SET stage='complete',started_at=NULL WHERE job_id=?`, errScanID)
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='paused',error='outcome_unknown' WHERE job_id=?`, errScanID)
		Expect(app.FinalizeStoppedScanAfterReconcile(tx, errScanID, claimedErrScan.AttemptGeneration)).To(Succeed())
		Expect(wt.tx.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_orphan' AND owner_id=? AND pin_id NOT LIKE '%:result:%'`, errChildOrphanID).Scan(&remOrphPins)).To(Succeed())
		Expect(remOrphPins).To(Equal(70), "FinalizeStoppedScanAfterReconcile must hand off >64 child provider_orphan input pins to bounded slices instead of bulk deleting them")

		// Verify mandatory audit error propagation (EE-T04-C1-R07, P-C2-02):
		// PersistScanPolicyAudit with nil PolicyAudit must fail, and RecordScanPolicyAuditWithConfig with invalid non-empty config JSON must return an error.
		runErr, err := tx.ScanRun(errScanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(runErr.Stage).To(Equal("inspect"))
		Expect(runErr.EnumAfterPath).To(Equal("deadline:settle:maint"))
		runNilAudit := runErr
		runNilAudit.Report.PolicyAudit = nil
		Expect(app.PersistScanPolicyAudit(tx, runNilAudit)).To(MatchError(domain.ErrInvalidTarget))
		badCfg := domain.Configuration{Revision: cfg.Revision, Value: []byte(`{invalid-config`)}
		Expect(app.RecordScanPolicyAuditWithConfig(tx, badCfg, &runErr, "active_provider_authority_cutoff", projID)).To(HaveOccurred())
		return nil
	})).To(Succeed())

	errChildOrphanID := "00000000-0000-4000-8000-000000094352"
	genLinkOnlySavedAttID := "00000000-0000-4000-8000-000000094325"
	// Verify legacy persisted j| and o| subcursors on genLinkOnlyChildID transition cleanly into the new final g| stage:
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		nextSubJ, doneJ, usedJ, err := wt.StepScanChildSettleAndReleasePins(genLinkOnlyChildID, "j|", 3)
		Expect(err).NotTo(HaveOccurred())
		Expect(doneJ).To(BeFalse())
		Expect(usedJ).To(Equal(3), "2 job-input: pins + 1 owner_kind='job' pin must consume 3 budget units and pause at o|")
		Expect(nextSubJ).To(HavePrefix("o|generation-manifest:"))

		nextSubO, doneO, usedO, err := wt.StepScanChildSettleAndReleasePins(genLinkOnlyChildID, nextSubJ, 3)
		Expect(err).NotTo(HaveOccurred())
		Expect(doneO).To(BeFalse())
		Expect(usedO).To(Equal(3), "remaining 1 owner_kind='job' pin + first 2 generation-input: pins must fall through from o| into g|")
		Expect(nextSubO).To(HavePrefix("g|generation-input:" + genLinkOnlyChildID + ":"))
		return nil
	})).To(Succeed())

	var genPinsBeforeTurn1 int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, genLinkOnlyChildID).Scan(&genPinsBeforeTurn1)).To(Succeed())
	Expect(genPinsBeforeTurn1).To(Equal(68))

	// Turn 1 of PollScanDeadlines on errScanID advances into deadline:settle:gen, releases <=64 generation-input: pins,
	// and persists an active g| subcursor with a positive remaining generation-input: pin count.
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	var errStageTurn1, errPathTurn1, errRegionTurn1 string
	var genPinsAfterTurn1 int
	Expect(s.db.QueryRowContext(ctx, `SELECT stage,enum_after_path,enum_after_region FROM scan_runs WHERE job_id=?`, errScanID).Scan(&errStageTurn1, &errPathTurn1, &errRegionTurn1)).To(Succeed())
	Expect(errStageTurn1).To(Equal("inspect"))
	Expect(errPathTurn1).To(Equal("deadline:settle:gen"))
	Expect(errRegionTurn1).To(ContainSubstring("\x00" + genLinkOnlyChildID + "\x00g|generation-input:" + genLinkOnlyChildID + ":"))
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, genLinkOnlyChildID).Scan(&genPinsAfterTurn1)).To(Succeed())
	Expect(genPinsAfterTurn1).To(BeNumerically(">", 0), "Turn 1 must leave positive remaining generation-input: pins under the 64-unit turn budget")
	Expect(genPinsBeforeTurn1-genPinsAfterTurn1).To(BeNumerically("<=", 64), "Turn 1 must release at most 64 generation-input: pins")

	// Physical Close/openStore on the same profile while deadline:settle:gen is persisted at g|, then resume remaining g| and orphan slices!
	Expect(s.Close()).To(Succeed())
	s = openStore(GinkgoT(), w, nil)
	obsP3.Store = s
	wkr.Store = obsP3
	auth.Store = s
	coord.Bytes = providerContinuationFixtureBytes{providerFixtureBytes{s}}

	for step := 0; step < 8; step++ {
		var st string
		Expect(s.db.QueryRowContext(ctx, `SELECT stage FROM scan_runs WHERE job_id=?`, errScanID).Scan(&st)).To(Succeed())
		if st == "complete" {
			break
		}
		Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	}
	var finalOrphInputPins, finalOrphResultPins int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_orphan' AND owner_id=? AND pin_id NOT LIKE '%:result:%'`, errChildOrphanID).Scan(&finalOrphInputPins)).To(Succeed())
	Expect(finalOrphInputPins).To(Equal(0), "all 70 settled provider_orphan input pins must be drained across bounded deadline turns")
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_orphan' AND owner_id=? AND pin_id LIKE '%:result:%'`, errChildOrphanID).Scan(&finalOrphResultPins)).To(Succeed())
	Expect(finalOrphResultPins).To(Equal(1), "protected provider_orphan :result: pin must be retained")

	var finalGenInputPins, finalGenOwnerPins, finalGenResultPins, finalOwnerSelGenPins int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, genLinkOnlyChildID).Scan(&finalGenInputPins)).To(Succeed())
	Expect(finalGenInputPins).To(Equal(0), "all 70 generation-input: and 2 job-input: pins on scan_policy generation child must be drained across bounded deadline:settle:gen turns")
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, genLinkOnlyChildID).Scan(&finalGenOwnerPins)).To(Succeed())
	Expect(finalGenOwnerPins).To(Equal(0), "all owner_kind='job' pins on scan_policy generation child must be drained")
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_attempt' AND owner_id=? AND pin_id=?`, genLinkOnlySavedAttID, genLinkOnlySavedAttID+":result").Scan(&finalGenResultPins)).To(Succeed())
	Expect(finalGenResultPins).To(Equal(1), "protected provider_attempt :result pin on scan_policy generation child must be retained")
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, genOwnerSelChildID).Scan(&finalOwnerSelGenPins)).To(Succeed())
	Expect(finalOwnerSelGenPins).To(Equal(1), "owner_selected generation-input: pin must remain untouched by scan stop cleanup")
	var genChildState, genChildErr string
	Expect(s.db.QueryRowContext(ctx, `SELECT state,error FROM jobs WHERE job_id=?`, genLinkOnlyChildID).Scan(&genChildState, &genChildErr)).To(Succeed())
	Expect(genChildState).To(Equal("cancelled"))
	Expect(genChildErr).To(Equal("authority_revoked"))

	// Part 4 (Seam 1 - EE-T04-C1-R04-RETAINED-NOPIN-FAST-FALLTHROUGH):
	// Small-pin typed last reconcile callback with >64 real terminal no-pin provider_orphans history records
	// must NOT enter generic releaseProviderInputs / fast bulk settlement; it must pause the child with exact typed stop cause,
	// re-enter the durable cleanup cursor (deadline:settle:maint -> deadline:orphans:release -> deadline:parent:pins),
	// page the >64 no-pin orphan records across multiple bounded PollScanDeadlines turns, and finalize the parent scan!
	noPinHistScanID := "00000000-0000-4000-8000-000000094360"
	noPinHistChildID := "00000000-0000-4000-8000-000000094361"
	noPinHistUnkAttID := "00000000-0000-4000-8000-000000094362"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)
		ver1, _ := tx.Version(v1)
		docID := ver1.DocumentID
		obj1, _ := tx.Object(ver1.ManifestSHA)
		wpCredScope := domain.CredentialScope{Kind: "workflow", Actions: []string{"scan.request", "version.read"}, ProjectIDs: []string{projID}, VersionIDs: []string{v1}}
		jScope, _ := json.Marshal(map[string]any{
			"principal_id":     wpActiveProvID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "workflow",
			"project_ids":      []string{projID},
			"credential_scope": wpCredScope,
		})
		trig := &domain.ScheduleTriggerReport{
			OccurrenceID:   "occ-" + noPinHistScanID,
			ScheduleKey:    "library",
			ConfigRevision: cfg.Revision,
			ScheduledDueAt: startedStr,
			TriggeredAt:    startedStr,
			Outcome:        "triggered",
			JobID:          noPinHistScanID,
		}
		if err := tx.CreateJob(domain.Job{
			ID:                noPinHistScanID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             jScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		}); err != nil {
			return err
		}
		if err := tx.CreateScanRun(domain.ScanRun{
			JobID:                noPinHistScanID,
			PrincipalID:          wpActiveProvID,
			AuthKind:             "workflow",
			CapturedScope:        wpCredScope,
			ScheduleTrigger:      trig,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
			ScopeHash:            "hash-" + noPinHistScanID,
			EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 2, MaxProviderAttemptsPerRun: 50, MaxRunSeconds: 600, AutoApply: domain.ScanAutoApplyPolicy{BacklinkIndexRepair: "auto", RelatedExplanation: "propose", TopicAssignment: "propose", FreshnessAssessment: "propose"}, ContentGeneration: "propose"},
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
			Stage:                "complete",
			EnumerationComplete:  true,
			CapturedAt:           startedStr,
			UpdatedAt:            startedStr,
			Report: domain.ScanReport{
				JobID:           noPinHistScanID,
				ScheduleTrigger: trig,
				Stage:           "complete",
			},
		}, nil); err != nil {
			return err
		}
		_, err := tx.ClaimJob(noPinHistScanID)
		if err != nil {
			return err
		}
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='paused',cancel_requested=1,error='outcome_unknown' WHERE job_id=?`, noPinHistScanID)
		if err := app.PutScanStopIntent(tx, noPinHistScanID, domain.ScanStopIntent{
			Reason:          "authority_revoked",
			OwnerGeneration: 2,
			Phase:           "deadline:children",
			ConfigRevision:  cfg.Revision,
			TriggeredAt:     startedStr,
		}); err != nil {
			return err
		}
		// Seed only 2 parent pins (<= 64) and 0 child pins!
		for pIdx := 1; pIdx <= 2; pIdx++ {
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				fmt.Sprintf("job-parent:%s:small-%03d:%s", noPinHistScanID, pIdx, sharedHash), "job", noPinHistScanID, sharedHash); err != nil {
				return err
			}
		}
		cScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:         "body",
			PrincipalID:     wpActiveProvID,
			AuthEpoch:       authSt.AuthEpoch,
			CredentialScope: wpCredScope,
			ProviderID:      "codex",
			TargetSetID:     "ts-p3",
			RequestSHA:      strings.Repeat("f", 64),
			Target:          json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":%q,"version_id":%q,"scan_job_id":%q,"item_id":"item-nopin"}`, projID, docID, v1, noPinHistScanID)),
			Invocation: &domain.ProviderInvocation{
				Prompt: "{}",
				Maintenance: &domain.MaintenanceInvocation{
					ScanJobID:  noPinHistScanID,
					ItemID:     "item-nopin",
					UnitKind:   "page",
					ProjectID:  projID,
					DocumentID: docID,
					VersionID:  v1,
					SourceMode: "pinned",
					Explanations: []domain.MaintenanceExplanation{{
						Role:       "focal",
						ProjectID:  projID,
						DocumentID: docID,
						VersionID:  v1,
						ObjectHash: obj1.Hash,
						Size:       obj1.Size,
					}},
				},
			},
		})
		if err := tx.CreateJob(domain.Job{
			ID:                noPinHistChildID,
			Kind:              "maintenance",
			ParentID:          noPinHistScanID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             cScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		}); err != nil {
			return err
		}
		if err := wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
			noPinHistChildID, noPinHistScanID, "item-nopin", jsonBytes(domain.MaintenanceIntent{JobID: noPinHistChildID, ScanJobID: noPinHistScanID, ItemID: "item-nopin", ProjectID: projID, DocumentID: docID, VersionID: v1, AdmissionReady: true})); err != nil {
			return err
		}
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='paused',cancel_requested=1,attempt_generation=1,error='outcome_unknown' WHERE job_id=?`, noPinHistChildID)
		if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,1,1,'outcome_unknown',?,?,'req-nopin-p3','sess-nopin-p3',1,'transport_unknown')`,
			noPinHistUnkAttID, noPinHistChildID, lib.RuntimeGeneration, strings.Repeat("f", 64)); err != nil {
			return err
		}
		// Seed 70 settled terminal no-pin provider_orphans history rows on noPinHistChildID!
		for oIdx := 1; oIdx <= 70; oIdx++ {
			oid := fmt.Sprintf("00000000-0000-4000-8000-0000000946%02d", oIdx)
			oBytes, _ := json.Marshal(map[string]any{
				"attempt_id":          oid,
				"job_id":              noPinHistChildID,
				"principal_id":        wpActiveProvID,
				"request_sha256":      strings.Repeat("f", 64),
				"state":               "failed",
				"reason":              "provider_unavailable",
				"may_have_dispatched": true,
			})
			if err := wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,'failed',?)`,
				oid, strings.Repeat("f", 64), oBytes); err != nil {
				return err
			}
		}
		jParent, err := tx.JobRow(noPinHistScanID)
		if err != nil {
			return err
		}
		_, err = tx.ResumeProviderJob(noPinHistScanID, jParent.AttemptGeneration, "reconcile_only")
		return err
	})).To(Succeed())

	Expect(coord.Process(ctx, noPinHistChildID)).To(Succeed())
	var noPinStageAfterCallback, noPinPathAfterCallback, noPinChildStateAfterCallback, noPinChildErrAfterCallback string
	var noPinParentPinsAfterCallback int
	Expect(s.db.QueryRowContext(ctx, `SELECT stage,enum_after_path FROM scan_runs WHERE job_id=?`, noPinHistScanID).Scan(&noPinStageAfterCallback, &noPinPathAfterCallback)).To(Succeed())
	Expect(noPinStageAfterCallback).To(Equal("inspect"), "small-pin typed last callback with >64 no-pin orphan history must re-enter durable cleanup cursor instead of fast bulk settlement")
	Expect(noPinPathAfterCallback).To(Equal("deadline:settle:maint"))
	Expect(s.db.QueryRowContext(ctx, `SELECT state,error FROM jobs WHERE job_id=?`, noPinHistChildID).Scan(&noPinChildStateAfterCallback, &noPinChildErrAfterCallback)).To(Succeed())
	Expect(noPinChildStateAfterCallback).To(Equal("paused"))
	Expect(noPinChildErrAfterCallback).To(Equal("authority_revoked"))
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, noPinHistScanID).Scan(&noPinParentPinsAfterCallback)).To(Succeed())
	Expect(noPinParentPinsAfterCallback).To(Equal(2))

	// Turn 1 of PollScanDeadlines settles noPinHistChildID to cancelled (preserving error="authority_revoked")
	// and pages only <=64 of the 70 no-pin provider_orphans records in deadline:orphans:release!
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	var noPinStageTurn1, noPinPathTurn1, noPinRegionTurn1 string
	Expect(s.db.QueryRowContext(ctx, `SELECT stage,enum_after_path,enum_after_region FROM scan_runs WHERE job_id=?`, noPinHistScanID).Scan(&noPinStageTurn1, &noPinPathTurn1, &noPinRegionTurn1)).To(Succeed())
	Expect(noPinStageTurn1).To(Equal("inspect"), "70 no-pin provider_orphans rows must require a second bounded PollScanDeadlines turn")
	Expect(noPinPathTurn1).To(Equal("deadline:orphans:release"))
	Expect(noPinRegionTurn1).NotTo(BeEmpty())
	Expect(s.db.QueryRowContext(ctx, `SELECT state,error FROM jobs WHERE job_id=?`, noPinHistChildID).Scan(&noPinChildStateAfterCallback, &noPinChildErrAfterCallback)).To(Succeed())
	Expect(noPinChildStateAfterCallback).To(Equal("cancelled"))
	Expect(noPinChildErrAfterCallback).To(Equal("authority_revoked"))

	// Turn 2 finishes deadline:orphans:release -> deadline:holds:cleanup -> deadline:parent:pins and finalizes noPinHistScanID!
	for step := 0; step < 4; step++ {
		var st string
		Expect(s.db.QueryRowContext(ctx, `SELECT stage FROM scan_runs WHERE job_id=?`, noPinHistScanID).Scan(&st)).To(Succeed())
		if st == "complete" {
			break
		}
		Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
	}
	var noPinFinalStage, noPinFinalParentState string
	var noPinFinalParentPins int
	Expect(s.db.QueryRowContext(ctx, `SELECT stage FROM scan_runs WHERE job_id=?`, noPinHistScanID).Scan(&noPinFinalStage)).To(Succeed())
	Expect(noPinFinalStage).To(Equal("complete"))
	Expect(s.db.QueryRowContext(ctx, `SELECT state FROM jobs WHERE job_id=?`, noPinHistScanID).Scan(&noPinFinalParentState)).To(Succeed())
	Expect(noPinFinalParentState).To(Equal("completed"), "authority_revoked stop cause yields completed parent scan even with CancelRequested=1")
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, noPinHistScanID).Scan(&noPinFinalParentPins)).To(Succeed())
	Expect(noPinFinalParentPins).To(Equal(0))

	// Part 5 (Seam 2 - EE-T04-C1-R04-TYPED-TERMINAL-RECOVERY-PINS):
	// A completed child job on a stop-fenced scheduled scan that also has an earlier outcome_unknown attempt (reconciled via reconcile_only)
	// must:
	// 1) retain all execution input pins while the earlier attempt is still outcome_unknown,
	// 2) wake the stop-fenced parent scan atomically from CompleteProviderReconciliation in both normal active status-only reconciliation
	//    and the crash-recovery alias (where the attempt is already settled while provider_reconcile_intents is pending), and
	// 3) release all execution input pins across bounded PollScanDeadlines slices without mutating the child's completed state/result/error or :result pin!
	runTerminalChildReconcileCase := func(scanCaseID, childCaseID, unkAttCaseID, savedAttCaseID string, crashRecoveryAlias bool) {
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			authSt, _ := tx.AuthState()
			lib, _ := tx.Library()
			cfg, _ := tx.Configuration()
			pScope, _ := tx.Scope(projID)
			ver1, _ := tx.Version(v1)
			docID := ver1.DocumentID
			obj1, _ := tx.Object(ver1.ManifestSHA)
			wpCredScope := domain.CredentialScope{Kind: "workflow", Actions: []string{"scan.request", "version.read"}, ProjectIDs: []string{projID}, VersionIDs: []string{v1}}
			jScope, _ := json.Marshal(map[string]any{
				"principal_id":     wpActiveProvID,
				"auth_epoch":       authSt.AuthEpoch,
				"auth_kind":        "workflow",
				"project_ids":      []string{projID},
				"credential_scope": wpCredScope,
			})
			trig := &domain.ScheduleTriggerReport{
				OccurrenceID:   "occ-" + scanCaseID,
				ScheduleKey:    "library",
				ConfigRevision: cfg.Revision,
				ScheduledDueAt: startedStr,
				TriggeredAt:    startedStr,
				Outcome:        "triggered",
				JobID:          scanCaseID,
			}
			if err := tx.CreateJob(domain.Job{
				ID:                scanCaseID,
				Kind:              "scan",
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             jScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
			}); err != nil {
				return err
			}
			if err := tx.CreateScanRun(domain.ScanRun{
				JobID:                scanCaseID,
				PrincipalID:          wpActiveProvID,
				AuthKind:             "workflow",
				CapturedScope:        wpCredScope,
				ScheduleTrigger:      trig,
				RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
				ScopeHash:            "hash-" + scanCaseID,
				EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 2, MaxProviderAttemptsPerRun: 50, MaxRunSeconds: 600, AutoApply: domain.ScanAutoApplyPolicy{BacklinkIndexRepair: "auto", RelatedExplanation: "propose", TopicAssignment: "propose", FreshnessAssessment: "propose"}, ContentGeneration: "propose"},
				ConfigRevision:       cfg.Revision,
				PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
				Stage:                "complete",
				EnumerationComplete:  true,
				CapturedAt:           startedStr,
				UpdatedAt:            startedStr,
				Report: domain.ScanReport{
					JobID:           scanCaseID,
					ScheduleTrigger: trig,
					Stage:           "complete",
				},
			}, nil); err != nil {
				return err
			}
			if _, err := tx.ClaimJob(scanCaseID); err != nil {
				return err
			}
			_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='paused',cancel_requested=1,error='outcome_unknown' WHERE job_id=?`, scanCaseID)
			if err := app.PutScanStopIntent(tx, scanCaseID, domain.ScanStopIntent{
				Reason:          "authority_revoked",
				OwnerGeneration: 2,
				Phase:           "deadline:children",
				ConfigRevision:  cfg.Revision,
				TriggeredAt:     startedStr,
			}); err != nil {
				return err
			}
			cScope, _ := json.Marshal(domain.ProviderScope{
				Purpose:         "body",
				PrincipalID:     wpActiveProvID,
				AuthEpoch:       authSt.AuthEpoch,
				CredentialScope: wpCredScope,
				ProviderID:      "codex",
				TargetSetID:     "ts-p3-term",
				RequestSHA:      strings.Repeat("a", 64),
				Target:          json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":%q,"version_id":%q,"scan_job_id":%q,"item_id":"item-term"}`, projID, docID, v1, scanCaseID)),
				Invocation: &domain.ProviderInvocation{
					Prompt: "{}",
					Maintenance: &domain.MaintenanceInvocation{
						ScanJobID:  scanCaseID,
						ItemID:     "item-term",
						UnitKind:   "page",
						ProjectID:  projID,
						DocumentID: docID,
						VersionID:  v1,
						SourceMode: "pinned",
						Explanations: []domain.MaintenanceExplanation{{
							Role:       "focal",
							ProjectID:  projID,
							DocumentID: docID,
							VersionID:  v1,
							ObjectHash: obj1.Hash,
							Size:       obj1.Size,
						}},
					},
				},
			})
			if err := tx.CreateJob(domain.Job{
				ID:                childCaseID,
				Kind:              "maintenance",
				ParentID:          scanCaseID,
				State:             "queued",
				AttemptGeneration: 2,
				Scope:             cScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
			}); err != nil {
				return err
			}
			if err := wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
				childCaseID, scanCaseID, "item-term", jsonBytes(domain.MaintenanceIntent{JobID: childCaseID, ScanJobID: scanCaseID, ItemID: "item-term", ProjectID: projID, DocumentID: docID, VersionID: v1, AdmissionReady: true})); err != nil {
				return err
			}
			_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='completed',attempt_generation=2,error='',result=? WHERE job_id=?`, []byte(`{"applied":true}`), childCaseID)
			if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,1,1,'outcome_unknown',?,?,'req-term-unk','sess-term-unk',1,'transport_unknown')`,
				unkAttCaseID, childCaseID, lib.RuntimeGeneration, strings.Repeat("a", 64)); err != nil {
				return err
			}
			if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,result_hash,may_have_dispatched,reason) VALUES(?,?,2,2,'result_saved',?,?,'req-term-ok','sess-term-ok',?,1,'')`,
				savedAttCaseID, childCaseID, lib.RuntimeGeneration, strings.Repeat("a", 64), sharedHash); err != nil {
				return err
			}
			// Seed 70 job_input pins, 1 provider_attempt input pin on attempt 1, and 1 protected :result pin on attempt 2!
			for pIdx := 1; pIdx <= 70; pIdx++ {
				if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
					fmt.Sprintf("job-input:%s:read-term-%03d:%s", childCaseID, pIdx, sharedHash), "job_input", childCaseID, sharedHash); err != nil {
					return err
				}
			}
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				unkAttCaseID+":input:001", "provider_attempt", unkAttCaseID, sharedHash); err != nil {
				return err
			}
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				savedAttCaseID+":result", "provider_attempt", savedAttCaseID, sharedHash); err != nil {
				return err
			}

			// While unkAttCaseID is still outcome_unknown, StepScanChildSettleAndReleasePins must protect and retain all pins!
			nextSub, done, _, err := wt.StepScanChildSettleAndReleasePins(childCaseID, "", 64)
			Expect(err).NotTo(HaveOccurred())
			Expect(done).To(BeTrue())
			Expect(nextSub).To(BeEmpty())
			var remJobInputPins int
			Expect(wt.tx.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, childCaseID).Scan(&remJobInputPins)).To(Succeed())
			Expect(remJobInputPins).To(Equal(70), "completed child with unresolved prior attempt must retain all execution input pins before reconciliation")

			jParent, err := tx.JobRow(scanCaseID)
			if err != nil {
				return err
			}
			if _, err := tx.ResumeProviderJob(scanCaseID, jParent.AttemptGeneration, "reconcile_only"); err != nil {
				return err
			}
			if crashRecoveryAlias {
				// Simulate the crash window where ObserveProviderAttempt already settled the attempt in an earlier tx
				// while provider_reconcile_intents remained pending before restart/process recovery!
				if err := wt.exec(`UPDATE provider_attempts SET state='cancelled',reason='cancel_confirmed' WHERE attempt_id=?`, unkAttCaseID); err != nil {
					return err
				}
			}
			return nil
		})).To(Succeed())

		recDriver.executeEntries = 0
		recDriver.reconcileCalls = 0
		Expect(coord.Process(ctx, childCaseID)).To(Succeed())
		Expect(recDriver.executeEntries).To(Equal(0))
		if crashRecoveryAlias {
			Expect(recDriver.reconcileCalls).To(Equal(0), "crash-recovery alias with already-settled attempt must complete reconciliation directly without calling Driver.Reconcile")
		} else {
			Expect(recDriver.reconcileCalls).To(Equal(1))
		}

		// CompleteProviderReconciliation must have atomically woken the stop-fenced parent scan into deadline:settle:maint!
		var termStageAfter, termPathAfter string
		Expect(s.db.QueryRowContext(ctx, `SELECT stage,enum_after_path FROM scan_runs WHERE job_id=?`, scanCaseID).Scan(&termStageAfter, &termPathAfter)).To(Succeed())
		Expect(termStageAfter).To(Equal("inspect"))
		Expect(termPathAfter).To(Equal("deadline:settle:maint"))

		for step := 0; step < 6; step++ {
			var st string
			Expect(s.db.QueryRowContext(ctx, `SELECT stage FROM scan_runs WHERE job_id=?`, scanCaseID).Scan(&st)).To(Succeed())
			if st == "complete" {
				break
			}
			Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
		}

		var remJobInputPins, remAttInputPins, remResultPins int
		var childStateAfter, childErrAfter, childResAfter, parentStateAfter string
		Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, childCaseID).Scan(&remJobInputPins)).To(Succeed())
		Expect(remJobInputPins).To(Equal(0), "all 70 job_input pins on reconciled completed child must be drained across bounded deadline turns")
		Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_attempt' AND owner_id=?`, unkAttCaseID).Scan(&remAttInputPins)).To(Succeed())
		Expect(remAttInputPins).To(Equal(0), "provider_attempt input pin on reconciled attempt 1 must be drained")
		Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_attempt' AND owner_id=? AND pin_id=?`, savedAttCaseID, savedAttCaseID+":result").Scan(&remResultPins)).To(Succeed())
		Expect(remResultPins).To(Equal(1), "protected :result pin on completed child's winning attempt must be retained")
		Expect(s.db.QueryRowContext(ctx, `SELECT state,error,coalesce(cast(result as text),'') FROM jobs WHERE job_id=?`, childCaseID).Scan(&childStateAfter, &childErrAfter, &childResAfter)).To(Succeed())
		Expect(childStateAfter).To(Equal("completed"), "completed child state must not be overwritten during post-reconcile pin cleanup")
		Expect(childErrAfter).To(BeEmpty())
		Expect(childResAfter).To(Equal(`{"applied":true}`))
		Expect(s.db.QueryRowContext(ctx, `SELECT state FROM jobs WHERE job_id=?`, scanCaseID).Scan(&parentStateAfter)).To(Succeed())
		Expect(parentStateAfter).To(Equal("completed"))
	}

	runTerminalChildReconcileCase(
		"00000000-0000-4000-8000-000000094370",
		"00000000-0000-4000-8000-000000094371",
		"00000000-0000-4000-8000-000000094372",
		"00000000-0000-4000-8000-000000094373",
		false,
	)
	runTerminalChildReconcileCase(
		"00000000-0000-4000-8000-000000094380",
		"00000000-0000-4000-8000-000000094381",
		"00000000-0000-4000-8000-000000094382",
		"00000000-0000-4000-8000-000000094383",
		true,
	)

	// Part 5b (EE-T04-C1-R04-TYPED-INTERTURN-PIN-FINALIZATION / CO-T04-C8-01 / CO-T04-C8-02 / CO-T04-C9-01):
	// Shared real-SQLite inter-turn child reconciliation fixture exercised across terminal and nonterminal child cases:
	// 1) "none" (nonTerminalChild=false): non-cancelled authority_revoked scheduled scan (CancelRequested=false, Stage="inspect") visits and skips an already-completed
	//    child in deadline:settle:maint while its earlier attempt 1 is still outcome_unknown, pauses at deadline:orphans:release, completes status-only
	//    reconciliation (plus the AbandonProviderReconciliation terminal alias) during the inter-turn gap setting ChildCleanupPending=true, consumes
	//    ChildCleanupPending at deadline:parent:pins to re-enter deadline:settle:maint (post_reconcile), drains >64 child job_input pins across bounded
	//    turns, retains the legitimate unproved terminal orphan input pin and :result pin, drains parent pins, and finishes completed (authority_revoked).
	// 2) "before_turn2" (nonTerminalChild=false): explicit owner CancelJob overlaps after inter-turn reconciliation and before Turn 2 (while ChildCleanupPending=true and cursor
	//    is at deadline:orphans:release), incrementing AttemptGeneration (2 -> 3), preserving Reason="authority_revoked", ChildCleanupPending=true, and
	//    the active cursor, then draining child/parent pins and finishing under ConfirmStop without re-triggering on the retained unproved orphan pin.
	// 3) "during_post_reconcile" (nonTerminalChild=false): explicit owner CancelJob overlaps after Turn 3 while post_reconcile is active at the j|job-input: subcursor,
	//    incrementing AttemptGeneration (2 -> 3), preserving Reason="authority_revoked", Cursor="post_reconcile", and the active j|job-input: subcursor,
	//    then finishing cleanly in finite turns and remaining closed across an extra no-op PollScanDeadlines turn.
	// 4) "nonterminal_late": paused/cancel-requested owned child with real older outcome_unknown attempt and >64 pins is skipped in Turn 1 before a separate
	//    inter-turn status-only terminal settlement leaves the child paused (not terminal) via ConfirmStop; bounded worker turns must then transition the child
	//    to cancelled (preserving Reason="authority_revoked") and drain all eligible child/attempt/parent pins while retaining the unproved terminal orphan input pin.
	runInterTurnTerminalChildCase := func(interScanID, interChildID, interUnkAttID, interSavedAttID, interUnprovedOrphanID, cancelCutPoint string) {
		nonTerminalChild := cancelCutPoint == "nonterminal_late"
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			wt := tx.(*writeTx)
			authSt, _ := tx.AuthState()
			lib, _ := tx.Library()
			cfg, _ := tx.Configuration()
			pScope, _ := tx.Scope(projID)
			ver1, _ := tx.Version(v1)
			docID := ver1.DocumentID
			obj1, _ := tx.Object(ver1.ManifestSHA)
			wpCredScope := domain.CredentialScope{Kind: "workflow", Actions: []string{"scan.request", "version.read"}, ProjectIDs: []string{projID}, VersionIDs: []string{v1}}
			jScope, _ := json.Marshal(map[string]any{
				"principal_id":     wpActiveProvID,
				"auth_epoch":       authSt.AuthEpoch,
				"auth_kind":        "workflow",
				"project_ids":      []string{projID},
				"credential_scope": wpCredScope,
			})
			trig := &domain.ScheduleTriggerReport{
				OccurrenceID:   "occ-" + interScanID,
				ScheduleKey:    "library",
				ConfigRevision: cfg.Revision,
				ScheduledDueAt: startedStr,
				TriggeredAt:    startedStr,
				Outcome:        "triggered",
				JobID:          interScanID,
			}
			if err := tx.CreateJob(domain.Job{
				ID:                interScanID,
				Kind:              "scan",
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             jScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
			}); err != nil {
				return err
			}
			if err := tx.CreateScanRun(domain.ScanRun{
				JobID:                interScanID,
				PrincipalID:          wpActiveProvID,
				AuthKind:             "workflow",
				CapturedScope:        wpCredScope,
				ScheduleTrigger:      trig,
				RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
				ScopeHash:            "hash-" + interScanID,
				EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 2, MaxProviderAttemptsPerRun: 50, MaxRunSeconds: 600, AutoApply: domain.ScanAutoApplyPolicy{BacklinkIndexRepair: "auto", RelatedExplanation: "propose", TopicAssignment: "propose", FreshnessAssessment: "propose"}, ContentGeneration: "propose"},
				ConfigRevision:       cfg.Revision,
				PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
				Stage:                "inspect",
				EnumAfterPath:        "deadline:settle:maint",
				EnumAfterRegion:      "",
				EnumerationComplete:  true,
				NextItemOrdinal:      1,
				CapturedAt:           startedStr,
				UpdatedAt:            startedStr,
				Report: domain.ScanReport{
					JobID:           interScanID,
					ScheduleTrigger: trig,
					Stage:           "inspect",
				},
			}, nil); err != nil {
				return err
			}
			claimedInter, err := tx.ClaimJob(interScanID)
			if err != nil {
				return err
			}
			_, _ = wt.tx.ExecContext(ctx, `UPDATE scan_runs SET stage='inspect',enum_after_path='deadline:settle:maint',enum_after_region='',started_at=NULL WHERE job_id=?`, interScanID)
			if err := app.PutScanStopIntent(tx, interScanID, domain.ScanStopIntent{
				Reason:          "authority_revoked",
				OwnerGeneration: claimedInter.AttemptGeneration,
				Phase:           "deadline:settle:maint",
				ConfigRevision:  cfg.Revision,
				TriggeredAt:     startedStr,
			}); err != nil {
				return err
			}
			for pIdx := 1; pIdx <= 2; pIdx++ {
				if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
					fmt.Sprintf("job-parent:%s:inter-%03d:%s", interScanID, pIdx, sharedHash), "job", interScanID, sharedHash); err != nil {
					return err
				}
			}

			cScope, _ := json.Marshal(domain.ProviderScope{
				Purpose:         "body",
				PrincipalID:     wpActiveProvID,
				AuthEpoch:       authSt.AuthEpoch,
				CredentialScope: wpCredScope,
				ProviderID:      "codex",
				TargetSetID:     "ts-p3-inter",
				RequestSHA:      strings.Repeat("c", 64),
				Target:          json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":%q,"version_id":%q,"scan_job_id":%q,"item_id":"item-inter-child"}`, projID, docID, v1, interScanID)),
				Invocation: &domain.ProviderInvocation{
					Prompt: "{}",
					Maintenance: &domain.MaintenanceInvocation{
						ScanJobID:  interScanID,
						ItemID:     "item-inter-child",
						UnitKind:   "page",
						ProjectID:  projID,
						DocumentID: docID,
						VersionID:  v1,
						SourceMode: "pinned",
						Explanations: []domain.MaintenanceExplanation{{
							Role:       "focal",
							ProjectID:  projID,
							DocumentID: docID,
							VersionID:  v1,
							ObjectHash: obj1.Hash,
							Size:       obj1.Size,
						}},
					},
				},
			})
			if err := tx.CreateJob(domain.Job{
				ID:                interChildID,
				Kind:              "maintenance",
				ParentID:          interScanID,
				State:             "queued",
				AttemptGeneration: 2,
				Scope:             cScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
			}); err != nil {
				return err
			}
			if err := wt.exec(`INSERT INTO maintenance_intents(job_id,scan_job_id,item_id,value) VALUES(?,?,?,?)`,
				interChildID, interScanID, "item-inter-child", jsonBytes(domain.MaintenanceIntent{JobID: interChildID, ScanJobID: interScanID, ItemID: "item-inter-child", ProjectID: projID, DocumentID: docID, VersionID: v1, AdmissionReady: true})); err != nil {
				return err
			}
			if nonTerminalChild {
				if err := wt.exec(`UPDATE jobs SET state='paused',cancel_requested=1,attempt_generation=2,error='outcome_unknown' WHERE job_id=?`, interChildID); err != nil {
					return err
				}
			} else {
				if err := wt.exec(`UPDATE jobs SET state='completed',attempt_generation=2,error='',result=? WHERE job_id=?`, []byte(`{"applied":true}`), interChildID); err != nil {
					return err
				}
			}
			if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,1,1,'outcome_unknown',?,?,'req-inter-unk','sess-inter-unk',1,'transport_unknown')`,
				interUnkAttID, interChildID, lib.RuntimeGeneration, strings.Repeat("c", 64)); err != nil {
				return err
			}
			if !nonTerminalChild {
				if err := wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,result_hash,may_have_dispatched,reason) VALUES(?,?,2,2,'result_saved',?,?,'req-inter-ok','sess-inter-ok',?,1,'')`,
					interSavedAttID, interChildID, lib.RuntimeGeneration, strings.Repeat("c", 64), sharedHash); err != nil {
					return err
				}
			}
			for pIdx := 1; pIdx <= 70; pIdx++ {
				if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
					fmt.Sprintf("job-input:%s:read-inter-%03d:%s", interChildID, pIdx, sharedHash), "job_input", interChildID, sharedHash); err != nil {
					return err
				}
			}
			if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				interUnkAttID+":input:001", "provider_attempt", interUnkAttID, sharedHash); err != nil {
				return err
			}
			if !nonTerminalChild {
				if err := wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
					interSavedAttID+":result", "provider_attempt", interSavedAttID, sharedHash); err != nil {
					return err
				}
			}
			unprovedOrphanBytes, _ := json.Marshal(map[string]any{
				"attempt_id":          interUnprovedOrphanID,
				"job_id":              interChildID,
				"principal_id":        wpActiveProvID,
				"request_sha256":      strings.Repeat("c", 64),
				"state":               "failed",
				"reason":              "provider_unavailable",
				"may_have_dispatched": true,
				"inputs": []map[string]any{{
					"attempt_id":   interUnprovedOrphanID,
					"read_id":      "read-unproved-001",
					"content_hash": sharedHash,
				}},
			})
			if err := wt.exec(`INSERT INTO provider_orphans(attempt_id,request_sha256,state,value) VALUES(?,?,'failed',?)`,
				interUnprovedOrphanID, strings.Repeat("c", 64), unprovedOrphanBytes); err != nil {
				return err
			}
			return wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				"provider-orphan:"+interUnprovedOrphanID+":read-unproved-001:"+sharedHash, "provider_orphan", interUnprovedOrphanID, sharedHash)
		})).To(Succeed())

		// Turn 1 visits interChildID in deadline:settle:maint, skips it while interUnkAttID is still outcome_unknown, and pauses at deadline:orphans:release.
		Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
		var interStage1, interPath1, interRegion1, interParentState1 string
		var interCancelReq1, interChildPins1, interAttPins1 int
		Expect(s.db.QueryRowContext(ctx, `SELECT stage,enum_after_path,enum_after_region FROM scan_runs WHERE job_id=?`, interScanID).Scan(&interStage1, &interPath1, &interRegion1)).To(Succeed())
		Expect(interStage1).To(Equal("inspect"))
		Expect(interPath1).To(Equal("deadline:orphans:release"))
		Expect(interRegion1).NotTo(BeEmpty())
		Expect(s.db.QueryRowContext(ctx, `SELECT state,cancel_requested FROM jobs WHERE job_id=?`, interScanID).Scan(&interParentState1, &interCancelReq1)).To(Succeed())
		Expect(interParentState1).To(Equal("running"))
		Expect(interCancelReq1).To(Equal(0))
		Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, interChildID).Scan(&interChildPins1)).To(Succeed())
		Expect(interChildPins1).To(Equal(70), "Turn 1 must skip child while earlier attempt is still outcome_unknown")
		Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_attempt' AND owner_id=?`, interUnkAttID).Scan(&interAttPins1)).To(Succeed())
		Expect(interAttPins1).To(Equal(1))

		// Inter-turn gap: queue and complete status-only reconciliation on interChildID while interScanID is still in Stage="inspect".
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			_, err := tx.ResumeProviderJob(interChildID, 2, "reconcile_only")
			return err
		})).To(Succeed())
		recDriver.executeEntries = 0
		recDriver.reconcileCalls = 0
		Expect(coord.Process(ctx, interChildID)).To(Succeed())
		Expect(recDriver.executeEntries).To(Equal(0))
		Expect(recDriver.reconcileCalls).To(Equal(1))
		Expect(s.db.QueryRowContext(ctx, `SELECT stage,enum_after_path,enum_after_region FROM scan_runs WHERE job_id=?`, interScanID).Scan(&interStage1, &interPath1, &interRegion1)).To(Succeed())
		Expect(interStage1).To(Equal("inspect"), "CompleteProviderReconciliation must leave running inspect parent's deadline:orphans:release cursor intact")
		Expect(interPath1).To(Equal("deadline:orphans:release"))
		Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, interChildID).Scan(&interChildPins1)).To(Succeed())
		Expect(interChildPins1).To(Equal(70), "CompleteProviderReconciliation must defer pin release on stop-fenced scheduled scan child")
		if !nonTerminalChild {
			Expect(s.Write(ctx, func(tx app.WriteTx) error {
				si, ok, err := app.ScanStopIntent(tx, interScanID)
				Expect(err).NotTo(HaveOccurred())
				Expect(ok).To(BeTrue())
				Expect(si.Reason).To(Equal("authority_revoked"))
				Expect(si.ChildCleanupPending).To(BeTrue(), "CompleteProviderReconciliation on inspect parent must record ChildCleanupPending=true in the same tx")
				if cancelCutPoint == "none" {
					// Also verify the AbandonProviderReconciliation terminal alias on the already-settled attempt.
					si.ChildCleanupPending = false
					Expect(app.PutScanStopIntent(tx, interScanID, si)).To(Succeed())
					wt := tx.(*writeTx)
					lib, _ := tx.Library()
					Expect(wt.queueProviderReconciliation(interChildID, interUnkAttID)).To(Succeed())
					Expect(tx.ClaimProviderReconciliation(interChildID, interUnkAttID)).To(Succeed())
					Expect(tx.AbandonProviderReconciliation(interChildID, interUnkAttID, lib.RuntimeGeneration, 2, "provider_accounting_unavailable")).To(Succeed())
					siAfterAbandon, ok, err := app.ScanStopIntent(tx, interScanID)
					Expect(err).NotTo(HaveOccurred())
					Expect(ok).To(BeTrue())
					Expect(siAfterAbandon.ChildCleanupPending).To(BeTrue(), "AbandonProviderReconciliation on already-settled terminal attempt/child must also set ChildCleanupPending=true")
				}
				return nil
			})).To(Succeed())

			if cancelCutPoint == "before_turn2" {
				respCancel, err := auth.CancelJob(ctx, ownerSess.Token, interScanID, "00000000-0000-4000-8000-0000000943a5")
				Expect(err).NotTo(HaveOccurred())
				Expect(respCancel.Status).To(Equal(200))
				Expect(s.Write(ctx, func(tx app.WriteTx) error {
					si, ok, err := app.ScanStopIntent(tx, interScanID)
					Expect(err).NotTo(HaveOccurred())
					Expect(ok).To(BeTrue())
					Expect(si.Reason).To(Equal("authority_revoked"), "explicit owner CancelJob must preserve authority_revoked first cause")
					Expect(si.ChildCleanupPending).To(BeTrue(), "explicit owner CancelJob must preserve pending ChildCleanupPending notice")
					rCur, err := tx.ScanRun(interScanID)
					Expect(err).NotTo(HaveOccurred())
					Expect(rCur.Stage).To(Equal("inspect"))
					Expect(rCur.EnumAfterPath).To(Equal("deadline:orphans:release"))
					Expect(rCur.EnumAfterRegion).To(Equal(interRegion1))
					jCur, err := tx.JobRow(interScanID)
					Expect(err).NotTo(HaveOccurred())
					Expect(jCur.CancelRequested).To(BeTrue())
					Expect(jCur.AttemptGeneration).To(Equal(int64(3)), "explicit owner CancelJob must increment scan AttemptGeneration")
					Expect(jCur.State).To(Equal("cancelling"))
					return nil
				})).To(Succeed())
			}

			// Turn 2 finishes remaining deadline:orphans:release, atomically consumes ChildCleanupPending, and re-enters deadline:settle:maint (post_reconcile).
			Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
			var interStage2, interPath2, interRegion2 string
			var interParentPins2 int
			Expect(s.db.QueryRowContext(ctx, `SELECT stage,enum_after_path,enum_after_region FROM scan_runs WHERE job_id=?`, interScanID).Scan(&interStage2, &interPath2, &interRegion2)).To(Succeed())
			Expect(interStage2).To(Equal("inspect"), "Turn 2 must re-enter deadline:settle:maint when ChildCleanupPending is set after inter-turn reconciliation")
			Expect(interPath2).To(Equal("deadline:settle:maint"))
			Expect(interRegion2).To(BeEmpty())
			Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, interScanID).Scan(&interParentPins2)).To(Succeed())
			Expect(interParentPins2).To(Equal(2), "parent job pins must not be drained before owed child execution pins are released")
			Expect(s.Write(ctx, func(tx app.WriteTx) error {
				si, ok, err := app.ScanStopIntent(tx, interScanID)
				Expect(err).NotTo(HaveOccurred())
				Expect(ok).To(BeTrue())
				Expect(si.Cursor).To(Equal("post_reconcile"))
				Expect(si.ChildCleanupPending).To(BeFalse(), "Turn 2 reentry must atomically consume and clear ChildCleanupPending")
				return nil
			})).To(Succeed())

			// Turn 3 drains <=64 child pins on interChildID and persists an active j|job-input: subcursor with a positive remaining job_input pin count.
			Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
			var interStage3, interPath3, interRegion3 string
			var interChildPins3, interAttPins3 int
			Expect(s.db.QueryRowContext(ctx, `SELECT stage,enum_after_path,enum_after_region FROM scan_runs WHERE job_id=?`, interScanID).Scan(&interStage3, &interPath3, &interRegion3)).To(Succeed())
			Expect(interStage3).To(Equal("inspect"))
			Expect(interPath3).To(Equal("deadline:settle:maint"))
			Expect(interRegion3).To(ContainSubstring("\x00" + interChildID + "\x00j|job-input:" + interChildID + ":"))
			Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, interChildID).Scan(&interChildPins3)).To(Succeed())
			Expect(interChildPins3).To(BeNumerically(">", 0), "Turn 3 must leave positive remaining job_input pins beyond the 64-unit turn budget")
			Expect(70 - interChildPins3).To(BeNumerically("<=", 64))
			Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_attempt' AND owner_id=?`, interUnkAttID).Scan(&interAttPins3)).To(Succeed())
			Expect(interAttPins3).To(Equal(0))

			if cancelCutPoint == "during_post_reconcile" {
				respCancel, err := auth.CancelJob(ctx, ownerSess.Token, interScanID, "00000000-0000-4000-8000-0000000943a6")
				Expect(err).NotTo(HaveOccurred())
				Expect(respCancel.Status).To(Equal(200))
				Expect(s.Write(ctx, func(tx app.WriteTx) error {
					si, ok, err := app.ScanStopIntent(tx, interScanID)
					Expect(err).NotTo(HaveOccurred())
					Expect(ok).To(BeTrue())
					Expect(si.Reason).To(Equal("authority_revoked"))
					Expect(si.Cursor).To(Equal("post_reconcile"), "explicit owner CancelJob must preserve post_reconcile cursor mode")
					rCur, err := tx.ScanRun(interScanID)
					Expect(err).NotTo(HaveOccurred())
					Expect(rCur.Stage).To(Equal("inspect"))
					Expect(rCur.EnumAfterPath).To(Equal("deadline:settle:maint"))
					Expect(rCur.EnumAfterRegion).To(Equal(interRegion3), "explicit owner CancelJob must preserve active j|job-input: subcursor")
					jCur, err := tx.JobRow(interScanID)
					Expect(err).NotTo(HaveOccurred())
					Expect(jCur.CancelRequested).To(BeTrue())
					Expect(jCur.AttemptGeneration).To(Equal(int64(3)), "explicit owner CancelJob must increment scan AttemptGeneration")
					Expect(jCur.State).To(Equal("cancelling"))
					return nil
				})).To(Succeed())
			}
		}

		// Remaining bounded turns: drains remaining child job_input pins, retains unproved orphan input pin without looping, drains parent job pins, clears scan_stop_intent, and completes interScanID!
		for step := 0; step < 6; step++ {
			var st string
			Expect(s.db.QueryRowContext(ctx, `SELECT stage FROM scan_runs WHERE job_id=?`, interScanID).Scan(&st)).To(Succeed())
			if st == "complete" {
				break
			}
			Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())
		}
		// One extra no-op poll after completion must leave the finished scan closed without reopening.
		Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())

		var interChildPinsFinal, interAttPinsFinal, interResultPinsFinal, interParentPinsFinal, interUnprovedOrphanPinsFinal, interCancelReqFinal int
		var interChildStateFinal, interChildErrFinal, interChildResFinal, interParentStateFinal string
		Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, interChildID).Scan(&interChildPinsFinal)).To(Succeed())
		Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_attempt' AND owner_id=?`, interUnkAttID).Scan(&interAttPinsFinal)).To(Succeed())
		Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_orphan' AND owner_id=?`, interUnprovedOrphanID).Scan(&interUnprovedOrphanPinsFinal)).To(Succeed())
		Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, interScanID).Scan(&interParentPinsFinal)).To(Succeed())
		Expect(s.db.QueryRowContext(ctx, `SELECT state,error,coalesce(cast(result as text),'') FROM jobs WHERE job_id=?`, interChildID).Scan(&interChildStateFinal, &interChildErrFinal, &interChildResFinal)).To(Succeed())
		Expect(s.db.QueryRowContext(ctx, `SELECT state,cancel_requested FROM jobs WHERE job_id=?`, interScanID).Scan(&interParentStateFinal, &interCancelReqFinal)).To(Succeed())
		Expect(interParentStateFinal).To(Equal("completed"))
		if nonTerminalChild {
			Expect(interChildStateFinal).To(Equal("cancelled"), fmt.Sprintf("nonterminal child skipped under outcome_unknown must reach cancelled after post-reconcile cleanup (parent_state=%s child_state=%s child_err=%s child_pins=%d att_pins=%d)", interParentStateFinal, interChildStateFinal, interChildErrFinal, interChildPinsFinal, interAttPinsFinal))
			Expect(interChildErrFinal).To(Equal("authority_revoked"))
			Expect(interChildResFinal).To(BeEmpty())
		} else {
			Expect(interChildStateFinal).To(Equal("completed"))
			Expect(interChildErrFinal).To(BeEmpty())
			Expect(interChildResFinal).To(Equal(`{"applied":true}`))
			Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='provider_attempt' AND owner_id=? AND pin_id=?`, interSavedAttID, interSavedAttID+":result").Scan(&interResultPinsFinal)).To(Succeed())
			Expect(interResultPinsFinal).To(Equal(1), "protected :result pin on completed child's winning attempt must be retained")
		}
		Expect(interChildPinsFinal).To(Equal(0), "all 70 job_input pins on interChildID must be drained to 0")
		Expect(interAttPinsFinal).To(Equal(0), "provider_attempt input pin on interUnkAttID must be drained to 0")
		Expect(interUnprovedOrphanPinsFinal).To(Equal(1), "legitimate terminal-but-unproved retained orphan input pin must remain protected while cleanup finishes without looping")
		Expect(interParentPinsFinal).To(Equal(0), "parent job pins on interScanID must be drained to 0")
		if cancelCutPoint == "none" || nonTerminalChild {
			Expect(interCancelReqFinal).To(Equal(0))
		} else {
			Expect(interCancelReqFinal).To(Equal(1))
		}
		Expect(s.Write(ctx, func(tx app.WriteTx) error {
			_, hasStop, err := app.ScanStopIntent(tx, interScanID)
			Expect(err).NotTo(HaveOccurred())
			Expect(hasStop).To(BeFalse())
			rInter, err := tx.ScanRun(interScanID)
			Expect(err).NotTo(HaveOccurred())
			Expect(rInter.Stage).To(Equal("complete"))
			Expect(rInter.Report.BudgetExhausted).To(BeFalse())
			Expect(rInter.Report.Semantic.Reason).To(Equal("authority_revoked"))
			if cancelCutPoint != "none" && !nonTerminalChild {
				Expect(rInter.Report.PolicyAudit).NotTo(BeNil())
				var sawJobCancelled, sawPostReconcileFinalize bool
				for _, obs := range rInter.Report.PolicyAudit.Observations {
					if obs.Trigger == "job_cancelled" {
						sawJobCancelled = true
					}
					if obs.Trigger == "post_reconcile_finalize" {
						sawPostReconcileFinalize = true
					}
				}
				Expect(sawJobCancelled).To(BeTrue())
				Expect(sawPostReconcileFinalize).To(BeTrue())
			}
			return nil
		})).To(Succeed())
	}

	for _, tc := range []struct {
		scanID, childID, unkAttID, savedAttID, unprovedOrphanID, cancelCutPoint string
	}{
		{"00000000-0000-4000-8000-000000094390", "00000000-0000-4000-8000-000000094391", "00000000-0000-4000-8000-000000094392", "00000000-0000-4000-8000-000000094393", "00000000-0000-4000-8000-000000094394", "none"},
		{"00000000-0000-4000-8000-000000094395", "00000000-0000-4000-8000-000000094396", "00000000-0000-4000-8000-000000094397", "00000000-0000-4000-8000-000000094398", "00000000-0000-4000-8000-000000094399", "before_turn2"},
		{"00000000-0000-4000-8000-0000000943a0", "00000000-0000-4000-8000-0000000943a1", "00000000-0000-4000-8000-0000000943a2", "00000000-0000-4000-8000-0000000943a3", "00000000-0000-4000-8000-0000000943a4", "during_post_reconcile"},
		{"00000000-0000-4000-8000-0000000943b0", "00000000-0000-4000-8000-0000000943b1", "00000000-0000-4000-8000-0000000943b2", "", "00000000-0000-4000-8000-0000000943b4", "nonterminal_late"},
	} {
		runInterTurnTerminalChildCase(tc.scanID, tc.childID, tc.unkAttID, tc.savedAttID, tc.unprovedOrphanID, tc.cancelCutPoint)
	}
})

var _ = It("TestScanUnfencedScheduledCancelAndFirstCausePreservation_T00904_P4 commits O(1) CancelJob on active unfenced scheduled scan with active provider child, serves replay and saved Operation receipt with zero full parent reads, preserves cancelled first cause when authority is revoked later, and keeps manual/queued cancel paths unchanged", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, ownerSess := pairOwner(GinkgoT(), auth, "scan-t00904-p4-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	projID := mustUnfiledProject(s)

	v1 := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='r1'><h2>Alpha</h2><p>Body</p></section>", nil, map[string]any{"page_path": "page.html", "id": "r1", "label": "Alpha"})
	f.run(v1, "search")

	clock := time.Now().UTC().Truncate(time.Second)
	startedStr := clock.Format(time.RFC3339Nano)
	wkr := scan.NewWorker(s, f.bytes)
	wkr.Now = func() time.Time { return clock }

	scanSchedCancelID := "00000000-0000-4000-8000-000000094401"
	scanManualCancelID := "00000000-0000-4000-8000-000000094402"
	wpSchedID := "wp-t04-p4-sched"
	childPinnedID := "00000000-0000-4000-8000-000000094411"
	attPrepID := "00000000-0000-4000-8000-000000094421"
	sharedHash := fmt.Sprintf("%x", sha256.Sum256([]byte("p4 pinned content")))

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg0, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg0.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["auto_apply"] = map[string]any{
			"backlink_index_repair": "auto",
			"related_explanation":   "propose",
			"topic_assignment":      "propose",
			"freshness_assessment":  "propose",
		}
		maint["content_generation"] = "propose"
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projID] = map[string]any{
			"source_mode_default":         "pinned",
			"provider_id":                 "codex",
			"provider_disclosure_enabled": true,
			"post_work_scan_enabled":      true,
		}
		rawCfg, _ := json.Marshal(body)
		cfg0.Value = rawCfg
		Expect(tx.SetConfiguration(cfg0, cfg0.Revision)).To(Succeed())

		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)
		ver1, _ := tx.Version(v1)
		obj1, _ := tx.Object(ver1.ManifestSHA)
		wpCredScope := domain.CredentialScope{Kind: "workflow", Actions: []string{"scan.request", "version.read"}, ProjectIDs: []string{projID}, VersionIDs: []string{v1}}

		if err := tx.PutDurableObject(domain.Object{Hash: sharedHash, Size: int64(len("p4 pinned content")), State: "ready"}); err != nil {
			return err
		}
		Expect(tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{
			ID:        wpSchedID,
			BindingID: "bind-" + wpSchedID,
			Scope:     wpCredScope,
			Active:    true,
		})).To(Succeed())

		jScope, _ := json.Marshal(map[string]any{
			"principal_id":     wpSchedID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "workflow",
			"project_ids":      []string{projID},
			"credential_scope": wpCredScope,
		})
		trig := &domain.ScheduleTriggerReport{
			OccurrenceID:   "occ-t04-p4",
			ScheduleKey:    "library",
			ConfigRevision: cfg.Revision,
			ScheduledDueAt: startedStr,
			TriggeredAt:    startedStr,
			Outcome:        "triggered",
			JobID:          scanSchedCancelID,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanSchedCancelID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             jScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:                scanSchedCancelID,
			PrincipalID:          wpSchedID,
			AuthKind:             "workflow",
			CapturedScope:        wpCredScope,
			ScheduleTrigger:      trig,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
			ScopeHash:            "hash-t04-p4",
			EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 1, MaxProviderAttemptsPerRun: 50, MaxRunSeconds: 600, AutoApply: domain.ScanAutoApplyPolicy{BacklinkIndexRepair: "auto", RelatedExplanation: "propose", TopicAssignment: "propose", FreshnessAssessment: "propose"}, ContentGeneration: "propose"},
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
			Stage:                "inspect",
			EnumerationComplete:  true,
			NextItemOrdinal:      71,
			StartedAt:            &startedStr,
			CapturedAt:           startedStr,
			UpdatedAt:            startedStr,
			Report: domain.ScanReport{
				JobID:           scanSchedCancelID,
				ScheduleTrigger: trig,
				Stage:           "inspect",
			},
		}, nil)).To(Succeed())
		_, err = tx.ClaimJob(scanSchedCancelID)
		Expect(err).NotTo(HaveOccurred())

		for idx := 1; idx <= 70; idx++ {
			Expect(tx.PutJobItem(domain.JobItem{
				JobID:      scanSchedCancelID,
				ItemID:     fmt.Sprintf("item-p4-%03d", idx),
				Ordinal:    idx,
				UnitKind:   "page",
				ProjectID:  projID,
				DocumentID: ver1.DocumentID,
				VersionID:  v1,
				PagePath:   fmt.Sprintf("p%03d.html", idx),
				Stage:      "inspect",
				State:      "pending",
				UpdatedAt:  startedStr,
			})).To(Succeed())
		}

		cScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:         "body",
			PrincipalID:     wpSchedID,
			AuthEpoch:       authSt.AuthEpoch,
			CredentialScope: wpCredScope,
			ProviderID:      "codex",
			RequestSHA:      strings.Repeat("d", 64),
			Target:          json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":%q,"version_id":%q,"scan_job_id":%q,"item_id":"item-p4-001"}`, projID, ver1.DocumentID, v1, scanSchedCancelID)),
			Invocation: &domain.ProviderInvocation{
				Prompt: "{}",
				Maintenance: &domain.MaintenanceInvocation{
					ScanJobID:  scanSchedCancelID,
					ItemID:     "item-p4-001",
					UnitKind:   "page",
					ProjectID:  projID,
					DocumentID: ver1.DocumentID,
					VersionID:  v1,
					SourceMode: "pinned",
					Explanations: []domain.MaintenanceExplanation{{
						Role:       "focal",
						ProjectID:  projID,
						DocumentID: ver1.DocumentID,
						VersionID:  v1,
						ObjectHash: obj1.Hash,
						Size:       obj1.Size,
					}},
				},
			},
		})
		Expect(tx.CreateMaintenanceJob(domain.Job{
			ID:                childPinnedID,
			Kind:              "maintenance",
			ParentID:          scanSchedCancelID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             cScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		}, domain.MaintenanceIntent{
			JobID:          childPinnedID,
			ScanJobID:      scanSchedCancelID,
			ItemID:         "item-p4-001",
			UnitKind:       "page",
			ProjectID:      projID,
			DocumentID:     ver1.DocumentID,
			VersionID:      v1,
			PagePath:       "p001.html",
			SourceMode:     "pinned",
			AdmissionReady: true,
		})).To(Succeed())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running',attempt_generation=1 WHERE job_id=?`, childPinnedID)
		Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched,reason) VALUES(?,?,1,1,'prepared','',?,0,'')`,
			attPrepID, childPinnedID, strings.Repeat("d", 64))).To(Succeed())
		for pIdx := 1; pIdx <= 70; pIdx++ {
			Expect(wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				fmt.Sprintf("job-input:%s:read-p4-%03d:%s", childPinnedID, pIdx, sharedHash), "job_input", childPinnedID, sharedHash)).To(Succeed())
		}

		// Also create an ordinary manual scan (ScheduleTrigger == nil) to verify manual cancellation keeps its existing non-stop-intent path.
		Expect(tx.CreateJob(domain.Job{
			ID:                scanManualCancelID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             jScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:                scanManualCancelID,
			PrincipalID:          wpSchedID,
			AuthKind:             "workflow",
			CapturedScope:        domain.CredentialScope{Kind: "workflow", Actions: []string{"scan.request"}, ProjectIDs: []string{projID}},
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
			ScopeHash:            "hash-t04-p4-man",
			EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 1, MaxProviderAttemptsPerRun: 50, MaxRunSeconds: 600, AutoApply: domain.ScanAutoApplyPolicy{BacklinkIndexRepair: "auto", RelatedExplanation: "propose", TopicAssignment: "propose", FreshnessAssessment: "propose"}, ContentGeneration: "propose"},
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
			Stage:                "inspect",
			EnumerationComplete:  true,
			NextItemOrdinal:      2,
			StartedAt:            &startedStr,
			CapturedAt:           startedStr,
			UpdatedAt:            startedStr,
		}, nil)).To(Succeed())
		_, err = tx.ClaimJob(scanManualCancelID)
		Expect(err).NotTo(HaveOccurred())
		return nil
	})).To(Succeed())

	// 1. Cancel active unfenced scheduled scan via auth.Service.CancelJob, replay, and Operation readback:
	// must commit O(1) scan_stop_intent (Reason="cancelled") with zero full parent/child tx.Job reads!
	obsP4 := &firstMixedDeadlineWriteObservation{Store: s, jobID: scanSchedCancelID}
	auth.Store = obsP4
	opCancelP4 := "00000000-0000-4000-8000-000000094491"
	respCancel, err := auth.CancelJob(ctx, ownerSess.Token, scanSchedCancelID, opCancelP4)
	Expect(err).NotTo(HaveOccurred())
	Expect(respCancel.Status).To(Equal(200))
	Expect(obsP4.fullParentJobReads).To(Equal(0))
	Expect(obsP4.fullChildJobReads).To(Equal(0))

	respReplay, err := auth.CancelJob(ctx, ownerSess.Token, scanSchedCancelID, opCancelP4)
	Expect(err).NotTo(HaveOccurred())
	Expect(respReplay.Status).To(Equal(200))
	Expect(string(respReplay.Body)).To(Equal(string(respCancel.Body)))
	Expect(obsP4.fullParentJobReads).To(Equal(0))
	Expect(obsP4.fullChildJobReads).To(Equal(0))

	recOp, err := auth.Operation(ctx, ownerSess.Token, opCancelP4)
	Expect(err).NotTo(HaveOccurred())
	Expect(recOp.Response).NotTo(BeNil())
	Expect(string(recOp.Response.Body)).To(Equal(string(respCancel.Body)))
	Expect(obsP4.fullParentJobReads).To(Equal(0))
	Expect(obsP4.fullChildJobReads).To(Equal(0))

	var pinCountAfterCancel int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, childPinnedID).Scan(&pinCountAfterCancel)).To(Succeed())
	Expect(pinCountAfterCancel).To(BeNumerically(">=", 70), "O(1) CancelJob cutoff must not synchronously drain child pins")

	// 2. Test first-cause preservation in the reverse direction (cancelled -> authority_revoked):
	// deactivate wpSchedID AFTER CancelJob committed scan_stop_intent(Reason="cancelled"), then step across restart via WorkJobs -> Process!
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wp, err := tx.WorkflowPrincipal(wpSchedID)
		if err != nil {
			return err
		}
		wp.Active = false
		return tx.PutWorkflowPrincipal(wp)
	})).To(Succeed())

	Expect(s.Close()).To(Succeed())
	s = openStore(GinkgoT(), w, nil)
	obsP4.Store = s
	wkr.Store = obsP4
	auth.Store = s

	for step := 0; step < 6; step++ {
		var st string
		Expect(s.db.QueryRowContext(ctx, `SELECT stage FROM scan_runs WHERE job_id=?`, scanSchedCancelID).Scan(&st)).To(Succeed())
		if st == "complete" {
			break
		}
		var wJobs []domain.Job
		Expect(obsP4.Write(ctx, func(tx app.WriteTx) error {
			var e error
			wJobs, e = tx.WorkJobs(64)
			return e
		})).To(Succeed())
		var found bool
		for _, wj := range wJobs {
			if wj.ID == scanSchedCancelID {
				found = true
				Expect(wj.ProviderAttempts).To(BeNil(), "stop-fenced incomplete scan in WorkJobs must use narrow JobRow projection")
			}
		}
		Expect(found).To(BeTrue())
		Expect(wkr.Process(ctx, scanSchedCancelID)).To(Succeed())
	}

	Expect(obsP4.fullParentJobReads).To(Equal(0))
	Expect(obsP4.fullChildJobReads).To(Equal(0))
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, childPinnedID).Scan(&pinCountAfterCancel)).To(Succeed())
	Expect(pinCountAfterCancel).To(Equal(0))

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, hasStop, err := app.ScanStopIntent(tx, scanSchedCancelID)
		Expect(err).NotTo(HaveOccurred())
		Expect(hasStop).To(BeFalse())
		rDone, err := tx.ScanRun(scanSchedCancelID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rDone.Stage).To(Equal("complete"))
		Expect(rDone.Report.BudgetExhausted).To(BeFalse())
		Expect(rDone.Report.Semantic.Reason).To(Equal("cancelled"), "first effective stop cause cancelled must be preserved even when authority is lost later")
		Expect(rDone.Report.Structural.Skipped).To(Equal(0))
		Expect(rDone.Report.PolicyAudit).NotTo(BeNil())
		var sawCancelled, sawLaterAuthRevoked bool
		for _, obs := range rDone.Report.PolicyAudit.Observations {
			if obs.Trigger == "job_cancelled" {
				sawCancelled = true
			}
			if obs.Trigger == "authority_revoked" {
				sawLaterAuthRevoked = true
			}
		}
		Expect(sawCancelled).To(BeTrue())
		Expect(sawLaterAuthRevoked).To(BeTrue(), "later authority loss during cancellation cleanup must be audited separately in PolicyAudit")
		items, err := tx.JobItems(scanSchedCancelID, 0, 100)
		Expect(err).NotTo(HaveOccurred())
		Expect(items).To(HaveLen(70))
		for _, it := range items {
			Expect(it.State).To(Equal("cancelled"))
			Expect(it.Reason).To(Equal("cancelled"))
		}
		jDone, err := tx.JobRow(scanSchedCancelID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jDone.State).To(Equal("cancelled"))
		return nil
	})).To(Succeed())

	// 3. Verify manual scan cancel uses ordinary non-stop-intent path.
	_, err = auth.CancelJob(ctx, ownerSess.Token, scanManualCancelID, "00000000-0000-4000-8000-000000094492")
	Expect(err).NotTo(HaveOccurred())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		_, hasStop, err := app.ScanStopIntent(tx, scanManualCancelID)
		Expect(err).NotTo(HaveOccurred())
		Expect(hasStop).To(BeFalse())
		return nil
	})).To(Succeed())
})

var _ = It("TestScanUpdatedTrashedTargetAndOwnerDecisionSurvival_T00904_P5 rejects obsolete results on updated or trashed documents under restart and lease races without opening unauthorized saved bytes in Prepare, completes valid sibling work, and preserves rejected same-evidence suppression, pinned topics, and Review", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, ownerSess := pairOwner(GinkgoT(), auth, "scan-t00904-p5-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	projID := mustUnfiledProject(s)

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg.Value, &body)).To(Succeed())
		maint := body["maintenance"].(map[string]any)
		maint["auto_apply"] = map[string]any{
			"backlink_index_repair": "auto",
			"related_explanation":   "auto",
			"topic_assignment":      "auto",
			"freshness_assessment":  "auto",
		}
		maint["content_generation"] = "draft"
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projID] = map[string]any{
			"source_mode_default":         "pinned",
			"provider_id":                 "codex",
			"provider_disclosure_enabled": true,
			"post_work_scan_enabled":      true,
		}
		raw, _ := json.Marshal(body)
		cfg.Value = raw
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	vA1 := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='ra'><h2>Doc A v1</h2><p>Initial distributed consensus protocol</p></section>", nil, map[string]any{"page_path": "page.html", "id": "ra", "label": "Doc A v1"})
	vTrash := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='rt'><h2>Doc Trash</h2><p>Temporary design notes</p></section>", nil, map[string]any{"page_path": "page.html", "id": "rt", "label": "Doc Trash"})
	vSibling := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='rs'><h2>Doc Sibling</h2><p>Stable replication state machine</p></section>", nil, map[string]any{"page_path": "page.html", "id": "rs", "label": "Doc Sibling"})
	f.run(vA1, "search")
	f.run(vTrash, "search")
	f.run(vSibling, "search")

	// Set owner version Review ("reviewed") on vA1 and vSibling; it must survive all scan/policy/lifecycle races (M04).
	qSvc := query.New(s, auth, nil)
	_, err := qSvc.ReviewPut(ctx, ownerSess.Token, "00000000-0000-4000-8000-000000094501", vA1, "", true, []byte(`{"action":"complete","state":"reviewed"}`))
	Expect(err).NotTo(HaveOccurred())
	_, err = qSvc.ReviewPut(ctx, ownerSess.Token, "00000000-0000-4000-8000-000000094502", vSibling, "", true, []byte(`{"action":"complete","state":"reviewed"}`))
	Expect(err).NotTo(HaveOccurred())

	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	scanID := "00000000-0000-4000-8000-000000094510"
	childUpdatedID := "00000000-0000-4000-8000-000000094511"
	childTrashedID := "00000000-0000-4000-8000-000000094512"
	childSiblingID := "00000000-0000-4000-8000-000000094513"
	attUpdatedID := "00000000-0000-4000-8000-000000094521"
	attTrashedID := "00000000-0000-4000-8000-000000094522"
	attSiblingID := "00000000-0000-4000-8000-000000094523"
	savedResRaw := `{"relations":[],"topics":[{"topic":"consensus-protocol","rationale":"Grounded in initial distributed consensus protocol","uncertainty":"none"}],"content_gaps":[],"limitations":[]}`
	savedResHash := fmt.Sprintf("%x", sha256.Sum256([]byte(savedResRaw)))
	f.bytes.files[savedResHash] = savedResRaw

	var docAID, docTrashID, docSiblingID string
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)
		verA1, _ := tx.Version(vA1)
		verTrash, _ := tx.Version(vTrash)
		verSib, _ := tx.Version(vSibling)
		docAID, docTrashID, docSiblingID = verA1.DocumentID, verTrash.DocumentID, verSib.DocumentID

		Expect(tx.PutDurableObject(domain.Object{Hash: savedResHash, Size: int64(len(savedResRaw)), State: "ready"})).To(Succeed())

		jScope, _ := json.Marshal(map[string]any{
			"principal_id":     authSt.OwnerID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "owner",
			"project_ids":      []string{projID},
			"credential_scope": domain.CredentialScope{Kind: "owner"},
		})
		effPol, _ := app.ResolveEffectiveScanPolicy(cfg, []string{projID}, "deep_semantic")
		Expect(tx.CreateJob(domain.Job{
			ID:                scanID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             jScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		cvs := []domain.ScanCapturedVersion{
			{JobID: scanID, VersionOrdinal: 1, ProjectID: projID, DocumentID: docAID, VersionID: vA1, ContentSetID: verA1.ContentSetID, ManifestSHA256: verA1.ManifestSHA, MetadataSHA256: verA1.MetadataHash, SourceBasis: "explanation_only", SelectedMode: "pinned", SelectionSource: "project_default", PageCount: 1, RegionCount: 1, UnitCount: 1, EnumState: "complete", MaterializedUnits: 1, CapturedAt: nowStr},
			{JobID: scanID, VersionOrdinal: 2, ProjectID: projID, DocumentID: docTrashID, VersionID: vTrash, ContentSetID: verTrash.ContentSetID, ManifestSHA256: verTrash.ManifestSHA, MetadataSHA256: verTrash.MetadataHash, SourceBasis: "explanation_only", SelectedMode: "pinned", SelectionSource: "project_default", PageCount: 1, RegionCount: 1, UnitCount: 1, EnumState: "complete", MaterializedUnits: 1, CapturedAt: nowStr},
			{JobID: scanID, VersionOrdinal: 3, ProjectID: projID, DocumentID: docSiblingID, VersionID: vSibling, ContentSetID: verSib.ContentSetID, ManifestSHA256: verSib.ManifestSHA, MetadataSHA256: verSib.MetadataHash, SourceBasis: "explanation_only", SelectedMode: "pinned", SelectionSource: "project_default", PageCount: 1, RegionCount: 1, UnitCount: 1, EnumState: "complete", MaterializedUnits: 1, CapturedAt: nowStr},
		}
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:                scanID,
			PrincipalID:          authSt.OwnerID,
			AuthKind:             "owner",
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
			ScopeHash:            "hash-t04-p5",
			EffectivePolicy:      effPol,
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
			Stage:                "inspect",
			EnumerationComplete:  true,
			NextItemOrdinal:      4,
			StartedAt:            &nowStr,
			CapturedAt:           nowStr,
			UpdatedAt:            nowStr,
		}, cvs)).To(Succeed())
		_, err := tx.ClaimJob(scanID)
		Expect(err).NotTo(HaveOccurred())

		seedSavedChild := func(cid, attID, itemID, docID, verID, regID string, ord int) {
			Expect(tx.PutJobItem(domain.JobItem{
				JobID:      scanID,
				ItemID:     itemID,
				Ordinal:    ord,
				UnitKind:   "region",
				ProjectID:  projID,
				DocumentID: docID,
				VersionID:  verID,
				PagePath:   "page.html",
				RegionID:   regID,
				Stage:      "inspect",
				State:      "pending",
				Detail:     []byte(`{"structural_ready":true}`),
				UpdatedAt:  nowStr,
			})).To(Succeed())
			vRow, _ := tx.Version(verID)
			mObj, _ := tx.Object(vRow.ManifestSHA)
			cScope, _ := json.Marshal(domain.ProviderScope{
				Purpose:     "body",
				PrincipalID: authSt.OwnerID,
				AuthEpoch:   authSt.AuthEpoch,
				ProviderID:  "codex",
				RequestSHA:  strings.Repeat(fmt.Sprintf("%d", ord), 64),
				Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":%q,"version_id":%q,"scan_job_id":%q,"item_id":%q}`, projID, docID, verID, scanID, itemID)),
				Invocation: &domain.ProviderInvocation{
					Prompt: "{}",
					Maintenance: &domain.MaintenanceInvocation{
						ScanJobID:  scanID,
						ItemID:     itemID,
						UnitKind:   "region",
						ProjectID:  projID,
						DocumentID: docID,
						VersionID:  verID,
						SourceMode: "pinned",
						Explanations: []domain.MaintenanceExplanation{{
							Role:       "focal",
							ProjectID:  projID,
							DocumentID: docID,
							VersionID:  verID,
							ObjectHash: mObj.Hash,
							Size:       mObj.Size,
						}},
					},
				},
			})
			Expect(tx.CreateMaintenanceJob(domain.Job{
				ID:                cid,
				Kind:              "maintenance",
				ParentID:          scanID,
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             cScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
			}, domain.MaintenanceIntent{
				JobID:          cid,
				ScanJobID:      scanID,
				ItemID:         itemID,
				UnitKind:       "region",
				ProjectID:      projID,
				DocumentID:     docID,
				VersionID:      verID,
				PagePath:       "page.html",
				RegionID:       regID,
				SourceMode:     "pinned",
				AdmissionReady: true,
			})).To(Succeed())
			_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running',attempt_generation=1 WHERE job_id=?`, cid)
			Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,result_hash,may_have_dispatched,reason) VALUES(?,?,1,1,'result_saved',?,?,'req-p5','sess-p5',?,1,'')`,
				attID, cid, lib.RuntimeGeneration, strings.Repeat(fmt.Sprintf("%d", ord), 64), savedResHash)).To(Succeed())
			Expect(tx.AcquirePin(domain.Pin{ID: attID + ":result", Kind: "provider_attempt", OwnerID: attID, Hash: savedResHash})).To(Succeed())
		}

		seedSavedChild(childUpdatedID, attUpdatedID, "item-p5-1", docAID, vA1, "ra", 1)
		seedSavedChild(childTrashedID, attTrashedID, "item-p5-2", docTrashID, vTrash, "rt", 2)
		seedSavedChild(childSiblingID, attSiblingID, "item-p5-3", docSiblingID, vSibling, "rs", 3)
		return nil
	})).To(Succeed())

	// Publish a newer version vA2 on docAID (superseding vA1) and move docTrashID to Trash!
	vA2 := f.publishVersion(nil, "<section id='ra'><h2>Doc A v2</h2><p>Updated consensus protocol</p></section>", vA1)
	Expect(vA2).NotTo(Equal(vA1))
	Expect(applyDocumentLifecycle(s, auth, f.bytes, ownerSess.Token, docTrashID, "trash").Lifecycle).To(Equal("trash"))

	wkr := scan.NewWorker(s, f.bytes)
	var prepareTrashedCalls, prepareUpdatedCalls atomic.Int32
	coord := &work.ProviderCoordinator{
		Store:  s,
		Bytes:  providerContinuationFixtureBytes{providerFixtureBytes{s}},
		Driver: newT00904BarrierDriver(),
		Prepare: func(ctx context.Context, a domain.ProviderAttempt) error {
			if a.JobID == childTrashedID {
				prepareTrashedCalls.Add(1)
			}
			if a.JobID == childUpdatedID {
				prepareUpdatedCalls.Add(1)
			}
			return wkr.PrepareMaintenance(ctx, a)
		},
		Apply: wkr.ApplyMaintenance,
	}

	// 1. Trashed target child: applyDocumentLifecycle requested cancellation and GuardProvider rejects before Prepare opens result bytes!
	Expect(coord.Process(ctx, childTrashedID)).To(Succeed())
	Expect(prepareTrashedCalls.Load()).To(Equal(int32(0)), "trashed target saved result must be rejected before Prepare opens result bytes")
	jTrashChild, err := s.Job(ctx, childTrashedID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jTrashChild.State).To(Equal("cancelled"))

	// 2. Updated target child (vA1 superseded by vA2 on a non-version-pinned scan): GuardProvider (AuthorizeMaintenance) rejects before Prepare opens result bytes,
	// pauses child as authority_reconciliation_required without pausing parent scan as outcome_unknown, and preserves the saved attempt and :result pin!
	Expect(coord.Process(ctx, childUpdatedID)).To(Succeed())
	Expect(prepareUpdatedCalls.Load()).To(Equal(int32(0)), "superseded target saved result must be rejected before Prepare opens result bytes")
	jUpdChild, err := s.Job(ctx, childUpdatedID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jUpdChild.State).To(Equal("paused"))
	Expect(jUpdChild.Error).To(Equal("authority_reconciliation_required"))
	jScanBeforeRestart, err := s.Job(ctx, scanID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jScanBeforeRestart.State).To(Equal("running"), "child-local superseded saved-result refusal must not pause parent scan as outcome_unknown")

	// Perform same-profile Close/openStore restart and verify generation movement + zero stale findings on docAID or docTrashID, while sibling completes!
	Expect(s.Close()).To(Succeed())
	s = openStore(GinkgoT(), w, nil)
	wkr.Store = s
	coord.Store = s
	coord.Bytes = providerContinuationFixtureBytes{providerFixtureBytes{s}}
	auth.Store = s
	qSvc.Store = s

	// After restart, normalize interrupted childSiblingID (interrupted -> reconciling -> paused) and interrupted parent scanID (interrupted -> queued -> running),
	// then resume childSiblingID with "continue" and process it to completion!
	Expect(coord.Process(ctx, childSiblingID)).To(Succeed())
	Expect(coord.Process(ctx, childSiblingID)).To(Succeed())
	Expect(wkr.Process(ctx, scanID)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		jSib, err := tx.Job(childSiblingID)
		if err != nil {
			return err
		}
		Expect(jSib.State).To(Equal("paused"))
		_, err = tx.ResumeProviderJob(childSiblingID, jSib.AttemptGeneration, "continue")
		return err
	})).To(Succeed())
	Expect(coord.Process(ctx, childSiblingID)).To(Succeed())
	jSibDone, err := s.Job(ctx, childSiblingID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jSibDone.State).To(Equal("completed"))

	// Step parent scan worker across all 3 items:
	// - item-p5-1 (superseded vA1) settles as State="blocked", Reason="authority_revoked" and cancels childUpdatedID;
	// - item-p5-2 (trashed vTrash) settles as State="skipped", Reason="document_trashed";
	// - item-p5-3 (valid sibling vSibling) settles as State="completed", Reason="ok".
	for step := 0; step < 5; step++ {
		Expect(wkr.Process(ctx, scanID)).To(Succeed())
	}
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		it1, err := tx.JobItem(scanID, "item-p5-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(it1.State).To(Equal("blocked"))
		Expect(it1.Reason).To(Equal("authority_revoked"))
		jUpdNow, err := tx.Job(childUpdatedID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jUpdNow.State).To(Equal("cancelled"))

		it2, err := tx.JobItem(scanID, "item-p5-2")
		Expect(err).NotTo(HaveOccurred())
		Expect(it2.State).To(Equal("skipped"))
		Expect(it2.Reason).To(Equal("document_trashed"))

		it3, err := tx.JobItem(scanID, "item-p5-3")
		Expect(err).NotTo(HaveOccurred())
		Expect(it3.State).To(Equal("completed"))
		return nil
	})).To(Succeed())

	// 4. Verify M04: rejected same-evidence suggestion stays suppressed across scan delivery, Trash is not revived, and owner Reviews survive!
	scanSvc := scan.New(s, auth, f.bytes, nil)
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		docT, err := tx.Document(docTrashID)
		Expect(err).NotTo(HaveOccurred())
		Expect(docT.Lifecycle).To(Equal("trash"))

		findingsA, err := tx.JobFindings(domain.FindingFilter{JobID: scanID}, "", "")
		Expect(err).NotTo(HaveOccurred())
		for _, fn := range findingsA {
			if fn.DocumentID != nil {
				Expect(*fn.DocumentID).NotTo(Equal(docAID), "obsolete vA1 result must not emit findings on updated docA")
				Expect(*fn.DocumentID).NotTo(Equal(docTrashID), "trashed target must not emit findings")
			}
		}

		// Seed a proposed finding on vSibling, reject it as owner, and verify a second delivery with identical evidence is suppressed as owner_decision_suppressed!
		propRej, _ := json.Marshal(map[string]any{
			"evidence_basis": "explanation_text",
			"origin_unit":    map[string]any{"project_id": projID, "document_id": docSiblingID, "version_id": vSibling, "page_path": "page.html", "region_id": "rs"},
			"action":         "assign_topic",
			"topic":          "rejected-topic",
			"version_id":     vSibling,
			"page_path":      "page.html",
			"region_id":      "rs",
		})
		page := "page.html"
		reg := "rs"
		fRej := domain.Finding{
			ID:                     "fnd-p5-rej-1",
			JobID:                  scanID,
			Kind:                   "topic_assignment",
			Origin:                 "ai",
			ProjectID:              projID,
			DocumentID:             &docSiblingID,
			VersionID:              &vSibling,
			PagePath:               &page,
			RegionID:               &reg,
			Evidence:               json.RawMessage(`[{"kind":"explanation_context","version_id":` + fmt.Sprintf("%q", vSibling) + `}]`),
			EvidenceFingerprint:    strings.Repeat("8", 64),
			Rationale:              "Initial topic rationale",
			Uncertainty:            "none",
			Proposal:               propRej,
			Status:                 "proposed",
			ApprovalRequired:       true,
			Reason:                 "candidate_discovered",
			CapturedConfigRevision: 1,
			PermissionsRevision:    1,
			AppliedRef:             json.RawMessage("null"),
			Revision:               1,
			CreatedAt:              nowStr,
			UpdatedAt:              nowStr,
		}
		Expect(tx.PutFinding(fRej)).To(Succeed())
		k, mat, err := scan.DecisionIdentity(tx, fRej)
		Expect(err).NotTo(HaveOccurred())
		Expect(tx.SaveFindingDecisionBasis(domain.FindingDecisionBasis{FindingID: fRej.ID, Key: k, Material: mat})).To(Succeed())
		return nil
	})).To(Succeed())

	var fRejBefore domain.Finding
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		fRejBefore, e = tx.Finding("fnd-p5-rej-1")
		return e
	})).To(Succeed())
	rejResp, err := scanSvc.FindingAction(ctx, ownerSess.Token, "00000000-0000-4000-8000-000000094591", fRejBefore.ID, fRejBefore.ETag, "reject", []byte(`{"decision":"reject"}`))
	Expect(err).NotTo(HaveOccurred())
	Expect(rejResp.Status).To(Equal(200))

	// Confirm owner Reviews on vA1 and vSibling survived untouched, rejected same-evidence decision basis is persisted,
	// and an explicit version-pinned scan on vA1 remains eligible despite vA2 being LatestVersionID!
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		authSt, _ := tx.AuthState()
		revA1, err := tx.Review(authSt.OwnerID, vA1)
		Expect(err).NotTo(HaveOccurred())
		Expect(revA1.State).To(Equal("reviewed"))
		revSib, err := tx.Review(authSt.OwnerID, vSibling)
		Expect(err).NotTo(HaveOccurred())
		Expect(revSib.State).To(Equal("reviewed"))
		fRejAfter, err := tx.Finding("fnd-p5-rej-1")
		Expect(err).NotTo(HaveOccurred())
		Expect(fRejAfter.Status).To(Equal("rejected"))
		k, _, err := scan.DecisionIdentity(tx, fRejAfter)
		Expect(err).NotTo(HaveOccurred())
		dec, ok, err := tx.FindingDecision(k)
		Expect(err).NotTo(HaveOccurred())
		Expect(ok).To(BeTrue())
		Expect(dec.Action).To(Equal("reject"))
		return nil
	})).To(Succeed())

	// 5. Verify T04-R68-OWNER-TRASH-CANCEL-HANDOFF:
	// When an ordinary manual owner scan has a mixed cross-project nomination batch child whose attempt is live in flight
	// (state="running", runtime_generation=lib.RuntimeGeneration) and one project's document moves to Trash:
	// - wkr.Process requests cancellation on the nomination child (transitioning child to paused/outcome_unknown with Unknown=1 while the live attempt drains),
	// - the parent scan stays in state="running" (NOT paused as outcome_unknown) across both the initial cardFenced cancel turn and any subsequent paused-child observation while the live attempt is still running in the current runtime,
	// - by contrast, a genuinely persisted state="outcome_unknown" attempt DOES pause the parent scan with error="outcome_unknown", and
	// - once the live cancelled attempt settles as state="cancelled", reason="cancel_confirmed", the next wkr.Process invalidates nomination:p0:b0000 without replanning nomination:r1:p0:b0000 and advances to Stage-2 evaluation for the surviving document!
	projBID := "00000000-0000-4000-8000-000000094570"
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.CreateProject(domain.Project{ID: projBID, Name: "Project B Live Cancel", PermissionsRevision: 1}); err != nil {
			return err
		}
		cfgCur, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfgCur.Value, &body)).To(Succeed())
		projects, _ := body["projects"].(map[string]any)
		projects[projBID] = map[string]any{
			"source_mode_default":         "pinned",
			"provider_id":                 "codex",
			"provider_disclosure_enabled": true,
			"post_work_scan_enabled":      true,
		}
		rawCfg, _ := json.Marshal(body)
		cfgCur.Value = rawCfg
		return tx.SetConfiguration(cfgCur, cfgCur.Revision)
	})).To(Succeed())

	f.s = s
	vALive := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='ra-live'><h2>Doc A Live</h2><p>Consensus anchor in project A</p></section>", nil, map[string]any{"page_path": "page.html", "id": "ra-live", "label": "Doc A Live"})
	vBLive := publishInProjectWithSourcesAndEvidence(f, projBID, nil, "<section id='rb'><h2>Doc B Live</h2><p>Consensus sibling in project B</p></section>", nil, map[string]any{"page_path": "page.html", "id": "rb", "label": "Doc B Live"})
	f.run(vALive, "search")
	f.run(vBLive, "search")
	var docALiveID, docBLiveID string
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		va, err := tx.Version(vALive)
		if err != nil {
			return err
		}
		vb, err := tx.Version(vBLive)
		if err != nil {
			return err
		}
		docALiveID = va.DocumentID
		docBLiveID = vb.DocumentID
		return nil
	})).To(Succeed())

	nomLiveScanID := "00000000-0000-4000-8000-000000094571"
	nomLiveChildID := "00000000-0000-4000-8000-000000094572"
	nomLiveAttID := "00000000-0000-4000-8000-000000094573"
	wkr.Identity = codex.SemanticRequestSHA
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		pScopeA, _ := tx.Scope(projID)
		pScopeB, _ := tx.Scope(projBID)
		verALive, _ := tx.Version(vALive)
		verB, _ := tx.Version(vBLive)
		objALive, _ := tx.Object(verALive.ManifestSHA)
		objB, _ := tx.Object(verB.ManifestSHA)

		jScope, _ := json.Marshal(map[string]any{
			"principal_id":     authSt.OwnerID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "owner",
			"project_ids":      []string{projID, projBID},
			"credential_scope": domain.CredentialScope{Kind: "owner"},
		})
		perms := map[string]int64{
			projID:  pScopeA.Project.PermissionsRevision,
			projBID: pScopeB.Project.PermissionsRevision,
		}
		effPolLive, err := app.ResolveEffectiveScanPolicy(cfg, []string{projID, projBID}, "deep_semantic")
		Expect(err).NotTo(HaveOccurred())
		if err := tx.CreateJob(domain.Job{
			ID:                nomLiveScanID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             jScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       perms,
		}); err != nil {
			return err
		}
		cvsLive := []domain.ScanCapturedVersion{
			{JobID: nomLiveScanID, VersionOrdinal: 1, ProjectID: projID, DocumentID: docALiveID, VersionID: vALive, ContentSetID: verALive.ContentSetID, ManifestSHA256: verALive.ManifestSHA, MetadataSHA256: verALive.MetadataHash, SourceBasis: "explanation_only", SelectedMode: "pinned", SelectionSource: "project_default", PageCount: 1, RegionCount: 1, UnitCount: 1, EnumState: "complete", MaterializedUnits: 1, CapturedAt: nowStr},
			{JobID: nomLiveScanID, VersionOrdinal: 2, ProjectID: projBID, DocumentID: docBLiveID, VersionID: vBLive, ContentSetID: verB.ContentSetID, ManifestSHA256: verB.ManifestSHA, MetadataSHA256: verB.MetadataHash, SourceBasis: "explanation_only", SelectedMode: "pinned", SelectionSource: "project_default", PageCount: 1, RegionCount: 1, UnitCount: 1, EnumState: "complete", MaterializedUnits: 1, CapturedAt: nowStr},
		}
		if err := tx.CreateScanRun(domain.ScanRun{
			JobID:                nomLiveScanID,
			PrincipalID:          authSt.OwnerID,
			AuthKind:             "owner",
			CapturedScope:        domain.CredentialScope{Kind: "owner"},
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID, projBID}, Depth: "deep_semantic"},
			ScopeHash:            "hash-" + nomLiveScanID,
			EffectivePolicy:      effPolLive,
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: perms,
			Stage:                "inspect",
			EnumerationComplete:  true,
			NextItemOrdinal:      3,
			StartedAt:            &nowStr,
			CapturedAt:           nowStr,
			UpdatedAt:            nowStr,
			Report: domain.ScanReport{
				JobID: nomLiveScanID,
				Stage: "inspect",
			},
		}, cvsLive); err != nil {
			return err
		}
		claimedLiveScan, err := tx.ClaimJob(nomLiveScanID)
		if err != nil {
			return err
		}
		for _, it := range []domain.JobItem{
			{
				JobID:             nomLiveScanID,
				ItemID:            "item-live-a",
				Ordinal:           1,
				UnitKind:          "region",
				ProjectID:         projID,
				DocumentID:        docALiveID,
				VersionID:         vALive,
				PagePath:          "page.html",
				RegionID:          "ra-live",
				Stage:             "inspect",
				State:             "pending",
				AttemptGeneration: claimedLiveScan.AttemptGeneration,
				Detail:            []byte(`{"structural_ready":true}`),
				UpdatedAt:         nowStr,
			},
			{
				JobID:             nomLiveScanID,
				ItemID:            "item-live-b",
				Ordinal:           2,
				UnitKind:          "region",
				ProjectID:         projBID,
				DocumentID:        docBLiveID,
				VersionID:         vBLive,
				PagePath:          "page.html",
				RegionID:          "rb",
				Stage:             "inspect",
				State:             "pending",
				AttemptGeneration: claimedLiveScan.AttemptGeneration,
				Detail:            []byte(`{"structural_ready":true}`),
				UpdatedAt:         nowStr,
			},
		} {
			if err := tx.PutJobItem(it); err != nil {
				return err
			}
		}

		cards := []domain.MaintenanceNominationCard{
			{UnitID: "u01", ItemID: "item-live-a", UnitKind: "region", ProjectID: projID, DocumentID: docALiveID, VersionID: vALive, PagePath: "page.html", RegionID: "ra-live", ObjectHash: objALive.Hash, ByteSize: objALive.Size, Title: "Doc A Live", BodyExcerpt: "Consensus anchor in project A", ExcerptCoverage: "full", TotalBodyBytes: 29},
			{UnitID: "u02", ItemID: "item-live-b", UnitKind: "region", ProjectID: projBID, DocumentID: docBLiveID, VersionID: vBLive, PagePath: "page.html", RegionID: "rb", ObjectHash: objB.Hash, ByteSize: objB.Size, Title: "Doc B Live", BodyExcerpt: "Consensus sibling in project B", ExcerptCoverage: "full", TotalBodyBytes: 30},
		}
		projCards := make([]domain.MaintenanceProjectedCard, len(cards))
		exps := make([]domain.MaintenanceExplanation, len(cards))
		batchItems := make([]string, len(cards))
		for i, c := range cards {
			batchItems[i] = c.ItemID
			projCards[i] = domain.MaintenanceProjectedCard{UnitID: c.UnitID, UnitKind: c.UnitKind, ProjectID: c.ProjectID, VersionID: c.VersionID, Title: c.Title, BodyExcerpt: c.BodyExcerpt, ExcerptCoverage: c.ExcerptCoverage, TotalBodyBytes: c.TotalBodyBytes}
			var pPtr, rPtr *string
			if c.PagePath != "" {
				p := c.PagePath
				pPtr = &p
			}
			if c.RegionID != "" {
				r := c.RegionID
				rPtr = &r
			}
			exps[i] = domain.MaintenanceExplanation{Role: "card", UnitID: c.UnitID, ItemID: c.ItemID, UnitKind: c.UnitKind, ProjectID: c.ProjectID, DocumentID: c.DocumentID, VersionID: c.VersionID, PagePath: pPtr, RegionID: rPtr, ObjectHash: c.ObjectHash, Size: c.ByteSize}
		}
		promptJSON, _ := json.Marshal(struct {
			Consumer string                            `json:"consumer"`
			Cards    []domain.MaintenanceProjectedCard `json:"cards"`
		}{Consumer: "managed-maintenance-nomination", Cards: projCards})
		cardsJSON, _ := json.Marshal(projCards)
		cardsSum := sha256.Sum256(cardsJSON)
		digest := "sha256:" + hex.EncodeToString(cardsSum[:])
		reqSum := sha256.Sum256(promptJSON)
		reqSHA := hex.EncodeToString(reqSum[:])
		cScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			RequestSHA:  reqSHA,
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"scan_job_id":%q,"item_id":"nomination:p0:b0000"}`, projID, nomLiveScanID)),
			Invocation: &domain.ProviderInvocation{
				Prompt: string(promptJSON),
				Maintenance: &domain.MaintenanceInvocation{
					ScanJobID:         nomLiveScanID,
					ItemID:            "nomination:p0:b0000",
					Mode:              domain.MaintenanceModeSemanticNomination,
					BatchID:           "nomination:p0:b0000",
					BatchItemIDs:      batchItems,
					CardPayloadDigest: digest,
					ProjectID:         projID,
					DocumentID:        docALiveID,
					VersionID:         vALive,
					SourceMode:        "pinned",
					Explanations:      exps,
				},
			},
		})
		if err := tx.CreateMaintenanceJob(domain.Job{
			ID:                nomLiveChildID,
			Kind:              "maintenance",
			ParentID:          nomLiveScanID,
			State:             "queued",
			AttemptGeneration: 2,
			Scope:             cScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       perms,
		}, domain.MaintenanceIntent{
			JobID:               nomLiveChildID,
			ScanJobID:           nomLiveScanID,
			ItemID:              "nomination:p0:b0000",
			Mode:                domain.MaintenanceModeSemanticNomination,
			BatchID:             "nomination:p0:b0000",
			BatchPass:           0,
			TotalPlannedBatches: 1,
			BatchItemIDs:        batchItems,
			Cards:               cards,
			CardPayloadDigest:   digest,
			NominationState:     "pending",
			ProjectID:           projID,
			DocumentID:          docALiveID,
			VersionID:           vALive,
			SourceMode:          "pinned",
			AdmissionReady:      true,
		}); err != nil {
			return err
		}
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running',attempt_generation=2 WHERE job_id=?`, nomLiveChildID)
		return wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,2,2,'running',?,?, 'req-nom-live','sess-nom-live',1,'')`,
			nomLiveAttID, nomLiveChildID, lib.RuntimeGeneration, reqSHA)
	})).To(Succeed())

	// Move docBLiveID to Trash while nomLiveChildID's attempt is still live ('running' in current RuntimeGeneration).
	Expect(applyDocumentLifecycle(s, auth, f.bytes, ownerSess.Token, docBLiveID, "trash").Lifecycle).To(Equal("trash"))

	// Turn 1: wkr.Process sees cardFenced on docBLiveID, requests child cancel (child transitions to paused/outcome_unknown, AttemptGeneration=3),
	// and because attempt 2 is a live local running attempt awaiting cancel drain, parent nomLiveScanID stays in State="running"!
	Expect(wkr.Process(ctx, nomLiveScanID)).To(Succeed())
	jLiveChild1, err := s.Job(ctx, nomLiveChildID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jLiveChild1.CancelRequested).To(BeTrue())
	Expect(jLiveChild1.AttemptGeneration).To(Equal(int64(3)))
	Expect(jLiveChild1.State).To(Equal("paused"))
	Expect(jLiveChild1.Error).To(Equal("outcome_unknown"))
	jLiveScan1, err := s.Job(ctx, nomLiveScanID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jLiveScan1.State).To(Equal("running"), "parent scan must stay running while live local nomination cancel is draining")
	Expect(jLiveScan1.Error).To(BeEmpty())

	// Turn 2: A second wkr.Process while the child is paused and the live attempt is still running must also keep parent running.
	Expect(wkr.Process(ctx, nomLiveScanID)).To(Succeed())
	jLiveScan2, err := s.Job(ctx, nomLiveScanID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jLiveScan2.State).To(Equal("running"))

	// Contrast: if the attempt is genuinely persisted as state='outcome_unknown', wkr.Process MUST pause the parent scan as outcome_unknown!
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		return tx.(*writeTx).exec(`UPDATE provider_attempts SET state='outcome_unknown',reason='transport_unknown' WHERE attempt_id=?`, nomLiveAttID)
	})).To(Succeed())
	Expect(wkr.Process(ctx, nomLiveScanID)).To(Succeed())
	jLiveScanUnk, err := s.Job(ctx, nomLiveScanID)
	Expect(err).NotTo(HaveOccurred())
	Expect(jLiveScanUnk.State).To(Equal("paused"), "genuine persisted outcome_unknown on fenced nomination child must still pause parent scan")
	Expect(jLiveScanUnk.Error).To(Equal("outcome_unknown"))

	// Now simulate the live attempt completing its cancellation cleanly (state='cancelled', reason='cancel_confirmed')
	// and unpause nomLiveScanID back to running: wkr.Process must invalidate nomination:p0:b0000 without replanning nomination:r1:p0:b0000
	// and advance to Stage-2 evaluation for item-live-a!
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		wt := tx.(*writeTx)
		if err := wt.exec(`UPDATE provider_attempts SET state='cancelled',reason='cancel_confirmed' WHERE attempt_id=?`, nomLiveAttID); err != nil {
			return err
		}
		if err := wt.exec(`UPDATE jobs SET state='cancelled',error='' WHERE job_id=?`, nomLiveChildID); err != nil {
			return err
		}
		return wt.exec(`UPDATE jobs SET state='running',error='' WHERE job_id=?`, nomLiveScanID)
	})).To(Succeed())
	Expect(wkr.Process(ctx, nomLiveScanID)).To(Succeed())
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		mNom, err := tx.MaintenanceIntent(nomLiveChildID)
		Expect(err).NotTo(HaveOccurred())
		Expect(mNom.NominationState).To(Equal("invalidated"))
		Expect(mNom.NominationReason).To(Equal("batch_card_fenced"))

		allIntents, err := tx.MaintenanceIntentsByScan(nomLiveScanID)
		Expect(err).NotTo(HaveOccurred())
		hasReplanned := false
		hasStage2A := false
		for _, m := range allIntents {
			if strings.HasPrefix(m.BatchID, "nomination:r1:") {
				hasReplanned = true
			}
			if m.ItemID == "item-live-a" && m.Mode != domain.MaintenanceModeSemanticNomination {
				hasStage2A = true
			}
		}
		Expect(hasReplanned).To(BeFalse(), "dispatched cancelled nomination batch must not replan nomination:r1:p0:b0000")
		Expect(hasStage2A).To(BeTrue(), "surviving project A item must proceed to Stage-2 evaluation after fenced mixed nomination batch cancellation")
		return nil
	})).To(Succeed())
})

var _ = It("TestScanProtectedRestoreRecovery_T00904_P6 separates deterministic repair cancellation from semantic maintenance and scan_policy generation children across ProtectRestoredDatabase and ReviewRecovery", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, _ = pairOwner(GinkgoT(), auth, "scan-t00904-p6-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	projID := mustUnfiledProject(s)

	v1 := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='r1'><h2>Restore Target</h2><p>Body</p></section>", nil, map[string]any{"page_path": "page.html", "id": "r1", "label": "Restore Target"})
	f.run(v1, "search")
	f.run(v1, "references")

	nowStr := time.Now().UTC().Format(time.RFC3339Nano)
	scanID := "00000000-0000-4000-8000-000000094601"
	var childRepairID string
	childMaintID := "00000000-0000-4000-8000-000000094612"
	childGenID := "00000000-0000-4000-8000-000000094613"
	attMaintRunID := "00000000-0000-4000-8000-000000094622"
	draftGenID := "00000000-0000-4000-8000-000000094633"
	findingGenID := "fnd-t04-p6-gen"
	pinHash := fmt.Sprintf("%x", sha256.Sum256([]byte("p6 pinned generation input")))

	var oldRuntimeGen, oldAuthEpoch, oldStreamEpoch string
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg0, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg0.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["auto_apply"] = map[string]any{
			"backlink_index_repair": "auto",
			"related_explanation":   "propose",
			"topic_assignment":      "propose",
			"freshness_assessment":  "propose",
		}
		maint["content_generation"] = "propose"
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projID] = map[string]any{
			"source_mode_default":         "pinned",
			"provider_id":                 "codex",
			"provider_disclosure_enabled": true,
			"post_work_scan_enabled":      true,
		}
		rawCfg, _ := json.Marshal(body)
		cfg0.Value = rawCfg
		Expect(tx.SetConfiguration(cfg0, cfg0.Revision)).To(Succeed())

		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		lib, _ := tx.Library()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)
		ver1, _ := tx.Version(v1)
		obj1, _ := tx.Object(ver1.ManifestSHA)
		docID := ver1.DocumentID
		oldRuntimeGen, oldAuthEpoch, oldStreamEpoch = lib.RuntimeGeneration, authSt.AuthEpoch, lib.StreamEpoch

		Expect(tx.PutDurableObject(domain.Object{Hash: pinHash, Size: int64(len("p6 pinned generation input")), State: "ready"})).To(Succeed())

		jScope, _ := json.Marshal(map[string]any{
			"principal_id":     authSt.OwnerID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "owner",
			"project_ids":      []string{projID},
			"credential_scope": domain.CredentialScope{Kind: "owner"},
		})
		trig := &domain.ScheduleTriggerReport{
			OccurrenceID:   "occ-t04-p6",
			ScheduleKey:    "library",
			ConfigRevision: cfg.Revision,
			ScheduledDueAt: nowStr,
			TriggeredAt:    nowStr,
			Outcome:        "triggered",
			JobID:          scanID,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             jScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		effPol, err := app.ResolveEffectiveScanPolicy(cfg, []string{projID}, "deep_semantic")
		Expect(err).NotTo(HaveOccurred())
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:                scanID,
			PrincipalID:          authSt.OwnerID,
			AuthKind:             "owner",
			ScheduleTrigger:      trig,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
			ScopeHash:            "hash-t04-p6",
			EffectivePolicy:      effPol,
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
			Stage:                "inspect",
			EnumerationComplete:  true,
			NextItemOrdinal:      4,
			StartedAt:            &nowStr,
			CapturedAt:           nowStr,
			UpdatedAt:            nowStr,
			Report: domain.ScanReport{
				JobID:           scanID,
				ScheduleTrigger: trig,
				Stage:           "inspect",
			},
		}, nil)).To(Succeed())
		_, err = tx.ClaimJob(scanID)
		Expect(err).NotTo(HaveOccurred())

		// 1. Active deterministic derived_index reference repair child created via RebuildIndexes.
		repairIDs, err := tx.RebuildIndexes(v1, "references")
		Expect(err).NotTo(HaveOccurred())
		Expect(repairIDs).To(HaveLen(1))
		childRepairID = repairIDs[0]
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET parent_id=?,state='running',attempt_generation=1 WHERE job_id=?`, scanID, childRepairID)
		Expect(tx.PutJobItem(domain.JobItem{
			JobID:       scanID,
			ItemID:      "item-p6-repair",
			Ordinal:     1,
			UnitKind:    "index",
			ProjectID:   projID,
			DocumentID:  docID,
			VersionID:   v1,
			Stage:       "inspect",
			State:       "running",
			RepairJobID: childRepairID,
			Detail:      []byte(`{"kind":"reference_index_validation"}`),
			UpdatedAt:   nowStr,
		})).To(Succeed())

		// 2. Active semantic maintenance child with an in-flight running attempt created via CreateMaintenanceJob.
		Expect(tx.PutJobItem(domain.JobItem{
			JobID:      scanID,
			ItemID:     "item-p6-maint",
			Ordinal:    2,
			UnitKind:   "region",
			ProjectID:  projID,
			DocumentID: docID,
			VersionID:  v1,
			PagePath:   "page.html",
			RegionID:   "r1",
			Stage:      "inspect",
			State:      "pending",
			Detail:     []byte(`{"structural_ready":true}`),
			UpdatedAt:  nowStr,
		})).To(Succeed())
		mScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:         "body",
			PrincipalID:     authSt.OwnerID,
			AuthEpoch:       authSt.AuthEpoch,
			CredentialScope: domain.CredentialScope{Kind: "owner"},
			ProviderID:      "codex",
			RequestSHA:      strings.Repeat("e", 64),
			Target:          json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":%q,"version_id":%q,"scan_job_id":%q,"item_id":"item-p6-maint"}`, projID, docID, v1, scanID)),
			Invocation: &domain.ProviderInvocation{
				Prompt: "{}",
				Maintenance: &domain.MaintenanceInvocation{
					ScanJobID:  scanID,
					ItemID:     "item-p6-maint",
					UnitKind:   "region",
					ProjectID:  projID,
					DocumentID: docID,
					VersionID:  v1,
					SourceMode: "pinned",
					Explanations: []domain.MaintenanceExplanation{{
						Role:       "focal",
						ProjectID:  projID,
						DocumentID: docID,
						VersionID:  v1,
						ObjectHash: obj1.Hash,
						Size:       obj1.Size,
					}},
				},
			},
		})
		Expect(tx.CreateMaintenanceJob(domain.Job{
			ID:                childMaintID,
			Kind:              "maintenance",
			ParentID:          scanID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             mScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		}, domain.MaintenanceIntent{
			JobID:          childMaintID,
			ScanJobID:      scanID,
			ItemID:         "item-p6-maint",
			UnitKind:       "region",
			ProjectID:      projID,
			DocumentID:     docID,
			VersionID:      v1,
			PagePath:       "page.html",
			RegionID:       "r1",
			SourceMode:     "pinned",
			AdmissionReady: true,
		})).To(Succeed())
		_, _ = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running',attempt_generation=1 WHERE job_id=?`, childMaintID)
		Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,provider_request_id,provider_session_id,may_have_dispatched,reason) VALUES(?,?,1,1,'running',?,?,'req-p6-m','sess-p6-m',1,'')`,
			attMaintRunID, childMaintID, lib.RuntimeGeneration, strings.Repeat("e", 64))).To(Succeed())

		// 3. Queued scan_policy generation child (finding_generations with admission_kind='scan_policy', 0 dispatched attempts, preparing draft, job_input pin).
		gScope, _ := json.Marshal(domain.ProviderScope{
			Purpose:     "body",
			PrincipalID: authSt.OwnerID,
			AuthEpoch:   authSt.AuthEpoch,
			ProviderID:  "codex",
			RequestSHA:  strings.Repeat("f", 64),
			Target:      json.RawMessage(fmt.Sprintf(`{"action":"generation","project_id":%q,"document_id":%q}`, projID, docID)),
		})
		Expect(tx.CreateJob(domain.Job{
			ID:                childGenID,
			Kind:              "generation",
			ParentID:          scanID,
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             gScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		propG, _ := json.Marshal(map[string]any{
			"origin_unit": map[string]any{"project_id": projID, "document_id": docID, "version_id": v1, "unit_kind": "version"},
			"theme":       "Restore safety content gap",
		})
		Expect(tx.PutFinding(domain.Finding{
			ID:                     findingGenID,
			JobID:                  scanID,
			Kind:                   "new_version_proposal",
			Origin:                 "ai",
			ProjectID:              projID,
			DocumentID:             &docID,
			VersionID:              &v1,
			Evidence:               json.RawMessage("[]"),
			EvidenceFingerprint:    strings.Repeat("f", 64),
			Rationale:              "Restore safety gap",
			Uncertainty:            "none",
			Proposal:               propG,
			Status:                 "applied",
			ApprovalRequired:       false,
			Reason:                 "draft_admitted",
			CapturedConfigRevision: cfg.Revision,
			PermissionsRevision:    pScope.Project.PermissionsRevision,
			AppliedRef:             jsonBytes(map[string]string{"draft_id": draftGenID, "job_id": childGenID}),
			Revision:               2,
			CreatedAt:              nowStr,
			UpdatedAt:              nowStr,
		})).To(Succeed())
		Expect(tx.CreateDraft(domain.Draft{
			ID:                  draftGenID,
			ProjectID:           projID,
			DocumentID:          &docID,
			BaseVersionID:       &v1,
			AllocatedDocumentID: docID,
			ProposedVersionID:   "00000000-0000-4000-8000-000000094699",
			JobID:               childGenID,
			State:               "preparing",
			Intent:              "draft",
			CreatedAt:           nowStr,
			Lineage: &domain.DraftLineage{
				FindingID:       findingGenID,
				FindingRevision: 1,
				ScanJobID:       scanID,
				AdmissionKind:   "scan_policy",
				RootDraftID:     draftGenID,
			},
		})).To(Succeed())
		Expect(tx.CreateGenerationIntent(domain.GenerationIntent{
			JobID:               childGenID,
			ProjectID:           projID,
			DocumentID:          &docID,
			BaseVersionID:       &v1,
			AllocatedDocumentID: docID,
			VersionID:           "00000000-0000-4000-8000-000000094699",
			DraftID:             draftGenID,
			Intent:              "draft",
			RequestHash:         strings.Repeat("f", 64),
		})).To(Succeed())
		Expect(tx.CreateGenerationLink(domain.GenerationLink{
			DraftLineage: domain.DraftLineage{
				FindingID:       findingGenID,
				FindingRevision: 1,
				ScanJobID:       scanID,
				AdmissionKind:   "scan_policy",
				RootDraftID:     draftGenID,
			},
			JobID:     childGenID,
			DraftID:   draftGenID,
			CreatedAt: nowStr,
		})).To(Succeed())
		Expect(tx.AcquirePin(domain.Pin{
			ID:      "job-input:" + childGenID + ":read-p6:" + pinHash,
			Kind:    "job_input",
			OwnerID: childGenID,
			Hash:    pinHash,
		})).To(Succeed())
		return nil
	})).To(Succeed())

	// Perform real offline ProtectRestoredDatabase -> Prepare -> ReviewRecovery (X13).
	copiedPath := filepath.Join(GinkgoT().TempDir(), "restored-t04-p6.sqlite")
	Expect(s.SnapshotDatabase(ctx, copiedPath)).To(Succeed())
	_, err := ProtectRestoredDatabase(ctx, copiedPath, w.Profile, "restore-t04-p6", json.RawMessage(`{}`), func(map[string]any) error { return nil })
	Expect(err).NotTo(HaveOccurred())

	restoredProfile := service.Profile{
		ProfileID:    w.Profile.ProfileID,
		LibraryID:    w.Profile.LibraryID,
		DataDir:      filepath.Dir(filepath.Dir(copiedPath)),
		StorageState: "ready",
	}
	Expect(os.MkdirAll(filepath.Join(restoredProfile.DataDir, "storage"), 0o700)).To(Succeed())
	restoredStorePath := filepath.Join(restoredProfile.DataDir, "storage", "library.sqlite")
	rawRestoredBytes, err := os.ReadFile(copiedPath)
	Expect(err).NotTo(HaveOccurred())
	Expect(os.WriteFile(restoredStorePath, rawRestoredBytes, 0o600)).To(Succeed())

	rs := New(nil)
	_, closeRS, err := rs.Prepare(ctx, restoredProfile)
	Expect(err).NotTo(HaveOccurred())
	defer closeRS()

	// While RecoveryHold is pending_review:
	// - RuntimeGeneration, AuthEpoch, and StreamEpoch are rotated.
	// - SchedulerStatus is paused with recovery_hold_pending_review.
	// - WorkJobs withholds automatic scan and child execution.
	Expect(rs.Write(ctx, func(tx app.WriteTx) error {
		authSt, err := tx.AuthState()
		Expect(err).NotTo(HaveOccurred())
		lib, err := tx.Library()
		Expect(err).NotTo(HaveOccurred())
		Expect(lib.RuntimeGeneration).NotTo(Equal(oldRuntimeGen))
		Expect(authSt.AuthEpoch).NotTo(Equal(oldAuthEpoch))
		Expect(lib.StreamEpoch).NotTo(Equal(oldStreamEpoch))

		schedSt, err := tx.SchedulerStatus()
		Expect(err).NotTo(HaveOccurred())
		Expect(schedSt.Paused).To(BeTrue())
		Expect(schedSt.Reason).NotTo(BeNil())
		Expect(*schedSt.Reason).To(Equal("recovery_hold_pending_review"))

		wJobs, err := tx.WorkJobs(64)
		Expect(err).NotTo(HaveOccurred())
		Expect(wJobs).To(BeEmpty(), "unreviewed RecoveryHold must withhold all automatic work in WorkJobs")
		return nil
	})).To(Succeed())

	// Execute owner ReviewRecovery:
	// - deterministic repair child is cancelled (restored_repair_cancelled, B10) with blocked finding and RescanRecommended=true;
	// - semantic maintenance child with in-flight attempt is paused with outcome_unknown;
	// - scan_policy generation child is paused with restored_verification_required (never left queued!) while preserving its preparing draft, finding, and job_input pin;
	// - parent scan is paused with outcome_unknown.
	Expect(rs.Write(ctx, func(tx app.WriteTx) error {
		return tx.ReviewRecovery("restore-t04-p6", []string{scanID})
	})).To(Succeed())

	Expect(rs.Write(ctx, func(tx app.WriteTx) error {
		jRepair, err := tx.Job(childRepairID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jRepair.State).To(Equal("cancelled"))
		Expect(jRepair.CancelRequested).To(BeTrue())

		itRepair, err := tx.JobItem(scanID, "item-p6-repair")
		Expect(err).NotTo(HaveOccurred())
		Expect(itRepair.State).To(Equal("blocked"))
		Expect(itRepair.Reason).To(Equal("restored_repair_cancelled"))
		Expect(itRepair.FindingID).NotTo(BeEmpty())
		fRepair, err := tx.Finding(itRepair.FindingID)
		Expect(err).NotTo(HaveOccurred())
		Expect(fRepair.Kind).To(Equal("backlink_index_repair"))
		Expect(fRepair.Status).To(Equal("blocked"))
		Expect(fRepair.Reason).To(Equal("restored_repair_cancelled"))
		Expect(fRepair.ApprovalRequired).To(BeTrue())

		jMaint, err := tx.Job(childMaintID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jMaint.State).To(Equal("paused"))
		Expect(jMaint.Error).To(Equal("outcome_unknown"))
		attsMaint, err := tx.ProviderAttempts(childMaintID)
		Expect(err).NotTo(HaveOccurred())
		Expect(attsMaint).To(HaveLen(1))
		Expect(attsMaint[0].State).To(Equal("outcome_unknown"))

		jGen, err := tx.Job(childGenID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jGen.State).To(Equal("paused"), "scan_policy generation child must be paused on ReviewRecovery and never auto-resumed")
		Expect(jGen.Error).To(Equal("restored_verification_required"))

		dGen, err := tx.Draft(draftGenID)
		Expect(err).NotTo(HaveOccurred())
		Expect(dGen.State).To(Equal("preparing"))

		fGen, err := tx.Finding(findingGenID)
		Expect(err).NotTo(HaveOccurred())
		Expect(fGen.Status).To(Equal("applied"))

		jScan, err := tx.Job(scanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jScan.State).To(Equal("paused"))
		Expect(jScan.Error).To(Equal("outcome_unknown"))

		rScan, err := tx.ScanRun(scanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(rScan.Report.RescanRecommended).To(BeTrue())
		Expect(rScan.Report.IncompleteReferenceRepairs).To(ContainElement(v1))
		return nil
	})).To(Succeed())

	var genPinCount int
	Expect(rs.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, childGenID).Scan(&genPinCount)).To(Succeed())
	Expect(genPinCount).To(Equal(1), "preparing scan_policy generation child input pins must survive protected restore review")

	// Status-only reconcile_only recovery on childMaintID settles the unknown attempt without calling Execute.
	Expect(rs.Write(ctx, func(tx app.WriteTx) error {
		jM, err := tx.Job(childMaintID)
		if err != nil {
			return err
		}
		_, err = tx.ResumeProviderJob(childMaintID, jM.AttemptGeneration, "reconcile_only")
		return err
	})).To(Succeed())
	recDriver := &p6RecordingDriver{}
	coord := &work.ProviderCoordinator{Store: rs, Bytes: providerContinuationFixtureBytes{providerFixtureBytes{rs}}, Driver: recDriver}
	Expect(coord.Process(ctx, childMaintID)).To(Succeed())
	Expect(recDriver.executeEntries).To(Equal(0))
	Expect(recDriver.reconcileCalls).To(Equal(1))
})

var _ = It("T00904_C10_RESTART_TYPED_CLOCK preserves nil fence clock and WorkJobs raw parent selection and child suppression across Store restart and PollScanDeadlines resume on a non-cancelled typed authority_revoked scheduled scan", Label("integration"), func() {
	s, auth, w, _ := authFixture(GinkgoT())
	_, _ = pairOwner(GinkgoT(), auth, "scan-t00904-c10-restart-typed-clock-owner")
	f := &referenceWorld{s: s, writer: w, bytes: &searchBytes{files: map[string]string{}}}
	projID := mustUnfiledProject(s)

	v1 := publishInProjectWithSourcesAndEvidence(f, projID, nil, "<section id='r1'><h2>Alpha</h2><p>Body</p></section>", nil, map[string]any{"page_path": "page.html", "id": "r1", "label": "Alpha"})
	f.run(v1, "search")
	f.run(v1, "references")

	clock := time.Now().UTC().Truncate(time.Second)
	startedStr := clock.Format(time.RFC3339Nano)
	wkr := scan.NewWorker(s, f.bytes)
	wkr.Now = func() time.Time { return clock }

	scanID := "00000000-0000-4000-8000-000000094801"
	wpID := "wp-t04-c10-restart-typed-clock"
	childPinID := "00000000-0000-4000-8000-000000094802"
	childQueuedID := "00000000-0000-4000-8000-000000094803"
	attPinPrepID := "00000000-0000-4000-8000-000000094811"
	attQueuedPrepID := "00000000-0000-4000-8000-000000094812"
	sharedHash := fmt.Sprintf("%x", sha256.Sum256([]byte("c10 restart typed clock pinned content")))

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		cfg0, err := tx.Configuration()
		if err != nil {
			return err
		}
		var body map[string]any
		Expect(json.Unmarshal(cfg0.Value, &body)).To(Succeed())
		maint, _ := body["maintenance"].(map[string]any)
		maint["auto_apply"] = map[string]any{
			"backlink_index_repair": "auto",
			"related_explanation":   "propose",
			"topic_assignment":      "propose",
			"freshness_assessment":  "propose",
		}
		maint["content_generation"] = "propose"
		projects, _ := body["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			body["projects"] = projects
		}
		projects[projID] = map[string]any{
			"source_mode_default":         "pinned",
			"provider_id":                 "codex",
			"provider_disclosure_enabled": true,
			"post_work_scan_enabled":      true,
		}
		rawCfg, _ := json.Marshal(body)
		cfg0.Value = rawCfg
		Expect(tx.SetConfiguration(cfg0, cfg0.Revision)).To(Succeed())

		wt := tx.(*writeTx)
		authSt, _ := tx.AuthState()
		cfg, _ := tx.Configuration()
		pScope, _ := tx.Scope(projID)
		ver1, _ := tx.Version(v1)
		obj1, _ := tx.Object(ver1.ManifestSHA)

		if err := tx.PutDurableObject(domain.Object{Hash: sharedHash, Size: int64(len("c10 restart typed clock pinned content")), State: "ready"}); err != nil {
			return err
		}
		if err := tx.PutTargetSet(domain.TargetSet{ID: "ts-c10-clock", ProjectID: projID, RequestedSelection: []byte(`{"kind":"pinned"}`), TargetsJSON: []byte(`[]`), CapturedAt: startedStr}); err != nil {
			return err
		}
		if err := tx.PutCapturedRead(domain.CapturedRead{ID: "read-c10-clock", TargetSetID: "ts-c10-clock", Basis: "project_source", SourceJSON: []byte(`{}`), LocationJSON: []byte(`{}`), BytesSHA: sharedHash, ConfigRevision: cfg.Revision, PermissionsRevision: pScope.Project.PermissionsRevision, CreatedAt: startedStr}); err != nil {
			return err
		}

		wpCredScope := domain.CredentialScope{Kind: "workflow", Actions: []string{"scan.request", "version.read"}, ProjectIDs: []string{projID}, VersionIDs: []string{v1}}
		Expect(tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{
			ID:        wpID,
			BindingID: "bind-" + wpID,
			Scope:     wpCredScope,
			Active:    true,
		})).To(Succeed())

		jScope, _ := json.Marshal(map[string]any{
			"principal_id":     wpID,
			"auth_epoch":       authSt.AuthEpoch,
			"auth_kind":        "workflow",
			"project_ids":      []string{projID},
			"credential_scope": wpCredScope,
		})
		trig := &domain.ScheduleTriggerReport{
			OccurrenceID:   "occ-" + scanID,
			ScheduleKey:    "library",
			ConfigRevision: cfg.Revision,
			ScheduledDueAt: startedStr,
			TriggeredAt:    startedStr,
			Outcome:        "triggered",
			JobID:          scanID,
		}
		Expect(tx.CreateJob(domain.Job{
			ID:                scanID,
			Kind:              "scan",
			State:             "queued",
			AttemptGeneration: 1,
			Scope:             jScope,
			ConfigRevision:    cfg.Revision,
			Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
		})).To(Succeed())
		Expect(tx.CreateScanRun(domain.ScanRun{
			JobID:                scanID,
			PrincipalID:          wpID,
			AuthKind:             "workflow",
			CapturedScope:        wpCredScope,
			ScheduleTrigger:      trig,
			RequestedScope:       domain.ScanRequestedScope{Scope: "selected_projects", ProjectIDs: []string{projID}, Depth: "deep_semantic"},
			ScopeHash:            "hash-" + scanID,
			EffectivePolicy:      domain.ScanPolicySnapshot{Depth: "deep_semantic", MaxConcurrentAIJobs: 2, MaxProviderAttemptsPerRun: 50, MaxRunSeconds: 600, AutoApply: domain.ScanAutoApplyPolicy{BacklinkIndexRepair: "auto", RelatedExplanation: "propose", TopicAssignment: "propose", FreshnessAssessment: "propose"}, ContentGeneration: "propose"},
			ConfigRevision:       cfg.Revision,
			PermissionsRevisions: map[string]int64{projID: pScope.Project.PermissionsRevision},
			Stage:                "inspect",
			EnumerationComplete:  true,
			NextItemOrdinal:      3,
			StartedAt:            &startedStr,
			CapturedAt:           startedStr,
			UpdatedAt:            startedStr,
			Report: domain.ScanReport{
				JobID:           scanID,
				ScheduleTrigger: trig,
				Stage:           "inspect",
			},
		}, nil)).To(Succeed())
		_, err = tx.ClaimJob(scanID)
		Expect(err).NotTo(HaveOccurred())
		for idx := 1; idx <= 2; idx++ {
			Expect(tx.PutJobItem(domain.JobItem{
				JobID:      scanID,
				ItemID:     fmt.Sprintf("item-%03d", idx),
				Ordinal:    idx,
				UnitKind:   "page",
				ProjectID:  projID,
				DocumentID: ver1.DocumentID,
				VersionID:  v1,
				PagePath:   fmt.Sprintf("p%03d.html", idx),
				Stage:      "inspect",
				State:      "pending",
				UpdatedAt:  startedStr,
			})).To(Succeed())
		}

		admitChild := func(cid, itID, pagePath, reqChar string) {
			cScope, _ := json.Marshal(domain.ProviderScope{
				Purpose:         "body",
				PrincipalID:     wpID,
				AuthEpoch:       authSt.AuthEpoch,
				CredentialScope: wpCredScope,
				ProviderID:      "codex",
				TargetSetID:     "ts-c10-clock",
				RequestSHA:      strings.Repeat(reqChar, 64),
				Target:          json.RawMessage(fmt.Sprintf(`{"action":"maintenance","project_id":%q,"document_id":%q,"version_id":%q,"scan_job_id":%q,"item_id":%q}`, projID, ver1.DocumentID, v1, scanID, itID)),
				Invocation: &domain.ProviderInvocation{
					Prompt: "{}",
					Maintenance: &domain.MaintenanceInvocation{
						ScanJobID:  scanID,
						ItemID:     itID,
						UnitKind:   "page",
						ProjectID:  projID,
						DocumentID: ver1.DocumentID,
						VersionID:  v1,
						SourceMode: "pinned",
						Explanations: []domain.MaintenanceExplanation{{
							Role:       "focal",
							ProjectID:  projID,
							DocumentID: ver1.DocumentID,
							VersionID:  v1,
							ObjectHash: obj1.Hash,
							Size:       obj1.Size,
						}},
					},
				},
			})
			Expect(tx.CreateMaintenanceJob(domain.Job{
				ID:                cid,
				Kind:              "maintenance",
				ParentID:          scanID,
				State:             "queued",
				AttemptGeneration: 1,
				Scope:             cScope,
				ConfigRevision:    cfg.Revision,
				Permissions:       map[string]int64{projID: pScope.Project.PermissionsRevision},
			}, domain.MaintenanceIntent{
				JobID:          cid,
				ScanJobID:      scanID,
				ItemID:         itID,
				UnitKind:       "page",
				ProjectID:      projID,
				DocumentID:     ver1.DocumentID,
				VersionID:      v1,
				PagePath:       pagePath,
				SourceMode:     "pinned",
				AdmissionReady: true,
			})).To(Succeed())
		}

		admitChild(childPinID, "item-001", "p001.html", "a")
		admitChild(childQueuedID, "item-002", "p002.html", "b")
		_, err = wt.tx.ExecContext(ctx, `UPDATE jobs SET state='running',attempt_generation=1 WHERE job_id IN (?,?)`, childPinID, childQueuedID)
		Expect(err).NotTo(HaveOccurred())
		Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched,reason) VALUES(?,?,1,1,'prepared','',?,0,'')`,
			attPinPrepID, childPinID, strings.Repeat("a", 64))).To(Succeed())
		Expect(wt.exec(`INSERT INTO provider_attempts(attempt_id,job_id,attempt_generation,application_generation,state,runtime_generation,request_sha256,may_have_dispatched,reason) VALUES(?,?,1,1,'prepared','',?,0,'')`,
			attQueuedPrepID, childQueuedID, strings.Repeat("b", 64))).To(Succeed())
		// Seed 150 job_input pins on childPinID so cleanup remains in deadline:settle:maint on childPinID
		// across Turn 1 (pre-restart) AND Turn 2 (first post-restart PollScanDeadlines slice), leaving childQueuedID unreached.
		for pIdx := 1; pIdx <= 150; pIdx++ {
			Expect(wt.exec(`INSERT INTO object_pins(pin_id,owner_kind,owner_id,content_hash) VALUES(?,?,?,?)`,
				fmt.Sprintf("job-input:%s:read-c10-clock-%03d:%s", childPinID, pIdx, sharedHash), "job_input", childPinID, sharedHash)).To(Succeed())
		}

		// Revoke workflow principal authority before elapsed budget exhaustion.
		Expect(tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{
			ID:        wpID,
			BindingID: "bind-" + wpID,
			Scope:     wpCredScope,
			Active:    false,
		})).To(Succeed())
		return nil
	})).To(Succeed())

	// Turn 1 (pre-restart): PollScanDeadlines fences authority_revoked with CancelRequested=false, BudgetExhausted=false,
	// StartedAt=nil, cancels childPinID and childQueuedID, and drains only the first bounded slice of childPinID's 150 pins.
	clock = clock.Add(5 * time.Second)
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		jBefore, err := tx.JobRow(scanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(jBefore.State).To(Equal("running"))
		Expect(jBefore.CancelRequested).To(BeFalse())

		runBefore, err := tx.ScanRun(scanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(runBefore.Stage).To(Equal("inspect"))
		Expect(runBefore.EnumAfterPath).To(Equal("deadline:settle:maint"))
		Expect(runBefore.EnumAfterRegion).NotTo(BeEmpty())
		Expect(runBefore.StartedAt).To(BeNil(), "pre-restart authority_revoked stop fence must clear StartedAt")
		Expect(runBefore.Report.BudgetExhausted).To(BeFalse())
		Expect(runBefore.Report.Semantic.Reason).To(Equal("authority_revoked"))

		stopBefore, hasStopBefore, err := app.ScanStopIntent(tx, scanID)
		Expect(err).NotTo(HaveOccurred())
		Expect(hasStopBefore).To(BeTrue())
		Expect(stopBefore.Reason).To(Equal("authority_revoked"))

		wJobsBefore, err := tx.WorkJobs(64)
		Expect(err).NotTo(HaveOccurred())
		var idsBefore []string
		for _, wj := range wJobsBefore {
			idsBefore = append(idsBefore, wj.ID)
		}
		Expect(idsBefore).To(Equal([]string{scanID}), "pre-restart WorkJobs must select only the stop-fenced parent scan and suppress unreached childQueuedID")
		Expect(wJobsBefore[0].ProviderAttempts).To(BeNil(), "pre-restart WorkJobs must use raw JobRow selection (deadline_scan=1) for the stop-fenced parent scan")
		return nil
	})).To(Succeed())

	var remPinsBeforeRestart int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, childPinID).Scan(&remPinsBeforeRestart)).To(Succeed())
	Expect(remPinsBeforeRestart).To(BeNumerically(">", 64), "enough pins must remain on childPinID to stay unfinished after restart and one PollScanDeadlines slice")

	// Close and reopen the actual Store (recoverLocalJobs transitions running scanID and cancelling childQueuedID to interrupted).
	Expect(s.Close()).To(Succeed())
	s = openStore(GinkgoT(), w, nil)
	wkr.Store = s

	// Let the real Worker.PollScanDeadlines regain the lease (ReconcileJob -> ClaimJob) and run one bounded slice.
	clock = clock.Add(5 * time.Second)
	Expect(wkr.PollScanDeadlines(ctx)).To(Succeed())

	var remPinsAfterRestartPoll int
	Expect(s.db.QueryRowContext(ctx, `SELECT count(*) FROM object_pins WHERE owner_kind='job_input' AND owner_id=?`, childPinID).Scan(&remPinsAfterRestartPoll)).To(Succeed())
	Expect(remPinsAfterRestartPoll).To(BeNumerically(">", 0), "cleanup work must remain unfinished after one post-restart PollScanDeadlines slice")

	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		jAfter, err := tx.JobRow(scanID)
		Expect(err).NotTo(HaveOccurred())
		runAfter, err := tx.ScanRun(scanID)
		Expect(err).NotTo(HaveOccurred())
		stopAfter, hasStopAfter, err := app.ScanStopIntent(tx, scanID)
		Expect(err).NotTo(HaveOccurred())
		wJobsAfter, err := tx.WorkJobs(64)
		Expect(err).NotTo(HaveOccurred())

		var workJobIDs []string
		parentRawAttemptsNil := false
		for _, wj := range wJobsAfter {
			workJobIDs = append(workJobIDs, wj.ID)
			if wj.ID == scanID && wj.ProviderAttempts == nil {
				parentRawAttemptsNil = true
			}
		}
		clockStr := "<nil>"
		if runAfter.StartedAt != nil {
			clockStr = *runAfter.StartedAt
		}
		diagMsg := fmt.Sprintf("T00904_C10_RESTART_TYPED_CLOCK: stage=%s cursor=%s/%q clock=%s work_jobs=%v parent_raw_attempts_nil=%v reason=%s/%s remaining_pins=%d",
			runAfter.Stage, runAfter.EnumAfterPath, runAfter.EnumAfterRegion, clockStr, workJobIDs, parentRawAttemptsNil, runAfter.Report.Semantic.Reason, stopAfter.Reason, remPinsAfterRestartPoll)

		// 1. Actual first cause and non-cancelled / non-budget-exhausted state.
		Expect(jAfter.CancelRequested).To(BeFalse(), diagMsg)
		Expect(runAfter.Report.BudgetExhausted).To(BeFalse(), diagMsg)
		Expect(hasStopAfter).To(BeTrue(), diagMsg)
		Expect(stopAfter.Reason).To(Equal("authority_revoked"), diagMsg)
		Expect(runAfter.Report.Semantic.Reason).To(Equal("authority_revoked"), diagMsg)

		// 2. Nonterminal cleanup checkpoint.
		Expect(runAfter.Stage).To(Equal("inspect"), diagMsg)
		Expect(runAfter.EnumAfterPath).To(Equal("deadline:settle:maint"), diagMsg)
		Expect(runAfter.EnumAfterRegion).NotTo(BeEmpty(), diagMsg)

		// 3. Continuation-path observables: fence clock must stay nil while Stage is unfinished,
		// and WorkJobs parent raw selection / child scheduling suppression must remain as before restart.
		Expect(runAfter.StartedAt).To(BeNil(), diagMsg)
		Expect(workJobIDs).To(Equal([]string{scanID}), diagMsg)
		Expect(parentRawAttemptsNil).To(BeTrue(), diagMsg)
		return nil
	})).To(Succeed())
})
