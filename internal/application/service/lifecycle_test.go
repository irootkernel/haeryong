package service

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

type memServiceFS struct {
	fs    *memfs.MemFS
	mu    sync.Mutex
	locks map[string]bool
}

func newMemServiceFS() *memServiceFS {
	return &memServiceFS{
		fs:    memfs.New(),
		locks: map[string]bool{},
	}
}

func (m *memServiceFS) Abs(raw string) (string, error) {
	cleaned := path.Clean(filepath.ToSlash(raw))
	if !strings.HasPrefix(cleaned, "/") {
		cleaned = "/" + cleaned
	}
	return cleaned, nil
}

func (m *memServiceFS) EvalSymlinks(raw string) (string, error) {
	cleaned := path.Clean(filepath.ToSlash(raw))
	if cleaned == "" || cleaned == "." || !strings.HasPrefix(cleaned, "/") {
		return "", os.ErrNotExist
	}
	parts := strings.Split(strings.TrimPrefix(cleaned, "/"), "/")
	cur := "/"
	hops := 0
	for i := 0; i < len(parts); i++ {
		seg := parts[i]
		if seg == "" || seg == "." {
			continue
		}
		if seg == ".." {
			cur = path.Dir(cur)
			continue
		}
		next := path.Join(cur, seg)
		info, err := m.fs.Lstat(next)
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			hops++
			if hops > 40 {
				return "", errors.New("too many symlinks")
			}
			target, err := m.fs.Readlink(next)
			if err != nil {
				return "", err
			}
			target = filepath.ToSlash(target)
			rest := parts[i+1:]
			var combined string
			if strings.HasPrefix(target, "/") {
				combined = target
			} else {
				combined = path.Join(cur, target)
			}
			combined = path.Clean(combined)
			parts = append(strings.Split(strings.TrimPrefix(combined, "/"), "/"), rest...)
			cur = "/"
			i = -1
			continue
		}
		cur = next
	}
	if _, err := m.fs.Stat(cur); err != nil {
		return "", err
	}
	return cur, nil
}

func (m *memServiceFS) Lstat(p string) (fs.FileInfo, error)       { return m.fs.Lstat(p) }
func (m *memServiceFS) Mkdir(p string, perm fs.FileMode) error    { return m.fs.Mkdir(p, perm) }
func (m *memServiceFS) MkdirAll(p string, perm fs.FileMode) error { return m.fs.MkdirAll(p, perm) }
func (m *memServiceFS) ReadDir(p string) ([]fs.DirEntry, error)   { return m.fs.ReadDir(p) }
func (m *memServiceFS) Remove(p string) error                     { return m.fs.Remove(p) }
func (m *memServiceFS) Rename(oldp, newp string) error            { return m.fs.Rename(oldp, newp) }
func (m *memServiceFS) CreateTemp(dir, pattern string) (File, error) {
	return m.fs.CreateTemp(dir, pattern)
}

func (m *memServiceFS) CheckPrivateDir(p string) error {
	info, err := m.fs.Lstat(p)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm() != 0700 {
		return fmt.Errorf("profile directory must be owned by this user with mode 0700: %s", p)
	}
	return nil
}

func (m *memServiceFS) OpenPrivateFile(p string, flags int) (File, error) {
	if info, err := m.fs.Lstat(p); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("profile record must be a private regular file: %s", p)
		}
	}
	f, err := m.fs.OpenFile(p, flags, 0600)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		f.Close()
		return nil, fmt.Errorf("profile record must be a private regular file: %s", p)
	}
	return f, nil
}

