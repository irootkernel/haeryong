package importer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"haeryong.local/haeryong/internal/contextrefs"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"sync"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

// Authoring is available only behind verified profile-local control. It never
// starts a service, grants a credential or dispatches a provider.
type Authoring struct {
	Core     *Service
	Profile  service.Profile
	Instance string
	FS       AuthoringFS
	mu       sync.Mutex
}
type AuthoringRequest struct {
	ContextRefs       contextrefs.Refs        `json:"context_refs,omitempty"`
	Action            string                  `json:"action"`
	ProjectID         string                  `json:"project_id,omitempty"`
	WorkID            string                  `json:"work_id,omitempty"`
	DocumentID        *string                 `json:"document_id,omitempty"`
	ReceiptID         string                  `json:"receipt_id,omitempty"`
	Precondition      *domain.WorkspaceUpdate `json:"precondition,omitempty"`
	SubmittedDigest   string                  `json:"submitted_tree_sha256,omitempty"`
	Title             string                  `json:"title,omitempty"`
	DocumentPurpose   *string                 `json:"document_purpose,omitempty"`
	CandidateID       string                  `json:"candidate_id,omitempty"`
	CandidateRevision int64                   `json:"candidate_revision,omitempty"`
}
type AuthoringView struct {
	WorkID               string                 `json:"work_id"`
	ProjectID            string                 `json:"project_id"`
	DocumentID           *string                `json:"document_id"`
	BaseVersionID        *string                `json:"base_version_id"`
	DraftID              string                 `json:"draft_id,omitempty"`
	OperationID          string                 `json:"operation_id,omitempty"`
	Precondition         domain.WorkspaceUpdate `json:"precondition"`
	AbsolutePath         string                 `json:"absolute_path,omitempty"`
	UnsavedBytesBackedUp bool                   `json:"unsaved_bytes_backed_up"`
}

func authoringView(w domain.AuthoringWork, path string) AuthoringView {
	return AuthoringView{WorkID: w.ID, ProjectID: w.ProjectID, DocumentID: w.DocumentID, BaseVersionID: w.BaseVersionID, DraftID: w.DraftID, OperationID: w.OperationID, AbsolutePath: path, Precondition: domain.WorkspaceUpdate{CandidateBaseID: w.CandidateBaseID, CandidateBaseRevision: w.CandidateBaseRevision, WorkID: w.ID, Lease: w.Lease, Runtime: w.Runtime, Revision: w.Revision, Digest: w.Digest, BaseVersionID: w.BaseVersionID}}
}

// Compare physical ancestor identities as well as spelling. EvalSymlinks alone
// does not normalize case aliases on every supported filesystem.
func physicalAncestor(fsys AuthoringFS, ancestor, path string) (bool, error) {
	source, e := fsys.Stat(ancestor)
	if e != nil {
		return false, domain.ErrInvalidTarget
	}
	for current := path; ; current = filepath.Dir(current) {
		info, e := fsys.Stat(current)
		if e == nil && fsys.SameFile(source, info) {
			return true, nil
		}
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return false, domain.ErrInvalidTarget
		}
		if filepath.Dir(current) == current {
			break
		}
	}
	return false, nil
}
func physicalDirectory(fsys AuthoringFS, path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", domain.ErrInvalidTarget
	}
	real, e := fsys.EvalSymlinks(path)
	if e != nil {
		return "", domain.ErrInvalidTarget
	}
	info, e := fsys.Stat(real)
	if e != nil || !info.IsDir() {
		return "", domain.ErrInvalidTarget
	}
	return real, nil
}

