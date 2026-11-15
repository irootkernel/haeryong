package importer_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type authoringFixture struct {
	*fixture
	a        *importer.Authoring
	checkout string
	view     importer.AuthoringView
}

func newAuthoringFixture() *authoringFixture {
	f := newFixture(GinkgoT())
	a := &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(GinkgoT())}
	out := &authoringFixture{fixture: f, a: a, checkout: GinkgoT().TempDir()}
	r, e := a.Request(ctx, f.token, key(GinkgoT()), out.checkout, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
	Expect(e).To(Succeed())
	Expect(json.Unmarshal(r.Body, &out.view)).To(Succeed())
	return out
}
func (f *authoringFixture) write(path, body string) {
	dest := filepath.Join(f.view.AbsolutePath, path)
	Expect(os.MkdirAll(filepath.Dir(dest), 0700)).To(Succeed())
	Expect(os.WriteFile(dest, []byte(body), 0600)).To(Succeed())
}
func (f *authoringFixture) submit(operation string) (domain.Response, error) {
	digest, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
	Expect(e).To(Succeed())
	return f.a.Request(ctx, f.token, operation, f.checkout, importer.AuthoringRequest{Action: "submit", Precondition: &f.view.Precondition, SubmittedDigest: digest, Title: "local plan"})
}
func (f *authoringFixture) saved(r domain.Response) domain.DraftView {
	var out struct {
		Work  importer.AuthoringView `json:"work"`
		Draft domain.DraftView       `json:"draft"`
	}
	Expect(json.Unmarshal(r.Body, &out)).To(Succeed())
	path := f.view.AbsolutePath
	f.view = out.Work
	f.view.AbsolutePath = path
	return out.Draft
}

func authoringFileBytes(f *fixture, set string) map[string]string {
	GinkgoHelper()
	files := map[string]string{}
	after := ""
	for {
		entries, e := f.store.Entries(ctx, set, after, 64)
		Expect(e).To(Succeed())
		for _, entry := range entries {
			after = entry.Path
			if entry.Kind != "file" {
				continue
			}
			var object domain.Object
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var e error; object, e = tx.Object(entry.Hash); return e })).To(Succeed())
			Expect(f.store.Read(ctx, object, domain.Pin{Kind: "authoring_test", OwnerID: set}, func(reader io.ReadSeeker) error {
				bytes, e := io.ReadAll(reader)
				files[entry.Path] = string(bytes)
				return e
			})).To(Succeed())
		}
		if len(entries) < 64 {
			return files
		}
	}
}

