package main

import (
	"encoding/json"
	"net/http"
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	client "haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/application/service"
)

var _ = Describe("CLI query and backup flag validation", Label("unit"), func() {
	It("rejects unsupported backup flags locally with exit 2 and maps server 400 INVALID_REQUEST on search/documents filter values to exit 2", func() {
		// Local CLI flag guards (exit 2 before any HTTP/local call or destination creation).
		wBackup := newMemWorld()
		sel := wBackup.Selection()
		sel.FS = memServiceFS{wBackup.fs}
		prof, err := service.Initialize(sel)
		Expect(err).NotTo(HaveOccurred())
		localOrigin := wBackup.NextOrigin()
		Expect(wBackup.fs.MkdirAll(path.Join(sel.DataDir, "runtime"), 0o700)).To(Succeed())
		instID, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		discRaw, err := json.Marshal(service.Identity{
			ProfileID:    prof.ProfileID,
			LibraryID:    prof.LibraryID,
			InstanceID:   instID,
			API:          service.APIVersion,
			Endpoint:     localOrigin,
			ControlReady: true,
			Storage:      service.StorageState{Ready: true},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(wBackup.fs.WriteFile(path.Join(sel.DataDir, "runtime", "endpoint.json"), discRaw, 0o600)).To(Succeed())
		backupCaller := path.Join(wBackup.MemDir(), "backup-caller")
		Expect(wBackup.fs.MkdirAll(backupCaller, 0o700)).To(Succeed())
		backupCred := path.Join(backupCaller, "credential.json")
		Expect(wBackup.Env().SaveCredential(backupCred, client.Credential{
			Endpoint:  localOrigin,
			Profile:   prof.Name,
			LibraryID: prof.LibraryID,
			Token:     strings.Repeat("b", 64),
		})).To(Succeed())

		remoteDest := path.Join(wBackup.MemDir(), "remote")
		optRemote, err := parse([]string{"backup", "create", "--profile", sel.Profile, "--data-dir", sel.DataDir, "--client-dir", backupCaller, "--credential", backupCred, "--destination", remoteDest, "--endpoint", "http://127.0.0.1:1", "--json"})
		Expect(err).NotTo(HaveOccurred())
		err = copyCommand(wBackup.Context(), optRemote, func(any) error { return nil })
		Expect(err).To(HaveOccurred())
		code, _, _ := classifyCommandFailure(optRemote, err)
		Expect(code).To(Equal(2))
		_, statErr := wBackup.fs.Stat(remoteDest)
		Expect(statErr).To(HaveOccurred())

		_, err = parse([]string{"backup", "create", "--profile", sel.Profile, "--data-dir", sel.DataDir, "--destination", path.Join(wBackup.MemDir(), "ignored"), "--encryption", "age", "--json"})
		Expect(err).To(HaveOccurred())
		var ce commandError
		Expect(err).To(BeAssignableToTypeOf(ce))
		Expect(err.(commandError).code).To(Equal(2))

		// Search and documents list reject empty --document-purpose locally with exit 2 and map server 400 INVALID_REQUEST on --lifecycle trash to exit 2.
		for _, tc := range []struct {
			args         []string
			wantPath     string
			wantQuery    string
			wantDispatch bool
		}{
			{[]string{"search", "--query", "source", "--lifecycle", "trash"}, "/api/v1/search", "lifecycle=trash", true},
			{[]string{"documents", "list", "--document-purpose", ""}, "/api/v1/documents", "document_purpose=", false},
			{[]string{"search", "--query", "needle", "--document-purpose", ""}, "/api/v1/search", "document_purpose=", false},
		} {
			w := newMemWorld()
			seen := false
			origin := w.RegisterHandler(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
				rw.Header().Set("Content-Type", "application/json")
				if r.URL.Path == "/api/v1/session" {
					_, _ = rw.Write([]byte(`{"data":{"session_id":"s1","principal_id":"p1","library_id":"11111111-1111-4111-8111-111111111111"}}`))
					return
				}
				if r.URL.Path == "/api/v1/capabilities" {
					_, _ = rw.Write([]byte(`{"data":{"library_id":"11111111-1111-4111-8111-111111111111","features":{"search":true,"document_purpose":true,"purpose_discovery":true}}}`))
					return
				}
				seen = true
				Expect(r.URL.Path).To(Equal(tc.wantPath))
				Expect(r.URL.RawQuery).To(ContainSubstring(tc.wantQuery))
				rw.WriteHeader(http.StatusBadRequest)
				_, _ = rw.Write([]byte(`{"error":{"code":"INVALID_REQUEST","message":"invalid","retryable":false,"details":{}}}`))
			}))
			callerDir := path.Join(w.MemDir(), "caller")
			Expect(w.fs.MkdirAll(callerDir, 0o700)).To(Succeed())
			credPath := path.Join(callerDir, "credential.json")
			Expect(w.Env().SaveCredential(credPath, client.Credential{
				Endpoint:  origin,
				Profile:   "query-cli",
				LibraryID: "11111111-1111-4111-8111-111111111111",
				Token:     strings.Repeat("a", 64),
			})).To(Succeed())
			flags := []string{"--profile", "query-cli", "--endpoint", origin, "--client-dir", callerDir, "--credential", credPath, "--json"}
			opt, err := parse(append(tc.args, flags...))
			if err == nil {
				err = validateCommandFlags(opt)
			}
			if err == nil {
				err = productCommand(w.Context(), opt, func(any) error { return nil })
			}
			Expect(err).To(HaveOccurred(), "expected exit 2 for %v", tc.args)
			gotCode, _, _ := classifyCommandFailure(opt, err)
			Expect(gotCode).To(Equal(2), "expected exit 2 for %v", tc.args)
			Expect(seen).To(Equal(tc.wantDispatch), "unexpected HTTP dispatch state for %v", tc.args)
		}
	})
})
