package readerfacade

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const previewDraft = "10000000-0000-4000-8000-000000000001"
const previewSession = "20000000-0000-4000-8000-000000000001"
const previewKey = "30000000-0000-4000-8000-000000000001"
const previewChannel = "opaque-candidate-channel-not-a-published-version"
const previewPage = "pages/first.html"

func previewETag() string { return "\"draft-" + strings.Repeat("a", 64) + "\"" }
func previewCreate() string {
	return string(jsonBody(map[string]any{"draft_id": previewDraft, "page_path": previewPage,
		"etag": previewETag(), "operation_id": previewKey}))
}
func previewSessionPayload() string {
	return string(jsonBody(map[string]any{"draft_id": previewDraft, "session_id": previewSession}))
}
func previewSessionView() map[string]any {
	return map[string]any{"draft_id": previewDraft, "session_id": previewSession, "revision": 7,
		"version_id": previewChannel, "page_path": previewPage, "handoff": "fixture-one-use-handoff"}
}
func previewRoute() string { return "/api/v1/drafts/" + previewDraft + "/render-sessions" }

type previewRows struct {
	mu   sync.Mutex
	rows []map[string]any
}

func observePreview(s *ReaderService) *previewRows {
	r := &previewRows{}
	s.SetDiagnostics(func(row map[string]any) {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.rows = append(r.rows, row)
	})
	return r
}
func (r *previewRows) event(name string) []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	result := []map[string]any{}
	for _, row := range r.rows {
		if row["event"] == name {
			result = append(result, row)
		}
	}
	return result
}
func assertPreviewTuple(t *testing.T, row map[string]any, status int, method string) {
	t.Helper()
	if row["resource_kind"] != "draft" || row["draft_id"] != previewDraft ||
		row["session_id"] != previewSession || row["revision"] != int64(7) ||
		row["candidate_channel_id"] != previewChannel || row["status"] != status || row["method"] != method {
		t.Fatalf("wrong observed tuple/status/method: %#v", row)
	}
}

func TestDraftPreviewClosedRoutesAndExplicitClose(t *testing.T) {
	s, daemon, _ := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/drafts/") {
			return false
		}
		if r.Header.Get("Authorization") != "Bearer test-owner-credential" {
			t.Error("Go-held fake owner authority not forwarded")
		}
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/v1/drafts/"+previewDraft+"/files":
			if r.URL.Query().Get("revision") != "7" || r.URL.Query().Get("cursor") != "opaque+cursor/one" {
				t.Error("exact revision/cursor lost")
			}
			dataReply(w, 200, map[string]any{"items": []any{}, "next_cursor": nil, "etag": "\"files\""})
		case r.Method == "POST" && r.URL.Path == previewRoute():
			var body map[string]any
			json.NewDecoder(r.Body).Decode(&body)
			if len(body) != 1 || body["page_path"] != previewPage ||
				r.Header.Get("If-Match") != previewETag() || r.Header.Get("Idempotency-Key") != previewKey {
				t.Error("closed body/key/strong ETag changed")
			}
			dataReply(w, 201, previewSessionView())
		case r.Method == "POST" && r.URL.Path == previewRoute()+"/"+previewSession+"/renew":
			w.WriteHeader(204)
		case r.Method == "DELETE" && r.URL.Path == previewRoute()+"/"+previewSession:
			w.WriteHeader(204)
		default:
			t.Error("unexpected draft route", r.Method, r.URL.Path)
			w.WriteHeader(404)
		}
		return true
	})
	rows := observePreview(s)
	invokeOK(t, s, "draftFiles", string(jsonBody(map[string]any{"draft_id": previewDraft, "revision": 7, "cursor": "opaque+cursor/one"})))
	view := invokeOK(t, s, "draftRenderSessionCreate", previewCreate()).(map[string]any)
	if view["version_id"] != previewChannel || view["handoff"] != "fixture-one-use-handoff" {
		t.Fatal("opaque channel or normal one-use handoff changed")
	}
	invokeOK(t, s, "draftRenderSessionRenew", previewSessionPayload())
	invokeOK(t, s, "draftRenderSessionClose", previewSessionPayload())
	s.CloseOwned()
	assertPreviewTuple(t, rows.event("draftRenderSessionCreate")[0], 201, "POST")
	assertPreviewTuple(t, rows.event("draftRenderSessionClose")[0], 204, "DELETE")
	window := rows.event("windowClose")
	if len(window) != 1 || len(window[0]["rows"].([]map[string]any)) != 0 {
		t.Fatal("explicit close must leave an actual empty window-close row list")
	}
	closed := 0
	for _, request := range daemon.seen() {
		if strings.Contains(request, "/versions/"+previewChannel) {
			t.Fatal("candidate channel used as a published Reader locator")
		}
		if request == "DELETE "+previewRoute()+"/"+previewSession {
			closed++
		}
	}
	if closed != 1 {
		t.Fatal("window close repeated an already successful explicit close", closed)
	}
}

