package renderer

import (
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"haeryong.local/haeryong/internal/application/render"
)

// protectedWriter bounds each socket write and rechecks current authority
// immediately before it. ServeContent's error bodies are held back so an
// error before commitment can replace stale representation headers safely.
type protectedWriter struct {
	http.ResponseWriter
	check    func() error
	deadline func() error
	status   int
	started  bool
	err      error
}

func (w *protectedWriter) WriteHeader(status int) {
	if w.started || w.err != nil {
		return
	}
	w.status = status
	if status >= 400 {
		return
	}
	if err := w.guard(); err != nil {
		return
	}
	w.started = true
	w.ResponseWriter.WriteHeader(status)
}

func (w *protectedWriter) guard() error {
	if err := w.check(); err != nil {
		w.err = err
		return err
	}
	setDeadline := w.deadline
	if setDeadline == nil {
		setDeadline = func() error {
			return http.NewResponseController(w.ResponseWriter).SetWriteDeadline(time.Now().Add(5 * time.Second))
		}
	}
	err := setDeadline()
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		w.err = err
		return err
	}
	return nil
}

func (w *protectedWriter) Write(value []byte) (int, error) {
	if w.status >= 400 {
		return len(value), nil
	}
	if w.err != nil {
		return 0, w.err
	}
	if !w.started {
		w.WriteHeader(http.StatusOK)
	}
	if w.err != nil {
		return 0, w.err
	}
	total := 0
	for len(value) > 0 {
		if err := w.guard(); err != nil {
			return total, err
		}
		size := min(len(value), 32*1024)
		n, err := w.ResponseWriter.Write(value[:size])
		total += n
		value = value[n:]
		if err == nil && n != size {
			err = io.ErrShortWrite
		}
		if err != nil {
			w.err = err
			return total, err
		}
	}
	return total, nil
}

func clearContentHeaders(w http.ResponseWriter) {
	for _, name := range []string{"Content-Length", "Content-Type", "Content-Encoding", "ETag", "Haeryong-Derivative", "Haeryong-Content-Digest", "Haeryong-Payload-Digest", "Haeryong-Page-Path", "Haeryong-Resolved-Path", "Content-Security-Policy", "Access-Control-Allow-Origin"} {
		w.Header().Del(name)
	}
}

func (h *Handler) writeDeliveryResponse(w http.ResponseWriter, r *http.Request, core *render.Service, delivery *render.DeliveryView, status int, body []byte) error {
	writer, _, stop := h.streamWriter(w, r, core, delivery)
	defer stop()
	return writeProtectedResponse(writer, r.Method, status, body)
}

// Finish the bounded response while the lifetime fence is still registered.
// net/http can buffer headers and short bodies until the handler returns.
func writeProtectedResponse(w *protectedWriter, method string, status int, body []byte) error {
	w.WriteHeader(status)
	if method != http.MethodHead && status != http.StatusNotModified && w.err == nil {
		_, _ = w.Write(body)
	}
	if w.err == nil && w.guard() == nil {
		if err := http.NewResponseController(w.ResponseWriter).Flush(); !errors.Is(err, http.ErrNotSupported) {
			w.err = err
		}
	}
	if w.err != nil {
		if w.started {
			panic(http.ErrAbortHandler)
		}
		clearContentHeaders(w.ResponseWriter)
	}
	return w.err
}

// streamWriter links a session's lifetime context to this request. The same
// mutex orders deadline shortenings and normal writes' deadline setup.
func (h *Handler) streamWriter(w http.ResponseWriter, r *http.Request, core *render.Service, delivery *render.DeliveryView) (*protectedWriter, *http.Request, func()) {
	ctx := r.Context()
	writer := &protectedWriter{ResponseWriter: w}
	writer.check = func() error {
		return core.GuardDelivery(ctx, delivery.VersionID, delivery.ID)
	}
	if delivery.Lifetime == nil {
		return writer, r, func() {}
	}
	var stop func()
	ctx, writer.deadline, stop = fenceDeliveryWrite(ctx, w, delivery.Lifetime, func() (time.Time, error) {
		return core.DeliveryWriteDeadline(delivery.VersionID, delivery.ID)
	})
	return writer, r.WithContext(ctx), stop
}

func fenceDeliveryWrite(ctx context.Context, w http.ResponseWriter, lifetime context.Context, leaseDeadline func() (time.Time, error)) (context.Context, func() error, func()) {
	ctx, cancel := context.WithCancel(ctx)
	controller := http.NewResponseController(w)
	var deadlineMu sync.Mutex
	done := make(chan struct{})
	stop := context.AfterFunc(lifetime, func() {
		defer close(done)
		deadlineMu.Lock()
		defer deadlineMu.Unlock()
		cancel()
		_ = controller.SetWriteDeadline(time.Now())
	})
	setDeadline := func() error {
		deadlineMu.Lock()
		defer deadlineMu.Unlock()
		if err := lifetime.Err(); err != nil {
			return err
		}
		deadline := time.Now().Add(5 * time.Second)
		lease, err := leaseDeadline()
		if err != nil {
			return err
		}
		if !lease.IsZero() && lease.Before(deadline) {
			deadline = lease
		}
		return controller.SetWriteDeadline(deadline)
	}
	return ctx, setDeadline, func() {
		if !stop() {
			<-done
		}
		cancel()
	}
}
