package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const e2eLooprail = `
[metadata]
spec_version = "1.0.0"
name = "e2e"
description = "A looprail with no git in it."

[inputs.static]
title = { description = "The title.", schema = { type = "string", minLength = 1, maxLength = 20 } }
count = { description = "The count.", schema = { type = "integer", minimum = 1 }, default = 2 }
work = { description = "The work.", schema = { type = "string" } }

[inputs.derived]
file = "out-{{ inputs.count }}.txt"

[limits.shell]
max_parallel = 1

[[step.write]]
kind = "shell"
description = "Runs write."
cwd = "{{ inputs.work }}"
run = [
  "printf '%s\n' {{ inputs.title }} > {{ inputs.file }}",
  "echo noise-on-stderr",
  "echo lines=1 >> $LOOPRAIL_OUTPUTS",
]

[step.write.outputs]
lines = { description = "The lines.", schema = { type = "integer", minimum = 1 } }

[[step.check]]
kind = "shell-gate"
description = "Runs check."
needs = ["write"]
cwd = "{{ inputs.work }}"
run = ["grep -q nothing-like-this {{ inputs.file }}"]
accept_exit = [0, 1]

[[step.labels]]
kind = "shell"
description = "Runs labels."
run = ["""echo '{"labels":["a","b c"]}' > $LOOPRAIL_OUTPUTS"""]

[step.labels.outputs]
labels = { description = "The labels.", schema = { type = "array" } }

[[step.approve]]
kind = "human"
description = "Runs approve."
needs = ["check", "labels"]
ask = "Ship {{ inputs.title }} with {{ steps.write.outputs.lines }} line?"

[[step.skipped]]
kind = "shell"
description = "Runs skipped."
needs = ["approve"]
when = "{{ steps.approve.outputs.answer == 'skip-me' }}"
run = ["false"]

[[step.tag]]
kind = "shell"
description = "Runs tag."
needs = ["approve", "labels"]
for_each = "{{ steps.labels.outputs.labels }}"
cwd = "{{ inputs.work }}"
run = ["echo {{ each }} >> tags"]

[[step.final]]
kind = "shell"
description = "Runs final."
needs = ["tag", "skipped"]
cwd = "{{ inputs.work }}"
run = ["test -f tags"]
`

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type session struct {
	t      *testing.T
	in     *io.PipeWriter
	events chan map[string]any
	code   chan int
	stderr *lockedBuffer
	seen   []map[string]any
	limits []map[string]any
	design []map[string]any
	// followed are the run, operator_work and operator_turn events, by
	// which a front end follows the run's state, controls and operator.
	followed []map[string]any
}

// followedEvents are the events next keeps in s.followed.
var followedEvents = []string{"run", "operator_work", "operator_turn"}

func start(t *testing.T, stdin io.Reader, args ...string) *session {
	t.Helper()
	return startCtx(t, context.Background(), stdin, args...)
}

func startCtx(t *testing.T, ctx context.Context, stdin io.Reader, args ...string) *session {
	t.Helper()
	inR, inW := io.Pipe()
	if stdin != nil {
		go func() {
			io.Copy(inW, stdin)
			inW.Close()
		}()
	}
	outR, outW := io.Pipe()
	s := &session{t: t, in: inW, events: make(chan map[string]any, 100), code: make(chan int, 1), stderr: &lockedBuffer{}}
	go func() {
		code := Run(ctx, args, inR, outW, s.stderr)
		outW.Close()
		s.code <- code
	}()
	go func() {
		defer close(s.events)
		sc := bufio.NewScanner(outR)
		for sc.Scan() {
			var m map[string]any
			if err := json.Unmarshal(sc.Bytes(), &m); err != nil || m["event"] == nil {
				m = map[string]any{"event": "NOT AN EVENT", "line": sc.Text()}
			}
			s.events <- m
		}
	}()
	t.Cleanup(func() { inW.Close() })
	return s
}

