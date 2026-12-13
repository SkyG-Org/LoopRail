package attach

// The replay of a run folder with no events.jsonl lasts one release: the
// release after the one whose runner writes events.jsonl drops this file,
// legacy and ErrNoReplies, as every run folder an attach still reads then
// was written with its events.

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// ErrNoReplies is what a reply to a replayed run fails with.
var ErrNoReplies = errors.New("the run folder has no events.jsonl: an older looprail wrote it, so the run is only shown and takes no reply")

const (
	// replayPoll is how often a replay reads the record again while a
	// process holds the run folder.
	replayPoll = 500 * time.Millisecond
	// moveGrace is how long legacy waits for the events of a run folder a
	// runner holds: the runner writes its record a moment before it moves
	// its events in.
	moveGrace = 2 * time.Second
)

// legacy says dir is a run folder an older looprail wrote: it holds a
// state.json and no events.jsonl.
func legacy(ctx context.Context, dir string) bool {
	if !isFile(filepath.Join(dir, rundir.StateFile)) {
		return false
	}
	deadline := time.Now().Add(moveGrace)
	for !isFile(filepath.Join(dir, rundir.EventsFile)) {
		if !rundir.Running(dir) || time.Now().After(deadline) {
			return true
		}
		select {
		case <-ctx.Done():
			return true
		case <-time.After(50 * time.Millisecond):
		}
	}
	return false
}

func isFile(p string) bool {
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// replay hands front the events of the run folder dir made from its record:
// the run event, the design as the record has it, every step as it ended
// or stands, the questions still open, what the operator did and its turns,
// and done once the run ended and its operator stopped.
// It reads the record again every poll while a process holds the folder,
// and sends each line only when it changed. caught is called after the
// lines of each read; Attach calls the front end's once. It writes nothing.
func replay(ctx context.Context, dir string, front Front, poll time.Duration, caught func()) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	r := newReplayer(abs, front)
	st, err := rundir.Read(abs)
	if err != nil {
		return err
	}
	for {
		// owned is whether a process still writes the folder, not whether
		// the run is live (rundir.Live): the process holds it after the
		// run ended, while its operator finishes its turns.
		owned := rundir.Owned(abs)
		ended := r.poll(st, owned)
		caught()
		if ended {
			return nil
		}
		if !owned {
			// The run's process may have finished the record after it was
			// read and before it let go of the folder.
			if again, err := rundir.Read(abs); err == nil {
				r.poll(again, false)
			}
			return nil
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(poll):
		}
		if next, err := rundir.Read(abs); err == nil {
			st = next
		}
	}
}

// replayer is what a replay sent so far.
type replayer struct {
	dir   string
	front Front
	// sent is the line last sent, by what it is about: the run, a step or
	// an item.
	sent map[string]string
	// open are the questions sent and not yet closed, by id.
	open map[string]bool
	// ops reads the run's own records, for what its operator did.
	ops *logs.Follower
	// ended are the operator's turns sent as ended, and running the
	// numbers of those sent as the turns it takes.
	ended   map[int]bool
	running string
	done    bool
}

// newReplayer is a replayer of the run folder dir, an absolute path, that
// sent nothing yet.
func newReplayer(dir string, front Front) *replayer {
	return &replayer{dir: dir, front: front, sent: map[string]string{}, open: map[string]bool{},
		ops: logs.NewFollower(dir, logs.NoNested()), ended: map[int]bool{}}
}

// emit hands front one line.
func (r *replayer) emit(v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		return
	}
	line, err := events.Decode(raw)
	r.front.Event(raw, line, err)
}

// once emits v unless the line last sent about key was the same.
func (r *replayer) once(key string, v any) {
	raw, err := json.Marshal(v)
	if err != nil || r.sent[key] == string(raw) {
		return
	}
	r.sent[key] = string(raw)
	r.emit(v)
}

