package supervisor

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/flow"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/runner"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

func brokenReply([]byte) error { return errors.New("the run folder is gone") }

func TestProvideKeepsTheRequestWhenTheWriteFails(t *testing.T) {
	s := New(Config{Scope: t.TempDir()})
	s.discover.Do(func() {})
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.proc = &proc{pid: 1, reply: brokenReply}
	s.add(r)
	feed(t, r,
		`{"event":"question","id":"q1","step":"a","ask":"a?"}`,
		`{"event":"question","id":"q2","step":"b","ask":"b?"}`,
	)
	text := "yes"
	if _, err := s.Provide(context.Background(), r.id, "q1", Answer{Text: &text}); err == nil || !strings.Contains(err.Error(), "the run folder is gone") {
		t.Fatalf("provide: %v", err)
	}
	if len(r.pending) != 2 || r.pending[0].ID != "q1" || r.state != NeedsInput {
		t.Errorf("after a failed answer: %s %+v", r.state, r.pending)
	}
	r.pending = nil
	feed(t, r, `{"event":"inputs","fields":[]}`, `{"event":"error","error":"bad input","field":"who","message":"is required"}`)
	if _, err := s.Provide(context.Background(), r.id, "", Answer{Inputs: map[string]any{"who": "x"}}); err == nil {
		t.Fatal("inputs to a run folder that is gone")
	}
	if len(r.pending) != 1 || len(r.pending[0].Errors) != 1 || r.state != AwaitingInputs {
		t.Errorf("after failed inputs: %s %+v", r.state, r.pending)
	}
}

// A question waits until the run closes it, whatever its step does.
func TestQuestionsGoWhenTheRunClosesThem(t *testing.T) {
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.proc = &proc{pid: 1}
	feed(t, r,
		`{"event":"question","id":"q1","step":"review","item":0,"ask":"a?"}`,
		`{"event":"question","id":"q2","step":"review","item":1,"ask":"b?"}`,
		`{"event":"question","id":"q3","step":"ship","ask":"c?"}`,
		`{"event":"step","step":"review","item":0,"status":"running"}`,
		`{"event":"closed","id":"q2"}`,
		`{"event":"step","step":"review","item":1,"status":"failed"}`,
	)
	if len(r.pending) != 2 || r.pending[0].ID != "q1" || r.pending[1].ID != "q3" {
		t.Fatalf("after q2 closed: %+v", r.pending)
	}
	feed(t, r, `{"event":"closed","id":"q3","reply":"r-1"}`, `{"event":"closed","id":"q1"}`, `{"event":"step","step":"review","status":"passed"}`)
	if len(r.pending) != 0 || r.state != Running {
		t.Errorf("after every question closed: %s %+v", r.state, r.pending)
	}
}

