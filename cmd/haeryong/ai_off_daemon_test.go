package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/foundation"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	appauth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// createCanaryProviderBinary writes a structural guard binary for --provider-binary.
// Note: codex.Driver.binary() rejects non-pinned SHA-256 hashes before exec and the
// production CLI intentionally exposes no SHA-override flag, so this canary is paired
// with direct SQLite (maintenance_schedules/schedule_occurrences), filesystem
// (owned-skills/provider-spool absence), and /api/v1/status proofs.
func createCanaryProviderBinary(t GinkgoTInterface) (string, string) {
	GinkgoHelper()
	dir := t.TempDir()
	logPath := filepath.Join(dir, "canary-invoked.log")
	binPath := filepath.Join(dir, "codex-canary")
	script := fmt.Sprintf("#!/bin/sh\nprintf 'invoked %%s\\n' \"$*\" >> %q\nexit 9\n", logPath)
	Expect(os.WriteFile(binPath, []byte(script), 0700)).To(Succeed())
	return binPath, logPath
}

func doDaemonAPI(t GinkgoTInterface, base, token, method, path string, body any, headers map[string]string) (int, http.Header, []byte) {
	GinkgoHelper()
	var payload io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		Expect(err).NotTo(HaveOccurred())
		payload = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, base+path, payload)
	Expect(err).NotTo(HaveOccurred())
	req.Header.Set("Origin", base)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	Expect(err).NotTo(HaveOccurred())
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	Expect(err).NotTo(HaveOccurred())
	return resp.StatusCode, resp.Header, data
}

func expectDaemonAI503(status int, hdr http.Header, body []byte, head bool, label string) {
	GinkgoHelper()
	Expect(status).To(Equal(http.StatusServiceUnavailable), "%s: body=%s", label, string(body))
	Expect(hdr.Get("Retry-After")).To(BeEmpty(), "%s must not set Retry-After", label)
	if head {
		Expect(body).To(BeEmpty(), "%s HEAD must be bodyless", label)
		return
	}
	var env struct {
		Error struct {
			Code      string         `json:"code"`
			Retryable bool           `json:"retryable"`
			Details   map[string]any `json:"details"`
		} `json:"error"`
	}
	Expect(json.Unmarshal(body, &env)).To(Succeed(), "%s: %s", label, string(body))
	Expect(env.Error.Code).To(Equal("FEATURE_NOT_READY"), label)
	Expect(env.Error.Retryable).To(BeFalse(), label)
	Expect(env.Error.Details).To(HaveKeyWithValue("reason", "ai_disabled"), label)
}

func waitForControlledRestart(t GinkgoTInterface, p service.Profile, token, prevInstanceID string) (service.Identity, map[string]any) {
	GinkgoHelper()
	var nextID service.Identity
	var nextCaps map[string]any
	Eventually(func(g Gomega) {
		id, err := service.ReadDiscovery(p)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(id.ControlReady).To(BeTrue())
		g.Expect(id.Storage.Ready).To(BeTrue())
		g.Expect(id.InstanceID).NotTo(Equal(prevInstanceID))

		verifyCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		actual, err := localcontrol.Verify(verifyCtx, p, id)
		g.Expect(err).NotTo(HaveOccurred())
		g.Expect(actual.InstanceID).To(Equal(id.InstanceID))

		req, err := http.NewRequest(http.MethodGet, id.Endpoint+"/api/v1/capabilities", nil)
		g.Expect(err).NotTo(HaveOccurred())
		req.Header.Set("Origin", id.Endpoint)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := (&http.Client{Timeout: 3 * time.Second}).Do(req)
		g.Expect(err).NotTo(HaveOccurred())
		defer resp.Body.Close()
		g.Expect(resp.StatusCode).To(Equal(http.StatusOK))
		raw, err := io.ReadAll(resp.Body)
		g.Expect(err).NotTo(HaveOccurred())
		var env struct {
			Data map[string]any `json:"data"`
		}
		g.Expect(json.Unmarshal(raw, &env)).To(Succeed())
		nextID = id
		nextCaps = env.Data
	}, 15*time.Second, 100*time.Millisecond).Should(Succeed())
	return nextID, nextCaps
}

