package service

import (
	"context"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type fakeWaitFS struct {
	FS
	attempts atomic.Int32
	unlockAt int32
}

type fakeWaitFile struct{ File }

func (fakeWaitFile) Close() error { return nil }

func (f *fakeWaitFS) OpenPrivateFile(string, int) (File, error) { return fakeWaitFile{}, nil }

func (f *fakeWaitFS) TryLock(File) (func(), error) {
	if f.attempts.Add(1) >= f.unlockAt {
		return func() {}, nil
	}
	return nil, ErrLocked
}

var _ = Describe("service host-env and WaitStopped ticker seams", Label("unit"), func() {
	It("resolves DefaultProfilesRootWith and Selection.path strictly from injected callbacks", func() {
		home := "/mem/home"
		xdg := "/mem/xdg-data"
		root, err := DefaultProfilesRootWith(
			func(k string) (string, bool) {
				if k == "XDG_DATA_HOME" {
					return xdg, true
				}
				return "", false
			},
			func() (string, error) { return home, nil },
		)
		Expect(err).NotTo(HaveOccurred())
		switch runtime.GOOS {
		case "darwin":
			Expect(root).To(Equal(filepath.Join(home, "Library", "Application Support", "Haeryong", "profiles")))
		case "linux":
			Expect(root).To(Equal(filepath.Join(xdg, "haeryong", "profiles")))
		}

		sel := Selection{
			Profile:     "isolated",
			EnvLookup:   func(string) (string, bool) { return "", false },
			UserHomeDir: func() (string, error) { return home, nil },
		}
		got, err := sel.path()
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(HavePrefix(home))
		Expect(got).To(HaveSuffix(filepath.Join("profiles", "isolated")))
	})

	It("WaitStoppedWithTicker polls on fake ticker ticks and honors ctx cancellation", func() {
		tickCh := make(chan time.Time, 4)
		var gotInterval time.Duration
		stopped := false
		fakeTicker := func(d time.Duration) (<-chan time.Time, func()) {
			gotInterval = d
			return tickCh, func() { stopped = true }
		}

		fsys := &fakeWaitFS{unlockAt: 3}
		p := Profile{DataDir: "/mem/profile", fs: fsys}
		tickCh <- time.Time{}
		tickCh <- time.Time{}
		Expect(WaitStoppedWithTicker(context.Background(), p, 0, fakeTicker)).To(Succeed())
		Expect(gotInterval).To(Equal(25 * time.Millisecond))
		Expect(stopped).To(BeTrue())
		Expect(fsys.attempts.Load()).To(Equal(int32(3)))

		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		blockedFS := &fakeWaitFS{unlockAt: 99}
		err := WaitStoppedWithTicker(ctx, Profile{DataDir: "/mem/profile", fs: blockedFS}, 7*time.Millisecond, fakeTicker)
		Expect(err).To(MatchError(ContainSubstring("writer release not confirmed")))
		Expect(gotInterval).To(Equal(7 * time.Millisecond))
	})
})