// next returns the next event that is not a limits, design or followed
// event. Limits events are kept in s.limits, the design event in s.design,
// and those of followedEvents in s.followed.
func (s *session) next() map[string]any {
	s.t.Helper()
	for {
		ev := s.raw()
		name, _ := ev["event"].(string)
		switch {
		case name == "limits":
			s.limits = append(s.limits, ev)
		case name == "design":
			s.design = append(s.design, ev)
		case slices.Contains(followedEvents, name):
			s.followed = append(s.followed, ev)
		default:
			return ev
		}
	}
}

func (s *session) raw() map[string]any {
	s.t.Helper()
	select {
	case ev, ok := <-s.events:
		if !ok {
			s.t.Fatalf("stdout closed; events so far %v\nstderr: %s", s.seen, s.stderr)
		}
		if ev["event"] == "NOT AN EVENT" {
			s.t.Fatalf("stdout carried %q", ev["line"])
		}
		if name, _ := ev["event"].(string); name != "limits" && name != "design" && !slices.Contains(followedEvents, name) {
			s.seen = append(s.seen, ev)
		}
		return ev
	case <-time.After(30 * time.Second):
		s.t.Fatalf("no event came; events so far %v\nstderr: %s", s.seen, s.stderr)
	}
	return nil
}

// until reads events up to and including the first that is not a step
// event, and returns it.
func (s *session) until() map[string]any {
	s.t.Helper()
	for {
		if ev := s.next(); ev["event"] != "step" {
			return ev
		}
	}
}

func (s *session) send(line string) {
	s.t.Helper()
	if _, err := io.WriteString(s.in, line+"\n"); err != nil {
		s.t.Fatal(err)
	}
}

func (s *session) want(ev map[string]any, fields map[string]any) {
	s.t.Helper()
	for k, v := range fields {
		if !reflect.DeepEqual(ev[k], v) {
			s.t.Fatalf("event %v: %s is %#v, want %#v", ev, k, ev[k], v)
		}
	}
}

func (s *session) exit() int {
	s.t.Helper()
	for {
		ev := s.next()
		if ev["event"] == "done" {
			code := <-s.code
			if ev["exit"] != float64(code) {
				s.t.Errorf("done says %v, exit %d", ev["exit"], code)
			}
			if _, more := <-s.events; more {
				s.t.Error("an event came after done")
			}
			return code
		}
	}
}

func (s *session) steps() map[string]string {
	out := map[string]string{}
	for _, ev := range s.seen {
		if ev["event"] == "step" && ev["item"] == nil {
			out[ev["step"].(string)] = ev["status"].(string)
		}
	}
	return out
}

