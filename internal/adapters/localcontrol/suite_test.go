package localcontrol

import (
	"context"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/memnet"
)

func TestSuite(t *testing.T) { RegisterFailHandler(Fail); RunSpecs(t, "localcontrol") }

var nextSyntheticPort atomic.Int32

func init() {
	nextSyntheticPort.Store(42000)
}

type loopbackPipeConn struct {
	net.Conn
	localAddr       net.Addr
	remoteAddr      net.Addr
	onWriteDeadline func(time.Time)
}

func (c *loopbackPipeConn) LocalAddr() net.Addr  { return c.localAddr }
func (c *loopbackPipeConn) RemoteAddr() net.Addr { return c.remoteAddr }
func (c *loopbackPipeConn) SetWriteDeadline(t time.Time) error {
	if c.onWriteDeadline != nil {
		c.onWriteDeadline(t)
	}
	return c.Conn.SetWriteDeadline(t)
}

type loopbackPipeListener struct {
	inner           *memnet.PipeListener
	addr            *net.TCPAddr
	onWriteDeadline func(time.Time)
	closed          atomic.Bool
}

func newLoopbackPipeListener(port int) *loopbackPipeListener {
	if port <= 0 {
		port = int(nextSyntheticPort.Add(1))
	}
	addr := &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: port}
	return &loopbackPipeListener{
		inner: memnet.NewPipeListenerWithAddr("tcp", addr.String()),
		addr:  addr,
	}
}

func (l *loopbackPipeListener) Accept() (net.Conn, error) {
	c, err := l.inner.Accept()
	if err != nil {
		return nil, err
	}
	return &loopbackPipeConn{
		Conn:            c,
		localAddr:       l.addr,
		remoteAddr:      &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 54321},
		onWriteDeadline: l.onWriteDeadline,
	}, nil
}

func (l *loopbackPipeListener) Close() error {
	l.closed.Store(true)
	return l.inner.Close()
}

func (l *loopbackPipeListener) Addr() net.Addr { return l.addr }

func (l *loopbackPipeListener) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	return l.inner.DialContext(ctx, network, address)
}

func (l *loopbackPipeListener) URL() string { return "http://" + l.addr.String() }

func (l *loopbackPipeListener) HTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DisableKeepAlives: true,
			DialContext:       l.DialContext,
		},
	}
}

func startMemHTTPServer(handler http.Handler) (*loopbackPipeListener, func()) {
	GinkgoHelper()
	ln := newLoopbackPipeListener(0)
	srv := &http.Server{Handler: handler}
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = srv.Serve(ln)
	}()
	var once sync.Once
	cleanup := func() {
		once.Do(func() {
			_ = srv.Close()
			_ = ln.Close()
			<-done
		})
	}
	DeferCleanup(cleanup)
	return ln, cleanup
}
