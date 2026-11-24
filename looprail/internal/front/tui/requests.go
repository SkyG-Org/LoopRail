package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// The requests pane is the page's requests: what the run waits for a
// person to answer. It opens across the bottom while one waits, as the old
// TUI's prompt did, and lists them when several do. The inputs form takes a value per field; a question of a human step
// takes one of its choices by its number, or a text answer; a checkpoint,
// or a proceed, takes continue or not. A failure question is the failure
// pane's: this pane lists it and opens its step there.
var requestKeys = struct {
	Send, Down, Up, Open, Back, Next, Prev, Choose, Continue, Over key.Binding
}{
	// Most terminals send Ctrl-Enter as Ctrl-J; Ctrl-S is for those that
	// send it as Enter.
	Send: key.NewBinding(key.WithKeys("ctrl+j", "ctrl+s"), key.WithHelp("ctrl+enter", "send")),
	Down: key.NewBinding(key.WithKeys("j", "down"), key.WithHelp("j/k", "choose a request")),
	Up:   key.NewBinding(key.WithKeys("k", "up")),
	Open: key.NewBinding(key.WithKeys("enter", "a"), key.WithHelp("enter", "answer")),
	Back: key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
	Next: key.NewBinding(key.WithKeys("ctrl+n")),
	Prev: key.NewBinding(key.WithKeys("ctrl+p")),
	// The body of each request names the keys it takes, which the help
	// line leaves out.
	Choose:   key.NewBinding(key.WithKeys("1", "2", "3", "4", "5", "6", "7", "8", "9")),
	Continue: key.NewBinding(key.WithKeys("c")),
	Over:     key.NewBinding(key.WithKeys("s")),
}

func init() {
	k := requestKeys
	panes.Register(PaneDef{Name: "requests", Place: PlaceFooter,
		Keys:  []key.Binding{k.Send, k.Down, k.Up, k.Open, k.Back, k.Next, k.Prev, k.Choose, k.Continue, k.Over},
		Opens: func(st *State) bool { return len(st.Run.Requests) > 0 },
		New:   func() Pane { return newRequestsPane() }})
}

// sentMsg says how appending the reply id, to the request req, went.
type sentMsg struct {
	req, id string
	err     error
}

type requestsPane struct {
	// at is the id of the selected request, and typing says the keys go
	// to its text: the inputs form's fields, or a question's answer.
	at     string
	typing bool
	// forms are the inputs and answers being typed, by request id, so a
	// repaint, a revised question or a move to another request keeps them.
	forms map[string]*requestForm
	// sent is the id of the latest reply to each request, and said what
	// came of it that the request does not show: a refusal, or why it
	// could not be appended.
	sent map[string]string
	said map[string]string
	// focusLine is the line of the body the field being typed starts on,
	// which a body cut to the pane's height keeps in sight.
	focusLine int
}

func newRequestsPane() *requestsPane {
	return &requestsPane{forms: map[string]*requestForm{}, sent: map[string]string{}, said: map[string]string{}}
}

// requestForm is what a person types for one request: a field per input
// of the inputs form, or the one answer of a question.
type requestForm struct {
	fields []*inputField
	at     int
	answer textarea.Model
	// bad are the errors the typed text gave before it was sent, by field.
	bad map[string]string
}

// inputField is one input of the form, typed in a textarea for a string
// and a textinput for any other type.
type inputField struct {
	f    events.Field
	area *textarea.Model
	line *textinput.Model
}

func newTextarea() textarea.Model {
	t := textarea.New()
	t.ShowLineNumbers = false
	t.Prompt = "│ "
	t.SetHeight(3)
	t.CharLimit = 0
	t.Placeholder = ""
	// The pane's keys move between fields; Enter stays a new line.
	t.KeyMap.LineNext = key.NewBinding(key.WithKeys("down"))
	t.KeyMap.LinePrevious = key.NewBinding(key.WithKeys("up"))
	return t
}

