package tui

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/live"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
)

// The steps pane is the page's line, rows, outline and margin notes: the
// steps as a tree, each with the mark of its state, a for_each step's
// items under it, folded as the page folds them, a note for a step's
// on_fail and its send-backs, and the newest record of each running step
// on screen. It is the left column of the Steps view: the action table
// moves its selection, opens the step or a fold, and filters the rows by
// text, and Esc clears the filter.
func init() {
	panes.Register(PaneDef{Name: "steps", Place: PlaceSteps,
		New: func() Pane { return &stepsPane{follows: map[string]*follower{}, toggles: map[string]bool{}} }})
}

// SelectedMsg says which row the steps pane selected, for the panes that
// show a step: the step's path, the step as the events name it, and its
// item when the row is an item's. Seq rises with each selection: the
// messages can arrive out of order, as each comes from a command of its
// own, so a pane keeps the one with the highest Seq.
type SelectedMsg struct {
	Seq  int
	Step string
	Name string
	Item *int
}

// stepMarks are the marks of each state a step's path shows.
var stepMarks = map[string]string{
	"": "  ", runmodel.Pending: "  ", runmodel.Running: "..", runmodel.Passed: ui.Pass.Plain,
	runmodel.Failed: "!!", runmodel.Skipped: "--", runmodel.Asking: "??", runmodel.Waiting: "~~",
}

// stepWords are the words of each state, as the page says them.
var stepWords = map[string]string{
	"": "waiting", runmodel.Pending: "waiting", runmodel.Running: "running", runmodel.Passed: "passed",
	runmodel.Failed: "failed", runmodel.Skipped: "skipped", runmodel.Asking: "needs input", runmodel.Waiting: "waits",
}

var (
	cursorStyle = lipgloss.NewStyle().Reverse(true)
	markStyles  = map[string]lipgloss.Style{
		runmodel.Running: pillStyles[runmodel.Running], runmodel.Passed: pillStyles[runmodel.Passed],
		runmodel.Failed: pillStyles[runmodel.Failed], runmodel.Asking: pillStyles[runmodel.Asking],
		runmodel.Skipped: faint, runmodel.Waiting: pillStyles[runmodel.Waiting],
	}
)

type stepsPane struct {
	// at is the key of the selected row and atPath its step's path, which
	// the selection falls back to when the row goes; sent is the key the
	// other panes were last told of, and seq the Seq it went with.
	at, atPath, sent string
	seq              int
	// top is the first row drawn and height the rows the last view had.
	top, height int
	// filter is the text the rows are filtered by, typing set while it is
	// being typed.
	filter string
	typing bool
	// toggles are the folds a person opened or closed, by their keys.
	toggles map[string]bool
	// follows are the logs of the running rows on screen, by their path.
	follows map[string]*follower
}

type rowKind int

const (
	stepKind rowKind = iota
	itemKind
	foldKind
)

// stepRow is one row of the tree: a step, an item of one, or a fold of
// items, and how deep it sits.
type stepRow struct {
	kind  rowKind
	path  string
	depth int
	// name is the step, as the events name it, an item or fold row is of,
	// and of what goes before its label when the path has several.
	name string
	of   string
	item itemRow
	// fold is a fold row's toggle key, words what it folds, n how many
	// and open whether its items show.
	fold  string
	words string
	n     int
	open  bool
}

func (r stepRow) key() string {
	switch r.kind {
	case itemKind:
		return "i|" + r.name + "|" + strconv.Itoa(r.item.Index)
	case foldKind:
		return r.fold
	}
	return "s|" + r.path
}

// itemRow is what the row of a for_each step's item shows, from the
// model: its label, its state, its time and its last words.
type itemRow struct {
	Index   int
	Label   string
	Status  string
	NotRun  bool
	Stopped bool
	From    *time.Time
	To      *time.Time
	Last    string
	Log     string
	Tries   int
	// Wait is the item's open wait on its condition, nil when it waits on
	// nothing.
	Wait *runmodel.Wait
}

