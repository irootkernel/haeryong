package webassets

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func frontendInputs(root string) ([]string, error) {
	fixed := []string{"index.html", "native.html", "package.json", "package-lock.json", "tsconfig.json", "vite.config.ts", "vite.native.config.ts", "vite.loader.config.ts", "vite.screens.config.ts", "screens-interface-lock.json"}
	var files []string
	for _, name := range fixed {
		files = append(files, filepath.Join(root, "frontend", name))
	}
	err := filepath.WalkDir(filepath.Join(root, "frontend", "src"), func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// Keep Git-ignored .omc agent state out of application provenance.
		if entry.IsDir() && entry.Name() == ".omc" {
			return filepath.SkipDir
		}
		if !entry.IsDir() {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(files)
	return files, nil
}

func inputsDigest(root string) (string, int, error) {
	files, err := frontendInputs(root)
	if err != nil {
		return "", 0, err
	}
	digest := sha256.New()
	count := 0
	for _, path := range files {
		relative, err := filepath.Rel(filepath.Join(root, "frontend"), path)
		if err != nil {
			return "", 0, err
		}
		digest.Write([]byte(filepath.ToSlash(relative)))
		digest.Write([]byte{0})
		body, err := os.ReadFile(path)
		if err != nil {
			return "", 0, err
		}
		digest.Write(body)
		digest.Write([]byte{0})
		count++
	}
	return hex.EncodeToString(digest.Sum(nil)), count, nil
}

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

func checkConsumable(root, inputs string) {
	frontend := filepath.Join(root, "frontend")
	output := os.DirFS(filepath.Join(frontend, "consumable"))
	body, err := fs.ReadFile(output, "manifest.json")
	Expect(err).To(Succeed())
	var manifest struct {
		Kind      string            `json:"kind"`
		Version   string            `json:"version"`
		Build     string            `json:"build_sha256"`
		Interface string            `json:"interface_sha256"`
		Inputs    string            `json:"inputs_digest"`
		Files     map[string]string `json:"files"`
	}
	Expect(json.Unmarshal(body, &manifest)).To(Succeed())
	Expect(manifest.Kind).To(Equal("haeryong-consumable/v1"))
	Expect(manifest.Inputs).To(Equal(inputs))

	body, err = os.ReadFile(filepath.Join(frontend, "screens-interface-lock.json"))
	Expect(err).To(Succeed())
	var lock struct {
		Version    string            `json:"version"`
		Interfaces map[string]string `json:"interfaces"`
	}
	Expect(json.Unmarshal(body, &lock)).To(Succeed())
	Expect(lock.Version).To(Equal(manifest.Version))
	Expect(lock.Interfaces).To(HaveKey(lock.Version))
	versionPattern := regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+$`)
	shaPattern := regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	for version, digest := range lock.Interfaces {
		Expect(versionPattern.MatchString(version)).To(BeTrue())
		Expect(shaPattern.MatchString(digest)).To(BeTrue())
	}
	declaration, err := os.ReadFile(filepath.Join(frontend, "src", "client", "host-contract.d.ts"))
	Expect(err).To(Succeed())
	emitted, err := fs.ReadFile(output, "index.d.ts")
	Expect(err).To(Succeed())
	Expect(emitted).To(Equal(declaration))
	interfaceHash := sha256.Sum256(declaration)
	Expect(lock.Interfaces[lock.Version]).To(Equal("sha256:"+hex.EncodeToString(interfaceHash[:])), "interface changes require a version bump")
	Expect(manifest.Interface).To(Equal(lock.Interfaces[lock.Version]))

	names := []string{"index.d.ts", "index.mjs", "screens.css", "screens.json"}
	entries, err := fs.ReadDir(output, ".")
	Expect(err).To(Succeed())
	var inventory []string
	for _, entry := range entries {
		Expect(entry.Type().IsRegular()).To(BeTrue(), entry.Name())
		inventory = append(inventory, entry.Name())
	}
	Expect(inventory).To(Equal([]string{"index.d.ts", "index.mjs", "manifest.json", "screens.css", "screens.json"}))
	Expect(manifest.Files).To(HaveLen(len(names)))
	buildHash := sha256.New()
	for _, name := range names {
		file, err := fs.ReadFile(output, name)
		Expect(err).To(Succeed())
		sum := sha256.Sum256(file)
		digest := hex.EncodeToString(sum[:])
		Expect(manifest.Files[name]).To(Equal(digest), name)
		buildHash.Write([]byte(name + "\x00" + digest + "\n"))
		if name == "index.mjs" {
			for _, marker := range append(append([]string(nil), bundleForbidden...), "NativeHaeryongClient") {
				Expect(string(file)).NotTo(ContainSubstring(marker))
			}
			imports := regexp.MustCompile(`(^|[;{}\n])\s*import(\s|['"{*])|\bimport\s*\(|\bexport\s*(\{[^}]*\}|\*[^;\n]*)\s*from\s*['"]`)
			Expect(imports.Match(file)).To(BeFalse(), "consumable ESM imports external code")
			// Vite emits the entry's public names in a trailing ESM export list.
			exportList := regexp.MustCompile(`(?m)^export\s*\{([^{}]*)\}\s*;?\s*\z`).FindStringSubmatch(string(file))
			Expect(exportList).To(HaveLen(2), "consumable ESM has no export list")
			exported := map[string]bool{}
			for _, binding := range strings.Split(exportList[1], ",") {
				fields := strings.Fields(binding)
				if len(fields) > 0 {
					exported[fields[len(fields)-1]] = true
				}
			}
			Expect(exported).To(HaveKey("mountHaeryongScreens"))
			Expect(exported).To(HaveKey("mountHaeryongViewer"))
		}
	}
	Expect(manifest.Build).To(Equal("sha256:" + hex.EncodeToString(buildHash.Sum(nil))))
}

var _ = It("TestCommittedWebAssetsMatchManifestAndFrontendInputs", Label("unit"), func() {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	Expect(err).To(BeNil())
	dist := Dist()
	body, err := fs.ReadFile(dist, "assets.manifest.json")
	Expect(err).To(BeNil())
	var manifest manifestShape
	Expect(json.Unmarshal(body, &manifest)).To(BeNil())
	Expect(manifest.Kind).To(Equal("haeryong-webassets/v1"))

	// Every committed file matches its recorded digest, and no file is missing.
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

	// Node-free drift gate: the committed dist was built from these sources.
	digest, count, err := inputsDigest(root)
	Expect(err).To(BeNil())
	Expect(count).To(Equal(manifest.InputFiles))
	Expect(digest).To(Equal(manifest.InputsDigest), "frontend sources drifted from the committed dist; run frontend/check_build.py --regenerate")
	checkConsumable(root, digest)
})