func assertZeroSchedulerRows(t GinkgoTInterface, dataDir string) {
	GinkgoHelper()
	dbPath := filepath.Join(dataDir, "storage", "library.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	Expect(err).NotTo(HaveOccurred())
	defer db.Close()
	var schedCount, occCount int
	Expect(db.QueryRow(`SELECT count(*) FROM maintenance_schedules`).Scan(&schedCount)).To(Succeed())
	Expect(db.QueryRow(`SELECT count(*) FROM schedule_occurrences`).Scan(&occCount)).To(Succeed())
	Expect(schedCount).To(Equal(0), "maintenance_schedules must remain empty under AI OFF")
	Expect(occCount).To(Equal(0), "schedule_occurrences must remain empty under AI OFF")
}

var _ = It("S2AIOFF01 clean AI-OFF daemon spawns zero provider processes, leaves scheduler tables untouched, fails all AI routes closed, and runs full non-AI viewer/draft/authoring workflows", Label("persistence"), func() {
	t := GinkgoT()
	s := selection(t)
	initProfile(t, s)
	canaryBin, canaryLog := createCanaryProviderBinary(t)

	d := startDaemon(t, s, availablePort(t), "--provider-binary", canaryBin)
	owner, token := bootstrapOwnerCLI(t, s, d.id.Endpoint, "ai-off owner")
	_, flags := callerProfile(t, s, owner, token, d.id.Endpoint)
	flags = append(flags, "--data-dir", s.DataDir)

	// Zero-Codex-Spawn & filesystem absence checks immediately after AI-OFF startup.
	_, err := os.Stat(canaryLog)
	Expect(os.IsNotExist(err)).To(BeTrue(), "provider binary must never be invoked under AI OFF")
	_, err = os.Stat(filepath.Join(s.DataDir, "storage", "owned-skills"))
	Expect(os.IsNotExist(err)).To(BeTrue(), "owned-skills must not be materialized under AI OFF")
	_, err = os.Stat(filepath.Join(s.DataDir, "storage", "provider-spool"))
	Expect(os.IsNotExist(err)).To(BeTrue(), "provider-spool must not be created during AI-OFF startup")

	// Capabilities check: strict key presence for every disabled AI flag and enabled non-AI flag.
	status, _, capsRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/capabilities", nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(capsRaw))
	var capsEnv struct {
		Data struct {
			UnfiledProjectID string          `json:"unfiled_project_id"`
			Features         map[string]bool `json:"features"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(capsRaw, &capsEnv)).To(Succeed())
	projectID := capsEnv.Data.UnfiledProjectID
	Expect(projectID).NotTo(BeEmpty())

	for _, disabled := range []string{"ai", "provider", "generation", "questions", "scans", "scheduler", "management_overlays"} {
		Expect(capsEnv.Data.Features).To(HaveKeyWithValue(disabled, false), "capability %s must be present and false under AI OFF", disabled)
	}
	for _, enabled := range []string{"drafts", "document_purpose", "purpose_discovery", "resumable_uploads", "atomic_import", "cursor_files", "streamed_files", "byte_ranges", "source_verification", "search", "references", "backlinks", "review", "annotations", "revisit", "lifecycle", "purge", "backup"} {
		Expect(capsEnv.Data.Features).To(HaveKeyWithValue(enabled, true), "non-AI capability %s must be present and true under AI OFF", enabled)
	}

	// /api/v1/status reports honest ai_disabled provider and scheduler status.
	status, _, statusRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/status", nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(statusRaw))
	var statusEnv struct {
		Data struct {
			Provider struct {
				Enabled             bool   `json:"enabled"`
				Available           bool   `json:"available"`
				Reason              string `json:"reason"`
				GenerationAvailable bool   `json:"generation_available"`
				QuestionAvailable   bool   `json:"question_available"`
			} `json:"provider"`
			Scheduler struct {
				Available bool   `json:"available"`
				Reason    string `json:"reason"`
			} `json:"scheduler"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(statusRaw, &statusEnv)).To(Succeed())
	Expect(statusEnv.Data.Provider.Enabled).To(BeFalse())
	Expect(statusEnv.Data.Provider.Available).To(BeFalse())
	Expect(statusEnv.Data.Provider.Reason).To(Equal("ai_disabled"))
	Expect(statusEnv.Data.Provider.GenerationAvailable).To(BeFalse())
	Expect(statusEnv.Data.Provider.QuestionAvailable).To(BeFalse())
	Expect(statusEnv.Data.Scheduler.Available).To(BeFalse())
	Expect(statusEnv.Data.Scheduler.Reason).To(Equal("ai_disabled"))

	keyHeader := func() map[string]string {
		k, e := service.NewID()
		Expect(e).NotTo(HaveOccurred())
		return map[string]string{"Idempotency-Key": k}
	}

	// Configure an active interval maintenance schedule while AI is OFF and verify
	// SyncSchedules stays unwired and maintenance_schedules / schedule_occurrences stay empty.
	status, _, cfgRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/configuration", nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(cfgRaw))
	var cfgEnv struct {
		Data struct {
			ConfigRevision int64 `json:"config_revision"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(cfgRaw, &cfgEnv)).To(Succeed())
	status, _, schedPlanRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodPost, "/api/v1/configuration/plans", map[string]any{
		"scope":                    map[string]any{"kind": "library"},
		"expected_config_revision": cfgEnv.Data.ConfigRevision,
		"changes": map[string]any{
			"maintenance": map[string]any{
				"schedule": map[string]any{
					"mode":             "interval",
					"interval_seconds": 60,
					"cron":             nil,
					"timezone":         "UTC",
				},
			},
		},
	}, keyHeader())
	Expect(status == http.StatusOK || status == http.StatusCreated).To(BeTrue(), string(schedPlanRaw))
	var schedPlanEnv struct {
		Data struct {
			PlanID string `json:"plan_id"`
			Impact struct {
				ControlledRestartRequired bool `json:"controlled_restart_required"`
				MaintenanceSchedule       struct {
					SchedulerAvailable bool   `json:"scheduler_available"`
					Reason             string `json:"reason"`
				} `json:"maintenance_schedule"`
			} `json:"impact"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(schedPlanRaw, &schedPlanEnv)).To(Succeed())
	Expect(schedPlanEnv.Data.Impact.ControlledRestartRequired).To(BeFalse())
	Expect(schedPlanEnv.Data.Impact.MaintenanceSchedule.SchedulerAvailable).To(BeFalse())
	Expect(schedPlanEnv.Data.Impact.MaintenanceSchedule.Reason).To(Equal("ai_disabled"))

	status, _, schedCommitRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodPost, "/api/v1/configuration/plans/"+schedPlanEnv.Data.PlanID+"/commit", map[string]any{
		"expected_config_revision": cfgEnv.Data.ConfigRevision,
		"confirmed":                true,
	}, keyHeader())
	Expect(status).To(Equal(http.StatusOK), string(schedCommitRaw))

	// Every AI HTTP route (GET/HEAD/POST/PUT) fails closed with 503 FEATURE_NOT_READY + reason: ai_disabled.
	sampleID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())

	status, hdr, body := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/providers", nil, nil)
	expectDaemonAI503(status, hdr, body, false, "GET /api/v1/providers")
	status, hdr, body = doDaemonAPI(t, d.id.Endpoint, token, http.MethodHead, "/api/v1/providers", nil, nil)
	expectDaemonAI503(status, hdr, body, true, "HEAD /api/v1/providers")

	for _, tc := range []struct {
		method, path string
		payload      any
	}{
		{http.MethodPost, "/api/v1/generations", map[string]any{}},
		{http.MethodPost, "/api/v1/drafts/" + sampleID + "/retry", map[string]any{}},
		{http.MethodPost, "/api/v1/scans", map[string]any{}},
		{http.MethodPost, "/api/v1/findings/" + sampleID + "/decisions", map[string]any{}},
		{http.MethodPost, "/api/v1/overlays/" + sampleID + "/undo", map[string]any{}},
		{http.MethodPut, "/api/v1/topic-assignments/" + sampleID, map[string]any{}},
		{http.MethodPost, "/api/v1/versions/" + sampleID + "/questions", map[string]any{}},
	} {
		status, hdr, body = doDaemonAPI(t, d.id.Endpoint, token, tc.method, tc.path, tc.payload, keyHeader())
		expectDaemonAI503(status, hdr, body, false, tc.method+" "+tc.path)
	}

	for _, p := range []string{
		"/api/v1/versions/" + sampleID + "/related",
		"/api/v1/topic-assignments",
		"/api/v1/jobs/" + sampleID + "/findings",
		"/api/v1/jobs/" + sampleID + "/maintenance-report",
		"/api/v1/jobs/" + sampleID + "/members",
		"/api/v1/jobs/" + sampleID + "/items",
		"/api/v1/versions/" + sampleID + "/questions",
		"/api/v1/questions/" + sampleID,
		"/api/v1/questions/" + sampleID + "/answers",
		"/api/v1/questions/" + sampleID + "/text",
		"/api/v1/questions/" + sampleID + "/context",
		"/api/v1/answers/" + sampleID,
		"/api/v1/answers/" + sampleID + "/body",
		"/api/v1/answers/" + sampleID + "/citations/0/source",
	} {
		status, hdr, body = doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, p, nil, nil)
		expectDaemonAI503(status, hdr, body, false, "GET "+p)
		status, hdr, body = doDaemonAPI(t, d.id.Endpoint, token, http.MethodHead, p, nil, nil)
		expectDaemonAI503(status, hdr, body, true, "HEAD "+p)
	}

	// Malformed empty segment POST /api/v1/drafts//retry returns 404 without panic.
	status, _, body = doDaemonAPI(t, d.id.Endpoint, token, http.MethodPost, "/api/v1/drafts//retry", map[string]any{}, keyHeader())
	Expect(status).To(Equal(http.StatusNotFound), string(body))

	// Full non-AI workflow: import --metadata, search, review, non-AI backlinks indexes validate/rebuild.
	importDir := filepath.Join(t.TempDir(), "plan-dir")
	Expect(os.MkdirAll(importDir, 0700)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(importDir, "index.html"), []byte("<html><body><h1>Release Plan</h1><p>Unique searchable release marker.</p></body></html>"), 0600)).To(Succeed())
	metaPath := filepath.Join(t.TempDir(), "metadata.json")
	Expect(os.WriteFile(metaPath, []byte(`{"document":{"title":"Release Plan","purpose":"plan"}}`), 0600)).To(Succeed())

	importOut := cli(t, 0, append([]string{"import", importDir, "--new-document", "--project", projectID, "--metadata", metaPath}, flags...)...)
	var imported struct {
		Data struct {
			DocumentID string `json:"document_id"`
			VersionID  string `json:"version_id"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(importOut, &imported)).To(Succeed())
	Expect(imported.Data.VersionID).NotTo(BeEmpty())

	Eventually(func(g Gomega) {
		st, _, raw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/search?q=searchable", nil, nil)
		g.Expect(st).To(Equal(http.StatusOK))
		g.Expect(string(raw)).To(ContainSubstring(imported.Data.VersionID))
	}, 10*time.Second, 100*time.Millisecond).Should(Succeed())

	// Non-AI Review works.
	revHdr := keyHeader()
	revHdr["If-None-Match"] = "*"
	status, _, body = doDaemonAPI(t, d.id.Endpoint, token, http.MethodPut, "/api/v1/versions/"+imported.Data.VersionID+"/review", map[string]any{"action": "complete", "state": "reviewed"}, revHdr)
	Expect(status == http.StatusOK || status == http.StatusCreated).To(BeTrue(), string(body))

	// Non-AI backlink index validate/rebuild stay active while AI overlays are disabled.
	status, _, body = doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/versions/"+imported.Data.VersionID+"/indexes/validate?kind=references", nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(body))
	status, _, body = doDaemonAPI(t, d.id.Endpoint, token, http.MethodPost, "/api/v1/versions/"+imported.Data.VersionID+"/indexes/rebuild", map[string]any{"kind": "references"}, keyHeader())
	Expect(status == http.StatusOK || status == http.StatusAccepted).To(BeTrue(), string(body))

	// Non-AI authoring open -> submit -> release + drafts list/show/history/files/render-sessions/replace/publish,
	// while authoring generate fails closed with FEATURE_NOT_READY.
	workFilesDir := t.TempDir()
	openOut := cli(t, 0, append([]string{"authoring", "open", "--project", projectID}, flags...)...)
	var openEnv struct {
		Data json.RawMessage `json:"data"`
	}
	Expect(json.Unmarshal(openOut, &openEnv)).To(Succeed())
	var openedView importer.AuthoringView
	Expect(json.Unmarshal(openEnv.Data, &openedView)).To(Succeed())
	openFile := filepath.Join(workFilesDir, "open.json")
	Expect(os.WriteFile(openFile, openEnv.Data, 0600)).To(Succeed())

	Expect(os.WriteFile(filepath.Join(openedView.AbsolutePath, "report.html"), []byte("<html><body><h1>Local Report</h1></body></html>"), 0600)).To(Succeed())

	submitOut := cli(t, 0, append([]string{"authoring", "submit", "--input", openFile, "--name", "Local Report", "--document-purpose", "result_report"}, flags...)...)
	var submitEnv struct {
		Data struct {
			Work  importer.AuthoringView `json:"work"`
			Draft importer.DraftView     `json:"draft"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(submitOut, &submitEnv)).To(Succeed())
	Expect(submitEnv.Data.Draft.ID).NotTo(BeEmpty())
	submitWorkRaw, err := json.Marshal(submitEnv.Data.Work)
	Expect(err).NotTo(HaveOccurred())
	submitFile := filepath.Join(workFilesDir, "submit.json")
	Expect(os.WriteFile(submitFile, submitWorkRaw, 0600)).To(Succeed())

	releaseOut := cli(t, 0, append([]string{"authoring", "release", "--input", submitFile}, flags...)...)
	var releaseEnv struct {
		Data json.RawMessage `json:"data"`
	}
	Expect(json.Unmarshal(releaseOut, &releaseEnv)).To(Succeed())
	releaseFile := filepath.Join(workFilesDir, "release.json")
	Expect(os.WriteFile(releaseFile, releaseEnv.Data, 0600)).To(Succeed())

	// haeryong authoring generate fails closed under AI OFF.
	genReqPath := filepath.Join(workFilesDir, "gen-req.json")
	generationCLIInput(genReqPath, projectID)
	genFailOut := cli(t, 5, append([]string{"authoring", "generate", "--input", releaseFile, "--request-file", genReqPath}, flags...)...)
	Expect(string(genFailOut)).To(ContainSubstring("FEATURE_NOT_READY"))

	// Drafts CLI + HTTP preview (files + render-sessions POST/DELETE) + replace + publish work under AI OFF.
	draftID := submitEnv.Data.Draft.ID
	listOut := cli(t, 0, append([]string{"drafts", "list"}, flags...)...)
	Expect(string(listOut)).To(ContainSubstring(draftID))
	cli(t, 0, append([]string{"drafts", "show", draftID}, flags...)...)
	cli(t, 0, append([]string{"drafts", "history", draftID}, flags...)...)

	status, _, filesRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, fmt.Sprintf("/api/v1/drafts/%s/files?revision=%d", draftID, submitEnv.Data.Draft.Revision), nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(filesRaw))
	Expect(string(filesRaw)).To(ContainSubstring("report.html"))

	// Verify POST and DELETE /api/v1/drafts/{id}/render-sessions are actively routed to
	// the draft preview handler under AI OFF (not 503 FEATURE_NOT_READY), without allocating
	// against the untagged daemon's shared host origin ledger (full POST 201/DELETE 204 is
	// proven with an isolated AppStateDir in imports/drafts_decoupling_test.go).
	status, draftHdr, draftRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/drafts/"+draftID, nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(draftRaw))
	draftETag := draftHdr.Get("ETag")
	Expect(draftETag).NotTo(BeEmpty())

	rsHdr := keyHeader()
	rsHdr["If-Match"] = draftETag
	status, _, rsRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodPost, "/api/v1/drafts/"+draftID+"/render-sessions", map[string]any{"unexpected": true}, rsHdr)
	Expect(status).To(Equal(http.StatusBadRequest), "POST render-sessions must reach draft preview validator, not 503: %s", string(rsRaw))

	unknownSessionID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	status, _, delRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodDelete, "/api/v1/drafts/"+draftID+"/render-sessions/"+unknownSessionID, nil, nil)
	Expect(status).To(Equal(http.StatusNotFound), "DELETE render-sessions must reach draft preview handler, not 503: %s", string(delRaw))

	replaceDir := filepath.Join(t.TempDir(), "replacement")
	Expect(os.MkdirAll(replaceDir, 0700)).To(Succeed())
	Expect(os.WriteFile(filepath.Join(replaceDir, "report.html"), []byte("<html><body><h1>Local Report v2</h1></body></html>"), 0600)).To(Succeed())
	cli(t, 0, append([]string{"drafts", "replace", draftID, "--input", replaceDir}, flags...)...)
	pubOut := cli(t, 0, append([]string{"drafts", "publish", draftID}, flags...)...)
	Expect(string(pubOut)).To(ContainSubstring(`"published"`))

	// Zero provider binary invocations and no owned-skills directory throughout the AI-OFF run.
	// (Note: local authoring open legitimately creates storage/provider-spool/<project>/<work>,
	// whereas startup absence was already verified before authoring open above.)
	_, err = os.Stat(canaryLog)
	Expect(os.IsNotExist(err)).To(BeTrue(), "provider binary must never be invoked under AI OFF")
	_, err = os.Stat(filepath.Join(s.DataDir, "storage", "owned-skills"))
	Expect(os.IsNotExist(err)).To(BeTrue(), "owned-skills must remain absent under AI OFF")

	cli(t, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
	d.wait(t)

	// Direct SQLite verification: despite committing an active interval schedule,
	// maintenance_schedules and schedule_occurrences stayed completely empty under AI OFF.
	assertZeroSchedulerRows(t, s.DataDir)
})

