package dolgorae

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

const (
	// Dolgorae mailbox limits verified at commit da6c8a62611ebc54e81fd93601f9765982258c22.
	MaxMailboxMessagesPerSession = 256
	MaxMailboxMessageBytes       = 1_048_576
)

// ObjectReader reads immutable stored object bytes under a pin.
type ObjectReader interface {
	Read(context.Context, domain.Object, domain.Pin, func(io.ReadSeeker) error) error
}

// CollectedNote is one session-authored note read back from Dolgorae's mailbox.
type CollectedNote struct {
	MessageID string
	Kind      string
	Subject   string
	Body      string
	CreatedAt string
}

// WorkspaceSessionOutput captures the structured final output returned by a
// workspace-writing session so providers without native file deletion can
// declare removed_paths identically to providers that delete on disk.
type WorkspaceSessionOutput struct {
	ChangedPaths []string `json:"changed_paths,omitempty"`
	RemovedPaths []string `json:"removed_paths,omitempty"`
	Summary      string   `json:"summary,omitempty"`
}

// WorkspaceOutputSchema returns the closed JSON schema supplied to Dolgorae
// for workspace-writing sessions so changed_paths and removed_paths are
// structured consistently across providers (M1).
func WorkspaceOutputSchema() json.RawMessage {
	return json.RawMessage(`{"type":"object","additionalProperties":false,"required":["changed_paths","removed_paths","summary"],"properties":{"changed_paths":{"type":"array","items":{"type":"string","minLength":1}},"removed_paths":{"type":"array","items":{"type":"string","minLength":1}},"summary":{"type":"string"}}}`)
}

// ParseWorkspaceOutput parses structured final output from TurnAssistantOutput,
// falling back to inline JSON text when structured_output is absent. It fails
// closed when structured_output_omitted is true, when non-empty JSON fails to
// parse, or when any path fails ValidatePayloadPath (M1).
func ParseWorkspaceOutput(msg *TurnAssistantOutput) (WorkspaceSessionOutput, error) {
	var out WorkspaceSessionOutput
	if msg == nil {
		return out, nil
	}
	if msg.StructuredOutputOmitted {
		return out, fmt.Errorf("%w: structured output omitted by daemon", domain.ErrContentIntegrity)
	}
	raw := bytes.TrimSpace(msg.StructuredOutput)
	if len(raw) == 0 && msg.InlineText != nil {
		trimmed := strings.TrimSpace(*msg.InlineText)
		if strings.HasPrefix(trimmed, "{") {
			raw = []byte(trimmed)
		}
	}
	if len(raw) == 0 {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return out, fmt.Errorf("%w: invalid workspace structured output JSON", domain.ErrInvalidTarget)
	}
	seenChanged := map[string]bool{}
	changed := make([]string, 0, len(out.ChangedPaths))
	for _, p := range out.ChangedPaths {
		if err := domain.ValidatePayloadPath(p); err != nil {
			return WorkspaceSessionOutput{}, fmt.Errorf("%w: invalid changed_path %q", domain.ErrInvalidTarget, p)
		}
		if !seenChanged[p] {
			seenChanged[p] = true
			changed = append(changed, p)
		}
	}
	seenRemoved := map[string]bool{}
	removed := make([]string, 0, len(out.RemovedPaths))
	for _, p := range out.RemovedPaths {
		if err := domain.ValidatePayloadPath(p); err != nil {
			return WorkspaceSessionOutput{}, fmt.Errorf("%w: invalid removed_path %q", domain.ErrInvalidTarget, p)
		}
		if !seenRemoved[p] {
			seenRemoved[p] = true
			removed = append(removed, p)
		}
	}
	sort.Strings(changed)
	sort.Strings(removed)
	out.ChangedPaths = changed
	out.RemovedPaths = removed
	return out, nil
}

