package manager_integration_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/adapters/foundation"
	"haeryong.local/haeryong/internal/adapters/gitreader"
	httpmanager "haeryong.local/haeryong/internal/adapters/http/manager"
	sourcefiles "haeryong.local/haeryong/internal/adapters/source"
	appauth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	appmanager "haeryong.local/haeryong/internal/application/manager"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"net/http"
	"net/http/httptest"
)

type fixture struct {
	ctx      context.Context
	tmpDir   string
	profile  service.Profile
	store    *foundation.Store
	closer   func() error
	auth     *appauth.Service
	imports  *importer.Service
	mgr      *appmanager.Service
	ownerTok string
	ownerID  string
	reg      *domain.ProviderRegistry
	srcRoot  string
	now      time.Time
}

func newFixture() *fixture {
	ctx := context.Background()
	tmpDir := GinkgoT().TempDir()
	profile, err := service.Initialize(service.Selection{Profile: "mgr-test", DataDir: filepath.Join(tmpDir, "data")})
	Expect(err).NotTo(HaveOccurred())

	store := foundation.New(nil)
	state, closer, err := store.Prepare(ctx, profile)
	Expect(err).NotTo(HaveOccurred())
	Expect(state.Ready).To(BeTrue())

	reg := domain.NewProviderRegistry(
		domain.ProviderDeclaration{
			ID:               "codex",
			TransportID:      "codex-app-server",
			Version:          "1.0",
			AuthModes:        []string{"subscription"},
			ApprovalPolicies: []string{"never"},
		},
		domain.ProviderDeclaration{
			ID:               "claude",
			TransportID:      "claude-cli",
			Version:          "1.0",
			AuthModes:        []string{"subscription"},
			ApprovalPolicies: []string{"never"},
		},
	)
	store.SetProviderRegistry(reg)

	srcRoot := filepath.Join(tmpDir, "sources")
	Expect(os.MkdirAll(srcRoot, 0755)).To(Succeed())

	authSvc := appauth.New(store)
	imports := importer.New(store, authSvc, store, staging.New())
	files := sourcefiles.ManagedFilesWithProviders(profile.DataDir, reg, nil, nil, nil)
	mgr := appmanager.New(store, store, gitreader.New(), files, reg)
	now := time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC)
	mgr.Now = func() time.Time { return now }

	ownerTok, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	var ownerID string
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		st, err := tx.AuthState()
		if err != nil {
			return err
		}
		ownerID = st.OwnerID
		return tx.PutSession(domain.Session{
			ID:          mustID(),
			PrincipalID: ownerID,
			LibraryID:   st.LibraryID,
			AuthEpoch:   st.AuthEpoch,
			TokenHash:   sec.Verifier("session", ownerTok),
			DeviceLabel: "test-owner",
			Origin:      "http://127.0.0.1:9000",
			CreatedAt:   now,
			LastSeenAt:  now,
			Scope:       domain.CredentialScope{Kind: "owner"},
			Revision:    1,
		})
	})).To(Succeed())

	f := &fixture{
		ctx:      ctx,
		tmpDir:   tmpDir,
		profile:  profile,
		store:    store,
		closer:   closer,
		auth:     authSvc,
		imports:  imports,
		mgr:      mgr,
		ownerTok: ownerTok,
		ownerID:  ownerID,
		reg:      reg,
		srcRoot:  srcRoot,
		now:      now,
	}
	DeferCleanup(func() {
		if f.closer != nil {
			_ = f.closer()
		}
	})
	return f
}

func (f *fixture) reopen() {
	Expect(f.closer()).To(Succeed())
	store := foundation.New(nil)
	state, closer, err := store.Prepare(f.ctx, f.profile)
	Expect(err).NotTo(HaveOccurred())
	Expect(state.Ready).To(BeTrue())
	store.SetProviderRegistry(f.reg)
	f.store = store
	f.closer = closer
	f.auth = appauth.New(store)
	f.imports = importer.New(store, f.auth, store, staging.New())
	files := sourcefiles.ManagedFilesWithProviders(f.profile.DataDir, f.reg, nil, nil, nil)
	f.mgr = appmanager.New(store, store, gitreader.New(), files, f.reg)
	f.mgr.Now = func() time.Time { return f.now }
}

func mustID() string {
	id, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	return id
}

func (f *fixture) createProject(name string) string {
	id := mustID()
	Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
		return tx.CreateProject(domain.Project{ID: id, Name: name, Lifecycle: "active", Revision: 1, PermissionsRevision: 1})
	})).To(Succeed())
	return id
}

