// Package tui is the terminal front end: a form for the inputs, a step
// list redrawn on every change, and questions answered at a prompt. It
// draws with plain ANSI escapes and reads whole lines, so the terminal stays
// in its normal mode.
package tui

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const (
	clear     = "\x1b[H\x1b[2J"
	noteLines = 4
	lineWidth = 160
)

var errClosed = errors.New("the terminal closed its input")

type TUI struct {
	title string
	// version shows at the right edge of the title line.
	version string
	eof     chan struct{}
	// turn is held by whoever reads the next line: one prompt at a time.
	turn chan struct{}

	mu       sync.Mutex
	out      io.Writer
	steps    []engine.StepState
	children []engine.Event
	// changes is the run's total as the step events carry it.
	changes *engine.Changes
	tail    []string
	partial string
	prompt  string
	// want receives the next line typed. A line typed while no prompt is
	// open is dropped, so a stray Enter never answers a later question.
	want    chan string
	waiting []string
	drawn   bool
	stop    chan struct{}
	// notes are what the form and prompts say, shown above the prompt
	// while prog draws the screen.
	notes []string
	// prog draws the screen when stdin and stdout are a terminal, and reads
	// the keys, so a repaint never loses what is being typed. color is set
	// with it unless NO_COLOR is set.
	prog  *tea.Program
	color bool
	// live holds what each running unit does, by its name; seq orders the
	// updates, and liveAt throttles the repaints they cause.
	live   map[string]*live
	seq    uint64
	liveAt time.Time
	// asks are the questions Ask holds open, by the name the screen gives
	// them, so Revise can reach them.
	asks map[string]*asking
	// op is what the screen shows of the run's operator.
	op opView
	// handle is the run's operator, which a person can ask and have reflect;
	// nil for none. opCtx ends what is asked of it when the screen ends.
	handle   operator.Handle
	opCtx    context.Context
	opCancel context.CancelFunc
	// questioning is set while the next line typed is a question to the
	// operator, when prog does not draw the screen.
	questioning bool
	// readKey reads one key once the run ended, nil when stdin is not a
	// terminal.
	readKey func() (string, error)
}

// New starts reading lines from in. title heads the screen, with version at
// its right edge.
func New(in io.Reader, out io.Writer, title, version string) *TUI {
	t := &TUI{
		title: title, version: version, out: out, eof: make(chan struct{}), turn: make(chan struct{}, 1), stop: make(chan struct{}),
	}
	inF, inOK := in.(*os.File)
	outF, outOK := out.(*os.File)
	if inOK && outOK && IsTerminal(inF) && IsTerminal(outF) {
		t.color, t.drawn = os.Getenv("NO_COLOR") == "", true
		t.prog = tea.NewProgram(newModel(t.color), tea.WithInput(inF), tea.WithOutput(outF), tea.WithAltScreen(), tea.WithoutSignalHandler())
		t.readKey = func() (string, error) { return readKey(inF, outF) }
		go func() {
			t.prog.Run()
			close(t.eof)
		}()
		go t.tick()
		return t
	}
	go t.read(in)
	go t.tick()
	return t
}

// IsTerminal says whether f is a terminal.
func IsTerminal(f *os.File) bool {
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

func (t *TUI) read(in io.Reader) {
	defer close(t.eof)
	sc := bufio.NewScanner(in)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		text := strings.TrimSpace(sc.Text())
		t.mu.Lock()
		switch {
		case t.questioning:
			t.questioning = false
			t.askOperator(text)
		case t.handle != nil && strings.HasPrefix(text, operatorKey):
			// A line that starts with the key is a question to the operator,
			// never an answer, so asking it holds no question up.
			if question := strings.TrimSpace(strings.TrimPrefix(text, operatorKey)); question != "" {
				t.askOperator(question)
			} else {
				t.questioning = true
				t.opShow(nil)
			}
		case t.want != nil:
			t.want <- text
			t.want = nil
		}
		t.mu.Unlock()
	}
}

// tick redraws once a second while a step runs, so its elapsed time moves
// and the running step's live lines show.
func (t *TUI) tick() {
	tk := time.NewTicker(time.Second)
	defer tk.Stop()
	for {
		select {
		case <-t.stop:
			return
		case <-tk.C:
			t.mu.Lock()
			if t.drawn && slices.ContainsFunc(t.steps, func(s engine.StepState) bool { return s.Status == engine.Running }) {
				t.redraw()
			}
			t.mu.Unlock()
		}
	}
}

