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
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// The operator pane is the page's Ask Operator view and the operator's
// notes on the steps (web elements 14, 15), the Operator view: the
// operator's state and its note on the run; its latest status update, with
// the earlier ones under it; Now, the turn it takes with its
// live lines; Queued, the turns that wait; Ask, the questions this screen
// put and their answers; Self-reflect once the run ended; Past questions
// and History, the turns that ended, each opening to what it gave and its
// transcript; and Notes, the operator's note on each step, each opening to
// the whole note. The action table moves between the rows, opens one,
// stops the turn selected, asks and reflects. It is left off the tab line
// for a looprail with no operator.
func init() {
	panes.Register(PaneDef{Name: "operator", Place: PlaceView, Order: 70, Title: "Operator",
		Opens: func(st *State) bool { return st.Run.Operator != nil || st.Run.Ask },
		New:   newOpPane})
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
	partAsk     = "ask"
	partReflect = "reflect"
	partPast    = "past"
	partHistory = "history"
	partNotes   = "notes"
)

// opStates are the operator's states as the page says them.
var opStates = map[string]string{
	runmodel.OperatorRunning: "watches the run", runmodel.OperatorFailed: "failed",
	runmodel.OperatorReflected: "reflected on the run", "stopped": "stopped with the run",
}

// opRow is one row j and k move between: a turn, the ask box, the
// reflection, or a step's note.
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
	unfolded    map[string]bool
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
	return &opPane{unfolded: map[string]bool{}, read: map[string]*opened{}, results: map[string]*opened{}, input: in}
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

