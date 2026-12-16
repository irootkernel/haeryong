package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httpimports "haeryong.local/haeryong/internal/adapters/http/imports"
	appauth "haeryong.local/haeryong/internal/application/auth"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
)

type auditStore struct {
	app.Store
	tx auditTx
}

type auditTx struct {
	app.WriteTx
	last domain.CockpitRequestAudit
	err  error
}

func (s *auditStore) Write(_ context.Context, write func(app.WriteTx) error) error {
	return write(&s.tx)
}
func (t *auditTx) AuthState() (domain.AuthState, error) {
	return domain.AuthState{OwnerID: "owner", LibraryID: "test", AuthEpoch: "epoch"}, nil
}
func (t *auditTx) PutCockpitRequestAudit(a domain.CockpitRequestAudit) error {
	t.last = a
	return t.err
}

var _ = It("T-014-02-03 and -06 audit by server request ID before dispatch and isolate I2 authority", Label("unit"), func() {
	store := &auditStore{}
	core := appauth.New(store)
	calls := 0
	product, err := New(core, Policy{Hosts: []string{"127.0.0.1:9270"}, Origins: []string{"http://127.0.0.1:9270"}}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		Expect(appauth.IsCockpit(r.Context())).To(BeTrue())
		Expect(appauth.IsPassiveRead(r.Context())).To(BeTrue())
		Expect(bearer(r)).To(BeEmpty())
		respond(w, r, 200, map[string]bool{"ok": true}, nil)
	}))
	Expect(err).NotTo(HaveOccurred())
	socket, err := NewCockpit(core, product, "instance", "version", nil)
	Expect(err).NotTo(HaveOccurred())
	request := func(method, path string, headers http.Header) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://localhost"+path, nil)
		r.Header = headers
		w := httptest.NewRecorder()
		socket.ServeHTTP(w, r)
		Expect(w.Body.String()).To(ContainSubstring(w.Header().Get("Haeryong-Request-Id")))
		Expect(store.tx.last.RequestID).To(Equal(w.Header().Get("Haeryong-Request-Id")))
		return w
	}
	i2 := http.Header{
		"Aquarium-Client": {"gul/1.2.3"}, "Aquarium-Actor": {"user"},
		"Aquarium-Actor-Via": {"gul", "duplicate"}, "Aquarium-Origin": {"remote"},
		"Aquarium-Auth-Strength": {"step-up"}, "Aquarium-Step-Up-At": {"2026-12-03T01:12:01Z"},
		"Aquarium-Principal-Ref": {"gul:abcdefghijklmnop"}, "Aquarium-Request-Id": {"abcdef1234567890"},
		"Aquarium-Context":      {"aq:gul:source-doc:1, aq:dolgorae:root-session:sess-0193"},
		"Haeryong-Passive-Read": {"1"}, "Aquarium-Passive-Read": {"1"},
		"Authorization": {"Bearer ignored"}, "Origin": {"https://foreign.invalid"},
	}
	got := request("GET", "/api/v1/projects", i2)
	Expect(got.Code).To(Equal(200))
	Expect(got.Header().Get("Access-Control-Allow-Origin")).To(BeEmpty())
	audit := store.tx.last
	Expect(audit.ContextSource).To(Equal("aquarium"))
	Expect(audit.OperationName).To(Equal("library-projects"))
	Expect(audit.PrincipalID).To(Equal("owner"))
	Expect(audit.ActorVia).To(BeNil())
	Expect(*audit.DeclaredOrigin).To(Equal("remote"))
	Expect(*audit.StepUpAt).To(Equal("2026-12-03T01:12:01Z"))
	Expect(*audit.ClientRequestID).NotTo(Equal(audit.RequestID))
	Expect(*audit.ContextRefsJSON).To(Equal(`["aq:gul:source-doc:1","aq:dolgorae:root-session:sess-0193"]`))
	Expect(got.Body.String()).NotTo(ContainSubstring(*audit.PrincipalRef))

	Expect(request("GET", "/api/v1/versions/first%2Fsecond", i2).Code).To(Equal(200))
	Expect(request("POST", "/local/v1/stop", nil).Code).To(Equal(403))
	Expect(store.tx.last.ContextSource).To(Equal("local_host"))
	Expect(request("POST", "/api/v1/projects", i2).Code).To(Equal(400))
	Expect(request("GET", "/api/v1/providers", i2).Code).To(Equal(400))
	Expect(request("GET", "/api/v1/session", nil).Code).To(Equal(403))
	denied := request("GET", "/api/v1/session", http.Header{"Aquarium-Passive-Read": {"1"}})
	Expect(denied.Code).To(Equal(403))
	Expect(denied.Body.String()).To(ContainSubstring(`"code":"FORBIDDEN"`))
	store.tx.err = errors.New("private error must not escape")
	failed := request("GET", "/api/v1/projects", i2)
	Expect(failed.Code).To(Equal(503))
	Expect(failed.Body.String()).To(ContainSubstring("SERVICE_RECOVERING"))
	Expect(failed.Body.String()).NotTo(ContainSubstring("private error"))
	Expect(calls).To(Equal(2))
})

