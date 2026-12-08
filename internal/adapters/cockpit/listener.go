// Package cockpit owns the protected local Unix socket transport.
package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync/atomic"
	"syscall"
	"time"
)

const socketName = "api.sock"

type inode struct {
	Dev uint64
	Ino uint64
}

func identity(info os.FileInfo) inode {
	stat := info.Sys().(*syscall.Stat_t)
	return inode{uint64(stat.Dev), uint64(stat.Ino)}
}

func owned(info os.FileInfo) bool {
	return info.Sys().(*syscall.Stat_t).Uid == uint32(os.Getuid())
}

func Path(profile string) string { return filepath.Join(profile, "cockpit", socketName) }

func CheckPath(path string) error {
	if len(path) > socketPathLimit {
		return fmt.Errorf("cockpit socket path %q exceeds %d bytes", path, socketPathLimit)
	}
	return nil
}

func privateDir(path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || !owned(info) || info.Mode() != os.ModeDir|0700 {
		return fmt.Errorf("cockpit directory must be owned by this user with mode 0700: %s", path)
	}
	return nil
}

type Listener struct {
	*net.UnixListener
	custom          net.Listener
	customPeerCheck func(net.Conn) error
	closed          atomic.Bool
	path            string
	bound           inode
	lock            *os.File
	peerUID         func(*net.UnixConn) (uint32, error)
}

// NewListener wraps an arbitrary net.Listener (such as memnet.PipeListener)
// as a cockpit Listener without touching OS sockets or lock files. When
// peerCheck is non-nil, connections rejected by it are closed before Accept
// returns.
func NewListener(ln net.Listener, path string, peerCheck func(net.Conn) error) *Listener {
	if path == "" && ln != nil && ln.Addr() != nil {
		path = ln.Addr().String()
	}
	return &Listener{
		custom:          ln,
		customPeerCheck: peerCheck,
		path:            path,
	}
}

func Listen(ctx context.Context, profile string) (*Listener, error) {
	return listen(ctx, profile, peerUID)
}

func listen(ctx context.Context, profile string, check func(*net.UnixConn) (uint32, error)) (_ *Listener, result error) {
	path := Path(profile)
	if err := CheckPath(path); err != nil {
		return nil, err
	}
	if err := privateDir(profile); err != nil {
		return nil, err
	}
	dir := filepath.Dir(path)
	if err := os.Mkdir(dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return nil, err
	}
	if err := privateDir(dir); err != nil {
		return nil, err
	}
	lockPath := path + ".lock"
	lock, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	l := &Listener{path: path, lock: lock, peerUID: check}
	defer func() {
		if result != nil {
			result = errors.Join(result, l.closeOwned())
		}
	}()
	info, err := lock.Stat()
	if err != nil {
		return nil, err
	}
	if !owned(info) || info.Mode() != 0600 || info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, fmt.Errorf("cockpit lock must be an owned private regular file: %s", lockPath)
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return nil, fmt.Errorf("cockpit socket lock collision or unavailable at %s: %w", lockPath, err)
	}
	if err := reclaim(ctx, path, lock); err != nil {
		return nil, err
	}

	l.UnixListener, err = net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("cockpit socket bind at %s: %w", path, err)
	}
	l.SetUnlinkOnClose(false)
	info, err = os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if info.Mode().Type() != os.ModeSocket || !owned(info) {
		return nil, fmt.Errorf("cockpit socket changed on bind: %s", path)
	}
	l.bound = identity(info)
	if err := os.Chmod(path, 0600); err != nil {
		return nil, err
	}
	if info, err := socketInfo(path); err != nil || identity(info) != l.bound {
		return nil, fmt.Errorf("cockpit socket changed before serving: %s", path)
	}
	if err := lock.Truncate(0); err != nil {
		return nil, err
	}
	if err := json.NewEncoder(lock).Encode(l.bound); err != nil {
		return nil, err
	}
	if err := lock.Sync(); err != nil {
		return nil, err
	}
	return l, nil
}

func socketInfo(path string) (os.FileInfo, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !owned(info) || info.Mode() != os.ModeSocket|0600 {
		return nil, fmt.Errorf("cockpit socket must be owned by this user with mode 0600: %s", path)
	}
	return info, nil
}

func reclaim(ctx context.Context, path string, lock *os.File) error {
	info, err := socketInfo(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	want := identity(info)
	raw, err := io.ReadAll(io.LimitReader(lock, 257))
	if err != nil {
		return err
	}
	var recorded inode
	if len(raw) > 256 || json.Unmarshal(raw, &recorded) != nil || recorded != want {
		return fmt.Errorf("cockpit socket collision at %s: inode is not recorded in the lock", path)
	}
	dialer := net.Dialer{Timeout: 250 * time.Millisecond}
	conn, err := dialer.DialContext(ctx, "unix", path)
	if conn != nil {
		conn.Close()
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("cockpit socket collision at %s: no refused connection proving staleness (%v)", path, err)
	}
	if info, err = socketInfo(path); err != nil || identity(info) != want {
		return fmt.Errorf("cockpit socket changed during stale probe: %s", path)
	}
	if _, err := lock.Seek(0, io.SeekStart); err != nil {
		return err
	}
	return os.Remove(path)
}

func (l *Listener) Accept() (net.Conn, error) {
	if l.custom != nil {
		for {
			conn, err := l.custom.Accept()
			if err != nil {
				return nil, err
			}
			if l.customPeerCheck == nil || l.customPeerCheck(conn) == nil {
				return conn, nil
			}
			_ = conn.Close()
		}
	}
	for {
		conn, err := l.AcceptUnix()
		if err != nil {
			return nil, err
		}
		if uid, err := l.peerUID(conn); err == nil && uid == uint32(os.Getuid()) {
			return conn, nil
		}
		conn.Close()
	}
}

func (l *Listener) Close() error {
	l.closed.Store(true)
	if l.custom != nil {
		return l.custom.Close()
	}
	if l.UnixListener != nil {
		return l.UnixListener.Close()
	}
	return nil
}

func (l *Listener) Addr() net.Addr {
	if l.custom != nil {
		return l.custom.Addr()
	}
	if l.UnixListener != nil {
		return l.UnixListener.Addr()
	}
	return nil
}

// Close stops accepts. Release the ownership lock separately after HTTP drain.
func (l *Listener) closeOwned() error {
	l.closed.Store(true)
	if l.custom != nil {
		if e := l.custom.Close(); e != nil && !errors.Is(e, net.ErrClosed) {
			return e
		}
		return nil
	}
	var err error
	if l.UnixListener != nil {
		if e := l.UnixListener.Close(); !errors.Is(e, net.ErrClosed) {
			err = e
		}
	}
	if l.bound != (inode{}) {
		info, e := os.Lstat(l.path)
		if e == nil && identity(info) == l.bound {
			err = errors.Join(err, os.Remove(l.path))
		} else if e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, e)
		}
	}
	return errors.Join(err, l.lock.Close())
}

func peerUID(conn *net.UnixConn) (uint32, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var uid uint32
	var lookup error
	err = raw.Control(func(fd uintptr) { uid, lookup = socketPeerUID(int(fd)) })
	return uid, errors.Join(err, lookup)
}
