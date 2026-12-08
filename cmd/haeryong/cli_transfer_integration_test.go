package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/adapters/content/staging"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpconfig "haeryong.local/haeryong/internal/adapters/http/configuration"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	v1 "haeryong.local/haeryong/internal/adapters/http/v1"
	appauth "haeryong.local/haeryong/internal/application/auth"
	config "haeryong.local/haeryong/internal/application/configuration"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

type transferLoopbackFixture struct {
	w       *memWorld
	store   *storagetest.MemoryStore
	auth    *appauth.Service
	imports *importer.Service
	handler http.Handler
	base    string
	host    string
	sel     service.Selection
	session domain.Session
	token   string
}

func newTransferLoopbackFixture(t GinkgoTInterface) *transferLoopbackFixture {
	GinkgoHelper()
	w := newMemWorld()
	store := storagetest.New()
	auth := appauth.New(store)
	imports := importer.New(store, auth, store, staging.New())
	configuration := config.New(store, auth, nil)

	workerCtx, stopWorker := context.WithCancel(context.Background())
	workerDone := make(chan error, 1)
	go func() { workerDone <- imports.Run(workerCtx) }()
	DeferCleanup(func() {
		stopWorker()
		if err := <-workerDone; err != nil && !errors.Is(err, context.Canceled) {
			Fail("import worker failed: " + err.Error())
		}
	})

	base := w.NextOrigin()
	endpoint, err := url.Parse(base)
	Expect(err).NotTo(HaveOccurred())
	handler, err := httpauth.New(auth, httpauth.Policy{Hosts: []string{endpoint.Host}, Origins: []string{base}}, productRoutes{
		httpconfig.New(configuration),
		v1.New(query.New(store, auth, store), nil, nil),
		httpimports.New(imports),
	})
	Expect(err).NotTo(HaveOccurred())
	w.BindHandler(base, handler)

	sel := service.Selection{Profile: "transfer-loopback", DataDir: path.Join(w.MemDir(), "library"), FS: memServiceFS{w.fs}}
	f := &transferLoopbackFixture{w: w, store: store, auth: auth, imports: imports, handler: handler, base: base, host: endpoint.Host, sel: sel}
	f.session, f.token = f.newOwner(t, "transfer owner")
	return f
}

func (f *transferLoopbackFixture) newOwner(t GinkgoTInterface, label string) (domain.Session, string) {
	GinkgoHelper()
	ctx := context.Background()
	pair, err := f.auth.CreatePairing(ctx, f.base, label, "fixture")
	Expect(err).NotTo(HaveOccurred())
	op, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	_, err = f.auth.BootstrapDecide(ctx, domain.PairingDecision{ID: pair.ID, Code: pair.Code, Origin: pair.Origin, ETag: pair.ETag, OperationID: op, Action: "approve"})
	Expect(err).NotTo(HaveOccurred())
	poll, err := f.auth.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
	Expect(err).NotTo(HaveOccurred())
	session, err := f.auth.Authenticate(ctx, poll.Token)
	Expect(err).NotTo(HaveOccurred())
	return session, poll.Token
}

func (f *transferLoopbackFixture) awaitJob(t GinkgoTInterface, api *client.Client, jobID string) map[string]any {
	GinkgoHelper()
	var result map[string]any
	Eventually(func() string {
		j, err := api.Job(context.Background(), jobID)
		Expect(err).NotTo(HaveOccurred())
		if j.State == "completed" {
			Expect(json.Unmarshal(j.Result, &result)).To(Succeed())
		}
		return j.State
	}, 10*time.Second, 20*time.Millisecond).Should(Equal("completed"))
	return result
}

type recordedHTTPReq struct {
	method  string
	path    string
	headers http.Header
}

// dropAndRecordTransport forwards to inner via memnet.HandlerRoundTripper, records
// requests, and optionally drops the HTTP response after the inner handler commits
// a matching status, then blocks subsequent requests until released.
type dropAndRecordTransport struct {
	inner     http.Handler
	host      string
	matchDrop func(method, path string, status int) bool

	mu       sync.Mutex
	dropped  bool
	blocked  bool
	requests []recordedHTTPReq
}

func (p *dropAndRecordTransport) release() {
	p.mu.Lock()
	p.blocked = false
	p.mu.Unlock()
}

func (p *dropAndRecordTransport) snapshot() (bool, []recordedHTTPReq) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dropped, append([]recordedHTTPReq(nil), p.requests...)
}

