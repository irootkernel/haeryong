package search

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type memTextSpool struct {
	buf []byte
}

func (s *memTextSpool) Write(p []byte) (int, error) {
	s.buf = append(s.buf, p...)
	return len(p), nil
}

func (s *memTextSpool) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, errors.New("negative offset")
	}
	if off >= int64(len(s.buf)) {
		return 0, io.EOF
	}
	n := copy(p, s.buf[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

var _ = Describe("InspectPageWithSpool seam", Label("unit"), func() {
	It("streams large multi-window HTML through an in-memory spool and always cleans up", func() {
		para := strings.Repeat("alpha beta gamma delta epsilon zeta eta theta iota kappa. ", 800)
		htmlDoc := "<!doctype html><html><head><title>Large Spool</title></head><body>" +
			"<section id=\"part-one\"><h2>One</h2><p>" + para + "</p></section>" +
			"<section id=\"part-two\"><h2>Two</h2><p>" + para + "</p></section>" +
			"</body></html>"

		var spool *memTextSpool
		cleaned := 0
		factory := func() (TextSpool, func() error, error) {
			spool = &memTextSpool{}
			return spool, func() error { cleaned++; return nil }, nil
		}

		bodyChunks := 0
		displayChunks := 0
		anchors := map[string]bool{}
		ext, err := InspectPageWithSpool(context.Background(), bytes.NewBufferString(htmlDoc), factory, func(anchor string, ord int) error {
			if anchor != "" {
				anchors[anchor] = true
			}
			if ord%2 == 0 {
				bodyChunks++
			} else {
				displayChunks++
			}
			return nil
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(ext.Complete).To(BeTrue())
		Expect(ext.Title).To(Equal("Large Spool"))
		Expect(ext.AnchorState("part-one")).To(Equal("present"))
		Expect(ext.AnchorState("part-two")).To(Equal("present"))
		Expect(len(spool.buf)).To(BeNumerically(">", 16*1024))
		Expect(bodyChunks).To(BeNumerically(">", 4))
		Expect(displayChunks).To(BeNumerically(">", 2))
		Expect(anchors).To(HaveKey("part-one"))
		Expect(anchors).To(HaveKey("part-two"))
		Expect(cleaned).To(Equal(1))

		// Cleanup runs even when emit fails mid-stream.
		cleaned = 0
		_, err = InspectPageWithSpool(context.Background(), bytes.NewBufferString(htmlDoc), factory, func(string, int) error {
			return errors.New("emit aborted")
		})
		Expect(err).To(MatchError("emit aborted"))
		Expect(cleaned).To(Equal(1))
	})
})
