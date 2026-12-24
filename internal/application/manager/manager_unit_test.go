package manager_test

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appmanager "haeryong.local/haeryong/internal/application/manager"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

var _ = Describe("manager unit behavior", Label("unit"), func() {
	It("exposes the closed 15-tool set with bounded schemas and no owner mutation tools", func() {
		tools := appmanager.ManagerTools()
		names := make([]string, 0, len(tools))
		for _, tool := range tools {
			names = append(names, tool.Name)
		}
		Expect(names).To(ContainElements(
			"search",
			"list_documents",
			"list_versions",
			"list_pages",
			"read_page_region",
			"read_file_lines",
			"list_relations_and_topics",
			"list_backlinks",
			"get_freshness",
			"read_source",
			"list_proposals",
			"propose_relation",
			"propose_topic",
			"propose_text_correction",
			"propose_lifecycle",
		))
		Expect(names).To(HaveLen(15))
		Expect(names).NotTo(ContainElements("publish_draft", "delete_document", "set_review", "purge", "trash_document"))

		proposeTools := map[string]bool{
			"propose_relation":        true,
			"propose_topic":           true,
			"propose_text_correction": true,
			"propose_lifecycle":       true,
		}
		for _, tool := range tools {
			if !proposeTools[tool.Name] {
				continue
			}
			props := tool.InputSchema["properties"].(map[string]any)
			evSchema := props["evidence"].(map[string]any)
			items := evSchema["items"].(map[string]any)
			itemProps := items["properties"].(map[string]any)
			Expect(itemProps).To(HaveKey("kind"))
			Expect(itemProps).To(HaveKey("version_id"))
			Expect(itemProps).To(HaveKey("page_path"))
			Expect(items["additionalProperties"]).To(BeFalse())
		}
	})

	It("canonicalizes args_sha256 independently of JSON key ordering", func() {
		a := domain.HashManagerArgs(json.RawMessage(`{"b":2,"a":1}`))
		b := domain.HashManagerArgs(json.RawMessage(`{ "a" : 1 , "b" : 2 }`))
		c := domain.HashManagerArgs(json.RawMessage(`{"a":1,"b":3}`))
		Expect(a).To(HaveLen(64))
		Expect(a).To(Equal(b))
		Expect(a).NotTo(Equal(c))
	})

	It("enforces pagination and byte limits without reading whole documents", func() {
		ctx := context.Background()
		store := storagetest.New()
		svc := appmanager.New(store, store, nil, nil, nil)

		_, err := svc.ListDocuments(ctx, appmanager.ListDocumentsArgs{Limit: domain.ManagerMaxLimit + 1})
		Expect(err).To(MatchError(domain.ErrInvalidTarget))

		_, err = svc.ReadFileLines(ctx, appmanager.ReadFileLinesArgs{
			VersionID: "v1",
			Path:      "a.html",
			StartLine: 1,
			EndLine:   domain.ManagerMaxLineLimit + 1,
		})
		Expect(err).To(MatchError(domain.ErrInvalidTarget))

		_, err = svc.ReadPageRegion(ctx, appmanager.ReadPageRegionArgs{
			VersionID: "v1",
			PagePath:  "a.html",
			MaxBytes:  domain.ManagerMaxBytes + 1,
		})
		Expect(err).To(MatchError(domain.ErrInvalidTarget))

		_, err = svc.ListBacklinks(ctx, appmanager.ListBacklinksArgs{
			VersionID: "v1",
			RegionID:  ptr("r1"),
		})
		Expect(err).To(MatchError(domain.ErrInvalidTarget))
	})

	It("streams exact file bytes by 1-based line range preserving LF, CRLF, and final no-EOL", func() {
		ctx := context.Background()
		store := storagetest.New()
		content := "line one\nline two\r\nline three"
		var obj domain.Object
		_, err := store.Put(ctx, strings.NewReader(content), func(tx app.WriteTx, o domain.Object) error {
			obj = o
			return nil
		})
		Expect(err).NotTo(HaveOccurred())

		projID := storagetest.NewUUID()
		docID := storagetest.NewUUID()
		verID := storagetest.NewUUID()
		setID := storagetest.NewUUID()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.CreateProject(domain.Project{ID: projID, Name: "P1", Lifecycle: "active", Revision: 1, PermissionsRevision: 1})).To(Succeed())
			Expect(tx.CreateContentSet(setID, app.EmptyInventorySHA256)).To(Succeed())
			Expect(tx.StageEntry(domain.Entry{ContentSetID: setID, Path: "page.html", Kind: "file", Hash: obj.Hash, Size: obj.Size})).To(Succeed())
			Expect(tx.SealContentSetDigest(setID, obj.Hash)).To(Succeed())
			store.Query.Documents[docID] = domain.Document{ID: docID, ProjectID: projID, Title: "Doc 1", Lifecycle: "active", LatestVersionID: verID, Revision: 1}
			store.Query.Versions[verID] = domain.Version{ID: verID, DocumentID: docID, ContentSetID: setID, Sequence: 1, Title: "Doc 1", PayloadSHA: obj.Hash, ManifestSHA: obj.Hash}
			return nil
		})).To(Succeed())

		svc := appmanager.New(store, store, nil, nil, nil)
		res, err := svc.ReadFileLines(ctx, appmanager.ReadFileLinesArgs{
			VersionID: verID,
			Path:      "page.html",
			StartLine: 1,
			EndLine:   10,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Lines).To(HaveLen(3))
		Expect(res.Lines[0]).To(Equal(appmanager.FileLine{Line: 1, Text: "line one", EOL: "\n"}))
		Expect(res.Lines[1]).To(Equal(appmanager.FileLine{Line: 2, Text: "line two", EOL: "\r\n"}))
		Expect(res.Lines[2]).To(Equal(appmanager.FileLine{Line: 3, Text: "line three", EOL: ""}))

		var rebuilt bytes.Buffer
		for _, l := range res.Lines {
			rebuilt.WriteString(l.Text)
			rebuilt.WriteString(l.EOL)
		}
		Expect(rebuilt.String()).To(Equal(content))

		// Slice lines 2..2 only.
		mid, err := svc.ReadFileLines(ctx, appmanager.ReadFileLinesArgs{
			VersionID: verID,
			Path:      "page.html",
			StartLine: 2,
			EndLine:   2,
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(mid.Lines).To(Equal([]appmanager.FileLine{{Line: 2, Text: "line two", EOL: "\r\n"}}))
		Expect(mid.HasMore).To(BeTrue())
		Expect(mid.NextStartLine).NotTo(BeNil())
		Expect(*mid.NextStartLine).To(Equal(3))
	})

	It("records tool calls durably in order without raw arguments", func() {
		ctx := context.Background()
		store := storagetest.New()
		now := time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC)
		svc := appmanager.New(store, store, nil, nil, nil)
		svc.Now = func() time.Time { return now }

		cred := domain.ManagerCredential{
			ID:         storagetest.NewUUID(),
			AttemptID:  "attempt-unit-1",
			ProviderID: "codex",
			TokenHash:  domain.HashManagerToken("super-secret-token-value-1234567890"),
			CreatedAt:  now.Format(time.RFC3339Nano),
			ExpiresAt:  now.Add(time.Hour).Format(time.RFC3339Nano),
		}
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			return tx.CreateManagerCredential(cred)
		})).To(Succeed())

		secretArg := json.RawMessage(`{"query":"private-marker-xyz"}`)
		Expect(svc.RecordToolCall(ctx, cred, "search", secretArg, "ok", "")).To(Succeed())
		Expect(svc.RecordToolCall(ctx, cred, "publish_draft", json.RawMessage(`{}`), "denied", "DENIED")).To(Succeed())

		page, err := svc.ListToolCalls(ctx, cred.AttemptID, 0, 10)
		Expect(err).NotTo(HaveOccurred())
		Expect(page.Items).To(HaveLen(2))
		Expect(page.Items[0].ToolName).To(Equal("search"))
		Expect(page.Items[0].ArgsSHA256).To(Equal(domain.HashManagerArgs(secretArg)))
		Expect(page.Items[1].ToolName).To(Equal("publish_draft"))
		Expect(page.Items[1].Outcome).To(Equal("denied"))
		raw, _ := json.Marshal(page)
		Expect(string(raw)).NotTo(ContainSubstring("private-marker-xyz"))
		Expect(string(raw)).NotTo(ContainSubstring("super-secret-token"))
	})

	It("truncates oversized single lines on UTF-8 boundary and rejects invalid UTF-8 (M5)", func() {
		ctx := context.Background()
		store := storagetest.New()
		longText := strings.Repeat("가", 40) // 120 bytes UTF-8
		var longObj, binObj domain.Object
		_, err := store.Put(ctx, strings.NewReader(longText), func(tx app.WriteTx, o domain.Object) error {
			longObj = o
			return nil
		})
		Expect(err).NotTo(HaveOccurred())
		_, err = store.Put(ctx, bytes.NewReader([]byte{0xff, 0xfe, 0x00, 0x01}), func(tx app.WriteTx, o domain.Object) error {
			binObj = o
			return nil
		})
		Expect(err).NotTo(HaveOccurred())

		projID := storagetest.NewUUID()
		docID := storagetest.NewUUID()
		verID := storagetest.NewUUID()
		setID := storagetest.NewUUID()
		Expect(store.Write(ctx, func(tx app.WriteTx) error {
			Expect(tx.CreateProject(domain.Project{ID: projID, Name: "P1", Lifecycle: "active", Revision: 1, PermissionsRevision: 1})).To(Succeed())
			Expect(tx.CreateContentSet(setID, app.EmptyInventorySHA256)).To(Succeed())
			Expect(tx.StageEntry(domain.Entry{ContentSetID: setID, Path: "long.txt", Kind: "file", Hash: longObj.Hash, Size: longObj.Size})).To(Succeed())
			Expect(tx.StageEntry(domain.Entry{ContentSetID: setID, Path: "bin.dat", Kind: "file", Hash: binObj.Hash, Size: binObj.Size})).To(Succeed())
			Expect(tx.SealContentSetDigest(setID, longObj.Hash)).To(Succeed())
			store.Query.Documents[docID] = domain.Document{ID: docID, ProjectID: projID, Title: "Doc", Lifecycle: "active", LatestVersionID: verID, Revision: 1}
			store.Query.Versions[verID] = domain.Version{ID: verID, DocumentID: docID, ContentSetID: setID, Sequence: 1, Title: "Doc", PayloadSHA: longObj.Hash, ManifestSHA: longObj.Hash}
			return nil
		})).To(Succeed())

		svc := appmanager.New(store, store, nil, nil, nil)
		res, err := svc.ReadFileLines(ctx, appmanager.ReadFileLinesArgs{VersionID: verID, Path: "long.txt", MaxBytes: 10})
		Expect(err).NotTo(HaveOccurred())
		Expect(res.Truncated).To(BeTrue())
		Expect(res.HasMore).To(BeTrue())
		Expect(res.Lines).To(HaveLen(1))
		Expect(len(res.Lines[0].Text)).To(BeNumerically("<=", 10))
		Expect(res.Lines[0].Text).To(Equal("가가가")) // 9 bytes, valid rune boundary

		_, err = svc.ReadFileLines(ctx, appmanager.ReadFileLinesArgs{VersionID: verID, Path: "bin.dat"})
		Expect(err).To(MatchError(domain.ErrInvalidTarget))
	})
})

func ptr(s string) *string { return &s }
