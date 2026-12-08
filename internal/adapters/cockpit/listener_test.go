package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/memfs"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

type memSocketInfo struct {
	fs.FileInfo
	isSock bool
	ino    uint64
}

func (i memSocketInfo) Mode() fs.FileMode {
	if i.isSock {
		return os.ModeSocket | i.FileInfo.Mode().Perm()
	}
	return i.FileInfo.Mode()
}

type memLockHandle struct {
	memfs.File
	env    *memListenEnv
	path   string
	locked bool
}

func (h *memLockHandle) FlockNB() error {
	h.env.mu.Lock()
	defer h.env.mu.Unlock()
	if h.env.locks[h.path] {
		return syscall.EWOULDBLOCK
	}
	h.env.locks[h.path] = true
	h.locked = true
	return nil
}

func (h *memLockHandle) Close() error {
	h.env.mu.Lock()
	if h.locked {
		delete(h.env.locks, h.path)
		h.locked = false
	}
	h.env.mu.Unlock()
	return h.File.Close()
}

type memListenEnv struct {
	fs      *memfs.MemFS
	mu      sync.Mutex
	locks   map[string]bool
	sockets map[string]*memSocketNode
	nextIno atomic.Uint64
}

type memSocketNode struct {
	ino uint64
	ln  *memnet.PipeListener
}

func newMemListenEnv() *memListenEnv {
	e := &memListenEnv{
		fs:      memfs.New(),
		locks:   map[string]bool{},
		sockets: map[string]*memSocketNode{},
	}
	e.nextIno.Store(100)
	return e
}

func (e *memListenEnv) Lstat(p string) (fs.FileInfo, error) {
	info, err := e.fs.Lstat(p)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	sock := e.sockets[p]
	e.mu.Unlock()
	if sock != nil {
		return memSocketInfo{FileInfo: info, isSock: true, ino: sock.ino}, nil
	}
	return memSocketInfo{FileInfo: info, ino: 1}, nil
}

func (e *memListenEnv) Mkdir(p string, perm fs.FileMode) error {
	return e.fs.Mkdir(p, perm)
}

func (e *memListenEnv) Chmod(p string, mode fs.FileMode) error {
	return e.fs.Chmod(p, mode)
}

func (e *memListenEnv) Remove(p string) error {
	e.mu.Lock()
	delete(e.sockets, p)
	e.mu.Unlock()
	return e.fs.Remove(p)
}

func (e *memListenEnv) RenameSocket(oldPath, newPath string) error {
	if err := e.fs.Rename(oldPath, newPath); err != nil {
		return err
	}
	e.mu.Lock()
	if s, ok := e.sockets[oldPath]; ok {
		delete(e.sockets, oldPath)
		e.sockets[newPath] = s
	}
	e.mu.Unlock()
	return nil
}

func (e *memListenEnv) OpenLock(p string) (lockHandle, error) {
	f, err := e.fs.OpenFile(p, os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return nil, err
	}
	return &memLockHandle{File: f, env: e, path: p}, nil
}

func (e *memListenEnv) ListenUnix(p string) (net.Listener, error) {
	if _, err := e.fs.Lstat(p); err == nil {
		return nil, syscall.EADDRINUSE
	}
	if err := e.fs.WriteFile(p, nil, 0755); err != nil {
		return nil, err
	}
	ln := memnet.NewPipeListenerWithAddr("unix", p)
	ino := e.nextIno.Add(1)
	e.mu.Lock()
	e.sockets[p] = &memSocketNode{ino: ino, ln: ln}
	e.mu.Unlock()
	return ln, nil
}

func (e *memListenEnv) DialUnix(ctx context.Context, p string) (net.Conn, error) {
	e.mu.Lock()
	sock := e.sockets[p]
	e.mu.Unlock()
	if sock == nil {
		return nil, syscall.ENOENT
	}
	return sock.ln.DialContext(ctx, "unix", p)
}

func (e *memListenEnv) Identity(info fs.FileInfo) inode {
	if mi, ok := info.(memSocketInfo); ok {
		return inode{Dev: 1, Ino: mi.ino}
	}
	return inode{}
}

func (e *memListenEnv) Owned(fs.FileInfo) bool   { return true }
func (e *memListenEnv) Nlink(fs.FileInfo) uint64 { return 1 }

func memSocketProfile(env *memListenEnv, name string) string {
	GinkgoHelper()
	p := filepath.Join("/mem", name)
	Expect(env.fs.MkdirAll(p, 0700)).To(Succeed())
	Expect(env.fs.Chmod(p, 0700)).To(Succeed())
	return p
}

var _ = It("T-014-02-02 measures the physical socket path in bytes", Label("unit"), func() {
	Expect(CheckPath(strings.Repeat("é", 50) + strings.Repeat("a", socketPathLimit-100))).To(Succeed())
	Expect(CheckPath(strings.Repeat("é", 50) + strings.Repeat("a", socketPathLimit-99))).To(MatchError(ContainSubstring("exceeds")))
})

