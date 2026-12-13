package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

type watchRun struct {
	out, errOut *lockedBuffer
	code        chan int
	cancel      context.CancelFunc
}

func startWatch(t *testing.T, args ...string) *watchRun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	w := &watchRun{out: &lockedBuffer{}, errOut: &lockedBuffer{}, code: make(chan int, 1), cancel: cancel}
	go func() {
		w.code <- statusWith(ctx, append([]string{"--watch"}, args...), nil, w.out, w.errOut, webHooks{})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-w.code:
		case <-time.After(time.Minute):
			t.Error("watch did not stop")
		}
	})
	return w
}

func (w *watchRun) exit(t *testing.T) int {
	t.Helper()
	select {
	case code := <-w.code:
		w.code <- code
		return code
	case <-time.After(time.Minute):
		t.Fatalf("watch did not exit; output:\n%s", w.out.String())
		return 0
	}
}

func stepLine(name, status string) string { return "  " + name + "  " + status }

// eventRun is a run folder as a runner writes it: it holds run.lock, and
// appends the run's events to events.jsonl and its records to logs/. Its
// state.json, which status needs to find the folder, is a stale record
// that names another looprail and no step, so a watch that read it would
// show it.
type eventRun struct {
	t      *testing.T
	dir    string
	claim  *rundir.Claim
	events *rundir.EventsWriter
	log    *logs.Log
	steps  map[string]*events.Step
	ended  bool
}

// staleRecord is the looprail the stale state.json of an eventRun names.
const staleRecord = "stale-record"

// startEvents starts the events of a run of the looprail wf in dir, whose
// steps are all pending.
func startEvents(t *testing.T, dir, wf string, steps ...string) *eventRun {
	t.Helper()
	claim, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	stale, _ := json.Marshal(rundir.State{Looprail: staleRecord, Started: time.Now().UTC()})
	if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), stale, 0o644); err != nil {
		t.Fatal(err)
	}
	w, err := rundir.OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	log, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := &eventRun{t: t, dir: dir, claim: claim, events: w, log: log, steps: map[string]*events.Step{}}
	t.Cleanup(func() { r.done(1, rundir.EndFailed) })
	abs, _ := filepath.Abs(dir)
	r.emit(events.Run{Event: "run", State: events.RunStarting})
	design := events.Design{Event: "design", Looprail: wf, Path: "/w/" + wf + ".toml", Steps: []events.DesignStep{}}
	for _, s := range steps {
		design.Steps = append(design.Steps, events.DesignStep{Step: s, Kind: "shell"})
	}
	r.emit(design)
	r.emit(events.Run{Event: "run", State: events.RunRunning, Dir: abs, Logs: "logs", Checkpoint: rundir.CheckpointFile})
	for _, s := range steps {
		r.step(s, model.Pending)
	}
	return r
}

func (r *eventRun) emit(v any) {
	r.t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		r.t.Fatal(err)
	}
	if err := r.events.Write(b); err != nil {
		r.t.Fatal(err)
	}
}

// step sends the step event of name in status: it starts when it runs,
// and finishes when it settles.
func (r *eventRun) step(name, status string) {
	r.t.Helper()
	s := r.steps[name]
	if s == nil {
		s = &events.Step{Event: "step", Step: name}
		r.steps[name] = s
	}
	now := time.Now().UTC()
	s.Status = status
	switch {
	case status == model.Running:
		s.Loops++
		s.Started, s.Finished = &now, nil
		s.Log = fmt.Sprintf("logs/0001/%s~%d", name, s.Loops)
	case model.Settled(status):
		s.Finished = &now
	}
	r.emit(*s)
}

// done ends the run with exit, and lets go of the folder.
func (r *eventRun) done(exit int, end string) {
	r.t.Helper()
	if r.ended {
		return
	}
	r.ended = true
	r.emit(events.Run{Event: "run", State: events.RunDone})
	r.emit(events.Done{Event: "done", Exit: exit, End: end})
	r.log.Close()
	r.events.Close()
	r.claim.Release()
}