func (t *TUI) printf(format string, args ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.prog == nil {
		fmt.Fprintf(t.out, format, args...)
		return
	}
	t.notes = append(t.notes, strings.Split(strings.TrimRight(fmt.Sprintf(format, args...), "\n"), "\n")...)
	if len(t.notes) > noteLines {
		t.notes = t.notes[len(t.notes)-noteLines:]
	}
	t.refresh()
}

// refresh hands the screen's state to prog, which repaints it.
func (t *TUI) refresh() {
	t.prog.Send(stateMsg(t.snap()))
}

// line takes the prompt, shows it and returns the next line typed.
func (t *TUI) line(ctx context.Context, prompt string) (string, error) {
	return t.lineOf(ctx, func() promptMsg { return promptMsg{text: prompt} }, nil)
}

// lineOf takes the prompt, shows it and returns the next line typed. Each
// time changed receives, the prompt is shown again as prompt now makes it,
// keeping what is being typed. prompt is called with t.mu held.
func (t *TUI) lineOf(ctx context.Context, prompt func() promptMsg, changed <-chan struct{}) (string, error) {
	select {
	case t.turn <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-t.turn }()
	if t.prog != nil {
		return t.ask(ctx, prompt, changed)
	}
	ch := make(chan string, 1)
	t.mu.Lock()
	t.prompt, t.want = prompt().text, ch
	drain(changed)
	t.showPrompt()
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.prompt, t.want = "", nil
		t.mu.Unlock()
	}()
	for {
		select {
		case l := <-ch:
			return l, nil
		case <-changed:
			t.mu.Lock()
			t.prompt = prompt().text
			t.showPrompt()
			t.mu.Unlock()
		case <-ctx.Done():
			return "", ctx.Err()
		case <-t.eof:
			return "", errClosed
		}
	}
}

// drain takes a change already signalled, which the prompt about to be
// shown holds.
func drain(changed <-chan struct{}) {
	select {
	case <-changed:
	default:
	}
}

// ask shows the prompt under the screen prog draws and returns the line
// typed at it.
func (t *TUI) ask(ctx context.Context, prompt func() promptMsg, changed <-chan struct{}) (string, error) {
	ch := make(chan string, 1)
	send := func() {
		t.mu.Lock()
		msg := prompt()
		drain(changed)
		t.mu.Unlock()
		msg.reply = ch
		t.prog.Send(msg)
	}
	send()
	for {
		select {
		case l := <-ch:
			t.mu.Lock()
			t.notes = nil
			t.refresh()
			t.mu.Unlock()
			return l, nil
		case <-changed:
			send()
		case <-ctx.Done():
			t.prog.Send(promptMsg{})
			return "", ctx.Err()
		case <-t.eof:
			return "", errClosed
		}
	}
}

func (t *TUI) showPrompt() {
	if t.drawn {
		t.redraw()
		return
	}
	io.WriteString(t.out, t.prompt)
}

// Collect is the inputs form. It asks, in the file's order, for each static
// input the command line did not give and each one it gave wrong, then asks
// again for any that try rejects, until try accepts them all.
func (t *TUI) Collect(ctx context.Context, inputs []spec.Input, given map[string]any, initial []spec.InputError, try func(map[string]any) []spec.InputError) error {
	if err := unknown(inputs, initial); err != nil {
		return err
	}
	errs := initial
	for _, in := range inputs {
		if _, ok := given[in.Name]; !ok {
			errs = append(errs, spec.InputError{Field: in.Name, Missing: true})
		}
	}
	values := map[string]any{}
	for len(errs) > 0 {
		for _, in := range inputs {
			e, ok := errFor(errs, in.Name)
			if !ok {
				continue
			}
			if !e.Missing {
				t.printf("%s: %s\n", e.Field, e.Msg)
			}
			v, err := t.field(ctx, in)
			if err != nil {
				return err
			}
			values[in.Name] = v
		}
		errs = try(values)
		if err := unknown(inputs, errs); err != nil {
			return err
		}
	}
	return nil
}