var _ = It("T-014-02-02 rejects inaccessible directories and foreign socket paths", Label("unit"), func() {
	env := newMemListenEnv()
	profile := memSocketProfile(env, "p1")
	aliasRoot := memSocketProfile(env, "p2")
	alias := filepath.Join(aliasRoot, "alias")
	Expect(env.fs.Symlink(profile, alias)).To(Succeed())
	_, err := listenWithEnv(context.Background(), alias, nil, nil, env)
	Expect(err).To(MatchError(ContainSubstring("mode 0700")))

	dir := filepath.Dir(Path(profile))
	Expect(env.fs.Mkdir(dir, 0755)).To(Succeed())
	Expect(env.fs.Chmod(dir, 0755)).To(Succeed())
	_, err = listenWithEnv(context.Background(), profile, nil, nil, env)
	Expect(err).To(MatchError(ContainSubstring("mode 0700")))

	Expect(env.fs.Chmod(dir, 0700)).To(Succeed())
	Expect(env.fs.WriteFile(Path(profile), []byte("foreign"), 0600)).To(Succeed())
	_, err = listenWithEnv(context.Background(), profile, nil, nil, env)
	Expect(err).To(MatchError(ContainSubstring("must be owned")))

	got, err := env.fs.ReadFile(Path(profile))
	Expect(err).NotTo(HaveOccurred())
	Expect(string(got)).To(Equal("foreign"))
})

var _ = It("T-014-02-02 closes mismatched and unknown peers before accepting the verified connection", Label("unit"), func() {
	env := newMemListenEnv()
	profile := memSocketProfile(env, "peers")
	checks := 0 // The Accept goroutine owns this sequence.
	listener, err := listenWithEnv(context.Background(), profile, nil, func(net.Conn) error {
		checks++
		switch checks {
		case 1:
			return errors.New("mismatched peer uid")
		case 2:
			return errors.New("injected lookup failure")
		default:
			return nil
		}
	}, env)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(listener.closeOwned)

	accepted := make(chan net.Conn, 1)
	go func() {
		conn, _ := listener.Accept()
		accepted <- conn
	}()
	for range 2 {
		conn, err := env.DialUnix(context.Background(), Path(profile))
		Expect(err).NotTo(HaveOccurred())
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		_, err = conn.Read(make([]byte, 1))
		Expect(err).To(SatisfyAny(Equal(io.EOF), Equal(io.ErrClosedPipe)))
		Expect(conn.Close()).To(Succeed())
	}
	conn, err := env.DialUnix(context.Background(), Path(profile))
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(conn.Close)
	var selected net.Conn
	Eventually(accepted).Should(Receive(&selected))
	Expect(selected).NotTo(BeNil())
	Expect(selected.Close()).To(Succeed())
})

var _ = It("T-014-02-02 recovers only a recorded and kernel-refused inode under the exclusive lock", Label("unit"), func() {
	env := newMemListenEnv()
	profile := memSocketProfile(env, "recover")
	sockPath := Path(profile)
	ctx := context.Background()
	l, err := listenWithEnv(ctx, profile, nil, nil, env)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = l.Close(); _ = l.lock.Close() })

	_, err = listenWithEnv(ctx, profile, nil, nil, env)
	Expect(err).To(MatchError(ContainSubstring("lock collision")))

	// Losing the lock alone is insufficient: the daemon is still alive (Accept is running).
	Expect(l.lock.Close()).To(Succeed())
	acceptDone := make(chan struct{})
	go func() {
		defer close(acceptDone)
		if c, err := l.Accept(); err == nil && c != nil {
			_ = c.Close()
		}
	}()
	_, err = listenWithEnv(ctx, profile, nil, nil, env)
	Expect(err).To(MatchError(ContainSubstring("no refused connection")))
	Expect(l.Close()).To(Succeed())
	<-acceptDone

	restored, err := listenWithEnv(ctx, profile, nil, nil, env)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = restored.closeOwned() })
	info, err := socketInfoEnv(env, sockPath)
	Expect(err).NotTo(HaveOccurred())
	Expect(env.Identity(info)).To(Equal(restored.bound))

	record, err := env.fs.ReadFile(sockPath + ".lock")
	Expect(err).NotTo(HaveOccurred())
	var logged inode
	Expect(json.Unmarshal(record, &logged)).To(Succeed())
	Expect(logged).To(Equal(restored.bound))

	Expect(env.RenameSocket(sockPath, sockPath+".prior")).To(Succeed())
	foreign, err := env.ListenUnix(sockPath)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = foreign.Close() })
	Expect(env.Chmod(sockPath, 0600)).To(Succeed())
	Expect(restored.closeOwned()).To(Succeed())

	info, err = socketInfoEnv(env, sockPath)
	Expect(err).NotTo(HaveOccurred())
	Expect(env.Identity(info)).NotTo(Equal(logged))
	Expect(foreign.Close()).To(Succeed())

	_, err = listenWithEnv(ctx, profile, nil, nil, env)
	Expect(err).To(MatchError(ContainSubstring("inode is not recorded")))
	_, err = socketInfoEnv(env, sockPath)
	Expect(err).NotTo(HaveOccurred())
})
