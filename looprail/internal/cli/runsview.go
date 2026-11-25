package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// browseRuns shows the runs on screen, and then resumes or follows the run
// picked there, if any.
func browseRuns(ctx context.Context, project string, runs []runInfo, in, out *os.File, stderr io.Writer) int {
	m := newRunsView(project, runs, os.Getenv("NO_COLOR") == "", rundir.Stop)
	final, err := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out), tea.WithAltScreen()).Run()
	if err != nil {
		fmt.Fprintf(stderr, "looprail: %v\n", err)
		return 2
	}
	return followRun(ctx, final.(runsView), project, in, out, stderr)
}

// followRun does what the runs view left to do once its screen is gone.
func followRun(ctx context.Context, v runsView, project string, stdin io.Reader, stdout, stderr io.Writer) int {
	d := v.chosen
	switch v.next {
	case runsResume:
		return resumeCmd(ctx, []string{"--dir", project, d.info.Run}, stdin, stdout, stderr)
	case runsWatch:
		if d.live {
			return statusCmd(ctx, []string{"--watch", d.info.Dir}, stdin, stdout, stderr)
		}
		return statusCmd(ctx, []string{d.info.Dir}, stdin, stdout, stderr)
	}
	return 0
}

type runsNext int

const (
	runsQuit runsNext = iota
	runsResume
	runsWatch
)

type runAction struct{ key, label string }

var runActions = []runAction{{"r", "resume"}, {"d", "delete"}, {"w", "watch"}, {"s", "stop"}, {"c", "cancel"}}

type runDetail struct {
	info runInfo
	st   rundir.State
	live bool
}

func readDetail(info runInfo) (runDetail, error) {
	st, err := rundir.Read(info.Dir)
	if err != nil {
		return runDetail{}, err
	}
	return runDetail{info: info, st: st, live: st.Finished == nil && rundir.Owned(info.Dir)}, nil
}

// why says why the action cannot be taken on the run, or "" when it can.
func (d runDetail) why(action string) string {
	switch action {
	case "resume":
		if d.live {
			return "The run is live: stop it before resuming it."
		}
		if !d.info.Resumable {
			return "The run saved no checkpoint to resume from."
		}
	case "delete":
		if d.live {
			return "A live run cannot be deleted: stop it first."
		}
	case "stop":
		if !d.live {
			return "Only a live run can be stopped."
		}
	}
	return ""
}

type refreshMsg struct{}

const stopRefresh = 500 * time.Millisecond

func refreshSoon() tea.Cmd {
	return tea.Tick(stopRefresh, func(time.Time) tea.Msg { return refreshMsg{} })
}

// runsView lists the runs and opens one, with the actions it can take.
type runsView struct {
	project  string
	color    bool
	all      []runInfo
	runs     []runInfo
	filter   int
	sortBy   int
	desc     bool
	list     picker
	open     bool
	detail   runDetail
	act      int
	confirm  bool
	stopping bool
	note     string
	stop     func(dir string) error
	done     bool
	next     runsNext
	chosen   runDetail
}

var runFilters = []struct {
	name string
	keep func(runInfo) bool
}{
	{"all", func(runInfo) bool { return true }},
	{"unfinished", func(r runInfo) bool { return r.State != "passed" && !strings.HasPrefix(r.State, "failed") }},
	{"passed", func(r runInfo) bool { return r.State == "passed" }},
	{"failed", func(r runInfo) bool { return strings.HasPrefix(r.State, "failed") }},
	{"resumable", func(r runInfo) bool { return r.Resumable }},
}

// runSorts are the keys the list sorts by, each with the way it starts:
// newest first for started, and A to Z for the others.
var runSorts = []struct {
	name string
	desc bool
	less func(a, b runInfo) bool
}{
	{"started", true, func(a, b runInfo) bool { return a.Started.Before(b.Started) }},
	{"looprail", false, func(a, b runInfo) bool { return a.Looprail < b.Looprail }},
	{"state", false, func(a, b runInfo) bool { return a.State < b.State }},
	{"run", false, func(a, b runInfo) bool { return a.Run < b.Run }},
}

const runsHelp = "↑/↓ move · / search · n/N next · f filter · s/S sort · u update · enter open · q quit"

func newRunsView(project string, runs []runInfo, color bool, stop func(dir string) error) runsView {
	m := runsView{project: project, color: color, stop: stop, desc: runSorts[0].desc}
	m.setRuns(runs)
	return m
}

func (m *runsView) setRuns(runs []runInfo) {
	m.all = runs
	m.show()
}

