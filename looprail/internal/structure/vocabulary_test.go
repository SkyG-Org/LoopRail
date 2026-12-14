package structure

import (
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/constant"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// vocabFile is the vocabulary gate's table, beside the tests, and vocabPath
// its path from the module's folder, as a failure names it.
const (
	vocabFile = "vocabulary.toml"
	vocabPath = "internal/structure/" + vocabFile
)

// vocabRow is a [[vocabulary]] row of vocabulary.toml: a set of words or
// limits, the package that owns them, and the packages held to the owner,
// which must not declare one of the values again.
type vocabRow struct {
	Name   string   `toml:"name"`
	Owner  string   `toml:"owner"`
	Values []any    `toml:"values"`
	Held   []string `toml:"held"`
}

// vocabModule type-checks a module's packages from source, the standard
// library's go/types alone, and keeps each one's syntax and type
// information. A package outside the module comes from its source too,
// through the go command.
type vocabModule struct {
	root, path string
	fset       *token.FileSet
	others     types.ImporterFrom
	pkgs       map[string]*vocabPkg
}

// vocabPkg is a package of the module, type-checked: its folder from the
// module's folder, and its package-level constants and variables in the
// order of its files.
type vocabPkg struct {
	rel   string
	types *types.Package
	info  *types.Info
	decls []vocabDecl
	inits map[types.Object]ast.Expr
	err   error
}

// vocabDecl is a package-level constant or variable: its name, the
// expression that gives its value, nil when none does, and its constant
// value, nil when it has none.
type vocabDecl struct {
	obj   types.Object
	ident *ast.Ident
	init  ast.Expr
	val   constant.Value
}

// newVocabModule is the module at root, whose module path its go.mod names.
func newVocabModule(root string) (*vocabModule, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	mod, err := os.ReadFile(filepath.Join(abs, "go.mod"))
	if err != nil {
		return nil, err
	}
	for line := range strings.Lines(string(mod)) {
		if path, ok := strings.CutPrefix(strings.TrimSpace(line), "module "); ok {
			return newVocabModuleAt(abs, strings.Trim(strings.TrimSpace(path), `"`)), nil
		}
	}
	return nil, errors.New(filepath.Join(root, "go.mod") + " names no module")
}

// newVocabModuleAt is the module of the module path path at the absolute
// folder root.
func newVocabModuleAt(root, path string) *vocabModule {
	fset := token.NewFileSet()
	return &vocabModule{
		root:   root,
		path:   path,
		fset:   fset,
		others: importer.ForCompiler(fset, "source", nil).(types.ImporterFrom),
		pkgs:   map[string]*vocabPkg{},
	}
}

func (m *vocabModule) Import(path string) (*types.Package, error) {
	return m.ImportFrom(path, m.root, 0)
}

// ImportFrom checks a package of the module itself, and has the source
// importer find any other from the module's folder, so the go command
// resolves it against the module's go.mod.
func (m *vocabModule) ImportFrom(path, _ string, _ types.ImportMode) (*types.Package, error) {
	if rel, ok := m.relOf(path); ok {
		p := m.load(rel)
		return p.types, p.err
	}
	return m.others.ImportFrom(path, m.root, 0)
}

// relOf is the folder, from the module's folder, of the package with the
// import path path, when the module holds it.
func (m *vocabModule) relOf(path string) (string, bool) {
	if path == m.path {
		return ".", true
	}
	rel, ok := strings.CutPrefix(path, m.path+"/")
	return rel, ok
}

// importPath is the import path of the module's package in the folder rel.
func (m *vocabModule) importPath(rel string) string {
	if rel == "." {
		return m.path
	}
	return m.path + "/" + rel
}

// load type-checks the package in the module's folder rel, once, from the
// non-test files the go command builds on this platform.
func (m *vocabModule) load(rel string) *vocabPkg {
	path := m.importPath(rel)
	if p, ok := m.pkgs[path]; ok {
		if p == nil {
			return &vocabPkg{rel: rel, err: errors.New(rel + " imports itself")}
		}
		return p
	}
	m.pkgs[path] = nil
	p := m.check(rel, path)
	m.pkgs[path] = p
	return p
}

func (m *vocabModule) check(rel, path string) *vocabPkg {
	p := &vocabPkg{rel: rel, inits: map[types.Object]ast.Expr{}}
	bp, err := build.Default.ImportDir(filepath.Join(m.root, filepath.FromSlash(rel)), 0)
	if err != nil {
		p.err = fmt.Errorf("%s is not a Go package of the module: %w", rel, err)
		return p
	}
	var files []*ast.File
	for _, name := range bp.GoFiles {
		src, err := os.ReadFile(filepath.Join(bp.Dir, name))
		if err != nil {
			p.err = err
			return p
		}
		f, err := parser.ParseFile(m.fset, rel+"/"+name, src, parser.SkipObjectResolution)
		if err != nil {
			p.err = err
			return p
		}
		files = append(files, f)
	}
	p.info = &types.Info{
		Types: map[ast.Expr]types.TypeAndValue{},
		Defs:  map[*ast.Ident]types.Object{},
		Uses:  map[*ast.Ident]types.Object{},
	}
	conf := types.Config{Importer: m}
	if p.types, p.err = conf.Check(path, m.fset, files, p.info); p.err != nil {
		return p
	}
	for _, f := range files {
		p.declare(f)
	}
	return p
}

// declare records the package-level constants and variables of f, each
// with the expression that gives its value. A constant with no value
// repeats the expressions of the one before it, as iota does.
func (p *vocabPkg) declare(f *ast.File) {
	for _, d := range f.Decls {
		gd, ok := d.(*ast.GenDecl)
		if !ok || (gd.Tok != token.CONST && gd.Tok != token.VAR) {
			continue
		}
		var last []ast.Expr
		for _, s := range gd.Specs {
			vs := s.(*ast.ValueSpec)
			values := vs.Values
			if gd.Tok == token.CONST && len(values) == 0 {
				values = last
			}
			last = values
			for i, id := range vs.Names {
				obj := p.info.Defs[id]
				if obj == nil {
					continue
				}
				dc := vocabDecl{obj: obj, ident: id}
				switch {
				case len(values) == len(vs.Names):
					dc.init = values[i]
				case len(values) == 1:
					dc.init = values[0]
				}
				switch o := obj.(type) {
				case *types.Const:
					dc.val = o.Val()
				case *types.Var:
					if len(values) == len(vs.Names) {
						dc.val = p.info.Types[dc.init].Value
					}
				}
				p.inits[obj] = dc.init
				p.decls = append(p.decls, dc)
			}
		}
	}
}

// fromOwner reports whether the value of obj comes from a constant or a
// variable of the package owner: obj is one, or its expression names one,
// directly or through other constants and variables of the module.
func (m *vocabModule) fromOwner(obj types.Object, owner string, seen map[types.Object]bool) bool {
	if obj.Pkg() == nil || seen[obj] {
		return false
	}
	if obj.Pkg().Path() == owner {
		return true
	}
	seen[obj] = true
	p := m.pkgs[obj.Pkg().Path()]
	if p == nil || p.inits[obj] == nil {
		return false
	}
	found := false
	ast.Inspect(p.inits[obj], func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && !found {
			switch o := p.info.Uses[id].(type) {
			case *types.Const, *types.Var:
				found = m.fromOwner(o, owner, seen)
			}
		}
		return !found
	})
	return found
}

