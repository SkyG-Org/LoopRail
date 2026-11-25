package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// The failure pane is the page's failure view and the operator's status on
// it: the failed step, tabs of what went wrong, the operator's work on the
// failure, and the decision bar. It opens while a question that carries a
// failure waits. R, S, F, B and A press retry, skip, fix, feedback and ask,
// as the page binds them, each only when the question offers it; feedback
// and ask open a text box whose line Enter sends. x stops the operator's
// investigation. Esc leaves the pane and the question keeps waiting;
// opening the failed step from the steps brings it back.
var failureKeys = struct {
	Retry, Skip, Fix, Feedback, Ask, Stop, Tabs, Scroll, Next, Leave key.Binding
}{
	Retry:    key.NewBinding(key.WithKeys("r", "R"), key.WithHelp("r", "retry")),
	Skip:     key.NewBinding(key.WithKeys("s", "S"), key.WithHelp("s", "skip")),
	Fix:      key.NewBinding(key.WithKeys("f", "F"), key.WithHelp("f", "run fix")),
	Feedback: key.NewBinding(key.WithKeys("b", "B"), key.WithHelp("b", "feedback")),
	Ask:      key.NewBinding(key.WithKeys("a", "A"), key.WithHelp("a", "ask")),
	Stop:     key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "stop the operator")),
	Tabs:     key.NewBinding(key.WithKeys("left", "right", "h", "l"), key.WithHelp("←/→", "evidence")),
	Scroll:   key.NewBinding(key.WithKeys("up", "down", "pgup", "pgdown"), key.WithHelp("↑/↓", "scroll")),
	Next:     key.NewBinding(key.WithKeys("]", "["), key.WithHelp("]", "next failure")),
	Leave:    key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "answer later")),
}

// The actions a failure's question offers, as the answer reply names them.
const (
	actionRetry    = "retry"
	actionSkip     = "skip"
	actionStop     = "stop"
	actionFeedback = "feedback"
	actionAsk      = "ask"
	actionFix      = "fix"
)

// choiceKeys are the choices a key presses, as the page's decision bar
// binds them.
var choiceKeys = map[string]string{
	actionRetry: "r", actionSkip: "s", actionFix: "f", actionFeedback: "b", actionAsk: "a",
}

func init() {
	k := failureKeys
	panes.Register(PaneDef{Name: "failure", Place: PlaceSide,
		Keys:  []key.Binding{k.Retry, k.Skip, k.Fix, k.Feedback, k.Ask, k.Stop, k.Tabs, k.Scroll, k.Next, k.Leave},
		Opens: func(st *State) bool { p := failureFor(st); return p != nil && p.shown(st) },
		New:   func() Pane { return newFailurePane() }})
}

// failures holds each failure pane by the State it was handed: the
// frame's Opens sees only the State, and whether the pane is open is also
// the pane's own, as when Esc left it or it says a failure closed.
var failures sync.Map

func failureFor(st *State) *failurePane {
	p, _ := failures.Load(st)
	f, _ := p.(*failurePane)
	return f
}

// The evidence tabs.
const (
	tabError   = "error"
	tabOutput  = "output"
	tabLog     = "log"
	tabSummary = "summary"
	tabReply   = "reply"
)

var tabWords = map[string]string{
	tabError: "Error", tabOutput: "Output", tabLog: "Log", tabSummary: "Summary", tabReply: "Last reply",
}

// The operator's states on a failure, as the page names them.
const (
	opNone     = "none"
	opQueued   = "queued"
	opStarting = "starting"
	opWorking  = "working"
	opAnswer   = "answer"
	opGaveUp   = "gaveup"
	opStopped  = "stopped"
)

const (
	// noticeTicks is how many seconds the pane says a failure closed.
	noticeTicks = 8
	// replyWait bounds the append of a reply.
	replyWait = 10 * time.Second
	// keptOutput and keptRecords are what the output and log tabs keep.
	keptOutput  = 5000
	keptRecords = 500
	// turnLines are the operator's latest lines the pane shows.
	turnLines = 6
)

// sentMsg says the reply that answers question, or stops a turn, was
// appended, or why not.
type sentMsg struct {
	question string
	reply    string
	err      error
}

// failureClosedMsg says the pane closed.
type failureClosedMsg struct{}

