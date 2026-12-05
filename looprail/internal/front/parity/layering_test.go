package parity

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const module = "github.com/SkyG-Org/Looprail/looprail/internal/"

// forbidden are the packages a front end reads through the --std events
// instead of importing.
var forbidden = []string{"run/engine", "run/flow", "run/operator"}

// fronts are the front ends held to forbidden.
var fronts = []string{"front/web", "front/web2", "front/tui"}

// exempt are the imports of a forbidden package a front end still has, each
// with its reason, by front end and package. None is left: every front end
// reads the events. One no longer needed fails the test, so none outlives
// its import.
var exempt = map[string]map[string]string{}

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

// violations is each forbidden import of the front ends no exemption names,
// and each exemption whose import is gone.
func violations(imported map[string][]string, exempt map[string]map[string]string) []string {
	var out []string
	for front, paths := range imported {
		for _, pkg := range forbidden {
			has := slices.Contains(paths, module+pkg)
			_, ok := exempt[front][pkg]
			switch {
			case has && !ok:
				out = append(out, front+" imports "+module+pkg+"; read the --std events of front/events instead")
			case !has && ok:
				out = append(out, front+" no longer imports "+pkg+"; delete its exemption from layering_test.go")
			}
		}
	}
	slices.Sort(out)
	return out
}

func TestFrontEndsImportNoRunPackage(t *testing.T) {
	imported := map[string][]string{}
	for _, front := range fronts {
		imported[front] = imports(t, filepath.Join("..", strings.TrimPrefix(front, "front/")))
	}
	for _, v := range violations(imported, exempt) {
		t.Error(v)
	}
}

func TestALayeringViolationNamesTheImport(t *testing.T) {
	imported := map[string][]string{"front/web": {module + "run/engine", module + "run/flow", "fmt"}}
	got := violations(imported, map[string]map[string]string{"front/web": {"run/flow": "why", "run/operator": "why"}})
	want := []string{
		"front/web imports " + module + "run/engine; read the --std events of front/events instead",
		"front/web no longer imports run/operator; delete its exemption from layering_test.go",
	}
	if !slices.Equal(got, want) {
		t.Errorf("violations %q, want %q", got, want)
	}
}

// front/events and front/model are what every front end reads, so they
// reach nothing under run/, directly or through the module's packages
// they import.
func TestEventsAndModelImportNoRunPackage(t *testing.T) {
	for _, pkg := range []string{"front/events", "front/model"} {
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
	const root = "github.com/SkyG-Org/Looprail/looprail/"
	var out []path
	seen := map[string]bool{}
	var visit func(pkg string, via []string)
	visit = func(pkg string, via []string) {
		if seen[pkg] {
			return
		}
		seen[pkg] = true
		out = append(out, path{pkg: pkg, via: via})
		if strings.HasPrefix(pkg, module+"run/") {
			return
		}
		for _, imp := range imports(t, filepath.Join("..", "..", "..", strings.TrimPrefix(pkg, root))) {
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
	noFront    = []string{"front/web", "front/web2", "front/tui"}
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
