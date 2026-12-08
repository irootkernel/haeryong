package main

import (
	"context"
	"encoding/json"
	"net/http"
	"path"
	"strconv"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	client "haeryong.local/haeryong/internal/adapters/client"
	"haeryong.local/haeryong/internal/application/service"
	app "haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("T-016-07 lifecycle plan/show/commit and trash list CLI exercise archive, trash, restore, purge and exit 2 input guards", Label("integration"), func() {
	t := GinkgoT()
	f := newSourceCommandFixture(t)
	ctx := context.Background()

	var projectID string
	const docID = "44444444-4444-4444-8444-444444444444"
	const verID = "55555555-5555-4555-8555-555555555555"
	Expect(f.store.Write(ctx, func(tx app.WriteTx) error {
		lib, err := tx.Library()
		if err != nil {
			return err
		}
		projectID = lib.UnfiledProjectID
		if err = tx.CreateDocument(domain.Document{ID: docID, ProjectID: projectID, Title: "Lifecycle CLI doc", Lifecycle: "active"}); err != nil {
			return err
		}
		if err = tx.CreateContentSet("cs-lc-cli-1", "directory"); err != nil {
			return err
		}
		if err = tx.SealContentSet("cs-lc-cli-1"); err != nil {
			return err
		}
		if err = tx.PutVersion(domain.Version{ID: verID, DocumentID: docID, ContentSetID: "cs-lc-cli-1", Title: "Lifecycle CLI doc", ViewerProfile: "html_js_v1", SourceBasis: "unverified"}); err != nil {
			return err
		}
		return tx.PublishVersion(verID, 1)
	})).To(Succeed())

	callerDir := path.Join(f.w.MemDir(), "caller")
	Expect(f.w.fs.MkdirAll(callerDir, 0o700)).To(Succeed())
	credPath := path.Join(callerDir, "credential.json")
	Expect(f.w.Env().SaveCredential(credPath, client.Credential{
		Endpoint:  f.base,
		Profile:   f.sel.Profile,
		LibraryID: f.session.LibraryID,
		Token:     f.token,
	})).To(Succeed())
	baseFlags := []string{
		"--profile", f.sel.Profile,
		"--endpoint", f.base,
		"--client-dir", callerDir,
		"--credential", credPath,
		"--json",
	}
	runCLI := func(wantCode int, cmd ...string) []byte {
		GinkgoHelper()
		return wCLI(f.w, wantCode, append(cmd, baseFlags...)...)
	}

	// Input guards (exit 2): invalid action, bad revision, missing --confirm, invalid operation-id.
	runCLI(2, "lifecycle", "plan", "--document", docID, "--action", "delete", "--expected-revision", "1")
	runCLI(2, "lifecycle", "plan", "--document", docID, "--action", "archive", "--expected-revision", "0")
	runCLI(2, "lifecycle", "plan", "--document", docID, "--action", "archive", "--expected-revision", "abc")
	runCLI(2, "lifecycle", "plan", "--document", docID, "--action", "archive", "--expected-revision", "1", "--operation-id", "not-a-uuid")
	runCLI(2, "lifecycle", "commit", docID, "--expected-revision", "1") // missing --confirm
	runCLI(2, "lifecycle", "commit", docID, "--expected-revision", "0", "--confirm")
	runCLI(2, "lifecycle", "unknown")

	doc, err := f.store.Document(ctx, docID)
	Expect(err).NotTo(HaveOccurred())
	rev := doc.Revision

	planAndCommit := func(action string) (string, string) {
		GinkgoHelper()
		expectedRev := strconv.FormatInt(rev, 10)
		planOut := runCLI(0, "lifecycle", "plan", "--document", docID, "--action", action, "--expected-revision", expectedRev)
		var planned struct {
			Data struct {
				PlanID           string `json:"plan_id"`
				ExpectedRevision int64  `json:"expected_revision"`
				Result           struct {
					PlanID           string `json:"plan_id"`
					ExpectedRevision int64  `json:"expected_revision"`
				} `json:"result"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(planOut, &planned)).To(Succeed(), string(planOut))
		planID := planned.Data.PlanID
		if planID == "" {
			planID = planned.Data.Result.PlanID
		}
		Expect(planID).NotTo(BeEmpty(), string(planOut))

		showOut := runCLI(0, "lifecycle", "show", planID)
		var shown struct {
			Data struct {
				PlanID string `json:"plan_id"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(showOut, &shown)).To(Succeed(), string(showOut))
		Expect(shown.Data.PlanID).To(Equal(planID))

		commitOut := runCLI(0, "lifecycle", "commit", planID, "--expected-revision", expectedRev, "--confirm")
		var committed struct {
			Data struct {
				Result struct {
					Lifecycle string `json:"lifecycle"`
					Revision  int64  `json:"revision"`
				} `json:"result"`
			} `json:"data"`
		}
		Expect(json.Unmarshal(commitOut, &committed)).To(Succeed(), string(commitOut))
		Expect(committed.Data.Result.Revision).To(BeNumerically(">", rev))
		rev = committed.Data.Result.Revision
		return planID, committed.Data.Result.Lifecycle
	}

	_, lc := planAndCommit("archive")
	Expect(lc).To(Equal("archived"))

	_, lc = planAndCommit("trash")
	Expect(lc).To(Equal("trash"))
	trashOut := runCLI(0, "trash", "list", "--project", projectID, "--limit", "1")
	var trashList struct {
		Data struct {
			Items []struct {
				DocumentID string `json:"document_id"`
				Revision   int64  `json:"revision"`
			} `json:"items"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(trashOut, &trashList)).To(Succeed(), string(trashOut))
	Expect(trashList.Data.Items).To(HaveLen(1))
	Expect(trashList.Data.Items[0].DocumentID).To(Equal(docID))

	_, lc = planAndCommit("restore")
	Expect(lc).To(Equal("archived"))
	_, lc = planAndCommit("trash")
	Expect(lc).To(Equal("trash"))

	opKey, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	purgeRev := strconv.FormatInt(rev, 10)
	purgePlanOut := runCLI(0, "lifecycle", "plan", "--document", docID, "--action", "purge", "--expected-revision", purgeRev, "--operation-id", opKey)
	var purgePlanned struct {
		Data struct {
			Result struct {
				PlanID string `json:"plan_id"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(purgePlanOut, &purgePlanned)).To(Succeed(), string(purgePlanOut))
	Expect(purgePlanned.Data.Result.PlanID).NotTo(BeEmpty())

	purgeCommitOut := runCLI(0, "lifecycle", "commit", purgePlanned.Data.Result.PlanID, "--expected-revision", purgeRev, "--confirm")
	var purgeCommitted struct {
		Data struct {
			Result struct {
				Lifecycle string `json:"lifecycle"`
				JobID     string `json:"job_id"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(purgeCommitOut, &purgeCommitted)).To(Succeed(), string(purgeCommitOut))
	Expect(purgeCommitted.Data.Result.Lifecycle).To(Equal("purged"))
	Expect(purgeCommitted.Data.Result.JobID).NotTo(BeEmpty())
})

var _ = It("T-016-07 retention reconcile-clock CLI enforces confirm and revision guards and dispatches canonical POST", Label("integration"), func() {
	w := newMemWorld()
	var seenMethod, seenPath, seenKey string
	var seenBody map[string]any
	origin := w.RegisterHandler(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		rw.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			switch r.URL.Path {
			case "/api/v1/session":
				_, _ = rw.Write([]byte(`{"data":{"session_id":"s1","principal_id":"p1","library_id":"11111111-1111-4111-8111-111111111111"}}`))
			case "/api/v1/capabilities":
				_, _ = rw.Write([]byte(`{"data":{"library_id":"11111111-1111-4111-8111-111111111111","features":{"retention":true}}}`))
			default:
				rw.WriteHeader(http.StatusNotFound)
				_, _ = rw.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"no prior receipt"}}`))
			}
			return
		}
		seenMethod, seenPath, seenKey = r.Method, r.URL.Path, r.Header.Get("Idempotency-Key")
		_ = json.NewDecoder(r.Body).Decode(&seenBody)
		_, _ = rw.Write([]byte(`{"data":{"reconciled":true,"previous_pause_reason":"clock_anomaly"}}`))
	}))

	callerDir := path.Join(w.MemDir(), "caller")
	Expect(w.fs.MkdirAll(callerDir, 0o700)).To(Succeed())
	credPath := path.Join(callerDir, "credential.json")
	Expect(w.Env().SaveCredential(credPath, client.Credential{
		Endpoint:  origin,
		Profile:   "retention-cli",
		LibraryID: "11111111-1111-4111-8111-111111111111",
		Token:     "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	})).To(Succeed())
	flags := []string{"--profile", "retention-cli", "--endpoint", origin, "--client-dir", callerDir, "--credential", credPath, "--json"}

	for _, bad := range [][]string{
		{"retention", "reconcile-clock", "--expected-config-revision", "3"},
		{"retention", "reconcile-clock", "--confirm"},
		{"retention", "reconcile-clock", "--expected-config-revision", "0", "--confirm"},
		{"retention", "reconcile-clock", "extra", "--expected-config-revision", "3", "--confirm"},
	} {
		wCLI(w, 2, append(bad, flags...)...)
	}
	Expect(seenMethod).To(BeEmpty())

	opID, err := service.NewID()
	Expect(err).NotTo(HaveOccurred())
	wCLI(w, 0, append([]string{
		"retention", "reconcile-clock",
		"--expected-config-revision", "7",
		"--confirm",
		"--operation-id", opID,
	}, flags...)...)
	Expect(seenMethod).To(Equal(http.MethodPost))
	Expect(seenPath).To(Equal("/api/v1/retention/reconcile-clock"))
	Expect(seenKey).To(Equal(opID))
	Expect(seenBody["expected_config_revision"]).To(BeNumerically("==", 7))
	Expect(seenBody["confirmed"]).To(BeTrue())
})
