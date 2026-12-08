package foundation

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"

	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

type memExportFS struct{ fs *memfs.MemFS }

func (m memExportFS) Open(name string) (ExportFSFile, error) { return m.fs.Open(name) }
func (m memExportFS) Lstat(name string) (fs.FileInfo, error) { return m.fs.Lstat(name) }
func (m memExportFS) ReadDir(name string) ([]fs.DirEntry, error) {
	return m.fs.ReadDir(name)
}
func (m memExportFS) Readlink(name string) (string, error) { return m.fs.Readlink(name) }

type memRestoreFS struct{ fs *memfs.MemFS }

func (m memRestoreFS) ReadFile(name string) ([]byte, error) { return m.fs.ReadFile(name) }
func (m memRestoreFS) WriteFile(name string, data []byte, perm fs.FileMode) error {
	return m.fs.WriteFile(name, data, perm)
}
func (m memRestoreFS) Lstat(name string) (fs.FileInfo, error)       { return m.fs.Lstat(name) }
func (m memRestoreFS) MkdirAll(name string, perm fs.FileMode) error { return m.fs.MkdirAll(name, perm) }

func testSHA256(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func testSHA256Bytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func testUUID(n int) string {
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", n)
}

func testStrPtr(s string) *string { return &s }

type memExportVersionSpec struct {
	DocumentID   string
	VersionID    string
	Files        map[string]string
	Symlinks     map[string]string
	EmptyDirs    []string
	Manifest     string
	Supplied     string
	Records      []any
	Dependencies []any
	Objects      map[string][]byte
	Plain        bool // metadata_root=null
}

type memExportLayout struct {
	LibraryID   string
	Format      string // "directory" or "zip"
	Separate    bool   // separate metadata dir
	Versions    []memExportVersionSpec
	ForceVRoots bool // force "versions/<id>" even for 1 version
}

// buildMemExport writes a complete format-1 export into fsys at dest (and
// metaDest when Separate is true) using canonical inventories and SHA-256 sums.
func buildMemExport(fsys *memfs.MemFS, dest, metaDest string, spec memExportLayout) {
	if spec.LibraryID == "" {
		spec.LibraryID = testUUID(100)
	}
	if spec.Format == "" {
		spec.Format = "directory"
	}
	multi := len(spec.Versions) > 1 || spec.ForceVRoots

	// Collect files for payload and (optionally separate) metadata.
	type zipItem struct {
		name string
		mode fs.FileMode
		data []byte
	}
	payloadItems := map[string]zipItem{}
	metaItems := map[string]zipItem{}
	putPayload := func(rel string, mode fs.FileMode, data []byte) {
		payloadItems[rel] = zipItem{name: rel, mode: mode, data: data}
	}
	putMeta := func(rel string, data []byte) {
		if spec.Separate {
			metaItems[rel] = zipItem{name: rel, mode: 0600, data: data}
		} else {
			payloadItems[rel] = zipItem{name: rel, mode: 0600, data: data}
		}
	}

	var indexVersions []domain.CopyVersion
	for _, v := range spec.Versions {
		payloadRoot := "payload"
		if spec.Separate || v.Plain {
			payloadRoot = "."
		}
		if multi {
			payloadRoot = "versions/" + v.VersionID
		}
		metaPrefix := "metadata/versions/" + v.VersionID
		if spec.Separate || v.Plain {
			metaPrefix = "versions/" + v.VersionID
		}
		inventoryPath := metaPrefix + "/inventory.jsonl"
		var metaRootPtr *string
		if !v.Plain {
			mr := metaPrefix
			metaRootPtr = &mr
		}

		// Build canonical entries map (dirs + files + symlinks).
		entries := map[string]domain.Entry{}
		ensureParentDirs := func(p string) {
			parts := strings.Split(p, "/")
			for i := 1; i < len(parts); i++ {
				dir := strings.Join(parts[:i], "/")
				if _, ok := entries[dir]; !ok {
					entries[dir] = domain.Entry{Path: dir, Kind: "directory"}
				}
			}
		}
		for _, d := range v.EmptyDirs {
			ensureParentDirs(d)
			entries[d] = domain.Entry{Path: d, Kind: "directory"}
		}
		for name, content := range v.Files {
			ensureParentDirs(name)
			entries[name] = domain.Entry{
				Path: name,
				Kind: "file",
				Size: int64(len(content)),
				Hash: testSHA256(content),
			}
		}
		for name, target := range v.Symlinks {
			ensureParentDirs(name)
			entries[name] = domain.Entry{
				Path:     name,
				Kind:     "symlink",
				LinkText: target,
			}
		}

		names := make([]string, 0, len(entries))
		for k := range entries {
			names = append(names, k)
		}
		sort.Strings(names)

		var invBuf bytes.Buffer
		if payloadRoot != "." {
			putPayload(payloadRoot, fs.ModeDir|0700, nil)
		}
		for _, name := range names {
			ent := entries[name]
			line, err := domain.InventoryLine(ent)
			Expect(err).NotTo(HaveOccurred())
			invBuf.Write(line)

			full := name
			if payloadRoot != "." {
				full = payloadRoot + "/" + name
			}
			switch ent.Kind {
			case "directory":
				putPayload(full, fs.ModeDir|0700, nil)
			case "file":
				putPayload(full, 0600, []byte(v.Files[name]))
			case "symlink":
				putPayload(full, fs.ModeSymlink|0777, []byte(v.Symlinks[name]))
			}
		}
		invBytes := invBuf.Bytes()
		putMeta(inventoryPath, invBytes)

		manifestStr := v.Manifest
		if manifestStr == "" {
			manifestStr = fmt.Sprintf(`{"schema_version":"1.0","version_id":%q,"document_id":%q}`, v.VersionID, v.DocumentID)
		}
		manifestBytes := []byte(manifestStr)
		manifestSHA := testSHA256Bytes(manifestBytes)

		cv := domain.CopyVersion{
			DocumentID:    v.DocumentID,
			VersionID:     v.VersionID,
			PayloadSHA:    testSHA256Bytes(invBytes),
			ManifestSHA:   manifestSHA,
			PayloadRoot:   payloadRoot,
			InventoryPath: inventoryPath,
			MetadataRoot:  metaRootPtr,
		}

		if metaRootPtr != nil {
			putMeta(*metaRootPtr+"/manifest.json", manifestBytes)
			if v.Supplied != "" {
				sb := []byte(v.Supplied)
				putMeta(*metaRootPtr+"/supplied.json", sb)
				cv.MetadataSHA = testSHA256Bytes(sb)
			}
			var recBuf bytes.Buffer
			for _, row := range v.Records {
				b, err := json.Marshal(row)
				Expect(err).NotTo(HaveOccurred())
				recBuf.Write(b)
				recBuf.WriteByte('\n')
			}
			recBytes := recBuf.Bytes()
			putMeta(*metaRootPtr+"/records.jsonl", recBytes)
			cv.RecordsSHA = testSHA256Bytes(recBytes)

			var depBuf bytes.Buffer
			for _, row := range v.Dependencies {
				b, err := json.Marshal(row)
				Expect(err).NotTo(HaveOccurred())
				depBuf.Write(b)
				depBuf.WriteByte('\n')
			}
			depBytes := depBuf.Bytes()
			putMeta(*metaRootPtr+"/dependencies.jsonl", depBytes)
			cv.DependenciesSHA = testSHA256Bytes(depBytes)

			for hash, data := range v.Objects {
				putMeta(*metaRootPtr+"/objects/"+hash, data)
			}
		}
		indexVersions = append(indexVersions, cv)
	}

	idxObj := map[string]any{
		"format_version": 1,
		"library_id":     spec.LibraryID,
		"versions":       indexVersions,
	}
	idxBytes, err := json.Marshal(idxObj)
	Expect(err).NotTo(HaveOccurred())
	putMeta("export-index.json", idxBytes)

	writeDirItems := func(base string, items map[string]zipItem) {
		Expect(fsys.MkdirAll(base, 0700)).To(Succeed())
		keys := make([]string, 0, len(items))
		for k := range items {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		// First directories, then files/symlinks
		for _, k := range keys {
			it := items[k]
			full := path.Join(base, it.name)
			if it.mode.IsDir() {
				Expect(fsys.MkdirAll(full, 0700)).To(Succeed())
			}
		}
		for _, k := range keys {
			it := items[k]
			if it.mode.IsDir() {
				continue
			}
			full := path.Join(base, it.name)
			Expect(fsys.MkdirAll(path.Dir(full), 0700)).To(Succeed())
			if it.mode&fs.ModeSymlink != 0 {
				Expect(fsys.Symlink(string(it.data), full)).To(Succeed())
			} else {
				Expect(fsys.WriteFile(full, it.data, 0600)).To(Succeed())
			}
		}
	}

	if spec.Format == "directory" {
		writeDirItems(dest, payloadItems)
	} else {
		Expect(fsys.MkdirAll(path.Dir(dest), 0700)).To(Succeed())
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		keys := make([]string, 0, len(payloadItems))
		for k := range payloadItems {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			it := payloadItems[k]
			hdr := zip.FileHeader{Name: it.name, Method: zip.Store}
			if it.mode.IsDir() {
				hdr.Name = strings.TrimSuffix(it.name, "/") + "/"
				hdr.SetMode(fs.ModeDir | 0700)
			} else if it.mode&fs.ModeSymlink != 0 {
				hdr.SetMode(fs.ModeSymlink | 0777)
			} else {
				hdr.SetMode(0600)
			}
			w, err := zw.CreateHeader(&hdr)
			Expect(err).NotTo(HaveOccurred())
			if !it.mode.IsDir() && len(it.data) > 0 {
				_, err = w.Write(it.data)
				Expect(err).NotTo(HaveOccurred())
			}
		}
		Expect(zw.Close()).To(Succeed())
		Expect(fsys.WriteFile(dest, buf.Bytes(), 0600)).To(Succeed())
	}

	if spec.Separate {
		writeDirItems(metaDest, metaItems)
	}
}

func memReadExportEntry(fsys *memfs.MemFS, dest, format, name string) []byte {
	if format == "directory" {
		raw, err := fsys.ReadFile(path.Join(dest, name))
		Expect(err).NotTo(HaveOccurred())
		return raw
	}
	rawZip, err := fsys.ReadFile(dest)
	Expect(err).NotTo(HaveOccurred())
	zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
	Expect(err).NotTo(HaveOccurred())
	for _, f := range zr.File {
		if f.Name == name {
			rc, err := f.Open()
			Expect(err).NotTo(HaveOccurred())
			raw, err := io.ReadAll(rc)
			Expect(err).NotTo(HaveOccurred())
			Expect(rc.Close()).To(Succeed())
			return raw
		}
	}
	Expect(false).To(BeTrue(), "fixture metadata entry absent: "+name)
	return nil
}

func memWriteExportEntries(fsys *memfs.MemFS, dest, format string, changes map[string][]byte) {
	if format == "directory" {
		for name, raw := range changes {
			full := path.Join(dest, name)
			Expect(fsys.MkdirAll(path.Dir(full), 0700)).To(Succeed())
			Expect(fsys.WriteFile(full, raw, 0600)).To(Succeed())
		}
		return
	}
	rawZip, err := fsys.ReadFile(dest)
	Expect(err).NotTo(HaveOccurred())
	zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
	Expect(err).NotTo(HaveOccurred())
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	written := map[string]bool{}
	for _, entry := range zr.File {
		hdr := entry.FileHeader
		out, err := zw.CreateHeader(&hdr)
		Expect(err).NotTo(HaveOccurred())
		if raw, ok := changes[entry.Name]; ok {
			_, err = out.Write(raw)
			Expect(err).NotTo(HaveOccurred())
			written[entry.Name] = true
		} else {
			rc, err := entry.Open()
			Expect(err).NotTo(HaveOccurred())
			_, err = io.Copy(out, rc)
			Expect(err).NotTo(HaveOccurred())
			Expect(rc.Close()).To(Succeed())
		}
	}
	for name, raw := range changes {
		if written[name] {
			continue
		}
		hdr := zip.FileHeader{Name: name, Method: zip.Store}
		hdr.SetMode(0600)
		out, err := zw.CreateHeader(&hdr)
		Expect(err).NotTo(HaveOccurred())
		_, err = out.Write(raw)
		Expect(err).NotTo(HaveOccurred())
	}
	Expect(zw.Close()).To(Succeed())
	Expect(fsys.WriteFile(dest, buf.Bytes(), 0600)).To(Succeed())
}

func memRewriteExportResource(fsys *memfs.MemFS, dest, format, version, resource string, change func([]byte) []byte, separate ...string) {
	if len(separate) > 0 && separate[0] != "" {
		dest, format = separate[0], "directory"
	}
	var index map[string]any
	Expect(json.Unmarshal(memReadExportEntry(fsys, dest, format, "export-index.json"), &index)).To(Succeed())
	for _, value := range index["versions"].([]any) {
		v := value.(map[string]any)
		if v["version_id"] != version {
			continue
		}
		name := v["inventory_path"].(string)
		field := "payload_sha256"
		if resource != "inventory" {
			name = path.Join(v["metadata_root"].(string), resource+".jsonl")
			field = resource + "_sha256"
		}
		raw := change(memReadExportEntry(fsys, dest, format, name))
		v[field] = testSHA256Bytes(raw)
		updated, err := json.Marshal(index)
		Expect(err).NotTo(HaveOccurred())
		memWriteExportEntries(fsys, dest, format, map[string][]byte{name: raw, "export-index.json": updated})
		return
	}
	Expect(false).To(BeTrue(), "fixture selected version absent: "+version)
}

func memRewriteExportRows(raw []byte, change func(map[string]any)) []byte {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return nil
	}
	var out []string
	for _, line := range strings.Split(trimmed, "\n") {
		var row map[string]any
		Expect(json.Unmarshal([]byte(line), &row)).To(Succeed())
		change(row)
		updated, err := json.Marshal(row)
		Expect(err).NotTo(HaveOccurred())
		out = append(out, string(updated))
	}
	return []byte(strings.Join(out, "\n") + "\n")
}

func memRewriteExportRowsChecked(fsys *memfs.MemFS, dest, format, version, resource string, change func(map[string]any) bool) {
	memRewriteExportResource(fsys, dest, format, version, resource, func(raw []byte) []byte {
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		changed := false
		for i, line := range lines {
			var row map[string]any
			Expect(json.Unmarshal([]byte(line), &row)).To(Succeed())
			if change(row) {
				b, err := json.Marshal(row)
				Expect(err).NotTo(HaveOccurred())
				lines[i] = string(b)
				changed = true
			}
		}
		Expect(changed).To(BeTrue(), "expected at least one row to be mutated")
		return []byte(strings.Join(lines, "\n") + "\n")
	})
}

func memRewriteZIPParent(fsys *memfs.MemFS, dest, parent, kind string) {
	rawZip, err := fsys.ReadFile(dest)
	Expect(err).NotTo(HaveOccurred())
	zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
	Expect(err).NotTo(HaveOccurred())
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	found := false
	emit := func() {
		if kind == "implicit" {
			return
		}
		hdr := zip.FileHeader{Name: parent, Method: zip.Store}
		body := "represented parent"
		if kind == "symlink" {
			hdr.SetMode(fs.ModeSymlink | 0777)
		} else {
			hdr.SetMode(0600)
		}
		out, err := zw.CreateHeader(&hdr)
		Expect(err).NotTo(HaveOccurred())
		_, err = io.WriteString(out, body)
		Expect(err).NotTo(HaveOccurred())
	}
	for _, entry := range zr.File {
		if strings.TrimSuffix(entry.Name, "/") == parent {
			emit()
			found = true
			continue
		}
		hdr := entry.FileHeader
		out, err := zw.CreateHeader(&hdr)
		Expect(err).NotTo(HaveOccurred())
		rc, err := entry.Open()
		Expect(err).NotTo(HaveOccurred())
		_, err = io.Copy(out, rc)
		Expect(err).NotTo(HaveOccurred())
		Expect(rc.Close()).To(Succeed())
	}
	if !found {
		emit()
	}
	Expect(zw.Close()).To(Succeed())
	Expect(fsys.WriteFile(dest, buf.Bytes(), 0600)).To(Succeed())
}

func memAddNoteDependency(fsys *memfs.MemFS, dest, format, version, page string, target ...string) {
	memRewriteExportResource(fsys, dest, format, version, "dependencies", func(raw []byte) []byte {
		for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
			var row map[string]any
			Expect(json.Unmarshal([]byte(line), &row)).To(Succeed())
			if row["kind"] != "note_anchor" || (len(target) > 0 && row["version_id"] != target[0]) {
				continue
			}
			row["page_path"] = page
			extra, err := json.Marshal(row)
			Expect(err).NotTo(HaveOccurred())
			return append(raw, append(extra, '\n')...)
		}
		Expect(false).To(BeTrue(), "expected note_anchor dependency row")
		return raw
	})
}

