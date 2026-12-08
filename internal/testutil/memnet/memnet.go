// Package memnet provides offline, zero-socket in-memory HTTP and net.Listener
// transports for unit and integration tests.
package memnet

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"time"
)

const streamBufferLimit = 64 << 10

// HandlerRoundTripper returns an http.RoundTripper that dispatches requests
// directly to h in memory via httptest.ResponseRecorder (promoting seamlessly
// to an io.Pipe for Flush/SSE or large streaming responses) without opening
// any TCP or Unix sockets.
func HandlerRoundTripper(h http.Handler) http.RoundTripper {
	return &handlerRoundTripper{handler: h}
}

type handlerRoundTripper struct {
	handler http.Handler
}

func (rt *handlerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	origBody := req.Body
	var closeBodyOnce sync.Once
	closeOrigBody := func() {
		closeBodyOnce.Do(func() {
			if origBody != nil {
				_ = origBody.Close()
			}
		})
	}
	if rt.handler == nil {
		closeOrigBody()
		return nil, errors.New("memnet: nil http.Handler")
	}
	parentCtx := req.Context()
	if err := parentCtx.Err(); err != nil {
		closeOrigBody()
		return nil, err
	}

	childCtx, cancel := context.WithCancel(parentCtx)
	cloned := req.Clone(childCtx)
	if cloned.Body == nil {
		cloned.Body = http.NoBody
	}
	if cloned.Method == "" {
		cloned.Method = http.MethodGet
	}
	if cloned.URL != nil {
		cloned.RequestURI = cloned.URL.RequestURI()
		if cloned.Host == "" {
			cloned.Host = cloned.URL.Host
		}
	}
	if cloned.Proto == "" {
		cloned.Proto = "HTTP/1.1"
		cloned.ProtoMajor = 1
		cloned.ProtoMinor = 1
	}
	if cloned.RemoteAddr == "" {
		cloned.RemoteAddr = "127.0.0.1:0"
	}

	rw := &hybridResponseWriter{
		rec:       httptest.NewRecorder(),
		parentCtx: parentCtx,
		ready:     make(chan struct{}),
	}

	stopCancel := context.AfterFunc(parentCtx, func() {
		closeOrigBody()
		rw.abort(parentCtx.Err())
	})

	done := make(chan struct{})
	go func() {
		defer close(done)
		defer stopCancel()
		defer closeOrigBody()
		defer func() {
			if r := recover(); r != nil {
				rw.fail(fmt.Errorf("memnet: handler panic: %v", r))
			}
		}()
		rt.handler.ServeHTTP(rw, cloned)
		rw.finish()
	}()

	select {
	case <-rw.ready:
	case <-parentCtx.Done():
		cancel()
		closeOrigBody()
		rw.abort(parentCtx.Err())
		<-done
		return nil, parentCtx.Err()
	}

	rw.mu.Lock()
	panicErr := rw.panicErr
	streaming := rw.streaming
	statusCode := rw.statusCode
	headers := rw.respHeaders
	pr := rw.pr
	var bodyBytes []byte
	if !streaming {
		bodyBytes = append([]byte(nil), rw.rec.Body.Bytes()...)
	}
	rw.mu.Unlock()

	if panicErr != nil {
		cancel()
		<-done
		return nil, panicErr
	}

	if headers == nil {
		headers = make(http.Header)
	}
	if statusCode == 0 {
		statusCode = http.StatusOK
	}

	res := &http.Response{
		Status:     fmt.Sprintf("%d %s", statusCode, http.StatusText(statusCode)),
		StatusCode: statusCode,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     headers,
		Request:    req,
	}

	if streaming {
		res.ContentLength = parseContentLength(headers, -1)
		res.Body = &streamingResponseBody{
			pr:            pr,
			parentCtx:     parentCtx,
			cancel:        cancel,
			closeOrigBody: closeOrigBody,
			done:          done,
		}
		return res, nil
	}

	// Non-streaming response: handler has already completed.
	<-done
	cancel()
	if cloned.Method == http.MethodHead || statusCode == http.StatusNoContent || statusCode == http.StatusNotModified {
		res.ContentLength = parseContentLength(headers, 0)
		res.Body = http.NoBody
		return res, nil
	}
	res.ContentLength = parseContentLength(headers, int64(len(bodyBytes)))
	res.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	return res, nil
}

func parseContentLength(h http.Header, fallback int64) int64 {
	raw := h.Get("Content-Length")
	if raw == "" {
		return fallback
	}
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return fallback
	}
	return n
}

type hybridResponseWriter struct {
	mu          sync.Mutex
	rec         *httptest.ResponseRecorder
	parentCtx   context.Context
	wroteHeader bool
	headerSnap  http.Header
	streaming   bool
	finished    bool
	aborted     bool
	abortErr    error
	statusCode  int
	respHeaders http.Header
	pr          *io.PipeReader
	pw          *io.PipeWriter
	panicErr    error
	ready       chan struct{}
	readyOnce   sync.Once
}

