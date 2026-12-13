package attach

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// lines keeps every line it is handed, decoded, and the reader it was given.
type lines struct {
	PassThrough
	mu     sync.Mutex
	got    []events.Line
	errs   []error
	reader *content.Reader
}

func newLines() *lines {
	return &lines{PassThrough: *NewPassThrough(&lockedBuffer{}, "test")}
}

func (l *lines) Attached(reply func([]byte) error, reader *content.Reader) {
	l.mu.Lock()
	l.reader = reader
	l.mu.Unlock()
	l.PassThrough.Attached(reply, reader)
}

func (l *lines) Event(raw []byte, line events.Line, err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if err != nil {
		l.errs = append(l.errs, err)
		return
	}
	l.got = append(l.got, line)
}

func (l *lines) lines() []events.Line {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.got)
}

// stepsOf is the latest step event of each step, by step.
func stepsOf(got []events.Line) map[string]*events.Step {
	out := map[string]*events.Step{}
	for _, l := range got {
		if s, ok := l.Value.(*events.Step); ok && s.Item == nil {
			out[s.Step] = s
		}
	}
	return out
}

// legacyRun writes a run folder as a looprail before events.jsonl wrote
// it: only state.json and logs/. The record is still open, and finish
// ends it once.
func legacyRun(t *testing.T) (dir string, rec *rundir.Record, finish func(exit int, end string) error) {
	t.Helper()
	dir = t.TempDir()
	rec, err := rundir.Open(dir, rundir.State{Looprail: "demo", Inputs: map[string]any{"slug": "fix-login"}, Started: time.Now()}, false)
	if err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	finish = func(exit int, end string) error {
		err := errors.New("the record was already finished")
		once.Do(func() { err = rec.Finish(exit, end) })
		return err
	}
	t.Cleanup(func() { finish(1, rundir.EndFailed) })
	code := rec.Log().Step("code", 1, nil, nil)
	code.Write(logs.Entry{Source: logs.SourceAgent, Kind: logs.KindThought, Text: "Reading the fixture."})
	code.Close()
	states := []engine.StepState{
		{Name: "code", Kind: "agent", Status: engine.Passed, Loops: 1, Outputs: map[string]any{"summary": "fixed"}},
		{Name: "test", Kind: "shell", Status: engine.Running, Loops: 1},
	}
	rec.Changed(engine.Event{Step: "code", Status: engine.Passed, Loops: 1}, states)
	rec.Changed(engine.Event{Step: "test", Status: engine.Running, Loops: 1}, states)
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Step: "code", Text: "The coder read the fixture first."})
	return dir, rec, finish
}

