package readerfacade

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestT06REPORTClosedNamedReadsRetainPassiveAuthority(t *testing.T) {
	id := "11111111-2222-4333-8444-555555555555"
	calls := 0
	s, _, _ := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/v1/jobs/"+id+"/maintenance-report" && r.URL.Path != "/api/v1/jobs/"+id+"/members" && r.URL.Path != "/api/v1/jobs/"+id+"/items" {
			return false
		}
		calls++
		if r.Method != "GET" || r.Header.Get("Haeryong-Passive-Read") != "1" || r.Header.Get("Authorization") != "Bearer test-owner-credential" {
			t.Error("wrong method or current passive credential authority")
		}
		if r.URL.Path == "/api/v1/jobs/"+id+"/members" && r.URL.Query().Get("impact") != "reviewed" {
			t.Error("lost reviewed filter")
		}
		dataReply(w, 200, map[string]any{"provider_attempts": 3, "usage": nil, "items": []any{}, "next_cursor": nil})
		return true
	})
	for op, body := range map[string]string{"jobMaintenanceReport": `{"job_id":"` + id + `","passive":true}`, "jobMembersList": `{"job_id":"` + id + `","impact":"reviewed","cursor":"opaque+value","passive":true}`, "jobItemsList": `{"job_id":"` + id + `","cursor":"opaque+value","passive":true}`} {
		if _, e := s.invoke(op, json.RawMessage(body)); e != nil {
			t.Fatal(op, e)
		}
	}
	if calls != 3 {
		t.Fatal("missing read operations", calls)
	}
	for _, v := range []struct{ op, body string }{{"jobMaintenanceReport", `{"job_id":"` + id + `","cursor":"x"}`}, {"jobItemsList", `{"job_id":"` + id + `","impact":"reviewed"}`}, {"jobMembersList", `{"job_id":"` + id + `","impact":"other"}`}, {"jobMembersList", `{"job_id":"` + id + `","cursor":null}`}, {"jobItemsList", `{"job_id":"` + id + `","url":"http://elsewhere"}`}, {"jobMembersList", `{"job_id":"` + id + `","job_id":"` + id + `"}`}} {
		if _, e := s.invoke(v.op, json.RawMessage(v.body)); e == nil || e.Code != "NATIVE_PAYLOAD_INVALID" {
			t.Fatal("invalid read reached transport", v, e)
		}
	}
	if calls != 3 {
		t.Fatal("invalid read dispatched", calls)
	}
}
