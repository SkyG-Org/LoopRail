package parity

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/BurntSushi/toml"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/tui"
)

// manifestFile lists every element of the live page and the pane of the
// TUI that shows it, or why the TUI has none.
const manifestFile = "../parity.toml"

// assets are the page's template and scripts, whose data-el attributes
// name its elements.
const assets = "../render/assets"

// elements is parity.toml.
type elements struct {
	Element    []element    `toml:"element"`
	Exempt     []exemption  `toml:"exempt"`
	App        []appView    `toml:"app"`
	AppExempt  []exemption  `toml:"app_exempt"`
	ServerFact []serverFact `toml:"server_fact"`
	LeftOut    []serverFact `toml:"left_out"`
}

// serverFact is a field of an MCP tool's answer that front/model does not
// hold, as its JSON path names it, with why only the server knows it.
type serverFact struct {
	Field  string `toml:"field"`
	Reason string `toml:"reason"`
}

// element is one element of the page, by its data-el, the TUI's pane that
// shows it, and the facts the replay compares between the two.
type element struct {
	Web   string   `toml:"web"`
	Pane  string   `toml:"pane"`
	Facts []string `toml:"facts"`
	shownBy
}

// shownBy is what of MCP shows an element: the tools and resources, by their
// names in mcpserver.Answers(), comma-separated, or why none does.
type shownBy struct {
	MCP       string `toml:"mcp"`
	MCPExempt string `toml:"mcp_exempt"`
}

// appView is a view of the MCP App, by its ui:// resource, and the tools
// and resources it draws a run from.
type appView struct {
	URI string `toml:"uri"`
	MCP string `toml:"mcp"`
}

// exemption is what the page has and the TUI does not, with the reason: an
// element, by its data-el, or a behaviour of the page, with none.
type exemption struct {
	Web    string `toml:"web"`
	What   string `toml:"what"`
	Reason string `toml:"reason"`
	shownBy
}

