package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"haeryong.local/haeryong/internal/domain"
)

const DescribePath = "/aquarium/v1/describe"
const ManifestPath = "/aquarium/v1/operations"

type Endpoint struct {
	listener *Listener
	server   *http.Server
}

func NewEndpoint(ctx context.Context, listener *Listener, handler http.Handler) *Endpoint {
	server := &http.Server{
		Handler:                      handler,
		BaseContext:                  func(net.Listener) context.Context { return ctx },
		ReadHeaderTimeout:            3 * time.Second,
		IdleTimeout:                  5 * time.Second,
		DisableGeneralOptionsHandler: true,
	}
	return &Endpoint{listener, server}
}

func (e *Endpoint) Start(done chan<- error) {
	go func() {
		if err := e.server.Serve(e.listener); !errors.Is(err, http.ErrServerClosed) {
			done <- err
		}
	}()
}

func (e *Endpoint) Shutdown(ctx context.Context) error {
	err := e.server.Shutdown(ctx)
	if err != nil {
		err = errors.Join(err, e.server.Close())
	}
	return err
}

func (e *Endpoint) Release() error { return e.listener.closeOwned() }

func (e *Endpoint) Status() domain.CockpitStatus {
	path := e.listener.path
	out := domain.CockpitStatus{Path: path, State: "unavailable"}
	if e.listener.custom != nil {
		if !e.listener.closed.Load() {
			out.State = "listening"
		}
		return out
	}
	if info, err := socketInfo(path); err == nil && identity(info) == e.listener.bound {
		out.State = "listening"
	}
	return out
}

// Status authenticates the socket peer before making a discovery request, then
// binds its response to the instance already verified through local control.
func Status(ctx context.Context, profile, instance string) domain.CockpitStatus {
	path := Path(profile)
	out := domain.CockpitStatus{Path: path, State: "unavailable"}
	if CheckPath(path) != nil || privateDir(profile) != nil || privateDir(filepath.Dir(path)) != nil {
		return out
	}
	if _, err := socketInfo(path); err != nil {
		return out
	}
	dial := func(ctx context.Context, _, _ string) (net.Conn, error) {
		var dialer net.Dialer
		conn, err := dialer.DialContext(ctx, "unix", path)
		if err != nil {
			return nil, err
		}
		if uid, err := peerUID(conn.(*net.UnixConn)); err != nil || uid != uint32(os.Getuid()) {
			conn.Close()
			return nil, errors.New("unexpected cockpit socket peer")
		}
		return conn, nil
	}
	return probeStatus(ctx, path, instance, dial)
}

// StatusWithDialer probes a cockpit endpoint using an injected dial function
// (such as memnet.PipeListener.DialContext) without touching OS sockets or
// filesystem paths.
func StatusWithDialer(ctx context.Context, path, instance string, dial func(ctx context.Context, network, addr string) (net.Conn, error)) domain.CockpitStatus {
	if dial == nil {
		return domain.CockpitStatus{Path: path, State: "unavailable"}
	}
	return probeStatus(ctx, path, instance, dial)
}

func probeStatus(ctx context.Context, path, instance string, dial func(ctx context.Context, network, addr string) (net.Conn, error)) domain.CockpitStatus {
	out := domain.CockpitStatus{Path: path, State: "unavailable"}
	transport := &http.Transport{DisableKeepAlives: true, DialContext: dial}
	client := &http.Client{Transport: transport, Timeout: time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost"+DescribePath, nil)
	if err != nil {
		return out
	}
	res, err := client.Do(req)
	if err != nil {
		return out
	}
	defer res.Body.Close()
	var value struct {
		Schema   string `json:"schema"`
		Tool     string `json:"tool"`
		Instance string `json:"instance_id"`
	}
	if res.StatusCode == http.StatusOK && json.NewDecoder(http.MaxBytesReader(nil, res.Body, 32<<10)).Decode(&value) == nil &&
		value.Schema == "aquarium.describe/v1" && value.Tool == "haeryong" && value.Instance == instance {
		out.State = "listening"
	}
	return out
}
