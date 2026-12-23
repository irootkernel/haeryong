package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/build/constraint"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

var optInBuildTags = map[string]bool{
	"haeryong_provider_live":   true,
	"haeryong_provider_replay": true,
	"haeryong_controlled_ui":   true,
	"manual_references":        true,
	"manual_sc19":              true,
}

var primaryLayerLabels = map[string]bool{
	"unit":                   true,
	"integration":            true,
	"manual_references":      true,
	"manual_sc19":            true,
	"manual_provider_live":   true,
	"manual_provider_replay": true,
}

var manualLayerLabels = map[string]bool{
	"manual_references":      true,
	"manual_sc19":            true,
	"manual_provider_live":   true,
	"manual_provider_replay": true,
}

var allowedLayerLabels = map[string]bool{
	"unit":                   true,
	"integration":            true,
	"manual_references":      true,
	"manual_sc19":            true,
	"manual_provider_live":   true,
	"manual_provider_replay": true,
	"deploy":                 true,
}

type banSpec struct {
	banID  string
	reason string
}

type banConfig struct {
	bannedImports      map[string]banSpec            // importPath -> banSpec (Ban 1 modernc.org/sqlite, Ban 2 os/exec, Ban 4 io/ioutil, Ban 5 portband)
	bannedBlankImports map[string]banSpec            // importPath -> banSpec when blank-imported (_)
	bannedSelectors    map[string]map[string]banSpec // importPath -> symbol -> banSpec
	portbandImports    map[string]bool               // allowed only inside internal/testutil/portband itself
}

type parsedTestFile struct {
	relPath       string
	relDir        string
	pkgName       string
	file          *ast.File
	fset          *token.FileSet
	excluded      bool
	hasUnitLabel  bool
	imports       map[string]string // local alias -> import path
	dotImports    map[string]bool   // import paths dot-imported
	allImports    []importEntry
	ginkgoAliases map[string]bool
}

type importEntry struct {
	alias string
	path  string
	pos   token.Pos
}

type taintedInfo struct {
	file   string
	reason string
}

func main() {
	rootFlag := flag.String("root", ".", "repository root directory")
	dryrunFlag := flag.String("dryrun", "", "optional Ginkgo dry-run JSON report for cross-file unit-label discovery")
	flag.Parse()

	root, err := filepath.Abs(*rootFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "checklayers: resolve root: %v\n", err)
		os.Exit(2)
	}

	modulePath := readModulePath(filepath.Join(root, "go.mod"))
	cfg := buildBanConfig(modulePath)

	dryrunUnitFiles := map[string]bool{}
	if *dryrunFlag != "" {
		unitFiles, err := readDryrunUnitFiles(root, *dryrunFlag)
		if err != nil {
			fmt.Fprintf(os.Stderr, "checklayers: %v\n", err)
			os.Exit(2)
		}
		dryrunUnitFiles = unitFiles
	}

	violations, err := checkRootWithDryrun(root, cfg, dryrunUnitFiles)
	if err != nil {
		fmt.Fprintf(os.Stderr, "checklayers: %v\n", err)
		os.Exit(2)
	}
	if len(violations) > 0 {
		sort.Strings(violations)
		for _, v := range violations {
			fmt.Fprintln(os.Stderr, v)
		}
		os.Exit(1)
	}
}

func readModulePath(goModPath string) string {
	f, err := os.Open(goModPath)
	if err != nil {
		return "haeryong.local/haeryong"
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "module ") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				return strings.Trim(fields[1], `"`)
			}
		}
	}
	return "haeryong.local/haeryong"
}

func buildBanConfig(modulePath string) banConfig {
	cfg := banConfig{
		bannedImports: map[string]banSpec{
			"modernc.org/sqlite": {banID: "Ban 1 (real-db)", reason: "real SQLite driver import"},
			"os/exec":            {banID: "Ban 2 (real-exec)", reason: "real OS subprocess import"},
			"io/ioutil":          {banID: "Ban 4 (real-fs)", reason: "deprecated real OS filesystem ioutil import"},
		},
		bannedBlankImports: map[string]banSpec{},
		bannedSelectors:    map[string]map[string]banSpec{},
		portbandImports:    map[string]bool{},
	}

	addSel := func(importPath string, spec banSpec, names ...string) {
		if cfg.bannedSelectors[importPath] == nil {
			cfg.bannedSelectors[importPath] = map[string]banSpec{}
		}
		for _, name := range names {
			cfg.bannedSelectors[importPath][name] = spec
		}
	}

	// Ban 1: Real SQLite DB constructors and direct database/sql.Open.
	dbSpec := banSpec{banID: "Ban 1 (real-db)", reason: "real SQLite DB constructor/opener"}
	addSel("database/sql", dbSpec, "Open")
	for _, mod := range uniqueModulePaths(modulePath) {
		cfg.bannedBlankImports[mod+"/internal/adapters/sqlite"] = banSpec{banID: "Ban 1 (real-db)", reason: "side-effect real SQLite adapter import"}
		cfg.bannedBlankImports[mod+"/internal/adapters/foundation"] = banSpec{banID: "Ban 1 (real-db)", reason: "side-effect real foundation adapter import"}
		addSel(mod+"/internal/adapters/sqlite", dbSpec, "Open", "New", "Initialize")
		addSel(mod+"/internal/adapters/foundation", dbSpec, "Open", "New", "Initialize")
		cfg.portbandImports[mod+"/internal/testutil/portband"] = true
	}

	// Ban 2: Real git / OS subprocesses.
	execSpec := banSpec{banID: "Ban 2 (real-exec)", reason: "real OS subprocess launch"}
	addSel("os/exec", execSpec, "Command", "CommandContext")
	addSel("os", execSpec, "StartProcess")
	addSel("syscall", execSpec, "ForkExec", "Exec")

	// Ban 3: Real OS signals / file locks (including service.OpenWriter/OpenRecoveryWriter which call syscall.Flock).
	sigSpec := banSpec{banID: "Ban 3 (real-signal-lock)", reason: "real OS signal or file lock"}
	addSel("syscall", sigSpec, "SIGKILL", "SIGTERM", "Kill", "Flock")
	addSel("golang.org/x/sys/unix", sigSpec, "Kill", "Flock")
	addSel("os", sigSpec, "FindProcess")
	for _, mod := range uniqueModulePaths(modulePath) {
		addSel(mod+"/internal/application/service", sigSpec, "OpenWriter", "OpenRecoveryWriter")
	}

	// Ban 4: Real OS disk filesystem.
	fsSpec := banSpec{banID: "Ban 4 (real-fs)", reason: "real OS disk filesystem access"}
	addSel("os", fsSpec,
		"MkdirTemp", "CreateTemp", "WriteFile", "ReadFile", "Create",
		"Open", "OpenFile", "Mkdir", "MkdirAll", "Remove", "RemoveAll",
		"Rename", "Chmod", "Symlink", "Link", "Lstat", "Stat",
		"ReadDir", "DirFS", "OpenRoot", "Truncate", "CopyFS", "Readlink",
	)
	addSel("path/filepath", fsSpec, "Walk", "WalkDir", "Glob", "EvalSymlinks")

	// Ban 5: Real OS network sockets.
	netSpec := banSpec{banID: "Ban 5 (real-net)", reason: "real OS network socket"}
	addSel("net", netSpec,
		"Listen", "ListenPacket", "ListenTCP", "ListenUDP", "ListenUnix",
		"Dial", "DialTimeout", "DialTCP", "DialUDP", "DialUnix",
		"ListenConfig", "Dialer",
	)
	addSel("crypto/tls", netSpec, "Listen", "Dial", "DialWithDialer")
	addSel("net/http", netSpec, "ListenAndServe", "ListenAndServeTLS")
	addSel("net/http/httptest", netSpec, "NewServer", "NewTLSServer", "NewUnstartedServer")

	// Ban 6: Real wall-clock waits and real clock constructors.
	clockSpec := banSpec{banID: "Ban 6 (real-clock)", reason: "real wall-clock wait or real clock"}
	addSel("time", clockSpec, "Sleep")
	for _, mod := range uniqueModulePaths(modulePath) {
		addSel(mod+"/internal/application/retention", clockSpec, "NewRealClock")
	}

	return cfg
}

