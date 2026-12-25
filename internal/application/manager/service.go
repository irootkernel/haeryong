// Package manager implements the attempt-scoped wiki manager tool server,
// bounded cross-project read tools, proposal intake through existing
// maintenance policy and owner decisions, exact text correction draft building,
// and durable tool call auditing.
package manager

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/scan"
	"haeryong.local/haeryong/internal/application/search"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// Service coordinates manager tool calls against existing Haeryong ports.
type Service struct {
	Store     app.Store
	Bytes     importer.Bytes
	Reader    source.Reader
	Files     source.FileReader
	Providers *domain.ProviderRegistry
	Now       func() time.Time
}

// New constructs a manager Service.
func New(store app.Store, bytesPort importer.Bytes, reader source.Reader, files source.FileReader, providers *domain.ProviderRegistry) *Service {
	return &Service{
		Store:     store,
		Bytes:     bytesPort,
		Reader:    reader,
		Files:     files,
		Providers: providers,
		Now:       time.Now,
	}
}

func (s *Service) nowTime() time.Time {
	if s.Now != nil {
		return s.Now().UTC()
	}
	return time.Now().UTC()
}

func (s *Service) now() string {
	return s.nowTime().Format(time.RFC3339Nano)
}

func managerReadScope() domain.CredentialScope {
	return domain.CredentialScope{Kind: "owner"}
}

func normalizeLimit(v int) (int, error) {
	if v == 0 {
		return domain.ManagerDefaultLimit, nil
	}
	if v < 1 || v > domain.ManagerMaxLimit {
		return 0, fmt.Errorf("%w: limit must be between 1 and %d", domain.ErrInvalidTarget, domain.ManagerMaxLimit)
	}
	return v, nil
}

func normalizeMaxBytes(v int) (int, error) {
	if v == 0 {
		return domain.ManagerDefaultMaxBytes, nil
	}
	if v < 1 || v > domain.ManagerMaxBytes {
		return 0, fmt.Errorf("%w: max_bytes must be between 1 and %d", domain.ErrInvalidTarget, domain.ManagerMaxBytes)
	}
	return v, nil
}

func normalizeLineRange(start, end int) (int, int, error) {
	if start == 0 {
		start = 1
	}
	if start < 1 {
		return 0, 0, fmt.Errorf("%w: start_line must be >= 1", domain.ErrInvalidTarget)
	}
	if end == 0 {
		end = start + domain.ManagerDefaultLineLimit - 1
	}
	if end < start {
		return 0, 0, fmt.Errorf("%w: end_line must be >= start_line", domain.ErrInvalidTarget)
	}
	if end-start+1 > domain.ManagerMaxLineLimit {
		return 0, 0, fmt.Errorf("%w: line range exceeds max %d lines", domain.ErrInvalidTarget, domain.ManagerMaxLineLimit)
	}
	return start, end, nil
}

func encodeCursor(v any) string {
	b, _ := json.Marshal(v)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(raw string, out any) error {
	if raw == "" {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return fmt.Errorf("%w: invalid cursor", domain.ErrInvalidTarget)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%w: invalid cursor", domain.ErrInvalidTarget)
	}
	return nil
}

func checkVisibleDocument(tx app.WriteTx, documentID string) (domain.QueryDocument, error) {
	d, err := tx.QueryDocument(documentID)
	if err != nil {
		return d, err
	}
	if d.Lifecycle == "trash" || d.Lifecycle == "purged" {
		return d, domain.ErrNotFound
	}
	p, err := tx.QueryProject(d.ProjectID)
	if err != nil {
		return d, err
	}
	if p.Lifecycle == "trash" || p.Lifecycle == "purged" {
		return d, domain.ErrNotFound
	}
	return d, nil
}

func checkVisibleVersion(tx app.WriteTx, versionID string) (domain.Version, domain.QueryDocument, error) {
	v, err := tx.PublishedVersion(versionID)
	if err != nil {
		return v, domain.QueryDocument{}, err
	}
	tombstoned, err := tx.TombstonedVersion(versionID)
	if err != nil {
		return v, domain.QueryDocument{}, err
	}
	if tombstoned {
		return v, domain.QueryDocument{}, domain.ErrNotFound
	}
	d, err := checkVisibleDocument(tx, v.DocumentID)
	if err != nil {
		return v, domain.QueryDocument{}, err
	}
	return v, d, nil
}

func visibleTopicDocSet(tx app.WriteTx, topic string) (map[string]bool, error) {
	want := domain.ManagementDigest(topic)
	out := map[string]bool{}
	after := ""
	for {
		rows, err := tx.ManagementEffects(domain.ManagementFilter{Kind: "topic_assignment"}, after, 200)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			break
		}
		for _, m := range rows {
			after = m.ID
			if m.Decision == "accepted" && m.Availability != "unavailable" && (m.TopicID == want || m.Topic == topic) {
				out[m.From.DocumentID] = true
			}
		}
		if len(rows) < 200 {
			break
		}
	}
	return out, nil
}

// --- Audit ---

// RecordToolCall durably appends one tool call audit row for cred.
// Only args_sha256 is stored; raw arguments and credentials are never persisted.
func (s *Service) RecordToolCall(ctx context.Context, cred domain.ManagerCredential, toolName string, rawArgs json.RawMessage, outcome, errCode string) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error {
		return s.recordToolCallTx(tx, cred, toolName, rawArgs, outcome, errCode)
	})
}

func (s *Service) recordToolCallTx(tx app.WriteTx, cred domain.ManagerCredential, toolName string, rawArgs json.RawMessage, outcome, errCode string) error {
	callID, err := service.NewID()
	if err != nil {
		return err
	}
	return tx.AppendManagerToolCall(domain.ManagerToolCall{
		ID:           callID,
		AttemptID:    cred.AttemptID,
		CredentialID: cred.ID,
		ToolName:     toolName,
		ArgsSHA256:   domain.HashManagerArgs(rawArgs),
		Outcome:      outcome,
		ErrorCode:    errCode,
		CalledAt:     s.now(),
	})
}

// ListToolCalls returns paginated durable audit records for attemptID.
func (s *Service) ListToolCalls(ctx context.Context, attemptID string, afterSeq int64, limit int) (domain.ManagerToolCallPage, error) {
	out := domain.ManagerToolCallPage{AttemptID: attemptID, Items: []domain.ManagerToolCall{}}
	if !domain.ValidManagerAttemptID(attemptID) || afterSeq < 0 {
		return out, domain.ErrInvalidTarget
	}
	lim, err := normalizeLimit(limit)
	if err != nil {
		return out, err
	}
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		rows, err := tx.ListManagerToolCalls(attemptID, afterSeq, lim+1)
		if err != nil {
			return err
		}
		if len(rows) > lim {
			rows = rows[:lim]
			c := fmt.Sprintf("%d", rows[len(rows)-1].Sequence)
			out.NextCursor = &c
		}
		out.Items = rows
		return nil
	})
	return out, err
}

// --- Read Tool 1: search ---

type SearchArgs struct {
	Query     string `json:"query"`
	ProjectID string `json:"project_id,omitempty"`
	Purpose   string `json:"purpose,omitempty"`
	Topic     string `json:"topic,omitempty"`
	Lifecycle string `json:"lifecycle,omitempty"`
	Versions  string `json:"versions,omitempty"`
	Kind      string `json:"kind,omitempty"`
	Limit     int    `json:"limit,omitempty"`
	MaxBytes  int    `json:"max_bytes,omitempty"`
	Cursor    string `json:"cursor,omitempty"`
}

type SearchHit struct {
	ProjectID  string  `json:"project_id"`
	DocumentID string  `json:"document_id"`
	VersionID  string  `json:"version_id"`
	Kind       string  `json:"kind"`
	PagePath   *string `json:"page_path,omitempty"`
	RegionID   *string `json:"region_id,omitempty"`
	Title      string  `json:"title,omitempty"`
	Snippet    string  `json:"snippet"`
	Truncated  bool    `json:"truncated,omitempty"`
}

type SearchResult struct {
	Items      []SearchHit `json:"items"`
	NextCursor *string     `json:"next_cursor"`
}