var _ = It("T-016-12 rejects invalid, duplicate, mixed, and non-read Aquarium-Passive-Read alias headers with 400", Label("unit"), func() {
	store := &auditStore{}
	core := appauth.New(store)
	calls := 0
	product, err := New(core, Policy{Hosts: []string{"127.0.0.1:9270"}, Origins: []string{"http://127.0.0.1:9270"}}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		respond(w, r, 200, map[string]bool{"ok": true}, nil)
	}))
	Expect(err).NotTo(HaveOccurred())
	socket, err := NewCockpit(core, product, "instance", "version", nil)
	Expect(err).NotTo(HaveOccurred())

	cases := []struct {
		method  string
		path    string
		headers http.Header
	}{
		{"GET", "/api/v1/projects", http.Header{"Aquarium-Passive-Read": {"0"}}},
		{"GET", "/api/v1/projects", http.Header{"Aquarium-Passive-Read": {"1, 1"}}},
		{"GET", "/api/v1/projects", http.Header{"Aquarium-Passive-Read": {"1", "1"}}},
		{"GET", "/api/v1/projects", http.Header{"Haeryong-Passive-Read": {"0"}, "Aquarium-Passive-Read": {"1"}}},
		{"POST", "/api/v1/projects", http.Header{"Aquarium-Passive-Read": {"1"}}},
	}
	for _, tc := range cases {
		r := httptest.NewRequest(tc.method, "http://localhost"+tc.path, nil)
		r.Header = tc.headers
		w := httptest.NewRecorder()
		socket.ServeHTTP(w, r)
		Expect(w.Code).To(Equal(400), "case %s %s %v", tc.method, tc.path, tc.headers)
		Expect(w.Body.String()).To(ContainSubstring(`"code":"INVALID_REQUEST"`))
	}
	Expect(calls).To(Equal(0))
})

var _ = It("T-014-02-06 drops invalid fields independently and bounds exact I2 syntax", Label("unit"), func() {
	got := parseClientContext(http.Header{
		"Aquarium-Context": {strings.TrimSuffix(strings.Repeat("aq:gul:doc:1,", 17), ",")},
		"Aquarium-Client":  {"gul/2.1"}, "Aquarium-Principal-Ref": {"gul:abcdefghijklmn\top"},
		"Aquarium-Auth-Strength": {"session"}, "Aquarium-Step-Up-At": {"2026-12-03T00:00:00Z"},
		"Aquarium-Actor-Via": {"gul\nlog"},
	})
	Expect(got.ContextSource).To(Equal("aquarium"))
	Expect(*got.Client).To(Equal("gul/2.1"))
	Expect(got.PrincipalRef).To(BeNil())
	Expect(got.ContextRefsJSON).To(BeNil())
	Expect(got.StepUpAt).To(BeNil())
	Expect(got.ActorVia).To(BeNil())
	Expect(parseClientContext(http.Header{"Aquarium-Context": {"aq:gul:doc:x,  aq:gul:doc:y"}}).ContextRefsJSON).To(BeNil())
	Expect(parseClientContext(nil).ContextSource).To(Equal("local_host"))
})

