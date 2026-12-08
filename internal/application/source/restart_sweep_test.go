package source_test

import (
	"context"
	"encoding/json"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appsource "haeryong.local/haeryong/internal/application/source"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

// S1: typed stage-3 settlements by failure class.
var _ = Describe("typed stage-3 settlements", Label("unit"), func() {
	t := GinkgoT()

	It("stores and replays a 401 when the session is revoked mid-check", func() {
		f := newVerificationFixture(t)
		f.reader.blobs[gitRevision+"\x00f.txt"] = "data\n"
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"f.txt"}`, "", nil)
		f.configure(gitMapping("/mem/repo"))
		key := "a1200000-0000-4000-8000-000000000001"
		session, se := f.auth.Authenticate(context.Background(), f.token)
		Expect(se).NotTo(HaveOccurred())
		f.reader.hook = func() {
			f.reader.hook = nil
			// Revoke the owner session between the read and the commit.
			_, re := f.auth.Revoke(context.Background(), f.token, session.ID)
			Expect(re).NotTo(HaveOccurred())
		}
		response, e := f.core.Verify(context.Background(), f.token, f.version, "ev", key, []byte(`{}`))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(401))
		var body map[string]any
		Expect(json.Unmarshal(response.Body, &body)).NotTo(HaveOccurred())
		Expect(body["error"].(map[string]any)["code"]).To(Equal("SESSION_REVOKED"))
		var rows int
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			history, e := tx.Verifications(f.version, "ev", "", "", 10)
			rows = len(history)
			return e
		})).To(Succeed())
		Expect(rows).To(Equal(0), "no verification row for a revoked session")
	})

	It("stores a 404 when the version leaves the scope mid-check", func() {
		f := newVerificationFixture(t)
		f.reader.blobs[gitRevision+"\x00f.txt"] = "data\n"
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"f.txt"}`, "", nil)
		f.configure(gitMapping("/mem/repo"))
		key := "a1200000-0000-4000-8000-000000000002"
		f.reader.hook = func() {
			f.reader.hook = nil
			Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
				return tx.TestTrashDocument(f.document)
			})).To(Succeed())
		}
		response, e := f.core.Verify(context.Background(), f.token, f.version, "ev", key, []byte(`{}`))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(404))
		var body map[string]any
		Expect(json.Unmarshal(response.Body, &body)).NotTo(HaveOccurred())
		Expect(body["error"].(map[string]any)["code"]).To(Equal("NOT_FOUND"))
	})

	It("never turns a storage failure into a permanent authority failure", func() {
		f := newVerificationFixture(t)
		f.reader.blobs[gitRevision+"\x00f.txt"] = "data\n"
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"f.txt"}`, "", nil)
		f.configure(gitMapping("/mem/repo"))
		key := "a1200000-0000-4000-8000-000000000003"
		// The commit transaction fails with an ordinary storage error.
		failing := &armedStore{Store: f.store}
		f.core = appsource.New(failing, f.auth, f.store, f.reader)
		f.reader.hook = func() {
			f.reader.hook = nil
			failing.arm()
		}
		response, e := f.core.Verify(context.Background(), f.token, f.version, "ev", key, []byte(`{}`))
		Expect(e).NotTo(HaveOccurred())
		Expect(response.Status).To(Equal(503))
		Expect(errorCode(t, response)).To(Equal("SERVICE_RECOVERING"))
		Expect(string(response.Body)).To(ContainSubstring("stage_failure"))
		receipt, e := f.auth.Operation(context.Background(), f.token, key)
		Expect(e).NotTo(HaveOccurred())
		Expect(receipt.State).To(Equal("failed"))
		Expect(receipt.Response.Status).To(Equal(503), "never a permanent 403/404")
	})
})

// S12: snapshot evidence with a range past EOF.
var _ = Describe("snapshot range bounds", Label("unit"), func() {
	t := GinkgoT()
	It("records line_range_out_of_bounds for snapshot evidence past EOF", func() {
		asset := "one\n"
		f := newVerificationFixture(t)
		f.buildVersion(`{"id":"src","kind":"snapshot","retention_mode":"reference_only","snapshot_sha256":"`+vsha([]byte(asset))+`","asset_path":"snap.bin"}`, `{"id":"ev","source_id":"src","capture_status":"verified","path":"snap.bin","line_start":2,"line_end":2}`, "snap.bin", []byte(asset))
		response, e := f.verify("a1300000-0000-4000-8000-000000000001", "")
		Expect(e).NotTo(HaveOccurred())
		Expect(outcome(t, response)["reason"]).To(Equal("line_range_out_of_bounds"))
	})
})

// S22: another principal's upload is hidden with 404.
var _ = Describe("expectation upload ownership", Label("unit"), func() {
	t := GinkgoT()
	It("hides a foreign workflow upload before any other check", func() {
		f := newVerificationFixture(t)
		blob := "package main\n\nfunc main() {}\n"
		f.reader.blobs[gitRevision+"\x00pkg/main.go"] = blob
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"pkg/main.go","line_start":3,"line_end":3}`, "", nil)
		f.configure(gitMapping("/mem/repo"))
		// Seed a foreign sealed body upload bound to this key, and call as a
		// scoped principal (the owner keeps the adoption exception).
		foreign := "a1400000-0000-4000-8000-000000000009"
		key := "a1400000-0000-4000-8000-000000000001"
		Expect(f.store.Write(context.Background(), func(tx app.WriteTx) error {
			return tx.CreateUpload(domain.Upload{ID: foreign, PrincipalID: "foreign-principal", Purpose: "body", InputMode: "object", SelectionName: "expectation", Target: []byte(`{"operation_id":"` + key + `","action":"evidence_verification","version_id":"` + f.version + `","evidence_id":"ev"}`), Checkpoint: domain.Checkpoint{Generation: 1, InventorySHA256: app.EmptyInventorySHA256, AcceptedBytes: "0"}, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z"})
		})).To(Succeed())
		scoped := seedScopedSourceReader(t, f)
		_, e := f.core.Verify(context.Background(), scoped, f.version, "ev", key, []byte(`{"expected_excerpt_ref":{"upload_id":"`+foreign+`"}}`))
		Expect(e).To(MatchError(domain.ErrNotFound))
	})
})

