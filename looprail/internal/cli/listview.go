package cli

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
)

// listEntry is one looprail of the list: what catalog found, and how many
// runs of its file go on now.
type listEntry struct {
	catalog.Listed
	live int
}

// The statuses of a looprail in the list.
const (
	statusReady   = "ready"
	statusBroken  = "not valid"
	statusClash   = "name clash"
	statusRunning = "running"
	// statusLogin and statusMayLogin stand in place of ready for a looprail
	// whose servers with auth have no grant, or may have none (LRP-0046).
	statusLogin    = "needs login"
	statusMayLogin = "may need login"
)

func (e listEntry) status() string {
	switch {
	case e.Errors != nil:
		return statusBroken
	case e.live > 0:
		return statusRunning
	case e.Clash:
		return statusClash
	case e.Login == catalog.LoginNeeded:
		return statusLogin
	case e.Login == catalog.LoginMayNeed:
		return statusMayLogin
	}
	return statusReady
}

// loginMarks are the marks a looprail's name carries by its login.
var loginMarks = map[string]string{catalog.LoginNeeded: "◆", catalog.LoginMayNeed: "◇"}

// shownName is the name as its row shows it, with its login's mark.
func (e listEntry) shownName() string {
	if m := loginMarks[e.Login]; m != "" && e.Errors == nil {
		return e.Name + " " + m
	}
	return e.Name
}

// loadLooprails lists the looprails as list does, marks them with mark,
// and counts the runs of each that go on now, from the project's run
// folders.
func loadLooprails(project, home string, global bool, mark func(*catalog.Listing)) ([]listEntry, []catalog.Clash, error) {
	res, err := catalog.List(project, home, global)
	if err != nil {
		return nil, nil, err
	}
	if mark != nil {
		mark(&res)
	}
	live := map[string]int{}
	runs, _ := listRuns(project)
	for _, r := range runs {
		if !r.live || r.File == "" {
			continue
		}
		live[absPath(r.File)]++
	}
	out := make([]listEntry, len(res.Looprails))
	for i, l := range res.Looprails {
		out[i] = listEntry{Listed: l, live: live[absPath(l.File)]}
	}
	return out, res.Clashes, nil
}

func absPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		return real
	}
	return abs
}

var listScopes = []string{"all", catalog.ScopeProject, catalog.ScopeGlobal}

var listSorts = []struct {
	name string
	less func(a, b listEntry) int
}{
	{"name", func(a, b listEntry) int {
		return cmpOr(strings.Compare(a.Name, b.Name), strings.Compare(a.Scope, b.Scope))
	}},
	{"scope", func(a, b listEntry) int {
		return cmpOr(strings.Compare(b.Scope, a.Scope), strings.Compare(a.Name, b.Name))
	}},
	{"status", func(a, b listEntry) int {
		order := []string{statusRunning, statusLogin, statusMayLogin, statusReady, statusClash, statusBroken}
		return cmpOr(slices.Index(order, a.status())-slices.Index(order, b.status()), strings.Compare(a.Name, b.Name))
	}},
}

func cmpOr(c ...int) int {
	for _, x := range c {
		if x != 0 {
			return x
		}
	}
	return 0
}

type listNext int

const (
	listQuit listNext = iota
	listStart
	listEdit
	listLogin
)

// listView is looprail list at a terminal: the looprails as a table whose
// rows open in place, and the run form of one of them.
type listView struct {
	project string
	home    string
	global  bool
	out     *ui.Out
	load    func() ([]listEntry, []catalog.Clash, error)

	all     []listEntry
	clashes []catalog.Clash
	shown   []int
	sel     int
	width   int
	height  int
	open    map[string]bool
	scope   int
	sortBy  int
	filter  string
	typing  bool
	note    string

	form *runForm

	done    bool
	next    listNext
	file    string
	launch  launch
	signing signing
}

func newListView(project, home string, global bool, out *ui.Out, load func() ([]listEntry, []catalog.Clash, error)) listView {
	v := listView{project: project, home: home, global: global, out: out, load: load, open: map[string]bool{}}
	v.reload()
	return v
}

// reload reads the looprails again, keeping the selection on the same file.
func (v *listView) reload() {
	at := ""
	if e := v.current(); e != nil {
		at = e.File
	}
	all, clashes, err := v.load()
	if err != nil {
		v.note = "looprail: " + err.Error()
	}
	v.all, v.clashes = all, clashes
	v.refilter()
	for i, k := range v.shown {
		if v.all[k].File == at {
			v.sel = i
		}
	}
}