// show lays out the runs the filter keeps, in the sort's order, keeping the
// search, and the selected run where it is still shown.
func (m *runsView) show() {
	var shown []runInfo
	for _, r := range m.all {
		if runFilters[m.filter].keep(r) {
			shown = append(shown, r)
		}
	}
	less := runSorts[m.sortBy].less
	sort.SliceStable(shown, func(i, j int) bool {
		if m.desc {
			return less(shown[j], shown[i])
		}
		return less(shown[i], shown[j])
	})
	sel, old := 0, m.list
	if len(m.runs) > 0 {
		name := m.runs[old.sel].Run
		sel = min(old.sel, max(len(shown)-1, 0))
		for i, r := range shown {
			if r.Run == name {
				sel = i
			}
		}
	}
	m.runs = shown
	m.list = newPicker(shown, m.project, m.color)
	m.list.title, m.list.help = m.title(), runsHelp
	m.list.sel, m.list.height, m.list.find = sel, old.height, old.find
	m.list.find.typing, m.list.find.note = false, ""
	m.list.scroll()
}

// title is the list's title: how many runs it shows, its filter and its sort.
func (m runsView) title() string {
	t := fmt.Sprintf("Runs (%d)", len(m.all))
	if len(m.runs) != len(m.all) {
		t = fmt.Sprintf("Runs (%d of %d)", len(m.runs), len(m.all))
	}
	if m.filter != 0 {
		t += " · state: " + runFilters[m.filter].name
	}
	arrow := "↑"
	if m.desc {
		arrow = "↓"
	}
	return t + " · sort: " + runSorts[m.sortBy].name + " " + arrow
}

func (m *runsView) reload() {
	runs, err := listRuns(m.project)
	if err != nil {
		m.note = err.Error()
		return
	}
	m.setRuns(runs)
}

func (m runsView) Init() tea.Cmd { return nil }

func (m runsView) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		l, _ := m.list.Update(msg)
		m.list = l.(picker)
	case refreshMsg:
		return m.refreshed()
	case tea.KeyMsg:
		switch {
		case msg.String() == "ctrl+c":
			return m.quit()
		case m.confirm:
			return m.confirmKey(msg)
		case m.open:
			return m.detailKey(msg)
		}
		return m.listKey(msg)
	}
	return m, nil
}

func (m runsView) quit() (tea.Model, tea.Cmd) {
	m.done, m.next = true, runsQuit
	return m, tea.Quit
}

func (m runsView) listKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.note = ""
	if !m.list.find.typing {
		switch msg.String() {
		case "q", "esc":
			return m.quit()
		case "enter":
			if len(m.runs) == 0 {
				return m, nil
			}
			return m.openRun(m.runs[m.list.sel]), nil
		case "f":
			m.filter = (m.filter + 1) % len(runFilters)
			m.show()
			return m, nil
		case "s":
			m.sortBy = (m.sortBy + 1) % len(runSorts)
			m.desc = runSorts[m.sortBy].desc
			m.show()
			return m, nil
		case "S":
			m.desc = !m.desc
			m.show()
			return m, nil
		case "u":
			m.reload()
			if m.note == "" {
				m.note = "updated"
			}
			return m, nil
		}
		if len(m.runs) == 0 {
			return m, nil
		}
	}
	l, _ := m.list.Update(msg)
	m.list = l.(picker)
	return m, nil
}

func (m runsView) openRun(info runInfo) runsView {
	d, err := readDetail(info)
	if err != nil {
		m.note = err.Error()
		return m
	}
	m.open, m.detail, m.note, m.act = true, d, "", 0
	for i, a := range runActions {
		if d.why(a.label) == "" {
			m.act = i
			break
		}
	}
	return m
}

func (m runsView) back() runsView {
	m.open, m.confirm, m.stopping, m.note = false, false, false, ""
	m.reload()
	return m
}

func (m runsView) detailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	n := len(runActions)
	switch key := msg.String(); key {
	case "esc":
		return m.back(), nil
	case "q":
		return m.quit()
	case "left", "h", "up", "k", "shift+tab":
		m.act = (m.act + n - 1) % n
	case "right", "l", "down", "j", "tab":
		m.act = (m.act + 1) % n
	case "enter":
		return m.do(m.act)
	default:
		for i, a := range runActions {
			if key == a.key {
				m.act = i
				return m.do(i)
			}
		}
	}
	return m, nil
}

func (m runsView) do(i int) (tea.Model, tea.Cmd) {
	action := runActions[i].label
	if m.detail.why(action) != "" {
		return m, nil
	}
	m.note = ""
	switch action {
	case "resume":
		return m.leave(runsResume)
	case "watch":
		return m.leave(runsWatch)
	case "delete":
		m.confirm = true
	case "stop":
		if err := m.stop(m.detail.info.Dir); err != nil {
			m.note = err.Error()
			return m, nil
		}
		m.stopping, m.note = true, "Asked the run to stop. It keeps its checkpoint."
		return m, refreshSoon()
	case "cancel":
		return m.back(), nil
	}
	return m, nil
}

func (m runsView) leave(next runsNext) (tea.Model, tea.Cmd) {
	m.done, m.next, m.chosen = true, next, m.detail
	return m, tea.Quit
}

