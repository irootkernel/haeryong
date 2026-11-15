package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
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
		cwd, e := os.Getwd()
		Expect(e).To(Succeed())
		DeferCleanup(func() { Expect(os.Chdir(cwd)).To(Succeed()) })
		standalone := GinkgoT().TempDir()
		Expect(os.Chdir(standalone)).To(Succeed())
		actual, e := callerCheckout(context.Background())
		Expect(e).To(Succeed())
		physical, e := filepath.EvalSymlinks(standalone)
		Expect(e).To(Succeed())
		Expect(actual).To(Equal(physical))
		repository := GinkgoT().TempDir()
		command := exec.Command("git", "init", repository)
		Expect(command.Run()).To(Succeed())
		child := filepath.Join(repository, "nested")
		Expect(os.Mkdir(child, 0700)).To(Succeed())
		Expect(os.Chdir(child)).To(Succeed())
		actual, e = callerCheckout(context.Background())
		Expect(e).To(Succeed())
		physical, e = filepath.EvalSymlinks(repository)
		Expect(e).To(Succeed())
		Expect(actual).To(Equal(physical))
		bare := filepath.Join(GinkgoT().TempDir(), "bare")
		Expect(exec.Command("git", "init", "--bare", bare).Run()).To(Succeed())
		Expect(os.Chdir(bare)).To(Succeed())
		probe := exec.Command("git", "rev-parse", "--absolute-git-dir")
		Expect(probe.Run()).To(Succeed())
		_, e = callerCheckout(context.Background())
		Expect(e).To(HaveOccurred(), "Git-recognized bare context is not standalone")
		Expect(os.Chdir(child)).To(Succeed())
		// This is Git's real fatal128, with no local/global host configuration edit.
		invalidConfig := filepath.Join(GinkgoT().TempDir(), "invalid.gitconfig")
		Expect(os.WriteFile(invalidConfig, []byte("[broken"), 0600)).To(Succeed())
		GinkgoT().Setenv("GIT_CONFIG_GLOBAL", invalidConfig)
		_, e = callerCheckout(context.Background())
		Expect(e).To(HaveOccurred(), "fatal configuration is never a standalone checkout")
	})
})
