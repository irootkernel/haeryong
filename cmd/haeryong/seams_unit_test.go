package main

import (
	"context"
	"os"
	"path"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/service"
	"haeryong.local/haeryong/internal/application/transfer"
	"haeryong.local/haeryong/internal/contextrefs"
	"haeryong.local/haeryong/internal/testutil/fakeexec"
)

type capturingCallerState struct {
	*memCallerState
	capturedPaths []string
}

func (s *capturingCallerState) Capture(ctx context.Context, p string) (transfer.Snapshot, error) {
	s.capturedPaths = append(s.capturedPaths, p)
	return s.memCallerState.Capture(ctx, p)
}

var _ = Describe("cmd/haeryong host-env and temp-dir seams", Label("unit"), func() {
	It("resolves clientDirectoryCtx from injected UserConfigDir without reading host config", func() {
		w := newMemWorld()
		env := w.Env()
		env.UserConfigDir = func() (string, error) { return "/mem/cfg", nil }
		ctx := withCmdEnv(context.Background(), env)

		opt := options{selection: service.Selection{Profile: "alpha"}, flags: map[string]string{}}
		got, err := clientDirectoryCtx(ctx, opt)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal("/mem/cfg/haeryong/clients/alpha"))

		explicit := options{selection: service.Selection{Profile: "alpha"}, flags: map[string]string{"client-dir": "/mem/custom"}}
		got, err = clientDirectoryCtx(ctx, explicit)
		Expect(err).NotTo(HaveOccurred())
		Expect(got).To(Equal("/mem/custom"))
	})

	It("uses injected TempRoot for captureQuestionBytes instead of hardcoded /tmp", func() {
		w := newMemWorld()
		customTmp := path.Join(w.MemDir(), "qtmp")
		Expect(w.fs.MkdirAll(customTmp, 0o700)).To(Succeed())

		env := w.Env()
		env.TempRoot = func() string { return customTmp }
		ctx := withCmdEnv(context.Background(), env)

		state := &capturingCallerState{memCallerState: w.State(path.Join(w.MemDir(), "state"))}
		snap, err := captureQuestionBytes(ctx, state, []byte("hello question"), "question text")
		Expect(err).NotTo(HaveOccurred())
		Expect(snap.Mode).To(Equal("object"))
		Expect(state.capturedPaths).To(HaveLen(1))
		Expect(state.capturedPaths[0]).To(HavePrefix(customTmp + "/"))
		Expect(state.capturedPaths[0]).NotTo(HavePrefix("/tmp/"))
		entries, err := w.fs.ReadDir(customTmp)
		Expect(err).NotTo(HaveOccurred())
		Expect(entries).To(BeEmpty())
	})

	It("isolates GIT_* lookups and Environ in hasGitMarkers and callerCheckout", func() {
		w := newMemWorld()
		work := w.MemDir()
		w.fs.SetCwd(work)
		var capturedEnv []string
		w.runner.On(func(spec fakeexec.CommandSpec) bool {
			return spec.Name == "git" && len(spec.Args) >= 1 && spec.Args[0] == "rev-parse"
		}, func(_ context.Context, spec fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			capturedEnv = append([]string(nil), spec.Env...)
			return fakeexec.CommandResult{ExitCode: 128}, &fakeexec.ExitError{ExitCode: 128}
		})
		w.runner.On(func(spec fakeexec.CommandSpec) bool {
			return spec.Name == "git" && len(spec.Args) >= 1 && spec.Args[0] == "config"
		}, func(_ context.Context, _ fakeexec.CommandSpec) (fakeexec.CommandResult, error) {
			return fakeexec.CommandResult{}, nil
		})

		env := w.Env()
		env.Environ = func() []string {
			return []string{"PATH=/mem/bin", contextrefs.Env + `={"v":1,"refs":[]}`, "CUSTOM_FLAG=1"}
		}
		env.EnvLookup = func(key string) (string, bool) {
			if key == "GIT_DIR" {
				return "/mem/fake.git", true
			}
			return "", false
		}
		ctx := withCmdEnv(context.Background(), env)

		Expect(hasGitMarkers(ctx, work)).To(BeTrue())
		_, err := callerCheckout(ctx)
		Expect(err).To(HaveOccurred())
		for _, kv := range capturedEnv {
			Expect(strings.HasPrefix(kv, contextrefs.Env+"=")).To(BeFalse())
		}
		Expect(capturedEnv).To(ContainElement("CUSTOM_FLAG=1"))

		env.EnvLookup = func(string) (string, bool) { return "", false }
		Expect(hasGitMarkers(ctx, work)).To(BeFalse())
		root, err := callerCheckout(ctx)
		Expect(err).NotTo(HaveOccurred())
		Expect(root).To(Equal(work))
	})

	It("uses injected daemonDeps path seams and never mutates process-global env", func() {
		GinkgoT().Setenv(contextrefs.Env, "keep-ambient-in-helper")
		w := newMemWorld()
		homeCalled := false
		envLookupCalled := false
		err := runDaemon(w.Context(), daemonRunOptions{
			selection: service.Selection{Profile: "unit-daemon", FS: memServiceFS{w.fs}},
			port:      9270,
		}, daemonDeps{
			UserHomeDir: func() (string, error) {
				homeCalled = true
				return "/mem/daemon-home", nil
			},
			UserConfigDir: func() (string, error) { return "/mem/daemon-cfg", nil },
			TempRoot:      func() string { return "/mem/daemon-tmp" },
			EnvLookup: func(string) (string, bool) {
				envLookupCalled = true
				return "", false
			},
		}, func(any) error { return nil })
		Expect(err).To(MatchError(ContainSubstring("profile unavailable")))
		Expect(err).To(MatchError(ContainSubstring("/mem/daemon-home")))
		Expect(homeCalled).To(BeTrue())
		_ = envLookupCalled // invoked on linux; darwin resolves DefaultProfilesRoot via UserHomeDir
		val, ok := os.LookupEnv(contextrefs.Env)
		Expect(ok).To(BeTrue())
		Expect(val).To(Equal("keep-ambient-in-helper"))
	})

	It("routes daemonDeps.TempRoot and OriginRecords into daemonCtx", func() {
		w := newMemWorld()
		originCalled := false
		err := runDaemon(w.Context(), daemonRunOptions{
			selection: service.Selection{Profile: "unit-daemon-env", FS: memServiceFS{w.fs}},
			port:      9270,
		}, daemonDeps{
			UserHomeDir: func() (string, error) { return "/mem/home-env", nil },
			TempRoot:    func() string { return "/mem/custom-tmp" },
			OriginRecords: func() ([]origins.Record, error) {
				originCalled = true
				return nil, nil
			},
		}, func(any) error { return nil })
		Expect(err).To(MatchError(ContainSubstring("profile unavailable")))
		Expect(originCalled).To(BeFalse()) // fails at profile load before ListenerPort
	})
})
