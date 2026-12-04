package flow

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

const head = "[metadata]\nspec_version = \"1.0.0\"\nname = \"%s\"\n"

// listStep is a parent step listing items, and eachTicket the parent's
// looprail step w running child.toml on each.
const listStep = `
[[step.list]]
kind = "shell"
description = "Lists the tickets."
run = ["printf '{\"items\":%s}' > \"$LOOPRAIL_OUTPUTS\""]
[step.list.outputs]
items = { description = "The tickets.", schema = { type = "array" } }
`

const eachTicket = `
[[step.w]]
kind = "looprail"
description = "Runs the child on each ticket."
looprail = "child.toml"
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
`

// parentRun is a parent looprail and its child.toml, in a folder of their
// own, with the front that hears both.
type parentRun struct {
	t      *testing.T
	dir    string
	file   *spec.File
	front  *childFront
	report Report
}

func newParent(t *testing.T, parent, child string, load bool) *parentRun {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"parent.toml": fmt.Sprintf(head, "parent") + parent, "child.toml": fmt.Sprintf(head, "child") + child} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := spec.Load(filepath.Join(dir, "parent.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if load {
		if err := f.LoadRuns(dir); err != nil {
			t.Fatal(err)
		}
	}
	return &parentRun{t: t, dir: dir, file: f, front: &childFront{outputs: map[string]map[string]any{}, inputs: map[string]map[string]any{}}}
}

func (p *parentRun) runDir() string { return filepath.Join(p.dir, "run") }

func (p *parentRun) run(ctx context.Context, mode Mode) (int, error) {
	return Run(ctx, Config{File: p.file, Static: map[string]any{}, Dir: p.runDir(), Mode: mode, Front: p.front, Output: io.Discard, Report: &p.report})
}

// status is the last status the front heard of step, of its item when item
// is not nil, and the error it carried.
func (p *parentRun) status(step string, item *int) (string, string) {
	p.front.mu.Lock()
	defer p.front.mu.Unlock()
	var status, msg string
	for _, ev := range p.front.events {
		if ev.Step == step && (ev.Item == nil) == (item == nil) && (item == nil || *ev.Item == *item) && ev.Status != "" {
			status, msg = ev.Status, ev.Error
		}
	}
	return status, msg
}

func (p *parentRun) want(step string, item *int, status, msg string) {
	p.t.Helper()
	got, err := p.status(step, item)
	if got != status || !strings.Contains(err, msg) {
		p.t.Errorf("%s item %v is %s with %q, want %s with %q", step, item, got, err, status, msg)
	}
}

func one(i int) *int { return &i }

func TestAFailedChildFailsItsStepWithTheChildsRecord(t *testing.T) {
	p := newParent(t, fmt.Sprintf(listStep, "[1,2]")+eachTicket, `
[[step.probe]]
kind = "shell"
description = "Probes."
run = ["exit 3"]
`, true)
	if code, err := p.run(context.Background(), Fresh); code != 1 || err != nil {
		t.Fatalf("exit %d, %v", code, err)
	}
	for i := range 2 {
		p.want(fmt.Sprintf("w[%d]/probe", i), nil, engine.Failed, "")
		record := filepath.Join(p.runDir(), "steps", "w", "1", "items", fmt.Sprint(i), "run")
		p.want("w", one(i), engine.Failed, "child.toml exited 1; its record is in "+record)
		if _, err := os.Stat(filepath.Join(record, rundir.StateFile)); err != nil {
			t.Errorf("item %d's child left no record: %v", i, err)
		}
	}
	p.want("w", nil, engine.Failed, "")
}

// A failed item cancels its siblings, so which of them passed first is a
// race; the item that failed is the one its step names.
func TestAFailedItemIsTheOneItsStepNames(t *testing.T) {
	p := newParent(t, fmt.Sprintf(listStep, `[{\"ticket\":7},{\"ticket\":8}]`)+eachTicket, `
[inputs.static]
ticket = { description = "The ticket.", schema = { type = "integer" } }
[[step.probe]]
kind = "shell"
description = "Probes."
run = ["test {{ inputs.ticket }} != 8"]
`, true)
	if code, _ := p.run(context.Background(), Fresh); code != 1 {
		t.Fatalf("exit %d", code)
	}
	p.want("w[1]/probe", nil, engine.Failed, "")
	p.want("w", one(1), engine.Failed, "child.toml exited 1")
	p.want("w", nil, engine.Failed, "item 1: child.toml exited 1")
}

