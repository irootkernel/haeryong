package main

import (
	"encoding/json"
	"os"
	"path"
	"runtime"
	"strings"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"haeryong.local/haeryong/internal/application/service"
)

var _ = Describe("T-016-04 CLI preconditions, flags, ports, and service guards", Label("integration"), func() {
	DescribeTable("rejects command flags that would silently change or ignore intent (args0, args3..7)",
		func(args []string) {
			w := newMemWorld()
			s := w.Selection()
			wCLI(w, 2, append(args, profileArgs(s)...)...)
		},
		Entry("args0: events --metadata", []string{"events", "--metadata", "unused"}),
		Entry("args3: files download --directory", []string{"files", "download", "--version", "fixture", "--output", "out", "--directory", "ignored"}),
		Entry("args4: auth sessions list --project", []string{"auth", "sessions", "list", "--project", "ignored"}),
		Entry("args5: package validate --base-version", []string{"package", "validate", "input", "--base-version", "ignored"}),
		Entry("args6: config show --expected-config-revision", []string{"config", "show", "--expected-config-revision", "7"}),
		Entry("args7: config plan --scope library --project", []string{"config", "plan", "input", "--scope", "library", "--project", "conflicting"}),
	)

	DescribeTable("enforces --port boundaries and emits stderr warning strictly outside preferred range 9000..9999",
		func(value string, valid, warning bool) {
			w := newMemWorld()
			wantCode := 2
			if valid {
				wantCode = 0
			}
			stdout, stderr := wCLIWithStderr(w, wantCode, "--json", "version", "--port", value)
			var parsed map[string]any
			Expect(json.Unmarshal(stdout, &parsed)).To(Succeed(), string(stdout))
			hasWarning := strings.Contains(string(stderr), "outside preferred range 9000..9999")
			Expect(hasWarning).To(Equal(warning), "port=%s stderr=%s", value, string(stderr))
		},
		Entry("port 0", "0", false, false),
		Entry("port -1", "-1", false, false),
		Entry("port random", "random", false, false),
		Entry("port 1", "1", false, false),
		Entry("port 1023", "1023", false, false),
		Entry("port 1024", "1024", true, true),
		Entry("port 8999", "8999", true, true),
		Entry("port 9000", "9000", true, false),
		Entry("port 9270", "9270", true, false),
		Entry("port 9999", "9999", true, false),
		Entry("port 10000", "10000", true, true),
		Entry("port 65535", "65535", true, true),
		Entry("port 65536", "65536", false, false),
	)

	DescribeTable("rejects unsupported capabilities honestly",
		func(args []string, code int) {
			w := newMemWorld()
			s := w.Selection()
			wCLI(w, code, append(args, profileArgs(s)...)...)
		},
		Entry("auth pair exits 5", []string{"auth", "pair"}, 5),
		Entry("init --endpoint exits 2", []string{"init", "--endpoint", "https://example.invalid"}, 2),
	)

	DescribeTable("enforces OS service preconditions for install, start, and uninstall",
		func(action string) {
			w := newMemWorld()
			s := w.Selection()
			if runtime.GOOS == "darwin" {
				out := wCLI(w, 4, append([]string{"service", action}, profileArgs(s)...)...)
				var resp struct {
					Error struct {
						Code    string `json:"code"`
						Message string `json:"message"`
					} `json:"error"`
				}
				Expect(json.Unmarshal(out, &resp)).To(Succeed(), string(out))
				Expect(resp.Error.Code).To(Equal("CONFLICT"))
				if action == "install" {
					Expect(resp.Error.Message).To(ContainSubstring("Initialize a new profile only after verifying"))
				} else {
					Expect(resp.Error.Message).To(ContainSubstring("preserve the LaunchAgent and verify the original profile"))
					Expect(strings.ToLower(resp.Error.Message)).NotTo(ContainSubstring("initialize"))
				}
				_, err := w.fs.Stat(s.DataDir)
				Expect(os.IsNotExist(err)).To(BeTrue(), "uninitialized service %s must not create dataDir", action)
			} else {
				wInitProfile(w, s)
				out := wCLI(w, 5, append([]string{"service", action}, profileArgs(s)...)...)
				var resp struct {
					Error struct {
						Code    string `json:"code"`
						Message string `json:"message"`
					} `json:"error"`
				}
				Expect(json.Unmarshal(out, &resp)).To(Succeed(), string(out))
				Expect(resp.Error.Code).To(Equal("UNAVAILABLE"))
				Expect(resp.Error.Message).To(ContainSubstring("OS service management is unavailable"))
			}
		},
		Entry("service install", "install"),
		Entry("service start", "start"),
		Entry("service uninstall", "uninstall"),
	)

	It("rejects bare haeryong auth grant with exit 2 and INVALID_INPUT", func() {
		w := newMemWorld()
		s := w.Selection()
		out := wCLI(w, 2, append([]string{"auth", "grant"}, profileArgs(s)...)...)
		var resp struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(out, &resp)).To(Succeed(), string(out))
		Expect(resp.Error.Code).To(Equal("INVALID_INPUT"))
	})
})

var _ = Describe("T-016-04 CLI lifecycle preconditions (in-memory integration)", Label("integration"), func() {
	It("enforces explicit init, rejects uninitialized load, rejects duplicate init, and blocks symlink alias under live writer lock", func() {
		t := GinkgoT()
		w := newMemWorld()
		s := w.Selection()

		// 1. Uninitialized profile load fails without creating dataDir.
		_, err := service.Load(s)
		Expect(err).To(HaveOccurred())
		_, err = w.fs.Stat(s.DataDir)
		Expect(os.IsNotExist(err)).To(BeTrue(), "uninitialized load must not create dataDir")

		// 2. Init succeeds once; duplicate init exits 5.
		wInitProfile(w, s)
		wCLI(w, 5, append([]string{"init"}, profileArgs(s)...)...)

		// 3. Live profile writer lock blocks OpenWriter through a symlink alias with ErrLocked.
		app := startWorkflowCLIApplication(w, s)
		alias := path.Join(path.Dir(s.DataDir), "alias")
		Expect(w.fs.Symlink(s.DataDir, alias)).To(Succeed())
		_, err = openWriterCtx(w.Context(), service.Selection{Profile: s.Profile, DataDir: alias, FS: memServiceFS{w.fs}})
		Expect(err).To(MatchError(service.ErrLocked))

		// 4. Stopping releases runtime/endpoint.json and allows restarting cleanly.
		wCLI(w, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
		app.wait(t)
		_, err = w.fs.Stat(path.Join(s.DataDir, "runtime", "endpoint.json"))
		Expect(os.IsNotExist(err)).To(BeTrue(), "stop must remove runtime/endpoint.json")

		restarted := startWorkflowCLIApplication(w, s)
		wCLI(w, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
		restarted.wait(t)
	})
})
