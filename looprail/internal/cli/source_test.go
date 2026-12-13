package cli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestSourceDrawsOnTheOutputPackage keeps the commands drawing on the output
// package: no non-test file of this package writes an ANSI escape, imports
// lipgloss, or, outside help.go, writes a usage line of its own. It reads
// the files themselves, so it holds in a staged copy with no .git too.
func TestSourceDrawsOnTheOutputPackage(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	const lipgloss = "github.com/charmbracelet/lipgloss"
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		fset := token.NewFileSet()
		parsed, err := parser.ParseFile(fset, f, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			if path, _ := strconv.Unquote(imp.Path.Value); path == lipgloss || strings.HasPrefix(path, lipgloss+"/") {
				t.Errorf("%s imports %s; draw with the output package, internal/front/ui", fset.Position(imp.Pos()), path)
			}
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			// Unquoted, \x1b[, \033[, \u001b[ and a raw ESC byte all read
			// the same.
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Errorf("%s: %v", fset.Position(lit.Pos()), err)
				return true
			}
			if strings.Contains(s, "\x1b[") {
				t.Errorf("%s holds an ANSI escape, %s; draw with the output package, internal/front/ui", fset.Position(lit.Pos()), lit.Value)
			}
			if f != "help.go" && strings.Contains(s, "looprail: usage") {
				t.Errorf("%s writes a usage line, %s; call the call's usage, which usageError draws from the registry", fset.Position(lit.Pos()), lit.Value)
			}
			return true
		})
	}
}
