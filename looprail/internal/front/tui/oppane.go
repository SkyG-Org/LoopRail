package tui

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// The operator pane is the page's Ask Operator view and the operator's
// notes on the steps (web elements 14, 15): the operator's state and its
// note on the run; Now, the turn it takes with its live lines; Queued, the
// turns that wait; Ask, the questions this screen put and their answers;
// Self-reflect once the run ended; Past questions and History, the turns
// that ended, each opening to what it gave and its transcript; and Notes,
// the operator's note on each step, each opening to the whole note. j and
// k move between the turns and notes, Enter opens one, x stops the turn
// selected, ? asks and r reflects.
var opKeys = struct {
	Down, Up, Open, Ask, Reflect, Stop, Send, Back, More, Less key.Binding
}{
	Down:    key.NewBinding(key.WithKeys("j", "down"), key.WithHelp("j/k", "move")),
	Up:      key.NewBinding(key.WithKeys("k", "up")),
	Open:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
	Ask:     key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "ask the operator")),
	Reflect: key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "self-reflect")),
	Stop:    key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "stop the turn")),
	Send:    key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "send")),
	Back:    key.NewBinding(key.WithKeys("esc", "ctrl+c"), key.WithHelp("esc", "back")),
	More:    key.NewBinding(key.WithKeys("ctrl+d", "pgdown")),
	Less:    key.NewBinding(key.WithKeys("ctrl+u", "pgup")),
}

func init() {
	// The help line shows the keys as they are here; the box says its own.
	panes.Register(PaneDef{Name: "operator", Place: PlaceSide, Order: 70,
		Keys: []key.Binding{opKeys.Down, opKeys.Up, opKeys.Open, opKeys.Ask, opKeys.Reflect, opKeys.Stop},
		New:  newOpPane})
}

const (
	// opLiveLines is how many of the current turn's lines Now shows.
	opLiveLines = 8
	// turnJSON is the file of a turn's folder that holds what it gave, as
	// the operator_turn event's doc names it.
	turnJSON = "turn.json"
)

// The parts of the pane a row sits in.
const (
	partNow     = "now"
	partQueue   = "queue"
	partPast    = "past"
	partHistory = "history"
	partNotes   = "notes"
)

// opStates are the operator's states as the page says them.
var opStates = map[string]string{
	runmodel.OperatorRunning: "watches the run", runmodel.OperatorFailed: "failed",
	runmodel.OperatorReflected: "reflected on the run", "stopped": "stopped with the run",
}

// opRow is one row j and k move between: a turn, or a step's note.
type opRow struct {
	key  string
	part string
	turn events.Turn
	// step is the step a note row is of, as the events name it, and note
	// its note as the step event cut it.
	step, note string
}

// sent is a reply the pane appended: an ask, a reflect or a stop, by its
// id. err is the error appending it gave.
type sent struct {
	id, action, ask string
	// turn is the turn a stop is of.
	turn string
	err  error
}

// opened is what a row read once it opened: a turn's result and
// transcript, or a step's whole note.
type opened struct {
	result, transcript string
	note               *content.Note
	err                error
}

// replyMsg says appending the reply id ended, with err.
type replyMsg struct {
	id  string
	err error
}

type opPane struct {
	// at is the key of the selected row, which stays on the first row
	// until a person moves; top the first line drawn and scroll how far
	// ctrl+d moved past the selected row.
	at          string
	moved       bool
	top, scroll int
	open        map[string]bool
	read        map[string]*opened
	// results are what each finished turn gave, by its folder, read once
	// for the turns the pane asked for.
	results map[string]*opened
	typing  bool
	input   textinput.Model
	sent    []*sent
	// lines are the live lines of each running turn, by its folder, and
	// linesErr why a turn's could not be read.
	lines    map[string][]content.TurnLine
	linesErr map[string]error
}

