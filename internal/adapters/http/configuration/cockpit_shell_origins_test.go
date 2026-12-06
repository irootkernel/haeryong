package configuration_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	httpconfig "haeryong.local/haeryong/internal/adapters/http/configuration"
	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/testutil/portband"
)

var _ = It("T-016-03 refuses shell_origins plans and commits over Cockpit without leaking receipts or events while permitting TCP owner bearer", Label("integration"), func() {
	t := GinkgoT()
	store, authSvc, token := ownerProfile(t)
	authSvc.GuardConfigurationReceipt = appconfig.GuardRegistryReceipt
	cfgCore := appconfig.New(store, authSvc, nil)
	cfgHandler := httpconfig.New(cfgCore)

	tcpHandler, err := httpauth.New(authSvc, httpauth.Policy{
		Hosts:   []string{"127.0.0.1:9270"},
		Origins: []string{"http://127.0.0.1:9270"},
	}, cfgHandler)
	Expect(err).NotTo(HaveOccurred())

	cockpitHandler, err := httpauth.NewCockpit(authSvc, tcpHandler, "inst-cockpit-cfg", "0.1.0", nil)
	Expect(err).NotTo(HaveOccurred())

	newID := func() string {
		id, e := service.NewID()
		Expect(e).NotTo(HaveOccurred())
		return id
	}

	callTCP := func(method, path string, body any, headers map[string]string) (int, map[string]any) {
		var rdr *bytes.Reader
		if body != nil {
			raw, e := json.Marshal(body)
			Expect(e).NotTo(HaveOccurred())
			rdr = bytes.NewReader(raw)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, "http://127.0.0.1:9270"+path, rdr)
		req.Host = "127.0.0.1:9270"
		req.Header.Set("Origin", "http://127.0.0.1:9270")
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		tcpHandler.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	callCockpit := func(method, path string, body any, headers map[string]string) (int, map[string]any) {
		var rdr *bytes.Reader
		if body != nil {
			raw, e := json.Marshal(body)
			Expect(e).NotTo(HaveOccurred())
			rdr = bytes.NewReader(raw)
		} else {
			rdr = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, "http://localhost"+path, rdr)
		req.Host = "localhost"
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		cockpitHandler.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}

	getConfig := func() map[string]any {
		code, env := callTCP(http.MethodGet, "/api/v1/configuration", nil, nil)
		Expect(code).To(Equal(http.StatusOK))
		return env["data"].(map[string]any)
	}

	// Ordinary non-shell_origins plan and commit succeed over Cockpit.
	cur := getConfig()
	ordinaryBody := map[string]any{
		"scope":                    map[string]any{"kind": "library"},
		"expected_config_revision": cur["config_revision"],
		"changes":                  map[string]any{"security": map[string]any{"remember_device_default": false}},
	}
	code, ordPlanEnv := callCockpit(http.MethodPost, "/api/v1/configuration/plans", ordinaryBody, map[string]string{"Idempotency-Key": newID()})
	Expect(code).To(Equal(http.StatusOK), fmt.Sprint(ordPlanEnv))
	ordPlan := ordPlanEnv["data"].(map[string]any)
	Expect(ordPlan["impact"].(map[string]any)).NotTo(HaveKey("shell_origins"))
	code, _ = callCockpit(http.MethodPost, fmt.Sprintf("/api/v1/configuration/plans/%s/commit", ordPlan["plan_id"]), map[string]any{
		"expected_config_revision": ordPlan["base_config_revision"],
		"confirmed":                true,
	}, nil)
	Expect(code).To(Equal(http.StatusOK))

	// A plan touching shell_origins is refused over Cockpit with 403 FORBIDDEN and zero receipt/event side effects.
	shellPort := portband.MustPort(t)
	shell := map[string]any{
		"origin":                fmt.Sprintf("http://127.0.0.1:%d", shellPort),
		"scope":                 "local",
		"reader_route_template": "/documents/{document_id}/versions/{version_id}",
	}
	before := getConfig()
	code, pollBefore := callTCP(http.MethodGet, "/api/v1/events?transport=poll", nil, nil)
	Expect(code).To(Equal(http.StatusOK))
	cursor := pollBefore["data"].(map[string]any)["next_cursor"].(string)

	mixed := map[string]any{
		"scope":                    map[string]any{"kind": "library"},
		"expected_config_revision": before["config_revision"],
		"changes": map[string]any{
			"shell_origins": []any{shell},
			"security":      map[string]any{"remember_device_default": true},
		},
	}
	planKey, commitAlias := newID(), newID()
	code, failEnv := callCockpit(http.MethodPost, "/api/v1/configuration/plans", mixed, map[string]string{"Idempotency-Key": planKey})
	Expect(code).To(Equal(http.StatusForbidden))
	Expect(failEnv["error"].(map[string]any)["code"]).To(Equal("FORBIDDEN"))
	code, _ = callCockpit(http.MethodGet, "/api/v1/operations/"+planKey, nil, nil)
	Expect(code).To(Equal(http.StatusNotFound))
	Expect(getConfig()).To(Equal(before))

	// TCP owner bearer creates the shell_origins plan; Cockpit cannot replay the plan or commit it.
	code, localPlanEnv := callTCP(http.MethodPost, "/api/v1/configuration/plans", mixed, map[string]string{"Idempotency-Key": planKey})
	Expect(code).To(Equal(http.StatusOK))
	localPlan := localPlanEnv["data"].(map[string]any)
	Expect(localPlan["impact"].(map[string]any)["shell_origins"]).To(Equal(map[string]any{
		"before": []any{},
		"after":  []any{shell},
	}))

	code, failEnv = callCockpit(http.MethodPost, "/api/v1/configuration/plans", mixed, map[string]string{"Idempotency-Key": planKey})
	Expect(code).To(Equal(http.StatusForbidden))
	Expect(failEnv["error"].(map[string]any)["code"]).To(Equal("FORBIDDEN"))

	commitRoute := fmt.Sprintf("/api/v1/configuration/plans/%s/commit", localPlan["plan_id"])
	commitBody := map[string]any{
		"expected_config_revision": localPlan["base_config_revision"],
		"confirmed":                true,
	}
	code, failEnv = callCockpit(http.MethodPost, commitRoute, commitBody, map[string]string{"Idempotency-Key": commitAlias})
	Expect(code).To(Equal(http.StatusForbidden))
	Expect(failEnv["error"].(map[string]any)["code"]).To(Equal("FORBIDDEN"))
	code, _ = callTCP(http.MethodGet, "/api/v1/operations/"+commitAlias, nil, nil)
	Expect(code).To(Equal(http.StatusNotFound))
	code, _ = callTCP(http.MethodGet, fmt.Sprintf("/api/v1/operations/%s", localPlan["plan_id"]), nil, nil)
	Expect(code).To(Equal(http.StatusNotFound))
	Expect(getConfig()).To(Equal(before))
	code, pollAfterRefusal := callTCP(http.MethodGet, "/api/v1/events?transport=poll", nil, map[string]string{"Last-Event-ID": cursor})
	Expect(code).To(Equal(http.StatusOK))
	Expect(pollAfterRefusal["data"].(map[string]any)["next_cursor"]).To(Equal(cursor))

	// TCP owner bearer commits the shell_origins plan; Cockpit still cannot replay commit or read receipts.
	code, appliedEnv := callTCP(http.MethodPost, commitRoute, commitBody, map[string]string{"Idempotency-Key": commitAlias})
	Expect(code).To(Equal(http.StatusOK))
	applied := appliedEnv["data"]
	Expect(getConfig()["configuration"].(map[string]any)["shell_origins"]).To(Equal([]any{shell}))
	code, replayEnv := callTCP(http.MethodPost, commitRoute, commitBody, nil)
	Expect(code).To(Equal(http.StatusOK))
	Expect(replayEnv["data"]).To(Equal(applied))

	for _, hdrs := range []map[string]string{nil, {"Idempotency-Key": commitAlias}} {
		code, failEnv = callCockpit(http.MethodPost, commitRoute, commitBody, hdrs)
		Expect(code).To(Equal(http.StatusForbidden))
		Expect(failEnv["error"].(map[string]any)["code"]).To(Equal("FORBIDDEN"))
	}
	for _, receipt := range []string{planKey, commitAlias, localPlan["plan_id"].(string)} {
		code, failEnv = callCockpit(http.MethodGet, "/api/v1/operations/"+receipt, nil, nil)
		Expect(code).To(Equal(http.StatusForbidden))
		Expect(failEnv["error"].(map[string]any)["code"]).To(Equal("FORBIDDEN"))
	}
})
