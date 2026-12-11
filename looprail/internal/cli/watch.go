package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/live"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/term"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
)

// watchRecords is how many of the run's last log records a live screen
// shows.
const watchRecords = 10

// watcher is the front end of runs status --watch: it attaches to the run
// in a run folder and follows its events until the run ends. live redraws
// a screen in place from the model, on screen's live region, with the
// run's last log records, which the content reader follows, under the
// steps; otherwise it prints a line per change.
type watcher struct {
	dir    string
	out    io.Writer
	live   bool
	screen *ui.Out
	region *ui.Region
	// poll is how often a run folder with no events.jsonl is read again,
	// as attach.ReplayPoll says: the events of any other run wake the
	// watcher.
	poll time.Duration
	// wrap wraps the front end, for a test.
	wrap frontWrap

	adapter *attach.Adapter
	reader  *content.Reader
	// follow ends the follow of the records, and followed waits for it.
	follow   context.Context
	followed sync.WaitGroup

	// The fields below are read and written under the adapter's lock.
	//
	// begun says the watcher printed the line it begins with, or drew a
	// screen. seen is the last state printed of each step, and of what a
	// key no step name can be names; asked the questions and responses
	// printed.
	begun  bool
	seen   map[string]string
	asked  map[string]bool
	recent []string
}

func (w *watcher) run(ctx context.Context) int {
	w.seen, w.asked = map[string]string{}, map[string]bool{}
	w.adapter = attach.Adapt(w)
	follow, stop := context.WithCancel(ctx)
	w.follow = follow
	err := attachFront(ctx, followStatusWatch, w.dir, w.adapter, w.wrap, attach.ReplayPoll(w.poll))
	stop()
	w.followed.Wait()
	code := 0
	w.adapter.Read(func(run *model.Run) { code = w.end(ctx, run, err) })
	return code
}

func (w *watcher) Mode() string { return "watch" }

// Attached starts the follow of the run's records on a live screen.
func (w *watcher) Attached(_ func([]byte) error, reader *content.Reader) {
	w.reader = reader
	if !w.live {
		return
	}
	last, more, err := reader.FollowRun(w.follow, watchRecords)
	if err != nil {
		return
	}
	for _, r := range last {
		w.recent = append(w.recent, term.RecordLine(r))
	}
	w.followed.Add(1)
	go func() {
		defer w.followed.Done()
		for r := range more {
			batch := []string{term.RecordLine(r)}
		drain:
			for {
				select {
				case r, ok := <-more:
					if !ok {
						break drain
					}
					batch = append(batch, term.RecordLine(r))
				default:
					break drain
				}
			}
			w.adapter.Read(func(run *model.Run) {
				w.keep(batch)
				if w.begun {
					w.draw(run)
				}
			})
		}
	}()
}

// Changed prints or draws what an event changed.
func (w *watcher) Changed(run *model.Run, _ model.Change) {
	if w.live {
		w.begun = true
		w.draw(run)
		return
	}
	w.changes(run)
}

// end is how the watch ends once the attach did: the run ended, the
// person stopped watching, or the run's process died before it finished.
func (w *watcher) end(ctx context.Context, run *model.Run, err error) int {
	if w.live && w.begun && w.reader != nil {
		// The follow may not have carried the last records yet.
		if recs, err := w.reader.RunRecords(watchRecords); err == nil {
			w.recent = nil
			for _, r := range recs {
				w.recent = append(w.recent, term.RecordLine(r))
			}
		}
		w.draw(run)
	}
	if w.region != nil {
		w.region.Close()
	}
	switch {
	case run.Exit != nil:
		return w.finish(run)
	case ctx.Err() != nil:
		fmt.Fprintln(w.out, "looprail: stopped watching; the run goes on")
		return 130
	case err != nil:
		w.screen.Error(err.Error())
		return 2
	case run.State == "" && len(run.Steps) == 0:
		w.screen.Error(w.dir + " holds no run: it has neither events nor a record")
		return 2
	}
	return w.dead(run)
}