func TestDraftPreviewClosedPayloadRefusals(t *testing.T) {
	s, daemon, _ := newReaderFixture(t, nil)
	valid := previewCreate()
	cases := []struct{ name, operation, payload string }{
		{"list_missing_revision", "draftFiles", string(jsonBody(map[string]any{"draft_id": previewDraft}))},
		{"list_zero_revision", "draftFiles", string(jsonBody(map[string]any{"draft_id": previewDraft, "revision": 0}))},
		{"list_fractional_revision", "draftFiles", fmt.Sprintf("{\"draft_id\":%q,\"revision\":1.5}", previewDraft)},
		{"list_path_is_not_allowed", "draftFiles", string(jsonBody(map[string]any{"draft_id": previewDraft, "revision": 7, "path": ""}))},
		{"file_cursor_is_not_allowed", "draftFile", string(jsonBody(map[string]any{"draft_id": previewDraft, "revision": 7, "path": previewPage, "cursor": ""}))},
		{"file_traversal", "draftFile", string(jsonBody(map[string]any{"draft_id": previewDraft, "revision": 7, "path": "../outside"}))},
		{"file_absolute", "draftFile", string(jsonBody(map[string]any{"draft_id": previewDraft, "revision": 7, "path": "/outside"}))},
		{"create_weak_etag", "draftRenderSessionCreate", strings.Replace(valid, "draft-", "weak-draft-", 1)},
		{"create_duplicate_key", "draftRenderSessionCreate", strings.TrimSuffix(valid, "}") + ",\"operation_id\":\"" + previewKey + "\"}"},
		{"create_arbitrary_url", "draftRenderSessionCreate", strings.TrimSuffix(valid, "}") + ",\"url\":\"http://outside.invalid\"}"},
		{"renew_unknown_field", "draftRenderSessionRenew", strings.TrimSuffix(previewSessionPayload(), "}") + ",\"method\":\"DELETE\"}"},
		{"close_missing_session", "draftRenderSessionClose", string(jsonBody(map[string]any{"draft_id": previewDraft}))},
		{"close_null_session", "draftRenderSessionClose", string(jsonBody(map[string]any{"draft_id": previewDraft, "session_id": nil}))},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			before := len(daemon.seen())
			if e := invokeFail(t, s, c.operation, c.payload); e.Status != 400 || e.Code != "NATIVE_PAYLOAD_INVALID" {
				t.Fatal("wrong closed-payload error", e)
			}
			if len(daemon.seen()) != before {
				t.Fatal("invalid payload reached the adapter")
			}
		})
	}
	before := len(daemon.seen())
	if e := invokeFail(t, s, "draftRenderSessionClose", previewSessionPayload()); e.Status != 404 {
		t.Fatal("unowned tuple should fail nondisclosing", e)
	}
	if len(daemon.seen()) != before {
		t.Fatal("unowned tuple forwarded")
	}
}