// S24: invalid UTF-8 inline excerpts are rejected.
var _ = Describe("inline excerpt encoding", Label("unit"), func() {
	It("rejects invalid UTF-8 inline excerpts with an invalid request", func() {
		t := GinkgoT()
		f := newVerificationFixture(t)
		f.buildVersion(gitMeta(gitRevision), `{"id":"ev","source_id":"src","capture_status":"reference_only","path":"f.txt"}`, "", nil)
		_, e := f.core.Verify(context.Background(), f.token, f.version, "ev", "a1500000-0000-4000-8000-000000000001", []byte(`{"expected_excerpt":"`+"\xc3\x28"+`"}`))
		Expect(e).To(HaveOccurred())
	})
})

// seedScopedSourceReader issues a scoped credential with version.read and
// source.read for this fixture's version/project.
func seedScopedSourceReader(t GinkgoTInterface, f *vFixture) string {
	t.Helper()
	secret, e := sec.Secret()
	ExpectWithOffset(1, e).NotTo(HaveOccurred())
	principal := "a1400000-0000-4000-8000-0000000000ff"
	scope := domain.CredentialScope{Kind: "workflow", Actions: []string{"version.read", "source.read"}, ProjectIDs: []string{f.project}, VersionIDs: []string{f.version}}
	ExpectWithOffset(1, f.store.Write(context.Background(), func(tx app.WriteTx) error {
		state, e := tx.AuthState()
		if e != nil {
			return e
		}
		if e := tx.PutWorkflowPrincipal(domain.WorkflowPrincipal{ID: principal, BindingID: principal, Active: true, Scope: scope, Revision: 1}); e != nil {
			return e
		}
		// This fixture performs fresh capture, so retain both issuer-selected
		// output authority and its current remembered project restriction.
		if e := tx.PutWorkflowSelection(domain.WorkflowSelection{BindingID: principal, PrincipalID: principal, ProjectID: f.project, ProviderID: "codex", SourceSelection: []byte(`{}`)}, 0); e != nil {
			return e
		}
		p, e := tx.Scope(f.project)
		if e != nil {
			return e
		}
		return tx.PutScopedCredential(domain.ScopedCredential{ID: principal, PrincipalID: principal, TokenHash: sec.Verifier("workflow", secret), AuthEpoch: state.AuthEpoch, Scope: scope, MutationProjectID: f.project, Permissions: map[string]int64{f.project: p.Project.PermissionsRevision}, ConfigRevision: p.ConfigRevision, CreatedAt: time.Now().UTC().Truncate(time.Millisecond), Revision: 1})
	})).To(Succeed())
	return secret
}