// ValidateRemovedPathsAgainstBase verifies every declared removed path matches
// at least one file (or directory prefix) present in the base version (M1).
func ValidateRemovedPathsAgainstBase(removedPaths []string, baseFiles map[string]bool) error {
	for _, rem := range removedPaths {
		matched := baseFiles[rem]
		if !matched {
			prefix := rem + "/"
			for bp := range baseFiles {
				if strings.HasPrefix(bp, prefix) {
					matched = true
					break
				}
			}
		}
		if !matched {
			return fmt.Errorf("%w: removed_path %q does not exist in base version", domain.ErrInvalidTarget, rem)
		}
	}
	return nil
}

// isWebSearchToolName identifies real provider web-search/fetch tool names
// without misclassifying local code search tools such as Claude's Grep (M3).
func isWebSearchToolName(toolName string) bool {
	lower := strings.ToLower(strings.TrimSpace(toolName))
	if lower == "" {
		return false
	}
	switch lower {
	case "web_search", "websearch", "web_fetch", "webfetch",
		"google_search", "search_web", "open_page", "openpage",
		"browser_search", "read_url_content", "internet_search":
		return true
	}
	// Agy ACP reports human-readable titles as tool_name (e.g. "Searching the web").
	if strings.Contains(lower, "web_search") ||
		strings.Contains(lower, "web search") ||
		strings.Contains(lower, "search_web") ||
		strings.Contains(lower, "searching the web") ||
		strings.Contains(lower, "web_fetch") ||
		strings.Contains(lower, "web fetch") ||
		strings.Contains(lower, "fetching url") ||
		strings.Contains(lower, "read_url_content") {
		return true
	}
	return false
}

// ExtractWebSearchActivity inspects Dolgorae timeline items (`tool_activity`)
// and returns recorded web search usage, unique queries, and unique URLs.
// When complete is false (timeline fetch failed or exceeded pagination cap),
// it fails closed by reporting Used: true (M3).
func ExtractWebSearchActivity(items []TimelineItem, complete bool) *domain.DolgoraeWebSearchActivity {
	used := false
	seenQ := map[string]bool{}
	seenU := map[string]bool{}
	var queries []string
	var urls []string
	for _, it := range items {
		if it.Kind != "tool_activity" || len(it.Payload) == 0 {
			continue
		}
		var payload struct {
			ToolName string   `json:"tool_name"`
			Query    *string  `json:"query"`
			URLs     []string `json:"urls"`
		}
		if json.Unmarshal(it.Payload, &payload) != nil {
			continue
		}
		if !isWebSearchToolName(payload.ToolName) {
			continue
		}
		used = true
		if payload.Query != nil {
			q := strings.TrimSpace(*payload.Query)
			if q != "" && !seenQ[q] {
				seenQ[q] = true
				queries = append(queries, q)
			}
		}
		for _, u := range payload.URLs {
			u = strings.TrimSpace(u)
			if u != "" && !seenU[u] {
				seenU[u] = true
				urls = append(urls, u)
			}
		}
	}
	if !used && complete {
		return nil
	}
	act := &domain.DolgoraeWebSearchActivity{
		Used:    true,
		Queries: queries,
		URLs:    urls,
	}
	if len(queries) == 0 && len(urls) == 0 {
		act.Note = "none reported"
	}
	return act
}

