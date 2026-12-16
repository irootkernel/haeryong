package renderer_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	httprenderer "haeryong.local/haeryong/internal/adapters/http/renderer"
	httpv1 "haeryong.local/haeryong/internal/adapters/http/v1"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/render"
	app "haeryong.local/haeryong/internal/application/storage"
)

func privateNetwork(f *fixture, change func(map[string]any)) error {
	return f.store.Write(ctx, func(tx app.WriteTx) error {
		configuration, err := tx.Configuration()
		if err != nil {
			return err
		}
		var value map[string]any
		if err := json.Unmarshal(configuration.Value, &value); err != nil {
			return err
		}
		change(value["network"].(map[string]any))
		configuration.Value, err = json.Marshal(value)
		if err != nil {
			return err
		}
		return tx.SetConfiguration(configuration, configuration.Revision)
	})
}

var _ = It("advertises single-port remote capabilities and bootstrap cleanly without renderer_mappings or constructing cold state", Label("integration"), func() {
	f := newFixture()
	const parent = "https://node.private:9443"
	Expect(privateNetwork(f, func(network map[string]any) {
		network["remote_enabled"] = true
		network["external_base_url"] = parent
		network["allowed_origins"] = []any{"http://127.0.0.1:9270", parent}
		network["renderer_mappings"] = []any{}
	})).To(Succeed())
	calls := 0
	lazy := render.NewLazy(func() (*render.Service, error) { calls++; return f.core, nil })
	DeferCleanup(func() { Expect(lazy.Shutdown()).To(Succeed()) })
	handler := httpv1.New(query.New(f.store, f.auth, f.store), lazy, func() (string, string) { return "http://127.0.0.1:9270", parent })

	for _, path := range []string{"/api/v1/capabilities", "/api/v1/versions/" + f.version + "/render-bootstrap"} {
		request := httptest.NewRequest(http.MethodGet, parent+path, nil)
		request.Header.Set("Origin", parent)
		request.Header.Set("Authorization", "Bearer "+f.token)
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, request)
		Expect(response.Code).To(Equal(http.StatusOK), path)
		Expect(response.Body.String()).NotTo(ContainSubstring(render.ReasonRemoteIngress))
	}
	Expect(calls).To(BeZero(), "read-only capability and bootstrap routes keep lazy renderer cold")
})

// Change DB-current remote_enabled immediately after the first actual body write.
type routeTransitionWriter struct {
	http.ResponseWriter
	once       *sync.Once
	transition func()
}

func (w routeTransitionWriter) Write(body []byte) (int, error) {
	n, err := w.ResponseWriter.Write(body)
	if n > 0 {
		w.once.Do(w.transition)
	}
	return n, err
}

