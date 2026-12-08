package fakeexec_test

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/testutil/fakeexec"
)

var _ = Describe("fakeexec", Label("unit"), func() {
	It("matches canned commands, inspects env, records calls, and returns ExitError without spawning OS processes", func() {
		runner := fakeexec.NewFakeRunner()
		runner.OnCommand("git", []string{"rev-parse"}, fakeexec.CommandResult{
			Stdout: []byte("0123456789abcdef0123456789abcdef01234567\n"),
		}, nil)
		runner.OnCommand("git", []string{"cat-file", "-e"}, fakeexec.CommandResult{
			ExitCode: 1,
			Stderr:   []byte("fatal: Not a valid object name"),
		}, nil)

		res, err := runner.Run(context.Background(), fakeexec.CommandSpec{
			Name: "/usr/bin/git",
			Args: []string{"rev-parse", "HEAD"},
			Dir:  "/repo",
			Env:  []string{"GIT_TERMINAL_PROMPT=0", "GIT_NO_LAZY_FETCH=1"},
		})
		Expect(err).NotTo(HaveOccurred())
		Expect(string(res.Stdout)).To(Equal("0123456789abcdef0123456789abcdef01234567\n"))

		_, err = runner.Run(context.Background(), fakeexec.CommandSpec{
			Name: "git",
			Args: []string{"cat-file", "-e", "deadbeef"},
		})
		var exitErr *fakeexec.ExitError
		Expect(errors.As(err, &exitErr)).To(BeTrue())
		Expect(exitErr.Exited()).To(BeTrue())
		Expect(exitErr.Code()).To(Equal(1))

		Expect(runner.CallCount()).To(Equal(2))
		calls := runner.Calls()
		Expect(calls[0].Mode).To(Equal("run"))
		val, ok := fakeexec.EnvValue(calls[0].Spec, "GIT_TERMINAL_PROMPT")
		Expect(ok).To(BeTrue())
		Expect(val).To(Equal("0"))

		// Unexpected command returns an explicit error.
		_, err = runner.Run(context.Background(), fakeexec.CommandSpec{Name: "unknown"})
		Expect(err).To(MatchError(ContainSubstring("unexpected command")))

		runner.Reset()
		Expect(runner.CallCount()).To(Equal(0))
	})

	It("supports streaming interactive FakeProcess, context cancellation, and Kill simulation", func() {
		runner := fakeexec.NewFakeRunner()
		runner.OnStart(func(spec fakeexec.CommandSpec) bool {
			return spec.Name == "codex"
		}, func(ctx context.Context, _ fakeexec.CommandSpec) (fakeexec.Process, error) {
			return fakeexec.NewFakeProcess(ctx, 4242, func(ctx context.Context, stdin io.Reader, stdout, stderr io.Writer) error {
				_, _ = io.WriteString(stderr, "warn: ready\n")
				scanner := bufio.NewScanner(stdin)
				for scanner.Scan() {
					line := scanner.Text()
					if line == "ping" {
						_, _ = io.WriteString(stdout, "pong\n")
					}
					if line == "block" {
						<-ctx.Done()
						return ctx.Err()
					}
				}
				return nil
			}), nil
		})

		proc, err := runner.Start(context.Background(), fakeexec.CommandSpec{Name: "codex", Args: []string{"app-server", "--stdio"}})
		Expect(err).NotTo(HaveOccurred())
		Expect(proc.PID()).To(Equal(4242))

		stderrDone := make(chan string, 1)
		go func() {
			raw, _ := io.ReadAll(proc.Stderr())
			stderrDone <- string(raw)
		}()

		_, err = io.WriteString(proc.Stdin(), "ping\n")
		Expect(err).NotTo(HaveOccurred())
		reader := bufio.NewReader(proc.Stdout())
		line, err := reader.ReadString('\n')
		Expect(err).NotTo(HaveOccurred())
		Expect(line).To(Equal("pong\n"))

		_, err = io.WriteString(proc.Stdin(), "block\n")
		Expect(err).NotTo(HaveOccurred())
		Expect(proc.Kill()).To(Succeed())

		waitErr := proc.Wait()
		var exitErr *fakeexec.ExitError
		Expect(errors.As(waitErr, &exitErr)).To(BeTrue())
		Expect(exitErr.Signaled).To(BeTrue())
		Expect(exitErr.Exited()).To(BeFalse())
		Expect(<-stderrDone).To(ContainSubstring("warn: ready"))

		// Canceled context fails immediately before invoking handler.
		canceled, cancel := context.WithCancel(context.Background())
		cancel()
		_, err = runner.Start(canceled, fakeexec.CommandSpec{Name: "codex"})
		Expect(err).To(MatchError(context.Canceled))
	})

	It("falls back to Run rules in Start and is race-safe under concurrent calls", func() {
		runner := fakeexec.NewFakeRunner()
		runner.SetDefault(func(_ context.Context, spec fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			return fakeexec.CommandResult{Stdout: []byte("out:" + spec.Name)}, nil
		})

		var wg sync.WaitGroup
		for i := 0; i < 10; i++ {
			wg.Add(1)
			go func(idx int) {
				defer GinkgoRecover()
				defer wg.Done()
				name := fmt.Sprintf("cmd-%d", idx)
				proc, err := runner.Start(context.Background(), fakeexec.CommandSpec{Name: name})
				Expect(err).NotTo(HaveOccurred())
				body, err := io.ReadAll(proc.Stdout())
				Expect(err).NotTo(HaveOccurred())
				Expect(string(body)).To(Equal("out:" + name))
				Expect(proc.Wait()).To(Succeed())
			}(i)
		}
		wg.Wait()
		Expect(runner.CallCount()).To(Equal(10))
	})

	It("unblocks a stdin-reading FakeProcess on mid-run context cancellation and deterministically returns signaled ExitError", func() {
		ctx, cancel := context.WithCancel(context.Background())
		reading := make(chan struct{})
		fp := fakeexec.NewFakeProcess(ctx, 7777, func(_ context.Context, stdin io.Reader, _, _ io.Writer) error {
			close(reading)
			_, err := io.ReadAll(stdin)
			return err
		})

		<-reading
		cancel()

		waitErr := fp.Wait()
		var exitErr *fakeexec.ExitError
		Expect(errors.As(waitErr, &exitErr)).To(BeTrue())
		Expect(exitErr.Signaled).To(BeTrue())
		Expect(exitErr.Exited()).To(BeFalse())
	})

	It("returns signaled ExitError when callback exits via runCtx.Done() on parent cancellation", func() {
		ctx, cancel := context.WithCancel(context.Background())
		started := make(chan struct{})
		fp := fakeexec.NewFakeProcess(ctx, 7778, func(runCtx context.Context, _ io.Reader, _, _ io.Writer) error {
			close(started)
			<-runCtx.Done()
			return nil
		})

		<-started
		cancel()

		waitErr := fp.Wait()
		var exitErr *fakeexec.ExitError
		Expect(errors.As(waitErr, &exitErr)).To(BeTrue())
		Expect(exitErr.Signaled).To(BeTrue())
		Expect(exitErr.Exited()).To(BeFalse())
	})
})