// group is the group an item folds by: notrun, stopped, or its state.
func (it itemRow) group() string {
	switch {
	case it.NotRun:
		return "notrun"
	case it.Stopped:
		return "stopped"
	}
	return it.Status
}

// stepRows are the steps as a tree: the design's, in its order, then any
// the events named that it does not, each under the looprail step that
// runs it.
func stepRows(run *runmodel.Run) []stepRow {
	var paths []string
	if run.Design != nil {
		for _, d := range run.Design.Steps {
			paths = append(paths, d.Step)
		}
	}
	for _, s := range run.Steps {
		if !slices.Contains(paths, s.Path) {
			paths = append(paths, s.Path)
		}
	}
	var out []stepRow
	var place func(parent string, depth int)
	placed := map[string]bool{}
	place = func(parent string, depth int) {
		for _, p := range paths {
			if placed[p] || parentOf(p, paths) != parent {
				continue
			}
			placed[p] = true
			out = append(out, stepRow{path: p, depth: depth})
			place(p, depth+1)
		}
	}
	place("", 0)
	return out
}

// parentOf is the nearest path of paths that p sits under, as review for
// review/check, or "" for a step of the run itself.
func parentOf(p string, paths []string) string {
	for i := strings.LastIndex(p, "/"); i > 0; i = strings.LastIndex(p[:i], "/") {
		if slices.Contains(paths, p[:i]) {
			return p[:i]
		}
	}
	return ""
}

// rows are the rows the pane shows: each step, the rows of its items
// under it, folded as the page folds them, or only the rows the filter
// keeps.
func (p *stepsPane) rows(run *runmodel.Run) []stepRow {
	var out []stepRow
	for _, r := range stepRows(run) {
		out = append(out, r)
		out = append(out, p.itemsOf(run, r)...)
	}
	if p.filter == "" {
		return out
	}
	return filterRows(out, p.filter)
}

// The folding rules of the page's looprailItems: a list longer than
// foldOver folds what passed or waits, and puts what asks, failed, was
// stopped or runs first, in that order. A looprail step's list folds only
// what passed.
const foldOver = 8

var (
	firstOrder = map[string]int{runmodel.Asking: 0, runmodel.Failed: 1, "stopped": 2, runmodel.Running: 3, runmodel.Waiting: 4}
	foldGroups = [][2]string{{"notrun", "did not run"}, {runmodel.Pending, "waiting"}, {runmodel.Passed, "passed"}, {runmodel.Skipped, "skipped"}}
)

// itemFold is a group of items folded away, and the words it is said in.
type itemFold struct {
	group, words string
	items        []itemRow
}

// layout is the items shown first, in order, and the groups folded away.
func layout(items []itemRow, rail bool) (first []itemRow, folds []itemFold) {
	if len(items) <= foldOver {
		return items, nil
	}
	groups := foldGroups
	if rail {
		groups = [][2]string{{runmodel.Passed, "passed"}}
	}
	for _, g := range groups {
		f := itemFold{group: g[0], words: g[1]}
		for _, it := range items {
			if it.group() == g[0] {
				f.items = append(f.items, it)
			}
		}
		if len(f.items) > 0 {
			folds = append(folds, f)
		}
	}
	for _, it := range items {
		_, shown := firstOrder[it.group()]
		if rail && it.group() != runmodel.Passed || !rail && shown {
			first = append(first, it)
		}
	}
	if !rail {
		slices.SortStableFunc(first, func(a, b itemRow) int { return firstOrder[a.group()] - firstOrder[b.group()] })
	}
	return first, folds
}

// quiet says a step's rows fold whole: it settled, with no item failed or
// asking and no loop back inside.
func quiet(run *runmodel.Run, s *runmodel.Step, items []itemRow) bool {
	if !runmodel.Settled(s.Status) {
		return false
	}
	for _, it := range items {
		if it.group() == runmodel.Failed || it.group() == runmodel.Asking {
			return false
		}
	}
	for _, o := range run.Steps {
		if strings.HasPrefix(o.Name, s.Name+"[") && onFail(run, o.Path) != "" && len(sendBacks(o)) > 0 {
			return false
		}
	}
	return true
}