// locality checks precede any mkdir. Caller checkout is trusted internal launcher
// context, not model-supplied public metadata. Unknown configured roots refuse.
func (a *Authoring) location(ctx context.Context, w domain.AuthoringWork, checkout string) (string, error) {
	fsys := a.fsys()
	profile, e := physicalDirectory(fsys, a.Profile.DataDir)
	if e != nil || profile != a.Profile.DataDir {
		return "", domain.ErrInvalidTarget
	}
	caller, e := physicalDirectory(fsys, checkout)
	if e != nil {
		return "", e
	}
	storage, e := physicalDirectory(fsys, filepath.Join(profile, "storage"))
	if e != nil || storage != filepath.Join(profile, "storage") {
		return "", domain.ErrInvalidTarget
	}
	if !idPattern.MatchString(w.ID) || !idPattern.MatchString(w.ProjectID) {
		return "", domain.ErrInvalidTarget
	}
	root := filepath.Join(storage, "provider-spool", w.ProjectID, w.ID)
	forbidden := []string{caller}
	if w.Checkout != "" {
		// A vanished historical caller is not the current invocation. Preserve
		// its physical exclusion while it exists; broken aliases still refuse.
		if _, err := fsys.Lstat(w.Checkout); err == nil {
			original, err := physicalDirectory(fsys, w.Checkout)
			if err != nil {
				return "", err
			}
			forbidden = append(forbidden, original)
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", domain.ErrInvalidTarget
		}
	}
	cfg, e := a.Core.Store.Configuration(ctx)
	if e != nil {
		return "", e
	}
	var config struct {
		Projects map[string]struct {
			Sources []domain.ManagedSourceMapping `json:"sources"`
		} `json:"projects"`
	}
	if json.Unmarshal(cfg.Value, &config) != nil {
		return "", domain.ErrInvalidTarget
	}
	for _, source := range config.Projects[w.ProjectID].Sources {
		sourceRoot, e := physicalDirectory(fsys, source.RootPath)
		if e != nil {
			return "", e
		}
		forbidden = append(forbidden, sourceRoot)
	}
	for _, path := range forbidden {
		contained, e := physicalAncestor(fsys, path, root)
		if e != nil {
			return "", e
		}
		if contained {
			return "", domain.ErrDenied
		}
	}
	// Every existing prefix must resolve to the exact intended physical prefix.
	for _, path := range []string{filepath.Dir(filepath.Dir(root)), filepath.Dir(root), root} {
		real, e := fsys.EvalSymlinks(path)
		if e == nil && real != path {
			return "", domain.ErrDenied
		}
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return "", domain.ErrInvalidTarget
		}
	}
	return root, nil
}
func (a *Authoring) owner(ctx context.Context, tx app.WriteTx, token string) (domain.Session, domain.Library, error) {
	actor, e := a.Core.Auth.AuthenticateWrite(ctx, tx, token)
	if e != nil {
		return actor, domain.Library{}, e
	}
	if actor.Scope.Kind != "owner" {
		return actor, domain.Library{}, domain.ErrDenied
	}
	lib, e := tx.Library()
	if e != nil {
		return actor, lib, e
	}
	if lib.ProfileID != a.Profile.ProfileID || lib.ID != a.Profile.LibraryID || a.Profile.StorageState != "ready" || a.Instance == "" {
		return actor, lib, domain.ErrDenied
	}
	return actor, lib, nil
}
func (a *Authoring) current(ctx context.Context, tx app.WriteTx, token string, p *domain.WorkspaceUpdate) (domain.AuthoringWork, error) {
	return a.currentWork(ctx, tx, token, p, true)
}

