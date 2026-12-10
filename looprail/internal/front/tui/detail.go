package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// The detail pane is the page's detail and run switcher: the step the
// steps select, or the one a person opened, or one of its items, with what
// it did, its earlier attempts, the stream of the attempt shown and its
// brief. It is the right column of the Steps view. Once a step is opened
// it has the keys: the action table scrolls it, [ and ] move between the
// attempts, < and > between the step's executions and items, PgUp and
// PgDn scroll the output, and Esc closes it. A wait step's detail shows its
// wait, and the action table's R and F release and fail one on
// until.signal, after a confirm, whether it is opened or only selected.
func init() {
	panes.Register(PaneDef{Name: "detail", Place: PlaceDetail,
		Opens: func(st *State) bool { return st.Opened != "" || st.Selected != "" },
		New:   func() Pane { return &detailPane{attempt: -1} }})
}

// streamKeep is how many records, or lines of an output.log, the stream
// keeps.
const streamKeep = 200

type detailPane struct {
	// path is the step opened, and at the execution or item shown in it.
	path string
	at   target
	// attempt is the index of the attempt shown, -1 for the latest, which
	// stays the latest as new ones come.
	attempt int
	top     int
	tail    *Tail
	tailOf  string
	// output says the stream is a shell step's output.log, not records.
	output bool
	brief  brief
	// sel is the latest row the steps selected.
	sel SelectedMsg
	// note is what came of the latest signal sent from here.
	note signalNote
}

// target is one execution of the opened step, by its name, or one of its
// items when item is set.
type target struct {
	name string
	item *int
}

func (t target) is(o target) bool {
	return t.name == o.name && (t.item == nil && o.item == nil || t.item != nil && o.item != nil && *t.item == *o.item)
}

// brief is the brief read for a step, by its name and the path its event
// gives, and its text drawn at a width.
type brief struct {
	step, path string
	text       string
	err        error
	width      int
	drawn      string
}

// facet is what one attempt of a step or an item shows, from the model.
type facet struct {
	kind              string
	status, model     string
	waiting, err      string
	outcome, output   string
	decision, input   string
	feedback          string
	started, finished *time.Time
	tokens            *events.Tokens
	changes           *events.Changes
	files             *events.Files
	outputs           map[string]any
	tools, retry      int
	log, outputLog    string
	items             []*runmodel.Item
}

func stepFacet(s *runmodel.Step) facet {
	return facet{kind: "current", status: s.Status, model: s.Model, waiting: s.Waiting, err: s.Error, outcome: s.Outcome,
		output: s.Output, decision: s.Decision, input: s.Input, feedback: s.Feedback, started: s.Started, finished: s.Finished,
		tokens: s.Tokens, changes: s.Changes, files: s.Files, outputs: s.Outputs, tools: s.Tools, retry: s.Retry,
		log: s.Log, outputLog: s.OutputLog, items: s.Items}
}

func itemFacet(it *runmodel.Item) facet {
	return facet{kind: "current", status: it.Status, model: it.Model, err: it.Error, outcome: it.Outcome, output: it.Output,
		started: it.Started, finished: it.Finished, tokens: it.Tokens, outputs: it.Outputs, tools: it.Tools,
		log: it.Log, outputLog: it.OutputLog}
}

func attemptFacet(a runmodel.Attempt) facet {
	kind := "loop iteration"
	switch a.Kind {
	case runmodel.KindRetry:
		kind = "retried"
	case runmodel.KindInterrupted:
		kind = "interrupted"
	}
	return facet{kind: kind, status: a.Status, err: a.Error, outcome: a.Outcome, output: a.Output, decision: a.Decision,
		feedback: a.Feedback, started: a.Started, finished: a.Finished, outputs: a.Outputs, retry: a.Retry,
		log: a.Log, outputLog: a.OutputLog, items: a.Items}
}

// shown is the step and the item the pane shows, its attempts oldest
// first, the one on now last, and how many it no longer keeps.
type shown struct {
	step     *runmodel.Step
	item     *runmodel.Item
	attempts []facet
	dropped  int
}

