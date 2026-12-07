package http_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	"haeryong.local/haeryong/internal/adapters/foundation"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	appauth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	appstorage "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type crossVolumeFixture struct {
	t              GinkgoTInterface
	selection      service.Selection
	writer         *service.LockedProfile
	store          *foundation.Store
	closeStore     func() error
	core           *importer.Service
	auth           *appauth.Service
	server         *httptest.Server
	stop           context.CancelFunc
	worker         chan error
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
	base := os.TempDir()
	var volume, parent syscall.Stat_t
	if syscall.Stat("/Volumes/RootKernel", &volume) == nil && syscall.Stat("/Volumes", &parent) == nil && volume.Dev != parent.Dev && syscall.Access("/Volumes/RootKernel", 2) == nil {
		base = "/Volumes/RootKernel/tmp"
		Expect(os.MkdirAll(base, 0700)).To(Succeed())
	}
	dir, err := os.MkdirTemp(base, "haeryong-task004-http-test-")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { os.RemoveAll(dir) })
	f := &crossVolumeFixture{t: t, selection: service.Selection{Profile: "imports", DataDir: filepath.Join(dir, "profile")}}
	_, err = service.Initialize(f.selection)
	Expect(err).NotTo(HaveOccurred())
	f.open()
	DeferCleanup(f.close)
	p, err := f.auth.CreatePairing(context.Background(), f.server.URL, "synthetic HTTP owner", "fixture")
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
	var err error
	f.writer, err = service.OpenWriter(f.selection)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.writer.PrepareStorageBootstrap(nil)).To(Succeed())
	f.store = foundation.New(nil)
	_, f.closeStore, err = f.store.Prepare(context.Background(), f.writer.Profile)
	Expect(err).NotTo(HaveOccurred())
	Expect(f.writer.MarkStorageReady(nil)).To(Succeed())
	health, err := f.store.Health(context.Background())
	Expect(err).NotTo(HaveOccurred())
	f.project = health.Library.UnfiledProjectID
	if _, err := f.store.Project(context.Background(), f.project); err != nil {
		Expect(f.store.Write(context.Background(), func(tx appstorage.WriteTx) error {
			return tx.CreateProject(domain.Project{ID: f.project, Name: "Unfiled", Lifecycle: "active", Revision: 1, PermissionsRevision: 1})
		})).To(Succeed())
	}
	f.auth = appauth.New(f.store)
	f.core = importer.New(f.store, f.auth, f.store, staging.New())
	f.server = httptest.NewUnstartedServer(nil)
	origin := "http://" + f.server.Listener.Addr().String()
	handler, err := httpauth.New(f.auth, httpauth.Policy{Hosts: []string{f.server.Listener.Addr().String()}, Origins: []string{origin}}, httpimports.New(f.core))
	Expect(err).NotTo(HaveOccurred())
	f.server.Config.Handler = handler
	f.server.Start()
	ctx, cancel := context.WithCancel(context.Background())
	f.stop = cancel
	f.worker = make(chan error, 1)
	go func() { defer GinkgoRecover(); f.worker <- f.core.Run(ctx) }()
}

func (f *crossVolumeFixture) close() {
	if f.server != nil {
		f.server.Close()
		f.server = nil
	}
	if f.stop != nil {
		f.stop()
		select {
		case err := <-f.worker:
			if err != nil && err != context.Canceled {
				f.t.Error(err)
			}
		case <-time.After(10 * time.Second):
			f.t.Error("worker did not stop")
		}
		f.stop = nil
	}
	if f.closeStore != nil {
		Expect(f.closeStore()).To(Succeed())
		f.closeStore = nil
	}
	if f.writer != nil {
		Expect(f.writer.Close()).To(Succeed())
		f.writer = nil
	}
}

func (f *crossVolumeFixture) restart() { f.close(); f.open() }

func (f *crossVolumeFixture) request(method, path string, body io.Reader, headers map[string]string) (int, http.Header, []byte) {
	f.t.Helper()
	r, err := http.NewRequest(method, f.server.URL+path, body)
	Expect(err).NotTo(HaveOccurred())
	r.Header.Set("Origin", f.server.URL)
	if f.token != "" {
		r.Header.Set("Authorization", "Bearer "+f.token)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(r)
	Expect(err).NotTo(HaveOccurred())
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())
	return resp.StatusCode, resp.Header, data
}