// An agent's question of each kind is pending with its fields. An answer
// the run refuses leaves it pending and says why; decline and an answer the
// run takes answer it, and the answer's files go to the run folder.
func TestProvideAnswersAnAgentsQuestion(t *testing.T) {
	s := New(Config{Scope: t.TempDir()})
	s.discover.Do(func() {})
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	var sent []map[string]any
	// The fake run refuses values that are not a list, and takes the rest.
	r.proc = &proc{pid: 1, exited: make(chan struct{}), reply: func(b []byte) error {
		var line map[string]any
		json.Unmarshal(b, &line)
		sent = append(sent, line)
		ev := `{"event":"closed","id":"` + line["answer"].(string) + `","reply":"` + line["id"].(string) + `"}`
		if v, ok := line["values"]; ok {
			if _, list := v.([]any); !list {
				ev = `{"event":"error","error":"bad input","field":"values","id":"q2","message":"\"x\" is not a list of option ids","reply":"` + line["id"].(string) + `"}`
			}
		}
		s.mu.Lock()
		feed(t, r, ev)
		r.version++
		s.mu.Unlock()
		return nil
	}}
	s.add(r)
	feed(t, r,
		`{"event":"question","id":"q1","step":"a","ask":"Ship?","choices":["yes","no"],"source":"agent","kind":"confirm","attachments":[{"path":"/w/plan.md","size":12,"type":"text/markdown"}],"proposal":{"value":true,"evidence":"tests pass"}}`,
		`{"event":"question","id":"q2","step":"a","ask":"Which?","source":"agent","kind":"multi_choice","options":[{"id":"x","label":"X"},{"id":"y"}]}`,
		`{"event":"question","id":"q3","step":"a","ask":"Fill","source":"agent","kind":"form","schema":{"type":"object","properties":{"n":{"type":"integer"}}},"default":{"n":1}}`,
		`{"event":"question","id":"q4","step":"b","ask":"Retry?","choices":["retry","stop"]}`,
	)
	q1, q2, q3 := r.pending[0], r.pending[1], r.pending[2]
	if !q1.Agent() || q1.KindName() != "confirm" || len(q1.Attachments) != 1 || q1.Attachments[0].Size != 12 || q1.Proposal == nil || q1.Proposal.Value != true {
		t.Errorf("confirm: %+v", q1)
	}
	if q2.KindName() != "multi_choice" || len(q2.Options) != 2 || q2.Options[0].Label != "X" {
		t.Errorf("multi_choice: %+v", q2)
	}
	if q3.KindName() != "form" || !strings.Contains(string(q3.Schema), `"integer"`) || q3.Default == nil {
		t.Errorf("form: %+v", q3)
	}
	ctx := context.Background()
	if _, err := s.Provide(ctx, r.id, "q4", Answer{Values: "retry"}); err == nil || !strings.Contains(err.Error(), "not an agent's question") {
		t.Errorf("values for a failover: %v", err)
	}
	if _, err := s.Provide(ctx, r.id, "q4", Answer{Action: ptr("decline")}); err == nil {
		t.Error("decline answered a failover")
	}
	if _, err := s.Provide(ctx, r.id, "q2", Answer{Values: "x"}); err == nil || !strings.Contains(err.Error(), "is not a list of option ids") {
		t.Errorf("a refused value: %v", err)
	}
	if i, err := r.request(KindQuestion, "q2"); err != nil || r.state != NeedsInput || r.pending[i].KindName() != "multi_choice" {
		t.Errorf("after the refusal q2 is not pending: %v %+v", err, r.pending)
	}
	if _, err := s.Provide(ctx, r.id, "q1", Answer{Action: ptr("decline")}); err != nil {
		t.Errorf("decline: %v", err)
	}
	file := filepath.Join(t.TempDir(), "notes.txt")
	os.WriteFile(file, []byte("hi"), 0o644)
	if _, err := s.Provide(ctx, r.id, "q2", Answer{Values: []any{"x", "y"}, Files: []string{file}}); err != nil {
		t.Fatalf("values: %v", err)
	}
	last := sent[len(sent)-1]
	files, _ := last["files"].([]any)
	if len(files) != 1 || !strings.HasPrefix(files[0].(string), filepath.Join(r.dir, "questions", "q2")) {
		t.Errorf("the sent files: %v", last)
	}
	if len(r.pending) != 2 || r.pending[0].ID != "q3" || r.pending[1].ID != "q4" {
		t.Errorf("pending after the answers: %+v", r.pending)
	}
}

