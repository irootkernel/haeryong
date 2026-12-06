package http_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/foundation"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	"haeryong.local/haeryong/internal/adapters/sqlite"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/service"
	storage "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	_ "modernc.org/sqlite"
)

type authHTTPDBFixture struct {
	store  *foundation.Store
	core   *appauth.Service
	server *httptest.Server
	dbPath string
}

func newAuthHTTPDBFixture(t GinkgoTInterface) (*authHTTPDBFixture, string) {
	GinkgoHelper()
	store, dbPath := newAuthDBFixture(t)
	core := appauth.New(store)
	server := httptest.NewUnstartedServer(nil)
	origin := "http://" + server.Listener.Addr().String()
	handler, err := httpauth.New(core, httpauth.Policy{Hosts: []string{server.Listener.Addr().String()}, Origins: []string{origin}}, http.NotFoundHandler())
	Expect(err).NotTo(HaveOccurred())
	server.Config.Handler = handler
	server.Start()
	DeferCleanup(server.Close)

	p, err := core.CreatePairing(context.Background(), origin, "owner", "client")
	Expect(err).NotTo(HaveOccurred())
	_, err = core.BootstrapDecide(context.Background(), domain.PairingDecision{ID: p.ID, Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: newID(t), Action: "approve"})
	Expect(err).NotTo(HaveOccurred())
	poll, err := core.Poll(context.Background(), p.ID, p.PollingSecret, p.Origin)
	Expect(err).NotTo(HaveOccurred())
	return &authHTTPDBFixture{store: store, core: core, server: server, dbPath: dbPath}, poll.Token
}

func (f *authHTTPDBFixture) request(t GinkgoTInterface, method, path, token string, body any, headers map[string]string) (int, http.Header, []byte) {
	GinkgoHelper()
	var payload io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		Expect(err).NotTo(HaveOccurred())
		payload = bytes.NewReader(data)
	}
	r, err := http.NewRequest(method, f.server.URL+path, payload)
	Expect(err).NotTo(HaveOccurred())
	r.Header.Set("Origin", f.server.URL)
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(r)
	Expect(err).NotTo(HaveOccurred())
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())
	return resp.StatusCode, resp.Header, data
}