func uniqueModulePaths(modulePath string) []string {
	out := []string{"haeryong.local/haeryong"}
	if modulePath != "" && modulePath != "haeryong.local/haeryong" {
		out = append(out, modulePath)
	}
	return out
}

var unqualifiedSubprocessHelpers = map[string]banSpec{
	"testBinary":  {banID: "Ban 2 (real-exec)", reason: "real subprocess binary launcher"},
	"startDaemon": {banID: "Ban 2 (real-exec)", reason: "real daemon subprocess launcher"},
	"initProfile": {banID: "Ban 2 (real-exec)", reason: "real profile subprocess launcher"},
	"cliTimeout":  {banID: "Ban 2 (real-exec)", reason: "real CLI subprocess launcher"},
}

func isLocalSQLiteAllowedPkg(relDir string) bool {
	switch relDir {
	case "internal/adapters/sqlite",
		"internal/adapters/foundation",
		"internal/adapters/clientstate",
		"internal/adapters/content/staging":
		return true
	}
	return relDir == "tests/integration" || strings.HasPrefix(relDir, "tests/integration/")
}

func isLocalSQLiteOrFSBan(banID string) bool {
	return banID == "Ban 1 (real-db)" || banID == "Ban 4 (real-fs)"
}

func allowLocalSQLiteFS(pf *parsedTestFile) bool {
	return !pf.hasUnitLabel &&
		isLocalSQLiteAllowedPkg(pf.relDir) &&
		strings.HasSuffix(pf.relPath, "_test.go") &&
		filepath.Base(pf.relPath) != "suite_test.go"
}

var sharedSetupGinkgoCalls = map[string]bool{
	"BeforeSuite":    true,
	"AfterSuite":     true,
	"BeforeEach":     true,
	"JustBeforeEach": true,
	"AfterEach":      true,
	"JustAfterEach":  true,
}

func checkSharedSuiteSetupBans(pf *parsedTestFile, cfg banConfig, taintedLocal map[string]taintedInfo) []string {
	if !allowLocalSQLiteFS(pf) {
		return nil
	}
	var violations []string
	pos := func(p token.Pos) string {
		position := pf.fset.Position(p)
		return fmt.Sprintf("%s:%d", pf.relPath, position.Line)
	}
	scanNode := func(node ast.Node, contextLabel string) {
		reason := ""
		w := makeBannedProbeWalker(pf, cfg, taintedLocal, isLocalSQLiteOrFSBan, &reason)
		switch n := node.(type) {
		case *ast.FuncDecl:
			w.walkDecl(n, false)
		case *ast.CallExpr:
			for _, arg := range n.Args {
				w.walkExpr(arg)
			}
		}
		if reason != "" {
			violations = append(violations, fmt.Sprintf("%s: shared-setup: %s in 1-B file uses local SQLite/FS (%s)", pos(node.Pos()), contextLabel, reason))
		}
	}

	// Check init() functions in any 1-B file (they run for unit specs in the same package).
	for _, decl := range pf.file.Decls {
		if fn, ok := decl.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name != nil && fn.Name.Name == "init" {
			scanNode(fn, "init()")
		}
	}

	// Check top-level/unscoped Ginkgo setup nodes (BeforeSuite/AfterSuite always; BeforeEach/AfterEach/etc. when outside a Label("integration") container).
	var walkTop func(node ast.Node, inIntegrationContainer bool)
	walkTop = func(node ast.Node, inIntegrationContainer bool) {
		ast.Inspect(node, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			for _, name := range []string{"Describe", "Context", "When"} {
				if isGinkgoCall(call.Fun, name, pf.ginkgoAliases) {
					hasInt := inIntegrationContainer || callHasLiteralLabel(call, "integration", pf.ginkgoAliases)
					for _, arg := range call.Args {
						walkTop(arg, hasInt)
					}
					return false
				}
			}
			for name := range sharedSetupGinkgoCalls {
				if isGinkgoCall(call.Fun, name, pf.ginkgoAliases) {
					if name == "BeforeSuite" || name == "AfterSuite" || !inIntegrationContainer {
						scanNode(call, name)
					}
					return false
				}
			}
			return true
		})
	}
	walkTop(pf.file, false)
	return violations
}

