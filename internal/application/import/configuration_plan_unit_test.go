package importer_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	auth "haeryong.local/haeryong/internal/application/auth"
	config "haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

type pureImportFixture struct {
	store   *storagetest.MemoryStore
	core    *importer.Service
	auth    *auth.Service
	token   string
	project string
	profile service.Profile
}

func newPureImportFixture(t GinkgoTInterface) *pureImportFixture {
	GinkgoHelper()
	st := storagetest.New()
	f := &pureImportFixture{
		store:   st,
		profile: service.Profile{Name: "test", DataDir: "/mem/library", StorageState: "ready"},
	}
	f.auth = auth.New(st)
	f.core = importer.New(st, f.auth, st, staging.New())
	h, e := st.Health(ctx)
	Expect(e).NotTo(HaveOccurred())
	f.profile.ProfileID = h.Library.ProfileID
	f.profile.LibraryID = h.Library.ID
	f.project = h.Library.UnfiledProjectID
	p, e := f.auth.CreatePairing(ctx, "http://127.0.0.1:9270", "pure importer fixture", "test")
	Expect(e).NotTo(HaveOccurred())
	_, e = f.auth.BootstrapDecide(ctx, domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: key(t), Action: "approve"})
	Expect(e).NotTo(HaveOccurred())
	poll, e := f.auth.Poll(ctx, p.ID, p.PollingSecret, p.Origin)
	Expect(e).NotTo(HaveOccurred())
	f.token = poll.Token
	return f
}

func (f *pureImportFixture) countPins(kind, owner string) int {
	n := 0
	for _, p := range f.store.Ops.Pins {
		if p.Kind == kind && (owner == "" || p.OwnerID == owner) {
			n++
		}
	}
	return n
}

func (f *pureImportFixture) pendingSeal(t GinkgoTInterface, doc *string, content string) (string, string, domain.Checkpoint) {
	GinkgoHelper()
	target, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": doc})
	r, e := f.core.Create(ctx, f.token, key(t), importer.CreateRequest{Purpose: "result", InputMode: "directory", SelectionName: "ordinary result", Target: target})
	Expect(e).NotTo(HaveOccurred())
	var created struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &created)).To(Succeed())
	length := int64(len(content))
	ack, e := f.core.Put(ctx, f.token, created.ID, importer.Chunk{Path: "hello.html", Kind: "file", Hash: sha256HexUnit(content), Length: &length, Final: true}, bytes.NewBufferString(content))
	Expect(e).NotTo(HaveOccurred())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, e = f.core.Complete(ctx, f.token, created.ID, key(t), cp)
	Expect(e).NotTo(HaveOccurred())
	return created.ID, decoded(t, r)["job_id"], cp
}

func (f *pureImportFixture) sealed(t GinkgoTInterface, doc *string, content string) string {
	u, j, _ := f.pendingSeal(t, doc, content)
	Expect(f.core.Process(ctx, j)).To(Succeed())
	return u
}

func (f *pureImportFixture) imported(t GinkgoTInterface, upload, version string) (string, string) {
	GinkgoHelper()
	r, e := f.core.Import(ctx, f.token, key(t), importer.ImportRequest{UploadID: upload, DocumentPresent: true, VersionID: version})
	Expect(e).NotTo(HaveOccurred())
	job := decoded(t, r)["job_id"]
	Expect(f.core.Process(ctx, job)).To(Succeed())
	j, e := f.store.Job(ctx, job)
	Expect(e).NotTo(HaveOccurred())
	var result map[string]any
	Expect(json.Unmarshal(j.Result, &result)).To(Succeed())
	return result["document_id"].(string), result["version_id"].(string)
}

type writeFaultStore struct {
	*storagetest.MemoryStore
	onCommit func() error
}

func (s *writeFaultStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	return s.MemoryStore.Write(ctx, func(tx app.WriteTx) error {
		if err := fn(tx); err != nil {
			return err
		}
		if s.onCommit != nil {
			return s.onCommit()
		}
		return nil
	})
}

