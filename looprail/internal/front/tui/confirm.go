package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/confirm"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// The confirmation of a new run is a summary of every choice, then an editor
// per section. The summary lists the inputs, the models and the limits as the
// run resolved them, with Inputs, Models, Limits, Start and Cancel to move
// between: Enter on a section opens its editor, on Start starts the run, on
// Cancel ends it, and Start is where the keys begin, so Enter starts a run
// whose choices are all right. An editor shows the section's fields, one
// after the other: an input is typed or picked, a model is Failover or Pin
// model, and Pin model picks one of the agent's configured models, and a
// limit is typed. An edited field is marked, Ctrl-R resets it, Reset section
// resets them all and Esc, or Done, goes back to the summary. What is wrong
// is shown beside its field, and keeps Start from sending: Enter on Start
// goes to the first field in error.
const (
	atInputs = iota
	atModels
	atLimits
	atStart
	atCancel
	confirmItems
)

// Labels, one set for the screen and the page.
const (
	startRun    = "Start the run"
	cancelRun   = "Cancel"
	failoverWay = "Failover"
	pinWay      = "Pin model"
)

// confirmRow is one row of an editor: a field, or the part of a model's two
// rows, or an action at its foot.
type confirmRow struct {
	field  string
	part   string
	action string
}

const (
	partHow = "how"
	partPin = "pin"
	doReset = "reset"
	doDone  = "done"
)

// confirmState is the confirmation of one request being answered.
type confirmState struct {
	draft *confirm.Draft
	// at is the item the summary's keys are on; sec is the editor open, ""
	// at the summary, and row the row of it the keys are on.
	at  int
	sec confirm.Section
	row int
	// inputs and limits are the controls of the fields, by field.
	inputs map[string]*inputField
	limits map[string]*textinput.Model
	// refocused is the reply whose errors from the run last moved the keys.
	refocused string
}

// confirmOf is the state of the confirmation r, made when it is first shown.
func (p *requestsPane) confirmOf(r *runmodel.Request) *confirmState {
	if s := p.confirms[r.ID]; s != nil {
		return s
	}
	s := &confirmState{draft: confirm.New(r.Confirm), at: atStart, inputs: map[string]*inputField{}, limits: map[string]*textinput.Model{}}
	for _, in := range r.Confirm.Inputs {
		f := newField(in.Field())
		s.inputs[in.Name] = f
		s.put(f, s.draft.Text.Inputs[in.Name])
	}
	for _, l := range r.Confirm.Limits {
		s.limits[confirm.LimitField(l.Key)] = newLimit(l, s.draft.Text.Limits[l.Key])
	}
	for _, l := range r.Confirm.Kinds {
		s.limits[confirm.KindField(l.Key)] = newLimit(l, s.draft.Text.Kinds[l.Key])
	}
	p.confirms[r.ID] = s
	return s
}

func newLimit(l events.ConfirmLimit, text string) *textinput.Model {
	t := textinput.New()
	t.Prompt = "> "
	t.Placeholder = "no cap"
	t.SetValue(text)
	return &t
}

// put sets what a control shows, from the draft's text.
func (s *confirmState) put(f *inputField, text string) {
	switch {
	case f.picked():
		f.pick = -1
		for i, v := range f.values {
			if v == text {
				f.pick = i
			}
		}
	case f.area != nil:
		f.area.SetValue(text)
		f.area.SetHeight(min(max(f.area.LineCount(), 1), 5))
	default:
		f.line.SetValue(text)
	}
}

// rows are the rows of the open editor.
func (s *confirmState) rows() []confirmRow {
	var out []confirmRow
	ev := s.draft.Ev
	switch s.sec {
	case confirm.Inputs:
		for _, in := range ev.Inputs {
			out = append(out, confirmRow{field: confirm.InputField(in.Name)})
		}
	case confirm.Models:
		for _, a := range ev.Agents {
			if len(a.Models) < 2 {
				continue
			}
			out = append(out, confirmRow{field: confirm.ModelField(a.Name), part: partHow})
			if s.draft.Text.Models[a.Name] != confirm.Failover {
				out = append(out, confirmRow{field: confirm.ModelField(a.Name), part: partPin})
			}
		}
	case confirm.Limits:
		for _, l := range ev.Limits {
			out = append(out, confirmRow{field: confirm.LimitField(l.Key)})
		}
		for _, l := range ev.Kinds {
			out = append(out, confirmRow{field: confirm.KindField(l.Key)})
		}
	}
	return append(out, confirmRow{action: doReset}, confirmRow{action: doDone})
}

