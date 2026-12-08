package webassets

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

type manifestShape struct {
	Kind         string            `json:"kind"`
	InputsDigest string            `json:"inputs_digest"`
	InputFiles   int               `json:"input_files"`
	Files        map[string]string `json:"files"`
}

var bundleForbidden = []string{
	"wails", "window.runtime", "@wailsapp", "NATIVE_TRANSPORT_NOT_IMPLEMENTED",
	"HAEYONG_NATIVE_TRANSPORT_BOUND", "haeryongNativeCall", "cockpit_screens_host", "HAERYONG_COCKPIT_SCREENS_FIXTURE",
}

// Note: repository disk-file drift verification (frontend/ sources -> dist/ and
// frontend/consumable/ manifest/lock/interface parity) lives in
// tests/contracts/test_repo_drift_contracts.py so Go unit tests remain 100%
// in-memory over the //go:embed filesystem.
var _ = It("TestCommittedWebAssetsMatchEmbeddedManifestAndExcludeNativeMarkers", Label("unit"), func() {
	dist := Dist()
	body, err := fs.ReadFile(dist, "assets.manifest.json")
	Expect(err).To(BeNil())
	var manifest manifestShape
	Expect(json.Unmarshal(body, &manifest)).To(BeNil())
	Expect(manifest.Kind).To(Equal("haeryong-webassets/v1"))
	Expect(manifest.InputFiles).To(BeNumerically(">", 0))
	Expect(manifest.InputsDigest).To(HaveLen(64))

	// Every embedded file matches its recorded digest, and no file is missing.
	recorded := map[string]bool{}
	for name := range manifest.Files {
		recorded[name] = true
	}
	visited := map[string]bool{}
	err = fs.WalkDir(dist, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if path == "assets.manifest.json" {
			return nil
		}
		data, err := fs.ReadFile(dist, path)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		Expect(manifest.Files[path]).To(Equal(hex.EncodeToString(sum[:])), "dist file not recorded or drifted: "+path)
		visited[path] = true
		return nil
	})
	Expect(err).To(BeNil())
	for name := range recorded {
		Expect(visited[name]).To(BeTrue(), "manifest records a missing dist file: "+name)
	}

	// The shell document mounts the app and keeps the server-injected defaults
	// placeholder; compiled assets exist and carry no native-bridge markers.
	index, err := Index()
	Expect(err).To(BeNil())
	text := string(index)
	Expect(strings.Contains(text, `id="root"`)).To(BeTrue())
	Expect(strings.Contains(text, `name="haeryong-session-defaults"`)).To(BeTrue())
	for name := range manifest.Files {
		if strings.HasPrefix(name, "assets/") {
			asset, err := fs.ReadFile(dist, name)
			Expect(err).To(BeNil())
			for _, marker := range bundleForbidden {
				Expect(strings.Contains(string(asset), marker)).To(BeFalse(), "browser asset contains native marker "+marker)
			}
		}
	}
})
