package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	importer "haeryong.local/haeryong/internal/application/import"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

type unitInitialReadFailure struct {
	importer.Bytes
	fail func() error
}

func (b *unitInitialReadFailure) Read(context.Context, domain.Object, domain.Pin, func(io.ReadSeeker) error) error {
	return b.fail()
}

type unitInitialLeaseFault struct {
	app.Store
	document string
}

func (s *unitInitialLeaseFault) Write(ctx context.Context, apply func(app.WriteTx) error) error {
	return s.Store.Write(ctx, func(tx app.WriteTx) error {
		if err := apply(tx); err != nil {
			return err
		}
		w, err := tx.AuthoringByDocument(s.document)
		if err == nil && w.Lease != "" {
			return errors.New("controlled initial lease commit failure")
		}
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		return nil
	})
}

type unitAuthoringCancelBytes struct {
	importer.Bytes
	calls    int
	cancel   func()
	observed func()
}

func (b *unitAuthoringCancelBytes) Put(c context.Context, r io.Reader, fn func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	b.calls++
	if b.calls == 2 {
		b.observed()
		b.cancel()
	}
	return b.Bytes.Put(c, r, fn)
}

type unitAuthoringLeaseBoundaryStore struct {
	app.Store
	work    string
	change  func()
	fired   bool
	journal bool
}

func (s *unitAuthoringLeaseBoundaryStore) Write(c context.Context, fn func(app.WriteTx) error) error {
	installed := false
	err := s.Store.Write(c, func(tx app.WriteTx) error {
		if err := fn(tx); err != nil {
			return err
		}
		w, err := tx.AuthoringWork(s.work)
		if err != nil {
			return err
		}
		if w.Installing != "" {
			s.journal = true
		}
		installed = s.journal && w.Installing == "" && w.Displaced != "" && w.Released
		return nil
	})
	if err == nil && installed && !s.fired {
		s.fired = true
		s.change()
	}
	return err
}

type unitAuthoringIntegrityBytes struct {
	importer.Bytes
	unavailable bool
}

func (b unitAuthoringIntegrityBytes) Put(c context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	if b.unavailable {
		return domain.Object{}, context.DeadlineExceeded
	}
	return b.Bytes.Put(c, r, func(tx app.WriteTx, o domain.Object) error { o.Size++; return commit(tx, o) })
}

