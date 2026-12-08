package foundation

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

var _ = Describe("CR3 G5 VerifyExport semantic tamper corpus", Label("unit"), func() {
	DescribeTable("CR3 G5 effective selected source digest binds verified payload", func(mode string) {
		ctx := context.Background()
		fsys := memfs.New()
		doc, ver := testUUID(201), testUUID(202)

		source := map[string]any{
			"id":              "src",
			"kind":            "snapshot",
			"retention_mode":  "selected_snapshot",
			"asset_path":      "hello.html",
			"snapshot_sha256": testSHA256("payload"),
		}
		if mode != "fallback" {
			source["bytes_sha256"] = testSHA256("payload")
			// Explicit byte hash takes precedence over snapshot identity.
			source["snapshot_sha256"] = testSHA256("different snapshot identity")
		}

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID: doc,
				VersionID:  ver,
				Files:      map[string]string{"hello.html": "payload"},
				Symlinks:   map[string]string{"alias": "hello.html"},
				Dependencies: []any{map[string]any{
					"kind":       "source",
					"source_id":  "src",
					"version_id": ver,
					"state":      "included",
					"source":     source,
				}},
			}},
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())
		if mode == "precedence" {
			return
		}

		memRewriteExportRowsChecked(fsys, "/export", "directory", ver, "dependencies", func(r map[string]any) bool {
			if r["kind"] != "source" {
				return false
			}
			field := "bytes_sha256"
			if mode == "fallback" {
				field = "snapshot_sha256"
			}
			r["source"].(map[string]any)[field] = testSHA256("wrong bytes")
			return true
		})
		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).To(HaveOccurred())
	},
		Entry("explicit mismatch", "explicit"),
		Entry("fallback mismatch", "fallback"),
		Entry("explicit precedence positive", "precedence"),
	)

	DescribeTable("CR3 G5 selected Note pages join exact payload authority", func(which, page string) {
		ctx := context.Background()
		fsys := memfs.New()
		owner, doc, ver := testUUID(210), testUUID(211), testUUID(212)
		noteID, ctxID, actorID, op1, op2 := testUUID(213), testUUID(214), testUUID(215), testUUID(216), testUUID(217)
		origPage, body, ts := "hello.html", "first", "2026-11-20T00:00:00Z"
		ctxBytes := []byte(`{"note":1}`)

		anchor := domain.AnnotationAnchor{VersionID: ver, PagePath: &origPage}
		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID: doc,
				VersionID:  ver,
				Files:      map[string]string{"hello.html": "<html>note</html>", "asset.txt": "ordinary payload", "dir/child.html": "child"},
				Symlinks:   map[string]string{"alias.html": "hello.html"},
				Objects:    map[string][]byte{testSHA256Bytes(ctxBytes): ctxBytes},
				Records: []any{
					memContextRow(ctxID, ver, &origPage, "application/json", ctxBytes),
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
				},
				Dependencies: []any{memNoteAnchorDep(doc, ver, &origPage, nil, "included")},
			}},
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())

		memRewriteExportRowsChecked(fsys, "/export", "directory", ver, "records", func(r map[string]any) bool {
			v := r["value"].(map[string]any)
			if r["kind"] == "context" && which == "history" {
				v["page_path"] = page
				return true
			}
			if r["kind"] != "notes" {
				return false
			}
			if which == "history" && v["revision"].(float64) != 1 || which == "current" && v["revision"].(float64) != 2 {
				return false
			}
			field := "anchor"
			if which == "original" {
				field = "original_anchor"
			}
			v[field].(map[string]any)["page_path"] = page
			return true
		})
		memAddNoteDependency(fsys, "/export", "directory", ver, page)

		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).To(HaveOccurred())
	},
		Entry("current missing", "current", "missing.html"),
		Entry("original missing", "original", "missing.html"),
		Entry("retained history missing", "history", "missing.html"),
		Entry("ordinary non HTML", "current", "asset.txt"),
		Entry("directory", "current", "dir"),
		Entry("noncanonical symlink", "current", "alias.html"),
	)

	DescribeTable("CR3 G5 stored reader pages remain canonical HTML", func(kind string) {
		ctx := context.Background()
		fsys := memfs.New()
		owner, doc, ver := testUUID(220), testUUID(221), testUUID(222)

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID: doc,
				VersionID:  ver,
				Files:      map[string]string{"hello.html": "<html>reader</html>", "asset.txt": "ordinary payload"},
				Symlinks:   map[string]string{"alias": "hello.html"},
				Records: []any{
					map[string]any{
						"kind": "reader", "owner_id": owner, "version_id": ver,
						"value": map[string]any{
							"kind": "reader_preference", "resource_id": owner + "/" + ver, "revision": 1,
							"value": map[string]any{"default_page": "hello.html"},
						},
					},
				},
			}},
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())

		memRewriteExportRowsChecked(fsys, "/export", "directory", ver, "records", func(r map[string]any) bool {
			if r["kind"] != "reader" {
				return false
			}
			v := r["value"].(map[string]any)
			if v["kind"] != "reader_preference" {
				return false
			}
			v["value"].(map[string]any)["default_page"] = kind
			return true
		})

		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).To(HaveOccurred())
	},
		Entry("non HTML file", "asset.txt"),
		Entry("symlink", "alias"),
	)

	DescribeTable("CR3 G5 authored wrong-document reference remains exact and unavailable", func(mode, format string) {
		ctx := context.Background()
		fsys := memfs.New()
		owner, targetDoc, targetVer, sourceDoc, sourceVer := testUUID(230), testUUID(231), testUUID(232), testUUID(233), testUUID(234)

		refDoc := testUUID(235) // wrong document by default
		refVer := targetVer
		expected := "unavailable"
		includeTarget := true
		switch mode {
		case "selected":
			// wrong doc, selected version -> unavailable
		case "outside":
			includeTarget = false
			expected = "unavailable"
		case "purged":
			includeTarget = false
			expected = "unavailable"
		case "unknown":
			includeTarget = false
			refVer = testUUID(236)
			expected = "unavailable"
		case "matching":
			refDoc = targetDoc
			expected = "included"
		case "matching_outside":
			refDoc = targetDoc
			includeTarget = false
			expected = "excluded_by_scope"
		case "matching_purged":
			refDoc = targetDoc
			includeTarget = false
			expected = "tombstoned"
		}

		missingPage := "missing.html"
		region := "unproved"
		declaration := map[string]any{
			"id":          "wrong-target",
			"document_id": refDoc,
			"version_id":  refVer,
			"page_path":   missingPage,
			"region_id":   region,
			"resolution":  "resolved",
			"from":        map[string]any{"page_path": "unproved-source.html", "region_id": nil},
		}

		sourceSpec := memExportVersionSpec{
			DocumentID: sourceDoc,
			VersionID:  sourceVer,
			Files:      map[string]string{"hello.html": "<html>authored reference</html>"},
			Symlinks:   map[string]string{"alias": "hello.html"},
			Records: []any{
				map[string]any{
					"kind": "references", "owner_id": owner, "version_id": sourceVer,
					"value": map[string]any{
						"from_version_id":       sourceVer,
						"metadata_reference_id": "wrong-target",
						"authored":              declaration,
					},
				},
			},
			Dependencies: []any{
				map[string]any{
					"kind":        "reference",
					"document_id": refDoc,
					"version_id":  refVer,
					"page_path":   &missingPage,
					"region_id":   &region,
					"state":       expected,
				},
			},
		}

		vers := []memExportVersionSpec{sourceSpec}
		if includeTarget {
			vers = append([]memExportVersionSpec{{
				DocumentID: targetDoc,
				VersionID:  targetVer,
				Files:      map[string]string{"hello.html": "<html>target</html>"},
			}}, vers...)
		}

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format:   format,
			Versions: vers,
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())

		// For wrong selected directory, claiming state="included" for wrong document must fail!
		if mode == "selected" && format == "directory" {
			memRewriteExportRowsChecked(fsys, "/export", "directory", sourceVer, "dependencies", func(r map[string]any) bool {
				r["state"] = "included"
				return true
			})
			_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
			Expect(err).To(HaveOccurred())
		}
	},
		Entry("wrong selected directory", "selected", "directory"),
		Entry("wrong selected ZIP", "selected", "zip"),
		Entry("wrong excluded tuple", "outside", "directory"),
		Entry("wrong purged tuple", "purged", "directory"),
		Entry("unknown tuple", "unknown", "directory"),
		Entry("exact selected unresolved page", "matching", "directory"),
		Entry("exact excluded tuple", "matching_outside", "directory"),
		Entry("exact purged tuple", "matching_purged", "directory"),
	)

	It("CR3 G5 forward selected Note pages use their target version root", func() {
		ctx := context.Background()
		fsys := memfs.New()
		owner, doc, first, second := testUUID(240), testUUID(241), testUUID(242), testUUID(243)
		noteID, actorID, op1, op2 := testUUID(244), testUUID(245), testUUID(246), testUUID(247)
		page, other, body, ts := "hello.html", "b.html", "first", "2026-11-20T00:00:00Z"

		origAnchor := domain.AnnotationAnchor{VersionID: first, PagePath: &page}
		reattached := domain.AnnotationAnchor{VersionID: second, PagePath: &other}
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
			memNoteAnchorDep(doc, first, &page, nil, "included"),
			memNoteAnchorDep(doc, second, &other, nil, "included"),
		}

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{
				{DocumentID: doc, VersionID: first, Files: map[string]string{"hello.html": "<html>first</html>"}, Records: []any{memNoteRow(owner, first, rev1), memNoteRow(owner, first, rev2)}, Dependencies: deps},
				{DocumentID: doc, VersionID: second, Files: map[string]string{"b.html": "<html>second</html>"}, Symlinks: map[string]string{"alias": "b.html"}, Records: []any{memNoteRow(owner, second, rev1), memNoteRow(owner, second, rev2)}, Dependencies: deps},
			},
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())

		// Claiming first's page ("hello.html") on target version second (which only has "b.html") must fail!
		for _, bucket := range []string{first, second} {
			memRewriteExportRowsChecked(fsys, "/export", "directory", bucket, "records", func(r map[string]any) bool {
				if r["kind"] != "notes" {
					return false
				}
				anchor := r["value"].(map[string]any)["anchor"].(map[string]any)
				if anchor["version_id"] != second {
					return false
				}
				anchor["page_path"] = page
				return true
			})
			memAddNoteDependency(fsys, "/export", "directory", bucket, page, second)
		}

		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).To(HaveOccurred())
	})
})
