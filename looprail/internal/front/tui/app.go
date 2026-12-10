package tui

import (
	"slices"
	"strings"
	"time"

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
	// keyedMsg says the program handed a key to the panes' methods, so
	// each can follow what it changed.
	keyedMsg struct{}
	// guardMsg says the keys the box drops after it took them have had
	// their time.
	guardMsg struct{}
)

// guardFor is how long the box drops keys after it took them by itself,
// so a key meant for the screen never answers a question that popped up
// under it.
const guardFor = 800 * time.Millisecond

// stepsView is the view of the steps and the detail beside them.
const stepsView = "Steps"

// The overlays the program draws over the view.
const (
	overlayKeys    = "keys"
	overlayActions = "actions"
)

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
	err           error
	// left says a person left, and keep that they chose to leave the run
	// going.
	left, keep bool
	// untilOver ends the program once the run is over, as looprail run
	// does, where status stays until a person leaves.
	untilOver bool
	// view is the view shown, by its title.
	view string
	// boxed says the box of what the run asks has the keys, and pending
	// that a request came while the person was busy, so the box takes them
	// once they are not. seen are the requests the box has seen.
	boxed, pending bool
	seen           map[string]bool
	// took is when the box last took the keys by itself, and guard how
	// long it drops keys after; now is the clock.
	took  time.Time
	guard time.Duration
	now   func() time.Time
	// dialog is a question of the screen itself, drawn in the box.
	dialog *dialog
	// overlay is the overlay drawn over the view; filter and pal are the
	// action list's filter and selection, top the key sheet's first line,
	// and reboxed says the box had the keys when the overlay opened.
	overlay string
	filter  string
	pal     int
	top     int
	reboxed bool
}

func newApp(reg *Registry, version string) *app {
	a := &app{st: State{Run: runmodel.New(), Version: version}, view: stepsView, seen: map[string]bool{},
		guard: guardFor, now: time.Now}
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
	case changedMsg:
		a.st.Run, a.st.Change = msg.run, msg.change
	case attachedMsg:
		a.st.Reader, a.st.Reply = msg.reader, msg.reply
	case overMsg:
		a.st.Over, a.err = true, msg.err
		if a.untilOver {
			return a, tea.Quit
		}
	case guardMsg:
		return a, nil
	case clockMsg:
		a.st.Now = time.Time(msg)
		return a, tea.Batch(a.all(msg), clock(), a.settle())
	}
	cmd := a.all(msg)
	return a, tea.Batch(cmd, a.settle())
}

// all hands msg to every pane.
func (a *app) all(msg tea.Msg) tea.Cmd {
	var cmds []tea.Cmd
	for _, s := range a.slots {
		cmds = append(cmds, s.pane.Update(msg, &a.st))
	}
	return tea.Batch(cmds...)
}

// key hands a key to what is on top: an overlay, a dialog, the box, a
// line being typed in a view, which leaves only Ctrl-P to the action list,
// then the action table. Ctrl-C always leaves.
func (a *app) key(k tea.KeyMsg) tea.Cmd {
	was := a.st.Opened
	var cmd tea.Cmd
	switch {
	case k.String() == "ctrl+c":
		cmd = a.leave()
	case a.overlay == overlayKeys:
		a.sheetKey(k)
	case a.overlay == overlayActions:
		cmd = a.paletteKey(k)
	case a.dialog != nil:
		cmd = a.dialogKey(k)
	case a.boxed && current(&a.st) != nil:
		cmd = a.boxKey(k)
	default:
		t, ok := a.focusedPane().(typer)
		switch {
		case !ok || !t.isTyping():
			cmd = a.do(k.String())
		case k.String() == "ctrl+p":
			a.openOverlay(overlayActions)
		default:
			cmd = t.typed(k, &a.st)
		}
	}
	cmds := []tea.Cmd{cmd, a.all(keyedMsg{})}
	if a.st.Opened != was {
		if r := requestOf(a.st.Run, a.st.Opened); r != nil {
			a.st.Asking = r.ID
		}
		cmds = append(cmds, a.all(OpenMsg{Step: a.st.Opened}))
	}
	return tea.Batch(append(cmds, a.settle())...)
}

// requestOf is the request that waits on the step at path, nil for none.
func requestOf(run *runmodel.Run, path string) *runmodel.Request {
	if path == "" {
		return nil
	}
	for _, r := range run.Requests {
		if r.Path == path {
			return r
		}
	}
	return nil
}