// current is the row the keys are on in the open editor.
func (s *confirmState) current() confirmRow {
	rows := s.rows()
	return rows[min(max(s.row, 0), len(rows)-1)]
}

// typing says the keys go to the text of a field.
func (s *confirmState) typing() bool {
	if s.sec == "" {
		return false
	}
	row := s.current()
	switch {
	case row.action != "" || row.part != "":
		return false
	case s.sec == confirm.Inputs:
		return s.inputs[row.field].area != nil || s.inputs[row.field].line != nil
	}
	return true
}

// open opens the editor of a section, on its first field in error, or its
// first field.
func (s *confirmState) open(sec confirm.Section) {
	s.sec, s.row = sec, 0
	s.focus()
	for i, row := range s.rows() {
		if row.field != "" && s.draft.Errors[row.field] != "" {
			s.to(i)
			return
		}
	}
}

// to moves the keys to row i of the open editor.
func (s *confirmState) to(i int) {
	rows := s.rows()
	s.blur()
	s.row = min(max(i, 0), len(rows)-1)
	s.focus()
}

func (s *confirmState) blur() {
	row := s.current()
	switch {
	case row.action != "" || row.part != "":
	case s.sec == confirm.Inputs:
		s.inputs[row.field].focus(false)
	default:
		s.limits[row.field].Blur()
	}
}

func (s *confirmState) focus() tea.Cmd {
	row := s.current()
	switch {
	case row.action != "" || row.part != "":
	case s.sec == confirm.Inputs:
		return s.inputs[row.field].focus(true)
	default:
		return s.limits[row.field].Focus()
	}
	return nil
}

// close goes back to the summary, with the keys on Start, so Enter starts the
// run with what was edited.
func (s *confirmState) close() {
	s.blur()
	s.at = atStart
	s.sec, s.row = "", 0
}

// reset puts a field, or every field of the section, back, with the
// controls.
func (s *confirmState) reset(field string) {
	if field == "" {
		s.draft.ResetSection(s.sec)
	} else {
		s.draft.Reset(field)
	}
	s.sync()
}

// sync puts what the draft holds in the controls.
func (s *confirmState) sync() {
	for name, f := range s.inputs {
		s.put(f, s.draft.Text.Inputs[name])
	}
	for _, l := range s.draft.Ev.Limits {
		s.limits[confirm.LimitField(l.Key)].SetValue(s.draft.Text.Limits[l.Key])
	}
	for _, l := range s.draft.Ev.Kinds {
		s.limits[confirm.KindField(l.Key)].SetValue(s.draft.Text.Kinds[l.Key])
	}
}

// confirmKey takes a key of the confirmation. back says Esc left the box,
// to answer later.
func (p *requestsPane) confirmKey(k tea.KeyMsg, r *runmodel.Request, st *State) (tea.Cmd, bool) {
	s := p.confirmOf(r)
	if s.sec == "" {
		return p.summaryKey(k, r, s, st)
	}
	row := s.current()
	switch k.String() {
	case "esc":
		s.close()
		return nil, false
	case "tab", "down":
		s.to(s.row + 1)
		return s.focus(), false
	case "shift+tab", "up":
		s.to(s.row - 1)
		return s.focus(), false
	case "ctrl+r":
		if row.field != "" {
			s.reset(row.field)
		}
		return nil, false
	case "enter":
		switch row.action {
		case doReset:
			s.reset("")
		case doDone:
			s.close()
		default:
			s.to(s.row + 1)
			return s.focus(), false
		}
		return nil, false
	}
	return s.edit(k, row), false
}