func (w *hybridResponseWriter) Header() http.Header {
	return w.rec.Header()
}

// SetWriteDeadline satisfies http.ResponseController without failing in-memory handlers.
func (w *hybridResponseWriter) SetWriteDeadline(time.Time) error { return nil }

// SetReadDeadline satisfies http.ResponseController without failing in-memory handlers.
func (w *hybridResponseWriter) SetReadDeadline(time.Time) error { return nil }

// SetDeadline satisfies deadline controllers without failing in-memory handlers.
func (w *hybridResponseWriter) SetDeadline(time.Time) error { return nil }

func (w *hybridResponseWriter) snapshotHeaderLocked(statusCode int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	if statusCode == 0 {
		statusCode = http.StatusOK
	}
	w.statusCode = statusCode
	w.headerSnap = w.rec.Header().Clone()
}

func (w *hybridResponseWriter) WriteHeader(statusCode int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.wroteHeader || w.streaming || w.finished {
		return
	}
	w.snapshotHeaderLocked(statusCode)
	w.rec.WriteHeader(statusCode)
}

func (w *hybridResponseWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	if w.aborted {
		err := w.abortErr
		if err == nil {
			err = io.ErrClosedPipe
		}
		w.mu.Unlock()
		return 0, err
	}
	w.snapshotHeaderLocked(http.StatusOK)
	if !w.streaming && w.rec.Body.Len()+len(p) <= streamBufferLimit {
		n, err := w.rec.Write(p)
		w.mu.Unlock()
		return n, err
	}
	pw, buffered := w.promoteLocked()
	w.mu.Unlock()

	if len(buffered) > 0 {
		if _, err := pw.Write(buffered); err != nil {
			return 0, err
		}
	}
	return pw.Write(p)
}

func (w *hybridResponseWriter) Flush() {
	w.mu.Lock()
	if w.aborted || w.finished {
		w.mu.Unlock()
		return
	}
	w.snapshotHeaderLocked(http.StatusOK)
	pw, buffered := w.promoteLocked()
	w.mu.Unlock()

	if len(buffered) > 0 {
		_, _ = pw.Write(buffered)
	}
}

func (w *hybridResponseWriter) promoteLocked() (*io.PipeWriter, []byte) {
	if w.streaming {
		return w.pw, nil
	}
	w.streaming = true
	w.snapshotHeaderLocked(http.StatusOK)
	w.respHeaders = w.headerSnap.Clone()
	w.pr, w.pw = io.Pipe()
	buffered := append([]byte(nil), w.rec.Body.Bytes()...)
	w.rec.Body.Reset()
	w.readyOnce.Do(func() { close(w.ready) })
	return w.pw, buffered
}

func (w *hybridResponseWriter) finish() {
	w.mu.Lock()
	if w.finished {
		w.mu.Unlock()
		return
	}
	w.finished = true
	if w.streaming {
		pw := w.pw
		err := w.abortErr
		if err == nil && w.parentCtx != nil {
			err = w.parentCtx.Err()
		}
		w.mu.Unlock()
		if err != nil {
			_ = pw.CloseWithError(err)
		} else {
			_ = pw.Close()
		}
		return
	}
	w.snapshotHeaderLocked(http.StatusOK)
	w.respHeaders = w.headerSnap.Clone()
	w.readyOnce.Do(func() { close(w.ready) })
	w.mu.Unlock()
}

func (w *hybridResponseWriter) fail(err error) {
	w.mu.Lock()
	if w.streaming {
		pw := w.pw
		w.finished = true
		w.mu.Unlock()
		_ = pw.CloseWithError(err)
		return
	}
	w.panicErr = err
	w.finished = true
	w.readyOnce.Do(func() { close(w.ready) })
	w.mu.Unlock()
}

func (w *hybridResponseWriter) abort(err error) {
	w.mu.Lock()
	w.aborted = true
	if w.abortErr == nil {
		w.abortErr = err
	}
	pw := w.pw
	w.mu.Unlock()
	if pw != nil {
		_ = pw.CloseWithError(err)
	}
}

type streamingResponseBody struct {
	pr            *io.PipeReader
	parentCtx     context.Context
	cancel        context.CancelFunc
	closeOrigBody func()
	done          <-chan struct{}
	closeOnce     sync.Once
}

func (b *streamingResponseBody) Read(p []byte) (int, error) {
	n, err := b.pr.Read(p)
	if errors.Is(err, io.EOF) && b.parentCtx != nil {
		if ctxErr := b.parentCtx.Err(); ctxErr != nil {
			return n, ctxErr
		}
	}
	return n, err
}

func (b *streamingResponseBody) Close() error {
	var err error
	b.closeOnce.Do(func() {
		b.cancel()
		if b.closeOrigBody != nil {
			b.closeOrigBody()
		}
		err = b.pr.Close()
		<-b.done
	})
	return err
}