func callHasLiteralLabel(call *ast.CallExpr, want string, ginkgoAliases map[string]bool) bool {
	for _, arg := range call.Args {
		sub, ok := arg.(*ast.CallExpr)
		if !ok || !isGinkgoCall(sub.Fun, "Label", ginkgoAliases) {
			continue
		}
		for _, larg := range sub.Args {
			if lit, ok := larg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if val, err := strconv.Unquote(lit.Value); err == nil && val == want {
					return true
				}
			}
		}
	}
	return false
}

func readDryrunUnitFiles(root, dryrunPath string) (map[string]bool, error) {
	data, err := os.ReadFile(dryrunPath)
	if err != nil {
		return nil, fmt.Errorf("read dryrun %s: %w", dryrunPath, err)
	}
	type location struct {
		FileName string `json:"FileName"`
	}
	type spec struct {
		LeafNodeType                string     `json:"LeafNodeType"`
		LeafNodeLabels              []string   `json:"LeafNodeLabels"`
		ContainerHierarchyLabels    [][]string `json:"ContainerHierarchyLabels"`
		LeafNodeLocation            location   `json:"LeafNodeLocation"`
		ContainerHierarchyLocations []location `json:"ContainerHierarchyLocations"`
	}
	type suite struct {
		SpecReports []spec `json:"SpecReports"`
	}
	var suites []suite
	if err := json.Unmarshal(data, &suites); err != nil {
		return nil, fmt.Errorf("parse dryrun %s: %w", dryrunPath, err)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if resolved, err := filepath.EvalSymlinks(absRoot); err == nil {
		absRoot = resolved
	}
	record := func(out map[string]bool, fileName string) {
		if fileName == "" {
			return
		}
		absFile := fileName
		if !filepath.IsAbs(absFile) {
			absFile = filepath.Join(absRoot, absFile)
		}
		if resolved, err := filepath.EvalSymlinks(absFile); err == nil {
			absFile = resolved
		}
		if rel, err := filepath.Rel(absRoot, absFile); err == nil && !strings.HasPrefix(rel, "..") {
			out[filepath.ToSlash(rel)] = true
		}
	}
	out := map[string]bool{}
	unitSpecs := 0
	for _, s := range suites {
		for _, sp := range s.SpecReports {
			if sp.LeafNodeType != "It" && sp.LeafNodeType != "Specify" {
				continue
			}
			isUnit := false
			for _, l := range sp.LeafNodeLabels {
				if l == "unit" {
					isUnit = true
					break
				}
			}
			if !isUnit {
				for _, grp := range sp.ContainerHierarchyLabels {
					for _, l := range grp {
						if l == "unit" {
							isUnit = true
							break
						}
					}
					if isUnit {
						break
					}
				}
			}
			if !isUnit {
				continue
			}
			unitSpecs++
			before := len(out)
			record(out, sp.LeafNodeLocation.FileName)
			for _, loc := range sp.ContainerHierarchyLocations {
				record(out, loc.FileName)
			}
			if len(out) == before && sp.LeafNodeLocation.FileName == "" && len(sp.ContainerHierarchyLocations) == 0 {
				return nil, fmt.Errorf("dryrun %s: unit spec missing source location", dryrunPath)
			}
		}
	}
	if unitSpecs > 0 && len(out) == 0 {
		return nil, fmt.Errorf("dryrun %s: %d unit spec(s) observed but zero unit files resolved", dryrunPath, unitSpecs)
	}
	return out, nil
}

func isExcludedPath(relPosix string) bool {
	return strings.HasPrefix(relPosix, "internal/adapters/http/auth/browser/cmd/fixture/") ||
		strings.HasPrefix(relPosix, "tests/tools/checklayers/")
}

func isOptInOnlyBuildFile(file *ast.File) bool {
	for _, cg := range file.Comments {
		if cg.Pos() >= file.Package {
			break
		}
		for _, c := range cg.List {
			if !constraint.IsGoBuild(c.Text) {
				continue
			}
			expr, err := constraint.Parse(c.Text)
			if err != nil {
				return false
			}
			return isOptInOnlyConstraint(expr)
		}
	}
	return false
}

func isOptInOnlyConstraint(expr constraint.Expr) bool {
	evalFor := func(optInEnabled bool) bool {
		for _, goos := range []string{"darwin", "linux"} {
			for _, goarch := range []string{"arm64", "amd64"} {
				for _, cgo := range []bool{false, true} {
					for _, race := range []bool{false, true} {
						for _, osusergo := range []bool{false, true} {
							ok := expr.Eval(func(tag string) bool {
								if optInBuildTags[tag] {
									return optInEnabled
								}
								switch tag {
								case goos, goarch, "unix", "gc":
									return true
								case "cgo":
									return cgo
								case "race":
									return race
								case "osusergo":
									return osusergo
								default:
									// Standard Go release tags (go1.1 .. go1.27+) are true in default builds.
									if strings.HasPrefix(tag, "go1.") {
										return true
									}
									return false
								}
							})
							if ok {
								return true
							}
						}
					}
				}
			}
		}
		return false
	}
	// Excluded ONLY if default builds (incl. --race, gc, go1.N) on darwin/linux NEVER include the file
	// and enabling the approved opt-in tags DOES include it.
	return !evalFor(false) && evalFor(true)
}

func isTestHelperGoFile(relPosix string) bool {
	if !strings.HasSuffix(relPosix, ".go") || strings.HasSuffix(relPosix, "_test.go") {
		return false
	}
	if strings.HasPrefix(relPosix, "internal/application/storage/storagetest/") {
		return true
	}
	if strings.HasPrefix(relPosix, "internal/testutil/") && !strings.HasPrefix(relPosix, "internal/testutil/portband/") {
		return true
	}
	return false
}

func checkRoot(root string, cfg banConfig) ([]string, error) {
	return checkRootWithDryrun(root, cfg, nil)
}

func checkRootWithDryrun(root string, cfg banConfig, dryrunUnitFiles map[string]bool) ([]string, error) {
	var parsed []*parsedTestFile
	for _, base := range []string{"cmd", "internal", "tests"} {
		baseDir := filepath.Join(root, base)
		if _, err := os.Stat(baseDir); os.IsNotExist(err) {
			continue
		}
		err := filepath.WalkDir(baseDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if d.Name() == ".git" || d.Name() == "node_modules" {
					return filepath.SkipDir
				}
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			relPosix := filepath.ToSlash(rel)
			if !strings.HasSuffix(d.Name(), "_test.go") && !isTestHelperGoFile(relPosix) {
				return nil
			}
			relDir := filepath.ToSlash(filepath.Dir(rel))
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if err != nil {
				return fmt.Errorf("parse %s: %w", relPosix, err)
			}
			pf := analyzeFile(relPosix, relDir, file, fset)
			if dryrunUnitFiles[relPosix] {
				pf.hasUnitLabel = true
			}
			parsed = append(parsed, pf)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}

	var violations []string

	// Repo-wide Ginkgo Label(...) check across ALL *_test.go files regardless of build tags:
	// 1) Every Label(...) arg must be a string literal.
	// 2) No "persistence" or unknown label may appear in any leaf or container, even in build-tagged files.
	for _, pf := range parsed {
		violations = append(violations, checkAllGinkgoLabels(pf)...)
	}

	// Group checked (non-excluded) default-build test files by (relDir, pkgName)
	// for same-package tainted helper propagation.
	type pkgKey struct {
		dir     string
		pkgName string
	}
	byPkg := map[pkgKey][]*parsedTestFile{}
	for _, pf := range parsed {
		if pf.excluded {
			continue
		}
		k := pkgKey{dir: pf.relDir, pkgName: pf.pkgName}
		byPkg[k] = append(byPkg[k], pf)
	}

	taintedAlwaysByPkg := map[pkgKey]map[string]taintedInfo{}
	taintedLocalByPkg := map[pkgKey]map[string]taintedInfo{}
	for k, files := range byPkg {
		always := collectTaintedHelpers(files, cfg, false)
		if len(always) > 0 {
			taintedAlwaysByPkg[k] = always
		}
		local := collectTaintedHelpers(files, cfg, true)
		if len(local) > 0 {
			taintedLocalByPkg[k] = local
		}
	}

	for _, pf := range parsed {
		if pf.excluded {
			continue
		}
		k := pkgKey{dir: pf.relDir, pkgName: pf.pkgName}
		violations = append(violations, checkTestFile(pf, cfg, taintedAlwaysByPkg[k], taintedLocalByPkg[k])...)
		violations = append(violations, checkSharedSuiteSetupBans(pf, cfg, taintedLocalByPkg[k])...)
	}
	return violations, nil
}

func analyzeFile(relPosix, relDir string, file *ast.File, fset *token.FileSet) *parsedTestFile {
	pf := &parsedTestFile{
		relPath:       relPosix,
		relDir:        relDir,
		pkgName:       file.Name.Name,
		file:          file,
		fset:          fset,
		excluded:      isExcludedPath(relPosix) || isOptInOnlyBuildFile(file),
		imports:       map[string]string{},
		dotImports:    map[string]bool{},
		ginkgoAliases: map[string]bool{},
	}

	for _, spec := range file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		alias := defaultImportAlias(importPath)
		if spec.Name != nil {
			alias = spec.Name.Name
		}
		pf.allImports = append(pf.allImports, importEntry{alias: alias, path: importPath, pos: spec.Pos()})
		if alias == "." {
			pf.dotImports[importPath] = true
		} else if alias != "_" {
			pf.imports[alias] = importPath
		}
		if importPath == "github.com/onsi/ginkgo/v2" || importPath == "github.com/onsi/ginkgo" {
			if alias != "." && alias != "_" {
				pf.ginkgoAliases[alias] = true
			}
		}
	}
	return pf
}

func defaultImportAlias(importPath string) string {
	idx := strings.LastIndex(importPath, "/")
	if idx == -1 {
		return importPath
	}
	base := importPath[idx+1:]
	if len(base) >= 2 && base[0] == 'v' && base[1] >= '0' && base[1] <= '9' {
		if prev := strings.LastIndex(importPath[:idx], "/"); prev != -1 {
			return importPath[prev+1 : idx]
		}
		return importPath[:idx]
	}
	return base
}

func checkAllGinkgoLabels(pf *parsedTestFile) []string {
	if !pf.dotImports["github.com/onsi/ginkgo/v2"] && !pf.dotImports["github.com/onsi/ginkgo"] && len(pf.ginkgoAliases) == 0 {
		return nil
	}
	var violations []string
	pos := func(p token.Pos) string {
		position := pf.fset.Position(p)
		return fmt.Sprintf("%s:%d", pf.relPath, position.Line)
	}
	ast.Inspect(pf.file, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if !isGinkgoCall(call.Fun, "Label", pf.ginkgoAliases) {
			return true
		}
		if len(call.Args) == 0 {
			violations = append(violations, fmt.Sprintf("%s: Rule 1/2: Ginkgo Label() call requires a string literal layer label", pos(call.Pos())))
			return true
		}
		primaries := map[string]bool{}
		hasDeploy := false
		for _, arg := range call.Args {
			lit, ok := arg.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				violations = append(violations, fmt.Sprintf("%s: Rule 1/2: Ginkgo Label(...) argument must be a string literal (non-literal label cannot be verified statically)", pos(arg.Pos())))
				continue
			}
			val, err := strconv.Unquote(lit.Value)
			if err != nil {
				violations = append(violations, fmt.Sprintf("%s: Rule 1/2: invalid string literal in Ginkgo Label(...)", pos(arg.Pos())))
				continue
			}
			if val == "persistence" {
				violations = append(violations, fmt.Sprintf("%s: Rule 1/2: forbidden retired Label(%q) found in %s", pos(arg.Pos()), val, pf.relPath))
			} else if !allowedLayerLabels[val] {
				violations = append(violations, fmt.Sprintf("%s: Rule 1/2: unknown Ginkgo Label(%q) found in %s", pos(arg.Pos()), val, pf.relPath))
			} else if val == "deploy" {
				hasDeploy = true
			} else if primaryLayerLabels[val] {
				primaries[val] = true
				if val == "unit" {
					pf.hasUnitLabel = true
				}
			}
		}
		if len(primaries) > 1 {
			keys := make([]string, 0, len(primaries))
			for k := range primaries {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			violations = append(violations, fmt.Sprintf("%s: Rule 1/2: mixed primary layer labels %v in Ginkgo Label(...) in %s", pos(call.Pos()), keys, pf.relPath))
		}
		if hasDeploy {
			for k := range primaries {
				if manualLayerLabels[k] {
					violations = append(violations, fmt.Sprintf("%s: Rule 1/2: forbidden \"deploy\" modifier paired with manual label %q in %s", pos(call.Pos()), k, pf.relPath))
				}
			}
		}
		return true
	})
	return violations
}

