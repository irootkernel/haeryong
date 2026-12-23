package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeFixture(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
}

func runCheck(t *testing.T, root string, dryrunUnit map[string]bool) []string {
	t.Helper()
	cfg := buildBanConfig(readModulePath(filepath.Join(root, "go.mod")))
	violations, err := checkRootWithDryrun(root, cfg, dryrunUnit)
	if err != nil {
		t.Fatalf("checkRootWithDryrun: %v", err)
	}
	return violations
}

func assertHasViolation(t *testing.T, violations []string, substr string) {
	t.Helper()
	for _, v := range violations {
		if strings.Contains(v, substr) {
			return
		}
	}
	t.Fatalf("expected violation containing %q; got %v", substr, violations)
}

func TestChecklayersOneBEnforcesZeroNetExecSignalClockInAllIntegrationFiles(t *testing.T) {
	cases := []struct {
		name    string
		relPath string
		content string
		want    string
	}{
		{
			name:    "net_listen_in_sqlite_integration",
			relPath: "internal/adapters/sqlite/net_integration_test.go",
			content: `package sqlite
import ("net"; . "github.com/onsi/ginkgo/v2")
var _ = It("bad", Label("integration"), func() { _, _ = net.Listen("tcp", "127.0.0.1:0") })
`,
			want: "Ban 5 (real-net)",
		},
		{
			name:    "httptest_server_in_foundation_integration",
			relPath: "internal/adapters/foundation/http_integration_test.go",
			content: `package foundation
import ("net/http/httptest"; . "github.com/onsi/ginkgo/v2")
var _ = It("bad", Label("integration"), func() { _ = httptest.NewServer(nil) })
`,
			want: "Ban 5 (real-net)",
		},
		{
			name:    "exec_command_in_clientstate_integration",
			relPath: "internal/adapters/clientstate/exec_integration_test.go",
			content: `package clientstate
import ("os/exec"; . "github.com/onsi/ginkgo/v2")
var _ = It("bad", Label("integration"), func() { _ = exec.Command("git") })
`,
			want: "Ban 2 (real-exec)",
		},
		{
			name:    "time_sleep_in_staging_integration",
			relPath: "internal/adapters/content/staging/sleep_integration_test.go",
			content: `package staging
import ("time"; . "github.com/onsi/ginkgo/v2")
var _ = It("bad", Label("integration"), func() { time.Sleep(time.Millisecond) })
`,
			want: "Ban 6 (real-clock)",
		},
		{
			name:    "syscall_kill_in_tests_integration",
			relPath: "tests/integration/demo/sig_integration_test.go",
			content: `package demo
import ("syscall"; . "github.com/onsi/ginkgo/v2")
var _ = It("bad", Label("integration"), func() { _ = syscall.Kill(0, syscall.SIGTERM) })
`,
			want: "Ban 3 (real-signal-lock)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, root, map[string]string{
				"go.mod":   "module haeryong.local/haeryong\n\ngo 1.27.1\n",
				tc.relPath: tc.content,
			})
			assertHasViolation(t, runCheck(t, root, nil), tc.want)
		})
	}
}