func memReviewEventRow(owner, version, eventID, action, oldState, newState, opID string) map[string]any {
	return map[string]any{
		"kind":       "review",
		"owner_id":   owner,
		"version_id": version,
		"value": map[string]any{
			"event_id":     eventID,
			"owner_id":     owner,
			"version_id":   version,
			"action":       action,
			"old_state":    oldState,
			"new_state":    newState,
			"operation_id": opID,
			"created_at":   "2026-11-20T00:00:00Z",
		},
	}
}

func memReviewStateRow(owner, version, state string, reviewedAt *string, revision, seq int64) map[string]any {
	return map[string]any{
		"kind":       "review",
		"owner_id":   owner,
		"version_id": version,
		"value": map[string]any{
			"owner_id":       owner,
			"version_id":     version,
			"state":          state,
			"reviewed_at":    reviewedAt,
			"revision":       revision,
			"event_sequence": seq,
		},
	}
}

func memContextRow(ctxID, versionID string, page *string, media string, data []byte) map[string]any {
	return map[string]any{
		"kind": "context",
		"value": map[string]any{
			"context_ref": ctxID,
			"version_id":  versionID,
			"page_path":   page,
			"media_type":  media,
			"sha256":      testSHA256Bytes(data),
			"bytes":       int64(len(data)),
		},
	}
}

func memNoteRow(owner, version string, note domain.Annotation) map[string]any {
	return map[string]any{
		"kind":       "notes",
		"owner_id":   owner,
		"version_id": version,
		"value":      note,
	}
}

func memNoteAnchorDep(docID, verID string, page, region *string, state string) map[string]any {
	return map[string]any{
		"kind":        "note_anchor",
		"document_id": docID,
		"version_id":  verID,
		"page_path":   page,
		"region_id":   region,
		"state":       state,
	}
}