func newOpPane() Pane {
	in := textinput.New()
	in.Prompt = "> "
	in.Placeholder = "a question about the run"
	return &opPane{open: map[string]bool{}, read: map[string]*opened{}, results: map[string]*opened{}, input: in}
}

// appendReply appends reply, one JSON object, to the replies of the run in
// dir, through the function attach gives a front end. It attaches anew and
// stops reading once the reply is in, so it reads at most the events
// already written.
func appendReply(dir string, reply []byte) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := &replier{reply: reply, cancel: cancel}
	err := attach.Attach(ctx, dir, r)
	if r.tried {
		return r.err
	}
	return err
}

// replier is the front end of appendReply.
type replier struct {
	reply  []byte
	cancel context.CancelFunc
	tried  bool
	err    error
}

func (r *replier) Mode() string { return Mode }

func (r *replier) Attached(reply func([]byte) error, _ *content.Reader) {
	r.err, r.tried = reply(r.reply), true
	r.cancel()
}

func (r *replier) Event([]byte, events.Line, error) {}

// typingKeys hands the keys to the pane's text box while it is open: the
// program's own keys, q among them, would leave the screen as a question
// is typed, so they are off until the box closes.
func (p *opPane) typingKeys() {
	for _, k := range []*key.Binding{&appKeys.Leave, &appKeys.Next, &appKeys.Prev} {
		k.SetEnabled(!p.typing)
	}
}

func (p *opPane) Update(msg tea.Msg, st *State) tea.Cmd {
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case tea.KeyMsg:
		cmd = p.key(msg, st)
	case replyMsg:
		if s := p.sentOf(msg.id); s != nil {
			s.err = msg.err
		}
	}
	p.sync(st)
	p.typingKeys()
	return cmd
}

// sync reads what the pane shows from the run folder: the current turn's
// lines, each time a message comes, so they follow its folder; the result
// of each turn the pane asked for, once it ended; and what an opened row
// holds.
func (p *opPane) sync(st *State) {
	rows := p.rows(st)
	if !p.moved || !slices.ContainsFunc(rows, func(r opRow) bool { return r.key == p.at }) {
		p.at = ""
		if len(rows) > 0 {
			p.at = rows[0].key
		}
	}
	if st.Reader == nil {
		return
	}
	p.lines, p.linesErr = map[string][]content.TurnLine{}, map[string]error{}
	for _, cur := range runningTurns(st.Run) {
		if cur.Dir != "" {
			p.lines[cur.Dir], p.linesErr[cur.Dir] = st.Reader.TurnLines(cur.Dir)
		}
	}
	for _, s := range p.sent {
		if t := answered(st.Run, s.id); t != nil && t.Dir != "" && p.results[t.Dir] == nil {
			p.results[t.Dir] = readTurn(st.Reader, t.Dir, false)
		}
	}
	for _, r := range rows {
		if !p.open[r.key] || p.read[r.key] != nil {
			continue
		}
		switch {
		case r.part == partNotes:
			n, err := st.Reader.Note(r.step)
			p.read[r.key] = &opened{note: &n, err: err}
		case r.turn.Dir != "":
			p.read[r.key] = readTurn(st.Reader, r.turn.Dir, true)
		default:
			p.read[r.key] = &opened{}
		}
	}
}

// readTurn reads what the turn in dir gave, from its turn.json, and its
// transcript when transcript is set.
func readTurn(reader *content.Reader, dir string, transcript bool) *opened {
	o := &opened{}
	b, err := reader.File(path.Join(dir, turnJSON))
	if err == nil {
		var t struct {
			Result string `json:"result"`
		}
		if err = json.Unmarshal(b, &t); err == nil {
			o.result = t.Result
		}
	}
	o.err = err
	if transcript {
		o.transcript, err = reader.Transcript(dir)
		if o.err == nil {
			o.err = err
		}
	}
	return o
}

