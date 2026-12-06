package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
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
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/domain"
)

func eventID(t GinkgoTInterface) string {
	GinkgoHelper()
	id, err := service.NewID()
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	return id
}

type eventsLoopbackFixture struct {
	store   *storagetest.MemoryStore
	server  *httptest.Server
	base    string
	session domain.Session
	token   string
	sel     service.Selection

	mu      sync.RWMutex
	handler http.Handler
}

func newEventsLoopbackFixture(t GinkgoTInterface) *eventsLoopbackFixture {
	GinkgoHelper()
	ctx := context.Background()
	store := storagetest.New()
	sel := service.Selection{Profile: "events-test", DataDir: filepath.Join(t.TempDir(), "library")}
	f := &eventsLoopbackFixture{store: store, sel: sel}
	f.server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.RLock()
		h := f.handler
		f.mu.RUnlock()
		h.ServeHTTP(w, r)
	}))
	f.base = "http://" + f.server.Listener.Addr().String()
	f.rebuildHandler(t)
	f.server.Start()
	DeferCleanup(f.server.Close)

	auth := appauth.New(store)
	pair, err := auth.CreatePairing(ctx, f.base, "synthetic events owner", "fixture")
	Expect(err).NotTo(HaveOccurred())
	_, err = auth.BootstrapDecide(ctx, domain.PairingDecision{ID: pair.ID, Code: pair.Code, Origin: pair.Origin, ETag: pair.ETag, OperationID: eventID(t), Action: "approve"})
	Expect(err).NotTo(HaveOccurred())
	poll, err := auth.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
	Expect(err).NotTo(HaveOccurred())
	session, err := auth.Authenticate(ctx, poll.Token)
	Expect(err).NotTo(HaveOccurred())
	f.session = session
	f.token = poll.Token
	return f
}

func (f *eventsLoopbackFixture) rebuildHandler(t GinkgoTInterface) {
	GinkgoHelper()
	endpoint, err := url.Parse(f.base)
	Expect(err).NotTo(HaveOccurred())
	auth := appauth.New(f.store)
	imports := importer.New(f.store, auth, f.store, staging.New())
	configuration := config.New(f.store, auth, nil)
	h, err := httpauth.New(auth, httpauth.Policy{Hosts: []string{endpoint.Host}, Origins: []string{f.base}}, productRoutes{
		httpconfig.New(configuration),
		v1.New(query.New(f.store, auth, f.store), nil, nil),
		httpimports.New(imports),
	})
	Expect(err).NotTo(HaveOccurred())
	f.mu.Lock()
	f.handler = h
	f.mu.Unlock()
}