type failurePane struct {
	st *State
	// at is the id of the failure shown, and seen the failures the last
	// change held, each with its step's name.
	at   string
	seen map[string]string
	// dismissed are the failures Esc left, sent the reply id of each
	// answer sent and not yet taken, and tab each failure's evidence tab.
	dismissed map[string]bool
	sent      map[string]string
	tab       map[string]string
	had       map[string]bool
	// compose is feedback or ask while the text box takes the action's
	// text.
	compose string
	input   textinput.Model
	// msg is what the decision bar says, as a refusal; notice says a
	// failure closed, for ticks more seconds.
	msg    string
	notice string
	ticks  int
	// stopping is the reply id of a stop sent for the operator's turn.
	stopping string
	// tail follows the output or log tab, for the key tailFor; body
	// scrolls the other tabs, drawn for bodyFor.
	tail    *Tail
	tailFor string
	body    viewport.Model
	bodyFor string
	// lines are the lines of the operator turn linesOf.
	lines   []content.TurnLine
	linesOf string
}

func newFailurePane() *failurePane {
	in := textinput.New()
	in.Prompt = "> "
	in.Cursor.SetMode(cursor.CursorStatic)
	return &failurePane{seen: map[string]string{}, dismissed: map[string]bool{}, sent: map[string]string{},
		tab: map[string]string{}, had: map[string]bool{}, input: in, body: viewport.New(0, 0)}
}

// failuresOf are the questions of run that carry a failure, in the order
// they were asked.
func failuresOf(run *runmodel.Run) []*runmodel.Request {
	var out []*runmodel.Request
	for _, r := range run.Requests {
		if r.Kind == runmodel.KindQuestion && r.Failure != nil {
			out = append(out, r)
		}
	}
	return out
}

// waiting are the failures Esc did not leave.
func (p *failurePane) waiting(st *State) []*runmodel.Request {
	return slices.DeleteFunc(failuresOf(st.Run), func(r *runmodel.Request) bool { return p.dismissed[r.ID] })
}

func (p *failurePane) shown(st *State) bool { return p.notice != "" || len(p.waiting(st)) > 0 }

// current is the failure the pane shows: the one at, else the first that
// waits.
func (p *failurePane) current(st *State) *runmodel.Request {
	w := p.waiting(st)
	if i := slices.IndexFunc(w, func(r *runmodel.Request) bool { return r.ID == p.at }); i >= 0 {
		return w[i]
	}
	if len(w) == 0 {
		return nil
	}
	return w[0]
}

func (p *failurePane) Update(msg tea.Msg, st *State) tea.Cmd {
	if p.st != st {
		p.st = st
		failures.Store(st, p)
	}
	was := p.shown(st)
	var cmd tea.Cmd
	switch msg := msg.(type) {
	case changedMsg:
		p.settle(st)
		p.readTurn(st)
	case clockMsg:
		if p.ticks > 0 {
			if p.ticks--; p.ticks == 0 {
				p.notice = ""
			}
		}
		p.readTurn(st)
	case sentMsg:
		p.sentReply(msg)
	case OpenMsg:
		for _, r := range failuresOf(st.Run) {
			if r.Path == msg.Step && p.dismissed[r.ID] {
				delete(p.dismissed, r.ID)
				p.at = r.ID
			}
		}
	case tailMsg:
		if p.tail != nil {
			cmd = p.tail.Update(msg)
		}
	case tea.KeyMsg:
		cmd = p.key(msg, st)
	}
	if r := p.current(st); r != nil {
		p.at = r.ID
	} else {
		p.compose = ""
	}
	if was && !p.shown(st) {
		// The frame moves the focus off a pane that closed on the next
		// message that is neither a key nor its clock.
		cmd = tea.Batch(cmd, func() tea.Msg { return failureClosedMsg{} })
	}
	return tea.Batch(cmd, p.follow(st))
}

// settle notes the failures that closed since the last change, and the
// answers the run refused.
func (p *failurePane) settle(st *State) {
	now := map[string]string{}
	for _, r := range failuresOf(st.Run) {
		now[r.ID] = nameOf(r)
	}
	for id, name := range p.seen {
		if _, ok := now[id]; ok {
			continue
		}
		switch {
		case p.sent[id] != "":
			p.say(name + " took your answer.")
		case st.Run.Exit != nil:
			p.say("The run ended while " + name + " waited for an answer.")
		default:
			p.say(name + " was answered elsewhere.")
		}
		delete(p.sent, id)
		delete(p.dismissed, id)
		delete(p.tab, id)
		delete(p.had, id)
		if id == p.at {
			p.msg, p.compose = "", ""
		}
	}
	p.seen = now
	for _, e := range st.Run.Errors {
		if e.Reply == "" {
			continue
		}
		for id, reply := range p.sent {
			if e.Reply == reply {
				delete(p.sent, id)
				p.msg = "The run refused the answer: " + refusal(e)
			}
		}
		if e.Reply == p.stopping {
			p.stopping = ""
			p.msg = "The operator did not stop: " + refusal(e)
		}
	}
	if r := p.current(st); r != nil && p.compose != "" && !slices.Contains(r.Choices, p.compose) {
		p.compose = ""
	}
}

