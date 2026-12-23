package foundation_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/ai/codex"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/generation"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/memnet"
	"haeryong.local/haeryong/skills"
)

const workflowGrantsPath = "/local/v1/workflow-grants"

func workflowTestID() string { id, e := service.NewID(); Expect(e).NotTo(HaveOccurred()); return id }

func workflowSignature(key, sigDomain, nonce string, body []byte) string {
	rawKey, _ := hex.DecodeString(key)
	mac := hmac.New(sha256.New, rawKey)
	mac.Write([]byte(sigDomain))
	mac.Write([]byte{0})
	mac.Write([]byte(nonce))
	mac.Write([]byte{0})
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func workflowRequestProof(p service.Profile, id service.Identity, nonce, method, reqPath, opKey, token string, body []byte) string {
	bodyDigest := sha256.Sum256(body)
	credential := sha256.Sum256([]byte(token))
	return workflowSignature(p.ControlKey, "workflow-request-v1", nonce, []byte(method+"\n"+reqPath+"\n"+id.InstanceID+"\n"+p.ProfileID+"\n"+p.LibraryID+"\n"+opKey+"\n"+hex.EncodeToString(credential[:])+"\n"+hex.EncodeToString(bodyDigest[:])))
}

type loopbackListener struct {
	net.Listener
}

type loopbackConn struct {
	net.Conn
}

func (c loopbackConn) RemoteAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 54321}
}

func (l loopbackListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return loopbackConn{Conn: conn}, nil
}

type workflowMemFileReader struct {
	fs *memfs.MemFS
}

func (m workflowMemFileReader) Open(_ context.Context, root, rel string) (io.ReadCloser, error) {
	clean := path.Clean("/" + strings.TrimPrefix(rel, "/"))
	full := path.Join(root, strings.TrimPrefix(clean, "/"))
	b, err := m.fs.ReadFile(full)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func workflowFixture() (context.Context, *storagetest.MemoryStore, *localcontrol.HTTP, *http.Client, service.Profile, service.Identity, string, string) {
	store := storagetest.New()
	store.SetProviderRegistry(domain.NewProviderRegistry(codex.Declaration()))
	core := appauth.New(store)
	baseCtx := context.Background()
	pair, e := core.CreatePairing(baseCtx, "http://127.0.0.1:9270", "owner workflow fixture", "fixture")
	Expect(e).NotTo(HaveOccurred())
	_, e = core.BootstrapDecide(baseCtx, domain.PairingDecision{ID: pair.ID, Code: pair.Code, Origin: pair.Origin, ETag: pair.ETag, OperationID: workflowTestID(), Action: "approve"})
	Expect(e).NotTo(HaveOccurred())
	redeemed, e := core.Poll(baseCtx, pair.ID, pair.PollingSecret, pair.Origin)
	Expect(e).NotTo(HaveOccurred())
	health, e := store.Health(baseCtx)
	Expect(e).NotTo(HaveOccurred())
	profile := service.Profile{
		Name:       "workflow",
		ProfileID:  workflowTestID(),
		LibraryID:  health.Library.ID,
		DataDir:    "/mem/workflow-library",
		ControlKey: strings.Repeat("5a", 32),
	}
	pipeLn := memnet.NewPipeListenerWithAddr("tcp4", "127.0.0.1:9299")
	endpoint := &localcontrol.HTTP{
		Auth: core,
		Listen: func(_, _ string) (net.Listener, error) {
			return loopbackListener{Listener: pipeLn}, nil
		},
	}
	id := service.Identity{
		InstanceID: workflowTestID(),
		LibraryID:  profile.LibraryID,
		ProfileID:  profile.ProfileID,
		API:        service.APIVersion,
		Storage:    service.StorageState{Ready: true},
	}
	ctx := localcontrol.WithDialContext(baseCtx, pipeLn.DialContext)
	id, e = endpoint.Start(ctx, profile, id, 9299, func() {})
	Expect(e).NotTo(HaveOccurred())
	DeferCleanup(func() {
		Expect(endpoint.Close(baseCtx)).To(Succeed())
		Expect(<-endpoint.Done()).To(Succeed())
	})
	httpClient := &http.Client{
		Transport: &http.Transport{DialContext: pipeLn.DialContext},
		Timeout:   5 * time.Second,
	}
	return ctx, store, endpoint, httpClient, profile, id, redeemed.Token, health.Library.UnfiledProjectID
}

func workflowRequest(project string) (appauth.WorkflowGrantRequest, string) {
	secret, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	return appauth.WorkflowGrantRequest{BindingID: workflowTestID(), CredentialID: workflowTestID(), TokenVerifier: sec.Verifier("workflow", secret), Workflow: "generation", ProjectID: project, ProviderID: "codex", SourceSelection: []byte(`{}`)}, secret
}

func workflowSealed(core *importer.Service, token, project string) string {
	GinkgoHelper()
	ctx := context.Background()
	target, _ := json.Marshal(map[string]any{"project_id": project, "document_id": nil})
	r, e := core.Create(ctx, token, workflowTestID(), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: target})
	Expect(e).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	body := []byte("<html>immutable prior explanation</html>")
	hash := sha256.Sum256(body)
	length := int64(len(body))
	ack, e := core.Put(ctx, token, created.ID, importer.Chunk{Path: "prior.html", Kind: "file", Hash: hex.EncodeToString(hash[:]), Length: &length, Final: true}, bytes.NewReader(body))
	Expect(e).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, e = core.Complete(ctx, token, created.ID, workflowTestID(), cp)
	Expect(e).NotTo(HaveOccurred())
	var queued struct {
		Job string `json:"job_id"`
	}
	Expect(json.Unmarshal(r.Body, &queued)).To(Succeed())
	Expect(core.Process(ctx, queued.Job)).To(Succeed())
	return created.ID
}