func TestAttachReplaysARunFolderWithNoEvents(t *testing.T) {
	dir, rec, finish := legacyRun(t)
	states := []engine.StepState{
		{Name: "code", Kind: "agent", Status: engine.Passed, Loops: 1, Outputs: map[string]any{"summary": "fixed"}},
		{Name: "test", Kind: "shell", Status: engine.Failed, Loops: 1, Error: "exit status 1"},
	}
	rec.Changed(engine.Event{Step: "test", Status: engine.Failed, Loops: 1}, states)
	rec.Question(engine.Question{Step: "test", Ask: "test failed. What now?", Choices: []string{"retry", "stop"}})
	rec.SetOutputs(map[string]any{"fixed": "yes"})
	if err := finish(1, rundir.EndFailed); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, rundir.EventsFile)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the legacy run folder has an events.jsonl: %v", err)
	}

	front := newLines()
	if err := Attach(t.Context(), dir, front); err != nil {
		t.Fatal(err)
	}
	if len(front.errs) > 0 {
		t.Errorf("lines that do not decode: %v", front.errs)
	}
	got := front.lines()
	var names []string
	for _, l := range got {
		names = append(names, l.Name)
	}
	if len(names) == 0 || names[0] != "run" || names[len(names)-1] != "done" {
		t.Fatalf("the replay sent %v, want it to start with run and end with done", names)
	}
	done := got[len(got)-1].Value.(*events.Done)
	if done.Exit != 1 || done.End != rundir.EndFailed {
		t.Errorf("done is %+v", done)
	}
	if len(done.Outputs) != 1 || done.Outputs["fixed"] != "yes" {
		t.Errorf("done carries the outputs %v, want the record's", done.Outputs)
	}
	last := got[len(got)-2].Value.(*events.Run)
	if last.State != events.RunDone || last.Inputs[""]["slug"] != "fix-login" {
		t.Errorf("the last run event is %+v", last)
	}

	if !slices.ContainsFunc(got, func(l events.Line) bool {
		d, ok := l.Value.(*events.Design)
		return ok && d.Looprail == "demo" && len(d.Steps) == 2 && d.Steps[1].Step == "test" && d.Steps[1].Kind == "shell"
	}) {
		t.Errorf("no design of the record's looprail and steps: %v", names)
	}

	byStep := stepsOf(got)
	if s := byStep["code"]; s == nil || s.Status != engine.Passed || s.Outputs["summary"] != "fixed" || s.Log != "logs/0001/code~1" || s.Note != "The coder read the fixture first." {
		t.Errorf("the code step is %+v", s)
	}
	if s := byStep["test"]; s == nil || s.Status != engine.Failed || s.Error != "exit status 1" {
		t.Errorf("the test step is %+v", s)
	}
	if !slices.ContainsFunc(got, func(l events.Line) bool {
		q, ok := l.Value.(*events.Question)
		return ok && q.Step == "test" && slices.Equal(q.Choices, []string{"retry", "stop"})
	}) {
		t.Errorf("the open question was not sent: %v", names)
	}
	if !slices.ContainsFunc(got, func(l events.Line) bool {
		o, ok := l.Value.(*events.Operator)
		return ok && o.Kind == engine.OperatorNote && o.Step == "code"
	}) {
		t.Errorf("the operator's note was not sent: %v", names)
	}

	if err := front.Reply([]byte(`{"answer":"1-1","action":"retry"}`)); !errors.Is(err, ErrNoReplies) {
		t.Errorf("a reply to the replayed run: %v, want it refused", err)
	}
	if _, err := os.Stat(filepath.Join(dir, rundir.RepliesFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the refused reply was written: %v", err)
	}
	if front.reader == nil || front.reader.Dir() != dir {
		t.Errorf("the front was given no reader of %s", dir)
	}
	recs, err := front.reader.StepRecords(byStep["code"].Log, 5)
	if err != nil || len(recs) != 1 || recs[0].Text != "Reading the fixture." {
		t.Errorf("the code step's log read through the reader: %v, %v", recs, err)
	}
}

func TestAReplayFollowsARunThatStillGoes(t *testing.T) {
	dir, rec, finish := legacyRun(t)
	front := newLines()
	front.Attached(func([]byte) error { return ErrNoReplies }, content.Open(dir))
	ended := make(chan error, 1)
	go func() { ended <- replay(t.Context(), dir, front, 10*time.Millisecond, func() {}) }()
	waitfor.WaitFor(t, "the running test step", func() bool {
		s := stepsOf(front.lines())["test"]
		return s != nil && s.Status == engine.Running
	})
	states := []engine.StepState{
		{Name: "code", Kind: "agent", Status: engine.Passed, Loops: 1},
		{Name: "test", Kind: "shell", Status: engine.Passed, Loops: 1},
	}
	rec.Changed(engine.Event{Step: "test", Status: engine.Passed, Loops: 1}, states)
	if err := finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-ended:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the replay did not end with the run")
	}
	got := front.lines()
	if s := stepsOf(got)["test"]; s == nil || s.Status != engine.Passed {
		t.Errorf("the test step ended as %+v", s)
	}
	b, _ := json.Marshal(got[len(got)-1].Value)
	if !strings.Contains(string(b), `"exit":0`) {
		t.Errorf("the replay ended with %s", b)
	}
}