func (p *opPane) key(k tea.KeyMsg, st *State) tea.Cmd {
	if p.typing {
		return p.typed(k, st)
	}
	rows := p.rows(st)
	i := slices.IndexFunc(rows, func(r opRow) bool { return r.key == p.at })
	switch {
	case key.Matches(k, opKeys.Ask) && st.Run.Ask:
		p.typing = true
		p.input.Reset()
		return p.input.Focus()
	case key.Matches(k, opKeys.Reflect) && p.reflectOffered(st):
		return p.send(st, "reflect", "", events.OperatorReply{Operator: events.OperatorReflect})
	case key.Matches(k, opKeys.Stop) && st.Run.Ask:
		if i < 0 || (rows[i].part != partNow && rows[i].part != partQueue) || rows[i].turn.ID == "" {
			return nil
		}
		return p.send(st, "stop", "", events.OperatorReply{Operator: events.OperatorStop, Turn: rows[i].turn.ID})
	case key.Matches(k, opKeys.Down) && len(rows) > 0:
		p.at, p.scroll, p.moved = rows[min(i+1, len(rows)-1)].key, 0, true
	case key.Matches(k, opKeys.Up) && len(rows) > 0:
		p.at, p.scroll, p.moved = rows[max(i-1, 0)].key, 0, true
	case key.Matches(k, opKeys.Open) && i >= 0:
		if r := rows[i]; r.part != partNow && r.part != partQueue {
			p.open[r.key] = !p.open[r.key]
			p.scroll = 0
		}
	case key.Matches(k, opKeys.More):
		p.scroll += 10
	case key.Matches(k, opKeys.Less):
		p.scroll = max(p.scroll-10, 0)
	}
	return nil
}

// typed takes a key while the text box is open: Enter sends the question,
// Esc closes the box.
func (p *opPane) typed(k tea.KeyMsg, st *State) tea.Cmd {
	switch {
	case key.Matches(k, opKeys.Back):
		p.typing = false
		p.input.Blur()
		return nil
	case key.Matches(k, opKeys.Send):
		q := strings.TrimSpace(p.input.Value())
		p.typing = false
		p.input.Blur()
		if q == "" {
			return nil
		}
		return p.send(st, "ask", q, events.OperatorReply{Operator: events.OperatorAsk, Question: q})
	}
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(k)
	return cmd
}

// send appends r, under a fresh id, to the run's replies, off the
// program's loop.
func (p *opPane) send(st *State, action, ask string, r events.OperatorReply) tea.Cmd {
	r.ID = attach.NewID()
	s := &sent{id: r.ID, action: action, ask: ask, turn: r.Turn}
	p.sent = append(p.sent, s)
	if st.Reader == nil {
		s.err = errors.New("the screen is not attached to the run yet")
		return nil
	}
	b, err := json.Marshal(r)
	if err != nil {
		s.err = err
		return nil
	}
	dir := st.Reader.Dir()
	return func() tea.Msg { return replyMsg{id: r.ID, err: appendReply(dir, b)} }
}

func (p *opPane) sentOf(id string) *sent {
	for _, s := range p.sent {
		if s.id == id {
			return s
		}
	}
	return nil
}

// reflectOffered says r reflects: the operator takes replies, the run is
// over, and no reflection this pane asked for waits.
func (p *opPane) reflectOffered(st *State) bool {
	if !st.Run.Ask || st.Run.Exit == nil {
		return false
	}
	for _, s := range p.sent {
		if s.action == "reflect" && s.err == nil && answered(st.Run, s.id) == nil && refusedReply(st.Run, s.id) == "" {
			return false
		}
	}
	return true
}

// runningTurns are the turns the operator takes now, oldest first.
func runningTurns(run *runmodel.Run) []events.Turn {
	if run.Operator == nil {
		return nil
	}
	return run.Operator.Running
}