func (f *crossVolumeFixture) json(method, path, key string, value any) (int, []byte) {
	f.t.Helper()
	b, err := json.Marshal(value)
	Expect(err).NotTo(HaveOccurred())
	headers := map[string]string{"Content-Type": "application/json"}
	if key != "" {
		headers["Idempotency-Key"] = key
	}
	status, _, data := f.request(method, path, bytes.NewReader(b), headers)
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
	deadline := time.Now().Add(15 * time.Second)
	for {
		d = f.detail(id)
		if d.State == "sealed" {
			return d
		}
		Expect(d.State == "open" && d.Error != nil).To(BeFalse(), "seal failed")
		Expect(time.Now().After(deadline)).To(BeFalse(), "seal timed out")
		time.Sleep(10 * time.Millisecond)
	}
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
		deadline := time.Now().Add(15 * time.Second)
		for {
			job, err := f.store.Job(context.Background(), jobID)
			Expect(err).NotTo(HaveOccurred())
			if job.State == "failed" {
				f.t.Fatalf("import failed: %s", job.Error)
			}
			if job.State == "completed" {
				Expect(json.Unmarshal(job.Result, &result)).To(Succeed())
				break
			}
			Expect(time.Now().After(deadline)).To(BeFalse(), "import did not finish")
			time.Sleep(10 * time.Millisecond)
		}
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

var _ = It("TestActualHTTPInputFromDifferentMountedFilesystem", Label("integration"), func() {
	t := GinkgoT()

	f := newCrossVolumeFixture(t)
	var destination syscall.Stat_t
	Expect(syscall.Stat(f.selection.DataDir, &destination)).To(Succeed())

	var sourcePath string
	var source syscall.Stat_t
	for _, path := range []string{"/System/Library/CoreServices/SystemVersion.plist", "/etc/hosts"} {
		if syscall.Stat(path, &source) == nil && source.Dev != destination.Dev {
			sourcePath = path
			break
		}
	}
	if sourcePath == "" {
		Fail("no existing public input on a different mounted filesystem observed; EXDEV fault proof remains separate")
	}
	input, err := os.Open(sourcePath)
	Expect(err).NotTo(HaveOccurred())
	defer input.Close()

	hash := sha256.New()
	size, err := io.CopyBuffer(hash, input, make([]byte, 64<<10))
	Expect(err).NotTo(HaveOccurred())
	digest := hex.EncodeToString(hash.Sum(nil))
	_, err = input.Seek(0, io.SeekStart)
	Expect(err).NotTo(HaveOccurred())

	id := f.upload("file", filepath.Base(sourcePath))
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
	Expect(entries[0].Path).To(Equal(filepath.Base(sourcePath)))
	Expect(entries[0].Kind).To(Equal("file"))

	actual := sha256.New()
	var read int64
	err = f.store.Read(context.Background(), domain.Object{Hash: entries[0].Hash, Size: entries[0].Size, State: "ready"}, domain.Pin{Kind: "active_read", OwnerID: "cross-volume-proof"}, func(r io.ReadSeeker) error {
		var err error
		read, err = io.CopyBuffer(actual, r, make([]byte, 64<<10))
		return err
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(read).To(Equal(size))
	Expect(hex.EncodeToString(actual.Sum(nil))).To(Equal(digest))

	if path := os.Getenv("HAERYONG_TASK004_CROSSVOLUME_REPORT"); path != "" {
		report := map[string]any{
			"fixture":                       "actual HTTP client streamed existing public OS file from observed distinct mounted filesystem",
			"source_path":                   sourcePath,
			"source_device":                 uint64(source.Dev),
			"destination_device":            uint64(destination.Dev),
			"same_device":                   false,
			"byte_size":                     size,
			"sha256":                        digest,
			"restart_path_type_bytes_equal": true,
		}
		reportData, err := json.MarshalIndent(report, "", "  ")
		Expect(err).NotTo(HaveOccurred())
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		Expect(err).NotTo(HaveOccurred())
		_, err = file.Write(append(reportData, '\n'))
		closeErr := file.Close()
		Expect(err).NotTo(HaveOccurred())
		Expect(closeErr).NotTo(HaveOccurred(), fmt.Sprint("cross-volume evidence write failed"))
	}
})