// A human step's typed question is pending with its kind and its options'
// groups, takes values, and refuses files and decline, which only an
// agent's question takes.
func TestProvideAnswersAStepsTypedQuestion(t *testing.T) {
	s := New(Config{Scope: t.TempDir()})
	s.discover.Do(func() {})
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	var sent []map[string]any
	r.proc = &proc{pid: 1, exited: make(chan struct{}), reply: func(b []byte) error {
		var line map[string]any
		json.Unmarshal(b, &line)
		sent = append(sent, line)
		s.mu.Lock()
		feed(t, r, `{"event":"closed","id":"`+line["answer"].(string)+`","reply":"`+line["id"].(string)+`"}`)
		r.version++
		s.mu.Unlock()
		return nil
	}}
	s.add(r)
	feed(t, r, `{"event":"question","id":"q1","step":"pick","ask":"Which?","kind":"multi_choice","options":[{"id":"a","group":"Now"},{"id":"b","group":"Later","selected":true}],"default":["b"]}`)
	q := r.pending[0]
	if !q.Typed() || q.Agent() || q.KindName() != "multi_choice" || q.Options[1].Group != "Later" || !q.Options[1].Selected {
		t.Errorf("the question %+v", q)
	}
	ctx := context.Background()
	if _, err := s.Provide(ctx, r.id, "q1", Answer{Values: []any{"a"}, Files: []string{"/w/x"}}); err == nil || !strings.Contains(err.Error(), "takes no files") {
		t.Errorf("files: %v", err)
	}
	if _, err := s.Provide(ctx, r.id, "q1", Answer{Action: ptr("decline")}); err == nil {
		t.Error("decline answered a human step's question")
	}
	if _, err := s.Provide(ctx, r.id, "q1", Answer{Values: []any{"a", "b"}}); err != nil {
		t.Fatalf("values: %v", err)
	}
	if len(sent) != 1 || !reflect.DeepEqual(sent[0]["values"], []any{"a", "b"}) || len(r.pending) != 0 {
		t.Errorf("sent %v, pending %+v", sent, r.pending)
	}
}

func ptr[T any](v T) *T { return &v }

// The run event says the inputs are in once the run has its folder, and
// that the checkpoint question is answered once the run runs.
func TestTheRunEventEndsTheInputsAndTheCheckpointQuestion(t *testing.T) {
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.proc = &proc{pid: 1}
	feed(t, r, `{"event":"run","state":"starting"}`, `{"event":"inputs","fields":[]}`, `{"event":"run","state":"starting"}`)
	if r.state != AwaitingInputs {
		t.Fatalf("before the inputs are in: %s %+v", r.state, r.pending)
	}
	feed(t, r, `{"event":"run","state":"starting","dir":"/r"}`, `{"event":"checkpoint","dir":"/r","saved":"2026-11-09T10:00:00Z","finished":["a"]}`)
	if r.state != NeedsInput || len(r.pending) != 1 || r.pending[0].Kind != KindCheckpoint {
		t.Fatalf("at the checkpoint question: %s %+v", r.state, r.pending)
	}
	feed(t, r, `{"event":"run","state":"running","dir":"/r"}`)
	if r.state != Running || len(r.pending) != 0 {
		t.Errorf("once the run runs: %s %+v", r.state, r.pending)
	}
}

// A kill the run refuses, as it takes no control yet, interrupts it.
func TestARefusedKillInterrupts(t *testing.T) {
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.proc = &proc{pid: 1, kill: "r-kill", reaped: true}
	feed(t, r, `{"event":"error","error":"not waiting","message":"the run takes no control now","reply":"r-kill"}`)
	if len(r.errors) != 0 {
		t.Errorf("the refused kill shows as an error: %q", r.errors)
	}
	feed(t, r, `{"event":"error","error":"not waiting","id":"q7","reply":"r-other"}`)
	if len(r.errors) != 1 {
		t.Errorf("another refusal: %q", r.errors)
	}
}

func TestChangesLogEachStateOnce(t *testing.T) {
	s := New(Config{Scope: t.TempDir()})
	r := newRun("x-1", t.TempDir(), "/wf.toml")
	r.proc = &proc{pid: 1}
	r.state = Running
	s.mu.Lock()
	s.add(r)
	s.notify()
	s.notify()
	r.state = NeedsInput
	s.notify()
	s.mu.Unlock()
	all, seq, _ := s.Changes(0)
	if seq != 2 || len(all) != 2 || all[0].State != Running || all[1].State != NeedsInput || all[1].Run != "x-1" {
		t.Fatalf("changes %+v, seq %d", all, seq)
	}
	if later, _, _ := s.Changes(1); len(later) != 1 || later[0].Seq != 2 {
		t.Errorf("after 1: %+v", later)
	}
	if none, _, _ := s.Changes(2); len(none) != 0 {
		t.Errorf("after 2: %+v", none)
	}
}

