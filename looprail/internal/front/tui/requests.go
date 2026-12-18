package tui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/confirm"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

// The requests pane is the page's requests: what the run waits for a
// person to answer, drawn in the box above the footer, which takes the
// keys by itself when a request comes. It names every request that waits,
// and the box shows one of them. The inputs form takes a value per field,
// Enter moving to the next field and from the last to Start, which sends
// it, with Cancel beside Start to end the run instead; an input with values
// is picked with ←/→. A question of a human step with no input, a
// checkpoint and a proceed take one of a choice list, a question's own
// choices and a line typed as its answer; a typed question, one a step's
// agent asks or a human step's with input, draws its kind's control, as
// ask.go says. A failure question is the failure pane's, which the box
// draws instead.
func init() {
	panes.Register(PaneDef{Name: "requests", Place: PlaceDock,
		Opens: func(st *State) bool { return len(st.Run.Requests) > 0 },
		New:   func() Pane { return newRequestsPane() }})
}

// startLabel and cancelLabel are the inputs form's buttons.
const (
	startLabel  = "Start the run now?"
	cancelLabel = "Cancel"
)

// requestSentMsg says how appending the reply id, to the request req, went.
type requestSentMsg struct {
	req, id string
	err     error
}

type requestsPane struct {
	// forms are the inputs being typed, and lists the choice lists, by
	// request id, so a repaint, a revised question or a move to another
	// request keeps them.
	forms map[string]*requestForm
	lists map[string]*choiceList
	// confirms are the confirmations being answered, by request id.
	confirms map[string]*confirmState
	// asks are the typed questions being answered, by request id.
	asks map[string]*agentAsk
	// offer is the offer to update the files being answered.
	offer *migrateState
	// sent is the id of the latest reply to each request, and said what
	// came of it that the request does not show: a refusal, or why it
	// could not be appended.
	sent map[string]string
	said map[string]string
	// noted is what came of the latest open or copy of a sign-in form's
	// link, by request id.
	noted map[string]string
	// cancel, unless empty, is what the choice that cancels a sign-in form
	// says, on a screen that shows no run.
	cancel string
	// focusLine is the line of the body the field being typed starts on,
	// which a body cut to the box's height keeps in sight.
	focusLine int
}

func newRequestsPane() *requestsPane {
	return &requestsPane{forms: map[string]*requestForm{}, lists: map[string]*choiceList{}, confirms: map[string]*confirmState{}, asks: map[string]*agentAsk{}, sent: map[string]string{}, said: map[string]string{}, noted: map[string]string{}}
}

// requestForm is what a person types for the inputs form: a field per
// input, and the buttons after them. at is the field the keys go to,
// len(fields) the Start button and len(fields)+1 the Cancel button.
type requestForm struct {
	fields []*inputField
	at     int
	// bad are the errors the typed text gave before it was sent, by field,
	// and refocused the reply whose errors from the run last moved the
	// focus.
	bad       map[string]string
	refocused string
}

// inputField is one input of the form: picked from its values, or typed in
// a textarea for a string, an array and an object, and a textinput for any
// other schema.
type inputField struct {
	f      events.Field
	schema *schema.Schema
	area   *textarea.Model
	line   *textinput.Model
	// values are what a picked input is picked from, and pick the one
	// picked, -1 for none.
	values []string
	pick   int
}

func newTextarea() textarea.Model {
	t := textarea.New()
	t.ShowLineNumbers = false
	t.Prompt = "│ "
	t.SetHeight(1)
	t.CharLimit = 0
	t.Placeholder = ""
	t.Cursor.SetMode(cursor.CursorStatic)
	// Enter, Up and Down move between the fields; these add a line.
	t.KeyMap.InsertNewline = key.NewBinding(key.WithKeys("alt+enter", "ctrl+j"))
	t.KeyMap.LineNext = key.NewBinding(key.WithDisabled())
	t.KeyMap.LinePrevious = key.NewBinding(key.WithDisabled())
	return t
}

