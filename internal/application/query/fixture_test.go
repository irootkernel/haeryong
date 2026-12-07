package query_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	auth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var ctx = context.Background()

type fixture struct {
	store             *storagetest.MemoryStore
	core              *importer.Service
	auth              *auth.Service
	queries           *query.Service
	token, project    string
	document, version string
}

func newFixture(t GinkgoTInterface) *fixture {
	GinkgoHelper()
	f := &fixture{store: storagetest.New()}
	f.auth = auth.New(f.store)
	f.core = importer.New(f.store, f.auth, f.store, staging.New())
	f.queries = query.New(f.store, f.auth, f.store)
	h, e := f.store.Health(ctx)
	Expect(e != nil).To(BeFalse())
	f.project = h.Library.UnfiledProjectID
	p, e := f.auth.CreatePairing(ctx, "http://127.0.0.1:9270", "personal fixture", "test")
	Expect(e != nil).To(BeFalse())
	_, e = f.auth.BootstrapDecide(ctx, domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: key(t), Action: "approve"})
	Expect(e != nil).To(BeFalse())
	poll, e := f.auth.Poll(ctx, p.ID, p.PollingSecret, p.Origin)
	Expect(e != nil).To(BeFalse())
	f.token = poll.Token
	f.publishVersion(t, map[string]string{
		"hello.html":        "<html>main</html>",
		"pages/nested.html": "<html>nested</html>",
		"café.html":         "<html>unicode</html>",
	}, "alias.html", "hello.html")
	return f
}

func key(t GinkgoTInterface) string {
	id, e := service.NewID()
	Expect(e != nil).To(BeFalse())
	return id
}

func (f *fixture) publishVersion(t GinkgoTInterface, files map[string]string, alias, target string, metadata ...string) {
	GinkgoHelper()
	doc := (*string)(nil)
	targetJSON, _ := json.Marshal(map[string]any{"project_id": f.project, "document_id": doc})
	r, e := f.core.Create(ctx, f.token, key(t), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: targetJSON})
	Expect(e != nil).To(BeFalse())
	var created struct {
		ID string `json:"upload_id"`
	}
	_ = json.Unmarshal(r.Body, &created)
	var ack importer.ChunkResult
	for path, content := range files {
		length := int64(len(content))
		ack, e = f.core.Put(ctx, f.token, created.ID, importer.Chunk{Path: path, Kind: "file", Hash: hash(content), Length: &length, Final: true}, strings.NewReader(content))
		Expect(e != nil).To(BeFalse())
	}
	ack, e = f.core.Put(ctx, f.token, created.ID, importer.Chunk{Path: alias, Kind: "symlink", LinkTarget: target}, strings.NewReader(`{"link_target":"`+target+`"}`))
	Expect(e != nil).To(BeFalse())
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, e = f.core.Complete(ctx, f.token, created.ID, key(t), cp)
	Expect(e != nil).To(BeFalse())
	var envelope struct {
		JobID string `json:"job_id"`
	}
	_ = json.Unmarshal(r.Body, &envelope)
	Expect(f.core.Process(ctx, envelope.JobID) != nil).To(BeFalse())
	version := key(t)
	input := importer.ImportRequest{UploadID: created.ID, DocumentPresent: true, VersionID: version}
	if len(metadata) > 0 {
		input.Metadata = strings.NewReader(metadata[0])
	}
	importResponse, e := f.core.Import(ctx, f.token, key(t), input)
	Expect(e != nil).To(BeFalse())
	var imported struct {
		JobID string `json:"job_id"`
	}
	_ = json.Unmarshal(importResponse.Body, &imported)
	Expect(f.core.Process(ctx, imported.JobID) != nil).To(BeFalse())
	j, e := f.store.Job(ctx, imported.JobID)
	Expect(e != nil).To(BeFalse())
	var result struct {
		DocumentID string `json:"document_id"`
		VersionID  string `json:"version_id"`
	}
	Expect(json.Unmarshal(j.Result, &result) != nil).To(BeFalse())
	f.document, f.version = result.DocumentID, result.VersionID
}

func hash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func (f *fixture) put(t GinkgoTInterface, kind query.PersonalKind, page string, etag query.PersonalView, create bool, body string) (query.PersonalView, error) {
	etagValue := ""
	if etag.ETag != nil {
		etagValue = *etag.ETag
	}
	response, e := f.queries.PersonalPut(ctx, f.token, key(t), f.version, kind, page, etagValue, create, []byte(body))
	if e != nil {
		return query.PersonalView{}, e
	}
	var view query.PersonalView
	_ = json.Unmarshal(response.Body, &view)
	return view, nil
}