var _ = It("T-014-02-07 reports the old epoch even when the sequence exceeds the restored head", Label("unit"), func() {
	r := httptest.NewRequest("GET", "http://localhost/api/v1/events", nil)
	r.Header.Set("Last-Event-ID", "11111111-1111-1111-1111-111111111111:900")
	epoch, seq, reason, bootstrap := eventCursor(r, "22222222-2222-2222-2222-222222222222", 12)
	Expect(epoch).To(Equal("22222222-2222-2222-2222-222222222222"))
	Expect(seq).To(Equal(int64(12)))
	Expect(reason).To(Equal("epoch_changed"))
	Expect(bootstrap).To(BeFalse())
})

var _ = It("T-014-05-03 audits invalid context headers before rejecting and passes a bounded valid carrier", Label("unit"), func() {
	store := &auditStore{}
	core := appauth.New(store)
	var called int
	handler, err := NewCockpit(core, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Expect(store.tx.last.RequestID).NotTo(BeEmpty())
		refs, err := contextrefs.ForAdmission(r.Context(), contextrefs.Refs{"aq:gul:session:body"})
		Expect(err).NotTo(HaveOccurred())
		Expect(refs).To(Equal(contextrefs.Refs{"aq:gul:session:body", "aq:gul:session:header"}))
		called++
		w.WriteHeader(http.StatusNoContent)
	}), "instance", "version", nil)
	Expect(err).NotTo(HaveOccurred())
	for _, headers := range [][]string{
		{"aq:gul:session:one", "aq:gul:session:two"},
		{strings.Repeat("x", 4097)},
		{strings.TrimSuffix(strings.Repeat("aq:gul:session:a,", 17), ",")},
		{"aq:gul:session:one,  aq:gul:session:two"},
		{""},
	} {
		req := httptest.NewRequest("POST", "http://localhost/api/v1/imports", nil)
		req.Header[contextrefs.Header] = headers
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusBadRequest))
		Expect(rec.Body.String()).To(ContainSubstring("INVALID_REQUEST"))
		Expect(store.tx.last.RequestID).To(Equal(rec.Header().Get("Haeryong-Request-Id")))
		Expect(called).To(BeZero())
	}
	req := httptest.NewRequest("POST", "http://localhost/api/v1/imports", nil)
	req.Header.Set(contextrefs.Header, "aq:gul:session:header, aq:gul:session:body")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	Expect(rec.Code).To(Equal(http.StatusNoContent))
	Expect(called).To(Equal(1))
})

var _ = It("T-014-05-03 accepts a 4096-byte context header independently of its longer JSON representation", Label("unit"), func() {
	prefix := "aq:" + strings.Repeat("t", 32) + ":" + strings.Repeat("k", 32) + ":"
	refs := contextrefs.Refs{}
	for i := range 16 {
		refs = append(refs, prefix+string(rune('a'+i))+strings.Repeat("b", 186))
	}
	refs[0] = refs[0][:241]
	header := strings.Join(refs, ",")
	Expect(header).To(HaveLen(4096))
	parsed, err := contextrefs.ParseHeader([]string{header})
	Expect(err).NotTo(HaveOccurred())
	Expect(parsed).To(Equal(refs))
	_, err = contextrefs.ParseHeader([]string{strings.Replace(header, ",", "x,", 1)})
	Expect(err).To(HaveOccurred())
	_, err = contextrefs.ForAdmission(contextrefs.WithHeader(context.Background(), parsed), contextrefs.Refs{"aq:gul:session:extra"})
	Expect(err).To(HaveOccurred())
})

var _ = It("T-014-05-03 rejects a seventeenth explicit ref even when the socket header repeats a body ref", Label("unit"), func() {
	store := &auditStore{}
	core := appauth.New(store)
	product := httpimports.New(&importer.Service{Auth: core})
	handler, err := NewCockpit(core, product, "instance", "version", nil)
	Expect(err).NotTo(HaveOccurred())
	refs := contextrefs.Refs{}
	for i := range 16 {
		refs = append(refs, "aq:gul:session:"+string(rune('a'+i)))
	}
	raw, err := json.Marshal(map[string]any{
		"upload_id": "00000000-0000-0000-0000-000000000001", "document_id": nil, "context_refs": refs,
	})
	Expect(err).NotTo(HaveOccurred())
	req := httptest.NewRequest("POST", "http://localhost/api/v1/imports", strings.NewReader(string(raw)))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "00000000-0000-0000-0000-000000000002")
	req.Header.Set(contextrefs.Header, refs[0])
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	Expect(rec.Code).To(Equal(http.StatusBadRequest))
	Expect(rec.Body.String()).To(ContainSubstring("INVALID_REQUEST"))
	Expect(store.tx.last.RequestID).To(Equal(rec.Header().Get("Haeryong-Request-Id")))
})