var _ = It("TestActualCLIEventsResyncFreshStateReplayPreservesPendingIntent", Label("integration"), func() {
	t := GinkgoT()
	ctx := context.Background()
	f := newEventsLoopbackFixture(t)
	backend, err := url.Parse(f.base)
	Expect(err).NotTo(HaveOccurred())

	var writes atomic.Int64
	transport := &http.Transport{DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			writes.Add(1)
		}
		if r.Method == "PUT" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(503)
			io.WriteString(w, `{"error":{"code":"TRANSFER_INTERRUPTED","message":"controlled unsent payload","retryable":true,"details":{}}}`)
			return
		}
		request := r.Clone(r.Context())
		request.URL.Scheme, request.URL.Host = backend.Scheme, backend.Host
		request.Host, request.RequestURI = backend.Host, ""
		response, err := transport.RoundTrip(request)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		defer response.Body.Close()
		for key, values := range response.Header {
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}
		w.WriteHeader(response.StatusCode)
		_, _ = io.Copy(w, response.Body)
	}))
	defer proxy.Close()
	caller, flags := callerProfile(t, f.sel, f.session, f.token, proxy.URL)
	api, err := client.New(proxy.URL, f.sel.Profile, client.Credential{Endpoint: proxy.URL, Profile: f.sel.Profile, LibraryID: f.session.LibraryID, Token: f.token})
	Expect(err).NotTo(HaveOccurred())
	direct, err := client.New(f.base, f.sel.Profile, client.Credential{Endpoint: f.base, Profile: f.sel.Profile, LibraryID: f.session.LibraryID, Token: f.token})
	Expect(err).NotTo(HaveOccurred())

	identity, err := direct.Identity(ctx)
	Expect(err).NotTo(HaveOccurred())

	input := filepath.Join(t.TempDir(), "unsent.html")
	Expect(os.WriteFile(input, []byte("<p>actual pending caller input</p>"), 0o600)).To(Succeed())

	operation := eventID(t)
	cli(t, 5, append([]string{"import", input, "--operation-id", operation}, flags...)...)
	journalPath := filepath.Join(caller, "journals", operation+".json")
	originalJournal, err := os.ReadFile(journalPath)
	Expect(err).NotTo(HaveOccurred())

	var pending transfer.Journal
	Expect(json.Unmarshal(originalJournal, &pending) != nil || pending.Response != nil || pending.FinalBody != nil || pending.Result.UploadID == "" || pending.Result.CreateKey == "" || pending.Result.CompleteKey == "" || pending.Result.Checkpoint.Complete).To(BeFalse(), func() string {
		return "real failed transfer did not retain an unfinished composite intent"
	})

	writeCount := writes.Load()
	poll := func(cursor string) client.EventPage {
		GinkgoHelper()
		args := []string{"events"}
		if cursor != "" {
			args = append(args, "--cursor", cursor)
		}
		var result struct {
			Data client.EventPage `json:"data"`
		}
		Expect(json.Unmarshal(cli(t, 0, append(args, flags...)...), &result)).To(Succeed())
		return result.Data
	}
	initial := poll("")
	head, err := strconv.ParseInt(initial.Head, 10, 64)
	Expect(err != nil || initial.StreamEpoch == "").To(BeFalse(), func() string { return fmt.Sprint("actual polling head absent", err) })

	document := eventID(t)
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		if err := tx.CreateDocument(domain.Document{ID: document, ProjectID: identity.UnfiledProjectID, Title: "synthetic event-visible document", Lifecycle: "active", Revision: 1}); err != nil {
			return err
		}
		for _, resource := range []domain.Resource{{Kind: "fixture", ID: eventID(t), Value: []byte(`{}`)}, {Kind: "fixture", ID: eventID(t), Value: []byte(`{}`)}, {Kind: "document", ID: document, Value: []byte(`{}`)}} {
			if _, err := tx.MutateResource(resource, 0, "resource.invalidated"); err != nil {
				return err
			}
		}
		return nil
	})).To(Succeed())
	f.store.DeleteEvent(head + 1)

	gap := poll(initial.StreamEpoch + ":" + initial.Head)
	Expect(gap.Resync == nil || gap.Resync.Reason != "sequence_gap" || gap.Resync.Head != strconv.FormatInt(head+3, 10) || gap.Resync.StreamEpoch != initial.StreamEpoch || len(gap.Items) != 0).To(BeFalse(), func() string {
		return "real retained-history gap did not force explicit current-head resync"
	})

	for cursor, reason := range map[string]string{"malformed": "malformed_cursor", eventID(t) + ":0": "epoch_changed", initial.StreamEpoch + ":" + strconv.FormatInt(head+100, 10): "future_cursor"} {
		page := poll(cursor)
		Expect(page.Resync == nil || page.Resync.Reason != reason || page.Resync.ResumeCursor != gap.Resync.ResumeCursor || len(page.Items) != 0).To(BeFalse(), func() string {
			return "reconnect control fabricated replay or lost current resume head"
		})
	}
	// Capture head first, then fetch actual authorized state. A later real config
	// commit races with this recovery cycle and must be replayed after that head.
	cli(t, 0, append([]string{"projects", "list"}, flags...)...)
	cli(t, 0, append([]string{"jobs", "list"}, flags...)...)
	cli(t, 0, append([]string{"uploads", "list"}, flags...)...)
	var documents query.List[query.Document]
	_, err = api.JSON(ctx, "GET", "/api/v1/documents", "", nil, &documents)
	Expect(err).NotTo(HaveOccurred())

	visible := false
	for _, row := range documents.Items {
		visible = visible || row.ID == document
	}
	Expect(visible).To(BeTrue(), "fresh authorized document state did not contain the visible seeded row")

	var current config.View
	_, err = direct.JSON(ctx, "GET", "/api/v1/configuration", "", nil, &current)
	Expect(err).NotTo(HaveOccurred())

	var plan domain.ConfigurationPlan
	_, err = direct.JSON(ctx, "POST", "/api/v1/configuration/plans", eventID(t), config.PlanRequest{Scope: config.Scope{Kind: "library"}, ExpectedRevision: current.ConfigRevision, Changes: map[string]any{"security": map[string]any{"remember_device_default": false}}}, &plan)
	Expect(err).NotTo(HaveOccurred())
	_, err = direct.JSON(ctx, "POST", "/api/v1/configuration/plans/"+plan.ID+"/commit", eventID(t), config.CommitRequest{ExpectedRevision: plan.BaseRevision, Confirmed: true}, nil)
	Expect(err).NotTo(HaveOccurred())

	replay := poll(gap.Resync.ResumeCursor)
	Expect(replay.Resync != nil || len(replay.Items) != 1 || replay.Items[0].Type != "policy.changed" || replay.Items[0].Sequence != strconv.FormatInt(head+4, 10)).To(BeFalse(), func() string {
		return "head-before-refetch recovery lost the concurrent confirmed mutation"
	})

	// Simulated restart + handler rebuild exercises preserved stream epoch and cursor across
	// HTTP handler reload (RuntimeGeneration stays unchanged per sqlite/generation_test.go:87).
	// Real daemon process restart stream_epoch and cursor continuity without resync is verified
	// under Label("persistence") in cmd/haeryong/listener_recovery_test.go (alongside real SQLite
	// reopen stream_epoch preservation in internal/adapters/sqlite/bootstrap_test.go:89).
	f.store.SimulateRestart()
	f.rebuildHandler(t)
	restarted := poll(replay.NextCursor)
	Expect(restarted.Resync != nil || restarted.StreamEpoch != initial.StreamEpoch || restarted.NextCursor != replay.NextCursor).To(BeFalse(), func() string {
		return "ordinary restart invalidated current event epoch/cursor"
	})

	Expect(f.store.SetDocumentLifecycle(document, "trash")).To(BeTrue())
	// The deleted acknowledgement takes the implementation's conservative
	// resync path; it must expose no domain or now-private target data.
	expired := poll(initial.StreamEpoch + ":" + strconv.FormatInt(head+1, 10))
	expiredWire, _ := json.Marshal(expired)
	Expect(expired.Resync == nil || expired.Resync.Reason != "trimmed_cursor" || expired.Resync.StreamEpoch != initial.StreamEpoch || expired.Resync.ResumeCursor != replay.NextCursor || len(expired.Items) != 0 || bytes.Contains(expiredWire, []byte(document)) || bytes.Contains(expiredWire, []byte("synthetic event-visible"))).To(BeFalse(), func() string {
		return "pruned cursor did not resync safely without exposing the hidden target"
	})
	// Use the retained acknowledgement to exercise per-event visibility below.
	hidden := poll(initial.StreamEpoch + ":" + strconv.FormatInt(head+2, 10))
	encoded, _ := json.Marshal(hidden)
	foundInvalidation := false
	for _, event := range hidden.Items {
		if event.Sequence == strconv.FormatInt(head+3, 10) {
			foundInvalidation = event.Type == "library.invalidated" && event.Resource == nil
		}
	}
	Expect(hidden.Resync != nil || !foundInvalidation || bytes.Contains(encoded, []byte(document)) || bytes.Contains(encoded, []byte("synthetic event-visible"))).To(BeFalse(), func() string {
		return "replayed hidden target leaked identity or suppressed content-free invalidation"
	})

	_, err = api.JSON(ctx, "GET", "/api/v1/documents/"+document, "", nil, nil)
	Expect(client.IsNotFound(err)).To(BeTrue(), "fresh private query did not apply current lifecycle")

	status, _ := authRequest(t, f.base, "DELETE", "/api/v1/session", f.token, nil)
	Expect(status).To(Equal(204), "actual session revocation failed")

	denied := cli(t, 3, append([]string{"events", "--cursor", replay.NextCursor}, flags...)...)
	Expect(strings.Contains(string(denied), "stream_epoch") || strings.Contains(string(denied), "items")).To(BeFalse(), "revoked event polling returned private state")
	Expect(writes.Load()).To(Equal(writeCount), "event/refetch recovery issued a POST or retried a pending write")

	afterJournal, err := os.ReadFile(journalPath)
	Expect(err != nil || !bytes.Equal(originalJournal, afterJournal)).To(BeFalse(), "resync/replay/auth failure acknowledged or changed unsent caller intent")
})