func (f *fixture) seedDoc(projectID, title, lifecycle string, files map[string]string) (docID, verID string) {
	docID = mustID()
	verID = mustID()
	setID := mustID()
	now := f.now.Format(time.RFC3339Nano)

	entries := make([]domain.Entry, 0, len(files))
	for p, body := range files {
		var obj domain.Object
		_, err := f.store.Put(f.ctx, strings.NewReader(body), func(tx app.WriteTx, o domain.Object) error {
			obj = o
			return tx.AcquirePin(domain.Pin{ID: "seed:" + verID + ":" + p, Kind: "import", OwnerID: verID, Hash: o.Hash})
		})
		Expect(err).NotTo(HaveOccurred())
		entries = append(entries, domain.Entry{
			ContentSetID: setID,
			Path:         p,
			Kind:         "file",
			Hash:         obj.Hash,
			Size:         obj.Size,
		})
	}
	h := sha256.New()
	for _, e := range entries {
		line, err := importer.InventoryLine(e)
		Expect(err).NotTo(HaveOccurred())
		_, _ = h.Write(line)
	}
	payloadSHA := hex.EncodeToString(h.Sum(nil))
	defaultPage := "index.html"
	metaBytes, _ := json.Marshal(map[string]any{
		"schema_version": "1.0",
		"viewer_profile": "html_js_v1",
		"source_basis":   "unverified",
		"document": map[string]any{
			"id":         docID,
			"project_id": projectID,
			"title":      title,
			"purpose":    "explanation",
		},
		"version": map[string]any{
			"id":              verID,
			"base_version_id": nil,
			"source_intent":   nil,
			"created_at":      now,
		},
		"content": map[string]any{
			"default_page":   defaultPage,
			"inventory":      "/api/v1/versions/" + verID + "/files",
			"payload_sha256": payloadSHA,
		},
	})
	var manifestObj domain.Object
	_, err := f.store.Put(f.ctx, bytes.NewReader(metaBytes), func(tx app.WriteTx, o domain.Object) error {
		manifestObj = o
		return tx.AcquirePin(domain.Pin{ID: "seed-manifest:" + verID, Kind: "import", OwnerID: verID, Hash: o.Hash})
	})
	Expect(err).NotTo(HaveOccurred())

	Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
		Expect(tx.CreateContentSet(setID, app.EmptyInventorySHA256)).To(Succeed())
		for _, e := range entries {
			Expect(tx.StageEntry(e)).To(Succeed())
		}
		Expect(tx.SealContentSetDigest(setID, payloadSHA)).To(Succeed())
		intent := domain.ImportIntent{
			JobID:            mustID(),
			ProjectID:        projectID,
			DocumentID:       docID,
			VersionID:        verID,
			NewDocument:      true,
			DocumentRevision: 1,
			ContentSetID:     setID,
			PayloadSHA:       payloadSHA,
			Title:            title,
			DocumentPurpose:  "explanation",
			CreatedAt:        now,
		}
		v := domain.Version{
			ID:              verID,
			DocumentID:      docID,
			ContentSetID:    setID,
			Title:           title,
			DefaultPage:     &defaultPage,
			ViewerProfile:   "default",
			SourceBasis:     "unverified",
			Metadata:        metaBytes,
			PayloadSHA:      payloadSHA,
			ManifestSHA:     manifestObj.Hash,
			DocumentPurpose: "explanation",
		}
		Expect(tx.FinalizeImport(intent, v)).To(Succeed())
		for _, e := range entries {
			_ = tx.ReleasePin("seed:" + verID + ":" + e.Path)
		}
		_ = tx.ReleasePin("seed-manifest:" + verID)
		if lifecycle != "" && lifecycle != "active" {
			d, err := tx.Document(docID)
			Expect(err).NotTo(HaveOccurred())
			_, err = tx.LifecycleDocument(docID)
			Expect(err).NotTo(HaveOccurred())
			// Transition via raw resource/SQL using standard lifecycle plan not needed for seeding trash;
			// use PutLifecyclePlan/CommitLifecycle cleanly.
			planID := mustID()
			plan := domain.LifecyclePlan{
				ID:                  planID,
				OwnerID:             f.ownerID,
				DocumentID:          docID,
				Operation:           lifecycle,
				State:               "open",
				From:                "active",
				To:                  lifecycle,
				ExpectedRevision:    d.Revision,
				ConfigRevision:      1,
				PermissionsRevision: 1,
				ExpiresAt:           f.now.Add(time.Hour).Format(time.RFC3339Nano),
				Digest:              domain.ManagementDigest([]string{planID}),
				Impact:              map[string]int{},
			}
			Expect(tx.PutLifecyclePlan(plan, nil)).To(Succeed())
			Expect(tx.CommitLifecycle(plan, domain.LifecycleResult{OperationID: mustID(), PlanID: planID, DocumentID: docID, Lifecycle: lifecycle, Revision: d.Revision + 1, Changed: true}, now)).To(Succeed())
		}
		return nil
	})).To(Succeed())
	return docID, verID
}

func (f *fixture) mcpRoundTrip(credPath, attemptID string, requests ...map[string]any) []map[string]any {
	var in bytes.Buffer
	for _, r := range requests {
		b, err := json.Marshal(r)
		Expect(err).NotTo(HaveOccurred())
		in.Write(b)
		in.WriteByte('\n')
	}
	var out bytes.Buffer
	Expect(f.mgr.ServeMCP(f.ctx, credPath, attemptID, &in, &out)).To(Succeed())
	var res []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		Expect(json.Unmarshal([]byte(line), &m)).To(Succeed())
		res = append(res, m)
	}
	return res
}

func (f *fixture) setAutoApplyPolicy(projectID, relMode, topicMode string) {
	Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var m map[string]any
		Expect(json.Unmarshal(cfg.Value, &m)).To(Succeed())
		maint, _ := m["maintenance"].(map[string]any)
		if maint == nil {
			maint = map[string]any{}
			m["maintenance"] = maint
		}
		maint["auto_apply"] = map[string]any{
			"related_explanation": relMode,
			"topic_assignment":    topicMode,
		}
		projects, _ := m["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			m["projects"] = projects
		}
		proj, _ := projects[projectID].(map[string]any)
		if proj == nil {
			proj = map[string]any{}
			projects[projectID] = proj
		}
		proj["maintenance"] = map[string]any{
			"auto_apply": map[string]any{
				"related_explanation": relMode,
				"topic_assignment":    topicMode,
			},
		}
		raw, _ := json.Marshal(m)
		return tx.SetConfiguration(domain.Configuration{Revision: cfg.Revision + 1, Value: raw, Actor: "test"}, cfg.Revision)
	})).To(Succeed())
}

func (f *fixture) configureSources(projectID string, sources []domain.ManagedSourceMapping) {
	Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var m map[string]any
		Expect(json.Unmarshal(cfg.Value, &m)).To(Succeed())
		projects, _ := m["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			m["projects"] = projects
		}
		proj, _ := projects[projectID].(map[string]any)
		if proj == nil {
			proj = map[string]any{}
			projects[projectID] = proj
		}
		proj["sources"] = sources
		raw, _ := json.Marshal(m)
		return tx.SetConfiguration(domain.Configuration{Revision: cfg.Revision + 1, Value: raw, Actor: "test"}, cfg.Revision)
	})).To(Succeed())
}