func (s *Service) Search(ctx context.Context, args SearchArgs) (SearchResult, error) {
	out := SearchResult{Items: []SearchHit{}}
	limit, err := normalizeLimit(args.Limit)
	if err != nil {
		return out, err
	}
	maxBytes, err := normalizeMaxBytes(args.MaxBytes)
	if err != nil {
		return out, err
	}
	if args.Lifecycle == "" {
		args.Lifecycle = "active"
	}
	if args.Lifecycle != "active" && args.Lifecycle != "archived" && args.Lifecycle != "all" {
		return out, domain.ErrInvalidTarget
	}
	if args.Versions == "" {
		args.Versions = "latest"
	}
	if args.Versions != "latest" && args.Versions != "all" {
		return out, domain.ErrInvalidTarget
	}
	if args.Kind != "" && args.Kind != "document" && args.Kind != "page" && args.Kind != "region" && args.Kind != "source" && args.Kind != "attachment" {
		return out, domain.ErrInvalidTarget
	}
	if args.Purpose != "" && !domain.ValidPurposeFilter(args.Purpose) {
		return out, domain.ErrInvalidTarget
	}
	q, err := search.ParseQuery(args.Query)
	if err != nil {
		return out, fmt.Errorf("%w: invalid search query", domain.ErrInvalidTarget)
	}
	if len(q.Clauses) == 0 {
		return out, nil
	}
	type searchCursor struct {
		Offset int `json:"offset"`
	}
	var cur searchCursor
	if err := decodeCursor(args.Cursor, &cur); err != nil || cur.Offset < 0 {
		return out, domain.ErrInvalidTarget
	}

	sel := domain.SearchSelection{
		Scope:     managerReadScope(),
		Project:   args.ProjectID,
		Lifecycle: args.Lifecycle,
		Versions:  args.Versions,
		Kind:      args.Kind,
		Purpose:   args.Purpose,
	}

	var hits []SearchHit
	truncatedByBytes := false
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		var topicDocs map[string]bool
		if args.Topic != "" {
			var tErr error
			topicDocs, tErr = visibleTopicDocSet(tx, args.Topic)
			if tErr != nil {
				return tErr
			}
			if len(topicDocs) == 0 {
				return nil
			}
		}
		highWater, err := tx.SearchHighWater()
		if err != nil {
			return err
		}
		if highWater == 0 {
			return nil
		}
		// H4: Walk SearchSnapshotSlice("versions") until exhausted instead of
		// stopping after the first 64-version SearchCorpus page.
		versionProject := map[string]string{}
		versionDoc := map[string]string{}
		allowedVersions := map[string]bool{}
		var afterVerRow int64
		for {
			vSlice, err := tx.SearchSnapshotSlice(sel, "versions", afterVerRow)
			if err != nil {
				return err
			}
			for _, vs := range vSlice.Versions {
				if vs.IndexState != "complete" && vs.IndexState != "partial" {
					continue
				}
				if _, dErr := checkVisibleDocument(tx, vs.DocumentID); dErr != nil {
					continue
				}
				versionProject[vs.ID] = vs.ProjectID
				versionDoc[vs.ID] = vs.DocumentID
				allowedVersions[vs.ID] = true
			}
			if vSlice.Examined == 0 || vSlice.After <= afterVerRow {
				break
			}
			afterVerRow = vSlice.After
		}
		if len(allowedVersions) == 0 {
			return nil
		}
		sel.VersionSet = allowedVersions
		var afterUnit int64
		needle := strings.ToLower(q.Clauses[0].Literal)
		seenUnits := map[int64]bool{}
		usedBytes := 0
		need := cur.Offset + limit + 1
	outer:
		for len(hits) < need {
			slice, err := tx.SearchCandidates(sel, q.Clauses[0].Literal, afterUnit, highWater)
			if err != nil {
				return err
			}
			if slice.Examined == 0 && len(slice.Candidates) == 0 {
				break
			}
			for _, cand := range slice.Candidates {
				u := cand.Unit
				if seenUnits[u.ID] {
					continue
				}
				docID, ok := versionDoc[u.VersionID]
				if !ok {
					continue
				}
				if topicDocs != nil && !topicDocs[docID] {
					continue
				}
				projID := versionProject[u.VersionID]
				text := cand.Chunk.DisplayBody
				if text == "" {
					text = cand.Chunk.Body
				}
				haystack := strings.ToLower(text + "\n" + u.Title + "\n" + cand.Chunk.Title + "\n" + cand.Chunk.Path + "\n" + cand.Chunk.Terms)
				matched := true
				for _, clause := range q.Clauses {
					if !strings.Contains(haystack, strings.ToLower(clause.Literal)) {
						matched = false
						break
					}
				}
				if !matched {
					continue
				}
				seenUnits[u.ID] = true
				snippet := boundedSnippet(text, needle, 320)
				truncated := len(snippet) < len(text)
				if len(hits) >= cur.Offset && len(hits) < cur.Offset+limit {
					if usedBytes+len(snippet) > maxBytes && len(hits) > cur.Offset {
						// M6: Break out of outer loop so NextCursor advances from
						// actual returned count without skipping or dropping hits.
						truncatedByBytes = true
						break outer
					}
					usedBytes += len(snippet)
				}
				var pagePath, regionID *string
				if u.PagePath != "" {
					p := u.PagePath
					pagePath = &p
				}
				if u.RegionID != "" {
					r := u.RegionID
					regionID = &r
				}
				title := u.Title
				if title == "" {
					title = cand.Chunk.Title
				}
				hits = append(hits, SearchHit{
					ProjectID:  projID,
					DocumentID: docID,
					VersionID:  u.VersionID,
					Kind:       u.Kind,
					PagePath:   pagePath,
					RegionID:   regionID,
					Title:      title,
					Snippet:    snippet,
					Truncated:  truncated,
				})
				if len(hits) >= need {
					break outer
				}
			}
			if slice.After <= afterUnit || slice.After >= highWater {
				break
			}
			afterUnit = slice.After
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	if cur.Offset >= len(hits) {
		return out, nil
	}
	end := cur.Offset + limit
	hasMore := truncatedByBytes
	if end < len(hits) {
		hasMore = true
	} else {
		end = len(hits)
	}
	out.Items = hits[cur.Offset:end]
	if hasMore {
		c := encodeCursor(searchCursor{Offset: cur.Offset + len(out.Items)})
		out.NextCursor = &c
	}
	return out, nil
}

func boundedSnippet(text, needle string, maxLen int) string {
	if maxLen <= 0 || len(text) <= maxLen {
		return text
	}
	start := 0
	if needle != "" {
		if idx := strings.Index(strings.ToLower(text), needle); idx > maxLen/3 {
			start = idx - maxLen/3
		}
	}
	// Advance to a valid UTF-8 rune boundary.
	for start < len(text) && !utf8.RuneStart(text[start]) {
		start++
	}
	end := start + maxLen
	if end > len(text) {
		end = len(text)
	}
	for end > start && end < len(text) && !utf8.RuneStart(text[end]) {
		end--
	}
	return text[start:end]
}

// --- Read Tool 2: list_documents ---

type ListDocumentsArgs struct {
	ProjectID string `json:"project_id,omitempty"`
	Topic     string `json:"topic,omitempty"`
	Purpose   string `json:"purpose,omitempty"`
	Lifecycle string `json:"lifecycle,omitempty"`
	Limit     int    `json:"limit,omitempty"`
	Cursor    string `json:"cursor,omitempty"`
}

type DocumentSummary struct {
	DocumentID      string `json:"document_id"`
	ProjectID       string `json:"project_id"`
	Title           string `json:"title"`
	Lifecycle       string `json:"lifecycle"`
	LatestVersionID string `json:"latest_version_id,omitempty"`
	Revision        int64  `json:"revision"`
	UpdatedAt       string `json:"updated_at"`
}

type ListDocumentsResult struct {
	Items      []DocumentSummary `json:"items"`
	NextCursor *string           `json:"next_cursor"`
}

func (s *Service) ListDocuments(ctx context.Context, args ListDocumentsArgs) (ListDocumentsResult, error) {
	out := ListDocumentsResult{Items: []DocumentSummary{}}
	limit, err := normalizeLimit(args.Limit)
	if err != nil {
		return out, err
	}
	if args.Lifecycle != "" && args.Lifecycle != "active" && args.Lifecycle != "archived" {
		return out, domain.ErrInvalidTarget
	}
	if args.Purpose != "" && !domain.ValidPurposeFilter(args.Purpose) {
		return out, domain.ErrInvalidTarget
	}
	type docCursor struct {
		UpdatedAt string `json:"u"`
		ID        string `json:"i"`
	}
	var cur docCursor
	if err := decodeCursor(args.Cursor, &cur); err != nil {
		return out, err
	}
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		var topicDocs map[string]bool
		if args.Topic != "" {
			var tErr error
			topicDocs, tErr = visibleTopicDocSet(tx, args.Topic)
			if tErr != nil {
				return tErr
			}
			if len(topicDocs) == 0 {
				return nil
			}
		}
		afterU, afterI := cur.UpdatedAt, cur.ID
		scope := managerReadScope()
		for len(out.Items) <= limit {
			rows, err := tx.QueryDocuments(scope, args.ProjectID, args.Lifecycle, args.Purpose, afterU, afterI, 64)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			for _, d := range rows {
				afterU, afterI = d.UpdatedAt, d.ID
				if d.Lifecycle == "trash" || d.Lifecycle == "purged" {
					continue
				}
				if topicDocs != nil && !topicDocs[d.ID] {
					continue
				}
				if len(out.Items) == limit {
					last := out.Items[len(out.Items)-1]
					c := encodeCursor(docCursor{UpdatedAt: last.UpdatedAt, ID: last.DocumentID})
					out.NextCursor = &c
					return nil
				}
				out.Items = append(out.Items, DocumentSummary{
					DocumentID:      d.ID,
					ProjectID:       d.ProjectID,
					Title:           d.Title,
					Lifecycle:       d.Lifecycle,
					LatestVersionID: d.LatestVersionID,
					Revision:        d.Revision,
					UpdatedAt:       d.UpdatedAt,
				})
			}
			if len(rows) < 64 {
				break
			}
		}
		return nil
	})
	return out, err
}