func isGinkgoCall(fun ast.Expr, name string, ginkgoAliases map[string]bool) bool {
	switch expr := fun.(type) {
	case *ast.Ident:
		return expr.Name == name
	case *ast.SelectorExpr:
		if x, ok := expr.X.(*ast.Ident); ok && expr.Sel.Name == name {
			return ginkgoAliases[x.Name]
		}
	}
	return false
}

func unqualifiedSamePkgBan(pf *parsedTestFile, name string) (banSpec, bool) {
	if (pf.relDir == "internal/adapters/sqlite" && pf.pkgName == "sqlite") ||
		(pf.relDir == "internal/adapters/foundation" && pf.pkgName == "foundation") {
		if name == "Open" || name == "New" || name == "Initialize" {
			return banSpec{banID: "Ban 1 (real-db)", reason: "unqualified real SQLite/foundation constructor " + name}, true
		}
	}
	if pf.relDir == "internal/application/retention" && pf.pkgName == "retention" && name == "NewRealClock" {
		return banSpec{banID: "Ban 6 (real-clock)", reason: "unqualified real clock constructor NewRealClock"}, true
	}
	if spec, ok := unqualifiedSubprocessHelpers[name]; ok {
		return spec, true
	}
	return banSpec{}, false
}

func matchSelectorBan(pf *parsedTestFile, cfg banConfig, sel *ast.SelectorExpr, shadowed func(string) bool) (banSpec, string, bool) {
	// Ban 4: Any .TempDir selector/method call (e.g., t.TempDir(), GinkgoT().TempDir()).
	if sel.Sel.Name == "TempDir" {
		return banSpec{banID: "Ban 4 (real-fs)", reason: "real temporary directory helper"}, ".TempDir()", true
	}
	xIdent, ok := sel.X.(*ast.Ident)
	if !ok || shadowed(xIdent.Name) {
		return banSpec{}, "", false
	}
	impPath, isImport := pf.imports[xIdent.Name]
	if !isImport {
		return banSpec{}, "", false
	}
	if symMap := cfg.bannedSelectors[impPath]; symMap != nil {
		if spec, banned := symMap[sel.Sel.Name]; banned {
			return spec, fmt.Sprintf("%s.%s (from %q)", xIdent.Name, sel.Sel.Name, impPath), true
		}
	}
	return banSpec{}, "", false
}

