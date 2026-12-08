package main

import (
	"encoding/json"
	"net/http"
	"net/url"
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	client "haeryong.local/haeryong/internal/adapters/client"
)

var _ = It("TestActualCLISourcesApproveMergesAndKeepsSources", Label("integration"), func() {
	t := GinkgoT()
	f := newSourceCommandFixture(t)
	_, flags := f.w.CallerProfile(f.sel, f.session, f.token, f.base)

	out := wCLI(f.w, 0, append([]string{"projects", "register", "--name", "Approve Project"}, flags...)...)
	var registered struct {
		Data struct {
			Result struct {
				ProjectID string `json:"project_id"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &registered)).NotTo(HaveOccurred(), string(out))
	project := registered.Data.Result.ProjectID

	first := wCLI(f.w, 0, append([]string{"sources", "approve", "--project", project, "--source-id", "95000000-0000-4000-8000-000000000001", "--kind", "git", "--root-path", f.w.MemDir(), "--repo-id", "90000000-0000-4000-8000-000000000001", "--provider-ids", "p1"}, flags...)...)
	var firstOut struct {
		Data struct {
			PlanID string `json:"plan_id"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(first, &firstOut)).NotTo(HaveOccurred(), string(first))
	Expect(firstOut.Data.PlanID).NotTo(BeEmpty())
	wCLI(f.w, 0, append([]string{"sources", "approve", "--project", project, "--source-id", "95000000-0000-4000-8000-000000000001", "--kind", "git", "--root-path", f.w.MemDir(), "--repo-id", "90000000-0000-4000-8000-000000000001", "--provider-ids", "p1", "--confirmed", "--operation-id", "91000000-0000-4000-8000-000000000009"}, flags...)...)

	commitKey := "91000000-0000-4000-8000-000000000010"
	second := wCLI(f.w, 0, append([]string{"sources", "approve", "--project", project, "--source-id", "95000000-0000-4000-8000-000000000002", "--kind", "files", "--root-path", f.w.MemDir(), "--confirmed", "--operation-id", commitKey}, flags...)...)
	Expect(second).To(ContainSubstring("plan_id"))

	var cfg struct {
		Configuration struct {
			Projects map[string]struct {
				Sources []map[string]any `json:"sources"`
			} `json:"projects"`
		} `json:"configuration"`
	}
	Expect(f.ReadConfigurationForTest(t, &cfg)).To(Succeed())
	sources := cfg.Configuration.Projects[project].Sources
	Expect(sources).To(HaveLen(2))
	byID := map[string]map[string]any{}
	for _, source := range sources {
		byID[source["source_id"].(string)] = source
	}
	Expect(byID["95000000-0000-4000-8000-000000000001"]).NotTo(BeNil(), "the first approval survived the second")
	Expect(byID["95000000-0000-4000-8000-000000000001"]["provider_ids"]).To(Equal([]any{"p1"}))
	Expect(byID).To(HaveKey("95000000-0000-4000-8000-000000000002"))
	Expect(byID["95000000-0000-4000-8000-000000000002"]).To(HaveKeyWithValue("repo_id", BeNil()), "files sources send repo_id null")

	wCLI(f.w, 0, append([]string{"sources", "approve", "--project", project, "--source-id", "95000000-0000-4000-8000-000000000002", "--kind", "files", "--root-path", f.w.MemDir()}, flags...)...)
	remap := wCLI(f.w, 0, append([]string{"sources", "approve", "--project", project, "--source-id", "95000000-0000-4000-8000-000000000001", "--kind", "git", "--root-path", f.w.MemDir(), "--repo-id", "90000000-0000-4000-8000-000000000001", "--confirmed", "--operation-id", "91000000-0000-4000-8000-000000000011"}, flags...)...)
	Expect(remap).To(ContainSubstring("plan_id"))
	Expect(f.ReadConfigurationForTest(t, &cfg)).To(Succeed())
	sources = cfg.Configuration.Projects[project].Sources
	Expect(sources).To(HaveLen(2))
	for _, source := range sources {
		if source["source_id"] == "95000000-0000-4000-8000-000000000001" {
			Expect(source["provider_ids"]).To(Equal([]any{"p1"}), "remap keeps unspecified fields")
		}
	}
})

func hostOf(t GinkgoTInterface, base string) string {
	t.Helper()
	parsed, e := url.Parse(base)
	ExpectWithOffset(1, e).NotTo(HaveOccurred())
	return parsed.Host
}

func (e *expectationFixture) runKeyless(t GinkgoTInterface, base string, expectExit int) []byte {
	t.Helper()
	_, _, flags := e.callerRoot(t, base)
	return wCLI(e.f.w, expectExit, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev", "--expected-excerpt-file", e.filePath}, flags...)...)
}

var _ = It("TestActualCLIEvidenceVerifyOmittedKeyRecoversAfterInterrupt", Label("integration"), func() {
	t := GinkgoT()
	e := newExpectationFixture(t)
	proxy := &interruptingProxy{inner: e.f.handler, host: hostOf(t, e.f.base), killPath: "/uploads/", method: http.MethodPut, remaining: 3}
	frontURL := e.f.w.RegisterTransport(proxy)
	e.runKeyless(t, frontURL, 5)
	uploads, verifications := e.counts(t)
	Expect(uploads).To(Equal(1))
	Expect(verifications).To(Equal(0))
	root, _, rerunFlags := e.callerRoot(t, e.f.base)
	out := wCLI(e.f.w, 0, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev", "--expected-excerpt-file", e.filePath}, rerunFlags...)...)
	var verified struct {
		Data struct {
			Result struct {
				Outcome   string `json:"outcome"`
				Operation string `json:"operation_id"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &verified)).NotTo(HaveOccurred(), string(out))
	Expect(verified.Data.Result.Outcome).To(Equal("mismatch"))
	uploads, verifications = e.counts(t)
	Expect(uploads).To(Equal(1), "the rerun reused the staged upload")
	Expect(verifications).To(Equal(1))
	Expect(e.f.w.PendingOperations(root)).To(BeEmpty(), "the pending key is released after completion")
})

var _ = It("TestActualCLIEvidenceVerifyChangedRequestSameKeyRejected", Label("integration"), func() {
	t := GinkgoT()
	e := newExpectationFixture(t)
	_, _, flags := e.callerRoot(t, e.f.base)
	key := "92000000-0000-4000-8000-000000000020"
	wCLI(e.f.w, 0, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev", "--operation-id", key}, flags...)...)
	wCLI(e.f.w, 4, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev", "--expected-sha256", "0000000000000000000000000000000000000000000000000000000000000000", "--operation-id", key}, flags...)...)
	_, verifications := e.counts(t)
	Expect(verifications).To(Equal(1), "no second verification for a changed request")
})

var _ = It("TestActualCLIScopedExpectationStagingWithoutJobRead", Label("integration"), func() {
	t := GinkgoT()
	e := newExpectationFixture(t)
	token := e.f.seedScopedSourceWith(t, e.project, e.version)
	root := path.Join(e.f.w.MemDir(), "caller")
	credPath := path.Join(root, "credential.json")
	raw, _ := json.Marshal(client.Credential{Endpoint: e.f.base, Profile: e.f.sel.Profile, LibraryID: e.f.session.LibraryID, Token: token})
	Expect(e.f.w.fs.MkdirAll(root, 0o700)).To(Succeed())
	Expect(e.f.w.fs.WriteFile(credPath, raw, 0o600)).To(Succeed())
	flags := []string{"--profile", e.f.sel.Profile, "--client-dir", root, "--credential", credPath, "--json"}
	out := wCLI(e.f.w, 0, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev", "--expected-excerpt-file", e.filePath, "--operation-id", "93000000-0000-4000-8000-000000000030"}, flags...)...)
	var verified struct {
		Data struct {
			Result struct {
				Outcome string `json:"outcome"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &verified)).NotTo(HaveOccurred(), string(out))
	Expect(verified.Data.Result.Outcome).To(Equal("mismatch"))
	uploads, _ := e.counts(t)
	Expect(uploads).To(Equal(1))
})
