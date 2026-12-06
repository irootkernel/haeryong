package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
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
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/domain"
)

type transferLoopbackFixture struct {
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

	server := httptest.NewUnstartedServer(nil)
	base := "http://" + server.Listener.Addr().String()
	endpoint, err := url.Parse(base)
	Expect(err).NotTo(HaveOccurred())
	handler, err := httpauth.New(auth, httpauth.Policy{Hosts: []string{endpoint.Host}, Origins: []string{base}}, productRoutes{
		httpconfig.New(configuration),
		v1.New(query.New(store, auth, store), nil, nil),
		httpimports.New(imports),
	})
	Expect(err).NotTo(HaveOccurred())
	server.Config.Handler = handler
	server.Start()
	DeferCleanup(server.Close)

	sel := service.Selection{Profile: "transfer-loopback", DataDir: filepath.Join(t.TempDir(), "library")}
	f := &transferLoopbackFixture{store: store, auth: auth, imports: imports, handler: handler, base: base, host: endpoint.Host, sel: sel}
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

// dropAndRecordProxy forwards to inner, records requests, and optionally drops
// the HTTP response after the inner handler commits a matching status, then
// blocks subsequent requests until released (preventing net/http auto-retry).
type dropAndRecordProxy struct {
	inner     http.Handler
	host      string
	matchDrop func(method, path string, status int) bool

	mu       sync.Mutex
	dropped  bool
	blocked  bool
	requests []recordedHTTPReq
}

func (p *dropAndRecordProxy) release() {
	p.mu.Lock()
	p.blocked = false
	p.mu.Unlock()
}

func (p *dropAndRecordProxy) snapshot() (bool, []recordedHTTPReq) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dropped, append([]recordedHTTPReq(nil), p.requests...)
}

func (p *dropAndRecordProxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	blocked := p.blocked
	p.requests = append(p.requests, recordedHTTPReq{method: r.Method, path: r.URL.Path, headers: r.Header.Clone()})
	p.mu.Unlock()

	if blocked {
		if hijacker, ok := w.(http.Hijacker); ok {
			if conn, _, err := hijacker.Hijack(); err == nil {
				_ = conn.Close()
				return
			}
		}
		panic(http.ErrAbortHandler)
	}

	clone := r.Clone(r.Context())
	clone.Host = p.host
	clone.URL.Host = p.host
	clone.RequestURI = ""
	rec := httptest.NewRecorder()
	p.inner.ServeHTTP(rec, clone)

	shouldDrop := false
	if p.matchDrop != nil {
		p.mu.Lock()
		if !p.dropped && p.matchDrop(r.Method, r.URL.Path, rec.Code) {
			p.dropped = true
			p.blocked = true
			shouldDrop = true
		}
		p.mu.Unlock()
	}
	if shouldDrop {
		if hijacker, ok := w.(http.Hijacker); ok {
			if conn, _, err := hijacker.Hijack(); err == nil {
				_ = conn.Close()
				return
			}
		}
		panic(http.ErrAbortHandler)
	}
	for k, vals := range rec.Header() {
		w.Header()[k] = vals
	}
	w.WriteHeader(rec.Code)
	_, _ = w.Write(rec.Body.Bytes())
}

func makeSampleTree(t GinkgoTInterface) string {
	GinkgoHelper()
	source := filepath.Join(t.TempDir(), "tree")
	Expect(os.MkdirAll(filepath.Join(source, "empty", "nested"), 0o700)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(source, "first.html"), []byte("<!doctype html><p>first</p>"), 0o600)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(source, "second.html"), []byte("<!doctype html><p>second</p>"), 0o600)).To(Succeed())
	Expect(os.Symlink("first.html", filepath.Join(source, "link"))).To(Succeed())
	return source
}

