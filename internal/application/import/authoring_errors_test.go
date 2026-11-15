package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"haeryong.local/haeryong/internal/adapters/contentstore"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type authoringIntegrityBytes struct {
	importer.Bytes
	unavailable bool
}

func (b authoringIntegrityBytes) Put(c context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	if b.unavailable {
		return domain.Object{}, context.DeadlineExceeded
	}
	return b.Bytes.Put(c, r, func(tx app.WriteTx, o domain.Object) error { o.Size++; return commit(tx, o) })
}

var _ = Describe("Task01102 saved material error propagation", Label("persistence"), func() {
	for _, action := range []string{"reopen", "materialize"} {
		for _, mode := range []string{"integrity", "unavailable", "context", "destination"} {
			It("AW46 signed saved "+action+" "+mode+" preserves diagnosis, exact material and safe retry", func() {
				f := newAuthoringFixture()
				var candidate domain.DraftView
				if action == "materialize" {
					// Controlled in-process managed output, never a native provider.
					candidate = readyAuthoringManaged(f)
				} else {
					f.write("payload.html", "exact saved prior")
					r, e := f.submit(key(GinkgoT()))
					Expect(e).To(Succeed())
					candidate = f.saved(r)
					f.view = releaseAuthoring(f, f.view)
				}
				before := authoringBinding(f, f.view.WorkID)
				tree, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
				Expect(e).To(Succeed())
				savedBytes := authoringFileBytes(f.fixture, authoringCandidateSet(f, candidate.ID))
				rows := authoringCounts(f.fixture)
				fault := error(contentstore.ErrIntegrity)
				code := "CONTENT_INTEGRITY_ERROR"
				if mode == "unavailable" {
					fault, code = syscall.EIO, "SERVICE_RECOVERING"
				}
				if mode == "context" {
					fault, code = context.DeadlineExceeded, "SERVICE_RECOVERING"
				}
				fired := false
				status := 503
				if mode == "destination" {
					code, status = "INVALID_REQUEST", 400
					f.core.Bytes = &authoringReadBytes{Bytes: f.store, change: func() {
						parent := filepath.Join(f.profile.DataDir, "storage", "authoring-retained", f.view.WorkID)
						trees, e := os.ReadDir(parent)
						Expect(e).To(Succeed())
						Expect(trees).To(HaveLen(1))
						var paths []string
						for path := range savedBytes {
							paths = append(paths, path)
						}
						sort.Strings(paths)
						collision := filepath.Join(parent, trees[0].Name(), filepath.FromSlash(paths[0]))
						Expect(os.MkdirAll(filepath.Dir(collision), 0700)).To(Succeed())
						Expect(os.WriteFile(collision, []byte("destination collision sentinel"), 0600)).To(Succeed())
						fired = true
					}}
				} else {
					f.filesFault(GinkgoT(), func(boundary contentstore.Boundary) error {
						if boundary == contentstore.Write {
							fired = true
							return fault
						}
						return nil
					})
				}
				input := importer.AuthoringRequest{Action: action, WorkID: f.view.WorkID, Precondition: &f.view.Precondition, CandidateID: candidate.ID, CandidateRevision: candidate.Revision}
				operation := key(GinkgoT())
				call := signedAuthoring(f, nil)
				_, e = call(operation, input)
				var failure *localcontrol.BootstrapError
				Expect(errors.As(e, &failure)).To(BeTrue())
				AddReportEntry("saved read refusal", map[string]any{"action": action, "mode": mode, "fault_fired": fired, "code": failure.Code, "status": failure.Status})
				Expect(fired).To(BeTrue())
				Expect(failure.Code).To(Equal(code))
				Expect(failure.Status).To(Equal(status))
				Expect(authoringBinding(f, f.view.WorkID)).To(Equal(before))
				Expect(authoringCounts(f.fixture)).To(Equal(rows))
				after, e := importer.AuthoringDigest(ctx, f.view.AbsolutePath)
				Expect(e).To(Succeed())
				Expect(after).To(Equal(tree))
				current, e := f.core.Draft(ctx, f.token, candidate.ID)
				Expect(e).To(Succeed())
				Expect(current).To(Equal(candidate))
				f.core.Bytes = f.store
				f.filesFault(GinkgoT(), func(contentstore.Boundary) error { return nil })
				Expect(authoringFileBytes(f.fixture, authoringCandidateSet(f, candidate.ID))).To(Equal(savedBytes))
				raw, e := call(operation, input)
				Expect(e).To(Succeed())
				var restored importer.AuthoringView
				Expect(json.Unmarshal(raw, &restored)).To(Succeed())
				Expect(restored.WorkID).To(Equal(before.ID))
				for path, body := range savedBytes {
					actual, e := os.ReadFile(filepath.Join(f.view.AbsolutePath, path))
					Expect(e).To(Succeed())
					Expect(string(actual)).To(Equal(body))
				}
			})
		}
	}
})

