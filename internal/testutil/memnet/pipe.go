package memnet

import (
	"context"
	"net"
	"net/http"
	"sync"
	"syscall"
)

type memAddr struct {
	network string
	address string
}

func (a memAddr) Network() string { return a.network }
func (a memAddr) String() string  { return a.address }

// PipeListener is a race-safe in-memory net.Listener backed by net.Pipe().
// It lets http.Server, UDS cockpit listeners, and clients communicate over
// real net.Conn pipes completely in memory with zero OS sockets.
type PipeListener struct {
	addr   memAddr
	conns  chan net.Conn
	closed chan struct{}
	once   sync.Once
}

var _ net.Listener = (*PipeListener)(nil)

// NewPipeListener creates an in-memory PipeListener with default synthetic address.
func NewPipeListener() *PipeListener {
	return NewPipeListenerWithAddr("pipe", "memnet-pipe")
}

// NewPipeListenerWithAddr creates an in-memory PipeListener reporting the given
// network and address from Addr().
func NewPipeListenerWithAddr(network, address string) *PipeListener {
	if network == "" {
		network = "pipe"
	}
	if address == "" {
		address = "memnet-pipe"
	}
	return &PipeListener{
		addr:   memAddr{network: network, address: address},
		conns:  make(chan net.Conn),
		closed: make(chan struct{}),
	}
}

// Accept waits for and returns the next in-memory connection, or net.ErrClosed
// once Close has been called.
func (l *PipeListener) Accept() (net.Conn, error) {
	select {
	case <-l.closed:
		return nil, net.ErrClosed
	case conn := <-l.conns:
		return conn, nil
	}
}

// Close shuts down the listener and unblocks any pending Accept or DialContext calls.
func (l *PipeListener) Close() error {
	l.once.Do(func() {
		close(l.closed)
	})
	return nil
}

// Addr returns the synthetic listener address.
func (l *PipeListener) Addr() net.Addr {
	return l.addr
}

// Dial connects to the in-memory listener using context.Background().
func (l *PipeListener) Dial(network, addr string) (net.Conn, error) {
	return l.DialContext(context.Background(), network, addr)
}

// DialContext establishes an in-memory net.Pipe() pair and delivers the server
// side to Accept. If the listener is closed, it returns a *net.OpError wrapping
// syscall.ECONNREFUSED, matching closed OS socket behavior.
func (l *PipeListener) DialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case <-l.closed:
		return nil, l.refusedErr(network)
	default:
	}

	serverConn, clientConn := net.Pipe()
	select {
	case <-l.closed:
		_ = serverConn.Close()
		_ = clientConn.Close()
		return nil, l.refusedErr(network)
	case <-ctx.Done():
		_ = serverConn.Close()
		_ = clientConn.Close()
		return nil, ctx.Err()
	case l.conns <- serverConn:
		return clientConn, nil
	}
}

// HTTPClient returns an *http.Client configured to dial this PipeListener
// without opening any OS sockets.
func (l *PipeListener) HTTPClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{
			DialContext: l.DialContext,
		},
	}
}

func (l *PipeListener) refusedErr(network string) error {
	netName := network
	if netName == "" {
		netName = l.addr.network
	}
	return &net.OpError{
		Op:   "dial",
		Net:  netName,
		Addr: l.addr,
		Err:  syscall.ECONNREFUSED,
	}
}
