package cockpit

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"sync/atomic"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/memnet"
)

var _ = Describe("cockpit Listener and StatusWithDialer DI seams", Label("unit"), func() {
	It("serves Endpoint and probes StatusWithDialer over memnet.PipeListener with peer filtering and zero OS sockets", func() {
		pipeLn := memnet.NewPipeListenerWithAddr("unix", "/mem/cockpit/api.sock")
		var attempts atomic.Int32
		listener := NewListener(pipeLn, "/mem/cockpit/api.sock", func(net.Conn) error {
			if attempts.Add(1) == 1 {
				return errors.New("rejected peer")
			}
			return nil
		})

		mux := http.NewServeMux()
		mux.HandleFunc(DescribePath, func(w http.ResponseWriter, _ *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]string{
				"schema":      "aquarium.describe/v1",
				"tool":        "haeryong",
				"instance_id": "inst-1",
			})
		})

		ctx := context.Background()
		ep := NewEndpoint(ctx, listener, mux)
		done := make(chan error, 1)
		ep.Start(done)
		Expect(ep.Status().State).To(Equal("listening"))

		// First dial is rejected by peerCheck; StatusWithDialer reports unavailable.
		st1 := StatusWithDialer(ctx, "/mem/cockpit/api.sock", "inst-1", pipeLn.DialContext)
		Expect(st1.State).To(Equal("unavailable"))

		// Second dial passes peerCheck and verifies instance binding.
		st2 := StatusWithDialer(ctx, "/mem/cockpit/api.sock", "inst-1", pipeLn.DialContext)
		Expect(st2.State).To(Equal("listening"))

		// Mismatched instance ID is rejected.
		st3 := StatusWithDialer(ctx, "/mem/cockpit/api.sock", "inst-other", pipeLn.DialContext)
		Expect(st3.State).To(Equal("unavailable"))

		Expect(ep.Shutdown(ctx)).To(Succeed())
		Expect(ep.Release()).To(Succeed())
		Expect(ep.Status().State).To(Equal("unavailable"))
	})
})
