package rundir

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
)

func TestDefaultDir(t *testing.T) {
	t.Setenv(RunDirEnv, "")
	a := DefaultDir("looprails/demo-change.toml", "demo-change", map[string]any{"issue": int64(1)})
	if a != DefaultDir("looprails/demo-change.toml", "x", map[string]any{"issue": int64(1)}) {
		t.Error("the same invocation found another folder")
	}
	if a == DefaultDir("looprails/demo-change.toml", "x", map[string]any{"issue": int64(2)}) {
		t.Error("other inputs found the same folder")
	}
	runs, err := filepath.Abs(DefaultRunDir)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(a) != runs || !strings.HasPrefix(filepath.Base(a), "demo-change-") {
		t.Errorf("dir %s, want under %s", a, runs)
	}
	if b := DefaultDir("", "piped", nil); filepath.Dir(b) != runs || !strings.HasPrefix(filepath.Base(b), "piped-") {
		t.Errorf("stdin dir %s", b)
	}
}

func TestRunsDirEnv(t *testing.T) {
	project := t.TempDir()
	t.Setenv(RunDirEnv, "")
	want, err := filepath.Abs(DefaultRunDir)
	if err != nil {
		t.Fatal(err)
	}
	if got := RunsDir(project); got != want {
		t.Errorf("unset: %s, want %s", got, want)
	}
	if got := SharedRunsDir(); got != want {
		t.Errorf("unset: shared %q, want %q", got, want)
	}

	shared := filepath.Join(t.TempDir(), "all-runs")
	t.Setenv(RunDirEnv, shared)
	if got := RunsDir(project); got != shared {
		t.Errorf("set: %s, want %s", got, shared)
	}
	if d := DefaultDir("looprails/x.toml", "x", nil); filepath.Dir(d) != shared || !strings.HasPrefix(filepath.Base(d), "x-") {
		t.Errorf("default dir %s is not directly under %s", d, shared)
	}
	t.Chdir(project)
	inA := DefaultDir("looprails/x.toml", "x", map[string]any{"issue": int64(12)})
	t.Chdir(t.TempDir())
	if inB := DefaultDir("looprails/x.toml", "x", map[string]any{"issue": int64(12)}); inA == inB {
		t.Errorf("two projects running the same relative looprail with the same inputs share %s", inA)
	}
	run := filepath.Join(shared, "x-abc")
	if err := os.MkdirAll(run, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run, StateFile), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, err := Find(project, "x-abc"); err != nil || got != run {
		t.Errorf("Find: %s, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(project, ".looprail")); err == nil {
		t.Error("the project got a .looprail folder")
	}

	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if got, want := sharedRunsDir("rel/runs"), filepath.Join(wd, "rel", "runs"); got != want {
		t.Errorf("relative: %s, want %s", got, want)
	}
}

func TestOpenKeepsThePreviousRecord(t *testing.T) {
	dir := t.TempDir()
	first := time.Date(2026, 11, 7, 10, 0, 0, 0, time.UTC)
	rec, err := Open(dir, State{Looprail: "w", Started: first, Steps: []engine.StepState{{Name: "a", Kind: "shell", Status: engine.Pending}}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "steps", "a", "1"), 0o755); err != nil {
		t.Fatal(err)
	}
	rec.Changed(engine.Event{Step: "a", Kind: "shell", Status: engine.Failed, Loops: 1, Error: "boom"}, []engine.StepState{{Name: "a", Kind: "shell", Status: engine.Failed, Loops: 1, Error: "boom"}})
	if err := rec.Finish(1); err != nil {
		t.Fatal(err)
	}

	rec, err = Open(dir, State{Looprail: "w", Started: first.Add(time.Hour)}, false)
	if err != nil {
		t.Fatal(err)
	}
	rec.Finish(0)
	old, err := Read(filepath.Join(dir, "previous", "20261107T100000Z"))
	if err != nil || *old.Exit != 1 || old.Steps[0].Error != "boom" {
		t.Fatalf("previous record %+v %v", old, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "previous", "20261107T100000Z", "steps", "a", "1")); err != nil {
		t.Error("the previous logs were not kept")
	}
	if _, err := os.Stat(filepath.Join(dir, "steps")); err == nil {
		t.Error("the new run sees the old logs")
	}
	events, _ := os.ReadFile(filepath.Join(dir, "previous", "20261107T100000Z", EventsFile))
	if !strings.HasPrefix(string(events), `{"time":"`) || !strings.Contains(string(events), `"event":"step","step":"a","status":"failed","loops":1,"error":"boom"}`) {
		t.Errorf("events %s", events)
	}
}

func TestFormatUnfinished(t *testing.T) {
	var b bytes.Buffer
	Format(&b, State{Looprail: "w", Steps: []engine.StepState{
		{Name: "a", Kind: "shell", Status: engine.Running, Loops: 2},
		{Name: "g", Kind: "agent-gate", Status: engine.Failed, Loops: 1, Error: "verdict blockers\nmore", Failover: "x"},
	}})
	for _, want := range []string{"w: not finished", "a     shell       running  2      -", "g     agent-gate  FAILED   1      no", "    error: verdict blockers\n", "    failover: x", "1 failed (g), 1 running (a)"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("no %q in:\n%s", want, b.String())
		}
	}
}