// Positive release stops this exact cooperating lease even when another
// publication advanced its document. It never authorizes saving or rebasing.
func (a *Authoring) currentWork(ctx context.Context, tx app.WriteTx, token string, p *domain.WorkspaceUpdate, requireBase bool) (domain.AuthoringWork, error) {
	if p == nil {
		return domain.AuthoringWork{}, sec.ErrMissing
	}
	actor, lib, e := a.owner(ctx, tx, token)
	if e != nil {
		return domain.AuthoringWork{}, e
	}
	w, e := tx.AuthoringWork(p.WorkID)
	if e != nil {
		return w, e
	}
	if w.PrincipalID != actor.PrincipalID || w.Runtime != lib.RuntimeGeneration || w.Runtime != p.Runtime || w.Lease == "" || w.Lease != p.Lease || w.Revision != p.Revision || w.Digest != p.Digest || !reflect.DeepEqual(w.BaseVersionID, p.BaseVersionID) || w.Installing != "" || w.CandidateBaseID != p.CandidateBaseID || w.CandidateBaseRevision != p.CandidateBaseRevision {
		return w, domain.ErrPrecondition
	}
	if w.CandidateBaseID != "" {
		candidate, e := tx.Draft(w.CandidateBaseID)
		if e != nil {
			return w, e
		}
		if candidate.Revision != w.CandidateBaseRevision {
			return w, domain.ErrPrecondition
		}
	}
	if _, e = tx.Scope(w.ProjectID); e != nil {
		return w, e
	}
	if w.DocumentID != nil {
		d, e := tx.Document(*w.DocumentID)
		if e != nil {
			return w, e
		}
		if d.ProjectID != w.ProjectID || d.Lifecycle == "trash" || d.Lifecycle == "purged" {
			return w, domain.ErrNotFound
		}
		if requireBase && (w.BaseVersionID == nil || d.LatestVersionID != *w.BaseVersionID) {
			return w, ErrVersionConflict
		}
	}
	return w, nil
}
func (a *Authoring) Request(ctx context.Context, token, key, checkout string, in AuthoringRequest) (domain.Response, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if !idPattern.MatchString(key) || in.Action != "submit" && in.ContextRefs != nil {
		return domain.Response{}, sec.ErrInvalid
	}
	if in.Precondition != nil {
		if e := a.ValidateSelection(ctx, token, in); e != nil {
			return domain.Response{}, e
		}
	}
	switch in.Action {
	case "submit":
		return a.submit(ctx, token, key, checkout, in)
	case "open", "show", "release", "takeover", "reopen", "materialize":
		return a.control(ctx, token, key, checkout, in)
	default:
		return domain.Response{}, sec.ErrInvalid
	}
}
func (a *Authoring) resolve(tx app.WriteTx, actor domain.Session, in AuthoringRequest) (domain.AuthoringWork, error) {
	if in.WorkID != "" {
		return tx.AuthoringWork(in.WorkID)
	}
	if in.ReceiptID != "" {
		return tx.AuthoringByOperation(actor.PrincipalID, in.ReceiptID)
	}
	if in.DocumentID != nil {
		return tx.AuthoringByDocument(*in.DocumentID)
	}
	return domain.AuthoringWork{}, domain.ErrNotFound
}
func (a *Authoring) control(ctx context.Context, token, key, checkout string, in AuthoringRequest) (domain.Response, error) {
	r, e := a.Core.request(ctx, token, key, "POST", "/local/v1/authoring/"+in.Action, in)
	if e != nil {
		return domain.Response{}, e
	}
	if in.Action != "show" {
		response, found, err := app.Replay(ctx, a.Core.Store, a.Core.Auth.Authority(token), r)
		if err != nil {
			return domain.Response{}, err
		}
		if found {
			return a.localPath(ctx, token, checkout, in.Action, response)
		}
	}
	var w domain.AuthoringWork
	var actor domain.Session
	var lib domain.Library
	var scope domain.ScopeState
	e = a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		actor, lib, e = a.owner(ctx, tx, token)
		if e != nil {
			return e
		}
		w, e = a.resolve(tx, actor, in)
		if errors.Is(e, domain.ErrNotFound) && in.Action == "open" && in.WorkID == "" && in.ReceiptID == "" {
			if in.Precondition != nil {
				return domain.ErrPrecondition
			}
			if !idPattern.MatchString(in.ProjectID) {
				return sec.ErrInvalid
			}
			if scope, e = tx.Scope(in.ProjectID); e != nil {
				return e
			}
			id, e := service.NewID()
			if e != nil {
				return e
			}
			w = domain.AuthoringWork{ID: id, ProjectID: in.ProjectID, DocumentID: in.DocumentID, PrincipalID: actor.PrincipalID, Runtime: lib.RuntimeGeneration}
			if in.DocumentID != nil {
				d, e := tx.Document(*in.DocumentID)
				if e != nil {
					return e
				}
				if d.ProjectID != in.ProjectID || d.Lifecycle == "trash" || d.Lifecycle == "purged" {
					return domain.ErrNotFound
				}
				w.BaseVersionID = strptr(d.LatestVersionID)
			}
			return nil
		}
		if e != nil {
			return e
		}
		if w.PrincipalID != actor.PrincipalID {
			return domain.ErrDenied
		}
		if e = authoringSelection(tx, w, in); e != nil {
			return e
		}
		if w.DraftID != "" && (in.Action == "open" || in.Action == "takeover" || in.Action == "reopen") {
			candidate, e := tx.Draft(w.DraftID)
			if e != nil {
				return e
			}
			w.CandidateBaseID = candidate.ID
			w.CandidateBaseRevision = candidate.Revision
		}
		if scope, e = tx.Scope(w.ProjectID); e != nil {
			return e
		}
		if w.DocumentID != nil {
			d, e := tx.Document(*w.DocumentID)
			if e != nil {
				return e
			}
			if d.Lifecycle == "trash" || d.Lifecycle == "purged" {
				return domain.ErrNotFound
			}
		}
		return nil
	})
	if e != nil {
		return domain.Response{}, e
	}
	root, e := a.location(ctx, w, checkout)
	if e != nil {
		return domain.Response{}, e
	}
	if in.Action == "show" {
		if w.Runtime != lib.RuntimeGeneration {
			root = ""
		}
		return domain.Response{Status: 200, Body: encoded(authoringView(w, root))}, nil
	}
	if in.Action == "materialize" {
		return a.materialize(ctx, token, key, checkout, in, w, root)
	}
	if in.Action == "release" {
		return app.Execute(ctx, a.Core.Store, a.Core.Auth.Authority(token), r, nil, func(tx app.WriteTx, _ domain.Receipt) (domain.Response, error) {
			current, e := a.currentWork(ctx, tx, token, in.Precondition, false)
			if e != nil {
				return domain.Response{}, e
			}
			current.Released = true
			current.OperationID = key
			if e = tx.PutAuthoringWork(current, current.Revision); e != nil {
				return domain.Response{}, e
			}
			w, e = tx.AuthoringWork(w.ID)
			if e != nil {
				return domain.Response{}, e
			}
			return domain.Response{Status: 200, Body: encoded(authoringView(w, ""))}, nil
		})
	}
	if w.Installing != "" && in.Action != "reopen" {
		return domain.Response{}, domain.ErrReconciliation
	}
	if w.Revision > 0 && w.Runtime != lib.RuntimeGeneration && in.Action != "reopen" {
		return domain.Response{}, domain.ErrPrecondition
	}
	if w.Lease != "" && !w.Released && in.Action != "takeover" && in.Action != "reopen" {
		return domain.Response{}, domain.ErrConflict
	}
	if in.Action == "reopen" && w.Runtime == lib.RuntimeGeneration && w.Lease != "" && !w.Released {
		return domain.Response{}, domain.ErrConflict
	}
	// An initial document binding is not issued until its exact prior material
	// and lease commit. Retry unissued bindings after preparation/install faults.
	unissuedDocument := w.DocumentID != nil && w.Lease == ""
	// Reopen after restore selects only saved material; rollback work is never read.
	fsys := a.fsys()
	if in.Action == "reopen" || unissuedDocument {
		if w.Revision == 0 {
			if e = a.Core.Store.Write(ctx, func(tx app.WriteTx) error { w.Checkout = checkout; return tx.PutAuthoringWork(w, 0) }); e != nil {
				return domain.Response{}, e
			}
			w.Revision = 1
		}
		if _, e = fsys.Lstat(root); e == nil && w.Runtime != lib.RuntimeGeneration {
			return domain.Response{}, domain.ErrConflict
		}
		if _, statErr := fsys.Lstat(root); statErr == nil && w.Installing == "" && !unissuedDocument {
			if in.Precondition == nil || in.Precondition.Revision != w.Revision || in.Precondition.Lease != w.Lease || !w.Released {
				return domain.Response{}, domain.ErrPrecondition
			}
			digest, err := AuthoringDigestFS(ctx, fsys, root)
			if err != nil || digest != w.Digest {
				return domain.Response{}, domain.ErrPrecondition
			}
		}
		if e = a.restoreMaterial(ctx, token, &w, root); e != nil {
			return domain.Response{}, e
		}
		w.Installing = ""
	} else {
		if _, err := fsys.Lstat(root); errors.Is(err, os.ErrNotExist) && w.Lease != "" {
			return domain.Response{}, domain.ErrReconciliation
		} else if err != nil && !errors.Is(err, os.ErrNotExist) {
			return domain.Response{}, domain.ErrInvalidTarget
		}
		if e = fsys.MkdirAll(root, 0700); e != nil {
			return domain.Response{}, domain.ErrInvalidTarget
		}
	}
	digest, e := AuthoringDigestFS(ctx, fsys, root)
	if e != nil {
		return domain.Response{}, e
	}
	lease, e := service.NewID()
	if e != nil {
		return domain.Response{}, e
	}
	oldRevision := w.Revision
	if w.Lease != "" {
		w.Superseded = append(w.Superseded, w.Lease)
	}
	w.Lease = lease
	w.Released = false
	w.Instance = a.Instance
	w.Runtime = lib.RuntimeGeneration
	w.Digest = digest
	w.Checkout = checkout
	w.OperationID = key
	response, e := app.Execute(ctx, a.Core.Store, a.Core.Auth.Authority(token), r, nil, func(tx app.WriteTx, _ domain.Receipt) (domain.Response, error) {
		_, current, e := a.owner(ctx, tx, token)
		if e != nil {
			return domain.Response{}, e
		}
		if current.RuntimeGeneration != lib.RuntimeGeneration {
			return domain.Response{}, domain.ErrPrecondition
		}
		permissions, e := tx.Scope(w.ProjectID)
		if e != nil {
			return domain.Response{}, e
		}
		if permissions.ConfigRevision != scope.ConfigRevision || permissions.Project.PermissionsRevision != scope.Project.PermissionsRevision {
			return domain.Response{}, domain.ErrPrecondition
		}
		if (in.Action == "reopen" || unissuedDocument) && w.DocumentID != nil {
			document, e := tx.Document(*w.DocumentID)
			if e != nil {
				return domain.Response{}, e
			}
			if document.Lifecycle == "trash" || document.Lifecycle == "purged" {
				return domain.Response{}, domain.ErrNotFound
			}
			if w.BaseVersionID == nil || document.LatestVersionID != *w.BaseVersionID {
				return domain.Response{}, ErrVersionConflict
			}
		}
		if oldRevision > 0 {
			old, e := tx.AuthoringWork(w.ID)
			if e != nil {
				return domain.Response{}, e
			}
			if old.Revision != oldRevision {
				return domain.Response{}, domain.ErrPrecondition
			}
		}
		if w.CandidateBaseID != "" {
			candidate, e := tx.Draft(w.CandidateBaseID)
			if e != nil {
				return domain.Response{}, e
			}
			if candidate.Revision != w.CandidateBaseRevision {
				return domain.Response{}, domain.ErrPrecondition
			}
		}
		if e = tx.PutAuthoringWork(w, oldRevision); e != nil {
			return domain.Response{}, e
		}
		w, e = tx.AuthoringWork(w.ID)
		if e != nil {
			return domain.Response{}, e
		}
		return domain.Response{Status: 200, Body: encoded(authoringView(w, ""))}, nil
	})
	if e != nil {
		return domain.Response{}, e
	}
	return a.localPath(ctx, token, checkout, in.Action, response)
}