func TestDraftPreviewWindowClosePreservesActualMixedMethods(t *testing.T) {
	s, _, _ := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		switch {
		case r.Method == "POST" && r.URL.Path == previewRoute():
			dataReply(w, 201, previewSessionView())
		case r.Method == "DELETE" && r.URL.Path == previewRoute()+"/"+previewSession:
			w.WriteHeader(404)
			w.Write([]byte("{\"error\":{\"code\":\"RENDER_SESSION_NOT_FOUND\",\"retryable\":false}}"))
		case r.Method == "POST" && r.URL.Path == "/api/v1/versions/published-v1/render-sessions":
			dataReply(w, 201, map[string]any{"version_id": "published-v1", "session_id": "published-session"})
		case r.Method == "POST" && r.URL.Path == "/api/v1/versions/published-v1/render-sessions/published-session/close":
			w.WriteHeader(204)
		default:
			return false
		}
		return true
	})
	rows := observePreview(s)
	invokeOK(t, s, "renderSessionOpen", "{\"version_id\":\"published-v1\",\"operation_id\":\"fixture\"}")
	invokeOK(t, s, "draftRenderSessionCreate", previewCreate())
	s.CloseOwned()
	window := rows.event("windowClose")
	got := window[0]["rows"].([]map[string]any)
	if len(got) != 2 || got[0]["method"] != "POST" || got[0]["status"] != 204 {
		t.Fatal("published close changed", got)
	}
	assertPreviewTuple(t, got[1], 404, "DELETE")
	assertPreviewTuple(t, rows.event("draftRenderSessionClose")[0], 404, "DELETE")
}

type previewTransport func(*http.Request) (*http.Response, error)

func (f previewTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDraftPreviewUnknownCloseAndRemoteOpenRemainHonest(t *testing.T) {
	s, _, _ := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "POST" && r.URL.Path == previewRoute() {
			dataReply(w, 201, previewSessionView())
			return true
		}
		return false
	})
	rows := observePreview(s)
	invokeOK(t, s, "draftRenderSessionCreate", previewCreate())
	s.client.Transport = previewTransport(func(*http.Request) (*http.Response, error) {
		return nil, errors.New("controlled fake transport loss")
	})
	if e := invokeFail(t, s, "draftRenderSessionClose", previewSessionPayload()); e.Code != "NETWORK_ERROR" {
		t.Fatal(e)
	}
	assertPreviewTuple(t, rows.event("draftRenderSessionClose")[0], 0, "DELETE")
	s.mu.Lock()
	kept := len(s.draftRenders)
	s.base = "https://remote.invalid"
	s.mu.Unlock()
	if kept != 1 {
		t.Fatal("unknown close was silently retired")
	}
	if e := invokeFail(t, s, "draftRenderSessionCreate", previewCreate()); e.Code != "FEATURE_NOT_READY" {
		t.Fatal("remote native renderer should refuse locally", e)
	}
}

func TestDraftPreviewLateCreateAfterWindowCloseIsCleaned(t *testing.T) {
	arrived, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	s, _, _ := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "POST" && r.URL.Path == previewRoute() {
			close(arrived)
			<-release
			dataReply(w, 201, previewSessionView())
			return true
		}
		if r.Method == "DELETE" && r.URL.Path == previewRoute()+"/"+previewSession {
			w.WriteHeader(204)
			return true
		}
		return false
	})
	rows := observePreview(s)
	done := make(chan map[string]any, 1)
	go func() {
		value, _ := s.Invoke(readerCall{Operation: "draftRenderSessionCreate", Payload: json.RawMessage(previewCreate())})
		done <- value
	}()
	select {
	case <-arrived:
	case <-time.After(3 * time.Second):
		t.Fatal("fake adapter not reached")
	}
	s.CloseOwned()
	once.Do(func() { close(release) })
	select {
	case value := <-done:
		if value["ok"] != false || value["error"].(*wireError).Code != "NATIVE_SESSION_REPLACED" {
			t.Fatal("late candidate was adopted", value)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("late cleanup did not terminate")
	}
	closed := rows.event("draftRenderSessionClose")
	if len(closed) != 1 || closed[0]["reason"] != "late_candidate" {
		t.Fatal("late owned close missing", closed)
	}
	assertPreviewTuple(t, closed[0], 204, "DELETE")
	s.mu.Lock()
	owned := len(s.draftRenders)
	s.mu.Unlock()
	if owned != 0 {
		t.Fatal("retired candidate registered after window close")
	}
}

