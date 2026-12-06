package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
)

func cliWithStderr(t GinkgoTInterface, expected int, args ...string) (stdout, stderr []byte) {
	GinkgoHelper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, testBinary, args...)
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			code = exit.ExitCode()
		} else {
			Fail(fmt.Sprint(err))
		}
	}
	Expect(code).To(Equal(expected), "%v: exit=%d want=%d stdout=%s stderr=%s", args, code, expected, outBuf.String(), errBuf.String())
	return outBuf.Bytes(), errBuf.Bytes()
}

var _ = Describe("T-016-04 CLI preconditions, flags, ports, and service guards", Label("integration"), func() {
	It("enforces explicit init, rejects uninitialized daemon run without creating dataDir, rejects duplicate init, and blocks symlink alias under live writer lock", func() {
		t := GinkgoT()
		s := selection(t)
		// 1. Uninitialized daemon run exits 5 without creating dataDir.
		cli(t, 5, append([]string{"daemon", "run"}, profileArgs(s)...)...)
		_, err := os.Stat(s.DataDir)
		Expect(os.IsNotExist(err)).To(BeTrue(), "uninitialized daemon run must not create dataDir")

		// 2. Init succeeds once; duplicate init exits 5.
		initProfile(t, s)
		cli(t, 5, append([]string{"init"}, profileArgs(s)...)...)

		// 3. Live profile writer lock blocks daemon run through a symlink alias with exit 4.
		app := startWorkflowCLIApplication(t, s)
		alias := filepath.Join(filepath.Dir(s.DataDir), "alias")
		Expect(os.Symlink(s.DataDir, alias)).To(Succeed())
		cli(t, 4, "daemon", "run", "--profile", s.Profile, "--data-dir", alias, "--port", fmt.Sprint(availablePort(t)), "--json")

		// 4. Stopping releases runtime/endpoint.json and allows restarting cleanly.
		cli(t, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
		app.wait(t)
		_, err = os.Stat(filepath.Join(s.DataDir, "runtime", "endpoint.json"))
		Expect(os.IsNotExist(err)).To(BeTrue(), "stop must remove runtime/endpoint.json")

		restarted := startWorkflowCLIApplication(t, s)
		cli(t, 0, append([]string{"service", "stop"}, profileArgs(s)...)...)
		restarted.wait(t)
	})

	DescribeTable("rejects command flags that would silently change or ignore intent (args0, args3..7)",
		func(args []string) {
			t := GinkgoT()
			s := selection(t)
			cli(t, 2, append(args, profileArgs(s)...)...)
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
			t := GinkgoT()
			wantCode := 2
			if valid {
				wantCode = 0
			}
			stdout, stderr := cliWithStderr(t, wantCode, "--json", "version", "--port", value)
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
			t := GinkgoT()
			s := selection(t)
			cli(t, code, append(args, profileArgs(s)...)...)
		},
		Entry("auth pair exits 5", []string{"auth", "pair"}, 5),
		Entry("init --endpoint exits 2", []string{"init", "--endpoint", "https://example.invalid"}, 2),
	)

	DescribeTable("enforces OS service preconditions for install, start, and uninstall",
		func(action string) {
			t := GinkgoT()
			s := selection(t)
			if runtime.GOOS == "darwin" {
				out := cli(t, 4, append([]string{"service", action}, profileArgs(s)...)...)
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
				_, err := os.Stat(s.DataDir)
				Expect(os.IsNotExist(err)).To(BeTrue(), "uninitialized service %s must not create dataDir", action)
			} else {
				initProfile(t, s)
				out := cli(t, 5, append([]string{"service", action}, profileArgs(s)...)...)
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
		t := GinkgoT()
		s := selection(t)
		out := cli(t, 2, append([]string{"auth", "grant"}, profileArgs(s)...)...)
		var resp struct {
			Error struct {
				Code string `json:"code"`
			} `json:"error"`
		}
		Expect(json.Unmarshal(out, &resp)).To(Succeed(), string(out))
		Expect(resp.Error.Code).To(Equal("INVALID_INPUT"))
	})
})
