package imports

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/testutil/memfs"
)

func memMetadataSpool(fsys *memfs.MemFS) metadataSpoolFactory {
	_ = fsys.MkdirAll("/tmp", 0o700)
	return metadataSpoolFactory{
		create: func(pattern string) (MetadataSpoolFile, error) {
			return fsys.CreateTemp("/tmp", pattern)
		},
		remove: fsys.Remove,
	}
}

type repeatedByte byte

func (b repeatedByte) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(b)
	}
	return len(p), nil
}

var _ = It("TestInlineMetadataStreamsExactBytesAboveFormerEnvelope", Label("unit"), func() {
	fsys := memfs.New()
	spool := memMetadataSpool(fsys)
	const size = 20 * 1024 * 1024
	metadata := func() io.Reader {
		return io.MultiReader(strings.NewReader("{ \n\"title\": \""), io.LimitReader(repeatedByte('x'), size), strings.NewReader("\",\"question\":\"한글\" }"))
	}
	body := io.MultiReader(strings.NewReader(`{"upload_id":"11111111-1111-4111-8111-111111111111","metadata":`), metadata(), strings.NewReader(`,"document_id":null}`))
	input, cleanup, err := importInputWithSpool(body, false, spool)
	Expect(err != nil).To(BeFalse(), func() string { return fmt.Sprint(err) })

	file, ok := input.Metadata.(MetadataSpoolFile)
	if !ok {
		cleanup()
		Fail(fmt.Sprint("metadata was not privately spooled"))
	}
	name := file.Name()
	info, err := file.Stat()
	if err != nil {
		cleanup()
		Fail(fmt.Sprint(err))
	}
	if info.Mode().Perm() != 0600 || info.Size() <= size {
		cleanup()
		Fail(fmt.Sprint("private metadata bytes missing"))
	}
	got, want := sha256.New(), sha256.New()
	if _, err := io.Copy(got, input.Metadata); err != nil {
		cleanup()
		Fail(fmt.Sprint(err))
	}
	_, _ = io.Copy(want, metadata())
	if hex.EncodeToString(got.Sum(nil)) != hex.EncodeToString(want.Sum(nil)) {
		cleanup()
		Fail(fmt.Sprint("metadata exact whitespace/Unicode/bytes changed"))
	}
	if !input.DocumentPresent || input.DocumentID != nil {
		cleanup()
		Fail(fmt.Sprint("explicit null intent lost"))
	}
	cleanup()
	{
		_, err := fsys.Lstat(name)
		Expect(err).To(MatchError(fs.ErrNotExist), "transport spool not removed")
	}
})

var _ = It("TestInlineMetadataSpoolCreationFailureReturnsErrorWithoutPanic", Label("unit"), func() {
	boom := errors.New("spool unavailable")
	body := `{"upload_id":"11111111-1111-4111-8111-111111111111","metadata":{"title":"x"}}`
	for _, factory := range []metadataSpoolFactory{
		{create: func(string) (MetadataSpoolFile, error) { return nil, boom }},
		// Guard against a typed-nil *os.File returned alongside an error.
		{create: func(string) (MetadataSpoolFile, error) { var f *os.File; return f, boom }},
	} {
		_, cleanup, err := importInputWithSpool(strings.NewReader(body), false, factory)
		Expect(err).To(MatchError(boom))
		Expect(cleanup).NotTo(BeNil())
		Expect(func() { cleanup() }).NotTo(Panic())
	}
})
var _ = It("TestImportControlParsingRejectsAmbiguityAndCleansSpool", Label("unit"), func() {
	fsys := memfs.New()
	spool := memMetadataSpool(fsys)
	for _, body := range []string{
		`{"upload_id":"u"}`,
		`{"upload_id":"u","document_id":null,"document_id":null}`,
		`{"upload_id":"u","document_id":null,}`,
		`{"upload_id":null,"document_id":null}`,
		`{"upload_id":"u","document_id":{}}`,
		`{"upload_id":"u","document_id":null,"metadata":{},"extra":true}`,
		`{"upload_id":"u","document_id":null,"metadata":{},"metadata_ref":{"object_id":"id","bytes_sha256":"hash","byte_size":"0","media_type":"application/json"}}`,
		`{"upload_id":"u","document_id":null,"metadata_ref":{"object_id":"id","object_id":"other","bytes_sha256":"hash","byte_size":"0","media_type":"application/json"}}`,
		`{"upload_id":"u","document_id":null} false`,
	} {
		_, cleanup, err := importInputWithSpool(strings.NewReader(body), false, spool)
		cleanup()
		Expect(err == nil).To(BeFalse(), func() string { return fmt.Sprintf("ambiguous input accepted: %s", body) })

		files, err := fsys.ReadDir("/tmp")
		Expect(err != nil || len(files) != 0).To(BeFalse(), func() string { return fmt.Sprint("failed parsing left metadata spool") })

	}
})
var _ = It("TestValidationClosedInputAndImportOmissionMarkers", Label("unit"), func() {
	spool := memMetadataSpool(memfs.New())

	input, cleanup, err := importInputWithSpool(strings.NewReader(`{"upload_id":"u","document_id":"d","base_version_id":null}`), false, spool)
	defer cleanup()
	Expect(err != nil || !input.DocumentPresent || !input.BasePresent || input.BaseVersionID != nil || input.DocumentID == nil).To(BeFalse(), func() string { return fmt.Sprintf("explicit input lost: %+v %v", input, err) })

	input, cleanup, err = importInputWithSpool(strings.NewReader(`{"upload_id":"u"}`), true, spool)
	defer cleanup()
	Expect(err != nil || input.DocumentPresent).To(BeFalse(), func() string { return fmt.Sprint("validation required publication intent") })

	_, cleanup, err = importInputWithSpool(strings.NewReader(`{"upload_id":"u","document_id":null}`), true, spool)
	cleanup()
	Expect(err == nil).To(BeFalse(), func() string { return fmt.Sprint("validation accepted hidden publication fields") })

})

var _ = It("T-014-05-03 import correlation array is bounded and rejects null and duplicate decoded keys", Label("unit"), func() {
	spool := memMetadataSpool(memfs.New())
	const base = `{"upload_id":"fixture","document_id":null,`
	for _, fragment := range []string{
		`"context_refs":null`, `"context_refs":[null]`, `"context_refs":["bad"]`,
		`"context_refs":[],"context\u005frefs":[]`,
		`"context_refs":[` + strings.TrimSuffix(strings.Repeat(`"aq:gul:session:one",`, 17), ",") + `]`,
	} {
		_, _, err := importInputWithSpool(strings.NewReader(base+fragment+"}"), false, spool)
		Expect(err).To(HaveOccurred())
	}
	input, cleanup, err := importInputWithSpool(strings.NewReader(base+`"context_refs":["aq:gul:session:one"]}`), false, spool)
	Expect(err).NotTo(HaveOccurred())
	defer cleanup()
	Expect([]string(input.ContextRefs)).To(Equal([]string{"aq:gul:session:one"}))
})