func newField(f events.Field) *inputField {
	in := &inputField{f: f, schema: confirm.FieldSchema(f.Schema), pick: -1}
	def := ""
	if f.Default != nil {
		def = confirm.ValueText(f.Default)
	}
	values, enum := in.schema.Values()
	switch kind := in.schema.Kind(); {
	case enum:
		for _, v := range values {
			in.values = append(in.values, confirm.ValueText(v))
		}
	case kind == schema.KindBoolean:
		in.values = []string{"true", "false"}
	case kind == schema.KindString, kind == schema.KindArray, kind == schema.KindObject:
		t := newTextarea()
		t.Placeholder = def
		in.area = &t
	default:
		t := textinput.New()
		t.Prompt = "> "
		t.Placeholder = def
		t.Cursor.SetMode(cursor.CursorStatic)
		in.line = &t
	}
	return in
}

// picked says the input is picked from values, not typed.
func (in *inputField) picked() bool { return in.values != nil }

func (in *inputField) value() string {
	switch {
	case in.picked():
		if in.pick < 0 {
			return ""
		}
		return in.values[in.pick]
	case in.area != nil:
		return in.area.Value()
	}
	return in.line.Value()
}

func (in *inputField) focus(on bool) tea.Cmd {
	switch {
	case in.picked():
	case in.area != nil && on:
		return in.area.Focus()
	case in.area != nil:
		in.area.Blur()
	case on:
		return in.line.Focus()
	default:
		in.line.Blur()
	}
	return nil
}

func (in *inputField) update(msg tea.KeyMsg) tea.Cmd {
	var cmd tea.Cmd
	switch {
	case in.picked():
		switch msg.String() {
		case "right", " ":
			in.pick = (in.pick + 1) % len(in.values)
		case "left":
			in.pick = (max(in.pick, 0) + len(in.values) - 1) % len(in.values)
		}
	case in.area != nil:
		*in.area, cmd = in.area.Update(msg)
		in.area.SetHeight(min(max(in.area.LineCount(), 1), 5))
	default:
		*in.line, cmd = in.line.Update(msg)
	}
	return cmd
}

func (in *inputField) view(width int, on bool) string {
	switch {
	case in.picked():
		row := "  "
		for i, v := range in.values {
			if i == in.pick {
				row += choiceOn.Render(" "+v+" ") + " "
			} else {
				row += faint.Render(" "+v+" ") + " "
			}
		}
		if on {
			row += faint.Render(" ←/→ picks")
		}
		return row
	case in.area != nil:
		in.area.SetWidth(max(width-2, 10))
		return in.area.View()
	}
	in.line.Width = max(width-4, 10)
	return in.line.View()
}

// form is the form of r, made when r is first shown and made again when
// the inputs it asks for change.
func (p *requestsPane) form(r *runmodel.Request) *requestForm {
	f := p.forms[r.ID]
	if f != nil && !sameFields(f.fields, r.Fields) {
		f = nil
	}
	if f == nil {
		f = &requestForm{bad: map[string]string{}}
		for _, field := range r.Fields {
			f.fields = append(f.fields, newField(field))
		}
		if len(f.fields) > 0 {
			f.fields[0].focus(true)
		}
		p.forms[r.ID] = f
	}
	return f
}

func sameFields(have []*inputField, want []events.Field) bool {
	return slices.EqualFunc(have, want, func(in *inputField, f events.Field) bool {
		return in.f.Name == f.Name && reflect.DeepEqual(in.f.Schema, f.Schema)
	})
}

// to moves the keys to the field i, or Start for len(fields) and Cancel for
// len(fields)+1.
func (f *requestForm) to(i int) tea.Cmd {
	i = min(max(i, 0), f.cancelAt())
	if i == f.at {
		return nil
	}
	if f.at < len(f.fields) {
		f.fields[f.at].focus(false)
	}
	f.at = i
	if i < len(f.fields) {
		return f.fields[i].focus(true)
	}
	return nil
}

// startAt and cancelAt are where the keys are on Start and on Cancel.
func (f *requestForm) startAt() int  { return len(f.fields) }
func (f *requestForm) cancelAt() int { return len(f.fields) + 1 }

// typing says the keys go to a field's text.
func (f *requestForm) typing() bool { return f.at < len(f.fields) && !f.fields[f.at].picked() }