// refilter works out the rows shown, from the scope, the filter and the
// sort.
func (v *listView) refilter() {
	v.shown = v.shown[:0]
	for i, e := range v.all {
		if s := listScopes[v.scope]; s != "all" && e.Scope != s {
			continue
		}
		if !entryMatches(e, v.filter) {
			continue
		}
		v.shown = append(v.shown, i)
	}
	slices.SortStableFunc(v.shown, func(a, b int) int { return listSorts[v.sortBy].less(v.all[a], v.all[b]) })
	v.sel = max(min(v.sel, len(v.shown)-1), 0)
}

// entryMatches says whether every word of the filter is in what the row
// shows or holds: its name, scope, description, file, status, steps and
// inputs.
func entryMatches(e listEntry, filter string) bool {
	hay := []string{e.Name, e.Scope, e.Description, e.File, e.status()}
	for _, s := range e.Steps {
		hay = append(hay, s.Name, s.Kind)
	}
	for _, in := range e.Inputs {
		hay = append(hay, in.Name)
	}
	text := strings.Join(hay, " ")
	for _, w := range strings.Fields(filter) {
		if !strings.Contains(fold(text, w), fold(w, w)) {
			return false
		}
	}
	return true
}

func (v *listView) current() *listEntry {
	if v.sel < 0 || v.sel >= len(v.shown) {
		return nil
	}
	return &v.all[v.shown[v.sel]]
}

func (v listView) Init() tea.Cmd { return nil }

func (v listView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		v.width, v.height = msg.Width, msg.Height
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			v.done, v.next = true, listQuit
			return v, tea.Quit
		}
		if v.form != nil {
			v.formKey(msg)
		} else if v.typing {
			v.filterKey(msg)
		} else {
			v.tableKey(msg)
		}
		if v.done {
			return v, tea.Quit
		}
	}
	return v, nil
}

func (v *listView) tableKey(k tea.KeyMsg) {
	v.note = ""
	n := len(v.shown)
	switch k.String() {
	case "up", "k":
		v.sel = max(v.sel-1, 0)
	case "down", "j":
		v.sel = max(min(v.sel+1, n-1), 0)
	case "home", "g":
		v.sel = 0
	case "end", "G":
		v.sel = max(n-1, 0)
	case "pgup":
		v.sel = max(v.sel-10, 0)
	case "pgdown":
		v.sel = max(min(v.sel+10, n-1), 0)
	case " ":
		if e := v.current(); e != nil {
			v.open[e.File] = !v.open[e.File]
		}
	case "enter":
		v.openForm()
	case "/":
		v.typing = true
	case "f":
		if !v.global {
			v.scope = (v.scope + 1) % len(listScopes)
			v.refilter()
		}
	case "s":
		v.sortBy = (v.sortBy + 1) % len(listSorts)
		v.refilter()
	case "e":
		if e := v.current(); e != nil {
			v.done, v.next, v.file = true, listEdit, e.File
		}
	case "l":
		v.startLogin()
	case "r":
		v.reload()
		v.note = v.summary()
	case "esc":
		if v.filter != "" {
			v.filter = ""
			v.refilter()
			break
		}
		v.done, v.next = true, listQuit
	case "q":
		v.done, v.next = true, listQuit
	}
}

// summary says what reload found.
func (v *listView) summary() string {
	broken := 0
	for _, e := range v.all {
		if e.Errors != nil {
			broken++
		}
	}
	return fmt.Sprintf("Read the looprails again: %d files, %d not valid, %d clashing names.", len(v.all), broken, len(v.clashes))
}

func (v *listView) filterKey(k tea.KeyMsg) {
	switch k.Type {
	case tea.KeyEsc:
		v.typing, v.filter = false, ""
	case tea.KeyEnter:
		v.typing = false
	case tea.KeyBackspace:
		if v.filter == "" {
			v.typing = false
			return
		}
		r := []rune(v.filter)
		v.filter = string(r[:len(r)-1])
	case tea.KeyCtrlU:
		v.filter = ""
	case tea.KeyUp, tea.KeyDown:
		v.tableKey(k)
		return
	case tea.KeySpace:
		v.filter += " "
	case tea.KeyRunes:
		v.filter += string(k.Runes)
	default:
		return
	}
	v.sel = 0
	v.refilter()
}

