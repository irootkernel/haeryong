package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func socketProfile() string {
	GinkgoHelper()
	path, err := os.MkdirTemp("/tmp", "hy-cockpit-")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(os.RemoveAll, path)
	physical, err := filepath.EvalSymlinks(path)
	Expect(err).NotTo(HaveOccurred())
	return physical
}

var _ = It("T-014-02-02 measures the physical socket path in bytes", Label("unit"), func() {
	Expect(CheckPath(strings.Repeat("é", 50) + strings.Repeat("a", socketPathLimit-100))).To(Succeed())
	Expect(CheckPath(strings.Repeat("é", 50) + strings.Repeat("a", socketPathLimit-99))).To(MatchError(ContainSubstring("exceeds")))
})

var _ = It("T-014-02-02 rejects inaccessible directories and foreign socket paths", Label("integration"), func() {
	profile := socketProfile()
	alias := filepath.Join(socketProfile(), "alias")
	Expect(os.Symlink(profile, alias)).To(Succeed())
	_, err := Listen(context.Background(), alias)
	Expect(err).To(MatchError(ContainSubstring("mode 0700")))
	dir := filepath.Dir(Path(profile))
	Expect(os.Mkdir(dir, 0755)).To(Succeed())
	Expect(os.Chmod(dir, 0755)).To(Succeed())
	_, err = Listen(context.Background(), profile)
	Expect(err).To(MatchError(ContainSubstring("mode 0700")))
	Expect(os.Chmod(dir, 0700)).To(Succeed())
	Expect(os.WriteFile(Path(profile), []byte("foreign"), 0600)).To(Succeed())
	_, err = Listen(context.Background(), profile)
	Expect(err).To(MatchError(ContainSubstring("must be owned")))
	got, err := os.ReadFile(Path(profile))
	Expect(err).NotTo(HaveOccurred())
	Expect(string(got)).To(Equal("foreign"))
})

var _ = It("T-014-02-02 closes mismatched and unknown peers before accepting the verified connection", Label("integration"), func() {
	profile := socketProfile()
	checks := 0 // The Accept goroutine owns this sequence.
	listener, err := listen(context.Background(), profile, func(conn *net.UnixConn) (uint32, error) {
		checks++
		switch checks {
		case 1:
			return uint32(os.Getuid()) + 1, nil
		case 2:
			return 0, errors.New("injected lookup failure")
		default:
			return peerUID(conn)
		}
	})
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(listener.closeOwned)
	Expect(listener.SetDeadline(time.Now().Add(3 * time.Second))).To(Succeed())
	accepted := make(chan net.Conn, 1)
	go func() {
		conn, _ := listener.Accept()
		accepted <- conn
	}()
	for range 2 {
		conn, err := net.Dial("unix", Path(profile))
		Expect(err).NotTo(HaveOccurred())
		Expect(conn.SetReadDeadline(time.Now().Add(time.Second))).To(Succeed())
		_, err = conn.Read(make([]byte, 1))
		Expect(err).To(MatchError("EOF"))
		Expect(conn.Close()).To(Succeed())
	}
	conn, err := net.Dial("unix", Path(profile))
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(conn.Close)
	var selected net.Conn
	Eventually(accepted).Should(Receive(&selected))
	Expect(selected).NotTo(BeNil())
	Expect(selected.Close()).To(Succeed())
})

var _ = It("T-014-02-02 recovers only a recorded and kernel-refused inode under the exclusive lock", Label("integration"), func() {
	profile := socketProfile()
	path := Path(profile)
	ctx := context.Background()
	l, err := Listen(ctx, profile)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = l.UnixListener.Close(); _ = l.lock.Close() })
	_, err = Listen(ctx, profile)
	Expect(err).To(MatchError(ContainSubstring("lock collision")))
	// Losing the lock alone is insufficient: the daemon is still alive.
	Expect(l.lock.Close()).To(Succeed())
	_, err = Listen(ctx, profile)
	Expect(err).To(MatchError(ContainSubstring("no refused connection")))
	Expect(l.Close()).To(Succeed())

	restored, err := Listen(ctx, profile)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { _ = restored.closeOwned() })
	info, err := socketInfo(path)
	Expect(err).NotTo(HaveOccurred())
	Expect(identity(info)).To(Equal(restored.bound))
	record, err := os.ReadFile(path + ".lock")
	Expect(err).NotTo(HaveOccurred())
	var logged inode
	Expect(json.Unmarshal(record, &logged)).To(Succeed())
	Expect(logged).To(Equal(restored.bound))

	Expect(os.Rename(path, path+".prior")).To(Succeed())
	foreign, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	Expect(err).NotTo(HaveOccurred())
	foreign.SetUnlinkOnClose(false)
	DeferCleanup(func() { _ = foreign.Close() })
	Expect(os.Chmod(path, 0600)).To(Succeed())
	Expect(restored.closeOwned()).To(Succeed())
	info, err = socketInfo(path)
	Expect(err).NotTo(HaveOccurred())
	Expect(identity(info)).NotTo(Equal(logged))
	Expect(foreign.Close()).To(Succeed())
	_, err = Listen(ctx, profile)
	Expect(err).To(MatchError(ContainSubstring("inode is not recorded")))
	_, err = socketInfo(path)
	Expect(err).NotTo(HaveOccurred())
})
