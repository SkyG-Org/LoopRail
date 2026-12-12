package runner

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/std"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

func TestKillAfterIsNotInheritedByTheSteps(t *testing.T) {
	t.Setenv(EnvKillAfter, "50ms")
	if got := KillAfter(); got != 50*time.Millisecond {
		t.Errorf("KillAfter() = %s, want 50ms", got)
	}
	if v, ok := os.LookupEnv(EnvKillAfter); ok {
		t.Errorf("%s is still %q for the run's steps", EnvKillAfter, v)
	}
	t.Setenv(EnvKillAfter, "")
	if got := KillAfter(); got != 0 {
		t.Errorf("KillAfter() with none set = %s, want 0", got)
	}
}

// A run with its looprail on stdin ignores LOOPRAIL_KILL_AFTER and takes
// only the grace of run --std --stop-with-parent; a run of a file takes
// LOOPRAIL_KILL_AFTER first. Neither leaves it for the steps.
func TestKillGraceOfAStdinRunIgnoresTheEnv(t *testing.T) {
	const flag, env = 2 * time.Second, 50 * time.Millisecond
	for _, tc := range []struct {
		name, path, env string
		flag, want      time.Duration
	}{
		{"stdin with the env", "-", "50ms", flag, flag},
		{"stdin with the env and no flag", "", "50ms", 0, 0},
		{"stdin with no env", "-", "", flag, flag},
		{"a file with the env", "w.toml", "50ms", flag, env},
		{"a file with the env and no flag", "w.toml", "50ms", 0, env},
		{"a file with no env", "w.toml", "", flag, flag},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(EnvKillAfter, tc.env)
			if got := killGrace(Options{Path: tc.path, KillAfter: tc.flag}); got != tc.want {
				t.Errorf("killGrace = %s, want %s", got, tc.want)
			}
			if v, ok := os.LookupEnv(EnvKillAfter); ok {
				t.Errorf("%s is still %q for the run's steps", EnvKillAfter, v)
			}
		})
	}
}

func TestSupervisedRunStopsWhenItsServerGoes(t *testing.T) {
	r, w := io.Pipe()
	killed := make(chan string, 1)
	ctx, answers, stop := Supervised(context.Background(), 50*time.Millisecond, r, io.Discard, func(end string) { killed <- end })
	defer stop()
	go io.Copy(io.Discard, answers)
	w.Close()
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the end of stdin did not interrupt the run")
	}
	select {
	case end := <-killed:
		if end != rundir.EndInterrupted {
			t.Errorf("a run whose server went was killed as %q, want interrupted", end)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a run that did not stop was not killed")
	}
}

func TestSupervisedRunThatStopsIsNotKilled(t *testing.T) {
	r, w := io.Pipe()
	defer w.Close()
	killed := false
	ctx, _, stop := Supervised(context.Background(), time.Hour, r, io.Discard, func(string) { killed = true })
	stop()
	if ctx.Err() == nil || killed {
		t.Errorf("after stop: ctx %v, killed %v", ctx.Err(), killed)
	}
}

func TestUnsupervisedRunIsLeftAlone(t *testing.T) {
	r, w := io.Pipe()
	ctx, answers, stop := Supervised(context.Background(), 0, r, io.Discard, func(string) {})
	defer stop()
	w.Close()
	io.Copy(io.Discard, answers)
	if ctx.Err() != nil || answers != io.Reader(r) {
		t.Error("an unsupervised run is watched")
	}
}

// TestSupervisedSIGTERMMarksTheServerGoneFirst checks SIGTERM reaches only
// the supervised run's handler, which marks the server gone before it
// cancels the run. The parent stands in for main's handler, and keeps the
// test binary alive should the signal reach it.
func TestSupervisedSIGTERMMarksTheServerGoneFirst(t *testing.T) {
	parent, cancel := signal.NotifyContext(context.Background(), syscall.SIGTERM)
	defer cancel()
	r, w := io.Pipe()
	defer w.Close()
	ctx, _, stop := Supervised(parent, time.Hour, r, io.Discard, func(string) {})
	defer stop()
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("SIGTERM did not interrupt the run")
	}
	if !Gone(ctx) {
		t.Error("the run was cancelled before the server was marked gone")
	}
	if parent.Err() != nil {
		t.Error("main's handler heard SIGTERM too")
	}
}

