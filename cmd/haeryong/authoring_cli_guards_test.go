package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	client "haeryong.local/haeryong/internal/adapters/client"
	httpauth "haeryong.local/haeryong/internal/adapters/http/auth"
	v1 "haeryong.local/haeryong/internal/adapters/http/v1"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	appauth "haeryong.local/haeryong/internal/application/auth"
	"haeryong.local/haeryong/internal/application/query"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/storage/storagetest"
	"haeryong.local/haeryong/internal/domain"
)

func runInProcess(args ...string) (int, []byte, []byte) {
	var out, diag bytes.Buffer
	code := run(context.Background(), args, &out, &diag)
	return code, out.Bytes(), diag.Bytes()
}

func startAuthoringGuardApp(t GinkgoTInterface) (service.Selection, service.Profile, service.Identity, string, *storagetest.MemoryStore, func()) {
	GinkgoHelper()
	s := selection(t)
	_, err := service.Initialize(s)
	Expect(err).NotTo(HaveOccurred())

	store := storagetest.New()
	auth := appauth.New(store)
	endpoint := &localcontrol.HTTP{
		Auth: auth,
		Product: func(origin string) (http.Handler, error) {
			parsed, err := url.Parse(origin)
			if err != nil {
				return nil, err
			}
			return httpauth.New(auth, httpauth.Policy{
				Hosts:   []string{parsed.Host},
				Origins: []string{origin},
			}, v1.New(query.New(store, auth, store), nil, nil))
		},
	}
	runner := service.Runner{
		Selection: s,
		Port:      availablePort(t),
		Storage:   memoryRunnerStorage{store: store},
		Endpoint:  endpoint,
	}
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan service.Identity, 1)
	done := make(chan error, 1)
	go func() {
		done <- runner.Run(ctx, func(id service.Identity) { ready <- id })
		close(done)
	}()
	var id service.Identity
	Eventually(ready, 8*time.Second).Should(Receive(&id))
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(8 * time.Second):
			Fail("authoring guard runner stop timed out")
		}
	}
	DeferCleanup(stop)

	// Reload profile after Prepare wrote storage state = "ready".
	loaded, err := service.Load(s)
	Expect(err).NotTo(HaveOccurred())

	// Issue valid credential matching this serving profile.
	pairing, err := auth.CreatePairing(context.Background(), id.Endpoint, "authoring guard owner", "cli")
	Expect(err).NotTo(HaveOccurred())
	opID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	_, err = auth.BootstrapDecide(context.Background(), domain.PairingDecision{
		ID: pairing.ID, Code: pairing.Code, Origin: pairing.Origin, ETag: pairing.ETag, OperationID: opID, Action: "approve",
	})
	Expect(err).NotTo(HaveOccurred())
	polled, err := auth.Poll(context.Background(), pairing.ID, pairing.PollingSecret, pairing.Origin)
	Expect(err).NotTo(HaveOccurred())

	callerDir := filepath.Join(t.TempDir(), "caller")
	Expect(os.MkdirAll(callerDir, 0o700)).To(Succeed())
	credPath := filepath.Join(callerDir, "credential.json")
	Expect(client.SaveCredential(credPath, client.Credential{
		Endpoint:  id.Endpoint,
		Profile:   loaded.Name,
		LibraryID: loaded.LibraryID,
		Token:     polled.Token,
	})).To(Succeed())

	return s, loaded, id, callerDir, store, stop
}