func (p *dropAndRecordTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	p.mu.Lock()
	blocked := p.blocked
	p.requests = append(p.requests, recordedHTTPReq{method: r.Method, path: r.URL.Path, headers: r.Header.Clone()})
	p.mu.Unlock()

	if blocked {
		return nil, io.ErrUnexpectedEOF
	}

	clone := r.Clone(r.Context())
	clone.Host = p.host
	clone.URL.Host = p.host
	resp, err := memnet.HandlerRoundTripper(p.inner).RoundTrip(clone)
	if err != nil {
		return nil, err
	}

	shouldDrop := false
	if p.matchDrop != nil {
		p.mu.Lock()
		if !p.dropped && p.matchDrop(r.Method, r.URL.Path, resp.StatusCode) {
			p.dropped = true
			p.blocked = true
			shouldDrop = true
		}
		p.mu.Unlock()
	}
	if shouldDrop {
		if resp.Body != nil {
			_ = resp.Body.Close()
		}
		return nil, io.ErrUnexpectedEOF
	}
	return resp, nil
}

func makeSampleTree(w *memWorld) string {
	GinkgoHelper()
	source := path.Join(w.MemDir(), "tree")
	Expect(w.fs.MkdirAll(path.Join(source, "empty", "nested"), 0o700)).To(Succeed())
	Expect(w.fs.WriteFile(path.Join(source, "first.html"), []byte("<!doctype html><p>first</p>"), 0o600)).To(Succeed())
	Expect(w.fs.WriteFile(path.Join(source, "second.html"), []byte("<!doctype html><p>second</p>"), 0o600)).To(Succeed())
	Expect(w.fs.Symlink("first.html", path.Join(source, "link"))).To(Succeed())
	return source
}