// --- Read Tool 3: list_versions ---

type ListVersionsArgs struct {
	DocumentID string `json:"document_id"`
	Limit      int    `json:"limit,omitempty"`
	Cursor     string `json:"cursor,omitempty"`
}

type VersionSummary struct {
	VersionID       string  `json:"version_id"`
	DocumentID      string  `json:"document_id"`
	Sequence        int64   `json:"sequence"`
	BaseVersionID   *string `json:"base_version_id,omitempty"`
	Title           string  `json:"title"`
	DefaultPage     *string `json:"default_page,omitempty"`
	DocumentPurpose string  `json:"document_purpose,omitempty"`
	PayloadSHA256   string  `json:"payload_sha256"`
	ManifestSHA256  string  `json:"manifest_sha256"`
}

type ListVersionsResult struct {
	Items      []VersionSummary `json:"items"`
	NextCursor *string          `json:"next_cursor"`
}

func (s *Service) ListVersions(ctx context.Context, args ListVersionsArgs) (ListVersionsResult, error) {
	out := ListVersionsResult{Items: []VersionSummary{}}
	if args.DocumentID == "" {
		return out, domain.ErrInvalidTarget
	}
	limit, err := normalizeLimit(args.Limit)
	if err != nil {
		return out, err
	}
	type verCursor struct {
		AfterSeq int64 `json:"s"`
	}
	var cur verCursor
	if err := decodeCursor(args.Cursor, &cur); err != nil || cur.AfterSeq < 0 {
		return out, domain.ErrInvalidTarget
	}
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		if _, err := checkVisibleDocument(tx, args.DocumentID); err != nil {
			return err
		}
		rows, err := tx.QueryVersions(managerReadScope(), args.DocumentID, cur.AfterSeq, limit+1)
		if err != nil {
			return err
		}
		if len(rows) > limit {
			rows = rows[:limit]
			c := encodeCursor(verCursor{AfterSeq: rows[len(rows)-1].Sequence})
			out.NextCursor = &c
		}
		for _, v := range rows {
			var base *string
			if v.BaseVersionID != "" {
				b := v.BaseVersionID
				base = &b
			}
			out.Items = append(out.Items, VersionSummary{
				VersionID:       v.ID,
				DocumentID:      v.DocumentID,
				Sequence:        v.Sequence,
				BaseVersionID:   base,
				Title:           v.Title,
				DefaultPage:     v.DefaultPage,
				DocumentPurpose: v.DocumentPurpose,
				PayloadSHA256:   v.PayloadSHA,
				ManifestSHA256:  v.ManifestSHA,
			})
		}
		return nil
	})
	return out, err
}

// --- Read Tool 4: list_pages ---

type ListPagesArgs struct {
	VersionID      string `json:"version_id"`
	Scope          string `json:"scope,omitempty"` // "pages" (default) or "files"
	Directory      string `json:"directory,omitempty"`
	Kind           string `json:"kind,omitempty"` // for scope="files": file|directory|symlink
	IncludeRegions bool   `json:"include_regions,omitempty"`
	Limit          int    `json:"limit,omitempty"`
	Cursor         string `json:"cursor,omitempty"`
}

type PageSummary struct {
	PagePath string   `json:"page_path"`
	Regions  []string `json:"regions,omitempty"`
}

type FileEntrySummary struct {
	Path     string `json:"path"`
	Kind     string `json:"kind"`
	ByteSize int64  `json:"byte_size"`
	SHA256   string `json:"sha256,omitempty"`
}

type ListPagesResult struct {
	VersionID  string             `json:"version_id"`
	Scope      string             `json:"scope"`
	Pages      []PageSummary      `json:"pages,omitempty"`
	Files      []FileEntrySummary `json:"files,omitempty"`
	NextCursor *string            `json:"next_cursor"`
}

func (s *Service) ListPages(ctx context.Context, args ListPagesArgs) (ListPagesResult, error) {
	scope := args.Scope
	if scope == "" {
		scope = "pages"
	}
	out := ListPagesResult{VersionID: args.VersionID, Scope: scope}
	if args.VersionID == "" || (scope != "pages" && scope != "files") {
		return out, domain.ErrInvalidTarget
	}
	limit, err := normalizeLimit(args.Limit)
	if err != nil {
		return out, err
	}
	type pathCursor struct {
		After string `json:"a"`
	}
	var cur pathCursor
	if err := decodeCursor(args.Cursor, &cur); err != nil {
		return out, err
	}
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		v, _, err := checkVisibleVersion(tx, args.VersionID)
		if err != nil {
			return err
		}
		if scope == "files" {
			entries, err := tx.QueryEntries(v.ContentSetID, cur.After, args.Directory, args.Kind, limit+1)
			if err != nil {
				return err
			}
			if len(entries) > limit {
				entries = entries[:limit]
				c := encodeCursor(pathCursor{After: entries[len(entries)-1].Path})
				out.NextCursor = &c
			}
			out.Files = make([]FileEntrySummary, 0, len(entries))
			for _, e := range entries {
				out.Files = append(out.Files, FileEntrySummary{
					Path:     e.Path,
					Kind:     e.Kind,
					ByteSize: e.Size,
					SHA256:   e.Hash,
				})
			}
			return nil
		}
		pages, err := tx.VersionPages(v.ID)
		if err != nil {
			return err
		}
		sort.Slice(pages, func(i, j int) bool { return pages[i].Path < pages[j].Path })
		filtered := make([]domain.Page, 0, len(pages))
		for _, p := range pages {
			if cur.After != "" && p.Path <= cur.After {
				continue
			}
			if args.Directory != "" && !strings.HasPrefix(p.Path, strings.TrimSuffix(args.Directory, "/")+"/") {
				continue
			}
			filtered = append(filtered, p)
		}
		if len(filtered) > limit {
			filtered = filtered[:limit]
			c := encodeCursor(pathCursor{After: filtered[len(filtered)-1].Path})
			out.NextCursor = &c
		}
		out.Pages = make([]PageSummary, 0, len(filtered))
		for _, p := range filtered {
			ps := PageSummary{PagePath: p.Path}
			if args.IncludeRegions {
				regs, err := tx.VersionRegionsAfter(v.ID, p.Path, "", "", domain.ManagerMaxLimit)
				if err != nil {
					return err
				}
				for _, r := range regs {
					ps.Regions = append(ps.Regions, r.ID)
				}
			}
			out.Pages = append(out.Pages, ps)
		}
		return nil
	})
	return out, err
}

// --- Read Tool 5: read_page_region ---

type ReadPageRegionArgs struct {
	VersionID   string `json:"version_id"`
	PagePath    string `json:"page_path"`
	RegionID    string `json:"region_id,omitempty"`
	OffsetBytes int64  `json:"offset_bytes,omitempty"`
	MaxBytes    int    `json:"max_bytes,omitempty"`
}

type ReadPageRegionResult struct {
	VersionID       string  `json:"version_id"`
	PagePath        string  `json:"page_path"`
	RegionID        *string `json:"region_id,omitempty"`
	BytesSHA256     string  `json:"bytes_sha256"`
	TotalBytes      int64   `json:"total_bytes"`
	OffsetBytes     int64   `json:"offset_bytes"`
	Text            string  `json:"text"`
	Truncated       bool    `json:"truncated"`
	NextOffsetBytes *int64  `json:"next_offset_bytes"`
}

