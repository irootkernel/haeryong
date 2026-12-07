package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

type allowlistKey struct {
	file  string
	title string
}

// Closed 4-spec pre-DB allowlist verified in docs/testing/test-pyramid-audit.md Section 4.1.
var closedPreDBAllowlist = map[allowlistKey]map[string]bool{
	{
		file:  "cmd/haeryong/context_refs_test.go",
		title: "T-014-05-03 bounds ambient values and emits one diagnostic per invocation",
	}: {"run": true},
	{
		file:  "cmd/haeryong/context_refs_test.go",
		title: "T-014-05-04 daemon entry clears context without inheriting attribution in a helper",
	}: {"run": true},
	{
		file:  "cmd/haeryong/context_refs_test.go",
		title: "T-014-05-03 C2 invalid request-file refs exit 2 before creating pending or lock files",
	}: {"run": true},
	{
		file:  "cmd/haeryong/doctor_unit_test.go",
		title: "TestProductHandlerHostSeparationExplicit443AndLocalDoctorGuidance",
	}: {"cli": true},
}

var allowlistPackages = map[string]bool{
	"cmd/haeryong":                   true,
	"internal/adapters/sqlite":       true,
	"internal/adapters/foundation":   true,
	"internal/adapters/localcontrol": true,
}

type parsedTestFile struct {
	relPath           string
	relDir            string
	pkgName           string
	file              *ast.File
	fset              *token.FileSet
	hasUnitLabel      bool
	imports           map[string]string // local alias -> import path ("." for dot import)
	dotImports        map[string]bool   // import paths dot-imported
	ginkgoAliases     map[string]bool
	bannedImportPaths []string
	bannedImportNames map[string]string // local alias -> import path
	serviceAliases    map[string]bool
	serviceDotImport  bool
}

type dryRunInfo struct {
	unitFiles       map[string]bool
	allowlistCounts map[allowlistKey]int
}

type dryRunLocation struct {
	FileName string `json:"FileName"`
}

type dryRunSpec struct {
	LeafNodeType                string           `json:"LeafNodeType"`
	LeafNodeText                string           `json:"LeafNodeText"`
	LeafNodeLabels              []string         `json:"LeafNodeLabels"`
	ContainerHierarchyLabels    [][]string       `json:"ContainerHierarchyLabels"`
	LeafNodeLocation            dryRunLocation   `json:"LeafNodeLocation"`
	ContainerHierarchyLocations []dryRunLocation `json:"ContainerHierarchyLocations"`
}

type dryRunSuite struct {
	SpecReports []dryRunSpec `json:"SpecReports"`
}

