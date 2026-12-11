package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// fakeRuns is a supervisor that runs nothing: it reports the server facts
// a test sets.
type fakeRuns struct {
	owner
	mu      sync.Mutex
	runs    []Facts
	changed chan struct{}
}

func newFakeRuns(runs ...Facts) *fakeRuns {
	return &fakeRuns{runs: runs, changed: make(chan struct{})}
}

// set puts f in place of the run of its id, or adds it, and says so.
func (r *fakeRuns) set(f Facts) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if i := slices.IndexFunc(r.runs, func(o Facts) bool { return o.ID == f.ID }); i >= 0 {
		r.runs[i] = f
	} else {
		r.runs = append(r.runs, f)
	}
	close(r.changed)
	r.changed = make(chan struct{})
}

func (r *fakeRuns) Discover()       {}
func (r *fakeRuns) RunsDir() string { return "" }
func (r *fakeRuns) Start(context.Context, string, map[string]any, Mode, bool) (Facts, error) {
	return Facts{}, errors.New("no runner")
}
func (r *fakeRuns) Resume(context.Context, string, bool) (Facts, error) {
	return Facts{}, errors.New("no runner")
}
func (r *fakeRuns) Cancel(context.Context, string) (Facts, error) {
	return Facts{}, errors.New("no runner")
}
func (r *fakeRuns) Refresh()                 {}
func (r *fakeRuns) Watching() bool           { return false }
func (r *fakeRuns) PollEvery() time.Duration { return time.Second }
func (r *fakeRuns) Capacity() Capacity       { return Capacity{} }
func (r *fakeRuns) Known() []Facts {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.runs)
}
func (r *fakeRuns) Changed() <-chan struct{} { r.mu.Lock(); defer r.mu.Unlock(); return r.changed }
func (r *fakeRuns) Runs(id string) ([]Facts, error) {
	all := r.Known()
	if id == "" {
		return all, nil
	}
	for _, f := range all {
		if f.ID == id {
			return []Facts{f}, nil
		}
	}
	return nil, fmt.Errorf("%w %q", ErrNoRun, id)
}

// liveFolder is a run folder the test holds as a runner does, and the
// writer of its events.
func liveFolder(t *testing.T) (string, *rundir.EventsWriter, *rundir.Claim) {
	t.Helper()
	dir := t.TempDir()
	claim, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	w, err := rundir.OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		w.Close()
		claim.Release()
	})
	return dir, w, claim
}

func write(t *testing.T, w *rundir.EventsWriter, lines ...string) {
	t.Helper()
	for _, l := range lines {
		if err := w.Write([]byte(l)); err != nil {
			t.Fatal(err)
		}
	}
}

func startTracker(t *testing.T, runs Runs) *tracker {
	t.Helper()
	tr := newTracker(runs)
	t.Cleanup(tr.close)
	return tr
}

