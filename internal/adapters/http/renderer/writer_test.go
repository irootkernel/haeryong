package renderer

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/render"
)

type pipeResponse struct {
	*httptest.ResponseRecorder
	net.Conn
}

func (w pipeResponse) Write(p []byte) (int, error) {
	return w.Conn.Write(p)
}

var _ = DescribeTable("releases blocked delivery writes at the lease deadline or cancellation", func(revoke bool) {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	lifetime, cancel := context.WithCancel(context.Background())
	defer cancel()
	lease := time.Now().Add(250 * time.Millisecond)
	if revoke {
		lease = time.Now().Add(time.Minute)
	}
	w := pipeResponse{httptest.NewRecorder(), left}
	ctx, setDeadline, stop := fenceDeliveryWrite(context.Background(), w, lifetime, func() (time.Time, error) {
		return lease, nil
	})
	defer stop()
	writer := &protectedWriter{ResponseWriter: w, check: func() error { return nil }, deadline: setDeadline}
	finished := make(chan error, 1)
	go func() {
		_, err := writer.Write([]byte("no reader is draining the connection"))
		finished <- err
	}()
	Consistently(finished, 30*time.Millisecond).ShouldNot(Receive())
	if revoke {
		cancel()
		Eventually(ctx.Done()).Should(BeClosed())
	}
	var err error
	Eventually(finished, time.Second).Should(Receive(&err))
	Expect(err).To(MatchError(os.ErrDeadlineExceeded))
	if revoke {
		Expect(setDeadline()).To(MatchError(context.Canceled))
	}
},
	Entry("lease", Label("unit"), false),
	Entry("principal end", Label("unit"), true),
)

var _ http.ResponseWriter = pipeResponse{}

var _ = DescribeTable("fences bounded renderer responses before publishing headers or bytes",
	func(method string, status int) {
		recorder := httptest.NewRecorder()
		recorder.Header().Set("ETag", `"stale"`)
		denied := &render.Error{Reason: render.ReasonDeniedDelivery}
		writer := &protectedWriter{ResponseWriter: recorder, check: func() error { return denied }}
		Expect(writeProtectedResponse(writer, method, status, []byte("protected"))).To(MatchError(denied))
		Expect(writer.started).To(BeFalse())
		Expect(recorder.Body.Len()).To(BeZero())
		Expect(recorder.Header().Get("ETag")).To(BeEmpty())
		Expect(recorder.Flushed).To(BeFalse())
	},
	Entry("loader, metadata or external redirect GET", Label("unit"), http.MethodGet, http.StatusOK),
	Entry("loader HEAD", Label("unit"), http.MethodHead, http.StatusOK),
	Entry("loader 304", Label("unit"), http.MethodGet, http.StatusNotModified),
)

var _ = It("interrupts a bounded renderer response already blocked in a write", Label("unit"), func() {
	left, right := net.Pipe()
	defer left.Close()
	defer right.Close()
	lifetime, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := pipeResponse{httptest.NewRecorder(), left}
	_, setDeadline, stop := fenceDeliveryWrite(context.Background(), w, lifetime, func() (time.Time, error) {
		return time.Now().Add(time.Minute), nil
	})
	defer stop()
	entered := make(chan struct{}, 1)
	writer := &protectedWriter{ResponseWriter: w, check: func() error { return nil }, deadline: func() error {
		entered <- struct{}{}
		return setDeadline()
	}}
	finished := make(chan any, 1)
	go func() {
		defer func() { finished <- recover() }()
		_ = writeProtectedResponse(writer, http.MethodGet, http.StatusOK, []byte("protected"))
	}()
	Eventually(entered).Should(Receive()) // header guard
	Eventually(entered).Should(Receive()) // body guard
	Consistently(finished, 30*time.Millisecond).ShouldNot(Receive())
	cancel()
	Eventually(finished, time.Second).Should(Receive(Equal(http.ErrAbortHandler)))
})