func refusal(e events.Error) string {
	if e.Message != "" {
		return e.Error + ": " + e.Message
	}
	return e.Error
}

func (p *failurePane) say(words string) { p.notice, p.ticks = words, noticeTicks }

func (p *failurePane) sentReply(msg sentMsg) {
	if msg.question == "" {
		if msg.err != nil && msg.reply == p.stopping {
			p.stopping = ""
			p.msg = "The stop was not sent: " + msg.err.Error()
		}
		return
	}
	if p.sent[msg.question] != msg.reply {
		return
	}
	if msg.err != nil {
		delete(p.sent, msg.question)
		p.msg = "The answer was not sent: " + msg.err.Error()
		return
	}
	p.msg = "Sent. The run takes it next."
}

func (p *failurePane) key(msg tea.KeyMsg, st *State) tea.Cmd {
	r := p.current(st)
	if r == nil {
		if msg.Type == tea.KeyEsc || msg.Type == tea.KeyEnter {
			p.notice, p.ticks = "", 0
		}
		return nil
	}
	if p.compose != "" {
		return p.typing(msg, st, r)
	}
	k := failureKeys
	switch {
	case key.Matches(msg, k.Leave):
		p.dismissed[r.ID] = true
		p.msg = ""
		return nil
	case key.Matches(msg, k.Tabs):
		tabs := evidenceTabs(st, r)
		i := slices.Index(tabs, p.tabOf(st, r))
		if msg.String() == "left" || msg.String() == "h" {
			i--
		} else {
			i++
		}
		p.tab[r.ID] = tabs[(i+len(tabs))%len(tabs)]
		return nil
	case key.Matches(msg, k.Next):
		w := p.waiting(st)
		i := slices.IndexFunc(w, func(o *runmodel.Request) bool { return o.ID == r.ID })
		by := 1
		if msg.String() == "[" {
			by = -1
		}
		p.at, p.msg = w[(i+by+len(w))%len(w)].ID, ""
		return nil
	case key.Matches(msg, k.Scroll):
		if p.tail != nil {
			return p.tail.Update(msg)
		}
		var cmd tea.Cmd
		p.body, cmd = p.body.Update(msg)
		return cmd
	case key.Matches(msg, k.Stop):
		return p.stop(st, r)
	}
	choice := ""
	for c, name := range choiceKeys {
		if strings.EqualFold(msg.String(), name) {
			choice = c
		}
	}
	if choice == "" || !slices.Contains(r.Choices, choice) || !p.answers(st, r) {
		return nil
	}
	if choice == actionFeedback || choice == actionAsk {
		p.compose, p.msg = choice, ""
		p.input.Reset()
		return p.input.Focus()
	}
	return p.answer(st, r, choice, "")
}

// typing takes a key while the text box is open: Enter sends its line
// with the action, Esc closes it.
func (p *failurePane) typing(msg tea.KeyMsg, st *State, r *runmodel.Request) tea.Cmd {
	switch msg.Type {
	case tea.KeyEsc:
		p.compose, p.msg = "", ""
		p.input.Blur()
		return nil
	case tea.KeyEnter:
		text := strings.TrimSpace(p.input.Value())
		if text == "" {
			p.msg = "Write something first: the agent gets exactly this text."
			return nil
		}
		action := p.compose
		p.compose = ""
		p.input.Blur()
		return p.answer(st, r, action, text)
	}
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	return cmd
}

// answers says a person can answer r from here: a runner runs the run,
// and no answer of the pane's to r waits to be taken.
func (p *failurePane) answers(st *State, r *runmodel.Request) bool {
	return st.Reader != nil && !st.Over && st.Run.Exit == nil && p.sent[r.ID] == ""
}