func writeLooprail(t *testing.T, text string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "wf.toml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestStdRun(t *testing.T) {
	wf := writeLooprail(t, e2eLooprail)
	work, dir := t.TempDir(), filepath.Join(t.TempDir(), "run")
	inputs, _ := json.Marshal(map[string]any{"title": "", "work": work})
	s := start(t, nil, "run", "--std", "--dir", dir, wf, string(inputs))

	ev := s.next()
	s.want(ev, map[string]any{"event": "inputs"})
	wantFields := []any{
		map[string]any{"name": "title", "description": "The title.", "schema": map[string]any{"type": "string", "minLength": 1.0, "maxLength": 20.0}},
		map[string]any{"name": "count", "description": "The count.", "default": 2.0, "schema": map[string]any{"type": "integer", "minimum": 1.0}},
		map[string]any{"name": "work", "description": "The work.", "schema": map[string]any{"type": "string"}},
	}
	if !reflect.DeepEqual(ev["fields"], wantFields) {
		t.Fatalf("fields %v", ev["fields"])
	}
	s.want(s.next(), map[string]any{"event": "error", "error": "bad input", "field": "title"})

	s.send(`{"inputs":{"title":"this title is far too long"}}`)
	s.want(s.next(), map[string]any{"event": "error", "error": "bad input", "field": "title"})
	s.send(`{"inputs":{"title":"it's done'; rm -rf /"}}`)

	ev = s.until()
	s.want(ev, map[string]any{"event": "question", "step": "approve", "ask": "Ship it's done'; rm -rf / with 1 line?"})
	s.send(`{"answer":"tag","text":"continue"}`)
	s.want(s.next(), map[string]any{"event": "error", "error": "not waiting", "step": "tag"})
	s.send(`not json`)
	s.want(s.next(), map[string]any{"event": "error", "error": "bad input"})
	s.send(`{"answer":"approve","text":"continue"}`)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}

	want := map[string]string{"write": "passed", "check": "passed", "labels": "passed", "approve": "passed", "skipped": "skipped", "tag": "passed", "final": "passed"}
	if got := s.steps(); !reflect.DeepEqual(got, want) {
		t.Errorf("steps %v", got)
	}
	for _, ev := range s.seen {
		if ev["step"] == "check" && ev["status"] == "passed" && ev["accepted"] != true {
			t.Errorf("check event %v", ev)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(work, "out-2.txt")); string(data) != "it's done'; rm -rf /\n" {
		t.Errorf("out-2.txt holds %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(work, "tags")); string(data) != "a\nb c\n" {
		t.Errorf("tags holds %q", data)
	}
	if !strings.Contains(s.stderr.String(), "noise-on-stderr") {
		t.Errorf("command output did not reach stderr: %s", s.stderr)
	}
	if recs, err := logs.Tail(dir, math.MaxInt, logs.NoNested(), logs.OnlyProducer("write~1")); err != nil || countRecords(recs, logs.KindCall, "write", -1, "") == 0 ||
		countRecords(recs, logs.KindCall, "write", -1, "") != countRecords(recs, logs.KindResult, "write", -1, "exit 0") || countRecords(recs, logs.KindOutput, "write", -1, "") != 0 {
		t.Errorf("write's log: %v %+v", err, recs)
	}
	if recs := runRecords(t, dir); countRecords(recs, logs.KindAnswer, "approve", -1, "continue") != 1 {
		t.Errorf("the run's log has no answer:\n%+v", recs)
	}

	var out, errOut bytes.Buffer
	if code := Run(context.Background(), []string{"status", "--dir", dir}, nil, &out, &errOut); code != 0 {
		t.Fatalf("status exit %d: %s", code, errOut.String())
	}
	for _, line := range []string{
		"e2e: finished, exit 0",
		"check    shell-gate  passed   1      yes",
		"skipped  shell       skipped  0      -",
		`    answer: "continue"`,
		"    items: 2 passed",
		"6 passed, 1 skipped (skipped)",
	} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("status has no %q:\n%s", line, out.String())
		}
	}
}

func TestStdStop(t *testing.T) {
	wf := writeLooprail(t, e2eLooprail)
	dir := filepath.Join(t.TempDir(), "run")
	inputs, _ := json.Marshal(map[string]any{"title": "x", "work": t.TempDir()})
	s := start(t, nil, "run", "--std", "--dir", dir, wf, string(inputs))
	s.want(s.until(), map[string]any{"event": "question", "step": "approve"})
	s.send(`{"answer":"approve","text":"stop"}`)
	if code := s.exit(); code != 1 {
		t.Fatalf("exit %d", code)
	}
	steps := s.steps()
	if steps["approve"] != "failed" || steps["final"] != "pending" || steps["tag"] != "pending" {
		t.Errorf("steps %v", steps)
	}
	var out bytes.Buffer
	Run(context.Background(), []string{"status", dir}, nil, &out, io.Discard)
	for _, line := range []string{"e2e: finished, exit 1", "approve  human       FAILED", "error: a person answered stop", "not run (skipped, tag, final)"} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("status has no %q:\n%s", line, out.String())
		}
	}
}

func TestStdLooprailFromStdin(t *testing.T) {
	dir := t.TempDir()
	s := start(t, strings.NewReader(`{"metadata":{"spec_version":"1.0.0","name":"j"},"step":{"hi":{"kind":"shell","description":"Runs a.","run":["echo hi from json >&2"]}}}`), "run", "--std", "--dir", dir)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d: %s", code, s.stderr)
	}
	if !strings.Contains(s.stderr.String(), "hi from json") {
		t.Errorf("stderr %s", s.stderr)
	}
}

