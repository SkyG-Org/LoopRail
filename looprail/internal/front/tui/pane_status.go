package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
)

// The status pane is the page's header and run bar: the title, run folder,
// checkpoint and version, then the run's state, step counts, tokens,
// changes, limits, clock, the answers it waits for, and once it is over
// its verdict and how to continue it; under the bar, the headline and
// estimate of the operator's latest status update.
func init() {
	panes.Register(PaneDef{Name: "status", Place: PlaceHeader, New: func() Pane { return statusPane{} }})
}

type statusPane struct{}

func (statusPane) Update(tea.Msg, *State) tea.Cmd { return nil }

var (
	titleStyle = lipgloss.NewStyle().Bold(true)
	faint      = lipgloss.NewStyle().Faint(true)
	pillStyles = map[string]lipgloss.Style{
		runmodel.Running: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6")),
		runmodel.Passed:  lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("2")),
		runmodel.Failed:  lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("1")),
		runmodel.Asking:  lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("3")),
		runmodel.Pending: lipgloss.NewStyle().Bold(true),
	}
)

func (statusPane) View(st *State, width, _ int) string {
	lines := []string{header(st, width)}
	if where := where(st.Run); where != "" {
		lines = append(lines, faint.Render(where))
	}
	state, pill, text := runBar(st)
	bar := pillStyles[state].Render("["+pill+"]") + " " + text
	if c := runClock(st.Run, st.Now); c != "" {
		bar = spread(bar, faint.Render(c), width)
	}
	lines = append(lines, bar)
	if op := st.Run.Operator; op != nil && op.Status != nil {
		line := opMark + " " + term.StatusText(*op.Status, stateNow(st))
		lines = append(lines, lipgloss.NewStyle().MaxWidth(width).Render(line))
	}
	return strings.Join(lines, "\n")
}

// stateNow is the screen's clock, or the wall clock before its first tick.
func stateNow(st *State) time.Time {
	if st.Now.IsZero() {
		return time.Now()
	}
	return st.Now
}

// header is the run's title, then the looprail's name, with the version at
// the right edge.
func header(st *State, width int) string {
	var parts []string
	if st.Run.Title != "" {
		parts = append(parts, titleStyle.Render(st.Run.Title))
	}
	if d := st.Run.Design; d != nil {
		name := d.Looprail
		if st.Run.Title == "" {
			name = titleStyle.Render(name)
		}
		parts = append(parts, name)
	}
	left := strings.Join(parts, " · ")
	if left == "" {
		left = titleStyle.Render("looprail")
	}
	if st.Version == "" {
		return left
	}
	return spread(left, faint.Render("looprail "+st.Version), width)
}

// where is the run folder and its checkpoint, once the run knows them.
func where(run *runmodel.Run) string {
	var parts []string
	if run.Dir != "" {
		parts = append(parts, "run folder "+run.Dir)
	}
	if run.Checkpoint != "" {
		parts = append(parts, "checkpoint "+run.Checkpoint)
	}
	return strings.Join(parts, " · ")
}

// spread puts right at the right edge of width, after left, when both fit.
func spread(left, right string, width int) string {
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 2 {
		return left
	}
	return left + strings.Repeat(" ", gap) + right
}

// runBar is the run bar as the page draws it: the state its pill is
// painted in, the pill's word, which names how a run that ended ended,
// and the text beside it.
func runBar(st *State) (state, pill, text string) {
	run := st.Run
	switch {
	case run.Exit != nil:
		state = runmodel.Failed
		if *run.Exit == 0 {
			state = runmodel.Passed
		}
		text = fmt.Sprintf("The run is over: exit %d, %s.", *run.Exit, verdict(run))
		if run.Changes != nil {
			text += " Changes: " + changesText(run.Changes) + "."
		}
		if run.Resume != "" {
			text += " To continue it, run " + run.Resume
		}
		return state, verdict(run), text
	case st.Over:
		return runmodel.Pending, "not followed", "looprail stopped following the run: no process runs it."
	}
	state, pill = runmodel.Pending, run.State
	if run.State == events.RunRunning {
		state = runmodel.Running
	}
	if run.Pause != "" {
		state, pill = runmodel.Asking, run.Pause
	}
	if pill == "" {
		pill = events.RunStarting
	}
	parts := barParts(run)
	switch run.Pause {
	case "pausing":
		parts = slices.Insert(parts, 0, "pausing: the running steps finish, and no new step starts")
	case "paused":
		parts = slices.Insert(parts, 0, "paused: no step runs until the run is resumed")
	}
	if len(parts) == 0 {
		return state, pill, "The run is starting."
	}
	return state, pill, strings.Join(parts, " · ")
}

