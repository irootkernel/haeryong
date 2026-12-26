package webassets

import (
	"io/fs"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

var bundleForbidden = []string{
	"wails", "window.runtime", "@wailsapp", "NATIVE_TRANSPORT_NOT_IMPLEMENTED",
	"HAEYONG_NATIVE_TRANSPORT_BOUND", "haeryongNativeCall", "cockpit_screens_host", "HAERYONG_COCKPIT_SCREENS_FIXTURE",
	"haeryong-session-defaults", "mountHaeryongScreens",
}

// Note: repository disk-file drift verification (frontend/ sources -> dist/ and
// frontend/consumable/ manifest/lock/interface parity) lives in
// tests/contracts/test_repo_drift_contracts.py so Go unit tests remain 100%
// in-memory over the //go:embed filesystem.
var _ = It("TestHeadlessBinaryEmbedsOnlyRendererLoaderAndNoShellAssets", Label("unit"), func() {
	loader, err := RendererLoader()
	Expect(err).To(BeNil())
	Expect(len(loader)).To(BeNumerically(">", 0))
	text := string(loader)
	Expect(strings.Contains(text, "haeryong.viewer.session.v1:")).To(BeTrue())
	for _, marker := range bundleForbidden {
		Expect(strings.Contains(text, marker)).To(BeFalse(), "renderer loader contains forbidden marker "+marker)
	}

	// Only dist/renderer/loader.js may be embedded in the headless binary.
	files := []string{}
	err = fs.WalkDir(embedded, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		files = append(files, path)
		return nil
	})
	Expect(err).To(BeNil())
	Expect(files).To(Equal([]string{"dist/renderer/loader.js"}))

	_, err = embedded.ReadFile("dist/index.html")
	Expect(err).To(HaveOccurred())
})