// answer appends the answer reply to r with action and text.
func (p *failurePane) answer(st *State, r *runmodel.Request, action, text string) tea.Cmd {
	id := attach.NewID()
	reply, err := json.Marshal(events.AnswerReply{ReplyMeta: events.ReplyMeta{ID: id}, Answer: r.ID, Action: action, Text: text})
	if err != nil {
		p.msg = err.Error()
		return nil
	}
	p.sent[r.ID] = id
	p.msg = "Sending: " + choiceLabel(action, r) + "."
	return sendReply(st.Reader.Dir(), reply, func(err error) tea.Msg { return sentMsg{question: r.ID, reply: id, err: err} })
}

// stop appends the operator reply that stops its turn on r.
func (p *failurePane) stop(st *State, r *runmodel.Request) tea.Cmd {
	state, t, _ := operatorState(st.Run, r)
	if t == nil || t.ID == "" || !st.Run.Ask || st.Reader == nil || st.Over || p.stopping != "" ||
		state != opWorking && state != opStarting && state != opQueued {
		return nil
	}
	id := attach.NewID()
	reply, err := json.Marshal(events.OperatorReply{ReplyMeta: events.ReplyMeta{ID: id}, Operator: events.OperatorStop, Turn: t.ID})
	if err != nil {
		return nil
	}
	p.stopping, p.msg = id, "Stopping the operator's investigation."
	return sendReply(st.Reader.Dir(), reply, func(err error) tea.Msg { return sentMsg{reply: id, err: err} })
}

// sendReply appends reply to the replies of the run in dir, through the
// attach the run's events come by, and hands done what that gave. The
// reply goes before the first event; its outcome reaches the pane as the
// model's next change.
func sendReply(dir string, reply []byte, done func(error) tea.Msg) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), replyWait)
		defer cancel()
		return done(attach.Await(ctx, dir, Mode, reply, func(events.Line) (bool, error) { return true, nil }))
	}
}

// readTurn reads the lines of the operator's turn on the failure shown,
// while it works.
func (p *failurePane) readTurn(st *State) {
	r := p.current(st)
	if r == nil || st.Reader == nil {
		return
	}
	state, t, _ := operatorState(st.Run, r)
	if state != opWorking || t.Dir == "" {
		p.lines, p.linesOf = nil, ""
		return
	}
	if lines, err := st.Reader.TurnLines(t.Dir); err == nil {
		p.lines, p.linesOf = lines, t.Dir
	}
}

// follow starts the tail of the output or log tab shown, and stops one
// no tab shows.
func (p *failurePane) follow(st *State) tea.Cmd {
	want, rel := "", ""
	if r := p.current(st); r != nil && st.Reader != nil {
		log, output := logsOf(st.Run, r)
		switch tab := p.tabOf(st, r); tab {
		case tabOutput:
			rel = output
		case tabLog:
			rel = log
		}
		if rel != "" {
			want = r.ID + "|" + p.tab[r.ID] + "|" + rel
		}
	}
	if want == p.tailFor {
		return nil
	}
	if p.tail != nil {
		p.tail.Stop()
		p.tail = nil
	}
	p.tailFor = want
	if want == "" {
		return nil
	}
	var cmd tea.Cmd
	if strings.Contains(want, "|"+tabOutput+"|") {
		p.tail, cmd = TailOutput(context.Background(), st.Reader, rel, keptOutput)
	} else {
		p.tail, cmd = TailStep(context.Background(), st.Reader, rel, keptRecords)
	}
	return cmd
}

// logsOf are the log folder and output.log of the failed step run r is
// about, relative to the run folder.
func logsOf(run *runmodel.Run, r *runmodel.Request) (log, output string) {
	s := run.Step(r.Step)
	if s == nil {
		return "", ""
	}
	if r.Item != nil {
		if it := s.Item(*r.Item); it != nil {
			return it.Log, it.OutputLog
		}
		return "", ""
	}
	return s.Log, s.OutputLog
}

// evidenceTabs are the tabs r has: its error and the end of its output,
// the whole output and the log records of a step that has them, and the
// agent's summary and last reply.
func evidenceTabs(st *State, r *runmodel.Request) []string {
	tabs := []string{tabError}
	log, output := logsOf(st.Run, r)
	if output != "" {
		tabs = append(tabs, tabOutput)
	}
	if log != "" {
		tabs = append(tabs, tabLog)
	}
	if r.Failure.Summary != "" {
		tabs = append(tabs, tabSummary)
	}
	if r.Failure.Reply != "" {
		tabs = append(tabs, tabReply)
	}
	return tabs
}

