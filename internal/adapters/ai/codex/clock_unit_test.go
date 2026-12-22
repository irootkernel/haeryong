package codex

import (
	"context"
	"io"
	"sync"
	"syscall"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/fakeexec"
)

type fakeCodexClock struct {
	mu      sync.Mutex
	now     time.Time
	sleeps  []time.Duration
	afters  []time.Duration
	fireAll bool
}

func (c *fakeCodexClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeCodexClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	c.afters = append(c.afters, d)
	fire := c.fireAll
	now := c.now.Add(d)
	c.mu.Unlock()
	ch := make(chan time.Time, 1)
	if fire {
		ch <- now
	}
	return ch
}

func (c *fakeCodexClock) Sleep(d time.Duration) {
	c.mu.Lock()
	c.sleeps = append(c.sleeps, d)
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

var _ = Describe("codex transport Clock seam", Label("unit"), func() {
	It("advances termGrace, groupWait, procWait, and readWait deterministically under FakeClock", func() {
		clk := &fakeCodexClock{now: time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC), fireAll: true}
		pr, pw := io.Pipe()
		fp := fakeexec.NewFakeProcess(context.Background(), 4242, func(_ context.Context, _ io.Reader, _, _ io.Writer) error {
			return nil
		})
		t := &transport{
			proc:           &fakeCodexProcess{inner: fp},
			in:             pw,
			out:            pr,
			done:           make(chan struct{}),
			signal:         func(int, syscall.Signal) error { return nil },
			groupStopped:   func(int) (bool, error) { return false, nil },
			clock:          clk,
			closeTermGrace: 200 * time.Millisecond,
			closeGroupWait: 60 * time.Millisecond,
			closeProcWait:  3 * time.Second,
			closeReadWait:  1 * time.Second,
			closePollTick:  20 * time.Millisecond,
		}
		err := t.close()
		Expect(err).To(MatchError(errCleanup))
		Expect(t.cleanupReason).To(Equal("reader_wait_unknown"))
		Expect(clk.afters).To(ContainElement(200 * time.Millisecond))
		Expect(clk.afters).To(ContainElement(3 * time.Second))
		Expect(clk.afters).To(ContainElement(1 * time.Second))
		// groupWait=60ms with pollTick=20ms performs 4 sleeps (20, 40, 60, 80 -> After(deadline)).
		Expect(clk.sleeps).To(HaveLen(4))
		Expect(clk.sleeps[0]).To(Equal(20 * time.Millisecond))
		close(t.done)
		Expect(fp.Wait()).To(Succeed())
	})

	It("enforces Driver.CancelGrace using Driver.Clock across default and custom boundaries", func() {
		// Custom CancelGrace fires -> returns ok=false without completing.
		graceCh := make(chan time.Time, 1)
		seenGrace := make(chan time.Duration, 1)
		clk := &callbackCodexClock{
			after: func(d time.Duration) <-chan time.Time {
				seenGrace <- d
				return graceCh
			},
		}
		drv := &Driver{Clock: clk, CancelGrace: 3 * time.Second}
		t := &transport{done: make(chan struct{}), turns: make(chan completed, 2)}
		interrupt := make(chan struct{})
		close(interrupt)

		type result struct {
			turn turn
			ok   bool
		}
		resCh := make(chan result, 1)
		go func() {
			got, ok := drv.awaitTurnTerminal(context.Background(), t, "thr-1", "turn-1", turn{ID: "turn-1", Status: "inProgress"}, interrupt)
			resCh <- result{got, ok}
		}()

		Eventually(seenGrace).Should(Receive(Equal(3 * time.Second)))
		graceCh <- time.Now()
		var timedOut result
		Eventually(resCh).Should(Receive(&timedOut))
		Expect(timedOut.ok).To(BeFalse())
		Expect(timedOut.turn.Status).To(Equal("inProgress"))

		// Default CancelGrace (0 -> 5s); terminal event before grace resolves ok=true.
		defaultGraceCh := make(chan time.Time)
		defaultSeen := make(chan time.Duration, 1)
		drvDefault := &Driver{Clock: &callbackCodexClock{
			after: func(d time.Duration) <-chan time.Time {
				defaultSeen <- d
				return defaultGraceCh
			},
		}}
		interrupt2 := make(chan struct{})
		close(interrupt2)
		resCh2 := make(chan result, 1)
		go func() {
			got, ok := drvDefault.awaitTurnTerminal(context.Background(), t, "thr-1", "turn-2", turn{ID: "turn-2", Status: "inProgress"}, interrupt2)
			resCh2 <- result{got, ok}
		}()
		Eventually(defaultSeen).Should(Receive(Equal(5 * time.Second)))
		t.turns <- completed{ThreadID: "thr-1", Turn: turn{ID: "turn-2", Status: "interrupted"}}
		var completedRes result
		Eventually(resCh2).Should(Receive(&completedRes))
		Expect(completedRes.ok).To(BeTrue())
		Expect(completedRes.turn.Status).To(Equal("interrupted"))
	})
})

type callbackCodexClock struct {
	after func(time.Duration) <-chan time.Time
}

func (c *callbackCodexClock) Now() time.Time                         { return time.Date(2026, 12, 22, 0, 0, 0, 0, time.UTC) }
func (c *callbackCodexClock) Sleep(time.Duration)                    {}
func (c *callbackCodexClock) After(d time.Duration) <-chan time.Time { return c.after(d) }