// list is the choice list of r, revised when its choices change: a
// question's choices and a line to type an answer on, a checkpoint's
// continue or start over, a proceed's proceed or stop.
func (p *requestsPane) list(r *runmodel.Request) *choiceList {
	var choices []choice
	switch {
	case isCommand(r):
		choices = commandChoices(r)
	case r.Kind == runmodel.KindQuestion:
		for _, c := range r.Choices {
			choices = append(choices, choice{label: c})
		}
		typed := "Type an answer…"
		if len(r.Choices) > 0 {
			typed = "Type another answer…"
		}
		choices = append(choices, choice{label: typed, text: true})
	case r.Kind == runmodel.KindCheckpoint:
		choices = []choice{{label: "Continue from the checkpoint"}, {label: "Start over"}}
	case r.Kind == runmodel.KindProceed:
		choices = []choice{{label: "Proceed"}, {label: "Stop"}}
	}
	l := p.lists[r.ID]
	if l == nil {
		l = newChoiceList(choices)
		p.lists[r.ID] = l
	}
	l.revise(choices)
	return l
}

// isCommand says r is the operator's question of a command it asks a
// person to run.
func isCommand(r *runmodel.Request) bool {
	return r.Kind == runmodel.KindQuestion && r.About == events.AboutOperatorCommand
}

// commandActions are the answers to a command's question, in the order of
// commandChoices.
var commandActions = []string{"run", "run_edited", "decline"}

// commandChoices are the choices of r, a command's question: run it, edit
// it on a line that starts with the command, or decline.
func commandChoices(r *runmodel.Request) []choice {
	command := ""
	if r.Command != nil {
		command = r.Command.Run
	}
	return []choice{
		{label: "Run it"},
		{label: "Run an edited command…", text: true, fill: command, prompt: "Edit the command, then Enter runs yours in its place."},
		{label: "Decline"},
	}
}

// isFailure says r is a failed step's question, the failure pane's.
func isFailure(r *runmodel.Request) bool { return r.Kind == runmodel.KindQuestion && r.Failure != nil }

// current is the request the box shows: the one it asks, else the first.
func current(st *State) *runmodel.Request {
	if r := st.Run.Request(st.Asking); r != nil {
		return r
	}
	if len(st.Run.Requests) == 0 {
		return nil
	}
	return st.Run.Requests[0]
}

func (p *requestsPane) Update(msg tea.Msg, st *State) tea.Cmd {
	if m, ok := msg.(authorizeOpened); ok {
		p.opened(m)
		return nil
	}
	if m, ok := msg.(authorizeReturned); ok {
		return p.returned(m)
	}
	if m, ok := msg.(requestSentMsg); ok {
		if m.err != nil && p.sent[m.req] == m.id {
			p.said[m.req] = "The reply was not sent: " + m.err.Error()
		}
		return nil
	}
	p.settle(st.Run)
	return nil
}

// boxTyping says the box takes text: a field of the form, or the line of
// a typed answer.
func (p *requestsPane) boxTyping(st *State) bool {
	r := current(st)
	switch {
	case r == nil, isFailure(r), r.Kind == runmodel.KindMigrate:
		return false
	case r.Kind == runmodel.KindAuthorize:
		return p.authList(r).typing
	case r.Kind == runmodel.KindConfirm:
		return p.confirmOf(r).typing()
	case r.Kind == runmodel.KindInputs:
		return p.form(r).typing()
	case isTyped(r):
		return p.askOf(r).typing()
	}
	return p.list(r).typing
}