func (p *failurePane) tabOf(st *State, r *runmodel.Request) string {
	if t := p.tab[r.ID]; slices.Contains(evidenceTabs(st, r), t) {
		return t
	}
	return tabError
}

func nameOf(r *runmodel.Request) string {
	if r.Item != nil {
		return r.Step + "[" + strconv.Itoa(*r.Item) + "]"
	}
	return r.Step
}

// choiceLabel is the words of the choice c of r, as the page's button
// says them, without an ellipsis.
func choiceLabel(c string, r *runmodel.Request) string {
	switch c {
	case actionRetry:
		return "Retry " + nameOf(r)
	case actionFix:
		n := 1
		if o := responseOf(r); o != nil && o.Fix != nil {
			n = o.Fix.Number
		}
		return "Run fix-" + strconv.Itoa(n)
	case actionSkip:
		return "Skip"
	case actionStop:
		return "Stop the run"
	case actionFeedback:
		return "Feedback"
	case actionAsk:
		return "Ask the agent"
	}
	if c == "" {
		return c
	}
	return strings.ToUpper(c[:1]) + c[1:]
}

func responseOf(r *runmodel.Request) *events.OperatorResponse {
	if r.Failure == nil {
		return nil
	}
	return r.Failure.Operator
}

// recommended is the choice the operator recommends for r, "" for none.
func recommended(r *runmodel.Request) string {
	if o := responseOf(r); o != nil && o.Recommended != nil {
		return o.Recommended.Choice
	}
	return ""
}

// barChoices are r's choices as the decision bar draws them: the one the
// operator recommends first.
func barChoices(r *runmodel.Request) []string {
	cs := slices.Clone(r.Choices)
	if i := slices.Index(cs, recommended(r)); i > 0 {
		best := cs[i]
		cs = slices.Insert(slices.Delete(cs, i, i+1), 0, best)
	}
	return cs
}

// operatorState is where the run's operator is with the failure r: the
// state, the turn it takes, starts or queued for r, and the turn ahead of
// a queued one.
func operatorState(run *runmodel.Run, r *runmodel.Request) (state string, t, ahead *events.Turn) {
	if o := responseOf(r); o != nil {
		switch o.Verdict {
		case "stopped":
			return opStopped, nil, nil
		case "give_up":
			return opGaveUp, nil, nil
		}
		return opAnswer, nil, nil
	}
	op := run.Operator
	if op == nil {
		return opNone, nil, nil
	}
	for i := range op.Running {
		if t := &op.Running[i]; about(*t, r) {
			if t.Started != nil {
				return opWorking, t, nil
			}
			return opStarting, t, nil
		}
	}
	for i := range op.Queue {
		if about(op.Queue[i], r) {
			return opQueued, &op.Queue[i], aheadOf(op.Running, op.Queue[i])
		}
	}
	return opNone, nil, nil
}

// aheadOf is the running turn a queued turn t waits behind: the newest
// running turn of its kind, as the operator takes each kind in a lane of
// its own, else the oldest running turn, nil with none.
func aheadOf(running []events.Turn, t events.Turn) *events.Turn {
	for i := range slices.Backward(running) {
		if running[i].Kind == t.Kind {
			return &running[i]
		}
	}
	if len(running) > 0 {
		return &running[0]
	}
	return nil
}

// about says the turn t investigates the failure r.
func about(t events.Turn, r *runmodel.Request) bool {
	same := t.Item == nil && r.Item == nil || t.Item != nil && r.Item != nil && *t.Item == *r.Item
	return t.Kind == "investigation" && t.Step == r.Step && same
}

// investigated is the newest investigation of r that ended, nil for none.
func investigated(run *runmodel.Run, r *runmodel.Request) *events.Turn {
	if run.Operator == nil {
		return nil
	}
	for i := len(run.Operator.Turns) - 1; i >= 0; i-- {
		if t := &run.Operator.Turns[i]; about(*t, r) {
			return t
		}
	}
	return nil
}

var (
	failedTitle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("1"))
	sectionHead = lipgloss.NewStyle().Bold(true)
	starStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	hotStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	noticeStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	tabOn       = lipgloss.NewStyle().Reverse(true)
	// hot marks a line of output that tells of the failure, as the page's
	// does.
	hot = regexp.MustCompile(`(?i)\b(error|errors|fail|failed|failure|panic|fatal|conflict|exception|timed out|no such file)\b|exit (status|code) [1-9]`)
)