func workflowPrior(store *storagetest.MemoryStore, core *importer.Service, token, project string) string {
	GinkgoHelper()
	ctx := context.Background()
	upload := workflowSealed(core, token, project)
	r, e := core.Import(ctx, token, workflowTestID(), importer.ImportRequest{UploadID: upload, ProjectID: project, DocumentPresent: true})
	Expect(e).NotTo(HaveOccurred())
	var queued struct {
		Job string `json:"job_id"`
	}
	Expect(json.Unmarshal(r.Body, &queued)).To(Succeed())
	Expect(core.Process(ctx, queued.Job)).To(Succeed())
	j, e := store.Job(ctx, queued.Job)
	Expect(e).NotTo(HaveOccurred())
	var result struct {
		Version string `json:"version_id"`
	}
	Expect(json.Unmarshal(j.Result, &result)).To(Succeed())
	Expect(result.Version).NotTo(BeEmpty())
	return result.Version
}

var _ = It("GGR05 protected issuer keeps prior project readable but refuses fresh generation body source capture and import effects there", Label("integration"), func() {
	ctx, store, endpoint, _, profile, id, owner, a := workflowFixture()
	b := workflowTestID()
	Expect(store.Write(ctx, func(tx app.WriteTx) error { return tx.CreateProject(domain.Project{ID: b, Name: "prior project"}) })).To(Succeed())
	imports := importer.New(store, endpoint.Auth, store, staging.New())
	prior := workflowPrior(store, imports, owner, b)
	fs := memfs.New()
	root := "/mem/prior-source"
	Expect(fs.MkdirAll(root, 0700)).To(Succeed())
	Expect(fs.WriteFile(path.Join(root, "source.txt"), []byte("prior project source"), 0600)).To(Succeed())
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var value map[string]any
		if e = json.Unmarshal(cfg.Value, &value); e != nil {
			return e
		}
		projects, _ := value["projects"].(map[string]any)
		if projects == nil {
			projects = map[string]any{}
			value["projects"] = projects
		}
		projects[b] = map[string]any{"sources": []domain.ManagedSourceMapping{{SourceID: "prior-source", Kind: "files", RootPath: root, RetentionMode: "selected_snapshot", ProviderIDs: []string{"codex"}}}}
		cfg.Value, e = json.Marshal(value)
		if e != nil {
			return e
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())
	input, token := workflowRequest(a)
	input.VersionIDs = []string{prior}
	_, e := localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, workflowTestID(), input)
	Expect(e).NotTo(HaveOccurred())
	actor, e := endpoint.Auth.Authenticate(ctx, token)
	Expect(e).NotTo(HaveOccurred())
	Expect(endpoint.Auth.Authority(token).Authorize(ctx, domain.Request{Key: domain.OperationKey{PrincipalID: actor.PrincipalID}, Method: "GET", Target: "/api/v1/versions/" + prior})).To(Succeed())
	var priorBytes []byte
	Expect(query.New(store, endpoint.Auth, store).ReadFile(ctx, token, prior, "prior.html", false, func(_ query.ResolvedFile, r io.ReadSeeker) error {
		var e error
		priorBytes, e = io.ReadAll(r)
		return e
	})).To(Succeed())
	Expect(string(priorBytes)).To(Equal("<html>immutable prior explanation</html>"))
	skill, e := skills.Owned()
	Expect(e).NotTo(HaveOccurred())
	skillPath := "/mem/owned-skills/" + skill.SHA256 + "/use-haeryong/SKILL.md"
	sources := source.New(store, endpoint.Auth, store, nil)
	sources.Files = workflowMemFileReader{fs: fs}
	gen := generation.New(store, endpoint.Auth, sources, domain.GenerationInvocation{SkillPath: skillPath, SkillSHA: skill.SHA256, SkillVersion: skill.Version}, codex.SemanticRequestSHA)
	request := generation.Request{ProjectID: a, DocumentPresent: true, Intent: "draft", Prompt: "Explain this project", ProviderID: "codex"}
	_, e = gen.Start(ctx, token, workflowTestID(), request)
	Expect(e).NotTo(HaveOccurred(), "selected project remains usable")
	request.ProjectID = b
	_, generationErr := gen.Start(ctx, token, workflowTestID(), request)
	bodyTarget, _ := json.Marshal(map[string]any{"operation_id": workflowTestID(), "action": "generation", "project_id": b, "document_id": nil})
	_, bodyErr := imports.Create(ctx, token, workflowTestID(), importer.CreateRequest{Purpose: "body", InputMode: "object", Target: bodyTarget})
	_, captureErr := sources.Capture(ctx, token, workflowTestID(), b, source.CaptureRequest{VersionID: prior, SourceMode: "current", ProviderID: "codex", Selections: []source.CaptureSelection{{SourceID: "prior-source", Paths: []source.CapturePath{{Path: "source.txt"}}}}})
	input, importToken := workflowRequest(a)
	input.Workflow = "import"
	input.VersionIDs = []string{prior}
	_, e = localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, workflowTestID(), input)
	Expect(e).NotTo(HaveOccurred())
	resultTarget, _ := json.Marshal(map[string]any{"project_id": b, "document_id": nil})
	_, importStageErr := imports.Create(ctx, importToken, workflowTestID(), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: resultTarget})
	metadataTarget, _ := json.Marshal(map[string]any{"operation_id": workflowTestID(), "action": "import", "project_id": b, "document_id": nil})
	_, metadataErr := imports.Create(ctx, importToken, workflowTestID(), importer.CreateRequest{Purpose: "metadata", InputMode: "object", Target: metadataTarget})
	AddReportEntry("prior-read versus output authority", map[string]bool{"generation_denied": errors.Is(generationErr, domain.ErrDenied), "body_denied": errors.Is(bodyErr, domain.ErrDenied), "source_capture_denied": errors.Is(captureErr, domain.ErrDenied), "import_staging_denied": errors.Is(importStageErr, domain.ErrDenied)})
	Expect(generationErr).To(MatchError(domain.ErrDenied))
	Expect(bodyErr).To(MatchError(domain.ErrDenied))
	Expect(captureErr).To(MatchError(domain.ErrDenied))
	Expect(importStageErr).To(MatchError(domain.ErrDenied))
	Expect(metadataErr).To(MatchError(domain.ErrDenied))
})