func (m runsView) confirmKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.confirm = false
	if k := msg.String(); k != "y" && k != "Y" {
		m.note = "Not deleted."
		return m, nil
	}
	if d, err := readDetail(m.detail.info); err == nil && d.live {
		m.detail = d
		return m, nil
	}
	name := m.detail.info.Run
	if err := os.RemoveAll(m.detail.info.Dir); err != nil {
		m.note = err.Error()
		return m, nil
	}
	m = m.back()
	m.note = "Deleted " + name + "."
	return m, nil
}

// refreshed rereads the open run, and keeps rereading it while it stops.
func (m runsView) refreshed() (tea.Model, tea.Cmd) {
	if !m.open {
		return m, nil
	}
	m.reload()
	for _, r := range m.all {
		if r.Run != m.detail.info.Run {
			continue
		}
		d, err := readDetail(r)
		if err != nil {
			m.note = err.Error()
			return m, nil
		}
		m.detail = d
		if m.stopping && d.live {
			return m, refreshSoon()
		}
		if m.stopping {
			m.stopping, m.note = false, "The run stopped."
		}
		return m, nil
	}
	return m.back(), nil
}

func (m runsView) paint(code, s string) string {
	if !m.color || code == "" {
		return s
	}
	return code + s + reset
}

func (m runsView) View() string {
	switch {
	case m.done:
		return ""
	case m.open:
		return m.detailView()
	case len(m.all) == 0:
		return m.paint(bold, "Runs") + noteText(m.note) + "\nNo runs under " + rundir.RunsDir(m.project) + "\n" + m.paint(dim, "u update · q quit")
	case len(m.runs) == 0:
		return m.paint(bold, m.title()) + noteText(m.note) + "\nNo run is " + runFilters[m.filter].name + ".\n" + m.paint(dim, "f filter · u update · q quit")
	}
	l := m.list
	l.title += noteText(m.note)
	return l.View()
}

func noteText(note string) string {
	if note == "" {
		return ""
	}
	return "  " + note
}

func (m runsView) detailView() string {
	d := m.detail
	var b strings.Builder
	row := func(k, v string) { fmt.Fprintf(&b, "  %-12s%s\n", k, v) }
	b.WriteString(m.paint(bold, "Run "+d.info.Run) + "\n\n")
	row("looprail", d.info.Looprail)
	row("file", dash(d.info.File))
	row("project", dash(d.info.Project))
	row("state", m.paint(stateColor(d.info.State), d.info.State))
	if d.live {
		row("live", m.paint(green, "yes, a looprail process is running it"))
	} else {
		row("live", "no")
	}
	row("started", d.info.Started.Local().Format("2006-01-02 15:04:05"))
	if d.info.Resumable {
		row("resumable", "yes, checkpoint saved "+d.info.Checkpoint)
	} else {
		row("resumable", "no")
	}
	for i, l := range inputLines(d.info.Inputs) {
		if i == 0 {
			row("inputs", l)
			continue
		}
		row("", l)
	}
	b.WriteString("\n" + m.paint(bold, "Steps") + "\n")
	width := 0
	for _, s := range d.st.Steps {
		width = max(width, len([]rune(s.Name)))
	}
	for _, s := range d.st.Steps {
		fmt.Fprintf(&b, "  %s%s  %s\n", s.Name, strings.Repeat(" ", width-len([]rune(s.Name))), m.paint(stepColor(s.Status), s.Status))
	}
	if len(d.st.Steps) == 0 {
		b.WriteString("  " + m.paint(dim, "none yet") + "\n")
	}
	b.WriteString("\n")
	if m.confirm {
		b.WriteString(m.paint(bold+red, "Delete "+d.info.Run+" and its folder? y/n") + "\n")
		return b.String()
	}
	b.WriteString(m.actionsLine() + "\n")
	why := d.why(runActions[m.act].label)
	switch {
	case m.note != "":
		b.WriteString(m.note + "\n")
	case why != "":
		b.WriteString(m.paint(yellow, why) + "\n")
	default:
		b.WriteString("\n")
	}
	b.WriteString(m.paint(dim, "←/→ move · enter or letter pick · esc back · q quit"))
	return b.String()
}

func (m runsView) actionsLine() string {
	var parts []string
	for i, a := range runActions {
		label := "(" + a.key + ")" + strings.TrimPrefix(a.label, a.key)
		disabled := m.detail.why(a.label) != ""
		switch {
		case i == m.act && disabled:
			label = m.paint(dim, "["+label+"]")
		case i == m.act:
			label = m.paint(cyan+bold, "["+label+"]")
		case disabled:
			label = m.paint(dim, " "+label+" ")
		default:
			label = " " + label + " "
		}
		parts = append(parts, label)
	}
	return " " + strings.Join(parts, " ")
}

func stepColor(status string) string {
	switch status {
	case engine.Passed:
		return green
	case engine.Failed:
		return red
	case engine.Running:
		return cyan
	}
	return dim
}
