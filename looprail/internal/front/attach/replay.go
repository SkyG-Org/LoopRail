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

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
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
// and done once the run ended.
// It reads the record again every poll while a process holds the folder,
// and sends each line only when it changed. It writes nothing.
func replay(ctx context.Context, dir string, front Front, poll time.Duration) error {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	r := &replayer{dir: abs, front: front, sent: map[string]string{}, open: map[string]bool{},
		ops: logs.NewFollower(abs, logs.NoNested()), ended: map[int]bool{}}
	st, err := rundir.Read(abs)
	if err != nil {
		return err
	}
	for {
		owned := rundir.Owned(abs)
		if r.poll(st) {
			return nil
		}
		if !owned {
			// The run's process may have finished the record after it was
			// read and before it let go of the folder.
			if again, err := rundir.Read(abs); err == nil {
				r.poll(again)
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
// and says whether the run ended, after its done event.
func (r *replayer) poll(st rundir.State) bool {
	if r.done {
		return true
	}
	runs := append([]childRun{{st: st}}, childRuns(r.dir, "", "", "")...)
	run := events.Run{Event: "run", State: events.RunRunning, Dir: r.dir, Logs: "logs", Checkpoint: rundir.CheckpointFile,
		Pause: st.Pause, Inputs: map[string]map[string]any{}}
	for _, c := range runs {
		run.Inputs[c.prefix] = maps.Clone(c.st.Inputs)
	}
	run.Title, run.TitleBy = st.ShownTitle()
	r.once("run", run)
	r.once("design", design(st, runs[1:]))
	for _, c := range runs {
		for _, s := range c.st.Steps {
			r.steps(c, s, st)
		}
	}
	r.questions(runs)
	r.operator()
	r.turns()
	if st.Exit == nil {
		return false
	}
	run.State, run.Pause = events.RunDone, ""
	r.once("run", run)
	r.emit(events.Done{Event: "done", Exit: *st.Exit, End: st.End, Changes: changes(st.Changes), Outputs: st.Outputs})
	r.done = true
	return true
}

// design is the design event of the run's records: its looprail, its
// file, and its own steps and those of the looprail steps' runs found so
// far, with their kinds, each looprail step with the looprail it runs. The
// records keep no more of it. A looprail step's run found later sends it
// again, grown, which a front end's model takes as it takes the first.
func design(st rundir.State, runs []childRun) events.Design {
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
		prefix := itemIndex.ReplaceAllString(c.prefix, "")
		if prefix == "" {
			continue
		}
		if i, ok := at[strings.TrimSuffix(prefix, "/")]; ok && d.Steps[i].Runs == nil {
			d.Steps[i].Runs = &events.DesignRuns{Looprail: c.st.Looprail, Path: recordedFile(c.st, st.Project)}
		}
		for _, s := range c.st.Steps {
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
func (r *replayer) steps(c childRun, s engine.StepState, top rundir.State) {
	name, key := c.prefix+s.Name, c.prefix+s.Name
	ev := events.Step{Event: "step", Step: name, Status: s.Status, Loops: s.Loops, Error: s.Error, Outcome: s.Outcome,
		Started: s.Started, Finished: s.Finished, Model: s.Model, Brief: s.Brief, Input: s.Input, Output: s.Output,
		Tokens: tokens(s.Tokens), Changes: changes(s.Changes), Run: changes(top.Changes), Files: files(s.Files),
		Waiting: s.Waiting, Retry: s.Retry, Feedback: s.Feedback, Session: s.Session}
	if s.Kind == spec.KindShellGate || s.Kind == spec.KindAgentGate {
		accepted := s.Accepted
		ev.Accepted = &accepted
	}
	ended := s.Status != engine.Running && s.Status != engine.Pending
	if c.looped != "" {
		ev.LoopPath = c.looped + s.Name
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
	if top.Operator != nil && c.prefix == "" {
		ev.Note = top.Operator.Notes[s.Name]
	}
	each := c.st.Each[s.Name]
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

// unitLogs are the log folder and, for a shell step, the output.log of the
// latest run of step s of the run c, or of its item, relative to the run
// folder, each empty when the run folder holds none.
func (r *replayer) unitLogs(c childRun, s engine.StepState, item *int) (log, output string) {
	producer := url.PathEscape(s.Name) + "~" + strconv.Itoa(s.Loops)
	if item != nil {
		producer += "~" + strconv.Itoa(*item)
	}
	runDir := filepath.Join(r.dir, filepath.FromSlash(c.rel))
	matches, _ := filepath.Glob(filepath.Join(runDir, "logs", "*", producer))
	slices.Sort(matches)
	if len(matches) > 0 {
		session := filepath.Base(filepath.Dir(matches[len(matches)-1]))
		log = path.Join(c.rel, "logs", session, producer)
	}
	if s.Kind != spec.KindShell && s.Kind != spec.KindShellGate {
		return log, ""
	}
	unit := path.Join(c.rel, "steps", url.PathEscape(s.Name), strconv.Itoa(s.Loops))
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

// questions sends each question of the runs' latest sessions still open,
// once, and closes each sent that is no longer. A looprail step's run
// numbers its own questions, so its ids are prefixed as its steps are.
func (r *replayer) questions(runs []childRun) {
	open := map[string]bool{}
	for _, c := range runs {
		a, err := rundir.ReadActivity(filepath.Join(r.dir, filepath.FromSlash(c.rel)))
		if err != nil {
			continue
		}
		for _, q := range a.Open {
			id := c.prefix + q.ID
			open[id] = true
			ev := events.Question{Event: "question", ID: id, Step: c.prefix + q.Step, Item: q.Item, Ask: q.Ask, Choices: q.Choices,
				Source: q.Source, Kind: q.Kind, Schema: q.Schema, Default: q.Default}
			for _, o := range q.Options {
				ev.Options = append(ev.Options, events.Option{ID: o.ID, Label: o.Label, Description: o.Description})
			}
			for _, a := range q.Attachments {
				ev.Attachments = append(ev.Attachments, events.Attachment{Path: a.Path, Label: a.Label, Size: a.Size, Type: a.Type})
			}
			if p := q.Proposal; p != nil {
				ev.Proposal = &events.Proposal{Value: p.Value, Text: p.Text, Evidence: p.Evidence}
			}
			if q.Failure != nil {
				ev.Failure = &events.Failure{}
				if b, err := json.Marshal(q.Failure); err == nil {
					json.Unmarshal(b, ev.Failure)
				}
			}
			r.open[id] = true
			r.once("question "+id, ev)
		}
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

// childRun is a run folder of the replayed run: the run itself, or a
// looprail step's, with its record, its path relative to the run folder,
// the prefix its steps show under, and that prefix with the loop of each
// looprail step in it, as the step events' loop_path has it.
type childRun struct {
	st     rundir.State
	rel    string
	prefix string
	looped string
}

// childRuns are the run folders of the looprail steps of the run folder
// rel, under prefix and looped, recursively: for each step the run of each
// of its loops, oldest first, or the run of each item of each loop.
func childRuns(root, rel, prefix, looped string) []childRun {
	var out []childRun
	steps, _ := os.ReadDir(filepath.Join(root, filepath.FromSlash(rel), "steps"))
	for _, s := range steps {
		name, err := url.PathUnescape(s.Name())
		if err != nil || !s.IsDir() {
			continue
		}
		for _, loop := range loopFolders(filepath.Join(root, filepath.FromSlash(rel), "steps", s.Name())) {
			base := path.Join(rel, "steps", s.Name(), strconv.Itoa(loop))
			at := looped + name + "@" + strconv.Itoa(loop)
			found := []childRun{{rel: path.Join(base, "run"), prefix: prefix + name + "/", looped: at + "/"}}
			items, _ := os.ReadDir(filepath.Join(root, filepath.FromSlash(base), "items"))
			slices.SortFunc(items, func(a, b os.DirEntry) int { return byNumber(a.Name(), b.Name()) })
			for _, it := range items {
				found = append(found, childRun{rel: path.Join(base, "items", it.Name(), "run"), prefix: prefix + name + "[" + it.Name() + "]/",
					looped: at + "[" + it.Name() + "]/"})
			}
			for _, c := range found {
				st, err := rundir.Read(filepath.Join(root, filepath.FromSlash(c.rel)))
				if err != nil {
					continue
				}
				c.st = st
				out = append(out, c)
				out = append(out, childRuns(root, c.rel, c.prefix, c.looped)...)
			}
		}
	}
	return out
}

// loopFolders are the numbers of the loop folders of a step's folder, in
// order.
func loopFolders(dir string) []int {
	entries, _ := os.ReadDir(dir)
	var out []int
	for _, e := range entries {
		if n, err := strconv.Atoi(e.Name()); err == nil && e.IsDir() {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return out
}

// byNumber orders two folder names by their numbers, and any other name
// after them by its text.
func byNumber(a, b string) int {
	x, errA := strconv.Atoi(a)
	y, errB := strconv.Atoi(b)
	switch {
	case errA == nil && errB == nil:
		return x - y
	case errA == nil:
		return -1
	case errB == nil:
		return 1
	}
	return strings.Compare(a, b)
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
	return &events.Tokens{In: t.In, Out: t.Out, Context: t.Context}
}

func logTokens(t *logs.Tokens) *events.Tokens {
	if t == nil {
		return nil
	}
	return &events.Tokens{In: t.In, Out: t.Out, Context: t.Context}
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