// boxKey takes a key while the box has the keys. In the first moments
// after it took them by itself it drops all but those that leave.
func (a *app) boxKey(k tea.KeyMsg) tea.Cmd {
	s := k.String()
	if a.guarded() {
		if s == "q" {
			return a.leave()
		}
		return nil
	}
	typing := a.boxTyping()
	switch {
	case s == "ctrl+p":
		a.openOverlay(overlayActions)
		return nil
	case s == "ctrl+n":
		a.nextRequest()
		return nil
	case !typing && s == "?":
		a.openOverlay(overlayKeys)
		return nil
	case !typing && s == "q":
		return a.leave()
	}
	var cmd tea.Cmd
	var back bool
	if r := current(&a.st); isFailure(r) {
		if f := a.failure(); f != nil {
			cmd, back = f.boxKey(k, &a.st)
		}
	} else if p := a.requests(); p != nil {
		cmd, back = p.boxKey(k, &a.st)
	}
	if back {
		a.boxed, a.pending = false, false
	}
	return cmd
}

func (a *app) boxTyping() bool {
	if r := current(&a.st); r != nil && isFailure(r) {
		f := a.failure()
		return f != nil && f.boxTyping(&a.st)
	}
	p := a.requests()
	return p != nil && p.boxTyping(&a.st)
}

func (a *app) boxHints() []string {
	r := current(&a.st)
	if r == nil || !isFailure(r) {
		if p := a.requests(); p != nil {
			return p.boxHints(&a.st)
		}
		return nil
	}
	f := a.failure()
	if f == nil {
		return nil
	}
	l := f.list(r)
	hints := listHints(l)
	if !l.typing {
		hints = append(hints[:3:3], "←/→ evidence")
		if state, t, _ := operatorState(a.st.Run, r); t != nil && (state == opWorking || state == opStarting || state == opQueued) {
			hints = append(hints, "x stop the operator")
		}
		hints = append(hints, "pgup/pgdn scroll")
	}
	return hints
}

// guarded says the box took the keys by itself a moment ago, and drops
// them.
func (a *app) guarded() bool {
	return a.boxed && !a.took.IsZero() && a.now().Sub(a.took) < a.guard
}

func (a *app) nextRequest() {
	reqs := a.st.Run.Requests
	if len(reqs) == 0 {
		return
	}
	i := slices.IndexFunc(reqs, func(r *runmodel.Request) bool { return r.ID == a.st.Asking })
	a.st.Asking = reqs[(i+1)%len(reqs)].ID
}

// leave leaves the screen. Of a run looprail run started that still goes,
// it asks first whether the run keeps going.
func (a *app) leave() tea.Cmd {
	if a.untilOver && a.st.Run.Exit == nil && !a.st.Over {
		if a.dialog == nil || a.dialog.title != leaveDialog().title {
			a.dialog = leaveDialog()
		}
		return nil
	}
	a.left = true
	return tea.Quit
}

// dialogKey takes a key of the dialog: Esc leaves it as it was. A line
// being typed takes ? as text.
func (a *app) dialogKey(k tea.KeyMsg) tea.Cmd {
	switch k.String() {
	case "?":
		if !a.dialog.list.typing {
			a.openOverlay(overlayKeys)
			return nil
		}
	case "ctrl+p":
		a.openOverlay(overlayActions)
		return nil
	}
	move, cmd := a.dialog.list.key(k)
	if move.back {
		a.dialog = nil
		return nil
	}
	if move.pick < 0 {
		return cmd
	}
	d := a.dialog
	a.dialog = nil
	return d.pick(a, move.pick, move.text)
}

func (a *app) openOverlay(name string) {
	a.reboxed = a.reboxed || a.boxed
	a.boxed = false
	a.overlay, a.filter, a.pal, a.top = name, "", 0, 0
}

func (a *app) closeOverlay() {
	a.overlay = ""
	if a.reboxed && current(&a.st) != nil {
		a.boxed = true
	}
	a.reboxed = false
}

// sheetKey scrolls the key sheet; any other key closes it.
func (a *app) sheetKey(k tea.KeyMsg) {
	switch k.String() {
	case "down", "j":
		a.top++
	case "up", "k":
		a.top = max(a.top-1, 0)
	case "pgdown", "ctrl+d":
		a.top += 10
	case "pgup", "ctrl+u":
		a.top = max(a.top-10, 0)
	default:
		a.closeOverlay()
	}
}