func (p *stepsPane) on(key string, dflt bool) bool {
	if v, ok := p.toggles[key]; ok {
		return v
	}
	return dflt
}

var itemIndex = regexp.MustCompile(`\[\d+\]`)

// itemsOf are the rows of the items of the step row r: of each of its
// executions that reported its list, as the page folds them.
func (p *stepsPane) itemsOf(run *runmodel.Run, r stepRow) []stepRow {
	execs := run.Executions(r.path)
	var out []stepRow
	for _, s := range execs {
		// A step sent back to wait runs its list again, so it shows none.
		if s.Status == runmodel.Pending {
			continue
		}
		rail := s.Kind == "looprail"
		items := itemRows(run, s, rail)
		if len(items) == 0 {
			continue
		}
		of := ""
		if len(execs) > 1 {
			of = strings.Join(itemIndex.FindAllString(s.Name, -1), "") + " "
		}
		row := func(it itemRow) stepRow {
			return stepRow{kind: itemKind, path: r.path, depth: r.depth + 1, name: s.Name, of: of, item: it}
		}
		fold := func(k, words string, n int, open bool) stepRow {
			return stepRow{kind: foldKind, path: r.path, depth: r.depth + 1, name: s.Name, fold: k, words: words, n: n, open: open}
		}
		if p.filter != "" {
			for _, it := range items {
				out = append(out, row(it))
			}
			continue
		}
		if rk := "r|" + s.Name; !p.on(rk, !quiet(run, s, items)) {
			out = append(out, fold(rk, "items", len(items), false))
			continue
		}
		first, folds := layout(items, rail)
		if rail {
			shown, foldRows := first, []stepRow(nil)
			for _, f := range folds {
				k := "g|" + s.Name + "|" + f.group
				open := p.on(k, false)
				if open {
					shown = items
				}
				foldRows = append(foldRows, fold(k, f.words, len(f.items), open))
			}
			for _, it := range shown {
				out = append(out, row(it))
			}
			out = append(out, foldRows...)
			continue
		}
		for _, it := range first {
			out = append(out, row(it))
		}
		for _, f := range folds {
			k := "g|" + s.Name + "|" + f.group
			open := p.on(k, false)
			out = append(out, fold(k, f.words, len(f.items), open))
			if open {
				for _, it := range f.items {
					out = append(out, row(it))
				}
			}
		}
	}
	return out
}

// itemRows are the items of the step s, by index: those its events named,
// and for a looprail step those whose steps ran.
func itemRows(run *runmodel.Run, s *runmodel.Step, rail bool) []itemRow {
	seen := map[int]bool{}
	for _, it := range s.Items {
		seen[it.Index] = true
	}
	if rail {
		for _, o := range run.Steps {
			rest, ok := strings.CutPrefix(o.Name, s.Name+"[")
			if !ok {
				continue
			}
			if n, _, ok := strings.Cut(rest, "]/"); ok {
				if i, err := strconv.Atoi(n); err == nil {
					seen[i] = true
				}
			}
		}
	}
	idx := make([]int, 0, len(seen))
	for i := range seen {
		idx = append(idx, i)
	}
	slices.Sort(idx)
	out := make([]itemRow, 0, len(idx))
	for _, i := range idx {
		out = append(out, itemOf(run, s, i, rail))
	}
	return out
}

var runPrefix = regexp.MustCompile(`^run\[\d+\] \(.*?\):? `)