func (p *detailPane) shown(run *runmodel.Run) (shown, bool) {
	s := run.Step(p.at.name)
	if s == nil || runmodel.PathOf(s.Name) != p.path {
		return shown{}, false
	}
	out := shown{step: s}
	if p.at.item == nil {
		for _, a := range s.Attempts {
			out.attempts = append(out.attempts, attemptFacet(a))
		}
		out.attempts, out.dropped = append(out.attempts, stepFacet(s)), s.Dropped
		return out, true
	}
	if out.item = s.Item(*p.at.item); out.item == nil {
		return shown{}, false
	}
	for _, a := range out.item.Attempts {
		out.attempts = append(out.attempts, attemptFacet(a))
	}
	out.attempts, out.dropped = append(out.attempts, itemFacet(out.item)), out.item.Dropped
	return out, true
}

// targets are the executions of the opened step, each followed by its
// items.
func (p *detailPane) targets(run *runmodel.Run) []target {
	var out []target
	for _, s := range run.Executions(p.path) {
		out = append(out, target{name: s.Name})
		for _, it := range s.Items {
			out = append(out, target{name: s.Name, item: &it.Index})
		}
	}
	return out
}

// selected is the index of the attempt shown in n.
func (p *detailPane) selected(n int) int {
	if p.attempt < 0 || p.attempt >= n {
		return n - 1
	}
	return p.attempt
}

func (p *detailPane) Update(msg tea.Msg, st *State) tea.Cmd {
	var cmds []tea.Cmd
	switch msg := msg.(type) {
	case SelectedMsg:
		if msg.Seq > p.sel.Seq {
			p.sel = msg
			if st.Opened == "" && msg.Step == p.path {
				p.at, p.attempt, p.top = target{name: msg.Name, item: msg.Item}, -1, 0
			}
		}
	case tailMsg:
		if p.tail != nil {
			cmds = append(cmds, p.tail.Update(msg))
		}
	case signalledMsg:
		p.signalled(msg)
	}
	return tea.Batch(append(cmds, p.sync(st))...)
}

func (p *detailPane) move(_ *State, by int) { p.top = max(p.top+by, 0) }

// page scrolls the stream of the attempt shown.
func (p *detailPane) page(_ *State, by int) tea.Cmd {
	if p.tail != nil {
		p.tail.scroll(by)
	}
	return nil
}

func (p *detailPane) opens(*State) bool { return false }

func (p *detailPane) open(*State) tea.Cmd { return nil }

func (p *detailPane) backs(st *State) bool { return st.Opened != "" }

func (p *detailPane) back(st *State) { st.Open("") }

// attempts moves to the earlier attempt, by -1, or the later, by 1.
func (p *detailPane) attempts(st *State, by int) {
	sh, ok := p.shown(st.Run)
	if !ok {
		return
	}
	n := len(sh.attempts)
	if by < 0 {
		p.attempt = max(p.selected(n)-1, 0)
	} else if i := p.selected(n) + 1; i < n-1 {
		p.attempt = i
	} else {
		p.attempt = -1
	}
	p.top = 0
}

// step moves to the previous execution or item of the step, by -1, or its
// next, by 1.
func (p *detailPane) step(st *State, by int) {
	if _, ok := p.shown(st.Run); !ok {
		return
	}
	ts := p.targets(st.Run)
	i := slices.IndexFunc(ts, p.at.is)
	p.at, p.attempt, p.top = ts[(i+by+len(ts))%len(ts)], -1, 0
}

// want is the step the pane shows: the one opened, else the one selected.
func (p *detailPane) want(st *State) string {
	if st.Opened != "" {
		return st.Opened
	}
	return st.Selected
}

