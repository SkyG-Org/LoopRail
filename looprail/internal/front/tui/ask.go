package tui

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/confirm"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// A typed question, one a step's agent asks or a human step's with input,
// draws the kind's own control in the requests pane: y and n for confirm,
// options for choice, which a number or Enter sends, and for multi_choice,
// which a number or Space toggles and Enter sends, the form's fields for
// form, each with its error, and a text box for text, or a kind this screen
// does not know, with the question's default filled in. Options show under
// a heading per group, ungrouped ones first and groups in the order each
// first appears, numbered across the groups, the selected ones picked, and
// the box keeps the option the keys are on in sight. The files it shows are
// listed with their label and size. An agent's question also shows the
// operator's proposal as a suggestion with its evidence: Ctrl+G lets the
// agent decide, Ctrl+O answers with the proposal, and Ctrl+L takes the path
// of a file to send with the answer. A human step's question takes none of
// the three, as its answer is its value alone, and the quit prompt stops
// the run. The text box and a field's line edit with none of the three, so
// a key meant to edit the answer never sends or leaves it.

// The keys of an agent's question, and the action that leaves its answer
// to the agent.
const (
	keyDecline  = "ctrl+g"
	keyProposal = "ctrl+o"
	keyAddFile  = "ctrl+l"
	declined    = "decline"
	sendLabel   = "Send the answer"
)

// kindHeads are the line above each kind's control, which the parity
// replay reads the kind off. A kind with none, which a newer looprail can
// ask, takes a text box under text's.
var kindHeads = map[askhuman.Kind]string{
	askhuman.KindConfirm:     "Yes or no",
	askhuman.KindChoice:      "Pick one",
	askhuman.KindMultiChoice: "Pick any",
	askhuman.KindForm:        "Fill in the form",
	askhuman.KindText:        "Your answer",
}

// isTyped says r is a typed question, which draws its kind's control: one
// a step's agent asks, or a human step's with input.
func isTyped(r *runmodel.Request) bool {
	return r != nil && r.Kind == runmodel.KindQuestion && r.Failure == nil && (r.Source == events.SourceAgent || r.QuestionKind != "")
}

// isAgent says r is a question a step's agent asks, which the agent may be
// left to decide, the operator may propose an answer to, and files may be
// sent with.
func isAgent(r *runmodel.Request) bool {
	return isTyped(r) && r.Source == events.SourceAgent
}

// agentAsk is what a person enters for a typed question: the option the
// keys are on, as its place in order, or the field, len(fields) being the
// button, the options picked, the fields, the text, and the files to send
// with the answer. order is the options' indexes in the order they show,
// and agent says an agent asks.
type agentAsk struct {
	shape  string
	q      askhuman.Request
	agent  bool
	at     int
	order  []int
	picked []bool
	fields []*askField
	text   *textarea.Model
	files  []string
	// bad are the errors the fields' text gave before it was sent, by
	// field, and refocused the reply whose errors from the run last moved
	// the keys.
	bad       map[string]string
	refocused string
	// adding says a file's path is being typed on path, and said is why
	// the last key sent nothing.
	adding bool
	path   textinput.Model
	said   string
}

// askField is one field of a form question, typed or picked as an input
// of the inputs form is, and checked with its askhuman field.
type askField struct {
	f  askhuman.Field
	in *inputField
}

// inputs are the form's fields as the inputs form holds its own.
func (a *agentAsk) inputs() []*inputField {
	out := make([]*inputField, len(a.fields))
	for i, f := range a.fields {
		out[i] = f.in
	}
	return out
}

func (a *agentAsk) kind() askhuman.Kind { return a.q.EffectiveKind() }

// askShape is what makes a typed question draw its control again when it
// changes.
func askShape(r *runmodel.Request) string {
	b, _ := json.Marshal([]any{r.Source, r.QuestionKind, r.Options, r.Schema, r.Default})
	return string(b)
}

// askOf is the control of the typed question r, made when it is first
// shown and made again when what it asks for changes.
func (p *requestsPane) askOf(r *runmodel.Request) *agentAsk {
	a := p.asks[r.ID]
	if a != nil && a.shape == askShape(r) {
		return a
	}
	a = newAgentAsk(r)
	p.asks[r.ID] = a
	return a
}

