//go:build haeryong_provider_live || haeryong_provider_replay || manual_references

package sqlite

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/application/work"
	"haeryong.local/haeryong/internal/domain"
)

var ctx = context.Background()

func scratch(t GinkgoTInterface) string {
	GinkgoHelper()
	path, err := os.MkdirTemp("", "haeryong-sqlite-optin-*")
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { os.RemoveAll(path) })
	return path
}

func profile(t GinkgoTInterface) (service.Selection, *service.LockedProfile) {
	GinkgoHelper()
	selection := service.Selection{Profile: "test", DataDir: filepath.Join(scratch(t), "library ?# 경로")}
	_, err := service.Initialize(selection)
	Expect(err).NotTo(HaveOccurred())
	writer, err := service.OpenWriter(selection)
	Expect(err).NotTo(HaveOccurred())
	DeferCleanup(func() { writer.Close() })
	Expect(writer.PrepareStorageBootstrap(nil)).To(Succeed())
	return selection, writer
}

func openStore(t GinkgoTInterface, writer *service.LockedProfile, fault Fault) *Store {
	GinkgoHelper()
	s := New(fault)
	state, _, err := s.Prepare(ctx, writer.Profile)
	Expect(err).NotTo(HaveOccurred())
	Expect(state.Ready).To(BeTrue(), "storage not ready")
	DeferCleanup(func() { s.Close() })
	Expect(writer.MarkStorageReady(nil)).To(Succeed())
	return s
}

func id(t GinkgoTInterface) string {
	GinkgoHelper()
	s, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	return s
}

func authFixture(t GinkgoTInterface) (*Store, *appauth.Service, *service.LockedProfile, *atomic.Int64) {
	GinkgoHelper()
	_, w := profile(t)
	s := openStore(t, w, nil)
	core := appauth.New(s)
	clock := &atomic.Int64{}
	clock.Store(time.Now().UnixMilli())
	core.Now = func() time.Time { return time.UnixMilli(clock.Load()) }
	return s, core, w, clock
}

func pairOwner(t GinkgoTInterface, core *appauth.Service, label string) (domain.PairingCreated, domain.PairingPoll) {
	GinkgoHelper()
	p, e := core.CreatePairing(ctx, "http://127.0.0.1:9270", label, label)
	Expect(e).NotTo(HaveOccurred())
	op, _ := service.NewID()
	_, e = core.BootstrapDecide(ctx, domain.PairingDecision{ID: p.ID, Action: "approve", Code: p.Code, Origin: p.Origin, ETag: p.ETag, OperationID: op})
	Expect(e).NotTo(HaveOccurred())
	redeemed, e := core.Poll(ctx, p.ID, p.PollingSecret, p.Origin)
	Expect(e).NotTo(HaveOccurred())
	Expect(redeemed.Token).NotTo(BeEmpty())
	return p, redeemed
}

func providerFixture(prepare ...bool) (s *Store, a domain.ProviderAttempt) {
	t := GinkgoT()
	s, core, _, _ := authFixture(t)
	_, owner := pairOwner(t, core, "provider-ledger")
	var lib domain.Library
	var state domain.AuthState
	jobID, attemptID, readID, targetID := id(t), id(t), id(t), id(t)
	requestSHA := strings.Repeat("a", 64)
	inputHash := fmt.Sprintf("%x", sha256.Sum256([]byte("provider fixture source")))
	Expect(s.Write(ctx, func(tx app.WriteTx) error {
		var e error
		lib, e = tx.Library()
		if e != nil {
			return e
		}
		state, e = tx.AuthState()
		if e != nil {
			return e
		}
		if e = tx.PutDurableObject(domain.Object{Hash: inputHash, Size: int64(len("provider fixture source")), State: "ready"}); e != nil {
			return e
		}
		if e = tx.PutTargetSet(domain.TargetSet{ID: targetID, ProjectID: lib.UnfiledProjectID, RequestedSelection: []byte(`{"kind":"pinned"}`), TargetsJSON: []byte(`[]`), CapturedAt: "fixture"}); e != nil {
			return e
		}
		if e = tx.PutCapturedRead(domain.CapturedRead{ID: readID, TargetSetID: targetID, Basis: "project_source", SourceJSON: []byte(`{}`), LocationJSON: []byte(`{}`), BytesSHA: inputHash, ConfigRevision: 1, PermissionsRevision: 1, CreatedAt: "fixture"}); e != nil {
			return e
		}
		scope := domain.ProviderScope{PrincipalID: owner.Session.PrincipalID, AuthEpoch: state.AuthEpoch, Target: jsonBytes(map[string]string{"project_id": lib.UnfiledProjectID}), TargetSetID: targetID, RequestSHA: requestSHA, ReadIDs: []string{readID}}
		if e = tx.CreateJob(domain.Job{ID: jobID, Kind: "question", Scope: jsonBytes(scope), Permissions: map[string]int64{lib.UnfiledProjectID: 1}}); e != nil {
			return e
		}
		if len(prepare) > 0 && !prepare[0] {
			a.JobID = jobID
			return nil
		}
		j, e := tx.ClaimJob(jobID)
		if e != nil {
			return e
		}
		a = domain.ProviderAttempt{ID: attemptID, JobID: jobID, Generation: j.AttemptGeneration, State: "prepared", Runtime: lib.RuntimeGeneration, TargetSetID: targetID, RequestSHA: requestSHA}
		return tx.PrepareProviderAttempt(a, []domain.ProviderInput{{AttemptID: a.ID, ReadID: readID, Hash: inputHash}})
	})).To(Succeed())
	return
}

