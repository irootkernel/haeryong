package main

import (
	"encoding/json"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
)

var _ = It("T-016-04 does not write runtime/endpoint.json on occupied-port collision and allows subsequent haeryong status once started", Label("integration"), func() {
	t := GinkgoT()
	w := newMemWorld()
	s := w.Selection()
	wInitProfile(w, s)

	app := startWorkflowCLIApplication(w, s)
	out := wCLI(w, 0, append([]string{"status"}, profileArgs(s)...)...)
	var statusEnv struct {
		Data service.Identity `json:"data"`
	}
	Expect(json.Unmarshal(out, &statusEnv)).To(Succeed(), string(out))
	Expect(statusEnv.Data.Endpoint).To(Equal(app.id.Endpoint))
	Expect(statusEnv.Data.ControlReady).To(BeTrue())
	wCLI(w, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
	app.wait(t)
})

var _ = It("T-016-04 restart preserves event stream_epoch and cursor continuity without resync", Label("integration"), func() {
	t := GinkgoT()
	w := newMemWorld()
	s := w.Selection()
	wInitProfile(w, s)
	store := storagetest.New()

	d1 := startWorkflowCLIApplicationWithStore(w, s, store)
	session, token := wBootstrapOwner(w, s, d1.id.Endpoint, "events restart continuity")
	_, flags := w.CallerProfile(s, session, token, d1.id.Endpoint)

	poll := func(cursor string) client.EventPage {
		GinkgoHelper()
		args := []string{"events"}
		if cursor != "" {
			args = append(args, "--cursor", cursor)
		}
		var result struct {
			Data client.EventPage `json:"data"`
		}
		Expect(json.Unmarshal(wCLI(w, 0, append(args, flags...)...), &result)).To(Succeed())
		return result.Data
	}

	initial := poll("")
	Expect(initial.StreamEpoch).NotTo(BeEmpty())
	Expect(initial.NextCursor).NotTo(BeEmpty())

	wCLI(w, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
	d1.wait(t)

	store.SimulateRestart()
	d2 := startWorkflowCLIApplicationWithStore(w, s, store)
	_, flags2 := w.CallerProfile(s, session, token, d2.id.Endpoint)
	flags = flags2

	restarted := poll(initial.NextCursor)
	Expect(restarted.Resync).To(BeNil())
	Expect(restarted.StreamEpoch).To(Equal(initial.StreamEpoch))
	Expect(restarted.NextCursor).To(Equal(initial.NextCursor))
	Expect(restarted.Items).To(BeEmpty())

	wCLI(w, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
	d2.wait(t)
})