func TestAChildWithoutItsInputsDoesNotStart(t *testing.T) {
	child := `
[inputs.static]
ticket = { description = "The ticket.", schema = { type = "integer" } }
[[step.probe]]
kind = "shell"
description = "Probes."
run = ["true"]
`
	t.Run("missing", func(t *testing.T) {
		p := newParent(t, "\n[[step.w]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nlooprail = \"child.toml\"\n", child, true)
		if code, _ := p.run(context.Background(), Fresh); code != 1 {
			t.Fatalf("exit %d", code)
		}
		p.want("w", nil, engine.Failed, "child.toml: ")
		p.want("w", nil, engine.Failed, "ticket")
		if _, err := os.Stat(filepath.Join(p.runDir(), "steps", "w", "1", "run")); err == nil {
			t.Error("the child made a run folder")
		}
	})
	t.Run("mistyped", func(t *testing.T) {
		p := newParent(t, fmt.Sprintf(listStep, `[{\"ticket\":\"seven\"},{\"ticket\":8}]`)+eachTicket, child, true)
		if code, _ := p.run(context.Background(), Fresh); code != 1 {
			t.Fatalf("exit %d", code)
		}
		p.want("w", one(0), engine.Failed, "ticket")
		p.want("w", nil, engine.Failed, "item 0: child.toml: ")
		if _, err := os.Stat(filepath.Join(p.runDir(), "steps", "w", "1", "items", "0", "run")); err == nil {
			t.Error("the mistyped item's child made a run folder")
		}
	})
}

func TestAChildThatWasNotLoadedFailsItsStep(t *testing.T) {
	p := newParent(t, "\n[[step.w]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nlooprail = \"child.toml\"\n", "\n[[step.probe]]\nkind = \"shell\"\ndescription = \"Probes.\"\nrun = [\"true\"]\n", false)
	if code, _ := p.run(context.Background(), Fresh); code != 1 {
		t.Fatalf("exit %d", code)
	}
	p.want("w", nil, engine.Failed, "child.toml was not loaded")
}

func TestAChildWhoseRunFolderCannotBeMadeFailsItsStep(t *testing.T) {
	// A file takes the child's run folder, which no permission bits let a
	// test that runs as root write through.
	p := newParent(t, `
[[step.block]]
kind = "shell"
description = "Blocks the child's folder."
run = ["mkdir -p \"$LOOPRAIL_CURRENT_RUN_DIR/steps/w/1\" && touch \"$LOOPRAIL_CURRENT_RUN_DIR/steps/w/1/run\""]
[[step.w]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"
needs = ["block"]
`, "\n[[step.probe]]\nkind = \"shell\"\ndescription = \"Probes.\"\nrun = [\"true\"]\n", true)
	blocked := filepath.Join(p.runDir(), "steps", "w", "1", "run")
	if code, _ := p.run(context.Background(), Fresh); code != 1 {
		t.Fatalf("exit %d", code)
	}
	p.want("w", nil, engine.Failed, "child.toml: ")
	p.want("w", nil, engine.Failed, blocked)
	p.want("w", nil, engine.Failed, "not a directory")
}

func TestAStopInsideAChildStopsTheParent(t *testing.T) {
	p := newParent(t, fmt.Sprintf(listStep, "[1]")+eachTicket, `
[[step.decide]]
kind = "human"
description = "Decides."
ask = "Go on?"
`, true)
	p.front.answer = func(engine.Question) engine.Answer { return engine.Answer{Text: "stop"} }
	if code, _ := p.run(context.Background(), Fresh); code != 1 {
		t.Fatalf("exit %d", code)
	}
	p.want("w", one(0), engine.Failed, "child.toml exited 1")
	if !p.report.Stopped {
		t.Error("the parent's report does not say a person stopped the run")
	}
	if len(p.front.asked) == 0 || p.front.asked[0].Step != "w[0]/decide" {
		t.Errorf("asked %+v, want first the child's question as w[0]/decide", p.front.asked)
	}
}

