package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
	"math"
)

const checkpointLooprail = `
[metadata]
spec_version = "1.0.0"
name = "ck"

[inputs.static]
work = { description = "The work.", schema = { type = "string" } }

[[step.a]]
kind = "shell"
description = "Runs a."
cwd = "{{ inputs.work }}"
run = ["echo a >> log", "echo first=1 >> $LOOPRAIL_OUTPUTS"]

[step.a.outputs]
first = { description = "The first.", schema = { type = "integer" } }

[[step.b]]
kind = "shell"
description = "Runs b."
needs = ["a"]
cwd = "{{ inputs.work }}"
run = [
  "echo b0 >> log; echo x=kept >> $LOOPRAIL_OUTPUTS",
  "echo b1 >> log; if [ ! -f flag ]; then touch flag waiting; sleep 60; fi",
  "echo b2-{{ steps.a.outputs.first }} >> log",
]

[step.b.outputs]
x = { description = "The x.", schema = { type = "string" } }
`

type stopped struct {
	wf, work, dir, inputs string
}

// stopMidway runs a looprail until its work folder has a file named
// waiting, then stops the run the way an interrupt does.
func stopMidway(t *testing.T, text string) stopped {
	t.Helper()
	return stopFileMidway(t, writeLooprail(t, text))
}

func stopFileMidway(t *testing.T, wf string) stopped {
	t.Helper()
	sp := stopped{wf: wf, work: t.TempDir(), dir: filepath.Join(t.TempDir(), "run")}
	b, _ := json.Marshal(map[string]any{"work": sp.work})
	sp.inputs = string(b)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := startCtx(t, ctx, nil, "run", "--std", "--dir", sp.dir, sp.wf, sp.inputs)
	waitFile(t, filepath.Join(sp.work, "waiting"))
	cancel()
	if code := s.exit(); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if !rundir.HasCheckpoint(sp.dir) {
		t.Fatal("the stopped run left no checkpoint")
	}
	return sp
}

func TestRunRecordsHowItEnded(t *testing.T) {
	wf := writeLooprail(t, checkpointLooprail)
	work, dir := t.TempDir(), filepath.Join(t.TempDir(), "run")
	b, _ := json.Marshal(map[string]any{"work": work})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := startCtx(t, ctx, nil, "run", "--std", "--dir", dir, wf, string(b))
	waitFile(t, filepath.Join(work, "waiting"))
	cancel()
	if code := s.exit(); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if done := s.seen[len(s.seen)-1]; done["end"] != rundir.EndCancelled {
		t.Errorf("done %v", done)
	}
	if st, err := rundir.Read(dir); err != nil || st.End != rundir.EndCancelled {
		t.Errorf("record end %q, %v", st.End, err)
	}

	s = start(t, nil, "run", "--std", "--continue", "--dir", dir, wf, string(b))
	if code := s.exit(); code != 0 {
		t.Fatalf("continued exit %d", code)
	}
	if done := s.seen[len(s.seen)-1]; done["end"] != rundir.EndPassed {
		t.Errorf("continued done %v", done)
	}
	if st, err := rundir.Read(dir); err != nil || st.End != rundir.EndPassed {
		t.Errorf("continued record end %q, %v", st.End, err)
	}
}