// begin prints the line the watch begins with once the design names the
// looprail, or at once when must is set, before another line.
func (w *watcher) begin(run *model.Run, must bool) {
	if w.begun || run.Design == nil && !must {
		return
	}
	w.begun = true
	fmt.Fprintf(w.out, "watching %s in %s\n", looprailOf(run), w.dir)
}

// line prints one line of the watch, after the time.
func (w *watcher) line(run *model.Run, format string, args ...any) {
	w.begin(run, true)
	fmt.Fprintf(w.out, "%s  %s\n", time.Now().Format(time.TimeOnly), fmt.Sprintf(format, args...))
}

func (w *watcher) changes(run *model.Run) {
	w.begin(run, false)
	now := time.Now()
	for _, s := range run.Steps {
		if strings.Contains(s.Name, "/") {
			continue
		}
		was, ok := w.seen[s.Name]
		if !ok {
			was = model.Pending
		}
		w.seen[s.Name] = s.Status
		if s.Status == was {
			continue
		}
		if s.Finished != nil {
			w.line(run, "%s  %s  %s", s.Name, s.Status, model.Elapsed(s.Started, s.Finished, now))
		} else {
			w.line(run, "%s  %s", s.Name, s.Status)
		}
	}
	// The pause has a key no step name can be.
	if pause, was := shownPause(w.dir, run), w.seen["\x00pause"]; run.Exit == nil && pause != was {
		w.seen["\x00pause"] = pause
		w.line(run, "the run is %s", cmp.Or(pause, "resumed"))
	}
	for _, wt := range run.Waits {
		if key := "\x00wait\x00" + wt.ID; !w.asked[key] {
			w.asked[key] = true
			w.line(run, "%s  %s", waitLabel(wt), waitText(wt))
		}
	}
	for _, q := range waitingQuestions(run) {
		key := questionLabel(q) + "\x00" + q.Ask
		if !w.asked[key] {
			w.asked[key] = true
			if aq, ok := typedQuestionOf(q); ok {
				asker := questionLabel(q)
				if aq.Agent {
					asker += "'s agent"
				}
				w.line(run, "%s asks a %s question: %s (answer: %s)", asker, aq.Kind, firstLine(q.Ask), w.typedAnswer(q, aq))
				for _, l := range optionLines(aq.Options) {
					w.line(run, "%s  %s", questionLabel(q), l)
				}
			} else {
				w.line(run, "%s asks: %s (answer it in the harness)", questionLabel(q), firstLine(q.Ask))
			}
		}
		// The proposal comes with a revision of the question, under its id.
		if p := q.Proposal; p != nil && !w.asked["\x00proposal\x00"+q.ID] {
			w.asked["\x00proposal\x00"+q.ID] = true
			text := "it proposes"
			if p.Value != nil {
				text += " " + rundir.JSONText(p.Value)
			}
			if p.Text != "" {
				text += ", with: " + firstLine(p.Text)
			}
			w.line(run, "%s  operator: %s; a person decides", questionLabel(q), text)
		}
		// The response comes with a revision of the question, under its id.
		if r := responseOf(q); r != nil && !w.asked["\x00response\x00"+q.ID] {
			w.asked["\x00response\x00"+q.ID] = true
			w.line(run, "%s  operator: %s", questionLabel(q), term.ResponseLine(r))
		}
	}
	w.operatorChanges(run)
}

