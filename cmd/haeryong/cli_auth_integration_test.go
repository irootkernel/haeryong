package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/service"
)

var _ = Describe("T-016-04 CLI auth sessions and protected auth connect", Label("integration"), func() {
	It("lists sessions, revokes naturally without --operation-id, blocks revoked devices, and preserves custom selected credential on auth connect --no-input", func() {
		t := GinkgoT()
		w := newMemWorld()
		s := w.Selection()
		wInitProfile(w, s)
		app := startWorkflowCLIApplication(w, s)

		ownerSession, ownerToken := wBootstrapOwner(w, s, app.id.Endpoint, "first device")
		secondSession, secondToken := wBootstrapOwner(w, s, app.id.Endpoint, "second device")
		ownerRoot, ownerFlags := w.CallerProfile(s, ownerSession, ownerToken, app.id.Endpoint)
		_, secondFlags := w.CallerProfile(s, secondSession, secondToken, app.id.Endpoint)

		listedRaw := wCLI(w, 0, append([]string{"auth", "sessions", "list"}, ownerFlags...)...)
		var listed struct {
			Data struct {
				Items []struct {
					SessionID string `json:"session_id"`
					Revision  int64  `json:"revision"`
					ETag      string `json:"etag"`
				} `json:"items"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(listedRaw, &listed)).To(Succeed(), string(listedRaw))
		ids := map[string]bool{}
		for _, row := range listed.Data.Items {
			Expect(row.Revision).To(BeNumerically(">", 0))
			Expect(row.ETag).NotTo(BeEmpty())
			ids[row.SessionID] = true
		}
		Expect(ids).To(HaveKey(ownerSession.ID))
		Expect(ids).To(HaveKey(secondSession.ID))

		wCLI(w, 0, append([]string{"auth", "sessions", "revoke", secondSession.ID}, ownerFlags...)...)
		wCLI(w, 3, append([]string{"auth", "sessions", "list"}, secondFlags...)...)
		wCLI(w, 0, append([]string{"auth", "sessions", "list"}, ownerFlags...)...)

		op, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		wCLI(w, 2, append([]string{"auth", "sessions", "revoke", secondSession.ID, "--operation-id", op}, ownerFlags...)...)

		credPath := path.Join(ownerRoot, "credential.json")
		beforeBytes, err := w.fs.ReadFile(credPath)
		Expect(err).NotTo(HaveOccurred())
		beforeHash := sha256.Sum256(beforeBytes)

		connectOut := wCLI(w, 0, append([]string{"auth", "connect", "--endpoint", app.id.Endpoint, "--no-input"}, ownerFlags...)...)
		Expect(strings.Contains(string(connectOut), ownerToken)).To(BeFalse(), "auth connect must not leak raw token")
		afterBytes, err := w.fs.ReadFile(credPath)
		Expect(err).NotTo(HaveOccurred())
		Expect(sha256.Sum256(afterBytes)).To(Equal(beforeHash))

		wCLI(w, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
		app.wait(t)
	})

	It("completes protected auth connect pending -> approve -> connected without raw-token leak and reuses saved credential on --no-input", func() {
		t := GinkgoT()
		w := newMemWorld()
		s := w.Selection()
		wInitProfile(w, s)
		app := startWorkflowCLIApplication(w, s)

		caller := path.Join(w.MemDir(), "normal-client")
		Expect(w.fs.MkdirAll(caller, 0o700)).To(Succeed())
		clientFlags := []string{"--profile", s.Profile, "--client-dir", caller, "--endpoint", app.id.Endpoint, "--json"}

		pendingRaw := wCLI(w, 0, append([]string{"auth", "connect"}, clientFlags...)...)
		var pending struct {
			Data struct {
				Connected bool   `json:"connected"`
				PairingID string `json:"pairing_id"`
				Code      string `json:"code"`
				Origin    string `json:"origin"`
				ETag      string `json:"etag"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(pendingRaw, &pending)).To(Succeed(), string(pendingRaw))
		Expect(pending.Data.Connected).To(BeFalse())
		Expect(pending.Data.Code).NotTo(BeEmpty())
		Expect(pending.Data.PairingID).NotTo(BeEmpty())

		op, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		intent, err := json.Marshal(map[string]string{
			"code":         pending.Data.Code,
			"origin":       pending.Data.Origin,
			"etag":         pending.Data.ETag,
			"operation_id": op,
		})
		Expect(err).NotTo(HaveOccurred())
		wCLIWithStdin(w, bytes.NewReader(intent), 0, append([]string{"auth", "approve", pending.Data.PairingID}, profileArgs(s)...)...)

		connectedRaw := wCLI(w, 0, append([]string{"auth", "connect"}, clientFlags...)...)
		var connected struct {
			Data struct {
				Connected bool `json:"connected"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(connectedRaw, &connected)).To(Succeed(), string(connectedRaw))
		Expect(connected.Data.Connected).To(BeTrue())
		Expect(string(connectedRaw)).NotTo(ContainSubstring("token"))

		credPath := path.Join(caller, "credential.json")
		credBytes, err := w.fs.ReadFile(credPath)
		Expect(err).NotTo(HaveOccurred())
		beforeHash := sha256.Sum256(credBytes)

		wCLI(w, 0, append([]string{"auth", "connect", "--no-input"}, clientFlags...)...)
		afterBytes, err := w.fs.ReadFile(credPath)
		Expect(err).NotTo(HaveOccurred())
		Expect(sha256.Sum256(afterBytes)).To(Equal(beforeHash))

		wCLI(w, 0, append([]string{"auth", "sessions", "list"}, clientFlags...)...)

		wCLI(w, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
		app.wait(t)
	})
})
