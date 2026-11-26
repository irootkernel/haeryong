package configuration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/foundation"
	httpconfig "haeryong.local/haeryong/internal/adapters/http/configuration"
	appauth "haeryong.local/haeryong/internal/application/auth"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// ownerProfile prepares a real profile with one remembered owner session.
func ownerProfile(t GinkgoTInterface) (*foundation.Store, *appauth.Service, string) {
	GinkgoHelper()
	selection := service.Selection{Profile: "test", DataDir: t.TempDir() + "/library"}
	_, e := service.Initialize(selection)
	Expect(e).NotTo(HaveOccurred())
	w, e := service.OpenWriter(selection)
	Expect(e).NotTo(HaveOccurred())
	DeferCleanup(func() { w.Close() })
	store := foundation.New(nil)
	state, closeStore, e := store.Prepare(context.Background(), w.Profile)
	Expect(e).NotTo(HaveOccurred())
	Expect(state.Ready).To(BeTrue())
	DeferCleanup(func() { _ = closeStore() })
	Expect(w.MarkStorageReady(nil)).To(Succeed())
	auth := appauth.New(store)
	auth.Now = func() time.Time { return time.Now() }
	pairing, e := auth.CreatePairing(context.Background(), "http://127.0.0.1:9270", "owner", "client")
	Expect(e).NotTo(HaveOccurred())
	op, _ := service.NewID()
	_, e = auth.BootstrapDecide(context.Background(), domain.PairingDecision{ID: pairing.ID, Action: "approve", Code: pairing.Code, Origin: pairing.Origin, ETag: pairing.ETag, OperationID: op})
	Expect(e).NotTo(HaveOccurred())
	redeemed, e := auth.Poll(context.Background(), pairing.ID, pairing.PollingSecret, pairing.Origin)
	Expect(e).NotTo(HaveOccurred())
	return store, auth, redeemed.Token
}

// summaryFailingStore fails the recorded-observation summary read with an
// ordinary storage error.
type summaryFailingStore struct{ *foundation.Store }

func (summaryFailingStore) SourceObservationSummaries(context.Context) ([]domain.SourceStatus, error) {
	return nil, errors.New("database disk image is malformed")
}

// schedulerGuardStore counts Store.Write calls and intercepts tx.SchedulerStatus
// queries to prove disabled scheduler paths touch SQLite zero times.
type schedulerGuardTx struct {
	app.WriteTx
	store *schedulerGuardStore
}

func (tx schedulerGuardTx) SchedulerStatus() (domain.SchedulerStatus, error) {
	tx.store.schedulerQueries++
	if tx.store.failScheduler {
		return domain.SchedulerStatus{}, errors.New("scheduler query must not run when disabled")
	}
	return tx.WriteTx.SchedulerStatus()
}

type schedulerGuardStore struct {
	*foundation.Store
	writes           int
	schedulerQueries int
	failScheduler    bool
}

func (s *schedulerGuardStore) Write(ctx context.Context, fn func(app.WriteTx) error) error {
	s.writes++
	return s.Store.Write(ctx, func(tx app.WriteTx) error {
		return fn(schedulerGuardTx{WriteTx: tx, store: s})
	})
}

var _ = Describe("status source section", Label("persistence"), func() {
	t := GinkgoT()

	// W3b L8: a storage error deriving the source section fails /status with
	// 503 instead of reading as never observed.
	It("fails the status request on a source-summary storage error", func() {
		store, auth, token := ownerProfile(t)
		status := func(s app.Store) *httptest.ResponseRecorder {
			handler := httpconfig.New(appconfig.New(s, auth, nil))
			r := httptest.NewRequest("GET", "/api/v1/status", nil)
			r.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			return w
		}
		healthy := status(store)
		Expect(healthy.Code).To(Equal(200), healthy.Body.String())
		Expect(healthy.Body.String()).To(ContainSubstring(`"reason":"not_observed"`), "no source configured is honest unavailability")
		failed := status(summaryFailingStore{store})
		Expect(failed.Code).To(Equal(503), failed.Body.String())
		Expect(failed.Body.String()).To(ContainSubstring("SERVICE_RECOVERING"))
		Expect(failed.Body.String()).NotTo(ContainSubstring("not_observed"), "a storage failure never reads as never observed")
	})
})