// answered is the turn that ended which the reply id asked for, nil before
// its operator_turn came.
func answered(run *runmodel.Run, id string) *events.Turn {
	if run.Operator == nil {
		return nil
	}
	for i := range slices.Backward(run.Operator.Turns) {
		if run.Operator.Turns[i].Reply == id {
			return &run.Operator.Turns[i]
		}
	}
	return nil
}

// refusedReply is why the run refused the reply id, "" when it did not.
func refusedReply(run *runmodel.Run, id string) string {
	for _, e := range slices.Backward(run.Errors) {
		if e.Reply == id {
			return cmp.Or(e.Message, e.Error)
		}
	}
	return ""
}

func turnKey(t events.Turn) string {
	if t.Dir != "" {
		return "d:" + t.Dir
	}
	return "t:" + t.ID
}

// rows are what j and k move between, top to bottom: the current turn,
// the queue, the past questions and the rest of the turns that ended,
// newest first, then each step's note.
func (p *opPane) rows(st *State) []opRow {
	var out []opRow
	if op := st.Run.Operator; op != nil {
		for _, t := range op.Running {
			out = append(out, opRow{key: turnKey(t), part: partNow, turn: t})
		}
		for _, t := range op.Queue {
			out = append(out, opRow{key: turnKey(t), part: partQueue, turn: t})
		}
		for _, part := range []string{partPast, partHistory} {
			for _, t := range slices.Backward(op.Turns) {
				if (t.Kind == "answer") == (part == partPast) {
					out = append(out, opRow{key: turnKey(t), part: part, turn: t})
				}
			}
		}
	}
	for _, r := range stepRows(st.Run) {
		execs := st.Run.Executions(r.path)
		for _, s := range slices.Backward(execs) {
			if s.Note != "" {
				out = append(out, opRow{key: "n:" + s.Name, part: partNotes, step: s.Name, note: s.Note})
				break
			}
		}
	}
	return out
}

// Turns are the turns the pane lists, in its order.
func (p *opPane) Turns(st *State) []events.Turn {
	var out []events.Turn
	for _, r := range p.rows(st) {
		if r.part != partNotes {
			out = append(out, r.turn)
		}
	}
	return out
}

// opWriter gathers the pane's lines and the line each row starts at.
type opWriter struct {
	width int
	lines []string
	at    map[string]int
}

func (w *opWriter) add(lines ...string) {
	for _, l := range lines {
		w.lines = append(w.lines, lipgloss.NewStyle().MaxWidth(w.width).Render(l))
	}
}

// wrap adds text folded to the pane's width, indented by indent.
func (w *opWriter) wrap(text, indent string, style lipgloss.Style) {
	for l := range strings.SplitSeq(text, "\n") {
		for f := range strings.SplitSeq(lipgloss.NewStyle().Width(max(w.width-len(indent), 10)).Render(l), "\n") {
			w.add(indent + style.Render(strings.TrimRight(f, " ")))
		}
	}
}

func (w *opWriter) markdown(text, indent string) {
	for l := range strings.SplitSeq(Markdown(text, max(w.width-len(indent), 20)), "\n") {
		w.add(indent + l)
	}
}

func (w *opWriter) head(title string) { w.add("", titleStyle.Render(title)) }

var (
	opMark    = lipgloss.NewStyle().Foreground(lipgloss.Color("5")).Render("operator")
	failStyle = pillStyles[runmodel.Failed]
)

