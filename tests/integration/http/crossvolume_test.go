package http_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	appauth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

const inMemoryHTTPOrigin = "http://127.0.0.1:9270"
const inMemoryHTTPHost = "127.0.0.1:9270"

type crossVolumeFixture struct {
	t              GinkgoTInterface
	store          *storagetest.MemoryStore
	core           *importer.Service
	auth           *appauth.Service
	client         *http.Client
	token, project string
}

func newID(t GinkgoTInterface) string {
	GinkgoHelper()
	id, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	return id
}

func newCrossVolumeFixture(t GinkgoTInterface) *crossVolumeFixture {
	GinkgoHelper()
	f := &crossVolumeFixture{
		t:     t,
		store: storagetest.New(),
	}
	f.open()
	p, err := f.auth.CreatePairing(context.Background(), inMemoryHTTPOrigin, "synthetic HTTP owner", "fixture")
	Expect(err).NotTo(HaveOccurred())
	_, err = f.auth.BootstrapDecide(context.Background(), domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: newID(t), Action: "approve"})
	Expect(err).NotTo(HaveOccurred())
	poll, err := f.auth.Poll(context.Background(), p.ID, p.PollingSecret, p.Origin)
	Expect(err).NotTo(HaveOccurred())
	Expect(poll.Token).NotTo(BeEmpty())
	f.token = poll.Token
	return f
}

func (f *crossVolumeFixture) open() {
	f.t.Helper()
	health, err := f.store.Health(context.Background())
	Expect(err).NotTo(HaveOccurred())
	f.project = health.Library.UnfiledProjectID
	f.auth = appauth.New(f.store)
	f.core = importer.New(f.store, f.auth, f.store, staging.New())
	handler, err := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{inMemoryHTTPHost}, Origins: []string{inMemoryHTTPOrigin}}, httpimports.New(f.core))
	Expect(err).NotTo(HaveOccurred())
	f.client = &http.Client{
		Transport: memnet.HandlerRoundTripper(handler),
		Timeout:   10 * time.Second,
	}
}

func (f *crossVolumeFixture) restart() {
	f.store.SimulateRestart()
	f.open()
}

func (f *crossVolumeFixture) request(method, reqPath string, body io.Reader, headers map[string]string) (int, http.Header, []byte) {
	f.t.Helper()
	r, err := http.NewRequest(method, inMemoryHTTPOrigin+reqPath, body)
	Expect(err).NotTo(HaveOccurred())
	r.Header.Set("Origin", inMemoryHTTPOrigin)
	if f.token != "" {
		r.Header.Set("Authorization", "Bearer "+f.token)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	resp, err := f.client.Do(r)
	Expect(err).NotTo(HaveOccurred())
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())
	return resp.StatusCode, resp.Header, data
}

func (f *crossVolumeFixture) json(method, reqPath, key string, value any) (int, []byte) {
	f.t.Helper()
	b, err := json.Marshal(value)
	Expect(err).NotTo(HaveOccurred())
	headers := map[string]string{"Content-Type": "application/json"}
	if key != "" {
		headers["Idempotency-Key"] = key
	}
	status, _, data := f.request(method, reqPath, bytes.NewReader(b), headers)
	return status, data
}

func decodeEnvelope[T any](t GinkgoTInterface, data []byte) T {
	GinkgoHelper()
	var env struct {
		Data T `json:"data"`
	}
	Expect(json.Unmarshal(data, &env)).To(Succeed())
	return env.Data
}

func (f *crossVolumeFixture) upload(mode, name string) string {
	f.t.Helper()
	status, data := f.json("POST", "/api/v1/uploads", newID(f.t), map[string]any{"purpose": "result", "target": map[string]any{"project_id": f.project, "document_id": nil}, "input_mode": mode, "selection_name": name})
	Expect(status).To(Equal(201), string(data))
	return decodeEnvelope[struct {
		ID string `json:"upload_id"`
	}](f.t, data).ID
}

func (f *crossVolumeFixture) detail(id string) importer.UploadDetail {
	f.t.Helper()
	status, _, data := f.request("GET", "/api/v1/uploads/"+id, nil, nil)
	Expect(status).To(Equal(200), string(data))
	return decodeEnvelope[importer.UploadDetail](f.t, data)
}

