package tui

import (
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// The messages the program takes from the run it follows.
type (
	// changedMsg is the model after an event changed it, a copy the
	// program owns, and what changed.
	changedMsg struct {
		run    *runmodel.Run
		change runmodel.Change
	}
	// attachedMsg gives the program the reader of what the events point
	// to, and the function that appends a reply.
	attachedMsg struct {
		reader *content.Reader
		reply  func([]byte) error
	}
	// overMsg says attach ended: every event is read and no runner runs
	// the run, or reading failed with err.
	overMsg struct{ err error }
	// clockMsg moves the clock once a second.
	clockMsg time.Time
	// OpenMsg says a pane opened a step, by its path, for the panes that
	// show one.
	OpenMsg struct{ Step string }
)

// appKeys are the keys the program takes before the focused pane.
var appKeys = struct {
	Leave, Next, Prev key.Binding
}{
	Leave: key.NewBinding(key.WithKeys("q", "ctrl+c"), key.WithHelp("q", "leave, the run goes on")),
	Next:  key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next pane")),
	Prev:  key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "previous pane")),
}

// slot is one registered pane and the pane made from it.
type slot struct {
	def  PaneDef
	pane Pane
}

// app is the program: the panes of a registry over one model of the run.
type app struct {
	slots         []slot
	st            State
	width, height int
	help          help.Model
	err           error
	left          bool
	// untilOver ends the program once the run is over, as looprail run
	// does, where status stays until a person leaves.
	untilOver bool
}

func newApp(reg *Registry, version string) *app {
	a := &app{st: State{Run: runmodel.New(), Version: version}, help: help.New()}
	for _, d := range reg.Defs() {
		a.slots = append(a.slots, slot{def: d, pane: d.New()})
	}
	a.refocus()
	return a
}

func (a *app) Init() tea.Cmd { return clock() }

func clock() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return clockMsg(t) })
}

func (a *app) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		return a, a.key(msg)
	case tea.WindowSizeMsg:
		a.width, a.height = msg.Width, msg.Height
		a.help.Width = msg.Width
	case changedMsg:
		a.st.Run, a.st.Change = msg.run, msg.change
	case attachedMsg:
		a.st.Reader, a.st.Reply = msg.reader, msg.reply
	case overMsg:
		a.st.Over, a.err = true, msg.err
		if a.untilOver {
			return a, tea.Quit
		}
	case clockMsg:
		a.st.Now = time.Time(msg)
		return a, tea.Batch(a.all(msg), clock())
	}
	cmd := a.all(msg)
	a.refocus()
	return a, cmd
}

// all hands msg to every pane.
func (a *app) all(msg tea.Msg) tea.Cmd {
	var cmds []tea.Cmd
	for _, s := range a.slots {
		cmds = append(cmds, s.pane.Update(msg, &a.st))
	}
	return tea.Batch(cmds...)
}

func (a *app) key(msg tea.KeyMsg) tea.Cmd {
	if g := a.grabbed(); g != nil {
		return g.pane.Update(msg, &a.st)
	}
	switch {
	case key.Matches(msg, appKeys.Leave):
		a.left = true
		return tea.Quit
	case key.Matches(msg, appKeys.Next):
		a.cycle(1)
		return nil
	case key.Matches(msg, appKeys.Prev):
		a.cycle(-1)
		return nil
	}
	for _, s := range a.open(PlaceHeader, PlaceMain, PlaceSide, PlaceFooter) {
		if slices.ContainsFunc(s.def.Always, func(b key.Binding) bool { return key.Matches(msg, b) }) {
			return s.pane.Update(msg, &a.st)
		}
	}
	s := a.focused()
	if s == nil {
		return nil
	}
	was := a.st.Opened
	cmd := s.pane.Update(msg, &a.st)
	if a.st.Opened != was {
		cmd = tea.Batch(cmd, a.all(OpenMsg{Step: a.st.Opened}))
		a.refocus()
	}
	return cmd
}

// focusable are the open panes that take keys, in the layout's order.
func (a *app) focusable() []slot {
	var out []slot
	for _, s := range a.slots {
		if s.def.focusable() && s.def.open(&a.st) {
			out = append(out, s)
		}
	}
	return out
}

