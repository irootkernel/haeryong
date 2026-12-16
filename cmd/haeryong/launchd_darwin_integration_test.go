//go:build darwin

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/adapters/localcontrol"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/service"
)

var _ = Describe("macOS user service decisions", Label("integration"), func() {
	It("installs a fresh private plist when the GUI domain is explicitly absent", func() {
		w := newMemWorld()
		job := testLaunchdProfile(w, func(_ context.Context, args ...string) (string, error) {
			Expect(args).To(Equal([]string{"print", "gui/501"}))
			return "Bad request.\nCould not find domain for user gui: 501\n",
				launchctlError{"print", 112, errors.New("exit status 112")}
		})
		emit := func(data any) error {
			Expect(data).To(HaveKeyWithValue("installed", true))
			return nil
		}
		Expect(job.apply(w.Context(), "service install", options{}, "", emit)).To(Succeed())
		agent, err := job.read(w.Context())
		Expect(err).NotTo(HaveOccurred())
		Expect(agent.Label).To(Equal(job.label))
		Expect(agent.ProgramArguments[1:]).To(Equal(append(job.baseArguments(), "--"+managedProfileFlag, job.profile.ProfileID)))
		Expect(agent.RunAtLoad).To(BeTrue())
		Expect(agent.KeepAlive).To(HaveValue(BeFalse()))

		neverEmit := func(any) error { Fail("operation emitted success without a GUI domain"); return nil }
		Expect(job.apply(w.Context(), "service start", options{}, "", neverEmit)).
			To(MatchError(ContainSubstring("graphical login domain")))
	})

	It("preserves paths when domain failure does not prove the selected GUI domain absent", func() {
		for _, sample := range []struct {
			code int
			line string
		}{
			{113, "Could not find domain for user gui: 501"},
			{112, "Could not find domain for user gui: 502"},
			{112, "unrecognized diagnostic holding test-private text"},
		} {
			w := newMemWorld()
			job := testLaunchdProfile(w, func(_ context.Context, args ...string) (string, error) {
				Expect(args).To(Equal([]string{"print", "gui/501"}))
				return sample.line + "\n", launchctlError{"print", sample.code, errors.New("launchctl failed")}
			})
			err := job.apply(w.Context(), "service install", options{}, "", func(any) error {
				Fail("unknown domain emitted installation success")
				return nil
			})
			Expect(err).To(MatchError(ContainSubstring("cannot inspect the owner's launchd domain")))
			Expect(err.Error()).NotTo(ContainSubstring("test-private text"))
			_, err = w.fs.Stat(path.Dir(path.Dir(job.path)))
			Expect(errors.Is(err, os.ErrNotExist)).To(BeTrue())
		}
	})

	DescribeTable("checks only the optional reinstall overrides for flag-like profile names",
		func(profileName string, requested options, requestedProvider string) {
			w := newMemWorld()
			ctx := w.Context()
			job := testLaunchdProfile(w, nil)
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
			unchangedPlist, err := w.fs.ReadFile(job.path)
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
				Expect(w.fs.ReadFile(job.path)).To(Equal(before))
			}
			verifyConflict(unchangedPlist)
			Expect(job.apply(ctx, "service install", original, provider, emit)).To(Succeed())
			Expect(job.apply(ctx, "service install", options{}, "", emit)).To(Succeed())
			Expect(w.fs.ReadFile(job.path)).To(Equal(unchangedPlist))

			legacy := *bound
			legacy.ProgramArguments = append([]string{"/earlier/haeryong"}, job.baseArguments()...)
			legacy.ProgramArguments = append(legacy.ProgramArguments, "--port", "9301", "--provider-binary", provider)
			Expect(writeLaunchAgent(ctx, job.path, legacy)).To(Succeed())
			stopped, err := job.read(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(stopped.legacy).To(BeTrue())
			legacyPlist, err := w.fs.ReadFile(job.path)
			Expect(err).NotTo(HaveOccurred())
			verifyConflict(legacyPlist)
			Expect(job.apply(ctx, "service install", options{}, "", emit)).To(Succeed())
			upgraded, err := job.read(ctx)
			Expect(err).NotTo(HaveOccurred())
			Expect(upgraded.ProgramArguments).To(Equal(bound.ProgramArguments))
			Expect(upgraded.legacy).To(BeFalse())
		},
		Entry("port-like profile", "--port", options{portSelected: true, port: 9302}, ""),
		Entry("provider-like profile", "--provider-binary", options{}, "/replacement/codex"),
	)

	It("waits for the same pending job without a kickstart or foreground suggestion", func() {
		w := newMemWorld()
		job := testLaunchdProfile(w, nil)
		agent := &launchAgent{ProgramArguments: []string{"/path/to/haeryong"}}
		job.control = func(_ context.Context, args ...string) (string, error) {
			Expect(args).To(Equal([]string{"print", job.target()}))
			return "job = {\n\tpath = " + job.path + "\n\tprogram = /path/to/haeryong\n" +
				"\tstate = spawn scheduled\n\tlast exit code = 4\n}\n", nil
		}
		state, err := job.status(w.Context(), agent)
		Expect(err).NotTo(HaveOccurred())
		ctx, cancel := context.WithTimeout(w.Context(), 150*time.Millisecond)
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

	It("protects malformed and foreign plists with typed errors", func() {
		w := newMemWorld()
		ctx := w.Context()
		job := testLaunchdProfile(w, nil)
		Expect(w.fs.MkdirAll(path.Dir(job.path), 0o700)).To(Succeed())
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
				Expect(w.fs.WriteFile(job.path, sample.data, 0o600)).To(Succeed())
			} else {
				agent := launchAgent{Label: job.label, ProgramArguments: append([]string{}, bound...), RunAtLoad: true, KeepAlive: &keepAlive}
				if sample.code == 3 {
					agent.ProgramArguments[len(bound)-1] = "another-id"
				} else {
					agent.ProgramArguments = append(agent.ProgramArguments, "--port", "invalid")
				}
				Expect(writeLaunchAgent(ctx, job.path, agent)).To(Succeed())
			}
			original, err := w.fs.ReadFile(job.path)
			Expect(err).NotTo(HaveOccurred())
			_, err = job.read(ctx)
			var failure commandError
			Expect(errors.As(err, &failure)).To(BeTrue(), sample.name)
			Expect(failure.code).To(Equal(sample.code), sample.name)
			Expect(err.Error()).NotTo(ContainSubstring("test-private-mark"))
			Expect(w.fs.ReadFile(job.path)).To(Equal(original))
		}

		Expect(writeLaunchAgent(ctx, job.path, launchAgent{Label: job.label, ProgramArguments: bound, RunAtLoad: true, KeepAlive: &keepAlive})).To(Succeed())
		canceledCtx, cancel := context.WithCancel(ctx)
		cancel()
		_, err := job.read(canceledCtx)
		var failure commandError
		Expect(errors.As(err, &failure)).To(BeFalse())
		Expect(errors.Is(err, context.Canceled)).To(BeTrue())
	})

	It("waits through a stale publication and denies a live wrong-process publication", func() {
		w := newMemWorld()
		ctx, cancel := context.WithTimeout(w.Context(), 5*time.Second)
		defer cancel()
		job := testLaunchdProfile(w, nil)
		profile, err := service.Initialize(service.Selection{Profile: job.profile.Name, DataDir: job.profile.DataDir, FS: memServiceFS{w.fs}})
		Expect(err).NotTo(HaveOccurred())
		job.profile = profile
		newInstance, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		oldInstance, err := service.NewID()
		Expect(err).NotTo(HaveOccurred())
		listenPipe, closePipe := w.ListenPipe()
		DeferCleanup(closePipe)
		endpoint := &localcontrol.HTTP{Listen: listenPipe}
		fresh, err := endpoint.Start(ctx, profile, service.Identity{
			LibraryID: profile.LibraryID, ProfileID: profile.ProfileID,
			InstanceID: newInstance, API: service.APIVersion,
		}, 19401, func() {})
		Expect(err).NotTo(HaveOccurred())
		DeferCleanup(func() { Expect(endpoint.Close(context.Background())).To(Succeed()) })

		writeRecord := func(name string, record any) {
			data, err := json.Marshal(record)
			Expect(err).NotTo(HaveOccurred())
			Expect(w.fs.WriteFile(path.Join(profile.DataDir, "runtime", name), data, 0o600)).To(Succeed())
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

	It("enforces reserved ports, wires profile-local stdout/stderr logs, and guides --port migration/rollback", func() {
		w := newMemWorld()
		w.originRecords = func() ([]origins.Record, error) {
			return []origins.Record{{VersionID: "00000000-0000-0000-0000-000000000001", Port: 9388}}, nil
		}
		job := testLaunchdProfile(w, nil)
		job.control = func(_ context.Context, args ...string) (string, error) {
			if len(args) >= 2 && args[0] == "print" && args[1] == job.domain {
				return "gui/501 = {\n}", nil
			}
			return "Could not find service \"" + job.label + "\" in domain for user gui: 501\n",
				launchctlError{"print", 113, errors.New("exit status 113")}
		}

		// Reserved Companion (9271), legacy (9272, 9273), and ledger port (9388) are rejected on install.
		for _, badPort := range []int{9271, 9272, 9273, 9388} {
			err := job.apply(w.Context(), "service install", options{portSelected: true, port: badPort}, "", func(any) error {
				Fail("reserved port install must not emit")
				return nil
			})
			Expect(err).To(HaveOccurred(), "expected reserved port %d to fail", badPort)
			var ce commandError
			Expect(errors.As(err, &ce)).To(BeTrue(), "port=%d err=%v", badPort, err)
			Expect(ce.code).To(Equal(2))
		}

		// Valid install wires StandardOutPath/StandardErrorPath under profile DataDir/runtime and reports precedence + tailscale --bg hint.
		var emitted map[string]any
		Expect(job.apply(w.Context(), "service install", options{portSelected: true, port: 9370}, "", func(data any) error {
			emitted = data.(map[string]any)
			return nil
		})).To(Succeed())

		agent, err := job.read(w.Context())
		Expect(err).NotTo(HaveOccurred())
		Expect(agent.StandardOutPath).To(Equal(path.Join(job.profile.DataDir, "runtime", "daemon.stdout.log")))
		Expect(agent.StandardErrorPath).To(Equal(path.Join(job.profile.DataDir, "runtime", "daemon.stderr.log")))
		Expect(emitted["port_source"]).To(Equal("launchd_override"))
		Expect(emitted["tailscale_serve_hint"]).To(ContainSubstring("tailscale serve --bg --https=9370 http://127.0.0.1:9370"))

		// Attempting to reinstall with a conflicting --port without uninstalling returns explicit migration & rollback guidance.
		err = job.apply(w.Context(), "service install", options{portSelected: true, port: 9371}, "", func(any) error {
			Fail("mismatched reinstall must not emit")
			return nil
		})
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("service uninstall"))
		Expect(err.Error()).To(ContainSubstring("tailscale serve --bg"))
		Expect(err.Error()).To(ContainSubstring("re-authentication"))

		// F11: Full LaunchAgent port migration (9370 -> 9375) and rollback (9375 -> 9370) via uninstall + reinstall.
		Expect(job.apply(w.Context(), "service uninstall", options{}, "", func(data any) error {
			Expect(data).To(HaveKeyWithValue("uninstalled", true))
			return nil
		})).To(Succeed())

		Expect(job.apply(w.Context(), "service install", options{portSelected: true, port: 9375}, "", func(data any) error {
			emitted = data.(map[string]any)
			return nil
		})).To(Succeed())
		Expect(emitted["port_override"]).To(Equal(9375))
		migrated, err := job.read(w.Context())
		Expect(err).NotTo(HaveOccurred())
		Expect(migrated.ProgramArguments).To(ContainElements("--port", "9375"))

		Expect(job.apply(w.Context(), "service uninstall", options{}, "", func(data any) error {
			Expect(data).To(HaveKeyWithValue("uninstalled", true))
			return nil
		})).To(Succeed())

		Expect(job.apply(w.Context(), "service install", options{portSelected: true, port: 9370}, "", func(data any) error {
			emitted = data.(map[string]any)
			return nil
		})).To(Succeed())
		Expect(emitted["port_override"]).To(Equal(9370))
		rolledBack, err := job.read(w.Context())
		Expect(err).NotTo(HaveOccurred())
		Expect(rolledBack.ProgramArguments).To(ContainElements("--port", "9370"))
		Expect(rolledBack.StandardOutPath).To(Equal(path.Join(job.profile.DataDir, "runtime", "daemon.stdout.log")))
		Expect(rolledBack.StandardErrorPath).To(Equal(path.Join(job.profile.DataDir, "runtime", "daemon.stderr.log")))
	})
})