// sync follows the opened step: it picks its latest execution when it
// opens, follows the stream of the attempt shown, and reads its brief.
func (p *detailPane) sync(st *State) tea.Cmd {
	if want := p.want(st); want != p.path {
		p.path, p.at, p.attempt, p.top, p.brief = want, target{}, -1, 0, brief{}
		if p.sel.Step == want && p.sel.Name != "" {
			p.at = target{name: p.sel.Name, item: p.sel.Item}
		}
	}
	if p.path == "" {
		p.follow(st, "", "")
		return nil
	}
	sh, ok := p.shown(st.Run)
	if !ok {
		execs := st.Run.Executions(p.path)
		if len(execs) == 0 {
			p.follow(st, "", "")
			return nil
		}
		p.at, p.attempt = target{name: execs[len(execs)-1].Name}, -1
		sh, _ = p.shown(st.Run)
	}
	p.readBrief(st, sh.step)
	f := sh.attempts[p.selected(len(sh.attempts))]
	return p.follow(st, f.outputLog, f.log)
}

// follow has the stream show a shell step's output.log, or else the step
// run's log records, and stops what it showed before.
func (p *detailPane) follow(st *State, outputLog, log string) tea.Cmd {
	want := cmpOr(outputLog, log)
	if want == p.tailOf && (want == "" || p.tail != nil) {
		return nil
	}
	p.stop()
	if want == "" || st.Reader == nil {
		return nil
	}
	p.tailOf, p.output = want, outputLog != ""
	var cmd tea.Cmd
	if outputLog != "" {
		p.tail, cmd = TailOutput(context.Background(), st.Reader, outputLog, streamKeep)
	} else {
		p.tail, cmd = TailStep(context.Background(), st.Reader, log, streamKeep)
	}
	return cmd
}