// poll sends what changed in st and the run folder since the last poll,
// and says whether the run ended, after its done event. It sends the pause
// as rundir.ShownPause says: none once the run ended or its process died.
func (r *replayer) poll(st rundir.State, owned bool) bool {
	if r.done {
		return true
	}
	runs := append([]rundir.ChildRun{{State: st}}, rundir.ChildRuns(r.dir)...)
	run := events.Run{Event: "run", State: events.RunRunning, Dir: r.dir, Logs: "logs", Checkpoint: rundir.CheckpointFile,
		Inputs: map[string]map[string]any{}}
	run.Pause = rundir.ShownPause(r.dir, st.Exit, st.Pause)
	for _, c := range runs {
		run.Inputs[c.Prefix] = maps.Clone(c.State.Inputs)
	}
	run.Title, run.TitleBy = st.ShownTitle()
	r.once("run", run)
	r.once("design", design(st, runs[1:]))
	for _, c := range runs {
		for _, s := range c.State.Steps {
			r.steps(c, s, st)
		}
	}
	r.questions(runs[1:])
	r.operator()
	r.turns()
	// The record has the run's exit before its operator ended: while the
	// process that owns it still runs the operator, as it writes its
	// closing note on the run, the run has not ended for a front end.
	if st.Exit == nil || owned && st.Operator != nil && st.Operator.State == rundir.OperatorRunning {
		return false
	}
	run.State, run.Pause = events.RunDone, ""
	if st.End == rundir.EndCancelled || st.End == rundir.EndInterrupted {
		run.Signals = SignalKeepers(rundir.WaitingSignals(r.dir))
	}
	r.once("run", run)
	r.emit(events.Done{Event: "done", Exit: *st.Exit, End: st.End, Changes: changes(st.Changes), Outputs: st.Outputs, WaitMs: st.WaitMs})
	r.done = true
	return true
}

// design is the design event of the run's records: its looprail, its
// file, and its own steps and those of the looprail steps' runs found so
// far, with their kinds, each looprail step with the looprail it runs. The
// records keep no more of it. A looprail step's run found later sends it
// again, grown, which a front end's model takes as it takes the first.
func design(st rundir.State, runs []rundir.ChildRun) events.Design {
	file := recordedFile(st, st.Project)
	d := events.Design{Event: "design", Looprail: st.Looprail, Path: file, Steps: []events.DesignStep{}}
	at := map[string]int{}
	add := func(name, kind string) {
		if _, ok := at[name]; !ok {
			at[name] = len(d.Steps)
			d.Steps = append(d.Steps, events.DesignStep{Step: name, Kind: kind})
		}
	}
	for _, s := range st.Steps {
		add(s.Name, s.Kind)
	}
	for _, c := range runs {
		prefix := itemIndex.ReplaceAllString(c.Prefix, "")
		if prefix == "" {
			continue
		}
		if i, ok := at[strings.TrimSuffix(prefix, "/")]; ok && d.Steps[i].Runs == nil {
			d.Steps[i].Runs = &events.DesignRuns{Looprail: c.State.Looprail, Path: recordedFile(c.State, st.Project)}
		}
		for _, s := range c.State.Steps {
			add(prefix+s.Name, s.Kind)
		}
	}
	return d
}

// itemIndex is the item of a looprail step in a prefix, as [2] in
// checks[2]/, which the design leaves out.
var itemIndex = regexp.MustCompile(`\[\d+\]`)

// recordedFile is the looprail file a record names, absolute when the
// record or project says where it is.
func recordedFile(st rundir.State, project string) string {
	file := st.File
	if file != "" && !filepath.IsAbs(file) {
		if st.Project != "" {
			project = st.Project
		}
		if project != "" {
			file = filepath.Join(project, file)
		}
	}
	return file
}

