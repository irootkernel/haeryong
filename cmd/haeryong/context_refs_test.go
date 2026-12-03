package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
)

var _ = It("T-014-05-06 computes the official vectors and shares only the repo ref across linked worktrees", Label("unit"), func() {
	Expect(gitRef("repo", "/Users/example/src/project/.git")).To(Equal("aq:git:repo:def1d916fe498a7319bc673ab7ab69b8e31e6404cdaa56222bd5ea613a920ac4"))
	Expect(gitRef("worktree", "/Users/example/src/project")).To(Equal("aq:git:worktree:af0505fdc612ecfe26f0a012a3955d641b8851a8f20eec2173e04537937331b1"))
	root := GinkgoT().TempDir()
	main, linked := filepath.Join(root, "Main"), filepath.Join(root, "Linked")
	Expect(os.Mkdir(main, 0700)).To(Succeed())
	git := func(args ...string) {
		command := exec.Command("git", args...)
		command.Dir = main
		command.Env = append(contextrefs.WithoutEnv(command.Environ()), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := command.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), "%s", out)
	}
	git("init", "-q")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "-c", "commit.gpgsign=false", "commit", "-qm", "fixture", "--allow-empty")
	git("worktree", "add", "-qb", "linked", linked)
	ctx := context.Background()
	repo, err := gitContextRefs(ctx, main)
	Expect(err).NotTo(HaveOccurred())
	worktree, err := gitContextRefs(ctx, linked)
	Expect(err).NotTo(HaveOccurred())
	Expect(repo).To(HaveLen(2))
	Expect(worktree).To(HaveLen(2))
	Expect(worktree[0]).To(Equal(repo[0]))
	Expect(worktree[1]).NotTo(Equal(repo[1]))
	link := filepath.Join(GinkgoT().TempDir(), "alias")
	Expect(os.Symlink(root, link)).To(Succeed())
	alias, err := gitContextRefs(ctx, filepath.Join(link, "Main"))
	Expect(err).NotTo(HaveOccurred())
	Expect(alias).To(Equal(repo))
	outside, err := gitContextRefs(ctx, root)
	Expect(err).NotTo(HaveOccurred())
	Expect(outside).To(Equal(contextrefs.Refs{}))
	Expect(os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: absent"), 0600)).To(Succeed())
	_, err = gitContextRefs(ctx, root)
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).NotTo(ContainSubstring(root))
})

var _ = It("T-014-05-03 bounds ambient values and emits one diagnostic per invocation", Label("unit"), func() {
	valid := "aq:gul:session:one"
	for _, value := range []string{
		"", "[]", "{", "\xff", strings.Repeat(" ", 4097), `{"v":1.0,"refs":[]}`, `{"v":2,"refs":[]}`, `{"v":1}`, `{"v":1,"refs":null}`,
	} {
		refs, ignored := contextrefs.Ambient(contextrefs.Refs{valid}, value, true)
		Expect(ignored).To(BeTrue())
		Expect(refs).To(Equal(contextrefs.Refs{valid}))
	}
	var calls int
	ctx := context.WithValue(context.Background(), contextRefWarningKey{}, func() { calls++ })
	ctx = context.WithValue(ctx, contextRefOptionsKey{}, contextrefs.Refs{valid, valid})
	GinkgoT().Setenv(contextrefs.Env, `{"v":1,"refs":["aq:gul:session:one",null,9,"aq:gaori:run:two"]}`)
	refs, ambient, err := cliContextRefs(ctx, contextrefs.Refs{"aq:haeryong:job:file"})
	Expect(err).NotTo(HaveOccurred())
	Expect(ambient).To(BeFalse())
	Expect(refs).To(Equal(contextrefs.Refs{valid, "aq:haeryong:job:file", "aq:gaori:run:two"}))
	Expect(calls).To(Equal(1))
	_, _, err = cliContextRefs(ctx, make(contextrefs.Refs, 15))
	Expect(err).To(HaveOccurred())

	var out, diagnostic bytes.Buffer
	Expect(run(context.Background(), []string{"--json", "import", "fixture", "--context-ref", "bad"}, &out, &diagnostic)).To(Equal(2))
	Expect(out.String()).NotTo(ContainSubstring("fixture"))
})

type contextCapabilityProbe struct {
	advertised bool
	requests   int
}

func (p *contextCapabilityProbe) JSON(_ context.Context, method, path, key string, request, out any) (domain.Response, error) {
	p.requests++
	Expect(method).To(Equal("GET"))
	Expect(path).To(Equal("/api/v1/capabilities"))
	Expect(key).To(BeEmpty())
	Expect(request).To(BeNil())
	raw, err := json.Marshal(map[string]any{"features": map[string]bool{"context_refs": p.advertised}})
	Expect(err).NotTo(HaveOccurred())
	return domain.Response{}, json.Unmarshal(raw, out)
}