func (p *opPane) Update(msg tea.Msg, st *State) tea.Cmd {
	if msg, ok := msg.(replyMsg); ok {
		if s := p.sentOf(msg.id); s != nil {
			s.err = msg.err
		}
	}
	p.sync(st)
	return nil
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
		if !p.unfolded[r.key] || p.read[r.key] != nil {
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

func (p *opPane) isTyping() bool { return p.typing }

// selectedRow is the row selected, and whether there is one.
func (p *opPane) selectedRow(st *State) (opRow, bool) {
	rows := p.rows(st)
	i := slices.IndexFunc(rows, func(r opRow) bool { return r.key == p.at })
	if i < 0 {
		return opRow{}, false
	}
	return rows[i], true
}

func (p *opPane) move(st *State, by int) {
	rows := p.rows(st)
	if len(rows) == 0 {
		return
	}
	i := slices.IndexFunc(rows, func(r opRow) bool { return r.key == p.at })
	p.at, p.scroll, p.moved = rows[min(max(i+by, 0), len(rows)-1)].key, 0, true
}

func (p *opPane) page(_ *State, by int) tea.Cmd {
	p.scroll = max(p.scroll+10*by, 0)
	return nil
}

func (p *opPane) opens(st *State) bool {
	r, ok := p.selectedRow(st)
	return ok && r.part != partNow && r.part != partQueue
}

// open opens the row selected, or closes it: Enter on the ask row opens
// its box, and on the reflection asks for it.
func (p *opPane) open(st *State) tea.Cmd {
	r, ok := p.selectedRow(st)
	switch {
	case !ok, r.part == partNow, r.part == partQueue:
		return nil
	case r.part == partAsk:
		return p.ask(st)
	case r.part == partReflect:
		return p.reflectNow(st)
	}
	p.unfolded[r.key] = !p.unfolded[r.key]
	p.scroll = 0
	return nil
}

func (p *opPane) backs(*State) bool { return p.unfolded[p.at] }

func (p *opPane) back(*State) { p.unfolded[p.at], p.scroll = false, 0 }

// ask opens the box a question to the operator is typed in.
func (p *opPane) ask(st *State) tea.Cmd {
	if !st.Run.Ask {
		return nil
	}
	p.typing = true
	p.input.Reset()
	return p.input.Focus()
}

func (p *opPane) reflectNow(st *State) tea.Cmd {
	if !p.reflectOffered(st) {
		return nil
	}
	return p.send(st, "reflect", "", events.OperatorReply{Operator: events.OperatorReflect})
}

// stoppable is the turn the row selected takes or waits to take, which a
// stop can end.
func (p *opPane) stoppable(st *State) (events.Turn, bool) {
	r, ok := p.selectedRow(st)
	if !ok || !st.Run.Ask || (r.part != partNow && r.part != partQueue) || r.turn.ID == "" {
		return events.Turn{}, false
	}
	return r.turn, true
}

// stop appends the stop of the turn selected.
func (p *opPane) stop(st *State) tea.Cmd {
	t, ok := p.stoppable(st)
	if !ok {
		return nil
	}
	return p.send(st, "stop", "", events.OperatorReply{Operator: events.OperatorStop, Turn: t.ID})
}

// typed takes a key while the text box is open: Enter sends the question,
// Esc closes the box.
func (p *opPane) typed(k tea.KeyMsg, st *State) tea.Cmd {
	switch k.Type {
	case tea.KeyEsc:
		p.typing = false
		p.input.Blur()
		return nil
	case tea.KeyEnter:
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
// the queue, the ask box, the reflection, the past questions and the rest
// of the turns that ended, newest first, then each step's note.
func (p *opPane) rows(st *State) []opRow {
	var out []opRow
	op := st.Run.Operator
	if op != nil {
		for _, t := range op.Running {
			out = append(out, opRow{key: turnKey(t), part: partNow, turn: t})
		}
		for _, t := range op.Queue {
			out = append(out, opRow{key: turnKey(t), part: partQueue, turn: t})
		}
	}
	if st.Run.Ask {
		out = append(out, opRow{key: partAsk, part: partAsk})
	}
	if p.reflectOffered(st) {
		out = append(out, opRow{key: partReflect, part: partReflect})
	}
	if op != nil {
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
		if r.part != partNotes && r.part != partAsk && r.part != partReflect {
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
func (w *opWriter) wrap(s, indent string, style lipgloss.Style) {
	for l := range strings.SplitSeq(s, "\n") {
		for f := range strings.SplitSeq(lipgloss.NewStyle().Width(max(w.width-len(indent), 10)).Render(l), "\n") {
			w.add(indent + style.Render(strings.TrimRight(f, " ")))
		}
	}
}

func (w *opWriter) markdown(s, indent string) {
	for l := range strings.SplitSeq(Markdown(s, max(w.width-len(indent), 20)), "\n") {
		w.add(indent + l)
	}
}

func (w *opWriter) head(title string) { w.add("", titleStyle.Render(title)) }

var (
	opMark    = lipgloss.NewStyle().Foreground(operatorColor).Render("operator")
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
	// The operator's error and note are cleaned as its status is, so they
	// draw no control character and no escape.
	if op.State == runmodel.OperatorFailed && op.Error != "" {
		state += ": " + term.Clean(op.Error)
	}
	w.add(opMark + " " + state)
	if op.Note != "" {
		w.wrap(term.CleanLines(op.Note), "", faint)
	}
	rows := p.rows(st)
	statusSection(w, op, st.Run.Exit != nil, stateNow(st))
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
	p.askSection(w, st)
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
	if p.unfolded[p.at] {
		p.top = i
	}
	top := min(max(p.top+p.scroll, 0), len(lines)-1)
	return strings.Join(lines[top:min(len(lines), top+height)], "\n")
}

// row adds a row's line, marked when it is selected.
func (p *opPane) row(w *opWriter, st *State, r opRow, line string) {
	w.at[r.key] = len(w.lines)
	if r.key == p.at {
		line = cursorStyle.Render(lipgloss.NewStyle().MaxWidth(w.width).Render(line))
	}
	w.add(line)
}

// statusSection adds the operator's latest status update, marked as its,
// with its detail, worries and estimate, then the earlier ones, newest
// first, one line each.
func statusSection(w *opWriter, op *runmodel.Operator, ended bool, now time.Time) {
	if op.Status == nil {
		return
	}
	s := *op.Status
	w.head("Status update")
	// The operator's own text is cleaned as the status line cleans it, so
	// it draws no control character and no escape.
	w.add(opMark + " " + titleStyle.Render(cmp.Or(term.Clean(s.Headline), "an update")))
	if s.Detail != "" {
		w.wrap(term.CleanLines(s.Detail), "", lipgloss.NewStyle())
	}
	if len(s.Worries) > 0 {
		w.add(faint.Render("Worries:"))
		for _, worry := range s.Worries {
			w.wrap("- "+term.CleanLines(worry), "  ", lipgloss.NewStyle())
		}
	}
	w.add("Estimate: " + term.Estimate(s, ended, now))
	if eta := runmodel.LiveETA(s.ETA, ended, now); eta != nil && eta.Basis != "" {
		w.wrap(term.CleanLines(eta.Basis), "  ", faint)
	}
	if len(op.Statuses) == 0 {
		return
	}
	w.add("", faint.Render("Earlier updates:"))
	for _, e := range slices.Backward(op.Statuses) {
		w.add(faint.Render("  " + term.StatusText(e, ended, now)))
	}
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
		line += " · " + text.Elapsed(cur.Started, nil, st.Now)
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

// askSection adds the box to ask the operator and the questions this screen put,
// each with how it stands, and the answer to the latest once it came.
func (p *opPane) askSection(w *opWriter, st *State) {
	if !st.Run.Ask {
		return
	}
	w.head("Ask")
	if p.typing {
		p.row(w, st, opRow{key: partAsk}, "Ask the operator about the run "+faint.Render("(enter sends, esc goes back):"))
		in := p.input
		in.Width = max(w.width-len(in.Prompt)-1, 10)
		w.add(in.View())
	} else {
		p.row(w, st, opRow{key: partAsk}, "▸ Ask the operator about the run…")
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
		p.row(w, st, opRow{key: partReflect}, "▸ Have the operator look back at the run "+faint.Render("and say how the looprail could be faster or more reliable · r"))
	}
	p.asked(w, st, "reflect")
}

// done adds a finished turn's or a note's row, and what it holds when it
// is open.
func (p *opPane) done(w *opWriter, st *State, r opRow) {
	mark := "▸ "
	if p.unfolded[r.key] {
		mark = "▾ "
	}
	if r.part == partNotes {
		p.row(w, st, r, mark+r.step+": "+faint.Render(term.Clean(r.note)))
		if p.unfolded[r.key] {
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
	if !p.unfolded[r.key] {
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
	note, issues := r.note, []string(nil)
	if o.err == nil && o.note != nil {
		note, issues = o.note.Text, o.note.Issues
	}
	// The note is the operator's own text: it is cleaned as its status is.
	w.wrap(term.CleanLines(note), "  ", lipgloss.NewStyle())
	switch {
	case o.err != nil:
		w.add(faint.Render("  The screen has only this much of it: " + o.err.Error()))
	case len(issues) == 0:
		w.add(faint.Render("  Issues seen: none."))
	default:
		w.add(faint.Render("  Issues seen:"))
		for _, i := range issues {
			w.wrap("- "+term.CleanLines(i), "  ", lipgloss.NewStyle())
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
	case "status":
		return "writing a status update"
	case "report":
		return "writing a progress report"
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
	case "status":
		return "status update"
	case "report":
		return "progress report"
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
