package localcontrol

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/recovery"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	sec "haeryong.local/haeryong/internal/security/session"
)

var _ = It("TestProductResponseSurvivesControlDeadlineAndStillHonorsCancellation", Label("integration"), func() {
	entered, release := make(chan struct{}), make(chan struct{})
	cancelEntered, cancelled := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	var writeDeadlineCleared atomic.Bool

	ln := newLoopbackPipeListener(0)
	ln.onWriteDeadline = func(t time.Time) {
		if t.IsZero() {
			writeDeadlineCleared.Store(true)
		}
	}
	endpoint := &HTTP{
		Listen: func(string, string) (net.Listener, error) { return ln, nil },
		Product: func(string) (http.Handler, error) {
			return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/api/v1/cancel" {
					close(cancelEntered)
					<-r.Context().Done()
					close(cancelled)
					return
				}
				close(entered)
				select {
				case <-release:
					io.WriteString(w, "verified result")
				case <-r.Context().Done():
				}
			}), nil
		},
	}
	profile := service.Profile{LibraryID: "library", ProfileID: "profile", ControlKey: strings.Repeat("ab", 32)}
	id, err := endpoint.Start(context.Background(), profile, service.Identity{
		LibraryID: profile.LibraryID, ProfileID: profile.ProfileID, InstanceID: "instance", API: service.APIVersion,
		Storage: service.StorageState{State: "ready", Ready: true},
	}, 0, nil)
	Expect(err).To(Succeed())
	DeferCleanup(func() {
		releaseOnce.Do(func() { close(release) })
		Expect(endpoint.Close(context.Background())).To(Succeed())
	})
	client := ln.HTTPClient()
	DeferCleanup(client.CloseIdleConnections)
	type result struct {
		body string
		err  error
	}
	completed := make(chan result, 1)
	go func() {
		response, err := client.Get(id.Endpoint + "/api/v1/slow")
		out := result{err: err}
		if err == nil {
			body, readErr := io.ReadAll(response.Body)
			out.body, out.err = string(body), errors.Join(readErr, response.Body.Close())
		}
		completed <- out
	}()
	Eventually(entered, 2*time.Second).Should(BeClosed())
	Expect(writeDeadlineCleared.Load()).To(BeTrue(), "product route must clear the five-second control write deadline")
	_, err = Verify(WithDialContext(context.Background(), ln.DialContext), profile, id)
	Expect(err).To(Succeed())
	releaseOnce.Do(func() { close(release) })
	var out result
	Eventually(completed, 5*time.Second).Should(Receive(&out))
	Expect(out.err).To(Succeed())
	Expect(out.body).To(Equal("verified result"))

	ctx, cancel := context.WithCancel(context.Background())
	DeferCleanup(cancel)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, id.Endpoint+"/api/v1/cancel", nil)
	Expect(err).To(Succeed())
	requestDone := make(chan error, 1)
	go func() {
		response, err := client.Do(request)
		if response != nil {
			response.Body.Close()
		}
		requestDone <- err
	}()
	Eventually(cancelEntered, 2*time.Second).Should(BeClosed())
	cancel()
	Eventually(cancelled, 2*time.Second).Should(BeClosed())
	Eventually(requestDone, 2*time.Second).Should(Receive(&err))
	Expect(errors.Is(err, context.Canceled)).To(BeTrue())
})

type copyDeadlineTx struct {
	app.WriteTx
	state   domain.AuthState
	session domain.Session
	set     domain.CopySet
}

func (t *copyDeadlineTx) AuthState() (domain.AuthState, error) { return t.state, nil }
func (t *copyDeadlineTx) SessionByHash(string) (domain.Session, error) {
	return t.session, nil
}
func (t *copyDeadlineTx) PutSession(s domain.Session) error {
	t.session = s
	return nil
}
func (t *copyDeadlineTx) SessionByID(string) (domain.Session, error) {
	return t.session, nil
}
func (t *copyDeadlineTx) CopySet(string) (domain.CopySet, error) { return t.set, nil }
func (t *copyDeadlineTx) CopyVersions(string, string, int) ([]domain.CopyVersion, error) {
	return nil, nil
}

type copyDeadlineStore struct {
	app.Store
	tx          *copyDeadlineTx
	runtimeID   string
	healthCalls atomic.Int32
	onHealth    func(context.Context, int32) error
}

func (s *copyDeadlineStore) Write(_ context.Context, fn func(app.WriteTx) error) error {
	return fn(s.tx)
}

func (s *copyDeadlineStore) Health(ctx context.Context) (domain.Health, error) {
	call := s.healthCalls.Add(1)
	if s.onHealth != nil {
		if err := s.onHealth(ctx, call); err != nil {
			return domain.Health{}, err
		}
	}
	return domain.Health{Library: domain.Library{RuntimeGeneration: s.runtimeID}}, nil
}

