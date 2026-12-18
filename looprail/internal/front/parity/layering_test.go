package parity

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	// root is the module's import path, and module the path of its
	// internal packages.
	root   = "github.com/SkyG-Org/Looprail/looprail/"
	module = root + "internal/"
)

// forbidden are the packages a front end reads through the --std events
// instead of reaching. The MCP server reaches the owner of the runs'
// processes, run/supervisor, and what it reads of a run folder beside the
// events, run/rundir, only through the Runs interface of front/mcpserver,
// which cli/mcp.go wires in.
var forbidden = []string{"run/engine", "run/flow", "run/operator", "run/supervisor", "run/rundir"}

// fronts are the front ends held to forbidden: the pages, the TUI, the
// text of watch and the MCP server.
var fronts = []string{"front/web", "front/web/simple", "front/tui", "front/term", "front/mcpserver"}

// exempt are the packages a front end reaches that still reach a forbidden
// package, each with its reason. A front end reaches a forbidden package
// only through one of them, and the walk does not go into them. One that no
// front end reaches, or that reaches no forbidden package, fails the test,
// so none outlives its need.
var exempt = map[string]string{
	"front/attach":  "attach follows a run folder through run/rundir, and signals a run through run/engine's signal answers",
	"front/content": "content reads what an event points to, the operator's notes and turns through run/operator, so a front end does not",
	"lrinfo": "lrinfo holds the Markdown renderer front/web/simple draws agent text with, the spec pages docgen/specdoc " +
		"builds from the code, and run/kinds' environment names; docgen/specdoc and run/kinds import run/engine",
}

// imports is every package the non-test Go files of dir import.
func imports(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(out, path) {
				out = append(out, path)
			}
		}
	}
	if len(out) == 0 {
		t.Fatalf("%s holds no Go file", dir)
	}
	return out
}

// importsOf gives the imports of a package of the module, read from its
// folder.
func importsOf(t *testing.T) func(pkg string) []string {
	return func(pkg string) []string {
		return imports(t, filepath.Join("..", "..", "..", strings.TrimPrefix(pkg, root)))
	}
}

// shortName is a package of the module without the module's path, as
// front/web, run/engine or lrinfo.
func shortName(pkg string) string {
	return strings.TrimPrefix(strings.TrimPrefix(pkg, module), root)
}

// chain is how a walk reached p: each package it went through, then p.
func chain(p path) string {
	var names []string
	for _, pkg := range append(slices.Clip(p.via), p.pkg) {
		names = append(names, shortName(pkg))
	}
	return strings.Join(names, " -> ")
}

// violations is each forbidden package a front end reaches other than
// through an exempt package, with the chain it reaches it by, and each
// exemption no longer needed. importsOf gives a package's imports.
func violations(fronts []string, importsOf func(pkg string) []string, exempt map[string]string) []string {
	isForbidden := func(pkg string) bool { return slices.Contains(forbidden, shortName(pkg)) }
	isExempt := func(pkg string) bool { _, ok := exempt[shortName(pkg)]; return ok }
	var out []string
	used := map[string]string{}
	for _, front := range fronts {
		for _, p := range walk(module+front, importsOf, func(pkg string) bool { return isExempt(pkg) || isForbidden(pkg) }) {
			switch {
			case isExempt(p.pkg):
				used[shortName(p.pkg)] = p.pkg
			case isForbidden(p.pkg):
				out = append(out, front+" reaches "+shortName(p.pkg)+": "+chain(p)+"; read the --std events of protocol/events instead")
			}
		}
	}
	for name := range exempt {
		pkg, ok := used[name]
		switch {
		case !ok:
			out = append(out, "no front end reaches "+name+"; delete its exemption from layering_test.go")
		case !slices.ContainsFunc(walk(pkg, importsOf, isForbidden), func(p path) bool { return isForbidden(p.pkg) }):
			out = append(out, name+" no longer reaches a forbidden package; delete its exemption from layering_test.go")
		}
	}
	slices.Sort(out)
	return out
}