func TestWatchPrintsALinePerChange(t *testing.T) {
	for _, tc := range []struct {
		name string
		exit int
		want int
	}{{"passed", 0, 0}, {"failed", 3, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "run")
			run := startEvents(t, dir, "wf", "build", "test")
			w := startWatch(t, dir)
			waitfor.WaitFor(t, "the watch to start", func() bool { return strings.Contains(w.out.String(), "watching wf") })

			changes := []struct{ step, status string }{
				{"build", engine.Running}, {"build", engine.Passed}, {"test", engine.Running}, {"test", engine.Passed},
			}
			for _, c := range changes {
				run.step(c.step, c.status)
				run.log.Step(c.step, 1, nil, nil).Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: "a record of " + c.step})
				waitfor.WaitFor(t, c.step+" "+c.status, func() bool { return strings.Contains(w.out.String(), stepLine(c.step, c.status)) })
			}
			run.done(tc.exit, tc.name)
			if got := w.exit(t); got != tc.want {
				t.Fatalf("exit %d, want %d; output:\n%s", got, tc.want, w.out.String())
			}
			out := w.out.String()
			for _, c := range changes {
				if n := strings.Count(out, stepLine(c.step, c.status)); n != 1 {
					t.Errorf("%q printed %d times, want once:\n%s", stepLine(c.step, c.status), n, out)
				}
			}
			if !strings.Contains(out, "STATUS") {
				t.Errorf("no final table:\n%s", out)
			}
			if strings.Contains(out, "a record of") || strings.Contains(out, "Last records") {
				t.Errorf("records away from a terminal:\n%s", out)
			}
			if strings.Contains(out, staleRecord) {
				t.Errorf("the watch read state.json:\n%s", out)
			}
		})
	}
}

func TestWatchAtATerminalShowsTheLastRecords(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	run := startEvents(t, dir, "wf", "build")
	run.step("build", engine.Running)
	childLog, err := logs.Open(filepath.Join(dir, "steps", "checks", "1", "items", "1", "run"), nil)
	if err != nil {
		t.Fatal(err)
	}
	build, probe := run.log.Step("build", 1, nil, nil), childLog.Step("probe", 1, nil, nil)
	for i := range 12 {
		w := build
		if i == 11 {
			w = probe
		}
		w.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: fmt.Sprintf("record %02d\nmore", i)})
	}
	childLog.Close()
	run.step("build", engine.Passed)
	run.done(0, rundir.EndPassed)
	var out lockedBuffer
	w := &watcher{dir: dir, out: &out, live: true, screen: screenOn(&out, true)}
	if code := w.run(context.Background()); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	last := lastScreen(out.String())
	table, records, ok := strings.Cut(last, "Last records:\n")
	if !ok || !strings.Contains(table, "STATUS") {
		t.Fatalf("no records under the table:\n%s", last)
	}
	lines := strings.Split(strings.TrimSuffix(records, "\n"), "\n")
	if len(lines) != 10 {
		t.Fatalf("%d record lines, want 10:\n%s", len(lines), records)
	}
	if want := "  checks[1]/probe  shell call  record 11"; !strings.HasSuffix(lines[9], want) {
		t.Errorf("the last line %q, want it to end %q", lines[9], want)
	}
	if want := "  build  shell call  record 02"; !strings.HasSuffix(lines[0], want) {
		t.Errorf("the first line %q, want it to end %q", lines[0], want)
	}
	if strings.Contains(records, "record 01") || strings.Contains(records, "more") {
		t.Errorf("records:\n%s", records)
	}
}

// A record written while the live screen is up shows under the steps
// before the run's next event.
func TestWatchAtATerminalFollowsTheRecords(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	run := startEvents(t, dir, "wf", "build")
	run.step("build", engine.Running)
	var out lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &watcher{dir: dir, out: &out, live: true, screen: screenOn(&out, true)}
	code := make(chan int, 1)
	go func() { code <- w.run(ctx) }()
	waitfor.WaitFor(t, "the screen", func() bool { return strings.Contains(out.String(), "STATUS") })
	run.log.Step("build", 1, nil, nil).Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: "make all"})
	waitfor.WaitFor(t, "the record", func() bool { return strings.Contains(out.String(), "  build  shell call  make all\n") })
	cancel()
	if c := <-code; c != 130 {
		t.Errorf("exit %d after the watch was stopped, want 130", c)
	}
	if !rundir.Running(dir) {
		t.Error("stopping the watch let go of the run")
	}
}