// itemOf is what the row of the item i of the step s shows. An item not
// settled runs while its step runs and it, or a step of its own run,
// started; an open question on it asks.
func itemOf(run *runmodel.Run, s *runmodel.Step, i int, rail bool) itemRow {
	it := s.Item(i)
	row := itemRow{Index: i, Label: run.ItemLabel(s, i), Status: runmodel.Pending}
	ran := false
	if it != nil {
		row.Status, row.From, row.Log = it.Status, it.Started, it.Log
		row.Tries = len(it.Attempts) + it.Dropped
		ran = it.Status == runmodel.Running
	}
	var kids []*runmodel.Step
	if rail {
		for _, o := range run.Steps {
			if strings.HasPrefix(o.Name, s.Name+"["+strconv.Itoa(i)+"]/") {
				kids = append(kids, o)
			}
		}
	}
	for _, k := range kids {
		if k.Started != nil {
			ran = true
			if row.From == nil || k.Started.Before(*row.From) {
				row.From = k.Started
			}
		}
	}
	if !runmodel.Settled(row.Status) {
		row.Status = runmodel.Pending
		if ran && s.Status == runmodel.Running {
			row.Status = runmodel.Running
		}
	}
	if runmodel.Settled(row.Status) {
		if it != nil {
			row.To = it.Finished
		}
		for _, k := range kids {
			if row.To == nil || k.Finished != nil && k.Finished.After(*row.To) {
				row.To = k.Finished
			}
		}
	}
	if run.Asks(s.Name, &i) {
		row.Status = runmodel.Asking
	} else if w := run.WaitOf(s.Name, &i); w != nil && row.Status == runmodel.Running {
		row.Status, row.Wait = runmodel.Waiting, w
	}
	row.Stopped = it != nil && it.Stopped() && row.Status == runmodel.Failed
	row.NotRun = row.Status == runmodel.Pending && runmodel.Settled(s.Status)
	switch {
	case row.Stopped:
		row.Last = "stopped when another item failed"
	case it != nil && it.Error != "":
		first, _, _ := strings.Cut(it.Error, "\n")
		row.Last = runPrefix.ReplaceAllString(first, "")
	}
	return row
}

// filterRows keeps the step rows whose path, and the item rows whose
// label, holds text, and the steps above each.
func filterRows(rows []stepRow, text string) []stepRow {
	text = strings.ToLower(text)
	keep := make([]bool, len(rows))
	for i := len(rows) - 1; i >= 0; i-- {
		r := rows[i]
		switch r.kind {
		case stepKind:
			keep[i] = strings.Contains(strings.ToLower(r.path), text)
		case itemKind:
			keep[i] = strings.Contains(strings.ToLower(r.item.Label), text)
		}
		for j := i + 1; j < len(rows) && rows[j].depth > r.depth && !keep[i]; j++ {
			keep[i] = keep[j]
		}
	}
	var out []stepRow
	for i, r := range rows {
		if keep[i] {
			out = append(out, r)
		}
	}
	return out
}

// onFail is the step the design's on_fail of the step at path goes to,
// "" when it has none.
func onFail(run *runmodel.Run, path string) string {
	if run.Design == nil {
		return ""
	}
	for _, d := range run.Design.Steps {
		if d.Step == path {
			return d.OnFail
		}
	}
	return ""
}

// sendBacks are the kept runs of s that sent its run back, by the rule of
// its Backs: each that failed, or was rejected, and that no person's
// retry followed.
func sendBacks(s *runmodel.Step) []runmodel.Attempt {
	var out []runmodel.Attempt
	for i, a := range s.Attempts {
		next := s.Retry
		if i+1 < len(s.Attempts) {
			next = s.Attempts[i+1].Retry
		}
		if (a.Status == runmodel.Failed || a.Outcome == "rejected") && next <= a.Retry {
			out = append(out, a)
		}
	}
	return out
}

// failNote is the note beside the step at path: where its on_fail goes,
// and each run that sent the run back there.
func failNote(run *runmodel.Run, path string) string {
	to := onFail(run, path)
	if to == "" {
		return ""
	}
	to = to[strings.LastIndex(to, "/")+1:]
	note := "on fail → " + to
	var said []string
	more := false
	for _, s := range run.Executions(path) {
		for _, a := range sendBacks(s) {
			why := a.Outcome
			if why != "rejected" {
				why = a.Status
			}
			said = append(said, fmt.Sprintf("run %d %s", a.Loop, why))
		}
		more = more || s.Dropped > 0
	}
	if len(said) > 0 {
		plus := ""
		if more {
			plus = "+"
		}
		note += fmt.Sprintf("  sent back ×%d%s: %s", len(said), plus, strings.Join(said, ", "))
	}
	return note
}