var _ = It("TASK-017-02 enforces Gul remote 4-environment matrix on cockpit socket", Label("unit"), func() {
	store := &auditStore{}
	core := appauth.New(store)
	calls := 0
	handler, err := NewCockpit(core, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}), "instance", "version", nil)
	Expect(err).NotTo(HaveOccurred())

	for _, denied := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/drafts/draft-1/publish"},
		{http.MethodPost, "/api/v1/drafts/draft-1/render-sessions"},
		{http.MethodPost, "/api/v1/drafts/draft-1/render-sessions/sess-1/renew"},
		{http.MethodDelete, "/api/v1/drafts/draft-1/render-sessions/sess-1"},
		{http.MethodPost, "/api/v1/configuration/plans"},
		{http.MethodPost, "/api/v1/configuration/plans/plan-1/commit"},
	} {
		req := httptest.NewRequest(denied.method, "http://localhost"+denied.path, nil)
		req.Header.Set("Aquarium-Origin", "remote")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusForbidden), "%s %s", denied.method, denied.path)
		Expect(rec.Body.String()).To(ContainSubstring(`"code":"FORBIDDEN"`))
	}
	Expect(calls).To(BeZero())

	// Published version render sessions remain allowed from Gul remote.
	req := httptest.NewRequest(http.MethodPost, "http://localhost/api/v1/versions/ver-1/render-sessions", nil)
	req.Header.Set("Aquarium-Origin", "remote")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	Expect(rec.Code).To(Equal(http.StatusOK))
	Expect(calls).To(Equal(1))
})

var _ = It("F-09 rejects Origin: null before cockpit branching on both NewCockpit and httpauth handler", Label("unit"), func() {
	store := &auditStore{}
	core := appauth.New(store)
	productCalls := 0
	product, err := New(core, Policy{
		Hosts:   []string{"127.0.0.1:9270"},
		Origins: []string{"http://127.0.0.1:9270"},
	}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		productCalls++
		w.WriteHeader(http.StatusOK)
	}))
	Expect(err).NotTo(HaveOccurred())

	// Cockpit socket wrapper rejects Origin: null on both discovery and API routes.
	cockpitHandler, err := NewCockpit(core, product, "instance", "version", nil)
	Expect(err).NotTo(HaveOccurred())
	for _, target := range []string{"/aquarium/v1/describe", "/api/v1/documents"} {
		req := httptest.NewRequest(http.MethodGet, "http://localhost"+target, nil)
		req.Header.Set("Origin", "null")
		rec := httptest.NewRecorder()
		cockpitHandler.ServeHTTP(rec, req)
		Expect(rec.Code).To(Equal(http.StatusForbidden), target)
		Expect(rec.Body.String()).To(ContainSubstring("ORIGIN_REJECTED"))
	}

	// Direct cockpit-context request into httpauth handler with Origin: null must fail 403 ORIGIN_REJECTED.
	audit := parseClientContext(nil)
	audit.ContextSource = "aquarium"
	audit.RequestID = "req-null-origin"
	audit.OperationName = "documents"
	audit.Method = http.MethodGet
	cockpitCtx, err := core.AdmitCockpit(context.Background(), audit)
	Expect(err).NotTo(HaveOccurred())
	directReq := httptest.NewRequest(http.MethodGet, "http://localhost/api/v1/documents", nil).WithContext(cockpitCtx)
	directReq.Header.Set("Origin", "null")
	directRec := httptest.NewRecorder()
	product.ServeHTTP(directRec, directReq)
	Expect(directRec.Code).To(Equal(http.StatusForbidden))
	Expect(directRec.Body.String()).To(ContainSubstring("ORIGIN_REJECTED"))
	Expect(productCalls).To(BeZero())
})