func (p *failurePane) View(st *State, width, height int) string {
	var head []string
	if p.notice != "" {
		head = append(head, noticeStyle.Render(p.notice))
	}
	r := p.current(st)
	if r == nil {
		return strings.Join(head, "\n")
	}
	head = append(head, p.title(st, r, width)...)
	head = append(head, p.tabLine(st, r))
	bar := p.bar(st, r, width)
	op := p.operator(st, r, width)
	room := height - len(head) - len(bar) - 2
	if over := len(op) - max(room/2, 4); over > 0 && len(op) > 4 {
		op = append(op[:len(op)-over-1], faint.Render("…"))
	}
	body := p.evidence(st, r, width, max(room-len(op), 3))
	lines := append(head, body)
	if len(op) > 0 {
		lines = append(append(lines, ""), op...)
	}
	lines = append(append(lines, ""), bar...)
	return strings.Join(lines, "\n")
}

// title is the failed step, its kind and how long it ran, and whether the
// run waits for an answer here.
func (p *failurePane) title(st *State, r *runmodel.Request, width int) []string {
	line := failedTitle.Render(nameOf(r) + " failed")
	var sub []string
	if s := st.Run.Step(r.Step); s != nil {
		if s.Kind != "" {
			sub = append(sub, s.Kind+" step")
		}
		if s.Started != nil && s.Finished != nil {
			sub = append(sub, "ran "+elapsed(*s.Started, *s.Finished))
		}
	}
	switch {
	case st.Over || st.Run.Exit != nil:
		sub = append(sub, "no runner runs the run: it can no longer be answered")
	case st.Reader == nil:
		sub = append(sub, "answered where the run was started")
	default:
		sub = append(sub, "the run waits for your answer")
	}
	line += " " + faint.Render(strings.Join(sub, " · "))
	out := strings.Split(wrap(line, width), "\n")
	if w := p.waiting(st); len(w) > 1 {
		i := slices.IndexFunc(w, func(o *runmodel.Request) bool { return o.ID == r.ID })
		out = append(out, faint.Render(fmt.Sprintf("failure %d of %d · ] next", i+1, len(w))))
	}
	return out
}

func (p *failurePane) tabLine(st *State, r *runmodel.Request) string {
	cur := p.tabOf(st, r)
	var parts []string
	for _, t := range evidenceTabs(st, r) {
		w := " " + tabWords[t] + " "
		if t == cur {
			w = tabOn.Render(w)
		}
		parts = append(parts, w)
	}
	return strings.Join(parts, " ")
}

// evidence is the tab shown, in width by height.
func (p *failurePane) evidence(st *State, r *runmodel.Request, width, height int) string {
	tab := p.tabOf(st, r)
	if (tab == tabOutput || tab == tabLog) && p.tail != nil {
		if p.tail.Err == nil && len(p.tail.Lines()) == 0 {
			return faint.Render("Nothing written yet.")
		}
		return p.tail.View(width, height)
	}
	f := r.Failure
	var text string
	switch tab {
	case tabSummary:
		text = Markdown(f.Summary, width)
	case tabReply:
		text = Markdown(f.Reply, width)
	case tabOutput, tabLog:
		text = faint.Render("The run folder is not read yet.")
	default:
		text = errorText(r, width)
	}
	key := r.ID + "|" + tab
	// A short tab takes no more lines than it has.
	p.body.Width, p.body.Height = width, min(height, lipgloss.Height(text))
	p.body.SetContent(text)
	if key != p.bodyFor {
		p.bodyFor = key
		if tab == tabError {
			// The output opens at its end, as the page's does.
			p.body.GotoBottom()
		} else {
			p.body.GotoTop()
		}
	}
	return p.body.View()
}

// errorText is the whole error, why the agent's session failed, and the
// end of the output with its lines numbered and those that tell of the
// failure marked.
func errorText(r *runmodel.Request, width int) string {
	f := r.Failure
	e := f.Error
	if e == "" {
		e = r.Ask
	}
	if e == "" {
		e = "The step left no error."
	}
	lines := []string{sectionHead.Render("What went wrong"), wrap(e, width)}
	if f.SessionError != "" {
		lines = append(lines, "", sectionHead.Render("Session error"), wrap(f.SessionError, width))
	}
	if f.Output != "" {
		out := strings.Split(strings.TrimRight(f.Output, "\n"), "\n")
		lines = append(lines, "", sectionHead.Render("The end of the output")+" "+faint.Render(plural(len(out), "line", "lines")))
		digits := len(strconv.Itoa(len(out)))
		for i, l := range out {
			n := faint.Render(fmt.Sprintf("%*d ", digits, i+1))
			if hot.MatchString(l) {
				l = hotStyle.Render(l)
			}
			lines = append(lines, n+l)
		}
	}
	if f.Log != "" {
		lines = append(lines, "", faint.Render("Full log: "+f.Log))
	}
	return strings.Join(lines, "\n")
}

