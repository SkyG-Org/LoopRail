package structure

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/printer"
	"go/token"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// minBody is the fewest characters a normalized body has to count: a
// shorter one, such as a getter, says too little to be a copy.
const minBody = 40

// place is a function, method or struct type declaration: its file, from
// the module's folder, its name, with its receiver's type for a method, as
// T.Name, and its package's folder and line, which the baseline does not
// record.
type place struct {
	file, name, pkg string
	line            int
}

// key is the place as baseline.toml writes it: the file and the name, with
// no line, so an edit above it changes nothing.
func (p place) key() string { return p.file + " " + p.name }

// copyGroup is the places whose bodies, or whose fields, are equal, in two
// or more packages, sorted.
type copyGroup []place

// copyKind is what a census groups, as its failures name it: the table of
// baseline.toml that lists its groups, one of its places, what the places
// share, and how to remove a copy.
type copyKind struct {
	table, noun, shares, fix string
}

// functionCopies and structCopies are the two censuses.
var (
	functionCopies = copyKind{table: "function", noun: "function", shares: "body", fix: "Call one of them, or move it to a package both import."}
	structCopies   = copyKind{table: "struct", noun: "struct", shares: "fields", fix: "Use the other type."}
)

// copyEntry is a [[function]] or [[struct]] entry of baseline.toml: a
// group's places, and why it is let pass.
type copyEntry struct {
	Places []string `toml:"places"`
	Debt   string   `toml:"debt"`
	Keep   string   `toml:"keep"`
}

// normalized is a body printed without comments, with all white space
// removed.
func normalized(f goFile, body *ast.BlockStmt) (string, error) {
	var buf bytes.Buffer
	if err := printer.Fprint(&buf, f.fset, body); err != nil {
		return "", err
	}
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, buf.String()), nil
}

// declName is a function's name, or T.Name for a method of T or *T.
func declName(d *ast.FuncDecl) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		return d.Name.Name
	}
	typ := d.Recv.List[0].Type
	for {
		switch e := typ.(type) {
		case *ast.StarExpr:
			typ = e.X
			continue
		case *ast.IndexExpr:
			typ = e.X
			continue
		case *ast.IndexListExpr:
			typ = e.X
			continue
		case *ast.Ident:
			return e.Name + "." + d.Name.Name
		}
		return d.Name.Name
	}
}

// functionGroups is each group of function and method declarations of the
// files whose bodies are equal once normalized, and in two or more
// packages. The name, the receiver and the signature are ignored, and a
// body under minBody characters, or a function literal, does not count.
func functionGroups(files []goFile) ([]copyGroup, error) {
	byBody := map[string]copyGroup{}
	for _, f := range files {
		for _, decl := range f.ast.Decls {
			d, ok := decl.(*ast.FuncDecl)
			if !ok || d.Body == nil {
				continue
			}
			body, err := normalized(f, d.Body)
			if err != nil {
				return nil, err
			}
			if utf8.RuneCountInString(body) < minBody {
				continue
			}
			byBody[body] = append(byBody[body], place{file: f.path, name: declName(d), pkg: f.pkg, line: f.line(d.Pos())})
		}
	}
	return crossPackageGroups(byBody), nil
}

// crossPackageGroups is each group of by whose places are in two or more
// packages, with its places sorted, sorted by its first place.
func crossPackageGroups(by map[string]copyGroup) []copyGroup {
	var out []copyGroup
	for _, g := range by {
		if len(packagesOf(g)) < 2 {
			continue
		}
		slices.SortFunc(g, func(a, b place) int { return strings.Compare(a.key(), b.key()) })
		out = append(out, g)
	}
	slices.SortFunc(out, func(a, b copyGroup) int { return strings.Compare(a[0].key(), b[0].key()) })
	return out
}

// packagesOf is the package folders of a group's places.
func packagesOf(g copyGroup) []string {
	var out []string
	for _, p := range g {
		if !slices.Contains(out, p.pkg) {
			out = append(out, p.pkg)
		}
	}
	return out
}

// keys is the keys of a group's places.
func (g copyGroup) keys() []string {
	var out []string
	for _, p := range g {
		out = append(out, p.key())
	}
	return out
}

