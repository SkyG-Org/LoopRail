package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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
		w.code <- statusWith(ctx, append([]string{"--watch"}, args...), w.out, w.errOut, 5*time.Millisecond, webHooks{})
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

func TestWatchPrintsALinePerChange(t *testing.T) {
	for _, tc := range []struct {
		name string
		exit int
		want int
	}{{"passed", 0, 0}, {"failed", 3, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "run")
			steps := []engine.StepState{{Name: "build", Kind: "shell", Status: engine.Pending}, {Name: "test", Kind: "shell", Status: engine.Pending}}
			rec, err := rundir.Open(dir, rundir.State{Looprail: "wf", Started: time.Now().UTC(), Steps: steps}, false)
			if err != nil {
				t.Fatal(err)
			}
			w := startWatch(t, dir)
			waitfor.WaitFor(t, "the watch to start", func() bool { return strings.Contains(w.out.String(), "watching wf") })

			changes := []struct{ step, status string }{
				{"build", engine.Running}, {"build", engine.Passed}, {"test", engine.Running}, {"test", engine.Passed},
			}
			for _, c := range changes {
				for i := range steps {
					if steps[i].Name == c.step {
						steps[i].Status = c.status
					}
				}
				rec.Changed(engine.Event{Step: c.step, Status: c.status}, append([]engine.StepState(nil), steps...))
				rec.Log().Step(c.step, 1, nil, nil).Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: "a record of " + c.step})
				waitfor.WaitFor(t, c.step+" "+c.status, func() bool { return strings.Contains(w.out.String(), stepLine(c.step, c.status)) })
			}
			if err := rec.Finish(tc.exit, tc.name); err != nil {
				t.Fatal(err)
			}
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
		})
	}
}

func TestWatchAtATerminalShowsTheLastRecords(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "run")
	rec, err := rundir.Open(dir, rundir.State{Looprail: "wf", Started: time.Now().UTC(),
		Steps: []engine.StepState{{Name: "build", Kind: "shell", Status: engine.Running}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	child, err := rundir.Open(filepath.Join(dir, "steps", "checks", "1", "items", "1", "run"), rundir.State{Looprail: "child", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	build, probe := rec.Log().Step("build", 1, nil, nil), child.Log().Step("probe", 1, nil, nil)
	for i := range 12 {
		w := build
		if i == 11 {
			w = probe
		}
		w.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: fmt.Sprintf("record %02d\nmore", i)})
	}
	if err := child.Finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	if err := rec.Finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	var out lockedBuffer
	w := &watcher{dir: dir, out: &out, live: true, poll: 5 * time.Millisecond}
	if code := w.run(context.Background()); code != 0 {
		t.Fatalf("exit %d:\n%s", code, out.String())
	}
	screens := strings.Split(out.String(), "\x1b[H\x1b[J")
	last := screens[len(screens)-1]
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

func writeDeadRun(t *testing.T, dir string) {
	t.Helper()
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
	rec, err := rundir.Open(dir, rundir.State{Looprail: "wf", Started: time.Now().UTC()}, false)
	if err != nil {
		t.Fatal(err)
	}
	w := startWatch(t, dir)
	waitfor.WaitFor(t, "the watch to start", func() bool { return strings.Contains(w.out.String(), "watching wf") })
	rec.Pause(engine.Paused)
	waitfor.WaitFor(t, "the pause", func() bool { return strings.Contains(w.out.String(), "the run is paused") })
	if st, _ := rundir.Read(dir); !strings.Contains(watchHeader(dir, st, rundir.Activity{}, time.Now()), engine.Paused) {
		t.Errorf("the header of a paused run: %q", watchHeader(dir, st, rundir.Activity{}, time.Now()))
	}
	rec.Pause("")
	waitfor.WaitFor(t, "the resume", func() bool { return strings.Contains(w.out.String(), "the run is resumed") })
	if err := rec.Finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	w.exit(t)
}

// operatorRun is a run folder whose operator wrote a note on build and
// responded to the failure question of test, which stays open.
func operatorRun(t *testing.T) (string, *rundir.Record) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "run")
	rec, err := rundir.Open(dir, rundir.State{Looprail: "wf", Started: time.Now().UTC(), Steps: []engine.StepState{
		{Name: "build", Kind: "shell", Status: engine.Passed}, {Name: "test", Kind: "shell", Status: engine.Running}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorStarted})
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Step: "build", Text: "Built in 3s; no warnings."})
	q := engine.Question{Step: "test", Ask: "Step test failed: exit 1. Continue, or stop?",
		Choices: engine.FailureChoices, Failure: &engine.Failure{Error: "exit 1"}}
	rec.Question(q)
	f := *q.Failure
	f.Operator = &engine.OperatorResponse{Verdict: engine.VerdictAnswer, WhatHappened: "The test could not open testdata/x.",
		Recommended: &engine.Recommendation{Choice: engine.ActionRetry}}
	q.Failure = &f
	rec.Revise(q)
	return dir, rec
}

func TestWatchShowsTheOperatorsNotesAndResponse(t *testing.T) {
	dir, rec := operatorRun(t)
	defer rec.Finish(1, rundir.EndFailed)
	var out lockedBuffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	w := &watcher{dir: dir, out: &out, live: true, poll: 5 * time.Millisecond}
	code := make(chan int, 1)
	go func() { code <- w.run(ctx) }()
	waitfor.WaitFor(t, "the note and the response", func() bool {
		screens := strings.Split(out.String(), "\x1b[H\x1b[J")
		last := screens[len(screens)-1]
		build, rest, ok := strings.Cut(last, "  build")
		return ok && strings.Contains(build, "STATUS") &&
			strings.Contains(rest, "\n       operator: Built in 3s; no warnings.\n") &&
			strings.Contains(rest, "  test: Step test failed: exit 1. Continue, or stop?\n    The operator's response:\n"+
				"      What happened: The test could not open testdata/x.\n      Recommended answer: retry\n")
	})
	cancel()
	<-code
}

func TestWatchPrintsALineForANoteAndAResponse(t *testing.T) {
	dir, rec := operatorRun(t)
	w := startWatch(t, dir)
	waitfor.WaitFor(t, "the note and the response", func() bool {
		out := w.out.String()
		return strings.Contains(out, "  build  operator: Built in 3s; no warnings.\n") &&
			strings.Contains(out, "  test  operator: The test could not open testdata/x.; it recommends retry\n")
	})
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Step: "build", Text: "Built in 3s; no warnings."})
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorNote, Text: "The run goes on."})
	rec.Operator(engine.OperatorEvent{Kind: engine.OperatorTitle, Text: "Fix flaky V2 trail test"})
	waitfor.WaitFor(t, "the run's note", func() bool { return strings.Contains(w.out.String(), "  run  operator: The run goes on.\n") })
	waitfor.WaitFor(t, "the run's title", func() bool { return strings.Contains(w.out.String(), "  run  title: Fix flaky V2 trail test\n") })
	if err := rec.Finish(1, rundir.EndFailed); err != nil {
		t.Fatal(err)
	}
	w.exit(t)
	out := w.out.String()
	for _, line := range []string{"build  operator:", "test  operator:", "run  title:"} {
		if n := strings.Count(out, line); n != 1 {
			t.Errorf("%q printed %d times, want once:\n%s", line, n, out)
		}
	}
}

func TestAStoppedInvestigationsLineSaysSo(t *testing.T) {
	got := responseLine(&engine.OperatorResponse{Verdict: engine.VerdictStopped, WhatHappened: "A person stopped the operator before it answered."})
	if got != "the operator was stopped before it answered" {
		t.Errorf("the line is %q", got)
	}
}