// boxKey takes a key while the box shows a request of this pane's. back
// says Esc left it, to be answered later.
func (p *requestsPane) boxKey(k tea.KeyMsg, st *State) (tea.Cmd, bool) {
	r := current(st)
	if r == nil || isFailure(r) {
		return nil, k.Type == tea.KeyEsc
	}
	if r.Kind == runmodel.KindMigrate {
		return p.migrateKey(k, r, st)
	}
	if r.Kind == runmodel.KindAuthorize {
		return p.authorizeKey(k, r, func(c events.AuthorizeChoice) tea.Cmd {
			return p.send(st, r, func(m events.ReplyMeta) any { return events.AuthorizeReply{ReplyMeta: m, Authorize: &c} })
		})
	}
	if r.Kind == runmodel.KindConfirm {
		return p.confirmKey(k, r, st)
	}
	if r.Kind == runmodel.KindInputs {
		return p.formKey(k, r, st)
	}
	if isTyped(r) {
		return p.agentKey(k, r, st)
	}
	move, cmd := p.list(r).key(k)
	switch {
	case move.back:
		return nil, true
	case move.pick < 0:
		return cmd, false
	}
	switch r.Kind {
	case runmodel.KindQuestion:
		if isCommand(r) {
			action, text := commandActions[move.pick], move.text
			return p.send(st, r, func(m events.ReplyMeta) any {
				return events.AnswerReply{ReplyMeta: m, Answer: r.ID, Action: action, Text: text}
			}), false
		}
		if move.pick < len(r.Choices) {
			action := r.Choices[move.pick]
			return p.send(st, r, func(m events.ReplyMeta) any { return events.AnswerReply{ReplyMeta: m, Answer: r.ID, Action: action} }), false
		}
		text := move.text
		return p.send(st, r, func(m events.ReplyMeta) any { return events.AnswerReply{ReplyMeta: m, Answer: r.ID, Text: text} }), false
	case runmodel.KindCheckpoint, runmodel.KindProceed:
		yes := move.pick == 0
		return p.send(st, r, func(m events.ReplyMeta) any {
			return events.ContinueReply{ReplyMeta: m, Continue: &yes, Question: r.Kind}
		}), false
	}
	return nil, false
}

// formKey takes a key of the inputs form: Enter moves to the next field,
// sends the form from Start and declines it from Cancel, Tab and Down move
// on, Shift-Tab and Up back, and the rest go to the field.
func (p *requestsPane) formKey(k tea.KeyMsg, r *runmodel.Request, st *State) (tea.Cmd, bool) {
	f := p.form(r)
	switch k.String() {
	case "esc":
		return nil, true
	case "enter":
		switch f.at {
		case f.startAt():
			return p.sendInputs(r, st), false
		case f.cancelAt():
			return p.send(st, r, func(m events.ReplyMeta) any { return events.InputsReply{ReplyMeta: m, Cancel: true} }), false
		}
		return f.to(f.at + 1), false
	case "tab", "down":
		return f.to(f.at + 1), false
	case "shift+tab", "up":
		return f.to(f.at - 1), false
	}
	if f.at >= f.startAt() {
		return nil, false
	}
	in := f.fields[f.at]
	delete(f.bad, in.f.Name)
	return in.update(k), false
}

// settle forgets what was typed and sent for each request that closed,
// keeps each refusal of the latest reply to each that is open that the
// request does not draw itself, and moves the keys of
// the inputs form, or of a form question, to the first field the run's
// answer to it found wrong.
func (p *requestsPane) settle(run *runmodel.Run) {
	for id := range p.forms {
		if run.Request(id) == nil {
			delete(p.forms, id)
		}
	}
	p.settleConfirm(run)
	p.settleOffer(run)
	p.settleAsks(run)
	for id := range p.lists {
		if run.Request(id) == nil {
			delete(p.lists, id)
			delete(p.noted, id)
		}
	}
	for id := range p.sent {
		if run.Request(id) == nil {
			delete(p.sent, id)
			delete(p.said, id)
		}
	}
	// The run's own errors are those the model put on no request, as a
	// refusal that names no field: a typed question draws only the errors
	// on it, so each of these shows here, beside any it draws.
	for req, id := range p.sent {
		var why []string
		for _, e := range run.Errors {
			if e.Reply == id {
				why = append(why, requestRefusal(e))
			}
		}
		if len(why) > 0 {
			p.said[req] = strings.Join(why, "\n")
		}
	}
	for _, r := range run.Requests {
		id := p.sent[r.ID]
		switch {
		case id == "":
		case r.Kind == runmodel.KindInputs:
			f := p.form(r)
			if i := refusedAt(r, id, "", f.fields); f.refocused != id && i >= 0 {
				f.refocused = id
				f.to(i)
			}
		case isTyped(r):
			// The run names a form question's field values.<name>.
			a := p.askOf(r)
			if i := refusedAt(r, id, "values.", a.inputs()); a.refocused != id && i >= 0 {
				a.refocused = id
				a.to(i)
			}
		}
	}
}

