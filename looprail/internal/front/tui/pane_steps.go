package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// The steps pane is the page's line and outline: the steps as a tree, each
// with the mark of its state. j and k move, and Enter opens the step.
var stepKeys = struct {
	Down, Up, Open key.Binding
}{
	Down: key.NewBinding(key.WithKeys("j", "down"), key.WithHelp("j/k", "move")),
	Up:   key.NewBinding(key.WithKeys("k", "up")),
	Open: key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
}

func init() {
	panes.Register(PaneDef{Name: "steps", Place: PlaceMain, Keys: []key.Binding{stepKeys.Down, stepKeys.Up, stepKeys.Open},
		New: func() Pane { return &stepsPane{} }})
}

// stepMarks are the marks of each state a step's path shows.
var stepMarks = map[string]string{
	"": "  ", runmodel.Pending: "  ", runmodel.Running: "..", runmodel.Passed: "ok",
	runmodel.Failed: "!!", runmodel.Skipped: "--", runmodel.Asking: "??",
}

// stepWords are the words of each state, as the page says them.
var stepWords = map[string]string{
	"": "waiting", runmodel.Pending: "waiting", runmodel.Running: "running", runmodel.Passed: "passed",
	runmodel.Failed: "failed", runmodel.Skipped: "skipped", runmodel.Asking: "needs input",
}

var (
	cursorStyle = lipgloss.NewStyle().Reverse(true)
	markStyles  = map[string]lipgloss.Style{
		runmodel.Running: pillStyles[runmodel.Running], runmodel.Passed: pillStyles[runmodel.Passed],
		runmodel.Failed: pillStyles[runmodel.Failed], runmodel.Asking: pillStyles[runmodel.Asking],
		runmodel.Skipped: faint,
	}
)

type stepsPane struct {
	// at is the path of the selected step, and top the first row drawn.
	at  string
	top int
}

// stepRow is one row of the tree: a step's path and how deep it sits.
type stepRow struct {
	path  string
	depth int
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

func (p *stepsPane) Update(msg tea.Msg, st *State) tea.Cmd {
	rows := stepRows(st.Run)
	i := slices.IndexFunc(rows, func(r stepRow) bool { return r.path == p.at })
	if i < 0 && len(rows) > 0 {
		i, p.at = 0, rows[0].path
	}
	k, ok := msg.(tea.KeyMsg)
	if !ok || len(rows) == 0 {
		return nil
	}
	switch {
	case key.Matches(k, stepKeys.Down):
		p.at = rows[min(i+1, len(rows)-1)].path
	case key.Matches(k, stepKeys.Up):
		p.at = rows[max(i-1, 0)].path
	case key.Matches(k, stepKeys.Open):
		st.Open(p.at)
	}
	return nil
}

func (p *stepsPane) View(st *State, width, height int) string {
	rows := stepRows(st.Run)
	if len(rows) == 0 {
		return faint.Render("No step has started yet.")
	}
	i := max(slices.IndexFunc(rows, func(r stepRow) bool { return r.path == p.at }), 0)
	// The selected row stays in sight.
	p.top = min(max(p.top, i-height+1), i)
	end := min(len(rows), p.top+height)
	lines := make([]string, 0, end-p.top)
	for n, r := range rows[p.top:end] {
		line := stepLine(st, r)
		if p.top+n == i && st.Focus == "steps" {
			line = cursorStyle.Render(lipgloss.NewStyle().MaxWidth(width).Render(line))
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// stepLine is one row: the mark and word of the step's state, its name
// indented under its parent, and its notes.
func stepLine(st *State, r stepRow) string {
	run := st.Run
	status := run.Status(r.path)
	name := r.path[strings.LastIndex(r.path, "/")+1:]
	mark := stepMarks[status]
	if style, ok := markStyles[status]; ok {
		mark = style.Render(mark)
	}
	line := fmt.Sprintf("%s %-11s %s%s", mark, stepWords[status], strings.Repeat("  ", r.depth), name)
	if notes := stepNotes(run.Executions(r.path), st); notes != "" {
		line += "  " + faint.Render(notes)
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
	if s.Loops > 1 {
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