// stop ends the stream's follow.
func (p *detailPane) stop() {
	if p.tail != nil {
		p.tail.Stop()
	}
	p.tail, p.tailOf = nil, ""
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (p *detailPane) readBrief(st *State, s *runmodel.Step) {
	if s.Brief == "" || st.Reader == nil || p.brief.step == s.Name && p.brief.path == s.Brief {
		return
	}
	b, err := st.Reader.Brief(events.Step{Step: s.Name, Brief: s.Brief, Files: s.Files})
	if errors.Is(err, os.ErrNotExist) {
		err = fmt.Errorf("%s: the content is no longer kept: the file is gone", s.Brief)
	}
	p.brief = brief{step: s.Name, path: s.Brief, text: string(b), err: err}
}

func (p *detailPane) View(st *State, width, height int) string {
	sh, ok := p.shown(st.Run)
	if !ok {
		return faint.Render(p.path + " has not started yet.")
	}
	i := p.selected(len(sh.attempts))
	f := sh.attempts[i]
	lines := []string{p.head(st, sh, f)}
	if t := p.targets(st.Run); len(t) > 1 {
		lines = append(lines, faint.Render(fmt.Sprintf("%d of %d: the executions and items of %s, < and > move once it is open", slices.IndexFunc(t, p.at.is)+1, len(t), p.path)))
	}
	lines = append(lines, attemptLines(sh, i)...)
	lines = append(lines, p.facts(st, sh, f, width)...)
	lines = append(lines, p.stream(width, height)...)
	if sh.item == nil && sh.step.Brief != "" {
		lines = append(lines, "", titleStyle.Render("Brief"), p.drawBrief(width))
	}
	all := strings.Split(strings.Join(lines, "\n"), "\n")
	p.top = max(min(p.top, len(all)-height), 0)
	return strings.Join(all[p.top:min(len(all), p.top+height)], "\n")
}

// head is the state, the name, the time, the model, and what the step
// waits for.
func (p *detailPane) head(st *State, sh shown, f facet) string {
	name := sh.step.Name
	if sh.item != nil {
		name += " · " + st.Run.ItemName(sh.step, sh.item.Index)
	}
	status := f.status
	asking := f.kind == "current" && asks(st.Run, sh)
	if asking {
		status = runmodel.Asking
	}
	wait := waitShown(st.Run, sh, f)
	if wait != nil && !asking {
		status = runmodel.Waiting
	}
	word := pill(status)
	if status == runmodel.Waiting {
		word = pillStyles[runmodel.Waiting].Render(waitWord(wait))
	}
	parts := []string{word, titleStyle.Render(name)}
	if t := spent(f, st.Now); t != "" {
		parts = append(parts, faint.Render(t))
	}
	if f.model != "" {
		parts = append(parts, f.model)
	}
	switch {
	case asking:
		parts = append(parts, "waits for an answer")
	case wait != nil:
		parts = append(parts, waitText(wait))
	case f.waiting != "":
		parts = append(parts, "waiting for "+f.waiting)
	}
	if sh.item == nil && f.kind == "current" && sh.step.Loops > 1 && sh.step.Again() {
		parts = append(parts, faint.Render(fmt.Sprintf("run %d", sh.step.Loops)))
	}
	return strings.Join(parts, "  ")
}

func pill(status string) string {
	word := stepWords[status]
	if style, ok := pillStyles[status]; ok {
		return style.Render(word)
	}
	return word
}

// waitShown is the open wait of the step, or the item, shown, when its
// current run is shown; nil when it waits on nothing.
func waitShown(run *runmodel.Run, sh shown, f facet) *runmodel.Wait {
	if f.kind != "current" {
		return nil
	}
	if sh.item != nil {
		return run.WaitOf(sh.step.Name, &sh.item.Index)
	}
	return run.WaitOf(sh.step.Name, nil)
}

// asks says a request waits for an answer about the step, or the item,
// shown.
func asks(run *runmodel.Run, sh shown) bool {
	return slices.ContainsFunc(run.Requests, func(r *runmodel.Request) bool {
		if r.Step != sh.step.Name {
			return false
		}
		return sh.item == nil || r.Item != nil && *r.Item == sh.item.Index
	})
}

func spent(f facet, now time.Time) string {
	if f.started == nil {
		return ""
	}
	to := now
	if f.finished != nil {
		to = *f.finished
	}
	if to.IsZero() {
		return ""
	}
	return elapsed(*f.started, to)
}

// attemptLines list the attempts, the one shown marked, once there are
// more than one.
func attemptLines(sh shown, at int) []string {
	if len(sh.attempts) < 2 && sh.dropped == 0 {
		return nil
	}
	out := []string{"", titleStyle.Render(fmt.Sprintf("Attempts · %d", len(sh.attempts)+sh.dropped)) + faint.Render("  [ and ] move once it is open")}
	for i, a := range sh.attempts {
		if i == 1 && sh.dropped > 0 {
			out = append(out, faint.Render("  "+plural(sh.dropped, "earlier attempt is not kept", "earlier attempts are not kept")))
		}
		n := i + 1
		if i > 0 {
			n += sh.dropped
		}
		kind := a.kind
		if a.retry > 0 {
			kind += fmt.Sprintf(" · person's retry %d", a.retry)
		}
		line := fmt.Sprintf("Attempt %d  %s  %s", n, kind, pill(a.status))
		if t := spent(a, time.Time{}); t != "" {
			line += "  " + faint.Render(t)
		}
		if i == at {
			line = titleStyle.Render("> ") + line
		} else {
			line = "  " + line
		}
		out = append(out, line)
	}
	return out
}

// facts are what the attempt shown did: its decision, error, outputs,
// tokens, changes, files and inputs, and its items.
func (p *detailPane) facts(st *State, sh shown, f facet, width int) []string {
	var out []string
	wrap := lipgloss.NewStyle().Width(max(width, 10))
	section := func(title string, body ...string) {
		out = append(out, "", titleStyle.Render(title))
		out = append(out, body...)
	}
	out = append(out, p.waitLines(st, sh, f, width)...)
	if f.decision != "" {
		out = append(out, "", faint.Render(f.decision))
	}
	if f.retry > 0 {
		if f.feedback != "" {
			out = append(out, wrap.Render("A person retried it, saying: "+f.feedback))
		} else {
			out = append(out, "A person retried it, with no feedback.")
		}
	}
	if f.err != "" {
		section("Error", pillStyles[runmodel.Failed].Render(wrap.Render(f.err)))
	}
	if f.output != "" || len(f.outputs) > 0 {
		var body []string
		if f.output != "" {
			body = append(body, wrap.Render(f.output))
		}
		section("Outputs", append(body, values(f.outputs, width)...)...)
	}
	var meta []string
	if t := tokensText(tokensOf(f.tokens)); t != "" {
		meta = append(meta, "Tokens      "+t)
	}
	if f.changes != nil {
		meta = append(meta, "Changes     "+changesText(f.changes))
	}
	if f.tools > 0 {
		meta = append(meta, fmt.Sprintf("Tool calls  %d", f.tools))
	}
	if len(meta) > 0 {
		out = append(append(out, ""), meta...)
	}
	if body := fileLines(f.files); len(body) > 0 {
		section("Files", body...)
	}
	if body := inputLines(st.Run, sh, f, width); len(body) > 0 {
		section("Inputs", body...)
	}
	if len(f.items) > 0 {
		section(fmt.Sprintf("Items · %d", len(f.items)), itemLines(sh.step, f.items, st)...)
	}
	return out
}

func tokensOf(t *events.Tokens) events.Tokens {
	if t == nil {
		return events.Tokens{}
	}
	return *t
}

// values are outputs or inputs, each name with its value, a long one
// under it.
func values(m map[string]any, width int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var out []string
	for _, k := range keys {
		v := wholeValue(m[k])
		if strings.Contains(v, "\n") || len(k)+len(v)+3 > width {
			out = append(out, faint.Render(k), lipgloss.NewStyle().Width(max(width-2, 10)).PaddingLeft(2).Render(v))
			continue
		}
		out = append(out, faint.Render(k)+" = "+v)
	}
	return out
}

func wholeValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// fileLines are the files the step's agents read and edited and the
// commands it ran, with how many more no event lists.
func fileLines(f *events.Files) []string {
	if f == nil {
		return nil
	}
	var out []string
	list := func(title string, names []string, dropped int) {
		if len(names) == 0 && dropped == 0 {
			return
		}
		out = append(out, faint.Render(fmt.Sprintf("%s · %d", title, len(names)+dropped)))
		for _, n := range names {
			out = append(out, "  "+n)
		}
		if dropped > 0 {
			out = append(out, faint.Render(fmt.Sprintf("  %d more not listed", dropped)))
		}
	}
	list("Read", f.Read, f.ReadDropped)
	list("Edited", f.Edited, f.EditedDropped)
	list("Ran", f.Commands, f.CommandsDropped)
	return out
}

// inputLines are what the step was given: its input, and the inputs of
// the looprail step that runs it.
func inputLines(run *runmodel.Run, sh shown, f facet, width int) []string {
	var out []string
	if f.input != "" {
		out = append(out, lipgloss.NewStyle().Width(max(width, 10)).Render(f.input))
	}
	if i := strings.LastIndex(sh.step.Name, "/"); i > 0 && sh.item == nil {
		out = append(out, values(run.Inputs[sh.step.Name[:i+1]], width)...)
	}
	return out
}

func itemLines(s *runmodel.Step, items []*runmodel.Item, st *State) []string {
	var out []string
	for _, it := range items {
		parts := []string{pill(it.Status), st.Run.ItemName(s, it.Index)}
		if t := spent(itemFacet(it), st.Now); t != "" {
			parts = append(parts, faint.Render(t))
		}
		if it.Outcome != "" {
			parts = append(parts, it.Outcome)
		}
		if t := tokensText(tokensOf(it.Tokens)); t != "" {
			parts = append(parts, faint.Render(t))
		}
		if it.Error != "" {
			first, _, _ := strings.Cut(it.Error, "\n")
			parts = append(parts, first)
		}
		out = append(out, "  "+strings.Join(parts, "  "))
	}
	return out
}

// stream is the output of the attempt shown, in a viewport as high as
// its lines and no higher than half the pane.
func (p *detailPane) stream(width, height int) []string {
	if p.tail == nil {
		return nil
	}
	title := "Log"
	if p.output {
		title = "Output"
	}
	if p.tail.Err != nil {
		return []string{"", titleStyle.Render(title), p.tail.View(width, 1)}
	}
	n := len(p.tail.Lines())
	if n == 0 {
		return []string{"", titleStyle.Render(title), faint.Render("Nothing written yet.")}
	}
	return []string{"", titleStyle.Render(title), p.tail.View(width, min(n, max(height/2, 3)))}
}

func (p *detailPane) drawBrief(width int) string {
	if p.brief.err != nil {
		return faint.Render(p.brief.err.Error())
	}
	if p.brief.width != width || p.brief.drawn == "" {
		p.brief.width, p.brief.drawn = width, Markdown(p.brief.text, width)
	}
	return p.brief.drawn
}

// signalNote is what came of the latest signal sent from the screen: to
// place, a release or with fail a failure, and its text. sending says no
// answer came yet, and bad that the signal changed nothing.
type signalNote struct {
	place, text        string
	fail, sending, bad bool
}

// signalledMsg is what came of the signal sent to place.
type signalledMsg struct {
	place  string
	fail   bool
	answer attach.SignalAnswer
	err    error
}

func signalSort(fail bool) string {
	if fail {
		return "failure"
	}
	return "release"
}

// signalWait is the wait the pane shows that takes a signal from here: the
// current run of the step, or item, shown waits on until.signal and takes
// one now, the screen reads the run's folder, the run is not over, and no
// signal sent from here waits for its answer. It is nil otherwise, as for
// every wait on until.file, until.command or until.api.
func (p *detailPane) signalWait(st *State) *runmodel.Wait {
	if st.Reader == nil || st.Run.Exit != nil || p.note.sending {
		return nil
	}
	sh, ok := p.shown(st.Run)
	if !ok {
		return nil
	}
	w := waitShown(st.Run, sh, sh.attempts[p.selected(len(sh.attempts))])
	if w == nil || !w.Signalled() {
		return nil
	}
	return w
}

// signal sends the step, or item, w waits on a release, or with fail a
// failure with message, as looprail signal does, and says what came of it
// once the run answers.
func (p *detailPane) signal(st *State, w *runmodel.Wait, fail bool, message string) tea.Cmd {
	place := attach.SignalPlace(w.Step, w.Item)
	p.note = signalNote{place: place, fail: fail, sending: true, text: "Sending the " + signalSort(fail) + " to step " + place + "."}
	dir := st.Reader.Dir()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), replyWait)
		defer cancel()
		answer, err := attach.Signal(ctx, dir, Mode, place, fail, message)
		return signalledMsg{place: place, fail: fail, answer: answer, err: err}
	}
}

