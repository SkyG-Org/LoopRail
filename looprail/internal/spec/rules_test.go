package spec

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// checkNu is the lrp check's source, from looprail/internal/spec/.
const checkNu = "../../../nix/dev/looprail-dev/check.nu"

const rulesPkg = "github.com/SkyG-Org/Looprail/looprail/internal/spec/rules"

// TestTheLRPCheckReadsEveryLoadRule fails on a load rule the lrp check would
// miss. The check reads rule ids only from the files its rule_files names,
// and only from calls written rules.New(rules.<Group>, <id>, ...), so a call
// in another file, through another name for the package, or with a group
// that is not rules.<Group> could add or drop a rule with no LRP.
func TestTheLRPCheckReadsEveryLoadRule(t *testing.T) {
	src, err := os.ReadFile(checkNu)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^const rule_files = \[([^\]]*)\]`).FindSubmatch(src)
	if m == nil {
		t.Fatalf("%s declares no rule_files", checkNu)
	}
	var ruleFiles []string
	for _, q := range regexp.MustCompile(`"[^"]*"`).FindAll(m[1], -1) {
		ruleFiles = append(ruleFiles, strings.TrimPrefix(strings.Trim(string(q), `"`), "looprail/"))
	}

	calls := 0
	err = filepath.WalkDir("../..", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == "testdata" || strings.HasPrefix(d.Name(), ".") && p != "../..") {
			return filepath.SkipDir
		}
		if d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		rel := filepath.ToSlash(strings.TrimPrefix(p, "../../"))
		f, err := parser.ParseFile(token.NewFileSet(), p, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		name := ""
		for _, imp := range f.Imports {
			if path, _ := strconv.Unquote(imp.Path.Value); path == rulesPkg {
				name = "rules"
				if imp.Name != nil {
					name = imp.Name.Name
				}
			}
		}
		if name == "" {
			return nil
		}
		ast.Inspect(f, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			fun, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || fun.Sel.Name != "New" || !isIdent(fun.X, name) {
				return true
			}
			calls++
			switch {
			case name != "rules":
				t.Errorf("%s imports the rules package as %s, and the lrp check reads only rules.New calls", rel, name)
			case !slices.Contains(ruleFiles, rel):
				t.Errorf("%s calls rules.New, and the lrp check reads load rules only from rule_files in %s: add it there", rel, checkNu)
			case len(call.Args) < 2 || !isGroup(call.Args[0]):
				t.Errorf("%s: a rules.New call's group is not rules.<Group>, so the lrp check cannot read its id", rel)
			case !isID(call.Args[1]):
				t.Errorf("%s: a rules.New call's id is neither a string nor a constant, so the lrp check cannot read it", rel)
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls == 0 {
		t.Fatal("found no rules.New call")
	}
}

func isIdent(e ast.Expr, name string) bool {
	id, ok := e.(*ast.Ident)
	return ok && id.Name == name
}

func isID(e ast.Expr) bool {
	switch e := e.(type) {
	case *ast.BasicLit:
		return e.Kind == token.STRING && strings.HasPrefix(e.Value, `"`)
	case *ast.Ident:
		return true
	case *ast.SelectorExpr:
		_, ok := e.X.(*ast.Ident)
		return ok
	}
	return false
}

func isGroup(e ast.Expr) bool {
	sel, ok := e.(*ast.SelectorExpr)
	return ok && isIdent(sel.X, "rules")
}