func TestDiscoverResumesSharedRunsInTheirOwnProject(t *testing.T) {
	shared, a, b, home := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, shared)
	for id, project := range map[string]string{"x-a": a, "x-b": b} {
		dir := filepath.Join(shared, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		st, _ := json.Marshal(rundir.State{Looprail: "x", File: "looprails/x.toml", Project: project})
		if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), st, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rundir.CheckpointFile), []byte(`{}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	own := New(Config{Scope: b, Cwd: b})
	own.Discover()
	if len(own.runs) != 1 || own.runs["x-b"] == nil {
		t.Fatalf("a project's server adopted %v, want only x-b", own.order)
	}
	if r := own.runs["x-b"]; r.file != filepath.Join(b, "looprails/x.toml") || r.project != b {
		t.Errorf("x-b: file %s in %s", r.file, r.project)
	}

	global := New(Config{Scope: home, Cwd: b})
	global.Discover()
	r := global.runs["x-a"]
	if len(global.runs) != 2 || r == nil {
		t.Fatalf("the global server adopted %v, want both", global.order)
	}
	if r.file != filepath.Join(a, "looprails/x.toml") || r.project != a {
		t.Errorf("x-a: file %s in %s, want it in %s", r.file, r.project, a)
	}
}

// A project reached through a symlink is the same project as its real path,
// whichever spelling the run recorded and the server runs in.
func TestDiscoverAdoptsAProjectThroughASymlink(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ recorded, cwd string }{{link, real}, {real, link}} {
		shared := t.TempDir()
		t.Setenv(rundir.RunDirEnv, shared)
		dir := filepath.Join(shared, "x-1")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		st, _ := json.Marshal(rundir.State{Looprail: "x", File: "looprails/x.toml", Project: c.recorded})
		if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), st, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rundir.CheckpointFile), []byte(`{}`), 0o644); err != nil {
			t.Fatal(err)
		}
		s := New(Config{Scope: c.cwd, Cwd: c.cwd})
		s.Discover()
		if r := s.runs["x-1"]; r == nil || r.project != c.recorded {
			t.Errorf("a server in %s did not adopt the run recorded in %s as its own: %v", c.cwd, c.recorded, s.order)
		}
	}
}

func TestSpawnTellsTheRunnerItRunsForMCP(t *testing.T) {
	project := t.TempDir()
	t.Setenv(rundir.RunDirEnv, t.TempDir())
	t.Setenv(telemetry.EnvVia, "")
	env := filepath.Join(project, "runner.env")
	wf := filepath.Join(project, "wf.toml")
	if err := os.WriteFile(wf, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The runner is a shell that writes its env and its options and exits,
	// whatever arguments follow it.
	s := New(Config{Scope: project, Cwd: project, Command: []string{"sh", "-c", `env > "$0"; head -n 1 > "$0.opts"`, env}, KindLimits: map[string]int{"agent": 2}})
	st, err := s.Start(context.Background(), wf, nil, Fresh, true)
	if err != nil {
		t.Fatal(err)
	}
	s.wg.Wait()
	got, err := os.ReadFile(env)
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(string(got), "\n"); !slices.Contains(lines, telemetry.EnvVia+"=mcp") || !slices.Contains(lines, EnvKillAfter+"="+killAfter.String()) {
		t.Errorf("the runner's env holds no %s=mcp beside %s:\n%s", telemetry.EnvVia, EnvKillAfter, got)
	}
	var opts runner.Options
	if b, err := os.ReadFile(env + ".opts"); err != nil || json.Unmarshal(b, &opts) != nil {
		t.Fatalf("the runner's options: %v\n%s", err, b)
	}
	if opts.Via != telemetry.ViaMCP || opts.Path != wf || opts.Dir != st.Dir || opts.Mode != flow.Fresh || opts.Kinds["agent"] != 2 || opts.Parent != os.Getpid() || !opts.Unattended {
		t.Errorf("the runner's options %+v", opts)
	}
}

func TestDiscoverKeepsHowTheRunEnded(t *testing.T) {
	scope, runs := t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, runs)
	one, cancelled := 1, 130
	finished := time.Now().UTC()
	for id, st := range map[string]rundir.State{
		"failed":    {Looprail: "x", File: "x.toml", Finished: &finished, Exit: &one},
		"cancelled": {Looprail: "x", File: "x.toml", Finished: &finished, Exit: &cancelled, End: rundir.EndCancelled},
		"died":      {Looprail: "x", File: "x.toml"},
	} {
		dir := filepath.Join(runs, id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(st)
		if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), b, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, rundir.CheckpointFile), []byte(`{}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := New(Config{Scope: scope, Cwd: scope})
	all, err := s.Status(context.Background(), "", 0)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Status{}
	for _, st := range all {
		got[st.ID] = st
		if !strings.Contains(st.Note, "found in "+runs+" when the server started") || !st.Resumable {
			t.Errorf("%s: note %q, resumable %v", st.ID, st.Note, st.Resumable)
		}
	}
	if st := got["failed"]; st.State != Failed || st.Exit == nil || *st.Exit != 1 || len(st.Errors) != 1 || !strings.Contains(st.Errors[0], "exited 1") {
		t.Errorf("failed: %s exit %v errors %q", st.State, st.Exit, st.Errors)
	}
	if st := got["cancelled"]; st.State != Cancelled || st.Exit == nil || *st.Exit != 130 || len(st.Errors) != 0 {
		t.Errorf("cancelled: %s exit %v errors %q", st.State, st.Exit, st.Errors)
	}
	if st := got["died"]; st.State != Interrupted || st.Exit != nil {
		t.Errorf("died: %s exit %v", st.State, st.Exit)
	}
}