// vocabMatch reports whether the constant value v is the row's value want,
// a string or an integer. An integer matches however it is written, as
// 1 << 24 matches 16 << 20.
func vocabMatch(v constant.Value, want any) bool {
	switch w := want.(type) {
	case string:
		return v.Kind() == constant.String && constant.StringVal(v) == w
	case int64:
		i := constant.ToInt(v)
		return i.Kind() == constant.Int && constant.Compare(i, token.EQL, constant.MakeInt64(w))
	}
	return false
}

// vocabRowProblem is what is wrong with the row r itself, or "" when
// nothing is.
func vocabRowProblem(r vocabRow, names map[string]bool) string {
	switch {
	case r.Name == "":
		return "a row has no name"
	case names[r.Name]:
		return "two rows are named " + r.Name
	case r.Owner == "":
		return r.Name + " has no owner"
	case len(r.Values) == 0:
		return r.Name + " has no values"
	case len(r.Held) == 0:
		return r.Name + " holds no package"
	case slices.Contains(r.Held, r.Owner):
		return r.Name + " holds its owner " + r.Owner
	}
	for _, v := range r.Values {
		switch v.(type) {
		case string, int64:
		default:
			return fmt.Sprintf("%s has the value %v, which is neither a string nor an integer", r.Name, v)
		}
	}
	return ""
}