// operatorChanges prints a line for the run's title the operator set, one
// for each new note and each new status update of the operator, and one
// when it failed. Their keys in seen start with a byte no step name can.
func (w *watcher) operatorChanges(run *model.Run) {
	if run.Title != "" && w.seen["\x00title"] != run.Title {
		w.seen["\x00title"] = run.Title
		w.line(run, "run  title: %s", run.Title)
	}
	// The run's own note goes under the empty name, which sorts first.
	notes := stepNotes(run)
	if op := run.Operator; op != nil {
		notes[""] = op.Note
	}
	for _, step := range slices.Sorted(maps.Keys(notes)) {
		note, key := notes[step], "\x00note\x00"+step
		if note == "" || w.seen[key] == note {
			continue
		}
		w.seen[key] = note
		w.line(run, "%s  operator: %s", cmp.Or(step, "run"), note)
	}
	// An update is known by all it says, as the status event carries it.
	if op := run.Operator; op != nil && op.Status != nil {
		key, _ := json.Marshal(op.Status)
		if w.seen["\x00update"] != string(key) {
			w.seen["\x00update"] = string(key)
			w.line(run, "run  %s", updateLine(*op.Status, time.Now()))
		}
	}
	if op := run.Operator; op != nil && op.State == model.OperatorFailed && w.seen["\x00operator"] != op.Error {
		w.seen["\x00operator"] = op.Error
		w.line(run, "the operator failed: %s", op.Error)
	}
}

// stepNotes are the operator's latest note on each step, by its name.
func stepNotes(run *model.Run) map[string]string {
	notes := map[string]string{}
	for _, s := range run.Steps {
		if s.Note != "" {
			notes[s.Name] = s.Note
		}
	}
	return notes
}

// operatorStatus is the operator's latest status update, nil for none.
func operatorStatus(run *model.Run) *events.Operator {
	if run.Operator == nil {
		return nil
	}
	return run.Operator.Status
}

// keep adds the lines of records written since to the last watchRecords.
func (w *watcher) keep(lines []string) {
	w.recent = live.Last(append(w.recent, lines...), watchRecords)
}