var _ = It("PA80 actual HTTP cancel after Store reopen commits normalization and cancellation once with receipt replay", Label("persistence"), func() {
	for _, dispatched := range []bool{false, true} {
		t := GinkgoT()
		f, token := newAuthHTTPDBFixture(t)
		job, attempt := newID(t), newID(t)
		Expect(f.store.Write(context.Background(), func(tx storage.WriteTx) error {
			lib, e := tx.Library()
			if e != nil {
				return e
			}
			owner, e := tx.AuthState()
			if e != nil {
				return e
			}
			target, _ := json.Marshal(map[string]string{"project_id": lib.UnfiledProjectID})
			scope, _ := json.Marshal(domain.ProviderScope{PrincipalID: owner.OwnerID, AuthEpoch: owner.AuthEpoch, Target: target, RequestSHA: strings.Repeat("a", 64)})
			if e = tx.CreateJob(domain.Job{ID: job, Kind: "question", Scope: scope}); e != nil {
				return e
			}
			j, e := tx.ClaimJob(job)
			if e != nil {
				return e
			}
			a := domain.ProviderAttempt{ID: attempt, JobID: job, Generation: j.AttemptGeneration, State: "prepared", Runtime: lib.RuntimeGeneration, RequestSHA: strings.Repeat("a", 64)}
			if e = tx.PrepareProviderAttempt(a, nil); e != nil {
				return e
			}
			if dispatched {
				return tx.DispatchProviderAttempt(attempt)
			}
			return nil
		})).To(Succeed())
		profile, e := service.Load(service.Selection{Profile: "http", DataDir: filepath.Dir(filepath.Dir(f.dbPath))})
		Expect(e).NotTo(HaveOccurred())
		Expect(f.store.Close()).To(Succeed())
		_, closeDB, e := f.store.Prepare(context.Background(), profile)
		Expect(e).NotTo(HaveOccurred())
		defer closeDB()
		before, e := f.store.Job(context.Background(), job)
		Expect(e).NotTo(HaveOccurred())
		Expect(before.State).To(Equal("interrupted"))
		operation := newID(t)
		headers := map[string]string{"Idempotency-Key": operation}
		path := "/api/v1/jobs/" + job
		status, _, body := f.request(t, "POST", path+"/cancel", token, map[string]any{}, headers)
		Expect(status).To(Equal(200))
		first := decodeEnvelope[map[string]any](t, body)
		status, _, body = f.request(t, "POST", path+"/cancel", token, map[string]any{}, headers)
		Expect(status).To(Equal(200))
		Expect(decodeEnvelope[map[string]any](t, body)).To(Equal(first))
		current, e := f.store.Job(context.Background(), job)
		Expect(e).NotTo(HaveOccurred())
		Expect(current.AttemptGeneration).To(Equal(before.AttemptGeneration + 1))
		Expect(current.CancelRequested).To(BeTrue())
		if dispatched {
			Expect(current.State).To(Equal("paused"))
			Expect(current.Error).To(Equal("outcome_unknown"))
		} else {
			Expect(current.State).To(Equal("cancelled"))
		}
		health, e := f.store.Health(context.Background())
		Expect(e).NotTo(HaveOccurred())
		events, e := f.store.Events(context.Background(), health.Library.StreamEpoch, 0, 1000)
		Expect(e).NotTo(HaveOccurred())
		updates := []domain.Event{}
		for _, event := range events {
			if event.ResourceID == job && event.Revision > before.Revision {
				updates = append(updates, event)
			}
		}
		wantEvents := 2
		if !dispatched {
			wantEvents = 3
		}
		Expect(updates).To(HaveLen(wantEvents))
		Expect(updates[0].Revision).To(Equal(before.Revision + 1))
		Expect(updates[len(updates)-1].Revision).To(Equal(current.Revision))
		Expect(updates[0].Sequence).To(BeNumerically("<", updates[1].Sequence))
		for _, event := range updates {
			Expect(event.Body).To(BeEmpty())
		}
		status, _, _ = f.request(t, "POST", path+"/cancel", "", map[string]any{}, headers)
		Expect(status).To(Equal(401))
	}
})

var _ = It("PA81 HTTP orphan-only deduplicated saved results return permanent409 without retry advice and preserve refusal precedence", Label("persistence"), func() {
	t := GinkgoT()
	f, token := newAuthHTTPDBFixture(t)
	job, attempt := newID(t), newID(t)
	var fact []byte
	Expect(f.store.Write(context.Background(), func(tx storage.WriteTx) error {
		lib, e := tx.Library()
		if e != nil {
			return e
		}
		owner, e := tx.AuthState()
		if e != nil {
			return e
		}
		target, _ := json.Marshal(map[string]string{"project_id": lib.UnfiledProjectID})
		sha := strings.Repeat("e", 64)
		scope, _ := json.Marshal(domain.ProviderScope{PrincipalID: owner.OwnerID, AuthEpoch: owner.AuthEpoch, Target: target, RequestSHA: sha})
		if e = tx.CreateJob(domain.Job{ID: job, Kind: "question", Scope: scope}); e != nil {
			return e
		}
		o := domain.Object{Hash: strings.Repeat("c", 64), Size: 1, State: "ready"}
		if e = tx.PutDurableObject(o); e != nil {
			return e
		}
		if e = tx.AcquirePin(domain.Pin{ID: "http-dedup", Kind: "selected_snapshot", OwnerID: "independent", Hash: o.Hash}); e != nil {
			return e
		}
		fact, _ = json.Marshal(map[string]any{"attempt_id": attempt, "job_id": job, "principal_id": owner.OwnerID, "target": json.RawMessage(target), "request_sha256": sha, "state": "result_saved", "result_hash": o.Hash})
		return tx.PauseProviderJob(job, "restored_saved_result")
	})).To(Succeed())
	Expect(sqlite.RetainProviderOrphans(context.Background(), f.dbPath, bytes.NewReader(fact), func(domain.Object) (bool, error) { return true, nil })).To(Succeed())
	path := "/api/v1/jobs/" + job
	status, h, b := f.request(t, "GET", path, token, nil, nil)
	Expect(status).To(Equal(200))
	before := decodeEnvelope[map[string]any](t, b)
	body := map[string]any{"decision": "continue", "expected_attempt_generation": before["attempt_generation"]}
	headers := map[string]string{"If-Match": h.Get("ETag"), "Idempotency-Key": newID(t)}
	status, _, _ = f.request(t, "POST", path+"/resume", "", body, headers)
	Expect(status).To(Equal(401))
	headers["If-Match"] = `"stale"`
	status, _, _ = f.request(t, "POST", path+"/resume", token, body, headers)
	Expect(status).To(Equal(412))
	headers["If-Match"] = h.Get("ETag")
	status, h, b = f.request(t, "POST", path+"/resume", token, body, headers)
	Expect(status).To(Equal(409))
	Expect(string(b)).To(ContainSubstring("INVALID_TRANSITION"))
	Expect(string(b)).To(ContainSubstring(`"retryable":false`))
	Expect(h.Get("Retry-After")).To(BeEmpty())
	after, e := f.store.Job(context.Background(), job)
	Expect(e).NotTo(HaveOccurred())
	Expect(after.State).To(Equal("paused"))
	Expect(after.Result).To(BeEmpty())
})