var _ = It("GGR06 protected selection change does not expand an older import credential or invalidate its accepted import and receipt", Label("integration"), func() {
	ctx, store, endpoint, _, profile, id, owner, a := workflowFixture()
	b := workflowTestID()
	Expect(store.Write(ctx, func(tx app.WriteTx) error { return tx.CreateProject(domain.Project{ID: b, Name: "second project"}) })).To(Succeed())
	imports := importer.New(store, endpoint.Auth, store, staging.New())
	va, vb := workflowPrior(store, imports, owner, a), workflowPrior(store, imports, owner, b)
	input, oldToken := workflowRequest(b)
	input.Workflow, input.VersionIDs = "import", []string{va, vb}
	grant, e := localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, workflowTestID(), input)
	Expect(e).NotTo(HaveOccurred())
	u1, u2 := workflowSealed(imports, oldToken, b), workflowSealed(imports, oldToken, b)
	k := workflowTestID()
	request := importer.ImportRequest{UploadID: u1, DocumentPresent: true}
	accepted, e := imports.Import(ctx, oldToken, k, request)
	Expect(e).NotTo(HaveOccurred())
	var queued struct {
		Job string `json:"job_id"`
	}
	Expect(json.Unmarshal(accepted.Body, &queued)).To(Succeed())
	rotated, newToken := workflowRequest(a)
	rotated.Workflow, rotated.VersionIDs, rotated.BindingID = "import", []string{va, vb}, input.BindingID
	rotated.ExpectedSelectionRevision = grant.Selection.Revision
	_, e = localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, workflowTestID(), rotated)
	Expect(e).NotTo(HaveOccurred())
	_, e = endpoint.Auth.Authenticate(ctx, oldToken)
	Expect(e).NotTo(HaveOccurred(), "selection change need not revoke the older credential")
	_, e = imports.Import(ctx, oldToken, workflowTestID(), importer.ImportRequest{UploadID: u2, DocumentPresent: true})
	Expect(e).To(MatchError(domain.ErrDenied), "sealed upload and omitted project cannot bypass fresh admission")
	_, e = imports.Validate(ctx, oldToken, workflowTestID(), importer.ImportRequest{UploadID: u2, DocumentPresent: true})
	Expect(e).To(MatchError(domain.ErrDenied), "a fresh persisted validation uses its resolved upload target")
	target, _ := json.Marshal(map[string]any{"project_id": a, "document_id": nil})
	_, e = imports.Create(ctx, oldToken, workflowTestID(), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: target})
	Expect(e).To(MatchError(domain.ErrDenied), "current selection alone cannot expand captured B to A")
	replayed, e := imports.Import(ctx, oldToken, k, request)
	Expect(e).NotTo(HaveOccurred())
	Expect(replayed).To(Equal(accepted))
	Expect(imports.Process(ctx, queued.Job)).To(Succeed(), "already accepted import keeps its captured authority")
	j, e := store.Job(ctx, queued.Job)
	Expect(e).NotTo(HaveOccurred())
	Expect(j.State).To(Equal("completed"))
	_, e = imports.Create(ctx, newToken, workflowTestID(), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: target})
	Expect(e).NotTo(HaveOccurred(), "new credential can use its selected A")
})