// Walk the entire tree without following links; os.Root also prevents replacing
// a directory with an escaping symlink between enumeration and file open.
func walkAuthoring(ctx context.Context, fsys AuthoringFS, path string, consume func(domain.Entry, io.Reader) error) (string, error) {
	if fsys == nil {
		fsys = osAuthoringFS{}
	}
	root, e := fsys.OpenRoot(path)
	if e != nil {
		return "", domain.ErrInvalidTarget
	}
	defer root.Close()
	hash := sha256.New()
	var paths []string
	e = fs.WalkDir(root.FS(), ".", func(path string, item fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if e := ctx.Err(); e != nil {
			return e
		}
		if path != "." {
			paths = append(paths, path)
		}
		return nil
	})
	if e != nil {
		return "", e
	}
	sort.Strings(paths)
	visit := func(path string) error {
		if e := ctx.Err(); e != nil {
			return e
		}
		if e := ValidatePath(path); e != nil {
			return e
		}
		entry := domain.Entry{Path: path}
		info, e := root.Lstat(path)
		if e != nil {
			return e
		}
		var file AuthoringFile
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			entry.Kind = "symlink"
			entry.LinkText, e = root.Readlink(path)
		case info.IsDir():
			entry.Kind = "directory"
		case info.Mode().IsRegular():
			entry.Kind = "file"
			file, e = root.Open(path)
			if e != nil {
				return e
			}
			h := sha256.New()
			entry.Size, e = io.Copy(h, file)
			entry.Hash = hex.EncodeToString(h.Sum(nil))
			if e == nil {
				_, e = file.Seek(0, 0)
			}
		default:
			return ErrPackageInvalid
		}
		if file != nil {
			defer file.Close()
		}
		if e != nil {
			return e
		}
		line, e := InventoryLine(entry)
		if e != nil {
			return e
		}
		hash.Write(line)
		if consume != nil {
			return consume(entry, file)
		}
		return nil
	}
	for _, path := range paths {
		if e = visit(path); e != nil {
			return "", e
		}
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
func AuthoringDigest(ctx context.Context, path string) (string, error) {
	return walkAuthoring(ctx, osAuthoringFS{}, path, nil)
}
func AuthoringDigestFS(ctx context.Context, fsys AuthoringFS, path string) (string, error) {
	return walkAuthoring(ctx, fsys, path, nil)
}

func (a *Authoring) submit(ctx context.Context, token, key, checkout string, in AuthoringRequest) (domain.Response, error) {
	refs, err := contextrefs.ForAdmission(ctx, in.ContextRefs)
	if err != nil {
		return domain.Response{}, sec.ErrInvalid
	}
	in.ContextRefs = nil
	if in.Precondition == nil || !hashPattern.MatchString(in.SubmittedDigest) {
		return domain.Response{}, sec.ErrInvalid
	}
	// Receipt lookup precedes stale lease/tree checks: unknown acknowledgements
	// reconcile the original save under current product authority.
	target := "/local/v1/authoring/submit"
	r, e := a.Core.request(ctx, token, key, "POST", target, in)
	if e != nil {
		return domain.Response{}, e
	}
	if response, found, e := app.Replay(ctx, a.Core.Store, a.Core.Auth.Authority(token), r); e != nil || found {
		return response, e
	}
	var w domain.AuthoringWork
	var actor domain.Session
	var i domain.ImportIntent
	var existing domain.Draft
	var scope domain.ScopeState
	e = a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
		var e error
		w, e = a.current(ctx, tx, token, in.Precondition)
		if e != nil {
			return e
		}
		if w.Released {
			return domain.ErrConflict
		}
		actor, _, e = a.owner(ctx, tx, token)
		if e != nil {
			return e
		}
		scope, e = tx.Scope(w.ProjectID)
		if e != nil {
			return e
		}
		if w.DraftID != "" {
			existing, e = tx.Draft(w.DraftID)
			if e != nil {
				return e
			}
			switch existing.State {
			case "ready":
				if e = app.GuardGenerationPublication(tx, existing); e != nil {
					return e
				}
				i, e = draftImport(tx, existing)
				return e
			case "published", "rejected", "failed":
			default:
				return domain.ErrReconciliation
			}
		}
		version, e := service.NewID()
		if e != nil {
			return e
		}
		allocated := value(w.DocumentID)
		if allocated == "" {
			allocated, e = service.NewID()
			if e != nil {
				return e
			}
		}
		i = domain.ImportIntent{JobID: key, PrincipalID: actor.PrincipalID, AuthEpoch: actor.AuthEpoch, ProjectID: w.ProjectID, DocumentID: allocated, VersionID: version, NewDocument: w.DocumentID == nil, BaseVersionID: value(w.BaseVersionID), Title: in.Title, CreatedAt: a.Core.now(), ProjectNameSnapshot: scope.Project.Name, PermissionsRevision: scope.Project.PermissionsRevision, ConfigRevision: scope.ConfigRevision, DocumentRevision: 1}
		if w.DocumentID != nil {
			d, e := tx.Document(*w.DocumentID)
			if e != nil {
				return e
			}
			i.DocumentRevision = d.Revision
			v, e := tx.PublishedVersion(d.LatestVersionID)
			if e != nil {
				return e
			}
			i.DocumentPurpose = v.DocumentPurpose
			if i.Title == "" {
				i.Title = d.Title
			}
		}
		if i.Title == "" {
			i.Title = "Authored document"
		}
		return nil
	})
	if e != nil {
		return domain.Response{}, e
	}
	root, e := a.location(ctx, w, checkout)
	if e != nil {
		return domain.Response{}, e
	}
	if existing.State == "ready" {
		i.DocumentPurpose = existing.DocumentPurpose
		i.ProjectNameSnapshot = existing.ProjectNameSnapshot
		var summary struct {
			Document struct {
				Title string `json:"title"`
			} `json:"document"`
		}
		if json.Unmarshal(existing.Metadata, &summary) != nil {
			return domain.Response{}, ErrPackageInvalid
		}
		i.Title = summary.Document.Title
	}
	if in.Title != "" {
		i.Title = in.Title
	}
	if in.DocumentPurpose != nil {
		if !domain.ValidDocumentPurpose(*in.DocumentPurpose) {
			return domain.Response{}, sec.ErrInvalid
		}
		i.DocumentPurpose = *in.DocumentPurpose
	}
	if existing.State == "ready" {
		i.VersionID, e = service.NewID()
		if e != nil {
			return domain.Response{}, e
		}
	}
	set, e := service.NewID()
	if e != nil {
		return domain.Response{}, e
	}
	defer a.Core.Store.Write(context.Background(), func(tx app.WriteTx) error {
		if e := tx.DiscardContentSet(set); e != nil && !errors.Is(e, domain.ErrPinned) {
			return e
		}
		if e := tx.ReleaseOwnerPins("authoring_capture", set); e != nil {
			return e
		}
		return tx.EndAuthoringCapture(set)
	})
	check := func(tx app.WriteTx) error {
		current, e := a.current(ctx, tx, token, in.Precondition)
		if e != nil {
			return e
		}
		permissions, e := tx.Scope(w.ProjectID)
		if e != nil {
			return e
		}
		if permissions.Project.PermissionsRevision != scope.Project.PermissionsRevision || permissions.ConfigRevision != scope.ConfigRevision {
			return domain.ErrPrecondition
		}
		if current.DraftID != w.DraftID {
			return domain.ErrPrecondition
		}
		if existing.State == "ready" {
			d, e := tx.Draft(existing.ID)
			if e != nil {
				return e
			}
			if d.Revision != existing.Revision || d.State != "ready" {
				return domain.ErrPrecondition
			}
			if e := app.GuardGenerationPublication(tx, d); e != nil {
				return e
			}
		}
		return nil
	}
	e = a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
		if e := check(tx); e != nil {
			return e
		}
		if e := tx.CreateContentSet(set, app.EmptyInventorySHA256); e != nil {
			return e
		}
		return tx.BeginAuthoringCapture(set, w.ID)
	})
	if e != nil {
		return domain.Response{}, e
	}
	digest, e := walkAuthoring(ctx, a.fsys(), root, func(entry domain.Entry, reader io.Reader) error {
		entry.ContentSetID = set
		if entry.Kind == "file" {
			_, e := a.Core.Bytes.Put(ctx, reader, func(tx app.WriteTx, o domain.Object) error {
				if e := check(tx); e != nil {
					return e
				}
				if o.Hash != entry.Hash || o.Size != entry.Size {
					return domain.ErrContentIntegrity
				}
				if e := tx.AcquirePin(domain.Pin{ID: "authoring:" + set + ":" + entry.Path, Kind: "authoring_capture", OwnerID: set, Hash: o.Hash}); e != nil {
					return e
				}
				return tx.StageEntry(entry)
			})
			return e
		}
		return a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
			if e := check(tx); e != nil {
				return e
			}
			return tx.StageEntry(entry)
		})
	})
	if e != nil {
		return domain.Response{}, e
	}
	if digest != in.SubmittedDigest {
		return domain.Response{}, domain.ErrPrecondition
	}
	again, e := AuthoringDigestFS(ctx, a.fsys(), root)
	if e != nil {
		return domain.Response{}, e
	}
	if again != digest {
		return domain.Response{}, domain.ErrPrecondition
	}
	i.ContentSetID = set
	i.PayloadSHA = digest
	e = a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
		if e := check(tx); e != nil {
			return e
		}
		return tx.SealContentSetDigest(set, digest)
	})
	if e != nil {
		return domain.Response{}, e
	}
	v, e := a.Core.prepareDraftCandidate(ctx, i, domain.Object{}, check)
	if e != nil {
		return domain.Response{}, e
	}
	defer a.Core.Store.Write(context.Background(), func(tx app.WriteTx) error { return tx.ReleasePin("metadata-request:" + v.ID) })
	// Candidate and original receipt/allocation are committed together. There is
	// no public reserved document and no Execute before or after this transaction.
	return app.Execute(ctx, a.Core.Store, a.Core.Auth.Authority(token), r, func() ([]byte, error) { return encoded(i), nil }, func(tx app.WriteTx, receipt domain.Receipt) (domain.Response, error) {
		if e := check(tx); e != nil {
			return domain.Response{}, e
		}
		d := existing
		if existing.State != "ready" {
			draft, e := service.NewID()
			if e != nil {
				return domain.Response{}, e
			}
			d = domain.Draft{Origin: "local_authoring", ID: draft, ProjectID: w.ProjectID, DocumentID: w.DocumentID, BaseVersionID: w.BaseVersionID, AllocatedDocumentID: i.DocumentID, JobID: key, ProposedVersionID: v.ID, State: "preparing", Intent: "draft", CreatedAt: i.CreatedAt, UpdatedAt: i.CreatedAt, DocumentPurpose: i.DocumentPurpose, ProjectNameSnapshot: i.ProjectNameSnapshot}
			if e = tx.CreateJob(domain.Job{ID: key, ContextRefs: refs, Kind: "local_authoring", Scope: encoded(map[string]any{"principal_id": actor.PrincipalID, "auth_epoch": actor.AuthEpoch, "credential_scope": actor.Scope}), ConfigRevision: scope.ConfigRevision, Permissions: map[string]int64{w.ProjectID: scope.Project.PermissionsRevision}}); e != nil {
				return domain.Response{}, e
			}
			if e = tx.CreateDraft(d); e != nil {
				return domain.Response{}, e
			}
			if e = tx.CreateLocalDraftIntent(domain.LocalDraftIntent{JobID: key, DraftID: draft, WorkID: w.ID, PrincipalID: actor.PrincipalID, AuthEpoch: actor.AuthEpoch, PermissionsRevision: scope.Project.PermissionsRevision, Import: i}); e != nil {
				return domain.Response{}, e
			}
			d, e = tx.Draft(draft)
			if e != nil {
				return domain.Response{}, e
			}
		}
		d.ContextRefs = refs
		d.ContentOrigin = "local_authoring"
		d.State = "ready"
		d.ProposedVersionID = v.ID
		d.ContentSetID = set
		d.PayloadSHA = digest
		d.ManifestSHA = v.ManifestSHA
		d.Metadata = v.Metadata
		d.MetadataHash = v.MetadataHash
		d.DocumentPurpose = v.DocumentPurpose
		d.UpdatedAt = a.Core.now()
		if e := tx.UpdateDraft(d, d.Revision); e != nil {
			return domain.Response{}, e
		}
		if existing.State != "ready" {
			j, e := tx.ClaimJob(key)
			if e != nil {
				return domain.Response{}, e
			}
			if e = tx.SetJobResult(key, encoded(map[string]any{"candidate_origin": "local_authoring", "work_id": w.ID, "draft_id": d.ID, "provider_execute_count": 0})); e != nil {
				return domain.Response{}, e
			}
			if e = tx.FinishJob(key, j.AttemptGeneration, "", nil); e != nil {
				return domain.Response{}, e
			}
		}
		w.DraftID = d.ID
		w.CandidateBaseID = d.ID
		w.CandidateBaseRevision = d.Revision + 1
		w.OperationID = key
		w.Digest = digest
		if e := tx.PutAuthoringWork(w, w.Revision); e != nil {
			return domain.Response{}, e
		}
		w, e = tx.AuthoringWork(w.ID)
		if e != nil {
			return domain.Response{}, e
		}
		d, e = tx.Draft(d.ID)
		if e != nil {
			return domain.Response{}, e
		}
		return domain.Response{Status: 200, Body: encoded(map[string]any{"operation_id": key, "work": authoringView(w, ""), "draft": draftView(d), "candidate_origin": "local_authoring"})}, nil
	})
}