// PopulateBaseVersion writes all regular files from baseVersionID into resultDir,
// preserving exact immutable bytes. It refuses stale base versions, symlinks,
// and any path escaping resultDir.
func PopulateBaseVersion(ctx context.Context, store app.Store, reader ObjectReader, documentID, baseVersionID, resultDir string) (domain.Version, error) {
	if store == nil || reader == nil || baseVersionID == "" || !filepath.IsAbs(resultDir) {
		return domain.Version{}, domain.ErrInvalidTarget
	}
	var baseVer domain.Version
	var entries []domain.Entry
	err := store.Write(ctx, func(tx app.WriteTx) error {
		v, err := tx.PublishedVersion(baseVersionID)
		if err != nil {
			return err
		}
		if documentID != "" && v.DocumentID != documentID {
			return domain.ErrInvalidTarget
		}
		doc, err := tx.Document(v.DocumentID)
		if err != nil {
			return err
		}
		if doc.Lifecycle == "trash" || doc.Lifecycle == "purged" || doc.LatestVersionID != v.ID {
			return domain.ErrManagerStaleBase
		}
		after := ""
		for {
			rows, err := tx.Entries(v.ContentSetID, after, 128)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				break
			}
			entries = append(entries, rows...)
			after = rows[len(rows)-1].Path
			if len(rows) < 128 {
				break
			}
		}
		baseVer = v
		return nil
	})
	if err != nil {
		return domain.Version{}, err
	}
	if err := os.MkdirAll(resultDir, 0o700); err != nil {
		return domain.Version{}, err
	}
	rootReal, err := filepath.EvalSymlinks(resultDir)
	if err != nil {
		return domain.Version{}, err
	}
	for _, entry := range entries {
		if entry.Kind == "symlink" {
			return domain.Version{}, fmt.Errorf("%w: base version contains unsupported symlink %q", domain.ErrInvalidTarget, entry.Path)
		}
		if err := domain.ValidatePayloadPath(entry.Path); err != nil {
			return domain.Version{}, err
		}
		dest := filepath.Join(rootReal, filepath.FromSlash(entry.Path))
		if !isConfinedPath(rootReal, dest) {
			return domain.Version{}, domain.ErrInvalidTarget
		}
		if entry.Kind == "directory" {
			if err := os.MkdirAll(dest, 0o700); err != nil {
				return domain.Version{}, err
			}
			continue
		}
		if entry.Kind != "file" {
			return domain.Version{}, fmt.Errorf("%w: base version contains unsupported entry kind %q", domain.ErrInvalidTarget, entry.Kind)
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return domain.Version{}, err
		}
		var obj domain.Object
		if err := store.Write(ctx, func(tx app.WriteTx) error {
			var e error
			obj, e = tx.Object(entry.Hash)
			return e
		}); err != nil {
			return domain.Version{}, err
		}
		if err := reader.Read(ctx, obj, domain.Pin{Kind: "read", OwnerID: "dolgorae-workspace:" + baseVersionID}, func(rs io.ReadSeeker) error {
			f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
			if err != nil {
				return err
			}
			_, cpErr := io.Copy(f, rs)
			return errors.Join(cpErr, f.Close())
		}); err != nil {
			return domain.Version{}, err
		}
	}
	return baseVer, nil
}