var _ = Describe("T-016-04 CLI transfer, manifest prefix, config plan loss, and unadopted upload resume", Label("integration"), func() {
	DescribeTable("haeryong import recovers lost HTTP response on upload create and complete for result and metadata without duplicate publication",
		func(boundary string) {
			t := GinkgoT()
			f := newTransferLoopbackFixture(t)
			source := makeSampleTree(t)
			metaPath := filepath.Join(t.TempDir(), "metadata.json")
			Expect(os.WriteFile(metaPath, []byte(`{"document":{"title":"Captured original title"}}`), 0o600)).To(Succeed())
			key, err := service.NewID()
			Expect(err).NotTo(HaveOccurred())

			matched := 0
			proxy := &dropAndRecordProxy{
				inner: f.handler,
				host:  f.host,
				matchDrop: func(method, path string, status int) bool {
					phase := strings.TrimPrefix(boundary, "metadata_")
					okStatus := status == 200 || status == 201 || status == 202
					var pathMatch bool
					switch phase {
					case "create":
						pathMatch = path == "/api/v1/uploads"
					case "complete":
						pathMatch = strings.HasSuffix(path, "/complete")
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
			front := httptest.NewServer(proxy)
			DeferCleanup(front.Close)

			root, flags := callerProfile(t, f.sel, f.session, f.token, front.URL)
			args := append([]string{"import", source, "--metadata", metaPath, "--operation-id", key}, flags...)
			cli(t, 5, args...)
			dropped, _ := proxy.snapshot()
			Expect(dropped).To(BeTrue(), "expected response drop at boundary %s", boundary)

			journalPath := filepath.Join(root, "journals", key+".json")
			beforeBytes, err := os.ReadFile(journalPath)
			Expect(err).NotTo(HaveOccurred())
			var before transfer.Journal
			Expect(json.Unmarshal(beforeBytes, &before)).To(Succeed())

			// Move source and delete metadata before retrying to prove recovery uses the frozen journal/snapshot.
			Expect(os.Rename(source, filepath.Join(t.TempDir(), "author-input-moved"))).To(Succeed())
			Expect(os.Remove(metaPath)).To(Succeed())
			proxy.release()

			out := cli(t, 0, args...)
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

			api, err := client.New(f.base, f.sel.Profile, client.Credential{Endpoint: f.base, Profile: f.sel.Profile, LibraryID: f.session.LibraryID, Token: f.token})
			Expect(err).NotTo(HaveOccurred())
			published := f.awaitJob(t, api, accepted.Data.Result.JobID)
			versionID := published["version_id"].(string)
			documentID := published["document_id"].(string)

			afterBytes, err := os.ReadFile(journalPath)
			Expect(err).NotTo(HaveOccurred())
			var after transfer.Journal
			Expect(json.Unmarshal(afterBytes, &after)).To(Succeed())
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
		source := makeSampleTree(t)
		key, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())

		proxy := &dropAndRecordProxy{
			inner: f.handler,
			host:  f.host,
			matchDrop: func(method, path string, status int) bool {
				return method == http.MethodPost && path == "/api/v1/uploads" && status == 201
			},
		}
		front := httptest.NewServer(proxy)
		DeferCleanup(front.Close)

		root, flags := callerProfile(t, f.sel, f.session, f.token, front.URL)
		args := append([]string{"import", source, "--operation-id", key}, flags...)
		cli(t, 5, args...)
		dropped, _ := proxy.snapshot()
		Expect(dropped).To(BeTrue())
		proxy.release()

		journalPath := filepath.Join(root, "journals", key+".json")
		beforeBytes, err := os.ReadFile(journalPath)
		Expect(err).NotTo(HaveOccurred())
		var before transfer.Journal
		Expect(json.Unmarshal(beforeBytes, &before)).To(Succeed())

		manifestPath := filepath.Join(root, "snapshots", before.Result.Snapshot.ID, "entries.jsonl")
		original, err := os.ReadFile(manifestPath)
		Expect(err).NotTo(HaveOccurred())
		newline := bytes.IndexByte(original, '\n')
		Expect(newline).To(BeNumerically(">", 0))
		prefix := original[:newline+1]
		Expect(len(prefix)).To(BeNumerically("<", len(original)))
		Expect(os.WriteFile(manifestPath, prefix, 0o600)).To(Succeed())
		Expect(os.RemoveAll(source)).To(Succeed())

		cli(t, 4, args...)

		failedBytes, err := os.ReadFile(journalPath)
		Expect(err).NotTo(HaveOccurred())
		var failed transfer.Journal
		Expect(json.Unmarshal(failedBytes, &failed)).To(Succeed())
		Expect(failed.Response).To(BeNil())
		Expect(failed.Phase).NotTo(Equal("final_dispatch"))

		status, _ := authRequest(t, f.base, http.MethodGet, "/api/v1/operations/"+key, f.token, nil)
		Expect(status).To(Equal(404))

		Expect(os.WriteFile(manifestPath, original, 0o600)).To(Succeed())
		cli(t, 0, args...)

		finalBytes, err := os.ReadFile(journalPath)
		Expect(err).NotTo(HaveOccurred())
		var final transfer.Journal
		Expect(json.Unmarshal(finalBytes, &final)).To(Succeed())
		Expect(final.Result.CreateKey).To(Equal(before.Result.CreateKey))
		Expect(final.Result.CompleteKey).To(Equal(before.Result.CompleteKey))
		Expect(final.Response).NotTo(BeNil())
	})

	DescribeTable("config plan preserves original file and revision across HTTP response loss and competing commit",
		func(explicit bool) {
			t := GinkgoT()
			f := newTransferLoopbackFixture(t)
			policyPath := filepath.Join(t.TempDir(), "policy.yaml")
			Expect(os.WriteFile(policyPath, []byte("security:\n  remember_device_default: false\n"), 0o600)).To(Succeed())

			proxy := &dropAndRecordProxy{
				inner: f.handler,
				host:  f.host,
				matchDrop: func(method, path string, status int) bool {
					return method == http.MethodPost && path == "/api/v1/configuration/plans" && (status == 200 || status == 201)
				},
			}
			front := httptest.NewServer(proxy)
			DeferCleanup(front.Close)

			root, proxyFlags := callerProfile(t, f.sel, f.session, f.token, front.URL)
			_, ownerFlags := callerProfile(t, f.sel, f.session, f.token, f.base)

			planCmd := []string{"config", "plan", policyPath}
			if explicit {
				op, err := service.NewID()
				Expect(err).NotTo(HaveOccurred())
				planCmd = append(planCmd, "--operation-id", op)
			}
			args := append(append([]string(nil), planCmd...), proxyFlags...)

			cli(t, 5, args...)
			dropped, _ := proxy.snapshot()
			Expect(dropped).To(BeTrue())

			journals, err := filepath.Glob(filepath.Join(root, "journals", "*.json"))
			Expect(err).NotTo(HaveOccurred())
			Expect(journals).To(HaveLen(1))
			beforeBytes, err := os.ReadFile(journals[0])
			Expect(err).NotTo(HaveOccurred())
			var before transfer.Journal
			Expect(json.Unmarshal(beforeBytes, &before)).To(Succeed())

			// Competing config plan and apply advances effective revision.
			otherPath := filepath.Join(t.TempDir(), "other.yaml")
			Expect(os.WriteFile(otherPath, []byte("security:\n  pairing_expiry_seconds: 121\n"), 0o600)).To(Succeed())
			compOut := cli(t, 0, append([]string{"config", "plan", otherPath}, ownerFlags...)...)
			var comp struct {
				Data struct {
					Result domain.ConfigurationPlan `json:"result"`
				} `json:"data"`
			}
			Expect(json.Unmarshal(compOut, &comp)).To(Succeed())
			cli(t, 0, append([]string{"config", "apply", comp.Data.Result.ID, "--expected-config-revision", strconv.FormatInt(comp.Data.Result.BaseRevision, 10), "--confirmed"}, ownerFlags...)...)

			Expect(os.Remove(policyPath)).To(Succeed())
			proxy.release()

			recoveredOut := cli(t, 0, args...)
			var recovered struct {
				Data struct {
					OperationID string                   `json:"operation_id"`
					Result      domain.ConfigurationPlan `json:"result"`
				} `json:"data"`
			}
			Expect(json.Unmarshal(recoveredOut, &recovered)).To(Succeed(), string(recoveredOut))
			afterBytes, err := os.ReadFile(journals[0])
			Expect(err).NotTo(HaveOccurred())
			var after transfer.Journal
			Expect(json.Unmarshal(afterBytes, &after)).To(Succeed())
			Expect(after.FinalBody).To(MatchJSON(before.FinalBody))
			stem := strings.TrimSuffix(filepath.Base(journals[0]), ".json")
			Expect(recovered.Data.OperationID).To(Equal(stem))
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

		ownerAPI, err := client.New(f.base, f.sel.Profile, client.Credential{Endpoint: f.base, Profile: f.sel.Profile, LibraryID: f.session.LibraryID, Token: f.token})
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
			resp, err := http.DefaultClient.Do(req)
			Expect(err).NotTo(HaveOccurred())
			Expect(resp.StatusCode).To(Equal(200))
			Expect(resp.Body.Close()).To(Succeed())
		}

		// Revoke originating owner session so the upload becomes unadopted.
		status, _ := authRequest(t, f.base, http.MethodDelete, "/api/v1/sessions/"+f.session.ID, f.token, nil)
		Expect(status).To(Equal(204))

		proxy := &dropAndRecordProxy{inner: f.handler, host: f.host}
		front := httptest.NewServer(proxy)
		DeferCleanup(front.Close)
		root, recoveryFlags := callerProfile(t, f.sel, recoverySession, recoveryToken, front.URL)

		listedRaw := cli(t, 0, append([]string{"uploads", "list", "--unadopted"}, recoveryFlags...)...)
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

		cli(t, 0, append([]string{"uploads", "show", uploadID}, recoveryFlags...)...)

		// Mutate byte 18 (inside confirmed range [17, 1003)) -> exit 4 with ZERO PUTs sent.
		source := filepath.Join(t.TempDir(), "renamed-local-file.html")
		mutated := append([]byte(nil), body...)
		mutated[18] ^= 1
		Expect(os.WriteFile(source, mutated, 0o600)).To(Succeed())
		conflictOp, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		cli(t, 4, append([]string{"uploads", "resume", uploadID, "--input", source, "--operation-id", conflictOp}, recoveryFlags...)...)
		_, reqsBefore := proxy.snapshot()
		for _, req := range reqsBefore {
			Expect(req.method).NotTo(Equal(http.MethodPut), "pre-PUT conflict must send zero PUT requests")
		}

		// Restore original bytes -> resumes only missing gaps and finalizes.
		Expect(os.WriteFile(source, body, 0o600)).To(Succeed())
		resumedRaw := cli(t, 0, append([]string{"uploads", "resume", uploadID, "--input", source}, recoveryFlags...)...)
		var resumed struct {
			Data struct {
				OperationID string `json:"operation_id"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(resumedRaw, &resumed)).To(Succeed(), string(resumedRaw))

		journalBytes, err := os.ReadFile(filepath.Join(root, "journals", resumed.Data.OperationID+".json"))
		Expect(err).NotTo(HaveOccurred())
		var journal transfer.Journal
		Expect(json.Unmarshal(journalBytes, &journal)).To(Succeed())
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