// steps sends the events of the step s of the run c, and of its items.
// top is the run's own record, whose changes and notes they carry.
func (r *replayer) steps(c rundir.ChildRun, s engine.StepState, top rundir.State) {
	name, key := c.Prefix+s.Name, c.Prefix+s.Name
	ev := events.Step{Event: "step", Step: name, Status: s.Status, Loops: s.Loops, Error: s.Error, Outcome: s.Outcome,
		Started: s.Started, Finished: s.Finished, Model: s.Model, Brief: s.Brief, Input: s.Input, Output: s.Output,
		Tokens: tokens(s.Tokens), Changes: changes(s.Changes), Run: changes(top.Changes), Files: files(s.Files),
		Waiting: s.Waiting, Retry: s.Retry, Feedback: s.Feedback, Session: s.Session, Failover: s.Failover}
	if s.Kind == spec.KindShellGate || s.Kind == spec.KindAgentGate {
		accepted := s.Accepted
		ev.Accepted = &accepted
	}
	ended := s.Status != engine.Running && s.Status != engine.Pending
	if c.Looped != "" {
		ev.LoopPath = c.Looped + s.Name
		key = ev.LoopPath
	}
	if ended {
		switch {
		case s.Outputs != nil:
			ev.Outputs = s.Outputs
		case s.Entries != nil:
			ev.Outputs = map[string]any{"entries": s.Entries}
		}
	}
	if top.Operator != nil && c.Prefix == "" {
		ev.Note = top.Operator.Notes[s.Name]
	}
	each := c.State.Each[s.Name]
	perItem := len(s.Items) > 0 || len(each) > 0
	if !perItem && s.Loops > 0 {
		ev.Log, ev.OutputLog = r.unitLogs(c, s, nil)
	}
	r.once("step "+key, ev)
	for _, it := range s.Items {
		i := it.Index
		item := events.Step{Event: "step", Step: name, LoopPath: ev.LoopPath, Item: &i, Status: it.Status, Loops: s.Loops, Error: it.Error, Outcome: it.Outcome}
		if it.Status != engine.Running && it.Status != engine.Pending {
			item.Outputs = it.Outputs
		}
		if i < len(each) {
			item.Label = label(each[i])
		}
		item.Log, item.OutputLog = r.unitLogs(c, s, &i)
		r.once("step "+key+"["+strconv.Itoa(i)+"]", item)
	}
}

// unitLogs are the log folder and, for a step that runs commands, the output.log of the
// latest run of step s of the run c, or of its item, relative to the run
// folder, each empty when the run folder holds none.
func (r *replayer) unitLogs(c rundir.ChildRun, s engine.StepState, item *int) (log, output string) {
	producer := url.PathEscape(s.Name) + "~" + strconv.Itoa(s.Loops)
	if item != nil {
		producer += "~" + strconv.Itoa(*item)
	}
	runDir := filepath.Join(r.dir, filepath.FromSlash(c.Rel))
	matches, _ := filepath.Glob(filepath.Join(runDir, "logs", "*", producer))
	slices.Sort(matches)
	if len(matches) > 0 {
		session := filepath.Base(filepath.Dir(matches[len(matches)-1]))
		log = path.Join(c.Rel, "logs", session, producer)
	}
	// A wait step keeps an output.log only on until.command, as isFile finds.
	if s.Kind != spec.KindShell && s.Kind != spec.KindShellGate && s.Kind != spec.KindWait {
		return log, ""
	}
	unit := path.Join(c.Rel, "steps", url.PathEscape(s.Name), strconv.Itoa(s.Loops))
	if s.Retry > 0 {
		unit = path.Join(unit, "retry-"+strconv.Itoa(s.Retry))
	}
	if item != nil {
		unit = path.Join(unit, "items", strconv.Itoa(*item))
	}
	if isFile(filepath.Join(r.dir, filepath.FromSlash(unit), engine.OutputLog)) {
		output = path.Join(unit, engine.OutputLog)
	}
	return log, output
}

// questions sends each question still open in the latest sessions of the
// run and children, the runs of its looprail steps, as
// rundir.NestedActivity lists them, once, and closes each sent that is no
// longer. A failed read of the run's own log changes nothing: the next poll
// reads it again.
func (r *replayer) questions(children []rundir.ChildRun) {
	open := map[string]bool{}
	a, err := rundir.NestedActivity(r.dir, children)
	if err != nil {
		return
	}
	for _, q := range a.Open {
		open[q.ID] = true
		ev := events.Question{Event: "question", ID: q.ID, Step: q.Step, Item: q.Item, Ask: q.Ask, Choices: q.Choices,
			Source: q.Source, Kind: q.Kind, Options: OptionsOf(q.Options), Schema: q.Schema, Default: q.Default,
			Attachments: AttachmentsOf(q.Attachments), Proposal: ProposalOf(q.Proposal),
			WaitingOn: q.WaitingOn, Description: q.Description, Until: q.Until, Since: q.Since,
			Attempt: q.Attempt, Attempts: q.Attempts, Timeout: q.Timeout, TimeoutAt: q.TimeoutAt, RetryAt: q.RetryAt, TakesSignal: q.Signal, Runs: q.Command}
		if q.API != nil {
			api := events.WaitAPI(*q.API)
			ev.API = &api
		}
		if q.Failure != nil {
			ev.Failure = &events.Failure{}
			if b, err := json.Marshal(q.Failure); err == nil {
				json.Unmarshal(b, ev.Failure)
			}
		}
		r.open[q.ID] = true
		r.once("question "+q.ID, ev)
	}
	for _, id := range slices.Sorted(maps.Keys(r.open)) {
		if !open[id] {
			delete(r.open, id)
			r.emit(events.Closed{Event: "closed", ID: id})
		}
	}
}