func errFor(errs []spec.InputError, name string) (spec.InputError, bool) {
	for _, e := range errs {
		if e.Field == name {
			return e, true
		}
	}
	return spec.InputError{}, false
}

// unknown fails on an error about a field that is not an input, which no
// answer in the form can put right.
func unknown(inputs []spec.Input, errs []spec.InputError) error {
	for _, e := range errs {
		if _, ok := find(inputs, e.Field); !ok {
			return fmt.Errorf("%s %s", e.Field, e.Msg)
		}
	}
	return nil
}

func find(inputs []spec.Input, name string) (spec.Input, bool) {
	for _, in := range inputs {
		if in.Name == name {
			return in, true
		}
	}
	return spec.Input{}, false
}

// field asks for one input until its text converts and fits its bounds.
// An empty line takes the default, when there is one.
func (t *TUI) field(ctx context.Context, in spec.Input) (any, error) {
	prompt := fmt.Sprintf("%s (%s): ", in.Name, Describe(in.Decl))
	if in.Description != "" {
		prompt = in.Description + "\n" + prompt
	}
	for {
		text, err := t.line(ctx, prompt)
		if err != nil {
			return nil, fmt.Errorf("no value came for the input %s: %w", in.Name, err)
		}
		if text == "" && in.Default != nil {
			return in.Default, nil
		}
		v, err := in.FromText(text)
		if err == nil {
			return v, nil
		}
		t.printf("%s: %v\n", in.Name, err)
	}
}

// Describe says an input's type and bounds, as the form shows them.
func Describe(d spec.Decl) string {
	parts := []string{d.Type}
	if d.Type == "enum" {
		parts[0] = "one of " + strings.Join(d.Values, ", ")
	}
	bound := func(name string, v any) { parts = append(parts, fmt.Sprintf("%s %v", name, v)) }
	if d.MinLength != nil {
		bound("min_length", *d.MinLength)
	}
	if d.MaxLength != nil {
		bound("max_length", *d.MaxLength)
	}
	if d.Min != nil {
		bound("min", *d.Min)
	}
	if d.Max != nil {
		bound("max", *d.Max)
	}
	if d.Default != nil {
		bound("default", d.Default)
	}
	return strings.Join(parts, ", ")
}

// Ask shows the question at the prompt and returns the line typed. Questions
// asked at the same time wait their turn, and the screen lists them.
func (t *TUI) Ask(ctx context.Context, q engine.Question) (engine.Answer, error) {
	name := q.Step
	if q.Item != nil {
		name = fmt.Sprintf("%s[%d]", q.Step, *q.Item)
	}
	t.mu.Lock()
	t.waiting = append(t.waiting, name)
	if t.drawn {
		t.redraw()
	}
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		for i, w := range t.waiting {
			if w == name {
				t.waiting = append(t.waiting[:i:i], t.waiting[i+1:]...)
				break
			}
		}
		t.mu.Unlock()
	}()
	a := &asking{q: q, changed: make(chan struct{}, 1)}
	t.mu.Lock()
	if t.asks == nil {
		t.asks = map[string]*asking{}
	}
	t.asks[name] = a
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		if t.asks[name] == a {
			delete(t.asks, name)
		}
		t.mu.Unlock()
	}()
	text, err := t.lineOf(ctx, func() promptMsg { return t.questionPrompt(name, a.q) }, a.changed)
	if err != nil {
		return engine.Answer{}, err
	}
	t.mu.Lock()
	q = a.q
	t.mu.Unlock()
	return choose(q.Choices, text), nil
}