// The server follows a run as it goes, and a since cursor counts the
// changes of its model: a wait for a step ends at the step's change, and
// one that starts after the change answers at once, so no change is missed
// between two calls.
func TestTheServerFollowsARunAndItsCursorCountsItsChanges(t *testing.T) {
	dir, w, _ := liveFolder(t)
	runs := newFakeRuns(Facts{ID: "r-1", Dir: dir, Events: dir, Live: true, Gen: 1})
	tr := startTracker(t, runs)
	write(t, w, `{"event":"run","state":"running"}`, `{"event":"step","step":"a","status":"running","loops":1}`, `{"event":"step","step":"b","status":"pending","loops":0}`)
	var rv runView
	waitfor.WaitFor(t, "both steps", func() bool {
		rv, _ = tr.one("r-1")
		return len(rv.m.Steps) == 2
	})
	if rv.state != runRunning || rv.m.Steps[0].Status != "running" {
		t.Fatalf("status %s %+v", rv.state, rv.m.Steps)
	}
	cursor := rv.version
	ctx := context.Background()
	done := make(chan []Delta, 1)
	go func() {
		_, ds, _, _ := tr.sinceUntil(ctx, "r-1", cursor, 30*time.Second, WaitStep)
		done <- ds
	}()
	write(t, w, `{"event":"limits","limits":{"shell":{"in_use":1}}}`, `{"event":"step","step":"a","status":"passed","loops":1}`)
	select {
	case ds := <-done:
		if !slices.ContainsFunc(ds, func(d Delta) bool { return d.What == DeltaStep && d.Name == "a" && d.To == "passed" }) {
			t.Errorf("changes %+v", ds)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the wait for a step did not end at its change")
	}
	write(t, w, `{"event":"question","id":"q1","step":"b","ask":"Go on?"}`)
	waitfor.WaitFor(t, "the question", func() bool {
		rv, _ = tr.one("r-1")
		return len(rv.m.Requests) == 1
	})
	begin := time.Now()
	_, ds, ok, err := tr.sinceUntil(ctx, "r-1", cursor, 30*time.Second, WaitInput)
	if err != nil || !ok || time.Since(begin) > 10*time.Second || !slices.ContainsFunc(ds, func(d Delta) bool { return d.What == DeltaRequest && d.Name == "q1" }) {
		t.Errorf("a wait after the change: %+v, %v, %v, after %s", ds, ok, err, time.Since(begin))
	}
	if rv.state != runNeedsInput {
		t.Errorf("state %s", rv.state)
	}
	if _, _, ok, _ := tr.since("r-1", rv.version+5); ok {
		t.Error("a cursor ahead of the run's version is taken")
	}
}

// A cursor a server gave before a restart is none of the restarted
// server's versions, however far the run went since, so a since answer to
// it is the full status rather than the changes after a version it never
// had.
func TestACursorFromBeforeARestartIsUnknown(t *testing.T) {
	dir, w, _ := liveFolder(t)
	runs := newFakeRuns(Facts{ID: "r-1", Dir: dir, Events: dir, Live: true, Gen: 1})
	before := startTracker(t, runs)
	write(t, w, `{"event":"run","state":"running"}`, `{"event":"step","step":"a","status":"running","loops":1}`)
	var rv runView
	waitfor.WaitFor(t, "the first step", func() bool {
		rv, _ = before.one("r-1")
		return len(rv.m.Steps) == 1
	})
	cursor := rv.version
	before.close()
	after := startTracker(t, runs)
	write(t, w, `{"event":"step","step":"b","status":"running","loops":1}`)
	waitfor.WaitFor(t, "both steps", func() bool {
		rv, _ = after.one("r-1")
		return len(rv.m.Steps) == 2
	})
	if _, ds, ok, err := after.since("r-1", cursor); err != nil || ok || ds != nil {
		t.Errorf("a cursor from before the restart: %+v, %v, %v", ds, ok, err)
	}
	if _, _, ok, err := after.since("r-1", rv.version); err != nil || !ok {
		t.Errorf("the restarted server's own cursor: %v, %v", ok, err)
	}
}

// A run's events are numbered across its processes: the follow of the
// next one goes on with the same model.
func TestEventsAreNumberedAcrossProcesses(t *testing.T) {
	first, w1, claim := liveFolder(t)
	runs := newFakeRuns(Facts{ID: "r-1", Dir: first, Events: first, Live: true, Gen: 1})
	tr := startTracker(t, runs)
	line := func(i int) string { return `{"event":"step","step":"s` + string(rune('0'+i)) + `","status":"running"}` }
	write(t, w1, line(1), line(2), line(3))
	waitfor.WaitFor(t, "three events", func() bool {
		_, p, err := tr.events("r-1", nil, 10)
		return err == nil && len(p.Events) == 3
	})
	_, p, _ := tr.events("r-1", nil, 2)
	if len(p.Events) != 2 || string(p.Events[1]) != line(3) || p.Cursor != 3 {
		t.Fatalf("last 2: %d events, cursor %d", len(p.Events), p.Cursor)
	}
	after := 1
	if _, p, _ = tr.events("r-1", &after, 1); len(p.Events) != 1 || string(p.Events[0]) != line(2) || p.Cursor != 2 {
		t.Errorf("after 1: %d events, cursor %d", len(p.Events), p.Cursor)
	}
	w1.Close()
	claim.Release()
	waitfor.WaitFor(t, "the first follow to end", func() bool {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		return !tr.byID["r-1"].following
	})
	second, w2, _ := liveFolder(t)
	write(t, w2, line(4))
	runs.set(Facts{ID: "r-1", Dir: first, Events: second, Live: true, Gen: 2})
	after = 3
	waitfor.WaitFor(t, "the second process's event", func() bool {
		_, p, _ = tr.events("r-1", &after, 10)
		return len(p.Events) == 1
	})
	if string(p.Events[0]) != line(4) || p.Cursor != 4 {
		t.Errorf("after a resume: %d events, cursor %d", len(p.Events), p.Cursor)
	}
	if rv, _ := tr.one("r-1"); len(rv.m.Steps) != 4 {
		t.Errorf("the model after a resume: %+v", rv.m.Steps)
	}
}

// The server logs each state a run enters once: a run first seen live
// enters its state then, and one first read once it stopped does not.
func TestEachStateARunEntersIsLoggedOnce(t *testing.T) {
	dir, w, _ := liveFolder(t)
	stopped := t.TempDir()
	if err := os.WriteFile(filepath.Join(stopped, rundir.EventsFile), []byte(`{"event":"run","state":"running"}`+"\n"+`{"event":"done","exit":1,"end":"failed"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runs := newFakeRuns(Facts{ID: "old", Dir: stopped, Events: stopped}, Facts{ID: "r-1", Dir: dir, Events: dir, Live: true, Gen: 1})
	tr := startTracker(t, runs)
	if all, err := tr.get(""); err != nil || len(all) != 2 || all[0].state != runFailed {
		t.Fatalf("listing %+v, %v", all, err)
	}
	write(t, w, `{"event":"run","state":"running"}`, `{"event":"question","id":"q1","step":"a","ask":"?"}`)
	waitfor.WaitFor(t, "the question", func() bool {
		rv, _ := tr.one("r-1")
		return rv.state == runNeedsInput
	})
	write(t, w, `{"event":"step","step":"b","status":"running"}`)
	waitfor.WaitFor(t, "the step", func() bool {
		rv, _ := tr.one("r-1")
		return len(rv.m.Steps) == 1
	})
	changes, seq, _ := tr.stateChanges(0)
	var got []string
	for _, c := range changes {
		got = append(got, c.Run+" "+c.State)
	}
	if want := []string{"r-1 running", "r-1 needs_input"}; !slices.Equal(got, want) || seq != 2 {
		t.Errorf("changes %q, seq %d, want %q", got, seq, want)
	}
	if later, _, _ := tr.stateChanges(1); len(later) != 1 || later[0].Seq != 2 {
		t.Errorf("after 1: %+v", later)
	}
}

// provide answers the run's question through a reply the run reads: one
// the run refuses is an error that says why, and the question still
// waits; one it takes closes it. An answer that does not fit the question
// never goes out.
func TestProvideAnswersAQuestionThroughAReply(t *testing.T) {
	dir, w, _ := liveFolder(t)
	runs := newFakeRuns(Facts{ID: "r-1", Dir: dir, Events: dir, Live: true, Gen: 1})
	tr := startTracker(t, runs)
	write(t, w, `{"event":"run","state":"running"}`,
		`{"event":"question","id":"q2","step":"a","ask":"Which?","source":"agent","kind":"multi_choice","options":[{"id":"x","label":"X"},{"id":"y"}]}`,
		`{"event":"question","id":"q4","step":"b","ask":"Retry?","choices":["retry","stop"]}`)
	waitfor.WaitFor(t, "the questions", func() bool {
		rv, _ := tr.one("r-1")
		return len(rv.m.Requests) == 2
	})
	ctx := context.Background()
	// The fake run refuses values that are not a list, and takes the rest.
	stop := make(chan struct{})
	defer close(stop)
	go func() {
		seen := 0
		for {
			select {
			case <-stop:
				return
			case <-time.After(10 * time.Millisecond):
			}
			b, _ := os.ReadFile(filepath.Join(dir, rundir.RepliesFile))
			lines := bytes.Split(bytes.TrimSpace(b), []byte("\n"))
			for ; seen < len(lines) && len(lines[seen]) > 0; seen++ {
				var r map[string]any
				json.Unmarshal(lines[seen], &r)
				ev := `{"event":"closed","id":"` + r["answer"].(string) + `","reply":"` + r["id"].(string) + `"}`
				if v, ok := r["values"]; ok {
					if _, list := v.([]any); !list {
						ev = `{"event":"error","error":"bad input","field":"values","id":"q2","message":"\"x\" is not a list of option ids","reply":"` + r["id"].(string) + `"}`
					}
				}
				w.Write([]byte(ev))
			}
		}
	}()
	if _, err := tr.provide(ctx, "r-1", "q4", answer{Values: "retry"}); err == nil || !strings.Contains(err.Error(), "not an agent's question") {
		t.Errorf("values for a failover: %v", err)
	}
	if _, err := tr.provide(ctx, "r-1", "q4", answer{Action: ptr("decline")}); err == nil {
		t.Error("decline answered a failover")
	}
	if _, err := tr.provide(ctx, "r-1", "q9", answer{Text: ptr("x")}); err == nil || !strings.Contains(err.Error(), `no open question request with the id "q9"`) {
		t.Errorf("an unknown question: %v", err)
	}
	if _, err := tr.provide(ctx, "r-1", "q2", answer{Values: "x"}); err == nil || !strings.Contains(err.Error(), "is not a list of option ids") {
		t.Errorf("a refused answer: %v", err)
	}
	if rv, _ := tr.one("r-1"); len(rv.m.Requests) != 2 || len(rv.m.Request("q2").Errors) != 1 {
		t.Errorf("after the refused answer: %+v", rv.m.Requests)
	}
	rv, err := tr.provide(ctx, "r-1", "q2", answer{Values: []any{"x"}})
	if err != nil || rv.m.Request("q2") != nil {
		t.Errorf("a taken answer: %v, %+v", err, rv.m.Requests)
	}
	// A run another process runs takes the answer through its replies too.
	runs.set(Facts{ID: "r-1", Dir: dir, Events: dir, Live: true, Foreign: true, PID: 42, Gen: 1})
	if rv, err := tr.provide(ctx, "r-1", "q4", answer{Action: ptr("retry")}); err != nil || rv.m.Request("q4") != nil {
		t.Errorf("an answer to a run another process runs: %v, %+v", err, rv.m.Requests)
	}
}

// A run started by the server and the same run folder read as one it
// found give the same status, apart from the server facts.
func TestARunReadFromItsFolderShowsAsItsLiveFollowDid(t *testing.T) {
	lines := eventLines(t, filepath.Join(parityData, "failure"))
	dir, w, claim := liveFolder(t)
	live := startTracker(t, newFakeRuns(Facts{ID: "r-1", Dir: dir, Events: dir, Live: true, Gen: 1}))
	if _, err := live.get("r-1"); err != nil {
		t.Fatal(err)
	}
	for _, l := range lines {
		write(t, w, string(l))
	}
	w.Close()
	claim.Release()
	facts := Facts{ID: "r-1", Dir: dir, Events: dir, Exit: ptr(1)}
	live.runs.(*fakeRuns).set(facts)
	var a runView
	waitfor.WaitFor(t, "the live follow to end", func() bool {
		a, _ = live.one("r-1")
		live.mu.Lock()
		defer live.mu.Unlock()
		return !live.byID["r-1"].following
	})
	b, err := startTracker(t, newFakeRuns(Facts{ID: "r-1", Dir: dir, Events: dir})).one("r-1")
	if err != nil {
		t.Fatal(err)
	}
	ja, jb := statusJSON(a), statusJSON(b)
	if ja != jb {
		t.Errorf("followed live:\n%s\nread from its folder:\n%s", ja, jb)
	}
}

// statusJSON is the full status of rv without its server facts.
func statusJSON(rv runView) string {
	rv.facts, rv.version, rv.lastEvent, rv.posted = Facts{ID: rv.facts.ID}, 0, nil, time.Time{}
	rv.state = runState(rv.m, rv.facts, false)
	b, _ := json.MarshalIndent(runOutput(rv, view{}, time.Time{}), "", " ")
	return string(b)
}

// parityData holds the recorded runs the front ends' parity is checked on.
const parityData = "../parity/testdata"

func eventLines(t *testing.T, dir string) [][]byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, rundir.EventsFile))
	if err != nil {
		t.Fatal(err)
	}
	var out [][]byte
	for l := range bytes.Lines(b) {
		if l = bytes.TrimSpace(l); len(l) > 0 {
			out = append(out, l)
		}
	}
	return out
}

// A read of a run that changed nothing wakes no waiter, so a waiter that
// takes the wake channel before it reads the run waits for a real change
// and does not spin; a change of the server facts still wakes it.
func TestAReadThatChangesNothingWakesNoWaiter(t *testing.T) {
	dir, w, _ := liveFolder(t)
	runs := newFakeRuns(Facts{ID: "r-1", Dir: dir, Events: dir, Live: true, Gen: 1})
	tr := startTracker(t, runs)
	write(t, w, `{"event":"run","state":"running"}`, `{"event":"step","step":"a","status":"running","loops":1}`)
	waitfor.WaitFor(t, "the step, with the follow attached", func() bool {
		rv, _ := tr.one("r-1")
		tr.mu.Lock()
		defer tr.mu.Unlock()
		return len(rv.m.Steps) == 1 && tr.byID["r-1"].reply != nil
	})
	ch := tr.wake()
	for range 3 {
		if _, err := tr.one("r-1"); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-ch:
		t.Fatal("a read that changed nothing woke the waiters")
	default:
	}
	runs.set(Facts{ID: "r-1", Dir: dir, Events: dir, Live: true, Gen: 1, Output: []string{"warning"}})
	if _, err := tr.one("r-1"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatal("a change of the server facts woke no waiter")
	}
}

// A live run whose folder an older looprail wrote, with no events, is
// replayed once into its model, as a pane builds its own: it keeps one
// session and each event once. A later follow builds the model afresh and
// counts no change when the record says what it said.
func TestALiveRunWithNoEventsIsReplayedOnce(t *testing.T) {
	dir := t.TempDir()
	rec, err := rundir.Open(dir, rundir.State{Looprail: "demo", Started: time.Now()}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rec.Finish(1, rundir.EndFailed) })
	running := []engine.StepState{
		{Name: "code", Kind: "agent", Status: engine.Passed, Loops: 1},
		{Name: "test", Kind: "shell", Status: engine.Running, Loops: 1},
	}
	rec.Changed(engine.Event{Step: "test", Status: engine.Running, Loops: 1}, running)
	f := Facts{ID: "old-1", Dir: dir, Live: true, Foreign: true, Started: time.Now()}
	runs := newFakeRuns(f)
	tr := startTracker(t, runs)
	once := func(what string) runView {
		t.Helper()
		rv, err := tr.one("old-1")
		if err != nil {
			t.Fatal(err)
		}
		if rv.m.Session > 1 || len(rv.m.Sessions) > 0 {
			t.Errorf("%s: session %d, sessions %+v, want the one", what, rv.m.Session, rv.m.Sessions)
		}
		_, p, _ := tr.events("old-1", nil, keepEvents)
		seen := map[string]bool{}
		for _, raw := range p.Events {
			if seen[string(raw)] {
				t.Errorf("%s: the event %s came twice", what, raw)
			}
			seen[string(raw)] = true
		}
		return rv
	}
	if rv := once("first read"); rv.m.Step("test") == nil || rv.m.Step("test").Status != engine.Running {
		t.Fatalf("the first read shows the steps %+v", rv.m.Steps)
	}
	rec.Changed(engine.Event{Step: "test", Status: engine.Passed, Loops: 1}, []engine.StepState{
		{Name: "code", Kind: "agent", Status: engine.Passed, Loops: 1},
		{Name: "test", Kind: "shell", Status: engine.Passed, Loops: 1},
	})
	if err := rec.Finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	waitfor.WaitFor(t, "the replay to end with the run", func() bool {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		fr := tr.byID["old-1"]
		return !fr.following && fr.m.Exit != nil
	})
	f.Live = false
	runs.set(f)
	ended := once("the end")
	_, before, _ := tr.events("old-1", nil, keepEvents)

	// The server follows a run its facts say is live again from the start.
	f.Live = true
	runs.set(f)
	waitfor.WaitFor(t, "a second replay to end", func() bool {
		tr.mu.Lock()
		defer tr.mu.Unlock()
		fr := tr.byID["old-1"]
		return fr.attempt > 1 && !fr.following
	})
	f.Live = false
	runs.set(f)
	again := once("a second replay")
	// Its facts said it is live, then not, which changes its state alone.
	_, ds, ok, _ := tr.since("old-1", ended.version)
	for _, d := range ds {
		if d.What != DeltaState {
			t.Errorf("a second replay of the same record logged the change %+v", d)
		}
	}
	if !ok {
		t.Errorf("the cursor %d expired", ended.version)
	}
	if _, after, _ := tr.events("old-1", nil, keepEvents); after.Cursor != before.Cursor {
		t.Errorf("a second replay of the same record logged %d events more", after.Cursor-before.Cursor)
	}
	if again.m.Step("test") == nil || again.m.Step("test").Status != engine.Passed {
		t.Errorf("after a second replay the steps are %+v", again.m.Steps)
	}
}

// A follow an earlier one superseded marks no replay: the follow under way
// is the one that says whether the run was replayed.
func TestASupersededFollowMarksNoReplay(t *testing.T) {
	tr := &tracker{}
	fr := &followed{attempt: 2}
	(&followFront{t: tr, fr: fr, attempt: 1}).Replaying()
	if fr.replayed {
		t.Error("a superseded follow marked the run replayed")
	}
	(&followFront{t: tr, fr: fr, attempt: 2}).Replaying()
	if !fr.replayed {
		t.Error("the current follow did not mark the run replayed")
	}
}