// paletteKey takes a key of the action list: typing filters it, and Enter
// does the action selected.
func (a *app) paletteKey(k tea.KeyMsg) tea.Cmd {
	list := a.matches()
	switch k.Type {
	case tea.KeyEsc:
		a.closeOverlay()
	case tea.KeyUp:
		a.pal = max(a.pal-1, 0)
	case tea.KeyDown:
		a.pal = min(a.pal+1, max(len(list)-1, 0))
	case tea.KeyBackspace:
		if r := []rune(a.filter); len(r) > 0 {
			a.filter, a.pal = string(r[:len(r)-1]), 0
		}
	case tea.KeyEnter:
		a.overlay, a.reboxed = "", false
		if a.pal < len(list) {
			return list[a.pal].do(a)
		}
	case tea.KeySpace:
		a.filter, a.pal = a.filter+" ", 0
	case tea.KeyRunes:
		if !k.Paste {
			a.filter, a.pal = a.filter+string(k.Runes), 0
		}
	}
	return nil
}

// settle keeps the box on what the run asks: a request that comes takes
// the keys, unless the person types elsewhere, is in an overlay or a
// dialog, when it takes them once they are not. It is called after every
// message.
func (a *app) settle() tea.Cmd {
	run := a.st.Run
	open := map[string]bool{}
	fresh := ""
	for _, r := range run.Requests {
		open[r.ID] = true
		if !a.seen[r.ID] {
			a.seen[r.ID] = true
			if fresh == "" {
				fresh = r.ID
			}
		}
	}
	for id := range a.seen {
		if !open[id] {
			delete(a.seen, id)
		}
	}
	if fresh != "" && !a.boxed {
		a.st.Asking, a.pending = fresh, true
	}
	if len(run.Requests) == 0 {
		a.boxed, a.pending, a.reboxed = false, false, false
	}
	if run.Request(a.st.Asking) == nil {
		a.st.Asking = ""
		if len(run.Requests) > 0 {
			a.st.Asking = run.Requests[0].ID
		}
	}
	var cmd tea.Cmd
	if a.pending && !a.boxed && !a.busy() {
		a.boxed, a.pending, a.took = true, false, a.now()
		if a.guard > 0 {
			cmd = tea.Tick(a.guard, func(time.Time) tea.Msg { return guardMsg{} })
		}
	}
	a.refocus()
	return cmd
}

// busy says the person is somewhere a request must not take the keys from.
func (a *app) busy() bool {
	if a.overlay != "" || a.dialog != nil {
		return true
	}
	t, ok := a.focusedPane().(typer)
	return ok && t.isTyping()
}

// refocus names the pane the keys go to, and keeps the view on one the
// screen has.
func (a *app) refocus() {
	if !slices.Contains(a.views(), a.view) {
		a.view = stepsView
	}
	switch r := current(&a.st); {
	case a.dialog != nil:
		a.st.Focus = "dialog"
	case a.boxed && r != nil && isFailure(r):
		a.st.Focus = "failure"
	case a.boxed && r != nil:
		a.st.Focus = "requests"
	default:
		a.st.Focus = ""
		if s := a.focused(); s != nil {
			a.st.Focus = s.def.Name
		}
	}
}

// views are the titles of the views the screen has, in the order of the
// tab line: the steps, then each view pane that is open.
func (a *app) views() []string {
	out := []string{stepsView}
	for _, s := range a.slots {
		if s.def.Place == PlaceView && s.def.open(&a.st) {
			out = append(out, s.def.Title)
		}
	}
	return out
}

func (a *app) cycle(by int) {
	v := a.views()
	i := slices.Index(v, a.view)
	a.view = v[(i+by+len(v))%len(v)]
}

// focused is the pane of the view shown that takes its keys: in the Steps
// view the detail once a step is opened, else the steps.
func (a *app) focused() *slot {
	for i, s := range a.slots {
		if !s.def.open(&a.st) {
			continue
		}
		switch {
		case a.view != stepsView:
			if s.def.Place == PlaceView && s.def.Title == a.view {
				return &a.slots[i]
			}
		case a.st.Opened != "" && s.def.Place == PlaceDetail, a.st.Opened == "" && s.def.Place == PlaceSteps:
			return &a.slots[i]
		}
	}
	return nil
}

func (a *app) focusedPane() Pane {
	if s := a.focused(); s != nil {
		return s.pane
	}
	return nil
}

// navigable is a view's pane that the action table moves through.
type navigable interface {
	move(st *State, by int)
	page(st *State, by int) tea.Cmd
	opens(st *State) bool
	open(st *State) tea.Cmd
	backs(st *State) bool
	back(st *State)
}

