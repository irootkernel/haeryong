package staging

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var _ = Describe("staging real TempDir directory archival round-trip", Label("integration"), func() {
	It("archives a real temporary directory tree with exact entry names and contents", func() {
		root := GinkgoT().TempDir()
		Expect(os.WriteFile(filepath.Join(root, "index.html"), []byte("<h1>Hello</h1>"), 0o600)).To(Succeed())
		Expect(os.MkdirAll(filepath.Join(root, "assets"), 0o700)).To(Succeed())
		Expect(os.WriteFile(filepath.Join(root, "assets", "app.js"), []byte("console.log(1)"), 0o600)).To(Succeed())

		var buf bytes.Buffer
		err := ArchiveDirectory(context.Background(), root, &buf, func() error { return nil })
		Expect(err).NotTo(HaveOccurred())

		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		Expect(err).NotTo(HaveOccurred())
		got := map[string]string{}
		for _, f := range zr.File {
			if f.FileInfo().IsDir() {
				continue
			}
			rc, openErr := f.Open()
			Expect(openErr).NotTo(HaveOccurred())
			raw, readErr := io.ReadAll(rc)
			Expect(rc.Close()).To(Succeed())
			Expect(readErr).NotTo(HaveOccurred())
			got[f.Name] = string(raw)
		}
		Expect(got).To(Equal(map[string]string{
			"index.html":    "<h1>Hello</h1>",
			"assets/app.js": "console.log(1)",
		}))
	})
})
