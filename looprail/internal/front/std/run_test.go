package std

import (
	"encoding/json"
	"io"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// lineChan hands each line written to the test, without blocking the
// writer.
type lineChan chan []byte

func (c lineChan) Write(p []byte) (int, error) {
	for _, l := range strings.Split(strings.TrimSpace(string(p)), "\n") {
		c <- []byte(l)
	}
	return len(p), nil
}

// attached is a Std sending the run events, the writer of its replies, and
// its lines.
type attached struct {
	t   *testing.T
	s   *Std
	in  *io.PipeWriter
	out lineChan
}

func newAttached(t *testing.T) *attached {
	inR, inW := io.Pipe()
	out := make(lineChan, 1000)
	t.Cleanup(func() { inW.Close() })
	return &attached{t: t, s: New(inR, out, WithRunEvents()), in: inW, out: out}
}

func (a *attached) send(line string) {
	a.t.Helper()
	if _, err := io.WriteString(a.in, line+"\n"); err != nil {
		a.t.Fatal(err)
	}
}

func (a *attached) next() map[string]any {
	a.t.Helper()
	select {
	case l := <-a.out:
		var m map[string]any
		if err := json.Unmarshal(l, &m); err != nil {
			a.t.Fatalf("%s: %v", l, err)
		}
		return m
	case <-time.After(30 * time.Second):
		a.t.Fatal("no line came")
	}
	return nil
}

// until is the next line that is a event, skipping the others.
func (a *attached) until(event string) map[string]any {
	a.t.Helper()
	for {
		if ev := a.next(); ev["event"] == event {
			return ev
		}
	}
}

func (a *attached) none() {
	a.t.Helper()
	select {
	case l := <-a.out:
		a.t.Fatalf("a line came: %s", l)
	default:
	}
}

func want(t *testing.T, ev map[string]any, fields map[string]any) {
	t.Helper()
	for k, v := range fields {
		if !reflect.DeepEqual(ev[k], v) {
			t.Fatalf("%v: %s is %#v, want %#v", ev, k, ev[k], v)
		}
	}
}

// A run sends run as starting, then as each part of its state changes,
// running once its own inputs are in, and done, with the resume command,
// just before done, with the steps that keep a signal once it stopped.
func TestTheRunEventFollowsTheRun(t *testing.T) {
	a := newAttached(t)
	s := a.s
	s.Paused(engine.Paused)
	s.Begin(designFile(), ".")
	want(t, a.next(), map[string]any{"event": "design"})
	want(t, a.next(), map[string]any{"event": "run", "state": "starting", "pause": "paused"})
	dir := t.TempDir()
	s.Located(dir)
	want(t, a.next(), map[string]any{"event": "run", "state": "starting", "dir": dir, "logs": "logs", "checkpoint": "checkpoint.json"})
	s.SetControl(func(string) error { return nil })
	want(t, a.next(), map[string]any{"controls": true})
	s.Paused("")
	if ev := a.next(); ev["pause"] != nil {
		t.Fatalf("still paused: %v", ev)
	}
	s.RunInputs("", map[string]any{"slug": "fix"})
	want(t, a.next(), map[string]any{"state": "running", "inputs": map[string]any{"": map[string]any{"slug": "fix"}}})
	s.RunInputs("", map[string]any{"slug": "fix"})
	s.Paused("")
	a.none()
	s.RunInputs("checks[1]/", map[string]any{"n": 1})
	if ev := a.next(); len(ev["inputs"].(map[string]any)) != 2 {
		t.Fatalf("inputs %v", ev["inputs"])
	}
	s.Operator(engine.OperatorEvent{Kind: engine.OperatorTitle, Text: "Fix the fixture"})
	want(t, a.next(), map[string]any{"event": "run", "title": "Fix the fixture"})
	want(t, a.next(), map[string]any{"event": "operator", "kind": "title"})
	s.Stopped("looprail run --continue --dir " + dir + " w.toml")
	a.none()
	s.SetControl(nil)
	if ev := a.next(); ev["controls"] != nil {
		t.Fatalf("controls after SetControl(nil): %v", ev)
	}
	// The run stopped while go waited on until.signal: go keeps a signal.
	if err := rundir.SignalWaiting(dir, "go"); err != nil {
		t.Fatal(err)
	}
	s.Done(1, "cancelled", nil)
	want(t, a.next(), map[string]any{"event": "run", "state": "done", "resume": "looprail run --continue --dir " + dir + " w.toml", "title": "Fix the fixture",
		"signals": []any{map[string]any{"step": "go"}}})
	want(t, a.next(), map[string]any{"event": "done", "exit": 1.0})
	s.Paused(engine.Paused)
	a.none()
}

// Without WithRunEvents a Std sends none of the lines an attached front end
// needs, so the lines of run --std stay as they were.
func TestNoRunEventWithoutTheOption(t *testing.T) {
	out := &lineLog{}
	s := New(strings.NewReader(""), out)
	s.Begin(designFile(), ".")
	s.Located(filepath.Join(t.TempDir(), "run"))
	s.SetControl(func(string) error { return nil })
	s.RunInputs("", map[string]any{"a": 1})
	s.OperatorWork(operatorWork())
	s.OperatorTurn(operatorWork().Queue[0])
	s.Done(0, "passed", nil)
	if len(out.lines) != 2 || !strings.HasPrefix(out.lines[0], `{"event":"design"`) || !strings.HasPrefix(out.lines[1], `{"event":"done"`) {
		t.Errorf("lines %q", out.lines)
	}
}