var _ = Describe("Task01102 authoring reopen, reconciliation, runtime, and error invariants", Label("unit"), func() {
	It("AW13 legacy exact material is lazily bound and Trash during reopen preparation preserves original edits", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		document, version := f.imported(t, f.sealed(t, nil, "exact legacy bytes"), key(t))
		r, err := f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
			Action: "open", ProjectID: f.project, DocumentID: &document,
		})
		Expect(err).To(Succeed())
		var v importer.AuthoringView
		Expect(json.Unmarshal(r.Body, &v)).To(Succeed())
		Expect(*v.BaseVersionID).To(Equal(version))
		prior, err := f.fsys.ReadFile(path.Join(v.AbsolutePath, "hello.html"))
		Expect(err).To(Succeed())
		Expect(string(prior)).To(Equal("exact legacy bytes"))
		v = f.release(v)
		originalRoot := path.Join(f.profile.DataDir, "storage", "provider-spool", f.project, v.WorkID)
		f.core.Bytes = &unitAuthoringReadHook{Bytes: f.store, change: func() {
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { return tx.TestTrashDocument(document) })).To(Succeed())
		}}
		_, err = f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
			Action: "reopen", WorkID: v.WorkID, Precondition: &v.Precondition,
		})
		Expect(errors.Is(err, domain.ErrNotFound)).To(BeTrue())
		retained, err := f.fsys.ReadFile(path.Join(originalRoot, "hello.html"))
		Expect(err).To(Succeed())
		Expect(string(retained)).To(Equal("exact legacy bytes"))
	})

	for _, mode := range []string{"commit", "missing-prepared"} {
		mode := mode
		It("AW15 released reopen recovers "+mode+" journal with retained exact prior material", func() {
			t := GinkgoT()
			f := newPureAuthoringFixture(t)
			f.write("overview.html", "saved")
			r, err := f.submit(key(t))
			Expect(err).To(Succeed())
			draft := f.saved(r)
			f.view = f.release(f.view)
			root := f.view.AbsolutePath
			fault := &unitAuthoringInstallFaultStore{Store: f.store, fsys: f.fsys, work: f.view.WorkID, mode: mode, failure: errors.New("controlled reopen rename rollback")}
			f.core.Store = fault
			_, err = f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
				Action: "reopen", WorkID: f.view.WorkID, Precondition: &f.view.Precondition,
			})
			Expect(err).To(HaveOccurred())
			f.core.Store = f.store
			pending := f.binding(f.view.WorkID)
			Expect(pending.Installing).NotTo(BeEmpty())
			info, err := f.fsys.Stat(pending.Displaced)
			Expect(err).To(Succeed())
			Expect(info.IsDir()).To(BeTrue())

			r, err = f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: f.view.WorkID})
			Expect(err).To(Succeed())
			Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
			data, err := f.fsys.ReadFile(path.Join(root, "overview.html"))
			Expect(err).To(Succeed())
			Expect(strings.TrimSpace(string(data))).To(Equal("saved"))
			candidate, err := f.core.Draft(ctx, f.token, draft.ID)
			Expect(err).To(Succeed())
			Expect(candidate).To(Equal(draft))
		})
	}

	for _, mode := range []string{"retry", "restart", "cancel", "edited"} {
		mode := mode
		It("AW26 "+mode+" after initial prior read failure never issues an empty legacy workspace", func() {
			t := GinkgoT()
			f := newPureAuthoringFixture(t)
			document, version := f.initialPrior(t)
			original, err := f.store.Version(ctx, version)
			Expect(err).To(Succeed())
			operation := key(t)
			request := importer.AuthoringRequest{Action: "open", ProjectID: f.project, DocumentID: &document}
			reqCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			reads := 0
			f.core.Bytes = &unitInitialReadFailure{Bytes: f.store, fail: func() error {
				reads++
				if mode == "cancel" {
					cancel()
					return context.Canceled
				}
				return errors.New("controlled transient prior read")
			}}
			_, err = f.a.Request(reqCtx, f.token, operation, f.checkout, request)
			Expect(err).To(HaveOccurred())
			Expect(reads).To(Equal(1))
			f.core.Bytes = f.store

			var pending domain.AuthoringWork
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; pending, err = tx.AuthoringByDocument(document); return err })).To(Succeed())
			Expect(pending.Revision).To(Equal(int64(1)))
			Expect(pending.Lease).To(BeEmpty())
			Expect(pending.Installing).To(BeEmpty())
			root := path.Join(f.profile.DataDir, "storage", "provider-spool", f.project, pending.ID)
			_, err = f.fsys.Stat(root)
			Expect(os.IsNotExist(err)).To(BeTrue())

			if mode == "restart" {
				f.store.SimulateRestart()
				f.a = &importer.Authoring{Core: f.core, Profile: f.profile, Instance: key(t), FS: f.fsys}
			}
			if mode == "edited" {
				Expect(f.fsys.MkdirAll(root, 0o700)).To(Succeed())
				Expect(f.fsys.WriteFile(path.Join(root, "owner-edit.txt"), []byte("retain displaced attempt edit"), 0o600)).To(Succeed())
			}
			retry, retryErr := f.a.Request(ctx, f.token, operation, f.checkout, request)
			digest := f.digest(root)
			if mode == "edited" {
				Expect(retryErr).To(MatchError(domain.ErrPrecondition))
				body, err := f.fsys.ReadFile(path.Join(root, "owner-edit.txt"))
				Expect(err).To(Succeed())
				Expect(string(body)).To(Equal("retain displaced attempt edit"))
				Expect(f.binding(pending.ID)).To(Equal(pending))
			} else {
				Expect(retryErr).To(Succeed())
				Expect(digest).To(Equal(original.PayloadSHA))
				for rel, expected := range map[string]string{
					"prior.html": "<html>complete original</html>", "assets/app.js": "globalThis.prior=true", "assets/style.css": "body{color:blue}",
				} {
					body, err := f.fsys.ReadFile(path.Join(root, rel))
					Expect(err).To(Succeed())
					Expect(string(body)).To(Equal(expected))
				}
				replay, err := f.a.Request(ctx, f.token, operation, f.checkout, request)
				Expect(err).To(Succeed())
				Expect(replay.Body).To(Equal(retry.Body))
			}
			retained, err := f.store.Version(ctx, version)
			Expect(err).To(Succeed())
			Expect(retained).To(Equal(original))
		})
	}

	It("AW27 initial lease commit retry reuses exact installed prior while unissued owner edits remain guarded", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		document, version := f.initialPrior(t)
		prior, err := f.store.Version(ctx, version)
		Expect(err).To(Succeed())
		operation := key(t)
		request := importer.AuthoringRequest{Action: "open", ProjectID: f.project, DocumentID: &document}
		f.core.Store = &unitInitialLeaseFault{Store: f.store, document: document}
		_, err = f.a.Request(ctx, f.token, operation, f.checkout, request)
		Expect(err).To(MatchError("controlled initial lease commit failure"))
		f.core.Store = f.store
		var w domain.AuthoringWork
		Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; w, err = tx.AuthoringByDocument(document); return err })).To(Succeed())
		Expect(w.Lease).To(BeEmpty())
		Expect(w.Installing).To(BeEmpty())
		root := path.Join(f.profile.DataDir, "storage", "provider-spool", f.project, w.ID)
		Expect(f.digest(root)).To(Equal(prior.PayloadSHA))
		retry, err := f.a.Request(ctx, f.token, operation, f.checkout, request)
		Expect(err).To(Succeed())
		var opened importer.AuthoringView
		Expect(json.Unmarshal(retry.Body, &opened)).To(Succeed())
		Expect(opened.WorkID).To(Equal(w.ID))
		Expect(opened.Precondition.Lease).NotTo(BeEmpty())
		Expect(opened.Precondition.Digest).To(Equal(prior.PayloadSHA))
	})

	It("AW36 old-runtime actions under a freshly authenticated owner are fenced before mutation and reopen issues fresh authority", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		f.write("payload.html", "saved exact")
		r, err := f.submit(key(t))
		Expect(err).To(Succeed())
		candidate := f.saved(r)
		f.view = f.release(f.view)
		old := f.view
		retained := "/mem/prior-tree-" + key(t)
		Expect(f.fsys.Rename(old.AbsolutePath, retained)).To(Succeed())
		f.store.Auth.Library.RuntimeGeneration = key(t)
		pairing, err := f.auth.CreatePairing(ctx, "http://127.0.0.1:9270", "fresh runtime owner", "test")
		Expect(err).To(Succeed())
		_, err = f.auth.Decide(ctx, f.token, domain.PairingDecision{
			ID: pairing.ID, Code: pairing.Code, Origin: pairing.Origin, ETag: pairing.ETag, OperationID: key(t), Action: "approve",
		})
		Expect(err).To(Succeed())
		polled, err := f.auth.Poll(ctx, pairing.ID, pairing.PollingSecret, pairing.Origin)
		Expect(err).To(Succeed())
		f.token = polled.Token
		before := f.binding(old.WorkID)
		for _, action := range []string{"submit", "release", "open", "takeover", "materialize"} {
			req := importer.AuthoringRequest{
				Action: action, WorkID: old.WorkID, Precondition: &old.Precondition,
				SubmittedDigest: old.Precondition.Digest, CandidateID: candidate.ID, CandidateRevision: candidate.Revision,
			}
			op := key(t)
			_, err = f.a.Request(ctx, f.token, op, f.checkout, req)
			Expect(err).To(MatchError(domain.ErrPrecondition), action)
			Expect(f.binding(old.WorkID)).To(Equal(before))
			_, err = f.auth.Operation(ctx, f.token, op)
			Expect(err).To(MatchError(domain.ErrNotFound))
			_, err = f.fsys.Stat(old.AbsolutePath)
			Expect(os.IsNotExist(err)).To(BeTrue())
		}
		_, err = f.a.WorkspaceAdmission(ctx, f.token, f.checkout, &old.Precondition)
		Expect(err).To(MatchError(domain.ErrPrecondition))
		reopened, err := f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: old.WorkID})
		Expect(err).To(Succeed())
		Expect(json.Unmarshal(reopened.Body, &f.view)).To(Succeed())
		Expect(f.view.WorkID).To(Equal(old.WorkID))
		Expect(f.view.Precondition.Runtime).NotTo(Equal(old.Precondition.Runtime))
		Expect(f.view.Precondition.Lease).NotTo(Equal(old.Precondition.Lease))
		data, err := f.fsys.ReadFile(path.Join(f.view.AbsolutePath, "payload.html"))
		Expect(err).To(Succeed())
		Expect(string(data)).To(Equal("saved exact"))
		saved, err := f.core.Draft(ctx, f.token, candidate.ID)
		Expect(err).To(Succeed())
		Expect(saved).To(Equal(candidate))
	})

	for _, state := range []string{"ready-held", "ready-released", "published-held", "published-released"} {
		state := state
		It("AW31 "+state+" external publication retains old candidate and recovers the same binding explicitly", func() {
			t := GinkgoT()
			f := newPureAuthoringFixture(t)
			f.write("hello.html", "exact first")
			receiptOp := key(t)
			response, err := f.submit(receiptOp)
			Expect(err).To(Succeed())
			first := f.saved(response)
			_, err = f.core.PublishDraft(ctx, f.token, key(t), first.ID, first.ETag)
			Expect(err).To(Succeed())
			taken, err := f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: f.view.WorkID})
			Expect(err).To(Succeed())
			Expect(json.Unmarshal(taken.Body, &f.view)).To(Succeed())
			f.write("hello.html", "exact retained candidate")
			response, err = f.submit(key(t))
			Expect(err).To(Succeed())
			candidate := f.saved(response)
			if state == "published-held" || state == "published-released" {
				_, err = f.core.PublishDraft(ctx, f.token, key(t), candidate.ID, candidate.ETag)
				Expect(err).To(Succeed())
				taken, err = f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: f.view.WorkID})
				Expect(err).To(Succeed())
				Expect(json.Unmarshal(taken.Body, &f.view)).To(Succeed())
			}
			if state == "ready-released" || state == "published-released" {
				f.view = f.release(f.view)
			}
			old := f.binding(f.view.WorkID)
			original, err := f.core.Draft(ctx, f.token, candidate.ID)
			Expect(err).To(Succeed())
			history, err := f.core.DraftHistory(ctx, f.token, candidate.ID, 0)
			Expect(err).To(Succeed())
			savedReceipt, err := f.auth.Operation(ctx, f.token, receiptOp)
			Expect(err).To(Succeed())
			latest := f.externalVersion(t, *old.DocumentID, *old.BaseVersionID, "independent latest")
			tree := f.digest(f.view.AbsolutePath)
			if !old.Released {
				f.view = f.release(f.view)
			}
			reopen := importer.AuthoringRequest{Action: "reopen", WorkID: old.ID, Precondition: &f.view.Precondition}
			if state == "ready-held" || state == "ready-released" {
				_, err = f.a.Request(ctx, f.token, key(t), f.checkout, reopen)
				Expect(err).To(MatchError(importer.ErrVersionConflict))
				current, err := f.core.Draft(ctx, f.token, candidate.ID)
				Expect(err).To(Succeed())
				Expect(current).To(Equal(original))
				h, err := f.core.DraftHistory(ctx, f.token, candidate.ID, 0)
				Expect(err).To(Succeed())
				Expect(h).To(Equal(history))
				Expect(f.digest(f.view.AbsolutePath)).To(Equal(tree))
				_, err = f.core.RejectDraft(ctx, f.token, key(t), candidate.ID, original.ETag)
				Expect(err).To(Succeed())
			}
			response, err = f.a.Request(ctx, f.token, key(t), f.checkout, reopen)
			Expect(err).To(Succeed())
			Expect(json.Unmarshal(response.Body, &f.view)).To(Succeed())
			Expect(f.view.WorkID).To(Equal(old.ID))
			Expect(*f.view.BaseVersionID).To(Equal(latest))
			data, err := f.fsys.ReadFile(path.Join(f.view.AbsolutePath, "hello.html"))
			Expect(err).To(Succeed())
			Expect(string(data)).To(Equal("independent latest"))
			origAgain, err := f.auth.Operation(ctx, f.token, receiptOp)
			Expect(err).To(Succeed())
			Expect(origAgain.Response.Body).To(Equal(savedReceipt.Response.Body))
		})
	}

	It("AW33 missing issued root refuses open and takeover then explicit released reopen restores exact saved candidate", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		f.write("nested/saved.html", "saved exact")
		response, err := f.submit(key(t))
		Expect(err).To(Succeed())
		candidate := f.saved(response)
		f.view = f.release(f.view)
		before := f.binding(f.view.WorkID)
		Expect(f.fsys.RemoveAll(f.view.AbsolutePath)).To(Succeed())
		for _, action := range []string{"open", "takeover"} {
			_, err = f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{Action: action, WorkID: f.view.WorkID})
			Expect(err).To(MatchError(domain.ErrReconciliation))
			Expect(f.binding(before.ID)).To(Equal(before))
			_, err = f.fsys.Stat(f.view.AbsolutePath)
			Expect(os.IsNotExist(err)).To(BeTrue())
		}
		response, err = f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{Action: "reopen", WorkID: before.ID})
		Expect(err).To(Succeed())
		Expect(json.Unmarshal(response.Body, &f.view)).To(Succeed())
		data, err := f.fsys.ReadFile(path.Join(f.view.AbsolutePath, "nested/saved.html"))
		Expect(err).To(Succeed())
		Expect(string(data)).To(Equal("saved exact"))
		saved, err := f.core.Draft(ctx, f.token, candidate.ID)
		Expect(err).To(Succeed())
		Expect(saved).To(Equal(candidate))
	})

	It("AW34 exact binding survives removal of historical caller while current caller remains verified", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		old := f.view
		Expect(f.fsys.Remove(f.checkout)).To(Succeed())
		f.checkout = "/mem/new-checkout-" + key(t)
		Expect(f.fsys.MkdirAll(f.checkout, 0o700)).To(Succeed())
		response, err := f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{Action: "show", WorkID: old.WorkID})
		Expect(err).To(Succeed())
		Expect(json.Unmarshal(response.Body, &f.view)).To(Succeed())
		Expect(f.view).To(Equal(old))
		f.view = f.release(f.view)
		_, err = f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
			Action: "reopen", WorkID: old.WorkID, Precondition: &f.view.Precondition,
		})
		Expect(err).To(Succeed())
	})

	It("AW40 legacy document-ID discovery rejects replaces and publishes complete edited bytes without changing prior material", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		document, version := f.initialPrior(t)
		original, err := f.store.Version(ctx, version)
		Expect(err).To(Succeed())
		prior := f.fileBytes(original.ContentSetID)
		r, err := f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
			Action: "open", ProjectID: f.project, DocumentID: &document,
		})
		Expect(err).To(Succeed())
		Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
		show, err := f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{Action: "show", DocumentID: &document})
		Expect(err).To(Succeed())
		Expect(show.Body).To(MatchJSON(r.Body))
		f.write("prior.html", "first legacy revision")
		r, err = f.submit(key(t))
		Expect(err).To(Succeed())
		first := f.saved(r)
		_, err = f.core.RejectDraft(ctx, f.token, key(t), first.ID, first.ETag)
		Expect(err).To(Succeed())
		r, err = f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{Action: "takeover", DocumentID: &document})
		Expect(err).To(Succeed())
		Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
		r, err = f.submit(key(t))
		Expect(err).To(Succeed())
		second := f.saved(r)
		Expect(second.ID).NotTo(Equal(first.ID))
		f.write("prior.html", "replacement legacy revision")
		r, err = f.submit(key(t))
		Expect(err).To(Succeed())
		replacement := f.saved(r)
		Expect(replacement.ID).To(Equal(second.ID))
		Expect(replacement.Revision).To(Equal(second.Revision + 1))
		_, err = f.core.PublishDraft(ctx, f.token, key(t), replacement.ID, replacement.ETag)
		Expect(err).To(Succeed())
		current, err := f.store.Document(ctx, document)
		Expect(err).To(Succeed())
		Expect(current.LatestVersionID).NotTo(Equal(version))
		published, err := f.store.Version(ctx, current.LatestVersionID)
		Expect(err).To(Succeed())
		expected := map[string]string{}
		for p, b := range prior {
			expected[p] = b
		}
		expected["prior.html"] = "replacement legacy revision"
		Expect(f.fileBytes(published.ContentSetID)).To(Equal(expected))
		Expect(f.fileBytes(original.ContentSetID)).To(Equal(prior))
	})

	It("AW41 cancellation after first durable capture pin reclaims staging and retains original work and edited tree", func() {
		t := GinkgoT()
		f := newPureAuthoringFixture(t)
		f.write("a.html", "first durable bytes")
		f.write("z.html", "cancel second")
		before := f.binding(f.view.WorkID)
		digest := f.digest(f.view.AbsolutePath)
		c, cancel := context.WithCancel(ctx)
		defer cancel()
		observed := false
		f.core.Bytes = &unitAuthoringCancelBytes{Bytes: f.store, cancel: cancel, observed: func() {
			pins := 0
			for _, p := range f.store.Ops.Pins {
				if p.Kind == "authoring_capture" {
					pins++
				}
			}
			Expect(pins).To(Equal(1))
			Expect(len(f.store.Imports.AuthoringStaging)).To(Equal(1))
			observed = true
		}}
		_, err := f.a.Request(c, f.token, key(t), f.checkout, importer.AuthoringRequest{
			Action: "submit", WorkID: f.view.WorkID, Precondition: &f.view.Precondition, SubmittedDigest: digest,
		})
		Expect(err).To(MatchError(context.Canceled))
		Expect(observed).To(BeTrue())
		Expect(f.store.Imports.AuthoringStaging).To(BeEmpty())
		for _, p := range f.store.Ops.Pins {
			Expect(p.Kind).NotTo(Equal("authoring_capture"))
		}
		Expect(f.binding(f.view.WorkID)).To(Equal(before))
		Expect(f.digest(f.view.AbsolutePath)).To(Equal(digest))
		Expect(f.store.Imports.Drafts).To(BeEmpty())
	})

	for _, change := range []string{"base", "permissions"} {
		change := change
		It("AW42 "+change+" changes during saved preparation refuse before install or lease commit", func() {
			t := GinkgoT()
			f := newPureAuthoringFixture(t)
			document, version := f.initialPrior(t)
			r, err := f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
				Action: "open", ProjectID: f.project, DocumentID: &document,
			})
			Expect(err).To(Succeed())
			Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
			f.view = f.release(f.view)
			before := f.binding(f.view.WorkID)
			tree := f.digest(f.view.AbsolutePath)
			f.core.Bytes = &unitAuthoringReadHook{Bytes: f.store, change: func() {
				f.core.Bytes = f.store
				if change == "base" {
					f.externalVersion(t, document, version, "new independent bytes")
				} else {
					Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
						scope, err := tx.Scope(f.project)
						if err != nil {
							return err
						}
						return tx.ApplyProjectConfiguration(f.project, "", "", true, scope.Project.PermissionsRevision)
					})).To(Succeed())
				}
			}}
			_, err = f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
				Action: "reopen", WorkID: f.view.WorkID, Precondition: &f.view.Precondition,
			})
			Expect(err).To(MatchError(domain.ErrPrecondition))
			Expect(f.binding(f.view.WorkID)).To(Equal(before))
			Expect(f.digest(f.view.AbsolutePath)).To(Equal(tree))
		})
	}

	for _, change := range []string{"base", "permissions", "runtime"} {
		change := change
		It("AW45 "+change+" advances after complete install but before final lease commit and cannot issue stale authority", func() {
			t := GinkgoT()
			f := newPureAuthoringFixture(t)
			document, version := f.initialPrior(t)
			r, err := f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
				Action: "open", ProjectID: f.project, DocumentID: &document,
			})
			Expect(err).To(Succeed())
			Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
			f.view = f.release(f.view)
			before := f.binding(f.view.WorkID)
			boundary := &unitAuthoringLeaseBoundaryStore{Store: f.store, work: f.view.WorkID, change: func() {
				f.core.Store = f.store
				switch change {
				case "base":
					f.externalVersion(t, document, version, "published during lease commit")
				case "runtime":
					f.store.Auth.Library.RuntimeGeneration = key(t)
				default:
					Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
						scope, err := tx.Scope(f.project)
						if err != nil {
							return err
						}
						return tx.ApplyProjectConfiguration(f.project, "", "", true, scope.Project.PermissionsRevision)
					})).To(Succeed())
				}
			}}
			f.core.Bytes = &unitAuthoringReadHook{Bytes: f.store, change: func() { f.core.Store = boundary }}
			_, err = f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{
				Action: "reopen", WorkID: f.view.WorkID, Precondition: &f.view.Precondition,
			})
			Expect(boundary.fired).To(BeTrue())
			if change == "base" {
				Expect(err).To(MatchError(importer.ErrVersionConflict))
			} else {
				Expect(err).To(MatchError(domain.ErrPrecondition))
			}
			after := f.binding(f.view.WorkID)
			Expect(after.Lease).To(Equal(before.Lease))
			Expect(after.Released).To(BeTrue())
			Expect(after.OperationID).To(Equal(before.OperationID))
		})
	}

	for _, mode := range []string{"version", "integrity", "unavailable"} {
		mode := mode
		It("AW35 canonical "+mode+" refusal preserves error category and no work mutation", func() {
			t := GinkgoT()
			f := newPureAuthoringFixture(t)
			req := importer.AuthoringRequest{Action: "submit", WorkID: f.view.WorkID, Precondition: &f.view.Precondition}
			switch mode {
			case "version":
				f.write("hello.html", "old")
				r, err := f.submit(key(t))
				Expect(err).To(Succeed())
				d := f.saved(r)
				_, err = f.core.PublishDraft(ctx, f.token, key(t), d.ID, d.ETag)
				Expect(err).To(Succeed())
				r, err = f.a.Request(ctx, f.token, key(t), f.checkout, importer.AuthoringRequest{Action: "takeover", WorkID: f.view.WorkID})
				Expect(err).To(Succeed())
				Expect(json.Unmarshal(r.Body, &f.view)).To(Succeed())
				old := f.binding(f.view.WorkID)
				f.externalVersion(t, *old.DocumentID, *old.BaseVersionID, "external")
				req.Precondition = &f.view.Precondition
			case "integrity", "unavailable":
				f.write("hello.html", "retain exact")
				f.core.Bytes = unitAuthoringIntegrityBytes{Bytes: f.store, unavailable: mode == "unavailable"}
			}
			req.SubmittedDigest = f.digest(f.view.AbsolutePath)
			before := f.binding(f.view.WorkID)
			_, err := f.a.Request(ctx, f.token, key(t), f.checkout, req)
			Expect(err).To(HaveOccurred())
			switch mode {
			case "version":
				Expect(err).To(MatchError(importer.ErrVersionConflict))
			case "integrity":
				Expect(errors.Is(err, domain.ErrContentIntegrity)).To(BeTrue())
			case "unavailable":
				Expect(errors.Is(err, context.DeadlineExceeded)).To(BeTrue())
			}
			Expect(f.binding(f.view.WorkID)).To(Equal(before))
		})
	}

	for _, mode := range []string{"unavailable", "context", "destination"} {
		mode := mode
		It("AW46 saved reopen "+mode+" preserves diagnosis, exact material, and safe retry", func() {
			t := GinkgoT()
			f := newPureAuthoringFixture(t)
			f.write("payload.html", "exact saved prior")
			r, err := f.submit(key(t))
			Expect(err).To(Succeed())
			candidate := f.saved(r)
			f.view = f.release(f.view)
			before := f.binding(f.view.WorkID)
			tree := f.digest(f.view.AbsolutePath)
			var draft domain.Draft
			Expect(f.store.Write(ctx, func(tx app.WriteTx) error { var err error; draft, err = tx.Draft(candidate.ID); return err })).To(Succeed())
			savedBytes := f.fileBytes(draft.ContentSetID)
			fired := false
			if mode == "destination" {
				f.core.Bytes = &unitAuthoringReadHook{Bytes: f.store, change: func() {
					parent := path.Join(f.profile.DataDir, "storage", "authoring-retained", f.view.WorkID)
					trees, err := f.fsys.ReadDir(parent)
					Expect(err).To(Succeed())
					Expect(trees).To(HaveLen(1))
					paths := make([]string, 0, len(savedBytes))
					for p := range savedBytes {
						paths = append(paths, p)
					}
					sort.Strings(paths)
					collision := path.Join(parent, trees[0].Name(), paths[0])
					Expect(f.fsys.MkdirAll(path.Dir(collision), 0o700)).To(Succeed())
					Expect(f.fsys.WriteFile(collision, []byte("destination collision sentinel"), 0o600)).To(Succeed())
					fired = true
				}}
			} else {
				fault := error(syscall.EIO)
				if mode == "context" {
					fault = context.DeadlineExceeded
				}
				f.store.SetReadFault(func() error {
					fired = true
					return fault
				})
			}
			input := importer.AuthoringRequest{Action: "reopen", WorkID: f.view.WorkID, Precondition: &f.view.Precondition}
			operation := key(t)
			_, err = f.a.Request(ctx, f.token, operation, f.checkout, input)
			Expect(err).To(HaveOccurred())
			Expect(fired).To(BeTrue())
			Expect(f.binding(f.view.WorkID)).To(Equal(before))
			Expect(f.digest(f.view.AbsolutePath)).To(Equal(tree))

			f.core.Bytes = f.store
			f.store.SetReadFault(nil)
			raw, err := f.a.Request(ctx, f.token, operation, f.checkout, input)
			Expect(err).To(Succeed())
			var restored importer.AuthoringView
			Expect(json.Unmarshal(raw.Body, &restored)).To(Succeed())
			Expect(restored.WorkID).To(Equal(before.ID))
			for rel, body := range savedBytes {
				actual, err := f.fsys.ReadFile(path.Join(f.view.AbsolutePath, rel))
				Expect(err).To(Succeed())
				Expect(string(actual)).To(Equal(body))
			}
		})
	}
})