// signalled takes what came of the signal sent.
func (p *detailPane) signalled(msg signalledMsg) {
	if !p.note.sending || msg.place != p.note.place || msg.fail != p.note.fail {
		return
	}
	p.note.sending = false
	if msg.err != nil {
		p.note.text, p.note.bad = "Could not send the "+signalSort(msg.fail)+" to step "+msg.place+": "+msg.err.Error(), true
		return
	}
	p.note.text, p.note.bad = attach.SignalText(msg.place, msg.fail, msg.answer), attach.Refused(msg.answer)
}

// placeOf is the step, or item, sh shows, as a signal names it.
func placeOf(sh shown) string {
	if sh.item == nil {
		return attach.SignalPlace(sh.step.Name, nil)
	}
	return attach.SignalPlace(sh.step.Name, &sh.item.Index)
}

// designStep is the design's entry of the step at path, nil when it names
// none.
func designStep(run *runmodel.Run, path string) *events.DesignStep {
	if run.Design == nil {
		return nil
	}
	for i := range run.Design.Steps {
		if run.Design.Steps[i].Step == path {
			return &run.Design.Steps[i]
		}
	}
	return nil
}

// waitLines are what a wait step, or its item, shows of its wait in the
// attempt f: while it waits, what it waits for, on what, since when, and
// each of its facts; once it settled, how it ended; what came of the
// latest signal sent to it from here; and the settings its file writes.
func (p *detailPane) waitLines(st *State, sh shown, f facet, width int) []string {
	run := st.Run
	d := designStep(run, sh.step.Path)
	w := waitShown(run, sh, f)
	if w == nil && (d == nil || d.Wait == nil) {
		return nil
	}
	wrap := lipgloss.NewStyle().Width(max(width, 10))
	out := []string{"", titleStyle.Render("Wait")}
	if w != nil {
		now := stateNow(st)
		out = append(out, wrap.Render("Waiting for  "+w.Description), "Condition    until."+w.Until)
		if w.Since != nil {
			out = append(out, "Waited       "+runmodel.WaitTime(w.Waited(now))+", since "+w.Since.Local().Format("15:04"))
		}
		for _, fact := range w.Facts(now) {
			out = append(out, wrap.Render("· "+fact))
		}
		if w.Signalled() {
			out = append(out, faint.Render("R releases it and F fails it, each after a confirm."))
		}
	} else {
		label := "Waits for    "
		if runmodel.Settled(f.status) {
			label = "Waited for   "
		}
		if d.Description != "" {
			out = append(out, wrap.Render(label+d.Description))
		}
		out = append(out, "Condition    until."+d.Wait.Until)
		if end := waitEnd(f); end != "" {
			out = append(out, wrap.Render("Ended        "+end))
		}
	}
	if n := p.note; n.place != "" && n.place == placeOf(sh) {
		style := faint
		if n.bad {
			style = refusedStyle
		}
		out = append(out, style.Render(wrap.Render(n.text)))
	}
	if d != nil && d.Wait != nil {
		out = append(append(out, "", faint.Render("Settings")), waitSettings(d.Wait)...)
	}
	return out
}