func (f *crossVolumeFixture) seal(id string) importer.UploadDetail {
	f.t.Helper()
	d := f.detail(id)
	cp := d.Checkpoint
	cp.Generation++
	cp.Complete = true
	status, data := f.json("POST", "/api/v1/uploads/"+id+"/complete", newID(f.t), map[string]any{"checkpoint": cp})
	Expect(status).To(Equal(202), string(data))
	jobID := decodeEnvelope[struct {
		ID string `json:"job_id"`
	}](f.t, data).ID
	Expect(f.core.Process(context.Background(), jobID)).To(Succeed())
	d = f.detail(id)
	Expect(d.State).To(Equal("sealed"))
	return d
}

func (f *crossVolumeFixture) publish(uploadID, key string) domain.Version {
	f.t.Helper()
	status, data := f.json("POST", "/api/v1/imports", key, map[string]any{"upload_id": uploadID, "document_id": nil})
	Expect(status).To(SatisfyAny(Equal(201), Equal(202)), string(data))
	var result struct {
		VersionID string `json:"version_id"`
	}
	if status == 202 {
		jobID := decodeEnvelope[struct {
			ID string `json:"job_id"`
		}](f.t, data).ID
		Expect(f.core.Process(context.Background(), jobID)).To(Succeed())
		job, err := f.store.Job(context.Background(), jobID)
		Expect(err).NotTo(HaveOccurred())
		Expect(job.State).To(Equal("completed"), "import failed: %s", job.Error)
		Expect(json.Unmarshal(job.Result, &result)).To(Succeed())
	} else {
		result = decodeEnvelope[struct {
			VersionID string `json:"version_id"`
		}](f.t, data)
	}
	record, err := f.auth.Operation(context.Background(), f.token, key)
	Expect(err).NotTo(HaveOccurred())
	if status != 202 && record.Response != nil {
		_ = json.Unmarshal(record.Response.Body, &result)
	}
	Expect(result.VersionID).NotTo(BeEmpty(), "completed import receipt has no version identity")
	v, err := f.store.Version(context.Background(), result.VersionID)
	Expect(err).NotTo(HaveOccurred())
	return v
}

var _ = It("HTTP streamed upload seals publishes and reads exact bytes across restart", Label("integration"), func() {
	t := GinkgoT()

	f := newCrossVolumeFixture(t)

	fsys := memfs.New()
	const sourcePath = "/vol-source/SystemVersion.plist"
	payload := []byte("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<plist><dict><key>ProductName</key><string>HaeryongStreamedFixture</string></dict></plist>\n")
	Expect(fsys.WriteBytes(sourcePath, payload, 0o644)).To(Succeed())

	input, err := fsys.Open(sourcePath)
	Expect(err).NotTo(HaveOccurred())
	defer input.Close()

	hash := sha256.New()
	size, err := io.CopyBuffer(hash, input, make([]byte, 64<<10))
	Expect(err).NotTo(HaveOccurred())
	digest := hex.EncodeToString(hash.Sum(nil))
	_, err = input.Seek(0, io.SeekStart)
	Expect(err).NotTo(HaveOccurred())

	id := f.upload("file", path.Base(sourcePath))
	status, _, data := f.request("PUT", "/api/v1/uploads/"+id+"/entries?path=_input&kind=file", input, map[string]string{
		"Content-Type":                 "application/octet-stream",
		"Haeryong-Upload-Offset":       "0",
		"Haeryong-Upload-Chunk-SHA256": digest,
		"Haeryong-Upload-Final":        "true",
	})
	Expect(status).To(Equal(200), string(data))
	f.seal(id)
	version := f.publish(id, newID(t))
	f.restart()

	entries, err := f.store.Entries(context.Background(), version.ContentSetID, "", 64)
	Expect(err).NotTo(HaveOccurred())
	Expect(entries).To(HaveLen(1))
	Expect(entries[0].Path).To(Equal(path.Base(sourcePath)))
	Expect(entries[0].Kind).To(Equal("file"))

	actual := sha256.New()
	var read int64
	err = f.store.Read(context.Background(), domain.Object{Hash: entries[0].Hash, Size: entries[0].Size, State: "ready"}, domain.Pin{Kind: "active_read", OwnerID: "stream-readback-proof"}, func(r io.ReadSeeker) error {
		var err error
		read, err = io.CopyBuffer(actual, r, make([]byte, 64<<10))
		return err
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(read).To(Equal(size))
	Expect(hex.EncodeToString(actual.Sum(nil))).To(Equal(digest))
})