var _ = Describe("Task01102 local authoring", Label("persistence"), func() {
	It("AW01 saves direct complete pending material with zero attempts and receipt-bound first publication then same-document revision", func() {
		f := newAuthoringFixture()
		f.write("overview.html", "first")
		f.write("assets/a.css", "color:red")
		f.write("a-b.txt", "ordered")
		Expect(f.view.DocumentID).To(BeNil())
		operation := key(GinkgoT())
		r, e := f.submit(operation)
		Expect(e).To(Succeed())
		first := f.saved(r)
		Expect(first.DocumentID).To(BeNil())
		Expect(first.BaseVersionID).To(BeNil())
		Expect(first.State).To(Equal("ready"))
		saved, e := f.auth.Operation(ctx, f.token, operation)
		Expect(e).To(Succeed())
		Expect(bytes.Contains(saved.Response.Body, []byte(f.view.AbsolutePath))).To(BeFalse())
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
			attempts, e := tx.ProviderAttempts(first.JobID)
			Expect(e).To(Succeed())
			Expect(attempts).To(BeEmpty())
			_, e = tx.GenerationIntent(first.JobID)
			Expect(errors.Is(e, domain.ErrNotFound)).To(BeTrue())
			return nil
		})).To(Succeed())
		_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), first.ID, first.ETag)
		Expect(e).To(Succeed())
		published, e := f.core.Draft(ctx, f.token, first.ID)
		Expect(e).To(Succeed())
		version, e := f.store.Version(ctx, *published.PublishedVersionID)
		Expect(e).To(Succeed())
		show, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "show", ReceiptID: operation})
		Expect(e).To(Succeed())
		var discovered importer.AuthoringView
		Expect(json.Unmarshal(show.Body, &discovered)).To(Succeed())
		Expect(*discovered.DocumentID).To(Equal(version.DocumentID))
		// First publication invalidates the old precondition. Explicit takeover
		// rebaselines the intact tree without pretending the external writer stopped.
		reopened, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: f.view.WorkID})
		Expect(e).To(Succeed())
		Expect(json.Unmarshal(reopened.Body, &f.view)).To(Succeed())
		f.write("overview.html", "second")
		Expect(os.Remove(filepath.Join(f.view.AbsolutePath, "a-b.txt"))).To(Succeed())
		r, e = f.submit(key(GinkgoT()))
		Expect(e).To(Succeed())
		second := f.saved(r)
		Expect(*second.DocumentID).To(Equal(version.DocumentID))
		_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), second.ID, second.ETag)
		Expect(e).To(Succeed())
		latest, e := f.store.Document(ctx, version.DocumentID)
		Expect(e).To(Succeed())
		Expect(latest.LatestVersionID).NotTo(Equal(version.ID))
		current, e := f.store.Version(ctx, latest.LatestVersionID)
		Expect(e).To(Succeed())
		entries, e := f.store.Entries(ctx, current.ContentSetID, "", 64)
		Expect(e).To(Succeed())
		for _, entry := range entries {
			Expect(entry.Path).NotTo(Equal("a-b.txt"))
		}
		old, e := f.store.Version(ctx, version.ID)
		Expect(e).To(Succeed())
		Expect(old.PayloadSHA).To(Equal(version.PayloadSHA))
		Expect(authoringFileBytes(f.fixture, old.ContentSetID)).To(Equal(map[string]string{"overview.html": "first", "assets/a.css": "color:red", "a-b.txt": "ordered"}))
		Expect(authoringFileBytes(f.fixture, current.ContentSetID)).To(Equal(map[string]string{"overview.html": "second", "assets/a.css": "color:red"}))
		digest, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
		Expect(e).To(Succeed())
		Expect(current.PayloadSHA).To(Equal(digest))
	})
	It("AW02 intentionally edited submission differs from opening baseline while stale lease and changed submitted tree are refused", func() {
		f := newAuthoringFixture()
		old := f.view
		f.write("overview.html", "draft")
		digest, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
		Expect(e).To(Succeed())
		Expect(digest).NotTo(Equal(old.Precondition.Digest))
		_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "submit", Precondition: &old.Precondition, SubmittedDigest: old.Precondition.Digest})
		Expect(e).To(MatchError(domain.ErrPrecondition))
		_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "open", WorkID: old.WorkID})
		Expect(e).To(MatchError(domain.ErrConflict))
		taken, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: old.WorkID})
		Expect(e).To(Succeed())
		Expect(json.Unmarshal(taken.Body, &f.view)).To(Succeed())
		_, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "submit", Precondition: &old.Precondition, SubmittedDigest: digest})
		Expect(e).To(MatchError(domain.ErrPrecondition))
		r, e := f.submit(key(GinkgoT()))
		Expect(e).To(Succeed())
		Expect(f.saved(r).State).To(Equal("ready"))
	})
	It("AW03 exact same-key acknowledgement recovery returns one candidate and Replace preserves origin and history through Reject", func() {
		f := newAuthoringFixture()
		f.write("overview.html", "one")
		operation := key(GinkgoT())
		digest, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
		Expect(e).To(Succeed())
		input := importer.AuthoringRequest{Action: "submit", Precondition: &f.view.Precondition, SubmittedDigest: digest, Title: "local plan"}
		first, e := f.a.Request(ctx, f.token, operation, f.checkout, input)
		Expect(e).To(Succeed())
		replay, e := f.a.Request(ctx, f.token, operation, f.checkout, input)
		Expect(e).To(Succeed())
		Expect(replay.Body).To(Equal(first.Body))
		d := f.saved(first)
		f.write("overview.html", "replacement")
		second, e := f.submit(key(GinkgoT()))
		Expect(e).To(Succeed())
		replaced := f.saved(second)
		Expect(replaced.ID).To(Equal(d.ID))
		Expect(replaced.Revision).To(Equal(d.Revision + 1))
		history, e := f.core.DraftHistory(ctx, f.token, d.ID, 0)
		Expect(e).To(Succeed())
		Expect(history.Items).To(HaveLen(3))
		_, e = f.core.RejectDraft(ctx, f.token, key(GinkgoT()), replaced.ID, replaced.ETag)
		Expect(e).To(Succeed())
		_, e = f.submit(key(GinkgoT()))
		Expect(e).To(MatchError(domain.ErrPrecondition))
		refreshed, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: f.view.WorkID})
		Expect(e).To(Succeed())
		Expect(json.Unmarshal(refreshed.Body, &f.view)).To(Succeed())
		third, e := f.submit(key(GinkgoT()))
		Expect(e).To(Succeed())
		fresh := f.saved(third)
		Expect(fresh.ID).NotTo(Equal(d.ID))
		Expect(fresh.DocumentID).To(BeNil())
	})
	It("AW04 refuses checkout-contained and aliased targets before creating payload directories", func() {
		f := newFixture(GinkgoT())
		a := &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(GinkgoT())}
		_, e := a.Request(ctx, f.token, key(GinkgoT()), filepath.Dir(f.profile.DataDir), importer.AuthoringRequest{Action: "open", ProjectID: f.project})
		Expect(e).To(MatchError(domain.ErrDenied))
		_, e = os.Stat(filepath.Join(f.profile.DataDir, "storage", "provider-spool"))
		Expect(os.IsNotExist(e)).To(BeTrue())
		alias := strings.Replace(filepath.Dir(f.profile.DataDir), "/private/tmp/", "/private/TMP/", 1)
		if alias != filepath.Dir(f.profile.DataDir) {
			ordinary, e1 := os.Stat(filepath.Dir(f.profile.DataDir))
			aliased, e2 := os.Stat(alias)
			if e1 == nil && e2 == nil && os.SameFile(ordinary, aliased) {
				_, e = a.Request(ctx, f.token, key(GinkgoT()), alias, importer.AuthoringRequest{Action: "open", ProjectID: f.project})
				Expect(e).To(MatchError(domain.ErrDenied))
			}
		}
		a.Profile.StorageState = "pending"
		_, e = a.Request(ctx, f.token, key(GinkgoT()), GinkgoT().TempDir(), importer.AuthoringRequest{Action: "open", ProjectID: f.project})
		Expect(e).To(MatchError(domain.ErrDenied))
	})
	It("AW05 a released writer cannot submit and managed admission requires its exact released complete baseline", func() {
		f := newAuthoringFixture()
		f.write("overview.html", "offline edit")
		_, e := f.a.WorkspaceAdmission(ctx, f.token, f.checkout, &f.view.Precondition)
		Expect(e).To(MatchError(domain.ErrConflict))
		released, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "release", WorkID: f.view.WorkID, Precondition: &f.view.Precondition})
		Expect(e).To(Succeed())
		path := f.view.AbsolutePath
		Expect(json.Unmarshal(released.Body, &f.view)).To(Succeed())
		f.view.AbsolutePath = path
		_, e = f.a.WorkspaceAdmission(ctx, f.token, f.checkout, &f.view.Precondition)
		Expect(e).To(MatchError(domain.ErrPrecondition))
		_, e = f.submit(key(GinkgoT()))
		Expect(e).To(MatchError(domain.ErrConflict))
	})
})