// openForm opens the run form of the selected looprail inside its row, or
// says why it cannot start.
func (v *listView) openForm() {
	e := v.current()
	if e == nil {
		return
	}
	if e.Errors != nil {
		v.note = filepath.Base(e.File) + " is not valid, so it cannot start: e edits it, r reads it again."
		v.open[e.File] = true
		return
	}
	f, err := newRunForm(*e, v.project, v.home)
	if err != nil {
		v.note = err.Error()
		return
	}
	v.form = f
}

func (v *listView) formKey(k tea.KeyMsg) {
	switch v.form.key(k) {
	case formBack:
		v.form = nil
	case formStart:
		v.done, v.next, v.launch = true, listStart, v.form.launch()
	case formLogin:
		v.done, v.next, v.signing = true, listLogin, signing{entry: v.form.entry, inputs: v.form.inputs()}
		v.form = nil
	}
}

// strong draws s bold in c.
func (v listView) strong(c ui.Color, s string) string { return v.out.Bold(v.out.Paint(c, s)) }

func (v listView) screenWidth() int {
	if v.width <= 0 {
		return 100
	}
	return v.width
}

// listChrome is the lines around the rows: the title, the header, the
// legend, the note and the keys.
const listChrome = 5

func (v listView) View() string {
	if v.done {
		return ""
	}
	if v.form != nil && v.form.ov.open {
		return v.form.ov.view(v.form, v)
	}
	w := v.screenWidth()
	var b strings.Builder
	title := v.out.Bold("Looprails")
	scope := listScopes[v.scope]
	if v.global {
		scope = catalog.ScopeGlobal
	}
	title += v.out.Faint(fmt.Sprintf(" · %d of %d · scope %s · sort %s", len(v.shown), len(v.all), scope, listSorts[v.sortBy].name))
	title += v.loginCounts()
	b.WriteString(title + "\n")
	widths := v.columns()
	b.WriteString(v.out.Bold("  "+v.cells(widths, "NAME", "SCOPE", "INPUTS", "STEPS", "STATUS")) + "\n")
	lines, focus := v.body(widths, w)
	room := len(lines)
	if v.height > 0 {
		room = max(v.height-listChrome, 1)
	}
	top := 0
	if focus < top {
		top = focus
	}
	if focus >= top+room {
		top = focus - room + 1
	}
	for _, l := range lines[top:min(top+room, len(lines))] {
		b.WriteString(l + "\n")
	}
	if len(v.shown) == 0 {
		b.WriteString(v.out.Faint("  no looprail matches") + "\n")
	}
	b.WriteString(v.legend() + "\n")
	b.WriteString(v.status() + "\n")
	b.WriteString(v.out.Faint(v.keys()))
	return b.String()
}

func (v listView) keys() string {
	switch {
	case v.form != nil && v.form.login:
		return "tab ↑/↓ field · enter next · ctrl+s sign in · esc back"
	case v.form != nil:
		return "tab ↑/↓ field · ←/→ choose · space toggle · enter next · ctrl+o overrides · ctrl+s start · esc back"
	case v.typing:
		return "type to filter · ↑/↓ move · enter keep · esc clear"
	}
	return "↑/↓ move · space open · enter run · l login · / filter · f scope · s sort · e edit · r reload · q quit"
}

func (v listView) status() string {
	switch {
	case v.typing:
		return v.strong(ui.Yellow, "/") + v.filter + v.out.Faint("█")
	case v.form != nil && v.form.note != "":
		return v.strong(ui.Bad, v.form.note)
	case v.note != "":
		return v.note
	case v.filter != "":
		return v.out.Faint("filter: ") + v.strong(ui.Yellow, v.filter) + v.out.Faint(fmt.Sprintf("  %d of %d · esc clears", len(v.shown), len(v.all)))
	}
	return ""
}

type listColumns struct{ name, scope, inputs, steps int }

func (v listView) columns() listColumns {
	c := listColumns{name: 4, scope: 7, inputs: 11, steps: 5}
	for _, i := range v.shown {
		e := v.all[i]
		c.name = max(c.name, utf8.RuneCountInString(e.shownName()))
		c.steps = max(c.steps, 2*len(e.Steps)-1)
	}
	c.name = min(c.name, 28)
	c.steps = min(c.steps, 31)
	return c
}

// cells pads each cell to its column before any color, so escape codes
// never throw the columns off.
func (v listView) cells(c listColumns, name, scope, inputs, steps, status string) string {
	return padCut(name, c.name) + "  " + padCut(scope, c.scope) + "  " + padCut(inputs, c.inputs) + "  " + padCut(steps, c.steps) + "  " + status
}