// typer is a pane with a line a person types on, which takes every key
// while it is open.
type typer interface {
	isTyping() bool
	typed(k tea.KeyMsg, st *State) tea.Cmd
}

// searcher is a pane whose rows a person searches.
type searcher interface {
	search(st *State) tea.Cmd
}

func (a *app) nav() navigable {
	n, _ := a.focusedPane().(navigable)
	return n
}

// pane is the open pane named name, as the type T.
func paneOf[T Pane](a *app, name string) T {
	var zero T
	for _, s := range a.slots {
		if s.def.Name == name && s.def.open(&a.st) {
			if p, ok := s.pane.(T); ok {
				return p
			}
		}
	}
	return zero
}

// detail is the detail pane while it has the keys.
func (a *app) detail() *detailPane {
	if p, ok := a.focusedPane().(*detailPane); ok {
		return p
	}
	return nil
}

// trail is the trail pane while it has the keys.
func (a *app) trail() *trailPane {
	if p, ok := a.focusedPane().(*trailPane); ok && p.ready() {
		return p
	}
	return nil
}

// operator is the operator pane while it has the keys.
func (a *app) operator() *opPane {
	if p, ok := a.focusedPane().(*opPane); ok {
		return p
	}
	return nil
}

func (a *app) controls() *controlsPane { return paneOf[*controlsPane](a, "controls") }
func (a *app) requests() *requestsPane { return paneOf[*requestsPane](a, "requests") }
func (a *app) failure() *failurePane   { return paneOf[*failurePane](a, "failure") }

// signalWait is the wait the Steps view shows beside the steps that a
// person may release or fail from here, nil when it shows none.
func (a *app) signalWait() *runmodel.Wait {
	if a.view != stepsView {
		return nil
	}
	if p := paneOf[*detailPane](a, "detail"); p != nil {
		return p.signalWait(&a.st)
	}
	return nil
}

// draw is a pane's view cut to its box.
func (a *app) draw(s slot, width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	return lipgloss.NewStyle().Width(width).MaxWidth(width).MaxHeight(height).Render(s.pane.View(&a.st, width, height))
}

// stack draws the open panes at place one under the other in width, each
// as high as it draws but no higher than what is left of height, leaving
// out those that draw nothing.
func (a *app) stack(place Place, width, height int) []string {
	var out []string
	for _, s := range a.slots {
		left := height - len(out)
		if left <= 0 {
			break
		}
		if s.def.Place != place || !s.def.open(&a.st) {
			continue
		}
		if v := s.pane.View(&a.st, width, left); v == "" {
			continue
		}
		out = append(out, strings.Split(a.draw(s, width, left), "\n")...)
	}
	return out
}

var (
	tabOnStyle = lipgloss.NewStyle().Reverse(true).Bold(true)
	needStyle  = lipgloss.NewStyle().Foreground(warnColor).Bold(true)
	boxOn      = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(commandColor).Padding(0, 1)
	boxOff     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(borderColor).Padding(0, 1)
)

func (a *app) View() string {
	width, height := a.width, a.height
	if width <= 0 {
		width = 100
	}
	if height <= 0 {
		height = 40
	}
	head := append(a.stack(PlaceHeader, width, max(height-3, 1)), a.tabLine(width))
	room := max(height-len(head)-1, 0)
	dock := a.dock(width, room)
	room = max(room-len(dock), 0)
	var body []string
	switch a.overlay {
	case overlayKeys:
		sheet := a.sheet()
		a.top = min(a.top, max(len(sheet)-room, 0))
		body = cutLines(sheet[a.top:], width)
	case overlayActions:
		body = cutLines(a.palette(room), width)
	default:
		body = a.body(width, room)
	}
	body = append(body[:min(len(body), room)], make([]string, max(room-len(body), 0))...)
	lines := slices.Concat(head, body, dock)
	// A frame taller than the terminal scrolls its first lines off, and
	// each repaint leaves a stale copy of them above.
	lines = lines[:min(len(lines), max(height-1, 0))]
	return strings.Join(append(lines, faint.Render(a.footer(width))), "\n")
}

// cutLines are lines each cut to width.
func cutLines(lines []string, width int) []string {
	cut := lipgloss.NewStyle().MaxWidth(width)
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = cut.Render(l)
	}
	return out
}