// refusedAt is the first of the fields the run refused in its reply id,
// each named prefix and the field's name, or -1 for none.
func refusedAt(r *runmodel.Request, id, prefix string, fields []*inputField) int {
	return slices.IndexFunc(fields, func(in *inputField) bool {
		return slices.ContainsFunc(r.Errors, func(e events.Error) bool { return e.Reply == id && e.Field == prefix+in.f.Name })
	})
}

// requestRefusal says why the run refused a reply.
func requestRefusal(e events.Error) string {
	why := e.Message
	if why == "" {
		why = e.Error
	}
	switch e.Error {
	case events.NotWaiting:
		return "The run no longer waits for this: " + why
	case events.BadInput:
		if e.Field != "" {
			why = e.Field + ": " + why
		}
	}
	return "The run refused the reply: " + why
}

// sendInputs sends the inputs form, each field's text turned into its
// value as the page does: an empty field is left out, so the command
// line's value or the default holds. A field whose text does not convert
// keeps the form, with its error under it and the keys on the first such
// field.
func (p *requestsPane) sendInputs(r *runmodel.Request, st *State) tea.Cmd {
	f := p.form(r)
	texts := make([]fieldText, len(f.fields))
	for i, in := range f.fields {
		texts[i] = fieldText{name: in.f.Name, text: in.value(), value: func(text string) (any, error) {
			return in.schema.FromText(strings.TrimSpace(text))
		}}
	}
	values, first, bad := formValues(texts)
	f.bad = bad
	if first >= 0 {
		return f.to(first)
	}
	return p.send(st, r, func(m events.ReplyMeta) any { return events.InputsReply{ReplyMeta: m, Inputs: values} })
}

// send appends the reply reply makes, with a fresh id, to the run's
// replies, for the request r.
func (p *requestsPane) send(st *State, r *runmodel.Request, reply func(events.ReplyMeta) any) tea.Cmd {
	id := attach.NewID()
	delete(p.said, r.ID)
	if st.Reader == nil {
		p.said[r.ID] = "The reply was not sent: the screen has not attached to the run yet."
		return nil
	}
	b, err := json.Marshal(reply(events.ReplyMeta{ID: id}))
	if err != nil {
		p.said[r.ID] = "The reply was not sent: " + err.Error()
		return nil
	}
	p.sent[r.ID] = id
	dir, req := st.Reader.Dir(), r.ID
	return func() tea.Msg { return requestSentMsg{req: req, id: id, err: appendReply(dir, b)} }
}

var (
	askStyle   = lipgloss.NewStyle().Bold(true).Foreground(warnColor)
	errStyle   = lipgloss.NewStyle().Foreground(badColor)
	labelStyle = lipgloss.NewStyle().Bold(true)
)

func (p *requestsPane) View(st *State, width, height int) string {
	r := current(st)
	if r == nil {
		return ""
	}
	lines := p.head(st, width)
	return strings.Join(append(lines, p.body(st, r, width, height-len(lines))...), "\n")
}

// head names the request the box shows, or every request that waits, the
// one shown marked, when several do.
func (p *requestsPane) head(st *State, width int) []string {
	r := current(st)
	if r == nil {
		return nil
	}
	run := st.Run
	if len(run.Requests) == 1 {
		return []string{askStyle.Render(requestTitle(r))}
	}
	lines := []string{askStyle.Render(fmt.Sprintf("%d requests wait", len(run.Requests))) + faint.Render(" · ctrl+n shows the next")}
	for _, o := range run.Requests {
		line := "  " + requestTitle(o)
		if o.ID == r.ID {
			line = "> " + requestTitle(o)
			line = titleStyle.Render(lipgloss.NewStyle().MaxWidth(width).Render(line))
		}
		lines = append(lines, line)
	}
	return lines
}