// edit takes a key for the field of row: the text of an input or a limit,
// or the pick of a model's way and of its model.
func (s *confirmState) edit(k tea.KeyMsg, row confirmRow) tea.Cmd {
	switch {
	case row.action != "":
		return nil
	case row.part != "":
		agent := strings.TrimPrefix(row.field, events.ConfirmModels)
		a := s.agent(agent)
		now := s.draft.Text.Models[agent]
		switch k.String() {
		case "left", "right", " ":
			switch {
			case row.part == partHow && now == confirm.Failover:
				s.draft.SetModel(agent, 0)
			case row.part == partHow:
				s.draft.SetModel(agent, confirm.Failover)
			case k.String() == "left":
				s.draft.SetModel(agent, (now+len(a.Models)-1)%len(a.Models))
			default:
				s.draft.SetModel(agent, (now+1)%len(a.Models))
			}
		}
		return nil
	case s.sec == confirm.Inputs:
		f := s.inputs[row.field]
		cmd := f.update(k)
		s.draft.Set(row.field, strings.TrimSpace(f.value()))
		if f.area != nil {
			s.draft.Set(row.field, f.value())
		}
		return cmd
	}
	t := s.limits[row.field]
	var cmd tea.Cmd
	*t, cmd = t.Update(k)
	s.draft.Set(row.field, t.Value())
	return cmd
}

func (s *confirmState) agent(name string) events.ConfirmAgent {
	for _, a := range s.draft.Ev.Agents {
		if a.Name == name {
			return a
		}
	}
	return events.ConfirmAgent{}
}

// summaryKey takes a key at the summary.
func (p *requestsPane) summaryKey(k tea.KeyMsg, r *runmodel.Request, s *confirmState, st *State) (tea.Cmd, bool) {
	switch k.String() {
	case "esc":
		return nil, true
	case "down", "tab", "right":
		s.at = min(s.at+1, confirmItems-1)
	case "up", "shift+tab", "left":
		s.at = max(s.at-1, 0)
	case "i":
		s.open(confirm.Inputs)
	case "m":
		s.open(confirm.Models)
	case "l":
		s.open(confirm.Limits)
	case "enter":
		switch s.at {
		case atInputs:
			s.open(confirm.Inputs)
		case atModels:
			s.open(confirm.Models)
		case atLimits:
			s.open(confirm.Limits)
		case atStart:
			return p.startRun(r, s, st), false
		case atCancel:
			return p.send(st, r, func(m events.ReplyMeta) any {
				return events.ConfirmReply{ReplyMeta: m, Confirm: &events.ConfirmChoice{Start: false}}
			}), false
		}
		return s.focus(), false
	}
	return nil, false
}

// startRun sends the choice when every field is right, and else opens the
// editor of the first field in error, with the keys on it.
func (p *requestsPane) startRun(r *runmodel.Request, s *confirmState, st *State) tea.Cmd {
	choice, errs := s.draft.Choice()
	if len(errs) > 0 {
		s.open(confirm.SectionOf(s.draft.First()))
		return s.focus()
	}
	return p.send(st, r, func(m events.ReplyMeta) any { return events.ConfirmReply{ReplyMeta: m, Confirm: &choice} })
}

// settleConfirm takes what the run said was wrong with the latest reply:
// the errors go beside their fields, and the keys to the first of them, once
// for each reply.
func (p *requestsPane) settleConfirm(run *runmodel.Run) {
	for id := range p.confirms {
		if run.Request(id) == nil {
			delete(p.confirms, id)
		}
	}
	for _, r := range run.Requests {
		if r.Kind != runmodel.KindConfirm {
			continue
		}
		s := p.confirmOf(r)
		id := p.sent[r.ID]
		if id == "" || s.refocused == id {
			continue
		}
		var mine []events.Error
		for _, e := range r.Errors {
			if e.Reply == id {
				mine = append(mine, e)
			}
		}
		if len(mine) == 0 {
			continue
		}
		s.refocused = id
		s.draft.Apply(mine)
		s.open(confirm.SectionOf(s.draft.First()))
	}
}

// confirmBody is the confirmation as lines: the summary, or the open editor.
func (p *requestsPane) confirmBody(r *runmodel.Request, width int, focused bool) []string {
	s := p.confirmOf(r)
	if s.sec != "" {
		return p.editorBody(s, width, focused)
	}
	return p.summaryBody(r, s, width, focused)
}