var _ = Describe("T-016-07 authoring CLI guards (in-process, DB-free)", Label("integration"), func() {
	DescribeTable("rejects --work vs --input work_id mismatch with exit 2 before any authoring dispatch",
		func(action string) {
			t := GinkgoT()
			s, _, _, callerDir, _, _ := startAuthoringGuardApp(t)
			workA, err := service.NewID()
			Expect(err).NotTo(HaveOccurred())
			workB, err := service.NewID()
			Expect(err).NotTo(HaveOccurred())
			opKey, err := service.NewID()
			Expect(err).NotTo(HaveOccurred())

			saved := map[string]any{
				"work_id": workB,
				"precondition": map[string]any{
					"binding_revision": 1,
					"lease":            "lease-b",
				},
			}
			inputPath := filepath.Join(t.TempDir(), "saved-work-b.json")
			raw, err := json.Marshal(saved)
			Expect(err).NotTo(HaveOccurred())
			Expect(os.WriteFile(inputPath, raw, 0o600)).To(Succeed())

			code, stdout, _ := runInProcess(
				"authoring", action,
				"--profile", s.Profile,
				"--data-dir", s.DataDir,
				"--client-dir", callerDir,
				"--work", workA,
				"--input", inputPath,
				"--operation-id", opKey,
				"--json",
			)
			Expect(code).To(Equal(2), string(stdout))
			var env struct {
				Error struct {
					Code string `json:"code"`
				} `json:"error"`
			}
			Expect(json.Unmarshal(stdout, &env)).To(Succeed(), string(stdout))
			Expect(env.Error.Code).To(Equal("INVALID_INPUT"))
			// L1: Verify zero client journal/pending state created (failed locally before dispatch).
			Expect(pendingOperations(t, callerDir)).To(BeEmpty())
		},
		Entry("release", "release"),
		Entry("submit", "submit"),
		Entry("takeover", "takeover"),
	)

	It("enforces authoring open local-only, profile initialization, live daemon, and credential identity preconditions", func() {
		t := GinkgoT()
		s, profile, id, callerDir, _, stop := startAuthoringGuardApp(t)
		projID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		opKey := func() string {
			k, e := service.NewID()
			Expect(e).NotTo(HaveOccurred())
			return k
		}

		// (a) --endpoint is rejected with exit 2 (L2: pass isolated --profile/--data-dir).
		code, stdout, _ := runInProcess(
			"authoring", "open",
			"--profile", s.Profile,
			"--data-dir", s.DataDir,
			"--endpoint", "http://127.0.0.1:9999",
			"--project", projID,
			"--operation-id", opKey(),
			"--json",
		)
		Expect(code).To(Equal(2), string(stdout))

		// (b) Uninitialized profile dir exits 5 without creating or mutating the directory.
		uninitDir := filepath.Join(t.TempDir(), "existing-empty")
		Expect(os.MkdirAll(uninitDir, 0o700)).To(Succeed())
		code, stdout, _ = runInProcess(
			"authoring", "open",
			"--profile", "uninit",
			"--data-dir", uninitDir,
			"--client-dir", callerDir,
			"--project", projID,
			"--operation-id", opKey(),
			"--json",
		)
		Expect(code).To(Equal(5), string(stdout))
		entries, err := os.ReadDir(uninitDir)
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(BeEmpty(), "uninitialized profile dir must remain untouched")

		// (b2) L7: Initialized-but-never-started profile (storage_state != "ready") exits 2.
		unstarted := selection(t)
		_, err = service.Initialize(unstarted)
		Expect(err).NotTo(HaveOccurred())
		code, stdout, _ = runInProcess(
			"authoring", "open",
			"--profile", unstarted.Profile,
			"--data-dir", unstarted.DataDir,
			"--client-dir", callerDir,
			"--project", projID,
			"--operation-id", opKey(),
			"--json",
		)
		Expect(code).To(Equal(2), string(stdout))

		// (d) Mismatched credential (LibraryID, Profile, Endpoint) exits 2 before dispatch.
		validToken := strings.Repeat("a", 64)
		for name, bad := range map[string]map[string]string{
			"wrong_library":  {"endpoint": id.Endpoint, "profile": profile.Name, "library_id": "00000000-0000-4000-8000-000000000099", "token": validToken},
			"wrong_profile":  {"endpoint": id.Endpoint, "profile": "other-profile", "library_id": profile.LibraryID, "token": validToken},
			"wrong_endpoint": {"endpoint": "http://127.0.0.1:1", "profile": profile.Name, "library_id": profile.LibraryID, "token": validToken},
		} {
			By(name)
			badCred := filepath.Join(t.TempDir(), name+".json")
			raw, err := json.Marshal(bad)
			Expect(err).NotTo(HaveOccurred())
			Expect(os.WriteFile(badCred, raw, 0o600)).To(Succeed())
			code, stdout, _ = runInProcess(
				"authoring", "open",
				"--profile", s.Profile,
				"--data-dir", s.DataDir,
				"--client-dir", callerDir,
				"--credential", badCred,
				"--project", projID,
				"--operation-id", opKey(),
				"--json",
			)
			Expect(code).To(Equal(2), "%s: %s", name, string(stdout))
		}

		// (c) Ready profile with stopped daemon (no live endpoint discovery) exits 5.
		stop()
		code, stdout, _ = runInProcess(
			"authoring", "open",
			"--profile", s.Profile,
			"--data-dir", s.DataDir,
			"--client-dir", callerDir,
			"--project", projID,
			"--operation-id", opKey(),
			"--json",
		)
		Expect(code).To(Equal(5), string(stdout))
		Expect(pendingOperations(t, callerDir)).To(BeEmpty())
	})
})