func (p *opPane) View(st *State, width, height int) string {
	run := st.Run
	op := run.Operator
	if op == nil && !run.Ask {
		return opMark + " " + faint.Render("This looprail has no operator.")
	}
	if op == nil {
		op = &runmodel.Operator{State: runmodel.OperatorRunning}
	}
	w := &opWriter{width: width, at: map[string]int{}}
	state := opStates[op.State]
	if state == "" {
		state = op.State
	}
	if op.State == runmodel.OperatorFailed && op.Error != "" {
		state += ": " + op.Error
	}
	w.add(opMark + " " + state)
	if op.Note != "" {
		w.wrap(op.Note, "", faint)
	}
	rows := p.rows(st)
	p.now(w, st, op)
	p.stopFailed(w, st)
	if len(op.Queue) > 0 {
		w.head("Queued")
		for _, r := range rows {
			if r.part == partQueue {
				line := opPurpose(r.turn) + " · queued " + faint.Render(r.turn.Queued.Local().Format("15:04:05"))
				if p.stopping(st, r.turn.ID) {
					line += " · stopping"
				}
				p.row(w, st, r, line)
			}
		}
	}
	p.ask(w, st)
	p.reflect(w, st)
	for _, part := range []struct{ name, title string }{{partPast, "Past questions"}, {partHistory, "History"}, {partNotes, "Notes"}} {
		first := true
		for _, r := range rows {
			if r.part != part.name {
				continue
			}
			if first {
				w.head(part.title)
				first = false
			}
			p.done(w, st, r)
		}
	}
	return p.window(w, st, height)
}

// window is the lines that fit height, from the selected row, or the
// lines above it when it fits under them.
func (p *opPane) window(w *opWriter, st *State, height int) string {
	lines := w.lines
	if height <= 0 || len(lines) <= height {
		p.top = 0
		return strings.Join(lines, "\n")
	}
	i := w.at[p.at]
	p.top = min(max(p.top, i-height+3), i)
	if p.open[p.at] {
		p.top = i
	}
	if st.Focus != "operator" {
		p.top = 0
	}
	top := min(max(p.top+p.scroll, 0), len(lines)-1)
	return strings.Join(lines[top:min(len(lines), top+height)], "\n")
}

// row adds a row's line, marked when it is selected.
func (p *opPane) row(w *opWriter, st *State, r opRow, line string) {
	w.at[r.key] = len(w.lines)
	if r.key == p.at && st.Focus == "operator" {
		line = cursorStyle.Render(lipgloss.NewStyle().MaxWidth(w.width).Render(line))
	}
	w.add(line)
}

// now adds what the operator does: each turn it takes, with its live
// lines, or that it is idle.
func (p *opPane) now(w *opWriter, st *State, op *runmodel.Operator) {
	w.head("Now")
	if len(op.Running) == 0 {
		if op.State == runmodel.OperatorRunning {
			w.add(faint.Render("The operator is idle: it waits for the run's next event."))
		} else {
			w.add(faint.Render("The operator " + cmp.Or(opStates[op.State], op.State) + "."))
		}
		return
	}
	for i := range op.Running {
		p.running(w, st, &op.Running[i])
	}
}

// running adds the running turn cur, with its live lines.
func (p *opPane) running(w *opWriter, st *State, cur *events.Turn) {
	line := pillStyles[runmodel.Running].Render(opPurpose(*cur))
	if cur.Started != nil && !st.Now.IsZero() {
		line += " · " + elapsed(*cur.Started, st.Now)
	}
	if p.stopping(st, cur.ID) {
		line += " · stopping"
	}
	p.row(w, st, opRow{key: turnKey(*cur)}, line)
	if cur.Kind == "answer" && cur.Ask != "" {
		w.wrap(cur.Ask, "  ", lipgloss.NewStyle().Italic(true))
	}
	got := p.lines[cur.Dir]
	switch {
	case cur.Dir != "" && p.linesErr[cur.Dir] != nil:
		w.add(faint.Render("  " + p.linesErr[cur.Dir].Error()))
	case cur.Dir == "" || len(got) == 0:
		w.add(faint.Render("  It is starting the turn."))
	default:
		lines := got[max(len(got)-opLiveLines, 0):]
		for _, l := range lines {
			text, _, _ := strings.Cut(strings.TrimSpace(l.Text), "\n")
			w.add(faint.Render("  " + lineKinds[l.Kind] + text))
		}
	}
}

// lineKinds mark each kind of a turn's line.
var lineKinds = map[string]string{"thought": "thinks: ", "message": "says: ", "tool": "tool: ", "looprail": "log: "}

