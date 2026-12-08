package foundation

import (
	"context"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

var _ = Describe("CR2 G5 VerifyExport semantic tamper corpus", Label("unit"), func() {
	DescribeTable("CR2 G5 Review declared semantic corpus", func(mode string) {
		ctx := context.Background()
		fsys := memfs.New()
		owner, doc, ver, evID, opID := testUUID(101), testUUID(102), testUUID(103), testUUID(104), testUUID(105)
		ts := "2026-11-20T00:00:00Z"

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID: doc,
				VersionID:  ver,
				Files:      map[string]string{"hello.html": "<html>review</html>"},
				Records: []any{
					memReviewEventRow(owner, ver, evID, "complete", "unreviewed", "reviewed", opID),
					memReviewStateRow(owner, ver, "reviewed", &ts, 1, 1),
				},
			}},
		})

		memRewriteExportRowsChecked(fsys, "/export", "directory", ver, "records", func(r map[string]any) bool {
			if r["kind"] != "review" {
				return false
			}
			v := r["value"].(map[string]any)
			_, event := v["event_id"]
			if event {
				switch mode {
				case "action":
					v["action"] = "unknown"
				case "old":
					v["old_state"] = "unknown"
				case "new":
					v["new_state"] = "unknown"
				case "transition":
					v["action"] = "reopen"
					v["old_state"] = "unreviewed"
					v["new_state"] = "reviewing"
				case "noop":
					v["old_state"] = "reviewed"
				default:
					return false
				}
			} else {
				switch mode {
				case "missing_stamp":
					v["reviewed_at"] = nil
				case "extra_stamp":
					v["state"] = "reviewing"
				default:
					return false
				}
			}
			return true
		})

		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).To(HaveOccurred(), mode)
	},
		Entry("action enum", "action"),
		Entry("old enum", "old"),
		Entry("new enum", "new"),
		Entry("effective transition", "transition"),
		Entry("no no-op event", "noop"),
		Entry("reviewed stamp", "missing_stamp"),
		Entry("other state stamp", "extra_stamp"),
	)

	It("CR2 G5 selected Note anchors cannot select another document with matching context", func() {
		ctx := context.Background()
		fsys := memfs.New()
		owner, doc1, ver1, doc2, ver2 := testUUID(110), testUUID(111), testUUID(112), testUUID(113), testUUID(114)
		noteID, ctxID, actorID, opID := testUUID(115), testUUID(116), testUUID(117), testUUID(118)
		page, body, ts := "hello.html", "note", "2026-11-20T00:00:00Z"
		ctxBytes := []byte(`{"ctx":true}`)

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{
				{
					DocumentID: doc1,
					VersionID:  ver1,
					Files:      map[string]string{"hello.html": "<html>first</html>"},
					Objects:    map[string][]byte{testSHA256Bytes(ctxBytes): ctxBytes},
					Records: []any{
						memContextRow(ctxID, ver1, &page, "application/json", ctxBytes),
						memNoteRow(owner, ver1, domain.Annotation{
							ID: noteID, DocumentID: doc1,
							OriginalAnchor: domain.AnnotationAnchor{VersionID: ver1, PagePath: &page},
							Anchor:         domain.AnnotationAnchor{VersionID: ver1, PagePath: &page},
							Body:           &body, ContextRef: &ctxID, CreatedAt: ts, UpdatedAt: ts,
							Revision: 1, Action: "create", ActorSession: actorID, OperationID: opID,
						}),
					},
					Dependencies: []any{memNoteAnchorDep(doc1, ver1, &page, nil, "included")},
				},
				{
					DocumentID: doc2,
					VersionID:  ver2,
					Files:      map[string]string{"hello.html": "<html>other document</html>"},
				},
			},
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())

		// Repoint note + context + dependency to ver2 (which belongs to doc2)
		memRewriteExportRowsChecked(fsys, "/export", "directory", ver1, "records", func(r map[string]any) bool {
			v := r["value"].(map[string]any)
			switch r["kind"] {
			case "notes":
				v["anchor"].(map[string]any)["version_id"] = ver2
				v["original_anchor"].(map[string]any)["version_id"] = ver2
				return true
			case "context":
				v["version_id"] = ver2
				return true
			}
			return false
		})
		memRewriteExportRowsChecked(fsys, "/export", "directory", ver1, "dependencies", func(r map[string]any) bool {
			if r["kind"] == "note_anchor" {
				r["version_id"] = ver2
				return true
			}
			return false
		})

		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).To(HaveOccurred())
	})

	It("CR2 G5 declared dependency membership and document relationships use the entire index", func() {
		ctx := context.Background()
		owner, doc, ver := testUUID(120), testUUID(121), testUUID(122)
		noteID, actorID, opID := testUUID(123), testUUID(124), testUUID(125)
		page, body, ts := "hello.html", "note", "2026-11-20T00:00:00Z"

		for _, mode := range []string{"selected_wrong_document", "selected_excluded", "outside_included"} {
			fsys := memfs.New()
			buildMemExport(fsys, "/export", "", memExportLayout{
				Format: "directory",
				Versions: []memExportVersionSpec{{
					DocumentID: doc,
					VersionID:  ver,
					Files:      map[string]string{"hello.html": "<html>note</html>"},
					Records: []any{
						memNoteRow(owner, ver, domain.Annotation{
							ID: noteID, DocumentID: doc,
							OriginalAnchor: domain.AnnotationAnchor{VersionID: ver, PagePath: &page},
							Anchor:         domain.AnnotationAnchor{VersionID: ver, PagePath: &page},
							Body:           &body, CreatedAt: ts, UpdatedAt: ts,
							Revision: 1, Action: "create", ActorSession: actorID, OperationID: opID,
						}),
					},
					Dependencies: []any{memNoteAnchorDep(doc, ver, &page, nil, "included")},
				}},
			})
			memRewriteExportRowsChecked(fsys, "/export", "directory", ver, "dependencies", func(r map[string]any) bool {
				if r["kind"] != "note_anchor" {
					return false
				}
				switch mode {
				case "selected_wrong_document":
					r["document_id"] = testUUID(999)
				case "selected_excluded":
					r["state"] = "excluded_by_scope"
				case "outside_included":
					r["version_id"] = testUUID(998)
				}
				return true
			})
			_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
			Expect(err).To(HaveOccurred(), mode)
		}
	})

	It("CR2 G5 legitimate Review effective transitions and all current states verify without weakening history", func() {
		ctx := context.Background()
		owner, doc, ver := testUUID(130), testUUID(131), testUUID(132)
		ts := "2026-11-20T00:00:00Z"

		steps := []struct {
			action, oldState, newState string
			reviewedAt                 *string
		}{
			{"start", "unreviewed", "reviewing", nil},
			{"complete", "reviewing", "reviewed", &ts},
			{"reopen", "reviewed", "reviewing", nil},
			{"clear", "reviewing", "unreviewed", nil},
			{"complete", "unreviewed", "reviewed", &ts},
			{"clear", "reviewed", "unreviewed", nil},
		}

		var history []any
		for i, st := range steps {
			history = append(history, memReviewEventRow(owner, ver, testUUID(140+i), st.action, st.oldState, st.newState, testUUID(160+i)))
			records := append([]any{}, history...)
			records = append(records, memReviewStateRow(owner, ver, st.newState, st.reviewedAt, int64(i+1), int64(i+1)))

			fsys := memfs.New()
			buildMemExport(fsys, "/export", "", memExportLayout{
				Format: "directory",
				Versions: []memExportVersionSpec{{
					DocumentID: doc,
					VersionID:  ver,
					Files:      map[string]string{"hello.html": "<html>review</html>"},
					Records:    records,
				}},
			})
			_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
			Expect(err).NotTo(HaveOccurred(), st.action)
		}
	})

	DescribeTable("CR2 G5 source dependency preserves its declared local identity and payload state", func(mode string) {
		ctx := context.Background()
		fsys := memfs.New()
		doc, ver := testUUID(170), testUUID(171)

		src := map[string]any{
			"id":              "src",
			"kind":            "snapshot",
			"retention_mode":  "reference_only",
			"snapshot_sha256": testSHA256("source snapshot"),
			"asset_path":      "hello.html",
		}
		if mode == "revision_case" {
			src = map[string]any{
				"id":             "src",
				"kind":           "git",
				"retention_mode": "reference_only",
				"repo_id":        "77777777-7777-4777-8777-777777777777",
				"object_format":  "sha1",
				"exact_revision": strings.Repeat("a", 40),
			}
		}

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID: doc,
				VersionID:  ver,
				Files:      map[string]string{"hello.html": "source payload"},
				Dependencies: []any{map[string]any{
					"kind":       "source",
					"source_id":  "src",
					"version_id": ver,
					"state":      "external_reference",
					"source":     src,
				}},
			}},
		})
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())

		memRewriteExportRowsChecked(fsys, "/export", "directory", ver, "dependencies", func(r map[string]any) bool {
			if r["kind"] != "source" {
				return false
			}
			switch mode {
			case "id":
				r["source"].(map[string]any)["id"] = "other"
			case "kind":
				r["source"].(map[string]any)["kind"] = "unknown"
			case "state":
				r["state"] = "included"
			case "snapshot_case":
				v := r["source"].(map[string]any)
				v["snapshot_sha256"] = strings.ToUpper(v["snapshot_sha256"].(string))
			case "revision_case":
				v := r["source"].(map[string]any)
				v["exact_revision"] = strings.ToUpper(v["exact_revision"].(string))
			}
			return true
		})

		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).To(HaveOccurred(), mode)
	},
		Entry("inner local identity", "id"),
		Entry("declared kind", "kind"),
		Entry("reference only state", "state"),
		Entry("uppercase snapshot hash", "snapshot_case"),
		Entry("uppercase Git revision", "revision_case"),
	)

	DescribeTable("CR2 G5 whole-version navigation and deleted Note null coupling", func(mode string) {
		ctx := context.Background()
		fsys := memfs.New()
		owner, doc, ver := testUUID(180), testUUID(181), testUUID(182)
		noteID, ctxID, actorID, op1, op2 := testUUID(183), testUUID(184), testUUID(185), testUUID(186), testUUID(187)
		body, selText := "retained history", "saved text"
		ts, delTS := "2026-11-20T00:00:00Z", "2026-11-20T01:00:00Z"
		ctxBytes := []byte(`{"whole":true}`)
		ctxObj := domain.Object{Hash: testSHA256Bytes(ctxBytes), Size: int64(len(ctxBytes)), State: "ready"}

		wholeAnchor := domain.AnnotationAnchor{VersionID: ver}
		records := []any{
			memContextRow(ctxID, ver, nil, "application/json", ctxBytes),
			memNoteRow(owner, ver, domain.Annotation{
				ID: noteID, DocumentID: doc,
				OriginalAnchor: wholeAnchor, Anchor: wholeAnchor,
				Body: &body, SelectedText: &selText, ContextRef: &ctxID,
				CreatedAt: ts, UpdatedAt: ts, Revision: 1,
				Action: "create", ActorSession: actorID, OperationID: op1,
			}),
		}
		if strings.HasPrefix(mode, "deleted_") {
			records = append(records, memNoteRow(owner, ver, domain.Annotation{
				ID: noteID, DocumentID: doc,
				OriginalAnchor: wholeAnchor, Anchor: wholeAnchor,
				DeletedAt: &delTS, CreatedAt: ts, UpdatedAt: delTS, Revision: 2,
				Action: "delete", ActorSession: actorID, OperationID: op2,
			}))
		}

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID:   doc,
				VersionID:    ver,
				Files:        map[string]string{"hello.html": "<html>whole</html>"},
				Objects:      map[string][]byte{ctxObj.Hash: ctxBytes},
				Records:      records,
				Dependencies: []any{memNoteAnchorDep(doc, ver, nil, nil, "included")},
			}},
		})
		// Baseline whole-version & permitted deletion history verify cleanly.
		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).NotTo(HaveOccurred())

		memRewriteExportRowsChecked(fsys, "/export", "directory", ver, "records", func(row map[string]any) bool {
			if row["kind"] != "notes" {
				return false
			}
			v := row["value"].(map[string]any)
			if strings.HasPrefix(mode, "deleted_") && v["deleted_at"] == nil {
				return false
			}
			switch mode {
			case "current_query":
				v["anchor"].(map[string]any)["page_query"] = "unexpected=1"
			case "original_fragment":
				v["original_anchor"].(map[string]any)["page_fragment"] = "unexpected"
			case "deleted_body":
				v["body"] = "revived"
			case "deleted_object":
				v["body_object"] = ctxObj
			case "deleted_context":
				v["context_ref"] = ctxID
			case "deleted_selected":
				v["selected_text"] = "revived"
			case "live_null_body":
				v["body"] = nil
			case "live_action":
				v["action"] = "unknown"
			case "live_actor":
				v["actor_session"] = "invalid"
			case "live_operation":
				v["operation_id"] = "invalid"
			case "live_delete_action":
				v["action"] = "delete"
			}
			return true
		})

		_, err = VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		Expect(err).To(HaveOccurred(), mode)
	},
		Entry("whole current query", "current_query"),
		Entry("whole original fragment", "original_fragment"),
		Entry("tombstone body", "deleted_body"),
		Entry("tombstone body object", "deleted_object"),
		Entry("tombstone saved context", "deleted_context"),
		Entry("tombstone selected text", "deleted_selected"),
		Entry("live body required", "live_null_body"),
		Entry("declared action", "live_action"),
		Entry("declared actor identity", "live_actor"),
		Entry("declared operation identity", "live_operation"),
		Entry("delete action is tombstone", "live_delete_action"),
	)

	DescribeTable("CR2 G5 valid source descriptor variants retain distinct dependency meanings", func(mode string) {
		ctx := context.Background()
		fsys := memfs.New()
		doc, ver := testUUID(190), testUUID(191)

		source := map[string]any{
			"id":              "src",
			"kind":            "snapshot",
			"retention_mode":  "reference_only",
			"snapshot_sha256": testSHA256("source snapshot"),
			"asset_path":      "hello.html",
		}
		state := "external_reference"
		if strings.HasPrefix(mode, "git") {
			source["kind"] = "git"
			delete(source, "snapshot_sha256")
			source["repo_id"] = testUUID(192)
			source["object_format"] = "sha1"
			source["exact_revision"] = strings.Repeat("a", 40)
		}
		if strings.HasSuffix(mode, "included") {
			source["retention_mode"] = "selected_snapshot"
			source["bytes_sha256"] = testSHA256("source payload")
			state = "included"
		}
		if mode == "snapshot_missing" {
			source["retention_mode"] = "selected_snapshot"
			source["asset_path"] = "missing.bin"
			state = "unavailable"
		}

		buildMemExport(fsys, "/export", "", memExportLayout{
			Format: "directory",
			Versions: []memExportVersionSpec{{
				DocumentID: doc,
				VersionID:  ver,
				Files:      map[string]string{"hello.html": "source payload"},
				Dependencies: []any{map[string]any{
					"kind":       "source",
					"source_id":  "src",
					"version_id": ver,
					"state":      state,
					"source":     source,
				}},
			}},
		})

		_, err := VerifyExportFS(ctx, memExportFS{fs: fsys}, "/export", "")
		if mode == "snapshot_missing" {
			Expect(err).To(HaveOccurred())
		} else {
			Expect(err).NotTo(HaveOccurred())
		}
	},
		Entry("reference snapshot", "snapshot_reference"),
		Entry("reference Git", "git_reference"),
		Entry("included snapshot", "snapshot_included"),
		Entry("included Git", "git_included"),
		Entry("missing selected snapshot asset refuses import", "snapshot_missing"),
	)
})
