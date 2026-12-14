package structure

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
)

// moduleDir is the module's folder, looprail/, which every path a gate
// names is relative to.
var moduleDir = filepath.Join("..", "..")

// baselineFile is the TOML file beside the tests that every gate reads its
// table from, and baselinePath its path from the module's folder, as a
// failure names it.
const (
	baselineFile = "baseline.toml"
	baselinePath = "internal/structure/" + baselineFile
)

// goFile is a non-test Go file of the module, parsed: its path and its
// package's folder, each relative to the module's folder with forward
// slashes, and the file set its positions are in.
type goFile struct {
	path, pkg string
	fset      *token.FileSet
	ast       *ast.File
}

// line is the line of pos in f.
func (f goFile) line(pos token.Pos) int { return f.fset.Position(pos).Line }

// goFiles is every non-test Go file under root, parsed and sorted by path.
// It skips the _test.go files, and the folders named testdata or starting
// with . or _, as the go command does.
func goFiles(root string) ([]goFile, error) {
	var out []goFile
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (name == "testdata" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			return nil
		}
		parsed, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		out = append(out, goFile{path: rel, pkg: pathDir(rel), fset: fset, ast: parsed})
		return nil
	})
	slices.SortFunc(out, func(a, b goFile) int { return strings.Compare(a.path, b.path) })
	return out, err
}

// pathDir is the folder of a slash path, "." for a file at the top.
func pathDir(path string) string {
	if i := strings.LastIndex(path, "/"); i >= 0 {
		return path[:i]
	}
	return "."
}

// readTable decodes the table key of the TOML file at path into into. A
// key under it that into has no field for fails, so a misspelt key does
// not pass unread. A file with no such table leaves into as it is.
func readTable(path, key string, into any) error {
	var tables map[string]toml.Primitive
	md, err := toml.DecodeFile(path, &tables)
	if err != nil {
		return err
	}
	prim, ok := tables[key]
	if !ok {
		return nil
	}
	if err := md.PrimitiveDecode(prim, into); err != nil {
		return err
	}
	var unknown []string
	for _, k := range md.Undecoded() {
		if len(k) > 1 && k[0] == key {
			unknown = append(unknown, k.String())
		}
	}
	if len(unknown) > 0 {
		return &unknownKeys{path: path, keys: unknown}
	}
	return nil
}

// unknownKeys is the keys of a table that its gate has no field for.
type unknownKeys struct {
	path string
	keys []string
}

func (e *unknownKeys) Error() string {
	return filepath.Base(e.path) + " has keys no gate reads: " + strings.Join(e.keys, ", ")
}

// issueID is a debt that names an issue, as #1561.
var issueID = regexp.MustCompile(`^#[1-9][0-9]*$`)

// entryProblem is what is wrong with the debt and keep of an entry of a
// gate's table, or "" when nothing is: it has exactly one of them, keep a
// reason and debt an issue as #<number>, or one of ids.
func entryProblem(debt, keep string, ids ...string) string {
	switch {
	case debt != "" && keep != "":
		return "has both debt and keep; give it one of them"
	case debt == "" && keep == "":
		return `has neither debt nor keep; give it debt = "#<issue>", the open issue whose fix removes it, or keep = "<reason>"`
	case debt != "" && !issueID.MatchString(debt) && !slices.Contains(ids, debt):
		return "has debt = " + quote(debt) + ", which names no issue as #<number>"
	}
	return ""
}

// quote is s in double quotes, as TOML writes a basic string.
func quote(s string) string { return `"` + strings.ReplaceAll(s, `"`, `\"`) + `"` }

// writeTree writes each file of files, by its slash path, under a new
// temporary folder, and gives the folder.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestTheWalkSkipsTestFilesAndHiddenFolders(t *testing.T) {
	dir := writeTree(t, map[string]string{
		"a.go":            "package a\n",
		"b/b.go":          "package b\n",
		"b/b_test.go":     "package b\n",
		"b/testdata/x.go": "package x\n",
		"c/.hidden/x.go":  "package x\n",
		"c/_skip/x.go":    "package x\n",
		"c/notes.txt":     "not Go\n",
	})
	files, err := goFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, f := range files {
		got = append(got, f.pkg+" "+f.path)
	}
	if want := []string{". a.go", "b b/b.go"}; !slices.Equal(got, want) {
		t.Errorf("files %q, want %q", got, want)
	}
}

func TestAnEntryHasExactlyOneOfDebtAndKeep(t *testing.T) {
	for _, c := range []struct {
		debt, keep string
		ids        []string
		want       string
	}{
		{debt: "#1561", want: ""},
		{keep: "a reason", want: ""},
		{debt: "ST-01", ids: []string{"ST-01"}, want: ""},
		{debt: "ST-01", want: `has debt = "ST-01", which names no issue as #<number>`},
		{debt: "1561", want: `has debt = "1561", which names no issue as #<number>`},
		{debt: "#1561", keep: "a reason", want: "has both debt and keep; give it one of them"},
		{want: `has neither debt nor keep; give it debt = "#<issue>", the open issue whose fix removes it, or keep = "<reason>"`},
	} {
		if got := entryProblem(c.debt, c.keep, c.ids...); got != c.want {
			t.Errorf("debt %q, keep %q, ids %q: %q, want %q", c.debt, c.keep, c.ids, got, c.want)
		}
	}
}

func TestAKeyNoGateReadsFails(t *testing.T) {
	dir := writeTree(t, map[string]string{"b.toml": "[[function]]\nplaces = []\nkep = \"typo\"\n\n[[other]]\nx = 1\n"})
	var into struct {
		Function []struct {
			Places []string `toml:"places"`
		} `toml:"function"`
	}
	err := readTable(filepath.Join(dir, "b.toml"), "function", &into.Function)
	if err == nil || err.Error() != "b.toml has keys no gate reads: function.kep" {
		t.Errorf("error %v, want the misspelt key named", err)
	}
}
