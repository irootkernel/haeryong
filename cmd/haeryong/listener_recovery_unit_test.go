package main

import (
	"context"
	"errors"
	"net"
	"os"
	"path"
	"syscall"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
)

var _ = It("TestOccupiedListenerProvidesExplicitRecoveryWithoutTakingOver", Label("unit"), func() {
	w := newMemWorld()
	s := w.Selection()
	_, err := service.Initialize(s)
	Expect(err).NotTo(HaveOccurred())

	addrInUse := &net.OpError{Op: "listen", Net: "tcp4", Err: syscall.EADDRINUSE}
	endpoint := &localcontrol.HTTP{
		Listen: func(string, string) (net.Listener, error) { return nil, addrInUse },
	}
	runner := service.Runner{
		Selection: s,
		Port:      19450,
		Storage:   memRunnerStorage{store: storagetest.New(), fs: w.fs},
		Endpoint:  endpoint,
	}
	err = runner.Run(context.Background(), func(service.Identity) {
		Fail("occupied listener must never advertise readiness")
	})
	Expect(err).To(HaveOccurred())
	Expect(errors.Is(err, syscall.EADDRINUSE)).To(BeTrue())

	_, statErr := w.fs.Stat(path.Join(s.DataDir, "runtime", "endpoint.json"))
	Expect(os.IsNotExist(statErr)).To(BeTrue(), "port collision must not publish runtime/endpoint.json")

	// Verify CLI error-code classification & explicit recovery guidance formatting.
	code, errCode, formatted := classifyCommandFailure(options{command: []string{"daemon", "run"}}, err)
	Expect(code).To(Equal(4))
	Expect(errCode).To(Equal("CONFLICT"))
	Expect(formatted.Error()).To(ContainSubstring("explicit unused --port"))
	Expect(formatted.Error()).To(ContainSubstring("same --profile/--data-dir"))
	Expect(formatted.Error()).To(ContainSubstring("persisted network.listener"))
})