func TestChecklayersOneBRejectsSQLiteAndTempDirInUnitAndUpperLayers(t *testing.T) {
	cases := []struct {
		name    string
		relPath string
		content string
		want    string
	}{
		{
			name:    "sqlite_in_1b_unit_file",
			relPath: "internal/adapters/sqlite/bad_unit_test.go",
			content: `package sqlite
import ("database/sql"; _ "modernc.org/sqlite"; . "github.com/onsi/ginkgo/v2")
var _ = It("bad", Label("unit"), func() { _, _ = sql.Open("sqlite", ":memory:") })
`,
			want: "Ban 1 (real-db)",
		},
		{
			name:    "tempdir_in_1b_unit_file",
			relPath: "internal/adapters/foundation/bad_unit_test.go",
			content: `package foundation
import . "github.com/onsi/ginkgo/v2"
var _ = It("bad", Label("unit"), func() { _ = GinkgoT().TempDir() })
`,
			want: "Ban 4 (real-fs)",
		},
		{
			name:    "mixed_unit_and_integration_with_sqlite_in_1b",
			relPath: "internal/adapters/sqlite/mixed_test.go",
			content: `package sqlite
import ("database/sql"; . "github.com/onsi/ginkgo/v2")
var _ = Describe("mixed", func() {
	It("unit", Label("unit"), func() {})
	It("int", Label("integration"), func() { _, _ = sql.Open("sqlite", ":memory:") })
})
`,
			want: "Ban 1 (real-db)",
		},
		{
			name:    "sqlite_in_suite_test_in_1b",
			relPath: "internal/adapters/sqlite/suite_test.go",
			content: `package sqlite
import ("database/sql"; "testing")
func TestSuite(t *testing.T) { _, _ = sql.Open("sqlite", ":memory:") }
`,
			want: "Ban 1 (real-db)",
		},
		{
			name:    "sqlite_in_application_integration",
			relPath: "internal/application/demo/bad_integration_test.go",
			content: `package demo
import ("database/sql"; . "github.com/onsi/ginkgo/v2")
var _ = It("bad", Label("integration"), func() { _, _ = sql.Open("sqlite", ":memory:") })
`,
			want: "Ban 1 (real-db)",
		},
		{
			name:    "tempdir_in_http_integration",
			relPath: "internal/adapters/http/demo/bad_integration_test.go",
			content: `package demo
import . "github.com/onsi/ginkgo/v2"
var _ = It("bad", Label("integration"), func() { _ = GinkgoT().TempDir() })
`,
			want: "Ban 4 (real-fs)",
		},
		{
			name:    "tempdir_in_cmd_haeryong_integration",
			relPath: "cmd/haeryong/bad_integration_test.go",
			content: `package main
import ("os"; . "github.com/onsi/ginkgo/v2")
var _ = It("bad", Label("integration"), func() { _ = os.WriteFile("x", nil, 0o600) })
`,
			want: "Ban 4 (real-fs)",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, root, map[string]string{
				"go.mod":   "module haeryong.local/haeryong\n\ngo 1.27.1\n",
				tc.relPath: tc.content,
			})
			assertHasViolation(t, runCheck(t, root, nil), tc.want)
		})
	}
}

func TestChecklayersOneBAllowsIsolatedSQLiteAndTempDirOnlyInIntegrationFiles(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"go.mod": "module haeryong.local/haeryong\n\ngo 1.27.1\n",
		"internal/adapters/sqlite/local_fixture_test.go": `package sqlite
import ("database/sql"; _ "modernc.org/sqlite"; . "github.com/onsi/ginkgo/v2")
func openLocalDB() (*sql.DB, error) { _ = GinkgoT().TempDir(); return sql.Open("sqlite", ":memory:") }
`,
		"internal/adapters/sqlite/local_integration_test.go": `package sqlite
import . "github.com/onsi/ginkgo/v2"
var _ = Describe("sqlite local", Label("integration"), func() {
	It("opens db", func() { _, _ = openLocalDB() })
})
`,
		"internal/adapters/sqlite/migration_soak_test.go": `package sqlite
import ("database/sql"; . "github.com/onsi/ginkgo/v2")
var _ = It("soak", Label("integration", "deploy"), func() { _, _ = sql.Open("sqlite", ":memory:") })
`,
		"internal/adapters/sqlite/pure_unit_test.go": `package sqlite
import . "github.com/onsi/ginkgo/v2"
var _ = It("pure unit", Label("unit"), func() {})
`,
		"internal/adapters/foundation/local_integration_test.go": `package foundation
import ("os"; . "github.com/onsi/ginkgo/v2")
var _ = It("local fs", Label("integration"), func() { _ = os.WriteFile("x", nil, 0o600) })
`,
		"internal/adapters/clientstate/local_integration_test.go": `package clientstate
import . "github.com/onsi/ginkgo/v2"
var _ = It("local tempdir", Label("integration"), func() { _ = GinkgoT().TempDir() })
`,
		"internal/adapters/content/staging/local_integration_test.go": `package staging
import . "github.com/onsi/ginkgo/v2"
var _ = It("local staging", Label("integration"), func() { _ = GinkgoT().TempDir() })
`,
		"tests/integration/demo/local_integration_test.go": `package demo
import ("os"; . "github.com/onsi/ginkgo/v2")
var _ = It("local tests/integration", Label("integration"), func() { _ = os.MkdirTemp("", "x") })
`,
	})
	if violations := runCheck(t, root, nil); len(violations) > 0 {
		t.Fatalf("expected clean 1-B check; got %v", violations)
	}

	// Cross-file unit taint: a unit file calling openLocalDB MUST fail.
	writeFixture(t, root, map[string]string{
		"internal/adapters/sqlite/bad_caller_unit_test.go": `package sqlite
import . "github.com/onsi/ginkgo/v2"
var _ = It("tainted", Label("unit"), func() { _, _ = openLocalDB() })
`,
	})
	assertHasViolation(t, runCheck(t, root, nil), "tainted-helper")
}