// A replay sends the pause of a run a process still owns, and none once its
// process died while paused.
func TestAReplaySendsNoPauseOfARunThatDied(t *testing.T) {
	dir, rec, finish := legacyRun(t)
	rec.Pause(engine.Paused)
	lastRun := func(front *lines) *events.Run {
		var run *events.Run
		for _, l := range front.lines() {
			if r, ok := l.Value.(*events.Run); ok {
				run = r
			}
		}
		return run
	}

	owned := newLines()
	ctx, stop := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- replay(ctx, dir, owned, 10*time.Millisecond, func() {}) }()
	waitfor.WaitFor(t, "the paused run", func() bool {
		r := lastRun(owned)
		return r != nil && r.Pause == engine.Paused
	})
	stop()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}

	// The process dies paused: it lets go of the folder and leaves the
	// record as it was.
	paused, err := os.ReadFile(filepath.Join(dir, rundir.StateFile))
	if err != nil {
		t.Fatal(err)
	}
	if err := finish(1, rundir.EndFailed); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), paused, 0o644); err != nil {
		t.Fatal(err)
	}
	dead := newLines()
	if err := Attach(t.Context(), dir, dead); err != nil {
		t.Fatal(err)
	}
	if r := lastRun(dead); r == nil || r.Pause != "" || r.State != events.RunRunning {
		t.Errorf("the last run event of a run that died paused is %+v", r)
	}
}

// A replay sends every turn of the operator folder that has not ended as
// running, the oldest as current, and once one ends, the others alone.
func TestAReplaySendsEveryTurnThatHasNotEnded(t *testing.T) {
	dir, _, finish := legacyRun(t)
	f, err := operator.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	queued := time.Now().UTC()
	write := func(r operator.TurnRecord) {
		t.Helper()
		if err := f.WriteTurn(r); err != nil {
			t.Fatal(err)
		}
	}
	var recs []operator.TurnRecord
	for _, kind := range []operator.TurnKind{operator.TurnNote, operator.TurnInvestigation} {
		turn, err := f.NewTurn(kind)
		if err != nil {
			t.Fatal(err)
		}
		r := operator.TurnRecord{N: turn.N, Kind: kind, Step: "code", Queued: queued, Started: &queued}
		if kind == operator.TurnNote {
			r.Steps = []string{"code", "test"}
		}
		write(r)
		recs = append(recs, r)
	}
	front := newLines()
	front.Attached(func([]byte) error { return ErrNoReplies }, content.Open(dir))
	ended := make(chan error, 1)
	go func() { ended <- replay(t.Context(), dir, front, 10*time.Millisecond, func() {}) }()
	works := func() []*events.OperatorWork {
		var out []*events.OperatorWork
		for _, l := range front.lines() {
			if w, ok := l.Value.(*events.OperatorWork); ok {
				out = append(out, w)
			}
		}
		return out
	}
	waitfor.WaitFor(t, "both turns running", func() bool { return len(works()) == 1 })
	w := works()[0]
	if len(w.Running) != 2 || w.Current == nil || w.Current.Dir != "operator/turns/1" || w.Running[1].Dir != "operator/turns/2" || !slices.Equal(w.Running[0].Steps, []string{"code", "test"}) {
		t.Fatalf("the replay sent %+v", w)
	}
	at := time.Now().UTC()
	recs[0].Ended, recs[0].Outcome = &at, operator.OutcomeDone
	write(recs[0])
	waitfor.WaitFor(t, "one turn left running", func() bool { return len(works()) == 2 })
	if w := works()[1]; len(w.Running) != 1 || w.Current == nil || w.Current.Dir != "operator/turns/2" {
		t.Errorf("once the note ended the replay sent %+v", w)
	}
	if err := finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
}

