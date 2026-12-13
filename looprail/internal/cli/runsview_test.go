package cli

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
)

func keyMsg(k string) tea.KeyMsg {
	named := map[string]tea.KeyType{"enter": tea.KeyEnter, "esc": tea.KeyEsc, "backspace": tea.KeyBackspace,
		"up": tea.KeyUp, "down": tea.KeyDown, "space": tea.KeySpace, "tab": tea.KeyTab, "shift+tab": tea.KeyShiftTab,
		"left": tea.KeyLeft, "right": tea.KeyRight, "ctrl+s": tea.KeyCtrlS, "ctrl+o": tea.KeyCtrlO, "ctrl+u": tea.KeyCtrlU}
	if t, ok := named[k]; ok {
		return tea.KeyMsg{Type: t}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

// typeKeys sends each key: a name such as enter or esc, or else each rune of
// the string as a key of its own.
func typeKeys[M tea.Model](m M, ks ...string) M {
	for _, k := range ks {
		msgs := []tea.KeyMsg{keyMsg(k)}
		if msgs[0].Type == tea.KeyRunes {
			msgs = nil
			for _, r := range k {
				msgs = append(msgs, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
			}
		}
		for _, msg := range msgs {
			next, _ := m.Update(msg)
			m = next.(M)
		}
	}
	return m
}

var noStop = func(string) error { return nil }

func viewRuns() []runInfo {
	at := func(h int) time.Time { return time.Date(2026, 11, 9, h, 0, 0, 0, time.UTC) }
	return []runInfo{
		{Run: "x-4", Looprail: "alpha", State: "unfinished", Started: at(4), Resumable: true},
		{Run: "x-3", Looprail: "beta", State: "passed", Started: at(3)},
		{Run: "x-2", Looprail: "alpha", State: "failed (exit 1)", Started: at(2), Resumable: true},
		{Run: "x-1", Looprail: "gamma", State: "passed", Started: at(1), Inputs: map[string]any{"topic": "Needle in a haystack"}},
	}
}

func ids(runs []runInfo) []string {
	var out []string
	for _, r := range runs {
		out = append(out, r.Run)
	}
	return out
}

func titleOf(m runsView) string {
	return strings.SplitN(m.View(), "\n", 2)[0]
}

func bottomOf(view string) string {
	return view[strings.LastIndex(view, "\n")+1:]
}

func TestTableCutsLongInputValues(t *testing.T) {
	exact, over := strings.Repeat("a", 100), strings.Repeat("b", 101)
	multi := strings.Repeat("é", 150)
	got := tableInputs(map[string]any{"exact": exact, "over": over, "multi": multi, "some_long_key_name": "x  y"})
	want := []string{
		"exact=" + exact,
		"multi=" + strings.Repeat("é", 99) + "…",
		"over=" + strings.Repeat("b", 99) + "…",
		"some_long_key_name=x y",
	}
	if !slices.Equal(got, want) {
		t.Errorf("inputs:\n%q\nwant\n%q", got, want)
	}
	if got := tableInputs(nil); !slices.Equal(got, []string{"-"}) {
		t.Errorf("no inputs: %q", got)
	}
	_, blocks := runsTable([]runInfo{{Run: "x-1", Inputs: map[string]any{"a": over, "b": 1}}}, ".", &ui.Out{})
	if len(blocks[0]) != 2 || strings.Count(blocks[0][0].text(), "b") != 99 {
		t.Errorf("table block:\n%s\n%s", blocks[0][0].text(), blocks[0][1].text())
	}
}

func TestRunPageShowsTheFullInput(t *testing.T) {
	p := t.TempDir()
	projectRuns(t, p)
	value := strings.Repeat("é", 150)
	writeRun(t, p, "x-1", fmt.Sprintf(`{"loop":"x","started":"2026-11-09T09:00:00Z","exit":0,"inputs":{"k":%q},"steps":[]}`, value), false)
	runs, err := listRuns(p)
	if err != nil {
		t.Fatal(err)
	}
	m := newRunsView(p, runs, false, noStop)
	if n := strings.Count(m.View(), "é"); n != 99 {
		t.Errorf("the list shows %d of the value's runes, want 99", n)
	}
	m = typeKeys(m, "enter")
	if !m.open || strings.Count(m.View(), "é") != 150 {
		t.Errorf("run page:\n%s", m.View())
	}
}

func TestPickerSearchesForwardAndBack(t *testing.T) {
	p := newPicker(viewRuns(), ".", false)
	p = typeKeys(p, "/", "alpha")
	if !p.find.typing || p.sel != 2 || bottomOf(p.View()) != "/alpha  [2/2]" {
		t.Errorf("typing: sel %d, bottom %q", p.sel, bottomOf(p.View()))
	}
	p = typeKeys(p, "enter")
	if p.find.typing || p.sel != 2 || p.find.query != "alpha" || p.find.note != "" {
		t.Errorf("enter: %+v sel %d", p.find, p.sel)
	}
	if !strings.HasPrefix(bottomOf(p.View()), "[2/2]  ↑/↓ move") {
		t.Errorf("bottom after the search: %q", bottomOf(p.View()))
	}
	p = typeKeys(p, "n")
	if p.sel != 0 || p.find.note != "search hit BOTTOM, continuing at TOP" || !strings.Contains(p.View(), "continuing at TOP  [1/2]") {
		t.Errorf("n: sel %d, view:\n%s", p.sel, p.View())
	}
	p = typeKeys(p, "n")
	if p.sel != 2 || p.find.note != "" {
		t.Errorf("n again: sel %d, note %q", p.sel, p.find.note)
	}
	p = typeKeys(p, "N")
	if p.sel != 0 || p.find.note != "" {
		t.Errorf("N: sel %d, note %q", p.sel, p.find.note)
	}
	p = typeKeys(p, "N")
	if p.sel != 2 || p.find.note != "search hit TOP, continuing at BOTTOM" {
		t.Errorf("N past the top: sel %d, note %q", p.sel, p.find.note)
	}

	p = newPicker(viewRuns(), ".", false)
	p = typeKeys(p, "?", "beta", "enter")
	if p.sel != 1 || p.find.note != "search hit TOP, continuing at BOTTOM" || !p.find.qback {
		t.Errorf("? from the top: sel %d, %+v", p.sel, p.find)
	}
	p = typeKeys(p, "?", "alpha", "enter")
	if p.sel != 0 || p.find.note != "" {
		t.Errorf("? alpha: sel %d, %+v", p.sel, p.find)
	}
	p = typeKeys(p, "n")
	if p.sel != 2 || p.find.note != "search hit TOP, continuing at BOTTOM" {
		t.Errorf("n after ?: sel %d, note %q", p.sel, p.find.note)
	}
	p = typeKeys(p, "N")
	if p.sel != 0 || p.find.note != "search hit BOTTOM, continuing at TOP" {
		t.Errorf("N after ?: sel %d, note %q", p.sel, p.find.note)
	}
}

func TestPickerSearchLooksInStateFileAndFullInputs(t *testing.T) {
	runs := viewRuns()
	runs[1].File = "/p/.agents/looprails/deploy.toml"
	runs[3].Inputs = map[string]any{"topic": strings.Repeat("a", 120) + "TAILEND"}
	p := newPicker(runs, ".", false)
	for q, want := range map[string]int{"exit 1": 2, "deploy": 1, "tailend": 3, "x-4": 0} {
		if got := typeKeys(p, "/", q, "enter"); got.sel != want {
			t.Errorf("/%s picked %d, want %d", q, got.sel, want)
		}
	}
}

func TestPickerSearchIsSmartcase(t *testing.T) {
	runs := viewRuns()
	runs[1].Looprail, runs[3].Looprail = "Build", "build"
	p := newPicker(runs, ".", false)
	if got := typeKeys(p, "/", "build", "enter"); got.sel != 1 || got.position() != "[1/2]" {
		t.Errorf("lowercase: sel %d %s", got.sel, got.position())
	}
	got := typeKeys(p, "/", "build", "enter", "n")
	if got.sel != 3 {
		t.Errorf("lowercase n: sel %d", got.sel)
	}
	got = typeKeys(p, "/", "Build", "enter", "n")
	if got.sel != 1 || got.position() != "[1/1]" || got.find.note != "search hit BOTTOM, continuing at TOP" {
		t.Errorf("uppercase: sel %d %s %q", got.sel, got.position(), got.find.note)
	}
}

func TestPickerSearchNotFound(t *testing.T) {
	p := typeKeys(newPicker(viewRuns(), ".", false), "down", "/", "zzz")
	if p.sel != 1 || bottomOf(p.View()) != "/zzz  Pattern not found: zzz" {
		t.Errorf("typing: sel %d, bottom %q", p.sel, bottomOf(p.View()))
	}
	p = typeKeys(p, "enter")
	if p.sel != 1 || bottomOf(p.View()) != "Pattern not found: zzz" {
		t.Errorf("enter: sel %d, bottom %q", p.sel, bottomOf(p.View()))
	}
	p = typeKeys(p, "n")
	if p.sel != 1 || p.find.note != "Pattern not found: zzz" {
		t.Errorf("n: sel %d, note %q", p.sel, p.find.note)
	}
	p = typeKeys(p, "down")
	if p.find.note != "" || strings.Contains(p.View(), "Pattern not found") {
		t.Errorf("the note outlived the next key:\n%s", p.View())
	}
}

func TestPickerSearchEscPutsTheSelectionBack(t *testing.T) {
	p := typeKeys(newPicker(viewRuns(), ".", false), "down", "/", "gamma")
	if p.sel != 3 {
		t.Fatalf("typing moved to %d", p.sel)
	}
	p = typeKeys(p, "esc")
	if p.done || p.find.typing || p.sel != 1 || p.find.query != "" {
		t.Errorf("esc: sel %d, %+v", p.sel, p.find)
	}
	p = typeKeys(p, "/", "gam", "backspace", "backspace", "backspace")
	if !p.find.typing || p.find.input != "" || p.sel != 1 {
		t.Errorf("backspace to empty: sel %d, %+v", p.sel, p.find)
	}
	p = typeKeys(p, "backspace")
	if p.find.typing || p.sel != 1 {
		t.Errorf("backspace on empty: sel %d, %+v", p.sel, p.find)
	}
}

func TestPickerPromptTakesEveryKey(t *testing.T) {
	p := typeKeys(newPicker(viewRuns(), ".", false), "/", "jkqgGfsunN?/", "space", "x")
	if p.done || !p.find.typing || p.find.input != "jkqgGfsunN?/ x" || p.sel != 0 {
		t.Errorf("sel %d, done %v, %+v", p.sel, p.done, p.find)
	}

	m := typeKeys(newRunsView(".", viewRuns(), false, noStop), "/", "qfsSuG")
	if m.done || m.filter != 0 || m.sortBy != 0 || !m.desc || m.list.find.input != "qfsSuG" || m.note != "" {
		t.Errorf("runs view: done %v filter %d sort %d desc %v note %q %+v", m.done, m.filter, m.sortBy, m.desc, m.note, m.list.find)
	}
	m = typeKeys(m, "esc")
	if m.done || m.list.find.typing {
		t.Errorf("esc in the prompt quit the list")
	}
}

func TestPickerHighlightsMatches(t *testing.T) {
	p := typeKeys(newPicker(viewRuns(), ".", true), "/", "lph", "enter")
	if got := p.out.Reverse("x"); got != "\x1b[7mx\x1b[0m" {
		t.Fatalf("a match is drawn %q", got)
	}
	if n := strings.Count(p.View(), p.out.Reverse("lph")); n != 2 {
		t.Errorf("%d highlighted matches, view:\n%q", n, p.View())
	}
	cyanText := painter(p.out, ui.Cyan)
	got := p.draw(row{{"ab", cyanText}, {"cd", nil}}, "bc")
	if want := cyanText("a") + p.out.Reverse(cyanText("b")) + p.out.Reverse("c") + "d"; got != want {
		t.Errorf("a match across spans:\n%q\nwant\n%q", got, want)
	}
	if got := p.draw(row{{"Ééé", nil}}, "éé"); got != p.out.Reverse("Éé")+"é" {
		t.Errorf("highlight of runes: %q", got)
	}
	if strings.Contains(typeKeys(newPicker(viewRuns(), ".", false), "/", "lph", "enter").View(), "\x1b") {
		t.Error("highlighted without color")
	}
}

func TestPickerWithoutSearchTextsSearchesItsRows(t *testing.T) {
	o := &ui.Out{Color: true}
	p := picker{title: "Run which looprail?", help: "↑/↓ move · / search · n/N next · enter run · q quit", header: row{{"FILE", nil}}, out: o,
		blocks: [][]row{{{{"a/checks.toml (project)", nil}}}, {{{"b/", nil}, {"checks", o.Command}, {".toml (home)", nil}}}, {{{"c/deploy.toml (home)", nil}}}}}
	p = typeKeys(p, "/", "home", "enter")
	if p.sel != 1 || p.position() != "[1/2]" {
		t.Errorf("sel %d %s", p.sel, p.position())
	}
	p = typeKeys(p, "/", "s.toml", "enter")
	if p.sel != 0 || p.find.note != "search hit BOTTOM, continuing at TOP" {
		t.Errorf("a match across spans: sel %d %q", p.sel, p.find.note)
	}
	if rp := newPicker(viewRuns(), ".", false); !strings.Contains(rp.help, "/ search - n/N next") || strings.Contains(rp.help, "filter") {
		t.Errorf("run picker help: %q", rp.help)
	}
	if rp := newPicker(viewRuns(), ".", true); !strings.Contains(rp.help, "/ search · n/N next") {
		t.Errorf("run picker help in colour: %q", rp.help)
	}
}

func TestRunsViewCounts(t *testing.T) {
	m := newRunsView(".", viewRuns(), false, noStop)
	if got := titleOf(m); got != "Runs (4) - sort: started ↓" {
		t.Errorf("title %q", got)
	}
	if got := bottomOf(m.View()); got != runsHelp(m.out) {
		t.Errorf("help %q", got)
	}
	m = typeKeys(m, "f", "f")
	if got := titleOf(m); got != "Runs (2 of 4) - state: passed - sort: started ↓" {
		t.Errorf("filtered title %q", got)
	}
	m = typeKeys(m, "/", "x-", "enter")
	if got := bottomOf(m.View()); got != "[2/2]  "+runsHelp(m.out) {
		t.Errorf("search position %q", got)
	}
}

func TestRunsViewFiltersByState(t *testing.T) {
	m := newRunsView(".", viewRuns(), false, noStop)
	want := []struct {
		name string
		runs []string
	}{
		{"unfinished", []string{"x-4"}},
		{"passed", []string{"x-3", "x-1"}},
		{"failed", []string{"x-2"}},
		{"resumable", []string{"x-4", "x-2"}},
		{"all", []string{"x-4", "x-3", "x-2", "x-1"}},
	}
	for _, w := range want {
		m = typeKeys(m, "f")
		if runFilters[m.filter].name != w.name || !slices.Equal(ids(m.runs), w.runs) {
			t.Errorf("filter %s: %v, want %s %v", runFilters[m.filter].name, ids(m.runs), w.name, w.runs)
		}
		if w.name != "all" && !strings.Contains(titleOf(m), "- state: "+w.name+" -") {
			t.Errorf("title %q", titleOf(m))
		}
	}
	if strings.Contains(titleOf(m), "state:") {
		t.Errorf("title with no filter %q", titleOf(m))
	}
}

func TestRunsViewShowsAFilterThatKeepsNoRun(t *testing.T) {
	runs := viewRuns()[1:2]
	m := typeKeys(newRunsView(".", runs, false, noStop), "f")
	if len(m.runs) != 0 || !strings.Contains(m.View(), "Runs (0 of 1) - state: unfinished") || !strings.Contains(m.View(), "No run is unfinished.") {
		t.Errorf("view:\n%s", m.View())
	}
	m = typeKeys(m, "down", "enter", "/", "x", "f")
	if m.open || m.done || m.list.find.typing || runFilters[m.filter].name != "passed" || len(m.runs) != 1 {
		t.Errorf("keys on an empty list: open %v done %v filter %d %+v", m.open, m.done, m.filter, m.list.find)
	}
}

func TestRunsViewSorts(t *testing.T) {
	m := newRunsView(".", viewRuns(), false, noStop)
	steps := []struct {
		key, title string
		runs       []string
	}{
		{"S", "started ↑", []string{"x-1", "x-2", "x-3", "x-4"}},
		{"s", "looprail ↑", []string{"x-4", "x-2", "x-3", "x-1"}},
		{"S", "looprail ↓", []string{"x-1", "x-3", "x-4", "x-2"}},
		{"s", "state ↑", []string{"x-2", "x-3", "x-1", "x-4"}},
		{"S", "state ↓", []string{"x-4", "x-3", "x-1", "x-2"}},
		{"s", "run ↑", []string{"x-1", "x-2", "x-3", "x-4"}},
		{"S", "run ↓", []string{"x-4", "x-3", "x-2", "x-1"}},
		{"s", "started ↓", []string{"x-4", "x-3", "x-2", "x-1"}},
	}
	for _, s := range steps {
		m = typeKeys(m, s.key)
		if !strings.HasSuffix(titleOf(m), "sort: "+s.title) || !slices.Equal(ids(m.runs), s.runs) {
			t.Errorf("after %s: %q %v, want %s %v", s.key, titleOf(m), ids(m.runs), s.title, s.runs)
		}
	}
}

func TestRunsViewKeepsSelectionAcrossFilterAndSort(t *testing.T) {
	m := typeKeys(newRunsView(".", viewRuns(), false, noStop), "/", "x-3", "enter")
	if m.runs[m.list.sel].Run != "x-3" {
		t.Fatalf("selected %s", m.runs[m.list.sel].Run)
	}
	m = typeKeys(m, "s", "S")
	if m.runs[m.list.sel].Run != "x-3" || m.list.sel != 1 || m.list.find.query != "x-3" {
		t.Errorf("after sorting: selected %s at %d, search %q", m.runs[m.list.sel].Run, m.list.sel, m.list.find.query)
	}
	m = typeKeys(m, "f")
	if m.runs[m.list.sel].Run != "x-4" {
		t.Errorf("a filter that hides the selected run selected %s", m.runs[m.list.sel].Run)
	}
	m = typeKeys(m, "f", "f", "/", "x-2", "enter")
	if m.runs[m.list.sel].Run != "x-2" || m.list.sel != 0 {
		t.Fatalf("failed filter: selected %s at %d", m.runs[m.list.sel].Run, m.list.sel)
	}
	m = typeKeys(m, "f")
	if m.runs[m.list.sel].Run != "x-2" || m.list.sel != 1 {
		t.Errorf("resumable filter: selected %s at %d", m.runs[m.list.sel].Run, m.list.sel)
	}
	m = typeKeys(m, "f", "/", "gamma", "enter", "n")
	if m.runs[m.list.sel].Run != "x-1" || m.list.find.note != "search hit BOTTOM, continuing at TOP" {
		t.Errorf("search within the rows shown: %s %q", m.runs[m.list.sel].Run, m.list.find.note)
	}
}

func TestRunsViewUpdateKeepsFilterSortAndSelection(t *testing.T) {
	p := t.TempDir()
	projectRuns(t, p)
	run := func(name, loop, hour, end string) {
		writeRun(t, p, name, fmt.Sprintf(`{"loop":%q,"started":"2026-11-09T%s:00:00Z"%s,"steps":[]}`, loop, hour, end), false)
	}
	run("x-1", "alpha", "01", `,"exit":0`)
	run("x-2", "beta", "02", `,"exit":0`)
	run("x-3", "gamma", "03", `,"exit":1`)
	runs, err := listRuns(p)
	if err != nil {
		t.Fatal(err)
	}
	m := typeKeys(newRunsView(p, runs, false, noStop), "f", "f", "s", "S", "/", "alpha", "enter")
	if !slices.Equal(ids(m.runs), []string{"x-2", "x-1"}) || m.runs[m.list.sel].Run != "x-1" {
		t.Fatalf("before: %v sel %d", ids(m.runs), m.list.sel)
	}
	run("x-4", "delta", "04", `,"exit":0`)
	run("x-5", "epsilon", "05", "")
	m = typeKeys(m, "u")
	if !slices.Equal(ids(m.runs), []string{"x-4", "x-2", "x-1"}) {
		t.Errorf("after: %v", ids(m.runs))
	}
	if m.runs[m.list.sel].Run != "x-1" || m.list.find.query != "alpha" || len(m.all) != 5 {
		t.Errorf("selected %s, search %q, %d runs", m.runs[m.list.sel].Run, m.list.find.query, len(m.all))
	}
	if got := titleOf(m); got != "Runs (3 of 5) - state: passed - sort: looprail ↓  updated" {
		t.Errorf("title %q", got)
	}
	m = typeKeys(m, "down")
	if strings.Contains(titleOf(m), "updated") {
		t.Errorf("the note outlived the next key: %q", titleOf(m))
	}
	m = typeKeys(m, "n")
	if m.runs[m.list.sel].Run != "x-1" {
		t.Errorf("n after the update picked %s", m.runs[m.list.sel].Run)
	}
}

func TestRunPageKeysAreNotListKeys(t *testing.T) {
	p := t.TempDir()
	projectRuns(t, p)
	writeRun(t, p, "x-1", `{"loop":"x","started":"2026-11-09T09:00:00Z","exit":0,"steps":[]}`, true)
	runs, err := listRuns(p)
	if err != nil {
		t.Fatal(err)
	}
	stopped := false
	m := typeKeys(newRunsView(p, runs, false, func(string) error { stopped = true; return nil }), "enter", "f", "s", "S", "u", "/", "n")
	if !m.open || m.filter != 0 || m.sortBy != 0 || !m.desc || m.list.find.typing || stopped {
		t.Errorf("open %v filter %d sort %d desc %v %+v stopped %v", m.open, m.filter, m.sortBy, m.desc, m.list.find, stopped)
	}
	if runActions[m.act].label != "stop" || !strings.Contains(m.View(), "Only a live run can be stopped.") {
		t.Errorf("s did not pick stop on the run page:\n%s", m.View())
	}
	m = typeKeys(m, "esc")
	if m.open || m.done {
		t.Errorf("esc: open %v done %v", m.open, m.done)
	}
}

var ansi = regexp.MustCompile("\x1b\\[[0-9;]*m")

func TestStripANSI(t *testing.T) {
	s := "\x1b[36m\x1b[1mx-1\x1b[0m  \x1b[34mk\x1b[0m=v"
	if got := stripANSI(s); got != ansi.ReplaceAllString(s, "") {
		t.Errorf("%q", got)
	}
}

func TestRunPageStaysOpenWhenTheFilterHidesTheRun(t *testing.T) {
	p := t.TempDir()
	projectRuns(t, p)
	writeRun(t, p, "x-1", `{"loop":"x","started":"2026-11-09T09:00:00Z","steps":[]}`, false)
	runs, err := listRuns(p)
	if err != nil {
		t.Fatal(err)
	}
	m := typeKeys(newRunsView(p, runs, false, noStop), "f", "enter")
	if !m.open || runFilters[m.filter].name != "unfinished" {
		t.Fatalf("open %v filter %d", m.open, m.filter)
	}
	m.stopping = true
	writeRun(t, p, "x-1", `{"loop":"x","started":"2026-11-09T09:00:00Z","exit":130,"end":"cancelled","steps":[]}`, false)
	next, _ := m.Update(refreshMsg{})
	m = next.(runsView)
	if !m.open || m.stopping || m.note != "The run stopped." || m.detail.info.State != "cancelled" {
		t.Errorf("open %v stopping %v note %q state %q", m.open, m.stopping, m.note, m.detail.info.State)
	}
	if len(m.runs) != 0 || len(m.all) != 1 {
		t.Errorf("a cancelled run is not unfinished: shown %v of %v", ids(m.runs), ids(m.all))
	}
	for i, f := range runFilters {
		if f.name == "failed" {
			m.filter = i
		}
	}
	next, _ = m.Update(refreshMsg{})
	m = next.(runsView)
	if !m.open || m.detail.info.State != "cancelled" {
		t.Errorf("open %v state %q", m.open, m.detail.info.State)
	}
	if len(m.runs) != 1 {
		t.Errorf("a cancelled run is under failed: shown %v of %v", ids(m.runs), ids(m.all))
	}
}
