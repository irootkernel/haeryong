package localcontrol

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/cockpit"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/tests/fixtures/profilepath"
)

var _ = It("T-014-02-02 keeps storage recovery TCP-only and releases TCP if cockpit startup fails", Label("integration"), func() {
	ctx := context.Background()
	profileDir := profilepath.Private(GinkgoT(), filepath.Join(GinkgoT().TempDir(), "profile"))
	Expect(os.Mkdir(profileDir, 0700)).To(Succeed())
	profile := service.Profile{DataDir: profileDir}
	tcp, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	Expect(err).NotTo(HaveOccurred())
	port := tcp.Addr().(*net.TCPAddr).Port
	Expect(tcp.Close()).To(Succeed())
	productCalls, cockpitCalls := 0, 0
	build := func() *HTTP {
		return &HTTP{
			Product: func(string) (http.Handler, error) { productCalls++; return http.NotFoundHandler(), nil },
			Cockpit: func(service.Profile, service.Identity, http.Handler) (http.Handler, error) {
				cockpitCalls++
				return http.NotFoundHandler(), nil
			},
		}
	}
	endpoint := build()
	identity, err := endpoint.Start(ctx, profile, service.Identity{}, port, func() {})
	Expect(err).NotTo(HaveOccurred())
	Expect(identity.ControlReady).To(BeTrue())
	Expect(endpoint.CockpitStatus(profile).State).To(Equal("unavailable"))
	_, err = os.Lstat(filepath.Dir(cockpit.Path(profileDir)))
	Expect(err).To(MatchError(os.ErrNotExist))
	Expect(endpoint.Close(ctx)).To(Succeed())
	Expect(productCalls).To(BeZero())
	Expect(cockpitCalls).To(BeZero())

	dir := filepath.Dir(cockpit.Path(profileDir))
	Expect(os.Mkdir(dir, 0700)).To(Succeed())
	Expect(os.Chmod(dir, 0755)).To(Succeed())
	endpoint = build()
	_, err = endpoint.Start(ctx, profile, service.Identity{Storage: service.StorageState{Ready: true}}, port, func() {})
	Expect(err).To(MatchError(ContainSubstring("mode 0700")))
	Expect(productCalls).To(Equal(1))
	Expect(cockpitCalls).To(Equal(1))
	rebound, err := net.Listen("tcp4", fmt.Sprintf("127.0.0.1:%d", port))
	Expect(err).NotTo(HaveOccurred())
	Expect(rebound.Close()).To(Succeed())
})
