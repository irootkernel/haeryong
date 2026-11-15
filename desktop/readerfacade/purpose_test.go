package readerfacade

import (
	"net/http"
	"testing"
)

func TestPurposeDiscoveryClosedNativeAndHTTPPresence(t *testing.T) {
	for _, operation := range []string{"search", "listDocuments"} {
		t.Run(operation, func(t *testing.T) {
			calls := 0
			service, daemon, _ := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
				if r.URL.Path != "/api/v1/documents" && r.URL.Path != "/api/v1/search" {
					return false
				}
				calls++
				if !r.URL.Query().Has("document_purpose") {
					t.Fatal("supplied purpose lost")
				}
				switch r.URL.Query().Get("document_purpose") {
				case "plan", "result_report", "decision_request", "investigation", "explanation", "unclassified":
					dataReply(w, 200, map[string]any{"items": []any{}})
				case "":
					w.Header().Set("Content-Type", "application/json")
					w.WriteHeader(400)
					w.Write([]byte(`{"error":{"code":"INVALID_REQUEST","retryable":false,"details":{"reason":"unknown_duplicate_or_empty_query"}}}`))
				default:
					t.Fatal("wrong selector")
				}
				return true
			})
			before := len(daemon.seen())
			for _, payload := range []string{`{"document_purpose":null}`, `{"document_purpose":1}`, `{"document_purpose":[]}`, `{"document_purpose":"plan","extra":true}`} {
				err := invokeFail(t, service, operation, payload)
				if err.Status != 400 || err.Code != "NATIVE_PAYLOAD_INVALID" {
					t.Fatal("invalid supplied selection admitted", err)
				}
			}
			if len(daemon.seen()) != before {
				t.Fatal("invalid native shape reached HTTP")
			}
			for _, purpose := range []string{"plan", "result_report", "decision_request", "investigation", "explanation", "unclassified"} {
				invokeOK(t, service, operation, `{"document_purpose":"`+purpose+`"}`)
			}
			if err := invokeFail(t, service, operation, `{"document_purpose":""}`); err.Status != 400 || err.Code != "INVALID_REQUEST" {
				t.Fatal("empty selector broadened", err)
			}
			if calls != 7 {
				t.Fatal("wrong forwarded membership", calls)
			}
		})
	}
}