// waitEnd is how the wait of the attempt f ended: its condition held, it
// timed out, or its condition reported a failure, with the reason; "" for
// an attempt that did not settle so.
func waitEnd(f facet) string {
	switch {
	case f.status == runmodel.Passed:
		return "its condition held"
	case f.status != runmodel.Failed:
		return ""
	case f.outcome == runmodel.OutcomeTimedOut:
		return "it timed out"
	case f.outcome != "":
		return ""
	}
	if first, _, _ := strings.Cut(f.err, "\n"); first != "" {
		return "its condition reported a failure: " + first
	}
	return "its condition reported a failure"
}

// waitSettings are the settings of a wait step as its file writes them, a
// template as its text.
func waitSettings(w *events.DesignWait) []string {
	var out []string
	add := func(key, value string) {
		if value != "" {
			out = append(out, fmt.Sprintf("  %-15s %s", key, value))
		}
	}
	add("until", w.Until)
	add("timeout", w.Timeout)
	if w.Retries > 0 {
		add("retries", strconv.Itoa(w.Retries))
	}
	add("retry_delay", w.RetryDelay)
	add("path", w.Path)
	add("delete_file", strings.Join(w.DeleteFile, ", "))
	add("command", argvText(w.Command))
	if a := w.API; a != nil {
		add("url", a.URL)
		add("method", a.Method)
		add("poll", a.Poll)
		add("wait_status", statusText(a.WaitStatus))
		add("fail_status", statusText(a.FailStatus))
		add("max_unanswered", strconv.Itoa(a.MaxUnanswered))
	}
	return out
}

// argvText is a command's arguments joined, each that is empty or holds a
// space or a quote quoted.
func argvText(argv []string) string {
	parts := make([]string, len(argv))
	for i, a := range argv {
		parts[i] = a
		if a == "" || strings.ContainsAny(a, " \t\n\"'") {
			parts[i] = strconv.Quote(a)
		}
	}
	return strings.Join(parts, " ")
}

func statusText(codes []int) string {
	parts := make([]string, len(codes))
	for i, c := range codes {
		parts[i] = strconv.Itoa(c)
	}
	return strings.Join(parts, ", ")
}
