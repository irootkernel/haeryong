package origins_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

type memOriginsFS struct {
	fs    *memfs.MemFS
	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

func newMemOriginsFS() *memOriginsFS {
	return &memOriginsFS{
		fs:    memfs.New(),
		locks: map[string]*sync.Mutex{},
	}
}

func (m *memOriginsFS) Lstat(name string) (fs.FileInfo, error)     { return m.fs.Lstat(name) }
func (m *memOriginsFS) ReadFile(name string) ([]byte, error)       { return m.fs.ReadFile(name) }
func (m *memOriginsFS) ReadDir(name string) ([]fs.DirEntry, error) { return m.fs.ReadDir(name) }
func (m *memOriginsFS) Remove(name string) error                   { return m.fs.Remove(name) }
func (m *memOriginsFS) Rename(oldpath, newpath string) error       { return m.fs.Rename(oldpath, newpath) }
func (m *memOriginsFS) Mkdir(name string, perm fs.FileMode) error  { return m.fs.Mkdir(name, perm) }
func (m *memOriginsFS) OpenFile(name string, flag int, perm fs.FileMode) (origins.File, error) {
	return m.fs.OpenFile(name, flag, perm)
}
func (m *memOriginsFS) SyncDir(dir string) error {
	f, err := m.fs.Open(dir)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}
func (m *memOriginsFS) Lock(file origins.File) (func(), error) {
	named, ok := file.(interface{ Name() string })
	if !ok {
		return nil, &origins.Error{Reason: origins.ReasonPrivatePath}
	}
	key := named.Name()
	m.mu.Lock()
	l, exists := m.locks[key]
	if !exists {
		l = &sync.Mutex{}
		m.locks[key] = l
	}
	m.mu.Unlock()
	l.Lock()
	return l.Unlock, nil
}

type testLedgerFile struct {
	LedgerID  string           `json:"ledger_id"`
	CreatedAt string           `json:"created_at"`
	Records   []origins.Record `json:"records"`
}

type testMarkerFile struct {
	State      string `json:"state"`
	AppStateID string `json:"app_state_id"`
	LedgerID   string `json:"ledger_id"`
	CreatedAt  string `json:"created_at"`
}

// id builds a canonical UUID-shaped identifier from a short numeric seed so
// ledger validation sees realistic hex-only service identities.
func id(seed int) string {
	return fmt.Sprintf("00000000-0000-0000-0000-%012d", seed)
}

func digestFor(seed byte) string {
	out := make([]byte, 64)
	for i := range out {
		out[i] = '0' + seed%10
	}
	return string(out)
}

func reservation(library, version, set, digest string) origins.Reservation {
	return origins.Reservation{LibraryID: library, VersionID: version, ContentSetID: set, PayloadSHA256: digest}
}

func ledgerBytes(m *memOriginsFS, base string) []byte {
	raw, err := m.fs.ReadFile(filepath.Join(base, "origin-state", "ledger.json"))
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	return raw
}

func writeScratchMarker(m *memOriginsFS, base, state, ledgerID string) {
	marker := testMarkerFile{State: state, AppStateID: id(997), LedgerID: ledgerID, CreatedAt: "2026-10-18T00:00:00Z"}
	raw, err := json.Marshal(marker)
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	ExpectWithOffset(1, m.fs.WriteFile(filepath.Join(base, "app-state.json"), raw, 0o600)).To(Succeed())
}

var _ = Describe("Ledger reservations", Label("unit"), func() {
	var (
		m    *memOriginsFS
		base string
	)

	BeforeEach(func() {
		m = newMemOriginsFS()
		base = "/mem/haeryong-origins"
		Expect(m.fs.MkdirAll(base, 0o700)).To(Succeed())
	})

	newManager := func(dir string, faults origins.Faults) *origins.Manager {
		return origins.NewManagerWithFS(dir, faults, m)
	}

	It("initializes first use with a ready marker and a durable filled ledger", func() {
		manager := newManager(base, origins.Faults{})
		record, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(record.Port).To(Equal(9281))
		Expect(record.State).To(Equal(origins.StateActive))
		Expect(origins.Origin(record.Port)).To(Equal("http://127.0.0.1:9281"))
		raw, err := m.fs.ReadFile(filepath.Join(base, "app-state.json"))
		Expect(err).NotTo(HaveOccurred())
		var marker testMarkerFile
		Expect(json.Unmarshal(raw, &marker)).To(Succeed())
		Expect(marker.State).To(Equal(origins.MarkerReady))
		info, err := m.fs.Stat(filepath.Join(base, "origin-state"))
		Expect(err).NotTo(HaveOccurred())
		Expect(info.Mode().Perm()).To(Equal(os.FileMode(0o700)))
		file, err := m.fs.Stat(filepath.Join(base, "origin-state", "ledger.json"))
		Expect(err).NotTo(HaveOccurred())
		Expect(file.Mode().Perm()).To(Equal(os.FileMode(0o600)))
	})

	It("creates the managed base under realistic 0755 user parents without modifying them", func() {
		home := filepath.Join(base, "home")
		support := filepath.Join(home, "Library", "Application Support")
		Expect(m.fs.MkdirAll(support, 0o755)).To(Succeed())
		parents := []string{home, filepath.Join(home, "Library"), support}
		for _, parent := range parents {
			Expect(m.fs.Chmod(parent, 0o755)).To(Succeed())
		}
		manager := newManager(filepath.Join(support, "Haeryong"), origins.Faults{})
		_, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		created, err := m.fs.Stat(filepath.Join(support, "Haeryong"))
		Expect(err).NotTo(HaveOccurred())
		Expect(created.Mode().Perm()).To(Equal(os.FileMode(0o700)))
		for _, parent := range parents {
			kept, err := m.fs.Stat(parent)
			Expect(err).NotTo(HaveOccurred())
			Expect(kept.Mode().Perm()).To(Equal(os.FileMode(0o755)))
		}
	})

	It("reuses the exact tuple without rewriting the ledger", func() {
		manager := newManager(base, origins.Faults{})
		first, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		before := ledgerBytes(m, base)
		second, err := newManager(base, origins.Faults{}).Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(second).To(Equal(first))
		Expect(ledgerBytes(m, base)).To(Equal(before))
	})

	It("returns a sticky record unchanged even when an exclusion now covers its port", func() {
		manager := newManager(base, origins.Faults{})
		first, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		before := ledgerBytes(m, base)
		again, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, func(port int) bool { return port == first.Port })
		Expect(err).NotTo(HaveOccurred())
		Expect(again).To(Equal(first))
		Expect(ledgerBytes(m, base)).To(Equal(before))
	})

	It("rejects an immutable identity conflict before publishing anything", func() {
		manager := newManager(base, origins.Faults{})
		_, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		before := ledgerBytes(m, base)
		_, err = manager.Reserve(reservation(id(1+0), id(1+100), id(2+200), digestFor(2)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonInvalidLedger}))
		Expect(ledgerBytes(m, base)).To(Equal(before))
	})

	It("allocates distinct ports for concurrent reservations through one manager", func() {
		manager := newManager(base, origins.Faults{})
		pool := origins.Pool{BasePort: 9281, Count: 8}
		const workers = 6
		type outcome struct {
			record origins.Record
			err    error
		}
		results := make([]outcome, workers)
		var wait sync.WaitGroup
		for i := 0; i < workers; i++ {
			wait.Add(1)
			go func(slot int) {
				defer wait.Done()
				record, err := manager.Reserve(reservation(id(slot+300), id(1+100), id(1+200), digestFor(byte(slot+1))), pool, nil)
				results[slot] = outcome{record: record, err: err}
			}(i)
		}
		wait.Wait()
		seen := map[int]bool{}
		for _, result := range results {
			Expect(result.err).NotTo(HaveOccurred())
			Expect(seen[result.record.Port]).To(BeFalse())
			seen[result.record.Port] = true
		}
	})

	It("converges concurrent first use from separate managers onto one ledger", func() {
		pool := origins.Pool{BasePort: 9281, Count: 8}
		first := newManager(base, origins.Faults{})
		second := newManager(base, origins.Faults{})
		var wait sync.WaitGroup
		outcomes := make(chan origins.Record, 2)
		failures := make(chan error, 2)
		wait.Add(2)
		go func() {
			defer wait.Done()
			record, err := first.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), pool, nil)
			if err != nil {
				failures <- err
				return
			}
			outcomes <- record
		}()
		go func() {
			defer wait.Done()
			record, err := second.Reserve(reservation(id(2+0), id(2+100), id(2+200), digestFor(2)), pool, nil)
			if err != nil {
				failures <- err
				return
			}
			outcomes <- record
		}()
		wait.Wait()
		close(outcomes)
		close(failures)
		for err := range failures {
			Expect(err).NotTo(HaveOccurred())
		}
		records := []origins.Record{}
		for record := range outcomes {
			records = append(records, record)
		}
		Expect(records).To(HaveLen(2))
		Expect(records[0].Port).NotTo(Equal(records[1].Port))
		var ledger testLedgerFile
		Expect(json.Unmarshal(ledgerBytes(m, base), &ledger)).To(Succeed())
		Expect(ledger.Records).To(HaveLen(2))
		raw, err := m.fs.ReadFile(filepath.Join(base, "app-state.json"))
		Expect(err).NotTo(HaveOccurred())
		var marker testMarkerFile
		Expect(json.Unmarshal(raw, &marker)).To(Succeed())
		Expect(marker.State).To(Equal(origins.MarkerReady))
		Expect(marker.LedgerID).To(Equal(ledger.LedgerID))
	})

	It("never allocates legacy or excluded ports and reports exhaustion", func() {
		manager := newManager(base, origins.Faults{})
		pool := origins.Pool{BasePort: 9270, Count: 6}
		exclude := func(port int) bool { return port == 9270 || port == 9271 }
		var ports []int
		for i := 0; i < 2; i++ {
			record, err := manager.Reserve(reservation(id(i+400), id(1+100), id(1+200), digestFor(byte(i+1))), pool, exclude)
			Expect(err).NotTo(HaveOccurred())
			ports = append(ports, record.Port)
		}
		Expect(ports).To(Equal([]int{9274, 9275}))
		_, err := manager.Reserve(reservation(id(995), id(1+100), id(1+200), digestFor(9)), pool, exclude)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonExhausted}))
	})

	It("refuses a loaded record claiming a frozen legacy port", func() {
		manager := newManager(base, origins.Faults{})
		_, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		var ledger testLedgerFile
		Expect(json.Unmarshal(ledgerBytes(m, base), &ledger)).To(Succeed())
		ledger.Records = append(ledger.Records, origins.Record{Port: 9272, LibraryID: id(2 + 0), VersionID: id(2 + 100), ContentSetID: id(2 + 200), PayloadSHA256: digestFor(2), State: origins.StateActive, CreatedAt: "2026-10-18T00:00:00Z"})
		raw, err := json.Marshal(ledger)
		Expect(err).NotTo(HaveOccurred())
		Expect(m.fs.WriteFile(filepath.Join(base, "origin-state", "ledger.json"), raw, 0o600)).To(Succeed())
		_, err = newManager(base, origins.Faults{}).Reserve(reservation(id(3+0), id(3+100), id(3+200), digestFor(3)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonInvalidLedger}))
	})

	It("cleans crashed owned publication temp files under the lock", func() {
		Expect(m.fs.MkdirAll(filepath.Join(base, "origin-state"), 0o700)).To(Succeed())
		crashed := filepath.Join(base, "origin-state", ".ledger.abandoned.tmp")
		Expect(m.fs.WriteFile(crashed, []byte("{}"), 0o600)).To(Succeed())
		other := filepath.Join(base, "origin-state", "unrelated.txt")
		Expect(m.fs.WriteFile(other, []byte("keep"), 0o600)).To(Succeed())
		manager := newManager(base, origins.Faults{})
		_, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		_, statErr := m.fs.Stat(crashed)
		Expect(os.IsNotExist(statErr)).To(BeTrue())
		_, statErr = m.fs.Stat(other)
		Expect(statErr).NotTo(HaveOccurred())
	})

	It("leaves no reservation when the fault strikes before the rename", func() {
		manager := newManager(base, origins.Faults{BeforeRename: func() error { return fmt.Errorf("crash before rename") }})
		_, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError("crash before rename"))
		_, statErr := m.fs.Stat(filepath.Join(base, "origin-state", "ledger.json"))
		Expect(os.IsNotExist(statErr)).To(BeTrue())
		record, err := newManager(base, origins.Faults{}).Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(record.Port).To(Equal(9281))
	})

	It("keeps a post-rename reservation unknown for the process and resolves it via the ledger after restart", func() {
		healthy := newManager(base, origins.Faults{})
		_, err := healthy.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		before := ledgerBytes(m, base)
		faulted := newManager(base, origins.Faults{AfterRename: func() error { return fmt.Errorf("crash before dirsync") }})
		_, err = faulted.Reserve(reservation(id(2+0), id(2+100), id(2+200), digestFor(2)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonUnknownPublication}))
		// The running process makes no further free/reuse decision.
		_, err = faulted.Reserve(reservation(id(3+0), id(3+100), id(3+200), digestFor(3)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonUnknownPublication}))
		Expect(string(ledgerBytes(m, base))).NotTo(Equal(string(before)))
		restarted := newManager(base, origins.Faults{})
		// A different identity never claims the unknown-window port...
		other, err := restarted.Reserve(reservation(id(3+0), id(3+100), id(3+200), digestFor(3)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(other.Port).To(Equal(9283))
		// ...while the same tuple retry resolves via the survived ledger record.
		same, err := restarted.Reserve(reservation(id(2+0), id(2+100), id(2+200), digestFor(2)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(same.Port).To(Equal(9282))
	})

	It("finalizes an interrupted initialization idempotently", func() {
		manager := newManager(base, origins.Faults{BeforeMarkerReady: func() error { return fmt.Errorf("crash before ready") }})
		_, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError("crash before ready"))
		raw, err := m.fs.ReadFile(filepath.Join(base, "app-state.json"))
		Expect(err).NotTo(HaveOccurred())
		var marker testMarkerFile
		Expect(json.Unmarshal(raw, &marker)).To(Succeed())
		Expect(marker.State).To(Equal(origins.MarkerInitializing))
		var ledger testLedgerFile
		Expect(json.Unmarshal(ledgerBytes(m, base), &ledger)).To(Succeed())
		Expect(ledger.LedgerID).To(Equal(marker.LedgerID))
		record, err := newManager(base, origins.Faults{}).Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(record.Port).To(Equal(9281))
		raw, err = m.fs.ReadFile(filepath.Join(base, "app-state.json"))
		Expect(err).NotTo(HaveOccurred())
		Expect(json.Unmarshal(raw, &marker)).To(Succeed())
		Expect(marker.State).To(Equal(origins.MarkerReady))
		Expect(marker.LedgerID).To(Equal(ledger.LedgerID))
	})

	It("restarts initialization with a fresh ledger when nothing was published", func() {
		Expect(m.fs.MkdirAll(filepath.Join(base, "origin-state"), 0o700)).To(Succeed())
		stale := id(998)
		writeScratchMarker(m, base, origins.MarkerInitializing, stale)
		manager := newManager(base, origins.Faults{})
		_, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		var ledger testLedgerFile
		Expect(json.Unmarshal(ledgerBytes(m, base), &ledger)).To(Succeed())
		Expect(ledger.LedgerID).NotTo(Equal(stale))
		raw, err := m.fs.ReadFile(filepath.Join(base, "app-state.json"))
		Expect(err).NotTo(HaveOccurred())
		var marker testMarkerFile
		Expect(json.Unmarshal(raw, &marker)).To(Succeed())
		Expect(marker.State).To(Equal(origins.MarkerReady))
		Expect(marker.LedgerID).To(Equal(ledger.LedgerID))
	})

	It("fails closed on a lost ledger under a ready marker", func() {
		manager := newManager(base, origins.Faults{})
		_, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(m.fs.Remove(filepath.Join(base, "origin-state", "ledger.json"))).To(Succeed())
		_, err = newManager(base, origins.Faults{}).Reserve(reservation(id(2+0), id(2+100), id(2+200), digestFor(2)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonLostLedger}))
	})

	It("fails closed on a foreign ledger without any marker", func() {
		Expect(m.fs.MkdirAll(filepath.Join(base, "origin-state"), 0o700)).To(Succeed())
		ledger := testLedgerFile{LedgerID: id(999), CreatedAt: "2026-10-18T00:00:00Z", Records: []origins.Record{}}
		raw, err := json.Marshal(ledger)
		Expect(err).NotTo(HaveOccurred())
		Expect(m.fs.WriteFile(filepath.Join(base, "origin-state", "ledger.json"), raw, 0o600)).To(Succeed())
		_, err = newManager(base, origins.Faults{}).Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonForeignState}))
	})

	It("fails closed on corrupt bytes, unknown shapes and structural conflicts", func() {
		manager := newManager(base, origins.Faults{})
		first, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		ledgerPath := filepath.Join(base, "origin-state", "ledger.json")
		var ledger testLedgerFile
		Expect(json.Unmarshal(ledgerBytes(m, base), &ledger)).To(Succeed())
		Expect(m.fs.WriteFile(ledgerPath, []byte("{not json"), 0o600)).To(Succeed())
		Expect(newManager(base, origins.Faults{}).BindingMatch([]byte(`{"ledger_id":"` + id(999) + `","path":"` + ledgerPath + `"}`))).To(MatchError(&origins.Error{Reason: origins.ReasonCorruptState}))
		ledger.Records = append(ledger.Records, origins.Record{Port: first.Port, LibraryID: id(2 + 0), VersionID: id(2 + 100), ContentSetID: id(2 + 200), PayloadSHA256: digestFor(2), State: origins.StateActive, CreatedAt: "2026-10-18T00:00:00Z"})
		raw, err := json.Marshal(ledger)
		Expect(err).NotTo(HaveOccurred())
		Expect(m.fs.WriteFile(ledgerPath, raw, 0o600)).To(Succeed())
		_, err = newManager(base, origins.Faults{}).Reserve(reservation(id(3+0), id(3+100), id(3+200), digestFor(3)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonInvalidLedger}))
		// Unknown ledger fields are rejected even with an otherwise valid body.
		unknown, err := json.Marshal(map[string]any{"ledger_id": ledger.LedgerID, "created_at": "2026-10-18T00:00:00Z", "records": []any{}, "extra": 1})
		Expect(err).NotTo(HaveOccurred())
		Expect(m.fs.WriteFile(ledgerPath, unknown, 0o600)).To(Succeed())
		_, err = newManager(base, origins.Faults{}).Reserve(reservation(id(4+0), id(4+100), id(4+200), digestFor(4)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonCorruptState}))
	})

	It("fails closed on null records without reassigning a reserved origin", func() {
		pool := origins.Pool{BasePort: 9281, Count: 8}
		first, err := newManager(base, origins.Faults{}).Reserve(reservation(id(1), id(101), id(201), digestFor(1)), pool, nil)
		Expect(err).NotTo(HaveOccurred())
		var fields map[string]json.RawMessage
		Expect(json.Unmarshal(ledgerBytes(m, base), &fields)).To(Succeed())
		fields["records"] = json.RawMessage("null")
		corrupt, err := json.Marshal(fields)
		Expect(err).NotTo(HaveOccurred())
		Expect(m.fs.WriteFile(filepath.Join(base, "origin-state", "ledger.json"), corrupt, 0o600)).To(Succeed())
		markerPath := filepath.Join(base, "app-state.json")
		markerBefore, err := m.fs.ReadFile(markerPath)
		Expect(err).NotTo(HaveOccurred())

		record, err := newManager(base, origins.Faults{}).Reserve(reservation(id(2), id(102), id(202), digestFor(2)), pool, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonCorruptState}), "invalid records:null must not reassign reserved origin %s to %+v", origins.Origin(first.Port), record)
		Expect(record).To(Equal(origins.Record{}))
		Expect(ledgerBytes(m, base)).To(Equal(corrupt))
		markerAfter, err := m.fs.ReadFile(markerPath)
		Expect(err).NotTo(HaveOccurred())
		Expect(markerAfter).To(Equal(markerBefore))
	})

	It("fails closed on an unknown marker shape", func() {
		Expect(m.fs.MkdirAll(filepath.Join(base, "origin-state"), 0o700)).To(Succeed())
		unknown, err := json.Marshal(map[string]any{"state": origins.MarkerReady, "app_state_id": id(997), "ledger_id": id(998), "created_at": "2026-10-18T00:00:00Z", "extra": true})
		Expect(err).NotTo(HaveOccurred())
		Expect(m.fs.WriteFile(filepath.Join(base, "app-state.json"), unknown, 0o600)).To(Succeed())
		_, err = newManager(base, origins.Faults{}).Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonCorruptState}))
	})

	It("never reuses a tombstoned identity or port", func() {
		manager := newManager(base, origins.Faults{})
		first, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		var ledger testLedgerFile
		Expect(json.Unmarshal(ledgerBytes(m, base), &ledger)).To(Succeed())
		ledger.Records[0].State = origins.StateTombstoned
		raw, err := json.Marshal(ledger)
		Expect(err).NotTo(HaveOccurred())
		Expect(m.fs.WriteFile(filepath.Join(base, "origin-state", "ledger.json"), raw, 0o600)).To(Succeed())
		restarted := newManager(base, origins.Faults{})
		_, err = restarted.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonRetiredIdentity}))
		other, err := restarted.Reserve(reservation(id(2+0), id(2+100), id(2+200), digestFor(2)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(other.Port).To(Equal(first.Port + 1))
	})

	It("validates per-library binding markers against the opened ledger under the shared lock", func() {
		manager := newManager(base, origins.Faults{})
		_, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		var ledger testLedgerFile
		Expect(json.Unmarshal(ledgerBytes(m, base), &ledger)).To(Succeed())
		ledgerPath := filepath.Join(base, "origin-state", "ledger.json")
		good, err := json.Marshal(origins.Identity{LedgerID: ledger.LedgerID, Path: ledgerPath})
		Expect(err).NotTo(HaveOccurred())
		Expect(manager.BindingMatch(good)).To(Succeed())
		wrongID, err := json.Marshal(origins.Identity{LedgerID: id(996), Path: ledgerPath})
		Expect(err).NotTo(HaveOccurred())
		Expect(manager.BindingMatch(wrongID)).To(MatchError(&origins.Error{Reason: origins.ReasonBindingMismatch}))
		wrongPath, err := json.Marshal(origins.Identity{LedgerID: ledger.LedgerID, Path: "/tmp/elsewhere/ledger.json"})
		Expect(err).NotTo(HaveOccurred())
		Expect(manager.BindingMatch(wrongPath)).To(MatchError(&origins.Error{Reason: origins.ReasonBindingMismatch}))
		// A lost ledger reports lost — never a nil dereference.
		Expect(m.fs.Remove(ledgerPath)).To(Succeed())
		Expect(manager.BindingMatch(good)).To(MatchError(&origins.Error{Reason: origins.ReasonLostLedger}))
		// An initializing marker without a published ledger never validates.
		Expect(m.fs.Remove(filepath.Join(base, "app-state.json"))).To(Succeed())
		writeScratchMarker(m, base, origins.MarkerInitializing, ledger.LedgerID)
		Expect(manager.BindingMatch(good)).To(MatchError(&origins.Error{Reason: origins.ReasonCorruptState}))
		// And no initialization was performed by the validation itself.
		_, statErr := m.fs.Stat(ledgerPath)
		Expect(os.IsNotExist(statErr)).To(BeTrue())
	})

	It("fails closed on permissive or substituted state files", func() {
		manager := newManager(base, origins.Faults{})
		_, err := manager.Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).NotTo(HaveOccurred())
		ledger := filepath.Join(base, "origin-state", "ledger.json")
		Expect(m.fs.Chmod(ledger, 0o644)).To(Succeed())
		_, err = newManager(base, origins.Faults{}).Reserve(reservation(id(2+0), id(2+100), id(2+200), digestFor(2)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonPrivatePath}))
		Expect(m.fs.Chmod(ledger, 0o600)).To(Succeed())
		lock := filepath.Join(base, "origin-state", "ledger.lock")
		Expect(m.fs.Remove(lock)).To(Succeed())
		Expect(m.fs.Symlink(ledger, lock)).To(Succeed())
		_, err = newManager(base, origins.Faults{}).Reserve(reservation(id(2+0), id(2+100), id(2+200), digestFor(2)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonPrivatePath}))
	})

	It("fails closed on a group-writable or symlinked ancestor above the managed base", func() {
		support := filepath.Join(base, "home", "Library", "Application Support")
		Expect(m.fs.MkdirAll(support, 0o755)).To(Succeed())
		Expect(m.fs.Chmod(support, 0o0770)).To(Succeed())
		_, err := newManager(filepath.Join(support, "Haeryong"), origins.Faults{}).Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonPrivatePath}))
		Expect(m.fs.Chmod(support, 0o755)).To(Succeed())
		Expect(m.fs.Remove(support)).To(Succeed())
		target := filepath.Join(base, "elsewhere")
		Expect(m.fs.Mkdir(target, 0o755)).To(Succeed())
		Expect(m.fs.Symlink(target, support)).To(Succeed())
		_, err = newManager(filepath.Join(support, "Haeryong"), origins.Faults{}).Reserve(reservation(id(1+0), id(1+100), id(1+200), digestFor(1)), origins.Pool{BasePort: 9281, Count: 8}, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonPrivatePath}))
	})

	It("reserves outside-pool preferred ports, records canonical external origin history and refuses cross-tuple or sticky-port conflicts", func() {
		manager := newManager(base, origins.Faults{})
		pool := origins.Pool{BasePort: 9281, Count: 4}
		firstReq := reservation(id(1), id(101), id(201), digestFor(1))
		firstReq.PreferredPort = 9291
		firstReq.ExternalOrigin = "https://Node.Tailnet.ts.net:9291"
		first, err := manager.Reserve(firstReq, pool, func(port int) bool { return port == 9270 })
		Expect(err).NotTo(HaveOccurred())
		Expect(first.Port).To(Equal(9291))
		Expect(first.ExternalOrigins).To(Equal([]string{"https://node.tailnet.ts.net:9291"}))

		// Repeating the same reservation reuses the record without rewriting the ledger.
		before := ledgerBytes(m, base)
		same, err := manager.Reserve(firstReq, pool, func(port int) bool { return port == 9270 })
		Expect(err).NotTo(HaveOccurred())
		Expect(same).To(Equal(first))
		Expect(ledgerBytes(m, base)).To(Equal(before))

		// A new external alias for the same immutable tuple appends durably without releasing the prior alias.
		secondAliasReq := firstReq
		secondAliasReq.ExternalOrigin = "https://Node.Tailnet.ts.net:443"
		updated, err := manager.Reserve(secondAliasReq, pool, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(updated.Port).To(Equal(9291))
		Expect(updated.ExternalOrigins).To(Equal([]string{"https://node.tailnet.ts.net:9291", "https://node.tailnet.ts.net"}))

		// Sticky port never migrates when a different preferred port is requested for the same tuple.
		wrongPortReq := firstReq
		wrongPortReq.PreferredPort = 9292
		_, err = manager.Reserve(wrongPortReq, pool, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonOriginConflict}))

		// Another tuple cannot claim an already-owned external alias (including default-port equivalent) or port.
		otherAliasConflict := reservation(id(2), id(102), id(202), digestFor(2))
		otherAliasConflict.PreferredPort = 9292
		otherAliasConflict.ExternalOrigin = "https://node.tailnet.ts.net"
		_, err = manager.Reserve(otherAliasConflict, pool, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonOriginConflict}))

		otherPortConflict := reservation(id(2), id(102), id(202), digestFor(2))
		otherPortConflict.PreferredPort = 9291
		otherPortConflict.ExternalOrigin = "https://node.tailnet.ts.net:9292"
		_, err = manager.Reserve(otherPortConflict, pool, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonOriginConflict}))

		// Excluded or legacy preferred ports fail closed with origin_conflict.
		excludedPortReq := reservation(id(2), id(102), id(202), digestFor(2))
		excludedPortReq.PreferredPort = 9270
		_, err = manager.Reserve(excludedPortReq, pool, func(port int) bool { return port == 9270 })
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonOriginConflict}))

		legacyPortReq := reservation(id(2), id(102), id(202), digestFor(2))
		legacyPortReq.PreferredPort = 9272
		_, err = manager.Reserve(legacyPortReq, pool, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonOriginConflict}))
	})

	It("preserves fault semantics when appending an external origin alias and refuses tombstoned or corrupt external_origins", func() {
		healthy := newManager(base, origins.Faults{})
		pool := origins.Pool{BasePort: 9281, Count: 4}
		localRec, err := healthy.Reserve(reservation(id(1), id(101), id(201), digestFor(1)), pool, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(localRec.ExternalOrigins).To(BeEmpty())

		aliasReq := reservation(id(1), id(101), id(201), digestFor(1))
		aliasReq.PreferredPort = localRec.Port
		aliasReq.ExternalOrigin = "https://node.tailnet.ts.net:9291"

		beforeRenameMgr := newManager(base, origins.Faults{BeforeRename: func() error { return fmt.Errorf("crash before alias rename") }})
		_, err = beforeRenameMgr.Reserve(aliasReq, pool, nil)
		Expect(err).To(MatchError("crash before alias rename"))

		afterRenameMgr := newManager(base, origins.Faults{AfterRename: func() error { return fmt.Errorf("crash after alias rename") }})
		_, err = afterRenameMgr.Reserve(aliasReq, pool, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonUnknownPublication}))
		_, err = afterRenameMgr.Reserve(aliasReq, pool, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonUnknownPublication}))

		// Restart resolves the durable alias from the ledger.
		restarted := newManager(base, origins.Faults{})
		recovered, err := restarted.Reserve(aliasReq, pool, nil)
		Expect(err).NotTo(HaveOccurred())
		Expect(recovered.ExternalOrigins).To(Equal([]string{"https://node.tailnet.ts.net:9291"}))

		// Tombstoning the record keeps its external alias permanently unavailable to other tuples.
		ledgerPath := filepath.Join(base, "origin-state", "ledger.json")
		var ledger testLedgerFile
		Expect(json.Unmarshal(ledgerBytes(m, base), &ledger)).To(Succeed())
		ledger.Records[0].State = origins.StateTombstoned
		raw, err := json.Marshal(ledger)
		Expect(err).NotTo(HaveOccurred())
		Expect(m.fs.WriteFile(ledgerPath, raw, 0o600)).To(Succeed())

		other := reservation(id(2), id(102), id(202), digestFor(2))
		other.PreferredPort = 9292
		other.ExternalOrigin = "https://node.tailnet.ts.net:9291"
		_, err = newManager(base, origins.Faults{}).Reserve(other, pool, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonOriginConflict}))

		// Non-canonical external_origins on disk fail closed with invalid_ledger.
		ledger.Records[0].ExternalOrigins = []string{"https://Node.Tailnet.ts.net:443"}
		raw, err = json.Marshal(ledger)
		Expect(err).NotTo(HaveOccurred())
		Expect(m.fs.WriteFile(ledgerPath, raw, 0o600)).To(Succeed())
		_, err = newManager(base, origins.Faults{}).Reserve(reservation(id(3), id(103), id(203), digestFor(3)), pool, nil)
		Expect(err).To(MatchError(&origins.Error{Reason: origins.ReasonInvalidLedger}))
	})
})