// vocabProblems is a failure for each row of rows that is wrong or names a
// package the module does not have, and for each package-level constant or
// variable of a held package whose value is one of its row's values and
// does not come from the owner.
func vocabProblems(m *vocabModule, rows []vocabRow) []string {
	var out []string
	names := map[string]bool{}
	for _, r := range rows {
		if p := vocabRowProblem(r, names); p != "" {
			out = append(out, vocabPath+": "+p+".")
			continue
		}
		names[r.Name] = true
		owner := m.load(r.Owner)
		if owner.err != nil {
			out = append(out, fmt.Sprintf("%s: %s names the owner %s: %v.", vocabPath, r.Name, r.Owner, owner.err))
			continue
		}
		for _, rel := range r.Held {
			held := m.load(rel)
			if held.err != nil {
				out = append(out, fmt.Sprintf("%s: %s holds %s: %v.", vocabPath, r.Name, rel, held.err))
				continue
			}
			for _, d := range held.decls {
				if d.val == nil {
					continue
				}
				i := slices.IndexFunc(r.Values, func(v any) bool { return vocabMatch(d.val, v) })
				if i < 0 || m.fromOwner(d.obj, owner.types.Path(), map[types.Object]bool{}) {
					continue
				}
				out = append(out, m.redeclared(d, r, owner, r.Values[i]))
			}
		}
	}
	return out
}

// redeclared is the failure for the declaration d of a held package, whose
// value is want, a value of the row r that owner owns: where it is, what
// it declares, and the owner's name to use for it.
func (m *vocabModule) redeclared(d vocabDecl, r vocabRow, owner *vocabPkg, want any) string {
	kind := "var"
	if _, ok := d.obj.(*types.Const); ok {
		kind = "const"
	}
	use := "the name " + r.Owner + " gives it"
	for _, o := range owner.decls {
		if o.obj.Exported() && o.val != nil && vocabMatch(o.val, want) {
			use = owner.types.Name() + "." + o.obj.Name()
			break
		}
	}
	pos := m.fset.Position(d.ident.Pos())
	return fmt.Sprintf("%s:%d: %s %s is %s, a value of the vocabulary %s, which %s owns. Use %s instead, or a name declared from it.",
		pos.Filename, pos.Line, kind, d.obj.Name(), d.val.ExactString(), r.Name, r.Owner, use)
}

// No package held to a vocabulary's owner declares one of its values
// again.
func TestVocabularyHasOneOwner(t *testing.T) {
	var rows []vocabRow
	if err := readTable(vocabFile, "vocabulary", &rows); err != nil {
		t.Fatal(err)
	}
	m, err := newVocabModule(moduleDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range vocabProblems(m, rows) {
		t.Error(p)
	}
}

// vocabFixture is the fixture module in testdata/vocabulary, whose package
// owner owns the word "failed" and the limit 16 << 20.
func vocabFixture(t *testing.T) *vocabModule {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("testdata", "vocabulary"))
	if err != nil {
		t.Fatal(err)
	}
	return newVocabModuleAt(root, "example.com/vocabulary")
}

// A held package fails on a string constant spelt out again and on an
// integer written as another expression, in its non-test files. One that
// takes the value from the owner, directly or through another package,
// passes, as does the same word in a package the row does not hold.
func TestVocabularyFailsAValueAHeldPackageDeclaresAgain(t *testing.T) {
	rows := []vocabRow{
		{Name: "end", Owner: "owner", Values: []any{"failed"}, Held: []string{"spelt", "borrowed", "relay"}},
		{Name: "cap", Owner: "owner", Values: []any{int64(16 << 20)}, Held: []string{"shifted", "borrowed"}},
	}
	got := vocabProblems(vocabFixture(t), rows)
	want := []string{
		`spelt/spelt.go:5: const failed is "failed", a value of the vocabulary end, which owner owns. Use owner.Failed instead, or a name declared from it.`,
		`shifted/shifted.go:5: var lineCap is 16777216, a value of the vocabulary cap, which owner owns. Use owner.LineCap instead, or a name declared from it.`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A row that names a package the module does not have, as its owner or a
// held package, fails, so a moved package does not empty it unseen.
func TestVocabularyFailsARowNamingNoPackage(t *testing.T) {
	rows := []vocabRow{
		{Name: "gone-owner", Owner: "moved", Values: []any{"failed"}, Held: []string{"spelt"}},
		{Name: "gone-held", Owner: "owner", Values: []any{"failed"}, Held: []string{"moved"}},
		{Name: "both", Owner: "owner", Values: []any{"failed", 1.5}, Held: []string{"spelt"}},
	}
	got := vocabProblems(vocabFixture(t), rows)
	want := []string{
		vocabPath + ": gone-owner names the owner moved: ",
		vocabPath + ": gone-held holds moved: ",
		vocabPath + ": both has the value 1.5, which is neither a string nor an integer.",
	}
	if len(got) != len(want) {
		t.Fatalf("problems:\n%s\nwant %d", strings.Join(got, "\n"), len(want))
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("problem %q, want it to start %q", got[i], want[i])
		}
	}
}