// copyProblems is each way the groups and the baseline's entries differ:
// a group no entry lists, a place of a group its entry lacks, a place of
// an entry its group no longer has, and an entry without exactly one of
// debt and keep. The entries are those of kind's table.
func copyProblems(kind copyKind, groups []copyGroup, entries []copyEntry) []string {
	var out []string
	matched := make([]int, len(entries))
	for i, e := range entries {
		matched[i] = -1
		best := 0
		for j, g := range groups {
			n := 0
			for _, k := range g.keys() {
				if slices.Contains(e.Places, k) {
					n++
				}
			}
			if n > best {
				matched[i], best = j, n
			}
		}
		if problem := entryProblem(e.Debt, e.Keep); problem != "" {
			out = append(out, fmt.Sprintf("%s: the [[%s]] entry of %s %s.", baselinePath, kind.table, entryName(e), problem))
		}
	}
	for j, g := range groups {
		var mine []int
		for i := range entries {
			if matched[i] == j {
				mine = append(mine, i)
			}
		}
		switch {
		case len(mine) > 1:
			var names []string
			for _, i := range mine {
				names = append(names, entryName(entries[i]))
			}
			out = append(out, fmt.Sprintf("%s: the [[%s]] entries of %s list one group; merge them into one.", baselinePath, kind.table, strings.Join(names, " and ")))
		case len(mine) == 0:
			out = append(out, newCopy(kind, g, g[0], nil))
		default:
			e := entries[mine[0]]
			for _, p := range g {
				if !slices.Contains(e.Places, p.key()) {
					out = append(out, newCopy(kind, g, p, &e))
					break
				}
			}
		}
	}
	for i, e := range entries {
		var have []string
		if matched[i] >= 0 {
			have = groups[matched[i]].keys()
		}
		for _, k := range e.Places {
			if !slices.Contains(have, k) {
				out = append(out, fmt.Sprintf("%s: the [[%s]] entry of %s lists %s, which no longer has the group's %s. Delete it from the entry's places, and the entry when fewer than two are left.", baselinePath, kind.table, entryName(e), k, kind.shares))
			}
		}
	}
	return out
}

// entryName names an entry by its first place.
func entryName(e copyEntry) string {
	if len(e.Places) == 0 {
		return "no places"
	}
	return e.Places[0]
}

// newCopy is the failure for the place p of the group g that its entry e
// lacks, or that no entry lists when e is nil: every other place of the
// group with its line, what the baseline says of the group, and what to do.
func newCopy(kind copyKind, g copyGroup, p place, e *copyEntry) string {
	var b strings.Builder
	others, where := fmt.Sprintf("%d %ss", len(g)-1, kind.noun), "in other packages"
	if len(g) == 2 {
		others, where = "a "+kind.noun, "in another package"
	}
	for _, o := range g {
		if o != p && o.pkg == p.pkg {
			where = "elsewhere"
		}
	}
	fmt.Fprintf(&b, "%s:%d: %s has the %s of %s %s:\n", p.file, p.line, p.name, kind.shares, others, where)
	for _, o := range g {
		if o != p {
			fmt.Fprintf(&b, "    %s:%d  %s\n", o.file, o.line, o.name)
		}
	}
	switch {
	case e == nil:
		fmt.Fprintf(&b, "  baseline.toml lists no such group; this change makes one of %d places.\n", len(g))
	default:
		as := "debt"
		if e.Debt == "" && e.Keep != "" {
			as = "keep"
		}
		fmt.Fprintf(&b, "  baseline.toml lists this group as %s, with %d places; this change makes it %d.\n", as, len(e.Places), len(g))
	}
	b.WriteString("  " + kind.fix + " To keep a copy, give the group keep = \"<reason>\" in " + baselinePath + ".")
	return b.String()
}

// minStructFields is the fewest fields a struct has to count: a smaller
// one, such as a pair, says too little to be a copy.
const minStructFields = 3