var _ = It("GGR07 protected re-selection preserves original generation replay and accepted scope but fresh output requires both captured and current project", Label("integration"), func() {
	ctx, store, endpoint, _, profile, id, owner, a := workflowFixture()
	b := workflowTestID()
	Expect(store.Write(ctx, func(tx app.WriteTx) error { return tx.CreateProject(domain.Project{ID: b, Name: "second project"}) })).To(Succeed())
	imports := importer.New(store, endpoint.Auth, store, staging.New())
	va, vb := workflowPrior(store, imports, owner, a), workflowPrior(store, imports, owner, b)
	input, oldToken := workflowRequest(a)
	input.VersionIDs = []string{va, vb}
	grant, e := localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, workflowTestID(), input)
	Expect(e).NotTo(HaveOccurred())
	skill, e := skills.Owned()
	Expect(e).NotTo(HaveOccurred())
	skillPath := "/mem/owned-skills/" + skill.SHA256 + "/use-haeryong/SKILL.md"
	gen := generation.New(store, endpoint.Auth, nil, domain.GenerationInvocation{SkillPath: skillPath, SkillSHA: skill.SHA256, SkillVersion: skill.Version}, codex.SemanticRequestSHA)
	request := generation.Request{ProjectID: a, DocumentPresent: true, Intent: "draft", Prompt: "Explain project A", ProviderID: "codex"}
	k := workflowTestID()
	accepted, e := gen.Start(ctx, oldToken, k, request)
	Expect(e).NotTo(HaveOccurred())
	rotated, newToken := workflowRequest(b)
	rotated.BindingID, rotated.VersionIDs, rotated.ExpectedSelectionRevision = input.BindingID, []string{va, vb}, grant.Selection.Revision
	_, e = localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, workflowTestID(), rotated)
	Expect(e).NotTo(HaveOccurred())
	actor, e := endpoint.Auth.Authenticate(ctx, oldToken)
	Expect(e).NotTo(HaveOccurred())
	serialized, e := json.Marshal(actor)
	Expect(e).NotTo(HaveOccurred())
	Expect(string(serialized)).NotTo(ContainSubstring("mutation_project"))
	replayed, e := gen.Start(ctx, oldToken, k, request)
	Expect(e).NotTo(HaveOccurred())
	Expect(replayed).To(Equal(accepted))
	_, e = gen.Start(ctx, oldToken, workflowTestID(), request)
	Expect(e).To(MatchError(domain.ErrDenied), "captured A is now restricted by current B")
	request.ProjectID = b
	_, e = gen.Start(ctx, oldToken, workflowTestID(), request)
	Expect(e).To(MatchError(domain.ErrDenied), "current B cannot expand old captured A")
	_, e = gen.Start(ctx, newToken, workflowTestID(), request)
	Expect(e).NotTo(HaveOccurred())
	legacyToken, e := sec.Secret()
	Expect(e).NotTo(HaveOccurred())
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		c, e := tx.ScopedCredential(input.CredentialID)
		if e != nil {
			return e
		}
		Expect(c.MutationProjectID).To(Equal(a))
		c.MutationProjectID = b
		Expect(tx.PutScopedCredential(c)).To(MatchError(domain.ErrConflict))
		var response struct {
			Job string `json:"job_id"`
		}
		Expect(json.Unmarshal(accepted.Body, &response)).To(Succeed())
		j, e := tx.Job(response.Job)
		if e != nil {
			return e
		}
		var scope domain.ProviderScope
		Expect(json.Unmarshal(j.Scope, &scope)).To(Succeed())
		Expect(appauth.AuthorizeAccepted(tx, scope.PrincipalID, scope.AuthEpoch, scope.Purpose, scope.Target, scope.CredentialScope)).To(Succeed())
		legacy := c
		legacy.ID = workflowTestID()
		legacy.TokenHash = sec.Verifier("workflow", legacyToken)
		legacy.MutationProjectID = ""
		return tx.PutScopedCredential(legacy)
	})).To(Succeed())
	legacy, e := endpoint.Auth.Authenticate(ctx, legacyToken)
	Expect(e).NotTo(HaveOccurred())
	Expect(endpoint.Auth.Authority(legacyToken).Authorize(ctx, domain.Request{Key: domain.OperationKey{PrincipalID: legacy.PrincipalID}, Method: "GET", Target: "/api/v1/versions/" + vb})).To(Succeed())
	_, e = gen.Start(ctx, legacyToken, workflowTestID(), request)
	Expect(e).To(MatchError(domain.ErrDenied))
})

