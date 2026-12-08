package http_test

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/cockpit"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

var _ = It("T-014-02 refuses and persists a request ID for OPTIONS * on the cockpit endpoint", Label("integration"), func() {
	store := storagetest.New()
	ctx := context.Background()
	handler, err := httpauth.NewCockpit(appauth.New(store), http.NotFoundHandler(), "instance", "version", nil)
	Expect(err).NotTo(HaveOccurred())

	pipeLn := memnet.NewPipeListenerWithAddr("unix", "/mem/cockpit/api.sock")
	listener := cockpit.NewListener(pipeLn, "/mem/cockpit/api.sock", nil)
	endpoint := cockpit.NewEndpoint(ctx, listener, handler)
	DeferCleanup(endpoint.Release)
	DeferCleanup(func() error {
		shutdown, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		return endpoint.Shutdown(shutdown)
	})
	endpoint.Start(make(chan error, 1))

	conn, err := pipeLn.Dial("unix", "/mem/cockpit/api.sock")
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

	store.BaseStore.Lock()
	var matched bool
	var method, operation, source string
	for _, row := range store.Auth.CockpitAudits {
		if row.RequestID == requestID {
			matched = true
			method, operation, source = row.Method, row.OperationName, row.ContextSource
		}
	}
	store.BaseStore.Unlock()
	Expect(matched).To(BeTrue(), "expected cockpit_request_audit row for request_id %s", requestID)
	Expect([]string{method, operation, source}).To(Equal([]string{"OPTIONS", "unrouted", "local_host"}))
})