func newField(f events.Field) *inputField {
	in := &inputField{f: f}
	def := ""
	if f.Default != nil {
		def = fmt.Sprint(f.Default)
	}
	if f.Type == "string" {
		t := newTextarea()
		t.Placeholder = def
		in.area = &t
		return in
	}
	t := textinput.New()
	t.Prompt = "> "
	t.Placeholder = def
	in.line = &t
	return in
}

func (in *inputField) value() string {
	if in.area != nil {
		return in.area.Value()
	}
	return in.line.Value()
}

func (in *inputField) focus(on bool) tea.Cmd {
	switch {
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

func (in *inputField) update(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	if in.area != nil {
		*in.area, cmd = in.area.Update(msg)
	} else {
		*in.line, cmd = in.line.Update(msg)
	}
	return cmd
}

func (in *inputField) view(width int) string {
	if in.area != nil {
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
	if f != nil && r.Kind == runmodel.KindInputs && !sameFields(f.fields, r.Fields) {
		f = nil
	}
	if f == nil {
		f = &requestForm{answer: newTextarea(), bad: map[string]string{}}
		for _, field := range r.Fields {
			f.fields = append(f.fields, newField(field))
		}
		p.forms[r.ID] = f
	}
	return f
}

func sameFields(have []*inputField, want []events.Field) bool {
	return slices.EqualFunc(have, want, func(in *inputField, f events.Field) bool { return in.f.Name == f.Name && in.f.Type == f.Type })
}

// isFailure says r is a failed step's question, the failure pane's.
func isFailure(r *runmodel.Request) bool { return r.Kind == runmodel.KindQuestion && r.Failure != nil }

func (p *requestsPane) Update(msg tea.Msg, st *State) tea.Cmd {
	if m, ok := msg.(sentMsg); ok {
		if m.err != nil && p.sent[m.req] == m.id {
			p.said[m.req] = "The reply was not sent: " + m.err.Error()
		}
		return nil
	}
	p.settle(st.Run)
	r := p.selected(st.Run)
	k, ok := msg.(tea.KeyMsg)
	if !ok || r == nil {
		return nil
	}
	if p.typing {
		return p.typed(k, r, st)
	}
	switch {
	case key.Matches(k, requestKeys.Down), key.Matches(k, requestKeys.Up):
		p.move(st.Run, key.Matches(k, requestKeys.Down))
		return nil
	case isFailure(r):
		if key.Matches(k, requestKeys.Open) {
			st.Open(r.Path)
		}
		return nil
	}
	switch r.Kind {
	case runmodel.KindInputs:
		switch {
		case key.Matches(k, requestKeys.Send):
			return p.sendInputs(r, st)
		case key.Matches(k, requestKeys.Open):
			return p.startTyping(r)
		}
	case runmodel.KindQuestion:
		switch {
		case key.Matches(k, requestKeys.Choose):
			n, _ := strconv.Atoi(k.String())
			if n >= 1 && n <= len(r.Choices) {
				return p.send(st, r, func(m events.ReplyMeta) any {
					return events.AnswerReply{ReplyMeta: m, Answer: r.ID, Action: r.Choices[n-1]}
				})
			}
		case key.Matches(k, requestKeys.Open):
			return p.startTyping(r)
		}
	case runmodel.KindCheckpoint, runmodel.KindProceed:
		yes := key.Matches(k, requestKeys.Continue)
		if yes || key.Matches(k, requestKeys.Over) {
			return p.send(st, r, func(m events.ReplyMeta) any { return events.ContinueReply{ReplyMeta: m, Continue: &yes} })
		}
	}
	return nil
}

// typed takes a key while the keys go to r's text.
func (p *requestsPane) typed(k tea.KeyMsg, r *runmodel.Request, st *State) tea.Cmd {
	f := p.form(r)
	if key.Matches(k, requestKeys.Back) {
		p.stopTyping(r)
		return nil
	}
	if r.Kind == runmodel.KindQuestion {
		if key.Matches(k, requestKeys.Send) {
			text := strings.TrimSpace(f.answer.Value())
			if text == "" {
				p.said[r.ID] = "Type an answer first, or choose one by its number."
				return nil
			}
			return p.send(st, r, func(m events.ReplyMeta) any { return events.AnswerReply{ReplyMeta: m, Answer: r.ID, Text: text} })
		}
		var cmd tea.Cmd
		f.answer, cmd = f.answer.Update(k)
		return cmd
	}
	if len(f.fields) == 0 {
		p.typing = false
		return nil
	}
	field := f.fields[f.at]
	onLine := field.line != nil
	switch {
	case key.Matches(k, requestKeys.Send):
		return p.sendInputs(r, st)
	case key.Matches(k, requestKeys.Next), onLine && (k.Type == tea.KeyEnter || k.Type == tea.KeyDown):
		return f.move(1)
	case key.Matches(k, requestKeys.Prev), onLine && k.Type == tea.KeyUp:
		return f.move(-1)
	}
	return field.update(k)
}

func (f *requestForm) move(by int) tea.Cmd {
	next := min(max(f.at+by, 0), len(f.fields)-1)
	if next == f.at {
		return nil
	}
	f.fields[f.at].focus(false)
	f.at = next
	return f.fields[f.at].focus(true)
}

func (p *requestsPane) startTyping(r *runmodel.Request) tea.Cmd {
	f := p.form(r)
	p.typing = true
	if r.Kind == runmodel.KindInputs {
		if len(f.fields) == 0 {
			p.typing = false
			return nil
		}
		return f.fields[f.at].focus(true)
	}
	return f.answer.Focus()
}

func (p *requestsPane) stopTyping(r *runmodel.Request) {
	p.typing = false
	if f := p.forms[r.ID]; f != nil {
		f.answer.Blur()
		for _, in := range f.fields {
			in.focus(false)
		}
	}
}

// selected is the selected request, the first when the one selected
// closed. Selecting the inputs form puts the keys on its first field.
func (p *requestsPane) selected(run *runmodel.Run) *runmodel.Request {
	if r := run.Request(p.at); r != nil {
		return r
	}
	p.typing = false
	if len(run.Requests) == 0 {
		p.at = ""
		return nil
	}
	r := run.Requests[0]
	p.at = r.ID
	if r.Kind == runmodel.KindInputs {
		p.startTyping(r)
	}
	return r
}

func (p *requestsPane) move(run *runmodel.Run, down bool) {
	i := slices.IndexFunc(run.Requests, func(r *runmodel.Request) bool { return r.ID == p.at })
	if down {
		i = min(i+1, len(run.Requests)-1)
	} else {
		i = max(i-1, 0)
	}
	p.at = run.Requests[i].ID
}

// settle forgets what was typed and sent for each request that closed,
// and keeps the refusal of the latest reply to each that is open.
func (p *requestsPane) settle(run *runmodel.Run) {
	for id := range p.forms {
		if run.Request(id) == nil {
			delete(p.forms, id)
		}
	}
	for id := range p.sent {
		if run.Request(id) == nil {
			delete(p.sent, id)
			delete(p.said, id)
		}
	}
	for req, id := range p.sent {
		for _, e := range run.Errors {
			if e.Reply == id {
				p.said[req] = refusal(e)
			}
		}
	}
}

// refusal says why the run refused a reply.
func refusal(e events.Error) string {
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
// keeps the form, with its error beside it.
func (p *requestsPane) sendInputs(r *runmodel.Request, st *State) tea.Cmd {
	f := p.form(r)
	values := map[string]any{}
	f.bad = map[string]string{}
	for _, in := range f.fields {
		text := strings.TrimSpace(in.value())
		if text == "" {
			continue
		}
		d := spec.Decl{Type: in.f.Type, Values: in.f.Values, Min: in.f.Min, Max: in.f.Max, MinLength: in.f.MinLength, MaxLength: in.f.MaxLength}
		v, err := d.FromText(text)
		if err != nil {
			f.bad[in.f.Name] = err.Error()
			continue
		}
		values[in.f.Name] = v
	}
	if len(f.bad) > 0 {
		return nil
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
	return func() tea.Msg { return sentMsg{req: req, id: id, err: appendReply(dir, b)} }
}

// appendReply appends reply to the replies of the run in dir with the
// function attach hands a front end: it attaches, appends, and leaves
// before reading any event, since the model the program holds shows what
// came of it. A run folder that takes no reply gives ErrNoReplies.
func appendReply(dir string, reply []byte) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a := &appender{reply: reply, cancel: cancel}
	err := attach.Attach(ctx, dir, a)
	if !a.attached {
		return err
	}
	return a.err
}

// appender is the front end appendReply attaches.
type appender struct {
	reply    []byte
	cancel   context.CancelFunc
	attached bool
	err      error
}

func (a *appender) Mode() string { return Mode }

func (a *appender) Attached(reply func([]byte) error, _ *content.Reader) {
	a.attached, a.err = true, reply(a.reply)
	a.cancel()
}

func (a *appender) Event([]byte, events.Line, error) {}

var (
	askStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("3"))
	errStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	labelStyle = lipgloss.NewStyle().Bold(true)
)

func (p *requestsPane) View(st *State, width, height int) string {
	run := st.Run
	r := run.Request(p.at)
	if r == nil && len(run.Requests) > 0 {
		r = run.Requests[0]
	}
	if r == nil {
		return ""
	}
	lines := []string{faint.Render(strings.Repeat("─", width))}
	if len(run.Requests) > 1 {
		lines = append(lines, askStyle.Render(fmt.Sprintf("%d requests wait", len(run.Requests))))
		for _, o := range run.Requests {
			line := "  " + requestTitle(o)
			if o.ID == r.ID {
				line = "> " + requestTitle(o)
				if st.Focus == "requests" && !p.typing {
					line = cursorStyle.Render(lipgloss.NewStyle().MaxWidth(width).Render(line))
				}
			}
			lines = append(lines, line)
		}
		lines = append(lines, "")
	} else {
		lines = append(lines, askStyle.Render(requestTitle(r)))
	}
	p.focusLine = 0
	body := p.body(r, width)
	var tail []string
	if said := p.said[r.ID]; said != "" {
		tail = append(tail, "", errStyle.Render(said))
	} else if _, sent := p.sent[r.ID]; sent && !p.answered(r) {
		tail = append(tail, "", faint.Render("Sent."))
	}
	if st.Focus != "requests" {
		tail = append(tail, "", faint.Render("tab to answer"))
	}
	// The pane takes at most two thirds of the screen, so the steps stay
	// in sight; a body cut to it keeps the field being typed.
	if room := max(height*2/3, 8) - len(lines) - len(tail); room > 0 && len(body) > room {
		from := min(p.focusLine, len(body)-room)
		body = body[from : from+room]
	}
	lines = append(lines, body...)
	return strings.Join(append(lines, tail...), "\n")
}

// answered says the inputs form carries errors of its latest reply.
func (p *requestsPane) answered(r *runmodel.Request) bool {
	return slices.ContainsFunc(r.Errors, func(e events.Error) bool { return e.Reply == p.sent[r.ID] })
}

// requestTitle is one line that names a request.
func requestTitle(r *runmodel.Request) string {
	switch {
	case r.Kind == runmodel.KindInputs:
		return "The run needs its inputs"
	case r.Kind == runmodel.KindCheckpoint:
		return "Continue from the checkpoint?"
	case r.Kind == runmodel.KindProceed:
		return "The checkpoint does not match the looprail"
	case isFailure(r):
		return "Step " + requestStep(r) + " failed"
	}
	return "Step " + requestStep(r) + " asks"
}

func requestStep(r *runmodel.Request) string {
	if r.Item != nil {
		return fmt.Sprintf("%s[%d]", r.Step, *r.Item)
	}
	return r.Step
}

// body is what the selected request shows under its title.
func (p *requestsPane) body(r *runmodel.Request, width int) []string {
	switch {
	case r.Kind == runmodel.KindInputs:
		return p.inputsBody(r, width)
	case isFailure(r):
		why := r.Failure.Error
		if why == "" {
			why = "The step left no error."
		}
		return []string{why, "", faint.Render("It is answered in the failure pane: enter opens it there.")}
	case r.Kind == runmodel.KindQuestion:
		return p.questionBody(r, width)
	case r.Kind == runmodel.KindCheckpoint:
		when := "at an unknown time"
		if r.Saved != nil {
			when = r.Saved.Local().Format("2006-01-02 15:04:05")
		}
		done := "No step had finished."
		if len(r.Finished) > 0 {
			done = "Finished: " + strings.Join(r.Finished, ", ") + "."
		}
		return []string{"A checkpoint is in " + r.Dir + ".", "It was saved " + when + ". " + done, "",
			faint.Render("c continue from it · s start over")}
	case r.Kind == runmodel.KindProceed:
		return []string{"The checkpoint in " + r.Dir + " does not match the looprail:", r.Why,
			"Finished steps are not run again, even if they changed.", "", faint.Render("c proceed · s stop")}
	}
	return []string{"The run asks something this screen cannot answer."}
}

func (p *requestsPane) inputsBody(r *runmodel.Request, width int) []string {
	f := p.form(r)
	runErrs := map[string]string{}
	for _, e := range r.Errors {
		runErrs[e.Field] = e.Message
	}
	var lines []string
	for i, in := range f.fields {
		label := labelStyle.Render(in.f.Name) + " " + faint.Render(describeField(in.f))
		if in.f.Default == nil {
			label += " " + askStyle.Render("required")
		}
		if i == f.at && p.typing {
			p.focusLine = len(lines)
			label = "▸ " + label
		} else {
			label = "  " + label
		}
		lines = append(lines, label)
		if in.f.Description != "" {
			lines = append(lines, faint.Render("  "+in.f.Description))
		}
		lines = append(lines, strings.Split(in.view(width), "\n")...)
		msg := f.bad[in.f.Name]
		if msg == "" {
			msg = runErrs[in.f.Name]
		}
		if msg != "" {
			lines = append(lines, errStyle.Render("  ! "+msg))
		}
	}
	hint := "ctrl+enter starts the run · ctrl+n/p moves between fields"
	if !p.typing {
		hint = "enter fills the form · ctrl+enter starts the run"
	}
	return append(lines, "", faint.Render(hint))
}

// describeField is an input's type and bounds, as the form shows them.
func describeField(f events.Field) string {
	parts := []string{f.Type}
	if len(f.Values) > 0 {
		parts[0] = "one of " + strings.Join(f.Values, ", ")
	}
	if f.MinLength != nil {
		parts = append(parts, fmt.Sprintf("min_length %v", *f.MinLength))
	}
	if f.MaxLength != nil {
		parts = append(parts, fmt.Sprintf("max_length %v", *f.MaxLength))
	}
	if f.Min != nil {
		parts = append(parts, "min "+strconv.FormatFloat(*f.Min, 'f', -1, 64))
	}
	if f.Max != nil {
		parts = append(parts, "max "+strconv.FormatFloat(*f.Max, 'f', -1, 64))
	}
	if f.Default != nil {
		parts = append(parts, fmt.Sprintf("default %v", f.Default))
	}
	return strings.Join(parts, ", ")
}

func (p *requestsPane) questionBody(r *runmodel.Request, width int) []string {
	f := p.form(r)
	lines := []string{Markdown(r.Ask, width), ""}
	if len(r.Choices) > 0 {
		var keys []string
		for i, c := range r.Choices {
			if i < 9 {
				keys = append(keys, fmt.Sprintf("%d %s", i+1, c))
			}
		}
		lines = append(lines, strings.Join(keys, " · "), "")
	}
	lines = append(lines, labelStyle.Render("Your answer"))
	f.answer.SetWidth(max(width-2, 10))
	lines = append(lines, strings.Split(f.answer.View(), "\n")...)
	hint := "ctrl+enter sends it · esc goes back"
	if !p.typing {
		hint = "enter types an answer"
		if len(r.Choices) > 0 {
			hint = "a number chooses · " + hint
		}
	}
	return append(lines, "", faint.Render(hint))
}
