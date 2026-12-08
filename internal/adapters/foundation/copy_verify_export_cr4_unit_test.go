package foundation

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

func buildCR4MemExport(format, separate string) (*memfs.MemFS, string, string, string) {
	ctx := context.Background()
	fsys := memfs.New()
	owner, doc, ver := testUUID(300), testUUID(301), testUUID(302)
	noteID, ctxID, actorID, op1, op2 := testUUID(303), testUUID(304), testUUID(305), testUUID(306), testUUID(307)
	content := "<html>canonical nested page</html>"
	page := "real/page.html"
	body := "first"
	ts := "2026-11-20T00:00:00Z"
	ctxBytes := []byte(`{"page":"real/page.html"}`)

	source := map[string]any{
		"id":              "src",
		"kind":            "snapshot",
		"retention_mode":  "selected_snapshot",
		"asset_path":      "real/page.html",
		"snapshot_sha256": testSHA256("snapshot identity"),
		"bytes_sha256":    testSHA256(content),
	}
	anchor := domain.AnnotationAnchor{VersionID: ver, PagePath: &page}

	dest := "/export"
	if format == "zip" {
		dest = "/export.zip"
	}
	buildMemExport(fsys, dest, separate, memExportLayout{
		Format:   format,
		Separate: separate != "",
		Versions: []memExportVersionSpec{{
			DocumentID: doc,
			VersionID:  ver,
			Files: map[string]string{
				"real/page.html":          content,
				"附件.bin":                  "ordinary attachment",
				"versions/user/page.html": "<html>ordinary user directory</html>",
				"café.html":               "<html>unicode spelling</html>",
			},
			Symlinks: map[string]string{"alias": "real"},
			Objects:  map[string][]byte{testSHA256Bytes(ctxBytes): ctxBytes},
			Records: []any{
				memContextRow(ctxID, ver, &page, "application/json", ctxBytes),
				memNoteRow(owner, ver, domain.Annotation{
					ID: noteID, DocumentID: doc, OriginalAnchor: anchor, Anchor: anchor,
					Body: &body, ContextRef: &ctxID, CreatedAt: ts, UpdatedAt: ts,
					Revision: 1, Action: "create", ActorSession: actorID, OperationID: op1,
				}),
				memNoteRow(owner, ver, domain.Annotation{
					ID: noteID, DocumentID: doc, OriginalAnchor: anchor, Anchor: anchor,
					Body: &body, CreatedAt: ts, UpdatedAt: ts,
					Revision: 2, Action: "reattach", ActorSession: actorID, OperationID: op2,
				}),
				map[string]any{
					"kind": "reader", "owner_id": owner, "version_id": ver,
					"value": map[string]any{"kind": "reader_preference", "resource_id": owner + "/" + ver, "revision": 1, "value": map[string]any{"default_page": page}},
				},
				map[string]any{
					"kind": "reader", "owner_id": owner, "version_id": ver,
					"value": map[string]any{"kind": "reading_position", "resource_id": owner + "/" + ver, "revision": 1, "value": map[string]any{"page_path": page, "page_query": "", "page_fragment": "", "opened": true, "first_opened_at": ts, "last_opened_at": ts}},
				},
				map[string]any{
					"kind": "reader", "owner_id": owner, "version_id": ver,
					"value": map[string]any{"kind": "page_position", "resource_id": owner + "/" + ver + "/" + page, "revision": 1, "value": map[string]any{"page_query": "", "page_fragment": "", "position": map[string]any{"progress": 1}}},
				},
			},
			Dependencies: []any{
				memNoteAnchorDep(doc, ver, &page, nil, "included"),
				map[string]any{"kind": "source", "source_id": "src", "version_id": ver, "state": "included", "source": source},
			},
		}},
	})
	idxPath := ""
	if separate != "" {
		idxPath = path.Join(separate, "export-index.json")
	}
	_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, idxPath)
	Expect(err).NotTo(HaveOccurred())
	return fsys, dest, doc, ver
}