func (p *requestsPane) summaryBody(r *runmodel.Request, s *confirmState, width int, focused bool) []string {
	var lines []string
	d := s.draft
	if f := r.Confirm.File; f != "" {
		lines = append(lines, faint.Render("Nothing runs until you start. "+f))
	} else {
		lines = append(lines, faint.Render("Nothing runs until you start."))
	}
	for i, sec := range []confirm.Section{confirm.Inputs, confirm.Models, confirm.Limits} {
		head := labelStyle.Render(strings.ToUpper(string(sec)[:1]) + string(sec)[1:])
		if n := d.EditedIn(sec); n > 0 {
			head += " " + faint.Render(fmt.Sprintf("%d edited", n))
		}
		head += " " + faint.Render("(enter changes)")
		if s.at == i && focused {
			p.focusLine = len(lines)
			head = choiceMark.Render("▸") + " " + choiceOn.Render(" "+string(sec)[:1]+string(sec)[1:]+" ") + " " + faint.Render("(enter changes)")
		} else {
			head = "  " + head
		}
		lines = append(lines, head)
		for _, l := range d.Lines(sec) {
			line := "    " + padTo(l.Label, labelWidth(d, sec)) + "  " + l.Value
			if l.Note != "" {
				line += "  " + faint.Render(l.Note)
			}
			if l.Edited {
				line += " " + askStyle.Render("*edited")
			}
			lines = append(lines, line)
			if l.Error != "" {
				lines = append(lines, errStyle.Render("      ! "+l.Error))
			}
		}
	}
	start, cancel := "[ "+startRun+" ]", "[ "+cancelRun+" ]"
	if n := len(d.Errors); n > 0 {
		start = fmt.Sprintf("[ %s: fix %d error%s first ]", startRun, n, map[bool]string{true: "s", false: ""}[n > 1])
	}
	if focused && s.at >= atStart {
		p.focusLine = len(lines) + 1
	}
	lines = append(lines, "", s.button(atStart, start, focused)+"  "+s.button(atCancel, cancel, focused))
	return lines
}

func (s *confirmState) button(item int, label string, focused bool) string {
	if s.at == item && focused {
		return choiceMark.Render("▸") + " " + choiceOn.Render(label)
	}
	return "  " + labelStyle.Render(label)
}

func labelWidth(d *confirm.Draft, sec confirm.Section) int {
	w := 0
	for _, l := range d.Lines(sec) {
		w = max(w, len([]rune(l.Label)))
	}
	return w
}

func padTo(s string, n int) string {
	if pad := n - len([]rune(s)); pad > 0 {
		return s + strings.Repeat(" ", pad)
	}
	return s
}

func (p *requestsPane) editorBody(s *confirmState, width int, focused bool) []string {
	d := s.draft
	title := strings.ToUpper(string(s.sec)[:1]) + string(s.sec)[1:]
	lines := []string{labelStyle.Render(title) + " " + faint.Render("· esc goes back to the summary")}
	lead := func(i int) string {
		if i == s.row && focused {
			p.focusAt(len(lines))
			return choiceMark.Render("▸") + " "
		}
		return "  "
	}
	for i, row := range s.rows() {
		switch {
		case row.action == doReset:
			label := "[ Reset " + string(s.sec) + " ]"
			if i == s.row && focused {
				lines = append(lines, "", lead(i)+choiceOn.Render(label))
				continue
			}
			lines = append(lines, "", lead(i)+labelStyle.Render(label))
		case row.action == doDone:
			label := "[ Done ]"
			if i == s.row && focused {
				lines = append(lines, lead(i)+choiceOn.Render(label))
				continue
			}
			lines = append(lines, lead(i)+labelStyle.Render(label))
		case row.part == partHow:
			lines = append(lines, s.modelWay(row.field, lead(i), i == s.row && focused)...)
		case row.part == partPin:
			lines = append(lines, s.modelPin(row.field, lead(i), i == s.row && focused)...)
		case s.sec == confirm.Inputs:
			lines = append(lines, s.inputRows(row.field, lead(i), width, i == s.row && focused)...)
		default:
			lines = append(lines, s.limitRows(row.field, lead(i), i == s.row && focused)...)
		}
	}
	for _, a := range d.Ev.Agents {
		if s.sec == confirm.Models && len(a.Models) < 2 {
			lines = append(lines, "  "+labelStyle.Render(a.Name)+" "+faint.Render(a.Models[0]+" · one model, read-only"))
		}
	}
	return lines
}

// focusAt notes the line of the body the keys are on, which a body cut to
// the box's height keeps in sight.
func (p *requestsPane) focusAt(line int) { p.focusLine = line }

