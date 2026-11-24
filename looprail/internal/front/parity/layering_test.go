package parity

import (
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

// exempt are the imports of a forbidden package a front end still has, each
// with its reason, by front end and package. A later task that moves a
// front end onto the events deletes its exemptions; one no longer needed
// fails the test, so none outlives its import.
var exempt = map[string]map[string]string{
	"front/web": {
		"run/engine":   "the page draws the engine's step states and questions in-process; it moves onto front/events when it attaches to the runner's event stream.",
		"run/flow":     "the page reads the checkpoint and the limits observer from flow while it runs in the runner's process.",
		"run/operator": "the page reads the operator's journal and drives its asks in-process.",
	},
	"front/tui": {
		"run/engine":   "the TUI is an engine.Observer and Attention in-process; it moves onto front/events when it attaches to the runner's event stream.",
		"run/flow":     "the TUI asks the checkpoint question and shows the limits through flow's interfaces.",
		"run/operator": "the TUI shows the operator's journal and runs its asks in-process.",
	},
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
	for front := range exempt {
		imported[front] = imports(t, filepath.Join("..", strings.TrimPrefix(front, "front/")))
	}
	for _, v := range violations(imported, exempt) {
		t.Error(v)
	}
}

// oldTUI are the files of front/tui that its exemptions are for: the TUI
// looprail run still draws, until the panes of the new one are built. The
// new TUI, every other file of front/tui, follows the run through
// front/attach and front/model alone.
var oldTUI = []string{"tui.go", "program.go", "live.go", "operator.go", "finish.go"}

func TestTheNewTUIImportsNoRunPackage(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "tui", "*.go"))
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || slices.Contains(oldTUI, filepath.Base(f)) {
			continue
		}
		checked++
		parsed, err := parser.ParseFile(fset, f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			path, _ := strconv.Unquote(imp.Path.Value)
			for _, pkg := range forbidden {
				if path == module+pkg {
					t.Errorf("%s imports %s; the new TUI reads front/model, which attach drives", filepath.Base(f), path)
				}
			}
		}
	}
	if checked == 0 {
		t.Error("front/tui holds no file of the new TUI")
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
	noFront    = []string{"front/web", "front/tui"}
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