// stopping says the pane asked to stop the turn id, and the run did not
// refuse it.
func (p *opPane) stopping(st *State, id string) bool {
	return slices.ContainsFunc(p.sent, func(s *sent) bool {
		return s.action == "stop" && s.turn == id && s.err == nil && refusedReply(st.Run, s.id) == ""
	})
}

// stopFailed adds why the latest stop the pane asked for failed, if it
// did.
func (p *opPane) stopFailed(w *opWriter, st *State) {
	for _, s := range slices.Backward(p.sent) {
		if s.action != "stop" {
			continue
		}
		why := refusedReply(st.Run, s.id)
		if s.err != nil {
			why = s.err.Error()
		}
		if why != "" {
			w.add(failStyle.Render("could not stop "+s.turn+": ") + why)
		}
		return
	}
}

// ask adds the box to ask the operator and the questions this screen put,
// each with how it stands, and the answer to the latest once it came.
func (p *opPane) ask(w *opWriter, st *State) {
	if !st.Run.Ask {
		return
	}
	w.head("Ask")
	if p.typing {
		w.add("Ask the operator about the run " + faint.Render("(enter sends, esc goes back):"))
		in := p.input
		in.Width = max(w.width-len(in.Prompt)-1, 10)
		w.add(in.View())
	} else {
		w.add(faint.Render("? to ask the operator about the run"))
	}
	p.asked(w, st, "ask")
}

// asked adds the replies of action this screen sent: a line on each that
// waits or failed, and the latest one's answer once its turn ended.
func (p *opPane) asked(w *opWriter, st *State, action string) {
	var last *sent
	for _, s := range p.sent {
		if s.action == action {
			last = s
		}
	}
	for _, s := range p.sent {
		if s.action != action {
			continue
		}
		t := answered(st.Run, s.id)
		if t != nil && s != last {
			continue
		}
		if s.ask != "" {
			w.wrap("you asked: "+s.ask, "", lipgloss.NewStyle().Italic(true))
		}
		switch {
		case s.err != nil:
			w.add(failStyle.Render("  not sent: ") + s.err.Error())
		case refusedReply(st.Run, s.id) != "":
			w.add(failStyle.Render("  refused: ") + refusedReply(st.Run, s.id))
		case t != nil:
			p.gave(w, *t, p.results[t.Dir])
		case slices.ContainsFunc(runningTurns(st.Run), func(t events.Turn) bool { return t.Reply == s.id }):
			w.add(faint.Render("  the operator is on it"))
		default:
			w.add(faint.Render("  waits for the operator"))
		}
	}
}

// gave adds what a finished turn gave: its result as markdown, or why it
// has none.
func (p *opPane) gave(w *opWriter, t events.Turn, o *opened) {
	switch {
	case o != nil && o.result != "":
		w.add(opMark)
		w.markdown(o.result, "")
	case t.Outcome == "stopped":
		w.add(faint.Render("  Stopped before it answered."))
	case t.Error != "":
		w.add(failStyle.Render("  " + t.Error))
	case o == nil:
		w.add(faint.Render("  Reading what it gave."))
	case o.err != nil:
		w.add(faint.Render("  " + o.err.Error()))
	default:
		w.add(faint.Render("  It left nothing to show."))
	}
}

// reflect adds Self-reflect, once the run ended or a reflection was asked
// for.
func (p *opPane) reflect(w *opWriter, st *State) {
	offered := p.reflectOffered(st)
	if !offered && !slices.ContainsFunc(p.sent, func(s *sent) bool { return s.action == "reflect" }) {
		return
	}
	w.head("Self-reflect")
	if offered {
		w.add(faint.Render("r to have the operator look back at the run and say how the looprail could be faster or more reliable"))
	}
	p.asked(w, st, "reflect")
}