var _ = It("GGR01 real protected local owner grant replay rotation expiry and revocation preserve stable binding without retaining bearer in receipts", Label("integration"), func() {
	ctx, store, endpoint, _, profile, id, owner, project := workflowFixture()
	input, secret := workflowRequest(project)
	key := workflowTestID()
	grant, e := localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, key, input)
	Expect(e).NotTo(HaveOccurred())
	Expect(grant.Selection.ProjectID).To(Equal(project))
	Expect(grant.LibraryID).To(Equal(profile.LibraryID))
	Expect(grant.Active).To(BeTrue())
	replay, e := localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, key, input)
	Expect(e).NotTo(HaveOccurred())
	Expect(replay).To(Equal(grant))
	actor, e := endpoint.Auth.Authenticate(ctx, secret)
	Expect(e).NotTo(HaveOccurred())
	Expect(actor.Scope.Kind).To(Equal("workflow"))
	Expect(actor.PrincipalID).To(Equal(grant.PrincipalID))
	ownerSession, e := endpoint.Auth.Authenticate(ctx, owner)
	Expect(e).NotTo(HaveOccurred())
	receipt, e := store.Receipt(ctx, domain.OperationKey{PrincipalID: ownerSession.PrincipalID, OperationID: key})
	Expect(e).NotTo(HaveOccurred())
	encoded, _ := json.Marshal(receipt)
	Expect(bytes.Contains(encoded, []byte(secret))).To(BeFalse(), "only the verifier belongs in a server receipt")
	other, _ := workflowRequest(project)
	_, e = localcontrol.IssueWorkflowGrant(ctx, profile, id, secret, workflowTestID(), other)
	var failure *localcontrol.BootstrapError
	Expect(errors.As(e, &failure)).To(BeTrue())
	Expect(failure.Status).To(Equal(403))
	_, e = localcontrol.IssueWorkflowGrant(ctx, profile, id, "", workflowTestID(), other)
	Expect(e).To(MatchError(sec.ErrRequired))
	now := time.Now().UTC().Truncate(time.Millisecond)
	endpoint.Auth.Now = func() time.Time { return now }
	rotated, newSecret := workflowRequest(project)
	rotated.BindingID = input.BindingID
	rotated.ExpectedSelectionRevision = grant.Selection.Revision
	rotated.PreviousCredentialID = &input.CredentialID
	expires := now.Add(time.Second)
	rotated.ExpiresAt = &expires
	next, e := localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, workflowTestID(), rotated)
	Expect(e).NotTo(HaveOccurred())
	Expect(next.PrincipalID).To(Equal(grant.PrincipalID))
	Expect(next.BindingID).To(Equal(grant.BindingID))
	_, e = endpoint.Auth.Authenticate(ctx, secret)
	Expect(e).To(MatchError(sec.ErrRevoked))
	_, e = endpoint.Auth.Authenticate(ctx, newSecret)
	Expect(e).NotTo(HaveOccurred())
	endpoint.Auth.Now = func() time.Time { return expires.Add(time.Second) }
	_, e = endpoint.Auth.Authenticate(ctx, newSecret)
	Expect(e).To(MatchError(sec.ErrExpired))
	final, lastSecret := workflowRequest(project)
	final.BindingID = grant.BindingID
	final.ExpectedSelectionRevision = next.Selection.Revision
	final.PreviousCredentialID = &rotated.CredentialID
	last, e := localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, workflowTestID(), final)
	Expect(e).NotTo(HaveOccurred())
	Expect(last.PrincipalID).To(Equal(grant.PrincipalID))
	Expect(localcontrol.RevokeWorkflowGrant(ctx, profile, id, owner, workflowTestID(), grant.BindingID)).To(Succeed())
	_, e = endpoint.Auth.Authenticate(ctx, lastSecret)
	Expect(e).To(MatchError(sec.ErrRevoked))
	saved, e := localcontrol.WorkflowGrant(ctx, profile, id, owner, grant.BindingID)
	Expect(e).NotTo(HaveOccurred())
	Expect(saved.Active).To(BeFalse())
	Expect(saved.PrincipalID).To(Equal(grant.PrincipalID))
	Expect(store.Write(ctx, func(tx app.WriteTx) error { jobs, e := tx.Jobs(); Expect(jobs).To(BeEmpty()); return e })).To(Succeed())
})

