package importer

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"

	"golang.org/x/text/unicode/norm"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

// validateDraftDefaultPage mirrors internal/application/render/drafts.go
// candidate page validation: valid payload path, exact lookup then unique NFC
// fallback, ordinary file (never directory or symlink), and HTML extension.
// Each exact lookup or 128-entry scan page runs in its own short Store.Write
// transaction with check(tx) re-verified before every query so SQLite write
// serialization is never held across an entire directory inventory.
// Invalid, missing, or ambiguous candidates return (nil, nil) so callers can
// fall through to the next precedence tier without breaking draft preview.
func (s *Service) validateDraftDefaultPage(ctx context.Context, contentSetID string, candidate *string, check func(app.WriteTx) error) (*string, error) {
	if candidate == nil || *candidate == "" || ValidatePath(*candidate) != nil {
		return nil, nil
	}
	var found domain.Entry
	exactFound := false
	if err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		if check != nil {
			if err := check(tx); err != nil {
				return err
			}
		}
		entry, err := tx.QueryEntry(contentSetID, *candidate)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return nil
			}
			return err
		}
		found = entry
		exactFound = true
		return nil
	}); err != nil {
		return nil, err
	}
	if exactFound {
		if found.Kind == "file" && domain.IsHTMLPath(found.Path) {
			return strptr(found.Path), nil
		}
		return nil, nil
	}
	canonical := norm.NFC.String(*candidate)
	after := ""
	matched := false
	for {
		var entries []domain.Entry
		if err := s.Store.Write(ctx, func(tx app.WriteTx) error {
			if check != nil {
				if err := check(tx); err != nil {
					return err
				}
			}
			var err error
			entries, err = tx.Entries(contentSetID, after, 128)
			return err
		}); err != nil {
			return nil, err
		}
		for _, entry := range entries {
			after = entry.Path
			if norm.NFC.String(entry.Path) == canonical {
				if matched {
					return nil, nil
				}
				found = entry
				matched = true
			}
		}
		if len(entries) < 128 {
			break
		}
	}
	if !matched || found.Kind != "file" || !domain.IsHTMLPath(found.Path) {
		return nil, nil
	}
	return strptr(found.Path), nil
}

// selectDraftDefaultPage enforces deterministic draft entry-page precedence:
//  1. valid author-supplied content.default_page (when provided on drafts replace),
//  2. exact lowercase root "index.html" (ordinary file),
//  3. first alphabetical ordinary .html/.htm file,
//  4. omitted (nil).
//
// This intentionally differs from published render-bootstrap in
// internal/application/query/files.go, which falls back only when a single
// HTML file exists and leaves multi-HTML versions without index.html unselected.
func (s *Service) selectDraftDefaultPage(ctx context.Context, contentSetID string, authored *string, check func(app.WriteTx) error) (*string, error) {
	if authored != nil {
		page, err := s.validateDraftDefaultPage(ctx, contentSetID, authored, check)
		if err != nil {
			return nil, err
		}
		if page != nil {
			return page, nil
		}
	}
	var page *string
	if err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		if check != nil {
			if err := check(tx); err != nil {
				return err
			}
		}
		entry, err := tx.QueryEntry(contentSetID, "index.html")
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				return nil
			}
			return err
		}
		if entry.Kind == "file" {
			page = strptr(entry.Path)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	after := ""
	for page == nil {
		var rows []domain.Entry
		err := s.Store.Write(ctx, func(tx app.WriteTx) error {
			if check != nil {
				if err := check(tx); err != nil {
					return err
				}
			}
			var err error
			rows, err = tx.Entries(contentSetID, after, 64)
			return err
		})
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			break
		}
		for _, entry := range rows {
			after = entry.Path
			if entry.Kind == "file" && domain.IsHTMLPath(entry.Path) {
				page = strptr(entry.Path)
				break
			}
		}
	}
	return page, nil
}

func equalStringPtr(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

// writeCandidateManifest streams the normalized manifest JSON into storage and
// pins the resulting object under pin before returning its verified Object.
func (s *Service) writeCandidateManifest(ctx context.Context, i domain.ImportIntent, v domain.Version, metadata domain.Object, pin domain.Pin, check func(app.WriteTx) error) (domain.Object, error) {
	reader, writer := io.Pipe()
	done := make(chan error, 1)
	go func() {
		var e error
		if metadata.Hash == "" {
			e = writeGenerated(writer, i, v, nil)
		} else {
			e = s.Bytes.Read(ctx, metadata, domain.Pin{Kind: "import_prepare", OwnerID: i.JobID}, func(r io.ReadSeeker) error { return writeGenerated(writer, i, v, r) })
		}
		_ = writer.CloseWithError(e)
		done <- e
	}()
	obj, e := s.Bytes.Put(ctx, &generationReader{Reader: reader, ctx: ctx, store: s.Store, check: check}, func(tx app.WriteTx, o domain.Object) error {
		if e := check(tx); e != nil {
			return e
		}
		p := pin
		p.Hash = o.Hash
		return tx.AcquirePin(p)
	})
	_ = reader.Close()
	e = errors.Join(e, <-done)
	if e != nil {
		return domain.Object{}, e
	}
	return obj, nil
}

// prepareDraftCandidate streams the supplied metadata and manifest outside the
// writer. The staged inventory already has service-derived byte identity.
func (s *Service) prepareDraftCandidate(ctx context.Context, i domain.ImportIntent, metadata domain.Object, check func(app.WriteTx) error) (domain.Version, error) {
	v := normalizedVersion(i, nil)
	if metadata.Hash != "" {
		e := s.Bytes.Read(ctx, metadata, domain.Pin{Kind: "import_prepare", OwnerID: i.JobID}, func(r io.ReadSeeker) error {
			return s.parseMetadata(ctx, bufio.NewReader(&generationReader{Reader: r, ctx: ctx, store: s.Store, check: check}), i, &v, nil)
		})
		if e != nil {
			return v, e
		}
	}
	page, e := s.selectDraftDefaultPage(ctx, i.ContentSetID, v.DefaultPage, check)
	if e != nil {
		return v, e
	}
	v.DefaultPage = page
	i.Title = v.Title
	summary := normalizedVersion(i, v.DefaultPage)
	var value map[string]any
	if e := json.Unmarshal(summary.Metadata, &value); e != nil {
		return v, e
	}
	value["source_basis"] = v.SourceBasis
	v.Metadata = encoded(value)
	obj, e := s.writeCandidateManifest(ctx, i, v, metadata, domain.Pin{ID: "metadata-request:" + v.ID, Kind: "import", OwnerID: v.ID}, check)
	if e != nil {
		return v, e
	}
	v.ManifestSHA = obj.Hash
	return v, nil
}