// structFields is the fields of a struct type, one line each, as its name,
// its type and its tag print, in declaration order, with the type's
// parameters first, and how many fields it has. An embedded field has no
// name.
func structFields(f goFile, params *ast.FieldList, st *ast.StructType) (string, int, error) {
	var lines []string
	n := 0
	for _, list := range []*ast.FieldList{params, st.Fields} {
		if list == nil {
			continue
		}
		for _, field := range list.List {
			typ, err := printedStructType(f, field.Type)
			if err != nil {
				return "", 0, err
			}
			tag := ""
			if field.Tag != nil {
				tag = field.Tag.Value
			}
			names := []string{""}
			if len(field.Names) > 0 {
				names = names[:0]
				for _, name := range field.Names {
					names = append(names, name.Name)
				}
			}
			for _, name := range names {
				if list == params {
					lines = append(lines, "["+name+" "+typ+"]")
					continue
				}
				lines = append(lines, strings.TrimSpace(name+" "+typ+" "+tag))
				n++
			}
		}
	}
	return strings.Join(lines, "\n"), n, nil
}

// printedStructType is a type as it prints, with each run of white space
// one space.
func printedStructType(f goFile, typ ast.Expr) (string, error) {
	var buf bytes.Buffer
	if err := printer.Fprint(&buf, f.fset, typ); err != nil {
		return "", err
	}
	return strings.Join(strings.Fields(buf.String()), " "), nil
}

// structGroups is each group of named struct types declared at the top of
// the files whose fields are equal, as structFields prints them, and in
// two or more packages. The type's name is ignored. A struct under
// minStructFields fields does not count, nor does a type alias or a type
// defined from another named type.
func structGroups(files []goFile) ([]copyGroup, error) {
	byFields := map[string]copyGroup{}
	for _, f := range files {
		for _, decl := range f.ast.Decls {
			d, ok := decl.(*ast.GenDecl)
			if !ok || d.Tok != token.TYPE {
				continue
			}
			for _, spec := range d.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok || ts.Assign.IsValid() {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok {
					continue
				}
				fields, n, err := structFields(f, ts.TypeParams, st)
				if err != nil {
					return nil, err
				}
				if n < minStructFields {
					continue
				}
				byFields[fields] = append(byFields[fields], place{file: f.path, name: ts.Name.Name, pkg: f.pkg, line: f.line(ts.Pos())})
			}
		}
	}
	return crossPackageGroups(byFields), nil
}

// No function body is in a second package unless baseline.toml lists its
// group.
func TestNoNewCopies(t *testing.T) {
	files, err := goFiles(moduleDir)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := functionGroups(files)
	if err != nil {
		t.Fatal(err)
	}
	var entries []copyEntry
	if err := readTable(baselineFile, "function", &entries); err != nil {
		t.Fatal(err)
	}
	for _, p := range copyProblems(functionCopies, groups, entries) {
		t.Error(p)
	}
}

// No struct's fields are in a second package unless baseline.toml lists
// its group.
func TestNoNewStructCopies(t *testing.T) {
	files, err := goFiles(moduleDir)
	if err != nil {
		t.Fatal(err)
	}
	groups, err := structGroups(files)
	if err != nil {
		t.Fatal(err)
	}
	var entries []copyEntry
	if err := readTable(baselineFile, structCopies.table, &entries); err != nil {
		t.Fatal(err)
	}
	for _, p := range copyProblems(structCopies, groups, entries) {
		t.Error(p)
	}
}

// body is a function body long enough to count, and other one with another
// body.
const (
	body  = "{\n\tfor i := range xs {\n\t\tif xs[i] == want {\n\t\t\treturn true\n\t\t}\n\t}\n\treturn false\n}\n"
	other = "{\n\tfor i := range xs {\n\t\tif xs[i] != want {\n\t\t\treturn true\n\t\t}\n\t}\n\treturn false\n}\n"
)

// census is the groups of the invented tree files.
func census(t *testing.T, files map[string]string) []copyGroup {
	t.Helper()
	parsed, err := goFiles(writeTree(t, files))
	if err != nil {
		t.Fatal(err)
	}
	groups, err := functionGroups(parsed)
	if err != nil {
		t.Fatal(err)
	}
	return groups
}

// tree is three packages that hold one body, under other names, a
// receiver and other comments and spacing, and a fourth that holds a
// function of the same name with another body.
var tree = map[string]string{
	"a/a.go": "package a\n\nfunc same(xs []int, want int) bool " + body,
	"b/b.go": "package b\n\n// has says so.\nfunc has(xs []string, want string) bool {\n\t// look\n\tfor i := range xs { if xs[i] == want { return true } }\n\treturn false\n}\n",
	"c/c.go": "package c\n\ntype T struct{}\n\nfunc (t *T) same(xs []int, want int) bool " + body,
	"d/d.go": "package d\n\nfunc same(xs []int, want int) bool " + other,
}