// verdict is how the run ended, as its done event says.
func verdict(run *runmodel.Run) string {
	if run.End != "" {
		return run.End
	}
	if *run.Exit == 0 {
		return runmodel.Passed
	}
	return runmodel.Failed
}

// barParts are the step counts, tokens, changes, limits and answers the
// run waits for.
func barParts(run *runmodel.Run) []string {
	var parts []string
	n := map[string]int{}
	var tokens events.Tokens
	for _, s := range run.Steps {
		n[s.Status]++
		if s.Tokens != nil {
			tokens.In += s.Tokens.In
			tokens.Out += s.Tokens.Out
			tokens.Context += s.Tokens.Context
		}
	}
	for _, status := range []string{runmodel.Running, runmodel.Passed, runmodel.Failed, runmodel.Skipped} {
		if n[status] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n[status], status))
		}
	}
	if t := tokensText(tokens); t != "" {
		parts = append(parts, t)
	}
	if run.Changes != nil {
		parts = append(parts, changesText(run.Changes))
	}
	keys := make([]string, 0, len(run.Limits))
	for k := range run.Limits {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		l := run.Limits[k]
		if l.Max == 0 {
			continue
		}
		part := fmt.Sprintf("%s %d/%d", k, l.InUse, l.Max)
		if l.Waiting != nil && *l.Waiting > 0 {
			part += fmt.Sprintf(", %d waiting", *l.Waiting)
		}
		parts = append(parts, part)
	}
	switch len(run.Requests) {
	case 0:
	case 1:
		parts = append(parts, "the run waits for an answer")
	default:
		parts = append(parts, fmt.Sprintf("the run waits for %d answers", len(run.Requests)))
	}
	return parts
}

// count is n as the page shows it: 950, 12.3k, 1.20M.
func count(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 1e6:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%.2fM", float64(n)/1e6)
}

func tokensText(t events.Tokens) string {
	var parts []string
	if t.In > 0 || t.Out > 0 {
		parts = append(parts, count(t.In)+" in / "+count(t.Out)+" out")
	}
	if t.Context > 0 {
		parts = append(parts, count(t.Context)+" context")
	}
	return strings.Join(parts, ", ")
}

func changesText(c *events.Changes) string {
	edited := ""
	if c.FilesEdited > 0 {
		edited = plural(c.FilesEdited, "file edited", "files edited") + ", "
	}
	return fmt.Sprintf("+%d -%d, %s%s", c.Added, c.Removed, edited, plural(c.FilesRead, "file read", "files read"))
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// runClock is how long the run has gone: from its first step's start to
// now, or to its last step's end once it is over.
func runClock(run *runmodel.Run, now time.Time) string {
	var from, to time.Time
	for _, s := range run.Steps {
		if s.Started != nil && (from.IsZero() || s.Started.Before(from)) {
			from = *s.Started
		}
		if s.Finished != nil && s.Finished.After(to) {
			to = *s.Finished
		}
	}
	if from.IsZero() {
		return ""
	}
	if run.Exit == nil {
		if now.IsZero() {
			now = time.Now()
		}
		to = now
	}
	return elapsed(from, to)
}

// elapsed is the time between from and to as the page shows it: 42s, 3m
// 5s, 2h 10m.
func elapsed(from, to time.Time) string {
	s := max(int(to.Sub(from).Round(time.Second)/time.Second), 0)
	switch {
	case s < 60:
		return fmt.Sprintf("%ds", s)
	case s < 3600:
		return fmt.Sprintf("%dm %ds", s/60, s%60)
	}
	return fmt.Sprintf("%dh %dm", s/3600, s/60%60)
}
