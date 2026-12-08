package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"path"
	"strings"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	client "haeryong.local/haeryong/internal/adapters/client"
	appsource "haeryong.local/haeryong/internal/application/source"
	"haeryong.local/haeryong/internal/application/storage"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/memnet"
)

// G1(a): a definitive failure releases the automatic pending key after it is
// emitted, so the same command run again is a new operation.
var _ = It("TestActualCLIVerifyDefinitiveFailureReleasesPendingKey", Label("integration"), func() {
	t := GinkgoT()
	e := newExpectationFixture(t)
	root, _, flags := e.callerRoot(t, e.f.base)
	// An unknown version fails definitively (404, exit 3) on one route.
	failing := append([]string{"evidence", "verify", "--version", "00000000-0000-4000-8000-0000000000ff", "--evidence", "ev"}, flags...)
	first := failedOperation(t, wCLI(e.f.w, 3, failing...))
	Expect(e.f.w.PendingOperations(root)).To(BeEmpty(), "the definitive failure released its pending key")
	second := failedOperation(t, wCLI(e.f.w, 3, failing...))
	Expect(second).NotTo(Equal(first), "the same command is a new operation, not a replay of the old failure")
	Expect(e.f.w.PendingOperations(root)).To(BeEmpty())
})

// E1/G1(a): a lost response is not a definitive failure: the automatic
// pending key survives and the rerun without --operation-id completes the
// same operation (the server already applied it once).
var _ = It("TestActualCLIVerifyLostResponseKeepsPendingKey", Label("integration"), func() {
	t := GinkgoT()
	e := newExpectationFixture(t)
	proxy := &faultProxy{inner: e.f.handler, host: hostOf(t, e.f.base), method: http.MethodPost, path: "/source-evidence-verifications", drop: true}
	frontURL := e.f.w.RegisterTransport(proxy)
	root, _, proxyFlags := e.callerRoot(t, frontURL)
	wCLI(e.f.w, 5, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev"}, proxyFlags...)...)
	pending := e.f.w.PendingOperations(root)
	Expect(pending).To(HaveLen(1), "the uncertain outcome keeps the pending key")
	_, verifications := e.counts(t)
	Expect(verifications).To(Equal(1), "the server applied the request before its response was lost")
	_, _, flags := e.callerRoot(t, e.f.base)
	out := wCLI(e.f.w, 0, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev"}, flags...)...)
	var verified struct {
		Data struct {
			OperationID string `json:"operation_id"`
			Result      struct {
				Outcome string `json:"outcome"`
			} `json:"result"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &verified)).NotTo(HaveOccurred(), string(out))
	Expect(verified.Data.OperationID).To(Equal(pending[0]), "the rerun resumed the same operation")
	Expect(verified.Data.Result.Outcome).To(Equal("captured"))
	_, verifications = e.counts(t)
	Expect(verifications).To(Equal(1), "no second verification")
	Expect(e.f.w.PendingOperations(root)).To(BeEmpty(), "released after the result was emitted")
})

// E1/G1(a): a 5xx answer may leave an accepted receipt behind, so it is not
// definitive: the automatic key survives and the rerun completes the same
// operation.
var _ = It("TestActualCLIVerifyServerErrorKeepsPendingKey", Label("integration"), func() {
	t := GinkgoT()
	e := newExpectationFixture(t)
	proxy := &faultProxy{inner: e.f.handler, host: hostOf(t, e.f.base), method: http.MethodPost, path: "/source-evidence-verifications", status: http.StatusServiceUnavailable}
	frontURL := e.f.w.RegisterTransport(proxy)
	root, _, proxyFlags := e.callerRoot(t, frontURL)
	wCLI(e.f.w, 5, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev"}, proxyFlags...)...)
	pending := e.f.w.PendingOperations(root)
	Expect(pending).To(HaveLen(1), "a 5xx answer keeps the pending key")
	_, _, flags := e.callerRoot(t, e.f.base)
	out := wCLI(e.f.w, 0, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev"}, flags...)...)
	var verified struct {
		Data struct {
			OperationID string `json:"operation_id"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &verified)).NotTo(HaveOccurred(), string(out))
	Expect(verified.Data.OperationID).To(Equal(pending[0]), "the rerun resumed the same operation")
	_, verifications := e.counts(t)
	Expect(verifications).To(Equal(1))
	Expect(e.f.w.PendingOperations(root)).To(BeEmpty())
})

// G1(b): a completed staging is reused only for the same large expectation.
var _ = It("TestActualCLIChangedLargeExpectationFileRejected", Label("integration"), func() {
	t := GinkgoT()
	e := newExpectationFixture(t)
	_, _, flags := e.callerRoot(t, e.f.base)
	verify := append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev", "--expected-excerpt-file", e.filePath, "--operation-id", e.key}, flags...)
	wCLI(e.f.w, 0, verify...)
	changed := "func main() {}\n" + strings.Repeat("// CHANGED padding line for the fingerprint test\n", 1600)
	Expect(len(changed)).To(BeNumerically(">", appsource.MaxInlineExcerpt))
	Expect(e.f.w.fs.WriteFile(e.filePath, []byte(changed), 0o600)).To(Succeed())
	wCLI(e.f.w, 4, verify...)
	uploads, verifications := e.counts(t)
	Expect(uploads).To(Equal(1), "no second upload for the changed input")
	Expect(verifications).To(Equal(1), "no second verification for the changed input")
})

// G1(b): an interrupted staging resumes only for the same large expectation.
var _ = It("TestActualCLIChangedExpectationAfterInterruptedStagingRejected", Label("integration"), func() {
	t := GinkgoT()
	e := newExpectationFixture(t)
	proxy := &interruptingProxy{inner: e.f.handler, host: hostOf(t, e.f.base), killPath: "/uploads/", method: http.MethodPut, remaining: 3}
	frontURL := e.f.w.RegisterTransport(proxy)
	e.runAgainst(t, frontURL, 5)
	uploads, verifications := e.counts(t)
	Expect(uploads).To(Equal(1), "the upload exists with no accepted bytes")
	Expect(verifications).To(Equal(0))
	changed := "func main() {}\n" + strings.Repeat("// CHANGED padding line for the fingerprint test\n", 1600)
	Expect(len(changed)).To(BeNumerically(">", appsource.MaxInlineExcerpt))
	Expect(e.f.w.fs.WriteFile(e.filePath, []byte(changed), 0o600)).To(Succeed())
	_, _, flags := e.callerRoot(t, e.f.base)
	wCLI(e.f.w, 4, append([]string{"evidence", "verify", "--version", e.version, "--evidence", "ev", "--expected-excerpt-file", e.filePath, "--operation-id", e.key}, flags...)...)
	uploads, verifications = e.counts(t)
	Expect(uploads).To(Equal(1), "the interrupted staging was not continued with other bytes")
	Expect(verifications).To(Equal(0))
})

// G7: the server applies the commit but its response is lost.
var _ = It("TestActualCLISourcesApproveLostCommitResponseResumes", Label("integration"), func() {
	t := GinkgoT()
	f := newSourceCommandFixture(t)
	root := path.Join(f.w.MemDir(), "caller")
	Expect(f.w.fs.MkdirAll(root, 0o700)).To(Succeed())
	flags := f.sharedCaller(t, root, f.base)
	project := registerProject(t, f.w, flags, "Lost Commit Project")
	proxy := &faultProxy{inner: f.handler, host: hostOf(t, f.base), method: http.MethodPost, path: "/commit", drop: true}
	frontURL := f.w.RegisterTransport(proxy)
	sourceRoot := f.w.MemDir()
	approve := []string{"sources", "approve", "--project", project, "--source-id", "9b000000-0000-4000-8000-000000000001", "--kind", "files", "--root-path", sourceRoot, "--confirmed"}
	before := configRevision(t, f)
	wCLI(f.w, 5, append(approve, f.sharedCaller(t, root, frontURL)...)...)
	Expect(configRevision(t, f)).To(Equal(before+1), "the commit was applied; only its response was lost")
	planID := proxy.planID(t)
	Expect(f.w.PendingOperations(root)).To(HaveLen(1), "the uncertain commit keeps the preparation key")

	changed := []string{"sources", "approve", "--project", project, "--source-id", "9b000000-0000-4000-8000-000000000001", "--kind", "files", "--root-path", f.w.MemDir(), "--confirmed"}
	wCLI(f.w, 4, append(changed, flags...)...)
	Expect(configRevision(t, f)).To(Equal(before + 1))

	out := wCLI(f.w, 0, append(approve, flags...)...)
	var committed struct {
		Data struct {
			PlanID      string `json:"plan_id"`
			OperationID string `json:"operation_id"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &committed)).NotTo(HaveOccurred(), string(out))
	Expect(committed.Data.PlanID).To(Equal(planID), "the rerun reused the journaled plan")
	Expect(committed.Data.OperationID).To(Equal(planID), "the commit uses the plan's natural identity")
	Expect(configRevision(t, f)).To(Equal(before+1), "exactly one committed change")
	sources := projectSources(t, f, project)
	Expect(sources).To(HaveLen(1))
	Expect(sources[0]["root_path"]).To(Equal(sourceRoot))
	Expect(f.w.PendingOperations(root)).To(BeEmpty(), "released after the result was emitted")
})

// G7: a definitive commit failure releases the preparation key after it is
// emitted, so the next run builds a fresh plan.
var _ = It("TestActualCLISourcesApproveDefinitiveCommitFailureReleasesPlan", Label("integration"), func() {
	t := GinkgoT()
	f := newSourceCommandFixture(t)
	root := path.Join(f.w.MemDir(), "caller")
	Expect(f.w.fs.MkdirAll(root, 0o700)).To(Succeed())
	flags := f.sharedCaller(t, root, f.base)
	project := registerProject(t, f.w, flags, "Stale Plan Project")
	proxy := &faultProxy{inner: f.handler, host: hostOf(t, f.base), method: http.MethodPost, path: "/commit", before: func() { bumpConfiguration(t, f) }}
	frontURL := f.w.RegisterTransport(proxy)
	approve := []string{"sources", "approve", "--project", project, "--source-id", "9b000000-0000-4000-8000-000000000002", "--kind", "files", "--root-path", f.w.MemDir(), "--confirmed"}
	wCLI(f.w, 4, append(approve, f.sharedCaller(t, root, frontURL)...)...)
	stale := proxy.planID(t)
	Expect(f.w.PendingOperations(root)).To(BeEmpty(), "the definitive failure released the preparation key")
	out := wCLI(f.w, 0, append(approve, flags...)...)
	var committed struct {
		Data struct {
			PlanID string `json:"plan_id"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(out, &committed)).NotTo(HaveOccurred(), string(out))
	Expect(committed.Data.PlanID).NotTo(Equal(stale), "a fresh plan against the current configuration")
	Expect(projectSources(t, f, project)).To(HaveLen(1))
})

// G7: an explicit --operation-id fixes the whole approval.
var _ = It("TestActualCLISourcesApproveExplicitKeyReplaysAfterCompletion", Label("integration"), func() {
	t := GinkgoT()
	f := newSourceCommandFixture(t)
	_, flags := f.w.CallerProfile(f.sel, f.session, f.token, f.base)
	project := registerProject(t, f.w, flags, "Explicit Key Project")
	sourceRoot := f.w.MemDir()
	approve := append([]string{"sources", "approve", "--project", project, "--source-id", "9d000000-0000-4000-8000-000000000001", "--kind", "files", "--root-path", sourceRoot, "--confirmed", "--operation-id", "9d000000-0000-4000-8000-0000000000aa"}, flags...)
	var first, again struct {
		Data struct {
			PlanID      string `json:"plan_id"`
			OperationID string `json:"operation_id"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(wCLI(f.w, 0, approve...), &first)).To(Succeed())
	Expect(first.Data.OperationID).To(Equal("9d000000-0000-4000-8000-0000000000aa"))
	revision := configRevision(t, f)
	Expect(json.Unmarshal(wCLI(f.w, 0, approve...), &again)).To(Succeed(), "the identical rerun replays")
	Expect(again.Data.PlanID).To(Equal(first.Data.PlanID), "no new plan")
	Expect(again.Data.OperationID).To(Equal(first.Data.OperationID))
	Expect(configRevision(t, f)).To(Equal(revision), "nothing committed twice")
	wCLI(f.w, 4, append([]string{"sources", "approve", "--project", project, "--source-id", "9d000000-0000-4000-8000-000000000001", "--kind", "files", "--root-path", f.w.MemDir(), "--confirmed", "--operation-id", "9d000000-0000-4000-8000-0000000000aa"}, flags...)...)
	Expect(configRevision(t, f)).To(Equal(revision))
	Expect(projectSources(t, f, project)).To(HaveLen(1))
})

// G7: a preview is committed later through --plan-id.
var _ = It("TestActualCLISourcesApprovePreviewPlanIdAndApprovalsInARow", Label("integration"), func() {
	t := GinkgoT()
	f := newSourceCommandFixture(t)
	_, flags := f.w.CallerProfile(f.sel, f.session, f.token, f.base)
	project := registerProject(t, f.w, flags, "Journal Project")
	preview := wCLI(f.w, 0, append([]string{"sources", "approve", "--project", project, "--source-id", "9a000000-0000-4000-8000-000000000001", "--kind", "files", "--root-path", f.w.MemDir()}, flags...)...)
	var planOut struct {
		Data struct {
			PlanID string `json:"plan_id"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(preview, &planOut)).NotTo(HaveOccurred(), string(preview))
	Expect(planOut.Data.PlanID).NotTo(BeEmpty())
	Expect(projectSources(t, f, project)).To(BeEmpty(), "a preview never commits")
	commitPlan := append([]string{"sources", "approve", "--project", project, "--plan-id", planOut.Data.PlanID, "--confirmed"}, flags...)
	var committed struct {
		Data struct {
			PlanID      string `json:"plan_id"`
			OperationID string `json:"operation_id"`
		} `json:"data"`
	}
	Expect(json.Unmarshal(wCLI(f.w, 0, commitPlan...), &committed)).To(Succeed())
	Expect(committed.Data.PlanID).To(Equal(planOut.Data.PlanID))
	Expect(committed.Data.OperationID).To(Equal(planOut.Data.PlanID))
	revision := configRevision(t, f)
	Expect(json.Unmarshal(wCLI(f.w, 0, commitPlan...), &committed)).To(Succeed(), "the recorded preview replays")
	Expect(committed.Data.OperationID).To(Equal(planOut.Data.PlanID))
	Expect(configRevision(t, f)).To(Equal(revision), "a replay commits nothing new")

	for _, id := range []string{"9a000000-0000-4000-8000-000000000002", "9a000000-0000-4000-8000-000000000003"} {
		wCLI(f.w, 0, append([]string{"sources", "approve", "--project", project, "--source-id", id, "--kind", "files", "--root-path", f.w.MemDir(), "--confirmed"}, flags...)...)
	}
	Expect(projectSources(t, f, project)).To(HaveLen(3))
})

// G7(e): an invalid retention mode fails before any request.
var _ = It("TestActualCLISourcesApproveRejectsInvalidRetentionMode", Label("integration"), func() {
	t := GinkgoT()
	f := newSourceCommandFixture(t)
	proxy := &faultProxy{inner: f.handler, host: hostOf(t, f.base)}
	frontURL := f.w.RegisterTransport(proxy)
	_, flags := f.w.CallerProfile(f.sel, f.session, f.token, frontURL)
	wCLI(f.w, 2, append([]string{"sources", "approve", "--project", "9c000000-0000-4000-8000-000000000001", "--source-id", "9c000000-0000-4000-8000-000000000002", "--kind", "files", "--root-path", f.w.MemDir(), "--retention-mode", "forever", "--confirmed"}, flags...)...)
	Expect(proxy.paths()).NotTo(ContainElement(HavePrefix("/api/v1/configuration")))
	Expect(proxy.paths()).To(ContainElement("/api/v1/capabilities"), "the request path was observed")
})

// faultProxy forwards CLI requests to the fixture handler in memory via memnet,
// recording paths and responses and injecting deterministic faults with zero TCP sockets.
type faultProxy struct {
	inner  http.Handler
	host   string
	method string
	path   string
	drop   bool
	status int
	before func()

	mu        sync.Mutex
	received  []string
	responses []recordedResponse
}

type recordedResponse struct {
	method, path string
	body         []byte
}

func (p *faultProxy) RoundTrip(r *http.Request) (*http.Response, error) {
	clone := r.Clone(r.Context())
	if p.host != "" {
		clone.Host = p.host
		clone.URL.Host = p.host
	}
	matched := p.path != "" && r.Method == p.method && strings.Contains(r.URL.Path, p.path)
	p.mu.Lock()
	p.received = append(p.received, r.URL.Path)
	before := p.before
	if matched {
		p.before = nil
	}
	p.mu.Unlock()
	if matched && before != nil {
		before()
	}
	if matched && p.status != 0 {
		body := `{"error":{"code":"SERVICE_RECOVERING","message":"Service Unavailable","retryable":true,"details":{}},"request_id":"fault-proxy"}`
		return &http.Response{
			StatusCode: p.status,
			Status:     http.StatusText(p.status),
			Header:     http.Header{"Content-Type": []string{"application/json; charset=utf-8"}},
			Body:       io.NopCloser(strings.NewReader(body)),
			Request:    r,
		}, nil
	}
	resp, err := memnet.HandlerRoundTripper(p.inner).RoundTrip(clone)
	if err != nil {
		return nil, err
	}
	bodyBytes, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	p.responses = append(p.responses, recordedResponse{method: r.Method, path: r.URL.Path, body: bodyBytes})
	p.mu.Unlock()
	if matched && p.drop {
		return nil, io.ErrUnexpectedEOF
	}
	resp.Body = io.NopCloser(bytes.NewReader(bodyBytes))
	return resp, nil
}

func (p *faultProxy) paths() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string{}, p.received...)
}

func (p *faultProxy) planID(t GinkgoTInterface) string {
	t.Helper()
	p.mu.Lock()
	defer p.mu.Unlock()
	ids := map[string]bool{}
	for _, response := range p.responses {
		if response.method != http.MethodPost || response.path != "/api/v1/configuration/plans" {
			continue
		}
		var body struct {
			Data struct {
				PlanID string `json:"plan_id"`
			} `json:"data"`
		}
		ExpectWithOffset(1, json.Unmarshal(response.body, &body)).To(Succeed())
		ids[body.Data.PlanID] = true
	}
	ExpectWithOffset(1, ids).To(HaveLen(1), "exactly one plan went through the proxy")
	for id := range ids {
		return id
	}
	return ""
}

func (f *sourceCommandFixture) sharedCaller(t GinkgoTInterface, root, base string) []string {
	t.Helper()
	credential := path.Join(root, "credential-"+strings.NewReplacer(":", "-", "/", "-").Replace(hostOf(t, base))+".json")
	raw, err := json.Marshal(client.Credential{Endpoint: base, Profile: f.sel.Profile, LibraryID: f.session.LibraryID, Token: f.token})
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	ExpectWithOffset(1, f.w.fs.WriteFile(credential, raw, 0o600)).To(Succeed())
	return []string{"--profile", f.sel.Profile, "--client-dir", root, "--credential", credential, "--json"}
}

func registerProject(t GinkgoTInterface, w *memWorld, flags []string, name string) string {
	t.Helper()
	out := wCLI(w, 0, append([]string{"projects", "register", "--name", name}, flags...)...)
	var registered struct {
		Data struct {
			Result struct {
				ProjectID string `json:"project_id"`
			} `json:"result"`
		} `json:"data"`
	}
	ExpectWithOffset(1, json.Unmarshal(out, &registered)).To(Succeed(), string(out))
	ExpectWithOffset(1, registered.Data.Result.ProjectID).NotTo(BeEmpty())
	return registered.Data.Result.ProjectID
}

func configRevision(t GinkgoTInterface, f sourceCommandFixture) int64 {
	t.Helper()
	configuration, err := f.store.Configuration(context.Background())
	ExpectWithOffset(1, err).NotTo(HaveOccurred())
	return configuration.Revision
}

func bumpConfiguration(t GinkgoTInterface, f sourceCommandFixture) {
	t.Helper()
	ExpectWithOffset(1, f.store.Write(context.Background(), func(tx storage.WriteTx) error {
		current, err := tx.Configuration()
		if err != nil {
			return err
		}
		return tx.SetConfiguration(domain.Configuration{Revision: current.Revision, Value: current.Value, Actor: "fixture"}, current.Revision)
	})).To(Succeed())
}

func projectSources(t GinkgoTInterface, f sourceCommandFixture, project string) []map[string]any {
	t.Helper()
	var cfg struct {
		Configuration struct {
			Projects map[string]struct {
				Sources []map[string]any `json:"sources"`
			} `json:"projects"`
		} `json:"configuration"`
	}
	ExpectWithOffset(1, f.ReadConfigurationForTest(t, &cfg)).To(Succeed())
	return cfg.Configuration.Projects[project].Sources
}

func failedOperation(t GinkgoTInterface, out []byte) string {
	t.Helper()
	var failure struct {
		Data struct {
			OperationID string `json:"operation_id"`
		} `json:"data"`
	}
	ExpectWithOffset(1, json.Unmarshal(out, &failure)).To(Succeed(), string(out))
	ExpectWithOffset(1, failure.Data.OperationID).NotTo(BeEmpty(), string(out))
	return failure.Data.OperationID
}