func padCut(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:max(n-1, 0)]) + "…"
	}
	return s + strings.Repeat(" ", n-len(r))
}

// body is the lines of the rows, each open row's details or run form below
// it, and the line the keys are on.
func (v listView) body(c listColumns, width int) ([]string, int) {
	var lines []string
	focus := 0
	for i, k := range v.shown {
		e := v.all[k]
		on := i == v.sel
		if on {
			focus = len(lines)
		}
		lines = append(lines, v.row(e, c, on))
		switch {
		case on && v.form != nil:
			body, at := v.form.lines(v, width-4)
			focus = len(lines) + at
			for _, l := range body {
				lines = append(lines, "    "+l)
			}
		case v.open[e.File]:
			for _, l := range v.detail(e, width-4) {
				lines = append(lines, "    "+l)
			}
		}
	}
	return lines, focus
}

func (v listView) row(e listEntry, c listColumns, on bool) string {
	inputs := "none"
	if n := len(e.Inputs); n > 0 {
		req := 0
		for _, in := range e.Inputs {
			if in.Default == nil {
				req++
			}
		}
		inputs = fmt.Sprintf("%d · %d req", n, req)
	}
	if e.Errors != nil {
		inputs = "—"
	}
	status := e.status()
	if e.live > 1 {
		status = fmt.Sprintf("%s %d", status, e.live)
	}
	plain := v.cells(c, e.shownName(), e.Scope, inputs, strings.Repeat(" ", c.steps), "")
	cut := len(plain) - c.steps - 2
	line := plain[:cut] + v.pipeline(e, c.steps) + "  " + v.out.Paint(statusColor(e.status()), status)
	mark := "  "
	if on {
		mark = v.strong(ui.Cyan, "▌ ")
		if !v.out.Color {
			mark = "> "
		}
		line = v.out.Bold(plain[:cut]) + line[cut:]
	}
	if m := loginMarks[e.Login]; m != "" && e.Errors == nil {
		line = strings.Replace(line, " "+m, " "+v.strong(ui.Yellow, m), 1)
	}
	return mark + line
}

func statusColor(status string) ui.Color {
	switch status {
	case statusReady:
		return ui.Good
	case statusBroken:
		return ui.Bad
	case statusClash, statusLogin, statusMayLogin:
		return ui.Warn
	}
	return ui.Cyan
}

// kindGlyph is the letter a step kind shows as in the pipeline, and its
// colour, none for the terminal's own.
type kindGlyph struct {
	letter string
	color  ui.Color
}

var kindGlyphs = map[string]kindGlyph{
	spec.KindShell:         {"S", ui.Blue},
	spec.KindShellGate:     {"G", ui.Blue},
	spec.KindAgent:         {"A", 0},
	spec.KindAgentGate:     {"G", 0},
	spec.KindDecisionModel: {"D", ui.Cyan},
	spec.KindHuman:         {"H", ui.Yellow},
	spec.KindAPI:           {"P", ui.Green},
	spec.KindMCP:           {"M", ui.Green},
	spec.KindLooprail:      {"L", 0},
	spec.KindWait:          {"W", ui.Yellow},
	spec.KindScript:        {"X", ui.Blue},
}

// kind draws s in the colour of g, bold when strong.
func (v listView) kind(g kindGlyph, s string, strong bool) string {
	if g.color != 0 {
		s = v.out.Paint(g.color, s)
	}
	if strong {
		s = v.out.Bold(s)
	}
	return s
}

// pipeline is the steps as one colored letter each, joined by lines, cut to
// width.
func (v listView) pipeline(e listEntry, width int) string {
	var b strings.Builder
	used := 0
	for i, s := range e.Steps {
		if used+2 > width && i < len(e.Steps)-1 || used+1 > width {
			b.WriteString(v.out.Faint("…"))
			used++
			break
		}
		if i > 0 {
			b.WriteString(v.out.Faint("─"))
			used++
		}
		if g, ok := kindGlyphs[s.Kind]; ok {
			b.WriteString(v.kind(g, g.letter, true))
		} else {
			b.WriteString(v.out.Faint("?"))
		}
		used++
	}
	if e.Errors != nil {
		b.WriteString("—")
		used++
	}
	return b.String() + strings.Repeat(" ", max(width-used, 0))
}