// operator sends what the run's operator did, as the run's own records
// written since the last poll hold it.
func (r *replayer) operator() {
	recs, _ := r.ops.Read()
	for _, rec := range recs {
		if rec.Kind != logs.KindOperator {
			continue
		}
		var d logs.OperatorData
		if json.Unmarshal(rec.Data, &d) != nil {
			continue
		}
		r.emit(events.Operator{Event: "operator", Kind: d.Event, Step: rec.Step, Item: rec.Item, Text: cut(strings.TrimSpace(rec.Text)),
			Tokens: logTokens(d.Tokens), Seconds: d.Seconds, Verdict: d.Verdict, Edited: d.Edited})
	}
}

// turns sends each of the operator's turns that ended, once, and every
// turn that has not ended as the turns it takes, the oldest as current. A
// turn's lines are in its folder, which the event names.
func (r *replayer) turns() {
	f, err := operator.Open(r.dir)
	if err != nil {
		return
	}
	all, err := f.Turns()
	if err != nil || len(all) == 0 {
		return
	}
	for _, t := range all {
		if t.Ended != nil && !r.ended[t.N] {
			r.ended[t.N] = true
			r.emit(events.OperatorTurn{Event: "operator_turn", Turn: turn(t)})
		}
	}
	var running []events.Turn
	var ns []string
	for _, t := range all {
		if t.Ended == nil {
			running = append(running, turn(t))
			ns = append(ns, strconv.Itoa(t.N))
		}
	}
	if key := strings.Join(ns, ","); key != r.running {
		r.running = key
		ev := events.OperatorWork{Event: "operator_work", Running: running}
		if len(running) > 0 {
			ev.Current = &running[0]
		}
		r.emit(ev)
	}
}

func turn(t operator.TurnRecord) events.Turn {
	return events.Turn{ID: "turn-" + strconv.Itoa(t.N), Kind: string(t.Kind), Step: t.Step, Item: t.Item, Steps: t.Steps, Ask: t.Ask, Queued: t.Queued,
		Started: t.Started, Ended: t.Ended, Outcome: t.Outcome, Verdict: t.Verdict, Error: t.Error, Dir: operator.TurnRel(t.N)}
}

func label(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return cut(string(b))
}

func cut(text string) string {
	if r := []rune(text); len(r) > events.LineMax {
		return string(r[:events.LineMax]) + "…"
	}
	return text
}

func tokens(t *engine.Tokens) *events.Tokens {
	if t == nil {
		return nil
	}
	return &events.Tokens{In: t.In, Out: t.Out, Context: t.Context, Unknown: t.Unknown}
}

func logTokens(t *logs.Tokens) *events.Tokens {
	if t == nil {
		return nil
	}
	return &events.Tokens{In: t.In, Out: t.Out, Context: t.Context, Unknown: t.Unknown}
}

func changes(c *engine.Changes) *events.Changes {
	if c == nil {
		return nil
	}
	return &events.Changes{Added: c.Added, Removed: c.Removed, FilesEdited: c.FilesEdited, FilesRead: c.FilesRead}
}

func files(f *engine.Files) *events.Files {
	if f == nil {
		return nil
	}
	return &events.Files{Read: f.Read, ReadDropped: f.ReadDropped, Edited: f.Edited, EditedDropped: f.EditedDropped,
		Commands: f.Commands, CommandsDropped: f.CommandsDropped}
}