var _ = Describe("manager tool server integration", Label("integration"), func() {
	It("refuses missing, wrong-mode, symlinked, expired, revoked, and other-attempt credentials and owner-only tools (T-012-02-01)", func() {
		f := newFixture()
		credPath := filepath.Join(f.tmpDir, "cred.json")
		cred, err := f.mgr.IssueCredential(f.ctx, "attempt-1", "codex", time.Minute, credPath)
		Expect(err).NotTo(HaveOccurred())

		cf, err := appmanager.ReadCredentialFile(credPath)
		Expect(err).NotTo(HaveOccurred())

		// Missing file
		Expect(f.mgr.ServeMCP(f.ctx, filepath.Join(f.tmpDir, "missing.json"), "attempt-1", strings.NewReader(""), io.Discard)).To(MatchError(ContainSubstring("unauthorized")))

		// Other-attempt mismatch
		Expect(f.mgr.ServeMCP(f.ctx, credPath, "attempt-other", strings.NewReader(""), io.Discard)).To(MatchError(ContainSubstring("mismatch")))

		// Wrong permissions (0644)
		Expect(os.Chmod(credPath, 0644)).To(Succeed())
		Expect(f.mgr.ServeMCP(f.ctx, credPath, "attempt-1", strings.NewReader(""), io.Discard)).To(MatchError(ContainSubstring("0600")))
		Expect(os.Chmod(credPath, 0600)).To(Succeed())

		// Symlink rejected
		linkPath := filepath.Join(f.tmpDir, "cred-link.json")
		Expect(os.Symlink(credPath, linkPath)).To(Succeed())
		Expect(f.mgr.ServeMCP(f.ctx, linkPath, "attempt-1", strings.NewReader(""), io.Discard)).To(MatchError(ContainSubstring("unauthorized")))

		// Owner-only tool call refused and durably audited as denied without raw token
		resps := f.mcpRoundTrip(credPath, "attempt-1",
			map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{}},
			map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"},
			map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"},
			map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{"name": "publish_draft", "arguments": map[string]any{"draft_id": "x"}}},
		)
		Expect(resps).To(HaveLen(3))
		Expect(resps[2]["result"].(map[string]any)["isError"]).To(BeTrue())

		page, err := f.mgr.ListToolCalls(f.ctx, cred.AttemptID, 0, 10)
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Items).To(HaveLen(1))
		Expect(page.Items[0].Outcome).To(Equal("denied"))
		rawPage, _ := json.Marshal(page)
		Expect(string(rawPage)).NotTo(ContainSubstring(cf.Token))

		// Expired credential refused
		f.mgr.Now = func() time.Time { return f.now.Add(2 * time.Minute) }
		Expect(f.mgr.ServeMCP(f.ctx, credPath, "attempt-1", strings.NewReader(""), io.Discard)).To(MatchError(ContainSubstring("expired")))
		f.mgr.Now = func() time.Time { return f.now }

		// Revoked credential refused
		Expect(f.mgr.RevokeCredential(f.ctx, "attempt-1")).To(Succeed())
		Expect(f.mgr.ServeMCP(f.ctx, credPath, "attempt-1", strings.NewReader(""), io.Discard)).To(MatchError(ContainSubstring("revoked")))
	})

	It("reads across two projects, excludes Trash, and enforces final-provider source allow lists (T-012-02-02)", func() {
		f := newFixture()
		projA := f.createProject("ProjectA")
		projB := f.createProject("ProjectB")

		docA, verA := f.seedDoc(projA, "Alpha Guide", "active", map[string]string{
			"index.html": "<html><body><h1>Alpha</h1><p>content A</p></body></html>",
		})
		docB, verB := f.seedDoc(projB, "Beta Guide", "active", map[string]string{
			"index.html": "<html><body><h1>Beta</h1><p>content B</p></body></html>",
		})
		docTrash, verTrash := f.seedDoc(projB, "Trashed Doc", "trash", map[string]string{
			"index.html": "<html><body>secret trash</body></html>",
		})

		// Source files: one allows codex, one allows only claude.
		Expect(os.WriteFile(filepath.Join(f.srcRoot, "allowed.txt"), []byte("alpha line\nbeta line\n"), 0644)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(f.srcRoot, "secret.txt"), []byte("claude only\n"), 0644)).To(Succeed())
		f.configureSources(projA, []domain.ManagedSourceMapping{
			{SourceID: "src-codex", Kind: "files", RootPath: f.srcRoot, RetentionMode: "reference_only", ProviderIDs: []string{"codex"}},
			{SourceID: "src-claude", Kind: "files", RootPath: f.srcRoot, RetentionMode: "reference_only", ProviderIDs: []string{"claude"}},
		})

		credPath := filepath.Join(f.tmpDir, "cred2.json")
		// Pass transport_id "codex-app-server" -> ResolveDisclosure resolves to final provider "codex".
		cred, err := f.mgr.IssueCredential(f.ctx, "attempt-2", "codex-app-server", time.Hour, credPath)
		Expect(err).NotTo(HaveOccurred())
		Expect(cred.ProviderID).To(Equal("codex"))

		// Cross-project list excludes Trash.
		docs, err := f.mgr.ListDocuments(f.ctx, appmanager.ListDocumentsArgs{Limit: 50})
		Expect(err).NotTo(HaveOccurred())
		ids := []string{}
		for _, d := range docs.Items {
			ids = append(ids, d.DocumentID)
		}
		Expect(ids).To(ContainElements(docA, docB))
		Expect(ids).NotTo(ContainElement(docTrash))

		// Direct reads of Trash version refused.
		_, err = f.mgr.ReadFileLines(f.ctx, appmanager.ReadFileLinesArgs{VersionID: verTrash, Path: "index.html"})
		Expect(err).To(MatchError(domain.ErrNotFound))

		// Source allowed for codex succeeds.
		srcOK, err := f.mgr.ReadSource(f.ctx, cred, appmanager.ReadSourceArgs{ProjectID: projA, SourceID: "src-codex", Path: "allowed.txt"})
		Expect(err).NotTo(HaveOccurred())
		Expect(srcOK.Lines).To(HaveLen(2))
		Expect(srcOK.Lines[0].Text).To(Equal("alpha line"))

		// Source excluding codex is refused while documents remain readable.
		_, err = f.mgr.ReadSource(f.ctx, cred, appmanager.ReadSourceArgs{ProjectID: projA, SourceID: "src-claude", Path: "secret.txt"})
		Expect(err).To(MatchError(domain.ErrManagerSourceDenied))
		linesA, err := f.mgr.ReadFileLines(f.ctx, appmanager.ReadFileLinesArgs{VersionID: verA, Path: "index.html"})
		Expect(err).NotTo(HaveOccurred())
		Expect(linesA.Lines).NotTo(BeEmpty())
		linesB, err := f.mgr.ReadFileLines(f.ctx, appmanager.ReadFileLinesArgs{VersionID: verB, Path: "index.html"})
		Expect(err).NotTo(HaveOccurred())
		Expect(linesB.Lines).NotTo(BeEmpty())
	})

	It("streams exact bytes from a multi-page result directory and paginates large listings (T-012-02-03)", func() {
		f := newFixture()
		proj := f.createProject("ProjPaging")
		files := map[string]string{
			"index.html":   "line1\nline2\r\nline3\nline4",
			"details.html": "alpha\nbeta\ngamma\n",
			"notes.txt":    "raw-1\nraw-2\nraw-3",
		}
		_, verID := f.seedDoc(proj, "MultiPage", "active", files)
		// Seed 6 more docs to verify keyset cursor pagination.
		for i := 0; i < 6; i++ {
			f.seedDoc(proj, "Doc-"+string(rune('A'+i)), "active", map[string]string{"index.html": "<p>x</p>"})
		}

		res, err := f.mgr.ReadFileLines(f.ctx, appmanager.ReadFileLinesArgs{VersionID: verID, Path: "index.html", StartLine: 1, EndLine: 10})
		Expect(err).NotTo(HaveOccurred())
		var rebuilt bytes.Buffer
		for _, l := range res.Lines {
			rebuilt.WriteString(l.Text)
			rebuilt.WriteString(l.EOL)
		}
		Expect(rebuilt.String()).To(Equal(files["index.html"]))

		// Paginate list_documents with limit=2 until exhausted.
		seen := map[string]bool{}
		cursor := ""
		pages := 0
		for {
			page, err := f.mgr.ListDocuments(f.ctx, appmanager.ListDocumentsArgs{ProjectID: proj, Limit: 2, Cursor: cursor})
			Expect(err).NotTo(HaveOccurred())
			pages++
			for _, item := range page.Items {
				Expect(seen[item.DocumentID]).To(BeFalse())
				seen[item.DocumentID] = true
			}
			if page.NextCursor == nil {
				break
			}
			cursor = *page.NextCursor
		}
		Expect(seen).To(HaveLen(7))
		Expect(pages).To(BeNumerically(">=", 4))

		// Paginate list_pages(scope="files") with limit=1.
		seenFiles := []string{}
		cursor = ""
		for {
			fp, err := f.mgr.ListPages(f.ctx, appmanager.ListPagesArgs{VersionID: verID, Scope: "files", Limit: 1, Cursor: cursor})
			Expect(err).NotTo(HaveOccurred())
			for _, fi := range fp.Files {
				seenFiles = append(seenFiles, fi.Path)
			}
			if fp.NextCursor == nil {
				break
			}
			cursor = *fp.NextCursor
		}
		Expect(seenFiles).To(Equal([]string{"details.html", "index.html", "notes.txt"}))
	})

	It("records proposals under policy propose vs auto, suppresses rejected decisions, and preserves pinned topics (T-012-02-04)", func() {
		f := newFixture()
		proj := f.createProject("ProjPolicy")
		doc1, ver1 := f.seedDoc(proj, "Doc One", "active", map[string]string{"index.html": "<p>one</p>"})
		doc2, ver2 := f.seedDoc(proj, "Doc Two", "active", map[string]string{"index.html": "<p>two</p>"})
		ev := []domain.FindingEvidence{{Kind: "explanation_text", VersionID: ver1}}

		credPath := filepath.Join(f.tmpDir, "cred4.json")
		cred, err := f.mgr.IssueCredential(f.ctx, "attempt-4", "codex", time.Hour, credPath)
		Expect(err).NotTo(HaveOccurred())

		// Default policy is propose: nothing auto-applies.
		fProp, err := f.mgr.ProposeRelation(f.ctx, cred, appmanager.ProposeRelationArgs{
			DocumentID: doc1, VersionID: ver1, TargetDocumentID: doc2, TargetVersionID: ver2,
			RelationType: "supports", MechanismKey: "mech-1", Rationale: "links doc1 and doc2", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(fProp.Status).To(Equal("proposed"))

		rt, err := f.mgr.ListRelationsAndTopics(f.ctx, appmanager.ListRelationsTopicsArgs{VersionID: ver1})
		Expect(err).NotTo(HaveOccurred())
		Expect(rt.Relations).To(BeEmpty())

		// Switch policy to auto for topic_assignment only (related_explanation stays propose).
		// Issue a fresh attempt credential so the new run captures the widened policy ceiling
		// (an admitted run's policy ceiling never widens retroactively).
		f.setAutoApplyPolicy(proj, "propose", "auto")
		credAuto, err := f.mgr.IssueCredential(f.ctx, "att-t04-auto", "codex", time.Hour, filepath.Join(f.tmpDir, "cred-t04-auto.json"))
		Expect(err).NotTo(HaveOccurred())

		fTopic, err := f.mgr.ProposeTopic(f.ctx, credAuto, appmanager.ProposeTopicArgs{
			DocumentID: doc1, VersionID: ver1, Topic: "architecture", EvidenceBasis: "explanation_text",
			Rationale: "covers architecture", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(fTopic.Status).To(Equal("proposed"))
		// H1 (TASK-012-04): auto-apply runs on settlement after confirmed final output.
		Expect(f.mgr.RecordAttemptFacts(f.ctx, credAuto.AttemptID, domain.ManagerAttemptFacts{HasFinalOutput: true})).To(Succeed())
		_, err = f.mgr.SettleAttemptFindings(f.ctx, credAuto.AttemptID)
		Expect(err).NotTo(HaveOccurred())
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			var e error
			fTopic, e = tx.Finding(fTopic.ID)
			return e
		})).To(Succeed())
		Expect(fTopic.Status).To(Equal("applied"))
		Expect(fTopic.Reason).To(Equal("policy_auto_applied"))

		// Pin the topic assignment so subsequent proposals preserve it.
		var appliedRef struct {
			OverlayID string `json:"overlay_id"`
		}
		Expect(json.Unmarshal(fTopic.AppliedRef, &appliedRef)).To(Succeed())
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			m, err := tx.ManagementEffect(appliedRef.OverlayID)
			Expect(err).NotTo(HaveOccurred())
			m.Pinned = true
			m.Revision++
			return tx.ReviseManagementEffect(m, m.Revision-1)
		})).To(Succeed())

		// Re-propose same pinned topic under auto: blocked after settlement, pinned row untouched.
		fPinned, err := f.mgr.ProposeTopic(f.ctx, credAuto, appmanager.ProposeTopicArgs{
			DocumentID: doc1, VersionID: ver1, Topic: "architecture", EvidenceBasis: "explanation_text",
			Rationale: "re-proposal", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = f.mgr.SettleAttemptFindings(f.ctx, credAuto.AttemptID)
		Expect(err).NotTo(HaveOccurred())
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			var e error
			fPinned, e = tx.Finding(fPinned.ID)
			return e
		})).To(Succeed())
		Expect(fPinned.Status).To(Equal("blocked"))
		Expect(fPinned.Reason).To(Equal("owner_decision_conflict"))

		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			m, err := tx.ManagementEffect(appliedRef.OverlayID)
			Expect(err).NotTo(HaveOccurred())
			Expect(m.Pinned).To(BeTrue())
			return nil
		})).To(Succeed())

		// Seed a rejected owner decision for topic "deprecated"; re-proposal must be suppressed.
		var rejectedTopic domain.Finding
		fToReject, err := f.mgr.ProposeTopic(f.ctx, cred, appmanager.ProposeTopicArgs{
			DocumentID: doc1, VersionID: ver1, Topic: "deprecated", EvidenceBasis: "explanation_text",
			Rationale: "test rejection", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		rejectedTopic = fToReject
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			key, mat, err := app.FindingDecisionIdentity(tx, rejectedTopic)
			Expect(err).NotTo(HaveOccurred())
			return tx.SaveFindingDecision(domain.FindingDecision{
				Key: key, Material: mat, Kind: "topic_assignment", Action: "reject",
				FindingID: rejectedTopic.ID, VersionIDs: []string{ver1}, Actor: f.ownerID, Revision: 1, At: f.now.Format(time.RFC3339Nano),
			}, 0)
		})).To(Succeed())

		fSuppressed, err := f.mgr.ProposeTopic(f.ctx, cred, appmanager.ProposeTopicArgs{
			DocumentID: doc1, VersionID: ver1, Topic: "deprecated", EvidenceBasis: "explanation_text",
			Rationale: "same rejected topic", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(fSuppressed.Status).To(Equal("rejected"))
		Expect(fSuppressed.Reason).To(Equal("owner_decision_suppressed"))
	})

	It("turns an accepted text correction into an unpublished draft, publishes a new version keeping prior version/Notes/Review intact, and refuses non-match/ambiguous/stale-base (T-012-02-05)", func() {
		f := newFixture()
		proj := f.createProject("ProjCorrect")
		origIndex := "<html><body><h1>Guide</h1><p>Old Value</p><p>Keep Me</p></body></html>"
		origAux := "aux content untouched\n"
		docID, ver1 := f.seedDoc(proj, "Mutable Guide", "active", map[string]string{
			"index.html": origIndex,
			"aux.txt":    origAux,
		})
		// Seed personal Review & Note on ver1.
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			revAt := f.now.Format(time.RFC3339Nano)
			Expect(tx.SaveReview(
				domain.Review{OwnerID: f.ownerID, VersionID: ver1, State: "reviewed", ReviewedAt: &revAt, Revision: 1},
				domain.ReviewEvent{ID: mustID(), VersionID: ver1, Action: "complete", OldState: "unreviewed", NewState: "reviewed", ActorSession: "s1", OperationID: mustID(), CreatedAt: revAt},
			)).To(Succeed())
			noteID := mustID()
			body := "important owner note"
			anchor := domain.AnnotationAnchor{VersionID: ver1}
			return tx.SaveAnnotation(domain.Annotation{
				ID: noteID, OwnerID: f.ownerID, DocumentID: docID, OriginalAnchor: anchor, Anchor: anchor,
				Body: &body, CreatedAt: revAt, UpdatedAt: revAt, Revision: 1,
			})
		})).To(Succeed())

		credPath := filepath.Join(f.tmpDir, "cred5.json")
		cred, err := f.mgr.IssueCredential(f.ctx, "attempt-5", "codex", time.Hour, credPath)
		Expect(err).NotTo(HaveOccurred())
		ev := []domain.FindingEvidence{{Kind: "explanation_text", VersionID: ver1}}

		// Non-matching correction refused without candidate.
		fNoMatch, err := f.mgr.ProposeTextCorrection(f.ctx, cred, appmanager.ProposeTextCorrectionArgs{
			DocumentID: docID, BaseVersionID: ver1, PagePath: "index.html",
			OldText: "DOES NOT EXIST", NewText: "X", Rationale: "bad match", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = f.mgr.AcceptTextCorrection(f.ctx, f.ownerID, fNoMatch.ID, fNoMatch.ETag)
		Expect(err).To(MatchError(domain.ErrManagerNoMatch))

		// Ambiguous correction refused without candidate.
		fAmbig, err := f.mgr.ProposeTextCorrection(f.ctx, cred, appmanager.ProposeTextCorrectionArgs{
			DocumentID: docID, BaseVersionID: ver1, PagePath: "index.html",
			OldText: "<p>", NewText: "<div>", Rationale: "ambiguous tag", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = f.mgr.AcceptTextCorrection(f.ctx, f.ownerID, fAmbig.ID, fAmbig.ETag)
		Expect(err).To(MatchError(domain.ErrManagerAmbiguous))

		// Valid exact single-match correction creates unpublished draft candidate.
		fValid, err := f.mgr.ProposeTextCorrection(f.ctx, cred, appmanager.ProposeTextCorrectionArgs{
			DocumentID: docID, BaseVersionID: ver1, PagePath: "index.html",
			OldText: "Old Value", NewText: "New Value", Rationale: "fix outdated value", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(fValid.Status).To(Equal("proposed"))

		res, err := f.mgr.AcceptTextCorrection(f.ctx, f.ownerID, fValid.ID, fValid.ETag)
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Draft.State).To(Equal("ready"))

		// Document still points to ver1 before owner publishes!
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			d, err := tx.Document(docID)
			Expect(err).NotTo(HaveOccurred())
			Expect(d.LatestVersionID).To(Equal(ver1))
			return nil
		})).To(Succeed())

		// Owner publishes draft through existing PublishDraft.
		pubResp, err := f.imports.PublishDraft(f.ctx, f.ownerTok, mustID(), res.DraftID, res.Draft.ETag)
		Expect(err).NotTo(HaveOccurred())
		Expect(pubResp.Status).To(Equal(200))

		// Verify new version is sequence 2, ONLY index.html changed, aux.txt shares exact immutable hash,
		// and prior version ver1, Review, and Notes remain intact and untransferred.
		var ver2 string
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			d, err := tx.Document(docID)
			Expect(err).NotTo(HaveOccurred())
			ver2 = d.LatestVersionID
			Expect(ver2).NotTo(Equal(ver1))

			v1, err := tx.PublishedVersion(ver1)
			Expect(err).NotTo(HaveOccurred())
			v2, err := tx.PublishedVersion(ver2)
			Expect(err).NotTo(HaveOccurred())
			Expect(v2.Sequence).To(Equal(int64(2)))
			Expect(v2.BaseVersionID).To(Equal(ver1))

			aux1, err := tx.QueryEntry(v1.ContentSetID, "aux.txt")
			Expect(err).NotTo(HaveOccurred())
			aux2, err := tx.QueryEntry(v2.ContentSetID, "aux.txt")
			Expect(err).NotTo(HaveOccurred())
			Expect(aux2.Hash).To(Equal(aux1.Hash))

			// Review intact on ver1, NOT transferred to ver2.
			rs1, err := tx.Review(f.ownerID, ver1)
			Expect(err).NotTo(HaveOccurred())
			Expect(rs1.State).To(Equal("reviewed"))
			_, err = tx.Review(f.ownerID, ver2)
			Expect(err).To(MatchError(domain.ErrNotFound))

			// Notes intact on ver1.
			notes1, err := tx.Annotations(f.ownerID, ver1, "", 10)
			Expect(err).NotTo(HaveOccurred())
			Expect(notes1).To(HaveLen(1))
			return nil
		})).To(Succeed())

		// Verify exact targeted byte replacement on ver2 while ver1 keeps original bytes.
		l1, err := f.mgr.ReadFileLines(f.ctx, appmanager.ReadFileLinesArgs{VersionID: ver1, Path: "index.html"})
		Expect(err).NotTo(HaveOccurred())
		Expect(l1.Lines[0].Text).To(Equal(origIndex))
		l2, err := f.mgr.ReadFileLines(f.ctx, appmanager.ReadFileLinesArgs{VersionID: ver2, Path: "index.html"})
		Expect(err).NotTo(HaveOccurred())
		Expect(l2.Lines[0].Text).To(Equal(strings.Replace(origIndex, "Old Value", "New Value", 1)))

		// Stale-base correction on ver1 is now refused without a partial candidate.
		fStale, err := f.mgr.ProposeTextCorrection(f.ctx, cred, appmanager.ProposeTextCorrectionArgs{
			DocumentID: docID, BaseVersionID: ver1, PagePath: "index.html",
			OldText: "Keep Me", NewText: "Changed", Rationale: "stale base", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = f.mgr.AcceptTextCorrection(f.ctx, f.ownerID, fStale.ID, fStale.ETag)
		Expect(err).To(MatchError(domain.ErrManagerStaleBase))
	})

	It("durably persists tool call audit across restart (T-012-02-06)", func() {
		f := newFixture()
		credPath := filepath.Join(f.tmpDir, "cred6.json")
		cred, err := f.mgr.IssueCredential(f.ctx, "attempt-6", "codex", time.Hour, credPath)
		Expect(err).NotTo(HaveOccurred())

		_ = f.mcpRoundTrip(credPath, "attempt-6",
			map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "list_documents", "arguments": map[string]any{"limit": 5}}},
			map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": "publish_draft", "arguments": map[string]any{"draft_id": "x"}}},
		)

		f.reopen()

		page, err := f.mgr.ListToolCalls(f.ctx, cred.AttemptID, 0, 10)
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Items).To(HaveLen(2))
		Expect(page.Items[0].ToolName).To(Equal("list_documents"))
		Expect(page.Items[0].Outcome).To(Equal("ok"))
		Expect(page.Items[0].ArgsSHA256).To(Equal(domain.HashManagerArgs(json.RawMessage(`{"limit":5}`))))
		Expect(page.Items[1].ToolName).To(Equal("publish_draft"))
		Expect(page.Items[1].Outcome).To(Equal("denied"))
		Expect(page.Items[1].ErrorCode).To(Equal("DENIED"))
	})

	It("satisfies herdr-review remediation regressions (H1-H5, M1-M11, L1)", func() {
		f := newFixture()
		proj := f.createProject("ProjRem")
		doc1, ver1 := f.seedDoc(proj, "Rem Doc 1", "active", map[string]string{
			"index.html": "<html><body><p>aaa</p><p>target-old</p></body></html>",
		})
		doc2, ver2 := f.seedDoc(proj, "Rem Doc 2", "active", map[string]string{
			"index.html": "<html><body><p>doc2</p></body></html>",
		})
		credPath := filepath.Join(f.tmpDir, "cred-rem.json")
		cred, err := f.mgr.IssueCredential(f.ctx, "attempt-rem", "codex", time.Hour, credPath)
		Expect(err).NotTo(HaveOccurred())
		ev := []domain.FindingEvidence{{Kind: "explanation_text", VersionID: ver1}}

		// M3: model-supplied source_verified is downgraded server-side to explanation_text.
		fTopic, err := f.mgr.ProposeTopic(f.ctx, cred, appmanager.ProposeTopicArgs{
			DocumentID: doc1, VersionID: ver1, Topic: "security", EvidenceBasis: "source_verified",
			Rationale: "check basis", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		var tProp map[string]any
		Expect(json.Unmarshal(fTopic.Proposal, &tProp)).To(Succeed())
		Expect(tProp["evidence_basis"]).To(Equal("explanation_text"))

		// H3: synthetic manager scan job is immediately completed (never queued).
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			j, err := tx.Job(fTopic.JobID)
			Expect(err).NotTo(HaveOccurred())
			Expect(j.State).To(Equal("completed"))
			return nil
		})).To(Succeed())

		// M4: disabled policy category refuses proposal before recording finding.
		f.setAutoApplyPolicy(proj, "disabled", "propose")
		_, err = f.mgr.ProposeRelation(f.ctx, cred, appmanager.ProposeRelationArgs{
			DocumentID: doc1, VersionID: ver1, TargetDocumentID: doc2, TargetVersionID: ver2,
			RelationType: "supports", MechanismKey: "m-dis", Rationale: "should refuse", Evidence: ev,
		})
		Expect(err).To(MatchError(ContainSubstring("disabled")))

		// Enable auto for both with a fresh attempt credential (admitted run ceilings never widen retroactively).
		f.setAutoApplyPolicy(proj, "auto", "auto")
		credH5, err := f.mgr.IssueCredential(f.ctx, "att-h5-auto", "codex", time.Hour, filepath.Join(f.tmpDir, "cred-h5-auto.json"))
		Expect(err).NotTo(HaveOccurred())
		for i := 0; i < 2; i++ {
			_, err = f.mgr.ProposeRelation(f.ctx, credH5, appmanager.ProposeRelationArgs{
				DocumentID: doc1, VersionID: ver1, TargetDocumentID: doc2, TargetVersionID: ver2,
				RelationType: "supports", MechanismKey: "m-" + string(rune('a'+i)), Rationale: "rel", Evidence: ev,
			})
			Expect(err).NotTo(HaveOccurred())
		}
		_, err = f.mgr.ProposeTopic(f.ctx, credH5, appmanager.ProposeTopicArgs{
			DocumentID: doc1, VersionID: ver1, Topic: "t-a", Rationale: "top", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = f.mgr.ProposeTopic(f.ctx, credH5, appmanager.ProposeTopicArgs{
			DocumentID: doc1, VersionID: ver1, Topic: "t-b", Rationale: "top", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(f.mgr.RecordAttemptFacts(f.ctx, credH5.AttemptID, domain.ManagerAttemptFacts{HasFinalOutput: true})).To(Succeed())
		_, err = f.mgr.SettleAttemptFindings(f.ctx, credH5.AttemptID)
		Expect(err).NotTo(HaveOccurred())

		// H5: paginate limit=1 across both kinds -> exact 2 relations + 2 topics, zero dropped.
		relCount, topCount := 0, 0
		cur := ""
		for {
			rt, err := f.mgr.ListRelationsAndTopics(f.ctx, appmanager.ListRelationsTopicsArgs{VersionID: ver1, Limit: 1, Cursor: cur})
			Expect(err).NotTo(HaveOccurred())
			relCount += len(rt.Relations)
			topCount += len(rt.Topics)
			if rt.NextCursor == nil {
				break
			}
			cur = *rt.NextCursor
		}
		Expect(relCount).To(Equal(2))
		Expect(topCount).To(Equal(2)) // t-a + t-b (security stayed proposed under propose mode)

		// L1: overlapping match "aa" inside "aaa" refused as ambiguous.
		fOverlap, err := f.mgr.ProposeTextCorrection(f.ctx, cred, appmanager.ProposeTextCorrectionArgs{
			DocumentID: doc1, BaseVersionID: ver1, PagePath: "index.html",
			OldText: "aa", NewText: "bb", Rationale: "overlap test", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = f.mgr.AcceptTextCorrection(f.ctx, f.ownerID, fOverlap.ID, fOverlap.ETag)
		Expect(err).To(MatchError(domain.ErrManagerAmbiguous))

		// M9 + H1 + M10: HTTP POST /correction-draft replays 201 on duplicate Idempotency-Key,
		// produces nested version metadata, and writes minimal applied_ref_json without page_path.
		fCorr, err := f.mgr.ProposeTextCorrection(f.ctx, cred, appmanager.ProposeTextCorrectionArgs{
			DocumentID: doc1, BaseVersionID: ver1, PagePath: "index.html",
			OldText: "target-old", NewText: "target-new", Rationale: "valid corr", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		h := httpmanager.New(f.mgr, f.auth)
		idemKey := mustID()
		req1 := httptest.NewRequest(http.MethodPost, "/api/v1/findings/"+fCorr.ID+"/correction-draft", nil)
		req1.Header.Set("Authorization", "Bearer "+f.ownerTok)
		req1.Header.Set("Idempotency-Key", idemKey)
		req1.Header.Set("If-Match", fCorr.ETag)
		w1 := httptest.NewRecorder()
		h.ServeHTTP(w1, req1)
		Expect(w1.Code).To(Equal(http.StatusCreated))

		// Exact retry with same Idempotency-Key replays 201 with identical body.
		req2 := httptest.NewRequest(http.MethodPost, "/api/v1/findings/"+fCorr.ID+"/correction-draft", nil)
		req2.Header.Set("Authorization", "Bearer "+f.ownerTok)
		req2.Header.Set("Idempotency-Key", idemKey)
		req2.Header.Set("If-Match", fCorr.ETag)
		w2 := httptest.NewRecorder()
		h.ServeHTTP(w2, req2)
		Expect(w2.Code).To(Equal(http.StatusCreated))
		Expect(w2.Body.String()).To(MatchJSON(w1.Body.String()))

		var corrResp struct {
			Data domain.ManagerCorrectionResult `json:"data"`
		}
		Expect(json.Unmarshal(w1.Body.Bytes(), &corrResp)).To(Succeed())
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			// M10: minimal applied_ref_json (no page_path / payload_sha256)
			cf, err := tx.Finding(fCorr.ID)
			Expect(err).NotTo(HaveOccurred())
			Expect(string(cf.AppliedRef)).NotTo(ContainSubstring("page_path"))
			Expect(string(cf.AppliedRef)).NotTo(ContainSubstring("payload_sha256"))
			// H1: nested metadata schema
			d, err := tx.Draft(corrResp.Data.DraftID)
			Expect(err).NotTo(HaveOccurred())
			var meta map[string]any
			Expect(json.Unmarshal(d.Metadata, &meta)).To(Succeed())
			Expect(meta["version"]).To(BeAssignableToTypeOf(map[string]any{}))
			Expect(meta["content"]).To(BeAssignableToTypeOf(map[string]any{}))
			Expect(meta["document"]).To(BeAssignableToTypeOf(map[string]any{}))
			return nil
		})).To(Succeed())

		// H2: existing ready draft on doc1 refuses a second correction draft cleanly.
		fSecond, err := f.mgr.ProposeTextCorrection(f.ctx, cred, appmanager.ProposeTextCorrectionArgs{
			DocumentID: doc1, BaseVersionID: ver1, PagePath: "index.html",
			OldText: "target-old", NewText: "target-alt", Rationale: "conflict test", Evidence: ev,
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = f.mgr.AcceptTextCorrection(f.ctx, f.ownerID, fSecond.ID, fSecond.ETag)
		Expect(err).To(MatchError(domain.ErrConflict))

		// M8: limit=200 emits next_cursor when 201 tool calls exist.
		for i := 0; i < 201; i++ {
			Expect(f.mgr.RecordToolCall(f.ctx, cred, "list_documents", json.RawMessage(`{}`), "ok", "")).To(Succeed())
		}
		p200, err := f.mgr.ListToolCalls(f.ctx, cred.AttemptID, 0, 200)
		Expect(err).NotTo(HaveOccurred())
		Expect(p200.Items).To(HaveLen(200))
		Expect(p200.NextCursor).NotTo(BeNil())
	})

	It("returns hits from mgr.Search on search_indexes.state='complete' for single/mixed-case/multi-word queries and excludes trash", func() {
		f := newFixture()
		proj := f.createProject("Search Proj")
		docActive, verActive := f.seedDoc(proj, "Retry Policy", "active", map[string]string{
			"index.html": "<html><body><p>Retry re-runs only failed roles.</p></body></html>",
		})
		_, verTrash := f.seedDoc(proj, "Trashed Retry", "trash", map[string]string{
			"index.html": "<html><body><p>Retry secret in trash.</p></body></html>",
		})

		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			for _, v := range []struct {
				id, title, body, disp string
			}{
				{verActive, "Retry Policy", "retry re-runs only failed roles.", "Retry re-runs only failed roles."},
				{verTrash, "Trashed Retry", "retry secret in trash.", "Retry secret in trash."},
			} {
				if err := tx.PutSearchIndex(domain.SearchIndex{
					VersionID: v.id, ExtractorRevision: 2, Revision: 1, DiscoveryComplete: true, State: "complete",
				}); err != nil {
					return err
				}
				uid, err := tx.PutSearchUnit(domain.SearchUnit{
					VersionID: v.id, Kind: "page", PagePath: "index.html", Title: v.title,
					State: "ready", BodyState: "complete", AnchorState: "not_applicable",
				})
				if err != nil {
					return err
				}
				if err := tx.PutSearchChunk(domain.SearchChunk{
					UnitID: uid, Part: "body", Ordinal: 0,
					Title: v.title, Path: "index.html", Body: v.body, DisplayBody: v.disp,
				}); err != nil {
					return err
				}
				// Mirror search/worker.go dual even/odd chunks so mgr.Search must dedup by Unit.ID.
				if err := tx.PutSearchChunk(domain.SearchChunk{
					UnitID: uid, Part: "body", Ordinal: 1,
					Title: v.title, Path: "index.html", Body: v.body, DisplayBody: v.disp,
				}); err != nil {
					return err
				}
			}
			return nil
		})).To(Succeed())

		for _, q := range []string{"retry", "Retry", "failed roles"} {
			res, err := f.mgr.Search(f.ctx, appmanager.SearchArgs{Query: q})
			Expect(err).NotTo(HaveOccurred())
			Expect(res.Items).To(HaveLen(1), "query=%q", q)
			Expect(res.Items[0].DocumentID).To(Equal(docActive))
			Expect(res.Items[0].VersionID).To(Equal(verActive))
		}
		empty, err := f.mgr.Search(f.ctx, appmanager.SearchArgs{Query: "nonexistentterm"})
		Expect(err).NotTo(HaveOccurred())
		Expect(empty.Items).To(BeEmpty())
	})

	It("exposes MCP list_proposals returning non-Trash proposals with filters and auditing", func() {
		f := newFixture()
		proj := f.createProject("List Proposals Proj")
		docActive, verActive := f.seedDoc(proj, "Active Doc", "active", map[string]string{
			"index.html": "<html><body><p>old-text here</p></body></html>",
		})
		docTrash, verTrash := f.seedDoc(proj, "Trash Doc", "active", map[string]string{
			"index.html": "<html><body><p>trash-old here</p></body></html>",
		})
		credPath := filepath.Join(f.tmpDir, "list-prop-cred.json")
		cred, err := f.mgr.IssueCredential(f.ctx, "attempt-list-prop", "claude", time.Minute, credPath)
		Expect(err).NotTo(HaveOccurred())

		evActive := []domain.FindingEvidence{{Kind: "explanation_text", VersionID: verActive, PagePath: "index.html"}}
		evTrash := []domain.FindingEvidence{{Kind: "explanation_text", VersionID: verTrash, PagePath: "index.html"}}
		fCorr, err := f.mgr.ProposeTextCorrection(f.ctx, cred, appmanager.ProposeTextCorrectionArgs{
			DocumentID: docActive, BaseVersionID: verActive, PagePath: "index.html",
			OldText: "old-text", NewText: "new-text", Rationale: "active fix", Evidence: evActive,
		})
		Expect(err).NotTo(HaveOccurred())
		fTrash, err := f.mgr.ProposeTextCorrection(f.ctx, cred, appmanager.ProposeTextCorrectionArgs{
			DocumentID: docTrash, BaseVersionID: verTrash, PagePath: "index.html",
			OldText: "trash-old", NewText: "trash-new", Rationale: "trash fix", Evidence: evTrash,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(fTrash.ID).NotTo(BeEmpty())
		fRelTrash, err := f.mgr.ProposeRelation(f.ctx, cred, appmanager.ProposeRelationArgs{
			DocumentID: docActive, VersionID: verActive,
			TargetDocumentID: docTrash, TargetVersionID: verTrash,
			RelationType: "related", MechanismKey: "trash-target",
			Rationale: "links to doc later trashed", Evidence: evActive,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(fRelTrash.ID).NotTo(BeEmpty())

		// Trash docTrash so MCP list_proposals must exclude its proposal.
		nowStamp := f.now.Format(time.RFC3339Nano)
		Expect(f.store.Write(f.ctx, func(tx app.WriteTx) error {
			d, err := tx.Document(docTrash)
			if err != nil {
				return err
			}
			planID := mustID()
			plan := domain.LifecyclePlan{
				ID:                  planID,
				OwnerID:             f.ownerID,
				DocumentID:          docTrash,
				Operation:           "trash",
				State:               "open",
				From:                "active",
				To:                  "trash",
				ExpectedRevision:    d.Revision,
				ConfigRevision:      1,
				PermissionsRevision: 1,
				ExpiresAt:           f.now.Add(time.Hour).Format(time.RFC3339Nano),
				Digest:              domain.ManagementDigest([]string{planID}),
				Impact:              map[string]int{},
			}
			if err := tx.PutLifecyclePlan(plan, nil); err != nil {
				return err
			}
			return tx.CommitLifecycle(plan, domain.LifecycleResult{
				OperationID: mustID(),
				PlanID:      planID,
				DocumentID:  docTrash,
				Lifecycle:   "trash",
				Revision:    d.Revision + 1,
				Changed:     true,
			}, nowStamp)
		})).To(Succeed())

		resps := f.mcpRoundTrip(credPath, cred.AttemptID,
			map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"},
			map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{
				"name":      "list_proposals",
				"arguments": map[string]any{"document_id": docActive, "kind": "new_version_proposal", "status": "proposed"},
			}},
		)
		Expect(resps).To(HaveLen(2))
		toolList := resps[0]["result"].(map[string]any)["tools"].([]any)
		Expect(toolList).To(HaveLen(15))

		callRes := resps[1]["result"].(map[string]any)
		Expect(callRes["isError"]).To(BeNil())
		txt := callRes["content"].([]any)[0].(map[string]any)["text"].(string)
		var page domain.ManagerProposalPage
		Expect(json.Unmarshal([]byte(txt), &page)).To(Succeed())
		Expect(page.Items).To(HaveLen(1))
		Expect(page.Items[0].FindingID).To(Equal(fCorr.ID))

		// Unfiltered call still omits the Trashed document's proposal.
		respsAll := f.mcpRoundTrip(credPath, cred.AttemptID,
			map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/call", "params": map[string]any{
				"name":      "list_proposals",
				"arguments": map[string]any{},
			}},
		)
		txtAll := respsAll[0]["result"].(map[string]any)["content"].([]any)[0].(map[string]any)["text"].(string)
		var pageAll domain.ManagerProposalPage
		Expect(json.Unmarshal([]byte(txtAll), &pageAll)).To(Succeed())
		Expect(pageAll.Items).To(HaveLen(1))
		Expect(pageAll.Items[0].FindingID).To(Equal(fCorr.ID))

		calls, err := f.mgr.ListToolCalls(f.ctx, cred.AttemptID, 0, 20)
		Expect(err).NotTo(HaveOccurred())
		Expect(calls.Items).To(HaveLen(2))
		Expect(calls.Items[0].ToolName).To(Equal("list_proposals"))
		Expect(calls.Items[0].Outcome).To(Equal("ok"))
	})
})

func ptr(s string) *string { return &s }
