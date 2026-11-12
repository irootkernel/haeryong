package importer

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"strconv"

	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type DraftFile struct {
	Path       string  `json:"path"`
	Kind       string  `json:"kind"`
	Size       string  `json:"byte_size"`
	Hash       *string `json:"bytes_sha256,omitempty"`
	LinkTarget *string `json:"link_target,omitempty"`
	MediaType  string  `json:"media_type,omitempty"`
	Preview    string  `json:"preview"`
}
type DraftFilesPage struct {
	Items      []DraftFile `json:"items"`
	NextCursor *string     `json:"next_cursor"`
	ETag       string      `json:"etag"`
}
type ResolvedDraftFile struct {
	DraftFile
	ETag   string
	Object domain.Object
}

func candidateFile(entry domain.Entry) DraftFile {
	out := DraftFile{Path: entry.Path, Kind: entry.Kind, Size: strconv.FormatInt(entry.Size, 10), Preview: "unavailable"}
	if entry.Kind == "file" {
		out.Hash = strptr(entry.Hash)
		out.MediaType = "application/octet-stream"
		out.Preview = "download"
		if domain.IsHTMLPath(entry.Path) {
			out.Preview = "html"
		}
	} else if entry.Kind == "symlink" {
		out.LinkTarget = &entry.LinkText
	}
	return out
}

func (s *Service) candidateCurrent(ctx context.Context, tx app.WriteTx, token, id string, revision int64) (domain.Draft, error) {
	if _, err := s.draftCurrent(ctx, tx, token, id, "GET", ""); err != nil {
		return domain.Draft{}, err
	}
	return app.DraftCandidate(tx, id, revision)
}
func (s *Service) GuardDraftCandidate(ctx context.Context, token, id string, revision int64) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error { _, err := s.candidateCurrent(ctx, tx, token, id, revision); return err })
}
func (s *Service) DraftFiles(ctx context.Context, token, id string, revision int64, cursor string) (out DraftFilesPage, err error) {
	out.Items = []DraftFile{}
	if !idPattern.MatchString(id) || revision < 1 {
		return out, sec.ErrInvalid
	}
	err = s.Store.Write(ctx, func(tx app.WriteTx) error {
		d, err := s.candidateCurrent(ctx, tx, token, id, revision)
		if err != nil {
			return err
		}
		c, _, err := s.draftCursor(ctx, tx, token, "draft-files:"+id+":"+DraftValidator(d), d.ProjectID, cursor)
		if err != nil {
			return err
		}
		if c.After != "" || c.Revision != 0 {
			return sec.ErrInvalid
		}
		entries, err := tx.Entries(d.ContentSetID, c.Path, 128)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			out.Items = append(out.Items, candidateFile(entry))
		}
		if len(entries) == 128 {
			c.Path = entries[len(entries)-1].Path
			out.NextCursor = nextDraftCursor(c)
		}
		out.ETag = fmt.Sprintf("\"draft-files-%x\"", sha256.Sum256(encoded([]any{DraftValidator(d), out.Items, out.NextCursor})))
		return nil
	})
	return
}
func (s *Service) ReadDraftFile(ctx context.Context, token, id string, revision int64, name string, consume func(ResolvedDraftFile, io.ReadSeeker) error) error {
	if !idPattern.MatchString(id) || revision < 1 || !domain.ValidReferencePath(&name) {
		return sec.ErrInvalid
	}
	var out ResolvedDraftFile
	var lifecycle map[string]int64
	err := s.Store.Write(ctx, func(tx app.WriteTx) error {
		d, err := s.candidateCurrent(ctx, tx, token, id, revision)
		if err != nil {
			return err
		}
		lifecycle, err = app.DraftCandidateLifecycle(tx, d)
		if err != nil {
			return err
		}
		entry, err := tx.QueryEntry(d.ContentSetID, name)
		if err != nil {
			return err
		}
		if entry.Kind != "file" {
			return domain.ErrInvalidTarget
		}
		object, err := tx.Object(entry.Hash)
		if err != nil {
			return err
		}
		if object.State != "ready" || object.Size != entry.Size {
			return domain.ErrReconciliation
		}
		out = ResolvedDraftFile{DraftFile: candidateFile(entry), ETag: "\"sha256-" + entry.Hash + "\"", Object: object}
		return nil
	})
	if err != nil {
		return err
	}
	check := func() error {
		return s.Store.Write(ctx, func(tx app.WriteTx) error {
			d, err := s.candidateCurrent(ctx, tx, token, id, revision)
			if err != nil {
				return err
			}
			current, err := app.DraftCandidateLifecycle(tx, d)
			if err != nil {
				return err
			}
			if len(current) != len(lifecycle) {
				return domain.ErrNotFound
			}
			for id, generation := range lifecycle {
				if actual, ok := current[id]; !ok || actual != generation {
					return domain.ErrNotFound
				}
			}
			return nil
		})
	}
	if err = check(); err != nil {
		return err
	}
	return s.Bytes.Read(ctx, out.Object, domain.Pin{Kind: "read", OwnerID: "draft:" + id}, func(handle io.ReadSeeker) error {
		reader := &draftReader{ReadSeeker: handle, check: check}
		if err := check(); err != nil {
			return err
		}
		return errors.Join(consume(out, reader), reader.err)
	})
}

type draftReader struct {
	io.ReadSeeker
	check func() error
	err   error
}

func (r *draftReader) Read(p []byte) (int, error) {
	if err := r.check(); err != nil {
		r.err = err
		return 0, err
	}
	if len(p) > 32*1024 {
		p = p[:32*1024]
	}
	n, err := r.ReadSeeker.Read(p)
	if err != nil && err != io.EOF {
		r.err = err
	}
	return n, err
}
func (r *draftReader) Seek(offset int64, whence int) (int64, error) {
	if err := r.check(); err != nil {
		r.err = err
		return 0, err
	}
	return r.ReadSeeker.Seek(offset, whence)
}