var _ = It("TestActualCLIAndSSEInteriorEventGapRequiresResyncBeforeDomainDelivery", Label("integration"), func() {
	t := GinkgoT()
	ctx := context.Background()
	f := newEventsLoopbackFixture(t)
	_, flags := callerProfile(t, f.sel, f.session, f.token, f.base)
	api, err := client.New(f.base, f.sel.Profile, client.Credential{Endpoint: f.base, Profile: f.sel.Profile, LibraryID: f.session.LibraryID, Token: f.token})
	Expect(err).NotTo(HaveOccurred())

	initial, err := api.PollEvents(ctx, "")
	Expect(err).NotTo(HaveOccurred())

	head, err := strconv.ParseInt(initial.Head, 10, 64)
	Expect(err).NotTo(HaveOccurred())

	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		for i := 0; i < 3; i++ {
			if _, err := tx.MutateResource(domain.Resource{Kind: "fixture", ID: eventID(t), Value: []byte(`{}`)}, 0, "resource.invalidated"); err != nil {
				return err
			}
		}
		return nil
	})).To(Succeed())
	f.store.DeleteEvent(head + 2)

	cursor := initial.StreamEpoch + ":" + initial.Head
	resume := initial.StreamEpoch + ":" + strconv.FormatInt(head+3, 10)
	func() {
		By("poll")
		var result struct {
			Data client.EventPage `json:"data"`
		}
		Expect(json.Unmarshal(cli(t, 0, append([]string{"events", "--cursor", cursor}, flags...)...), &result)).To(Succeed())

		page := result.Data
		Expect(page.Resync == nil || page.Resync.Reason != "sequence_gap" || page.Resync.ResumeCursor != resume || page.NextCursor != resume || len(page.Items) != 0).To(BeFalse(), func() string {
			return "interior gap was skipped or domain notifications preceded current-head resync"
		})
	}()
	func() {
		By("SSE")
		sseCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		request, err := http.NewRequestWithContext(sseCtx, "GET", f.base+"/api/v1/events", nil)
		Expect(err).NotTo(HaveOccurred())

		request.Header.Set("Authorization", "Bearer "+f.token)
		request.Header.Set("Last-Event-ID", cursor)
		response, err := http.DefaultClient.Do(request)
		Expect(err).NotTo(HaveOccurred())

		defer response.Body.Close()
		Expect(response.StatusCode).To(Equal(200), "actual authenticated SSE unavailable")

		scanner := bufio.NewScanner(response.Body)
		kind, eventCursor := "", ""
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "event: ") {
				kind = strings.TrimPrefix(line, "event: ")
			}
			if strings.HasPrefix(line, "id: ") {
				eventCursor = strings.TrimPrefix(line, "id: ")
			}
			if strings.HasPrefix(line, "data: ") {
				var control client.EventResync
				Expect(json.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &control)).To(Succeed())
				Expect(kind != "resync.required" || control.Reason != "sequence_gap" || control.ResumeCursor != resume || eventCursor != resume).To(BeFalse(), func() string {
					return "SSE skipped an interior gap or emitted a domain notification before resync"
				})
				return
			}
		}
		Fail(fmt.Sprint("actual SSE did not return bounded gap control", scanner.Err()))
	}()
})