// Every front end, and every package it reaches but those exempt, reaches
// no forbidden package.
func TestFrontEndsImportNoRunPackage(t *testing.T) {
	for _, v := range violations(fronts, importsOf(t), exempt) {
		t.Error(v)
	}
}

// An import of run/supervisor, run/rundir or run/engine by front/mcpserver
// fails the import rules, naming the package.
func TestTheMCPServerImportingARunPackageFails(t *testing.T) {
	real := importsOf(t)
	for _, pkg := range []string{"run/supervisor", "run/rundir", "run/engine"} {
		with := func(p string) []string {
			if p == module+"front/mcpserver" {
				return append(real(p), module+pkg)
			}
			return real(p)
		}
		want := "front/mcpserver reaches " + pkg + ": front/mcpserver -> " + pkg + "; read the --std events of protocol/events instead"
		if got := violations(fronts, with, exempt); !slices.Equal(got, []string{want}) {
			t.Errorf("with %s imported: %q, want %q", pkg, got, want)
		}
	}
}

func TestALayeringViolationNamesItsChain(t *testing.T) {
	graph := map[string][]string{
		module + "front/a":     {"fmt", module + "front/b", module + "front/x"},
		module + "front/b":     {module + "run/engine"},
		module + "front/x":     {module + "run/operator", module + "run/flow"},
		module + "front/c":     {module + "run/flow", module + "front/idle"},
		module + "front/idle":  {module + "run/logs"},
		module + "front/never": {module + "run/engine"},
	}
	got := violations([]string{"front/a", "front/c"}, func(pkg string) []string { return graph[pkg] },
		map[string]string{"front/x": "why", "front/idle": "why", "front/never": "why"})
	want := []string{
		"front/a reaches run/engine: front/a -> front/b -> run/engine; read the --std events of protocol/events instead",
		"front/c reaches run/flow: front/c -> run/flow; read the --std events of protocol/events instead",
		"front/idle no longer reaches a forbidden package; delete its exemption from layering_test.go",
		"no front end reaches front/never; delete its exemption from layering_test.go",
	}
	if !slices.Equal(got, want) {
		t.Errorf("violations:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// protocol/events and front/model are what every front end reads, and
// front/progress is what the simple page and the operator both read a run
// with, so they reach nothing under run/, directly or through the module's
// packages they import.
func TestEventsAndModelImportNoRunPackage(t *testing.T) {
	for _, pkg := range []string{"protocol/events", "front/model", "front/progress"} {
		seen := reached(t, module+pkg)
		for _, p := range seen {
			if strings.HasPrefix(p.pkg, module+"run/") {
				t.Errorf("%s reaches %s through %s", pkg, p.pkg, strings.Join(p.via, " -> "))
			}
		}
		if !slices.ContainsFunc(seen, func(p path) bool { return p.pkg == module+"spec" }) {
			t.Errorf("the walk missed %s's imports: %v", pkg, seen)
		}
	}
}

// path is a package a walk reached, and the packages it went through.
type path struct {
	pkg string
	via []string
}

// reached is every package of the module that from imports, directly or
// through others, from included. A package under run/ is reached but not
// walked into.
func reached(t *testing.T, from string) []path {
	t.Helper()
	return walk(from, importsOf(t), func(pkg string) bool { return strings.HasPrefix(pkg, module+"run/") })
}

// walk is every package of the module that from imports, directly or
// through others, from included, as importsOf gives each package's
// imports. A package stop names is reached but not walked into.
func walk(from string, importsOf func(pkg string) []string, stop func(pkg string) bool) []path {
	var out []path
	seen := map[string]bool{}
	var visit func(pkg string, via []string)
	visit = func(pkg string, via []string) {
		if seen[pkg] {
			return
		}
		seen[pkg] = true
		out = append(out, path{pkg: pkg, via: via})
		if stop(pkg) {
			return
		}
		for _, imp := range importsOf(pkg) {
			if strings.HasPrefix(imp, root) {
				visit(imp, append(slices.Clip(via), pkg))
			}
		}
	}
	visit(from, nil)
	return out
}

// engineSide are the packages that run a looprail for any front end, and
// noFront the front ends they never import: a front end attaches to the
// runner, never the other way round.
var (
	engineSide = []string{"runner"}
	noFront    = []string{"front/web", "front/web/simple", "front/tui"}
)

// frontImports is each import of a front end in noFront by a package of
// engineSide.
func frontImports(imported map[string][]string) []string {
	var out []string
	for pkg, paths := range imported {
		for _, front := range noFront {
			if slices.Contains(paths, module+front) {
				out = append(out, pkg+" imports "+module+front+"; the runner speaks --std, and a front end attaches to it")
			}
		}
	}
	slices.Sort(out)
	return out
}

func TestTheRunnerImportsNoFrontEnd(t *testing.T) {
	imported := map[string][]string{}
	for _, pkg := range engineSide {
		imported[pkg] = imports(t, filepath.Join("..", "..", pkg))
	}
	for _, v := range frontImports(imported) {
		t.Error(v)
	}
}

func TestARunnerImportOfAFrontEndIsNamed(t *testing.T) {
	got := frontImports(map[string][]string{"runner": {module + "front/std", module + "front/tui", "fmt"}})
	want := []string{"runner imports " + module + "front/tui; the runner speaks --std, and a front end attaches to it"}
	if !slices.Equal(got, want) {
		t.Errorf("violations %q, want %q", got, want)
	}
}

// inProcess are the functions of the runner that run a looprail in the
// process that calls them. The CLI calls none: every mode of run starts
// the runner as the hidden command, and attaches to it.
var inProcess = []string{"Run"}

// inProcessCalls is each call of a function of inProcess of the package
// imported as path in the non-test Go files of dir.
func inProcessCalls(t *testing.T, dir, path string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		name := ""
		for _, imp := range parsed.Imports {
			if p, _ := strconv.Unquote(imp.Path.Value); p == path {
				name = filepath.Base(p)
				if imp.Name != nil {
					name = imp.Name.Name
				}
			}
		}
		if name == "" {
			continue
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if x, ok := sel.X.(*ast.Ident); ok && x.Name == name && slices.Contains(inProcess, sel.Sel.Name) {
				out = append(out, fset.Position(sel.Pos()).String()+" uses "+name+"."+sel.Sel.Name+"; start the runner and attach to it")
			}
			return true
		})
	}
	return out
}

func TestTheCLIRunsNoLooprailInItsOwnProcess(t *testing.T) {
	for _, v := range inProcessCalls(t, filepath.Join("..", "..", "cli"), module+"runner") {
		t.Error(v)
	}
}

// importRule is what a package outside the front ends may import, as its doc
// comment says: it reaches no package banned names, directly or through the
// module's packages it imports. breaking is an import that breaks the rule.
type importRule struct {
	pkg, says, breaking string
	banned              func(pkg string) bool
}

// under names the packages of the module at each of paths and below them.
func under(paths ...string) func(pkg string) bool {
	return func(pkg string) bool {
		name := shortName(pkg)
		return slices.ContainsFunc(paths, func(p string) bool { return name == p || strings.HasPrefix(name, p+"/") })
	}
}

// ofLooprail names every package of the module.
func ofLooprail(string) bool { return true }

var importRules = []importRule{
	{"spec/schema", "imports nothing of internal/spec, which imports it", "spec", under("spec")},
	{"askhuman", "imports nothing under internal/run/ or internal/front/", "front/model", under("run", "front")},
	{"feature", "imports nothing of looprail", "fsx", ofLooprail},
	{"fsx", "imports nothing of looprail", "feature", ofLooprail},
	{"text", "imports nothing of looprail", "feature", ofLooprail},
	{"httpx", "imports nothing of looprail", "feature", ofLooprail},
	{"notify", "imports nothing under internal/run/", "run/logs", under("run")},
	{"front/progress", "imports nothing under internal/run/", "run/rundir", under("run")},
	{"harnessauth", "imports nothing under internal/run/ or internal/front/", "front/model", under("run", "front")},
	{"procpty", "imports nothing of looprail", "feature", ofLooprail},
}

// ruleViolations is each package of the module a rule's package reaches
// that the rule bans, with the chain it reaches it by. importsOf gives a
// package's imports.
func ruleViolations(rules []importRule, importsOf func(pkg string) []string) []string {
	var out []string
	for _, r := range rules {
		from := module + r.pkg
		bans := func(pkg string) bool { return pkg != from && r.banned(pkg) }
		for _, p := range walk(from, importsOf, bans) {
			if bans(p.pkg) {
				out = append(out, r.pkg+" reaches "+shortName(p.pkg)+": "+chain(p)+"; its doc comment says it "+r.says)
			}
		}
	}
	slices.Sort(out)
	return out
}

// Each package of importRules reaches nothing its doc comment says it does
// not import.
func TestPackagesKeepTheirImportRules(t *testing.T) {
	for _, v := range ruleViolations(importRules, importsOf(t)) {
		t.Error(v)
	}
}

// An import that breaks a rule fails it, naming the rule.
func TestABrokenImportRuleIsNamed(t *testing.T) {
	real := importsOf(t)
	for _, r := range importRules {
		with := func(p string) []string {
			if p == module+r.pkg {
				return append(real(p), module+r.breaking)
			}
			return real(p)
		}
		want := r.pkg + " reaches " + r.breaking + ": " + r.pkg + " -> " + r.breaking + "; its doc comment says it " + r.says
		if got := ruleViolations([]importRule{r}, with); !slices.Contains(got, want) {
			t.Errorf("with %s importing %s: %q, want %q among them", r.pkg, r.breaking, got, want)
		}
	}
}

// undocumented is each package under dir, the module's folder, whose
// non-test Go files carry no doc comment: "Package <name> …", or
// "Command <name> …" for a command. go doc reads it, and it says what the
// package holds and what it may import.
func undocumented(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			return nil
		}
		if name := d.Name(); path != dir && (name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
			return filepath.SkipDir
		}
		files, err := filepath.Glob(filepath.Join(path, "*.go"))
		if err != nil {
			return err
		}
		pkg, documented := "", false
		fset := token.NewFileSet()
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			parsed, err := parser.ParseFile(fset, f, nil, parser.PackageClauseOnly|parser.ParseComments)
			if err != nil {
				return err
			}
			pkg = parsed.Name.Name
			if parsed.Doc == nil {
				continue
			}
			text := parsed.Doc.Text()
			if strings.HasPrefix(text, "Package "+pkg+" ") || pkg == "main" && strings.HasPrefix(text, "Command ") {
				documented = true
			}
		}
		if pkg != "" && !documented {
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				return err
			}
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Every package of the module says in its doc comment what it holds, so
// docs/contributing/development.md keeps no table of them.
func TestEveryPackageHasADocComment(t *testing.T) {
	for _, pkg := range undocumented(t, filepath.Join("..", "..", "..")) {
		t.Errorf("%s has no doc comment: start one of its files with // Package <name> (// Command <name> for a command), saying what it holds and what it may import", pkg)
	}
}

func TestAPackageWithNoDocCommentIsNamed(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"documented/a.go":      "// Package documented holds a.\npackage documented\n",
		"documented/b.go":      "package documented\n",
		"cmd/tool/main.go":     "// Command tool runs.\npackage main\n",
		"bare/a.go":            "package bare\n",
		"bare/a_test.go":       "// Package bare is documented only in a test.\npackage bare\n",
		"wrong/a.go":           "// Holds things.\npackage wrong\n",
		"bare/testdata/x/x.go": "package x\n",
	}
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := undocumented(t, dir), []string{"bare", "wrong"}; !slices.Equal(got, want) {
		t.Errorf("undocumented: %q, want %q", got, want)
	}
}
