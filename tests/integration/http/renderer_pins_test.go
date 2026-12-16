package http_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	httprenderer "haeryong.local/haeryong/internal/adapters/http/renderer"
	"haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/render"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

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

	entered := make(chan struct{})
	var once sync.Once
	startCore := func(b query.Bytes) (*render.Service, *http.Client) {
		core, err := render.New(store, auth.New(store), b, render.Options{
			Lease: time.Minute,
		})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { Expect(core.Shutdown()).To(Succeed()) })
		handler := &httprenderer.Handler{
			Core:             core,
			PublicReaderBase: func() string { return inMemoryHTTPOrigin },
		}
		ln := memnet.NewPipeListenerWithAddr("tcp", "127.0.0.1:9270")
		srv := &http.Server{Handler: handler}
		go func() { _ = srv.Serve(ln) }()
		DeferCleanup(func() { _ = srv.Close(); _ = ln.Close() })
		client := &http.Client{
			Timeout:   5 * time.Second,
			Transport: &http.Transport{DialContext: ln.DialContext},
		}
		DeferCleanup(client.CloseIdleConnections)
		return core, client
	}

	core, client := startCore(observedBytes{Bytes: store, wrap: func(c context.Context, r io.ReadSeeker) io.ReadSeeker {
		return blockedRead{ReadSeeker: r, ctx: c, entered: entered, once: &once}
	}})

	type delivery struct {
		SessionID      string `json:"session_id"`
		Delivery       string `json:"delivery"`
		ContentBaseURL string `json:"content_base_url"`
	}
	openDelivery := func(c *render.Service) delivery {
		resp, err := c.Open(ctx, token, newID(t), published.Version)
		Expect(err).NotTo(HaveOccurred())
		var d delivery
		Expect(json.Unmarshal(resp.Body, &d)).To(Succeed())
		Expect(d.Delivery).To(Equal(render.DeliverySinglePortOpaqueSandbox))
		Expect(d.ContentBaseURL).To(HavePrefix("/r/"))
		return d
	}
	d := openDelivery(core)

	finishedRead := make(chan error, 1)
	go func() {
		req, _ := http.NewRequest("GET", inMemoryHTTPOrigin+d.ContentBaseURL+"large.bin", nil)
		req.Header.Set("Sec-Fetch-Dest", "empty")
		req.Header.Set("Sec-Fetch-Mode", "cors")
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

	core2, client2 := startCore(store)
	// Old capability token is permanently invalid across restart.
	staleResp, err := client2.Get(inMemoryHTTPOrigin + d.ContentBaseURL + "hello.html")
	Expect(err).NotTo(HaveOccurred())
	staleResp.Body.Close()
	Expect(staleResp.StatusCode).To(Equal(http.StatusForbidden))

	next := openDelivery(core2)
	Expect(next.SessionID).NotTo(Equal(d.SessionID))
	Expect(next.ContentBaseURL).NotTo(Equal(d.ContentBaseURL))
})