func (s *confirmState) mark(field string) string {
	m := ""
	if s.draft.Edited(field) {
		m = " " + askStyle.Render("*edited")
	}
	return m
}

func (s *confirmState) errLine(field string) []string {
	if msg := s.draft.Errors[field]; msg != "" {
		return []string{errStyle.Render("    ! " + msg)}
	}
	return nil
}

func (s *confirmState) inputRows(field, lead string, width int, on bool) []string {
	name := strings.TrimPrefix(field, "")
	var ev events.ConfirmInput
	for _, in := range s.draft.Ev.Inputs {
		if in.Name == name {
			ev = in
		}
	}
	f := s.inputs[name]
	label := lead + labelStyle.Render(name) + " " + faint.Render(describeField(ev.Field()))
	if ev.Default == nil {
		label += " " + askStyle.Render("required")
	}
	label += s.mark(field)
	lines := []string{label}
	if ev.Description != "" {
		lines = append(lines, faint.Render("    "+ev.Description))
	}
	lines = append(lines, strings.Split(f.view(width, on), "\n")...)
	return append(lines, s.errLine(field)...)
}

func (s *confirmState) limitRows(field, lead string, on bool) []string {
	var l events.ConfirmLimit
	scope := "this run"
	key := strings.TrimPrefix(field, events.ConfirmLimits)
	for _, x := range s.draft.Ev.Limits {
		if x.Key == key && strings.HasPrefix(field, events.ConfirmLimits) {
			l = x
		}
	}
	if strings.HasPrefix(field, events.ConfirmKinds) {
		key = strings.TrimPrefix(field, events.ConfirmKinds)
		scope = "all runs, your home"
		for _, x := range s.draft.Ev.Kinds {
			if x.Key == key {
				l = x
			}
		}
	}
	t := s.limits[field]
	label := lead + labelStyle.Render(key) + " " + faint.Render(scope+", "+confirm.SourceText(l.Source)) + s.mark(field)
	lines := []string{label, "    " + t.View()}
	return append(lines, s.errLine(field)...)
}

func (s *confirmState) modelWay(field, lead string, on bool) []string {
	agent := strings.TrimPrefix(field, events.ConfirmModels)
	a := s.agent(agent)
	pinned := s.draft.Text.Models[agent] != confirm.Failover
	pick := func(label string, chosen bool) string {
		if chosen {
			return choiceOn.Render(" "+label+" ") + " "
		}
		return faint.Render(" "+label+" ") + " "
	}
	lines := []string{lead + labelStyle.Render(agent) + " " + faint.Render("models in order: "+strings.Join(a.Models, ", ")) + s.mark(field)}
	row := "    " + pick(failoverWay, !pinned) + pick(pinWay, pinned)
	if on {
		row += faint.Render(" ←/→ picks")
	}
	lines = append(lines, row)
	if !pinned {
		lines = append(lines, faint.Render("    Failover uses the configured order."))
	}
	return append(lines, s.errLine(field)...)
}

func (s *confirmState) modelPin(field, lead string, on bool) []string {
	agent := strings.TrimPrefix(field, events.ConfirmModels)
	a := s.agent(agent)
	chosen := s.draft.Text.Models[agent]
	row := lead
	for i, m := range a.Models {
		if i == chosen {
			row += choiceOn.Render(" "+m+" ") + " "
		} else {
			row += faint.Render(" "+m+" ") + " "
		}
	}
	if on {
		row += faint.Render(" ←/→ picks")
	}
	return []string{faint.Render("    Pin model uses only this one, with no failover:"), row}
}

// confirmHints are the keys the footer names while the box shows the
// confirmation.
func (p *requestsPane) confirmHints(r *runmodel.Request) []string {
	s := p.confirmOf(r)
	if s.sec == "" {
		hints := []string{"enter " + map[int]string{atInputs: "changes inputs", atModels: "changes models", atLimits: "changes limits", atStart: "starts the run", atCancel: "cancels"}[s.at]}
		return append(hints, "↑/↓ moves", "esc answer later")
	}
	hints := []string{"enter next", "esc summary"}
	row := s.current()
	switch {
	case row.part != "":
		hints = append(hints, "←/→ pick")
	case row.field != "":
		hints = append(hints, "ctrl+r reset")
	}
	return append(hints, "↑/↓ fields")
}