var _ = It("TestCopyRequestSurvivesControlDeadlineAndStillHonorsCancellation", Label("integration"), func() {
	token, err := sec.Secret()
	Expect(err).To(Succeed())
	now := time.Now().UTC()
	state := domain.AuthState{OwnerID: "owner-1", LibraryID: "library-1", AuthEpoch: "epoch-1"}
	session := domain.Session{
		ID:          "session-1",
		PrincipalID: state.OwnerID,
		LibraryID:   state.LibraryID,
		AuthEpoch:   state.AuthEpoch,
		TokenHash:   sec.Verifier("session", token),
		CreatedAt:   now,
		LastSeenAt:  now,
		Scope:       domain.CredentialScope{Kind: "owner"},
	}
	runtimeID := "11111111-1111-4111-8111-111111111111"
	planID := "22222222-2222-4222-8222-222222222222"
	entered, release := make(chan struct{}), make(chan struct{})
	cancelEntered, cancelled := make(chan struct{}), make(chan struct{})
	var releaseOnce sync.Once
	var writeDeadlineCleared atomic.Bool

	store := &copyDeadlineStore{
		tx: &copyDeadlineTx{
			state:   state,
			session: session,
			set:     domain.CopySet{ID: planID, OwnerID: state.OwnerID, Stage: "planned", PlanDigest: "sha256:00"},
		},
		runtimeID: runtimeID,
		onHealth: func(ctx context.Context, call int32) error {
			if call == 1 {
				close(entered)
				select {
				case <-release:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			close(cancelEntered)
			<-ctx.Done()
			close(cancelled)
			return ctx.Err()
		},
	}
	ln := newLoopbackPipeListener(0)
	ln.onWriteDeadline = func(t time.Time) {
		if t.IsZero() {
			writeDeadlineCleared.Store(true)
		}
	}
	authSvc := appauth.New(store)
	copiesSvc := recovery.New(store, authSvc, nil)
	endpoint := &HTTP{
		Auth:   authSvc,
		Copies: copiesSvc,
		Listen: func(string, string) (net.Listener, error) { return ln, nil },
	}
	profile := service.Profile{LibraryID: state.LibraryID, ProfileID: "profile-1", ControlKey: strings.Repeat("ab", 32)}
	id, err := endpoint.Start(context.Background(), profile, service.Identity{
		LibraryID: profile.LibraryID, ProfileID: profile.ProfileID, InstanceID: "instance-1", API: service.APIVersion,
		Storage: service.StorageState{State: "ready", Ready: true},
	}, 0, nil)
	Expect(err).To(Succeed())
	DeferCleanup(func() {
		releaseOnce.Do(func() { close(release) })
		Expect(endpoint.Close(context.Background())).To(Succeed())
	})

	callCtx := WithDialContext(context.Background(), ln.DialContext)
	type callResult struct {
		resp domain.Response
		err  error
	}
	done := make(chan callResult, 1)
	go func() {
		resp, callErr := CopyCall(callCtx, profile, id, token, "33333333-3333-4333-8333-333333333333", domain.CopyRequest{
			Action:  "export.plan.show",
			ID:      planID,
			Runtime: runtimeID,
		})
		done <- callResult{resp: resp, err: callErr}
	}()
	Eventually(entered, 2*time.Second).Should(BeClosed())
	Expect(writeDeadlineCleared.Load()).To(BeTrue(), "copy route must clear the five-second control write deadline")
	releaseOnce.Do(func() { close(release) })

	var out callResult
	Eventually(done, 5*time.Second).Should(Receive(&out))
	Expect(out.err).To(Succeed())
	Expect(out.resp.Status).To(Equal(http.StatusOK))
	var page domain.CopyPlanPage
	Expect(json.Unmarshal(out.resp.Body, &page)).To(Succeed())
	Expect(page.ID).To(Equal(planID))

	ctx, cancel := context.WithCancel(callCtx)
	DeferCleanup(cancel)
	cancelDone := make(chan error, 1)
	go func() {
		_, callErr := CopyCall(ctx, profile, id, token, "44444444-4444-4444-8444-444444444444", domain.CopyRequest{
			Action:  "export.plan.show",
			ID:      planID,
			Runtime: runtimeID,
		})
		cancelDone <- callErr
	}()
	Eventually(cancelEntered, 2*time.Second).Should(BeClosed())
	cancel()
	Eventually(cancelled, 2*time.Second).Should(BeClosed())
	Eventually(cancelDone, 2*time.Second).Should(Receive(&err))
	Expect(errors.Is(err, context.Canceled)).To(BeTrue())
})