func TestACancelledChildContinuesFromItsCheckpoint(t *testing.T) {
	work := t.TempDir()
	child := fmt.Sprintf(`
[[step.first]]
kind = "shell"
description = "Runs first."
run = ["echo first >> %[1]s/log"]
[[step.slow]]
kind = "shell"
description = "Waits the first time."
needs = ["first"]
run = ["echo slow >> %[1]s/log; if [ ! -f %[1]s/flag ]; then touch %[1]s/flag %[1]s/waiting; sleep 60; fi"]
`, work)
	// A step passed before w, so the parent has a checkpoint to continue
	// from at all.
	p := newParent(t, "\n[[step.ready]]\nkind = \"shell\"\ndescription = \"Passes.\"\nrun = [\"true\"]\n"+
		"\n[[step.w]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nlooprail = \"child.toml\"\nneeds = [\"ready\"]\n", child, true)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan int, 1)
	go func() {
		code, _ := p.run(ctx, Fresh)
		done <- code
	}()
	waitfor.WaitFor(t, "the child's slow step to start", func() bool {
		_, err := os.Stat(filepath.Join(work, "waiting"))
		return err == nil
	})
	cancel()
	if code := <-done; code != 1 {
		t.Fatalf("cancelled: exit %d", code)
	}
	childDir := filepath.Join(p.runDir(), "steps", "w", "1", "run")
	if _, err := rundir.ReadCheckpoint(childDir); err != nil {
		t.Fatalf("the cancelled child left no checkpoint: %v", err)
	}
	if code, err := p.run(context.Background(), Continue); code != 0 || err != nil {
		t.Fatalf("continued: exit %d, %v", code, err)
	}
	log, err := os.ReadFile(filepath.Join(work, "log"))
	if err != nil {
		t.Fatal(err)
	}
	if string(log) != "first\nslow\nslow\n" {
		t.Errorf("log %q, want first once and slow again", log)
	}
}

func TestAChildRunIsNeverAskedToContinue(t *testing.T) {
	ok, err := prefixed{prefix: "w/"}.Resume(context.Background(), CheckpointInfo{})
	if ok || err == nil || !strings.Contains(err.Error(), "never asked whether to continue") {
		t.Errorf("Resume = %v, %v; want a refusal", ok, err)
	}
}

// countedChild is a child of three shell steps, a, b and c, that log their
// names to work/log. b fails until it has run pass times.
func countedChild(work string, pass int) string {
	return fmt.Sprintf(`
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["echo a >> %[1]s/log"]
[[step.b]]
kind = "shell"
description = "Fails at first."
needs = ["a"]
run = ["n=$(( $(cat %[1]s/count 2>/dev/null || echo 0) + 1 )); echo $n > %[1]s/count; echo b >> %[1]s/log; test $n -ge %[2]d"]
[[step.c]]
kind = "shell"
description = "Runs c."
needs = ["b"]
run = ["echo c >> %[1]s/log"]
`, work, pass)
}

// oneChild is a parent that passes a step and then runs child.toml as w,
// so it has a checkpoint to continue from.
const oneChild = "\n[[step.ready]]\nkind = \"shell\"\ndescription = \"Passes.\"\nrun = [\"true\"]\n" +
	"\n[[step.w]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nlooprail = \"child.toml\"\nneeds = [\"ready\"]\n"

func readLog(t *testing.T, work string) string {
	t.Helper()
	log, err := os.ReadFile(filepath.Join(work, "log"))
	if err != nil {
		t.Fatal(err)
	}
	return string(log)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestAFailedChildContinuesFromItsCheckpoint(t *testing.T) {
	work := t.TempDir()
	p := newParent(t, oneChild, countedChild(work, 2), true)
	if code, _ := p.run(context.Background(), Fresh); code != 1 {
		t.Fatalf("stopped: exit %d", code)
	}
	raw, err := os.ReadFile(filepath.Join(p.runDir(), rundir.CheckpointFile))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), `"retry"`) {
		t.Errorf("a run that never retried wrote a retry:\n%s", raw)
	}
	cp, err := rundir.ReadCheckpoint(p.runDir())
	if err != nil {
		t.Fatal(err)
	}
	if w := cp.Steps["w"]; w == nil || !w.Active || w.Loops != 1 || w.Retry != 0 {
		t.Fatalf("the failed looprail step is saved as %+v, want active in loop 1", w)
	}
	if code, err := p.run(context.Background(), Continue); code != 0 || err != nil {
		t.Fatalf("continued: exit %d, %v", code, err)
	}
	if got := readLog(t, work); got != "a\nb\nb\nc\n" {
		t.Errorf("log %q, want a once, b again and c", got)
	}
	steps := filepath.Join(p.runDir(), "steps", "w")
	if exists(filepath.Join(steps, "2")) {
		t.Errorf("the continued step ran in a new loop, %s", filepath.Join(steps, "2"))
	}
}