var _ = It("T-014-05-02 capability-gates request files and frozen explicit or ambient bodies", Label("unit"), func() {
	api := &contextCapabilityProbe{}
	ctx := context.Background()
	raw := []byte(`{"prompt":"exact","context_refs":["aq:gul:session:one"]}`)
	_, _, err := prepareContextBody(ctx, api, raw)
	Expect(err).To(MatchError("server does not support context_refs"))
	Expect(err.(commandError).code).To(Equal(2))
	saved, err := gateContextBody(ctx, api, raw, true)
	Expect(err).NotTo(HaveOccurred())
	Expect(saved).To(MatchJSON(`{"prompt":"exact"}`))
	api.advertised = true
	saved, err = gateContextBody(ctx, api, raw, false)
	Expect(err).NotTo(HaveOccurred())
	Expect(saved).To(MatchJSON(raw))
	Expect(api.requests).To(Equal(3))
})

var _ = It("T-014-05-04 daemon entry clears context without inheriting attribution in a helper", Label("unit"), func() {
	GinkgoT().Setenv(contextrefs.Env, "ambient-isolation-marker")
	child := exec.Command("/usr/bin/env")
	child.Env = contextrefs.WithoutEnv(child.Environ())
	env, err := child.Output()
	Expect(err).NotTo(HaveOccurred())
	Expect(strings.Contains(string(env), contextrefs.Env+"=")).To(BeFalse())
	Expect(os.Getenv(contextrefs.Env)).To(Equal("ambient-isolation-marker"))
	var out, diagnostic bytes.Buffer
	// The profile path is a file, so the daemon cannot reach either listener.
	path := filepath.Join(GinkgoT().TempDir(), "file")
	Expect(os.WriteFile(path, nil, 0600)).To(Succeed())
	Expect(run(context.Background(), []string{"daemon", "run", "--data-dir", path}, &out, &diagnostic)).NotTo(BeZero())
	_, exists := os.LookupEnv(contextrefs.Env)
	Expect(exists).To(BeFalse())
})

type requestFileIdentityTransport struct{}

func (requestFileIdentityTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	Expect(r.Method).To(Equal("GET"))
	var body string
	switch r.URL.Path {
	case "/api/v1/capabilities":
		body = `{"data":{"library_id":"fixture-library","unfiled_project_id":"fixture-project","runtime_generation":"fixture-runtime"}}`
	case "/api/v1/session":
		body = `{"data":{"library_id":"fixture-library","principal_id":"fixture-owner","scope":{"kind":"owner"}}}`
	default:
		Fail("unexpected request before request-file validation")
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
}

var _ = It("T-014-05-03 C2 invalid request-file refs exit 2 before creating pending or lock files", Label("unit"), func() {
	previous := http.DefaultTransport
	http.DefaultTransport = requestFileIdentityTransport{}
	DeferCleanup(func() { http.DefaultTransport = previous })
	root := GinkgoT().TempDir()
	credential := filepath.Join(root, "credential.json")
	state := filepath.Join(root, "new-client-state")
	Expect(os.WriteFile(credential, []byte(`{"endpoint":"http://127.0.0.1:9270","profile":"default","library_id":"fixture-library","token":"`+
		strings.Repeat("a", 64)+`"}`), 0600)).To(Succeed())
	id := "00000000-0000-0000-0000-000000000001"
	for _, example := range []struct {
		args []string
		body string
	}{
		{[]string{"generate"}, `{"intent":"draft","prompt":"keep bytes","source_selection":{},"context_refs":null}`},
		{[]string{"drafts", "retry", id}, `{"intent":"draft","prompt":"keep bytes","source_selection":{},"context_refs":[1]}`},
		{[]string{"ask", "--version", id}, `{"question":"What changed?","context_refs":["invalid"]}`},
	} {
		path := filepath.Join(root, "request.json")
		Expect(os.WriteFile(path, []byte(example.body), 0600)).To(Succeed())
		var out, diagnostic bytes.Buffer
		args := append(example.args, "--request-file", path, "--client-dir", state, "--credential", credential, "--json")
		Expect(run(context.Background(), args, &out, &diagnostic)).To(Equal(2), diagnostic.String())
		Expect(out.String()).To(ContainSubstring("INVALID_INPUT"))
		_, err := os.Stat(state)
		Expect(os.IsNotExist(err)).To(BeTrue(), "validation created caller state")
	}
})