func TestWatchExitsOnAnInterruptedRun(t *testing.T) {
	project := t.TempDir()
	dir := filepath.Join(rundir.RunsDir(project), "wf-abc")
	writeDeadRun(t, dir)
	w := startWatch(t, "--project", project, "wf-abc")
	if got := w.exit(t); got != 1 {
		t.Fatalf("exit %d, want 1; output:\n%s%s", got, w.out.String(), w.errOut.String())
	}
	if out := w.out.String(); !strings.Contains(out, "interrupted") || !strings.Contains(out, "looprail runs resume") {
		t.Errorf("no resume hint:\n%s", out)
	}
}

// A run whose runner died before its done event is interrupted too.
func TestWatchExitsOnARunnerThatDied(t *testing.T) {
	project := t.TempDir()
	dir := filepath.Join(rundir.RunsDir(project), "wf-abc")
	run := startEvents(t, dir, "wf", "build")
	run.step("build", engine.Running)
	if err := os.WriteFile(filepath.Join(dir, rundir.CheckpointFile), []byte(`{"inputs":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// The runner dies: it lets go of the folder and sends no done event.
	run.ended = true
	run.log.Close()
	run.events.Close()
	run.claim.Release()
	w := startWatch(t, "--project", project, "wf-abc")
	if got := w.exit(t); got != 1 {
		t.Fatalf("exit %d, want 1; output:\n%s%s", got, w.out.String(), w.errOut.String())
	}
	out := w.out.String()
	if !strings.Contains(out, stepLine("build", engine.Running)) || !strings.Contains(out, "interrupted") || !strings.Contains(out, "looprail runs resume wf-abc") {
		t.Errorf("no resume hint:\n%s", out)
	}
}

// A run folder an older looprail wrote, with a state.json and no
// events.jsonl, is refused at once, with what wrote it.
func TestWatchRefusesARunFolderWithNoEvents(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	rec, err := rundir.Open(dir, rundir.State{Looprail: "wf", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := rec.Finish(1, rundir.EndFailed); err != nil {
		t.Fatal(err)
	}
	w := startWatch(t, dir)
	if got := w.exit(t); got != 2 {
		t.Fatalf("exit %d, want 2; output:\n%s%s", got, w.out.String(), w.errOut.String())
	}
	if out := w.out.String() + w.errOut.String(); !strings.Contains(out, "an older looprail wrote this run folder; it has no events.jsonl") {
		t.Errorf("no word of the older looprail:\n%s", out)
	}
}

// TestWatchFollowsAStdRun watches a run run --std started, in a runner of
// its own, to its end.
func TestWatchFollowsAStdRun(t *testing.T) {
	wf := writeLooprail(t, askingLooprail)
	dir := filepath.Join(t.TempDir(), "run")
	p := startStdProcess(t, "--dir", dir, wf, "{}")
	id := p.waitQuestion(t)
	w := startWatch(t, dir)
	waitfor.WaitFor(t, "the question", func() bool {
		return strings.Contains(w.out.String(), "  ask asks: Go on? (answer it in the harness)\n")
	})
	if err := rundir.AppendReply(dir, "test", fmt.Appendf(nil, `{"answer":%q,"text":"yes"}`, id)); err != nil {
		t.Fatal(err)
	}
	if got := w.exit(t); got != 0 {
		t.Fatalf("exit %d, want 0; output:\n%s", got, w.out.String())
	}
	out := w.out.String()
	for _, want := range []string{"watching asks in", stepLine("write", engine.Passed), stepLine("ask", engine.Passed), "asks  run run  passed"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q:\n%s", want, out)
		}
	}
	if err := p.wait(t); err != nil {
		t.Fatalf("the run failed: %v\n%s", err, p.stderr.String())
	}
}

func writeDeadRun(t *testing.T, dir string) {
	t.Helper()
	// The folder may be under a runs folder the environment shares, which
	// no other test may find a dead run in.
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, _ := json.Marshal(rundir.State{Looprail: "wf", Started: time.Now().UTC(),
		Steps: []engine.StepState{{Name: "build", Kind: "shell", Status: engine.Running}}})
	if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), st, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, rundir.CheckpointFile), []byte(`{"inputs":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// The events the runner wrote before it died: build runs, and no done.
	w, err := rundir.OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	abs, _ := filepath.Abs(dir)
	now := time.Now().UTC()
	emitEvents(t, w,
		events.Design{Event: "design", Looprail: "wf", Steps: []events.DesignStep{{Step: "build", Kind: "shell"}}},
		events.Run{Event: "run", State: events.RunRunning, Dir: abs, Logs: "logs", Checkpoint: rundir.CheckpointFile},
		events.Step{Event: "step", Step: "build", Status: engine.Running, Loops: 1, Started: &now, Log: "logs/0001/build~1"},
	)
}

func TestStatusTakesARunID(t *testing.T) {
	project := t.TempDir()
	writeDeadRun(t, filepath.Join(rundir.RunsDir(project), "wf-abc"))
	var out, errOut strings.Builder
	if code := Run(context.Background(), []string{"status", "--project", project, "wf-abc"}, nil, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "wf: not finished") {
		t.Errorf("status of the run id:\n%s", out.String())
	}
	if code := Run(context.Background(), []string{"status", "--project", project, "wf-nope"}, nil, &out, &errOut); code != 2 {
		t.Errorf("an unknown run id exits %d, want 2", code)
	}
}

// A pause shows as a line when it comes and when it goes, and in the header.
func TestWatchShowsAPausedRun(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	run := startEvents(t, dir, "wf")
	w := startWatch(t, dir)
	waitfor.WaitFor(t, "the watch to start", func() bool { return strings.Contains(w.out.String(), "watching wf") })
	paused := events.Run{Event: "run", State: events.RunRunning, Pause: engine.Paused}
	run.emit(paused)
	waitfor.WaitFor(t, "the pause", func() bool { return strings.Contains(w.out.String(), "the run is paused") })
	m := model.New()
	m.Apply(&paused)
	if header := watchHeader(dir, m, time.Now()); !strings.Contains(header, engine.Paused) {
		t.Errorf("the header of a paused run: %q", header)
	}
	run.emit(events.Run{Event: "run", State: events.RunRunning})
	waitfor.WaitFor(t, "the resume", func() bool { return strings.Contains(w.out.String(), "the run is resumed") })
	run.done(0, rundir.EndPassed)
	w.exit(t)
}

// A run whose process died while paused shows as any other run nobody
// owns: status says it is not finished, and the watch shows no pause and
// says it was interrupted. status --json prints no pause either.
func TestARunThatDiedPausedIsNotShownAsPaused(t *testing.T) {
	noPause := func(t *testing.T, what, out string) {
		t.Helper()
		if strings.Contains(out, engine.Pausing) || strings.Contains(out, engine.Paused) {
			t.Errorf("%s shows a pause:\n%s", what, out)
		}
	}
	t.Run("legacy", func(t *testing.T) {
		project := t.TempDir()
		dir := filepath.Join(rundir.RunsDir(project), "wf-abc")
		writeDeadRun(t, dir)
		st, err := rundir.Read(dir)
		if err != nil {
			t.Fatal(err)
		}
		st.Pause = engine.Paused
		b, _ := json.Marshal(st)
		if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), b, 0o644); err != nil {
			t.Fatal(err)
		}

		var out, errOut strings.Builder
		if code := Run(context.Background(), []string{"status", "--project", project, "wf-abc"}, nil, &out, &errOut); code != 0 {
			t.Fatalf("exit %d: %s", code, errOut.String())
		}
		noPause(t, "status", out.String())
		if !strings.Contains(out.String(), "wf: not finished") {
			t.Errorf("status of a run that died paused:\n%s", out.String())
		}
		out.Reset()
		if code := Run(context.Background(), []string{"status", "--json", "--project", project, "wf-abc"}, nil, &out, &errOut); code != 0 {
			t.Fatalf("exit %d: %s", code, errOut.String())
		}
		if strings.Contains(out.String(), `"pause"`) {
			t.Errorf("status --json shows the pause of a run that died:\n%s", out.String())
		}

		w := startWatch(t, "--project", project, "wf-abc")
		if got := w.exit(t); got != 1 {
			t.Fatalf("exit %d, want 1; output:\n%s%s", got, w.out.String(), w.errOut.String())
		}
		noPause(t, "the watch", w.out.String())
		if !strings.Contains(w.out.String(), "interrupted") {
			t.Errorf("no resume hint:\n%s", w.out.String())
		}
	})
	t.Run("events", func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "run")
		run := startEvents(t, dir, "wf", "build")
		run.step("build", engine.Running)
		run.emit(events.Run{Event: "run", State: events.RunRunning, Pause: engine.Paused})
		if err := os.WriteFile(filepath.Join(dir, rundir.CheckpointFile), []byte(`{"inputs":{}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		// The runner dies: it lets go of the folder and sends no done event.
		run.ended = true
		run.log.Close()
		run.events.Close()
		run.claim.Release()
		for _, live := range []bool{false, true} {
			var out lockedBuffer
			w := &watcher{dir: dir, out: &out, live: live, screen: screenOn(&out, live)}
			if code := w.run(context.Background()); code != 1 {
				t.Fatalf("exit %d, want 1; output:\n%s", code, out.String())
			}
			noPause(t, fmt.Sprintf("the watch (live %v)", live), out.String())
			if !strings.Contains(out.String(), "interrupted") {
				t.Errorf("no resume hint:\n%s", out.String())
			}
		}
	})
}

// operatorRun is a run whose operator wrote a note on build and responded
// to the failure question of test, which stays open.
func operatorRun(t *testing.T) (string, *eventRun) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "run")
	run := startEvents(t, dir, "wf", "build", "test")
	run.step("build", engine.Running)
	run.step("build", engine.Passed)
	run.step("test", engine.Running)
	run.emit(events.Operator{Event: "operator", Kind: engine.OperatorStarted})
	run.emit(events.Operator{Event: "operator", Kind: engine.OperatorNote, Step: "build", Text: "Built in 3s; no warnings."})
	run.emit(events.Operator{Event: "operator", Kind: engine.OperatorStatus, Text: "The test fails on a fixture", Headline: "The test fails on a fixture", Confidence: "low"})
	q := events.Question{Event: "question", ID: "q1", Step: "test", Ask: "Step test failed: exit 1. Continue, or stop?",
		Choices: engine.FailureChoices, Failure: &events.Failure{Error: "exit 1"}}
	run.emit(q)
	q.Failure = &events.Failure{Error: "exit 1", Operator: &events.OperatorResponse{Verdict: engine.VerdictAnswer,
		WhatHappened: "The test could not open testdata/x.", Recommended: &events.Recommendation{Choice: engine.ActionRetry}}}
	run.emit(q)
	return dir, run
}

func TestWatchShowsTheOperatorsNotesAndResponse(t *testing.T) {
	dir, _ := operatorRun(t)
	var out lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &watcher{dir: dir, out: &out, live: true, screen: screenOn(&out, true)}
	code := make(chan int, 1)
	go func() { code <- w.run(ctx) }()
	waitfor.WaitFor(t, "the note and the response", func() bool {
		last := lastScreen(out.String())
		build, rest, ok := strings.Cut(last, "  build")
		return ok && strings.Contains(build, "STATUS") &&
			strings.Contains(rest, "\n       operator: Built in 3s; no warnings.\n") &&
			strings.Contains(rest, "\n  operator: The test fails on a fixture · unknown\n") &&
			strings.Contains(rest, "  test: Step test failed: exit 1. Continue, or stop?\n    The operator's response:\n"+
				"      What happened: The test could not open testdata/x.\n      Recommended answer: retry\n")
	})
	cancel()
	<-code
}

func TestWatchPrintsALineForANoteAndAResponse(t *testing.T) {
	dir, run := operatorRun(t)
	w := startWatch(t, dir)
	waitfor.WaitFor(t, "the note and the response", func() bool {
		out := w.out.String()
		return strings.Contains(out, "  build  operator: Built in 3s; no warnings.\n") &&
			strings.Contains(out, "  run  operator's update: The test fails on a fixture; unknown\n") &&
			strings.Contains(out, "  test  operator: The test could not open testdata/x.; it recommends retry\n")
	})
	run.emit(events.Operator{Event: "operator", Kind: engine.OperatorNote, Step: "build", Text: "Built in 3s; no warnings."})
	run.emit(events.Operator{Event: "operator", Kind: engine.OperatorNote, Text: "The run goes on."})
	run.emit(events.Operator{Event: "operator", Kind: engine.OperatorTitle, Text: "Fix flaky trail test"})
	now := time.Now()
	update := events.Operator{Event: "operator", Kind: engine.OperatorStatus, Text: "Retrying", Headline: "Retrying", Confidence: "medium",
		ETA: &events.ETA{From: now.Add(12 * time.Minute), To: now.Add(20 * time.Minute)}}
	run.emit(update)
	run.emit(update)
	waitfor.WaitFor(t, "the new update", func() bool {
		return strings.Contains(w.out.String(), "  run  operator's update: Retrying; about 12 to 20 min more (medium confidence)\n")
	})
	waitfor.WaitFor(t, "the run's note", func() bool { return strings.Contains(w.out.String(), "  run  operator: The run goes on.\n") })
	waitfor.WaitFor(t, "the run's title", func() bool { return strings.Contains(w.out.String(), "  run  title: Fix flaky trail test\n") })
	run.done(1, rundir.EndFailed)
	w.exit(t)
	out := w.out.String()
	for _, line := range []string{"build  operator:", "test  operator:", "run  title:", "operator's update: The test fails", "operator's update: Retrying"} {
		if n := strings.Count(out, line); n != 1 {
			t.Errorf("%q printed %d times, want once:\n%s", line, n, out)
		}
	}
}

// A step's agent's question shows its kind, its options, the operator's
// proposal and the looprail runs answer command, on the screen and as lines.
func TestWatchShowsAnAgentsQuestion(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	run := startEvents(t, dir, "wf", "code")
	run.step("code", engine.Running)
	run.emit(events.Question{Event: "question", ID: "q1", Step: "code", Ask: "Which part?", Choices: []string{"api", "ui"},
		Source: events.SourceAgent, Kind: engine.QuestionChoice, Options: []events.Option{{ID: "api", Label: "The API"}, {ID: "ui"}},
		Proposal: &events.Proposal{Value: "api", Evidence: "the plan names it"}})
	answer := "looprail runs answer " + dir + " --id q1 <api | ui> [text]"

	var out lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	screen := &watcher{dir: dir, out: &out, live: true, screen: screenOn(&out, true)}
	code := make(chan int, 1)
	go func() { code <- screen.run(ctx) }()
	waitfor.WaitFor(t, "the agent's question on the screen", func() bool {
		return strings.Contains(lastScreen(out.String()), "  code: Which part?\n    kind: choice (answer with one option's id, or decline)\n"+
			"    options:\n      - api: The API\n      - ui\n    the operator proposes: \"api\" (it proposes; a person decides)\n"+
			"      evidence: the plan names it\n    answer: "+answer+"\n")
	})
	cancel()
	<-code

	w := startWatch(t, dir)
	waitfor.WaitFor(t, "the agent's question as lines", func() bool {
		got := w.out.String()
		return strings.Contains(got, "code's agent asks a choice question: Which part? (answer: "+answer+")\n") &&
			strings.Contains(got, "code  options: api (The API), ui\n") &&
			strings.Contains(got, "code  operator: it proposes \"api\"; a person decides\n")
	})
	run.done(0, rundir.EndPassed)
	w.exit(t)
}

// A human step's typed question shows its kind, its options under their
// groups with the selected ones marked and the looprail runs answer command,
// with no decline, on the screen and as lines.
func TestWatchShowsAStepsTypedQuestion(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	run := startEvents(t, dir, "wf", "pick")
	run.step("pick", engine.Running)
	run.emit(events.Question{Event: "question", ID: "q1", Step: "pick", Ask: "Which tickets next?", Kind: engine.QuestionMultiChoice,
		Options: []events.Option{{ID: "none", Label: "None of them"}, {ID: "1412", Label: "Fix login", Group: "Worth doing", Selected: true},
			{ID: "1398", Group: "Worth doing"}, {ID: "1300", Group: "Later"}},
		Default: []any{"1412"}})
	answer := "looprail runs answer " + dir + ` --id q1 --value '["<option id>", ...]'`

	var out lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	screen := &watcher{dir: dir, out: &out, live: true, screen: screenOn(&out, true)}
	code := make(chan int, 1)
	go func() { code <- screen.run(ctx) }()
	waitfor.WaitFor(t, "the step's question on the screen", func() bool {
		return strings.Contains(lastScreen(out.String()), "  pick: Which tickets next?\n"+
			"    kind: multi_choice (answer with a JSON list of option ids, or stop to end the run)\n"+
			"    options:\n      - none: None of them\n      - 1412: Fix login [Worth doing] (selected)\n      - 1398 [Worth doing]\n      - 1300 [Later]\n"+
			"    default: [\"1412\"]\n    answer: "+answer+"\n")
	})
	cancel()
	<-code

	w := startWatch(t, dir)
	waitfor.WaitFor(t, "the step's question as lines", func() bool {
		got := w.out.String()
		return strings.Contains(got, "  pick asks a multi_choice question: Which tickets next? (answer: "+answer+")\n") &&
			strings.Contains(got, "  pick  options: none (None of them)\n") &&
			strings.Contains(got, "  pick  options under Worth doing: 1412 (Fix login) [selected], 1398\n") &&
			strings.Contains(got, "  pick  options under Later: 1300\n")
	})
	run.done(0, rundir.EndPassed)
	w.exit(t)
	if out := w.out.String(); strings.Contains(out, "decline") || strings.Contains(out, "agent") || strings.Contains(out, "in the harness") {
		t.Errorf("the step's question reads as an agent's or untyped:\n%s", out)
	}
}

// On a small screen the question waiting keeps its answer command whole:
// the steps give way first, a screen too small for the whole question shows
// its ask and its answer command, and one too small for those shows only
// its answer command, never cut to the width. A screen too small for the
// command keeps its start, and what is drawn always fits the screen.
func TestWatchKeepsTheAnswerOnASmallScreen(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	run := startEvents(t, dir, "wf", "build", "code")
	run.step("code", engine.Running)
	run.emit(events.Question{Event: "question", ID: "q1", Step: "code", Ask: "Which part?", Choices: []string{"api", "ui"},
		Source: events.SourceAgent, Kind: engine.QuestionChoice, Options: []events.Option{{ID: "api", Label: "The API"}, {ID: "ui"}}})
	answer := "looprail runs answer " + dir + " --id q1 <api | ui> [text]"
	line := "code answer: " + answer
	for _, c := range []struct {
		width, rows int
		has         []string
		is          string
	}{
		{width: 1000, rows: 12, has: []string{"... ", " more lines\n", "  code: Which part?\n", "    answer: " + answer + "\n"}},
		{width: 1000, rows: 6, has: []string{"Waiting for an answer", "  code: Which part?\n    answer: " + answer + "\n"}},
		{width: len(line)/2 + 1, rows: 3, is: line + "\n"},
		{width: 20, rows: 3, is: line[:37] + "...\n"},
	} {
		var out lockedBuffer
		ctx, cancel := context.WithCancel(context.Background())
		screen := &ui.Out{W: &out, Live: true, Width: c.width, Rows: c.rows}
		w := &watcher{dir: dir, out: &out, live: true, screen: screen}
		code := make(chan int, 1)
		go func() { code <- w.run(ctx) }()
		waitfor.WaitFor(t, fmt.Sprintf("the answer on a %dx%d screen", c.width, c.rows), func() bool {
			last := lastScreen(out.String())
			if strings.Contains(last, "STATUS") || screen.Height(strings.Split(strings.TrimSuffix(last, "\n"), "\n")) > c.rows-1 {
				return false
			}
			if c.is != "" {
				return last == c.is
			}
			for _, s := range c.has {
				if !strings.Contains(last, s) {
					return false
				}
			}
			return true
		})
		cancel()
		<-code
	}
}

// screenOn is a screen on out, live or not, wide enough that the watcher
// cuts no line of a test's.
func screenOn(out io.Writer, live bool) *ui.Out {
	return &ui.Out{W: out, Live: live, Width: 1000}
}

// lastScreen is the last screen a live watcher drew in out, as its lines
// read, without the escapes that clear the screen and each line.
func lastScreen(out string) string {
	screens := strings.Split(out, "\x1b[H\x1b[J")
	last := screens[len(screens)-1]
	return strings.NewReplacer("\x1b[2K", "", "\x1b[J", "", "\x1b[?25h", "").Replace(last)
}

// The header of a run whose process died before it finished says it was
// interrupted, as the status line does, and not that it runs.
func TestWatchHeaderOfADeadRun(t *testing.T) {
	dir := filepath.Join(rundir.RunsDir(t.TempDir()), "wf-abc")
	writeDeadRun(t, dir)
	if header := watchHeader(dir, model.New(), time.Now()); !strings.Contains(header, "wf-abc  interrupted") {
		t.Errorf("the header of a dead run: %q", header)
	}
}