// operator is the operator's block: queued, working with its live lines,
// its response in the fixed sections, that it gave up, or that a person
// stopped it.
func (p *failurePane) operator(st *State, r *runmodel.Request, width int) []string {
	state, t, ahead := operatorState(st.Run, r)
	if state == opNone && !p.had[r.ID] {
		return nil
	}
	p.had[r.ID] = true
	head := func(words string) string { return sectionHead.Render("Operator") + " · " + words }
	stops := st.Run.Ask && t != nil && t.ID != "" && st.Reader != nil && !st.Over
	var out []string
	add := func(text string) { out = append(out, strings.Split(wrap(text, width), "\n")...) }
	switch state {
	case opQueued:
		behind := "another turn"
		if ahead != nil {
			behind = turnPurpose(*ahead)
		}
		out = append(out, head("queued behind "+behind))
	case opStarting:
		out = append(out, head("starting to investigate"))
	case opWorking:
		h := head("investigating")
		if !st.Now.IsZero() {
			h += " " + faint.Render(elapsed(*t.Started, st.Now))
		}
		out = append(out, h)
		if p.linesOf == t.Dir {
			ls := p.lines[max(len(p.lines)-turnLines, 0):]
			for i, l := range ls {
				out = append(out, lipgloss.NewStyle().MaxWidth(width).Render(turnMark(l, i == len(ls)-1)+" "+firstLine(l.Text)))
			}
		}
	case opAnswer:
		o := responseOf(r)
		out = append(out, head("looked into it"+took(investigated(st.Run, r))))
		if o.WhatHappened != "" {
			out = append(out, sectionHead.Render("What happened"))
			add(o.WhatHappened)
		}
		if o.LikelyCause != "" {
			h := sectionHead.Render("Likely cause")
			if o.Confidence != "" {
				h += " " + faint.Render(o.Confidence+" confidence")
			}
			out = append(out, h)
			add(o.LikelyCause)
		}
		if rec := o.Recommended; rec != nil && rec.Choice != "" {
			out = append(out, starStyle.Render("★")+" Recommends "+sectionHead.Render(choiceLabel(rec.Choice, r)))
			if rec.Text != "" {
				add(rec.Text)
			}
			if rec.Evidence != "" {
				add(faint.Render("Evidence: " + rec.Evidence))
			}
		}
		if fix := o.Fix; fix != nil {
			kind := fix.Kind
			if kind == "" {
				kind = "shell"
			}
			h := sectionHead.Render(fmt.Sprintf("Proposed fix: fix-%d", fix.Number)) + " " + faint.Render(kind+" step")
			out = append(out, h)
			if fix.Description != "" {
				add(fix.Description)
			}
			body := strings.Join(fix.Commands, "\n")
			if len(fix.Commands) == 0 {
				body = fix.Brief
			}
			for l := range strings.SplitSeq(body, "\n") {
				out = append(out, lipgloss.NewStyle().MaxWidth(width).Render("  "+l))
			}
		}
		if checked := checkedText(o); checked != "" {
			out = append(out, faint.Render("What it checked: "+checked))
		}
	case opGaveUp:
		o := responseOf(r)
		out = append(out, head("found no answer"+took(investigated(st.Run, r))))
		if o.WhatHappened != "" {
			add(o.WhatHappened)
		}
		for _, sec := range []struct {
			title string
			items []string
		}{{"What would help", o.WouldHelp}, {"Access it did not have", access(o)}, {"Ruled out", o.RuledOut}, {"Looked at", o.LookedAt}} {
			if len(sec.items) == 0 {
				continue
			}
			out = append(out, sectionHead.Render(sec.title))
			for _, it := range sec.items {
				add("- " + it)
			}
		}
	case opStopped:
		out = append(out, head("you stopped it"))
		add(faint.Render("The failure stands as it would with no operator: answer it below."))
	default:
		out = append(out, head("its turn ended"))
		add(faint.Render("The operator's findings have not reached this failure. Answer it below as you would with no operator."))
	}
	if state == opQueued || state == opStarting || state == opWorking {
		hint := "You do not have to wait: answer below whenever you are ready."
		if stops && p.stopping == "" {
			hint += " x stops it."
		}
		add(faint.Render(hint))
	}
	return out
}