// questionPrompt is the prompt that asks q, which the screen names name:
// the question or the failure, the operator's response to it, and the
// choices, and the fix step's command or brief to edit when it offers fix.
func (t *TUI) questionPrompt(name string, q engine.Question) promptMsg {
	prompt := fmt.Sprintf("%s asks: %s\n", name, q.Ask)
	var response *engine.OperatorResponse
	if q.Failure != nil {
		response = q.Failure.Operator
		prompt = fmt.Sprintf("%s failed: %s\n", name, q.Failure.Error)
		if q.Failure.Output != "" {
			prompt += strings.TrimRight(q.Failure.Output, "\n") + "\n"
		}
		if q.Failure.Log != "" {
			prompt += "Log folder: " + q.Failure.Log + "\n"
		}
		if q.Failure.Summary != "" {
			prompt += "Explanation: " + q.Failure.Summary + "\n"
		}
		if q.Failure.Reply != "" {
			prompt += "The agent replied:\n" + strings.TrimRight(q.Failure.Reply, "\n") + "\n"
		}
		if q.Failure.SessionError != "" {
			prompt += q.Failure.SessionError + "\n"
		}
		for _, l := range OperatorLines(response) {
			prompt += l + "\n"
		}
	}
	var edit string
	if len(q.Choices) > 0 {
		prompt += "Choose " + strings.Join(markRecommended(q.Choices, response), ", ") + ", or type an answer.\n"
		if slices.Contains(q.Choices, engine.ActionFeedback) {
			prompt += "Type feedback: and your feedback to send it to the agent that did the work and run the step again.\n"
		}
		if slices.Contains(q.Choices, engine.ActionAsk) {
			prompt += "Type ask: and your question to ask the agent that did the work.\n"
		}
		if fix := fixOf(response); fix != nil && slices.Contains(q.Choices, engine.ActionFix) {
			prompt += fixHint(fix, t.prog != nil)
			edit = fixText(fix)
		}
	}
	if t.handle != nil && !t.drawn {
		prompt += "Type " + operatorKey + " and your question to ask the operator.\n"
	}
	return promptMsg{text: prompt + "> ", edit: edit}
}

// choose is the answer text typed: the choice it names, in any case, or
// plain text. "feedback: <text>" and "ask: <text>" send the text with the
// action, when it is a choice, and so does "fix: <text>", whose text runs in
// place of the fix step's command or brief.
func choose(choices []string, text string) engine.Answer {
	if head, rest, ok := strings.Cut(text, ":"); ok {
		for _, a := range []string{engine.ActionFeedback, engine.ActionAsk, engine.ActionFix} {
			if slices.Contains(choices, a) && strings.EqualFold(strings.TrimSpace(head), a) {
				return engine.Answer{Action: a, Text: strings.TrimSpace(rest)}
			}
		}
	}
	for _, c := range choices {
		if strings.EqualFold(strings.TrimSpace(text), c) {
			return engine.Answer{Action: c}
		}
	}
	return engine.Answer{Text: text}
}

// Resume asks whether to continue from the checkpoint.
func (t *TUI) Resume(ctx context.Context, cp flow.CheckpointInfo) (bool, error) {
	finished := "nothing yet"
	if len(cp.Finished) > 0 {
		finished = strings.Join(cp.Finished, ", ")
	}
	prompt := fmt.Sprintf("%s holds a checkpoint saved %s. Finished: %s.\nContinue from it? [y/n]: ",
		cp.Dir, cp.Saved.Local().Format(time.DateTime), finished)
	for {
		text, err := t.line(ctx, prompt)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(text) {
		case "y", "yes":
			return true, nil
		case "n", "no":
			return false, nil
		}
		t.printf("Answer y to continue from the checkpoint, or n to start from the first step.\n")
	}
}

// Proceed asks whether to continue from a checkpoint although what it was
// saved from changed.
func (t *TUI) Proceed(ctx context.Context, dir, why string) (bool, error) {
	paint := painter(t.color)
	prompt := fmt.Sprintf("%s\n%s\nProceed anyway? Finished steps are not run again, even if they changed. [y/N]: ",
		paint(yellow+bold, "Cannot continue cleanly from the checkpoint in "+dir+":"), paint(yellow, why))
	for {
		text, err := t.line(ctx, prompt)
		if err != nil {
			return false, err
		}
		switch strings.ToLower(text) {
		case "y", "yes":
			return true, nil
		case "", "n", "no":
			return false, nil
		}
		t.printf("Answer y to proceed anyway, or n to stop.\n")
	}
}

// Changed redraws the step list. A child run's events come with no steps,
// and are listed under the parent's.
func (t *TUI) Changed(ev engine.Event, steps []engine.StepState) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.changes = engine.Latest(t.changes, ev.Run)
	if steps != nil {
		t.steps = steps
	} else {
		t.child(ev)
	}
	t.prune()
	t.redraw()
}

func (t *TUI) child(ev engine.Event) {
	if ev.Item != nil {
		return
	}
	for i, c := range t.children {
		if c.Step == ev.Step {
			t.children[i] = ev
			return
		}
	}
	t.children = append(t.children, ev)
}

