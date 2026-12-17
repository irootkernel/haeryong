package auth

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

type cockpitTx struct {
	app.WriteTx
	receipt domain.Receipt
	state   domain.AuthState
	audit   domain.CockpitRequestAudit
}

func (t *cockpitTx) AuthState() (domain.AuthState, error) { return t.state, nil }
func (t *cockpitTx) Receipt(key domain.OperationKey) (domain.Receipt, error) {
	if key != t.receipt.Key {
		return domain.Receipt{}, domain.ErrNotFound
	}
	return t.receipt, nil
}
func (t *cockpitTx) PutCockpitRequestAudit(a domain.CockpitRequestAudit) error {
	t.audit = a
	return nil
}

type cockpitStore struct {
	app.Store
	tx app.WriteTx
}

func (s cockpitStore) Write(_ context.Context, write func(app.WriteTx) error) error {
	return write(s.tx)
}

var _ = It("T-014-02-04 denies accepted and reconciling receipts before considering the stored response", Label("unit"), func() {
	tx := &cockpitTx{state: domain.AuthState{OwnerID: "owner", LibraryID: "library", AuthEpoch: "epoch"}}
	core := New(cockpitStore{tx: tx})
	core.CockpitInstance = "instance"
	core.CockpitAllows = func(method, path string) bool { return method == "POST" && path == "/api/v1/contexts" }
	ctx, err := core.AdmitCockpit(context.Background(), domain.CockpitRequestAudit{RequestID: "server-id"})
	Expect(err).NotTo(HaveOccurred())
	Expect(tx.audit.PrincipalID).To(Equal("owner"))
	key := domain.OperationKey{PrincipalID: "owner", OperationID: "operation"}
	for _, state := range []string{"accepted", "reconciling"} {
		tx.receipt = domain.Receipt{Key: key, State: state, Original: domain.Request{Key: key, Method: "POST", Target: "/local/v1/copy-requests?value=kept"}}
		_, err := core.Operation(ctx, "", key.OperationID)
		Expect(err).To(MatchError(domain.ErrDenied))
		Expect(core.Authority("").AuthorizeWrite(ctx, tx, tx.receipt.Original)).To(MatchError(domain.ErrDenied))
		_, err = core.Authority("").Filter(ctx, tx.receipt.Original, domain.Response{})
		Expect(err).To(MatchError(domain.ErrDenied))
	}
	request := domain.Request{Method: "POST", Target: "/api/v1/contexts?version_id=still-present"}
	Expect(core.cockpitCeiling(ctx, request)).To(Succeed())
	Expect(request.Target).To(HaveSuffix("?version_id=still-present"))
})

var _ = It("T-014-02-07 binds delivery and context authority to the owner, library, auth epoch and daemon instance", Label("unit"), func() {
	tx := &cockpitTx{state: domain.AuthState{OwnerID: "owner", LibraryID: "library", AuthEpoch: "epoch"}}
	core := New(cockpitStore{tx: tx})
	core.CockpitInstance = "instance"
	core.CockpitAllows = func(string, string) bool { return true }
	ctx, err := core.AdmitCockpit(context.Background(), domain.CockpitRequestAudit{})
	Expect(err).NotTo(HaveOccurred())
	writer, err := core.Authenticate(ctx, "")
	Expect(err).NotTo(HaveOccurred())
	Expect(writer.ID).To(Equal("instance"))
	Expect(writer.Scope.Kind).To(Equal("owner"))
	Expect(writer.TokenHash).To(BeEmpty())
	kind, id := DeliveryAuthority(writer)
	_, err = core.deliveryScopeCurrent(tx, kind, id, writer.PrincipalID)
	Expect(err).NotTo(HaveOccurred())
	for _, state := range []domain.AuthState{
		{OwnerID: "owner", LibraryID: "library", AuthEpoch: "restored-epoch"},
		{OwnerID: "owner", LibraryID: "other-library", AuthEpoch: "epoch"},
		{OwnerID: "other-owner", LibraryID: "library", AuthEpoch: "epoch"},
	} {
		original := tx.state
		tx.state = state
		_, err := core.Authenticate(ctx, "")
		Expect(err).To(MatchError(sec.ErrRevoked))
		_, err = core.deliveryScopeCurrent(tx, kind, id, writer.PrincipalID)
		Expect(err).To(MatchError(sec.ErrRevoked))
		tx.state = original
	}
	core.CockpitInstance = "restarted"
	_, err = core.deliveryScopeCurrent(tx, kind, id, writer.PrincipalID)
	Expect(err).To(MatchError(sec.ErrRevoked))
})

var _ = It("F-02 enforces CockpitAllowsRemote on GET /api/v1/operations/{id} receipts under remote cockpit context", Label("unit"), func() {
	tx := &cockpitTx{state: domain.AuthState{OwnerID: "owner", LibraryID: "library", AuthEpoch: "epoch"}}
	core := New(cockpitStore{tx: tx})
	core.CockpitInstance = "instance"
	core.CockpitAllows = func(string, string) bool { return true }
	core.CockpitAllowsRemote = func(method, path string) bool {
		return method == "POST" && path == "/api/v1/drafts/draft-1/reject"
	}
	localCtx, err := core.AdmitCockpit(context.Background(), domain.CockpitRequestAudit{RequestID: "req-1"})
	Expect(err).NotTo(HaveOccurred())
	remoteCtx := WithCockpitRemote(localCtx)
	Expect(IsCockpitRemote(localCtx)).To(BeFalse())
	Expect(IsCockpitRemote(remoteCtx)).To(BeTrue())

	key := domain.OperationKey{PrincipalID: "owner", OperationID: "op-patch"}
	resp := domain.Response{Status: 200, Body: []byte(`{"draft_id":"draft-1"}`)}
	tx.receipt = domain.Receipt{
		Key:      key,
		State:    "completed",
		Original: domain.Request{Key: key, Method: "PATCH", Target: "/api/v1/drafts/draft-1"},
		Response: &resp,
	}
	// Remote cockpit cannot read receipt of a local-only PATCH /api/v1/drafts/{id}.
	_, err = core.Operation(remoteCtx, "", key.OperationID)
	Expect(err).To(MatchError(domain.ErrDenied))
	// Local cockpit reads the same receipt.
	got, err := core.Operation(localCtx, "", key.OperationID)
	Expect(err).NotTo(HaveOccurred())
	Expect(got.Key).To(Equal(key))

	// Remote cockpit can read receipt of a remote-eligible POST /api/v1/drafts/{id}/reject.
	keyRemote := domain.OperationKey{PrincipalID: "owner", OperationID: "op-post-reject"}
	tx.receipt = domain.Receipt{
		Key:      keyRemote,
		State:    "completed",
		Original: domain.Request{Key: keyRemote, Method: "POST", Target: "/api/v1/drafts/draft-1/reject"},
		Response: &resp,
	}
	got, err = core.Operation(remoteCtx, "", keyRemote.OperationID)
	Expect(err).NotTo(HaveOccurred())
	Expect(got.Key).To(Equal(keyRemote))
})
