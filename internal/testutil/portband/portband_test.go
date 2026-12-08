package portband

import (
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = It("T-016-02-02 enforces port band offsets in {0, 4000, 8000}, worker bounds <= 4, disjoint bands below 49152, and bindable single/range allocation", Label("unit"), func() {
	// Valid offsets
	for _, tc := range []struct {
		raw  string
		want int
	}{
		{"", 0},
		{"0", 0},
		{"4000", 4000},
		{"8000", 8000},
	} {
		got, err := ParseOffset(tc.raw)
		Expect(err).NotTo(HaveOccurred(), tc.raw)
		Expect(got).To(Equal(tc.want), tc.raw)
	}

	// Invalid offsets rejected explicitly
	for _, bad := range []string{"-4000", "1", "1000", "2000", "12000", "abc", " 4000", "4000 "} {
		_, err := ParseOffset(bad)
		Expect(err).To(HaveOccurred(), "expected offset %q to fail", bad)
	}

	// Worker process validation (1..4) and xdist worker mapping
	for proc := 1; proc <= 4; proc++ {
		got, err := ParseWorkerProc(proc, "", "")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(proc))
	}
	_, err := ParseWorkerProc(5, "", "")
	Expect(err).To(HaveOccurred())
	_, err = ParseWorkerProc(-1, "", "")
	Expect(err).To(HaveOccurred())

	for w := 0; w < 4; w++ {
		got, err := ParseWorkerProc(1, fmt.Sprintf("gw%d", w), "4")
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal(w + 1))
	}
	got, err := ParseWorkerProc(1, "master", "")
	Expect(err).NotTo(HaveOccurred())
	Expect(got).To(Equal(1))

	for _, bad := range []struct{ worker, count string }{
		{"gw4", "5"},
		{"gw0", "5"},
		{"gw0", "0"},
		{"gw", ""},
		{"worker0", ""},
		{"gw-1", ""},
	} {
		_, err := ParseWorkerProc(1, bad.worker, bad.count)
		Expect(err).To(HaveOccurred(), "expected (%q, %q) to fail", bad.worker, bad.count)
	}

	// Disjoint bands across all valid (offset, proc) combinations, strictly below 49152
	seen := map[int]string{}
	for _, off := range []int{0, 4000, 8000} {
		for proc := 1; proc <= 4; proc++ {
			start, end, err := BandFor(proc, off)
			Expect(err).NotTo(HaveOccurred())
			Expect(start).To(Equal(34000 + off + (proc-1)*1000))
			Expect(end).To(Equal(start + 1000))
			Expect(end).To(BeNumerically("<", 49152))
			for p := start; p < end; p++ {
				owner, dup := seen[p]
				Expect(dup).To(BeFalse(), "port %d collided between %s and off=%d/proc=%d", p, owner, off, proc)
				seen[p] = fmt.Sprintf("off=%d/proc=%d", off, proc)
			}
		}
	}

	// BandFor rejects invalid offset or proc
	_, _, err = BandFor(0, 0)
	Expect(err).To(HaveOccurred())
	_, _, err = BandFor(5, 0)
	Expect(err).To(HaveOccurred())
	_, _, err = BandFor(1, 1000)
	Expect(err).To(HaveOccurred())

	// In-memory single-port and contiguous 8-port allocation + skipping occupied ports (zero OS sockets)
	occupied := map[int]bool{}
	origProbe := portProbe
	portProbe = func(p int) bool { return !occupied[p] }
	DeferCleanup(func() { portProbe = origProbe })

	p1, err := Port()
	Expect(err).NotTo(HaveOccurred())
	occupied[p1] = true

	p2, err := Port(p1)
	Expect(err).NotTo(HaveOccurred())
	Expect(p2).NotTo(Equal(p1))
	occupied[p2] = true
	// Also mark a port inside the next contiguous window occupied to verify contiguous-range skipping.
	occupied[p2+3] = true

	base, err := PortRange(8, p1, p2)
	Expect(err).NotTo(HaveOccurred())
	for i := 0; i < 8; i++ {
		Expect(occupied[base+i]).To(BeFalse(), "allocated port %d was occupied", base+i)
	}

	// Range count validation
	_, err = PortRange(0)
	Expect(err).To(HaveOccurred())
	_, err = PortRange(1001)
	Expect(err).To(HaveOccurred())
})