func (t *TUI) redraw() {
	t.drawn = true
	if t.prog != nil {
		t.refresh()
		return
	}
	top, bottom := t.frame(0, false)
	text := clear + strings.Join(append(top, bottom...), "\n") + "\n"
	if t.prompt != "" {
		text += "\n" + t.prompt
	}
	if t.questioning {
		text += "\n" + operatorPrompt
	}
	io.WriteString(t.out, text)
}

// snapshot is what the screen shows, copied so prog can draw it while the
// run goes on.
type snapshot struct {
	title    string
	version  string
	steps    []engine.StepState
	children []engine.Event
	// changes is the run's total as the step events carry it.
	changes *engine.Changes
	tail    []string
	detail  *detail
	notes   []string
	waiting []string
	op      opView
}

func (t *TUI) snap() snapshot {
	steps := make([]engine.StepState, len(t.steps))
	for i, s := range t.steps {
		steps[i] = s
		steps[i].Items = slices.Clone(s.Items)
	}
	return snapshot{title: t.title, version: t.version, steps: steps, children: slices.Clone(t.children), changes: t.changes, tail: slices.Clone(t.tail),
		detail: t.detail(), notes: slices.Clone(t.notes), waiting: slices.Clone(t.waiting), op: t.op.clone()}
}

// tokensNote is the run's tokens for the title line, or nothing before an
// agent has spent any.
func tokensNote(steps []engine.StepState) string {
	total := engine.TotalTokens(steps)
	if total == nil {
		return ""
	}
	return "  tokens: " + total.String()
}

// changesNote is the run's changes for the title line, or nothing before an
// agent has changed or read anything.
func changesNote(c *engine.Changes) string {
	if c == nil {
		return ""
	}
	return "  changes: " + c.String()
}

// titleLine heads the screen: the program, the run's title once its
// operator set one, the looprail file and the run's tokens, with the
// version at the right edge when the window is wide enough for it.
func (s snapshot) titleLine(width int, paint func(code, text string) string) string {
	tokens := tokensNote(s.steps) + changesNote(s.changes)
	head := "looprail  "
	line := paint(bold, "looprail") + "  "
	if title := strings.Join(strings.Fields(clean(s.op.title)), " "); title != "" {
		head += title + "  "
		line += paint(bold, title) + "  "
	}
	line += paint(dim, s.title) + paint(cyan, tokens)
	if s.version == "" {
		return line
	}
	gap := "  "
	if pad := width - len([]rune(head+s.title+tokens+s.version)); width > 0 && pad > 2 {
		gap = strings.Repeat(" ", pad)
	}
	return line + gap + paint(dim, s.version)
}

func (t *TUI) frame(width int, color bool) (top, bottom []string) {
	return t.snap().frame(width, color)
}

// frame is the whole screen as lines, fitted to width columns when width is
// above 0: top is the step list, bottom what goes under it.
func (s snapshot) frame(width int, color bool) (top, bottom []string) {
	paint := painter(color)
	top = append(top, s.titleLine(width, paint), "")
	if len(s.steps) > 0 {
		top = append(top, renderTable(s.steps, time.Now(), tableOpts{color: color, width: width, notes: s.op.notes})...)
	}
	for _, c := range s.children {
		top = append(top, "    "+eventLine(c))
		if note := s.op.notes[c.Step]; note != "" {
			top = append(top, noteLine(note, width, paint))
		}
	}
	if s.op.note != "" {
		top = append(top, paint(cyan, fit("  operator: "+noteText(s.op.note), width)))
	}
	for _, e := range stepErrors(s.steps) {
		top = append(top, paint(red, fit("  ! "+e, width)))
	}
	if s.op.failed != "" {
		top = append(top, paint(red, fit("  ! the operator failed: "+cut(s.op.failed), width)))
	}
	if len(s.waiting) > 1 {
		bottom = append(bottom, "", paint(yellow, "Waiting for an answer: "+strings.Join(s.waiting, ", ")))
	}
	if len(s.notes) > 0 {
		bottom = append(bottom, "")
		for _, n := range s.notes {
			bottom = append(bottom, wrap(n, width)...)
		}
	}
	bottom = append(bottom, s.op.render(width, paint)...)
	if p := s.pane(); p != nil {
		bottom = append(bottom, p.render(width, paint)...)
	}
	return top, bottom
}