var _ = It("T5QSTATUS01 status reports honest AI-disabled, fail-closed, and enabled provider and scheduler states", Label("persistence"), func() {
	ctx := context.Background()
	store, auth, token := ownerProfile(GinkgoT())
	guarded := &schedulerGuardStore{Store: store, failScheduler: true}
	core := appconfig.New(guarded, auth, nil)
	statusData := func() (map[string]any, map[string]any) {
		r := httptest.NewRequest("GET", "/api/v1/status", nil)
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		httpconfig.New(core).ServeHTTP(w, r)
		Expect(w.Code).To(Equal(200), w.Body.String())
		var response struct {
			Data struct {
				Provider  map[string]any `json:"provider"`
				Scheduler map[string]any `json:"scheduler"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(w.Body.Bytes(), &response)).To(Succeed())
		return response.Data.Provider, response.Data.Scheduler
	}

	// Default zero-value core: AI disabled and scheduler unavailable with 0 SQLite scheduler queries.
	writesBefore := guarded.writes
	directOff, err := core.SchedulerStatus(ctx)
	Expect(err).NotTo(HaveOccurred())
	Expect(directOff.Available).To(BeFalse())
	Expect(directOff.Reason).NotTo(BeNil())
	Expect(*directOff.Reason).To(Equal("ai_disabled"))
	Expect(guarded.writes).To(Equal(writesBefore))
	Expect(guarded.schedulerQueries).To(Equal(0))

	provider, scheduler := statusData()
	Expect(provider).To(Equal(map[string]any{
		"enabled":              false,
		"available":            false,
		"reason":               "ai_disabled",
		"generation_available": false,
		"question_available":   false,
	}))
	Expect(scheduler).To(Equal(map[string]any{
		"available":         false,
		"paused":            false,
		"reason":            "ai_disabled",
		"last_checked_at":   nil,
		"next_due_at":       nil,
		"schedules":         []any{},
		"recent_coalesced":  []any{},
		"unchecked_windows": []any{},
	}))
	Expect(guarded.schedulerQueries).To(Equal(0))

	// Fail-closed precedence: AIEnabled=false overrides transport/generation/questions/scheduler flags
	// and never queries SQLite for scheduler status.
	core.ProviderTransportAvailable = true
	core.GenerationAvailable = true
	core.QuestionsAvailable = true
	core.SchedulerAvailable = true
	writesBefore = guarded.writes
	directMisconfigured, err := core.SchedulerStatus(ctx)
	Expect(err).NotTo(HaveOccurred())
	Expect(directMisconfigured.Available).To(BeFalse())
	Expect(*directMisconfigured.Reason).To(Equal("ai_disabled"))
	Expect(guarded.writes).To(Equal(writesBefore))
	Expect(guarded.schedulerQueries).To(Equal(0))

	provider, scheduler = statusData()
	Expect(provider).To(Equal(map[string]any{
		"enabled":              false,
		"available":            false,
		"reason":               "ai_disabled",
		"generation_available": false,
		"question_available":   false,
	}))
	Expect(scheduler).To(Equal(map[string]any{
		"available":         false,
		"paused":            false,
		"reason":            "ai_disabled",
		"last_checked_at":   nil,
		"next_due_at":       nil,
		"schedules":         []any{},
		"recent_coalesced":  []any{},
		"unchecked_windows": []any{},
	}))
	Expect(guarded.schedulerQueries).To(Equal(0))

	// AI enabled without transport/scheduler reports honest feature_not_ready (not ai_disabled)
	// and suppresses generation/question flags without querying SQLite for scheduler status.
	core.AIEnabled = true
	core.ProviderTransportAvailable = false
	core.GenerationAvailable = true
	core.QuestionsAvailable = true
	core.SchedulerAvailable = false
	writesBefore = guarded.writes
	directNotReady, err := core.SchedulerStatus(ctx)
	Expect(err).NotTo(HaveOccurred())
	Expect(directNotReady.Available).To(BeFalse())
	Expect(*directNotReady.Reason).To(Equal("feature_not_ready"))
	Expect(guarded.writes).To(Equal(writesBefore))
	Expect(guarded.schedulerQueries).To(Equal(0))

	provider, scheduler = statusData()
	Expect(provider).To(Equal(map[string]any{
		"enabled":              true,
		"available":            false,
		"reason":               "feature_not_ready",
		"generation_available": false,
		"question_available":   false,
	}))
	Expect(scheduler).To(Equal(map[string]any{
		"available":         false,
		"paused":            false,
		"reason":            "feature_not_ready",
		"last_checked_at":   nil,
		"next_due_at":       nil,
		"schedules":         []any{},
		"recent_coalesced":  []any{},
		"unchecked_windows": []any{},
	}))
	Expect(guarded.schedulerQueries).To(Equal(0))

	// AI enabled with transport reports status_not_observed without probing.
	core.ProviderTransportAvailable = true
	core.GenerationAvailable = false
	core.QuestionsAvailable = false
	provider, _ = statusData()
	Expect(provider["enabled"]).To(BeTrue())
	Expect(provider["transport_available"]).To(BeTrue())
	Expect(provider["available"]).To(BeNil())
	Expect(provider["reason"]).To(Equal("status_not_observed"))
	Expect(provider["status_url"]).To(Equal("/api/v1/providers"))
	Expect(provider["question_available"]).To(BeFalse())
	Expect(provider["generation_available"]).To(BeFalse())
	Expect(guarded.schedulerQueries).To(Equal(0))

	core.QuestionsAvailable = true
	provider, _ = statusData()
	Expect(provider["enabled"]).To(BeTrue())
	Expect(provider["question_available"]).To(BeTrue())
	Expect(provider["generation_available"]).To(BeFalse())
	Expect(provider["available"]).To(BeNil())
	Expect(provider["reason"]).To(Equal("status_not_observed"))
	Expect(provider["status_url"]).To(Equal("/api/v1/providers"))
	Expect(guarded.schedulerQueries).To(Equal(0))

	// Enabling SchedulerAvailable with AIEnabled=true delegates to the persisted SQLite scheduler query.
	guarded.failScheduler = false
	core.SchedulerAvailable = true
	_, scheduler = statusData()
	Expect(scheduler["available"]).To(BeTrue())
	Expect(scheduler["reason"]).To(BeNil())
	Expect(guarded.schedulerQueries).To(Equal(1))
})

var _ = It("T1S1AICTRL01 configuration plan commit restart replay legacy and HTTP ai toggle", Label("persistence"), func() {
	ctx := context.Background()
	store, auth, token := ownerProfile(GinkgoT())
	core := appconfig.New(store, auth, nil)
	restarts := 0
	core.Restart = func() { restarts++ }
	handler := httpconfig.New(core)

	postJSON := func(path, idempotencyKey string, body any) (int, map[string]any) {
		GinkgoHelper()
		raw, err := json.Marshal(body)
		Expect(err).NotTo(HaveOccurred())
		r := httptest.NewRequest("POST", path, bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer "+token)
		if idempotencyKey != "" {
			r.Header.Set("Idempotency-Key", idempotencyKey)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		var payload map[string]any
		Expect(json.Unmarshal(w.Body.Bytes(), &payload)).To(Succeed(), w.Body.String())
		return w.Code, payload
	}

	// Invalid ai payloads over HTTP return 400 INVALID_REQUEST with exact field pointer and no side effects.
	for _, tc := range []struct {
		changes map[string]any
		field   string
	}{
		{changes: map[string]any{"ai": map[string]any{"enabled": "yes"}}, field: "/ai/enabled"},
		{changes: map[string]any{"ai": nil}, field: "/ai"},
		{changes: map[string]any{"ai": map[string]any{"enabled": true, "provider": "codex"}}, field: "/ai/provider"},
	} {
		code, payload := postJSON("/api/v1/configuration/plans", "", map[string]any{
			"scope":                    map[string]any{"kind": "library"},
			"expected_config_revision": 1,
			"changes":                  tc.changes,
		})
		Expect(code).To(Equal(400))
		errObj := payload["error"].(map[string]any)
		Expect(errObj["code"]).To(Equal("INVALID_REQUEST"))
		Expect(errObj["details"].(map[string]any)["field"]).To(Equal(tc.field))
	}
	Expect(restarts).To(Equal(0))

	// Misconfigured runtime (AIEnabled=false, SchedulerAvailable=true) planning ai.enabled=false
	// still fails closed to scheduler_available=false, reason=ai_disabled.
	core.AIEnabled = false
	core.SchedulerAvailable = true
	code, stayOffResp := postJSON("/api/v1/configuration/plans", "", map[string]any{
		"scope":                    map[string]any{"kind": "library"},
		"expected_config_revision": 1,
		"changes":                  map[string]any{"ai": map[string]any{"enabled": false}},
	})
	Expect(code).To(Equal(200))
	stayOffImpact := stayOffResp["data"].(map[string]any)["impact"].(map[string]any)
	Expect(stayOffImpact["controlled_restart_required"]).To(Equal(false))
	Expect(stayOffImpact["ai"]).To(Equal(map[string]any{"enabled": false, "changed": false}))
	Expect(stayOffImpact["maintenance_schedule"]).To(Equal(map[string]any{
		"effective_timing":    "preserves_existing_basis",
		"scheduler_available": false,
		"reason":              "ai_disabled",
	}))

	// HTTP Plan + Commit toggling ai.enabled false -> true from AI-OFF runtime projects honest
	// post-restart scheduler availability (scheduler_available=true, reason=nil) and triggers Restart once.
	core.AIEnabled = false
	core.SchedulerAvailable = false
	planKey, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	code, planResp := postJSON("/api/v1/configuration/plans", planKey, map[string]any{
		"scope":                    map[string]any{"kind": "library"},
		"expected_config_revision": 1,
		"changes":                  map[string]any{"ai": map[string]any{"enabled": true}},
	})
	Expect(code).To(Equal(200))
	planData := planResp["data"].(map[string]any)
	planID := planData["plan_id"].(string)
	planImpact := planData["impact"].(map[string]any)
	Expect(planImpact["controlled_restart_required"]).To(Equal(true))
	Expect(planImpact["requires_confirmation"]).To(Equal(true))
	Expect(planImpact["ai"]).To(Equal(map[string]any{"enabled": true, "changed": true}))
	Expect(planImpact["maintenance_schedule"]).To(Equal(map[string]any{
		"effective_timing":    "preserves_existing_basis",
		"scheduler_available": true,
		"reason":              nil,
	}))

	commitKey, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	commitBody := map[string]any{"expected_config_revision": 1, "confirmed": true}
	code, commitResp := postJSON("/api/v1/configuration/plans/"+planID+"/commit", commitKey, commitBody)
	Expect(code).To(Equal(200))
	commitData := commitResp["data"].(map[string]any)
	Expect(commitData["config_revision"]).To(Equal(float64(2)))
	Expect(commitData["impact"].(map[string]any)["controlled_restart_required"]).To(Equal(true))
	Expect(commitData["impact"].(map[string]any)["ai"]).To(Equal(map[string]any{"enabled": true, "changed": true}))
	Expect(restarts).To(Equal(1))

	// Replaying the committed plan returns the stored receipt without invoking Restart again.
	code, replayResp := postJSON("/api/v1/configuration/plans/"+planID+"/commit", commitKey, commitBody)
	Expect(code).To(Equal(200))
	Expect(replayResp["data"].(map[string]any)["config_revision"]).To(Equal(float64(2)))
	Expect(restarts).To(Equal(1))

	view, err := core.Read(ctx, token)
	Expect(err).NotTo(HaveOccurred())
	Expect(view.ConfigRevision).To(Equal(int64(2)))
	stored, err := appconfig.Decode(bytes.NewReader(view.Value), "json")
	Expect(err).NotTo(HaveOccurred())
	Expect(appconfig.AIEnabled(stored)).To(BeTrue())

	// Staying AI ON while runtime SchedulerAvailable=false reports feature_not_ready (not ai_disabled).
	core.AIEnabled = true
	core.SchedulerAvailable = false
	planNotReadyResp, err := core.Plan(ctx, token, "", appconfig.PlanRequest{
		Scope:            appconfig.Scope{Kind: "library"},
		ExpectedRevision: 2,
		Changes:          map[string]any{"security": map[string]any{"pairing_expiry_seconds": json.Number("300")}},
	})
	Expect(err).NotTo(HaveOccurred())
	var planNotReady domain.ConfigurationPlan
	Expect(json.Unmarshal(planNotReadyResp.Body, &planNotReady)).To(Succeed())
	var notReadyImpact map[string]any
	Expect(json.Unmarshal(planNotReady.Impact, &notReadyImpact)).To(Succeed())
	Expect(notReadyImpact["maintenance_schedule"]).To(Equal(map[string]any{
		"effective_timing":    "preserves_existing_basis",
		"scheduler_available": false,
		"reason":              "feature_not_ready",
	}))

	// Direct Service.Plan + Service.Commit toggling true -> false from an AI-ON + scheduler-ON runtime
	// projects post-restart scheduler_available=false, reason=ai_disabled and triggers Restart once.
	core.AIEnabled = true
	core.SchedulerAvailable = true
	planOffResp, err := core.Plan(ctx, token, "", appconfig.PlanRequest{
		Scope:            appconfig.Scope{Kind: "library"},
		ExpectedRevision: 2,
		Changes:          map[string]any{"ai": map[string]any{"enabled": false}},
	})
	Expect(err).NotTo(HaveOccurred())
	var planOff domain.ConfigurationPlan
	Expect(json.Unmarshal(planOffResp.Body, &planOff)).To(Succeed())
	var offImpact map[string]any
	Expect(json.Unmarshal(planOff.Impact, &offImpact)).To(Succeed())
	Expect(offImpact["controlled_restart_required"]).To(Equal(true))
	Expect(offImpact["requires_confirmation"]).To(Equal(true))
	Expect(offImpact["ai"]).To(Equal(map[string]any{"enabled": false, "changed": true}))
	Expect(offImpact["maintenance_schedule"]).To(Equal(map[string]any{
		"effective_timing":    "preserves_existing_basis",
		"scheduler_available": false,
		"reason":              "ai_disabled",
	}))

	commitOffResp, err := core.Commit(ctx, token, planOff.ID, "", appconfig.CommitRequest{
		ExpectedRevision: 2,
		Confirmed:        true,
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(commitOffResp.Status).To(Equal(200))
	Expect(restarts).To(Equal(2))

	// Replay of direct commit does not fire Restart again.
	_, err = core.Commit(ctx, token, planOff.ID, "", appconfig.CommitRequest{
		ExpectedRevision: 2,
		Confirmed:        true,
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(restarts).To(Equal(2))

	// Simulate post-restart AI-OFF runtime before verifying legacy omission transitions.
	core.AIEnabled = false
	core.SchedulerAvailable = false

	// Persist a legacy configuration omitting the top-level ai key directly in SQLite.
	writeLegacy := func(expectedRev int64) {
		GinkgoHelper()
		view, err := core.Read(ctx, token)
		Expect(err).NotTo(HaveOccurred())
		Expect(view.ConfigRevision).To(Equal(expectedRev))
		legacy, err := appconfig.Decode(bytes.NewReader(view.Value), "json")
		Expect(err).NotTo(HaveOccurred())
		delete(legacy, "ai")
		Expect(appconfig.Validate(legacy)).To(Succeed())
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.SetConfiguration(domain.Configuration{Value: appconfig.Canonical(legacy), Actor: "legacy"}, expectedRev)
		})).To(Succeed())
	}

	writeLegacy(3) // now at revision 4 without "ai"

	// Legacy omitted -> explicit false must NOT require confirmation or restart.
	planLegacyFalseResp, err := core.Plan(ctx, token, "", appconfig.PlanRequest{
		Scope:            appconfig.Scope{Kind: "library"},
		ExpectedRevision: 4,
		Changes:          map[string]any{"ai": map[string]any{"enabled": false}},
	})
	Expect(err).NotTo(HaveOccurred())
	var planLegacyFalse domain.ConfigurationPlan
	Expect(json.Unmarshal(planLegacyFalseResp.Body, &planLegacyFalse)).To(Succeed())
	var legacyFalseImpact map[string]any
	Expect(json.Unmarshal(planLegacyFalse.Impact, &legacyFalseImpact)).To(Succeed())
	Expect(legacyFalseImpact["controlled_restart_required"]).To(Equal(false))
	Expect(legacyFalseImpact["requires_confirmation"]).To(Equal(false))
	Expect(legacyFalseImpact["ai"]).To(Equal(map[string]any{"enabled": false, "changed": false}))
	Expect(legacyFalseImpact["maintenance_schedule"]).To(Equal(map[string]any{
		"effective_timing":    "preserves_existing_basis",
		"scheduler_available": false,
		"reason":              "ai_disabled",
	}))

	_, err = core.Commit(ctx, token, planLegacyFalse.ID, "", appconfig.CommitRequest{
		ExpectedRevision: 4,
		Confirmed:        true,
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(restarts).To(Equal(2))

	writeLegacy(5) // now at revision 6 without "ai"

	// Legacy omitted -> explicit true MUST require confirmation and trigger Restart once.
	planLegacyTrueResp, err := core.Plan(ctx, token, "", appconfig.PlanRequest{
		Scope:            appconfig.Scope{Kind: "library"},
		ExpectedRevision: 6,
		Changes:          map[string]any{"ai": map[string]any{"enabled": true}},
	})
	Expect(err).NotTo(HaveOccurred())
	var planLegacyTrue domain.ConfigurationPlan
	Expect(json.Unmarshal(planLegacyTrueResp.Body, &planLegacyTrue)).To(Succeed())
	var legacyTrueImpact map[string]any
	Expect(json.Unmarshal(planLegacyTrue.Impact, &legacyTrueImpact)).To(Succeed())
	Expect(legacyTrueImpact["controlled_restart_required"]).To(Equal(true))
	Expect(legacyTrueImpact["requires_confirmation"]).To(Equal(true))
	Expect(legacyTrueImpact["ai"]).To(Equal(map[string]any{"enabled": true, "changed": true}))
	Expect(legacyTrueImpact["maintenance_schedule"]).To(Equal(map[string]any{
		"effective_timing":    "preserves_existing_basis",
		"scheduler_available": true,
		"reason":              nil,
	}))

	_, err = core.Commit(ctx, token, planLegacyTrue.ID, "", appconfig.CommitRequest{
		ExpectedRevision: 6,
		Confirmed:        true,
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(restarts).To(Equal(3))
})