func newAgentAsk(r *runmodel.Request) *agentAsk {
	q := askhuman.Request{Kind: askhuman.Kind(r.QuestionKind), Schema: r.Schema, Default: r.Default}
	for _, o := range r.Options {
		q.Options = append(q.Options, askhuman.Option{ID: o.ID, Label: o.Label, Description: o.Description, Group: o.Group, Selected: o.Selected})
	}
	path := textinput.New()
	path.Prompt = "> "
	path.Cursor.SetMode(cursor.CursorStatic)
	a := &agentAsk{shape: askShape(r), q: q, agent: isAgent(r), order: optionOrder(r.Options), picked: make([]bool, len(r.Options)), bad: map[string]string{}, path: path}
	// The default names what starts picked, and the selected options do
	// when there is none.
	switch a.kind() {
	case askhuman.KindChoice:
		for at, i := range a.order {
			if o := r.Options[i]; r.Default == o.ID || r.Default == nil && o.Selected {
				a.at = at
			}
		}
	case askhuman.KindMultiChoice:
		list, _ := r.Default.([]any)
		for i, o := range r.Options {
			a.picked[i] = r.Default == nil && o.Selected
			for _, v := range list {
				a.picked[i] = a.picked[i] || v == o.ID
			}
		}
	case askhuman.KindForm:
		a.fields = formFields(r)
		if len(a.fields) > 0 {
			a.fields[0].in.focus(true)
		}
	default:
		// Text, and a kind this screen does not know, whose typed text the
		// run may refuse.
		t := newTextarea()
		if s, ok := r.Default.(string); ok {
			t.SetValue(s)
		}
		t.Focus()
		a.text = &t
	}
	return a
}

// optionOrder are the indexes of the options in the order they show: those
// with no group first, then each group's, the groups in the order each
// first appears.
func optionOrder(options []events.Option) []int {
	var groups []string
	byGroup := map[string][]int{}
	for i, o := range options {
		if _, seen := byGroup[o.Group]; !seen && o.Group != "" {
			groups = append(groups, o.Group)
		}
		byGroup[o.Group] = append(byGroup[o.Group], i)
	}
	order := byGroup[""]
	for _, g := range groups {
		order = append(order, byGroup[g]...)
	}
	return order
}

// formFields are the fields of a form question, each with its default, or
// the question's, filled in.
func formFields(r *runmodel.Request) []*askField {
	form, err := askhuman.ParseForm(r.Schema)
	if err != nil {
		return nil
	}
	var top struct {
		Properties map[string]map[string]any `json:"properties"`
	}
	json.Unmarshal(r.Schema, &top)
	values, _ := r.Default.(map[string]any)
	var out []*askField
	for _, f := range form.Fields {
		in := newField(events.Field{Name: f.Name, Description: f.Description, Schema: top.Properties[f.Name]})
		def := f.Default
		if v, ok := values[f.Name]; ok {
			def = v
		}
		if def != nil {
			fill(in, confirm.ValueText(def))
		}
		out = append(out, &askField{f: f, in: in})
	}
	return out
}

// fill puts text in the input, or picks it from its values.
func fill(in *inputField, text string) {
	switch {
	case in.picked():
		for i, v := range in.values {
			if v == text {
				in.pick = i
			}
		}
	case in.area != nil:
		in.area.SetValue(text)
		in.area.SetHeight(min(max(in.area.LineCount(), 1), 5))
	default:
		in.line.SetValue(text)
	}
}

// to moves the keys to the form's field i, or the button for len(fields).
func (a *agentAsk) to(i int) tea.Cmd {
	i = min(max(i, 0), len(a.fields))
	if i == a.at {
		return nil
	}
	if a.at < len(a.fields) {
		a.fields[a.at].in.focus(false)
	}
	a.at = i
	if i < len(a.fields) {
		return a.fields[i].in.focus(true)
	}
	return nil
}

