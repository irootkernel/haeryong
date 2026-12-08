package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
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
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

func eventID(t GinkgoTInterface) string {
	GinkgoHelper()
	id, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	return id
}

type eventsLoopbackFixture struct {
	w       *memWorld
	store   *storagetest.MemoryStore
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
	w := newMemWorld()
	store := storagetest.New()
	sel := w.Selection()
	f := &eventsLoopbackFixture{w: w, store: store, sel: sel, base: w.NextOrigin()}
	f.rebuildHandler(t)
	w.BindHandler(f.base, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		f.mu.RLock()
		h := f.handler
		f.mu.RUnlock()
		h.ServeHTTP(rw, r)
	}))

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
	proxyRT := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			writes.Add(1)
		}
		if r.Method == "PUT" {
			return &http.Response{
				StatusCode: 503,
				Status:     "503 Service Unavailable",
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"error":{"code":"TRANSFER_INTERRUPTED","message":"controlled unsent payload","retryable":true,"details":{}}}`)),
				Request:    r,
			}, nil
		}
		clone := r.Clone(r.Context())
		clone.URL.Scheme, clone.URL.Host = backend.Scheme, backend.Host
		clone.Host = backend.Host
		f.mu.RLock()
		h := f.handler
		f.mu.RUnlock()
		return memnet.HandlerRoundTripper(h).RoundTrip(clone)
	})
	proxyURL := f.w.RegisterTransport(proxyRT)
	caller, flags := f.w.CallerProfile(f.sel, f.session, f.token, proxyURL)
	api, err := f.w.NewClient(proxyURL, f.sel.Profile, client.Credential{Endpoint: proxyURL, Profile: f.sel.Profile, LibraryID: f.session.LibraryID, Token: f.token})
	Expect(err).NotTo(HaveOccurred())
	direct, err := f.w.NewClient(f.base, f.sel.Profile, client.Credential{Endpoint: f.base, Profile: f.sel.Profile, LibraryID: f.session.LibraryID, Token: f.token})
	Expect(err).NotTo(HaveOccurred())

	identity, err := direct.Identity(ctx)
	Expect(err).NotTo(HaveOccurred())

	input := path.Join(f.w.MemDir(), "unsent.html")
	Expect(f.w.fs.WriteFile(input, []byte("<p>actual pending caller input</p>"), 0o600)).To(Succeed())

	operation := eventID(t)
	wCLI(f.w, 5, append([]string{"import", input, "--operation-id", operation}, flags...)...)
	pending := f.w.ReadJournal(caller, operation)
	originalJournal, err := json.Marshal(pending)
	Expect(err).NotTo(HaveOccurred())
	Expect(pending.Response).To(BeNil())
	Expect(pending.FinalBody).To(BeNil())
	Expect(pending.Result.UploadID).NotTo(BeEmpty())
	Expect(pending.Result.CreateKey).NotTo(BeEmpty())
	Expect(pending.Result.CompleteKey).NotTo(BeEmpty())
	Expect(pending.Result.Checkpoint.Complete).To(BeFalse())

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
		Expect(json.Unmarshal(wCLI(f.w, 0, append(args, flags...)...), &result)).To(Succeed())
		return result.Data
	}
	initial := poll("")
	head, err := strconv.ParseInt(initial.Head, 10, 64)
	Expect(err).NotTo(HaveOccurred())
	Expect(initial.StreamEpoch).NotTo(BeEmpty())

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
	Expect(gap.Resync).NotTo(BeNil())
	Expect(gap.Resync.Reason).To(Equal("sequence_gap"))
	Expect(gap.Resync.Head).To(Equal(strconv.FormatInt(head+3, 10)))
	Expect(gap.Resync.StreamEpoch).To(Equal(initial.StreamEpoch))
	Expect(gap.Items).To(BeEmpty())

	for cursor, reason := range map[string]string{"malformed": "malformed_cursor", eventID(t) + ":0": "epoch_changed", initial.StreamEpoch + ":" + strconv.FormatInt(head+100, 10): "future_cursor"} {
		page := poll(cursor)
		Expect(page.Resync).NotTo(BeNil())
		Expect(page.Resync.Reason).To(Equal(reason))
		Expect(page.Resync.ResumeCursor).To(Equal(gap.Resync.ResumeCursor))
		Expect(page.Items).To(BeEmpty())
	}

	wCLI(f.w, 0, append([]string{"projects", "list"}, flags...)...)
	wCLI(f.w, 0, append([]string{"jobs", "list"}, flags...)...)
	wCLI(f.w, 0, append([]string{"uploads", "list"}, flags...)...)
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
	Expect(replay.Resync).To(BeNil())
	Expect(replay.Items).To(HaveLen(1))
	Expect(replay.Items[0].Type).To(Equal("policy.changed"))
	Expect(replay.Items[0].Sequence).To(Equal(strconv.FormatInt(head+4, 10)))

	f.store.SimulateRestart()
	f.rebuildHandler(t)
	restarted := poll(replay.NextCursor)
	Expect(restarted.Resync).To(BeNil())
	Expect(restarted.StreamEpoch).To(Equal(initial.StreamEpoch))
	Expect(restarted.NextCursor).To(Equal(replay.NextCursor))

	Expect(f.store.SetDocumentLifecycle(document, "trash")).To(BeTrue())
	expired := poll(initial.StreamEpoch + ":" + strconv.FormatInt(head+1, 10))
	expiredWire, _ := json.Marshal(expired)
	Expect(expired.Resync).NotTo(BeNil())
	Expect(expired.Resync.Reason).To(Equal("trimmed_cursor"))
	Expect(expired.Resync.StreamEpoch).To(Equal(initial.StreamEpoch))
	Expect(expired.Resync.ResumeCursor).To(Equal(replay.NextCursor))
	Expect(expired.Items).To(BeEmpty())
	Expect(bytes.Contains(expiredWire, []byte(document))).To(BeFalse())
	Expect(bytes.Contains(expiredWire, []byte("synthetic event-visible"))).To(BeFalse())

	hidden := poll(initial.StreamEpoch + ":" + strconv.FormatInt(head+2, 10))
	encoded, _ := json.Marshal(hidden)
	foundInvalidation := false
	for _, event := range hidden.Items {
		if event.Sequence == strconv.FormatInt(head+3, 10) {
			foundInvalidation = event.Type == "library.invalidated" && event.Resource == nil
		}
	}
	Expect(hidden.Resync).To(BeNil())
	Expect(foundInvalidation).To(BeTrue())
	Expect(bytes.Contains(encoded, []byte(document))).To(BeFalse())
	Expect(bytes.Contains(encoded, []byte("synthetic event-visible"))).To(BeFalse())

	_, err = api.JSON(ctx, "GET", "/api/v1/documents/"+document, "", nil, nil)
	Expect(client.IsNotFound(err)).To(BeTrue(), "fresh private query did not apply current lifecycle")

	delReq, err := http.NewRequest("DELETE", f.base+"/api/v1/session", nil)
	Expect(err).NotTo(HaveOccurred())
	delReq.Header.Set("Authorization", "Bearer "+f.token)
	delResp, err := f.w.HTTPClient(f.base).Do(delReq)
	Expect(err).NotTo(HaveOccurred())
	_ = delResp.Body.Close()
	Expect(delResp.StatusCode).To(Equal(204), "actual session revocation failed")

	denied := wCLI(f.w, 3, append([]string{"events", "--cursor", replay.NextCursor}, flags...)...)
	Expect(strings.Contains(string(denied), "stream_epoch") || strings.Contains(string(denied), "items")).To(BeFalse(), "revoked event polling returned private state")
	Expect(writes.Load()).To(Equal(writeCount), "event/refetch recovery issued a POST or retried a pending write")

	afterJournal, err := json.Marshal(f.w.ReadJournal(caller, operation))
	Expect(err).NotTo(HaveOccurred())
	Expect(afterJournal).To(Equal(originalJournal))
})

var _ = It("TestActualCLIAndSSEInteriorEventGapRequiresResyncBeforeDomainDelivery", Label("integration"), func() {
	t := GinkgoT()
	ctx := context.Background()
	f := newEventsLoopbackFixture(t)
	_, flags := f.w.CallerProfile(f.sel, f.session, f.token, f.base)
	api, err := f.w.NewClient(f.base, f.sel.Profile, client.Credential{Endpoint: f.base, Profile: f.sel.Profile, LibraryID: f.session.LibraryID, Token: f.token})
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
		Expect(json.Unmarshal(wCLI(f.w, 0, append([]string{"events", "--cursor", cursor}, flags...)...), &result)).To(Succeed())
		page := result.Data
		Expect(page.Resync).NotTo(BeNil())
		Expect(page.Resync.Reason).To(Equal("sequence_gap"))
		Expect(page.Resync.ResumeCursor).To(Equal(resume))
		Expect(page.NextCursor).To(Equal(resume))
		Expect(page.Items).To(BeEmpty())
	}()
	func() {
		By("SSE")
		sseCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		request, err := http.NewRequestWithContext(sseCtx, "GET", f.base+"/api/v1/events", nil)
		Expect(err).NotTo(HaveOccurred())
		request.Header.Set("Authorization", "Bearer "+f.token)
		request.Header.Set("Last-Event-ID", cursor)
		response, err := f.w.HTTPClient(f.base).Do(request)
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
				Expect(kind).To(Equal("resync.required"))
				Expect(control.Reason).To(Equal("sequence_gap"))
				Expect(control.ResumeCursor).To(Equal(resume))
				Expect(eventCursor).To(Equal(resume))
				return
			}
		}
		Fail(fmt.Sprint("actual SSE did not return bounded gap control", scanner.Err()))
	}()
})