func (m *memServiceFS) SyncDir(p string) error {
	f, err := m.fs.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

func (m *memServiceFS) TryLock(f File) (func(), error) {
	key := f.Name()
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.locks[key] {
		return nil, ErrLocked
	}
	m.locks[key] = true
	var once sync.Once
	return func() {
		once.Do(func() {
			m.mu.Lock()
			delete(m.locks, key)
			m.mu.Unlock()
		})
	}, nil
}

func (m *memServiceFS) RequireMount(string) error { return nil }

type storageFunc func(context.Context, Profile) (StorageState, func() error, error)

func (f storageFunc) Prepare(c context.Context, p Profile) (StorageState, func() error, error) {
	return f(c, p)
}

type endpointStub struct {
	started bool
	closed  bool
	onStart func()
	stop    func()
	done    chan error
}

func (e *endpointStub) Start(_ context.Context, _ Profile, id Identity, _ int, stop func()) (Identity, error) {
	e.started = true
	e.stop = stop
	e.done = make(chan error)
	if e.onStart != nil {
		e.onStart()
	}
	id.Endpoint = "http://127.0.0.1:9270"
	id.ControlReady = true
	return id, nil
}
func (e *endpointStub) Close(context.Context) error { e.closed = true; return nil }
func (e *endpointStub) Done() <-chan error          { return e.done }

func testSelection(t GinkgoTInterface) (Selection, *memServiceFS) {
	GinkgoHelper()
	mfs := newMemServiceFS()
	parent := "/mem/profile"
	Expect(mfs.MkdirAll(parent, 0700)).To(Succeed())
	s := Selection{Profile: "test", DataDir: path.Join(parent, "library"), FS: mfs}
	_, err := Initialize(s)
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	return s, mfs
}

var _ = It("TestStorageReadinessAndShutdownOwnership", Label("integration"), func() {
	t := GinkgoT()

	s, mfs := testSelection(t)
	endpoint := &endpointStub{}
	closed := false
	dependentsClosed := false
	storage := storageFunc(func(_ context.Context, p Profile) (StorageState, func() error, error) {
		if writer, err := OpenWriter(s); !errors.Is(err, ErrLocked) {
			if writer != nil {
				writer.Close()
			}
			Fail(fmt.Sprint("storage prepared without writer lock"))
		}
		{
			_, err := mfs.fs.Stat(filepath.Join(p.DataDir, "runtime", "endpoint.json"))
			Expect(!os.IsNotExist(err)).To(BeFalse(), func() string { return fmt.Sprint("readiness before storage preparation") })
		}

		return StorageState{Ready: true, State: "test_prepared"}, func() error {
			Expect(dependentsClosed).To(BeTrue(), "auxiliary listeners must drain before storage closes")
			closed = true
			Expect(!endpoint.closed).To(BeFalse(), func() string { return fmt.Sprint("storage closed before endpoint drained") })

			if writer, err := OpenWriter(s); !errors.Is(err, ErrLocked) {
				if writer != nil {
					writer.Close()
				}
				Fail(fmt.Sprint("writer released before storage close"))
			}
			return nil
		}, nil
	})
	runner := Runner{Selection: s, Port: DefaultPort, Storage: storage, Endpoint: endpoint, CloseDependents: func() error {
		Expect(endpoint.closed).To(BeTrue(), "management endpoint must stop before auxiliary listeners drain")
		dependentsClosed = true
		return nil
	}}
	err := runner.Run(context.Background(), func(id Identity) {
		Expect(!id.Storage.Ready).To(BeFalse(), func() string { return fmt.Sprint("storage readiness discarded") })

		p, _ := Load(s)
		discovered, err := ReadDiscovery(p)
		Expect(err != nil || discovered != id).To(BeFalse(), func() string { return fmt.Sprintf("published identity mismatch: %v", err) })
		runtimeDir := filepath.Join(p.DataDir, "runtime")
		var oldReader Identity
		Expect(readJSONFS(mfs, filepath.Join(runtimeDir, discoveryFile), &oldReader)).To(Succeed())
		Expect(oldReader).To(Equal(id))
		Expect(ReadDiscoveryForProcess(p, os.Getpid())).To(Equal(id))
		_, err = ReadDiscoveryForProcess(p, os.Getpid()+1)
		Expect(err).To(MatchError(ErrDiscoveryProcessMismatch))
		Expect(writeJSONFS(mfs, runtimeDir, discoveryProcessFile, discoveryProcess{"older-instance", os.Getpid()})).To(Succeed())
		_, err = ReadDiscoveryForProcess(p, os.Getpid())
		Expect(err).To(MatchError(ErrDiscoveryProcessMismatch))

		// Earlier daemons publish only the ordinary discovery record.
		Expect(mfs.Remove(filepath.Join(runtimeDir, discoveryProcessFile))).To(Succeed())
		Expect(ReadDiscovery(p)).To(Equal(id))
		_, err = ReadDiscoveryForProcess(p, os.Getpid())
		Expect(err).To(MatchError(ErrDiscoveryProcessMismatch))

		endpoint.stop()
	})
	Expect(err != nil || !closed).To(BeFalse(), func() string { return fmt.Sprintf("shutdown: %v closed=%v", err, closed) })

	writer, err := OpenWriter(s)
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	writer.Close()
})
var _ = It("TestStorageFailureDoesNotAdvertiseOrRetainLock", Label("integration"), func() {
	t := GinkgoT()

	s, _ := testSelection(t)
	endpoint := &endpointStub{}
	failure := errors.New("migration/recovery not ready")
	runner := Runner{Selection: s, Port: DefaultPort, Storage: storageFunc(func(context.Context, Profile) (StorageState, func() error, error) {
		return StorageState{}, nil, failure
	}), Endpoint: endpoint}
	err := runner.Run(context.Background(), func(Identity) { Fail(fmt.Sprint("advertised failed storage")) })
	Expect(!errors.Is(err, failure) || endpoint.started).To(BeFalse(), func() string { return fmt.Sprintf("storage failure not fenced: %v", err) })

	writer, err := OpenWriter(s)
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	writer.Close()
})

var _ = It("validates process ownership under the writer lock before any startup writes", Label("integration"), func() {
	s, _ := testSelection(GinkgoT())
	profile, err := Load(s)
	Expect(err).NotTo(HaveOccurred())
	rejected := errors.New("managed profile mismatch")
	endpoint := &endpointStub{}
	runner := Runner{Selection: s, Port: DefaultPort, Endpoint: endpoint,
		ValidateProfile: func(_ context.Context, owned Profile) error {
			Expect(owned).To(Equal(profile))
			writer, lockErr := OpenWriter(s)
			if writer != nil {
				writer.Close()
			}
			Expect(errors.Is(lockErr, ErrLocked)).To(BeTrue())
			return rejected
		}, Storage: storageFunc(func(context.Context, Profile) (StorageState, func() error, error) {
			Fail("a denied process reached storage preparation")
			return StorageState{}, nil, nil
		})}
	Expect(runner.Run(context.Background(), func(Identity) { Fail("a denied process advertised readiness") })).To(MatchError(rejected))
	Expect(endpoint.started).To(BeFalse())
	Expect(Load(s)).To(Equal(profile))
	writer, err := OpenWriter(s)
	Expect(err).NotTo(HaveOccurred())
	Expect(writer.Close()).To(Succeed())
})

var _ = It("drains dependent listeners before storage even when startup fails after preparation", Label("integration"), func() {
	s, _ := testSelection(GinkgoT())
	dependentClosed, storageClosed := false, false
	failure := errors.New("listener configuration unavailable")
	runner := Runner{Selection: s, Port: DefaultPort, Endpoint: &endpointStub{}, Storage: storageFunc(func(context.Context, Profile) (StorageState, func() error, error) {
		return StorageState{Ready: true}, func() error { Expect(dependentClosed).To(BeTrue()); storageClosed = true; return nil }, nil
	}), ListenerPort: func(context.Context) (int, error) { return 0, failure }, CloseDependents: func() error { dependentClosed = true; return nil }}
	Expect(runner.Run(context.Background(), func(Identity) { Fail("failed startup advertised readiness") })).To(MatchError(failure))
	Expect(storageClosed).To(BeTrue())
	w, err := OpenWriter(s)
	Expect(err).NotTo(HaveOccurred())
	Expect(w.Close()).To(Succeed())
})
var _ = It("TestProfilePrivateRecordsAndIdentityBinding", Label("unit"), func() {
	t := GinkgoT()

	s, mfs := testSelection(t)
	p, err := Load(s)
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	s.Profile = "other"
	{
		_, err := Load(s)
		Expect(err == nil).To(BeFalse(), func() string { return fmt.Sprint("accepted wrong profile name") })
	}

	s.Profile = p.Name
	recordPath := filepath.Join(p.DataDir, "profile.json")
	{
		err := mfs.fs.Chmod(recordPath, 0644)
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}
	{

		_, err := Load(s)
		Expect(err == nil).To(BeFalse(), func() string { return fmt.Sprint("accepted exposed credential file") })
	}

	Expect(mfs.fs.Chmod(recordPath, 0600)).To(Succeed())
	original := recordPath + ".original"
	{
		err := mfs.fs.Rename(recordPath, original)
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}
	{

		err := mfs.fs.Symlink(original, recordPath)
		Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })
	}
	{

		_, err := Load(s)
		Expect(err == nil).To(BeFalse(), func() string { return fmt.Sprint("followed credential symlink") })
	}

})
var _ = It("TestRunnerPortBoundaries", Label("unit"), func() {
	t := GinkgoT()

	s, _ := testSelection(t)
	for _, port := range []int{1, 1023, 1024, 9000, 9999, 65535, 65536} {
		endpoint := &endpointStub{}
		runner := Runner{Selection: s, Port: port, Storage: pendingFixture{}, Endpoint: endpoint}
		err := runner.Run(context.Background(), func(Identity) { endpoint.stop() })
		if port < 1024 || port > 65535 {
			Expect(err == nil || !strings.Contains(err.Error(), "1024 and 65535") || endpoint.started).To(BeFalse(), func() string { return fmt.Sprintf("invalid port %d reached endpoint: %v", port, err) })

		} else if err != nil || !endpoint.started {
			Fail(fmt.Sprintf("valid port %d rejected: %v", port, err))
		}
	}
})