func (p *stepsPane) Update(msg tea.Msg, st *State) tea.Cmd {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case lastLineMsg:
		if f := p.follows[msg.log]; f != nil && f.id == msg.id {
			if msg.ended {
				f.done = true
			} else {
				f.line = msg.line
				cmds = append(cmds, f.wait(msg.log))
			}
		}
	case clockMsg:
		// A log that could not be read yet, as one no record was written
		// to, is tried again.
		for log, f := range p.follows {
			if f.failed {
				delete(p.follows, log)
			}
		}
	}
	rows := p.rows(st.Run)
	p.reselect(rows)
	st.Select(p.atPath)
	if p.at != p.sent {
		p.sent = p.at
		if sel, ok := selected(rows, p.at); ok {
			p.seq++
			sel.Seq = p.seq
			cmds = append(cmds, func() tea.Msg { return sel })
		}
	}
	cmds = append(cmds, p.follow(st, rows)...)
	return tea.Batch(cmds...)
}

// reselect keeps the selection on a row that is shown: the one selected,
// else its step's, else the first.
func (p *stepsPane) reselect(rows []stepRow) {
	has := func(k string) bool { return slices.ContainsFunc(rows, func(r stepRow) bool { return r.key() == k }) }
	switch {
	case len(rows) == 0:
		return
	case has(p.at):
	case has("s|" + p.atPath):
		p.at = "s|" + p.atPath
	default:
		p.at = rows[0].key()
	}
	i := slices.IndexFunc(rows, func(r stepRow) bool { return r.key() == p.at })
	p.atPath = rows[i].path
}

func selected(rows []stepRow, k string) (SelectedMsg, bool) {
	i := slices.IndexFunc(rows, func(r stepRow) bool { return r.key() == k })
	if i < 0 {
		return SelectedMsg{}, false
	}
	r := rows[i]
	sel := SelectedMsg{Step: r.path, Name: r.name}
	if r.kind == itemKind {
		n := r.item.Index
		sel.Item = &n
	}
	return sel, true
}

// typed takes a key while the filter is typed: Enter keeps it, Esc clears
// it.
func (p *stepsPane) typed(k tea.KeyMsg, _ *State) tea.Cmd {
	switch k.Type {
	case tea.KeyEsc:
		p.typing, p.filter = false, ""
	case tea.KeyEnter:
		p.typing = false
	case tea.KeyBackspace:
		if r := []rune(p.filter); len(r) > 0 {
			p.filter = string(r[:len(r)-1])
		}
	case tea.KeySpace:
		p.filter += " "
	case tea.KeyRunes:
		p.filter += string(k.Runes)
	}
	return nil
}

func (p *stepsPane) isTyping() bool { return p.typing }

func (p *stepsPane) search(*State) tea.Cmd {
	p.typing = true
	return nil
}

// at is the index of the selected row of rows.
func (p *stepsPane) index(rows []stepRow) int {
	return max(slices.IndexFunc(rows, func(r stepRow) bool { return r.key() == p.at }), 0)
}

func (p *stepsPane) move(st *State, by int) {
	rows := p.rows(st.Run)
	if len(rows) == 0 {
		return
	}
	i := min(max(p.index(rows)+by, 0), len(rows)-1)
	p.at, p.atPath = rows[i].key(), rows[i].path
}

func (p *stepsPane) page(st *State, by int) tea.Cmd {
	p.move(st, by*max(p.height-2, 1))
	return nil
}

func (p *stepsPane) opens(st *State) bool { return len(p.rows(st.Run)) > 0 }

// open opens the fold selected, or the step of the row selected.
func (p *stepsPane) open(st *State) tea.Cmd {
	rows := p.rows(st.Run)
	if len(rows) == 0 {
		return nil
	}
	r := rows[p.index(rows)]
	if r.kind == foldKind {
		p.toggles[r.fold] = !r.open
	} else {
		st.Open(r.path)
	}
	p.at, p.atPath = r.key(), r.path
	return nil
}