var _ = Describe("CR4 G5 VerifyExport archive-grammar and namespace corpus", Label("unit"), func() {
	DescribeTable("CR4 G5 metadata claims require exact canonical inventory facts", func(family, claimed, format string) {
		ctx := context.Background()
		fsys, dest, _, ver := buildCR4MemExport(format, "")
		if family == "source" {
			memRewriteExportResource(fsys, dest, format, ver, "dependencies", func(raw []byte) []byte {
				return memRewriteExportRows(raw, func(row map[string]any) {
					if row["kind"] == "source" {
						row["source"].(map[string]any)["asset_path"] = claimed
					}
				})
			})
		} else {
			memRewriteExportResource(fsys, dest, format, ver, "records", func(raw []byte) []byte {
				return memRewriteExportRows(raw, func(row map[string]any) {
					value := row["value"].(map[string]any)
					if family == "notes" {
						if row["kind"] == "notes" {
							for _, field := range []string{"anchor", "original_anchor"} {
								value[field].(map[string]any)["page_path"] = claimed
							}
						}
						if row["kind"] == "context" {
							value["page_path"] = claimed
						}
					} else if row["kind"] == "reader" && value["kind"] == family {
						v := value["value"].(map[string]any)
						switch family {
						case "reader_preference":
							v["default_page"] = claimed
						case "reading_position":
							v["page_path"] = claimed
						case "page_position":
							value["resource_id"] = row["owner_id"].(string) + "/" + ver + "/" + claimed
						}
					}
				})
			})
			if family == "notes" {
				memRewriteExportResource(fsys, dest, format, ver, "dependencies", func(raw []byte) []byte {
					return memRewriteExportRows(raw, func(row map[string]any) {
						if row["kind"] == "note_anchor" {
							row["page_path"] = claimed
						}
					})
				})
			}
		}
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		Expect(err).To(HaveOccurred())
	}, func() []TableEntry {
		var entries []TableEntry
		for _, family := range []string{"notes", "reader_preference", "reading_position", "page_position", "source"} {
			for _, claimed := range []string{"alias/page.html", "REAL/page.html"} {
				for _, format := range []string{"directory", "zip"} {
					entries = append(entries, Entry(family+" "+claimed+" "+format, family, claimed, format))
				}
			}
		}
		return entries
	}())

	DescribeTable("CR4 G5 selected retained sources cannot waive a required asset", func(asset, state, format string) {
		ctx := context.Background()
		fsys, dest, _, ver := buildCR4MemExport(format, "")
		memRewriteExportResource(fsys, dest, format, ver, "dependencies", func(raw []byte) []byte {
			return memRewriteExportRows(raw, func(row map[string]any) {
				if row["kind"] == "source" {
					row["source"].(map[string]any)["asset_path"] = asset
					row["state"] = state
				}
			})
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		Expect(err).To(HaveOccurred())
	}, func() []TableEntry {
		var entries []TableEntry
		for _, asset := range []string{"missing.html", "real", "alias", "alias/page.html"} {
			for _, state := range []string{"unavailable", "included"} {
				for _, format := range []string{"directory", "zip"} {
					entries = append(entries, Entry(asset+" "+state+" "+format, asset, state, format))
				}
			}
		}
		return entries
	}())

	DescribeTable("CR4 G5 serialized inventory must equal actual namespace", func(claimed, format string) {
		ctx := context.Background()
		fsys, dest, _, ver := buildCR4MemExport(format, "")
		memRewriteExportResource(fsys, dest, format, ver, "inventory", func(raw []byte) []byte {
			var rows [][]any
			for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
				var row []any
				Expect(json.Unmarshal([]byte(line), &row)).To(Succeed())
				if row[0] == "real/page.html" {
					row[0] = claimed
				}
				rows = append(rows, row)
			}
			sort.Slice(rows, func(i, j int) bool { return rows[i][0].(string) < rows[j][0].(string) })
			var out []string
			for _, row := range rows {
				b, err := json.Marshal(row)
				Expect(err).NotTo(HaveOccurred())
				out = append(out, string(b))
			}
			return []byte(strings.Join(out, "\n") + "\n")
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		Expect(err).To(HaveOccurred())
	},
		Entry("ancestor alias directory", "alias/page.html", "directory"),
		Entry("ancestor alias ZIP", "alias/page.html", "zip"),
		Entry("case alias directory", "REAL/page.html", "directory"),
		Entry("case alias ZIP", "REAL/page.html", "zip"),
	)

	DescribeTable("CR4 G5 reference-only source does not assert retained bytes", func(format string) {
		ctx := context.Background()
		fsys, dest, _, ver := buildCR4MemExport(format, "")
		memRewriteExportResource(fsys, dest, format, ver, "dependencies", func(raw []byte) []byte {
			return memRewriteExportRows(raw, func(row map[string]any) {
				if row["kind"] == "source" {
					row["source"].(map[string]any)["retention_mode"] = "reference_only"
					row["source"].(map[string]any)["asset_path"] = "missing-reference-only.bin"
					row["state"] = "external_reference"
				}
			})
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		Expect(err).NotTo(HaveOccurred())
	},
		Entry("directory", "directory"),
		Entry("ZIP", "zip"),
	)

	DescribeTable("CR4 G5 forward Note claims use the exact selected target inventory", func(format string) {
		ctx := context.Background()
		fsys := memfs.New()
		owner, doc, first, second := testUUID(310), testUUID(311), testUUID(312), testUUID(313)
		noteID, actorID, op1, op2 := testUUID(314), testUUID(315), testUUID(316), testUUID(317)
		page1, page2, body, ts := "real/page.html", "real/next.html", "first", "2026-11-20T00:00:00Z"

		origAnchor := domain.AnnotationAnchor{VersionID: first, PagePath: &page1}
		reattached := domain.AnnotationAnchor{VersionID: second, PagePath: &page2}
		rev1 := domain.Annotation{
			ID: noteID, DocumentID: doc, OriginalAnchor: origAnchor, Anchor: origAnchor,
			Body: &body, CreatedAt: ts, UpdatedAt: ts, Revision: 1,
			Action: "create", ActorSession: actorID, OperationID: op1,
		}
		rev2 := domain.Annotation{
			ID: noteID, DocumentID: doc, OriginalAnchor: origAnchor, Anchor: reattached,
			Body: &body, CreatedAt: ts, UpdatedAt: ts, Revision: 2,
			Action: "reattach", ActorSession: actorID, OperationID: op2,
		}
		deps := []any{
			memNoteAnchorDep(doc, first, &page1, nil, "included"),
			memNoteAnchorDep(doc, second, &page2, nil, "included"),
		}
		dest := "/forward"
		if format == "zip" {
			dest = "/forward.zip"
		}
		buildMemExport(fsys, dest, "", memExportLayout{
			Format: format,
			Versions: []memExportVersionSpec{
				{DocumentID: doc, VersionID: first, Files: map[string]string{"real/page.html": "<html>first</html>"}, Symlinks: map[string]string{"alias": "real"}, Records: []any{memNoteRow(owner, first, rev1), memNoteRow(owner, first, rev2)}, Dependencies: deps},
				{DocumentID: doc, VersionID: second, Files: map[string]string{"real/next.html": "<html>next</html>"}, Symlinks: map[string]string{"alias": "real"}, Records: []any{memNoteRow(owner, second, rev1), memNoteRow(owner, second, rev2)}, Dependencies: deps},
			},
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		Expect(err).NotTo(HaveOccurred())

		for _, bucket := range []string{first, second} {
			memRewriteExportResource(fsys, dest, format, bucket, "records", func(raw []byte) []byte {
				return memRewriteExportRows(raw, func(row map[string]any) {
					if row["kind"] != "notes" {
						return
					}
					anchor := row["value"].(map[string]any)["anchor"].(map[string]any)
					if anchor["version_id"] == second {
						anchor["page_path"] = "alias/next.html"
					}
				})
			})
			memRewriteExportResource(fsys, dest, format, bucket, "dependencies", func(raw []byte) []byte {
				return memRewriteExportRows(raw, func(row map[string]any) {
					if row["kind"] == "note_anchor" && row["version_id"] == second {
						row["page_path"] = "alias/next.html"
					}
				})
			})
		}

		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		Expect(err).To(HaveOccurred())
	},
		Entry("directory", "directory"),
		Entry("ZIP", "zip"),
	)

	DescribeTable("CR4 G5 empty inventory still describes a directory root", func(kind, format string) {
		ctx := context.Background()
		fsys := memfs.New()
		doc, ver := testUUID(320), testUUID(321)
		dest := "/empty-root"
		if format == "zip" {
			dest = "/empty-root.zip"
		}
		buildMemExport(fsys, dest, "", memExportLayout{
			Format:   format,
			Versions: []memExportVersionSpec{{DocumentID: doc, VersionID: ver, Files: map[string]string{"hello.html": "<html>x</html>"}}},
		})
		memRewriteExportResource(fsys, dest, format, ver, "inventory", func([]byte) []byte { return []byte{} })

		if format == "directory" {
			payload := path.Join(dest, "payload")
			Expect(fsys.RemoveAll(payload)).To(Succeed())
			switch kind {
			case "directory":
				Expect(fsys.Mkdir(payload, 0700)).To(Succeed())
			case "file":
				Expect(fsys.WriteFile(payload, []byte("not a directory"), 0600)).To(Succeed())
			case "symlink":
				Expect(fsys.Symlink("metadata", payload)).To(Succeed())
			}
		} else {
			rawZip, err := fsys.ReadFile(dest)
			Expect(err).NotTo(HaveOccurred())
			zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
			Expect(err).NotTo(HaveOccurred())
			var buf bytes.Buffer
			zw := zip.NewWriter(&buf)
			for _, entry := range zr.File {
				if strings.HasPrefix(entry.Name, "payload/") {
					if entry.Name != "payload/" || kind == "implicit" {
						continue
					}
					hdr := zip.FileHeader{Name: "payload", Method: zip.Store}
					body := ""
					switch kind {
					case "directory":
						hdr.Name += "/"
						hdr.SetMode(fs.ModeDir | 0700)
					case "file":
						hdr.SetMode(0600)
						body = "not a directory"
					case "symlink":
						hdr.SetMode(fs.ModeSymlink | 0777)
						body = "metadata"
					}
					out, err := zw.CreateHeader(&hdr)
					Expect(err).NotTo(HaveOccurred())
					_, err = io.WriteString(out, body)
					Expect(err).NotTo(HaveOccurred())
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
			Expect(zw.Close()).To(Succeed())
			Expect(fsys.WriteFile(dest, buf.Bytes(), 0600)).To(Succeed())
		}

		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		if kind == "directory" || kind == "implicit" {
			Expect(err).NotTo(HaveOccurred())
		} else {
			Expect(err).To(HaveOccurred())
		}
	},
		Entry("empty directory", "directory", "directory"),
		Entry("directory file root", "file", "directory"),
		Entry("directory link root", "symlink", "directory"),
		Entry("ZIP explicit directory", "directory", "zip"),
		Entry("ZIP implicit root", "implicit", "zip"),
		Entry("ZIP explicit file", "file", "zip"),
		Entry("ZIP explicit link", "symlink", "zip"),
	)

	DescribeTable("CR4 G5 ZIP typed parent cannot contradict its prefix children", func(parent, kind string) {
		ctx := context.Background()
		if parent == "real" {
			fsys, dest, _, ver := buildCR4MemExport("zip", "")
			memRewriteExportResource(fsys, dest, "zip", ver, "inventory", func(raw []byte) []byte {
				var out []string
				for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
					var row []any
					Expect(json.Unmarshal([]byte(line), &row)).To(Succeed())
					if row[0] == "real" {
						if kind == "file" {
							row = []any{"real", "file", "18", testSHA256("represented parent")}
						} else {
							row = []any{"real", "symlink", "represented parent"}
						}
					}
					val, err := json.Marshal(row)
					Expect(err).NotTo(HaveOccurred())
					out = append(out, string(val))
				}
				return []byte(strings.Join(out, "\n") + "\n")
			})
			memRewriteZIPParent(fsys, dest, "payload/real", kind)
			_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
			Expect(err).To(HaveOccurred())
			return
		}

		fsys := memfs.New()
		doc, ver1, ver2 := testUUID(330), testUUID(331), testUUID(332)
		dest := "/multi.zip"
		buildMemExport(fsys, dest, "", memExportLayout{
			Format: "zip",
			Versions: []memExportVersionSpec{
				{DocumentID: doc, VersionID: ver1, Files: map[string]string{"real/page.html": "<html>v1</html>"}},
				{DocumentID: doc, VersionID: ver2, Files: map[string]string{"real/page.html": "<html>v2</html>"}},
			},
		})
		actual := parent
		if parent == "version_root" {
			actual = "versions/" + ver1
		}
		memRewriteZIPParent(fsys, dest, actual, kind)
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		Expect(err).To(HaveOccurred())
	},
		Entry("file parent", "real", "file"),
		Entry("link parent", "real", "symlink"),
		Entry("outer versions file", "versions", "file"),
		Entry("outer versions link", "versions", "symlink"),
		Entry("selected root file", "version_root", "file"),
		Entry("selected root link", "version_root", "symlink"),
	)

	It("CR4 G5 ZIP implied directory needs no redundant header", func() {
		ctx := context.Background()
		fsys, dest, _, _ := buildCR4MemExport("zip", "")
		memRewriteZIPParent(fsys, dest, "payload/real", "implicit")
		memRewriteZIPParent(fsys, dest, "payload", "implicit")
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		Expect(err).NotTo(HaveOccurred())
	})

	DescribeTable("CR4 G5 plain payload with separate metadata shares exact facts", func(family, format string) {
		ctx := context.Background()
		separate := "/metadata"
		fsys, dest, _, ver := buildCR4MemExport(format, separate)
		resource := "records"
		if family == "source" {
			resource = "dependencies"
		}
		memRewriteExportResource(fsys, dest, format, ver, resource, func(raw []byte) []byte {
			return memRewriteExportRows(raw, func(row map[string]any) {
				if family == "source" {
					if row["kind"] == "source" {
						row["source"].(map[string]any)["asset_path"] = "alias/page.html"
					}
					return
				}
				value := row["value"].(map[string]any)
				if family == "notes" {
					if row["kind"] == "notes" {
						for _, field := range []string{"anchor", "original_anchor"} {
							value[field].(map[string]any)["page_path"] = "alias/page.html"
						}
					}
					if row["kind"] == "context" {
						value["page_path"] = "alias/page.html"
					}
				}
				if family == "reader" && row["kind"] == "reader" && value["kind"] == "reader_preference" {
					value["value"].(map[string]any)["default_page"] = "alias/page.html"
				}
			})
		}, separate)
		if family == "notes" {
			memRewriteExportResource(fsys, dest, format, ver, "dependencies", func(raw []byte) []byte {
				return memRewriteExportRows(raw, func(row map[string]any) {
					if row["kind"] == "note_anchor" {
						row["page_path"] = "alias/page.html"
					}
				})
			}, separate)
		}
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, path.Join(separate, "export-index.json"))
		Expect(err).To(HaveOccurred())
	},
		Entry("Note directory", "notes", "directory"),
		Entry("Note ZIP", "notes", "zip"),
		Entry("reader directory", "reader", "directory"),
		Entry("reader ZIP", "reader", "zip"),
		Entry("source directory", "source", "directory"),
		Entry("source ZIP", "source", "zip"),
	)

	DescribeTable("CR4 G5 selected ZIP roots require exact membership rather than count", func(extra bool) {
		ctx := context.Background()
		fsys := memfs.New()
		doc, ver1, ver2 := testUUID(340), testUUID(341), testUUID(342)
		dest := "/empty-roots.zip"

		buildMemExport(fsys, dest, "", memExportLayout{
			Format: "zip",
			Versions: []memExportVersionSpec{
				{DocumentID: doc, VersionID: ver1, Files: map[string]string{"hello.html": "<html>1</html>"}},
				{DocumentID: doc, VersionID: ver2, Files: map[string]string{"next.html": "<html>2</html>"}},
			},
		})
		for _, v := range []string{ver1, ver2} {
			memRewriteExportResource(fsys, dest, "zip", v, "inventory", func([]byte) []byte { return []byte{} })
		}

		rawZip, err := fsys.ReadFile(dest)
		Expect(err).NotTo(HaveOccurred())
		zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
		Expect(err).NotTo(HaveOccurred())
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, entry := range zr.File {
			if strings.HasPrefix(entry.Name, "versions/") {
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
		if extra {
			for _, name := range []string{"versions/unselected-one/", "versions/unselected-two/"} {
				hdr := zip.FileHeader{Name: name}
				hdr.SetMode(fs.ModeDir | 0700)
				_, err := zw.CreateHeader(&hdr)
				Expect(err).NotTo(HaveOccurred())
			}
		}
		Expect(zw.Close()).To(Succeed())
		Expect(fsys.WriteFile(dest, buf.Bytes(), 0600)).To(Succeed())

		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		if extra {
			Expect(err).To(HaveOccurred())
		} else {
			Expect(err).NotTo(HaveOccurred())
		}
	},
		Entry("implicit selected empty roots", false),
		Entry("extra roots cannot compensate", true),
	)

	DescribeTable("CR4 G5 verified inventory uses original canonical JSONL grammar", func(mode string) {
		ctx := context.Background()
		fsys, dest, _, ver := buildCR4MemExport("directory", "")
		memRewriteExportResource(fsys, dest, "directory", ver, "inventory", func(raw []byte) []byte {
			switch mode {
			case "missing_lf":
				return raw[:len(raw)-1]
			case "blank_lf":
				return append(raw, '\n')
			case "whitespace":
				return append([]byte(" "), raw...)
			case "size":
				lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
				for i, line := range lines {
					var row []any
					Expect(json.Unmarshal([]byte(line), &row)).To(Succeed())
					if row[1] == "file" {
						row[2] = "0" + row[2].(string)
						val, err := json.Marshal(row)
						Expect(err).NotTo(HaveOccurred())
						lines[i] = string(val)
						break
					}
				}
				return []byte(strings.Join(lines, "\n") + "\n")
			}
			panic("unknown fixture mode")
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		Expect(err).To(HaveOccurred())
	},
		Entry("size spelling", "size"),
		Entry("whitespace", "whitespace"),
		Entry("final LF required", "missing_lf"),
		Entry("extra blank LF", "blank_lf"),
	)

	DescribeTable("CR4 G5 one selected versions-layout root rejects a sibling", func(extra bool, format string) {
		ctx := context.Background()
		fsys := memfs.New()
		doc, ver1, ver2 := testUUID(350), testUUID(351), testUUID(352)
		dest := "/one-root"
		if format == "zip" {
			dest = "/one-root.zip"
		}
		buildMemExport(fsys, dest, "", memExportLayout{
			Format: format,
			Versions: []memExportVersionSpec{
				{DocumentID: doc, VersionID: ver1, Files: map[string]string{"hello.html": "<html>1</html>"}},
				{DocumentID: doc, VersionID: ver2, Files: map[string]string{"next.html": "<html>2</html>"}},
			},
		})
		var index map[string]any
		Expect(json.Unmarshal(memReadExportEntry(fsys, dest, format, "export-index.json"), &index)).To(Succeed())
		versions := index["versions"].([]any)
		Expect(versions).To(HaveLen(2))
		removed := versions[1].(map[string]any)["payload_root"].(string)
		index["versions"] = versions[:1]
		raw, err := json.Marshal(index)
		Expect(err).NotTo(HaveOccurred())
		memWriteExportEntries(fsys, dest, format, map[string][]byte{"export-index.json": raw})

		if !extra {
			if format == "directory" {
				Expect(fsys.RemoveAll(path.Join(dest, removed))).To(Succeed())
			} else {
				rawZip, err := fsys.ReadFile(dest)
				Expect(err).NotTo(HaveOccurred())
				zr, err := zip.NewReader(bytes.NewReader(rawZip), int64(len(rawZip)))
				Expect(err).NotTo(HaveOccurred())
				var buf bytes.Buffer
				zw := zip.NewWriter(&buf)
				for _, entry := range zr.File {
					if strings.TrimSuffix(entry.Name, "/") == removed || strings.HasPrefix(entry.Name, removed+"/") {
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
				Expect(zw.Close()).To(Succeed())
				Expect(fsys.WriteFile(dest, buf.Bytes(), 0600)).To(Succeed())
			}
		}

		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		if extra {
			Expect(err).To(HaveOccurred())
		} else {
			Expect(err).NotTo(HaveOccurred())
		}
	},
		Entry("directory extra sibling", true, "directory"),
		Entry("ZIP extra sibling", true, "zip"),
		Entry("directory exact root", false, "directory"),
		Entry("ZIP exact root", false, "zip"),
	)

	DescribeTable("CR4 G5 empty indexed ZIP root keeps its parent a directory", func(kind string) {
		ctx := context.Background()
		fsys, dest, _, ver := buildCR4MemExport("zip", "")
		memRewriteExportResource(fsys, dest, "zip", ver, "inventory", func([]byte) []byte { return []byte{} })
		var index map[string]any
		Expect(json.Unmarshal(memReadExportEntry(fsys, dest, "zip", "export-index.json"), &index)).To(Succeed())
		v := index["versions"].([]any)[0].(map[string]any)
		v["payload_root"] = "versions/" + ver
		v["metadata_root"] = nil
		v["records_sha256"] = ""
		v["dependencies_sha256"] = ""
		raw, err := json.Marshal(index)
		Expect(err).NotTo(HaveOccurred())
		memWriteExportEntries(fsys, dest, "zip", map[string][]byte{"export-index.json": raw})
		if kind != "implicit" {
			memRewriteZIPParent(fsys, dest, "versions", kind)
		}
		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
		if kind == "implicit" {
			Expect(err).NotTo(HaveOccurred())
		} else {
			Expect(err).To(HaveOccurred())
		}
	},
		Entry("file parent", "file"),
		Entry("link parent", "symlink"),
		Entry("implicit directory parent", "implicit"),
	)
})