func (s *Service) ReadPageRegion(ctx context.Context, args ReadPageRegionArgs) (ReadPageRegionResult, error) {
	out := ReadPageRegionResult{VersionID: args.VersionID, PagePath: args.PagePath}
	if args.VersionID == "" || domain.ValidatePayloadPath(args.PagePath) != nil || args.OffsetBytes < 0 {
		return out, domain.ErrInvalidTarget
	}
	maxBytes, err := normalizeMaxBytes(args.MaxBytes)
	if err != nil {
		return out, err
	}
	if s.Bytes == nil {
		return out, errors.New("content bytes unavailable")
	}
	var obj domain.Object
	var entry domain.Entry
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		v, _, err := checkVisibleVersion(tx, args.VersionID)
		if err != nil {
			return err
		}
		if args.RegionID != "" {
			if _, err := tx.VersionRegion(v.ID, args.PagePath, args.RegionID); err != nil {
				return err
			}
		}
		entry, err = tx.QueryEntry(v.ContentSetID, args.PagePath)
		if err != nil {
			return err
		}
		if entry.Kind != "file" {
			return domain.ErrInvalidTarget
		}
		obj, err = tx.Object(entry.Hash)
		if err != nil {
			return err
		}
		if obj.State != "ready" {
			return domain.ErrDeleting
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	out.BytesSHA256 = obj.Hash
	if args.RegionID != "" {
		r := args.RegionID
		out.RegionID = &r
	}
	pin := domain.Pin{Kind: "read", OwnerID: "manager:" + args.VersionID}
	if args.RegionID == "" {
		err = s.Bytes.Read(ctx, obj, pin, func(rs io.ReadSeeker) error {
			out.TotalBytes = obj.Size
			out.OffsetBytes = args.OffsetBytes
			if args.OffsetBytes >= obj.Size {
				return nil
			}
			if _, err := rs.Seek(args.OffsetBytes, io.SeekStart); err != nil {
				return err
			}
			buf := make([]byte, maxBytes)
			n, err := io.ReadFull(rs, buf)
			if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
				return err
			}
			out.Text = string(buf[:n])
			if args.OffsetBytes+int64(n) < obj.Size {
				out.Truncated = true
				next := args.OffsetBytes + int64(n)
				out.NextOffsetBytes = &next
			}
			return nil
		})
		return out, err
	}
	// Region-scoped read uses the existing search.Extract anchor extraction.
	tmp, err := os.CreateTemp("", "haeryong-mgr-region-*")
	if err != nil {
		return out, err
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()
	var regionBuf strings.Builder
	err = s.Bytes.Read(ctx, obj, pin, func(rs io.ReadSeeker) error {
		_, err := search.Extract(ctx, rs, args.PagePath, tmp, func(f search.Fragment) error {
			if f.AnchorID != args.RegionID {
				return nil
			}
			if f.DisplayEnd <= f.DisplayStart {
				return nil
			}
			spanLen := f.DisplayEnd - f.DisplayStart
			buf := make([]byte, spanLen)
			if _, err := tmp.ReadAt(buf, f.DisplayStart); err != nil && !errors.Is(err, io.EOF) {
				return err
			}
			if regionBuf.Len() > 0 {
				regionBuf.WriteByte('\n')
			}
			regionBuf.Write(buf)
			return nil
		})
		return err
	})
	if err != nil {
		return out, err
	}
	full := regionBuf.String()
	out.TotalBytes = int64(len(full))
	out.OffsetBytes = args.OffsetBytes
	if args.OffsetBytes < out.TotalBytes {
		end := args.OffsetBytes + int64(maxBytes)
		if end >= out.TotalBytes {
			end = out.TotalBytes
		} else {
			out.Truncated = true
			next := end
			out.NextOffsetBytes = &next
		}
		out.Text = full[args.OffsetBytes:end]
	}
	return out, nil
}

// --- Read Tool 6: read_file_lines ---

type ReadFileLinesArgs struct {
	VersionID string `json:"version_id"`
	Path      string `json:"path"`
	StartLine int    `json:"start_line,omitempty"`
	EndLine   int    `json:"end_line,omitempty"`
	MaxBytes  int    `json:"max_bytes,omitempty"`
}

type FileLine struct {
	Line int    `json:"line"`
	Text string `json:"text"`
	EOL  string `json:"eol"`
}

type ReadFileLinesResult struct {
	VersionID     string     `json:"version_id"`
	Path          string     `json:"path"`
	BytesSHA256   string     `json:"bytes_sha256"`
	FileByteSize  int64      `json:"file_byte_size"`
	StartLine     int        `json:"start_line"`
	EndLine       int        `json:"end_line"`
	Lines         []FileLine `json:"lines"`
	Truncated     bool       `json:"truncated"`
	HasMore       bool       `json:"has_more"`
	NextStartLine *int       `json:"next_start_line"`
}

func splitEOL(raw []byte) (string, string) {
	if bytes.HasSuffix(raw, []byte("\r\n")) {
		return string(raw[:len(raw)-2]), "\r\n"
	}
	if bytes.HasSuffix(raw, []byte("\n")) {
		return string(raw[:len(raw)-1]), "\n"
	}
	return string(raw), ""
}

func streamLines(r io.Reader, startLine, endLine, maxBytes int) ([]FileLine, bool, bool, *int, error) {
	br := bufio.NewReaderSize(r, 32*1024)
	lines := []FileLine{}
	usedBytes := 0
	truncated := false
	hasMore := false
	var nextStart *int
	lineNo := 0
	for {
		raw, err := br.ReadBytes('\n')
		if len(raw) > 0 {
			lineNo++
			if lineNo >= startLine {
				if lineNo > endLine {
					hasMore = true
					n := lineNo
					nextStart = &n
					break
				}
				if !utf8.Valid(raw) {
					return nil, false, false, nil, fmt.Errorf("%w: non-UTF-8 content cannot be returned as text", domain.ErrInvalidTarget)
				}
				if usedBytes+len(raw) > maxBytes {
					if len(lines) == 0 {
						// M5: Enforce max_bytes on a single oversized line using
						// UTF-8 rune-safe truncation and signal truncation explicitly.
						cut := maxBytes
						for cut > 0 && !utf8.RuneStart(raw[cut]) {
							cut--
						}
						if cut == 0 {
							cut = len(raw)
							if cut > maxBytes {
								cut = maxBytes
							}
						}
						text, eol := splitEOL(raw[:cut])
						lines = append(lines, FileLine{Line: lineNo, Text: text, EOL: eol})
						truncated = true
						hasMore = true
						n := lineNo
						nextStart = &n
						break
					}
					truncated = true
					hasMore = true
					n := lineNo
					nextStart = &n
					break
				}
				text, eol := splitEOL(raw)
				lines = append(lines, FileLine{Line: lineNo, Text: text, EOL: eol})
				usedBytes += len(raw)
				if usedBytes >= maxBytes && err == nil {
					// Peek whether more bytes remain.
					if _, pErr := br.Peek(1); pErr == nil {
						truncated = true
						hasMore = true
						n := lineNo + 1
						nextStart = &n
					}
					break
				}
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, false, false, nil, err
		}
	}
	return lines, truncated, hasMore, nextStart, nil
}

func (s *Service) ReadFileLines(ctx context.Context, args ReadFileLinesArgs) (ReadFileLinesResult, error) {
	out := ReadFileLinesResult{VersionID: args.VersionID, Path: args.Path, Lines: []FileLine{}}
	if args.VersionID == "" || domain.ValidatePayloadPath(args.Path) != nil {
		return out, domain.ErrInvalidTarget
	}
	start, end, err := normalizeLineRange(args.StartLine, args.EndLine)
	if err != nil {
		return out, err
	}
	maxBytes, err := normalizeMaxBytes(args.MaxBytes)
	if err != nil {
		return out, err
	}
	if s.Bytes == nil {
		return out, errors.New("content bytes unavailable")
	}
	var obj domain.Object
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		v, _, err := checkVisibleVersion(tx, args.VersionID)
		if err != nil {
			return err
		}
		entry, err := tx.QueryEntry(v.ContentSetID, args.Path)
		if err != nil {
			return err
		}
		if entry.Kind != "file" {
			return domain.ErrInvalidTarget
		}
		obj, err = tx.Object(entry.Hash)
		if err != nil {
			return err
		}
		if obj.State != "ready" {
			return domain.ErrDeleting
		}
		return nil
	})
	if err != nil {
		return out, err
	}
	out.BytesSHA256 = obj.Hash
	out.FileByteSize = obj.Size
	out.StartLine = start
	out.EndLine = end
	err = s.Bytes.Read(ctx, obj, domain.Pin{Kind: "read", OwnerID: "manager:" + args.VersionID}, func(rs io.ReadSeeker) error {
		lines, trunc, more, next, err := streamLines(rs, start, end, maxBytes)
		if err != nil {
			return err
		}
		out.Lines = lines
		out.Truncated = trunc
		out.HasMore = more
		out.NextStartLine = next
		return nil
	})
	return out, err
}

// --- Read Tool 7: list_relations_and_topics ---

type ListRelationsTopicsArgs struct {
	DocumentID string  `json:"document_id,omitempty"`
	VersionID  string  `json:"version_id,omitempty"`
	PagePath   *string `json:"page_path,omitempty"`
	RegionID   *string `json:"region_id,omitempty"`
	Kind       string  `json:"kind,omitempty"` // "" (both), "related_explanation", "topic_assignment"
	Limit      int     `json:"limit,omitempty"`
	Cursor     string  `json:"cursor,omitempty"`
}

type ListRelationsTopicsResult struct {
	Relations  []domain.ManagementEffect `json:"relations"`
	Topics     []domain.ManagementEffect `json:"topics"`
	NextCursor *string                   `json:"next_cursor"`
}

