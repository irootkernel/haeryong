package main

import (
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/application/service"
)

var _ = It("TestOccupiedListenerProvidesExplicitRecoveryWithoutTakingOver", Label("integration"), func() {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("existing-listener"))
	}))
	DeferCleanup(server.Close)
	endpoint, err := url.Parse(server.URL)
	Expect(err).NotTo(HaveOccurred())
	selected := selection(GinkgoT())
	initProfile(GinkgoT(), selected)
	out := cli(GinkgoT(), 4, append([]string{"daemon", "run", "--port", endpoint.Port()}, profileArgs(selected)...)...)
	var result struct {
		Error struct{ Code, Message string }
	}
	Expect(json.Unmarshal(out, &result)).To(Succeed())
	Expect(result.Error.Code).To(Equal("CONFLICT"))
	Expect(result.Error.Message).To(ContainSubstring("explicit unused --port"))
	Expect(result.Error.Message).To(ContainSubstring("same --profile/--data-dir"))
	Expect(result.Error.Message).To(ContainSubstring("persisted network.listener"))
	response, err := http.Get(server.URL)
	Expect(err).NotTo(HaveOccurred())
	body, err := io.ReadAll(response.Body)
	response.Body.Close()
	Expect(err).NotTo(HaveOccurred())
	Expect(string(body)).To(Equal("existing-listener"))
})

var _ = It("T-016-04 does not write runtime/endpoint.json on occupied-port collision and allows subsequent haeryong status once started", Label("integration"), func() {
	t := GinkgoT()
	s := selection(t)
	initProfile(t, s)

	occupied, err := net.Listen("tcp4", "127.0.0.1:0")
	Expect(err).NotTo(HaveOccurred())
	defer func() { _ = occupied.Close() }()
	_, portStr, err := net.SplitHostPort(occupied.Addr().String())
	Expect(err).NotTo(HaveOccurred())
	cli(t, 4, append([]string{"daemon", "run", "--port", portStr}, profileArgs(s)...)...)
	Expect(occupied.Close()).To(Succeed())

	_, err = os.Stat(filepath.Join(s.DataDir, "runtime", "endpoint.json"))
	Expect(os.IsNotExist(err)).To(BeTrue(), "port collision must not publish runtime/endpoint.json")

	app := startWorkflowCLIApplication(t, s)
	out := cli(t, 0, append([]string{"status"}, profileArgs(s)...)...)
	var statusEnv struct {
		Data service.Identity `json:"data"`
	}
	Expect(json.Unmarshal(out, &statusEnv)).To(Succeed(), string(out))
	Expect(statusEnv.Data.Endpoint).To(Equal(app.id.Endpoint))
	Expect(statusEnv.Data.ControlReady).To(BeTrue())
	cli(t, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
	app.wait(t)
})

var _ = It("T-016-04 real daemon restart preserves event stream_epoch and cursor continuity without resync", Label("integration"), func() {
	t := GinkgoT()
	s := selection(t)
	initProfile(t, s)
	port := availablePort(t)
	d1 := startDaemon(t, s, port)
	session, token := bootstrapOwnerCLI(t, s, d1.id.Endpoint, "events restart continuity")
	_, flags := callerProfile(t, s, session, token, d1.id.Endpoint)

	poll := func(cursor string) client.EventPage {
		GinkgoHelper()
		args := []string{"events"}
		if cursor != "" {
			args = append(args, "--cursor", cursor)
		}
		var result struct {
			Data client.EventPage `json:"data"`
		}
		Expect(json.Unmarshal(cli(t, 0, append(args, flags...)...), &result)).To(Succeed())
		return result.Data
	}

	initial := poll("")
	Expect(initial.StreamEpoch).NotTo(BeEmpty())
	Expect(initial.NextCursor).NotTo(BeEmpty())

	cli(t, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
	d1.wait(t)

	d2 := startDaemon(t, s, port)
	restarted := poll(initial.NextCursor)
	Expect(restarted.Resync).To(BeNil())
	Expect(restarted.StreamEpoch).To(Equal(initial.StreamEpoch))
	Expect(restarted.NextCursor).To(Equal(initial.NextCursor))
	Expect(restarted.Items).To(BeEmpty())

	cli(t, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
	d2.wait(t)
})