var _ = Describe("Task01102 canonical authoring failures", Label("persistence"), func() {
	for _, mode := range []string{"version", "journal", "package", "integrity", "unavailable"} {
		It("AW35 signed "+mode+" preserves canonical recovery code and no work mutation", func() {
			f := newAuthoringFixture()
			request := importer.AuthoringRequest{Action: "submit", WorkID: f.view.WorkID, Precondition: &f.view.Precondition}
			code, status := "", 0
			switch mode {
			case "version":
				f.write("hello.html", "old")
				r, e := f.submit(key(GinkgoT()))
				Expect(e).To(Succeed())
				d := f.saved(r)
				_, e = f.core.PublishDraft(ctx, f.token, key(GinkgoT()), d.ID, d.ETag)
				Expect(e).To(Succeed())
				r, e = f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: f.view.WorkID})
				Expect(e).To(Succeed())
				Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
				old := authoringBinding(f, f.view.WorkID)
				externalAuthoringVersion(f, *old.DocumentID, *old.BaseVersionID, "external")
				request.Precondition = &f.view.Precondition
				code, status = "VERSION_CONFLICT", 409
			case "journal":
				candidate := readyAuthoringManaged(f)
				f.core.Store = &authoringInstallStore{Store: f.store, work: f.view.WorkID, mode: "missing-prepared", failure: errors.New("install fault")}
				_, e := f.a.Request(ctx, f.token, key(GinkgoT()), f.checkout, importer.AuthoringRequest{Action: "materialize", WorkID: f.view.WorkID, Precondition: &f.view.Precondition, CandidateID: candidate.ID, CandidateRevision: candidate.Revision})
				Expect(e).To(HaveOccurred())
				f.core.Store = f.store
				request = importer.AuthoringRequest{Action: "open", WorkID: f.view.WorkID}
				code, status = "OPERATION_RECONCILIATION_REQUIRED", 409
			case "package":
				Expect(exec.Command("mkfifo", filepath.Join(f.view.AbsolutePath, "unsupported-pipe")).Run()).To(Succeed())
				code, status = "PACKAGE_INVALID", 422
			case "integrity", "unavailable":
				f.write("hello.html", "retain exact")
				f.core.Bytes = authoringIntegrityBytes{Bytes: f.store, unavailable: mode == "unavailable"}
				code, status = "CONTENT_INTEGRITY_ERROR", 503
				if mode == "unavailable" {
					code = "SERVICE_RECOVERING"
				}
			}
			if request.Action == "submit" {
				if mode == "package" {
					request.SubmittedDigest = strings.Repeat("0", 64)
				} else {
					var e error
					request.SubmittedDigest, e = importer.AuthoringDigest(ctx, f.view.AbsolutePath)
					Expect(e).To(Succeed())
				}
			}
			before := authoringBinding(f, f.view.WorkID)
			call := signedAuthoring(f, nil)
			_, e := call(key(GinkgoT()), request)
			var failure *localcontrol.BootstrapError
			Expect(errors.As(e, &failure)).To(BeTrue())
			AddReportEntry("canonical refusal", map[string]any{"code": failure.Code, "status": failure.Status})
			Expect(failure.Code).To(Equal(code))
			Expect(failure.Status).To(Equal(status))
			Expect(authoringBinding(f, f.view.WorkID)).To(Equal(before))
			if mode == "integrity" || mode == "unavailable" {
				bytes, e := os.ReadFile(f.view.AbsolutePath + "/hello.html")
				Expect(e).To(Succeed())
				Expect(string(bytes)).To(Equal("retain exact"))
			}
		})
	}
})