func TestDraftPreviewFilesStreamIsRevisionGuardedAndNotInline(t *testing.T) {
	body := []byte("controlled file bytes")
	sum := sha256.Sum256(body)
	etag := "\"sha256-" + hex.EncodeToString(sum[:]) + "\""
	var changed atomic.Bool
	s, daemon, _ := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/v1/drafts/"+previewDraft+"/file" {
			return false
		}
		if r.URL.Query().Get("revision") != "7" || r.URL.Query().Get("path") != previewPage {
			t.Error("exact candidate file query lost")
		}
		if r.Method == "HEAD" && changed.Load() {
			w.WriteHeader(412)
			return true
		}
		w.Header().Set("ETag", etag)
		w.Header().Set("Repr-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(sum[:])+":")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		w.Header().Set("Content-Type", "text/html")
		if r.Method == "HEAD" {
			w.WriteHeader(200)
		} else {
			w.Write(body)
		}
		return true
	})
	opened := invokeOK(t, s, "draftFile", string(jsonBody(map[string]any{"draft_id": previewDraft, "revision": 7, "path": previewPage}))).(map[string]any)
	if opened["stream_id"] == nil || opened["validator"] == nil || opened["body"] != nil || opened["url"] != nil || opened["data_b64"] != nil {
		t.Fatal("file open must be an owned verified stream, never inline HTML", opened)
	}
	changed.Store(true)
	e := invokeFail(t, s, "streamRead", string(jsonBody(map[string]any{"stream_id": opened["stream_id"], "max_bytes": len(body)})))
	if e.Status != 412 {
		t.Fatal("replacement did not fence buffered bytes", e)
	}
	for _, request := range daemon.seen() {
		if strings.Contains(request, "/versions/") {
			t.Fatal("draft stream validated through a published version", request)
		}
	}
}

func TestDraftPreviewBlockedReadRechecksAfterCandidateLoss(t *testing.T) {
	body := []byte("late controlled bytes")
	sum := sha256.Sum256(body)
	head, release := make(chan struct{}), make(chan struct{})
	var once, signal sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	var changed atomic.Bool
	s, _, _ := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/v1/drafts/"+previewDraft+"/file" {
			return false
		}
		if r.Method == "HEAD" && changed.Load() {
			w.WriteHeader(412)
			return true
		}
		w.Header().Set("ETag", "\"sha256-"+hex.EncodeToString(sum[:])+"\"")
		w.Header().Set("Repr-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(sum[:])+":")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		w.WriteHeader(200)
		if r.Method == "HEAD" {
			signal.Do(func() { close(head) })
		} else {
			w.(http.Flusher).Flush()
			<-release
			w.Write(body)
		}
		return true
	})
	opened := invokeOK(t, s, "draftFile", string(jsonBody(map[string]any{"draft_id": previewDraft, "revision": 7, "path": previewPage}))).(map[string]any)
	done := make(chan map[string]any, 1)
	go func() {
		value, _ := s.Invoke(readerCall{Operation: "streamRead", Payload: jsonBody(map[string]any{"stream_id": opened["stream_id"], "max_bytes": len(body)})})
		done <- value
	}()
	select {
	case <-head:
	case <-time.After(3 * time.Second):
		t.Fatal("pre-pull HEAD not observed")
	}
	changed.Store(true)
	once.Do(func() { close(release) })
	select {
	case value := <-done:
		if value["ok"] != false || value["error"].(*wireError).Status != 412 {
			t.Fatal("late bytes escaped", value)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("post-read guard did not terminate")
	}
}