func matchIdentBan(pf *parsedTestFile, cfg banConfig, id *ast.Ident, shadowed func(string) bool) (banSpec, string, bool) {
	if shadowed(id.Name) {
		return banSpec{}, "", false
	}
	// Check dot-imported packages for banned symbols.
	for impPath := range pf.dotImports {
		if symMap := cfg.bannedSelectors[impPath]; symMap != nil {
			if spec, banned := symMap[id.Name]; banned {
				return spec, fmt.Sprintf("dot-imported %s (from %q)", id.Name, impPath), true
			}
		}
	}
	// Check same-package unqualified constructors and subprocess launcher helpers.
	if spec, banned := unqualifiedSamePkgBan(pf, id.Name); banned {
		return spec, id.Name, true
	}
	return banSpec{}, "", false
}

func receiverBaseTypeName(recv *ast.FieldList) string {
	if recv == nil || len(recv.List) == 0 {
		return ""
	}
	expr := recv.List[0].Type
	for {
		switch t := expr.(type) {
		case *ast.StarExpr:
			expr = t.X
		case *ast.IndexExpr:
			expr = t.X
		case *ast.IndexListExpr:
			expr = t.X
		case *ast.ParenExpr:
			expr = t.X
		case *ast.Ident:
			return t.Name
		default:
			return ""
		}
	}
}

func includeHelperSymbol(name string, isFunc bool) bool {
	if name == "" || name == "_" || name == "init" {
		return false
	}
	if isFunc && strings.HasPrefix(name, "Test") {
		return false
	}
	return true
}

func collectPackageLevelSymbols(file *ast.File) []string {
	var names []string
	for _, decl := range file.Decls {
		switch d := decl.(type) {
		case *ast.FuncDecl:
			if d.Recv != nil || d.Name == nil {
				continue
			}
			if includeHelperSymbol(d.Name.Name, true) {
				names = append(names, d.Name.Name)
			}
		case *ast.GenDecl:
			if d.Tok != token.VAR && d.Tok != token.CONST && d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				switch s := spec.(type) {
				case *ast.ValueSpec:
					for _, id := range s.Names {
						if includeHelperSymbol(id.Name, false) {
							names = append(names, id.Name)
						}
					}
				case *ast.TypeSpec:
					if s.Name != nil && includeHelperSymbol(s.Name.Name, false) {
						names = append(names, s.Name.Name)
					}
				}
			}
		}
	}
	return names
}