// typing says the keys go to text: a file's path, the text box, or a
// typed field of the form.
func (a *agentAsk) typing() bool {
	switch {
	case a.adding, a.text != nil:
		return true
	case a.kind() == askhuman.KindForm:
		return a.at < len(a.fields) && !a.fields[a.at].in.picked()
	}
	return false
}

// agentKey takes a key while the box shows the typed question r. Only an
// agent's question takes the keys that decline, use the proposal and add a
// file; a human step's passes them to its control.
func (p *requestsPane) agentKey(k tea.KeyMsg, r *runmodel.Request, st *State) (tea.Cmd, bool) {
	a := p.askOf(r)
	s := k.String()
	if a.adding {
		switch s {
		case "esc":
			a.adding, a.said = false, ""
			a.path.Blur()
		case "enter":
			a.addFile(a.path.Value())
		default:
			var cmd tea.Cmd
			a.path, cmd = a.path.Update(k)
			return cmd, false
		}
		return nil, false
	}
	if s == "esc" {
		return nil, true
	}
	switch {
	case !a.agent:
	case s == keyDecline:
		a.said = ""
		return p.sendAgent(st, r, nil, func(m events.ReplyMeta) events.AnswerReply {
			return events.AnswerReply{ReplyMeta: m, Answer: r.ID, Action: declined}
		}), false
	case s == keyProposal:
		if r.Proposal == nil || r.Proposal.Value == nil && r.Proposal.Text == "" {
			a.said = "The operator proposes no answer."
			return nil, false
		}
		a.said = ""
		return p.sendValue(st, r, a, proposalValue(r.Proposal)), false
	case s == keyAddFile:
		a.adding, a.said = true, ""
		a.path.Reset()
		return a.path.Focus(), false
	}
	switch a.kind() {
	case askhuman.KindConfirm:
		return p.confirmKind(s, r, a, st), false
	case askhuman.KindChoice, askhuman.KindMultiChoice:
		return p.optionKey(s, r, a, st), false
	case askhuman.KindForm:
		return p.formKind(k, r, a, st), false
	}
	if s == "enter" {
		return p.sendText(st, r, a), false
	}
	var cmd tea.Cmd
	*a.text, cmd = a.text.Update(k)
	a.text.SetHeight(min(max(a.text.LineCount(), 1), 5))
	return cmd, false
}

func (p *requestsPane) confirmKind(s string, r *runmodel.Request, a *agentAsk, st *State) tea.Cmd {
	switch s {
	case "y":
		return p.sendValue(st, r, a, answer{values: true})
	case "n":
		return p.sendValue(st, r, a, answer{values: false})
	case "enter":
		if b, ok := r.Default.(bool); ok {
			return p.sendValue(st, r, a, answer{values: b})
		}
		a.said = "Press y or n."
	}
	return nil
}

// optionKey moves among the options in the order they show, picks one by
// its number or Enter for choice, and toggles one by its number or Space
// for multi_choice, which Enter sends. The numbers reach the first nine
// options, and the arrows, Home and End every one.
func (p *requestsPane) optionKey(s string, r *runmodel.Request, a *agentAsk, st *State) tea.Cmd {
	multi := a.kind() == askhuman.KindMultiChoice
	n := len(a.order)
	switch s {
	case "up", "k", "shift+tab":
		a.at = max(a.at-1, 0)
	case "down", "j", "tab":
		a.at = min(a.at+1, max(n-1, 0))
	case "home":
		a.at = 0
	case "end":
		a.at = max(n-1, 0)
	case " ":
		if multi && a.at < n {
			a.picked[a.order[a.at]] = !a.picked[a.order[a.at]]
		}
	case "enter":
		if multi {
			ids := []string{}
			for i, o := range r.Options {
				if a.picked[i] {
					ids = append(ids, o.ID)
				}
			}
			return p.sendValue(st, r, a, answer{values: ids})
		}
		if a.at < n {
			return p.sendValue(st, r, a, answer{values: r.Options[a.order[a.at]].ID})
		}
	default:
		i, err := strconv.Atoi(s)
		if err != nil || i < 1 || i > min(n, 9) {
			return nil
		}
		a.at = i - 1
		o := a.order[a.at]
		if multi {
			a.picked[o] = !a.picked[o]
			return nil
		}
		return p.sendValue(st, r, a, answer{values: r.Options[o].ID})
	}
	return nil
}