func TestNativePickerObservationAndVerifiedDestinationTransfer(t *testing.T) {
	data := []byte("controlled transfer payload")
	hash := sha256.Sum256(data)
	digest := hex.EncodeToString(hash[:])
	s, _, _ := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/v1/drafts/"+previewDraft+"/file" {
			return false
		}
		w.Header().Set("ETag", "\"sha256-"+digest+"\"")
		w.Header().Set("Repr-Digest", "sha-256=:"+base64.StdEncoding.EncodeToString(hash[:])+":")
		w.Header().Set("Content-Length", fmt.Sprint(len(data)))
		if r.Method == "GET" {
			w.Write(data)
		} else {
			w.WriteHeader(200)
		}
		return true
	})
	rows := observePreview(s)
	source, destination := t.TempDir(), t.TempDir()
	if e := os.WriteFile(filepath.Join(source, "result.txt"), data, 0600); e != nil {
		t.Fatal(e)
	}
	s.SetPickerPresenter(&PickerPresenter{
		ChooseSource:      func(string) (string, bool, error) { return source, false, nil },
		ChooseDestination: func(string, string) (string, bool, error) { return destination, false, nil },
	})
	selected := invokeOK(t, s, "chooseImportSource", "{\"mode\":\"directory\"}").(map[string]any)
	invokeOK(t, s, "readSourceRange", string(jsonBody(map[string]any{"handle": selected["handle"], "path": "result.txt", "offset": 0, "length": len(data)})))
	chosen := invokeOK(t, s, "chooseDownloadDestination", "{\"suggested_name\":\"saved.html\",\"mode\":\"directory\"}").(map[string]any)
	stream := invokeOK(t, s, "draftFile", string(jsonBody(map[string]any{"draft_id": previewDraft, "revision": 7, "path": previewPage}))).(map[string]any)
	validator := stream["validator"].(map[string]any)
	if validator["sha256"] != digest || validator["byte_size"] != float64(len(data)) {
		t.Fatal("delivered representation validator differs", validator)
	}
	invokeOK(t, s, "destOpen", string(jsonBody(map[string]any{"handle": chosen["handle"], "intent": map[string]any{"replace": false, "expected": validator}})))
	for {
		chunk := invokeOK(t, s, "streamRead", string(jsonBody(map[string]any{"stream_id": stream["stream_id"], "max_bytes": 4}))).(map[string]any)
		if raw, ok := chunk["data_b64"].(string); ok {
			invokeOK(t, s, "destWrite", string(jsonBody(map[string]any{"handle": chosen["handle"], "bytes_b64": raw})))
		}
		if chunk["eof"] == true {
			break
		}
	}
	closed := invokeOK(t, s, "destClose", string(jsonBody(map[string]any{"handle": chosen["handle"]}))).(map[string]any)
	if closed["published"] != true {
		t.Fatal("verified destination not published", closed)
	}
	actual, e := os.ReadFile(filepath.Join(destination, "saved.html"))
	if e != nil || !bytes.Equal(actual, data) {
		t.Fatal("destination bytes differ", e)
	}
	invokeOK(t, s, "releaseSource", string(jsonBody(map[string]any{"handle": selected["handle"]})))
	if rows.event("pickerSourceSelected")[0]["callback_result"] != "selected" ||
		rows.event("chooseImportSource")[0]["handle"] != selected["handle"] ||
		rows.event("readSourceRange")[0]["bytes_sha256"] != digest {
		t.Fatal("actual selected callback/range identity missing")
	}
	last := rows.event("destClose")[0]
	if last["handle"] != chosen["handle"] || last["verified"] != true || last["bytes_sha256"] != digest {
		t.Fatal("verified transfer receipt not bound", last)
	}
	encoded, _ := json.Marshal(rows.rows)
	for _, secret := range []string{source, destination, string(data), base64.StdEncoding.EncodeToString(data), "test-owner-credential", "result.txt"} {
		if strings.Contains(string(encoded), secret) {
			t.Fatal("private path/bytes/credential entered opt-in receipt")
		}
	}
}