// turnPurpose is what a turn is for, in a few words.
func turnPurpose(t events.Turn) string {
	switch {
	case t.Kind == "investigation" && t.Step != "":
		return "the investigation of " + t.Step
	case t.Kind != "":
		return "a " + t.Kind
	}
	return "another turn"
}

func turnMark(l content.TurnLine, last bool) string {
	switch {
	case l.Kind != "tool":
		return "“"
	case strings.HasPrefix(l.Text, "failed: "):
		return "✕"
	case strings.HasPrefix(l.Text, "done: ") || !last:
		return "✓"
	}
	return "…"
}

// took is how long the turn t took, as " in 14s", or nothing.
func took(t *events.Turn) string {
	if t == nil || t.Started == nil || t.Ended == nil {
		return ""
	}
	return " in " + elapsed(*t.Started, *t.Ended)
}

func access(o *events.OperatorResponse) []string {
	var out []string
	for _, a := range o.AccessMissing {
		if a.Why != "" {
			out = append(out, a.What+": "+a.Why)
		} else {
			out = append(out, a.What)
		}
	}
	return out
}

// checkedText counts what the operator checked, as the page's folded
// section does.
func checkedText(o *events.OperatorResponse) string {
	var parts []string
	for _, m := range []struct {
		n    int
		what string
	}{{len(o.LookedAt), "looked at"}, {len(o.RuledOut), "ruled out"}, {len(o.AccessMissing), "access it did not have"}, {len(o.WouldHelp), "what else would help"}} {
		if m.n > 0 {
			parts = append(parts, strconv.Itoa(m.n)+" "+m.what)
		}
	}
	return strings.Join(parts, " · ")
}

// bar is the decision bar: the text box when an action takes text, each
// choice with its key, the recommended one first, and what the bar says.
func (p *failurePane) bar(st *State, r *runmodel.Request, width int) []string {
	if st.Reader == nil || st.Over || st.Run.Exit != nil {
		return []string{faint.Render(wrap("Answer it where the run was started: this screen only follows the run.", width))}
	}
	var out []string
	if p.compose != "" {
		label := "Feedback to the agent that did the work: it runs " + nameOf(r) + " again with it."
		if p.compose == actionAsk {
			label = "Ask the agent that did the work: its reply shows here."
		}
		in := p.input
		in.Width = max(width-len([]rune(in.Prompt))-1, 10)
		out = append(out, strings.Split(wrap(label, width), "\n")...)
		out = append(out, in.View(), faint.Render("Enter sends · Esc closes the box"))
	}
	best := recommended(r)
	var buttons []string
	for _, c := range barChoices(r) {
		w := choiceLabel(c, r)
		if c == actionFeedback || c == actionAsk {
			w += "…"
		}
		if k := choiceKeys[c]; k != "" {
			w = sectionHead.Render("["+strings.ToUpper(k)+"]") + " " + w
		}
		if c == best {
			w = starStyle.Render("★") + " " + w
		}
		buttons = append(buttons, w)
	}
	if len(buttons) == 0 {
		buttons = append(buttons, faint.Render("The question offers no choice: answer it with looprail answer."))
	}
	out = append(out, flowWords(buttons, "   ", width)...)
	if best != "" && slices.Contains(r.Choices, best) {
		out = append(out, starStyle.Render("★")+faint.Render(" the operator's recommendation"))
	}
	msg := p.msg
	if msg == "" && p.sent[r.ID] != "" {
		msg = "Sending your answer."
	}
	if msg != "" {
		out = append(out, strings.Split(wrap(msg, width), "\n")...)
	}
	return out
}

// wrap is text wrapped to width.
func wrap(text string, width int) string {
	if width <= 0 {
		return text
	}
	return lipgloss.NewStyle().Width(width).Render(text)
}

// flowWords lays out words, each kept whole, in lines of width, sep between
// two on a line.
func flowWords(words []string, sep string, width int) []string {
	var out []string
	line := ""
	for _, w := range words {
		switch {
		case line == "":
			line = w
		case width > 0 && lipgloss.Width(line+sep+w) > width:
			out = append(out, line)
			line = w
		default:
			line += sep + w
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}
