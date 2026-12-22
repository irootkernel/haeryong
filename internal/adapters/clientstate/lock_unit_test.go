package clientstate

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("clientstate lockWithRetry seam", Label("unit"), func() {
	It("retries contended locks using the injected interval and timer factory", func() {
		var attempts atomic.Int32
		var observed []time.Duration
		after := func(d time.Duration) <-chan time.Time {
			observed = append(observed, d)
			ch := make(chan time.Time, 1)
			ch <- time.Time{}
			return ch
		}

		released := false
		unlock, err := lockWithRetry(context.Background(), func() (func() error, bool, error) {
			if attempts.Add(1) < 3 {
				return nil, true, nil
			}
			return func() error { released = true; return nil }, false, nil
		}, 0, after)
		Expect(err).NotTo(HaveOccurred())
		Expect(attempts.Load()).To(Equal(int32(3)))
		Expect(observed).To(Equal([]time.Duration{50 * time.Millisecond, 50 * time.Millisecond}))
		Expect(unlock()).To(Succeed())
		Expect(released).To(BeTrue())
	})

	It("stops retrying on ctx cancellation and surfaces hard errors immediately", func() {
		ctx, cancel := context.WithCancel(context.Background())
		after := func(time.Duration) <-chan time.Time {
			cancel()
			return make(chan time.Time)
		}
		_, err := lockWithRetry(ctx, func() (func() error, bool, error) {
			return nil, true, nil
		}, 9*time.Millisecond, after)
		Expect(errors.Is(err, context.Canceled)).To(BeTrue())

		boom := errors.New("lock fd invalid")
		_, err = lockWithRetry(context.Background(), func() (func() error, bool, error) {
			return nil, false, boom
		}, 9*time.Millisecond, after)
		Expect(err).To(MatchError(boom))
	})
})