type pendingFixture struct{}

func (pendingFixture) Prepare(context.Context, Profile) (StorageState, func() error, error) {
	return StorageState{State: "fixture_pending"}, func() error { return nil }, nil
}

var _ = It("Copies restore profile switch and rollback retain file rename directory-sync ordering and propagate sync failures", Label("unit"), func() {
	s, mfs := testSelection(GinkgoT())
	w, e := OpenWriter(s)
	Expect(e).NotTo(HaveOccurred())
	defer w.Close()
	old := w.Profile
	library, e := NewID()
	Expect(e).NotTo(HaveOccurred())
	Expect(w.RestoreIdentity(library, strings.Repeat("ab", 32))).To(Succeed())
	switched, e := Load(s)
	Expect(e).NotTo(HaveOccurred())
	Expect(switched.LibraryID).To(Equal(library))
	Expect(w.RestorePriorProfile(old)).To(Succeed())
	restored, e := Load(s)
	Expect(e).NotTo(HaveOccurred())
	Expect(restored).To(Equal(old))
	injected := errors.New("profile parent sync failure")
	order := []string{}
	next := old
	next.LibraryID = library
	e = writeJSONWithFaultFS(mfs, old.DataDir, "profile.json", next, func(phase string) error {
		order = append(order, phase)
		if phase == "profile_directory_sync" {
			// Reaching this boundary requires successful file sync, close and rename.
			onDisk, e := Load(s)
			Expect(e).NotTo(HaveOccurred())
			Expect(onDisk).To(Equal(next))
			return injected
		}
		return nil
	})
	Expect(e).To(MatchError(injected))
	Expect(order).To(Equal([]string{"profile_file_sync", "profile_rename", "profile_directory_sync"}))
	Expect(writeJSONFS(mfs, old.DataDir, "profile.json", old)).To(Succeed())
})
