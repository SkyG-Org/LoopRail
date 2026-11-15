package rules

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// From the roots, every function a package reaches by name must build its
// load errors with a rule.
var loaders = []struct {
	dir   string
	roots []string
	// detail names functions whose errors a rule wraps as its detail, such
	// as a default's own check, so they are not walked.
	detail []string
	// build names the constructors that take a rule, which alone may write
	// an error literal.
	build []string
}{
	{dir: "../looprail", roots: []string{"Load", "Parse", "LoadRuns"}, detail: []string{"Check"}, build: []string{"at", "atErr"}},
	{dir: "../tmpl", roots: []string{"Parse", "ParseWhen", "ParseExpr", "CheckShell"}},
}

var errorTypes = []string{"FieldError", "Error"}

func TestLoadErrorsGoThroughRules(t *testing.T) {
	for _, l := range loaders {
		funcs := parseFuncs(t, l.dir)
		for _, name := range reachable(t, l.dir, funcs, l.roots, l.detail) {
			for _, fn := range funcs[name] {
				for _, bad := range bypasses(fn, contains(l.build, name)) {
					t.Errorf("%s: %s builds a load error without a rule: %s; add a rule in rules.go and build the error with it", filepath.Join(l.dir, bad.file), name, bad.what)
				}
			}
		}
	}
}

type funcDecl struct {
	file string
	fset *token.FileSet
	decl *ast.FuncDecl
}

func parseFuncs(t *testing.T, dir string) map[string][]funcDecl {
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	funcs := map[string][]funcDecl{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				funcs[fd.Name.Name] = append(funcs[fd.Name.Name], funcDecl{file: e.Name(), fset: fset, decl: fd})
			}
		}
	}
	return funcs
}

// Methods and functions share names, so reachable may reach more than the
// code calls, never less, except through interfaces.
func reachable(t *testing.T, dir string, funcs map[string][]funcDecl, roots, detail []string) []string {
	if len(funcs) == 0 {
		t.Fatalf("%s has no functions; fix dir in loaders", dir)
	}
	for _, r := range roots {
		if funcs[r] == nil {
			t.Fatalf("%s has no function %s; fix roots in loaders", dir, r)
		}
	}
	seen := map[string]bool{}
	var out []string
	queue := append([]string(nil), roots...)
	for len(queue) > 0 {
		name := queue[0]
		queue = queue[1:]
		if seen[name] || contains(detail, name) || funcs[name] == nil {
			continue
		}
		seen[name] = true
		out = append(out, name)
		for _, fn := range funcs[name] {
			ast.Inspect(fn.decl.Body, names(func(name string) {
				if funcs[name] != nil {
					queue = append(queue, name)
				}
			}))
		}
	}
	return out
}

type bypass struct{ file, what string }

func bypasses(fn funcDecl, constructor bool) []bypass {
	var out []bypass
	add := func(n ast.Node, what string) {
		out = append(out, bypass{file: fn.file + ":" + strconv.Itoa(fn.fset.Position(n.Pos()).Line), what: what})
	}
	ast.Inspect(fn.decl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			switch callee(n) {
			case "errors.New":
				add(n, "errors.New")
			case "fmt.Errorf":
				if !wraps(n) {
					add(n, "fmt.Errorf without %w")
				}
			}
		case *ast.CompositeLit:
			if typeName(n.Type) == "Errors" && !constructor && slices.ContainsFunc(n.Elts, func(e ast.Expr) bool { _, ok := e.(*ast.CompositeLit); return ok }) {
				add(n, "an Errors literal")
			}
			if !constructor && contains(errorTypes, typeName(n.Type)) && len(n.Elts) > 0 {
				add(n, "a "+typeName(n.Type)+" literal")
			}
		}
		return true
	})
	return out
}

func callee(c *ast.CallExpr) string {
	sel, ok := c.Fun.(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok {
		return ""
	}
	return pkg.Name + "." + sel.Sel.Name
}

// %w keeps the rule that built the wrapped error.
func wraps(c *ast.CallExpr) bool {
	if len(c.Args) == 0 {
		return false
	}
	lit, ok := c.Args[0].(*ast.BasicLit)
	return ok && lit.Kind == token.STRING && strings.Contains(lit.Value, "%w")
}

func typeName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return e.Sel.Name
	}
	return ""
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// A field such as s.Text, or a key in a literal, is not followed.
func names(found func(string)) func(ast.Node) bool {
	var visit func(ast.Node) bool
	visit = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok {
				found(sel.Sel.Name)
			}
		case *ast.SelectorExpr:
			ast.Inspect(n.X, visit)
			return false
		case *ast.KeyValueExpr:
			if _, ok := n.Key.(*ast.Ident); !ok {
				ast.Inspect(n.Key, visit)
			}
			ast.Inspect(n.Value, visit)
			return false
		case *ast.Ident:
			found(n.Name)
		}
		return true
	}
	return visit
}
