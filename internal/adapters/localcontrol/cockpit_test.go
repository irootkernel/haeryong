package localcontrol

import (
	"context"
	"errors"
	"net"
	"net/http"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/adapters/cockpit"
	"haeryong.local/haeryong/internal/application/service"
)

var _ = It("T-014-02-02 keeps storage recovery TCP-only and releases TCP if cockpit startup fails", Label("unit"), func() {
	ctx := context.Background()
	profile := service.Profile{DataDir: "/mem/profile"}
	productCalls, cockpitCalls, listenCockpitCalls := 0, 0, 0
	var lastTCP *loopbackPipeListener
	build := func(cockpitErr error) *HTTP {
		return &HTTP{
			Product: func(string) (http.Handler, error) { productCalls++; return http.NotFoundHandler(), nil },
			Cockpit: func(service.Profile, service.Identity, http.Handler) (http.Handler, error) {
				cockpitCalls++
				return http.NotFoundHandler(), nil
			},
			Listen: func(string, string) (net.Listener, error) {
				lastTCP = newLoopbackPipeListener(0)
				return lastTCP, nil
			},
			ListenCockpit: func(context.Context, string) (*cockpit.Listener, error) {
				listenCockpitCalls++
				return nil, cockpitErr
			},
		}
	}

	endpoint := build(nil)
	identity, err := endpoint.Start(ctx, profile, service.Identity{}, 0, func() {})
	Expect(err).NotTo(HaveOccurred())
	Expect(identity.ControlReady).To(BeTrue())
	Expect(endpoint.CockpitStatus(profile).State).To(Equal("unavailable"))
	Expect(listenCockpitCalls).To(BeZero())
	Expect(endpoint.Close(ctx)).To(Succeed())
	Expect(productCalls).To(BeZero())
	Expect(cockpitCalls).To(BeZero())

	endpoint = build(errors.New("cockpit directory must be owned by this user with mode 0700"))
	_, err = endpoint.Start(ctx, profile, service.Identity{Storage: service.StorageState{Ready: true}}, 0, func() {})
	Expect(err).To(MatchError(ContainSubstring("mode 0700")))
	Expect(productCalls).To(Equal(1))
	Expect(cockpitCalls).To(Equal(1))
	Expect(listenCockpitCalls).To(Equal(1))
	Expect(lastTCP.closed.Load()).To(BeTrue(), "TCP listener must be released when cockpit startup fails")
})
