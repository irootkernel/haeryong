//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"errors"
	"path"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/service"
)

func testLaunchdProfile(w *memWorld, invoker launchctlRunner) launchdProfile {
	home := w.MemDir()
	profile := service.Profile{ProfileID: "test-profile-id", Name: "test", DataDir: path.Join(home, "profile")}
	label := "local.haeryong.profile." + profile.ProfileID
	return launchdProfile{
		profile: profile, domain: "gui/501", label: label,
		path: path.Join(home, "Library", "LaunchAgents", label+".plist"), control: invoker,
	}
}

var _ = Describe("macOS user service decisions", Label("unit"), func() {
	It("reports a missing installation as a conflict in a present GUI domain", func() {
		w := newMemWorld()
		job := testLaunchdProfile(w, nil)
		job.control = func(_ context.Context, args ...string) (string, error) {
			Expect(args[0]).To(Equal("print"))
			if args[1] == job.domain {
				return "gui/501 = {\n}", nil
			}
			Expect(args[1]).To(Equal(job.target()))
			return "Could not find service \"" + job.label + "\" in domain for user gui: 501\n",
				launchctlError{"print", 113, errors.New("exit status 113")}
		}
		err := job.apply(w.Context(), "service start", options{}, "", func(any) error {
			Fail("missing install emitted success")
			return nil
		})
		var cliError commandError
		Expect(errors.As(err, &cliError)).To(BeTrue())
		Expect(cliError.code).To(Equal(4))
		Expect(cliError.Error()).To(ContainSubstring("Run service install first"))
	})

	It("reports bounded startup diagnostics without propagating launchctl private fields", func() {
		w := newMemWorld()
		job := testLaunchdProfile(w, nil)
		agent := &launchAgent{ProgramArguments: []string{"/path/to/haeryong"}}
		job.control = func(_ context.Context, args ...string) (string, error) {
			Expect(args).To(Equal([]string{"print", job.target()}))
			return "job = {\n\tpath = " + job.path + "\n\tprogram = /path/to/haeryong\n" +
				"\tstate = not running\n\tlast exit code = 4\n\tenvironment = {test-private text}\n}\n", nil
		}
		jobState, err := job.status(w.Context(), agent)
		Expect(err).NotTo(HaveOccurred())
		diagnostic := jobState.startFailure().Error()
		Expect(diagnostic).To(ContainSubstring("launchd state: not running, last reported exit: 4"))
		Expect(diagnostic).To(ContainSubstring("haeryong daemon run"))
		Expect(diagnostic).NotTo(ContainSubstring("test-private text"))
	})

	It("refuses to unload a replacement process", func() {
		w := newMemWorld()
		job := testLaunchdProfile(w, nil)
		agent := &launchAgent{ProgramArguments: []string{"/path/to/haeryong"}}
		job.control = func(_ context.Context, args ...string) (string, error) {
			Expect(args).To(Equal([]string{"print", job.target()}))
			return "job = {\n\tpath = " + job.path + "\n\tprogram = /path/to/haeryong\n\tpid = 542\n}\n", nil
		}
		err := job.bootout(w.Context(), agent, 539)
		var cliError commandError
		Expect(errors.As(err, &cliError)).To(BeTrue())
		Expect(cliError.code).To(Equal(4))
		Expect(cliError.Error()).To(ContainSubstring("process changed"))
	})

	It("forwards parsed options into validateManagedDaemon via newDaemonRunOptions", func() {
		home, err := origins.AccountHome()
		Expect(err).NotTo(HaveOccurred())
		const profileID = "11111111-1111-4111-8111-111111111111"
		writeAgent := func(w *memWorld, dataDir string, opt options, provider string) (service.Profile, launchdProfile) {
			profile := service.Profile{ProfileID: profileID, Name: "test", DataDir: dataDir}
			job, err := selectedLaunchdProfile(profile)
			Expect(err).NotTo(HaveOccurred())
			Expect(job.path).To(HavePrefix(home))
			Expect(w.fs.MkdirAll(path.Dir(job.path), 0o700)).To(Succeed())
			keepAlive := false
			raw, err := json.Marshal(launchAgent{
				Label:            job.label,
				ProgramArguments: job.invocation(w.executable, opt, provider),
				RunAtLoad:        true,
				KeepAlive:        &keepAlive,
			})
			Expect(err).NotTo(HaveOccurred())
			Expect(w.fs.WriteFile(job.path, append([]byte("<!--plist-->\n"), raw...), 0o600)).To(Succeed())
			return profile, job
		}

		// Accepted combinations: default, --port, --provider-binary, both.
		for _, tc := range []struct {
			name         string
			port         int
			portSelected bool
			provider     string
		}{
			{name: "default"},
			{name: "port", port: 9311, portSelected: true},
			{name: "provider", provider: "/mem/bin/codex"},
			{name: "port+provider", port: 9312, portSelected: true, provider: "/mem/bin/codex"},
		} {
			w := newMemWorld()
			dataDir := path.Join(w.MemDir(), "profile")
			flags := map[string]string{managedProfileFlag: profileID}
			if tc.provider != "" {
				flags["provider-binary"] = tc.provider
			}
			opt := options{
				profileSelected: true,
				selection:       service.Selection{Profile: "test", DataDir: dataDir},
				port:            tc.port,
				portSelected:    tc.portSelected,
				flags:           flags,
			}
			profile, _ := writeAgent(w, dataDir, opt, tc.provider)
			runOpt := newDaemonRunOptions(opt, profileID, tc.provider)
			Expect(runOpt.validateManaged).NotTo(BeNil(), tc.name)
			Expect(runOpt.validateManaged(w.Context(), profile)).To(Succeed(), tc.name)
		}

		// Rejected combinations: missing profileSelected, --json, --no-input, extra flag.
		for _, tc := range []struct {
			name   string
			mutate func(*options)
		}{
			{name: "missing profileSelected", mutate: func(o *options) { o.profileSelected = false }},
			{name: "json", mutate: func(o *options) { o.json = true }},
			{name: "no-input", mutate: func(o *options) { o.noInput = true }},
			{name: "extra flag", mutate: func(o *options) { o.flags["extra"] = "1" }},
		} {
			w := newMemWorld()
			dataDir := path.Join(w.MemDir(), "profile")
			opt := options{
				profileSelected: true,
				selection:       service.Selection{Profile: "test", DataDir: dataDir},
				flags:           map[string]string{managedProfileFlag: profileID},
			}
			profile, _ := writeAgent(w, dataDir, opt, "")
			tc.mutate(&opt)
			runOpt := newDaemonRunOptions(opt, profileID, "")
			Expect(runOpt.validateManaged(w.Context(), profile)).To(HaveOccurred(), tc.name)
		}
	})
})
