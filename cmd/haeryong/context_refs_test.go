package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/domain"
	"haeryong.local/haeryong/internal/testutil/fakeexec"
)

var _ = It("T-014-05-06 computes the official vectors and shares only the repo ref across linked worktrees", Label("unit"), func() {
	Expect(gitRef("repo", "/Users/example/src/project/.git")).To(Equal("aq:git:repo:def1d916fe498a7319bc673ab7ab69b8e31e6404cdaa56222bd5ea613a920ac4"))
	Expect(gitRef("worktree", "/Users/example/src/project")).To(Equal("aq:git:worktree:af0505fdc612ecfe26f0a012a3955d641b8851a8f20eec2173e04537937331b1"))

	w := newMemWorld()
	root := w.MemDir()
	mainDir := path.Join(root, "Main")
	linkedDir := path.Join(root, "Linked")
	commonGit := path.Join(mainDir, ".git")
	Expect(w.fs.MkdirAll(commonGit, 0o700)).To(Succeed())
	Expect(w.fs.MkdirAll(linkedDir, 0o700)).To(Succeed())
	linkAlias := path.Join(w.MemDir(), "alias")
	Expect(w.fs.Symlink(root, linkAlias)).To(Succeed())

	w.runner.On(func(spec fakeexec.CommandSpec) bool {
		return spec.Name == "git" && len(spec.Args) >= 2 && spec.Args[0] == "rev-parse"
	}, func(_ context.Context, spec fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
		flag := spec.Args[len(spec.Args)-1]
		switch spec.Dir {
		case mainDir, path.Join(linkAlias, "Main"):
			switch flag {
			case "--is-inside-work-tree":
				return fakeexec.CommandResult{Stdout: []byte("true\n")}, nil
			case "--git-common-dir":
				return fakeexec.CommandResult{Stdout: []byte(commonGit + "\n")}, nil
			case "--show-toplevel":
				return fakeexec.CommandResult{Stdout: []byte(spec.Dir + "\n")}, nil
			}
		case linkedDir:
			switch flag {
			case "--is-inside-work-tree":
				return fakeexec.CommandResult{Stdout: []byte("true\n")}, nil
			case "--git-common-dir":
				return fakeexec.CommandResult{Stdout: []byte(commonGit + "\n")}, nil
			case "--show-toplevel":
				return fakeexec.CommandResult{Stdout: []byte(linkedDir + "\n")}, nil
			}
		case root:
			return fakeexec.CommandResult{
				Stderr:   []byte("fatal: not a git repository (or any of the parent directories): .git\n"),
				ExitCode: 128,
			}, &fakeexec.ExitError{ExitCode: 128, Stderr: []byte("fatal: not a git repository (or any of the parent directories): .git\n")}
		}
		return fakeexec.CommandResult{ExitCode: 128}, &fakeexec.ExitError{ExitCode: 128}
	})
	w.runner.OnCommand("git", []string{"config", "--list", "--null"}, fakeexec.CommandResult{ExitCode: 0}, nil)

	ctx := w.Context()
	repo, err := gitContextRefs(ctx, mainDir)
	Expect(err).NotTo(HaveOccurred())
	worktree, err := gitContextRefs(ctx, linkedDir)
	Expect(err).NotTo(HaveOccurred())
	Expect(repo).To(HaveLen(2))
	Expect(worktree).To(HaveLen(2))
	Expect(worktree[0]).To(Equal(repo[0]))
	Expect(worktree[1]).NotTo(Equal(repo[1]))

	alias, err := gitContextRefs(ctx, path.Join(linkAlias, "Main"))
	Expect(err).NotTo(HaveOccurred())
	Expect(alias).To(Equal(repo))

	outside, err := gitContextRefs(ctx, root)
	Expect(err).NotTo(HaveOccurred())
	Expect(outside).To(Equal(contextrefs.Refs{}))

	Expect(w.fs.WriteFile(path.Join(root, ".git"), []byte("gitdir: absent"), 0o600)).To(Succeed())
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

func (p *contextCapabilityProbe) JSON(_ context.Context, method, target, key string, request, out any) (domain.Response, error) {
	p.requests++
	Expect(method).To(Equal("GET"))
	Expect(target).To(Equal("/api/v1/capabilities"))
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
	filtered := contextrefs.WithoutEnv(os.Environ())
	for _, kv := range filtered {
		Expect(strings.HasPrefix(kv, contextrefs.Env+"=")).To(BeFalse())
	}
	Expect(os.Getenv(contextrefs.Env)).To(Equal("ambient-isolation-marker"))

	w := newMemWorld()
	filePath := path.Join(w.MemDir(), "file")
	Expect(w.fs.WriteFile(filePath, nil, 0o600)).To(Succeed())
	var out, diagnostic bytes.Buffer
	Expect(run(w.Context(), []string{"daemon", "run", "--data-dir", filePath}, &out, &diagnostic)).NotTo(BeZero())
	_, exists := os.LookupEnv(contextrefs.Env)
	Expect(exists).To(BeFalse())
})

var _ = It("T-014-05-03 C2 invalid request-file refs exit 2 before creating pending or lock files", Label("unit"), func() {
	w := newMemWorld()
	const origin = "http://127.0.0.1:9270"
	w.BindHandler(origin, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		Expect(r.Method).To(Equal("GET"))
		rw.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/capabilities":
			_, _ = rw.Write([]byte(`{"data":{"library_id":"fixture-library","unfiled_project_id":"fixture-project","runtime_generation":"fixture-runtime"}}`))
		case "/api/v1/session":
			_, _ = rw.Write([]byte(`{"data":{"library_id":"fixture-library","principal_id":"fixture-owner","scope":{"kind":"owner"}}}`))
		default:
			Fail("unexpected request before request-file validation")
		}
	}))
	root := w.MemDir()
	credential := path.Join(root, "credential.json")
	stateDir := path.Join(root, "new-client-state")
	Expect(w.fs.WriteFile(credential, []byte(`{"endpoint":"http://127.0.0.1:9270","profile":"default","library_id":"fixture-library","token":"`+
		strings.Repeat("a", 64)+`"}`), 0o600)).To(Succeed())
	id := "00000000-0000-0000-0000-000000000001"
	for _, example := range []struct {
		args []string
		body string
	}{
		{[]string{"generate"}, `{"intent":"draft","prompt":"keep bytes","source_selection":{},"context_refs":null}`},
		{[]string{"drafts", "retry", id}, `{"intent":"draft","prompt":"keep bytes","source_selection":{},"context_refs":[1]}`},
		{[]string{"ask", "--version", id}, `{"question":"What changed?","context_refs":["invalid"]}`},
	} {
		reqPath := path.Join(root, "request.json")
		Expect(w.fs.WriteFile(reqPath, []byte(example.body), 0o600)).To(Succeed())
		args := append(example.args, "--request-file", reqPath, "--client-dir", stateDir, "--credential", credential, "--json")
		var out, diag bytes.Buffer
		Expect(run(w.Context(), args, &out, &diag)).To(Equal(2), diag.String())
		Expect(out.String()).To(ContainSubstring("INVALID_INPUT"), diag.String())
		_, err := w.fs.Stat(stateDir)
		Expect(os.IsNotExist(err)).To(BeTrue(), "validation created caller state")
	}
})