// A replay sends the runs of every loop of a looprail step, oldest first,
// each step with its loop path, so a front end keeps the loops apart.
func TestAReplaySendsEveryLoopOfALooprailStep(t *testing.T) {
	dir, rec, finish := legacyRun(t)
	rec.Changed(engine.Event{Step: "w", Status: engine.Passed, Loops: 3}, []engine.StepState{{Name: "w", Kind: "looprail", Status: engine.Passed, Loops: 3}})
	for loop, status := range []string{engine.Failed, engine.Passed, engine.Passed} {
		child, err := rundir.Open(filepath.Join(dir, "steps", "w", strconv.Itoa(loop+1), "run"), rundir.State{Looprail: "inner", Started: time.Now()}, false)
		if err != nil {
			t.Fatal(err)
		}
		child.Changed(engine.Event{Step: "x", Status: status, Loops: 1}, []engine.StepState{{Name: "x", Kind: "shell", Status: status, Loops: 1}})
		if err := child.Finish(0, rundir.EndPassed); err != nil {
			t.Fatal(err)
		}
	}
	if err := finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	front := newLines()
	if err := Attach(t.Context(), dir, front); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range front.lines() {
		if s, ok := l.Value.(*events.Step); ok && s.Step == "w/x" {
			got = append(got, s.LoopPath+" "+s.Status)
		}
	}
	if want := []string{"w@1/x failed", "w@2/x passed", "w@3/x passed"}; !slices.Equal(got, want) {
		t.Errorf("the replay sent w/x as %v, want %v", got, want)
	}
}

// A replay sends exactly the open questions rundir.ReadNestedActivity
// lists, with the same ids: not those of a looprail step's run that ended,
// nor of one whose log is older than the run's latest session.
func TestAReplaySendsTheQuestionsReadNestedActivityLists(t *testing.T) {
	dir := t.TempDir()
	open := func(rel string, cont bool) *rundir.Record {
		t.Helper()
		rec, err := rundir.Open(filepath.Join(dir, filepath.FromSlash(rel)), rundir.State{Looprail: "demo", Started: time.Now()}, cont)
		if err != nil {
			t.Fatal(err)
		}
		return rec
	}
	ask := func(rec *rundir.Record, step string) {
		rec.Question(engine.Question{Step: step, Ask: "Go on?", Choices: []string{"yes", "no"}})
	}
	states := func(names ...string) []engine.StepState {
		var out []engine.StepState
		for _, n := range names {
			out = append(out, engine.StepState{Name: n, Kind: "looprail", Status: engine.Running, Loops: 1})
		}
		return out
	}
	parent := open("", false)
	parent.Changed(engine.Event{Step: "stale", Status: engine.Running, Loops: 1}, states("stale"))
	stale := open("steps/stale/1/run", false)
	ask(stale, "x")
	t.Cleanup(func() { stale.Finish(1, rundir.EndFailed) })
	if err := parent.Finish(1, rundir.EndFailed); err != nil {
		t.Fatal(err)
	}

	parent = open("", true)
	parent.Changed(engine.Event{Step: "live", Status: engine.Running, Loops: 1}, states("stale", "live", "done"))
	ask(parent, "check")
	live := open("steps/live/1/run", false)
	ask(live, "x")
	t.Cleanup(func() { live.Finish(1, rundir.EndFailed) })
	done := open("steps/done/1/run", false)
	ask(done, "x")
	if err := done.Finish(1, rundir.EndFailed); err != nil {
		t.Fatal(err)
	}
	if err := parent.Finish(1, rundir.EndFailed); err != nil {
		t.Fatal(err)
	}

	act, err := rundir.ReadNestedActivity(dir)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, q := range act.Open {
		want = append(want, q.ID+" "+q.Step)
	}
	if !slices.Equal(want, []string{"2-1 check", "live/1-1 live/x"}) {
		t.Fatalf("ReadNestedActivity lists %v", want)
	}
	front := newLines()
	if err := Attach(t.Context(), dir, front); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, l := range front.lines() {
		if q, ok := l.Value.(*events.Question); ok {
			got = append(got, q.ID+" "+q.Step)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("the replay sent the questions %v, want %v", got, want)
	}
}

// A replay whose read of the run's own log fails closes none of the
// questions it sent: the next poll reads the log again.
func TestAReplayKeepsItsQuestionsWhenTheRunsLogFailsToRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads a file without permissions")
	}
	dir := t.TempDir()
	rec, err := rundir.Open(dir, rundir.State{Looprail: "demo", Started: time.Now()}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rec.Finish(1, rundir.EndFailed) })
	rec.Question(engine.Question{Step: "check", Ask: "Go on?", Choices: []string{"yes", "no"}})
	front := newLines()
	r := &replayer{dir: dir, front: front, sent: map[string]string{}, open: map[string]bool{}}
	r.questions(nil)
	if len(r.open) != 1 {
		t.Fatalf("the replay sent the questions %v, want one", r.open)
	}
	var files []string
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(p, ".jsonl") {
			files = append(files, p)
		}
		return nil
	})
	for _, f := range files {
		if err := os.Chmod(f, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(f, 0o644) })
	}
	if _, err := rundir.NestedActivity(dir, nil); err == nil {
		t.Fatal("the run's log still reads")
	}
	r.questions(nil)
	for _, l := range front.lines() {
		if c, ok := l.Value.(*events.Closed); ok {
			t.Errorf("the replay closed %s on a failed read", c.ID)
		}
	}
	if len(r.open) != 1 {
		t.Errorf("the replay holds the questions %v, want one", r.open)
	}
}

