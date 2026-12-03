package auth

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/cockpit"
	appauth "haeryong.local/haeryong/internal/application/auth"
	app "haeryong.local/haeryong/internal/application/storage"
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

var _ = It("T-014-02 refuses and persists a request ID for OPTIONS * on the real cockpit socket", Label("persistence"), func() {
	f := newFixture(GinkgoT())
	ctx := context.Background()
	handler, err := NewCockpit(appauth.New(f.store), http.NotFoundHandler(), "instance", "version", nil)
	Expect(err).NotTo(HaveOccurred())
	dir, err := os.MkdirTemp("/tmp", "hy-cockpit-options-")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(os.RemoveAll, dir)
	profile, err := filepath.EvalSymlinks(dir)
	Expect(err).NotTo(HaveOccurred())
	listener, err := cockpit.Listen(ctx, profile)
	Expect(err).NotTo(HaveOccurred())
	endpoint := cockpit.NewEndpoint(ctx, listener, handler)
	DeferCleanup(endpoint.Release)
	DeferCleanup(func() error {
		shutdown, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		return endpoint.Shutdown(shutdown)
	})
	endpoint.Start(make(chan error, 1))
	conn, err := net.DialTimeout("unix", cockpit.Path(profile), time.Second)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(conn.Close)
	Expect(conn.SetDeadline(time.Now().Add(3 * time.Second))).To(Succeed())
	_, err = io.WriteString(conn, "OPTIONS * HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n")
	Expect(err).NotTo(HaveOccurred())
	response, err := http.ReadResponse(bufio.NewReader(conn), nil)
	Expect(err).NotTo(HaveOccurred())
	defer response.Body.Close()
	Expect(response.StatusCode).To(Equal(http.StatusForbidden))
	requestID := response.Header.Get("Haeryong-Request-Id")
	Expect(requestID).NotTo(BeEmpty())
	body, err := io.ReadAll(response.Body)
	Expect(err).NotTo(HaveOccurred())
	Expect(string(body)).To(ContainSubstring(`"request_id":"` + requestID + `"`))

	db, err := sql.Open("sqlite", f.databasePath)
	Expect(err).NotTo(HaveOccurred())
	defer db.Close()
	var method, operation, source string
	Expect(db.QueryRow("SELECT method, operation_name, context_source FROM cockpit_request_audit WHERE request_id=?", requestID).
		Scan(&method, &operation, &source)).To(Succeed())
	Expect([]string{method, operation, source}).To(Equal([]string{"OPTIONS", "unrouted", "local_host"}))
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