func TestAFailedItemContinuesFromItsCheckpoint(t *testing.T) {
	work := t.TempDir()
	// Item 1 fails once item 0 is in the parent's checkpoint, six folders
	// above the child's run folder, so its failure cancels nothing.
	child := fmt.Sprintf(`
[inputs.static]
ticket = { description = "The ticket.", schema = { type = "integer" } }
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["echo a{{ inputs.ticket }} >> %[1]s/log"]
[[step.b]]
kind = "shell"
description = "Fails item 1 at first."
needs = ["a"]
run = ["echo b{{ inputs.ticket }} >> %[1]s/log; test {{ inputs.ticket }} = 7 || test -f %[1]s/flag || { while ! grep -q '\"index\": 0' \"$LOOPRAIL_CURRENT_RUN_DIR/../../../../../../checkpoint.json\"; do sleep 0.02; done; touch %[1]s/flag; false; }"]
`, work)
	p := newParent(t, fmt.Sprintf(listStep, `[{\"ticket\":7},{\"ticket\":8}]`)+eachTicket, child, true)
	if code, _ := p.run(context.Background(), Fresh); code != 1 {
		t.Fatalf("stopped: exit %d", code)
	}
	if code, err := p.run(context.Background(), Continue); code != 0 || err != nil {
		t.Fatalf("continued: exit %d, %v", code, err)
	}
	lines := strings.Fields(readLog(t, work))
	slices.Sort(lines)
	if got, want := strings.Join(lines, " "), "a7 a8 b7 b8 b8"; got != want {
		t.Errorf("log %s, want item 0 once, and item 1's b again without its a", got)
	}
}

func TestARedoneChildStartsAfresh(t *testing.T) {
	work := t.TempDir()
	p := newParent(t, oneChild, countedChild(work, 2), true)
	if code, _ := p.run(context.Background(), Fresh); code != 1 {
		t.Fatalf("stopped: exit %d", code)
	}
	code, err := Run(context.Background(), Config{File: p.file, Static: map[string]any{}, Dir: p.runDir(), Mode: Continue, Redo: []string{"w"},
		Front: p.front, Output: io.Discard, Report: &p.report})
	if code != 0 || err != nil {
		t.Fatalf("redone: exit %d, %v", code, err)
	}
	if got := readLog(t, work); got != "a\nb\na\nb\nc\n" {
		t.Errorf("log %q, want the child run again from a", got)
	}
}

func TestARetriedChildContinuesFromItsCheckpoint(t *testing.T) {
	work := t.TempDir()
	p := newParent(t, oneChild, countedChild(work, 3), true)
	retried := false
	p.front.answer = func(q engine.Question) engine.Answer {
		if q.Step == "w" && !retried {
			retried = true
			return engine.Answer{Action: engine.ActionRetry}
		}
		return engine.Answer{Action: engine.ActionStop}
	}
	if code, _ := p.run(context.Background(), Fresh); code != 1 {
		t.Fatalf("stopped: exit %d", code)
	}
	if got := readLog(t, work); got != "a\nb\na\nb\n" {
		t.Fatalf("log %q, want the child and its retry to fail at b", got)
	}
	raw, err := os.ReadFile(filepath.Join(p.runDir(), rundir.CheckpointFile))
	if err != nil {
		t.Fatal(err)
	}
	cp, err := rundir.ReadCheckpoint(p.runDir())
	if err != nil {
		t.Fatal(err)
	}
	if w := cp.Steps["w"]; w == nil || !w.Active || w.Loops != 1 || w.Retry != 1 || !strings.Contains(string(raw), `"retry": 1`) {
		t.Fatalf("the failed looprail step is saved as %+v, want active in loop 1's retry 1:\n%s", w, raw)
	}
	steps := filepath.Join(p.runDir(), "steps", "w")
	first, err := os.ReadFile(filepath.Join(steps, "1", "run", rundir.StateFile))
	if err != nil {
		t.Fatal(err)
	}

	p.front.mu.Lock()
	p.front.events = nil
	p.front.mu.Unlock()
	if code, err := p.run(context.Background(), Continue); code != 0 || err != nil {
		t.Fatalf("continued: exit %d, %v", code, err)
	}
	if got := readLog(t, work); got != "a\nb\na\nb\nb\nc\n" {
		t.Errorf("log %q, want the retry's child to run b again and c", got)
	}
	if again, _ := os.ReadFile(filepath.Join(steps, "1", "run", rundir.StateFile)); string(again) != string(first) {
		t.Error("the continued run touched the first attempt's child")
	}
	if exists(filepath.Join(steps, "2")) {
		t.Errorf("the continued step ran in a new loop, %s", filepath.Join(steps, "2"))
	}
	// The retry spent before the stop counts against the step's retries.
	p.front.mu.Lock()
	defer p.front.mu.Unlock()
	for _, ev := range p.front.events {
		if ev.Step == "w" && ev.Item == nil && ev.Retry != 1 {
			t.Errorf("w's %s event counts %d retries, want 1", ev.Status, ev.Retry)
		}
	}
}