func TestChecklayersOneBDryrunUnitFileBlocksLocalSQLite(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"go.mod": "module haeryong.local/haeryong\n\ngo 1.27.1\n",
		"internal/adapters/sqlite/shared_var_test.go": `package sqlite
import . "github.com/onsi/ginkgo/v2"
var unitLayer = Label("unit")
`,
		"internal/adapters/sqlite/cross_file_unit_test.go": `package sqlite
import ("database/sql"; . "github.com/onsi/ginkgo/v2")
var _ = Describe("cross", unitLayer, func() {
	It("opens db", func() { _, _ = sql.Open("sqlite", ":memory:") })
})
`,
	})
	violations := runCheck(t, root, map[string]bool{
		"internal/adapters/sqlite/cross_file_unit_test.go": true,
	})
	assertHasViolation(t, violations, "Ban 1 (real-db)")
}

func TestChecklayersManualProviderLabelsAndDeployExclusion(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, map[string]string{
		"go.mod": "module haeryong.local/haeryong\n\ngo 1.27.1\n",
		"internal/adapters/sqlite/provider_live_test.go": `//go:build haeryong_provider_live

package sqlite
import . "github.com/onsi/ginkgo/v2"
var _ = It("live", Label("manual_provider_live"), func() {})
`,
		"internal/adapters/sqlite/provider_replay_test.go": `//go:build haeryong_provider_replay

package sqlite
import . "github.com/onsi/ginkgo/v2"
var _ = It("replay", Label("manual_provider_replay"), func() {})
`,
	})
	if violations := runCheck(t, root, nil); len(violations) > 0 {
		t.Fatalf("expected manual_provider_* labels to pass; got %v", violations)
	}

	writeFixture(t, root, map[string]string{
		"internal/adapters/sqlite/bad_deploy_live_test.go": "//go:build haeryong_provider_live\n\n" +
			"package sqlite\n" +
			"import . \"github.com/onsi/ginkgo/v2\"\n" +
			"var _ = I" + "t(\"bad\", L" + "abel(\"manual_provider_live\", \"deploy\"), func() {})\n",
	})
	assertHasViolation(t, runCheck(t, root, nil), `forbidden "deploy" modifier`)
}