// isConfinedPath verifies target is strictly inside root using cleaned paths.
func isConfinedPath(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

func isRemovedPath(rel string, removed []string) bool {
	for _, rem := range removed {
		if rel == rem || strings.HasPrefix(rel, rem+"/") {
			return true
		}
	}
	return false
}

// CapturedWorkspaceFile represents one verified regular file inside resultDir.
type CapturedWorkspaceFile struct {
	Path string
	Data []byte
	Hash string
	Size int64
}

// CaptureWorkspaceFiles reads all regular files strictly confined inside
// resultDir, excluding removedPaths. Any symlink, non-regular file, or escape
// outside resultDir is refused with domain.ErrInvalidTarget.
func CaptureWorkspaceFiles(resultDir string, removedPaths []string) ([]CapturedWorkspaceFile, error) {
	if !filepath.IsAbs(resultDir) {
		return nil, domain.ErrInvalidTarget
	}
	info, err := os.Lstat(resultDir)
	if err != nil {
		return nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, fmt.Errorf("%w: workspace result directory must be a real directory", domain.ErrInvalidTarget)
	}
	rootReal, err := filepath.EvalSymlinks(resultDir)
	if err != nil {
		return nil, err
	}
	var files []CapturedWorkspaceFile
	err = filepath.WalkDir(rootReal, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if path == rootReal {
			return nil
		}
		if !isConfinedPath(rootReal, path) {
			return fmt.Errorf("%w: path escapes workspace", domain.ErrInvalidTarget)
		}
		linfo, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if linfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%w: symlinks are not allowed in workspace capture", domain.ErrInvalidTarget)
		}
		if d.IsDir() {
			return nil
		}
		if !linfo.Mode().IsRegular() {
			return fmt.Errorf("%w: non-regular file in workspace capture", domain.ErrInvalidTarget)
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil || !isConfinedPath(rootReal, resolved) {
			return fmt.Errorf("%w: resolved path escapes workspace", domain.ErrInvalidTarget)
		}
		rel, err := filepath.Rel(rootReal, resolved)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if err := domain.ValidatePayloadPath(relSlash); err != nil {
			return fmt.Errorf("%w: invalid workspace path %q", domain.ErrInvalidTarget, relSlash)
		}
		if isRemovedPath(relSlash, removedPaths) {
			return nil
		}
		data, err := os.ReadFile(resolved)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		files = append(files, CapturedWorkspaceFile{
			Path: relSlash,
			Data: data,
			Hash: hex.EncodeToString(sum[:]),
			Size: int64(len(data)),
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files, nil
}

// ArchiveWorkspaceResult captures verified workspace files (excluding
// removedPaths and refusing symlinks/escapes) into a deterministic ZIP archive
// matching importer.Codec.Expand expectations.
func ArchiveWorkspaceResult(resultDir string, removedPaths []string, w io.Writer, guard func() error) (int64, string, []string, error) {
	files, err := CaptureWorkspaceFiles(resultDir, removedPaths)
	if err != nil {
		return 0, "", nil, err
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	paths := make([]string, 0, len(files))
	for _, f := range files {
		if guard != nil {
			if err := guard(); err != nil {
				_ = zw.Close()
				return 0, "", nil, err
			}
		}
		hdr := &zip.FileHeader{
			Name:   f.Path,
			Method: zip.Deflate,
		}
		hdr.SetMode(0o644)
		ew, err := zw.CreateHeader(hdr)
		if err != nil {
			_ = zw.Close()
			return 0, "", nil, err
		}
		if _, err := ew.Write(f.Data); err != nil {
			_ = zw.Close()
			return 0, "", nil, err
		}
		paths = append(paths, f.Path)
	}
	if err := zw.Close(); err != nil {
		return 0, "", nil, err
	}
	raw := buf.Bytes()
	sum := sha256.Sum256(raw)
	if _, err := w.Write(raw); err != nil {
		return 0, "", nil, err
	}
	return int64(len(raw)), hex.EncodeToString(sum[:]), paths, nil
}

// BuildWorkspaceDraft creates an unpublished draft candidate (`state: "ready"`)
// from a verified workspace-writing result directory via the existing draft
// engine (importer.WriteCandidateManifest + local_authoring draft). It refuses
// unconfirmed exit proof, stale bases, symlinks, and path escapes, and NEVER
// publishes automatically (T-012-06-02, T-012-06-03).
func BuildWorkspaceDraft(
	ctx context.Context,
	store app.Store,
	bytesPort work.ProviderBytes,
	ownerID string,
	projectID string,
	documentID string, // empty for new document
	baseVersionID string, // empty for new document
	title string,
	resultDir string,
	removedPaths []string,
	exitProof *domain.DolgoraeExitProof,
	now time.Time,
) (domain.DraftView, []string, error) {
	if exitProof == nil || !exitProof.WorkspaceCaptureAllowed {
		return domain.DraftView{}, nil, fmt.Errorf("%w: workspace capture refused without confirmed exit proof", domain.ErrPrecondition)
	}
	if store == nil || bytesPort == nil || projectID == "" {
		return domain.DraftView{}, nil, domain.ErrInvalidTarget
	}
	isNew := documentID == ""
	if isNew && baseVersionID != "" {
		return domain.DraftView{}, nil, domain.ErrInvalidTarget
	}
	if !isNew && baseVersionID == "" {
		return domain.DraftView{}, nil, domain.ErrInvalidTarget
	}

	files, err := CaptureWorkspaceFiles(resultDir, removedPaths)
	if err != nil {
		return domain.DraftView{}, nil, err
	}
	if len(files) == 0 {
		return domain.DraftView{}, nil, fmt.Errorf("%w: workspace result directory contains no files", domain.ErrInvalidTarget)
	}

	// Pre-check project/document/base currency before writing objects.
	var (
		baseVer     domain.Version
		docTitle    string
		docPurpose  string
		projName    string
		docRev      int64
		authEpoch   string
		permRev     int64
		configRev   int64
		resolvedOwn string
	)
	if err := store.Write(ctx, func(tx app.WriteTx) error {
		st, err := tx.AuthState()
		if err != nil {
			return err
		}
		if ownerID != "" && ownerID != st.OwnerID {
			return domain.ErrDenied
		}
		resolvedOwn = st.OwnerID
		authEpoch = st.AuthEpoch
		sc, err := tx.Scope(projectID)
		if err != nil {
			return err
		}
		if sc.Project.Lifecycle != "active" {
			return domain.ErrNotFound
		}
		projName = sc.Project.Name
		permRev = sc.Project.PermissionsRevision
		cfg, err := tx.Configuration()
		if err != nil {
			return err
		}
		configRev = cfg.Revision
		if !isNew {
			d, err := tx.Document(documentID)
			if err != nil {
				return err
			}
			if d.ProjectID != projectID || d.Lifecycle == "trash" || d.Lifecycle == "purged" {
				return domain.ErrNotFound
			}
			if d.LatestVersionID != baseVersionID {
				return domain.ErrManagerStaleBase
			}
			v, err := tx.PublishedVersion(baseVersionID)
			if err != nil {
				return err
			}
			baseVer = v
			docTitle = d.Title
			docPurpose = v.DocumentPurpose
			docRev = d.Revision
		}
		return nil
	}); err != nil {
		return domain.DraftView{}, nil, err
	}

	setID, err := service.NewID()
	if err != nil {
		return domain.DraftView{}, nil, err
	}
	draftID, err := service.NewID()
	if err != nil {
		return domain.DraftView{}, nil, err
	}
	jobID, err := service.NewID()
	if err != nil {
		return domain.DraftView{}, nil, err
	}
	newVersionID, err := service.NewID()
	if err != nil {
		return domain.DraftView{}, nil, err
	}
	allocDocID := documentID
	if isNew {
		allocDocID, err = service.NewID()
		if err != nil {
			return domain.DraftView{}, nil, err
		}
		docRev = 1
	}
	if strings.TrimSpace(title) == "" {
		title = docTitle
	}
	if strings.TrimSpace(title) == "" {
		title = "Workspace candidate"
	}

	// Store files under temporary pins released at function exit.
	var pins []string
	defer func() {
		for _, pid := range pins {
			pid := pid
			_ = store.Write(context.Background(), func(tx app.WriteTx) error {
				return tx.ReleasePin(pid)
			})
		}
	}()

	dirSet := map[string]bool{}
	entries := make([]domain.Entry, 0, len(files))
	capturedPaths := make([]string, 0, len(files))
	for _, f := range files {
		pinID := "dolgorae-ws:" + draftID + ":" + f.Path
		obj, err := bytesPort.Put(ctx, bytes.NewReader(f.Data), func(tx app.WriteTx, o domain.Object) error {
			return tx.AcquirePin(domain.Pin{ID: pinID, Kind: "import", OwnerID: draftID, Hash: o.Hash})
		})
		if err != nil {
			return domain.DraftView{}, nil, err
		}
		pins = append(pins, pinID)
		parts := strings.Split(f.Path, "/")
		for i := 1; i < len(parts); i++ {
			dir := strings.Join(parts[:i], "/")
			dirSet[dir] = true
		}
		entries = append(entries, domain.Entry{
			ContentSetID: setID,
			Path:         f.Path,
			Kind:         "file",
			Hash:         obj.Hash,
			Size:         obj.Size,
		})
		capturedPaths = append(capturedPaths, f.Path)
	}
	for dir := range dirSet {
		entries = append(entries, domain.Entry{ContentSetID: setID, Path: dir, Kind: "directory"})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })

	h := sha256.New()
	var defaultPage *string
	var firstHTML string
	for _, e := range entries {
		line, err := importer.InventoryLine(e)
		if err != nil {
			return domain.DraftView{}, nil, err
		}
		_, _ = h.Write(line)
		if e.Kind == "file" {
			if e.Path == "index.html" {
				p := e.Path
				defaultPage = &p
			} else if firstHTML == "" && domain.IsHTMLPath(e.Path) {
				firstHTML = e.Path
			}
		}
	}
	if defaultPage == nil && firstHTML != "" {
		p := firstHTML
		defaultPage = &p
	}
	payloadSHA := hex.EncodeToString(h.Sum(nil))
	nowStr := now.UTC().Format(time.RFC3339Nano)
	var basePtr *string
	var docPtr *string
	if !isNew {
		b := baseVersionID
		basePtr = &b
		d := documentID
		docPtr = &d
	}
	docMeta := map[string]any{
		"id":         allocDocID,
		"project_id": projectID,
		"title":      title,
	}
	if docPurpose != "" {
		docMeta["purpose"] = docPurpose
	}
	if projName != "" {
		docMeta["project_name_snapshot"] = projName
	}
	metaBytes, err := json.Marshal(map[string]any{
		"schema_version": "1.0",
		"viewer_profile": "html_js_v1",
		"source_basis":   "unverified",
		"document":       docMeta,
		"version": map[string]any{
			"id":              newVersionID,
			"base_version_id": basePtr,
			"source_intent":   nil,
			"created_at":      nowStr,
		},
		"content": map[string]any{
			"default_page":   defaultPage,
			"inventory":      "/api/v1/versions/" + newVersionID + "/files",
			"payload_sha256": payloadSHA,
		},
	})
	if err != nil {
		return domain.DraftView{}, nil, err
	}

	importIntent := domain.ImportIntent{
		JobID:               jobID,
		ProjectID:           projectID,
		DocumentID:          allocDocID,
		VersionID:           newVersionID,
		BaseVersionID:       baseVersionID,
		NewDocument:         isNew,
		DocumentRevision:    docRev,
		ContentSetID:        setID,
		PayloadSHA:          payloadSHA,
		Title:               title,
		DocumentPurpose:     docPurpose,
		ProjectNameSnapshot: projName,
		CreatedAt:           nowStr,
	}
	manifestVer := domain.Version{
		ID:                  newVersionID,
		DocumentID:          allocDocID,
		BaseVersionID:       baseVersionID,
		ContentSetID:        setID,
		Title:               title,
		DefaultPage:         defaultPage,
		ViewerProfile:       "html_js_v1",
		SourceBasis:         "unverified",
		Metadata:            metaBytes,
		PayloadSHA:          payloadSHA,
		DocumentPurpose:     docPurpose,
		ProjectNameSnapshot: projName,
	}
	var manifestBuf bytes.Buffer
	if err := importer.WriteCandidateManifest(&manifestBuf, importIntent, manifestVer, nil); err != nil {
		return domain.DraftView{}, nil, err
	}
	manifestPin := "dolgorae-ws:" + draftID + ":manifest"
	manifestObj, err := bytesPort.Put(ctx, bytes.NewReader(manifestBuf.Bytes()), func(tx app.WriteTx, o domain.Object) error {
		return tx.AcquirePin(domain.Pin{ID: manifestPin, Kind: "import", OwnerID: draftID, Hash: o.Hash})
	})
	if err != nil {
		return domain.DraftView{}, nil, err
	}
	pins = append(pins, manifestPin)

	var view domain.DraftView
	err = store.Write(ctx, func(tx app.WriteTx) error {
		// Re-check stale base atomically at commit time (T-012-06-02).
		if !isNew {
			curDoc, err := tx.Document(documentID)
			if err != nil {
				return err
			}
			if curDoc.LatestVersionID != baseVer.ID {
				return domain.ErrManagerStaleBase
			}
		}
		if err := tx.CreateContentSet(setID, app.EmptyInventorySHA256); err != nil {
			return err
		}
		for _, ne := range entries {
			if err := tx.StageEntry(ne); err != nil {
				return err
			}
		}
		if err := tx.SealContentSetDigest(setID, payloadSHA); err != nil {
			return err
		}
		workID, err := service.NewID()
		if err != nil {
			return err
		}
		lib, err := tx.Library()
		if err != nil {
			return err
		}
		if err := tx.PutAuthoringWork(domain.AuthoringWork{
			ID:            workID,
			ProjectID:     projectID,
			PrincipalID:   resolvedOwn,
			DocumentID:    docPtr,
			BaseVersionID: basePtr,
			DraftID:       draftID,
			Revision:      1,
			Runtime:       lib.RuntimeGeneration,
			Released:      true,
		}, 0); err != nil {
			return err
		}
		jobScope, _ := json.Marshal(map[string]any{
			"principal_id":     resolvedOwn,
			"auth_epoch":       authEpoch,
			"credential_scope": domain.CredentialScope{Kind: "owner"},
		})
		if err := tx.CreateJob(domain.Job{
			ID:             jobID,
			Kind:           "local_authoring",
			Scope:          jobScope,
			ConfigRevision: configRev,
			Permissions:    map[string]int64{projectID: permRev},
		}); err != nil {
			return err
		}
		draft := domain.Draft{
			Origin:              "local_authoring",
			ID:                  draftID,
			ProjectID:           projectID,
			DocumentID:          docPtr,
			BaseVersionID:       basePtr,
			AllocatedDocumentID: allocDocID,
			JobID:               jobID,
			ProposedVersionID:   newVersionID,
			State:               "preparing",
			Intent:              "draft",
			CreatedAt:           nowStr,
			UpdatedAt:           nowStr,
			DocumentPurpose:     docPurpose,
			ProjectNameSnapshot: projName,
		}
		if err := tx.CreateDraft(draft); err != nil {
			return err
		}
		if err := tx.CreateLocalDraftIntent(domain.LocalDraftIntent{
			JobID:               jobID,
			DraftID:             draftID,
			WorkID:              workID,
			PrincipalID:         resolvedOwn,
			AuthEpoch:           authEpoch,
			PermissionsRevision: permRev,
			Import:              importIntent,
		}); err != nil {
			return err
		}
		draft, err = tx.Draft(draftID)
		if err != nil {
			return err
		}
		draft.ContentOrigin = "local_authoring"
		draft.State = "ready"
		draft.ContentSetID = setID
		draft.PayloadSHA = payloadSHA
		draft.ManifestSHA = manifestObj.Hash
		draft.Metadata = metaBytes
		draft.UpdatedAt = nowStr
		if err := tx.UpdateDraft(draft, draft.Revision); err != nil {
			return err
		}
		j, err := tx.ClaimJob(jobID)
		if err != nil {
			return err
		}
		resJSON, _ := json.Marshal(map[string]any{
			"candidate_origin": "local_authoring",
			"draft_id":         draftID,
			"base_version_id":  baseVersionID,
			"new_document":     isNew,
			"removed_paths":    removedPaths,
		})
		if err := tx.SetJobResult(jobID, resJSON); err != nil {
			return err
		}
		if err := tx.FinishJob(jobID, j.AttemptGeneration, "", nil); err != nil {
			return err
		}
		finalDraft, err := tx.Draft(draftID)
		if err != nil {
			return err
		}
		view = domain.ViewDraft(finalDraft)
		return nil
	})
	if err != nil {
		return domain.DraftView{}, nil, err
	}
	return view, capturedPaths, nil
}

// dedupStrings returns unique non-empty strings preserving first-seen order.
func dedupStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// containsString reports whether target is in list.
func containsString(list []string, target string) bool {
	return slices.Contains(list, target)
}