// A run that was cancelled, with nothing to watch the end of, is killed as
// cancelled once it has not stopped within its grace period, and gives back
// no reader.
func TestSupervisedCancelledRunIsKilledAsCancelled(t *testing.T) {
	parent, cancel := context.WithCancel(context.Background())
	killed := make(chan string, 1)
	_, answers, stop := Supervised(parent, 50*time.Millisecond, nil, io.Discard, func(end string) { killed <- end })
	defer stop()
	if answers != nil {
		t.Errorf("Supervised gave a reader %v for none", answers)
	}
	cancel()
	select {
	case end := <-killed:
		if end != rundir.EndCancelled {
			t.Errorf("a cancelled run was killed as %q, want cancelled", end)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a cancelled run that did not stop was not killed")
	}
}

func TestKillDoesNotWaitOnAStuckEnd(t *testing.T) {
	r := &runnerState{events: &rundir.EventsWriter{}}
	r.emu.Lock()
	if r.endWithin(50*time.Millisecond, rundir.EndInterrupted) {
		t.Fatal("the run's end was written while its lock was held")
	}
	r.emu.Unlock()
	if !(&runnerState{events: &rundir.EventsWriter{}}).endWithin(10*time.Second, rundir.EndInterrupted) {
		t.Error("the run's end was not written with its lock free")
	}
}

// The end the kill path writes is the one the record holds: the kill's for
// a run still going, the run's own for one that recorded its end. events.jsonl
// ends with that done event, though a step's event comes after it, and the
// run's own done event, sent later, is not sent.
func TestKillEndsTheRunAsItsRecordSays(t *testing.T) {
	for _, c := range []struct {
		name     string
		recorded bool
		exit     int
		end      string
	}{
		{"going", false, engine.StoppedExit, rundir.EndCancelled},
		{"ended", true, 0, rundir.EndPassed},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			rec, err := rundir.Open(dir, rundir.State{Looprail: "w", Started: time.Now().UTC()}, false)
			if err != nil {
				t.Fatal(err)
			}
			defer rec.Finish(1, rundir.EndInterrupted)
			if c.recorded {
				rec.Ended(0, rundir.EndPassed)
			}
			events, err := rundir.OpenEvents(dir)
			if err != nil {
				t.Fatal(err)
			}
			r := &runnerState{events: events}
			front := std.New(strings.NewReader(""), eventsOut{w: events})
			r.setFront(front)
			r.setRecord(rec)
			r.end(rundir.EndCancelled)
			front.Changed(engine.Event{Step: "a"}, []engine.StepState{{Name: "a", Kind: "shell", Status: engine.Running}})
			r.done(func() { front.Done(0, rundir.EndPassed, nil) })

			st, err := rundir.Read(dir)
			if err != nil || st.Exit == nil || *st.Exit != c.exit || st.End != c.end {
				t.Errorf("state.json %+v, %v; want exit %d, end %s", st, err, c.exit, c.end)
			}
			b, err := os.ReadFile(filepath.Join(dir, rundir.EventsFile))
			if err != nil {
				t.Fatal(err)
			}
			lines := strings.Split(strings.TrimSpace(string(b)), "\n")
			var last struct {
				Event, End string
				Exit       int
			}
			if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil || last.Event != "done" || last.Exit != c.exit || last.End != c.end {
				t.Errorf("events.jsonl ends with %s, want a done event with exit %d, end %s", lines[len(lines)-1], c.exit, c.end)
			}
			if n := strings.Count(string(b), `"event":"done"`); n != 1 {
				t.Errorf("events.jsonl has %d done events, want 1", n)
			}
		})
	}
}