type providerFake struct {
	localClosed          bool
	preparationError     error
	preparationReason    string
	before               func()
	calls                int
	failure              bool
	reconciled           string
	lookups              int
	afterProgress        func() error
	requestID, sessionID string
	outputAllowed        bool
	reconciledBody       io.ReadCloser
	completionObserved   bool
	withoutCompletion    bool
	noInputObservation   bool
	inputObservedAt      *string
	cancels              atomic.Int64
	cancelled            chan struct{}
}

func (d *providerFake) Execute(ctx context.Context, a domain.ProviderAttempt, inputs []domain.ProviderInput, send func() error, observe func(work.ProviderProgress) error) (work.ProviderOutcome, error) {
	if d.before != nil {
		d.before()
	}
	if d.preparationError != nil {
		return work.ProviderOutcome{LocalClosed: d.localClosed, Reason: d.preparationReason}, d.preparationError
	}
	if e := send(); e != nil {
		return work.ProviderOutcome{LocalClosed: d.localClosed}, e
	}
	d.calls++
	for i := range inputs {
		inputs[i].ObservedOrigin = "daemon_supplied"
		inputs[i].ObservedAt = d.inputObservedAt
	}
	requestID, sessionID := d.requestID, d.sessionID
	if requestID == "" {
		requestID = "observed-request"
	}
	if sessionID == "" {
		sessionID = "observed-session"
	}
	observed := inputs
	if d.noInputObservation {
		observed = nil
	}
	if e := observe(work.ProviderProgress{RequestID: requestID, SessionID: sessionID, Observed: observed}); e != nil {
		return work.ProviderOutcome{LocalClosed: d.localClosed}, e
	}
	if d.afterProgress != nil {
		if e := d.afterProgress(); e != nil {
			return work.ProviderOutcome{LocalClosed: d.localClosed}, e
		}
	}
	if d.failure {
		return work.ProviderOutcome{LocalClosed: d.localClosed, State: "outcome_unknown", RequestID: requestID, SessionID: sessionID, Observed: inputs, Reason: "transport_unknown"}, nil
	}
	return work.ProviderOutcome{LocalClosed: d.localClosed, State: "result_saved", CompletionObserved: !d.withoutCompletion, RequestID: requestID, SessionID: sessionID, Observed: inputs, Body: io.NopCloser(strings.NewReader("complete fake provider output"))}, nil
}

func (d *providerFake) Cancel(context.Context, domain.ProviderAttempt) error {
	if d.cancels.Add(1) == 1 && d.cancelled != nil {
		close(d.cancelled)
	}
	return nil
}

func (d *providerFake) Reconcile(_ context.Context, _ domain.ProviderAttempt, outputAllowed bool) (work.ProviderOutcome, error) {
	d.outputAllowed = outputAllowed
	d.lookups++
	if d.reconciled != "" {
		return work.ProviderOutcome{LocalClosed: d.localClosed, State: d.reconciled, CompletionObserved: d.completionObserved, Reason: "cancel_confirmed", Body: d.reconciledBody}, nil
	}
	return work.ProviderOutcome{LocalClosed: d.localClosed, State: "outcome_unknown", Reason: "transport_unknown"}, nil
}

type providerFixtureBytes struct{ s *Store }

func (b providerFixtureBytes) Put(ctx context.Context, r io.Reader, commit func(app.WriteTx, domain.Object) error) (domain.Object, error) {
	data, e := io.ReadAll(r)
	if e != nil {
		return domain.Object{}, e
	}
	hash := sha256.Sum256(data)
	o := domain.Object{Hash: fmt.Sprintf("%x", hash), Size: int64(len(data)), State: "ready"}
	e = b.s.Write(ctx, func(tx app.WriteTx) error {
		if e := tx.PutDurableObject(o); e != nil {
			return e
		}
		return commit(tx, o)
	})
	return o, e
}
