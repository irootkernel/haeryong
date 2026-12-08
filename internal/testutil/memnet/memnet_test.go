package memnet_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/memnet"
)

var _ = Describe("memnet", Label("unit"), func() {
	It("executes standard HTTP requests, headers, query params, bodies, and HEAD directly against an http.Handler", func() {
		mux := http.NewServeMux()
		mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
			body, err := io.ReadAll(r.Body)
			Expect(err).NotTo(HaveOccurred())
			w.Header().Set("X-Query", r.URL.Query().Get("k"))
			w.Header().Set("X-Auth", r.Header.Get("Authorization"))
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(http.StatusCreated)
			if r.Method != http.MethodHead {
				_, _ = w.Write([]byte("echo:" + string(body)))
			}
		})

		client := &http.Client{Transport: memnet.HandlerRoundTripper(mux)}

		req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1/echo?k=v1", strings.NewReader("hello"))
		Expect(err).NotTo(HaveOccurred())
		req.Header.Set("Authorization", "Bearer tok")

		res, err := client.Do(req)
		Expect(err).NotTo(HaveOccurred())
		defer res.Body.Close()

		Expect(res.StatusCode).To(Equal(http.StatusCreated))
		Expect(res.Header.Get("X-Query")).To(Equal("v1"))
		Expect(res.Header.Get("X-Auth")).To(Equal("Bearer tok"))
		Expect(res.ContentLength).To(Equal(int64(len("echo:hello"))))
		raw, err := io.ReadAll(res.Body)
		Expect(err).NotTo(HaveOccurred())
		Expect(string(raw)).To(Equal("echo:hello"))

		headRes, err := client.Head("http://127.0.0.1/echo?k=head")
		Expect(err).NotTo(HaveOccurred())
		Expect(headRes.StatusCode).To(Equal(http.StatusCreated))
		Expect(headRes.Header.Get("X-Query")).To(Equal("head"))
		Expect(headRes.Body.Close()).To(Succeed())
	})

	It("supports SSE streaming via http.Flusher and cleanly cancels the handler when the response body closes", func() {
		handlerExited := make(chan struct{})
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer close(handlerExited)
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			flusher, ok := w.(http.Flusher)
			Expect(ok).To(BeTrue())
			_, _ = io.WriteString(w, "data: event-1\n\n")
			flusher.Flush()
			_, _ = io.WriteString(w, "data: event-2\n\n")
			flusher.Flush()
			<-r.Context().Done()
		})

		client := &http.Client{Transport: memnet.HandlerRoundTripper(handler)}
		res, err := client.Get("http://127.0.0.1/events")
		Expect(err).NotTo(HaveOccurred())
		Expect(res.StatusCode).To(Equal(http.StatusOK))
		Expect(res.Header.Get("Content-Type")).To(Equal("text/event-stream"))

		reader := bufio.NewReader(res.Body)
		line1, err := reader.ReadString('\n')
		Expect(err).NotTo(HaveOccurred())
		Expect(line1).To(Equal("data: event-1\n"))
		_, err = reader.ReadString('\n')
		Expect(err).NotTo(HaveOccurred())
		line2, err := reader.ReadString('\n')
		Expect(err).NotTo(HaveOccurred())
		Expect(line2).To(Equal("data: event-2\n"))

		Expect(res.Body.Close()).To(Succeed())
		Eventually(handlerExited).Should(BeClosed())
	})

	It("serves an http.Server over PipeListener completely in memory with zero OS sockets", func() {
		ln := memnet.NewPipeListenerWithAddr("unix", "/mem/cockpit.sock")
		Expect(ln.Addr().Network()).To(Equal("unix"))
		Expect(ln.Addr().String()).To(Equal("/mem/cockpit.sock"))

		srv := &http.Server{
			Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = fmt.Fprintf(w, "ok:%s", r.URL.Path)
			}),
		}
		serveErr := make(chan error, 1)
		go func() {
			serveErr <- srv.Serve(ln)
		}()

		client := ln.HTTPClient()
		var wg sync.WaitGroup
		for i := 0; i < 6; i++ {
			wg.Add(1)
			go func(idx int) {
				defer GinkgoRecover()
				defer wg.Done()
				res, err := client.Get(fmt.Sprintf("http://localhost/item/%d", idx))
				Expect(err).NotTo(HaveOccurred())
				defer res.Body.Close()
				raw, err := io.ReadAll(res.Body)
				Expect(err).NotTo(HaveOccurred())
				Expect(string(raw)).To(Equal(fmt.Sprintf("ok:/item/%d", idx)))
			}(i)
		}
		wg.Wait()
		client.CloseIdleConnections()

		Expect(srv.Shutdown(context.Background())).To(Succeed())
		Expect(<-serveErr).To(MatchError(http.ErrServerClosed))

		// Dialing a closed PipeListener returns ECONNREFUSED.
		_, err := ln.DialContext(context.Background(), "unix", "/mem/cockpit.sock")
		Expect(errors.Is(err, syscall.ECONNREFUSED)).To(BeTrue())
	})

	It("closes req.Body, isolates post-WriteHeader header mutations, supports ResponseController.SetWriteDeadline, and propagates ctx.Err() on streaming cancel", func() {
		var bodyClosed atomic.Bool
		trackingBody := &closeTracker{
			Reader: strings.NewReader("payload"),
			onClose: func() {
				bodyClosed.Store(true)
			},
		}

		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rc := http.NewResponseController(w)
			Expect(rc.SetWriteDeadline(time.Time{})).To(Succeed())
			w.Header().Set("X-Initial", "kept")
			w.WriteHeader(http.StatusOK)
			// Mutating headers after WriteHeader must not leak into the response.
			w.Header().Set("X-Leaked", "should-not-appear")
			w.Header().Set("X-Initial", "mutated")
			_, _ = io.WriteString(w, "ok")
		})

		client := &http.Client{Transport: memnet.HandlerRoundTripper(handler)}
		req, err := http.NewRequest(http.MethodPost, "http://127.0.0.1/check", trackingBody)
		Expect(err).NotTo(HaveOccurred())
		res, err := client.Do(req)
		Expect(err).NotTo(HaveOccurred())
		_, err = io.ReadAll(res.Body)
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Body.Close()).To(Succeed())

		Expect(bodyClosed.Load()).To(BeTrue())
		Expect(res.Header.Get("X-Initial")).To(Equal("kept"))
		Expect(res.Header.Get("X-Leaked")).To(BeEmpty())

		// Streaming context cancellation propagates context.Canceled rather than clean io.EOF.
		streamCtx, cancelStream := context.WithCancel(context.Background())
		streamHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rc := http.NewResponseController(w)
			Expect(rc.SetWriteDeadline(time.Time{})).To(Succeed())
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, "data: first\n\n")
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		})
		streamClient := &http.Client{Transport: memnet.HandlerRoundTripper(streamHandler)}
		streamReq, err := http.NewRequestWithContext(streamCtx, http.MethodGet, "http://127.0.0.1/stream", nil)
		Expect(err).NotTo(HaveOccurred())
		streamRes, err := streamClient.Do(streamReq)
		Expect(err).NotTo(HaveOccurred())
		defer streamRes.Body.Close()

		reader := bufio.NewReader(streamRes.Body)
		first, err := reader.ReadString('\n')
		Expect(err).NotTo(HaveOccurred())
		Expect(first).To(Equal("data: first\n"))
		_, err = reader.ReadString('\n')
		Expect(err).NotTo(HaveOccurred())

		cancelStream()
		_, err = reader.ReadString('\n')
		Expect(errors.Is(err, context.Canceled)).To(BeTrue())
	})

	It("closes a blocking request body on pre-header cancellation without leaking the handler", func() {
		pr, pw := io.Pipe()
		defer pw.Close()

		reading := make(chan struct{})
		handlerDone := make(chan struct{})
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer close(handlerDone)
			close(reading)
			_, _ = io.ReadAll(r.Body)
		})

		ctx, cancel := context.WithCancel(context.Background())
		client := &http.Client{Transport: memnet.HandlerRoundTripper(handler)}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://127.0.0.1/upload", pr)
		Expect(err).NotTo(HaveOccurred())

		done := make(chan error, 1)
		go func() {
			_, doErr := client.Do(req)
			done <- doErr
		}()
		<-reading
		cancel()

		Expect(errors.Is(<-done, context.Canceled)).To(BeTrue())
		Eventually(handlerDone).Should(BeClosed())
	})
})

type closeTracker struct {
	io.Reader
	onClose func()
}

func (c *closeTracker) Close() error {
	if c.onClose != nil {
		c.onClose()
	}
	return nil
}