func collectTaintedHelpers(files []*parsedTestFile, cfg banConfig, localOnly bool) map[string]taintedInfo {
	syms := map[string]taintedInfo{}
	matchBan := func(banID string) bool {
		return isLocalSQLiteOrFSBan(banID) == localOnly
	}

	// Seed helpers from any checked file that directly imports a banned package (e.g. modernc.org/sqlite, os/exec).
	for _, pf := range files {
		for _, imp := range pf.allImports {
			if spec, banned := cfg.bannedImports[imp.path]; banned && matchBan(spec.banID) {
				for _, name := range collectPackageLevelSymbols(pf.file) {
					if _, exists := syms[name]; !exists {
						syms[name] = taintedInfo{file: pf.relPath, reason: fmt.Sprintf("%s (%s %q)", spec.banID, spec.reason, imp.path)}
					}
				}
				break
			}
			if !localOnly && cfg.portbandImports[imp.path] && pf.relDir != "internal/testutil/portband" {
				for _, name := range collectPackageLevelSymbols(pf.file) {
					if _, exists := syms[name]; !exists {
						syms[name] = taintedInfo{file: pf.relPath, reason: fmt.Sprintf("Ban 5 (real-net) (real OS TCP portband helper %q)", imp.path)}
					}
				}
				break
			}
		}
	}

	// Fixed-point propagation across same-package *_test.go declarations.
	changed := true
	for changed {
		changed = false
		for _, pf := range files {
			for _, decl := range pf.file.Decls {
				switch d := decl.(type) {
				case *ast.FuncDecl:
					if d.Name == nil || d.Body == nil {
						continue
					}
					if d.Recv == nil && d.Name.Name == "init" {
						// Track runtime assignments to package-level vars inside init() (e.g. fn = openLocalDB).
						ast.Inspect(d.Body, func(n ast.Node) bool {
							assign, ok := n.(*ast.AssignStmt)
							if !ok || assign.Tok != token.ASSIGN {
								return true
							}
							var rhsReason string
							for _, rhs := range assign.Rhs {
								if r, tainted := exprUsesBanned(pf, rhs, cfg, syms, matchBan); tainted {
									rhsReason = r
									break
								}
							}
							if rhsReason == "" {
								return true
							}
							for _, lhs := range assign.Lhs {
								id, ok := lhs.(*ast.Ident)
								if !ok || !includeHelperSymbol(id.Name, false) {
									continue
								}
								if _, already := syms[id.Name]; !already {
									syms[id.Name] = taintedInfo{file: pf.relPath, reason: rhsReason}
									changed = true
								}
							}
							return true
						})
						continue
					}
					if d.Recv == nil {
						name := d.Name.Name
						if !includeHelperSymbol(name, true) {
							continue
						}
						if _, already := syms[name]; already {
							continue
						}
						if reason, ok := declUsesBanned(pf, d, cfg, syms, matchBan); ok {
							syms[name] = taintedInfo{file: pf.relPath, reason: reason}
							changed = true
						}
					} else {
						recvType := receiverBaseTypeName(d.Recv)
						if !includeHelperSymbol(recvType, false) {
							continue
						}
						if _, already := syms[recvType]; already {
							continue
						}
						if reason, ok := declUsesBanned(pf, d, cfg, syms, matchBan); ok {
							syms[recvType] = taintedInfo{file: pf.relPath, reason: reason}
							changed = true
						}
					}
				case *ast.GenDecl:
					if d.Tok == token.TYPE {
						for _, spec := range d.Specs {
							ts, ok := spec.(*ast.TypeSpec)
							if !ok || ts.Name == nil || !includeHelperSymbol(ts.Name.Name, false) {
								continue
							}
							if _, already := syms[ts.Name.Name]; already {
								continue
							}
							if reason, tainted := exprUsesBanned(pf, ts.Type, cfg, syms, matchBan); tainted {
								syms[ts.Name.Name] = taintedInfo{file: pf.relPath, reason: reason}
								changed = true
							}
						}
						continue
					}
					if d.Tok != token.VAR && d.Tok != token.CONST {
						continue
					}
					for _, spec := range d.Specs {
						vs, ok := spec.(*ast.ValueSpec)
						if !ok {
							continue
						}
						typeReason, typeTainted := "", false
						if vs.Type != nil {
							typeReason, typeTainted = exprUsesBanned(pf, vs.Type, cfg, syms, matchBan)
						}
						for i, id := range vs.Names {
							name := id.Name
							if !includeHelperSymbol(name, false) {
								continue
							}
							if _, already := syms[name]; already {
								continue
							}
							if typeTainted {
								syms[name] = taintedInfo{file: pf.relPath, reason: typeReason}
								changed = true
								continue
							}
							if len(vs.Values) == 0 {
								continue
							}
							var exprs []ast.Expr
							if len(vs.Values) == len(vs.Names) {
								exprs = []ast.Expr{vs.Values[i]}
							} else {
								exprs = vs.Values
							}
							for _, expr := range exprs {
								if reason, tainted := exprUsesBanned(pf, expr, cfg, syms, matchBan); tainted {
									syms[name] = taintedInfo{file: pf.relPath, reason: reason}
									changed = true
									break
								}
							}
						}
					}
				}
			}
		}
	}
	return syms
}

func makeBannedProbeWalker(pf *parsedTestFile, cfg banConfig, syms map[string]taintedInfo, matchBan func(string) bool, hitReason *string) *scopeWalker {
	return &scopeWalker{
		ginkgoAliases: pf.ginkgoAliases,
		onSelector: func(sel *ast.SelectorExpr, shadowed func(string) bool) {
			if *hitReason != "" {
				return
			}
			if spec, label, banned := matchSelectorBan(pf, cfg, sel, shadowed); banned && matchBan(spec.banID) {
				*hitReason = fmt.Sprintf("%s: %s", spec.banID, label)
			}
		},
		onIdentRef: func(id *ast.Ident, shadowed func(string) bool) {
			if *hitReason != "" || shadowed(id.Name) {
				return
			}
			if spec, label, banned := matchIdentBan(pf, cfg, id, shadowed); banned && matchBan(spec.banID) {
				*hitReason = fmt.Sprintf("%s: %s", spec.banID, label)
				return
			}
			if info, ok := syms[id.Name]; ok {
				*hitReason = info.reason
			}
		},
	}
}

func declUsesBanned(pf *parsedTestFile, fn *ast.FuncDecl, cfg banConfig, syms map[string]taintedInfo, matchBan func(string) bool) (string, bool) {
	reason := ""
	w := makeBannedProbeWalker(pf, cfg, syms, matchBan, &reason)
	w.walkDecl(fn, false)
	return reason, reason != ""
}

func exprUsesBanned(pf *parsedTestFile, expr ast.Expr, cfg banConfig, syms map[string]taintedInfo, matchBan func(string) bool) (string, bool) {
	reason := ""
	w := makeBannedProbeWalker(pf, cfg, syms, matchBan, &reason)
	w.walkExpr(expr)
	return reason, reason != ""
}