func (s *Service) ListRelationsAndTopics(ctx context.Context, args ListRelationsTopicsArgs) (ListRelationsTopicsResult, error) {
	out := ListRelationsTopicsResult{
		Relations: []domain.ManagementEffect{},
		Topics:    []domain.ManagementEffect{},
	}
	if args.Kind != "" && args.Kind != "related_explanation" && args.Kind != "topic_assignment" {
		return out, domain.ErrInvalidTarget
	}
	limit, err := normalizeLimit(args.Limit)
	if err != nil {
		return out, err
	}
	type rtCursor struct {
		Kind  string `json:"k"`
		After string `json:"a"`
	}
	var cur rtCursor
	if err := decodeCursor(args.Cursor, &cur); err != nil {
		return out, err
	}
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		if args.VersionID != "" {
			if _, _, err := checkVisibleVersion(tx, args.VersionID); err != nil {
				return err
			}
		} else if args.DocumentID != "" {
			if _, err := checkVisibleDocument(tx, args.DocumentID); err != nil {
				return err
			}
		}
		kinds := []string{"related_explanation", "topic_assignment"}
		if args.Kind != "" {
			kinds = []string{args.Kind}
		}
		started := cur.Kind == ""
		total := 0
		var lastCur rtCursor
		for _, kind := range kinds {
			if !started {
				if kind != cur.Kind {
					continue
				}
				started = true
			}
			after := ""
			if kind == cur.Kind {
				after = cur.After
			}
			filter := domain.ManagementFilter{
				Kind:       kind,
				DocumentID: args.DocumentID,
				VersionID:  args.VersionID,
				PagePath:   args.PagePath,
				RegionID:   args.RegionID,
			}
			for {
				rows, err := tx.ManagementEffects(filter, after, 64)
				if err != nil {
					return err
				}
				if len(rows) == 0 {
					break
				}
				for _, m := range rows {
					after = m.ID
					if m.Decision != "accepted" || m.Availability == "unavailable" {
						continue
					}
					if _, _, err := checkVisibleVersion(tx, m.From.VersionID); err != nil {
						continue
					}
					if m.Target != nil {
						if _, _, err := checkVisibleVersion(tx, m.Target.VersionID); err != nil {
							continue
						}
					}
					// M2: Verify every evidence version coordinate is non-Trash/non-purged.
					if !evidenceVersionsVisible(tx, m.Evidence) {
						continue
					}
					m.Availability = "available"
					m.ETag = m.Validator()
					if total == limit {
						// H5: Encode the last RETURNED item's {kind, id}, never the (limit+1)-th item.
						c := encodeCursor(lastCur)
						out.NextCursor = &c
						return nil
					}
					if kind == "related_explanation" {
						out.Relations = append(out.Relations, m)
					} else {
						out.Topics = append(out.Topics, m)
					}
					lastCur = rtCursor{Kind: kind, After: m.ID}
					total++
				}
				if len(rows) < 64 {
					break
				}
			}
		}
		return nil
	})
	return out, err
}

func evidenceVersionsVisible(tx app.WriteTx, raw json.RawMessage) bool {
	if len(raw) == 0 {
		return true
	}
	var evs []domain.FindingEvidence
	if err := json.Unmarshal(raw, &evs); err != nil {
		return false
	}
	for _, ev := range evs {
		if ev.VersionID != "" {
			if _, _, err := checkVisibleVersion(tx, ev.VersionID); err != nil {
				return false
			}
		}
	}
	return true
}

// --- Read Tool 8: list_backlinks ---

type ListBacklinksArgs struct {
	VersionID string  `json:"version_id"`
	PagePath  *string `json:"page_path,omitempty"`
	RegionID  *string `json:"region_id,omitempty"`
	Limit     int     `json:"limit,omitempty"`
	Cursor    string  `json:"cursor,omitempty"`
}

type BacklinkItem struct {
	ReferenceID   string  `json:"reference_id"`
	FromProjectID string  `json:"from_project_id"`
	FromDocID     string  `json:"from_document_id"`
	FromVersionID string  `json:"from_version_id"`
	FromPagePath  *string `json:"from_page_path,omitempty"`
	FromRegionID  *string `json:"from_region_id,omitempty"`
	TargetPage    *string `json:"target_page_path,omitempty"`
	TargetRegion  *string `json:"target_region_id,omitempty"`
	Relation      *string `json:"relation,omitempty"`
	Label         *string `json:"label,omitempty"`
}

type ListBacklinksResult struct {
	VersionID  string         `json:"version_id"`
	Items      []BacklinkItem `json:"items"`
	NextCursor *string        `json:"next_cursor"`
}

func (s *Service) ListBacklinks(ctx context.Context, args ListBacklinksArgs) (ListBacklinksResult, error) {
	out := ListBacklinksResult{VersionID: args.VersionID, Items: []BacklinkItem{}}
	if args.VersionID == "" {
		return out, domain.ErrInvalidTarget
	}
	if args.RegionID != nil && args.PagePath == nil {
		return out, domain.ErrInvalidTarget
	}
	limit, err := normalizeLimit(args.Limit)
	if err != nil {
		return out, err
	}
	var after *domain.EdgeKey
	if args.Cursor != "" {
		var k domain.EdgeKey
		if err := decodeCursor(args.Cursor, &k); err != nil {
			return out, err
		}
		after = &k
	}
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		if _, _, err := checkVisibleVersion(tx, args.VersionID); err != nil {
			return err
		}
		var lastReturned domain.EdgeKey
		hasLast := false
		for {
			keys, err := tx.IncomingEdgeKeys(args.VersionID, args.PagePath, args.RegionID, after, 64)
			if err != nil {
				return err
			}
			if len(keys) == 0 {
				break
			}
			for _, k := range keys {
				kc := k
				after = &kc
				_, srcDoc, err := checkVisibleVersion(tx, k.SourceVersion)
				if err != nil {
					continue
				}
				ref, err := tx.AuthoredReference(k.SourceVersion, k.Reference)
				if err != nil {
					continue
				}
				if len(out.Items) == limit {
					// H5: Encode the last RETURNED edge key, never the (limit+1)-th edge.
					if hasLast {
						c := encodeCursor(lastReturned)
						out.NextCursor = &c
					}
					return nil
				}
				out.Items = append(out.Items, BacklinkItem{
					ReferenceID:   k.Reference,
					FromProjectID: srcDoc.ProjectID,
					FromDocID:     srcDoc.ID,
					FromVersionID: k.SourceVersion,
					FromPagePath:  ref.FromPagePath,
					FromRegionID:  ref.FromRegionID,
					TargetPage:    k.Page,
					TargetRegion:  k.Region,
					Relation:      ref.Relation,
					Label:         ref.Label,
				})
				lastReturned = k
				hasLast = true
			}
			if len(keys) < 64 {
				break
			}
		}
		return nil
	})
	return out, err
}

// --- Read Tool 9: get_freshness ---

type GetFreshnessArgs struct {
	VersionID string `json:"version_id"`
}

type FreshnessResult struct {
	VersionID    string                       `json:"version_id"`
	DocumentID   string                       `json:"document_id"`
	ProjectID    string                       `json:"project_id"`
	Status       string                       `json:"status"`
	Assessments  []domain.Assessment          `json:"assessments"`
	TriggerCount int                          `json:"trigger_count"`
	Triggers     []domain.ReassessmentTrigger `json:"triggers"`
}

func (s *Service) GetFreshness(ctx context.Context, args GetFreshnessArgs) (FreshnessResult, error) {
	out := FreshnessResult{
		VersionID:   args.VersionID,
		Status:      "unknown",
		Assessments: []domain.Assessment{},
		Triggers:    []domain.ReassessmentTrigger{},
	}
	if args.VersionID == "" {
		return out, domain.ErrInvalidTarget
	}
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		v, d, err := checkVisibleVersion(tx, args.VersionID)
		if err != nil {
			return err
		}
		out.DocumentID = d.ID
		out.ProjectID = d.ProjectID
		assessments, err := tx.AssessmentsByVersion(v.ID, "", "", domain.ManagerDefaultLimit)
		if err != nil {
			return err
		}
		out.Assessments = assessments
		if len(assessments) > 0 {
			out.Status = assessments[len(assessments)-1].State
		}
		sets, err := tx.CoverageSetsByVersion(v.ID, "")
		if err != nil {
			return err
		}
		for _, set := range sets {
			if set.TargetSetID == "" {
				continue
			}
			triggers, err := tx.TriggersByTargetSet(v.ID, set.TargetSetID)
			if err != nil {
				return err
			}
			out.Triggers = append(out.Triggers, triggers...)
		}
		out.TriggerCount = len(out.Triggers)
		// M11: Active reassessment triggers must never report "aligned" or "unknown".
		if out.TriggerCount > 0 {
			out.Status = "reassessment_required"
		}
		return nil
	})
	return out, err
}

// --- Read Tool 10: read_source ---

type ReadSourceArgs struct {
	ProjectID string `json:"project_id"`
	SourceID  string `json:"source_id"`
	Path      string `json:"path"`
	Revision  string `json:"revision,omitempty"`
	StartLine int    `json:"start_line,omitempty"`
	EndLine   int    `json:"end_line,omitempty"`
	MaxBytes  int    `json:"max_bytes,omitempty"`
}

type ReadSourceResult struct {
	ProjectID     string     `json:"project_id"`
	SourceID      string     `json:"source_id"`
	ProviderID    string     `json:"provider_id"`
	Path          string     `json:"path"`
	Revision      string     `json:"revision,omitempty"`
	StartLine     int        `json:"start_line"`
	EndLine       int        `json:"end_line"`
	Lines         []FileLine `json:"lines"`
	Truncated     bool       `json:"truncated"`
	HasMore       bool       `json:"has_more"`
	NextStartLine *int       `json:"next_start_line"`
}