func loadDryRunInfo(root, reportPath string) (*dryRunInfo, error) {
	info := &dryRunInfo{
		unitFiles:       map[string]bool{},
		allowlistCounts: map[allowlistKey]int{},
	}
	if reportPath == "" {
		return info, nil
	}
	data, err := os.ReadFile(reportPath)
	if err != nil {
		return nil, fmt.Errorf("read dryrun report %s: %w", reportPath, err)
	}
	var suites []dryRunSuite
	if err := json.Unmarshal(data, &suites); err != nil {
		return nil, fmt.Errorf("parse dryrun report %s: %w", reportPath, err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		resolvedRoot = root
	}
	normRel := func(fileName string) string {
		if fileName == "" {
			return ""
		}
		absPath := fileName
		if !filepath.IsAbs(absPath) {
			absPath = filepath.Join(root, absPath)
		}
		if eval, err := filepath.EvalSymlinks(absPath); err == nil {
			absPath = eval
		}
		rel, err := filepath.Rel(resolvedRoot, absPath)
		if err != nil {
			rel, err = filepath.Rel(root, fileName)
			if err != nil {
				return ""
			}
		}
		relPosix := filepath.ToSlash(rel)
		if strings.HasPrefix(relPosix, "../") {
			return ""
		}
		return relPosix
	}

	for _, suite := range suites {
		for _, spec := range suite.SpecReports {
			if spec.LeafNodeType != "It" && spec.LeafNodeType != "Specify" {
				continue
			}
			isUnit := false
			for _, l := range spec.LeafNodeLabels {
				if l == "unit" {
					isUnit = true
				}
			}
			for _, grp := range spec.ContainerHierarchyLabels {
				for _, l := range grp {
					if l == "unit" {
						isUnit = true
					}
				}
			}
			leafRel := normRel(spec.LeafNodeLocation.FileName)
			if isUnit {
				if leafRel != "" {
					info.unitFiles[leafRel] = true
				}
				for _, loc := range spec.ContainerHierarchyLocations {
					if cRel := normRel(loc.FileName); cRel != "" {
						info.unitFiles[cRel] = true
					}
				}
			}
			if leafRel != "" {
				key := allowlistKey{file: leafRel, title: spec.LeafNodeText}
				if closedPreDBAllowlist[key] != nil {
					info.allowlistCounts[key]++
				}
			}
		}
	}
	return info, nil
}

func main() {
	rootFlag := flag.String("root", ".", "repository root directory")
	dryRunFlag := flag.String("dryrun", "", "optional path to Ginkgo --dry-run JSON report")
	flag.Parse()

	root, err := filepath.Abs(*rootFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "checklayers: resolve root: %v\n", err)
		os.Exit(2)
	}

	dryInfo, err := loadDryRunInfo(root, *dryRunFlag)
	if err != nil {
		fmt.Fprintf(os.Stderr, "checklayers: %v\n", err)
		os.Exit(2)
	}

	modulePath := readModulePath(filepath.Join(root, "go.mod"))
	bannedImports := buildBannedImports(modulePath)
	serviceImports := buildServiceImports(modulePath)

	violations, err := checkRoot(root, bannedImports, serviceImports, dryInfo)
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

func buildBannedImports(modulePath string) map[string]bool {
	m := map[string]bool{
		"modernc.org/sqlite": true,
		"haeryong.local/haeryong/internal/adapters/sqlite":     true,
		"haeryong.local/haeryong/internal/adapters/foundation": true,
	}
	if modulePath != "" {
		m[modulePath+"/internal/adapters/sqlite"] = true
		m[modulePath+"/internal/adapters/foundation"] = true
	}
	return m
}

func buildServiceImports(modulePath string) map[string]bool {
	m := map[string]bool{
		"haeryong.local/haeryong/internal/application/service": true,
	}
	if modulePath != "" {
		m[modulePath+"/internal/application/service"] = true
	}
	return m
}

func checkRoot(root string, bannedImports, serviceImports map[string]bool, dryInfo *dryRunInfo) ([]string, error) {
	if dryInfo == nil {
		dryInfo = &dryRunInfo{
			unitFiles:       map[string]bool{},
			allowlistCounts: map[allowlistKey]int{},
		}
	}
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
			if !strings.HasSuffix(d.Name(), "_test.go") {
				return nil
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			relPosix := filepath.ToSlash(rel)
			relDir := filepath.ToSlash(filepath.Dir(rel))
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return fmt.Errorf("parse %s: %w", relPosix, err)
			}
			pf := analyzeFile(relPosix, relDir, file, fset, bannedImports, serviceImports)
			if dryInfo.unitFiles[relPosix] {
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
	// Enforce runtime allowlist spec registration uniqueness from Ginkgo dry-run (catches loop-generated duplicates).
	for key, count := range dryInfo.allowlistCounts {
		if count > 1 {
			violations = append(violations, fmt.Sprintf("%s: Rule 2c: duplicate runtime allowlisted spec registration %q (observed %d times in dry-run; closed 4-spec allowlist permits at most one)", key.file, key.title, count))
		}
	}
	// Repo-wide Ginkgo Label(...) check across ALL *_test.go files regardless of build tags:
	// 1) Every Label(...) arg must be a string literal (prevents variable-based Label(layer) bypass of AST/selection).
	// 2) No "persistence" or unknown label may appear in any leaf or container, even in build-tagged files.
	for _, pf := range parsed {
		violations = append(violations, checkAllGinkgoLabels(pf)...)
	}

	// Group parsed test files by (relDir, pkgName) for Rule 2b.
	type pkgKey struct {
		dir     string
		pkgName string
	}
	byPkg := map[pkgKey][]*parsedTestFile{}
	for _, pf := range parsed {
		k := pkgKey{dir: pf.relDir, pkgName: pf.pkgName}
		byPkg[k] = append(byPkg[k], pf)
	}

	// Collect DB-helper package-level symbols in allowlist packages (Rule 2b).
	dbHelperSyms := map[pkgKey]map[string]string{} // pkgKey -> symName -> sourceFile
	for k, files := range byPkg {
		if !allowlistPackages[k.dir] {
			continue
		}
		syms := map[string]string{}
		for _, pf := range files {
			if !isDBHelperFile(pf) {
				continue
			}
			for _, name := range collectPackageLevelSymbols(pf.file) {
				if _, exists := syms[name]; !exists {
					syms[name] = pf.relPath
				}
			}
		}
		// In cmd/haeryong, also capture individual same-package *_test.go helper functions
		// that invoke banned entrypoints/subprocess launchers (e.g. testBinary, cliTimeout,
		// startDaemon, cliWithStderr) without tainting pure helpers like selection() in main_test.go.
		if k.dir == "cmd/haeryong" {
			collectCmdSubprocessHelpers(files, syms)
		}
		if len(syms) > 0 {
			dbHelperSyms[k] = syms
		}
	}

	for _, pf := range parsed {
		if !pf.hasUnitLabel {
			continue
		}
		k := pkgKey{dir: pf.relDir, pkgName: pf.pkgName}
		violations = append(violations, checkUnitFile(pf, dbHelperSyms[k])...)
	}
	return violations, nil
}

func analyzeFile(relPosix, relDir string, file *ast.File, fset *token.FileSet, bannedImports, serviceImports map[string]bool) *parsedTestFile {
	pf := &parsedTestFile{
		relPath:           relPosix,
		relDir:            relDir,
		pkgName:           file.Name.Name,
		file:              file,
		fset:              fset,
		imports:           map[string]string{},
		dotImports:        map[string]bool{},
		ginkgoAliases:     map[string]bool{},
		bannedImportNames: map[string]string{},
		serviceAliases:    map[string]bool{},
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
		if bannedImports[importPath] {
			pf.bannedImportPaths = append(pf.bannedImportPaths, importPath)
			if alias != "." && alias != "_" {
				pf.bannedImportNames[alias] = importPath
			}
		}
		if serviceImports[importPath] {
			if alias == "." {
				pf.serviceDotImport = true
			} else if alias != "_" {
				pf.serviceAliases[alias] = true
			}
		}
	}

	pf.hasUnitLabel = fileHasUnitLabel(file, pf.ginkgoAliases)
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

var allowedLayerLabels = map[string]bool{
	"unit":              true,
	"integration":       true,
	"manual_references": true,
	"manual_sc19":       true,
}

func checkAllGinkgoLabels(pf *parsedTestFile) []string {
	// Only check files that actually import Ginkgo.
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
			}
		}
		return true
	})
	return violations
}