func checkTestFile(pf *parsedTestFile, cfg banConfig, taintedAlways, taintedLocal map[string]taintedInfo) []string {
	var violations []string
	allowLocal := allowLocalSQLiteFS(pf)
	pos := func(p token.Pos) string {
		position := pf.fset.Position(p)
		return fmt.Sprintf("%s:%d", pf.relPath, position.Line)
	}

	// Direct banned imports (Ban 1 modernc.org/sqlite, Ban 2 os/exec, Ban 4 io/ioutil, Ban 5 portband) and blank DB adapter imports.
	for _, imp := range pf.allImports {
		if spec, banned := cfg.bannedImports[imp.path]; banned {
			if allowLocal && isLocalSQLiteOrFSBan(spec.banID) {
				continue
			}
			violations = append(violations, fmt.Sprintf("%s: %s: test file imports forbidden package %q (%s)", pos(imp.pos), spec.banID, imp.path, spec.reason))
		} else if cfg.portbandImports[imp.path] && pf.relDir != "internal/testutil/portband" {
			violations = append(violations, fmt.Sprintf("%s: Ban 5 (real-net): test file imports forbidden real-socket helper %q", pos(imp.pos), imp.path))
		} else if imp.alias == "_" {
			if spec, banned := cfg.bannedBlankImports[imp.path]; banned {
				if allowLocal && isLocalSQLiteOrFSBan(spec.banID) {
					continue
				}
				violations = append(violations, fmt.Sprintf("%s: %s: test file blank-imports forbidden package %q (%s)", pos(imp.pos), spec.banID, imp.path, spec.reason))
			}
		}
	}

	selfDeclared := map[string]bool{}
	for _, name := range collectPackageLevelSymbols(pf.file) {
		selfDeclared[name] = true
	}

	w := &scopeWalker{
		ginkgoAliases: pf.ginkgoAliases,
		onSelector: func(sel *ast.SelectorExpr, shadowed func(string) bool) {
			if spec, label, banned := matchSelectorBan(pf, cfg, sel, shadowed); banned {
				if allowLocal && isLocalSQLiteOrFSBan(spec.banID) {
					return
				}
				violations = append(violations, fmt.Sprintf("%s: %s: test file uses forbidden %s (%s)", pos(sel.Pos()), spec.banID, label, spec.reason))
			}
		},
		onIdentRef: func(id *ast.Ident, shadowed func(string) bool) {
			if shadowed(id.Name) {
				return
			}
			if spec, label, banned := matchIdentBan(pf, cfg, id, shadowed); banned {
				if allowLocal && isLocalSQLiteOrFSBan(spec.banID) {
					return
				}
				violations = append(violations, fmt.Sprintf("%s: %s: test file references forbidden %s (%s)", pos(id.Pos()), spec.banID, label, spec.reason))
				return
			}
			if !selfDeclared[id.Name] {
				if len(taintedAlways) > 0 {
					if info, ok := taintedAlways[id.Name]; ok && info.file != pf.relPath {
						violations = append(violations, fmt.Sprintf("%s: tainted-helper: test file references helper symbol %q declared in %s (%s)", pos(id.Pos()), id.Name, info.file, info.reason))
						return
					}
				}
				if !allowLocal && len(taintedLocal) > 0 {
					if info, ok := taintedLocal[id.Name]; ok && info.file != pf.relPath {
						violations = append(violations, fmt.Sprintf("%s: tainted-helper: test file references helper symbol %q declared in %s (%s)", pos(id.Pos()), id.Name, info.file, info.reason))
					}
				}
			}
		},
	}
	w.walkFile(pf.file)
	return violations
}

// scopeWalker traverses a Go AST while maintaining lexical variable scopes.
type scopeWalker struct {
	ginkgoAliases map[string]bool
	scopes        []map[string]bool
	onSelector    func(sel *ast.SelectorExpr, shadowed func(string) bool)
	onIdentRef    func(id *ast.Ident, shadowed func(string) bool)
}

func (w *scopeWalker) pushScope() {
	w.scopes = append(w.scopes, map[string]bool{})
}

func (w *scopeWalker) popScope() {
	w.scopes = w.scopes[:len(w.scopes)-1]
}

func (w *scopeWalker) declare(name string) {
	if name == "" || name == "_" || len(w.scopes) == 0 {
		return
	}
	w.scopes[len(w.scopes)-1][name] = true
}

func (w *scopeWalker) isShadowed(name string) bool {
	for i := len(w.scopes) - 1; i >= 0; i-- {
		if w.scopes[i][name] {
			return true
		}
	}
	return false
}

func (w *scopeWalker) walkFile(file *ast.File) {
	for _, decl := range file.Decls {
		w.walkDecl(decl, false)
	}
}

func (w *scopeWalker) walkDecl(decl ast.Decl, local bool) {
	switch d := decl.(type) {
	case *ast.FuncDecl:
		w.pushScope()
		if d.Recv != nil {
			w.walkFieldList(d.Recv, true)
		}
		w.walkFuncType(d.Type, true)
		if d.Body != nil {
			w.walkBlockStmt(d.Body, false)
		}
		w.popScope()
	case *ast.GenDecl:
		for _, spec := range d.Specs {
			switch s := spec.(type) {
			case *ast.ValueSpec:
				if s.Type != nil {
					w.walkExpr(s.Type)
				}
				for _, v := range s.Values {
					w.walkExpr(v)
				}
				if local {
					for _, id := range s.Names {
						w.declare(id.Name)
					}
				}
			case *ast.TypeSpec:
				if local && s.Name != nil {
					w.declare(s.Name.Name)
				}
				if s.TypeParams != nil {
					w.pushScope()
					w.walkFieldList(s.TypeParams, true)
					w.walkExpr(s.Type)
					w.popScope()
				} else {
					w.walkExpr(s.Type)
				}
			}
		}
	}
}

func (w *scopeWalker) walkFuncType(ft *ast.FuncType, declareParams bool) {
	if ft == nil {
		return
	}
	if ft.TypeParams != nil {
		w.walkFieldList(ft.TypeParams, declareParams)
	}
	if ft.Params != nil {
		w.walkFieldList(ft.Params, declareParams)
	}
	if ft.Results != nil {
		w.walkFieldList(ft.Results, declareParams)
	}
}

func (w *scopeWalker) walkFieldList(fl *ast.FieldList, declareNames bool) {
	if fl == nil {
		return
	}
	for _, field := range fl.List {
		if field.Type != nil {
			w.walkExpr(field.Type)
		}
		if declareNames {
			for _, id := range field.Names {
				w.declare(id.Name)
			}
		}
	}
}

func (w *scopeWalker) walkBlockStmt(block *ast.BlockStmt, pushNewScope bool) {
	if block == nil {
		return
	}
	if pushNewScope {
		w.pushScope()
		defer w.popScope()
	}
	for _, stmt := range block.List {
		w.walkStmt(stmt)
	}
}