var _ = Describe("T-016-04 CLI transfer, manifest prefix, config plan loss, and unadopted upload resume", Label("integration"), func() {
	DescribeTable("haeryong import recovers lost HTTP response on upload create and complete for result and metadata without duplicate publication",
		func(boundary string) {
			t := GinkgoT()
			f := newTransferLoopbackFixture(t)
			source := makeSampleTree(f.w)
			metaPath := path.Join(f.w.MemDir(), "metadata.json")
			Expect(f.w.fs.WriteFile(metaPath, []byte(`{"document":{"title":"Captured original title"}}`), 0o600)).To(Succeed())
			key, err := service.NewID()
			Expect(err).NotTo(HaveOccurred())

			matched := 0
			proxy := &dropAndRecordTransport{
				inner: f.handler,
				host:  f.host,
				matchDrop: func(method, reqPath string, status int) bool {
					phase := strings.TrimPrefix(boundary, "metadata_")
					okStatus := status == 200 || status == 201 || status == 202
					var pathMatch bool
					switch phase {
					case "create":
						pathMatch = reqPath == "/api/v1/uploads"
					case "complete":
						pathMatch = strings.HasSuffix(reqPath, "/complete")
					}
					if method == http.MethodPost && okStatus && pathMatch {
						matched++
						want := 1
						if strings.HasPrefix(boundary, "metadata_") {
							want = 2
						}
						return matched == want
					}
					return false
				},
			}
			frontURL := f.w.RegisterTransport(proxy)

			root, flags := f.w.CallerProfile(f.sel, f.session, f.token, frontURL)
			args := append([]string{"import", source, "--metadata", metaPath, "--operation-id", key}, flags...)
			wCLI(f.w, 5, args...)
			dropped, _ := proxy.snapshot()
			Expect(dropped).To(BeTrue(), "expected response drop at boundary %s", boundary)

			before := f.w.ReadJournal(root, key)

			// Move source and delete metadata before retrying to prove recovery uses the frozen journal/snapshot.
			Expect(f.w.fs.Rename(source, path.Join(f.w.MemDir(), "author-input-moved"))).To(Succeed())
			Expect(f.w.fs.Remove(metaPath)).To(Succeed())
			proxy.release()

			out := wCLI(f.w, 0, args...)
			var accepted struct {
				Data struct {
					OperationID string `json:"operation_id"`
					Result      struct {
						JobID string `json:"job_id"`
					} `json:"result"`
				} `json:"data"`
			}
			Expect(json.Unmarshal(out, &accepted)).To(Succeed(), string(out))
			Expect(accepted.Data.OperationID).To(Equal(key))

			api, err := f.w.NewClient(f.base, f.sel.Profile, client.Credential{Endpoint: f.base, Profile: f.sel.Profile, LibraryID: f.session.LibraryID, Token: f.token})
			Expect(err).NotTo(HaveOccurred())
			published := f.awaitJob(t, api, accepted.Data.Result.JobID)
			versionID := published["version_id"].(string)
			documentID := published["document_id"].(string)

			after := f.w.ReadJournal(root, key)
			Expect(after.OperationID).To(Equal(before.OperationID))
			Expect(after.Result.Snapshot).To(Equal(before.Result.Snapshot))
			Expect(after.Result.CreateKey).To(Equal(before.Result.CreateKey))
			Expect(after.Result.CompleteKey).To(Equal(before.Result.CompleteKey))
			Expect(after.Metadata).NotTo(BeNil())
			Expect(before.Metadata).NotTo(BeNil())
			Expect(after.Metadata.Snapshot).To(Equal(before.Metadata.Snapshot))
			Expect(after.Metadata.CreateKey).To(Equal(before.Metadata.CreateKey))
			Expect(after.Metadata.CompleteKey).To(Equal(before.Metadata.CompleteKey))

			var ver map[string]any
			_, err = api.JSON(context.Background(), "GET", "/api/v1/versions/"+versionID, "", nil, &ver)
			Expect(err).NotTo(HaveOccurred())
			verJSON, _ := json.Marshal(ver)
			Expect(string(verJSON)).To(ContainSubstring("Captured original title"))

			var versions struct {
				Items []any `json:"items"`
			}
			_, err = api.JSON(context.Background(), "GET", "/api/v1/documents/"+documentID+"/versions", "", nil, &versions)
			Expect(err).NotTo(HaveOccurred())
			Expect(versions.Items).To(HaveLen(1))
		},
		Entry("result upload create response drop", "create"),
		Entry("result upload complete response drop", "complete"),
		Entry("metadata upload create response drop", "metadata_create"),
		Entry("metadata upload complete response drop", "metadata_complete"),
	)

	It("rejects retained manifest prefix with exit 4, keeps journal pre-final and /api/v1/operations/{key} 404, and recovers on restore reusing original upload keys", func() {
		t := GinkgoT()
		f := newTransferLoopbackFixture(t)
		source := makeSampleTree(f.w)
		key, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())

		proxy := &dropAndRecordTransport{
			inner: f.handler,
			host:  f.host,
			matchDrop: func(method, reqPath string, status int) bool {
				return method == http.MethodPost && reqPath == "/api/v1/uploads" && status == 201
			},
		}
		frontURL := f.w.RegisterTransport(proxy)

		root, flags := f.w.CallerProfile(f.sel, f.session, f.token, frontURL)
		args := append([]string{"import", source, "--operation-id", key}, flags...)
		wCLI(f.w, 5, args...)
		dropped, _ := proxy.snapshot()
		Expect(dropped).To(BeTrue())
		proxy.release()

		before := f.w.ReadJournal(root, key)

		manifestPath := path.Join(root, "snapshots", before.Result.Snapshot.ID, "entries.jsonl")
		original, err := f.w.fs.ReadFile(manifestPath)
		Expect(err).NotTo(HaveOccurred())
		newline := bytes.IndexByte(original, '\n')
		Expect(newline).To(BeNumerically(">", 0))
		prefix := original[:newline+1]
		Expect(len(prefix)).To(BeNumerically("<", len(original)))
		Expect(f.w.fs.WriteFile(manifestPath, prefix, 0o600)).To(Succeed())
		Expect(f.w.fs.RemoveAll(source)).To(Succeed())

		wCLI(f.w, 4, args...)

		failed := f.w.ReadJournal(root, key)
		Expect(failed.Response).To(BeNil())
		Expect(failed.Phase).NotTo(Equal("final_dispatch"))

		status, _ := f.w.AuthRequest(f.base, http.MethodGet, "/api/v1/operations/"+key, f.token, nil)
		Expect(status).To(Equal(404))

		Expect(f.w.fs.WriteFile(manifestPath, original, 0o600)).To(Succeed())
		wCLI(f.w, 0, args...)

		final := f.w.ReadJournal(root, key)
		Expect(final.Result.CreateKey).To(Equal(before.Result.CreateKey))
		Expect(final.Result.CompleteKey).To(Equal(before.Result.CompleteKey))
		Expect(final.Response).NotTo(BeNil())
	})

	DescribeTable("config plan preserves original file and revision across HTTP response loss and competing commit",
		func(explicit bool) {
			t := GinkgoT()
			f := newTransferLoopbackFixture(t)
			policyPath := path.Join(f.w.MemDir(), "policy.yaml")
			Expect(f.w.fs.WriteFile(policyPath, []byte("security:\n  remember_device_default: false\n"), 0o600)).To(Succeed())

			proxy := &dropAndRecordTransport{
				inner: f.handler,
				host:  f.host,
				matchDrop: func(method, reqPath string, status int) bool {
					return method == http.MethodPost && reqPath == "/api/v1/configuration/plans" && (status == 200 || status == 201)
				},
			}
			frontURL := f.w.RegisterTransport(proxy)

			root, proxyFlags := f.w.CallerProfile(f.sel, f.session, f.token, frontURL)
			_, ownerFlags := f.w.CallerProfile(f.sel, f.session, f.token, f.base)

			planCmd := []string{"config", "plan", policyPath}
			if explicit {
				op, err := service.NewID()
				Expect(err).NotTo(HaveOccurred())
				planCmd = append(planCmd, "--operation-id", op)
			}
			args := append(append([]string(nil), planCmd...), proxyFlags...)

			wCLI(f.w, 5, args...)
			dropped, _ := proxy.snapshot()
			Expect(dropped).To(BeTrue())

			journalIDs := f.w.State(root).JournalIDs()
			Expect(journalIDs).To(HaveLen(1))
			journalID := journalIDs[0]
			before := f.w.ReadJournal(root, journalID)

			// Competing config plan and apply advances effective revision.
			otherPath := path.Join(f.w.MemDir(), "other.yaml")
			Expect(f.w.fs.WriteFile(otherPath, []byte("security:\n  pairing_expiry_seconds: 121\n"), 0o600)).To(Succeed())
			compOut := wCLI(f.w, 0, append([]string{"config", "plan", otherPath}, ownerFlags...)...)
			var comp struct {
				Data struct {
					Result domain.ConfigurationPlan `json:"result"`
				} `json:"data"`
			}
			Expect(json.Unmarshal(compOut, &comp)).To(Succeed())
			wCLI(f.w, 0, append([]string{"config", "apply", comp.Data.Result.ID, "--expected-config-revision", strconv.FormatInt(comp.Data.Result.BaseRevision, 10), "--confirmed"}, ownerFlags...)...)

			Expect(f.w.fs.Remove(policyPath)).To(Succeed())
			proxy.release()

			recoveredOut := wCLI(f.w, 0, args...)
			var recovered struct {
				Data struct {
					OperationID string                   `json:"operation_id"`
					Result      domain.ConfigurationPlan `json:"result"`
				} `json:"data"`
			}
			Expect(json.Unmarshal(recoveredOut, &recovered)).To(Succeed(), string(recoveredOut))
			after := f.w.ReadJournal(root, journalID)
			Expect(after.FinalBody).To(MatchJSON(before.FinalBody))
			Expect(recovered.Data.OperationID).To(Equal(journalID))
			Expect(recovered.Data.Result.BaseRevision).To(BeNumerically("<", comp.Data.Result.BaseRevision+1))
		},
		Entry("automatic operation ID (explicit=false)", false),
		Entry("explicit --operation-id (explicit=true)", true),
	)

	It("discovers unadopted upload via CLI uploads list/show, refuses mutated file before PUT, and resumes non-contiguous confirmed ranges cleanly", func() {
		t := GinkgoT()
		ctx := context.Background()
		f := newTransferLoopbackFixture(t)
		recoverySession, recoveryToken := f.newOwner(t, "recovering owner")

		ownerAPI, err := f.w.NewClient(f.base, f.sel.Profile, client.Credential{Endpoint: f.base, Profile: f.sel.Profile, LibraryID: f.session.LibraryID, Token: f.token})
		Expect(err).NotTo(HaveOccurred())
		identity, err := ownerAPI.Identity(ctx)
		Expect(err).NotTo(HaveOccurred())

		createOp, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		target, _ := json.Marshal(map[string]any{"project_id": identity.UnfiledProjectID, "document_id": nil})
		created, err := ownerAPI.Create(ctx, createOp, importer.CreateRequest{
			Purpose:       "result",
			InputMode:     "file",
			SelectionName: "original.html",
			Target:        target,
		})
		Expect(err).NotTo(HaveOccurred())
		uploadID := created.ID

		body := bytes.Repeat([]byte("exact arbitrary-range input\n"), 14000)
		totalLen := int64(len(body))
		httpClient := f.w.HTTPClient(f.base)
		for _, seg := range [][2]int{{17, 1003}, {5009, 17011}, {len(body) - 127, len(body)}} {
			chunk := body[seg[0]:seg[1]]
			sum := sha256.Sum256(chunk)
			req, err := http.NewRequestWithContext(ctx, http.MethodPut, fmt.Sprintf("%s/api/v1/uploads/%s/entries?path=_input&kind=file", f.base, uploadID), bytes.NewReader(chunk))
			Expect(err).NotTo(HaveOccurred())
			req.Header.Set("Authorization", "Bearer "+f.token)
			req.Header.Set("Content-Type", "application/octet-stream")
			req.Header.Set("Haeryong-Upload-Offset", strconv.Itoa(seg[0]))
			req.Header.Set("Haeryong-Upload-Length", strconv.FormatInt(totalLen, 10))
			req.Header.Set("Haeryong-Upload-Chunk-SHA256", hex.EncodeToString(sum[:]))
			resp, err := httpClient.Do(req)
			Expect(err).NotTo(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(200))
			Expect(resp.Body.Close()).To(Succeed())
		}

		// Revoke originating owner session so the upload becomes unadopted.
		status, _ := f.w.AuthRequest(f.base, http.MethodDelete, "/api/v1/sessions/"+f.session.ID, f.token, nil)
		Expect(status).To(Equal(204))

		proxy := &dropAndRecordTransport{inner: f.handler, host: f.host}
		frontURL := f.w.RegisterTransport(proxy)
		root, recoveryFlags := f.w.CallerProfile(f.sel, recoverySession, recoveryToken, frontURL)

		listedRaw := wCLI(f.w, 0, append([]string{"uploads", "list", "--unadopted"}, recoveryFlags...)...)
		var listed struct {
			Data struct {
				Items []struct {
					UploadID string `json:"upload_id"`
				} `json:"items"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(listedRaw, &listed)).To(Succeed(), string(listedRaw))
		found := false
		for _, item := range listed.Data.Items {
			if item.UploadID == uploadID {
				found = true
			}
		}
		Expect(found).To(BeTrue(), "unadopted upload must appear in uploads list --unadopted")

		wCLI(f.w, 0, append([]string{"uploads", "show", uploadID}, recoveryFlags...)...)

		// Mutate byte 18 (inside confirmed range [17, 1003)) -> exit 4 with ZERO PUTs sent.
		source := path.Join(f.w.MemDir(), "renamed-local-file.html")
		mutated := append([]byte(nil), body...)
		mutated[18] ^= 1
		Expect(f.w.fs.WriteFile(source, mutated, 0o600)).To(Succeed())
		conflictOp, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		wCLI(f.w, 4, append([]string{"uploads", "resume", uploadID, "--input", source, "--operation-id", conflictOp}, recoveryFlags...)...)
		_, reqsBefore := proxy.snapshot()
		for _, req := range reqsBefore {
			Expect(req.method).NotTo(Equal(http.MethodPut), "pre-PUT conflict must send zero PUT requests")
		}

		// Restore original bytes -> resumes only missing gaps and finalizes.
		Expect(f.w.fs.WriteFile(source, body, 0o600)).To(Succeed())
		resumedRaw := wCLI(f.w, 0, append([]string{"uploads", "resume", uploadID, "--input", source}, recoveryFlags...)...)
		var resumed struct {
			Data struct {
				OperationID string `json:"operation_id"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(resumedRaw, &resumed)).To(Succeed(), string(resumedRaw))

		journal := f.w.ReadJournal(root, resumed.Data.OperationID)
		Expect(journal.Result.UploadID).To(Equal(uploadID))
		Expect(journal.Result.Snapshot.SelectionName).To(Equal("original.html"))
		Expect(journal.Result.Checkpoint.Complete).To(BeTrue())

		_, reqsAfter := proxy.snapshot()
		offsets := []int{}
		for _, req := range reqsAfter {
			if req.method == http.MethodPut {
				off, err := strconv.Atoi(req.headers.Get("Haeryong-Upload-Offset"))
				Expect(err).NotTo(HaveOccurred())
				offsets = append(offsets, off)
			}
		}
		Expect(offsets).To(Equal([]int{0, 1003, 17011, len(body) - 127}))
	})
})