func fileHasUnitLabel(file *ast.File, ginkgoAliases map[string]bool) bool {
	found := false
	ast.Inspect(file, func(n ast.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if !isGinkgoCall(call.Fun, "Label", ginkgoAliases) {
			return true
		}
		for _, arg := range call.Args {
			if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if val, err := strconv.Unquote(lit.Value); err == nil && val == "unit" {
					found = true
					return false
				}
			}
		}
		return true
	})
	return found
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

func isDBHelperFile(pf *parsedTestFile) bool {
	if len(pf.bannedImportPaths) > 0 {
		return true
	}
	// In package sqlite and package foundation, a same-package *_test.go file can
	// open a real database via unqualified Open/New/Initialize without importing
	// internal/adapters/sqlite or modernc.org/sqlite.
	if (pf.relDir == "internal/adapters/sqlite" && pf.pkgName == "sqlite") ||
		(pf.relDir == "internal/adapters/foundation" && pf.pkgName == "foundation") {
		if fileCallsUnqualified(pf.file, map[string]bool{"Open": true, "New": true, "Initialize": true}) {
			return true
		}
	}
	return false
}

func fileCallsUnqualified(file *ast.File, names map[string]bool) bool {
	found := false
	w := &scopeWalker{
		onIdentRef: func(id *ast.Ident, shadowed func(string) bool, _ []string) {
			if found {
				return
			}
			if names[id.Name] && !shadowed(id.Name) {
				found = true
			}
		},
	}
	w.walkFile(file)
	return found
}