// body is what the request r shows under its title, with what came of
// its latest reply, in at most height lines: a body cut to them keeps the
// field being typed.
func (p *requestsPane) body(st *State, r *runmodel.Request, width, height int) []string {
	p.focusLine = 0
	focused := st.Focus == "requests"
	var tail []string
	if said := p.said[r.ID]; said != "" {
		// One line of the tail for each reason, so the height counts them.
		tail = append(tail, "")
		for _, why := range strings.Split(said, "\n") {
			tail = append(tail, errStyle.Render(why))
		}
	} else if _, sent := p.sent[r.ID]; sent && !p.answered(r) {
		tail = append(tail, "", faint.Render("Sent."))
	}
	var body []string
	switch {
	case r.Kind == runmodel.KindMigrate:
		body = p.migrateBody(r, width, max(height-len(tail), 1))
	case r.Kind == runmodel.KindAuthorize:
		body = p.authorizeBody(r, width, focused)
	case r.Kind == runmodel.KindConfirm:
		body = p.confirmBody(r, width, focused)
	case r.Kind == runmodel.KindInputs:
		body = p.inputsBody(r, width, focused)
	case isFailure(r):
		why := r.Failure.Error
		if why == "" {
			why = "The step left no error."
		}
		body = []string{why}
	case isTyped(r):
		body = p.agentBody(r, width, focused)
	case r.Kind == runmodel.KindQuestion:
		body = append([]string{Markdown(r.Ask, width), ""}, p.list(r).view(width, focused)...)
	case r.Kind == runmodel.KindCheckpoint:
		when := "at an unknown time"
		if r.Saved != nil {
			when = r.Saved.Local().Format("2006-01-02 15:04:05")
		}
		done := "No step had finished."
		if len(r.Finished) > 0 {
			done = "Finished: " + strings.Join(r.Finished, ", ") + "."
		}
		body = append([]string{"A checkpoint is in " + r.Dir + ".", "It was saved " + when + ". " + done, ""}, p.list(r).view(width, focused)...)
	case r.Kind == runmodel.KindProceed:
		body = append([]string{"The checkpoint in " + r.Dir + " does not match the looprail:", r.Why,
			"Finished steps are not run again, even if they changed.", ""}, p.list(r).view(width, focused)...)
	default:
		body = []string{"The run asks something this screen cannot answer."}
	}
	body = strings.Split(strings.Join(body, "\n"), "\n")
	if room := height - len(tail); room > 0 && len(body) > room {
		from := min(max(p.focusLine-1, 0), len(body)-room)
		body = body[from : from+room]
	}
	return append(body, tail...)
}

// answered says the request carries errors of its latest reply.
func (p *requestsPane) answered(r *runmodel.Request) bool {
	return slices.ContainsFunc(r.Errors, func(e events.Error) bool { return e.Reply == p.sent[r.ID] })
}

// requestTitle is one line that names a request.
func requestTitle(r *runmodel.Request) string {
	switch {
	case r.Kind == runmodel.KindMigrate:
		return "Update the looprail before it runs"
	case r.Kind == runmodel.KindConfirm:
		return "Review the run before it starts"
	case r.Kind == runmodel.KindInputs:
		return "The run needs its inputs"
	case r.Kind == runmodel.KindCheckpoint:
		return "Continue from the checkpoint?"
	case r.Kind == runmodel.KindProceed:
		return "The checkpoint does not match the looprail"
	case r.Kind == runmodel.KindAuthorize:
		return authorizeTitle(r)
	case isFailure(r):
		return "Step " + requestStep(r) + " failed"
	case r.About == events.AboutOperatorQueue:
		return "The run ended: finish the operator's queued turns?"
	case isCommand(r):
		return "The operator asks you to run a command"
	}
	return "Step " + requestStep(r) + " asks"
}

func requestStep(r *runmodel.Request) string {
	if r.Item != nil {
		return fmt.Sprintf("%s[%d]", r.Step, *r.Item)
	}
	return r.Step
}

func (p *requestsPane) inputsBody(r *runmodel.Request, width int, focused bool) []string {
	f := p.form(r)
	runErrs := map[string]string{}
	for _, e := range r.Errors {
		runErrs[e.Field] = e.Message
	}
	head := func(i int) (string, bool) {
		in := f.fields[i].f
		return in.Name, in.Default == nil
	}
	lines := p.fieldLines(f.fields, head, f.at, f.bad, runErrs, width, focused)
	if focused && f.at >= f.startAt() {
		p.focusLine = len(lines)
	}
	button := func(at int, label string) string {
		if f.at == at && focused {
			return choiceMark.Render("▸") + " " + choiceOn.Render("[ "+label+" ]")
		}
		return "  " + labelStyle.Render("[ "+label+" ]")
	}
	return append(lines, "", button(f.startAt(), startLabel)+"  "+button(f.cancelAt(), cancelLabel))
}