func TestCopiesAreGroupedByTheirBody(t *testing.T) {
	groups := census(t, tree)
	if len(groups) != 1 {
		t.Fatalf("groups %v, want one", groups)
	}
	if got, want := groups[0].keys(), []string{"a/a.go same", "b/b.go has", "c/c.go T.same"}; !slices.Equal(got, want) {
		t.Errorf("group %q, want %q", got, want)
	}
}

func TestAShortBodyAndATestFileDoNotCount(t *testing.T) {
	short := "{\n\treturn len(xs) > 0 && xs[0] == want\n}\n"
	groups := census(t, map[string]string{
		"a/a.go":      "package a\n\nfunc first(xs []int, want int) bool " + short,
		"b/b.go":      "package b\n\nfunc first(xs []int, want int) bool " + short,
		"c/c.go":      "package c\n\nfunc same(xs []int, want int) bool " + body,
		"d/d_test.go": "package d\n\nfunc same(xs []int, want int) bool " + body,
		"e/e.go":      "package e\n\nvar same = func(xs []int, want int) bool " + body,
	})
	if len(groups) != 0 {
		t.Errorf("groups %v, want none", groups)
	}
}

func TestANewCopyIsNamed(t *testing.T) {
	groups := census(t, tree)
	got := copyProblems(functionCopies, groups, []copyEntry{{Places: []string{"a/a.go same", "c/c.go T.same"}, Debt: "#1561"}})
	want := []string{`b/b.go:4: has has the body of 2 functions in other packages:
    a/a.go:3  same
    c/c.go:5  T.same
  baseline.toml lists this group as debt, with 2 places; this change makes it 3.
  Call one of them, or move it to a package both import. To keep a copy, give the group keep = "<reason>" in internal/structure/baseline.toml.`}
	if !slices.Equal(got, want) {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAGroupNoEntryListsIsNamed(t *testing.T) {
	got := copyProblems(functionCopies, census(t, tree), nil)
	want := []string{`a/a.go:3: same has the body of 2 functions in other packages:
    b/b.go:4  has
    c/c.go:5  T.same
  baseline.toml lists no such group; this change makes one of 3 places.
  Call one of them, or move it to a package both import. To keep a copy, give the group keep = "<reason>" in internal/structure/baseline.toml.`}
	if !slices.Equal(got, want) {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAStalePlaceIsNamed(t *testing.T) {
	got := copyProblems(functionCopies, census(t, tree), []copyEntry{
		{Places: []string{"a/a.go same", "b/b.go has", "c/c.go T.same", "d/d.go same"}, Keep: "a reason"},
		{Places: []string{"e/e.go gone", "f/f.go gone"}, Debt: "#1561"},
	})
	want := []string{
		"internal/structure/baseline.toml: the [[function]] entry of a/a.go same lists d/d.go same, which no longer has the group's body. Delete it from the entry's places, and the entry when fewer than two are left.",
		"internal/structure/baseline.toml: the [[function]] entry of e/e.go gone lists e/e.go gone, which no longer has the group's body. Delete it from the entry's places, and the entry when fewer than two are left.",
		"internal/structure/baseline.toml: the [[function]] entry of e/e.go gone lists f/f.go gone, which no longer has the group's body. Delete it from the entry's places, and the entry when fewer than two are left.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAnEntryWithBothKeysOrNeitherIsNamed(t *testing.T) {
	places := []string{"a/a.go same", "b/b.go has", "c/c.go T.same"}
	for _, c := range []struct {
		entry copyEntry
		want  string
	}{
		{copyEntry{Places: places, Debt: "#1561", Keep: "a reason"},
			"internal/structure/baseline.toml: the [[function]] entry of a/a.go same has both debt and keep; give it one of them."},
		{copyEntry{Places: places},
			`internal/structure/baseline.toml: the [[function]] entry of a/a.go same has neither debt nor keep; give it debt = "#<issue>", the open issue whose fix removes it, or keep = "<reason>".`},
	} {
		if got := copyProblems(functionCopies, census(t, tree), []copyEntry{c.entry}); !slices.Equal(got, []string{c.want}) {
			t.Errorf("problems %q, want %q", got, c.want)
		}
	}
}

// structCensus is the struct groups of the invented tree files.
func structCensus(t *testing.T, files map[string]string) []copyGroup {
	t.Helper()
	parsed, err := goFiles(writeTree(t, files))
	if err != nil {
		t.Fatal(err)
	}
	groups, err := structGroups(parsed)
	if err != nil {
		t.Fatal(err)
	}
	return groups
}

// structTree is three packages that hold one struct's fields, under other
// names and with other comments and spacing, one inside a group of
// declarations, and a fourth that holds them in another order and with
// another tag.
var structTree = map[string]string{
	"a/a.go": "package a\n\ntype Usage struct {\n\tio.Reader\n\tInUse int `json:\"in_use\"`\n\tMax   int `json:\"max\"`\n}\n",
	"b/b.go": "package b\n\n// limitView is a view.\ntype limitView struct {\n\tio.Reader // embedded\n\n\tInUse int `json:\"in_use\"`\n\t// Max caps it.\n\tMax int `json:\"max\"`\n}\n",
	"c/c.go": "package c\n\ntype (\n\tother int\n\tSlot  struct{ io.Reader; InUse int `json:\"in_use\"`; Max int `json:\"max\"` }\n)\n",
	"d/d.go": "package d\n\ntype Swapped struct {\n\tio.Reader\n\tMax   int `json:\"max\"`\n\tInUse int `json:\"in_use\"`\n}\n\ntype Tagged struct {\n\tio.Reader\n\tInUse int `json:\"used\"`\n\tMax   int `json:\"max\"`\n}\n",
}

func TestStructCopiesAreGroupedByTheirFields(t *testing.T) {
	groups := structCensus(t, structTree)
	if len(groups) != 1 {
		t.Fatalf("groups %v, want one", groups)
	}
	if got, want := groups[0].keys(), []string{"a/a.go Usage", "b/b.go limitView", "c/c.go Slot"}; !slices.Equal(got, want) {
		t.Errorf("group %q, want %q", got, want)
	}
}

func TestAPairAnAliasAndATestFileDoNotCountAsStructCopies(t *testing.T) {
	fields := "struct {\n\tInUse int\n\tMax   int\n\tKey   string\n}\n"
	groups := structCensus(t, map[string]string{
		"a/a.go":      "package a\n\ntype Pair struct {\n\tInUse int\n\tMax   int\n}\n",
		"b/b.go":      "package b\n\ntype Pair struct {\n\tInUse int\n\tMax   int\n}\n",
		"c/c.go":      "package c\n\ntype Usage " + fields,
		"d/d.go":      "package d\n\ntype Usage = " + fields,
		"e/e.go":      "package e\n\nimport \"c\"\n\ntype Usage c.Usage\n",
		"f/f_test.go": "package f\n\ntype Usage " + fields,
		"g/g.go":      "package g\n\nfunc f() {\n\ttype Usage " + fields + "\t_ = Usage{}\n}\n",
	})
	if len(groups) != 0 {
		t.Errorf("groups %v, want none", groups)
	}
}

func TestANewStructCopyIsNamed(t *testing.T) {
	got := copyProblems(structCopies, structCensus(t, structTree), []copyEntry{{Places: []string{"a/a.go Usage", "b/b.go limitView"}, Keep: "a reason"}})
	want := []string{`c/c.go:5: Slot has the fields of 2 structs in other packages:
    a/a.go:3  Usage
    b/b.go:4  limitView
  baseline.toml lists this group as keep, with 2 places; this change makes it 3.
  Use the other type. To keep a copy, give the group keep = "<reason>" in internal/structure/baseline.toml.`}
	if !slices.Equal(got, want) {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestAStaleStructPlaceIsNamed(t *testing.T) {
	got := copyProblems(structCopies, structCensus(t, structTree), []copyEntry{
		{Places: []string{"a/a.go Usage", "b/b.go limitView", "c/c.go Slot", "d/d.go Swapped"}, Debt: "#1561"},
	})
	want := []string{
		"internal/structure/baseline.toml: the [[struct]] entry of a/a.go Usage lists d/d.go Swapped, which no longer has the group's fields. Delete it from the entry's places, and the entry when fewer than two are left.",
	}
	if !slices.Equal(got, want) {
		t.Errorf("problems:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
