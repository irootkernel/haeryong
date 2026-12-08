package foundation

import (
	"context"
	"encoding/json"
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

var _ = Describe("CR1 and copy_export VerifyExport and output identity invariants", Label("unit"), func() {
	It("CR1 G5 rejects checksum-consistent nested and inner identity mutations", func() {
		ctx := context.Background()
		fsys := memfs.New()
		owner, doc, ver, evID, opID := testUUID(1), testUUID(2), testUUID(3), testUUID(4), testUUID(5)
		ts := "2026-11-20T00:00:00Z"

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID: doc,
				VersionID:  ver,
				Files:      map[string]string{"hello.html": "<html>ok</html>"},
				Records: []any{
					memReviewEventRow(owner, ver, evID, "complete", "unreviewed", "reviewed", opID),
					memReviewStateRow(owner, ver, "reviewed", &ts, 1, 1),
				},
			}},
		})

		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())

		// 1. Closed nested grammar: unexpected field inside version descriptor
		origIndex := memReadExportEntry(fsys, "/export", "directory", "export-index.json")
		var index map[string]any
		Expect(json.Unmarshal(origIndex, &index)).To(Succeed())
		v := index["versions"].([]any)[0].(map[string]any)
		v["unexpected"] = true
		changed, err := json.Marshal(index)
		Expect(err).NotTo(HaveOccurred())
		memWriteExportEntries(fsys, "/export", "directory", map[string][]byte{"export-index.json": changed})
		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).To(HaveOccurred(), "closed nested grammar")

		// 2. Inner version binding mutation with recomputed records_sha256
		memWriteExportEntries(fsys, "/export", "directory", map[string][]byte{"export-index.json": origIndex})
		memRewriteExportRowsChecked(fsys, "/export", "directory", ver, "records", func(row map[string]any) bool {
			if row["kind"] == "review" {
				row["value"].(map[string]any)["version_id"] = testUUID(99)
				return true
			}
			return false
		})
		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).To(HaveOccurred(), "inner version binding")
	})

	It("CR1 G5 every emitted family rejects checksum-consistent semantic mutations", func() {
		ctx := context.Background()
		fsys := memfs.New()
		owner, doc, ver := testUUID(10), testUUID(11), testUUID(12)
		noteID, ctxID, actorID, opID, evID := testUUID(13), testUUID(14), testUUID(15), testUUID(16), testUUID(17)
		page := "hello.html"
		body := "actual note and context"
		ts := "2026-11-20T00:00:00Z"
		ctxBytes := []byte(`{"snippet":"hello"}`)

		anchor := domain.AnnotationAnchor{VersionID: ver, PagePath: &page}
		note := domain.Annotation{
			ID:             noteID,
			DocumentID:     doc,
			OriginalAnchor: anchor,
			Anchor:         anchor,
			Body:           &body,
			ContextRef:     &ctxID,
			CreatedAt:      ts,
			UpdatedAt:      ts,
			Revision:       1,
			Action:         "create",
			ActorSession:   actorID,
			OperationID:    opID,
		}
		authoredRef := map[string]any{
			"id":          "typed-export-fixture",
			"document_id": doc,
			"version_id":  ver,
			"page_path":   page,
			"region_id":   nil,
		}

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID: doc,
				VersionID:  ver,
				Files:      map[string]string{"hello.html": "<html>hello</html>"},
				Objects:    map[string][]byte{testSHA256Bytes(ctxBytes): ctxBytes},
				Records: []any{
					memContextRow(ctxID, ver, &page, "application/json", ctxBytes),
					memNoteRow(owner, ver, note),
					memReviewEventRow(owner, ver, evID, "complete", "unreviewed", "reviewed", opID),
					memReviewStateRow(owner, ver, "reviewed", &ts, 1, 1),
					map[string]any{
						"kind": "revisit", "owner_id": owner, "version_id": ver,
						"value": map[string]any{"owner_id": owner, "document_id": doc, "flag": false, "revision": 1},
					},
					map[string]any{
						"kind": "reader", "owner_id": owner, "version_id": ver,
						"value": map[string]any{"kind": "reader_preference", "resource_id": owner + "/" + ver, "revision": 1, "value": map[string]any{"default_page": page}},
					},
					map[string]any{
						"kind": "reader", "owner_id": owner, "version_id": ver,
						"value": map[string]any{"kind": "reading_position", "resource_id": owner + "/" + ver, "revision": 1, "value": map[string]any{"page_path": page, "page_query": "q=1", "page_fragment": "part", "opened": true, "first_opened_at": ts, "last_opened_at": ts}},
					},
					map[string]any{
						"kind": "reader", "owner_id": owner, "version_id": ver,
						"value": map[string]any{"kind": "page_position", "resource_id": owner + "/" + ver + "/" + page, "revision": 1, "value": map[string]any{"page_query": "q=2", "page_fragment": "x", "position": map[string]any{"arbitrary": map[string]any{"value": "preserved"}}}},
					},
					map[string]any{
						"kind": "references", "owner_id": owner, "version_id": ver,
						"value": map[string]any{"from_version_id": ver, "metadata_reference_id": "typed-export-fixture", "authored": authoredRef},
					},
				},
				Dependencies: []any{
					memNoteAnchorDep(doc, ver, &page, nil, "included"),
					map[string]any{"kind": "reference", "document_id": doc, "version_id": ver, "page_path": &page, "region_id": nil, "state": "included"},
				},
			}},
		})

		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())

		origIndex := memReadExportEntry(fsys, "/export", "directory", "export-index.json")
		recordsName := path.Join("metadata", "versions", ver, "records.jsonl")
		origRecords := memReadExportEntry(fsys, "/export", "directory", recordsName)

		// Required version descriptor fields
		for _, field := range []string{"document_id", "version_id", "payload_sha256", "manifest_sha256", "payload_root", "inventory_path", "metadata_root"} {
			var idx map[string]any
			Expect(json.Unmarshal(origIndex, &idx)).To(Succeed())
			v := idx["versions"].([]any)[0].(map[string]any)
			delete(v, field)
			raw, err := json.Marshal(idx)
			Expect(err).NotTo(HaveOccurred())
			memWriteExportEntries(fsys, "/export", "directory", map[string][]byte{"export-index.json": raw})
			_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
			Expect(err).To(HaveOccurred(), "missing "+field)
		}
		memWriteExportEntries(fsys, "/export", "directory", map[string][]byte{"export-index.json": origIndex})

		// Checksum-consistent semantic mutation on every emitted family
		for i, tc := range []struct{ kind, field string }{
			{"review", "version_id"}, {"review", "owner_id"},
			{"revisit", "document_id"}, {"revisit", "owner_id"},
			{"reader", "resource_id"}, {"reader", "kind"},
			{"references", "from_version_id"}, {"references", "metadata_reference_id"},
			{"notes", "document_id"}, {"notes", "context_ref"},
			{"context", "version_id"}, {"context", "page_path"},
		} {
			lines := strings.Split(strings.TrimSpace(string(origRecords)), "\n")
			changed := false
			for j, line := range lines {
				var row map[string]any
				Expect(json.Unmarshal([]byte(line), &row)).To(Succeed())
				if row["kind"] == tc.kind {
					row["value"].(map[string]any)[tc.field] = testUUID(500 + i)
					b, err := json.Marshal(row)
					Expect(err).NotTo(HaveOccurred())
					lines[j] = string(b)
					changed = true
					break
				}
			}
			Expect(changed).To(BeTrue(), tc.kind+"/"+tc.field)
			bodyBytes := []byte(strings.Join(lines, "\n") + "\n")
			var idx map[string]any
			Expect(json.Unmarshal(origIndex, &idx)).To(Succeed())
			idx["versions"].([]any)[0].(map[string]any)["records_sha256"] = testSHA256Bytes(bodyBytes)
			idxBytes, err := json.Marshal(idx)
			Expect(err).NotTo(HaveOccurred())
			memWriteExportEntries(fsys, "/export", "directory", map[string][]byte{
				recordsName:         bodyBytes,
				"export-index.json": idxBytes,
			})
			_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
			Expect(err).To(HaveOccurred(), tc.kind+"/"+tc.field)
		}

		// Restore original -> verifies cleanly
		memWriteExportEntries(fsys, "/export", "directory", map[string][]byte{
			recordsName:         origRecords,
			"export-index.json": origIndex,
		})
		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())
	})

	It("Copies export index and anchored record mutation corpus rejects structural and identity drift", func() {
		ctx := context.Background()
		fsys := memfs.New()
		owner, doc, ver, noteID, actorID, opID := testUUID(20), testUUID(21), testUUID(22), testUUID(23), testUUID(24), testUUID(25)
		page := "hello.html"
		body := "selected exact note"
		ts := "2026-11-20T00:00:00Z"

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID: doc,
				VersionID:  ver,
				Files:      map[string]string{"hello.html": "<html>hello</html>"},
				Records: []any{
					memNoteRow(owner, ver, domain.Annotation{
						ID: noteID, DocumentID: doc,
						OriginalAnchor: domain.AnnotationAnchor{VersionID: ver, PagePath: &page},
						Anchor:         domain.AnnotationAnchor{VersionID: ver, PagePath: &page},
						Body:           &body, CreatedAt: ts, UpdatedAt: ts, Revision: 1,
						Action: "create", ActorSession: actorID, OperationID: opID,
					}),
				},
				Dependencies: []any{memNoteAnchorDep(doc, ver, &page, nil, "included")},
			}},
		})

		original := memReadExportEntry(fsys, "/export", "directory", "export-index.json")
		mutations := []func() []byte{
			func() []byte { return append(append([]byte{}, original...), []byte(" {}")...) },
			func() []byte { return []byte(strings.Replace(string(original), "{", `{"format_version":1,`, 1)) },
			func() []byte { return []byte(strings.Replace(string(original), "{", `{"unknown":null,`, 1)) },
		}
		for _, field := range []string{"version_id", "document_id", "payload_root", "payload_sha256", "manifest_sha256", "records_sha256", "dependencies_sha256", "inventory_path"} {
			field := field
			mutations = append(mutations, func() []byte {
				var m map[string]any
				Expect(json.Unmarshal(original, &m)).To(Succeed())
				v := m["versions"].([]any)[0].(map[string]any)
				val := "invalid"
				if field == "document_id" || field == "version_id" {
					val = "11111111-1111-4111-8111-111111111111"
				}
				v[field] = val
				raw, err := json.Marshal(m)
				Expect(err).NotTo(HaveOccurred())
				return raw
			})
		}
		for n, mutate := range mutations {
			memWriteExportEntries(fsys, "/export", "directory", map[string][]byte{"export-index.json": mutate()})
			_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
			Expect(err).To(HaveOccurred(), n)
		}

		// Restore index; extra unselected payload file must fail VerifyExportFS
		memWriteExportEntries(fsys, "/export", "directory", map[string][]byte{"export-index.json": original})
		extraPath := "/export/payload/unselected.bin"
		Expect(fsys.WriteFile(extraPath, []byte("extra"), 0600)).To(Succeed())
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).To(HaveOccurred())
		Expect(fsys.Remove(extraPath)).To(Succeed())
		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())
	})

	It("Copies retained verification expectation objects are opt-in while ordinary payload source bytes stay unconditional", func() {
		ctx := context.Background()
		doc, ver := testUUID(30), testUUID(31)
		vObj, vEmpty, vInline := testUUID(32), testUUID(33), testUUID(34)
		excerptBytes := []byte("separately retained expected source excerpt")
		excerptHash := testSHA256Bytes(excerptBytes)
		inlineBytes := []byte("inline retained expectation")
		emptyBytes := []byte{}

		// Opt-out: excluded_by_scope requires no object file and verifies cleanly
		fsOut := memfs.New()
		buildMemExport(fsOut, "/out", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID: doc,
				VersionID:  ver,
				Files:      map[string]string{"hello.html": "<html>hello</html>"},
				Dependencies: []any{
					map[string]any{"kind": "verification_expectation", "verification_id": vObj, "version_id": ver, "state": "excluded_by_scope"},
					map[string]any{"kind": "verification_expectation", "verification_id": vEmpty, "version_id": ver, "state": "excluded_by_scope"},
					map[string]any{"kind": "verification_expectation", "verification_id": vInline, "version_id": ver, "state": "excluded_by_scope"},
				},
			}},
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsOut}, "/out", "")
		Expect(err).NotTo(HaveOccurred())

		// Opt-in: included object-ref + inline expectations verify, and corrupting the object fails
		fsIn := memfs.New()
		buildMemExport(fsIn, "/in", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID: doc,
				VersionID:  ver,
				Files:      map[string]string{"hello.html": "<html>hello</html>"},
				Objects:    map[string][]byte{excerptHash: excerptBytes},
				Dependencies: []any{
					map[string]any{"kind": "verification_expectation", "verification_id": vObj, "version_id": ver, "state": "included", "sha256": excerptHash, "bytes": len(excerptBytes)},
					map[string]any{"kind": "verification_expectation", "verification_id": vEmpty, "version_id": ver, "state": "included", "sha256": testSHA256Bytes(emptyBytes), "bytes": 0, "inline_base64": emptyBytes},
					map[string]any{"kind": "verification_expectation", "verification_id": vInline, "version_id": ver, "state": "included", "sha256": testSHA256Bytes(inlineBytes), "bytes": len(inlineBytes), "inline_base64": inlineBytes},
				},
			}},
		})
		_, err = VerifyExportFS(ctx, memExportFS{fs: fsIn}, "/in", "")
		Expect(err).NotTo(HaveOccurred())

		objPath := path.Join("/in", "metadata", "versions", ver, "objects", excerptHash)
		Expect(fsIn.WriteFile(objPath, []byte("corrupt opted excerpt"), 0600)).To(Succeed())
		_, err = VerifyExportFS(ctx, memExportFS{fs: fsIn}, "/in", "")
		Expect(err).To(HaveOccurred())
	})

	It("CR1 G4 exports full annotation history after cross-version reattachment", func() {
		ctx := context.Background()
		fsys := memfs.New()
		owner, doc, verA, verB := testUUID(40), testUUID(41), testUUID(42), testUUID(43)
		noteID, ctxA, ctxB, actorID, op1, op2 := testUUID(44), testUUID(45), testUUID(46), testUUID(47), testUUID(48), testUUID(49)
		page := "hello.html"
		body := "history on A"
		ts := "2026-11-20T00:00:00Z"
		ctxABytes := []byte(`{"phase":"A"}`)
		ctxBBytes := []byte(`{"phase":"B"}`)

		origAnchor := domain.AnnotationAnchor{VersionID: verA, PagePath: &page}
		reattached := domain.AnnotationAnchor{VersionID: verB, PagePath: &page}
		rev1 := domain.Annotation{
			ID: noteID, DocumentID: doc, OriginalAnchor: origAnchor, Anchor: origAnchor,
			Body: &body, ContextRef: &ctxA, CreatedAt: ts, UpdatedAt: ts, Revision: 1,
			Action: "create", ActorSession: actorID, OperationID: op1,
		}
		rev2 := domain.Annotation{
			ID: noteID, DocumentID: doc, OriginalAnchor: origAnchor, Anchor: reattached,
			Body: &body, ContextRef: &ctxB, CreatedAt: ts, UpdatedAt: ts, Revision: 2,
			Action: "reattach", ActorSession: actorID, OperationID: op2,
		}

		// Exporting only verB carries both revisions (rev1 anchored on outside verA + rev2 on selected verB)
		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID: doc,
				VersionID:  verB,
				Files:      map[string]string{"hello.html": "<html>version B</html>"},
				Objects: map[string][]byte{
					testSHA256Bytes(ctxABytes): ctxABytes,
					testSHA256Bytes(ctxBBytes): ctxBBytes,
				},
				Records: []any{
					memContextRow(ctxA, verA, &page, "application/json", ctxABytes),
					memContextRow(ctxB, verB, &page, "application/json", ctxBBytes),
					memNoteRow(owner, verB, rev1),
					memNoteRow(owner, verB, rev2),
				},
				Dependencies: []any{
					memNoteAnchorDep(doc, verA, &page, nil, "excluded_by_scope"),
					memNoteAnchorDep(doc, verB, &page, nil, "included"),
				},
			}},
		})
		out, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())
		Expect(out["valid"]).To(BeTrue())
	})

	It("CR1 G4 complete retained A B C identity closure preserves object bytes deletion and outside payload anchors", func() {
		ctx := context.Background()
		owner, doc := testUUID(50), testUUID(51)
		verA, verB, verC := testUUID(52), testUUID(53), testUUID(54)
		noteID, actorID := testUUID(55), testUUID(56)
		ctxA, ctxB, ctxC := testUUID(57), testUUID(58), testUUID(59)
		page := "hello.html"
		ts := "2026-11-20T00:00:00Z"
		delTS := "2026-11-20T01:00:00Z"

		bodyABytes := []byte("object body A")
		bodyBBytes := []byte("object body B")
		ctxABytes := []byte(`{"phase":"A"}`)
		ctxBBytes := []byte(`{"phase":"B-move"}`)
		ctxCBytes := []byte(`{"phase":"C"}`)

		objA := domain.Object{Hash: testSHA256Bytes(bodyABytes), Size: int64(len(bodyABytes)), State: "ready"}
		objB := domain.Object{Hash: testSHA256Bytes(bodyBBytes), Size: int64(len(bodyBBytes)), State: "ready"}
		anchorA := domain.AnnotationAnchor{VersionID: verA, PagePath: &page, PageQuery: "a=1", PageFragment: "A"}
		anchorB := domain.AnnotationAnchor{VersionID: verB, PagePath: &page, PageQuery: "b=2", PageFragment: "B"}
		anchorC := domain.AnnotationAnchor{VersionID: verC, PagePath: &page}

		revs := []domain.Annotation{
			{ID: noteID, DocumentID: doc, OriginalAnchor: anchorA, Anchor: anchorA, BodyObject: &objA, ContextRef: &ctxA, CreatedAt: ts, UpdatedAt: ts, Revision: 1, Action: "create", ActorSession: actorID, OperationID: testUUID(60)},
			{ID: noteID, DocumentID: doc, OriginalAnchor: anchorA, Anchor: anchorB, BodyObject: &objA, ContextRef: &ctxB, CreatedAt: ts, UpdatedAt: ts, Revision: 2, Action: "reattach", ActorSession: actorID, OperationID: testUUID(61)},
			{ID: noteID, DocumentID: doc, OriginalAnchor: anchorA, Anchor: anchorB, BodyObject: &objB, ContextRef: &ctxB, CreatedAt: ts, UpdatedAt: ts, Revision: 3, Action: "edit", ActorSession: actorID, OperationID: testUUID(62)},
			{ID: noteID, DocumentID: doc, OriginalAnchor: anchorA, Anchor: anchorC, BodyObject: &objB, ContextRef: &ctxC, CreatedAt: ts, UpdatedAt: ts, Revision: 4, Action: "reattach", ActorSession: actorID, OperationID: testUUID(63)},
			{ID: noteID, DocumentID: doc, OriginalAnchor: anchorA, Anchor: anchorC, DeletedAt: &delTS, CreatedAt: ts, UpdatedAt: delTS, Revision: 5, Action: "delete", ActorSession: actorID, OperationID: testUUID(64)},
		}
		allObjects := map[string][]byte{
			objA.Hash:                  bodyABytes,
			objB.Hash:                  bodyBBytes,
			testSHA256Bytes(ctxABytes): ctxABytes,
			testSHA256Bytes(ctxBBytes): ctxBBytes,
			testSHA256Bytes(ctxCBytes): ctxCBytes,
		}
		buildRecords := func(bucketVer string) []any {
			rows := []any{
				memContextRow(ctxA, verA, &page, "application/json", ctxABytes),
				memContextRow(ctxB, verB, &page, "application/json", ctxBBytes),
				memContextRow(ctxC, verC, &page, "application/json", ctxCBytes),
			}
			for _, r := range revs {
				rows = append(rows, memNoteRow(owner, bucketVer, r))
			}
			return rows
		}
		depState := func(target string, selected map[string]bool) string {
			if selected[target] {
				return "included"
			}
			return "excluded_by_scope"
		}
		buildDeps := func(selected map[string]bool) []any {
			return []any{
				memNoteAnchorDep(doc, verA, &page, nil, depState(verA, selected)),
				memNoteAnchorDep(doc, verB, &page, nil, depState(verB, selected)),
				memNoteAnchorDep(doc, verC, &page, nil, depState(verC, selected)),
			}
		}

		// Verify single-version (A, B history-only, C) and all-3-version exports across directory and ZIP
		for _, format := range []string{"directory", "zip"} {
			for _, mode := range []string{"A", "B", "C", "all"} {
				fsys := memfs.New()
				var vers []memExportVersionSpec
				switch mode {
				case "A":
					sel := map[string]bool{verA: true}
					vers = []memExportVersionSpec{{DocumentID: doc, VersionID: verA, Files: map[string]string{"hello.html": "<html>A</html>"}, Objects: allObjects, Records: buildRecords(verA), Dependencies: buildDeps(sel)}}
				case "B":
					sel := map[string]bool{verB: true}
					vers = []memExportVersionSpec{{DocumentID: doc, VersionID: verB, Files: map[string]string{"hello.html": "<html>B</html>"}, Objects: allObjects, Records: buildRecords(verB), Dependencies: buildDeps(sel)}}
				case "C":
					sel := map[string]bool{verC: true}
					vers = []memExportVersionSpec{{DocumentID: doc, VersionID: verC, Files: map[string]string{"hello.html": "<html>C</html>"}, Objects: allObjects, Records: buildRecords(verC), Dependencies: buildDeps(sel)}}
				case "all":
					sel := map[string]bool{verA: true, verB: true, verC: true}
					vers = []memExportVersionSpec{
						{DocumentID: doc, VersionID: verA, Files: map[string]string{"hello.html": "<html>A</html>"}, Objects: allObjects, Records: buildRecords(verA), Dependencies: buildDeps(sel)},
						{DocumentID: doc, VersionID: verB, Files: map[string]string{"hello.html": "<html>B</html>"}, Objects: allObjects, Records: buildRecords(verB), Dependencies: buildDeps(sel)},
						{DocumentID: doc, VersionID: verC, Files: map[string]string{"hello.html": "<html>C</html>"}, Objects: allObjects, Records: buildRecords(verC), Dependencies: buildDeps(sel)},
					}
				}
				dest := "/export-" + format + "-" + mode
				buildMemExport(fsys, dest, "", memExportLayout{Format: format, Versions: vers})
				out, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, dest, "")
				Expect(err).NotTo(HaveOccurred(), format+"/"+mode)
				Expect(out["versions"]).To(Equal(len(vers)))
			}
		}
	})

	It("CR1 G3 refuses a foreign valid recovered export via exportOutputIdentityFS", func() {
		ctx := context.Background()
		fsys := memfs.New()
		doc, ver1, ver2 := testUUID(70), testUUID(71), testUUID(72)

		buildMemExport(fsys, "/foreign", "", memExportLayout{
			Format:   "directory",
			Versions: []memExportVersionSpec{{DocumentID: doc, VersionID: ver1, Files: map[string]string{"hello.html": "<html>first</html>"}}},
		})
		buildMemExport(fsys, "/expected", "", memExportLayout{
			Format:   "directory",
			Versions: []memExportVersionSpec{{DocumentID: doc, VersionID: ver2, Files: map[string]string{"hello.html": "<html>different frozen output</html>"}}},
		})

		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/foreign", "")
		Expect(err).NotTo(HaveOccurred())
		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/expected", "")
		Expect(err).NotTo(HaveOccurred())

		idForeign, err := exportOutputIdentityFS(ctx, memExportFS{fs: fsys}, "/foreign")
		Expect(err).NotTo(HaveOccurred())
		idExpected, err := exportOutputIdentityFS(ctx, memExportFS{fs: fsys}, "/expected")
		Expect(err).NotTo(HaveOccurred())
		Expect(idForeign).NotTo(Equal(idExpected))
	})

	It("CR1 G3 frozen output binding covers directory ZIP plain and separate two-output recovery", func() {
		ctx := context.Background()
		doc, ver1, ver2 := testUUID(73), testUUID(74), testUUID(75)

		for _, format := range []string{"directory", "zip"} {
			for _, layout := range []string{"embedded", "separate", "plain"} {
				fsys := memfs.New()
				separate := layout == "separate" || layout == "plain"
				plain := layout == "plain"
				buildMemExport(fsys, "/a", "/a-meta", memExportLayout{
					Format:   format,
					Separate: separate,
					Versions: []memExportVersionSpec{{DocumentID: doc, VersionID: ver1, Files: map[string]string{"hello.html": "<html>A</html>"}, Plain: plain}},
				})
				buildMemExport(fsys, "/b", "/b-meta", memExportLayout{
					Format:   format,
					Separate: separate,
					Versions: []memExportVersionSpec{{DocumentID: doc, VersionID: ver2, Files: map[string]string{"hello.html": "<html>B</html>"}, Plain: plain}},
				})
				idxA, idxB := "", ""
				if separate {
					idxA, idxB = "/a-meta/export-index.json", "/b-meta/export-index.json"
				}
				_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/a", idxA)
				Expect(err).NotTo(HaveOccurred(), format+"/"+layout)
				_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/b", idxB)
				Expect(err).NotTo(HaveOccurred(), format+"/"+layout)

				idA, err := exportOutputIdentityFS(ctx, memExportFS{fs: fsys}, "/a")
				Expect(err).NotTo(HaveOccurred())
				idB, err := exportOutputIdentityFS(ctx, memExportFS{fs: fsys}, "/b")
				Expect(err).NotTo(HaveOccurred())
				Expect(idA).NotTo(Equal(idB), format+"/"+layout)

				if separate {
					metaIDA, err := exportOutputIdentityFS(ctx, memExportFS{fs: fsys}, "/a-meta")
					Expect(err).NotTo(HaveOccurred())
					metaIDB, err := exportOutputIdentityFS(ctx, memExportFS{fs: fsys}, "/b-meta")
					Expect(err).NotTo(HaveOccurred())
					Expect(metaIDA).NotTo(Equal(metaIDB))
				}
			}
		}
	})

	It("CR1 G3 recovery refuses extra output bytes outside the index-bound payload roots", func() {
		ctx := context.Background()
		fsys := memfs.New()
		doc, ver := testUUID(76), testUUID(77)

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format:   "directory",
			Versions: []memExportVersionSpec{{DocumentID: doc, VersionID: ver, Files: map[string]string{"hello.html": "<html>clean</html>"}}},
		})
		cleanID, err := exportOutputIdentityFS(ctx, memExportFS{fs: fsys}, "/export")
		Expect(err).NotTo(HaveOccurred())

		Expect(fsys.WriteFile("/export/unselected-private-data", []byte("not in the frozen formatted output"), 0600)).To(Succeed())
		// Ordinary inventory verifier alone accepts an unreferenced sibling outside payload/;
		// exportOutputIdentityFS detects the extra bytes and diverges from the frozen binding.
		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())
		dirtyID, err := exportOutputIdentityFS(ctx, memExportFS{fs: fsys}, "/export")
		Expect(err).NotTo(HaveOccurred())
		Expect(dirtyID).NotTo(Equal(cleanID))
	})

	It("CR1 G3 partial sidecar mutation alters separate metadata output identity", func() {
		ctx := context.Background()
		fsys := memfs.New()
		doc, ver := testUUID(78), testUUID(79)

		buildMemExport(fsys, "/payload", "/meta", memExportLayout{
			Format:   "directory",
			Separate: true,
			Versions: []memExportVersionSpec{{DocumentID: doc, VersionID: ver, Files: map[string]string{"hello.html": "<html>sidecar</html>"}}},
		})
		beforeID, err := exportOutputIdentityFS(ctx, memExportFS{fs: fsys}, "/meta")
		Expect(err).NotTo(HaveOccurred())

		raw, err := fsys.ReadFile("/meta/export-index.json")
		Expect(err).NotTo(HaveOccurred())
		Expect(fsys.WriteFile("/meta/export-index.json", append(raw, ' '), 0600)).To(Succeed())

		// Trailing whitespace keeps JSON parseable, but frozen output identity diverges.
		afterID, err := exportOutputIdentityFS(ctx, memExportFS{fs: fsys}, "/meta")
		Expect(err).NotTo(HaveOccurred())
		Expect(afterID).NotTo(Equal(beforeID))
	})
})
