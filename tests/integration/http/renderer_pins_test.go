package http_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	httprenderer "haeryong.local/haeryong/internal/adapters/http/renderer"
	"haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/render"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

type memOriginFS struct {
	fs    *memfs.MemFS
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func newMemOriginFS() *memOriginFS {
	return &memOriginFS{fs: memfs.New(), locks: map[string]*sync.Mutex{}}
}

func (m *memOriginFS) Lstat(name string) (fs.FileInfo, error)     { return m.fs.Lstat(name) }
func (m *memOriginFS) ReadFile(name string) ([]byte, error)       { return m.fs.ReadFile(name) }
func (m *memOriginFS) ReadDir(name string) ([]fs.DirEntry, error) { return m.fs.ReadDir(name) }
func (m *memOriginFS) Remove(name string) error                   { return m.fs.Remove(name) }
func (m *memOriginFS) Rename(oldpath, newpath string) error       { return m.fs.Rename(oldpath, newpath) }
func (m *memOriginFS) Mkdir(name string, perm fs.FileMode) error  { return m.fs.Mkdir(name, perm) }
func (m *memOriginFS) OpenFile(name string, flag int, perm fs.FileMode) (origins.File, error) {
	return m.fs.OpenFile(name, flag, perm)
}
func (m *memOriginFS) SyncDir(dir string) error {
	f, err := m.fs.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func (m *memOriginFS) Lock(file origins.File) (func(), error) {
	named, ok := file.(interface{ Name() string })
	if !ok {
		return nil, &origins.Error{Reason: origins.ReasonPrivatePath}
	}
	key := named.Name()
	m.mu.Lock()
	l, ok := m.locks[key]
	if !ok {
		l = &sync.Mutex{}
		m.locks[key] = l
	}
	m.mu.Unlock()
	l.Lock()
	return l.Unlock, nil
}

type observedBytes struct {
	query.Bytes
	wrap func(context.Context, io.ReadSeeker) io.ReadSeeker
}

func (b observedBytes) Read(c context.Context, object domain.Object, pin domain.Pin, consume func(io.ReadSeeker) error) error {
	return b.Bytes.Read(c, object, pin, func(r io.ReadSeeker) error {
		return consume(b.wrap(c, r))
	})
}

type blockedRead struct {
	io.ReadSeeker
	ctx     context.Context
	entered chan struct{}
	once    *sync.Once
}

func (r blockedRead) Read(out []byte) (int, error) {
	r.once.Do(func() { close(r.entered) })
	<-r.ctx.Done()
	return 0, r.ctx.Err()
}

func readPinCount(store *storagetest.MemoryStore) int {
	store.BaseStore.Lock()
	defer store.BaseStore.Unlock()
	count := 0
	for _, p := range store.Ops.Pins {
		if p.Kind == "read" {
			count++
		}
	}
	return count
}

var _ = It("drains an active verified read and releases its durable pin before renderer shutdown returns", Label("integration"), func() {
	ctx := context.Background()
	t := GinkgoT()
	store := storagetest.New()
	originFS := newMemOriginFS()
	const stateDir = "/mem/app"
	Expect(originFS.fs.MkdirAll(stateDir, 0o700)).To(Succeed())

	authCore := auth.New(store)
	p, err := authCore.CreatePairing(ctx, inMemoryHTTPOrigin, "renderer fixture", "test")
	Expect(err).NotTo(HaveOccurred())
	_, err = authCore.BootstrapDecide(ctx, domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: newID(t), Action: "approve"})
	Expect(err).NotTo(HaveOccurred())
	poll, err := authCore.Poll(ctx, p.ID, p.PollingSecret, p.Origin)
	Expect(err).NotTo(HaveOccurred())
	token := poll.Token

	health, err := store.Health(ctx)
	Expect(err).NotTo(HaveOccurred())
	imports := importer.New(store, authCore, store, staging.New())
	target, err := json.Marshal(map[string]any{"project_id": health.Library.UnfiledProjectID, "document_id": nil})
	Expect(err).NotTo(HaveOccurred())
	r, err := imports.Create(ctx, token, newID(t), importer.CreateRequest{Purpose: "result", InputMode: "directory", Target: target})
	Expect(err).NotTo(HaveOccurred())
	var upload struct {
		ID string `json:"upload_id"`
	}
	Expect(json.Unmarshal(r.Body, &upload)).To(Succeed())

	var ack importer.ChunkResult
	for name, body := range map[string]string{
		"hello.html": "<!doctype html><html><head></head><body>ok</body></html>",
		"large.bin":  strings.Repeat("0123456789abcdef", 16384),
	} {
		sum := sha256.Sum256([]byte(body))
		size := int64(len(body))
		ack, err = imports.Put(ctx, token, upload.ID, importer.Chunk{Path: name, Kind: "file", Hash: hex.EncodeToString(sum[:]), Length: &size, Final: true}, strings.NewReader(body))
		Expect(err).NotTo(HaveOccurred())
	}
	cp := ack.Checkpoint
	cp.Generation++
	cp.Complete = true
	r, err = imports.Complete(ctx, token, upload.ID, newID(t), cp)
	Expect(err).NotTo(HaveOccurred())
	var job struct {
		ID string `json:"job_id"`
	}
	Expect(json.Unmarshal(r.Body, &job)).To(Succeed())
	Expect(imports.Process(ctx, job.ID)).To(Succeed())
	r, err = imports.Import(ctx, token, newID(t), importer.ImportRequest{UploadID: upload.ID, DocumentPresent: true, VersionID: newID(t)})
	Expect(err).NotTo(HaveOccurred())
	Expect(json.Unmarshal(r.Body, &job)).To(Succeed())
	Expect(imports.Process(ctx, job.ID)).To(Succeed())
	finished, err := store.Job(ctx, job.ID)
	Expect(err).NotTo(HaveOccurred())
	var published struct {
		Version string `json:"version_id"`
	}
	Expect(json.Unmarshal(finished.Result, &published)).To(Succeed())

	const port = 9281
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err = json.Unmarshal(cfg.Value, &value); err != nil {
			return err
		}
		value["network"].(map[string]any)["renderer_pool"] = map[string]any{"base_port": port, "count": 1}
		cfg.Value, err = json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})).To(Succeed())

	var mu sync.Mutex
	listeners := map[string]*memnet.PipeListener{}
	listen := func(network, address string) (net.Listener, error) {
		ln := memnet.NewPipeListenerWithAddr(network, address)
		mu.Lock()
		listeners[address] = ln
		mu.Unlock()
		return ln, nil
	}
	dial := func(dialCtx context.Context, network, address string) (net.Conn, error) {
		mu.Lock()
		ln := listeners[address]
		mu.Unlock()
		if ln == nil {
			return nil, errors.New("no in-memory renderer listener for " + address)
		}
		return ln.DialContext(dialCtx, network, address)
	}

	entered := make(chan struct{})
	var once sync.Once
	startCore := func(b query.Bytes) *render.Service {
		var core *render.Service
		core, err = render.New(store, auth.New(store), b, render.Options{
			Ledger: origins.NewManagerWithFS(stateDir, origins.Faults{}, originFS),
			Listen: listen,
			Lease:  time.Minute,
			NewServer: func(origin string, binding render.Binding) render.Server {
				server := httprenderer.New(core, origin, binding)
				server.SetPublicReaderBase(func() string { return inMemoryHTTPOrigin })
				return server
			},
		})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { Expect(core.Shutdown()).To(Succeed()) })
		return core
	}

	core := startCore(observedBytes{Bytes: store, wrap: func(c context.Context, r io.ReadSeeker) io.ReadSeeker {
		return blockedRead{ReadSeeker: r, ctx: c, entered: entered, once: &once}
	}})
	jar, err := cookiejar.New(nil)
	Expect(err).NotTo(HaveOccurred())
	client := &http.Client{
		Jar:       jar,
		Timeout:   5 * time.Second,
		Transport: &http.Transport{DialContext: dial},
	}
	DeferCleanup(client.CloseIdleConnections)

	type delivery struct {
		Origin  string `json:"render_origin"`
		Handoff struct {
			URL    string `json:"url"`
			Secret string `json:"secret"`
		} `json:"handoff"`
	}
	openDelivery := func(c *render.Service) delivery {
		resp, err := c.Open(ctx, token, newID(t), published.Version)
		Expect(err).NotTo(HaveOccurred())
		var d delivery
		Expect(json.Unmarshal(resp.Body, &d)).To(Succeed())
		return d
	}
	d := openDelivery(core)
	handoffResp, err := client.PostForm(d.Handoff.URL+"?page="+url.QueryEscape("/hello.html"), url.Values{"secret": {d.Handoff.Secret}})
	Expect(err).NotTo(HaveOccurred())
	_, _ = io.ReadAll(handoffResp.Body)
	handoffResp.Body.Close()
	Expect(handoffResp.StatusCode).To(Equal(200))

	finishedRead := make(chan error, 1)
	go func() {
		req, _ := http.NewRequest("GET", d.Origin+"/large.bin", nil)
		req.Header.Set("Sec-Fetch-Site", "same-origin")
		resp, err := client.Do(req)
		if resp != nil {
			_, readErr := io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			err = errors.Join(err, readErr)
		}
		finishedRead <- err
	}()
	Eventually(entered, "2s").Should(BeClosed())

	Expect(readPinCount(store)).To(Equal(1))
	Expect(core.Shutdown()).To(Succeed())
	Expect(readPinCount(store)).To(BeZero())
	Eventually(finishedRead, "2s").Should(Receive())

	core2 := startCore(store)
	next := openDelivery(core2)
	Expect(next.Origin).To(Equal(d.Origin))
})