// done adds a finished turn's or a note's row, and what it holds when it
// is open.
func (p *opPane) done(w *opWriter, st *State, r opRow) {
	mark := "▸ "
	if p.open[r.key] {
		mark = "▾ "
	}
	if r.part == partNotes {
		p.row(w, st, r, mark+r.step+": "+faint.Render(r.note))
		if p.open[r.key] {
			p.note(w, r)
		}
		return
	}
	t := r.turn
	what := opTitle(t)
	if t.Kind == "answer" {
		what = cmp.Or(t.Ask, "A question")
	}
	at := t.Queued
	if t.Ended != nil {
		at = *t.Ended
	} else if t.Started != nil {
		at = *t.Started
	}
	p.row(w, st, r, mark+what+" · "+opOutcome(t)+" · "+faint.Render(at.Local().Format("15:04:05")))
	if !p.open[r.key] {
		return
	}
	o := p.read[r.key]
	p.gave(w, t, o)
	if o != nil && o.transcript != "" {
		w.add("", faint.Render("How the operator got there:"))
		w.markdown(o.transcript, "  ")
	}
}

// note adds the whole note of an open note row, and the issues it saw.
func (p *opPane) note(w *opWriter, r opRow) {
	o := p.read[r.key]
	if o == nil {
		w.add(faint.Render("  Reading the note."))
		return
	}
	text, issues := r.note, []string(nil)
	if o.err == nil && o.note != nil {
		text, issues = o.note.Text, o.note.Issues
	}
	w.wrap(text, "  ", lipgloss.NewStyle())
	switch {
	case o.err != nil:
		w.add(faint.Render("  The screen has only this much of it: " + o.err.Error()))
	case len(issues) == 0:
		w.add(faint.Render("  Issues seen: none."))
	default:
		w.add(faint.Render("  Issues seen:"))
		for _, i := range issues {
			w.wrap("- "+i, "  ", lipgloss.NewStyle())
		}
	}
}

// turnName is the step a turn is about, with its item.
func turnName(t events.Turn) string {
	if len(t.Steps) > 1 {
		return strings.Join(t.Steps, ", ")
	}
	if t.Item == nil {
		return t.Step
	}
	return fmt.Sprintf("%s[%d]", t.Step, *t.Item)
}

// opPurpose is what the turn t is for, as the page says it.
func opPurpose(t events.Turn) string {
	on := turnName(t)
	switch t.Kind {
	case "investigation":
		return "investigating " + cmp.Or(on, "a failure")
	case "note":
		if on != "" {
			return "writing a note on " + on
		}
		return "writing a note on the run"
	case "stuck_check":
		return "checking on " + cmp.Or(on, "a step")
	case "answer":
		return "answering a question"
	case "reflection":
		return "reflecting on the run"
	}
	return "taking a turn"
}

// opTitle is what a finished turn was, as History says it.
func opTitle(t events.Turn) string {
	on := turnName(t)
	switch t.Kind {
	case "note":
		if on != "" {
			return "note on " + on
		}
		return "note on the run"
	case "investigation":
		return "investigation of " + cmp.Or(on, "a failure")
	case "stuck_check":
		return "stuck check on " + cmp.Or(on, "a step")
	case "reflection":
		return "reflection on the run"
	}
	return t.Kind
}

// opOutcome is how a turn that ended ended, in a word or two.
func opOutcome(t events.Turn) string {
	if t.Kind == "investigation" && t.Verdict != "" {
		if w, ok := map[string]string{"answer": "answered", "give_up": "no answer", "stopped": "stopped"}[t.Verdict]; ok {
			return w
		}
		return t.Verdict
	}
	switch t.Outcome {
	case "done":
		if t.Kind == "answer" {
			return "answered"
		}
		return "done"
	case "stopped", "cancelled":
		return t.Outcome
	case "ran_out":
		return "ran out"
	case "failed":
		return "error"
	}
	if t.Ended != nil {
		return "ended"
	}
	return "interrupted"
}