var _ = It("PA31 real sqlite RetainProviderOrphans populates scoped unknown accounting for a terminal local job without leaking native identifiers over HTTP", Label("persistence"), func() {
	t := GinkgoT()
	f, token := newAuthHTTPDBFixture(t)
	job := newID(t)
	Expect(f.store.Write(context.Background(), func(tx storage.WriteTx) error {
		owner, e := tx.AuthState()
		if e != nil {
			return e
		}
		lib, e := tx.Library()
		if e != nil {
			return e
		}
		target, _ := json.Marshal(map[string]string{"project_id": lib.UnfiledProjectID})
		scope, _ := json.Marshal(domain.ProviderScope{PrincipalID: owner.OwnerID, AuthEpoch: owner.AuthEpoch, Target: target})
		if e = tx.CreateJob(domain.Job{ID: job, Kind: "question", Scope: scope}); e != nil {
			return e
		}
		j, e := tx.ClaimJob(job)
		if e != nil {
			return e
		}
		return tx.FinishJob(job, j.AttemptGeneration, "", nil)
	})).To(Succeed())
	raw, _ := json.Marshal(map[string]any{
		"attempt_id":          "retained-old-attempt",
		"job_id":              job,
		"request_sha256":      strings.Repeat("a", 64),
		"state":               "outcome_unknown",
		"attempt_generation":  1,
		"provider_request_id": "private-turn",
		"provider_session_id": "private-thread",
	})
	Expect(sqlite.RetainProviderOrphans(context.Background(), f.dbPath, bytes.NewReader(raw), nil)).To(Succeed())

	// Confirm the native identifiers are actually persisted in provider_orphans before checking redaction on the HTTP wire.
	db, e := sql.Open("sqlite", f.dbPath)
	Expect(e).NotTo(HaveOccurred())
	defer db.Close()
	var persisted string
	Expect(db.QueryRow(`SELECT CAST(value AS TEXT) FROM provider_orphans WHERE attempt_id='retained-old-attempt'`).Scan(&persisted)).To(Succeed())
	Expect(persisted).To(ContainSubstring("private-turn"))
	Expect(persisted).To(ContainSubstring("private-thread"))

	status, _, b := f.request(t, "GET", "/api/v1/jobs/"+job, token, nil, nil)
	Expect(status).To(Equal(200))
	var response struct {
		Data domain.Job `json:"data"`
	}
	Expect(json.Unmarshal(b, &response)).To(Succeed())
	Expect(response.Data.State).To(Equal("completed"))
	Expect(response.Data.ProviderAttempts).NotTo(BeNil())
	Expect(response.Data.ProviderAttempts.Count).To(Equal(1))
	Expect(response.Data.ProviderAttempts.Unknown).To(Equal(1))
	Expect(response.Data.ProviderAttempts.UnknownReason).To(Equal("outcome_unknown"))
	Expect(string(b)).NotTo(ContainSubstring("private-turn"))
	Expect(string(b)).NotTo(ContainSubstring("private-thread"))
})