var _ = It("GGR02 grant proof binds current owner body instance profile library and operation and refuses substitution before mutation", Label("integration"), func() {
	ctx, store, _, httpClient, p, id, owner, project := workflowFixture()
	input, _ := workflowRequest(project)
	body, _ := json.Marshal(input)
	opKey := workflowTestID()
	nonce := strings.Repeat("ab", 32)
	for _, mode := range []string{"body", "bearer", "instance", "profile", "library", "operation", "forwarded", "duplicate", "unknown"} {
		raw := append([]byte{}, body...)
		actualOwner := owner
		actualKey := opKey
		proofProfile, proofIdentity := p, id
		if mode == "instance" {
			proofIdentity.InstanceID = "old"
		}
		if mode == "profile" {
			proofProfile.ProfileID = "other"
		}
		if mode == "library" {
			proofProfile.LibraryID = "other"
		}
		if mode == "duplicate" {
			raw = append(raw[:len(raw)-1], []byte(`,"workflow":"generation"}`)...)
		}
		if mode == "unknown" {
			raw = append(raw[:len(raw)-1], []byte(`,"owner":true}`)...)
		}
		proof := workflowRequestProof(proofProfile, proofIdentity, nonce, "POST", workflowGrantsPath, opKey, owner, raw)
		if mode == "body" {
			raw = append(raw, ' ')
		}
		if mode == "bearer" {
			actualOwner = "different"
		}
		if mode == "operation" {
			actualKey = workflowTestID()
		}
		req, e := http.NewRequestWithContext(ctx, http.MethodPost, id.Endpoint+workflowGrantsPath, bytes.NewReader(raw))
		Expect(e).NotTo(HaveOccurred())
		req.Header.Set("Authorization", "Bearer "+actualOwner)
		req.Header.Set("Idempotency-Key", actualKey)
		req.Header.Set("X-Haeryong-Nonce", nonce)
		req.Header.Set("X-Haeryong-Proof", proof)
		if mode == "forwarded" {
			req.Header.Set("Forwarded", "for=127.0.0.1")
		}
		response, e := httpClient.Do(req)
		Expect(e).NotTo(HaveOccurred(), mode)
		_ = response.Body.Close()
		Expect(response.StatusCode).To(BeNumerically(">=", 400), mode)
	}
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		_, e := tx.WorkflowPrincipalByBinding(input.BindingID)
		Expect(e).To(MatchError(domain.ErrNotFound))
		return nil
	})).To(Succeed())

	controlNonce := strings.Repeat("cd", 32)
	controlProof := workflowRequestProof(p, id, controlNonce, "POST", workflowGrantsPath, opKey, owner, body)
	controlReq, e := http.NewRequestWithContext(ctx, http.MethodPost, id.Endpoint+workflowGrantsPath, bytes.NewReader(body))
	Expect(e).NotTo(HaveOccurred())
	controlReq.Header.Set("Authorization", "Bearer "+owner)
	controlReq.Header.Set("Idempotency-Key", opKey)
	controlReq.Header.Set("X-Haeryong-Nonce", controlNonce)
	controlReq.Header.Set("X-Haeryong-Proof", controlProof)
	controlResp, e := httpClient.Do(controlReq)
	Expect(e).NotTo(HaveOccurred())
	_ = controlResp.Body.Close()
	Expect(controlResp.StatusCode).To(And(BeNumerically(">=", 200), BeNumerically("<", 300)))
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		saved, e := tx.WorkflowPrincipalByBinding(input.BindingID)
		Expect(e).NotTo(HaveOccurred())
		Expect(saved.Active).To(BeTrue())
		return nil
	})).To(Succeed())
})