// formKind takes a key of a form question as the inputs form takes it:
// Enter moves to the next field and sends from the button.
func (p *requestsPane) formKind(k tea.KeyMsg, r *runmodel.Request, a *agentAsk, st *State) tea.Cmd {
	switch k.String() {
	case "enter":
		if a.at == len(a.fields) {
			return p.sendForm(st, r, a)
		}
		return a.to(a.at + 1)
	case "tab", "down":
		return a.to(a.at + 1)
	case "shift+tab", "up":
		return a.to(a.at - 1)
	}
	if a.at == len(a.fields) {
		return nil
	}
	f := a.fields[a.at]
	delete(a.bad, f.f.Name)
	return f.in.update(k)
}

// addFile takes the path of a file to send with the answer, once it names
// a regular file.
func (a *agentAsk) addFile(path string) {
	path = strings.TrimSpace(path)
	if path == "" {
		a.said = "Type the path of a file, or Esc to go back."
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	if info, err := os.Stat(path); err != nil || !info.Mode().IsRegular() {
		a.said = path + " is not a file."
		return
	}
	a.files = append(a.files, path)
	a.adding, a.said = false, ""
	a.path.Blur()
}

// answer is the values an answer gives, and the text beside them.
type answer struct {
	values any
	text   string
}

// proposalValue is what the operator's proposal answers with: its value,
// with its text beside it, or its text for a text question with no value.
func proposalValue(pr *events.Proposal) answer {
	if pr.Value != nil {
		return answer{values: pr.Value, text: pr.Text}
	}
	return answer{values: pr.Text}
}

// sendText sends the text box. An empty box sends the default, or nothing
// when there is none.
func (p *requestsPane) sendText(st *State, r *runmodel.Request, a *agentAsk) tea.Cmd {
	text := a.text.Value()
	if strings.TrimSpace(text) != "" {
		return p.sendValue(st, r, a, answer{values: text})
	}
	if r.Default != nil {
		return p.sendValue(st, r, a, answer{values: r.Default})
	}
	a.said = "Write an answer first."
	if a.agent {
		a.said = "Write an answer first, or " + keyDecline + " to let the agent decide."
	}
	return nil
}

// sendForm checks each field with askhuman and sends the object. A field
// that is wrong, or required and empty, keeps the form, with its error
// under it and the keys on the first such field.
func (p *requestsPane) sendForm(st *State, r *runmodel.Request, a *agentAsk) tea.Cmd {
	texts := make([]fieldText, len(a.fields))
	for i, f := range a.fields {
		texts[i] = fieldText{name: f.f.Name, text: f.in.value(), required: f.f.Required, value: f.f.FromText}
	}
	values, first, bad := formValues(texts)
	a.bad = bad
	if first >= 0 {
		return a.to(first)
	}
	a.said = ""
	return p.sendValue(st, r, a, answer{values: values})
}

// fieldText is a field of a form being sent: its name, the text typed in
// it, whether it is required, and how its text turns into its value.
type fieldText struct {
	name     string
	text     string
	required bool
	value    func(text string) (any, error)
}

// formValues turns the text of each field, of the inputs form or of a form
// question, into its value; an empty field is left out. bad are what is
// wrong with a field, by name: text that does not turn into a value, or
// none in a required field. first is the first such field, -1 for none.
func formValues(fields []fieldText) (values map[string]any, first int, bad map[string]string) {
	values, first, bad = map[string]any{}, -1, map[string]string{}
	for i, f := range fields {
		var err error
		switch {
		case strings.TrimSpace(f.text) == "":
			if f.required {
				err = errors.New("is required")
			}
		default:
			var v any
			if v, err = f.value(f.text); err == nil {
				values[f.name] = v
			}
		}
		if err != nil {
			bad[f.name] = fieldMessage(err)
			if first < 0 {
				first = i
			}
		}
	}
	return values, first, bad
}

// fieldMessage is what is wrong with a field, without its name.
func fieldMessage(err error) string {
	var fe *askhuman.FieldError
	if errors.As(err, &fe) {
		return fe.Message
	}
	return err.Error()
}

// sendValue answers r with the values in the kind's shape, the text beside
// them and the files added.
func (p *requestsPane) sendValue(st *State, r *runmodel.Request, a *agentAsk, ans answer) tea.Cmd {
	a.said = ""
	return p.sendAgent(st, r, a.files, func(m events.ReplyMeta) events.AnswerReply {
		return events.AnswerReply{ReplyMeta: m, Answer: r.ID, Values: ans.values, Text: ans.text}
	})
}

// sendAgent appends the answer reply makes to the run's replies, after it
// stores each file in the run folder, as looprail runs answer --file does, and
// gives the reply the stored paths.
func (p *requestsPane) sendAgent(st *State, r *runmodel.Request, files []string, reply func(events.ReplyMeta) events.AnswerReply) tea.Cmd {
	id := attach.NewID()
	delete(p.said, r.ID)
	if st.Reader == nil {
		p.said[r.ID] = "The reply was not sent: the screen has not attached to the run yet."
		return nil
	}
	p.sent[r.ID] = id
	dir, req := st.Reader.Dir(), r.ID
	files = append([]string(nil), files...)
	return func() tea.Msg {
		var stored []string
		undo := func() {
			for _, s := range stored {
				os.Remove(s)
			}
		}
		for _, path := range files {
			got, err := storeFile(dir, req, path)
			if err != nil {
				undo()
				return requestSentMsg{req: req, id: id, err: err}
			}
			stored = append(stored, got)
		}
		ans := reply(events.ReplyMeta{ID: id})
		ans.Files = stored
		b, err := json.Marshal(ans)
		if err == nil {
			err = appendReply(dir, b)
		}
		if err != nil {
			undo()
		}
		return requestSentMsg{req: req, id: id, err: err}
	}
}

func storeFile(dir, id, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return askhuman.StoreUpload(dir, id, filepath.Base(path), f)
}

// settleAsks forgets what was entered for each typed question that closed.
func (p *requestsPane) settleAsks(run *runmodel.Run) {
	for id := range p.asks {
		if run.Request(id) == nil {
			delete(p.asks, id)
		}
	}
}

// agentPrompt is the question's prompt, without the text that tells a
// client which reads only ask how to answer.
func agentPrompt(r *runmodel.Request, q askhuman.Request) string {
	if suffix, _ := q.Legacy(); suffix != "" {
		return strings.TrimSuffix(r.Ask, suffix)
	}
	return r.Ask
}

// agentBody draws the typed question r: its prompt, the files it shows,
// the operator's proposal, the kind's control, the files to send, and the
// errors of a refused answer. The line the keys are on, an option or a
// field, is the body's focusLine.
func (p *requestsPane) agentBody(r *runmodel.Request, width int, focused bool) []string {
	a := p.askOf(r)
	lines := []string{Markdown(agentPrompt(r, a.q), width)}
	if len(r.Attachments) > 0 {
		shows := "Files the step shows"
		if a.agent {
			shows = "Files the agent shows"
		}
		lines = append(lines, "", labelStyle.Render(shows))
		for _, at := range r.Attachments {
			lines = append(lines, "  • "+attachmentLine(at))
		}
	}
	if pr := r.Proposal; pr != nil && (pr.Value != nil || pr.Text != "") {
		lines = append(lines, "", starStyle.Render("★")+" "+labelStyle.Render("The run's operator proposes: ")+valueWords(r, proposalValue(pr).values))
		if pr.Value != nil && pr.Text != "" {
			lines = append(lines, wrap(pr.Text, width-2))
		}
		if pr.Evidence != "" {
			lines = append(lines, faint.Render(wrap("Why: "+pr.Evidence, width-2)))
		}
		lines = append(lines, faint.Render("  "+keyProposal+" answers with it"))
	}
	// A refusal of a form's field values.<name> shows under that field; one
	// that names no field of the form, or no field at all, shows at the
	// question's own lines, so no reason is dropped.
	runErrs := map[string]string{}
	var refused []string
	for _, e := range r.Errors {
		why := cmp.Or(e.Message, e.Error)
		name, ok := strings.CutPrefix(e.Field, "values.")
		if ok && a.kind() == askhuman.KindForm {
			if slices.ContainsFunc(a.inputs(), func(in *inputField) bool { return in.f.Name == name }) {
				runErrs[name] = why
				continue
			}
			why = name + ": " + why
		}
		refused = append(refused, "The run refused the answer: "+why)
	}
	lines = append(lines, "", labelStyle.Render(cmp.Or(kindHeads[a.kind()], kindHeads[askhuman.KindText])))
	above := lineCount(lines)
	switch a.kind() {
	case askhuman.KindConfirm:
		lines = append(lines, yesNoRow(r.Default, focused))
	case askhuman.KindChoice, askhuman.KindMultiChoice:
		rows, at := a.optionRows(r, width, focused)
		if at >= 0 {
			p.focusLine = above + at
		}
		lines = append(lines, rows...)
	case askhuman.KindForm:
		lines = append(lines, p.agentFields(a, runErrs, width, focused)...)
		if focused {
			p.focusLine += above
		}
	default:
		a.text.SetWidth(max(width-2, 10))
		lines = append(lines, a.text.View())
	}
	if len(a.files) > 0 {
		lines = append(lines, "", labelStyle.Render("Files to send with the answer"))
		for _, f := range a.files {
			lines = append(lines, "  "+f)
		}
	}
	if a.adding {
		a.path.Width = max(width-20, 10)
		lines = append(lines, "", "File to send: "+a.path.View())
	}
	if a.said != "" {
		lines = append(lines, errStyle.Render(a.said))
	}
	for _, why := range refused {
		lines = append(lines, errStyle.Render(why))
	}
	return lines
}

// lineCount is how many lines the drawn lines take, as one may hold
// several.
func lineCount(lines []string) int {
	return len(strings.Split(strings.Join(lines, "\n"), "\n"))
}

// attachmentLine is a file a question shows: its label, its path and its
// size.
func attachmentLine(at events.Attachment) string {
	line := at.Path
	if at.Label != "" {
		line = at.Label + "  " + faint.Render(at.Path)
	}
	if s := sizeWords(at.Size); s != "" {
		line += faint.Render(" · " + s)
	}
	return line
}

// sizeWords is a size as the page says it.
func sizeWords(n int64) string {
	switch {
	case n <= 0:
		return ""
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%d KB", (n+512)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1024/1024)
}

// valueWords is a value of the question's kind as a person reads it.
func valueWords(r *runmodel.Request, v any) string {
	label := func(id any) string {
		for _, o := range r.Options {
			if o.ID == id {
				return cmp.Or(o.Label, o.ID)
			}
		}
		return confirm.ValueText(id)
	}
	switch askhuman.Kind(r.QuestionKind) {
	case askhuman.KindConfirm:
		switch v {
		case true:
			return "Yes"
		case false:
			return "No"
		}
	case askhuman.KindChoice:
		return label(v)
	case askhuman.KindMultiChoice:
		if list, ok := v.([]any); ok {
			if len(list) == 0 {
				return "None of them"
			}
			words := make([]string, len(list))
			for i, x := range list {
				words[i] = label(x)
			}
			return strings.Join(words, ", ")
		}
	case askhuman.KindForm:
		if m, ok := v.(map[string]any); ok {
			var parts []string
			for _, f := range formFieldsOf(r) {
				if x, ok := m[f]; ok {
					parts = append(parts, f+": "+confirm.ValueText(x))
				}
			}
			return strings.Join(parts, ", ")
		}
	}
	return confirm.ValueText(v)
}

// formFieldsOf are the names of a form question's fields, in order.
func formFieldsOf(r *runmodel.Request) []string {
	form, err := askhuman.ParseForm(r.Schema)
	if err != nil {
		return nil
	}
	names := make([]string, len(form.Fields))
	for i, f := range form.Fields {
		names[i] = f.Name
	}
	return names
}

// yesNoRow is y for Yes and n for No, the default marked.
func yesNoRow(def any, focused bool) string {
	seg := func(k, words string, on bool) string {
		if on && focused {
			return choiceOn.Render(" " + k + "  " + words + " ")
		}
		return " " + k + "  " + words + " "
	}
	return " " + seg("y", "Yes", reflect.DeepEqual(def, true)) + "  " + seg("n", "No", reflect.DeepEqual(def, false))
}

// optionRows are the options in the order they show, each group's under
// its heading, the first nine numbered across the groups, each with its
// label, its id when the label is not it, and its description under it; a
// multi_choice option is boxed, ticked when picked. at is the line of the
// option the keys are on, -1 when the box does not have the keys.
func (a *agentAsk) optionRows(r *runmodel.Request, width int, focused bool) (out []string, at int) {
	at = -1
	multi := a.kind() == askhuman.KindMultiChoice
	group := ""
	for pos, i := range a.order {
		o := r.Options[i]
		if o.Group != group {
			group = o.Group
			out = append(out, lipgloss.NewStyle().MaxWidth(width).Render("  "+groupStyle.Render(group)))
		}
		n := "   "
		if pos < 9 {
			n = strconv.Itoa(pos+1) + "  "
		}
		words := cmp.Or(o.Label, o.ID)
		if multi {
			box := "[ ] "
			if a.picked[i] {
				box = "[x] "
			}
			words = box + words
		}
		id := ""
		if o.Label != "" && o.Label != o.ID {
			id = faint.Render("  · " + o.ID)
		}
		row := "  " + n + words
		if pos == a.at && focused {
			at = 0
			if len(out) > 0 {
				at = lineCount(out)
			}
			row = choiceMark.Render("▸") + " " + choiceOn.Render(n+words)
		}
		out = append(out, lipgloss.NewStyle().MaxWidth(width).Render(row+id))
		if o.Description != "" {
			out = append(out, faint.Render(wrap(o.Description, max(width-5, 10))))
		}
	}
	return out, at
}

// groupStyle is the heading of a group of options.
var groupStyle = lipgloss.NewStyle().Bold(true).Underline(true)

// agentFields draws a form question's fields as the inputs form does, each
// error under its field, and the button that sends it.
func (p *requestsPane) agentFields(a *agentAsk, runErrs map[string]string, width int, focused bool) []string {
	head := func(i int) (string, bool) {
		f := a.fields[i].f
		if f.Title != "" {
			return f.Title + " " + faint.Render("("+f.Name+")"), f.Required
		}
		return f.Name, f.Required
	}
	lines := p.fieldLines(a.inputs(), head, a.at, a.bad, runErrs, width, focused)
	button := "  " + labelStyle.Render("[ "+sendLabel+" ]")
	if a.at == len(a.fields) && focused {
		p.focusLine = len(lines)
		button = choiceMark.Render("▸") + " " + choiceOn.Render("[ "+sendLabel+" ]")
	}
	return append(lines, "", button)
}

// agentHints are the keys the footer names for a typed question, the ones
// that matter most first: an agent's question adds the keys that decline,
// use the proposal and add a file.
func (p *requestsPane) agentHints(r *runmodel.Request) []string {
	a := p.askOf(r)
	if a.adding {
		return []string{"enter adds the file", "esc back"}
	}
	var hints []string
	switch a.kind() {
	case askhuman.KindConfirm:
		hints = []string{"y yes", "n no", "esc answer later"}
	case askhuman.KindChoice:
		hints = []string{"1-9 picks", "↑/↓ choose", "enter sends", "esc answer later"}
	case askhuman.KindMultiChoice:
		hints = []string{"1-9 or space toggles", "enter sends", "esc answer later"}
	case askhuman.KindForm:
		if a.at == len(a.fields) {
			hints = []string{"enter sends", "esc answer later", "↑/↓ fields"}
		} else {
			hints = []string{"enter next field", "esc answer later", "↑/↓ fields"}
		}
	default:
		hints = []string{"enter sends", "esc answer later", "alt+enter new line"}
	}
	if !a.agent {
		return hints
	}
	hints = append(hints, keyDecline+" agent decides")
	if r.Proposal != nil {
		hints = append(hints, keyProposal+" use the proposal")
	}
	return append(hints, keyAddFile+" add a file")
}
