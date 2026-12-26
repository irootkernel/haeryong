package auth_test

import (
	"context"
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

var _ = It("T-015-01-03 C-05a owner issuance enforces code/origin binding, approve-reject CAS race, single-use exchange, and no issuance on reject or expiry", Label("unit"), func() {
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

	// 1. Code + origin binding on approval and origin + secret binding on Poll.
	origin := "http://127.0.0.1:9270"
	p1, err := svc.CreatePairing(ctx, origin, "c05a-binding", "fixture-1")
	Expect(err).NotTo(HaveOccurred())
	_, err = svc.BootstrapDecide(ctx, domain.PairingDecision{
		ID: p1.ID, Action: "approve", Code: "000000", Origin: origin, ETag: p1.ETag, OperationID: id(),
	})
	Expect(err).To(HaveOccurred())
	_, err = svc.BootstrapDecide(ctx, domain.PairingDecision{
		ID: p1.ID, Action: "approve", Code: p1.Code, Origin: "http://127.0.0.1:9999", ETag: p1.ETag, OperationID: id(),
	})
	Expect(err).To(HaveOccurred())
	_, err = svc.BootstrapDecide(ctx, domain.PairingDecision{
		ID: p1.ID, Action: "approve", Code: p1.Code, Origin: origin, ETag: p1.ETag, OperationID: id(),
	})
	Expect(err).NotTo(HaveOccurred())
	// Wrong origin on Poll is refused without consuming the pairing.
	wrongOriginPoll, err := svc.Poll(ctx, p1.ID, p1.PollingSecret, "http://127.0.0.1:9999")
	Expect(errors.Is(err, sec.ErrRequired)).To(BeTrue())
	Expect(wrongOriginPoll.Token).To(BeEmpty())
	// Wrong polling_secret on Poll is refused without consuming the pairing or issuing a bearer.
	wrongSecret, err := sec.Secret()
	Expect(err).NotTo(HaveOccurred())
	wrongSecretPoll, err := svc.Poll(ctx, p1.ID, wrongSecret, origin)
	Expect(errors.Is(err, sec.ErrRequired)).To(BeTrue())
	Expect(wrongSecretPoll.Token).To(BeEmpty())

	// 2. One-time exchange under concurrent Poll: exactly one bearer issued, one ErrTransition.
	startPoll := make(chan struct{})
	type pollRes struct {
		out domain.PairingPoll
		err error
	}
	pollCh := make(chan pollRes, 2)
	for range 2 {
		go func() {
			defer GinkgoRecover()
			<-startPoll
			out, err := svc.Poll(ctx, p1.ID, p1.PollingSecret, origin)
			pollCh <- pollRes{out: out, err: err}
		}()
	}
	close(startPoll)
	r1, r2 := <-pollCh, <-pollCh
	issued, transitions := 0, 0
	for _, r := range []pollRes{r1, r2} {
		if r.err == nil {
			Expect(r.out.Token).NotTo(BeEmpty())
			issued++
		} else {
			Expect(errors.Is(r.err, domain.ErrTransition)).To(BeTrue(), "unexpected concurrent poll error: %v", r.err)
			transitions++
		}
	}
	Expect(issued).To(Equal(1))
	Expect(transitions).To(Equal(1))

	// 3. Approve vs Reject CAS race yields exactly one winner and one ErrPrecondition.
	p2, err := svc.CreatePairing(ctx, origin, "c05a-race", "fixture-2")
	Expect(err).NotTo(HaveOccurred())
	startRace := make(chan struct{})
	raceErrs := make(chan error, 2)
	for _, action := range []string{"approve", "reject"} {
		go func(act string) {
			defer GinkgoRecover()
			<-startRace
			_, err := svc.BootstrapDecide(ctx, domain.PairingDecision{
				ID: p2.ID, Action: act, Code: p2.Code, Origin: origin, ETag: p2.ETag, OperationID: id(),
			})
			raceErrs <- err
		}(action)
	}
	close(startRace)
	e1, e2 := <-raceErrs, <-raceErrs
	winners, conflicts := 0, 0
	for _, e := range []error{e1, e2} {
		if e == nil {
			winners++
		} else {
			Expect(errors.Is(e, domain.ErrPrecondition)).To(BeTrue(), "unexpected race error: %v", e)
			conflicts++
		}
	}
	Expect(winners).To(Equal(1))
	Expect(conflicts).To(Equal(1))

	// 4. Rejected pairing never issues a bearer token.
	p3, err := svc.CreatePairing(ctx, origin, "c05a-rejected", "fixture-3")
	Expect(err).NotTo(HaveOccurred())
	_, err = svc.BootstrapDecide(ctx, domain.PairingDecision{
		ID: p3.ID, Action: "reject", Code: p3.Code, Origin: origin, ETag: p3.ETag, OperationID: id(),
	})
	Expect(err).NotTo(HaveOccurred())
	rejPoll, err := svc.Poll(ctx, p3.ID, p3.PollingSecret, origin)
	Expect(err).NotTo(HaveOccurred())
	Expect(rejPoll.State).To(Equal("rejected"))
	Expect(rejPoll.Token).To(BeEmpty())

	// 5. Expired pairing never issues a bearer token even if previously approved.
	p4, err := svc.CreatePairing(ctx, origin, "c05a-expired", "fixture-4")
	Expect(err).NotTo(HaveOccurred())
	_, err = svc.BootstrapDecide(ctx, domain.PairingDecision{
		ID: p4.ID, Action: "approve", Code: p4.Code, Origin: origin, ETag: p4.ETag, OperationID: id(),
	})
	Expect(err).NotTo(HaveOccurred())
	mu.Lock()
	now = now.Add(15 * time.Minute)
	mu.Unlock()
	expPoll, err := svc.Poll(ctx, p4.ID, p4.PollingSecret, origin)
	Expect(err).NotTo(HaveOccurred())
	Expect(expPoll.State).To(Equal("expired"))
	Expect(expPoll.Token).To(BeEmpty())
})