var _ = It("GGR08 protected workflow inventory above16KiB roundtrips exactly with signed replay and body tamper refusal", Label("integration"), func() {
	ctx, _, _, httpClient, profile, id, owner, project := workflowFixture()
	input, _ := workflowRequest(project)
	paths := []map[string]string{}
	for i := 0; i < 700; i++ {
		paths = append(paths, map[string]string{"path": strings.Repeat("selected/", 8) + strconv.Itoa(i) + ".go"})
	}
	input.SourceSelection, _ = json.Marshal(map[string]any{"source_mode": "current", "selections": []any{map[string]any{"source_id": workflowTestID(), "paths": paths}}})
	body, e := json.Marshal(input)
	Expect(e).NotTo(HaveOccurred())
	Expect(len(body)).To(BeNumerically(">", 16384))
	opKey := workflowTestID()
	grant, e := localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, opKey, input)
	Expect(e).NotTo(HaveOccurred())
	Expect(string(grant.Selection.SourceSelection)).To(MatchJSON(string(input.SourceSelection)))
	encoded, e := json.Marshal(grant)
	Expect(e).NotTo(HaveOccurred())
	Expect(len(encoded)).To(BeNumerically(">", 16384))
	replay, e := localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, opKey, input)
	Expect(e).NotTo(HaveOccurred())
	Expect(replay).To(Equal(grant))
	current, e := localcontrol.WorkflowGrant(ctx, profile, id, owner, input.BindingID)
	Expect(e).NotTo(HaveOccurred())
	Expect(current.Selection).To(Equal(grant.Selection))
	nonce := strings.Repeat("a", 64)
	tampered := append(append([]byte{}, body...), byte(' '))
	tamperKey := workflowTestID()
	req, e := http.NewRequestWithContext(ctx, http.MethodPost, id.Endpoint+workflowGrantsPath, bytes.NewReader(tampered))
	Expect(e).NotTo(HaveOccurred())
	req.Header.Set("Authorization", "Bearer "+owner)
	req.Header.Set("Idempotency-Key", tamperKey)
	req.Header.Set("X-Haeryong-Nonce", nonce)
	req.Header.Set("X-Haeryong-Proof", workflowRequestProof(profile, id, nonce, "POST", workflowGrantsPath, tamperKey, owner, body))
	response, e := httpClient.Do(req)
	Expect(e).NotTo(HaveOccurred())
	_ = response.Body.Close()
	Expect(response.StatusCode).To(Equal(401))
	changed := input
	changed.SourceSelection = json.RawMessage(`{}`)
	_, e = localcontrol.IssueWorkflowGrant(ctx, profile, id, owner, opKey, changed)
	Expect(e).To(HaveOccurred(), "same-key changed signed logical body must not replay")
})