func (s *Service) ReadSource(ctx context.Context, cred domain.ManagerCredential, args ReadSourceArgs) (ReadSourceResult, error) {
	out := ReadSourceResult{
		ProjectID:  args.ProjectID,
		SourceID:   args.SourceID,
		ProviderID: cred.ProviderID,
		Path:       args.Path,
		Lines:      []FileLine{},
	}
	if args.ProjectID == "" || args.SourceID == "" || domain.ValidatePayloadPath(args.Path) != nil {
		return out, domain.ErrInvalidTarget
	}
	start, end, err := normalizeLineRange(args.StartLine, args.EndLine)
	if err != nil {
		return out, err
	}
	maxBytes, err := normalizeMaxBytes(args.MaxBytes)
	if err != nil {
		return out, err
	}
	var mapping domain.ManagedSourceMapping
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		p, err := tx.QueryProject(args.ProjectID)
		if err != nil {
			return err
		}
		if p.Lifecycle == "trash" || p.Lifecycle == "purged" {
			return domain.ErrNotFound
		}
		m, err := app.ManagedSourcePolicy(tx, args.ProjectID, args.SourceID, cred.ProviderID)
		if err != nil {
			if errors.Is(err, domain.ErrDenied) {
				return domain.ErrManagerSourceDenied
			}
			return err
		}
		mapping = m
		return nil
	})
	if err != nil {
		return out, err
	}
	var rc io.ReadCloser
	if mapping.Kind == "git" {
		if s.Reader == nil {
			return out, errors.New("git reader unavailable")
		}
		rev := args.Revision
		if rev == "" {
			rev, err = s.Reader.ResolveHead(ctx, mapping.RootPath)
			if err != nil {
				return out, err
			}
		} else if err := s.Reader.ResolveRevision(ctx, mapping.RootPath, rev); err != nil {
			return out, err
		}
		out.Revision = rev
		// M1: Exclude concrete live host/credential locations before Git blob read.
		if checker, ok := s.Files.(interface {
			CheckLocation(context.Context, string, string) error
		}); ok {
			if err := checker.CheckLocation(ctx, mapping.RootPath, args.Path); err != nil {
				if errors.Is(err, source.ErrSourceDenied) {
					return out, domain.ErrManagerSourceDenied
				}
				return out, err
			}
		}
		rc, err = s.Reader.ReadBlob(ctx, mapping.RootPath, rev, args.Path)
		if err != nil {
			return out, err
		}
	} else {
		if s.Files == nil {
			return out, errors.New("file reader unavailable")
		}
		rc, err = s.Files.Open(ctx, mapping.RootPath, args.Path)
		if err != nil {
			if errors.Is(err, source.ErrSourceDenied) {
				return out, domain.ErrManagerSourceDenied
			}
			return out, err
		}
	}
	defer rc.Close()
	lines, trunc, more, next, err := streamLines(rc, start, end, maxBytes)
	if err != nil {
		return out, err
	}
	out.StartLine = start
	out.EndLine = end
	out.Lines = lines
	out.Truncated = trunc
	out.HasMore = more
	out.NextStartLine = next
	return out, nil
}

// --- Proposal Helpers & Tools 11-13 ---

func (s *Service) ensureAttemptScanRun(tx app.WriteTx, cred domain.ManagerCredential, cfg domain.Configuration, projectIDs []string) (string, domain.ScanPolicySnapshot, map[string]int64, error) {
	seen := map[string]bool{}
	uniqueProjects := make([]string, 0, len(projectIDs))
	for _, pid := range projectIDs {
		if pid != "" && !seen[pid] {
			seen[pid] = true
			uniqueProjects = append(uniqueProjects, pid)
		}
	}
	sort.Strings(uniqueProjects)
	policy, err := scan.ResolveEffectivePolicy(cfg, uniqueProjects, "")
	if err != nil {
		return "", domain.ScanPolicySnapshot{}, nil, err
	}
	perms := map[string]int64{}
	for _, pid := range uniqueProjects {
		sc, err := tx.Scope(pid)
		if err != nil {
			return "", domain.ScanPolicySnapshot{}, nil, err
		}
		perms[pid] = sc.Project.PermissionsRevision
	}
	if latest, err := tx.ManagerCredentialByAttempt(cred.AttemptID); err == nil && latest.ScanJobID != nil && *latest.ScanJobID != "" {
		existingJobID := *latest.ScanJobID
		if run, rErr := tx.ScanRun(existingJobID); rErr == nil {
			changed := false
			if run.PermissionsRevisions == nil {
				run.PermissionsRevisions = map[string]int64{}
			}
			for pid, rev := range perms {
				if _, ok := run.PermissionsRevisions[pid]; !ok {
					run.PermissionsRevisions[pid] = rev
					changed = true
				}
			}
			if changed {
				run.UpdatedAt = s.now()
				if err := tx.UpdateScanRun(run); err != nil {
					return "", domain.ScanPolicySnapshot{}, nil, err
				}
			}
		}
		return existingJobID, policy, perms, nil
	}
	// Bind directly to the real parent manager scan job when this attempt belongs
	// to one so findings.job_id matches the primary job across ScanFindingSummary,
	// JobFindings, and shared UI validation (row.job_id === jobId). Standalone
	// manager-mcp calls/tests without a parent manager scan job keep the synthetic
	// completed manager_mcp fallback below.
	if att, aErr := tx.ProviderAttempt(cred.AttemptID); aErr == nil && att.JobID != "" {
		if run, rErr := tx.ScanRun(att.JobID); rErr == nil && run.RequestedScope.RunKind == "manager" {
			changed := false
			if run.PermissionsRevisions == nil {
				run.PermissionsRevisions = map[string]int64{}
			}
			for pid, rev := range perms {
				if _, ok := run.PermissionsRevisions[pid]; !ok {
					run.PermissionsRevisions[pid] = rev
					changed = true
				}
			}
			if changed {
				run.UpdatedAt = s.now()
				if err := tx.UpdateScanRun(run); err != nil {
					return "", domain.ScanPolicySnapshot{}, nil, err
				}
			}
			if err := tx.BindManagerCredentialScanJob(cred.ID, att.JobID); err != nil {
				return "", domain.ScanPolicySnapshot{}, nil, err
			}
			return att.JobID, policy, perms, nil
		}
	}
	jobID, err := service.NewID()
	if err != nil {
		return "", domain.ScanPolicySnapshot{}, nil, err
	}
	authState, err := tx.AuthState()
	if err != nil {
		return "", domain.ScanPolicySnapshot{}, nil, err
	}
	now := s.now()
	scopeJSON, _ := json.Marshal(map[string]any{
		"principal_id":     authState.OwnerID,
		"auth_epoch":       authState.AuthEpoch,
		"origin":           "manager_mcp",
		"attempt_id":       cred.AttemptID,
		"provider_id":      cred.ProviderID,
		"credential_scope": domain.CredentialScope{Kind: "owner"},
	})
	if err := tx.CreateJob(domain.Job{
		ID:             jobID,
		Kind:           "scan",
		Scope:          scopeJSON,
		ConfigRevision: cfg.Revision,
		Permissions:    perms,
	}); err != nil {
		return "", domain.ScanPolicySnapshot{}, nil, err
	}
	reqScope := domain.ScanRequestedScope{
		Scope:      "library",
		ProjectIDs: uniqueProjects,
		Depth:      policy.Depth,
	}
	run := domain.ScanRun{
		JobID:                jobID,
		PrincipalID:          authState.OwnerID,
		AuthKind:             "owner",
		ScopeHash:            domain.ManagementDigest([]any{"manager_mcp", cred.AttemptID, uniqueProjects, cfg.Revision}),
		RequestedScope:       reqScope,
		EffectivePolicy:      policy,
		ConfigRevision:       cfg.Revision,
		PermissionsRevisions: perms,
		Stage:                "complete",
		EnumerationComplete:  true,
		CapturedAt:           now,
		UpdatedAt:            now,
	}
	if err := tx.CreateScanRun(run, nil); err != nil {
		return "", domain.ScanPolicySnapshot{}, nil, err
	}
	// H3: Transition the synthetic manager proposal job to completed immediately
	// so the daemon's scan worker never picks it up for automatic AI generation.
	claimed, err := tx.ClaimJob(jobID)
	if err != nil {
		return "", domain.ScanPolicySnapshot{}, nil, err
	}
	if err := tx.SetJobResult(jobID, json.RawMessage(`{"origin":"manager_mcp","auto_generation":"disabled"}`)); err != nil {
		return "", domain.ScanPolicySnapshot{}, nil, err
	}
	if err := tx.FinishJob(jobID, claimed.AttemptGeneration, "", nil); err != nil {
		return "", domain.ScanPolicySnapshot{}, nil, err
	}
	if err := tx.BindManagerCredentialScanJob(cred.ID, jobID); err != nil {
		return "", domain.ScanPolicySnapshot{}, nil, err
	}
	return jobID, policy, perms, nil
}

type ProposeRelationArgs struct {
	DocumentID       string                   `json:"document_id"`
	VersionID        string                   `json:"version_id"`
	PagePath         *string                  `json:"page_path,omitempty"`
	RegionID         *string                  `json:"region_id,omitempty"`
	TargetDocumentID string                   `json:"target_document_id"`
	TargetVersionID  string                   `json:"target_version_id"`
	TargetPagePath   *string                  `json:"target_page_path,omitempty"`
	TargetRegionID   *string                  `json:"target_region_id,omitempty"`
	RelationType     string                   `json:"relation_type"`
	MechanismKey     string                   `json:"mechanism_key"`
	EvidenceBasis    string                   `json:"evidence_basis,omitempty"`
	Rationale        string                   `json:"rationale"`
	Uncertainty      string                   `json:"uncertainty,omitempty"`
	Evidence         []domain.FindingEvidence `json:"evidence"`
}