func (v listView) legend() string {
	parts := []string{}
	for _, k := range []struct{ kind, label string }{
		{spec.KindShell, "shell"}, {spec.KindAgent, "agent"}, {spec.KindAgentGate, "gate"}, {spec.KindDecisionModel, "decision model"},
		{spec.KindHuman, "human"}, {spec.KindAPI, "api"}, {spec.KindMCP, "mcp"}, {spec.KindLooprail, "looprail"}, {spec.KindWait, "wait"}, {spec.KindScript, "script"},
	} {
		g := kindGlyphs[k.kind]
		parts = append(parts, v.kind(g, g.letter, true)+v.out.Faint(" "+k.label))
	}
	return "  " + strings.Join(parts, v.out.Faint(" · "))
}

// detail is what an open row shows: the description, the file, a clash,
// the inputs with their schemas and the steps; or, for a file that does not
// load, its errors.
func (v listView) detail(e listEntry, width int) []string {
	var out []string
	if e.Errors != nil {
		out = append(out, v.strong(ui.Bad, "✗ not valid ")+v.out.Faint(e.File))
		for _, l := range listErrorLines(e.Errors) {
			for _, w := range wordWrap(l, width-2) {
				out = append(out, "  "+v.out.Paint(ui.Bad, w))
			}
		}
		return append(out, v.out.Faint("It cannot start until the file is fixed: e edits it, r reads it again."))
	}
	out = append(out, v.loginLines(e, width)...)
	out = append(out, wordWrap(e.Description, width)...)
	out = append(out, v.out.Faint(e.File+" · "+e.Scope))
	out = append(out, v.clashLines(e, width)...)
	out = append(out, v.out.Bold("Inputs")+v.out.Faint(fmt.Sprintf(" · %d", len(e.Inputs))))
	decls := e.Decls()
	if len(decls) == 0 {
		out = append(out, v.out.Faint("  none: it starts right away"))
	}
	nw := 0
	for _, in := range decls {
		nw = max(nw, utf8.RuneCountInString(in.Name))
	}
	for _, in := range decls {
		out = append(out, "  "+v.out.Paint(ui.Cyan, padCut(in.Name, nw))+"  "+catalog.DescribeInput(in))
		if in.Description != "" {
			for _, l := range wordWrap(in.Description, width-nw-4) {
				out = append(out, strings.Repeat(" ", nw+4)+v.out.Faint(l))
			}
		}
	}
	out = append(out, v.out.Bold("Steps")+v.out.Faint(fmt.Sprintf(" · %d", len(e.Steps))))
	sw := 0
	for _, s := range e.Steps {
		sw = max(sw, utf8.RuneCountInString(s.Name))
	}
	for i, s := range e.Steps {
		g := kindGlyphs[s.Kind]
		line := v.out.Faint(fmt.Sprintf("  %2d ", i+1)) + padCut(s.Name, sw) + "  " + v.kind(g, padCut(s.Kind, 14), false)
		if s.Description != "" {
			line += v.out.Faint(s.Description)
		}
		out = append(out, line)
	}
	return out
}

func (v listView) clashLines(e listEntry, width int) []string {
	if !e.Clash {
		return nil
	}
	var out []string
	for _, c := range v.clashes {
		if c.Name != e.Name {
			continue
		}
		for _, f := range c.Files {
			if f != e.File {
				out = append(out, v.strong(ui.Yellow, "! clash ")+v.out.Paint(ui.Yellow, e.Name+" is also the name of "+f))
			}
		}
	}
	for _, l := range wordWrap("looprail run "+e.Name+" cannot tell them apart, so a run started here names this file.", width) {
		out = append(out, v.out.Faint(l))
	}
	return out
}

func listErrorLines(errs []catalog.LoadError) []string {
	var lines []string
	for _, e := range errs {
		text := e.Message
		if e.Field != "" {
			text = e.Field + ": " + text
		}
		lines = append(lines, strings.Split(text, "\n")...)
	}
	return lines
}

// wordWrap breaks text into lines of at most width runes, at spaces where
// it can.
func wordWrap(text string, width int) []string {
	width = max(width, 10)
	var out []string
	for _, para := range strings.Split(text, "\n") {
		line := ""
		for _, w := range strings.Fields(para) {
			for utf8.RuneCountInString(w) > width {
				if line != "" {
					out = append(out, line)
					line = ""
				}
				r := []rune(w)
				out = append(out, string(r[:width]))
				w = string(r[width:])
			}
			switch {
			case line == "":
				line = w
			case utf8.RuneCountInString(line)+1+utf8.RuneCountInString(w) > width:
				out = append(out, line)
				line = w
			default:
				line += " " + w
			}
		}
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}
