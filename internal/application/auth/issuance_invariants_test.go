package auth_test

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

var _ = It("T-015-02 C-05a headless local-control owner issuance enforces origin/label binding, concurrent CAS single-use issuance, secret-free receipt replay, and conflict rejection", Label("unit"), func() {
	ctx := context.Background()
	store := storagetest.New()
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	svc := appauth.New(store)
	svc.Now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	id := func() string {
		value, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		return value
	}

	origin := "http://127.0.0.1:9270"

	// 1. Origin, label, and operation_id binding refuse invalid inputs without issuing sessions.
	_, err := svc.IssueLocalOwnerSession(ctx, domain.LocalOwnerSessionRequest{
		DeviceLabel: "c05a-bad-origin", Origin: "https://remote.example:9270", OperationID: id(),
	})
	Expect(errors.Is(err, sec.ErrInvalid)).To(BeTrue())
	_, err = svc.IssueLocalOwnerSession(ctx, domain.LocalOwnerSessionRequest{
		DeviceLabel: "   ", Origin: origin, OperationID: id(),
	})
	Expect(errors.Is(err, sec.ErrInvalid)).To(BeTrue())
	_, err = svc.IssueLocalOwnerSession(ctx, domain.LocalOwnerSessionRequest{
		DeviceLabel: "c05a-no-key", Origin: origin, OperationID: "",
	})
	Expect(errors.Is(err, sec.ErrMissing)).To(BeTrue())
	Expect(store.Auth.Sessions).To(BeEmpty())

	// 2. Concurrent same-key issuance CAS race: exactly one 201 with one-time raw token,
	// one 200 secret-free replay, and only ONE session persisted.
	raceKey := id()
	startRace := make(chan struct{})
	type issueRes struct {
		resp domain.Response
		err  error
	}
	resCh := make(chan issueRes, 2)
	for range 2 {
		go func() {
			defer GinkgoRecover()
			<-startRace
			r, e := svc.IssueLocalOwnerSession(ctx, domain.LocalOwnerSessionRequest{
				DeviceLabel: "c05a-race", Origin: origin, OperationID: raceKey,
			})
			resCh <- issueRes{resp: r, err: e}
		}()
	}
	close(startRace)
	r1, r2 := <-resCh, <-resCh
	createdCount, replayedCount := 0, 0
	var issuedToken, issuedSessionID string
	for _, r := range []issueRes{r1, r2} {
		Expect(r.err).NotTo(HaveOccurred())
		var decoded domain.LocalOwnerSessionResult
		Expect(json.Unmarshal(r.resp.Body, &decoded)).To(Succeed())
		if r.resp.Status == 201 {
			Expect(decoded.Token).NotTo(BeEmpty())
			issuedToken = decoded.Token
			issuedSessionID = decoded.Session.ID
			createdCount++
		} else {
			Expect(r.resp.Status).To(Equal(200))
			Expect(decoded.Token).To(BeEmpty(), "replayed issuance must never re-emit raw bearer token")
			replayedCount++
		}
	}
	Expect(createdCount).To(Equal(1))
	Expect(replayedCount).To(Equal(1))
	Expect(store.Auth.Sessions).To(HaveLen(1))
	Expect(store.Auth.Sessions[issuedSessionID].SessionKind).To(Equal("cli_local"))

	// 3. Receipt lookup / subsequent same-key replay never exposes raw token.
	replayResp, err := svc.IssueLocalOwnerSession(ctx, domain.LocalOwnerSessionRequest{
		DeviceLabel: "c05a-race", Origin: origin, OperationID: raceKey,
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(replayResp.Status).To(Equal(200))
	Expect(string(replayResp.Body)).NotTo(ContainSubstring(issuedToken))

	// 4. Mutated body on same operation key conflicts with ErrConflict (409) without creating a session.
	_, err = svc.IssueLocalOwnerSession(ctx, domain.LocalOwnerSessionRequest{
		DeviceLabel: "c05a-mutated", Origin: origin, OperationID: raceKey,
	})
	Expect(errors.Is(err, domain.ErrConflict)).To(BeTrue())
	Expect(store.Auth.Sessions).To(HaveLen(1))

	// 5. Issued token authenticates cleanly and stops authenticating immediately upon revocation;
	// recovery issuance works even when zero active sessions remain.
	sess, err := svc.Authenticate(ctx, issuedToken)
	Expect(err).NotTo(HaveOccurred())
	Expect(sess.ID).To(Equal(issuedSessionID))
	_, err = svc.Revoke(ctx, issuedToken, issuedSessionID)
	Expect(err).NotTo(HaveOccurred())
	_, err = svc.Authenticate(ctx, issuedToken)
	Expect(errors.Is(err, sec.ErrRevoked)).To(BeTrue())

	recoveryResp, err := svc.IssueLocalOwnerSession(ctx, domain.LocalOwnerSessionRequest{
		DeviceLabel: "c05a-recovery", Origin: origin, OperationID: id(),
	})
	Expect(err).NotTo(HaveOccurred())
	Expect(recoveryResp.Status).To(Equal(201))
	var recovered domain.LocalOwnerSessionResult
	Expect(json.Unmarshal(recoveryResp.Body, &recovered)).To(Succeed())
	Expect(recovered.Token).NotTo(BeEmpty())
	_, err = svc.Authenticate(ctx, recovered.Token)
	Expect(err).NotTo(HaveOccurred())
})