func validateProposalEvidence(tx app.WriteTx, evs []domain.FindingEvidence) ([]string, error) {
	var projectIDs []string
	for _, ev := range evs {
		if ev.VersionID != "" {
			_, d, err := checkVisibleVersion(tx, ev.VersionID)
			if err != nil {
				return nil, domain.ErrInvalidTarget
			}
			projectIDs = append(projectIDs, d.ProjectID)
		}
		if ev.PagePath != "" && domain.ValidatePayloadPath(ev.PagePath) != nil {
			return nil, domain.ErrInvalidTarget
		}
		if ev.RegionID != "" && ev.PagePath == "" {
			return nil, domain.ErrInvalidTarget
		}
	}
	return projectIDs, nil
}

func validateProposalAnchor(tx app.WriteTx, versionID string, pagePath, regionID *string) error {
	if pagePath != nil && domain.ValidatePayloadPath(*pagePath) != nil {
		return domain.ErrInvalidTarget
	}
	if regionID != nil && pagePath == nil {
		return domain.ErrInvalidTarget
	}
	if pagePath != nil {
		v, _, err := checkVisibleVersion(tx, versionID)
		if err != nil {
			return err
		}
		if _, err := tx.QueryEntry(v.ContentSetID, *pagePath); err != nil {
			return domain.ErrInvalidTarget
		}
		if regionID != nil {
			if _, err := tx.VersionRegion(v.ID, *pagePath, *regionID); err != nil {
				return domain.ErrInvalidTarget
			}
		}
	}
	return nil
}

func (s *Service) ProposeRelation(ctx context.Context, cred domain.ManagerCredential, args ProposeRelationArgs) (domain.Finding, error) {
	return s.proposeRelationWithAudit(ctx, cred, args, nil)
}

func (s *Service) proposeRelationWithAudit(ctx context.Context, cred domain.ManagerCredential, args ProposeRelationArgs, audit func(app.WriteTx) error) (domain.Finding, error) {
	var zero domain.Finding
	if args.DocumentID == "" || args.VersionID == "" || args.TargetDocumentID == "" || args.TargetVersionID == "" ||
		strings.TrimSpace(args.RelationType) == "" || strings.TrimSpace(args.MechanismKey) == "" ||
		strings.TrimSpace(args.Rationale) == "" || len(args.Evidence) == 0 {
		return zero, domain.ErrInvalidTarget
	}
	if args.RegionID != nil && args.PagePath == nil || args.TargetRegionID != nil && args.TargetPagePath == nil {
		return zero, domain.ErrInvalidTarget
	}
	// M3: Derive evidence_basis server-side; never trust model-supplied source_verified.
	basis := "explanation_text"
	if args.Uncertainty == "" {
		args.Uncertainty = "low"
	}
	var out domain.Finding
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		if err := checkManagerJobNotCancelled(tx, cred); err != nil {
			return err
		}
		fromV, fromD, err := checkVisibleVersion(tx, args.VersionID)
		if err != nil || fromD.ID != args.DocumentID {
			if err == nil {
				return domain.ErrInvalidTarget
			}
			return err
		}
		targetV, targetD, err := checkVisibleVersion(tx, args.TargetVersionID)
		if err != nil || targetD.ID != args.TargetDocumentID {
			if err == nil {
				return domain.ErrInvalidTarget
			}
			return err
		}
		if err := validateProposalAnchor(tx, fromV.ID, args.PagePath, args.RegionID); err != nil {
			return err
		}
		if err := validateProposalAnchor(tx, targetV.ID, args.TargetPagePath, args.TargetRegionID); err != nil {
			return err
		}
		evProjects, err := validateProposalEvidence(tx, args.Evidence)
		if err != nil {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		// M4: Refuse when category is disabled before creating any scan run or finding.
		var runPtr *domain.ScanRun
		if cred.ScanJobID != nil && *cred.ScanJobID != "" {
			if r, rErr := tx.ScanRun(*cred.ScanJobID); rErr == nil {
				runPtr = &r
			}
		}
		preJobID := ""
		if runPtr != nil {
			preJobID = runPtr.JobID
		}
		policy, err := effectivePolicyForTx(tx, preJobID, cfg, []string{fromD.ProjectID, targetD.ProjectID})
		if err != nil {
			return err
		}
		if policy.AutoApply.RelatedExplanation == "disabled" {
			return fmt.Errorf("%w: related_explanation policy is disabled", domain.ErrDenied)
		}
		scanJobID, _, perms, err := s.ensureAttemptScanRun(tx, cred, cfg, append([]string{fromD.ProjectID, targetD.ProjectID}, evProjects...))
		if err != nil {
			return err
		}
		if r, rErr := tx.ScanRun(scanJobID); rErr == nil {
			runPtr = &r
		}
		facts := loadAttemptFactsTx(tx, cred.AttemptID, runPtr)
		status := "proposed"
		reason := ""
		if facts.EndedWithoutOutput {
			status = "blocked"
			reason = "attempt_no_final_output"
		} else if facts.WebSearchRecorded {
			status = "proposed"
			reason = "web_search_recorded"
		}
		fid, err := service.NewID()
		if err != nil {
			return err
		}
		evRaw, _ := json.Marshal(args.Evidence)
		propMap := map[string]any{
			"target_document_id": targetD.ID,
			"target_version_id":  targetV.ID,
			"relation_type":      args.RelationType,
			"mechanism_key":      args.MechanismKey,
			"evidence_basis":     basis,
		}
		if args.TargetPagePath != nil {
			propMap["target_page_path"] = *args.TargetPagePath
		}
		if args.TargetRegionID != nil {
			propMap["target_region_id"] = *args.TargetRegionID
		}
		stampAttemptFacts(propMap, facts)
		propRaw, _ := json.Marshal(propMap)
		now := s.now()
		docID, verID := fromD.ID, fromV.ID
		// H1: Always record proposals as pending at intake; auto-apply waits for
		// SettleAttemptFindings after has_final_output && !web_search_recorded.
		f := domain.Finding{
			ID:                     fid,
			JobID:                  scanJobID,
			Kind:                   "related_explanation",
			Origin:                 "ai",
			ProjectID:              fromD.ProjectID,
			DocumentID:             &docID,
			VersionID:              &verID,
			PagePath:               args.PagePath,
			RegionID:               args.RegionID,
			Evidence:               evRaw,
			EvidenceFingerprint:    domain.ManagementDigest([]any{"related_explanation", docID, verID, propMap, args.Evidence}),
			Rationale:              args.Rationale,
			Uncertainty:            args.Uncertainty,
			CapturedConfigRevision: cfg.Revision,
			PermissionsRevision:    perms[fromD.ProjectID],
			Proposal:               propRaw,
			Status:                 status,
			ApprovalRequired:       true,
			Reason:                 reason,
			AppliedRef:             json.RawMessage("null"),
			Revision:               1,
			CreatedAt:              now,
			UpdatedAt:              now,
		}
		if _, err := scan.RecordProposalFindingMode(tx, &f, "propose", cfg.Revision, now); err != nil {
			return err
		}
		if audit != nil {
			if err := audit(tx); err != nil {
				return err
			}
		}
		f.ETag = domain.FindingETag(f)
		out = f
		return nil
	})
	return out, err
}

type ProposeTopicArgs struct {
	DocumentID    string                   `json:"document_id"`
	VersionID     string                   `json:"version_id"`
	PagePath      *string                  `json:"page_path,omitempty"`
	RegionID      *string                  `json:"region_id,omitempty"`
	Topic         string                   `json:"topic"`
	EvidenceBasis string                   `json:"evidence_basis,omitempty"`
	Rationale     string                   `json:"rationale"`
	Uncertainty   string                   `json:"uncertainty,omitempty"`
	Evidence      []domain.FindingEvidence `json:"evidence"`
}

func (s *Service) ProposeTopic(ctx context.Context, cred domain.ManagerCredential, args ProposeTopicArgs) (domain.Finding, error) {
	return s.proposeTopicWithAudit(ctx, cred, args, nil)
}

