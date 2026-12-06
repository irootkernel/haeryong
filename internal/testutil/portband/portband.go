package portband

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/onsi/ginkgo/v2"
)

const (
	OffsetEnvVar   = "HAERYONG_TEST_PORT_BAND_OFFSET"
	GoBasePort     = 34000
	BandStride     = 1000
	MaxWorkers     = 4
	EphemeralFloor = 49152
)

// Fataler is satisfied by both *testing.T and ginkgo.GinkgoTInterface.
type Fataler interface {
	Helper()
	Fatalf(format string, args ...any)
}

type bandKey struct {
	proc   int
	offset int
}

var (
	mu      sync.Mutex
	cursors = map[bandKey]int{}
)

// ParseOffset validates HAERYONG_TEST_PORT_BAND_OFFSET against the closed set {0, 4000, 8000}.
// An empty value defaults to 0.
func ParseOffset(raw string) (int, error) {
	if raw == "" {
		return 0, nil
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < '0' || raw[i] > '9' {
			return 0, fmt.Errorf("invalid %s=%q: must be one of 0, 4000, 8000", OffsetEnvVar, raw)
		}
	}
	v, err := strconv.Atoi(raw)
	if err != nil {
		return 0, fmt.Errorf("invalid %s=%q: %w", OffsetEnvVar, raw, err)
	}
	switch v {
	case 0, 4000, 8000:
		return v, nil
	default:
		return 0, fmt.Errorf("invalid %s=%d: must be one of 0, 4000, 8000", OffsetEnvVar, v)
	}
}

// OffsetFromEnv parses and validates HAERYONG_TEST_PORT_BAND_OFFSET from the environment.
func OffsetFromEnv() (int, error) {
	return ParseOffset(os.Getenv(OffsetEnvVar))
}

// ParseWorkerProc determines the 1-based worker process index (1..MaxWorkers)
// from a Ginkgo parallel process index and optional pytest-xdist worker env vars.
func ParseWorkerProc(ginkgoProc int, xdistWorker, xdistCount string) (int, error) {
	if xdistCount != "" {
		n, err := strconv.Atoi(xdistCount)
		if err != nil || n < 1 || n > MaxWorkers {
			return 0, fmt.Errorf("invalid PYTEST_XDIST_WORKER_COUNT=%q: must be in 1..%d", xdistCount, MaxWorkers)
		}
	}
	if ginkgoProc > 1 {
		if ginkgoProc > MaxWorkers {
			return 0, fmt.Errorf("GinkgoParallelProcess=%d exceeds max workers %d", ginkgoProc, MaxWorkers)
		}
		return ginkgoProc, nil
	}
	if xdistWorker != "" && xdistWorker != "master" {
		if !strings.HasPrefix(xdistWorker, "gw") || len(xdistWorker) == 2 {
			return 0, fmt.Errorf("invalid PYTEST_XDIST_WORKER=%q", xdistWorker)
		}
		numStr := xdistWorker[2:]
		for i := 0; i < len(numStr); i++ {
			if numStr[i] < '0' || numStr[i] > '9' {
				return 0, fmt.Errorf("invalid PYTEST_XDIST_WORKER=%q", xdistWorker)
			}
		}
		w, err := strconv.Atoi(numStr)
		if err != nil || w < 0 || w >= MaxWorkers {
			return 0, fmt.Errorf("PYTEST_XDIST_WORKER=%q exceeds max workers %d", xdistWorker, MaxWorkers)
		}
		return w + 1, nil
	}
	if ginkgoProc < 0 {
		return 0, fmt.Errorf("invalid GinkgoParallelProcess=%d", ginkgoProc)
	}
	return 1, nil
}

// CurrentProcess returns the validated 1-based worker process index in 1..MaxWorkers.
func CurrentProcess() (int, error) {
	return ParseWorkerProc(
		ginkgo.GinkgoParallelProcess(),
		os.Getenv("PYTEST_XDIST_WORKER"),
		os.Getenv("PYTEST_XDIST_WORKER_COUNT"),
	)
}

// BandFor returns the inclusive-start, exclusive-end port band [start, end)
// for a 1-based worker proc in 1..MaxWorkers and validated offset in {0, 4000, 8000}.
func BandFor(proc, offset int) (int, int, error) {
	switch offset {
	case 0, 4000, 8000:
	default:
		return 0, 0, fmt.Errorf("invalid port band offset %d: must be one of 0, 4000, 8000", offset)
	}
	if proc < 1 || proc > MaxWorkers {
		return 0, 0, fmt.Errorf("worker process %d out of range 1..%d", proc, MaxWorkers)
	}
	start := GoBasePort + offset + (proc-1)*BandStride
	end := start + BandStride
	if end > EphemeralFloor {
		return 0, 0, fmt.Errorf("port band [%d, %d) reaches ephemeral floor %d", start, end, EphemeralFloor)
	}
	return start, end, nil
}

func probeContiguous(base, count int, excluded map[int]struct{}) bool {
	listeners := make([]net.Listener, 0, count)
	defer func() {
		for _, ln := range listeners {
			_ = ln.Close()
		}
	}()
	for i := 0; i < count; i++ {
		p := base + i
		if _, skip := excluded[p]; skip {
			return false
		}
		ln, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", p))
		if err != nil {
			return false
		}
		listeners = append(listeners, ln)
	}
	return true
}

// AllocRangeFor allocates a contiguous bindable slice of count ports in the
// worker band for (proc, offset), returning the base port.
func AllocRangeFor(proc, offset, count int, excluded ...int) (int, error) {
	if count < 1 || count > BandStride {
		return 0, fmt.Errorf("invalid port range count %d: must be in 1..%d", count, BandStride)
	}
	start, end, err := BandFor(proc, offset)
	if err != nil {
		return 0, err
	}
	excl := make(map[int]struct{}, len(excluded))
	for _, p := range excluded {
		excl[p] = struct{}{}
	}
	maxSlot := BandStride - count + 1
	key := bandKey{proc: proc, offset: offset}

	mu.Lock()
	defer mu.Unlock()
	cursor := cursors[key] % maxSlot
	for attempt := 0; attempt < maxSlot; attempt++ {
		slot := (cursor + attempt) % maxSlot
		candidate := start + slot
		if probeContiguous(candidate, count, excl) {
			cursors[key] = (slot + count) % BandStride
			return candidate, nil
		}
	}
	return 0, fmt.Errorf("no bindable contiguous %d-port slice available in worker band [%d, %d)", count, start, end)
}

// Port allocates one bindable port from the current worker's disjoint band.
func Port(excluded ...int) (int, error) {
	return PortRange(1, excluded...)
}

// PortRange allocates a contiguous slice of count bindable ports from the
// current worker's disjoint band, returning the base port.
func PortRange(count int, excluded ...int) (int, error) {
	proc, err := CurrentProcess()
	if err != nil {
		return 0, err
	}
	offset, err := OffsetFromEnv()
	if err != nil {
		return 0, err
	}
	return AllocRangeFor(proc, offset, count, excluded...)
}

// MustPort allocates one bindable port from the current worker's band or fails t.
func MustPort(t Fataler, excluded ...int) int {
	t.Helper()
	p, err := Port(excluded...)
	if err != nil {
		t.Fatalf("portband.MustPort: %v", err)
	}
	return p
}

// MustPortRange allocates count contiguous bindable ports from the current worker's band or fails t.
func MustPortRange(t Fataler, count int, excluded ...int) int {
	t.Helper()
	p, err := PortRange(count, excluded...)
	if err != nil {
		t.Fatalf("portband.MustPortRange(%d): %v", count, err)
	}
	return p
}
