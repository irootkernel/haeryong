package importer

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"

	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// Capture only destination writes so io.Copy source failures retain their
// storage/context diagnosis. Sync/close/open failures are destination failures.
type authoringDestination struct {
	io.Writer
	err error
}

func (d *authoringDestination) Write(p []byte) (int, error) {
	n, e := d.Writer.Write(p)
	d.err = e
	return n, e
}

// restoreMaterial always reads immutable storage, never a rollback payload.
func (a *Authoring) restoreMaterial(ctx context.Context, token string, w *domain.AuthoringWork, root string) error {
	var set, expectedPayload, runtime string
	var selected domain.Draft
	var documentRevision, configRevision, permissionsRevision int64
	expectedRevision := w.Revision
	inspect := func(tx app.WriteTx, fresh bool) error {
		_, lib, e := a.owner(ctx, tx, token)
		if e != nil {
			return e
		}
		current, e := tx.AuthoringWork(w.ID)
		if e != nil {
			return e
		}
		if current.Revision != expectedRevision {
			return domain.ErrPrecondition
		}
		if fresh {
			runtime = lib.RuntimeGeneration
		} else if runtime != lib.RuntimeGeneration {
			return domain.ErrPrecondition
		}
		scope, e := tx.Scope(w.ProjectID)
		if e != nil {
			return e
		}
		if fresh {
			configRevision = scope.ConfigRevision
			permissionsRevision = scope.Project.PermissionsRevision
		} else if configRevision != scope.ConfigRevision || permissionsRevision != scope.Project.PermissionsRevision {
			return domain.ErrPrecondition
		}
		if w.DocumentID != nil {
			d, e := tx.Document(*w.DocumentID)
			if e != nil {
				return e
			}
			if d.Lifecycle == "trash" || d.Lifecycle == "purged" {
				return domain.ErrNotFound
			}
			if fresh {
				documentRevision = d.Revision
			} else if d.Revision != documentRevision {
				return domain.ErrPrecondition
			}
		}
		if fresh && w.DraftID != "" {
			d, e := tx.Draft(w.DraftID)
			if e != nil {
				return e
			}
			if d.State == "ready" {
				selected = d
				set = d.ContentSetID
				expectedPayload = d.PayloadSHA
			}
		}
		if selected.ID != "" {
			if w.DocumentID != nil {
				document, e := tx.Document(*w.DocumentID)
				if e != nil {
					return e
				}
				if selected.BaseVersionID == nil || document.LatestVersionID != *selected.BaseVersionID {
					return ErrVersionConflict
				}
			}
			d, e := app.DraftCandidate(tx, selected.ID, selected.Revision)
			if e != nil {
				return e
			}
			return app.GuardGenerationPublication(tx, d)
		}
		if fresh && w.DocumentID != nil {
			d, e := tx.Document(*w.DocumentID)
			if e != nil {
				return e
			}
			v, e := tx.PublishedVersion(d.LatestVersionID)
			if e != nil {
				return e
			}
			set = v.ContentSetID
			expectedPayload = v.PayloadSHA
			w.BaseVersionID = strptr(v.ID)
		}
		return nil
	}
	if e := a.Core.Store.Write(ctx, func(tx app.WriteTx) error { return inspect(tx, true) }); e != nil {
		return e
	}
	prepared, e := a.prepareTree(ctx, token, *w, set)
	if e != nil {
		return e
	}
	digest, e := AuthoringDigest(ctx, prepared)
	if e != nil {
		return e
	}
	if set != "" && digest != expectedPayload {
		return domain.ErrContentIntegrity
	}
	// An existing non-journal tree is replaced only at the explicitly released
	// baseline. Interrupted installs instead retain every extant tree for recovery.
	if w.Installing == "" {
		if _, e = os.Lstat(root); e == nil {
			old, e := AuthoringDigest(ctx, root)
			if e != nil || old != w.Digest {
				return domain.ErrPrecondition
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return domain.ErrInvalidTarget
		}
	}
	w.Installing = prepared
	w.Displaced = prepared + ".displaced"
	if e = a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
		if e := inspect(tx, false); e != nil {
			return e
		}
		return tx.PutAuthoringWork(*w, expectedRevision)
	}); e != nil {
		return e
	}
	expectedRevision++
	if e = os.MkdirAll(filepath.Dir(root), 0700); e != nil {
		return domain.ErrInvalidTarget
	}
	return a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
		if e := inspect(tx, false); e != nil {
			return e
		}
		current, e := tx.AuthoringWork(w.ID)
		if e != nil {
			return e
		}
		if current.Installing != prepared {
			return domain.ErrPrecondition
		}
		if _, e = os.Lstat(root); e == nil {
			if e = os.Rename(root, w.Displaced); e != nil {
				return domain.ErrConflict
			}
		} else if !errors.Is(e, os.ErrNotExist) {
			return domain.ErrInvalidTarget
		}
		if e = os.Rename(prepared, root); e != nil {
			return domain.ErrReconciliation
		}
		if e = errors.Join(syncAuthoringDirectory(filepath.Dir(root)), syncAuthoringDirectory(filepath.Dir(prepared))); e != nil {
			return e
		}
		current.Installing = ""
		if selected.ID != "" {
			current.CandidateBaseID = selected.ID
			current.CandidateBaseRevision = selected.Revision
		}
		current.Digest = digest
		current.BaseVersionID = w.BaseVersionID
		current.Runtime = runtime
		if e = tx.PutAuthoringWork(current, expectedRevision); e != nil {
			return e
		}
		*w, e = tx.AuthoringWork(w.ID)
		return e
	})
}
func (a *Authoring) prepareTree(ctx context.Context, token string, w domain.AuthoringWork, set string) (string, error) {
	// This runtime-only sibling never enters the authored inventory or backup.
	parent := filepath.Join(a.Profile.DataDir, "storage", "authoring-retained", w.ID)
	for _, prefix := range []string{filepath.Dir(parent), parent} {
		real, e := filepath.EvalSymlinks(prefix)
		if e == nil && real != prefix {
			return "", domain.ErrDenied
		}
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return "", domain.ErrInvalidTarget
		}
	}
	if e := os.MkdirAll(parent, 0700); e != nil {
		return "", domain.ErrInvalidTarget
	}
	id, e := service.NewID()
	if e != nil {
		return "", e
	}
	dest := filepath.Join(parent, id)
	if e = os.Mkdir(dest, 0700); e != nil {
		return "", domain.ErrInvalidTarget
	}
	preparedRoot, e := os.OpenRoot(dest)
	if e != nil {
		return "", domain.ErrInvalidTarget
	}
	defer preparedRoot.Close()
	if set == "" {
		return dest, syncAuthoringDirectory(dest)
	}
	directories := []string{dest}
	after := ""
	for {
		var entries []domain.Entry
		e = a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
			if _, _, e := a.owner(ctx, tx, token); e != nil {
				return e
			}
			var e error
			entries, e = tx.Entries(set, after, 64)
			return e
		})
		if e != nil {
			return "", e
		}
		for _, entry := range entries {
			after = entry.Path
			if e = ValidatePath(entry.Path); e != nil {
				return "", e
			}
			path := filepath.FromSlash(entry.Path)
			if e = preparedRoot.MkdirAll(filepath.Dir(path), 0700); e != nil {
				return "", domain.ErrInvalidTarget
			}
			switch entry.Kind {
			case "directory":
				e = preparedRoot.MkdirAll(path, 0700)
				directories = append(directories, filepath.Join(dest, path))
			case "symlink":
				e = preparedRoot.Symlink(entry.LinkText, path)
			case "file":
				var object domain.Object
				e = a.Core.Store.Write(ctx, func(tx app.WriteTx) error { var e error; object, e = tx.Object(entry.Hash); return e })
				if e != nil {
					return "", e
				}
				e = a.Core.Bytes.Read(ctx, object, domain.Pin{Kind: "authoring_read", OwnerID: w.ID}, func(reader io.ReadSeeker) error {
					file, e := preparedRoot.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
					if e != nil {
						return errors.Join(domain.ErrInvalidTarget, e)
					}
					destination := &authoringDestination{Writer: file}
					_, readError := io.Copy(destination, reader)
					writeError := errors.Join(destination.err, file.Sync(), file.Close())
					if writeError != nil {
						return errors.Join(domain.ErrInvalidTarget, readError, writeError)
					}
					return readError
				})
				if e != nil {
					// Foundation verified-read and context errors must reach the
					// canonical API mapping; they are not invalid destination paths.
					return "", e
				}
			default:
				e = ErrPackageInvalid
			}
			if e != nil {
				return "", domain.ErrInvalidTarget
			}
		}
		if len(entries) < 64 {
			break
		}
	}
	for n := len(directories) - 1; n >= 0; n-- {
		if e = syncAuthoringDirectory(directories[n]); e != nil {
			return "", e
		}
	}
	return dest, nil
}
func (a *Authoring) materialize(ctx context.Context, token, key, checkout string, in AuthoringRequest, w domain.AuthoringWork, root string) (domain.Response, error) {
	if in.CandidateRevision < 1 {
		return domain.Response{}, domain.ErrPrecondition
	}
	r, e := a.Core.request(ctx, token, key, "POST", "/local/v1/authoring/materialize", in)
	if e != nil {
		return domain.Response{}, e
	}
	var candidate domain.Draft
	var configRevision, permissionsRevision int64
	guardCandidate := func(tx app.WriteTx) error {
		_, lib, e := a.owner(ctx, tx, token)
		if e != nil {
			return e
		}
		if in.Precondition == nil || lib.RuntimeGeneration != in.Precondition.Runtime {
			return domain.ErrPrecondition
		}
		scope, e := tx.Scope(w.ProjectID)
		if e != nil {
			return e
		}
		if configRevision == 0 {
			configRevision = scope.ConfigRevision
			permissionsRevision = scope.Project.PermissionsRevision
		} else if configRevision != scope.ConfigRevision || permissionsRevision != scope.Project.PermissionsRevision {
			return domain.ErrPrecondition
		}
		if w.DocumentID != nil {
			d, e := tx.Document(*w.DocumentID)
			if e != nil {
				return e
			}
			if d.Lifecycle == "trash" || d.Lifecycle == "purged" {
				return domain.ErrNotFound
			}
			if w.BaseVersionID == nil || d.LatestVersionID != *w.BaseVersionID {
				return ErrVersionConflict
			}
		}
		candidate, e = app.DraftCandidate(tx, in.CandidateID, in.CandidateRevision)
		if e != nil {
			return e
		}
		if candidate.ProjectID != w.ProjectID || !reflect.DeepEqual(candidate.DocumentID, w.DocumentID) || !reflect.DeepEqual(candidate.BaseVersionID, w.BaseVersionID) {
			return domain.ErrInvalidTarget
		}
		if candidate.Origin != "" {
			return domain.ErrInvalidTarget
		}
		g, e := tx.GenerationIntent(candidate.JobID)
		if e != nil {
			return e
		}
		job, e := tx.Job(candidate.JobID)
		if e != nil {
			return e
		}
		if job.Permissions[w.ProjectID] != permissionsRevision {
			return domain.ErrDenied
		}
		if g.WorkspaceUpdate == nil || !reflect.DeepEqual(g.WorkspaceUpdate, in.Precondition) {
			return domain.ErrDenied
		}
		if g.PreparedVersion == nil || g.PreparationAttemptID == "" || g.PreparedVersion.ContentSetID != candidate.ContentSetID || g.PreparedVersion.ManifestSHA != candidate.ManifestSHA || g.PreparedVersion.PayloadSHA != candidate.PayloadSHA {
			return domain.ErrPrecondition
		}
		attempt, e := tx.ProviderAttempt(g.PreparationAttemptID)
		if e != nil {
			return e
		}
		if attempt.Transport == nil || !attempt.Transport.LocalClosed || attempt.Transport.CleanupState != "drained" || attempt.Transport.Generation == nil || attempt.Transport.Generation.CapturedAt == "" {
			return domain.ErrReconciliation
		}
		return app.GuardGenerationPublication(tx, candidate)
	}
	e = a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
		current, e := a.current(ctx, tx, token, in.Precondition)
		if e != nil {
			return e
		}
		if !current.Released {
			return domain.ErrConflict
		}
		return guardCandidate(tx)
	})
	if e != nil {
		return domain.Response{}, e
	}
	digest, e := AuthoringDigest(ctx, root)
	if e != nil || digest != w.Digest {
		return domain.Response{}, domain.ErrPrecondition
	}
	prepared, e := a.prepareTree(ctx, token, w, candidate.ContentSetID)
	if e != nil {
		return domain.Response{}, e
	}
	preparedDigest, e := AuthoringDigest(ctx, prepared)
	if e != nil || preparedDigest != candidate.PayloadSHA {
		return domain.Response{}, domain.ErrContentIntegrity
	}
	digest, e = AuthoringDigest(ctx, root)
	if e != nil || digest != w.Digest {
		return domain.Response{}, domain.ErrPrecondition
	}
	// Persist the recovery journal before touching the current tree. A crash after
	// either rename leaves every complete tree and journal inspectable.
	w.Installing = prepared
	w.Displaced = prepared + ".displaced"
	e = a.Core.Store.Write(ctx, func(tx app.WriteTx) error {
		current, e := a.current(ctx, tx, token, in.Precondition)
		if e != nil {
			return e
		}
		if !current.Released {
			return domain.ErrConflict
		}
		if e := guardCandidate(tx); e != nil {
			return e
		}
		return tx.PutAuthoringWork(w, w.Revision)
	})
	if e != nil {
		return domain.Response{}, e
	}
	return app.Execute(ctx, a.Core.Store, a.Core.Auth.Authority(token), r, nil, func(tx app.WriteTx, _ domain.Receipt) (domain.Response, error) {
		if e := guardCandidate(tx); e != nil {
			return domain.Response{}, e
		}
		current, e := tx.AuthoringWork(w.ID)
		if e != nil {
			return domain.Response{}, e
		}
		if current.Revision != w.Revision+1 || current.Installing != prepared || !current.Released {
			return domain.Response{}, domain.ErrPrecondition
		}
		if e = os.Rename(root, w.Displaced); e != nil {
			return domain.Response{}, domain.ErrConflict
		}
		if e = os.Rename(prepared, root); e != nil {
			return domain.Response{}, domain.ErrReconciliation
		}
		if e = errors.Join(syncAuthoringDirectory(filepath.Dir(root)), syncAuthoringDirectory(filepath.Dir(prepared))); e != nil {
			return domain.Response{}, e
		}
		current.Installing = ""
		current.Digest = preparedDigest
		current.DraftID = candidate.ID
		current.CandidateBaseID = candidate.ID
		current.CandidateBaseRevision = candidate.Revision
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

func syncAuthoringDirectory(path string) error {
	dir, e := os.Open(path)
	if e != nil {
		return e
	}
	return errors.Join(dir.Sync(), dir.Close())
}

// CaptureWorkspaceUpdate is used only by the trusted local generation launcher,
// inside admission's writer transaction. The explicit release grants replacement
// of exactly this baseline; it does not claim termination of any external process.
func CaptureWorkspaceUpdate(ctx context.Context, tx app.WriteTx, token string, a *Authoring, p *domain.WorkspaceUpdate) (*domain.WorkspaceUpdate, error) {
	w, e := a.current(ctx, tx, token, p)
	if e != nil {
		return nil, e
	}
	if !w.Released {
		return nil, domain.ErrConflict
	}
	b, _ := json.Marshal(p)
	var out domain.WorkspaceUpdate
	_ = json.Unmarshal(b, &out)
	return &out, nil
}