func (w *scopeWalker) walkStmt(stmt ast.Stmt) {
	if stmt == nil {
		return
	}
	switch s := stmt.(type) {
	case *ast.DeclStmt:
		w.walkDecl(s.Decl, true)
	case *ast.LabeledStmt:
		w.walkStmt(s.Stmt)
	case *ast.ExprStmt:
		w.walkExpr(s.X)
	case *ast.SendStmt:
		w.walkExpr(s.Chan)
		w.walkExpr(s.Value)
	case *ast.IncDecStmt:
		w.walkExpr(s.X)
	case *ast.AssignStmt:
		for _, rhs := range s.Rhs {
			w.walkExpr(rhs)
		}
		if s.Tok == token.DEFINE {
			for _, lhs := range s.Lhs {
				if id, ok := lhs.(*ast.Ident); ok {
					w.declare(id.Name)
				} else {
					w.walkExpr(lhs)
				}
			}
		} else {
			for _, lhs := range s.Lhs {
				w.walkExpr(lhs)
			}
		}
	case *ast.GoStmt:
		w.walkExpr(s.Call)
	case *ast.DeferStmt:
		w.walkExpr(s.Call)
	case *ast.ReturnStmt:
		for _, r := range s.Results {
			w.walkExpr(r)
		}
	case *ast.BlockStmt:
		w.walkBlockStmt(s, true)
	case *ast.IfStmt:
		w.pushScope()
		w.walkStmt(s.Init)
		w.walkExpr(s.Cond)
		w.walkBlockStmt(s.Body, true)
		w.walkStmt(s.Else)
		w.popScope()
	case *ast.SwitchStmt:
		w.pushScope()
		w.walkStmt(s.Init)
		w.walkExpr(s.Tag)
		w.walkBlockStmt(s.Body, false)
		w.popScope()
	case *ast.TypeSwitchStmt:
		w.pushScope()
		w.walkStmt(s.Init)
		switch assign := s.Assign.(type) {
		case *ast.AssignStmt:
			for _, rhs := range assign.Rhs {
				w.walkExpr(rhs)
			}
			for _, lhs := range assign.Lhs {
				if id, ok := lhs.(*ast.Ident); ok {
					w.declare(id.Name)
				}
			}
		case *ast.ExprStmt:
			w.walkExpr(assign.X)
		}
		w.walkBlockStmt(s.Body, false)
		w.popScope()
	case *ast.CaseClause:
		for _, e := range s.List {
			w.walkExpr(e)
		}
		w.pushScope()
		for _, st := range s.Body {
			w.walkStmt(st)
		}
		w.popScope()
	case *ast.SelectStmt:
		w.walkBlockStmt(s.Body, true)
	case *ast.CommClause:
		w.pushScope()
		w.walkStmt(s.Comm)
		for _, st := range s.Body {
			w.walkStmt(st)
		}
		w.popScope()
	case *ast.ForStmt:
		w.pushScope()
		w.walkStmt(s.Init)
		w.walkExpr(s.Cond)
		w.walkStmt(s.Post)
		w.walkBlockStmt(s.Body, true)
		w.popScope()
	case *ast.RangeStmt:
		w.pushScope()
		w.walkExpr(s.X)
		if s.Tok == token.DEFINE {
			if id, ok := s.Key.(*ast.Ident); ok {
				w.declare(id.Name)
			} else {
				w.walkExpr(s.Key)
			}
			if id, ok := s.Value.(*ast.Ident); ok {
				w.declare(id.Name)
			} else {
				w.walkExpr(s.Value)
			}
		} else {
			w.walkExpr(s.Key)
			w.walkExpr(s.Value)
		}
		w.walkBlockStmt(s.Body, true)
		w.popScope()
	}
}

func (w *scopeWalker) walkExpr(expr ast.Expr) {
	if expr == nil {
		return
	}
	switch e := expr.(type) {
	case *ast.Ident:
		if w.onIdentRef != nil {
			w.onIdentRef(e, w.isShadowed)
		}
	case *ast.CallExpr:
		w.walkExpr(e.Fun)
		for _, arg := range e.Args {
			w.walkExpr(arg)
		}
	case *ast.SelectorExpr:
		if w.onSelector != nil {
			w.onSelector(e, w.isShadowed)
		}
		w.walkExpr(e.X)
	case *ast.FuncLit:
		w.pushScope()
		w.walkFuncType(e.Type, true)
		w.walkBlockStmt(e.Body, false)
		w.popScope()
	case *ast.CompositeLit:
		w.walkExpr(e.Type)
		isKeyExpr := isMapOrSliceOrArrayType(e.Type)
		for _, elt := range e.Elts {
			if kv, ok := elt.(*ast.KeyValueExpr); ok {
				if isKeyExpr {
					w.walkExpr(kv.Key)
				}
				w.walkExpr(kv.Value)
			} else {
				w.walkExpr(elt)
			}
		}
	case *ast.ParenExpr:
		w.walkExpr(e.X)
	case *ast.IndexExpr:
		w.walkExpr(e.X)
		w.walkExpr(e.Index)
	case *ast.IndexListExpr:
		w.walkExpr(e.X)
		for _, idx := range e.Indices {
			w.walkExpr(idx)
		}
	case *ast.SliceExpr:
		w.walkExpr(e.X)
		w.walkExpr(e.Low)
		w.walkExpr(e.High)
		w.walkExpr(e.Max)
	case *ast.TypeAssertExpr:
		w.walkExpr(e.X)
		w.walkExpr(e.Type)
	case *ast.StarExpr:
		w.walkExpr(e.X)
	case *ast.UnaryExpr:
		w.walkExpr(e.X)
	case *ast.BinaryExpr:
		w.walkExpr(e.X)
		w.walkExpr(e.Y)
	case *ast.KeyValueExpr:
		w.walkExpr(e.Key)
		w.walkExpr(e.Value)
	case *ast.ArrayType:
		w.walkExpr(e.Len)
		w.walkExpr(e.Elt)
	case *ast.StructType:
		w.walkFieldList(e.Fields, false)
	case *ast.FuncType:
		w.walkFuncType(e, false)
	case *ast.InterfaceType:
		w.walkFieldList(e.Methods, false)
	case *ast.MapType:
		w.walkExpr(e.Key)
		w.walkExpr(e.Value)
	case *ast.ChanType:
		w.walkExpr(e.Value)
	case *ast.Ellipsis:
		w.walkExpr(e.Elt)
	}
}

func isMapOrSliceOrArrayType(t ast.Expr) bool {
	if t == nil {
		return false
	}
	switch t.(type) {
	case *ast.MapType, *ast.ArrayType:
		return true
	}
	return false
}