func (a *app) focused() *slot {
	for i, s := range a.slots {
		if s.def.Name == a.st.Focus {
			return &a.slots[i]
		}
	}
	return nil
}

// refocus moves the focus to the first pane that takes it when the
// focused one closed.
func (a *app) refocus() {
	f := a.focusable()
	if slices.ContainsFunc(f, func(s slot) bool { return s.def.Name == a.st.Focus }) {
		return
	}
	a.st.Focus = ""
	if len(f) > 0 {
		a.st.Focus = f[0].def.Name
	}
}

func (a *app) cycle(by int) {
	f := a.focusable()
	if len(f) == 0 {
		return
	}
	i := slices.IndexFunc(f, func(s slot) bool { return s.def.Name == a.st.Focus })
	a.st.Focus = f[(i+by+len(f))%len(f)].def.Name
}

// grabbed is the open pane that takes every key, nil when none does.
func (a *app) grabbed() *slot {
	if a.st.Grabbed == "" {
		return nil
	}
	for i, s := range a.slots {
		if s.def.Name == a.st.Grabbed && s.def.open(&a.st) {
			return &a.slots[i]
		}
	}
	a.st.Release()
	return nil
}

// open are the open panes at the places, in the layout's order.
func (a *app) open(places ...Place) []slot {
	var out []slot
	for _, s := range a.slots {
		if slices.Contains(places, s.def.Place) && s.def.open(&a.st) {
			out = append(out, s)
		}
	}
	return out
}

// draw is a pane's view cut to its box.
func (a *app) draw(s slot, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	return lipgloss.NewStyle().Width(width).MaxWidth(width).MaxHeight(height).Render(s.pane.View(&a.st, width, height))
}

// stack draws the panes one under the other in width, each as high as it
// draws but no higher than what is left of height.
func (a *app) stack(slots []slot, width, height int) []string {
	var out []string
	for _, s := range slots {
		left := height - len(out)
		if left <= 0 {
			break
		}
		out = append(out, strings.Split(a.draw(s, width, left), "\n")...)
	}
	return out
}

func (a *app) View() string {
	width, height := a.width, a.height
	if width <= 0 {
		width = 100
	}
	if height <= 0 {
		height = 40
	}
	helpLine := a.help.ShortHelpView(a.bindings())
	room := height - 1
	top := a.stack(a.open(PlaceHeader), width, room)
	bottom := a.stack(a.open(PlaceFooter), width, max(room-len(top), 0))
	middle := max(room-len(top)-len(bottom), 0)
	lines := append(top, a.body(width, middle)...)
	lines = append(lines, bottom...)
	return strings.Join(append(lines, helpLine), "\n")
}

// body is the main column, and the side column beside it when a side
// pane is open, in width by height.
func (a *app) body(width, height int) []string {
	if height <= 0 {
		return nil
	}
	main, side := a.open(PlaceMain), a.open(PlaceSide)
	mainWidth := width
	if len(side) > 0 {
		mainWidth = max(width*2/5, min(30, width))
	}
	left := a.stack(main, mainWidth, height)
	if len(side) == 0 || mainWidth >= width {
		return left
	}
	right := a.stack(side, width-mainWidth-1, height)
	box := lipgloss.NewStyle().Width(mainWidth).Height(min(height, max(len(left), len(right))))
	joined := lipgloss.JoinHorizontal(lipgloss.Top, box.Render(strings.Join(left, "\n")), " ", strings.Join(right, "\n"))
	return strings.Split(joined, "\n")
}

// bindings are the keys the help line shows: the focused pane's, then the
// program's.
func (a *app) bindings() []key.Binding {
	var out []key.Binding
	if s := a.focused(); s != nil {
		for _, k := range s.def.Keys {
			if k.Help().Key != "" {
				out = append(out, k)
			}
		}
	}
	for _, s := range a.open(PlaceHeader, PlaceMain, PlaceSide, PlaceFooter) {
		for _, k := range s.def.Always {
			if k.Help().Key != "" {
				out = append(out, k)
			}
		}
	}
	if len(a.focusable()) > 1 {
		out = append(out, appKeys.Next)
	}
	return append(out, appKeys.Leave)
}
