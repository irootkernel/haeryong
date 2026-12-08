package main

import (
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/testutil/fakeexec"
)

var _ = Describe("Task01102 launcher validation", Label("unit"), func() {
	It("AWCLI01 rejects ignored authoring flags and unknown verbs before profile or journal access", func() {
		for _, args := range [][]string{
			{"authoring", "open", "--name", "ignored"},
			{"authoring", "open", "--document-purpose", "plan"},
			{"authoring", "submit", "--input", "selection.json", "--draft", "ignored"},
			{"authoring", "submit", "--input", "selection.json", "--expected-revision", "1"},
			{"authoring", "unknown"},
			{"authoring", "generate", "--input", "selection.json"},
			{"authoring", "release"},
			{"authoring", "materialize", "--input", "selection.json", "--draft", "candidate"},
		} {
			opt, e := parse(args)
			Expect(e).To(Succeed())
			Expect(validateCommandFlags(opt)).To(HaveOccurred(), "%v", args)
		}
	})
	It("AWCLI02 distinguishes physical standalone and Git roots from fatal discovery without parsing stderr", func() {
		// 1. Standalone directory (not a git repo, valid config).
		wStandalone := newMemWorld()
		standalone := wStandalone.MemDir()
		wStandalone.fs.SetCwd(standalone)
		wStandalone.runner.OnCommand("git", []string{"rev-parse", "--show-toplevel"}, fakeexec.CommandResult{ExitCode: 128}, nil)
		wStandalone.runner.OnCommand("git", []string{"rev-parse", "--absolute-git-dir"}, fakeexec.CommandResult{ExitCode: 128}, nil)
		wStandalone.runner.OnCommand("git", []string{"config", "--list", "--null"}, fakeexec.CommandResult{ExitCode: 0}, nil)
		actual, e := callerCheckout(wStandalone.Context())
		Expect(e).To(Succeed())
		Expect(actual).To(Equal(standalone))

		// 2. Nested directory inside a Git worktree resolves to repository toplevel.
		wRepo := newMemWorld()
		repo := wRepo.MemDir()
		child := path.Join(repo, "nested")
		Expect(wRepo.fs.MkdirAll(child, 0o700)).To(Succeed())
		wRepo.fs.SetCwd(child)
		wRepo.runner.OnCommand("git", []string{"rev-parse", "--show-toplevel"}, fakeexec.CommandResult{Stdout: []byte(repo + "\n")}, nil)
		actual, e = callerCheckout(wRepo.Context())
		Expect(e).To(Succeed())
		Expect(actual).To(Equal(repo))

		// 3. Git-recognized bare repository is refused (never treated as standalone).
		wBare := newMemWorld()
		bare := path.Join(wBare.MemDir(), "bare")
		Expect(wBare.fs.MkdirAll(bare, 0o700)).To(Succeed())
		wBare.fs.SetCwd(bare)
		wBare.runner.OnCommand("git", []string{"rev-parse", "--show-toplevel"}, fakeexec.CommandResult{ExitCode: 128}, nil)
		wBare.runner.OnCommand("git", []string{"rev-parse", "--absolute-git-dir"}, fakeexec.CommandResult{Stdout: []byte(bare + "\n")}, nil)
		_, e = callerCheckout(wBare.Context())
		Expect(e).To(HaveOccurred(), "Git-recognized bare context is not standalone")

		// 4. Fatal Git configuration (exit 128 on git config --list --null) is never standalone.
		wBroken := newMemWorld()
		wBroken.fs.SetCwd(wBroken.MemDir())
		wBroken.runner.OnCommand("git", []string{"rev-parse", "--show-toplevel"}, fakeexec.CommandResult{ExitCode: 128}, nil)
		wBroken.runner.OnCommand("git", []string{"rev-parse", "--absolute-git-dir"}, fakeexec.CommandResult{ExitCode: 128}, nil)
		wBroken.runner.OnCommand("git", []string{"config", "--list", "--null"}, fakeexec.CommandResult{ExitCode: 128}, nil)
		_, e = callerCheckout(wBroken.Context())
		Expect(e).To(HaveOccurred(), "fatal configuration is never a standalone checkout")

		// 5. Broken .git marker in an ancestor directory is never standalone even if git rev-parse fails.
		wMarker := newMemWorld()
		markerRoot := wMarker.MemDir()
		Expect(wMarker.fs.WriteFile(path.Join(markerRoot, ".git"), []byte("gitdir: absent"), 0o600)).To(Succeed())
		wMarker.fs.SetCwd(markerRoot)
		wMarker.runner.OnCommand("git", []string{"rev-parse", "--show-toplevel"}, fakeexec.CommandResult{ExitCode: 128}, nil)
		wMarker.runner.OnCommand("git", []string{"rev-parse", "--absolute-git-dir"}, fakeexec.CommandResult{ExitCode: 128}, nil)
		wMarker.runner.OnCommand("git", []string{"config", "--list", "--null"}, fakeexec.CommandResult{ExitCode: 0}, nil)
		_, e = callerCheckout(wMarker.Context())
		Expect(e).To(HaveOccurred(), "broken .git marker is never standalone")
	})
})
