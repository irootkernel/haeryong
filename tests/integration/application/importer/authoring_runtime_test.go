package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	importer "haeryong.local/haeryong/internal/application/import"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("Task01102 AW36 signed old-runtime actions under a freshly authenticated owner are fenced before mutation and saved reopen keeps old handles separate", Label("persistence"), func() {
	f := newAuthoringFixture()
	f.write("payload.html", "saved exact")
	r, e := f.submit(key(GinkgoT()))
	Expect(e).To(Succeed())
	candidate := f.saved(r)
	f.view = releaseAuthoring(f, f.view)
	old := f.view
	oldRoot, e := os.OpenRoot(old.AbsolutePath)
	Expect(e).To(Succeed())
	defer oldRoot.Close()
	retained := filepath.Join(GinkgoT().TempDir(), "prior-tree")
	Expect(os.Rename(old.AbsolutePath, retained)).To(Succeed())
	f.execSQL("UPDATE libraries SET runtime_generation='" + key(GinkgoT()) + "'")
	pairing, e := f.auth.CreatePairing(ctx, "http://127.0.0.1:9270", "fresh runtime owner", "test")
	Expect(e).To(Succeed())
	_, e = f.auth.Decide(ctx, f.token, domain.PairingDecision{ID: pairing.ID, Code: pairing.Code, Origin: pairing.Origin, ETag: pairing.ETag, OperationID: key(GinkgoT()), Action: "approve"})
	Expect(e).To(Succeed())
	polled, e := f.auth.Poll(ctx, pairing.ID, pairing.PollingSecret, pairing.Origin)
	Expect(e).To(Succeed())
	f.token = polled.Token
	call := signedAuthoring(f, func(c context.Context, token, key string, in localcontrol.AuthoringInvocation) (domain.Response, error) {
		_, e := f.a.WorkspaceAdmission(c, token, in.InvocationCheckout, in.Request.Precondition)
		return domain.Response{}, e
	})
	before := authoringBinding(f, old.WorkID)
	for _, action := range []string{"submit", "release", "open", "takeover", "materialize", "generate"} {
		request := importer.AuthoringRequest{Action: action, WorkID: old.WorkID, Precondition: &old.Precondition, SubmittedDigest: old.Precondition.Digest, CandidateID: candidate.ID, CandidateRevision: candidate.Revision}
		operation := key(GinkgoT())
		_, e = call(operation, request)
		var failure *localcontrol.BootstrapError
		Expect(errors.As(e, &failure)).To(BeTrue(), action)
		Expect(failure.Code).To(Equal("PRECONDITION_FAILED"), action)
		Expect(authoringBinding(f, old.WorkID)).To(Equal(before))
		_, e = f.auth.Operation(ctx, f.token, operation)
		Expect(e).To(MatchError(domain.ErrNotFound))
		_, e = os.Stat(old.AbsolutePath)
		Expect(os.IsNotExist(e)).To(BeTrue())
	}
	raw, e := call(key(GinkgoT()), importer.AuthoringRequest{Action: "reopen", WorkID: old.WorkID})
	Expect(e).To(Succeed())
	Expect(json.Unmarshal(raw, &f.view)).To(Succeed())
	Expect(f.view.WorkID).To(Equal(old.WorkID))
	Expect(f.view.Precondition.Runtime).NotTo(Equal(old.Precondition.Runtime))
	Expect(f.view.Precondition.Lease).NotTo(Equal(old.Precondition.Lease))
	file, e := oldRoot.OpenFile("rollback-edit.txt", os.O_CREATE|os.O_WRONLY, 0600)
	Expect(e).To(Succeed())
	_, e = file.WriteString("old handle only")
	Expect(e).To(Succeed())
	Expect(file.Close()).To(Succeed())
	_, e = os.Stat(filepath.Join(f.view.AbsolutePath, "rollback-edit.txt"))
	Expect(os.IsNotExist(e)).To(BeTrue())
	bytes, e := os.ReadFile(filepath.Join(f.view.AbsolutePath, "payload.html"))
	Expect(e).To(Succeed())
	Expect(string(bytes)).To(Equal("saved exact"))
	saved, e := f.core.Draft(ctx, f.token, candidate.ID)
	Expect(e).To(Succeed())
	Expect(saved).To(Equal(candidate))
})