// fieldLines draws the fields of the inputs form or of a form question:
// each with its label, its type and bounds, required when it is, its
// description and its control, with the error of the text typed in it, or
// else the run's, under it. head is the label field i shows and whether it
// is required, at is the field the keys are on, and bad and runErrs are
// the errors by field.
func (p *requestsPane) fieldLines(fields []*inputField, head func(i int) (string, bool), at int, bad, runErrs map[string]string, width int, focused bool) []string {
	var lines []string
	for i, in := range fields {
		on := i == at && focused
		name, required := head(i)
		label := labelStyle.Render(name) + " " + faint.Render(describeField(in.f))
		if required {
			label += " " + askStyle.Render("required")
		}
		if on {
			p.focusLine = len(lines)
			label = choiceMark.Render("▸") + " " + label
		} else {
			label = "  " + label
		}
		lines = append(lines, label)
		if in.f.Description != "" {
			lines = append(lines, faint.Render("  "+in.f.Description))
		}
		lines = append(lines, strings.Split(in.view(width, on), "\n")...)
		if msg := cmp.Or(bad[in.f.Name], runErrs[in.f.Name]); msg != "" {
			lines = append(lines, errStyle.Render("  ! "+msg))
		}
	}
	return lines
}

// describeField is an input's type and bounds, as the form shows them.
func describeField(f events.Field) string {
	line := confirm.FieldSchema(f.Schema).Describe()
	if f.Default != nil {
		line += ", default " + confirm.ValueText(f.Default)
	}
	return line
}

// boxHints are the keys the footer names while the box shows a request of
// this pane's.
func (p *requestsPane) boxHints(st *State) []string {
	r := current(st)
	if r == nil {
		return nil
	}
	if r.Kind == runmodel.KindMigrate {
		return p.migrateHints(r)
	}
	if r.Kind == runmodel.KindConfirm {
		return p.confirmHints(r)
	}
	if r.Kind == runmodel.KindAuthorize {
		return listHints(p.authList(r))
	}
	if isTyped(r) {
		return p.agentHints(r)
	}
	if r.Kind != runmodel.KindInputs {
		return listHints(p.list(r))
	}
	f := p.form(r)
	switch f.at {
	case f.startAt():
		return []string{"enter starts the run", "esc answer later", "↑/↓ fields"}
	case f.cancelAt():
		return []string{"enter cancels the run", "esc answer later", "↑/↓ fields"}
	}
	hints := []string{"enter next field", "esc answer later"}
	switch in := f.fields[f.at]; {
	case in.picked():
		hints = append(hints, "←/→ pick")
	case in.area != nil:
		hints = append(hints, "alt+enter new line")
	}
	return append(hints, "↑/↓ fields")
}

// listHints are the keys of a choice list, the ones that matter most
// first, as the footer drops the last that do not fit.
func listHints(l *choiceList) []string {
	if l.typing {
		return []string{"enter sends it", "esc back to the choices"}
	}
	return []string{"↑/↓ choose", "enter confirms", "esc answer later", "1-9 picks"}
}

// waitList lists the wait steps, and items, waiting on their condition at
// now, apart from what the run asks a person, as no answer ends a wait:
// each with what it waits for, its condition, since when and how long it
// has waited, and its facts.
func waitList(run *runmodel.Run, now time.Time, width int) []string {
	if len(run.Waits) == 0 {
		return nil
	}
	head := "1 step waits on its condition"
	if n := len(run.Waits); n > 1 {
		head = fmt.Sprintf("%d steps wait on their condition", n)
	}
	out := []string{pillStyles[runmodel.Waiting].Render(head) + faint.Render(" · no answer ends a wait")}
	for _, w := range run.Waits {
		out = append(out, "  "+titleStyle.Render(attach.SignalPlace(w.Step, w.Item))+"  waiting for: "+w.Description)
		parts := []string{"until." + w.Until}
		if w.Since != nil {
			parts = append(parts, "since "+w.Since.Local().Format("15:04"), "waited "+runmodel.WaitTime(w.Waited(now)))
		}
		for _, l := range wrapIndented(strings.Join(append(parts, w.Facts(now)...), " · "), "    ", width) {
			out = append(out, faint.Render(l))
		}
	}
	return out
}