func (p *stepsPane) backs(*State) bool { return p.filter != "" }

func (p *stepsPane) back(*State) { p.filter = "" }

func (p *stepsPane) View(st *State, width, height int) string {
	var head []string
	if p.filter != "" || p.typing {
		cursor := ""
		if p.typing {
			cursor = "▏"
		}
		head = append(head, "/"+p.filter+cursor+faint.Render("  esc clears"))
		height = max(height-1, 1)
	}
	p.height = height
	rows := p.rows(st.Run)
	if len(rows) == 0 {
		if p.filter != "" {
			return strings.Join(append(head, faint.Render("No step or item matches.")), "\n")
		}
		return faint.Render("No step has started yet.")
	}
	i := max(slices.IndexFunc(rows, func(r stepRow) bool { return r.key() == p.at }), 0)
	// The selected row stays in sight.
	p.top = min(max(p.top, i-height+1), i)
	end := min(len(rows), p.top+height)
	lines := head
	for n, r := range rows[p.top:end] {
		line := p.rowLine(st, r, width)
		switch {
		case p.top+n != i:
		case st.Focus == "steps":
			line = cursorStyle.Render(lipgloss.NewStyle().MaxWidth(width).Render(line))
		default:
			line = titleStyle.Render(lipgloss.NewStyle().MaxWidth(width).Render(line))
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// rowLine is one row, with the last line of what it runs in the room left
// of width.
func (p *stepsPane) rowLine(st *State, r stepRow, width int) string {
	var line, last string
	switch r.kind {
	case stepKind:
		line = stepLine(st, r)
	case itemKind:
		line, last = itemLine(st, r), r.item.Last
	case foldKind:
		sign := "+"
		if r.open {
			sign = "-"
		}
		return fmt.Sprintf("%s %-11s %s%s", "  ", "", strings.Repeat("  ", r.depth), faint.Render(fmt.Sprintf("%s %d %s", sign, r.n, r.words)))
	}
	if f := p.follows[runningLog(st.Run, r)]; f != nil && f.line != "" {
		last = f.line
	}
	if room := width - lipgloss.Width(line) - 4; last != "" && room > 8 {
		line += "  " + faint.Render("› "+cut(last, room))
	}
	return line
}

// cut is s in at most n columns.
func cut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func mark(status string) string {
	m := stepMarks[status]
	if style, ok := markStyles[status]; ok {
		m = style.Render(m)
	}
	return m
}

// stepLine is one step's row: the mark and word of the step's state, its
// name indented under its parent, and its notes.
func stepLine(st *State, r stepRow) string {
	run := st.Run
	status := run.Status(r.path)
	name := r.path[strings.LastIndex(r.path, "/")+1:]
	word := stepWords[status]
	notes := stepNotes(run.Executions(r.path), st)
	if w := pathWait(run, r.path); status == runmodel.Waiting && w != nil {
		word = waitWord(w)
		say := "waiting for: " + w.Description
		if w.Item == nil {
			say = waitRow(w, st.Now)
		}
		notes = strings.TrimSpace(say + "  " + notes)
	}
	line := fmt.Sprintf("%s %-11s %s%s", mark(status), word, strings.Repeat("  ", r.depth), name)
	if fail := failNote(run, r.path); fail != "" {
		notes = strings.TrimSpace(notes + "  " + fail)
	}
	if notes != "" {
		line += "  " + faint.Render(notes)
	}
	return line
}

// itemLine is one item's row: the mark and word of its state, its label
// indented under its step, and its time and tries.
func itemLine(st *State, r stepRow) string {
	it := r.item
	word, m := stepWords[it.Status], mark(it.Status)
	switch {
	case it.NotRun:
		word, m = "not run", stepMarks[runmodel.Pending]
	case it.Stopped:
		word, m = "stopped", faint.Render(stepMarks[runmodel.Skipped])
	case it.Wait != nil:
		word = waitWord(it.Wait)
	}
	line := fmt.Sprintf("%s %-11s %s%s%s", m, word, strings.Repeat("  ", r.depth), r.of, it.Label)
	var notes []string
	if it.Wait != nil {
		notes = append(notes, waitRow(it.Wait, st.Now))
	}
	if it.Tries > 0 {
		notes = append(notes, fmt.Sprintf("try %d", it.Tries+1))
	}
	if it.From != nil {
		to := st.Now
		if it.To != nil {
			to = *it.To
		}
		if !to.IsZero() {
			notes = append(notes, elapsed(*it.From, to))
		}
	}
	if len(notes) > 0 {
		line += "  " + faint.Render(strings.Join(notes, "  "))
	}
	return line
}

// stepNotes are a step's run, items, verdict and time, from its
// executions.
func stepNotes(execs []*runmodel.Step, st *State) string {
	if len(execs) == 0 {
		return ""
	}
	var parts []string
	if len(execs) > 1 {
		parts = append(parts, fmt.Sprintf("%d runs", len(execs)))
	}
	s := execs[len(execs)-1]
	// A retry a person asked for says so, as the page's Line does, over
	// the run the step is on.
	// A looprail step that runs again shows its latest loop's steps only,
	// and says which loop that is.
	switch {
	case s.Retry > 0:
		parts = append(parts, fmt.Sprintf("retry %d", s.Retry))
	case len(s.Rounds) > 1:
		parts = append(parts, runmodel.LoopName(s.Rounds[len(s.Rounds)-1].N))
	case s.Loops > 1:
		parts = append(parts, fmt.Sprintf("run %d", s.Loops))
	}
	if len(s.Items) > 0 {
		done := 0
		for _, it := range s.Items {
			if it.Status == runmodel.Passed || it.Status == runmodel.Skipped {
				done++
			}
		}
		parts = append(parts, fmt.Sprintf("%d/%d items", done, len(s.Items)))
	}
	if s.Accepted != nil && s.Status == runmodel.Passed {
		parts = append(parts, map[bool]string{true: "accepted", false: "rejected"}[*s.Accepted])
	}
	if s.Started != nil {
		to := st.Now
		if s.Finished != nil {
			to = *s.Finished
		}
		if !to.IsZero() {
			parts = append(parts, elapsed(*s.Started, to))
		}
	}
	return strings.Join(parts, "  ")
}

// runningLog is the log folder of what the row r runs: a running item's,
// or the latest running execution of a step's; "" when it runs nothing.
func runningLog(run *runmodel.Run, r stepRow) string {
	switch r.kind {
	case itemKind:
		if r.item.Status == runmodel.Running {
			return r.item.Log
		}
	case stepKind:
		for _, s := range slices.Backward(run.Executions(r.path)) {
			if s.Status == runmodel.Running && s.Log != "" {
				return s.Log
			}
		}
	}
	return ""
}

// follower follows the newest record of one log folder.
type follower struct {
	id   int64
	line string
	more <-chan string
	stop context.CancelFunc
	// done says the log ended, failed that it could not be read.
	done, failed bool
}

// lastLineMsg carries the line of the newest record of the log a follower
// reads, or says it ended.
type lastLineMsg struct {
	id    int64
	log   string
	line  string
	ended bool
}

// follow follows the logs of the running rows on screen, and stops
// following those of the rows that left it or stopped running.
func (p *stepsPane) follow(st *State, rows []stepRow) []tea.Cmd {
	want := map[string]bool{}
	if st.Reader != nil && p.height > 0 {
		from := min(p.top, len(rows))
		for _, r := range rows[from:min(len(rows), from+p.height)] {
			if log := runningLog(st.Run, r); log != "" {
				want[log] = true
			}
		}
	}
	for log, f := range p.follows {
		if !want[log] {
			if f.stop != nil {
				f.stop()
			}
			delete(p.follows, log)
		}
	}
	var cmds []tea.Cmd
	for log := range want {
		if _, ok := p.follows[log]; !ok {
			f := followLast(st.Reader, log)
			p.follows[log] = f
			cmds = append(cmds, f.wait(log))
		}
	}
	return cmds
}

// followLast follows the newest record of the step run's log folder log,
// as the content reader reads it.
func followLast(reader *content.Reader, log string) *follower {
	ctx, stop := context.WithCancel(context.Background())
	last, more, err := reader.FollowStep(ctx, log, 1)
	if err != nil {
		stop()
		return &follower{id: tailIDs.Add(1), done: true, failed: true}
	}
	f := &follower{id: tailIDs.Add(1), stop: stop}
	if len(last) > 0 {
		f.line = recordLine(last[0])
	}
	lines := make(chan string)
	go func() {
		defer close(lines)
		for rec := range more {
			select {
			case lines <- recordLine(rec):
			case <-ctx.Done():
				return
			}
		}
	}()
	f.more = lines
	return f
}

// wait reads the newest of the lines ready.
func (f *follower) wait(log string) tea.Cmd {
	if f.done || f.more == nil {
		return nil
	}
	id, more := f.id, f.more
	return func() tea.Msg {
		l, ok := <-more
		if !ok {
			return lastLineMsg{id: id, log: log, ended: true}
		}
		for {
			select {
			case next, ok := <-more:
				if !ok {
					return lastLineMsg{id: id, log: log, line: l}
				}
				l = next
			default:
				return lastLineMsg{id: id, log: log, line: l}
			}
		}
	}
}

// recordLine is how a record reads on one line: a thought or a message by
// its growing last line, anything else by its first, with a failed tool
// call's error after it, as live.OneLine gives it.
func recordLine(r content.Record) string {
	lines := strings.Split(strings.TrimSpace(r.Text), "\n")
	switch r.Kind {
	case "thought":
		return "“" + strings.TrimSpace(lines[len(lines)-1])
	case "message":
		return strings.TrimSpace(lines[len(lines)-1])
	}
	return strings.TrimSpace(live.OneLine(r))
}

// pathWait is the first open wait of a step at path, nil when none waits.
func pathWait(run *runmodel.Run, path string) *runmodel.Wait {
	for _, w := range run.Waits {
		if w.Path == path {
			return w
		}
	}
	return nil
}

// waitWord is the words of the state of a step, or an item, waiting on
// its condition w, which name the condition: waits on file, command,
// signal or api. They run past the column the other states' words fill.
func waitWord(w *runmodel.Wait) string {
	if w == nil || w.Until == "" {
		return stepWords[runmodel.Waiting]
	}
	return stepWords[runmodel.Waiting] + " on " + w.Until
}

// waitRow is what the row of a step, or an item, waiting on its condition
// w notes at now: what it waits for, how long it has waited, the time left
// of its timeout or of its retry_delay, and its attempt of how many. The
// facts of its condition are the detail's. A zero now, before the clock's
// first tick, leaves the times out.
func waitRow(w *runmodel.Wait, now time.Time) string {
	parts := []string{"waiting for: " + w.Description}
	if !now.IsZero() {
		if w.Since != nil {
			parts = append(parts, "waited "+runmodel.WaitTime(w.Waited(now)))
		}
		if w.RetryAt != nil {
			parts = append(parts, "next attempt in "+runmodel.WaitTime(max(w.RetryAt.Sub(now), 0)))
		} else if left, ok := w.Left(now); ok {
			parts = append(parts, runmodel.WaitTime(left)+" left")
		}
	}
	if w.Attempts > 1 {
		parts = append(parts, fmt.Sprintf("attempt %d of %d", w.Attempt, w.Attempts))
	}
	return strings.Join(parts, "  ")
}

// waitText is what a wait step waiting on its condition w shows: waiting
// for: its description (LRP-0041), and since when.
func waitText(w *runmodel.Wait) string {
	if w == nil {
		return ""
	}
	t := "waiting for: " + w.Description
	if w.Since != nil {
		t += " (since " + w.Since.Local().Format("15:04") + ")"
	}
	return t
}