var cmdBannedRefs = map[string]bool{
	"run":         true,
	"execute":     true,
	"cli":         true,
	"cliTimeout":  true,
	"initProfile": true,
	"startDaemon": true,
	"testBinary":  true,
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

func collectCmdSubprocessHelpers(files []*parsedTestFile, syms map[string]string) {
	// Fixed-point propagation over cmd/haeryong *_test.go declarations:
	// - non-method helper functions referencing banned/tainted symbols
	// - receiver methods referencing banned/tainted symbols (tainting the receiver type name)
	// - package-level var/const ValueSpecs initialized from banned/tainted symbols (e.g. var invoke = cliWithStderr)
	// Pure helpers such as selection() in main_test.go remain untainted.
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
					if d.Recv == nil {
						name := d.Name.Name
						if !includeHelperSymbol(name, true) {
							continue
						}
						if _, already := syms[name]; already || cmdBannedRefs[name] {
							continue
						}
						if declUsesCmdBanned(pf, d, syms) {
							syms[name] = pf.relPath
							changed = true
						}
					} else {
						recvType := receiverBaseTypeName(d.Recv)
						if !includeHelperSymbol(recvType, false) {
							continue
						}
						if _, already := syms[recvType]; already || cmdBannedRefs[recvType] {
							continue
						}
						if declUsesCmdBanned(pf, d, syms) {
							syms[recvType] = pf.relPath
							changed = true
						}
					}
				case *ast.GenDecl:
					if d.Tok != token.VAR && d.Tok != token.CONST {
						continue
					}
					for _, spec := range d.Specs {
						vs, ok := spec.(*ast.ValueSpec)
						if !ok {
							continue
						}
						typeTainted := vs.Type != nil && exprUsesCmdBanned(pf, vs.Type, syms)
						for i, id := range vs.Names {
							name := id.Name
							if !includeHelperSymbol(name, false) {
								continue
							}
							if _, already := syms[name]; already || cmdBannedRefs[name] {
								continue
							}
							if typeTainted {
								syms[name] = pf.relPath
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
								if exprUsesCmdBanned(pf, expr, syms) {
									syms[name] = pf.relPath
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
}

func makeCmdBannedWalker(pf *parsedTestFile, syms map[string]string, found *bool) *scopeWalker {
	return &scopeWalker{
		ginkgoAliases: pf.ginkgoAliases,
		onSelector: func(sel *ast.SelectorExpr, shadowed func(string) bool, _ []string) {
			if *found {
				return
			}
			if xIdent, ok := sel.X.(*ast.Ident); ok && !shadowed(xIdent.Name) && sel.Sel.Name == "OpenWriter" {
				if pf.serviceAliases[xIdent.Name] || xIdent.Name == "service" {
					*found = true
				}
			}
		},
		onIdentRef: func(id *ast.Ident, shadowed func(string) bool, _ []string) {
			if *found || shadowed(id.Name) {
				return
			}
			if pf.serviceDotImport && id.Name == "OpenWriter" {
				*found = true
				return
			}
			if cmdBannedRefs[id.Name] {
				*found = true
				return
			}
			if _, ok := syms[id.Name]; ok {
				*found = true
			}
		},
	}
}

func declUsesCmdBanned(pf *parsedTestFile, fn *ast.FuncDecl, syms map[string]string) bool {
	found := false
	w := makeCmdBannedWalker(pf, syms, &found)
	w.walkDecl(fn, false)
	return found
}

func exprUsesCmdBanned(pf *parsedTestFile, expr ast.Expr, syms map[string]string) bool {
	found := false
	w := makeCmdBannedWalker(pf, syms, &found)
	w.walkExpr(expr)
	return found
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

func includeHelperSymbol(name string, isFunc bool) bool {
	if name == "" || name == "_" || name == "init" {
		return false
	}
	if isFunc && strings.HasPrefix(name, "Test") {
		return false
	}
	return true
}

func checkUnitFile(pf *parsedTestFile, dbHelperSyms map[string]string) []string {
	var violations []string
	pos := func(p token.Pos) string {
		position := pf.fset.Position(p)
		return fmt.Sprintf("%s:%d", pf.relPath, position.Line)
	}

	// Rule 2a(1): Banned direct imports in every Label("unit") file repo-wide.
	for _, spec := range pf.file.Imports {
		importPath, err := strconv.Unquote(spec.Path.Value)
		if err != nil {
			continue
		}
		for _, banned := range pf.bannedImportPaths {
			if importPath == banned {
				violations = append(violations, fmt.Sprintf("%s: Rule 2a: unit test file imports banned DB package %q", pos(spec.Pos()), importPath))
				break
			}
		}
	}

	isCmdHaeryong := pf.relDir == "cmd/haeryong"
	isSQLitePkg := pf.relDir == "internal/adapters/sqlite" && pf.pkgName == "sqlite"
	isFoundationPkg := pf.relDir == "internal/adapters/foundation" && pf.pkgName == "foundation"
	isAllowlistPkg := allowlistPackages[pf.relDir]

	// Build file-local package-level symbols declared in THIS file so self-declarations
	// aren't misattributed to another DB-helper file.
	selfDeclared := map[string]bool{}
	for _, name := range collectPackageLevelSymbols(pf.file) {
		selfDeclared[name] = true
	}

	pkgDBEntrypoints := map[string]bool{
		"Open":       true,
		"New":        true,
		"Initialize": true,
	}

	// Enforce uniqueness of allowlisted spec registrations per file: a duplicate It/Specify
	// sharing an allowlisted title must never inherit the closed pre-DB exception.
	allowlistCounts := map[allowlistKey]int{}
	isAllowlisted := func(symbol string, specTitles []string) bool {
		for _, title := range specTitles {
			key := allowlistKey{file: pf.relPath, title: title}
			allowed := closedPreDBAllowlist[key]
			if allowed != nil && allowed[symbol] && allowlistCounts[key] == 1 {
				return true
			}
		}
		return false
	}

	w := &scopeWalker{
		ginkgoAliases: pf.ginkgoAliases,
		onSpecEnter: func(title string, p token.Pos) {
			key := allowlistKey{file: pf.relPath, title: title}
			if closedPreDBAllowlist[key] != nil {
				allowlistCounts[key]++
				if allowlistCounts[key] > 1 {
					violations = append(violations, fmt.Sprintf("%s: Rule 2c: duplicate allowlisted spec title %q in %s (closed 4-spec allowlist permits at most one registration per title)", pos(p), title, pf.relPath))
				}
			}
		},
		onCall: func(call *ast.CallExpr, shadowed func(string) bool, specTitles []string) {
			switch fun := call.Fun.(type) {
			case *ast.SelectorExpr:
				xIdent, ok := fun.X.(*ast.Ident)
				if !ok {
					return
				}
				// Rule 2a(2): Ban sqlite.New(...) / foundation.New(...) and aliased banned imports' New(...).
				if fun.Sel.Name == "New" {
					if impPath, ok := pf.bannedImportNames[xIdent.Name]; ok && !shadowed(xIdent.Name) {
						violations = append(violations, fmt.Sprintf("%s: Rule 2a: unit test calls %s.New (from %q)", pos(call.Pos()), xIdent.Name, impPath))
					} else if (xIdent.Name == "sqlite" || xIdent.Name == "foundation") && !shadowed(xIdent.Name) {
						violations = append(violations, fmt.Sprintf("%s: Rule 2a: unit test calls %s.New", pos(call.Pos()), xIdent.Name))
					}
				}
			}
		},
		onSelector: func(sel *ast.SelectorExpr, shadowed func(string) bool, _ []string) {
			xIdent, ok := sel.X.(*ast.Ident)
			if !ok || shadowed(xIdent.Name) {
				return
			}
			// Rule 2c: Ban service.OpenWriter (or aliased internal/application/service OpenWriter) in cmd/haeryong.
			if isCmdHaeryong && sel.Sel.Name == "OpenWriter" {
				if pf.serviceAliases[xIdent.Name] || xIdent.Name == "service" {
					violations = append(violations, fmt.Sprintf("%s: Rule 2c: unit test in cmd/haeryong references %s.OpenWriter", pos(sel.Pos()), xIdent.Name))
				}
			}
		},
		onIdentRef: func(id *ast.Ident, shadowed func(string) bool, specTitles []string) {
			if shadowed(id.Name) {
				return
			}
			// Rule 2c: package sqlite / package foundation unqualified Open/New/Initialize
			// (catches direct calls, parenthesized calls like (New)(nil), and function values like newStore := New).
			if (isSQLitePkg || isFoundationPkg) && pkgDBEntrypoints[id.Name] {
				violations = append(violations, fmt.Sprintf("%s: Rule 2c: unit test in %s references unqualified %s", pos(id.Pos()), pf.relDir, id.Name))
			}
			// Rule 2c: dot-imported service OpenWriter in cmd/haeryong.
			if isCmdHaeryong && pf.serviceDotImport && id.Name == "OpenWriter" {
				violations = append(violations, fmt.Sprintf("%s: Rule 2c: unit test in cmd/haeryong references dot-imported OpenWriter", pos(id.Pos())))
			}
			// Rule 2c: cmd/haeryong banned entrypoints and subprocess helpers.
			if isCmdHaeryong && cmdBannedRefs[id.Name] {
				if !isAllowlisted(id.Name, specTitles) {
					violations = append(violations, fmt.Sprintf("%s: Rule 2c: unit test in cmd/haeryong references banned entrypoint/helper %s outside closed 4-spec allowlist", pos(id.Pos()), id.Name))
				}
			}
			// Rule 2b: Allowlist package reference to symbol declared in same-package DB-helper *_test.go file.
			if isAllowlistPkg && len(dbHelperSyms) > 0 && !selfDeclared[id.Name] {
				if helperFile, ok := dbHelperSyms[id.Name]; ok && helperFile != pf.relPath {
					violations = append(violations, fmt.Sprintf("%s: Rule 2b: unit test references DB-helper symbol %q declared in %s", pos(id.Pos()), id.Name, helperFile))
				}
			}
		},
	}
	w.walkFile(pf.file)
	return violations
}

// scopeWalker traverses a Go AST while maintaining lexical variable scopes and
// enclosing Ginkgo It/Specify titles.
type scopeWalker struct {
	ginkgoAliases map[string]bool
	scopes        []map[string]bool
	specTitles    []string
	onCall        func(call *ast.CallExpr, shadowed func(string) bool, specTitles []string)
	onSelector    func(sel *ast.SelectorExpr, shadowed func(string) bool, specTitles []string)
	onIdentRef    func(id *ast.Ident, shadowed func(string) bool, specTitles []string)
	onSpecEnter   func(title string, pos token.Pos)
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
			w.onIdentRef(e, w.isShadowed, w.specTitles)
		}
	case *ast.CallExpr:
		if w.onCall != nil {
			w.onCall(e, w.isShadowed, w.specTitles)
		}
		w.walkExpr(e.Fun)
		pushedTitle := false
		if (isGinkgoCall(e.Fun, "It", w.ginkgoAliases) || isGinkgoCall(e.Fun, "Specify", w.ginkgoAliases)) && len(e.Args) > 0 {
			if lit, ok := e.Args[0].(*ast.BasicLit); ok && lit.Kind == token.STRING {
				if title, err := strconv.Unquote(lit.Value); err == nil {
					if w.onSpecEnter != nil {
						w.onSpecEnter(title, e.Pos())
					}
					w.specTitles = append(w.specTitles, title)
					pushedTitle = true
				}
			}
		}
		for _, arg := range e.Args {
			w.walkExpr(arg)
		}
		if pushedTitle {
			w.specTitles = w.specTitles[:len(w.specTitles)-1]
		}
	case *ast.SelectorExpr:
		if w.onSelector != nil {
			w.onSelector(e, w.isShadowed, w.specTitles)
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