func (w *watcher) draw(run *model.Run) {
	now := time.Now()
	var b strings.Builder
	b.WriteString(watchHeader(w.dir, run, now))
	b.WriteString("\n\n")
	b.WriteString(term.TableWith(term.StepsOf(run), now, term.TableOpts{Notes: stepNotes(run), Status: operatorStatus(run), Waits: waitsByStep(run)}))
	if op := run.Operator; op != nil && op.Note != "" {
		fmt.Fprintf(&b, "  operator: %s\n", op.Note)
	}
	if op := run.Operator; op != nil && op.State == model.OperatorFailed {
		fmt.Fprintf(&b, "  ! the operator failed: %s\n", op.Error)
	}
	var records []string
	if len(w.recent) > 0 {
		records = append(records, "", "Last records:")
		for _, l := range w.recent {
			records = append(records, "  "+l)
		}
	}
	if w.region == nil {
		w.region = w.screen.Region()
	}
	// The questions waiting are what a person acts on, so the screen keeps
	// them whole: the records and then the steps give way first. On a screen
	// too small for the questions it keeps their asks and answers, and on one
	// too small for those, only their answers.
	waiting := w.waitingLines(run, true)
	if !w.region.Fits(waiting) {
		waiting = w.waitingLines(run, false)
	}
	if !w.region.Fits(waiting) {
		waiting = w.answerLines(run)
	}
	w.region.ScreenKeep(strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n"), waiting, records)
}

// waitingLines are the questions waiting on a live screen, each with its ask
// and its answer command, none when none waits. With full, each also has
// what it shows besides them: the operator's response, and an agent's
// question's kind, options and form.
func (w *watcher) waitingLines(run *model.Run, full bool) []string {
	qs := waitingQuestions(run)
	if len(qs) == 0 {
		return nil
	}
	lines := []string{"", "Waiting for an answer (answer it in the harness):"}
	for _, q := range qs {
		lines = append(lines, strings.Split("  "+questionLabel(q)+": "+q.Ask, "\n")...)
		if full {
			for _, l := range term.ResponseLines(responseOf(q)) {
				lines = append(lines, "    "+l)
			}
		}
		if aq, ok := typedQuestionOf(q); ok {
			if full {
				for _, l := range aq.Lines() {
					lines = append(lines, "    "+l)
				}
			}
			lines = append(lines, "    answer: "+w.typedAnswer(q, aq))
		}
	}
	return lines
}

// answerLines are the questions waiting on a screen too small for even the
// short waitingLines: a line for each. The answer commands come first,
// whole, and then each question the harness asks, its ask's first line cut
// to the width in columns, so it never takes the rows an answer command
// needs.
func (w *watcher) answerLines(run *model.Run) []string {
	var answers, asks []string
	for _, q := range waitingQuestions(run) {
		if aq, ok := typedQuestionOf(q); ok {
			answers = append(answers, questionLabel(q)+" answer: "+w.typedAnswer(q, aq))
			continue
		}
		ask := questionLabel(q) + " asks: " + firstLine(q.Ask) + " (answer it in the harness)"
		if w.screen.Width > 0 {
			ask = w.screen.Cut(ask, w.screen.Width)
		}
		asks = append(asks, ask)
	}
	return append(answers, asks...)
}

func (w *watcher) finish(run *model.Run) int {
	if !w.live {
		fmt.Fprintf(w.out, "\n%s\n\n%s", watchHeader(w.dir, run, time.Now()), term.Table(term.StepsOf(run), time.Now()))
	}
	if *run.Exit == 0 {
		return 0
	}
	return 1
}

// dead says the run's process died before it finished, and how to
// continue it from its checkpoint.
func (w *watcher) dead(run *model.Run) int {
	if !w.live {
		fmt.Fprintf(w.out, "\n%s\n\n", term.Table(term.StepsOf(run), time.Now()))
	}
	cp, err := rundir.ReadCheckpoint(w.dir)
	if err != nil {
		fmt.Fprintln(w.out, "looprail: the run's process died before it finished, and it saved no checkpoint to continue from")
		return 1
	}
	path := ""
	if run.Design != nil {
		path = run.Design.Path
	}
	fmt.Fprintf(w.out, "looprail: the run was interrupted: its process died before it finished. To continue it, run:\n  %s\n",
		runner.ResumeCommand(runner.Folder{Dir: w.dir, Path: path, Static: cp.Inputs}))
	return 1
}

func watchHeader(dir string, run *model.Run, now time.Time) string {
	state := "running"
	switch {
	case run.Exit != nil && *run.Exit == 0:
		state = "passed"
	case run.Exit != nil:
		state = fmt.Sprintf("failed (exit %d)", *run.Exit)
	case shownPause(dir, run) != "":
		state = run.Pause
	case len(waitingQuestions(run)) > 0:
		state = "waiting for an answer"
	case run.Idle():
		state = "waiting"
	}
	line := fmt.Sprintf("%s  run %s  %s", looprailOf(run), filepath.Base(dir), state)
	if last := lastStepTime(run); run.Exit == nil && !last.IsZero() {
		line += fmt.Sprintf("  last event %s ago", now.Sub(last).Round(time.Second))
	}
	if run.Changes != nil {
		line += "  changes " + model.ChangesText(run.Changes)
	}
	return line
}

// shownPause is the run's pause while a process owns its run folder, and
// none once nothing does: a run whose process died while paused sent no
// done event to clear it, and never resumes.
func shownPause(dir string, run *model.Run) string {
	if run.Exit != nil || run.Pause == "" || !rundir.Owned(dir) {
		return ""
	}
	return run.Pause
}

// looprailOf is the name of the looprail the run runs, as its design has
// it.
func looprailOf(run *model.Run) string {
	if run.Design == nil || run.Design.Looprail == "" {
		return "the looprail"
	}
	return run.Design.Looprail
}

// lastStepTime is when a step of the run last started or finished, zero
// before any did.
func lastStepTime(run *model.Run) time.Time {
	var last time.Time
	for _, s := range run.Steps {
		for _, t := range []*time.Time{s.Started, s.Finished} {
			if t != nil && t.After(last) {
				last = *t
			}
		}
	}
	return last
}

// waitingQuestions are the run's unanswered questions whose step still runs:
// a step that stopped asking left its question unanswered.
func waitingQuestions(run *model.Run) []*model.Request {
	var out []*model.Request
	for _, r := range run.Requests {
		if r.Kind != model.KindQuestion {
			continue
		}
		if s := run.Step(r.Step); s != nil && s.Status != model.Running {
			continue
		}
		out = append(out, r)
	}
	return out
}

// responseOf is the operator's response to q, nil before it responded.
func responseOf(q *model.Request) *events.OperatorResponse {
	if q.Failure == nil {
		return nil
	}
	return q.Failure.Operator
}

// typedQuestionOf is what q shows besides its ask, and whether q is typed:
// a step's agent asks it, or a human step with input, which has a kind but
// no source.
func typedQuestionOf(q *model.Request) (rundir.AgentQuestion, bool) {
	agent := q.Source == events.SourceAgent
	if !agent && q.QuestionKind == "" {
		return rundir.AgentQuestion{}, false
	}
	aq := rundir.AgentQuestion{Agent: agent, Kind: rundir.KindOf(q.QuestionKind), Schema: q.Schema, Default: q.Default}
	for _, o := range q.Options {
		aq.Options = append(aq.Options, engine.Option{ID: o.ID, Label: o.Label, Description: o.Description, Group: o.Group, Selected: o.Selected})
	}
	for _, a := range q.Attachments {
		aq.Attachments = append(aq.Attachments, engine.Attachment{Path: a.Path, Label: a.Label, Size: a.Size, Type: a.Type})
	}
	if p := q.Proposal; p != nil {
		aq.Proposal = &engine.Proposal{Value: p.Value, Text: p.Text, Evidence: p.Evidence}
	}
	return aq, true
}

// typedAnswer is the looprail runs answer command that answers the typed
// question q: a human step's takes its value with no text beside it.
func (w *watcher) typedAnswer(q *model.Request, aq rundir.AgentQuestion) string {
	if aq.Agent {
		return rundir.AnswerCommand(w.dir, q.ID, aq.Kind, q.Choices)
	}
	return rundir.StepAnswerCommand(w.dir, q.ID, aq.Kind, q.Choices)
}

// optionLines are the options, a line for each group: those with no group
// first, then each group in the order it first appears, under its name.
// Each option is its id with its label, marked when it starts selected.
func optionLines(options []engine.Option) []string {
	var groups []string
	byGroup := map[string][]string{}
	for _, o := range options {
		if _, seen := byGroup[o.Group]; !seen && o.Group != "" {
			groups = append(groups, o.Group)
		}
		part := o.ID
		if o.Label != "" {
			part += " (" + o.Label + ")"
		}
		if o.Selected {
			part += " [selected]"
		}
		byGroup[o.Group] = append(byGroup[o.Group], part)
	}
	var out []string
	if parts := byGroup[""]; len(parts) > 0 {
		out = append(out, "options: "+strings.Join(parts, ", "))
	}
	for _, g := range groups {
		out = append(out, "options under "+g+": "+strings.Join(byGroup[g], ", "))
	}
	return out
}

func questionLabel(q *model.Request) string {
	if q.Step == "" {
		return "the operator"
	}
	if q.Item == nil {
		return q.Step
	}
	return fmt.Sprintf("%s[%d]", q.Step, *q.Item)
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// waitsByStep are the run's open waits of a wait step itself, by the
// step's name: those of its items show under each item.
func waitsByStep(run *model.Run) map[string]*model.Wait {
	out := map[string]*model.Wait{}
	for _, wt := range run.Waits {
		if wt.Item == nil {
			out[wt.Step] = wt
		}
	}
	return out
}

// waitLabel names the step, or item, a wait is of.
func waitLabel(wt *model.Wait) string {
	if wt.Item != nil {
		return fmt.Sprintf("%s[%d]", wt.Step, *wt.Item)
	}
	return wt.Step
}

// waitText is what a wait step waiting on its condition shows: waiting
// for: its description (LRP-0041), and since when. No answer ends it.
func waitText(wt *model.Wait) string {
	t := "waiting for: " + wt.Description
	if wt.Since != nil {
		t += " (since " + wt.Since.Local().Format("15:04:05") + ")"
	}
	return t
}