func TestChecklayersOneBRejectsServiceOpenWriterSharedSetupAndTypeInitTaint(t *testing.T) {
	t.Run("service_openwriter_is_ban3_in_1b_integration", func(t *testing.T) {
		root := t.TempDir()
		writeFixture(t, root, map[string]string{
			"go.mod": "module haeryong.local/haeryong\n\ngo 1.27.1\n",
			"internal/adapters/foundation/bad_lock_integration_test.go": `package foundation
import (svc "haeryong.local/haeryong/internal/application/service"; . "github.com/onsi/ginkgo/v2")
var _ = It("bad lock", Label("integration"), func() { _, _ = svc.OpenWriter(svc.Selection{}) })
`,
		})
		assertHasViolation(t, runCheck(t, root, nil), "Ban 3 (real-signal-lock)")
	})

	for _, setup := range []string{"BeforeSuite", "AfterSuite", "BeforeEach", "JustBeforeEach", "AfterEach"} {
		t.Run("unlabeled_1b_"+setup+"_blocks_local_sqlite", func(t *testing.T) {
			root := t.TempDir()
			writeFixture(t, root, map[string]string{
				"go.mod": "module haeryong.local/haeryong\n\ngo 1.27.1\n",
				"internal/adapters/sqlite/shared_setup_test.go": `package sqlite
import ("database/sql"; . "github.com/onsi/ginkgo/v2")
var _ = ` + setup + `(func() { _, _ = sql.Open("sqlite", ":memory:") })
`,
			})
			assertHasViolation(t, runCheck(t, root, nil), "shared-setup")
		})
	}

	t.Run("unlabeled_1b_init_blocks_local_sqlite", func(t *testing.T) {
		root := t.TempDir()
		writeFixture(t, root, map[string]string{
			"go.mod": "module haeryong.local/haeryong\n\ngo 1.27.1\n",
			"internal/adapters/sqlite/shared_init_test.go": `package sqlite
import "database/sql"
func init() { _, _ = sql.Open("sqlite", ":memory:") }
`,
		})
		assertHasViolation(t, runCheck(t, root, nil), "shared-setup")
	})

	t.Run("tainted_local_propagates_through_type_alias_embedding_and_init_assign", func(t *testing.T) {
		root := t.TempDir()
		writeFixture(t, root, map[string]string{
			"go.mod": "module haeryong.local/haeryong\n\ngo 1.27.1\n",
			"internal/adapters/sqlite/local_types_test.go": `package sqlite
import "database/sql"
type baseLocal struct{}
func (baseLocal) open() { _, _ = sql.Open("sqlite", ":memory:") }
type aliasLocal = baseLocal
type embedLocal struct{ baseLocal }
var initAssigned func()
func openFn() { _, _ = sql.Open("sqlite", ":memory:") }
func init() { initAssigned = openFn }
`,
			"internal/adapters/sqlite/caller_alias_unit_test.go": `package sqlite
import . "github.com/onsi/ginkgo/v2"
var _ = It("alias", Label("unit"), func() { var a aliasLocal; _ = a })
`,
			"internal/adapters/sqlite/caller_embed_unit_test.go": `package sqlite
import . "github.com/onsi/ginkgo/v2"
var _ = It("embed", Label("unit"), func() { var e embedLocal; _ = e })
`,
			"internal/adapters/sqlite/caller_init_unit_test.go": `package sqlite
import . "github.com/onsi/ginkgo/v2"
var _ = It("init", Label("unit"), func() { initAssigned() })
`,
		})
		violations := runCheck(t, root, nil)
		assertHasViolation(t, violations, "caller_alias_unit_test.go")
		assertHasViolation(t, violations, "caller_embed_unit_test.go")
		assertHasViolation(t, violations, "caller_init_unit_test.go")
	})

	t.Run("dryrun_rejects_unit_specs_with_zero_resolved_files", func(t *testing.T) {
		root := t.TempDir()
		dryrun := filepath.Join(root, "dryrun.json")
		if err := os.WriteFile(dryrun, []byte(`[{"SpecReports":[{"LeafNodeType":"It","LeafNodeLabels":["unit"]}]}]`), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readDryrunUnitFiles(root, dryrun); err == nil {
			t.Fatal("expected error when dryrun contains unit specs without resolvable file locations")
		}
	})
}
