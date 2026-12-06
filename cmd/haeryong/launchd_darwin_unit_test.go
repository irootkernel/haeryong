//go:build darwin

package main

import (
	"context"
	"errors"
	"path/filepath"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/service"
)

func testLaunchdProfile(invoker launchctlRunner) launchdProfile {
	home := GinkgoT().TempDir()
	profile := service.Profile{ProfileID: "test-profile-id", Name: "test", DataDir: filepath.Join(home, "profile")}
	label := "local.haeryong.profile." + profile.ProfileID
	return launchdProfile{
		profile: profile, domain: "gui/501", label: label,
		path: filepath.Join(home, "Library", "LaunchAgents", label+".plist"), control: invoker,
	}
}

var _ = Describe("macOS user service decisions", Label("unit"), func() {
	It("reports a missing installation as a conflict in a present GUI domain", func() {
		job := testLaunchdProfile(nil)
		job.control = func(_ context.Context, args ...string) (string, error) {
			Expect(args[0]).To(Equal("print"))
			if args[1] == job.domain {
				return "gui/501 = {\n}", nil
			}
			Expect(args[1]).To(Equal(job.target()))
			return "Could not find service \"" + job.label + "\" in domain for user gui: 501\n",
				launchctlError{"print", 113, errors.New("exit status 113")}
		}
		err := job.apply(context.Background(), "service start", options{}, "", func(any) error {
			Fail("missing install emitted success")
			return nil
		})
		var cliError commandError
		Expect(errors.As(err, &cliError)).To(BeTrue())
		Expect(cliError.code).To(Equal(4))
		Expect(cliError.Error()).To(ContainSubstring("Run service install first"))
	})

	It("reports bounded startup diagnostics without propagating launchctl private fields", func() {
		job := testLaunchdProfile(nil)
		agent := &launchAgent{ProgramArguments: []string{"/path/to/haeryong"}}
		job.control = func(_ context.Context, args ...string) (string, error) {
			Expect(args).To(Equal([]string{"print", job.target()}))
			return "job = {\n\tpath = " + job.path + "\n\tprogram = /path/to/haeryong\n" +
				"\tstate = not running\n\tlast exit code = 4\n\tenvironment = {test-private text}\n}\n", nil
		}
		jobState, err := job.status(context.Background(), agent)
		Expect(err).NotTo(HaveOccurred())
		diagnostic := jobState.startFailure().Error()
		Expect(diagnostic).To(ContainSubstring("launchd state: not running, last reported exit: 4"))
		Expect(diagnostic).To(ContainSubstring("haeryong daemon run"))
		Expect(diagnostic).NotTo(ContainSubstring("test-private text"))
	})

	It("refuses to unload a replacement process", func() {
		job := testLaunchdProfile(nil)
		agent := &launchAgent{ProgramArguments: []string{"/path/to/haeryong"}}
		job.control = func(_ context.Context, args ...string) (string, error) {
			Expect(args).To(Equal([]string{"print", job.target()}))
			return "job = {\n\tpath = " + job.path + "\n\tprogram = /path/to/haeryong\n\tpid = 542\n}\n", nil
		}
		err := job.bootout(context.Background(), agent, 539)
		var cliError commandError
		Expect(errors.As(err, &cliError)).To(BeTrue())
		Expect(cliError.code).To(Equal(4))
		Expect(cliError.Error()).To(ContainSubstring("process changed"))
	})
})