var _ = It("S2AIOFF02 pending AI and scan jobs settle safely under AI OFF with zero data loss, blocked resume, empty scheduler tables, and clean shutdown", Label("persistence"), func() {
	t := GinkgoT()
	ctx := context.Background()
	s := selection(t)
	initProfile(t, s)
	canaryBin, canaryLog := createCanaryProviderBinary(t)

	// Prepare storage offline and seed all pending AI + scan job shapes before booting the AI-OFF daemon.
	writer, err := service.OpenWriter(s)
	Expect(err).NotTo(HaveOccurred())
	Expect(writer.PrepareStorageBootstrap(nil)).To(Succeed())
	store := foundation.New(nil)
	_, closeStore, err := store.Prepare(ctx, writer.Profile)
	Expect(err).NotTo(HaveOccurred())
	Expect(writer.MarkStorageReady(nil)).To(Succeed())

	authCore := appauth.New(store)
	pair, err := authCore.CreatePairing(ctx, "http://127.0.0.1:9270", "s2-pending-owner", "fixture")
	Expect(err).NotTo(HaveOccurred())
	opID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	_, err = authCore.BootstrapDecide(ctx, domain.PairingDecision{
		ID:          pair.ID,
		Code:        pair.Code,
		Origin:      pair.Origin,
		ETag:        pair.ETag,
		OperationID: opID,
		Action:      "approve",
	})
	Expect(err).NotTo(HaveOccurred())
	poll, err := authCore.Poll(ctx, pair.ID, pair.PollingSecret, pair.Origin)
	Expect(err).NotTo(HaveOccurred())
	token := poll.Token

	newUUID := func() string {
		id, e := service.NewID()
		Expect(e).NotTo(HaveOccurred())
		return id
	}

	queuedGenID := newUUID()
	queuedAskID := newUUID()
	parentScanID := newUUID()
	captureMaintID := newUUID()
	interruptedAskID := newUUID()
	queuedContID := newUUID()
	interruptedScanID := newUUID()
	queuedScanID := newUUID()
	cancellingScanID := newUUID()

	var attContID string
	var jContGen int64
	Expect(store.Write(ctx, func(tx app.WriteTx) error {
		lib, e := tx.Library()
		if e != nil {
			return e
		}
		owner, e := tx.AuthState()
		if e != nil {
			return e
		}
		target, _ := json.Marshal(map[string]string{"project_id": lib.UnfiledProjectID})
		scanScope, _ := json.Marshal(map[string]any{
			"principal_id": owner.OwnerID,
			"project_ids":  []string{lib.UnfiledProjectID},
		})
		scopeFor := func(sha string) json.RawMessage {
			raw, _ := json.Marshal(domain.ProviderScope{
				ProviderID:  "codex",
				PrincipalID: owner.OwnerID,
				AuthEpoch:   owner.AuthEpoch,
				Target:      target,
				RequestSHA:  sha,
			})
			return raw
		}
		sha1 := strings.Repeat("1", 64)
		sha2 := strings.Repeat("2", 64)
		sha3 := strings.Repeat("3", 64)
		sha4 := strings.Repeat("4", 64)
		sha5 := strings.Repeat("5", 64)
		// 1. Queued generation (no saved result).
		if e = tx.CreateJob(domain.Job{ID: queuedGenID, Kind: "generation", Scope: scopeFor(sha1)}); e != nil {
			return e
		}
		// 2. Queued question (no saved result).
		if e = tx.CreateJob(domain.Job{ID: queuedAskID, Kind: "question", Scope: scopeFor(sha2)}); e != nil {
			return e
		}
		// 3. Maintenance job paused in source_capture_pending (with paused parent scan).
		if e = tx.CreateJob(domain.Job{ID: parentScanID, Kind: "scan", Scope: scanScope}); e != nil {
			return e
		}
		if e = tx.PauseProviderJob(parentScanID, "scan_paused"); e != nil {
			return e
		}
		if e = tx.CreateJob(domain.Job{ID: captureMaintID, Kind: "maintenance", ParentID: parentScanID, Scope: scopeFor(sha3)}); e != nil {
			return e
		}
		if e = tx.PauseProviderJob(captureMaintID, "source_capture_pending"); e != nil {
			return e
		}
		// 4. Queued continuation (result_saved with ApplyGeneration == AttemptGeneration+1).
		scopeState, e := tx.Scope(lib.UnfiledProjectID)
		if e != nil {
			return e
		}
		if e = tx.CreateJob(domain.Job{
			ID:             queuedContID,
			Kind:           "question",
			Scope:          scopeFor(sha4),
			ConfigRevision: scopeState.ConfigRevision,
			Permissions:    map[string]int64{lib.UnfiledProjectID: scopeState.Project.PermissionsRevision},
		}); e != nil {
			return e
		}
		jCont, e := tx.ClaimJob(queuedContID)
		if e != nil {
			return e
		}
		jContGen = jCont.AttemptGeneration
		attContID = newUUID()
		attCont := domain.ProviderAttempt{
			ID:         attContID,
			JobID:      queuedContID,
			Generation: jCont.AttemptGeneration,
			Runtime:    lib.RuntimeGeneration,
			State:      "prepared",
			RequestSHA: sha4,
		}
		if e = tx.PrepareProviderAttempt(attCont, nil); e != nil {
			return fmt.Errorf("prepare cont: %w", e)
		}
		if e = tx.DispatchProviderAttempt(attCont.ID); e != nil {
			return fmt.Errorf("dispatch cont: %w", e)
		}
		// 5. Question with dispatched attempt left active on shutdown -> normalized to interrupted on startup.
		if e = tx.CreateJob(domain.Job{
			ID:             interruptedAskID,
			Kind:           "question",
			Scope:          scopeFor(sha5),
			ConfigRevision: scopeState.ConfigRevision,
			Permissions:    map[string]int64{lib.UnfiledProjectID: scopeState.Project.PermissionsRevision},
		}); e != nil {
			return e
		}
		jInt, e := tx.ClaimJob(interruptedAskID)
		if e != nil {
			return e
		}
		attInt := domain.ProviderAttempt{
			ID:         newUUID(),
			JobID:      interruptedAskID,
			Generation: jInt.AttemptGeneration,
			Runtime:    lib.RuntimeGeneration,
			State:      "prepared",
			RequestSHA: sha5,
		}
		if e = tx.PrepareProviderAttempt(attInt, nil); e != nil {
			return fmt.Errorf("prepare int: %w", e)
		}
		if e = tx.DispatchProviderAttempt(attInt.ID); e != nil {
			return fmt.Errorf("dispatch int: %w", e)
		}
		// 6. Scan job left running on shutdown -> normalized to interrupted on startup -> must settle to paused(ai_disabled).
		if e = tx.CreateJob(domain.Job{ID: interruptedScanID, Kind: "scan", Scope: scanScope}); e != nil {
			return e
		}
		if _, e = tx.ClaimJob(interruptedScanID); e != nil {
			return e
		}
		// 7. Queued scan job -> must settle to paused(ai_disabled).
		if e = tx.CreateJob(domain.Job{ID: queuedScanID, Kind: "scan", Scope: scanScope}); e != nil {
			return e
		}
		// 8. Cancelling scan job -> must finalize to cancelled and release its object pins.
		if e = tx.CreateJob(domain.Job{ID: cancellingScanID, Kind: "scan", Scope: scanScope}); e != nil {
			return e
		}
		if _, e = tx.ClaimJob(cancellingScanID); e != nil {
			return e
		}
		if _, e = tx.CancelJob(cancellingScanID); e != nil {
			return e
		}
		return nil
	})).To(Succeed())

	savedPayload := `{"state":"final","body":"saved continuation payload","citations":[],"explanation_references":[],"limitations":[]}`
	savedObj, err := store.Put(ctx, strings.NewReader(savedPayload), func(tx app.WriteTx, obj domain.Object) error {
		if e := tx.SaveProviderResult(attContID, obj); e != nil {
			return fmt.Errorf("save result: %w", e)
		}
		if e := tx.PauseProviderJob(queuedContID, "saved"); e != nil {
			return fmt.Errorf("pause cont: %w", e)
		}
		if _, e := tx.ResumeProviderJob(queuedContID, jContGen, "continue"); e != nil {
			return fmt.Errorf("resume cont: %w", e)
		}
		// Attach a real job-owned pin on cancellingScanID so ConfirmStop's pin release is verified.
		if e := tx.AcquirePin(domain.Pin{ID: newUUID(), Kind: "job", OwnerID: cancellingScanID, Hash: obj.Hash}); e != nil {
			return fmt.Errorf("pin cancelling scan: %w", e)
		}
		// Configure an active interval maintenance schedule BEFORE booting the AI-OFF daemon
		// to verify startup skips SyncSchedules and leaves scheduler tables empty.
		cfg, e := tx.Configuration()
		if e != nil {
			return e
		}
		var cfgDoc map[string]any
		if e = json.Unmarshal(cfg.Value, &cfgDoc); e != nil {
			return e
		}
		maintCfg, _ := cfgDoc["maintenance"].(map[string]any)
		maintCfg["schedule"] = map[string]any{
			"mode":             "interval",
			"interval_seconds": 60,
			"cron":             nil,
			"timezone":         "UTC",
		}
		cfg.Value, e = json.Marshal(cfgDoc)
		if e != nil {
			return e
		}
		return tx.SetConfiguration(cfg, cfg.Revision)
	})
	Expect(err).NotTo(HaveOccurred())

	Expect(closeStore()).To(Succeed())
	Expect(writer.Close()).To(Succeed())

	// Seed maintenance_intents row for captureMaintID so PauseMaintenanceCapture transitions it cleanly.
	dbPath := filepath.Join(s.DataDir, "storage", "library.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	Expect(err).NotTo(HaveOccurred())
	itemID := newUUID()
	intentJSON, err := json.Marshal(domain.MaintenanceIntent{
		JobID:          captureMaintID,
		ScanJobID:      parentScanID,
		ItemID:         itemID,
		AdmissionReady: false,
	})
	Expect(err).NotTo(HaveOccurred())
	_, err = db.Exec(`INSERT INTO maintenance_intents(job_id, scan_job_id, item_id, value) VALUES(?, ?, ?, ?)`,
		captureMaintID, parentScanID, itemID, intentJSON)
	Expect(err).NotTo(HaveOccurred())
	Expect(db.Close()).To(Succeed())

	// Boot the real AI-OFF daemon with canary --provider-binary.
	d := startDaemon(t, s, availablePort(t), "--provider-binary", canaryBin)

	readJob := func(g Gomega, jobID string) (domain.Job, string) {
		st, hdr, raw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/jobs/"+jobID, nil, nil)
		g.Expect(st).To(Equal(http.StatusOK), string(raw))
		var env struct {
			Data domain.Job `json:"data"`
		}
		g.Expect(json.Unmarshal(raw, &env)).To(Succeed())
		return env.Data, hdr.Get("ETag")
	}

	var genETag, askETag, contETag, scanETag string
	var genJob, askJob, contJob, scanJob domain.Job
	Eventually(func(g Gomega) {
		genJob, genETag = readJob(g, queuedGenID)
		g.Expect(genJob.State).To(Equal("paused"))
		g.Expect(genJob.Error).To(Equal("provider_unavailable"))

		askJob, askETag = readJob(g, queuedAskID)
		g.Expect(askJob.State).To(Equal("paused"))
		g.Expect(askJob.Error).To(Equal("provider_unavailable"))

		gParent, _ := readJob(g, parentScanID)
		g.Expect(gParent.State).To(Equal("paused"))
		g.Expect(gParent.Error).To(Equal("scan_paused"))

		gMaint, _ := readJob(g, captureMaintID)
		g.Expect(gMaint.State).To(Equal("paused"))
		g.Expect(gMaint.Error).To(Equal("source_capture_unavailable"))

		gInt, _ := readJob(g, interruptedAskID)
		g.Expect(gInt.State).To(Equal("paused"))
		g.Expect(gInt.Error).To(Equal("reconciliation_required"))

		contJob, contETag = readJob(g, queuedContID)
		g.Expect(contJob.State).To(Equal("paused"))
		g.Expect(contJob.Error).To(Equal("saved_result_unavailable"))
		g.Expect(contJob.ProviderAttempts).NotTo(BeNil())
		g.Expect(contJob.ProviderAttempts.LatestState).To(Equal("result_saved"))

		scanJob, scanETag = readJob(g, interruptedScanID)
		g.Expect(scanJob.State).To(Equal("paused"))
		g.Expect(scanJob.Error).To(Equal("ai_disabled"))

		gQueuedScan, _ := readJob(g, queuedScanID)
		g.Expect(gQueuedScan.State).To(Equal("paused"))
		g.Expect(gQueuedScan.Error).To(Equal("ai_disabled"))

		gCancellingScan, _ := readJob(g, cancellingScanID)
		g.Expect(gCancellingScan.State).To(Equal("cancelled"))
	}, 15*time.Second, 100*time.Millisecond).Should(Succeed())

	// POST /api/v1/jobs/{id}/resume must fail closed with 503 FEATURE_NOT_READY (reason: ai_disabled)
	// for paused generation, question, continuation, and scan jobs, preserving 401 and 404 precedence.
	resumeHeaders := func(etag string) map[string]string {
		return map[string]string{
			"Idempotency-Key": newUUID(),
			"If-Match":        etag,
		}
	}
	for _, tc := range []struct {
		label string
		job   domain.Job
		etag  string
	}{
		{"generation", genJob, genETag},
		{"question", askJob, askETag},
		{"continuation", contJob, contETag},
		{"scan", scanJob, scanETag},
	} {
		status, hdr, body := doDaemonAPI(t, d.id.Endpoint, token, http.MethodPost, "/api/v1/jobs/"+tc.job.ID+"/resume", map[string]any{
			"decision":                    "continue",
			"expected_attempt_generation": tc.job.AttemptGeneration,
		}, resumeHeaders(tc.etag))
		expectDaemonAI503(status, hdr, body, false, "POST /api/v1/jobs/"+tc.label+"/resume")
	}

	// Unauthenticated resume -> 401; unknown job resume -> 404.
	status, _, body := doDaemonAPI(t, d.id.Endpoint, "", http.MethodPost, "/api/v1/jobs/"+genJob.ID+"/resume", map[string]any{
		"decision":                    "continue",
		"expected_attempt_generation": genJob.AttemptGeneration,
	}, resumeHeaders(genETag))
	Expect(status).To(Equal(http.StatusUnauthorized), string(body))

	status, _, body = doDaemonAPI(t, d.id.Endpoint, token, http.MethodPost, "/api/v1/jobs/"+newUUID()+"/resume", map[string]any{
		"decision":                    "continue",
		"expected_attempt_generation": 1,
	}, resumeHeaders(`"job-missing"`))
	Expect(status).To(Equal(http.StatusNotFound), string(body))

	// Zero provider binary invocations.
	_, err = os.Stat(canaryLog)
	Expect(os.IsNotExist(err)).To(BeTrue(), "provider binary must never be invoked while settling pending AI/scan jobs under AI OFF")

	// Clean daemon shutdown (exit 0) confirms zero accounting-error leaks.
	cli(t, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
	d.wait(t)

	// Zero data loss & pin verification directly against SQLite and object store after clean shutdown.
	assertZeroSchedulerRows(t, s.DataDir)

	db, err = sql.Open("sqlite", dbPath)
	Expect(err).NotTo(HaveOccurred())
	var attState, attResultHash string
	Expect(db.QueryRow(`SELECT state, result_hash FROM provider_attempts WHERE attempt_id=?`, attContID).Scan(&attState, &attResultHash)).To(Succeed())
	Expect(attState).To(Equal("result_saved"))
	Expect(attResultHash).To(Equal(savedObj.Hash))

	var savedPinCount int
	Expect(db.QueryRow(`SELECT count(*) FROM object_pins WHERE owner_kind='provider_attempt' AND owner_id=? AND content_hash=?`, attContID, savedObj.Hash).Scan(&savedPinCount)).To(Succeed())
	Expect(savedPinCount).To(Equal(1), "saved provider attempt pin must remain intact under AI OFF")

	var cancelledScanPinCount int
	Expect(db.QueryRow(`SELECT count(*) FROM object_pins WHERE owner_kind='job' AND owner_id=?`, cancellingScanID).Scan(&cancelledScanPinCount)).To(Succeed())
	Expect(cancelledScanPinCount).To(Equal(0), "cancelled scan job must release its pins on ConfirmStop")
	Expect(db.Close()).To(Succeed())

	// Reopen foundation store and confirm saved continuation object bytes match byte-for-byte.
	verifyWriter, err := service.OpenWriter(s)
	Expect(err).NotTo(HaveOccurred())
	verifyStore := foundation.New(nil)
	_, closeVerify, err := verifyStore.Prepare(ctx, verifyWriter.Profile)
	Expect(err).NotTo(HaveOccurred())
	var gotBytes []byte
	Expect(verifyStore.Read(ctx, savedObj, domain.Pin{Kind: "test_verify", OwnerID: newUUID()}, func(r io.ReadSeeker) error {
		var readErr error
		gotBytes, readErr = io.ReadAll(r)
		return readErr
	})).To(Succeed())
	Expect(string(gotBytes)).To(Equal(savedPayload))
	Expect(closeVerify()).To(Succeed())
	Expect(verifyWriter.Close()).To(Succeed())
})

var _ = It("S2AIOFF03 toggling ai.enabled false -> true -> false via controlled restart updates capabilities, status, routes, and owned-skills without invoking live Codex", Label("persistence"), func() {
	t := GinkgoT()
	s := selection(t)
	profile := initProfile(t, s)
	canaryBin, canaryLog := createCanaryProviderBinary(t)

	d := startDaemon(t, s, availablePort(t), "--provider-binary", canaryBin)
	_, token := bootstrapOwnerCLI(t, s, d.id.Endpoint, "ai-toggle owner")

	keyHeader := func() map[string]string {
		k, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		return map[string]string{"Idempotency-Key": k}
	}

	// Capture baseline AI-OFF identity and config revision.
	status, _, caps0Raw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/capabilities", nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(caps0Raw))
	inst0 := d.id.InstanceID

	readConfigRev := func(endpoint string) int64 {
		st, _, raw := doDaemonAPI(t, endpoint, token, http.MethodGet, "/api/v1/configuration", nil, nil)
		Expect(st).To(Equal(http.StatusOK), string(raw))
		var env struct {
			Data struct {
				ConfigRevision int64 `json:"config_revision"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(raw, &env)).To(Succeed())
		return env.Data.ConfigRevision
	}

	// 1. Plan & commit ai.enabled: true.
	rev0 := readConfigRev(d.id.Endpoint)
	status, _, planRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodPost, "/api/v1/configuration/plans", map[string]any{
		"scope":                    map[string]any{"kind": "library"},
		"expected_config_revision": rev0,
		"changes":                  map[string]any{"ai": map[string]any{"enabled": true}},
	}, keyHeader())
	Expect(status == http.StatusOK || status == http.StatusCreated).To(BeTrue(), string(planRaw))
	var planEnv struct {
		Data struct {
			PlanID string `json:"plan_id"`
			Impact struct {
				ControlledRestartRequired bool `json:"controlled_restart_required"`
				RequiresConfirmation      bool `json:"requires_confirmation"`
				AI                        struct {
					Enabled bool `json:"enabled"`
					Changed bool `json:"changed"`
				} `json:"ai"`
				MaintenanceSchedule struct {
					SchedulerAvailable bool `json:"scheduler_available"`
				} `json:"maintenance_schedule"`
			} `json:"impact"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(planRaw, &planEnv)).To(Succeed())
	Expect(planEnv.Data.PlanID).NotTo(BeEmpty())
	Expect(planEnv.Data.Impact.ControlledRestartRequired).To(BeTrue())
	Expect(planEnv.Data.Impact.RequiresConfirmation).To(BeTrue())
	Expect(planEnv.Data.Impact.AI.Enabled).To(BeTrue())
	Expect(planEnv.Data.Impact.AI.Changed).To(BeTrue())
	Expect(planEnv.Data.Impact.MaintenanceSchedule.SchedulerAvailable).To(BeTrue())

	status, _, commitRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodPost, "/api/v1/configuration/plans/"+planEnv.Data.PlanID+"/commit", map[string]any{
		"expected_config_revision": rev0,
		"confirmed":                true,
	}, keyHeader())
	Expect(status).To(Equal(http.StatusOK), string(commitRaw))

	// Wait for controlled restart into AI ON.
	id1, caps1 := waitForControlledRestart(t, profile, token, inst0)
	features1 := caps1["features"].(map[string]any)
	for _, key := range []string{"ai", "drafts", "provider", "generation", "questions", "scans", "scheduler", "management_overlays"} {
		Expect(features1).To(HaveKeyWithValue(key, true), "capability %s must be present and true after enabling AI", key)
	}

	// Verify /api/v1/status reflects AI ON and scheduler available.
	status, _, statusOnRaw := doDaemonAPI(t, id1.Endpoint, token, http.MethodGet, "/api/v1/status", nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(statusOnRaw))
	var statusOnEnv struct {
		Data struct {
			Provider struct {
				Enabled             bool `json:"enabled"`
				TransportAvailable  bool `json:"transport_available"`
				GenerationAvailable bool `json:"generation_available"`
				QuestionAvailable   bool `json:"question_available"`
			} `json:"provider"`
			Scheduler struct {
				Available bool `json:"available"`
			} `json:"scheduler"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(statusOnRaw, &statusOnEnv)).To(Succeed())
	Expect(statusOnEnv.Data.Provider.Enabled).To(BeTrue())
	Expect(statusOnEnv.Data.Provider.TransportAvailable).To(BeTrue())
	Expect(statusOnEnv.Data.Provider.GenerationAvailable).To(BeTrue())
	Expect(statusOnEnv.Data.Provider.QuestionAvailable).To(BeTrue())
	Expect(statusOnEnv.Data.Scheduler.Available).To(BeTrue())

	// Verify ALL AI route families come alive on AI ON (none return 503 FEATURE_NOT_READY):
	// providers, overlays, generations, questions, and scans.
	status, _, provRaw := doDaemonAPI(t, id1.Endpoint, token, http.MethodGet, "/api/v1/providers", nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(provRaw))
	Expect(string(provRaw)).To(ContainSubstring(`"unsupported_version"`))

	status, _, topicsRaw := doDaemonAPI(t, id1.Endpoint, token, http.MethodGet, "/api/v1/topic-assignments", nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(topicsRaw))

	probeID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	status, _, genMountedRaw := doDaemonAPI(t, id1.Endpoint, token, http.MethodPost, "/api/v1/generations", map[string]any{}, keyHeader())
	Expect(status).To(Equal(http.StatusBadRequest), "POST /api/v1/generations must be mounted under AI ON: %s", string(genMountedRaw))

	status, _, askPostRaw := doDaemonAPI(t, id1.Endpoint, token, http.MethodPost, "/api/v1/versions/"+probeID+"/questions", map[string]any{}, keyHeader())
	Expect(status).To(Equal(http.StatusBadRequest), "POST /api/v1/versions/{id}/questions must be mounted under AI ON: %s", string(askPostRaw))
	status, _, askGetRaw := doDaemonAPI(t, id1.Endpoint, token, http.MethodGet, "/api/v1/questions/"+probeID, nil, nil)
	Expect(status).To(Equal(http.StatusNotFound), "GET /api/v1/questions/{id} must be mounted under AI ON: %s", string(askGetRaw))

	status, _, scanPostRaw := doDaemonAPI(t, id1.Endpoint, token, http.MethodPost, "/api/v1/scans", map[string]any{}, keyHeader())
	Expect(status).To(Equal(http.StatusBadRequest), "POST /api/v1/scans must be mounted under AI ON: %s", string(scanPostRaw))
	status, _, findingsGetRaw := doDaemonAPI(t, id1.Endpoint, token, http.MethodGet, "/api/v1/jobs/"+probeID+"/findings", nil, nil)
	Expect(status).To(Equal(http.StatusNotFound), "GET /api/v1/jobs/{id}/findings must be mounted under AI ON: %s", string(findingsGetRaw))

	// owned-skills is materialized under AI ON.
	_, err = os.Stat(filepath.Join(s.DataDir, "storage", "owned-skills"))
	Expect(err).NotTo(HaveOccurred(), "owned-skills must be materialized when AI is enabled")

	// S2 N-01 positive control: under AI ON, SyncSchedules unconditionally materializes
	// the library schedule row in maintenance_schedules, proving assertZeroSchedulerRows
	// in S2AIOFF01/S2AIOFF02/S2AIOFF04 tests genuine absence of AI-OFF scheduler writes.
	dbPath := filepath.Join(s.DataDir, "storage", "library.sqlite")
	Eventually(func(g Gomega) {
		roDB, openErr := sql.Open("sqlite", "file:"+dbPath+"?mode=ro&_pragma=busy_timeout(5000)")
		g.Expect(openErr).NotTo(HaveOccurred())
		defer roDB.Close()
		var schedCount int
		g.Expect(roDB.QueryRow(`SELECT count(*) FROM maintenance_schedules`).Scan(&schedCount)).To(Succeed())
		g.Expect(schedCount).To(BeNumerically(">", 0), "AI-ON startup must populate maintenance_schedules")
	}, 5*time.Second, 100*time.Millisecond).Should(Succeed())

	// 2. Plan & commit ai.enabled: false -> controlled restart back to AI OFF.
	rev1 := readConfigRev(id1.Endpoint)
	status, _, planOffRaw := doDaemonAPI(t, id1.Endpoint, token, http.MethodPost, "/api/v1/configuration/plans", map[string]any{
		"scope":                    map[string]any{"kind": "library"},
		"expected_config_revision": rev1,
		"changes":                  map[string]any{"ai": map[string]any{"enabled": false}},
	}, keyHeader())
	Expect(status == http.StatusOK || status == http.StatusCreated).To(BeTrue(), string(planOffRaw))
	var planOffEnv struct {
		Data struct {
			PlanID string `json:"plan_id"`
			Impact struct {
				ControlledRestartRequired bool `json:"controlled_restart_required"`
				AI                        struct {
					Enabled bool `json:"enabled"`
					Changed bool `json:"changed"`
				} `json:"ai"`
				MaintenanceSchedule struct {
					SchedulerAvailable bool   `json:"scheduler_available"`
					Reason             string `json:"reason"`
				} `json:"maintenance_schedule"`
			} `json:"impact"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(planOffRaw, &planOffEnv)).To(Succeed())
	Expect(planOffEnv.Data.Impact.ControlledRestartRequired).To(BeTrue())
	Expect(planOffEnv.Data.Impact.AI.Enabled).To(BeFalse())
	Expect(planOffEnv.Data.Impact.AI.Changed).To(BeTrue())
	Expect(planOffEnv.Data.Impact.MaintenanceSchedule.SchedulerAvailable).To(BeFalse())
	Expect(planOffEnv.Data.Impact.MaintenanceSchedule.Reason).To(Equal("ai_disabled"))

	status, _, commitOffRaw := doDaemonAPI(t, id1.Endpoint, token, http.MethodPost, "/api/v1/configuration/plans/"+planOffEnv.Data.PlanID+"/commit", map[string]any{
		"expected_config_revision": rev1,
		"confirmed":                true,
	}, keyHeader())
	Expect(status).To(Equal(http.StatusOK), string(commitOffRaw))

	id2, caps2 := waitForControlledRestart(t, profile, token, id1.InstanceID)
	features2 := caps2["features"].(map[string]any)
	for _, key := range []string{"ai", "provider", "generation", "questions", "scans", "scheduler", "management_overlays"} {
		Expect(features2).To(HaveKeyWithValue(key, false), "capability %s must be present and false after disabling AI", key)
	}
	Expect(features2).To(HaveKeyWithValue("drafts", true))

	// AI routes fail closed again with reason: ai_disabled after returning to AI OFF.
	status, hdr, body := doDaemonAPI(t, id2.Endpoint, token, http.MethodGet, "/api/v1/providers", nil, nil)
	expectDaemonAI503(status, hdr, body, false, "post-toggle-off GET /api/v1/providers")
	status, hdr, body = doDaemonAPI(t, id2.Endpoint, token, http.MethodGet, "/api/v1/topic-assignments", nil, nil)
	expectDaemonAI503(status, hdr, body, false, "post-toggle-off GET /api/v1/topic-assignments")
	status, hdr, body = doDaemonAPI(t, id2.Endpoint, token, http.MethodPost, "/api/v1/scans", map[string]any{}, keyHeader())
	expectDaemonAI503(status, hdr, body, false, "post-toggle-off POST /api/v1/scans")

	// Zero live provider invocations throughout the entire false -> true -> false roundtrip.
	_, err = os.Stat(canaryLog)
	Expect(os.IsNotExist(err)).To(BeTrue(), "canary binary must never be executed")

	cli(t, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
	d.wait(t)
})

var _ = It("S2AIOFF04 pre-S1 SQLite configuration missing the ai key boots safely into AI OFF with zero spawns and no-op explicit false commit", Label("persistence"), func() {
	t := GinkgoT()
	ctx := context.Background()
	s := selection(t)
	profile := initProfile(t, s)
	canaryBin, canaryLog := createCanaryProviderBinary(t)

	// Prepare storage offline and remove the top-level "ai" key from the stored
	// config_revisions row to simulate a pre-S1 library database on upgrade.
	writer, err := service.OpenWriter(s)
	Expect(err).NotTo(HaveOccurred())
	Expect(writer.PrepareStorageBootstrap(nil)).To(Succeed())
	store := foundation.New(nil)
	_, closeStore, err := store.Prepare(ctx, writer.Profile)
	Expect(err).NotTo(HaveOccurred())
	Expect(writer.MarkStorageReady(nil)).To(Succeed())
	Expect(closeStore()).To(Succeed())
	Expect(writer.Close()).To(Succeed())

	dbPath := filepath.Join(s.DataDir, "storage", "library.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	Expect(err).NotTo(HaveOccurred())
	var rev int64
	var rawCfg []byte
	Expect(db.QueryRow(`SELECT config_revision, validated_json FROM config_revisions ORDER BY config_revision DESC LIMIT 1`).Scan(&rev, &rawCfg)).To(Succeed())
	var cfgDoc map[string]any
	Expect(json.Unmarshal(rawCfg, &cfgDoc)).To(Succeed())
	delete(cfgDoc, "ai")
	stripped, err := json.Marshal(cfgDoc)
	Expect(err).NotTo(HaveOccurred())
	_, err = db.Exec(`UPDATE config_revisions SET validated_json = ? WHERE config_revision = ?`, stripped, rev)
	Expect(err).NotTo(HaveOccurred())

	var verifyRaw []byte
	Expect(db.QueryRow(`SELECT validated_json FROM config_revisions WHERE config_revision = ?`, rev).Scan(&verifyRaw)).To(Succeed())
	var verifyDoc map[string]any
	Expect(json.Unmarshal(verifyRaw, &verifyDoc)).To(Succeed())
	Expect(verifyDoc).NotTo(HaveKey("ai"), "stored SQLite configuration row must omit ai before daemon boot")
	Expect(db.Close()).To(Succeed())

	// Boot the real daemon with canary --provider-binary against the pre-S1 row.
	d := startDaemon(t, s, availablePort(t), "--provider-binary", canaryBin)
	_, token := bootstrapOwnerCLI(t, s, d.id.Endpoint, "legacy-sqlite owner")

	// Capabilities: all 7 AI flags false, drafts true.
	status, _, capsRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/capabilities", nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(capsRaw))
	var capsEnv struct {
		Data struct {
			Features map[string]bool `json:"features"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(capsRaw, &capsEnv)).To(Succeed())
	for _, disabled := range []string{"ai", "provider", "generation", "questions", "scans", "scheduler", "management_overlays"} {
		Expect(capsEnv.Data.Features).To(HaveKeyWithValue(disabled, false), "capability %s must default false on pre-S1 config", disabled)
	}
	Expect(capsEnv.Data.Features).To(HaveKeyWithValue("drafts", true))

	// /api/v1/status reports ai_disabled for provider and scheduler.
	status, _, statusRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/status", nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(statusRaw))
	var statusEnv struct {
		Data struct {
			Provider struct {
				Enabled   bool   `json:"enabled"`
				Available bool   `json:"available"`
				Reason    string `json:"reason"`
			} `json:"provider"`
			Scheduler struct {
				Available bool   `json:"available"`
				Reason    string `json:"reason"`
			} `json:"scheduler"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(statusRaw, &statusEnv)).To(Succeed())
	Expect(statusEnv.Data.Provider.Enabled).To(BeFalse())
	Expect(statusEnv.Data.Provider.Available).To(BeFalse())
	Expect(statusEnv.Data.Provider.Reason).To(Equal("ai_disabled"))
	Expect(statusEnv.Data.Scheduler.Available).To(BeFalse())
	Expect(statusEnv.Data.Scheduler.Reason).To(Equal("ai_disabled"))

	// GET /api/v1/providers fails closed with 503 FEATURE_NOT_READY (reason: ai_disabled).
	status, hdr, body := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/providers", nil, nil)
	expectDaemonAI503(status, hdr, body, false, "pre-S1 GET /api/v1/providers")

	// owned-skills and canary log must remain absent.
	_, err = os.Stat(filepath.Join(s.DataDir, "storage", "owned-skills"))
	Expect(os.IsNotExist(err)).To(BeTrue(), "owned-skills must remain absent on pre-S1 AI-OFF boot")
	_, err = os.Stat(canaryLog)
	Expect(os.IsNotExist(err)).To(BeTrue(), "canary binary must never be invoked on pre-S1 AI-OFF boot")

	// Plan & commit explicit {"ai": {"enabled": false}}: no restart, no confirmation requirement, unchanged instance_id.
	status, _, cfgReadRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodGet, "/api/v1/configuration", nil, nil)
	Expect(status).To(Equal(http.StatusOK), string(cfgReadRaw))
	var cfgReadEnv struct {
		Data struct {
			ConfigRevision int64 `json:"config_revision"`
			Configuration  struct {
				AI struct {
					Enabled bool `json:"enabled"`
				} `json:"ai"`
			} `json:"configuration"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(cfgReadRaw, &cfgReadEnv)).To(Succeed())
	Expect(cfgReadEnv.Data.Configuration.AI.Enabled).To(BeFalse())

	keyHeader := func() map[string]string {
		k, e := service.NewID()
		Expect(e).NotTo(HaveOccurred())
		return map[string]string{"Idempotency-Key": k}
	}

	status, _, planRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodPost, "/api/v1/configuration/plans", map[string]any{
		"scope":                    map[string]any{"kind": "library"},
		"expected_config_revision": cfgReadEnv.Data.ConfigRevision,
		"changes":                  map[string]any{"ai": map[string]any{"enabled": false}},
	}, keyHeader())
	Expect(status == http.StatusOK || status == http.StatusCreated).To(BeTrue(), string(planRaw))
	var planEnv struct {
		Data struct {
			PlanID string `json:"plan_id"`
			Impact struct {
				ControlledRestartRequired bool `json:"controlled_restart_required"`
				RequiresConfirmation      bool `json:"requires_confirmation"`
				AI                        struct {
					Enabled bool `json:"enabled"`
					Changed bool `json:"changed"`
				} `json:"ai"`
			} `json:"impact"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(planRaw, &planEnv)).To(Succeed())
	Expect(planEnv.Data.PlanID).NotTo(BeEmpty())
	Expect(planEnv.Data.Impact.ControlledRestartRequired).To(BeFalse())
	Expect(planEnv.Data.Impact.RequiresConfirmation).To(BeFalse())
	Expect(planEnv.Data.Impact.AI.Enabled).To(BeFalse())
	Expect(planEnv.Data.Impact.AI.Changed).To(BeFalse())

	status, _, commitRaw := doDaemonAPI(t, d.id.Endpoint, token, http.MethodPost, "/api/v1/configuration/plans/"+planEnv.Data.PlanID+"/commit", map[string]any{
		"expected_config_revision": cfgReadEnv.Data.ConfigRevision,
		"confirmed":                true,
	}, keyHeader())
	Expect(status).To(Equal(http.StatusOK), string(commitRaw))
	var commitEnv struct {
		Data struct {
			ConfigRevision int64 `json:"config_revision"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(commitRaw, &commitEnv)).To(Succeed())
	Expect(commitEnv.Data.ConfigRevision).To(Equal(cfgReadEnv.Data.ConfigRevision + 1))

	verifyCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	idAfter, err := service.ReadDiscovery(profile)
	Expect(err).NotTo(HaveOccurred())
	verifiedAfter, err := localcontrol.Verify(verifyCtx, profile, idAfter)
	Expect(err).NotTo(HaveOccurred())
	Expect(verifiedAfter.InstanceID).To(Equal(d.id.InstanceID), "explicit ai.enabled=false on pre-S1 config must not trigger restart")

	_, err = os.Stat(canaryLog)
	Expect(os.IsNotExist(err)).To(BeTrue(), "canary binary must never be invoked")

	cli(t, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
	d.wait(t)

	assertZeroSchedulerRows(t, s.DataDir)
})