var marks = map[string]string{
	engine.Pending: "  ", engine.Running: "..", engine.Passed: "ok",
	engine.Failed: "!!", engine.Skipped: "--",
}

// StepLine is one row of the step list: status, name, loops, and whether a
// gate accepted or a harness was limited.
func StepLine(s engine.StepState) string {
	line := fmt.Sprintf("  %-2s %-8s %s", marks[s.Status], s.Status, stepLabel(s))
	if s.Error != "" && s.Status == engine.Failed {
		line += ": " + cut(s.Error)
	}
	return line
}

// stepLabel is a step's name with its loop, items, accepted, limited and
// failover notes, without the error of a failed step.
func stepLabel(s engine.StepState) string {
	line := s.Name
	if s.Loops > 1 {
		line += fmt.Sprintf("  loop %d", s.Loops)
	}
	if len(s.Items) > 0 {
		done := 0
		for _, it := range s.Items {
			if it.Status == engine.Passed || it.Status == engine.Skipped {
				done++
			}
		}
		line += fmt.Sprintf("  %d/%d items", done, len(s.Items))
	}
	if s.Accepted {
		line += "  accepted"
	}
	if s.Outcome == engine.Limited || s.Outcome == engine.Rejected {
		line += "  " + s.Outcome
	}
	if s.Failover != "" {
		line += "  failover " + s.Failover
	}
	return line
}

// stepErrors lists the failed steps' errors, one line each, to show under
// the table where they cannot stretch its columns.
func stepErrors(steps []engine.StepState) []string {
	var out []string
	for _, s := range steps {
		if s.Error != "" && s.Status == engine.Failed {
			out = append(out, s.Name+": "+cut(s.Error))
		}
	}
	return out
}

func eventLine(ev engine.Event) string {
	return StepLine(engine.StepState{Name: ev.Step, Status: ev.Status, Loops: ev.Loops, Accepted: ev.Accepted, Outcome: ev.Outcome, Error: ev.Error})
}

func cut(s string) string {
	s = clean(s)
	if len(s) > lineWidth {
		return s[:lineWidth] + "..."
	}
	return s
}

// clean turns tabs and newlines into spaces and drops other control
// characters, so s stays on one line.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\t' || r == '\n' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

// Write keeps the last lines that commands and harnesses wrote, shown in the
// pane at the next redraw while no unit shows its own. All of it is also in
// the run folder.
func (t *TUI) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	text := t.partial + string(p)
	parts := strings.Split(text, "\n")
	t.partial = parts[len(parts)-1]
	for _, l := range parts[:len(parts)-1] {
		if l = strings.TrimRight(l, "\r"); l != "" {
			t.tail = append(t.tail, cut(l))
		}
	}
	t.tail = keep(t.tail)
	if !t.drawn {
		io.WriteString(t.out, strings.Join(parts[:len(parts)-1], "\n"))
		if len(parts) > 1 {
			io.WriteString(t.out, "\n")
		}
	}
	return len(p), nil
}

// Done ends the screen with the exit code, below the last step list, and a
// run that passed with its outputs and the banner. With an operator and a
// terminal, it then offers Self-reflect. A question to the operator still
// unanswered is dropped, so its answer never draws over the end.
func (t *TUI) Done(exit int) {
	t.mu.Lock()
	if t.opCancel != nil {
		t.opCancel()
	}
	t.mu.Unlock()
	t.done(exit)
	t.offerReflect()
}

func (t *TUI) done(exit int) {
	close(t.stop)
	if t.prog != nil {
		t.prog.Quit()
		<-t.eof
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.prog != nil {
		top, bottom := t.frame(0, t.color)
		io.WriteString(t.out, strings.Join(append(top, bottom...), "\n")+"\n")
	} else if t.drawn {
		t.prompt = ""
		t.redraw()
	}
	verdict := "every step passed or was skipped"
	switch exit {
	case 1:
		verdict = "a step failed"
	case 2:
		verdict = "the run could not start"
	}
	fmt.Fprintf(t.out, "\nlooprail: exit %d, %s\n", exit, verdict)
	if exit == 0 {
		io.WriteString(t.out, finish(t.steps, t.color))
	}
}
