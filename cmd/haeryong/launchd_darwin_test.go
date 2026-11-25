package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	"haeryong.local/haeryong/internal/application/service"
)

func testLaunchdProfile(run launchctlRunner) launchdProfile {
	home := GinkgoT().TempDir()
	profile := service.Profile{ProfileID: "test-profile-id", Name: "test", DataDir: filepath.Join(home, "profile")}
	label := "local.haeryong.profile." + profile.ProfileID
	return launchdProfile{
		profile: profile, domain: "gui/501", label: label,
		path: filepath.Join(home, "Library", "LaunchAgents", label+".plist"), control: run,
	}
}

var _ = Describe("macOS user service decisions", func() {
	It("installs a fresh private plist when the GUI domain is explicitly absent", Label("integration"), func() {
		job := testLaunchdProfile(func(_ context.Context, args ...string) (string, error) {
			Expect(args).To(Equal([]string{"print", "gui/501"}))
			return "Bad request.\nCould not find domain for user gui: 501\n",
				launchctlError{"print", 112, errors.New("exit status 112")}
		})
		emit := func(data any) error {
			Expect(data).To(HaveKeyWithValue("installed", true))
			return nil
		}
		Expect(job.apply(context.Background(), "service install", options{}, "", emit)).To(Succeed())
		agent, err := job.read(context.Background())
		Expect(err).NotTo(HaveOccurred())
		Expect(agent.Label).To(Equal(job.label))
		Expect(agent.ProgramArguments[1:]).To(Equal(append(job.baseArguments(), "--"+managedProfileFlag, job.profile.ProfileID)))
		Expect(agent.RunAtLoad).To(BeTrue())
		Expect(agent.KeepAlive).To(HaveValue(BeFalse()))

		neverEmit := func(any) error { Fail("operation emitted success without a GUI domain"); return nil }
		Expect(job.apply(context.Background(), "service start", options{}, "", neverEmit)).
			To(MatchError(ContainSubstring("graphical login domain")))
	})

	It("preserves paths when domain failure does not prove the selected GUI domain absent", Label("integration"), func() {
		for _, sample := range []struct {
			code int
			line string
		}{
			{113, "Could not find domain for user gui: 501"},
			{112, "Could not find domain for user gui: 502"},
			{112, "unrecognized diagnostic holding test-private text"},
		} {
			job := testLaunchdProfile(func(_ context.Context, args ...string) (string, error) {
				Expect(args).To(Equal([]string{"print", "gui/501"}))
				return sample.line + "\n", launchctlError{"print", sample.code, errors.New("launchctl failed")}
			})
			err := job.apply(context.Background(), "service install", options{}, "", func(any) error {
				Fail("unknown domain emitted installation success")
				return nil
			})
			Expect(err).To(MatchError(ContainSubstring("cannot inspect the owner's launchd domain")))
			Expect(err.Error()).NotTo(ContainSubstring("test-private text"))
			_, err = os.Stat(filepath.Dir(filepath.Dir(job.path)))
			Expect(errors.Is(err, os.ErrNotExist)).To(BeTrue())
		}
	})

	It("reports a missing installation as a conflict in a present GUI domain", Label("unit"), func() {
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

	DescribeTable("checks only the optional reinstall overrides for flag-like profile names",
		func(profileName string, requested options, requestedProvider string) {
			ctx := context.Background()
			job := testLaunchdProfile(nil)
			job.profile.Name = profileName
			job.control = func(_ context.Context, args ...string) (string, error) {
				Expect(args[0]).To(Equal("print"))
				if args[1] == job.domain {
					return "gui/501 = {\n}", nil
				}
				Expect(args).To(Equal([]string{"print", job.target()}))
				return "Could not find service \"" + job.label + "\" in domain for user gui: 501\n",
					launchctlError{"print", 113, errors.New("exit status 113")}
			}
			original := options{portSelected: true, port: 9301}
			provider := "/existing/codex"
			emit := func(data any) error {
				Expect(data).To(HaveKeyWithValue("installed", true))
				return nil
			}
			Expect(job.apply(ctx, "service install", original, provider, emit)).To(Succeed())
			bound, err := job.read(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(bound.legacy).To(BeFalse())
			Expect(bound.ProgramArguments).To(Equal(job.invocation(bound.ProgramArguments[0], original, provider)))
			unchangedPlist, err := os.ReadFile(job.path)
			Expect(err).NotTo(HaveOccurred())

			verifyConflict := func(before []byte) {
				err := job.apply(ctx, "service install", requested, requestedProvider, func(any) error {
					Fail("conflicting reinstall emitted installation success")
					return nil
				})
				var failure commandError
				Expect(errors.As(err, &failure)).To(BeTrue())
				Expect(failure.code).To(Equal(4))
				Expect(failure.Error()).To(ContainSubstring("reinstall preserves " + profileName))
				Expect(os.ReadFile(job.path)).To(Equal(before))
			}
			verifyConflict(unchangedPlist)
			Expect(job.apply(ctx, "service install", original, provider, emit)).To(Succeed())
			Expect(job.apply(ctx, "service install", options{}, "", emit)).To(Succeed())
			Expect(os.ReadFile(job.path)).To(Equal(unchangedPlist))

			legacy := *bound
			legacy.ProgramArguments = append([]string{"/earlier/haeryong"}, job.baseArguments()...)
			legacy.ProgramArguments = append(legacy.ProgramArguments, "--port", "9301", "--provider-binary", provider)
			Expect(writeLaunchAgent(ctx, job.path, legacy)).To(Succeed())
			stopped, err := job.read(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(stopped.legacy).To(BeTrue())
			legacyPlist, err := os.ReadFile(job.path)
			Expect(err).NotTo(HaveOccurred())
			verifyConflict(legacyPlist)
			Expect(job.apply(ctx, "service install", options{}, "", emit)).To(Succeed())
			upgraded, err := job.read(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(upgraded.ProgramArguments).To(Equal(bound.ProgramArguments))
			Expect(upgraded.legacy).To(BeFalse())
		}, Label("integration"),
		Entry("port-like profile", "--port", options{portSelected: true, port: 9302}, ""),
		Entry("provider-like profile", "--provider-binary", options{}, "/replacement/codex"),
	)

	It("reports bounded startup diagnostics without propagating launchctl private fields", Label("unit"), func() {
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

	It("waits for the same pending job without a kickstart or foreground suggestion", Label("integration"), func() {
		job := testLaunchdProfile(nil)
		agent := &launchAgent{ProgramArguments: []string{"/path/to/haeryong"}}
		job.control = func(_ context.Context, args ...string) (string, error) {
			Expect(args).To(Equal([]string{"print", job.target()}))
			return "job = {\n\tpath = " + job.path + "\n\tprogram = /path/to/haeryong\n" +
				"\tstate = spawn scheduled\n\tlast exit code = 4\n}\n", nil
		}
		state, err := job.status(context.Background(), agent)
		Expect(err).NotTo(HaveOccurred())
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		defer cancel()
		err = job.start(ctx, agent, state, func(any) error {
			Fail("pending launchd job emitted success")
			return nil
		})
		Expect(err).To(MatchError(ContainSubstring("still pending")))
		Expect(err.Error()).To(ContainSubstring("Retry service start with the same profile selection"))
		Expect(err.Error()).NotTo(ContainSubstring("daemon run"))
		Expect(err.Error()).NotTo(ContainSubstring("last reported exit"))
	})

	It("protects malformed and foreign plists with typed errors", Label("integration"), func() {
		job := testLaunchdProfile(nil)
		Expect(os.MkdirAll(filepath.Dir(job.path), 0700)).To(Succeed())
		keepAlive := false
		bound := job.invocation("/path/to/haeryong", options{}, "")
		for _, sample := range []struct {
			name string
			data []byte
			code int
		}{
			{"malformed syntax", []byte("<test-private-mark>"), 4},
			{"malformed shape", []byte(`{"Unrecognized":"test-private-mark"}`), 4},
			{"unexpected options", nil, 4},
			{"foreign selection", nil, 3},
		} {
			if sample.data != nil {
				Expect(os.WriteFile(job.path, sample.data, 0600)).To(Succeed())
			} else {
				agent := launchAgent{Label: job.label, ProgramArguments: append([]string{}, bound...), RunAtLoad: true, KeepAlive: &keepAlive}
				if sample.code == 3 {
					agent.ProgramArguments[len(bound)-1] = "another-id"
				} else {
					agent.ProgramArguments = append(agent.ProgramArguments, "--port", "invalid")
				}
				Expect(writeLaunchAgent(context.Background(), job.path, agent)).To(Succeed())
			}
			original, err := os.ReadFile(job.path)
			Expect(err).NotTo(HaveOccurred())
			_, err = job.read(context.Background())
			var failure commandError
			Expect(errors.As(err, &failure)).To(BeTrue(), sample.name)
			Expect(failure.code).To(Equal(sample.code), sample.name)
			Expect(err.Error()).NotTo(ContainSubstring("test-private-mark"))
			Expect(os.ReadFile(job.path)).To(Equal(original))
		}

		Expect(writeLaunchAgent(context.Background(), job.path, launchAgent{Label: job.label, ProgramArguments: bound, RunAtLoad: true, KeepAlive: &keepAlive})).To(Succeed())
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		_, err := job.read(ctx)
		var failure commandError
		Expect(errors.As(err, &failure)).To(BeFalse())
		Expect(errors.Is(err, context.Canceled)).To(BeTrue())
	})

	It("waits through a stale publication and denies a live wrong-process publication", Label("integration"), func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		job := testLaunchdProfile(nil)
		profile, err := service.Initialize(service.Selection{Profile: job.profile.Name, DataDir: job.profile.DataDir})
		Expect(err).NotTo(HaveOccurred())
		job.profile = profile
		newInstance, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		oldInstance, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		endpoint := &localcontrol.HTTP{}
		fresh, err := endpoint.Start(ctx, profile, service.Identity{
			LibraryID: profile.LibraryID, ProfileID: profile.ProfileID,
			InstanceID: newInstance, API: service.APIVersion,
		}, 0, func() {})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { Expect(endpoint.Close(context.Background())).To(Succeed()) })

		writeRecord := func(name string, record any) {
			data, err := json.Marshal(record)
			Expect(err).NotTo(HaveOccurred())
			Expect(os.WriteFile(filepath.Join(profile.DataDir, "runtime", name), data, 0600)).To(Succeed())
		}
		publish := func(identity service.Identity, pid int) {
			writeRecord("endpoint-process.json", map[string]any{"instance_id": identity.InstanceID, "process_id": pid})
			writeRecord("endpoint.json", identity)
		}
		const currentPID, oldPID = 542, 539
		stale := fresh
		stale.InstanceID = oldInstance
		publish(stale, oldPID)
		Expect(service.ReadDiscovery(profile)).To(Equal(stale))
		_, err = localcontrol.Verify(ctx, profile, stale)
		Expect(err).To(MatchError(ContainSubstring("HTTP 401")))

		agent := &launchAgent{ProgramArguments: []string{"/path/to/haeryong"}}
		prints := 0
		job.control = func(_ context.Context, args ...string) (string, error) {
			Expect(args).To(Equal([]string{"print", job.target()}))
			prints++
			if prints == 2 {
				publish(fresh, currentPID)
			}
			return fmt.Sprintf("job = {\n\tpath = %s\n\tprogram = %s\n\tpid = %d\n}\n",
				job.path, agent.ProgramArguments[0], currentPID), nil
		}
		state := launchJob{loaded: true, pid: currentPID}
		Expect(job.start(ctx, agent, state, func(data any) error {
			Expect(data).To(Equal(fresh))
			return nil
		})).To(Succeed())
		Expect(prints).To(Equal(3))

		publish(fresh, oldPID)
		Expect(localcontrol.Verify(ctx, profile, fresh)).To(Equal(fresh))
		err = job.start(ctx, agent, state, func(any) error {
			Fail("a wrong-process publication emitted success")
			return nil
		})
		var failure commandError
		Expect(errors.As(err, &failure)).To(BeTrue())
		Expect(failure.code).To(Equal(3))
		Expect(errors.Is(failure, service.ErrDiscoveryProcessMismatch)).To(BeTrue())
	})

	It("refuses to unload a replacement process", Label("unit"), func() {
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
