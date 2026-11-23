package readerfacade

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestRetentionNativeOperationsAndPassiveBoundaries(t *testing.T) {
	var seenPaths []string
	var seenPassive []string
	var seenIdemKey string
	var seenReconcileBody map[string]any

	service, daemon, _ := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch r.URL.Path {
		case "/api/v1/retention/eligibility":
			seenPaths = append(seenPaths, r.URL.RequestURI())
			seenPassive = append(seenPassive, r.Header.Get("Haeryong-Passive-Read"))
			dataReply(w, 200, map[string]any{
				"status": map[string]any{
					"available":          true,
					"auto_purge_enabled": false,
					"owner_confirmed":    false,
					"config_revision":    2,
				},
				"categories":              []any{},
				"protected_trees":         map[string]any{"policy": "indefinite_protected", "total_count": 0, "classes": []any{}},
				"unavailable_retirements": []any{},
			})
			return true
		case "/api/v1/retention/audit":
			seenPaths = append(seenPaths, r.URL.RequestURI())
			seenPassive = append(seenPassive, r.Header.Get("Haeryong-Passive-Read"))
			dataReply(w, 200, map[string]any{
				"items":       []any{},
				"next_cursor": nil,
			})
			return true
		case "/api/v1/retention/reconcile-clock":
			seenPaths = append(seenPaths, r.URL.RequestURI())
			seenIdemKey = r.Header.Get("Idempotency-Key")
			_ = json.NewDecoder(r.Body).Decode(&seenReconcileBody)
			dataReply(w, 200, map[string]any{
				"reconciled":      true,
				"was_paused":      true,
				"config_revision": 2,
				"reconciled_at":   "2026-11-23T00:00:00Z",
				"reconciled_by":   "owner-1",
				"clock_paused":    false,
				"disposed_runs":   1,
				"operation_id":    seenIdemKey,
			})
			return true
		default:
			return false
		}
	})

	before := len(daemon.seen())
	// Reject unknown fields or null payloads before HTTP.
	for _, tc := range []struct {
		op      string
		payload string
	}{
		{"retentionEligibility", `{"extra":true}`},
		{"retentionAudit", `{"unknown":"x"}`},
		{"retentionAudit", `{"limit":null}`},
		{"retentionReconcileClock", `{"expected_config_revision":2,"confirmed":true}`},
		{"retentionReconcileClock", `{"expected_config_revision":2,"confirmed":true,"operation_id":""}`},
		{"retentionReconcileClock", `{"expected_config_revision":2,"confirmed":true,"operation_id":"op-1","passive":true}`},
		{"retentionReconcileClock", `{"expected_config_revision":2,"confirmed":true,"operation_id":"op-1","extra":1}`},
	} {
		err := invokeFail(t, service, tc.op, tc.payload)
		if err.Status != 400 || err.Code != "NATIVE_PAYLOAD_INVALID" {
			t.Fatalf("%s(%s): expected 400 NATIVE_PAYLOAD_INVALID, got %+v", tc.op, tc.payload, err)
		}
	}
	if len(daemon.seen()) != before {
		t.Fatalf("invalid retention native payloads reached HTTP: before=%d after=%d", before, len(daemon.seen()))
	}

	// Active and passive reads.
	invokeOK(t, service, "retentionEligibility", `{}`)
	invokeOK(t, service, "retentionEligibility", `{"passive":true}`)
	invokeOK(t, service, "retentionAudit", `{"category":"trash","limit":10,"passive":true}`)

	// Receipt-backed reconcile-clock write forwards Idempotency-Key and closed body.
	raw := invokeOK(t, service, "retentionReconcileClock", `{"expected_config_revision":2,"confirmed":true,"operation_id":"11111111-1111-4111-8111-111111111111"}`)
	decisionMap, ok := raw.(map[string]any)
	if !ok || decisionMap["kind"] != "committed" {
		t.Fatalf("expected committed decision result, got %#v", raw)
	}
	if seenIdemKey != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("expected Idempotency-Key forwarded, got %q", seenIdemKey)
	}
	if seenReconcileBody["confirmed"] != true || seenReconcileBody["expected_config_revision"] != float64(2) {
		t.Fatalf("unexpected reconcile body: %#v", seenReconcileBody)
	}
	if len(seenPassive) != 3 || seenPassive[0] != "" || seenPassive[1] != "1" || seenPassive[2] != "1" {
		t.Fatalf("unexpected passive headers: %#v", seenPassive)
	}
	if len(seenPaths) != 4 || seenPaths[2] != "/api/v1/retention/audit?category=trash&limit=10" {
		t.Fatalf("unexpected forwarded paths: %#v", seenPaths)
	}
}