// The record has the run's exit before its operator wrote its closing note
// on the run: while the process that owns the run still runs the operator,
// a replay sends no done event, and it sends the note and then done once
// the record finished.
func TestAReplayHoldsTheEndUntilTheOperatorStopped(t *testing.T) {
	dir, rec, finish := legacyRun(t)
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	front := newLines()
	r := newReplayer(abs, front)
	rec.Ended(0, rundir.EndPassed)
	st, err := rundir.Read(abs)
	if err != nil {
		t.Fatal(err)
	}
	if st.Exit == nil || st.Operator == nil || st.Operator.State != rundir.OperatorRunning {
		t.Fatalf("the record after the run ended: exit %v, operator %+v", st.Exit, st.Operator)
	}
	// A pause the record still holds does not show on a run that ended.
	st.Pause = engine.Paused
	if r.poll(st, true) || hasDone(front.lines()) {
		t.Fatal("the replay ended before the operator stopped")
	}
	for _, l := range front.lines() {
		if run, ok := l.Value.(*events.Run); ok && run.Pause != "" {
			t.Errorf("a run that ended shows the pause %q", run.Pause)
		}
	}
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Text: "The run passed."})
	if err := finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	if st, err = rundir.Read(abs); err != nil {
		t.Fatal(err)
	}
	if !r.poll(st, true) || !hasDone(front.lines()) {
		t.Fatal("the replay did not end once the operator stopped")
	}
	got := front.lines()
	note := slices.IndexFunc(got, func(l events.Line) bool {
		o, ok := l.Value.(*events.Operator)
		return ok && o.Text == "The run passed."
	})
	done := slices.IndexFunc(got, func(l events.Line) bool {
		_, ok := l.Value.(*events.Done)
		return ok
	})
	if note < 0 || note > done {
		t.Errorf("the closing note is at %d, the end at %d", note, done)
	}
}

// hasDone says got holds a done event.
func hasDone(got []events.Line) bool {
	return slices.ContainsFunc(got, func(l events.Line) bool {
		_, ok := l.Value.(*events.Done)
		return ok
	})
}