func TestNativePickerObservationLateSelectionDoesNotRegister(t *testing.T) {
	s, _, _ := newReaderFixture(t, nil)
	rows := observePreview(s)
	arrived, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	t.Cleanup(func() { once.Do(func() { close(release) }) })
	source := t.TempDir()
	s.SetPickerPresenter(&PickerPresenter{ChooseSource: func(string) (string, bool, error) {
		close(arrived)
		<-release
		return source, false, nil
	}})
	done := make(chan map[string]any, 1)
	go func() {
		value, _ := s.Invoke(readerCall{Operation: "chooseImportSource", Payload: json.RawMessage("{\"mode\":\"directory\"}")})
		done <- value
	}()
	select {
	case <-arrived:
	case <-time.After(3 * time.Second):
		t.Fatal("scripted fake callback not called")
	}
	s.CloseOwned()
	once.Do(func() { close(release) })
	select {
	case value := <-done:
		if value["ok"] != false || value["error"].(*wireError).Code != "NATIVE_SESSION_REPLACED" {
			t.Fatal("late selection registered", value)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("late callback did not finish")
	}
	if len(rows.event("pickerSourceSelected")) != 1 || len(rows.event("chooseImportSource")) != 0 {
		t.Fatal("callback fact confused with adopted handle")
	}
}

func TestNativePickerObservationDisabledAndNoFallback(t *testing.T) {
	s, _, _ := newReaderFixture(t, nil)
	rows := observePreview(s)
	before := len(rows.rows)
	if e := invokeFail(t, s, "chooseImportSource", "{\"mode\":\"directory\"}"); e.Code != "NATIVE_PICKER_UNAVAILABLE" {
		t.Fatal("missing real presenter must not auto-select", e)
	}
	if len(rows.rows) != before {
		t.Fatal("no actual callback should be invented")
	}
	s.SetDiagnostics(nil)
	s.SetPickerPresenter(&PickerPresenter{ChooseSource: func(string) (string, bool, error) { return "", true, nil }})
	value := invokeOK(t, s, "chooseImportSource", "{\"mode\":\"directory\"}").(map[string]any)
	if value["canceled"] != true || len(rows.rows) != before {
		t.Fatal("production/no-observer path emitted a receipt or changed cancel semantics")
	}
}

func TestDraftPreviewRequiresAttachmentAndPropagatesAuthorityRefusal(t *testing.T) {
	s, daemon, base := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path == "/api/v1/drafts/"+previewDraft+"/files" {
			w.WriteHeader(403)
			w.Write([]byte("{\"error\":{\"code\":\"PERMISSION_DENIED\",\"retryable\":false}}"))
			return true
		}
		return false
	})
	payload := string(jsonBody(map[string]any{"draft_id": previewDraft, "revision": 7}))
	if e := invokeFail(t, s, "draftFiles", payload); e.Status != 403 || e.Code != "PERMISSION_DENIED" {
		t.Fatal("server current authority refusal was not preserved", e)
	}
	unattached := NewReaderServiceWithOnboarding(base, t.TempDir(), "fixture-only", nil)
	before := len(daemon.seen())
	if e := invokeFail(t, unattached, "draftFiles", payload); e.Code != "NATIVE_SESSION_NOT_ATTACHED" {
		t.Fatal("unattached context reached a protected operation", e)
	}
	if len(daemon.seen()) != before {
		t.Fatal("unattached operation forwarded")
	}
}

func TestDraftPreviewReattachClosesOldCandidateWithCapturedAuthority(t *testing.T) {
	s, daemon, _ := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.Method == "POST" && r.URL.Path == previewRoute() {
			dataReply(w, 201, previewSessionView())
			return true
		}
		if r.Method == "DELETE" && r.URL.Path == previewRoute()+"/"+previewSession {
			if r.Header.Get("Authorization") != "Bearer test-owner-credential" {
				t.Error("old candidate cleanup lost its captured authority")
			}
			w.WriteHeader(204)
			return true
		}
		return false
	})
	rows := observePreview(s)
	invokeOK(t, s, "draftRenderSessionCreate", previewCreate())
	invokeOK(t, s, "attachSession", "{}")
	closed := rows.event("draftRenderSessionClose")
	if len(closed) != 1 || closed[0]["reason"] != "reattach" {
		t.Fatal("previous candidate outlived its attachment", closed)
	}
	assertPreviewTuple(t, closed[0], 204, "DELETE")
	before := len(daemon.seen())
	if e := invokeFail(t, s, "draftRenderSessionRenew", previewSessionPayload()); e.Status != 404 {
		t.Fatal("old tuple became a new-era capability", e)
	}
	if len(daemon.seen()) != before {
		t.Fatal("retired renewal forwarded")
	}
}

func TestDraftPreviewMissingValidatorDoesNotInventProof(t *testing.T) {
	body := []byte("unverified fake representation")
	s, _, _ := newReaderFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
		if r.URL.Path != "/api/v1/drafts/"+previewDraft+"/file" {
			return false
		}
		// ETag alone is deliberately insufficient for the existing F6
		// verified destination handoff.
		w.Header().Set("ETag", "\"some-etag\"")
		w.Header().Set("Content-Length", fmt.Sprint(len(body)))
		w.Write(body)
		return true
	})
	opened := invokeOK(t, s, "draftFile", string(jsonBody(map[string]any{"draft_id": previewDraft, "revision": 7, "path": previewPage}))).(map[string]any)
	if opened["stream_id"] == nil || opened["validator"] != nil {
		t.Fatal("missing representation proof was fabricated", opened)
	}
	s.CloseOwned()
}
