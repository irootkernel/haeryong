package retention

import (
	"strconv"
	"sync"
	"time"

	"haeryong.local/haeryong/internal/domain"
)

const (
	DefaultForwardJumpTolerance        = 15 * time.Minute
	DefaultRestartForwardJumpThreshold = 24 * time.Hour
	DefaultPollInterval                = 1 * time.Second
	DefaultNoProgressCooldown          = 30 * time.Second
)

// RealClock separates pure wall-clock UTC readings (monotonic reading stripped
// via .UTC().Round(0)) from monotonic process elapsed duration.
type RealClock struct {
	anchor time.Time
}

func NewRealClock() *RealClock {
	return &RealClock{anchor: time.Now()}
}

func (c *RealClock) WallNow() time.Time {
	return time.Now().UTC().Round(0)
}

func (c *RealClock) MonoNow() time.Duration {
	if c == nil || c.anchor.IsZero() {
		return 0
	}
	return time.Since(c.anchor)
}

// FakeClock is a deterministic thread-safe test clock supporting synchronized
// advancement and isolated wall-clock jumps (forward or backward).
type FakeClock struct {
	mu   sync.Mutex
	wall time.Time
	mono time.Duration
}

func NewFakeClock(start time.Time) *FakeClock {
	return &FakeClock{wall: start.UTC().Round(0)}
}

func (c *FakeClock) WallNow() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.wall.UTC().Round(0)
}

func (c *FakeClock) MonoNow() time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mono
}

func (c *FakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wall = c.wall.Add(d).UTC().Round(0)
	c.mono += d
}

func (c *FakeClock) JumpWall(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wall = c.wall.Add(d).UTC().Round(0)
}

func (c *FakeClock) SetWall(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.wall = t.UTC().Round(0)
}

func ParseDuration(raw string) (time.Duration, bool) {
	if raw == "" || raw == "indefinite" || len(raw) < 2 {
		return 0, false
	}
	n, err := strconv.ParseInt(raw[:len(raw)-1], 10, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	var unit time.Duration
	switch raw[len(raw)-1] {
	case 's':
		unit = time.Second
	case 'm':
		unit = time.Minute
	case 'h':
		unit = time.Hour
	case 'd':
		unit = 24 * time.Hour
	case 'w':
		unit = 7 * 24 * time.Hour
	default:
		return 0, false
	}
	if n > int64((1<<63-1)/unit) {
		return 0, false
	}
	return time.Duration(n) * unit, true
}

func hasAnyFiniteCategory(p domain.RetentionPolicy) bool {
	for _, raw := range []string{p.Trash, p.Backups, p.CompletedJobDetail, p.DiagnosticData} {
		if _, ok := ParseDuration(raw); ok {
			return true
		}
	}
	return false
}
