package search

import (
	"context"
	"io"
	"os"
)

// InspectMetadata reuses the extractor's revisioned windows without writing
// derived state. Empty text legitimately requires no metadata chunk.
func InspectMetadata(ctx context.Context, text string, emit func(int) error) error {
	return metadataWindows(ctx, text, func(n int, _, _ string) error { return emit(n) })
}

// SpoolFactory allocates an empty TextSpool and a cleanup callback invoked on
// every return path.
type SpoolFactory func() (TextSpool, func() error, error)

func defaultTempSpool() (TextSpool, func() error, error) {
	spool, err := os.CreateTemp("", "haeryong-search-validation-*")
	if err != nil {
		return nil, nil, err
	}
	if err = os.Remove(spool.Name()); err != nil {
		spool.Close()
		return nil, nil, err
	}
	return spool, spool.Close, nil
}

// InspectPage streams the same body/display ordinals and static anchors as the
// worker. Parsing and private spool IO stay outside the store gate; this does
// not certify FTS internals or change the extractor's revisioned output.
func InspectPage(ctx context.Context, input io.Reader, emit func(string, int) error) (Extraction, error) {
	return InspectPageWithSpool(ctx, input, nil, emit)
}

// InspectPageWithSpool matches InspectPage using the supplied spool factory
// (defaulting to a private unlinked temporary file when factory is nil).
func InspectPageWithSpool(ctx context.Context, input io.Reader, factory SpoolFactory, emit func(string, int) error) (Extraction, error) {
	if factory == nil {
		factory = defaultTempSpool
	}
	spool, cleanup, err := factory()
	if err != nil {
		return Extraction{}, err
	}
	if cleanup != nil {
		defer cleanup()
	}
	result, err := Extract(ctx, input, "text/html", spool, func(f Fragment) error {
		if f.Chunk.Ordinal == 0 {
			if err := displayWindows(ctx, io.NewSectionReader(spool, f.DisplayStart, f.DisplayEnd-f.DisplayStart), func(n int, _ string) error {
				return emit(f.AnchorID, 2*n+1)
			}); err != nil {
				return err
			}
		}
		return emit(f.AnchorID, 2*f.Chunk.Ordinal)
	})
	if err == nil && !result.Complete {
		err = io.ErrUnexpectedEOF
	}
	return result, err
}