func TestStdInvalidFile(t *testing.T) {
	wf := writeLooprail(t, "[metadata]\nspec_version = \"1.0.0\"\nname = \"bad\"\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"echo {{ steps.nope.status }}\"]\n")
	s := start(t, nil, "run", "--std", "--dir", t.TempDir(), wf)
	if code := s.exit(); code != 2 {
		t.Fatalf("exit %d", code)
	}
	if len(s.seen) != 1 {
		t.Errorf("events %v", s.seen)
	}
	if !strings.Contains(s.stderr.String(), `step.a.run[0]: {{ steps.nope.status }}: no step is named "nope"`) {
		t.Errorf("stderr %s", s.stderr)
	}
}

func TestCLIErrors(t *testing.T) {
	for _, tt := range []struct {
		args []string
		code int
		out  string
	}{
		{args: []string{"version"}, code: 0, out: "dev (spec " + spec.Version + ")\n"},
		{args: []string{}, code: 2},
		{args: []string{"frobnicate"}, code: 2},
		{args: []string{"run", "wf.toml"}, code: 2},
		{args: []string{"run", "--std", "--limit", "gpu=1", "wf.toml"}, code: 2},
		{args: []string{"run", "--std", "--kind-limit", "gpu=1", "wf.toml"}, code: 2},
		{args: []string{"run", "--std", "--kind-limit", "agent=0", "wf.toml"}, code: 2},
		{args: []string{"run", "--std", "a", "b", "c"}, code: 2},
		{args: []string{"run", "--std", "/does/not/exist.toml"}, code: 2},
		{args: []string{"status"}, code: 2},
		{args: []string{"status", "--dir", "/does/not/exist"}, code: 2},
	} {
		var out bytes.Buffer
		code := Run(context.Background(), tt.args, strings.NewReader(""), &out, io.Discard)
		if code != tt.code || tt.out != "" && out.String() != tt.out {
			t.Errorf("%v: exit %d, out %q", tt.args, code, out.String())
		}
	}
}

func TestParseRunArgs(t *testing.T) {
	opts, err := parseRunArgs([]string{"--limit", "shell=4", "wf.toml", "--std", "--limit", "agent.claude-agent-acp=3", "--kind-limit", "agent=5", `{"a":1}`, "--dir", "d"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	want := runOptions{std: true, dir: "d", limits: map[string]int{"shell": 4, "agent.claude-agent-acp": 3}, kinds: map[string]int{"agent": 5}, sets: spec.Sets{}, path: "wf.toml", inputs: `{"a":1}`,
		notify: notify.Resolved{Switch: notify.SwitchTestBinary}}
	if !reflect.DeepEqual(opts, want) {
		t.Errorf("got %+v", opts)
	}
	opts, err = parseRunArgs([]string{"--std", `{"a":1}`}, io.Discard)
	if err != nil || opts.path != "" || opts.inputs != `{"a":1}` {
		t.Errorf("got %+v %v", opts, err)
	}
}

// TestStopWithParentGrace checks that --stop-with-parent alone gives the
// default grace and leaves the looprail as the next argument, that a grace
// goes after =, and that no grace turns it off unseen.
func TestStopWithParentGrace(t *testing.T) {
	for _, c := range []struct {
		args []string
		want time.Duration
	}{
		{[]string{"--std", "--stop-with-parent", "wf.toml"}, defaultGrace},
		{[]string{"--std", "--stop-with-parent=30s", "wf.toml"}, 30 * time.Second},
		{[]string{"--std", "wf.toml"}, 0},
	} {
		opts, err := parseRunArgs(c.args, io.Discard)
		if err != nil || opts.stopWithParent != c.want || opts.path != "wf.toml" {
			t.Errorf("%v: got %v, path %q, %v; want %v", c.args, opts.stopWithParent, opts.path, err, c.want)
		}
	}
	for _, grace := range []string{"0", "0s", "-1s", "false", "soon"} {
		if _, err := parseRunArgs([]string{"--std", "--stop-with-parent=" + grace, "wf.toml"}, io.Discard); err == nil {
			t.Errorf("--stop-with-parent=%s: taken, want it refused", grace)
		}
	}
}