var _ = It("stops private byte streaming at the next guarded write after remote_enabled disablement and never revives", Label("integration"), func() {
	f := newFixture()
	const parent = "https://node.private:9443"
	f.allowedHosts = []string{"127.0.0.1:9270", "node.private:9443"}
	Expect(privateNetwork(f, func(network map[string]any) {
		network["remote_enabled"] = true
		network["external_base_url"] = parent
		network["allowed_origins"] = []any{"http://127.0.0.1:9270", parent}
		network["renderer_mappings"] = []any{}
	})).To(Succeed())

	var once sync.Once
	transitioned := make(chan error, 1)
	var armed atomic.Bool
	baseHandler := &httprenderer.Handler{
		Core:             f.core,
		AllowedHosts:     func() []string { return f.allowedHosts },
		PublicReaderBase: func() string { return f.redirectBase },
	}
	f.server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/large.bin") && armed.Load() {
			w = routeTransitionWriter{w, &once, func() {
				transitioned <- privateNetwork(f, func(network map[string]any) {
					network["remote_enabled"] = false
				})
			}}
		}
		baseHandler.ServeHTTP(w, r)
	})

	ingress := render.Ingress{Remote: true, ParentOrigin: parent}
	opened, err := f.core.OpenWithIngress(ctx, f.token, key(), f.version, ingress)
	Expect(err).NotTo(HaveOccurred())
	var d delivery
	Expect(json.Unmarshal(opened.Body, &d)).To(Succeed())

	request, err := http.NewRequest(http.MethodGet, f.redirectBase+d.ContentBaseURL+"large.bin", nil)
	Expect(err).NotTo(HaveOccurred())
	request.Host = "node.private:9443"
	request.Header.Set("Sec-Fetch-Dest", "empty")
	armed.Store(true)
	response, err := f.client.Do(request)
	Expect(err).NotTo(HaveOccurred())
	body, readErr := io.ReadAll(response.Body)
	response.Body.Close()
	Expect(<-transitioned).To(Succeed())
	Expect(response.StatusCode).To(Equal(200))
	Expect(readErr).To(HaveOccurred())
	Expect(body).To(HaveLen(32 * 1024))
	Expect(string(body)).To(Equal(strings.Repeat("0123456789abcdef", 2048)))

	// Re-enabling remote_enabled never revives the terminated delivery.
	Expect(privateNetwork(f, func(network map[string]any) {
		network["remote_enabled"] = true
	})).To(Succeed())
	f.now.Add(int64(time.Second))
	_, err = f.core.RenewWithIngress(ctx, f.token, f.version, d.ID, ingress)
	Expect(err).To(HaveOccurred())
	staleReq, _ := http.NewRequest(http.MethodGet, f.redirectBase+d.ContentBaseURL+"hello.html", nil)
	staleReq.Host = "node.private:9443"
	staleReq.Header.Set("Sec-Fetch-Dest", "iframe")
	staleResp, err := f.client.Do(staleReq)
	Expect(err).NotTo(HaveOccurred())
	staleResp.Body.Close()
	Expect(staleResp.StatusCode).To(Equal(http.StatusForbidden))
})

var _ = It("F-02 restricts Companion-bound render sessions strictly to local Host and denies external Host with inert 403", Label("integration"), func() {
	f := newFixture()
	const parent = "https://node.private:9443"
	f.allowedHosts = []string{"127.0.0.1:9270", "node.private:9443"}
	f.handler.LocalHosts = func() []string { return []string{"127.0.0.1:9270"} }
	Expect(privateNetwork(f, func(network map[string]any) {
		network["remote_enabled"] = true
		network["external_base_url"] = parent
		network["allowed_origins"] = []any{"http://127.0.0.1:9270", parent}
		network["renderer_mappings"] = []any{}
	})).To(Succeed())

	opened, err := f.core.OpenWithIngress(ctx, f.token, key(), f.version, render.Ingress{
		ParentOrigin:   f.redirectBase,
		CompanionLocal: true,
	})
	Expect(err).NotTo(HaveOccurred())
	var d delivery
	Expect(json.Unmarshal(opened.Body, &d)).To(Succeed())

	// Local loopback Host succeeds and emits frame-ancestors 'self' http://127.0.0.1:9271.
	localReq, err := http.NewRequest(http.MethodGet, f.redirectBase+d.ContentBaseURL+"hello.html", nil)
	Expect(err).NotTo(HaveOccurred())
	localReq.Host = "127.0.0.1:9270"
	localReq.Header.Set("Sec-Fetch-Dest", "iframe")
	localResp, err := f.client.Do(localReq)
	Expect(err).NotTo(HaveOccurred())
	localResp.Body.Close()
	Expect(localResp.StatusCode).To(Equal(http.StatusOK))
	Expect(localResp.Header.Get("Content-Security-Policy")).To(ContainSubstring("frame-ancestors 'self' http://127.0.0.1:9271"))

	// External Host with the exact same Companion capability token is rejected with inert 403 and zero 9271 emission.
	extReq, err := http.NewRequest(http.MethodGet, f.redirectBase+d.ContentBaseURL+"hello.html", nil)
	Expect(err).NotTo(HaveOccurred())
	extReq.Host = "node.private:9443"
	extReq.Header.Set("Sec-Fetch-Dest", "iframe")
	extResp, err := f.client.Do(extReq)
	Expect(err).NotTo(HaveOccurred())
	extResp.Body.Close()
	Expect(extResp.StatusCode).To(Equal(http.StatusForbidden))
	extCSP := extResp.Header.Get("Content-Security-Policy")
	Expect(extCSP).To(Equal("sandbox; default-src 'none'; frame-ancestors 'none'"))
	Expect(extCSP).NotTo(ContainSubstring("9271"))
})
