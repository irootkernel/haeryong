package http_test

import (
	"bufio"
	"context"
	"database/sql"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/cockpit"
	"haeryong.local/haeryong/internal/adapters/foundation"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/service"
	_ "modernc.org/sqlite"
)

func newAuthDBFixture(t GinkgoTInterface) (*foundation.Store, string) {
	GinkgoHelper()
	selection := service.Selection{Profile: "http", DataDir: filepath.Join(t.TempDir(), "profile")}
	_, err := service.Initialize(selection)
	Expect(err).NotTo(HaveOccurred())
	writer, err := service.OpenWriter(selection)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = writer.Close() })
	Expect(writer.PrepareStorageBootstrap(nil)).To(Succeed())
	store := foundation.New(nil)
	_, closer, err := store.Prepare(context.Background(), writer.Profile)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = closer() })
	Expect(writer.MarkStorageReady(nil)).To(Succeed())
	return store, filepath.Join(writer.Profile.DataDir, "storage", "library.sqlite")
}

var _ = It("T-014-02 refuses and persists a request ID for OPTIONS * on the real cockpit socket", Label("integration"), func() {
	store, dbPath := newAuthDBFixture(GinkgoT())
	ctx := context.Background()
	handler, err := httpauth.NewCockpit(appauth.New(store), http.NotFoundHandler(), "instance", "version", nil)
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

	db, err := sql.Open("sqlite", dbPath)
	Expect(err).NotTo(HaveOccurred())
	defer db.Close()
	var method, operation, source string
	Expect(db.QueryRow("SELECT method, operation_name, context_source FROM cockpit_request_audit WHERE request_id=?", requestID).
		Scan(&method, &operation, &source)).To(Succeed())
	Expect([]string{method, operation, source}).To(Equal([]string{"OPTIONS", "unrouted", "local_host"}))
})