var _ = It("TestActualConfigurationPlanNaturalReplayAliasAndRollback", Label("unit"), func() {
	t := GinkgoT()
	f := newPureImportFixture(t)
	faultStore := &writeFaultStore{MemoryStore: f.store}
	core := config.New(faultStore, auth.New(faultStore), nil)
	now := time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)
	core.Now = func() time.Time { return now }
	baseline, e := core.Read(ctx, f.token)
	Expect(e).NotTo(HaveOccurred())

	request := config.PlanRequest{Scope: config.Scope{Kind: "library"}, ExpectedRevision: baseline.ConfigRevision, Changes: map[string]any{"security": map[string]any{"remember_device_default": false}}}
	response, e := core.Plan(ctx, f.token, key(t), request)
	Expect(e).NotTo(HaveOccurred())

	var plan domain.ConfigurationPlan
	Expect(json.Unmarshal(response.Body, &plan)).To(Succeed())

	alias := key(t)
	commit := config.CommitRequest{ExpectedRevision: baseline.ConfigRevision, Confirmed: true}
	result, e := core.Commit(ctx, f.token, plan.ID, alias, commit)
	Expect(e).NotTo(HaveOccurred())

	current, e := core.Read(ctx, f.token)
	Expect(e).NotTo(HaveOccurred())
	Expect(current.ConfigRevision).To(Equal(baseline.ConfigRevision + 1))
	Expect(current.ETag).NotTo(Equal(baseline.ETag))
	Expect(bytes.Contains(current.Value, []byte(`"remember_device_default":false`))).To(BeTrue())

	now = now.Add(time.Hour)
	same, e := core.Commit(ctx, f.token, plan.ID, "", commit)
	Expect(e).NotTo(HaveOccurred())
	Expect(same.Body).To(Equal(result.Body))

	aliasReceipt, e := f.auth.Operation(ctx, f.token, alias)
	Expect(e).NotTo(HaveOccurred())
	Expect(aliasReceipt.Response).NotTo(BeNil())
	Expect(aliasReceipt.Response.Body).To(Equal(result.Body))

	_, e = core.Commit(ctx, f.token, plan.ID, key(t), config.CommitRequest{ExpectedRevision: baseline.ConfigRevision + 1, Confirmed: true})
	Expect(errors.Is(e, domain.ErrConflict)).To(BeTrue())

	request.ExpectedRevision = current.ConfigRevision
	request.Changes = map[string]any{"security": map[string]any{"pairing_expiry_seconds": json.Number("200")}}
	response, e = core.Plan(ctx, f.token, "", request)
	Expect(e).NotTo(HaveOccurred())
	Expect(json.Unmarshal(response.Body, &plan)).To(Succeed())

	fault := errors.New("labelled config commit durability failure")
	faultStore.onCommit = func() error { return fault }
	alias = key(t)
	_, e = core.Commit(ctx, f.token, plan.ID, alias, config.CommitRequest{ExpectedRevision: current.ConfigRevision, Confirmed: true})
	Expect(errors.Is(e, fault)).To(BeTrue())

	faultStore.onCommit = nil
	after, e := core.Read(ctx, f.token)
	Expect(e).NotTo(HaveOccurred())
	Expect(after.ConfigRevision).To(Equal(current.ConfigRevision))
	Expect(after.Value).To(Equal(current.Value))

	_, e = f.auth.Operation(ctx, f.token, alias)
	Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())

	f.store.SimulateRestart()
	core = config.New(f.store, f.auth, nil)
	core.Now = func() time.Time { return now }
	_, e = core.Commit(ctx, f.token, plan.ID, alias, config.CommitRequest{ExpectedRevision: current.ConfigRevision, Confirmed: true})
	Expect(e).NotTo(HaveOccurred())

	current, e = core.Read(ctx, f.token)
	Expect(e).NotTo(HaveOccurred())
	before, e := f.store.Project(ctx, f.project)
	Expect(e).NotTo(HaveOccurred())

	request.ExpectedRevision = current.ConfigRevision
	request.Changes = map[string]any{"source": map[string]any{"default_retention": "selected_snapshot"}}
	response, e = core.Plan(ctx, f.token, "", request)
	Expect(e).NotTo(HaveOccurred())
	Expect(json.Unmarshal(response.Body, &plan)).To(Succeed())
	_, e = core.Commit(ctx, f.token, plan.ID, "", config.CommitRequest{ExpectedRevision: current.ConfigRevision, Confirmed: true})
	Expect(e).NotTo(HaveOccurred())

	afterProject, e := f.store.Project(ctx, f.project)
	Expect(e).NotTo(HaveOccurred())
	Expect(afterProject.PermissionsRevision).To(Equal(before.PermissionsRevision+1), fmt.Sprint(afterProject))
})