func TestARunStoppedFromOutsideEndsCancelled(t *testing.T) {
	for _, tc := range []struct {
		end  string
		want State
	}{{rundir.EndCancelled, Cancelled}, {rundir.EndInterrupted, Interrupted}, {rundir.EndFailed, Failed}, {"", Failed}} {
		s := New(Config{Scope: t.TempDir()})
		s.discover.Do(func() {})
		lock, err := os.Create(filepath.Join(t.TempDir(), "lock"))
		if err != nil {
			t.Fatal(err)
		}
		r := newRun("x-1", t.TempDir(), "/wf.toml")
		p := &proc{pid: 1, lock: lock, exited: make(chan struct{})}
		r.proc = p
		s.add(r)
		feed(t, r, `{"event":"done","exit":1,"end":"`+tc.end+`"}`)
		s.exited(r, p, nil)
		if r.state != tc.want {
			t.Errorf("end %q: %s, want %s", tc.end, r.state, tc.want)
		}
	}
}

func TestChangedClosesOnTheNextChange(t *testing.T) {
	s := New(Config{Scope: t.TempDir()})
	ch := s.Changed()
	select {
	case <-ch:
		t.Fatal("closed before any change")
	default:
	}
	s.mu.Lock()
	s.add(newRun("x-1", t.TempDir(), "/wf.toml"))
	s.runs["x-1"].state = Running
	s.notify()
	s.mu.Unlock()
	select {
	case <-ch:
	default:
		t.Fatal("still open after a change")
	}
	if next := s.Changed(); next == ch {
		t.Error("Changed returned the closed channel")
	}
}