// tabLine names the views, the one shown marked, and counts what the run
// waits for a person to answer.
func (a *app) tabLine(width int) string {
	var tabs []string
	for _, v := range a.views() {
		if v == a.view && a.overlay == "" {
			tabs = append(tabs, tabOnStyle.Render(" "+v+" "))
		} else {
			tabs = append(tabs, faint.Render(" "+v+" "))
		}
	}
	line := strings.Join(tabs, " ")
	if n := len(a.st.Run.Requests); n > 0 {
		line = spread(line, needStyle.Render(countWord(n)), width)
	}
	return lipgloss.NewStyle().MaxWidth(width).Render(line)
}

// body is the view shown in width by height: the steps and the detail
// beside them, or a view pane.
func (a *app) body(width, height int) []string {
	if height <= 0 {
		return nil
	}
	if a.view != stepsView {
		for _, s := range a.slots {
			if s.def.Place == PlaceView && s.def.Title == a.view && s.def.open(&a.st) {
				return strings.Split(a.draw(s, width, height), "\n")
			}
		}
		return nil
	}
	hasDetail := slices.ContainsFunc(a.slots, func(s slot) bool { return s.def.Place == PlaceDetail && s.def.open(&a.st) })
	mainWidth := width
	if hasDetail {
		mainWidth = max(width*2/5, min(30, width))
	}
	left := a.stack(PlaceSteps, mainWidth, height)
	if !hasDetail || mainWidth >= width {
		return left
	}
	right := a.stack(PlaceDetail, width-mainWidth-3, height)
	rule := strings.TrimRight(strings.Repeat(faint.Render("│")+"\n", height), "\n")
	box := lipgloss.NewStyle().Width(mainWidth).Height(height)
	joined := lipgloss.JoinHorizontal(lipgloss.Top, box.Render(strings.Join(left, "\n")), " ", rule, " ", strings.Join(right, "\n"))
	return strings.Split(joined, "\n")
}

// bodyRows are the rows of the view the box above the footer leaves.
const bodyRows = 4

// dock is the box above the footer, in at most room lines, leaving
// bodyRows of them to the view: a dialog of the screen, or what the run
// asks, bright while it has the keys and one dim line while it does not.
// The offer to update the files, before a design, takes the view's rows too.
// With nothing asked it lists, dim, the wait steps waiting on their
// condition, which no answer ends; with none, it is the line that says a
// failure closed, if one did.
func (a *app) dock(width, room int) []string {
	if room <= 0 {
		return nil
	}
	inner := max(width-4, 10)
	most := max(min(room, max(room-bodyRows, 3))-2, 1)
	whole := a.dialog == nil && offerScreen(&a.st, a.boxed)
	if whole {
		most = max(room-2, 1)
	}
	var lines []string
	style := boxOn
	r := current(&a.st)
	switch {
	case a.dialog != nil:
		lines = a.dialog.view(inner)
	case r != nil && a.boxed:
		if p := a.requests(); p != nil {
			lines = p.head(&a.st, inner)
		}
		left := max(most-len(lines), 1)
		var body string
		if f := a.failure(); isFailure(r) && f != nil {
			body = f.View(&a.st, inner, left)
		} else if p := a.requests(); p != nil {
			body = strings.Join(p.body(&a.st, r, inner, left), "\n")
		}
		lines = append(lines, strings.Split(body, "\n")...)
	case r != nil:
		style = boxOff
		line := askStyle.Render("● "+requestTitle(r)) + faint.Render("  ·  answer later: a answers")
		if n := len(a.st.Run.Requests); n > 1 {
			line += faint.Render(" · " + countWord(n)[len("● "):])
		}
		lines = []string{line}
	case len(a.st.Run.Waits) > 0:
		style = boxOff
		lines = waitList(a.st.Run, stateNow(&a.st), inner)
	default:
		if f := a.failure(); f != nil && f.notice != "" {
			return []string{noticeStyle.Render(lipgloss.NewStyle().MaxWidth(width).Render(f.notice))}
		}
		return nil
	}
	if len(lines) > most {
		// What is cut is the middle: the title and the choices at the end
		// stay in sight.
		lines = append(lines[:1], lines[len(lines)-max(most-1, 0):]...)
	}
	if whole {
		lines = append(lines, make([]string, most-len(lines))...)
	}
	cut := lipgloss.NewStyle().MaxWidth(inner)
	for i, l := range lines {
		lines[i] = cut.Render(l)
	}
	box := strings.Split(style.Width(width-2).Render(strings.Join(lines, "\n")), "\n")
	return box[max(len(box)-room, 0):]
}