func (s *Service) proposeTopicWithAudit(ctx context.Context, cred domain.ManagerCredential, args ProposeTopicArgs, audit func(app.WriteTx) error) (domain.Finding, error) {
	var zero domain.Finding
	if args.DocumentID == "" || args.VersionID == "" || strings.TrimSpace(args.Topic) == "" ||
		strings.TrimSpace(args.Rationale) == "" || len(args.Evidence) == 0 {
		return zero, domain.ErrInvalidTarget
	}
	if args.RegionID != nil && args.PagePath == nil {
		return zero, domain.ErrInvalidTarget
	}
	if args.EvidenceBasis != "" && args.EvidenceBasis != "explanation_text" && args.EvidenceBasis != "source_verified" {
		return zero, domain.ErrInvalidTarget
	}
	// M3: Derive evidence_basis server-side; never trust model-supplied source_verified.
	basis := "explanation_text"
	if args.Uncertainty == "" {
		args.Uncertainty = "low"
	}
	var out domain.Finding
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		if err := checkManagerJobNotCancelled(tx, cred); err != nil {
			return err
		}
		v, d, err := checkVisibleVersion(tx, args.VersionID)
		if err != nil || d.ID != args.DocumentID {
			if err == nil {
				return domain.ErrInvalidTarget
			}
			return err
		}
		if err := validateProposalAnchor(tx, v.ID, args.PagePath, args.RegionID); err != nil {
			return err
		}
		evProjects, err := validateProposalEvidence(tx, args.Evidence)
		if err != nil {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		// M4: Refuse when category is disabled before creating any scan run or finding.
		var runPtr *domain.ScanRun
		if cred.ScanJobID != nil && *cred.ScanJobID != "" {
			if r, rErr := tx.ScanRun(*cred.ScanJobID); rErr == nil {
				runPtr = &r
			}
		}
		preJobID := ""
		if runPtr != nil {
			preJobID = runPtr.JobID
		}
		policy, err := effectivePolicyForTx(tx, preJobID, cfg, []string{d.ProjectID})
		if err != nil {
			return err
		}
		if policy.AutoApply.TopicAssignment == "disabled" {
			return fmt.Errorf("%w: topic_assignment policy is disabled", domain.ErrDenied)
		}
		scanJobID, _, perms, err := s.ensureAttemptScanRun(tx, cred, cfg, append([]string{d.ProjectID}, evProjects...))
		if err != nil {
			return err
		}
		if r, rErr := tx.ScanRun(scanJobID); rErr == nil {
			runPtr = &r
		}
		facts := loadAttemptFactsTx(tx, cred.AttemptID, runPtr)
		status := "proposed"
		reason := ""
		if facts.EndedWithoutOutput {
			status = "blocked"
			reason = "attempt_no_final_output"
		} else if facts.WebSearchRecorded {
			status = "proposed"
			reason = "web_search_recorded"
		}
		fid, err := service.NewID()
		if err != nil {
			return err
		}
		evRaw, _ := json.Marshal(args.Evidence)
		propMap := map[string]any{
			"topic":          args.Topic,
			"evidence_basis": basis,
		}
		stampAttemptFacts(propMap, facts)
		propRaw, _ := json.Marshal(propMap)
		now := s.now()
		docID, verID := d.ID, v.ID
		// H1: Always record proposals as pending at intake; auto-apply waits for
		// SettleAttemptFindings after has_final_output && !web_search_recorded.
		f := domain.Finding{
			ID:                     fid,
			JobID:                  scanJobID,
			Kind:                   "topic_assignment",
			Origin:                 "ai",
			ProjectID:              d.ProjectID,
			DocumentID:             &docID,
			VersionID:              &verID,
			PagePath:               args.PagePath,
			RegionID:               args.RegionID,
			Evidence:               evRaw,
			EvidenceFingerprint:    domain.ManagementDigest([]any{"topic_assignment", docID, verID, propMap, args.Evidence}),
			Rationale:              args.Rationale,
			Uncertainty:            args.Uncertainty,
			CapturedConfigRevision: cfg.Revision,
			PermissionsRevision:    perms[d.ProjectID],
			Proposal:               propRaw,
			Status:                 status,
			ApprovalRequired:       true,
			Reason:                 reason,
			AppliedRef:             json.RawMessage("null"),
			Revision:               1,
			CreatedAt:              now,
			UpdatedAt:              now,
		}
		if _, err := scan.RecordProposalFindingMode(tx, &f, "propose", cfg.Revision, now); err != nil {
			return err
		}
		if audit != nil {
			if err := audit(tx); err != nil {
				return err
			}
		}
		f.ETag = domain.FindingETag(f)
		out = f
		return nil
	})
	return out, err
}

type ProposeTextCorrectionArgs struct {
	DocumentID    string                   `json:"document_id"`
	BaseVersionID string                   `json:"base_version_id"`
	PagePath      string                   `json:"page_path"`
	OldText       string                   `json:"old_text"`
	NewText       string                   `json:"new_text"`
	Rationale     string                   `json:"rationale"`
	Uncertainty   string                   `json:"uncertainty,omitempty"`
	Evidence      []domain.FindingEvidence `json:"evidence"`
}

func (s *Service) ProposeTextCorrection(ctx context.Context, cred domain.ManagerCredential, args ProposeTextCorrectionArgs) (domain.Finding, error) {
	return s.proposeTextCorrectionWithAudit(ctx, cred, args, nil)
}

func (s *Service) proposeTextCorrectionWithAudit(ctx context.Context, cred domain.ManagerCredential, args ProposeTextCorrectionArgs, audit func(app.WriteTx) error) (domain.Finding, error) {
	var zero domain.Finding
	if args.DocumentID == "" || args.BaseVersionID == "" || domain.ValidatePayloadPath(args.PagePath) != nil ||
		args.OldText == "" || args.OldText == args.NewText ||
		strings.TrimSpace(args.Rationale) == "" || len(args.Evidence) == 0 {
		return zero, domain.ErrInvalidTarget
	}
	if args.Uncertainty == "" {
		args.Uncertainty = "low"
	}
	var out domain.Finding
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		if err := checkManagerJobNotCancelled(tx, cred); err != nil {
			return err
		}
		v, d, err := checkVisibleVersion(tx, args.BaseVersionID)
		if err != nil || d.ID != args.DocumentID {
			if err == nil {
				return domain.ErrInvalidTarget
			}
			return err
		}
		entry, err := tx.QueryEntry(v.ContentSetID, args.PagePath)
		if err != nil {
			return err
		}
		if entry.Kind != "file" {
			return domain.ErrInvalidTarget
		}
		evProjects, err := validateProposalEvidence(tx, args.Evidence)
		if err != nil {
			return err
		}
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		var runPtr *domain.ScanRun
		if cred.ScanJobID != nil && *cred.ScanJobID != "" {
			if r, rErr := tx.ScanRun(*cred.ScanJobID); rErr == nil {
				runPtr = &r
			}
		}
		preJobID := ""
		if runPtr != nil {
			preJobID = runPtr.JobID
		}
		policy, err := effectivePolicyForTx(tx, preJobID, cfg, []string{d.ProjectID})
		if err != nil {
			return err
		}
		if policy.TextCorrection == "disabled" {
			return fmt.Errorf("%w: text_correction policy is disabled", domain.ErrDenied)
		}
		scanJobID, _, perms, err := s.ensureAttemptScanRun(tx, cred, cfg, append([]string{d.ProjectID}, evProjects...))
		if err != nil {
			return err
		}
		if r, rErr := tx.ScanRun(scanJobID); rErr == nil {
			runPtr = &r
		}
		facts := loadAttemptFactsTx(tx, cred.AttemptID, runPtr)
		fid, err := service.NewID()
		if err != nil {
			return err
		}
		propMap := map[string]any{
			"origin_unit": map[string]any{
				"project_id":  d.ProjectID,
				"document_id": d.ID,
				"version_id":  v.ID,
			},
			"correction": map[string]any{
				"page_path": args.PagePath,
				"old_text":  args.OldText,
				"new_text":  args.NewText,
			},
		}
		stampAttemptFacts(propMap, facts)
		propRaw, _ := json.Marshal(propMap)
		evRaw, _ := json.Marshal(args.Evidence)
		now := s.now()
		docID, verID, pagePath := d.ID, v.ID, args.PagePath
		status := "proposed"
		reason := ""
		if facts.EndedWithoutOutput {
			status = "blocked"
			reason = "attempt_no_final_output"
		} else if facts.WebSearchRecorded {
			status = "proposed"
			reason = "web_search_recorded"
		}
		f := domain.Finding{
			ID:                     fid,
			JobID:                  scanJobID,
			Kind:                   "new_version_proposal",
			Origin:                 "ai",
			ProjectID:              d.ProjectID,
			DocumentID:             &docID,
			VersionID:              &verID,
			PagePath:               &pagePath,
			Evidence:               evRaw,
			EvidenceFingerprint:    domain.ManagementDigest([]any{"text_correction", docID, verID, pagePath, args.OldText, args.NewText, args.Evidence}),
			Rationale:              args.Rationale,
			Uncertainty:            args.Uncertainty,
			CapturedConfigRevision: cfg.Revision,
			PermissionsRevision:    perms[d.ProjectID],
			Proposal:               propRaw,
			Status:                 status,
			ApprovalRequired:       true, // text corrections never auto-publish
			Reason:                 reason,
			AppliedRef:             json.RawMessage("null"),
			Revision:               1,
			CreatedAt:              now,
			UpdatedAt:              now,
		}
		// H1: Always record proposals as pending at intake; auto-draft waits for
		// SettleAttemptFindings after has_final_output && !web_search_recorded.
		if _, err := scan.RecordProposalFindingMode(tx, &f, "propose", cfg.Revision, now); err != nil {
			return err
		}
		if audit != nil {
			if err := audit(tx); err != nil {
				return err
			}
		}
		f.ETag = domain.FindingETag(f)
		out = f
		return nil
	})
	return out, err
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