func readElements(t *testing.T) elements {
	t.Helper()
	e, err := decodeElements()
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// decodeElements is parity.toml, or what is wrong with it.
func decodeElements() (elements, error) {
	var e elements
	md, err := toml.DecodeFile(manifestFile, &e)
	if err != nil {
		return e, err
	}
	if extra := md.Undecoded(); len(extra) > 0 {
		return e, fmt.Errorf("%s: unknown keys %v", manifestFile, extra)
	}
	return e, nil
}

// dataEl finds a data-el in the template, in markup a script writes, set
// through dataset or setAttribute, or given as the literal el first in the
// options of looprailModal.make, which sets it on the modal's overlay.
var dataEl = regexp.MustCompile(`data-el=\\?["']([a-z][a-z-]*)|dataset\.el\s*=\s*'([a-z][a-z-]*)'|setAttribute\('data-el',\s*'([a-z][a-z-]*)'\)|\bmake\(\{\s*el:\s*'([a-z][a-z-]*)'`)

// webElements is each data-el the page's assets name, once, sorted.
func webElements(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if ext := filepath.Ext(path); ext != ".js" && ext != ".tmpl" && ext != ".html" {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range dataEl.FindAllStringSubmatch(string(b), -1) {
			name := m[1] + m[2] + m[3] + m[4]
			if !slices.Contains(out, name) {
				out = append(out, name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func paneNames(reg *tui.Registry) []string {
	var out []string
	for _, d := range reg.Defs() {
		out = append(out, d.Name)
	}
	return out
}

// coverage is what is wrong with the manifest e, given the data-el names
// web of the page and the panes the TUI registers: a data-el with no
// entry, an entry with no data-el on the page, an entry whose pane is not
// registered, a registered pane no entry names, and an entry with no pane,
// or an exemption with no reason.
func coverage(e elements, web, panes []string) []string {
	var out []string
	named := map[string]int{}
	shown := map[string]bool{}
	for _, el := range e.Element {
		named[el.Web]++
		switch {
		case el.Web == "":
			out = append(out, fmt.Sprintf("an element of %s names no data-el", manifestFile))
			continue
		case !slices.Contains(web, el.Web):
			out = append(out, fmt.Sprintf("%s lists data-el=%q, which no element of the page has", manifestFile, el.Web))
		}
		switch {
		case el.Pane == "":
			out = append(out, fmt.Sprintf("data-el=%q names no pane of the TUI in %s, nor is it exempt", el.Web, manifestFile))
		case !slices.Contains(panes, el.Pane):
			out = append(out, fmt.Sprintf("data-el=%q is shown by the pane %q, which the TUI does not register", el.Web, el.Pane))
		default:
			shown[el.Pane] = true
		}
		for _, f := range el.Facts {
			if !slices.Contains(factNames, f) {
				out = append(out, fmt.Sprintf("data-el=%q compares the fact %q, which the replay does not read", el.Web, f))
			}
		}
	}
	for _, x := range e.Exempt {
		switch {
		case strings.TrimSpace(x.Reason) == "":
			out = append(out, fmt.Sprintf("the exemption of %s in %s gives no reason", cmpOr(x.Web, x.What), manifestFile))
		case x.What == "":
			out = append(out, fmt.Sprintf("the exemption of data-el=%q in %s does not say what it is", x.Web, manifestFile))
		}
		if x.Web == "" {
			continue
		}
		named[x.Web]++
		if !slices.Contains(web, x.Web) {
			out = append(out, fmt.Sprintf("%s exempts data-el=%q, which no element of the page has", manifestFile, x.Web))
		}
	}
	for name, n := range named {
		if n > 1 && name != "" {
			out = append(out, fmt.Sprintf("data-el=%q has %d entries in %s", name, n, manifestFile))
		}
	}
	for _, name := range web {
		if named[name] == 0 {
			out = append(out, fmt.Sprintf("the page's data-el=%q has no entry in %s: name the pane of the TUI that shows it, or exempt it with a reason", name, manifestFile))
		}
	}
	for _, p := range panes {
		if !shown[p] {
			out = append(out, fmt.Sprintf("the TUI's pane %q is in no entry of %s", p, manifestFile))
		}
	}
	slices.Sort(out)
	return out
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// Every element of the page has an entry, every entry's pane is
// registered, and every registered pane shows some element.
func TestEveryElementHasAPaneOrAnExemption(t *testing.T) {
	for _, p := range coverage(readElements(t), webElements(t, assets), paneNames(tui.Panes())) {
		t.Error(p)
	}
}

func TestTheAssetsNameTheElementsTheyDraw(t *testing.T) {
	web := webElements(t, assets)
	for _, want := range []string{"run-bar", "line", "rows", "trail", "failure", "theme-toggle", "chooser", "controls"} {
		if !slices.Contains(web, want) {
			t.Errorf("the page's assets name no data-el=%q: %v", want, web)
		}
	}
}

// Removing an entry, or a data-el added with none, fails, naming the
// element.
func TestCoverageNamesAnElementWithNoEntry(t *testing.T) {
	e := readElements(t)
	web, panes := webElements(t, assets), paneNames(tui.Panes())
	if len(e.Element) == 0 {
		t.Fatalf("%s lists no element", manifestFile)
	}
	gone := e.Element[0].Web
	e.Element = e.Element[1:]
	got := coverage(e, append(web, "new-thing"), panes)
	for _, name := range []string{gone, "new-thing"} {
		want := fmt.Sprintf(`the page's data-el=%q has no entry in ../parity.toml: name the pane of the TUI that shows it, or exempt it with a reason`, name)
		if !slices.Contains(got, want) {
			t.Errorf("no %q in %q", want, got)
		}
	}
}

// probe is a pane a test registers, which no entry names.
type probe struct{}

func (probe) Update(tea.Msg, *tui.State) tea.Cmd { return nil }
func (probe) View(*tui.State, int, int) string   { return "probe" }

// A pane registered with no entry fails, and so does an entry whose pane
// is not registered.
func TestCoverageNamesAPaneWithNoEntry(t *testing.T) {
	reg := tui.NewRegistry(append(slices.Clone(tui.PaneNames), "probe")...)
	for _, d := range tui.Panes().Defs() {
		if d.Name != "setup" {
			reg.Register(d)
		}
	}
	reg.Register(tui.PaneDef{Name: "probe", New: func() tui.Pane { return probe{} }})
	got := coverage(readElements(t), webElements(t, assets), paneNames(reg))
	want := []string{
		`data-el="setup" is shown by the pane "setup", which the TUI does not register`,
		`the TUI's pane "probe" is in no entry of ../parity.toml`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("coverage %q, want %q", got, want)
	}
}

func TestCoverageNamesWhatIsWrongWithAnEntry(t *testing.T) {
	e := elements{
		Element: []element{{Web: "line", Pane: "steps", Facts: []string{"steps", "colour"}}, {Web: "gone", Pane: "steps"}, {Web: "rows"}, {Web: "line", Pane: "steps"}},
		Exempt:  []exemption{{Web: "theme-toggle", What: "the theme toggle"}, {What: "hover highlights", Reason: "no hover"}},
	}
	got := coverage(e, []string{"line", "rows", "theme-toggle"}, []string{"steps"})
	want := []string{
		`../parity.toml lists data-el="gone", which no element of the page has`,
		`data-el="line" compares the fact "colour", which the replay does not read`,
		`data-el="line" has 2 entries in ../parity.toml`,
		`data-el="rows" names no pane of the TUI in ../parity.toml, nor is it exempt`,
		`the exemption of theme-toggle in ../parity.toml gives no reason`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("coverage %q, want %q", got, want)
	}
}

// Each server fact of parity.toml names its field once, with its reason.
func TestEachServerFactHasItsReason(t *testing.T) {
	facts := readElements(t).ServerFact
	if len(facts) == 0 {
		t.Fatalf("%s lists no server fact", manifestFile)
	}
	seen := map[string]bool{}
	for _, f := range facts {
		switch {
		case f.Field == "" || f.Reason == "":
			t.Errorf("the server fact %q in %s gives no field or no reason", f.Field, manifestFile)
		case seen[f.Field]:
			t.Errorf("the server fact %q is in %s twice", f.Field, manifestFile)
		}
		seen[f.Field] = true
	}
}

// Each field of front/model that parity.toml says no MCP answer gives
// names its field once, with its reason.
func TestEachLeftOutFieldHasItsReason(t *testing.T) {
	left := readElements(t).LeftOut
	if len(left) == 0 {
		t.Fatalf("%s lists no field left out", manifestFile)
	}
	seen := map[string]bool{}
	for _, f := range left {
		switch {
		case f.Field == "" || f.Reason == "":
			t.Errorf("the field left out %q in %s gives no field or no reason", f.Field, manifestFile)
		case seen[f.Field]:
			t.Errorf("the field left out %q is in %s twice", f.Field, manifestFile)
		}
		seen[f.Field] = true
		for _, path := range strings.Split(f.Field, ", ") {
			if !modelField(path) {
				t.Errorf("the field left out %q in %s is no field of model.Run", path, manifestFile)
			}
		}
	}
}

// modelField says path, as Run.Steps.Items.Attempts, names a field of
// model.Run, through its pointers, slices and maps.
func modelField(path string) bool {
	parts := strings.Split(path, ".")
	if parts[0] != "Run" {
		return false
	}
	t := reflect.TypeFor[model.Run]()
	for _, name := range parts[1:] {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct {
			return false
		}
		f, ok := t.FieldByName(name)
		if !ok || !f.IsExported() {
			return false
		}
		t = f.Type
	}
	return true
}