func readLog(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// runRecords are the records of the run folder dir's own log, every
// session's, oldest first.
func runRecords(t *testing.T, dir string) []logs.Record {
	t.Helper()
	recs, err := logs.Tail(dir, math.MaxInt, logs.NoNested(), logs.OnlyProducer(logs.RunProducer))
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

// countRecords counts recs of kind at step whose item is item, -1 for
// none, and whose text is text, any for "".
func countRecords(recs []logs.Record, kind, step string, item int, text string) int {
	n := 0
	for _, r := range recs {
		got := -1
		if r.Item != nil {
			got = *r.Item
		}
		if r.Kind == kind && r.Step == step && got == item && (text == "" || r.Text == text) {
			n++
		}
	}
	return n
}

func TestContinueSkipsFinishedCommands(t *testing.T) {
	sp := stopMidway(t, checkpointLooprail)
	cp, err := rundir.ReadCheckpoint(sp.dir)
	if err != nil {
		t.Fatal(err)
	}
	if !cp.Steps["a"].Finished() || cp.Steps["b"].Finished() || !reflect.DeepEqual(cp.Steps["b"].Units["step"].Commands, []int{0}) {
		t.Fatalf("checkpoint %+v %+v", cp.Steps["a"], cp.Steps["b"])
	}

	s := start(t, nil, "run", "--std", "--continue", "--dir", sp.dir, sp.wf, sp.inputs)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if got := readLog(t, filepath.Join(sp.work, "log")); got != "a\nb0\nb1\nb1\nb2-1\n" {
		t.Errorf("log %q", got)
	}
	if rundir.HasCheckpoint(sp.dir) {
		t.Error("a run that passed kept its checkpoint")
	}
	st, err := rundir.Read(sp.dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Steps[1].Outputs["x"] != "kept" || st.Steps[1].Loops != 1 {
		t.Errorf("b %+v", st.Steps[1])
	}
	recs := runRecords(t, sp.dir)
	if n := countRecords(recs, logs.KindStep, "a", -1, engine.Passed); n != 2 {
		t.Errorf("the continued record has %d records of a passing, want 2:\n%+v", n, recs)
	}
	if _, err := os.Stat(filepath.Join(sp.dir, "logs", "0002", logs.RunProducer)); err != nil {
		t.Errorf("the continue wrote no session 0002: %v", err)
	}
}

func TestContinueForEachAtFirstUnfinishedItem(t *testing.T) {
	sp := stopMidway(t, `
[metadata]
spec_version = "1.0.0"
name = "each"

[inputs.static]
work = { description = "The work.", schema = { type = "string" } }

[limits.shell]
max_parallel = 1

[[step.list]]
kind = "shell"
description = "Runs list."
run = ["""echo '{"items":[1,2,3]}' > $LOOPRAIL_OUTPUTS"""]

[step.list.outputs]
items = { description = "The items.", schema = { type = "array" } }

[[step.each]]
kind = "shell"
description = "Runs each."
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
cwd = "{{ inputs.work }}"
run = ["echo {{ each }} >> items; if [ {{ each }} = 2 ] && [ ! -f flag ]; then touch flag waiting; sleep 60; fi"]
`)
	s := start(t, nil, "run", "--std", "--continue", "--dir", sp.dir, sp.wf, sp.inputs)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if got := readLog(t, filepath.Join(sp.work, "items")); got != "1\n2\n2\n3\n" {
		t.Errorf("items %q", got)
	}
}

func TestFreshKeepsTheOldCheckpoint(t *testing.T) {
	sp := stopMidway(t, checkpointLooprail)
	s := start(t, nil, "run", "--std", "--fresh", "--dir", sp.dir, sp.wf, sp.inputs)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if got := readLog(t, filepath.Join(sp.work, "log")); got != "a\nb0\nb1\na\nb0\nb1\nb2-1\n" {
		t.Errorf("log %q", got)
	}
	old, _ := filepath.Glob(filepath.Join(sp.dir, "previous", "*", rundir.CheckpointFile))
	if len(old) != 1 {
		t.Errorf("old checkpoints %v", old)
	}
}

func TestContinueRefusedWhenTheRunDiffers(t *testing.T) {
	sp := stopMidway(t, checkpointLooprail)
	refused := func(inputs, why string) {
		t.Helper()
		wantRefused(t, start(t, nil, "run", "--std", "--continue", "--dir", sp.dir, sp.wf, inputs), why)
	}

	other, _ := json.Marshal(map[string]any{"work": t.TempDir()})
	refused(string(other), "the inputs differ from the checkpoint's")

	f, err := os.OpenFile(sp.wf, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("# changed\n")
	f.Close()
	refused(sp.inputs, "the looprail file changed since the checkpoint")

	path := filepath.Join(sp.dir, rundir.CheckpointFile)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var ck map[string]any
	if err := json.Unmarshal(b, &ck); err != nil {
		t.Fatal(err)
	}
	ck["spec_version"] = "0.0.1"
	if b, err = json.Marshal(ck); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	refused(sp.inputs, "the looprail changed from spec 0.0.1 to 1.0.0 since the checkpoint")

	if got := readLog(t, filepath.Join(sp.work, "log")); got != "a\nb0\nb1\n" {
		t.Errorf("log %q", got)
	}
}

// TestDetachAtACheckpoint runs run --detach on a run folder with a
// checkpoint: with neither --continue nor --fresh, or a --continue the
// checkpoint no longer matches, it exits 2 at once, says why and leaves the
// folder free, and --continue with no checkpoint exits 2 too.
func TestDetachAtACheckpoint(t *testing.T) {
	sp := stopMidway(t, checkpointLooprail)
	t.Cleanup(func() {
		waitfor.WaitFor(t, "the detached run to end", func() bool { return !rundir.Running(sp.dir) })
	})
	saved, err := os.ReadFile(filepath.Join(sp.dir, rundir.CheckpointFile))
	if err != nil {
		t.Fatal(err)
	}
	detach := func(inputs string, flags ...string) (int, string, string) {
		t.Helper()
		args := slices.Concat([]string{"run", "--detach", "--no-notify", "--dir", sp.dir}, flags, []string{sp.wf, inputs})
		return runCLI(t, args...)
	}
	refused := func(code int, stderr string, want ...string) {
		t.Helper()
		if code != 2 || strings.Count(stderr, "looprail: ") != 1 {
			t.Errorf("exit %d, want 2 with one message\nstderr: %s", code, stderr)
		}
		for _, w := range want {
			if !strings.Contains(stderr, w) {
				t.Errorf("stderr %q, want %q", stderr, w)
			}
		}
		if rundir.Running(sp.dir) {
			t.Error("a refused run left the run folder locked")
		}
	}
	passed := func(code int, stdout, stderr string) {
		t.Helper()
		if code != 0 || strings.TrimSpace(stdout) != runRef(sp.dir) {
			t.Fatalf("exit %d, stdout %q\nstderr: %s", code, stdout, stderr)
		}
		waitfor.WaitFor(t, "the detached run to pass", func() bool {
			st, err := rundir.Read(sp.dir)
			return !rundir.Running(sp.dir) && err == nil && st.Exit != nil && *st.Exit == 0
		})
	}

	code, _, stderr := detach(sp.inputs)
	refused(code, stderr, sp.dir+" has a checkpoint from an earlier run, and --detach can't ask whether to continue from it: add --fresh to start over, or --continue to pick up from the checkpoint")

	other, _ := json.Marshal(map[string]any{"work": t.TempDir()})
	code, _, stderr = detach(string(other), "--continue")
	refused(code, stderr, "no longer matches: the inputs differ from the checkpoint's", "add --fresh to start over, or --force to continue anyway")

	if got := readLog(t, filepath.Join(sp.work, "log")); got != "a\nb0\nb1\n" {
		t.Fatalf("a refused run ran a step: log %q", got)
	}

	passed(detach(sp.inputs, "--continue"))
	if got := readLog(t, filepath.Join(sp.work, "log")); got != "a\nb0\nb1\nb1\nb2-1\n" {
		t.Errorf("continued: log %q", got)
	}

	code, _, stderr = detach(sp.inputs, "--continue")
	refused(code, stderr, sp.dir+" has no checkpoint to continue from: drop --continue, or use --fresh to start over")

	writeFile(t, filepath.Join(sp.dir, rundir.CheckpointFile), string(saved))
	passed(detach(sp.inputs, "--fresh"))
	if got := readLog(t, filepath.Join(sp.work, "log")); got != "a\nb0\nb1\nb1\nb2-1\na\nb0\nb1\nb2-1\n" {
		t.Errorf("fresh: log %q", got)
	}
}

func TestStdContinueWithNoCheckpoint(t *testing.T) {
	wf := writeLooprail(t, checkpointLooprail)
	work, dir := t.TempDir(), filepath.Join(t.TempDir(), "run")
	b, _ := json.Marshal(map[string]any{"work": work})
	s := start(t, nil, "run", "--std", "--continue", "--dir", dir, wf, string(b))
	if code := s.exit(); code != 2 || !strings.Contains(s.stderr.String(), dir+" has no checkpoint to continue from") {
		t.Fatalf("exit %d, want 2\nstderr: %s", code, s.stderr)
	}
	for _, ev := range s.seen {
		if ev["event"] == "step" {
			t.Errorf("a continue with no checkpoint ran a step: %v", ev)
		}
	}
	if rundir.Running(dir) {
		t.Error("the refused run left the run folder locked")
	}
}

func TestStdAsksWhetherToContinue(t *testing.T) {
	for _, cont := range []bool{true, false} {
		sp := stopMidway(t, checkpointLooprail)
		s := start(t, nil, "run", "--std", "--dir", sp.dir, sp.wf, sp.inputs)
		ev := s.next()
		s.want(ev, map[string]any{"event": "checkpoint", "dir": sp.dir, "finished": []any{"a"}})
		s.send(`{"continue":"yes"}`)
		s.want(s.next(), map[string]any{"event": "error", "error": "bad input", "field": "continue"})
		if cont {
			s.send(`{"continue":true}`)
		} else {
			s.send(`{"continue":false}`)
		}
		if code := s.exit(); code != 0 {
			t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
		}
		want := "a\nb0\nb1\nb1\nb2-1\n"
		if !cont {
			want = "a\nb0\nb1\na\nb0\nb1\nb2-1\n"
		}
		if got := readLog(t, filepath.Join(sp.work, "log")); got != want {
			t.Errorf("continue %v: log %q", cont, got)
		}
	}
}

func TestStatusJSONHasTheRecordAndTheCheckpoint(t *testing.T) {
	sp := stopMidway(t, checkpointLooprail)
	var out, errOut strings.Builder
	if code := Run(context.Background(), []string{"status", "--json", "--dir", sp.dir}, nil, &out, &errOut); code != 0 {
		t.Fatalf("status --json exit %d: %s", code, errOut.String())
	}
	var got struct {
		Version string       `json:"version"`
		State   rundir.State `json:"state"`
		// A pointer, so a missing checkpoint shows as nil.
		Checkpoint *struct {
			Saved    string   `json:"saved"`
			Finished []string `json:"finished"`
		} `json:"checkpoint"`
	}
	if err := json.Unmarshal([]byte(out.String()), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out.String())
	}
	if got.Version != version || got.State.Looprail != "ck" || got.State.Exit == nil || *got.State.Exit != 1 || len(got.State.Steps) != 2 {
		t.Fatalf("record %+v", got)
	}
	if got.Checkpoint == nil || got.Checkpoint.Saved == "" || !reflect.DeepEqual(got.Checkpoint.Finished, []string{"a"}) {
		t.Fatalf("checkpoint %+v", got.Checkpoint)
	}

	os.Remove(filepath.Join(sp.dir, rundir.CheckpointFile))
	out.Reset()
	Run(context.Background(), []string{"status", "--json", sp.dir}, nil, &out, &errOut)
	if !strings.Contains(out.String(), `"checkpoint":null`) {
		t.Fatalf("no checkpoint should be null:\n%s", out.String())
	}
	if code := Run(context.Background(), []string{"status", "--json", "--dir", t.TempDir()}, nil, &out, &errOut); code != 2 {
		t.Fatalf("a folder with no record: exit %d", code)
	}
}
