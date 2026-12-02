package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// TestRepoLooprails loads every looprail committed in the repo's
// .agents/looprails from the root, where they are run, with the looprails
// they nest.
func TestRepoLooprails(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".agents", "looprails")
	files, err := filepath.Glob(filepath.Join(dir, "*.toml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no looprail files in %s: %v", dir, err)
	}
	for _, path := range files {
		f, err := spec.Load(path)
		if err != nil {
			t.Fatalf("%s is not valid:\n%v", path, err)
		}
		if err := f.LoadRuns(root); err != nil {
			t.Fatalf("%s is not valid:\n%v", path, err)
		}
	}
}

func TestChecksLooprail(t *testing.T) {
	f, err := spec.Load(filepath.Join("..", "..", "..", ".agents", "looprails", "checks.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Static) != 1 || f.Static[0].Name != "worktree" || f.Static[0].Default != "." {
		t.Errorf("checks takes inputs other than worktree, which defaults to .: %+v", f.Static)
	}
	if s := f.Step("checks"); s == nil || s.ForEach != "{{ steps.list.outputs.checks }}" {
		t.Errorf("checks does not run once per listed check: %+v", s)
	}
	if f.StateDecl("failures") == nil {
		t.Error("checks keeps no failures in its state")
	}
	var from string
	for _, o := range f.Outputs {
		if o.Name == "failures" {
			from = o.From
		}
	}
	if from != "{{ state.failures }}" {
		t.Errorf("checks hands back its failures from %q, not from its state", from)
	}
}

// TestDemoLooprail loads the dummy looprail looprail-dev demo serves, and runs
// its shell scripts on a good and a bad answer of its agent gate, so it keeps
// working as the format changes without calling an agent.
func TestDemoLooprail(t *testing.T) {
	dir := filepath.Join("testdata", "demo")
	f, err := spec.Load(filepath.Join(dir, "demo.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for name, kind := range map[string]string{"understand": spec.KindAgentGate, "verify": spec.KindShell, "call": spec.KindShell} {
		if s := f.Step(name); s == nil || s.Kind != kind {
			t.Errorf("step %s is %v, want a %s step", name, s, kind)
		}
	}
	script := func(name string, args ...string) (string, error) {
		out := filepath.Join(t.TempDir(), "outputs.json")
		cmd := exec.Command("sh", append([]string{filepath.Join(dir, name)}, args...)...)
		cmd.Env = append(os.Environ(), "LOOPRAIL_OUTPUTS="+out)
		stdout, err := cmd.Output()
		data, _ := os.ReadFile(out)
		return string(stdout) + string(data), err
	}
	devices := "light.kitchen switch.coffee_maker lock.front_door"
	if got, err := script("verify.sh", devices, "light.kitchen", "turn_on"); err != nil || !strings.Contains(got, `{"domain":"light"}`) {
		t.Errorf("verify on a real device: %q, %v", got, err)
	}
	if got, err := script("verify.sh", devices, "light.garage", "turn_on"); err == nil {
		t.Errorf("verify passed a device that is not in the list: %q", got)
	}
	if got, err := script("verify.sh", devices, "light.kitchen", "lock"); err == nil {
		t.Errorf("verify passed lock on a light: %q", got)
	}
	got, err := script("call.sh", "light", "turn_on", "light.kitchen")
	if err != nil || !strings.Contains(got, "curl -X POST http://homeassistant.local:8123/api/services/light/turn_on") || !strings.Contains(got, `{\"entity_id\": \"light.kitchen\"}`) {
		t.Errorf("call: %q, %v", got, err)
	}
}

// TestParallelDemoLooprail loads the parallel demo and runs its shell gate
// on a good sub-ask and on sub-ask 4, which fails on purpose, so it keeps
// working without calling an agent.
func TestParallelDemoLooprail(t *testing.T) {
	dir := filepath.Join("testdata", "demo")
	parent, err := spec.Load(filepath.Join(dir, "parallel.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	for name, kind := range map[string]string{"split": spec.KindAgent, "each": spec.KindLooprail, "report": spec.KindShell} {
		if s := parent.Step(name); s == nil || s.Kind != kind {
			t.Errorf("parallel step %s is %v, want a %s step", name, s, kind)
		}
	}
	child := parent.Step("each").Child
	if child == nil {
		t.Fatal("the each step did not load sub-ask.toml")
	}
	for name, kind := range map[string]string{"draft": spec.KindAgent, "refine": spec.KindAgent, "verify": spec.KindShellGate} {
		if s := child.Step(name); s == nil || s.Kind != kind {
			t.Errorf("sub-ask step %s is %v, want a %s step", name, s, kind)
		}
	}
	check := func(id string) (string, error) {
		out, err := exec.Command("sh", filepath.Join(dir, "check.sh"), id, "light.a lock.b", "light.a", "turn_on").CombinedOutput()
		return string(out), err
	}
	t.Run("a good sub-ask passes after one to three seconds", func(t *testing.T) {
		t.Parallel()
		start := time.Now()
		got, err := check("1")
		if err != nil || !strings.Contains(got, "light.a is in the house's list") {
			t.Errorf("check 1: %q, %v", got, err)
		}
		if waited := time.Since(start); waited < time.Second || waited > 4*time.Second {
			t.Errorf("check waited %v, want 1s to 3s", waited)
		}
	})
	t.Run("sub-ask 4 fails on purpose", func(t *testing.T) {
		t.Parallel()
		if got, err := check("4"); err == nil || !strings.Contains(got, "needs a person") {
			t.Errorf("check 4: %q, %v", got, err)
		}
	})
}

// TestForeachDemoLooprail loads the foreach demo with the region and zone
// looprails it runs, checks the for_each shapes it is there to show, and runs
// its plan, the check and the probe that fail once, so it keeps working without
// the page.
func TestForeachDemoLooprail(t *testing.T) {
	dir := filepath.Join("testdata", "demo")
	top, err := spec.Load(filepath.Join(dir, "foreach.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := top.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	if top.Limits["shell"] != 4 {
		t.Errorf("the shell cap is %d, want 4 so the preflight checks queue", top.Limits["shell"])
	}
	forEach := func(f *spec.File, name, kind, list string) *spec.Step {
		t.Helper()
		s := f.Step(name)
		if s == nil || s.Kind != kind || s.ForEach != list {
			t.Errorf("%s step %s is %+v, want a %s step over %s", f.Name, name, s, kind, list)
		}
		return s
	}
	if s := forEach(top, "preflight", spec.KindShellGate, "{{ steps.plan.outputs.checks }}"); s != nil && s.OnFail != "plan" {
		t.Errorf("preflight sends the run back to %q, want plan", s.OnFail)
	}
	forEach(top, "build", spec.KindShell, "{{ steps.plan.outputs.services }}")
	forEach(top, "backport", spec.KindShell, "{{ steps.plan.outputs.hotfixes }}")
	if s := forEach(top, "publish", spec.KindShell, "{{ steps.build.outputs }}"); s != nil && s.When == "" {
		t.Error("publish skips no items")
	}
	forEach(top, "announce", spec.KindShell, "{{ steps.rollout.outputs }}")
	rollout := forEach(top, "rollout", spec.KindLooprail, "{{ steps.plan.outputs.regions }}")
	if rollout == nil || rollout.Child == nil {
		t.Fatal("the rollout step did not load foreach-region.toml")
	}
	zone := forEach(rollout.Child, "zone", spec.KindLooprail, "{{ steps.zones.outputs.zones }}")
	if zone == nil || zone.Child == nil {
		t.Fatal("the zone step did not load foreach-zone.toml")
	}
	forEach(zone.Child, "drain", spec.KindShellGate, "{{ steps.hosts.outputs.hosts }}")
	if s := zone.Child.Step("probe"); s == nil || s.Kind != spec.KindShellGate || s.OnFail != "canary" {
		t.Errorf("the zone's probe is %+v, want a shell gate that loops back to canary", s)
	}

	runDir := t.TempDir()
	stage := func(args ...string) (string, map[string]any, error) {
		out := filepath.Join(t.TempDir(), "outputs.json")
		cmd := exec.Command("sh", append([]string{filepath.Join(dir, "rollout.sh")}, args...)...)
		cmd.Env = append(os.Environ(), "LOOPRAIL_OUTPUTS="+out, "LOOPRAIL_CURRENT_RUN_DIR="+runDir)
		stdout, err := cmd.CombinedOutput()
		var outputs map[string]any
		if data, _ := os.ReadFile(out); len(data) > 0 {
			if jerr := json.Unmarshal(data, &outputs); jerr != nil {
				t.Errorf("rollout.sh %v wrote outputs that are not JSON: %s", args, data)
			}
		}
		return string(stdout), outputs, err
	}
	t.Run("the plan fans out wide and narrow", func(t *testing.T) {
		t.Parallel()
		_, got, err := stage("plan")
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]int{"regions": 3, "services": 5, "checks": 14, "hotfixes": 0} {
			if list, _ := got[name].([]any); len(list) != want {
				t.Errorf("plan lists %d %s, want %d", len(list), name, want)
			}
		}
	})
	t.Run("the eu-west/b probe fails once, then passes", func(t *testing.T) {
		t.Parallel()
		if got, _, err := stage("probe", "eu-west", "b"); err == nil || !strings.Contains(got, "on try 1") {
			t.Errorf("first probe: %q, %v", got, err)
		}
		if got, _, err := stage("probe", "eu-west", "b"); err != nil || !strings.Contains(got, "healthy on try 2") {
			t.Errorf("second probe: %q, %v", got, err)
		}
	})
	t.Run("the migrations check fails once, then passes, and the others pass at once", func(t *testing.T) {
		t.Parallel()
		if got, _, err := stage("check", "migrations"); err == nil || !strings.Contains(got, "on try 1") {
			t.Errorf("first check: %q, %v", got, err)
		}
		if got, _, err := stage("check", "migrations"); err != nil || !strings.Contains(got, "migrations is fine") {
			t.Errorf("second check: %q, %v", got, err)
		}
		if got, _, err := stage("check", "dns"); err != nil || !strings.Contains(got, "dns is fine") {
			t.Errorf("dns check: %q, %v", got, err)
		}
	})
	t.Run("another zone's probe passes at once", func(t *testing.T) {
		t.Parallel()
		if got, _, err := stage("probe", "us-east", "a"); err != nil || !strings.Contains(got, "healthy on try 1") {
			t.Errorf("probe: %q, %v", got, err)
		}
	})
}

// TestWaveDemoLooprail loads the wave demo with the three looprails it nests,
// checks the loops it is there to show, and runs the planner, next and more
// over every wave, and the ci that fails once, so it keeps working without the
// page. WAVE_DEMO_FAST skips the stages' waits.
func TestWaveDemoLooprail(t *testing.T) {
	dir := filepath.Join("testdata", "demo")
	top, err := spec.Load(filepath.Join(dir, "wave.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := top.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	if top.Limits["shell"] != 8 {
		t.Errorf("the shell cap is %d, want 8 so a wave's fan-outs run together", top.Limits["shell"])
	}
	child := func(f *spec.File, name, list string) *spec.File {
		t.Helper()
		s := f.Step(name)
		if s == nil || s.Kind != spec.KindLooprail || s.ForEach != list || s.Child == nil {
			t.Fatalf("%s step %s is %+v, want a loaded looprail step over %s", f.Name, name, s, list)
		}
		return s.Child
	}
	loops := func(f *spec.File, name, to string) {
		t.Helper()
		if s := f.Step(name); s == nil || s.Kind != spec.KindShellGate || s.OnFail != to {
			t.Errorf("%s step %s is %+v, want a shell gate that loops back to %s", f.Name, name, s, to)
		}
	}
	implement := child(top, "wave", "{{ steps.ticket.outputs.items }}")
	tasks := child(implement, "w", "{{ steps.next.outputs.items }}")
	task := child(tasks, "implement", "{{ steps.plan.outputs.items }}")
	loops(implement, "more", "next")
	loops(implement, "reviewed", "pending")
	loops(tasks, "merged", "merge")
	loops(task, "ci", "auto-fixes")
	if s := tasks.Step("resolve"); s == nil || s.When != "{{ steps.merge.outputs.conflicted }}" {
		t.Errorf("resolve is %+v, want it to run only after a conflict", s)
	}

	stage := func(runDir string, args ...string) (string, map[string]any, error) {
		out := filepath.Join(t.TempDir(), "outputs.json")
		cmd := exec.Command("sh", append([]string{filepath.Join(dir, "wave.sh")}, args...)...)
		cmd.Env = append(os.Environ(), "LOOPRAIL_OUTPUTS="+out, "LOOPRAIL_CURRENT_RUN_DIR="+runDir, "WAVE_DEMO_FAST=1")
		stdout, err := cmd.CombinedOutput()
		var outputs map[string]any
		if data, _ := os.ReadFile(out); len(data) > 0 {
			if jerr := json.Unmarshal(data, &outputs); jerr != nil {
				t.Errorf("wave.sh %v wrote outputs that are not JSON: %s", args, data)
			}
		}
		return string(stdout), outputs, err
	}
	t.Run("next walks the planner's 3 waves, and more loops until the last", func(t *testing.T) {
		t.Parallel()
		runDir := t.TempDir()
		if got, _, err := stage(runDir, "scope"); err != nil {
			t.Fatalf("scope: %q, %v", got, err)
		}
		for i, want := range []int{3, 4, 2} {
			wave := i + 1
			_, got, err := stage(runDir, "next")
			if err != nil {
				t.Fatal(err)
			}
			if n, _ := got["wave"].(float64); int(n) != wave {
				t.Fatalf("next picks wave %v, want %d", got["wave"], wave)
			}
			items, _ := got["items"].([]any)
			if len(items) != 1 {
				t.Fatalf("next has %d items for wave %d, want 1", len(items), wave)
			}
			item, _ := items[0].(map[string]any)
			list, _ := item["tasks"].(string)
			_, plan, err := stage(t.TempDir(), "plan", strconv.Itoa(wave), list)
			if err != nil {
				t.Fatal(err)
			}
			if planned, _ := plan["items"].([]any); len(planned) != want {
				t.Errorf("wave %d plans %d tasks from %s, want %d", wave, len(planned), list, want)
			}
			_, _, err = stage(runDir, "more", strconv.Itoa(wave))
			if last := wave == 3; (err == nil) != last {
				t.Errorf("more after wave %d: %v, want it to fail while a wave is left", wave, err)
			}
		}
		if _, got, err := stage(runDir, "next"); err != nil || got["wave"] != 0.0 || len(got["items"].([]any)) != 0 {
			t.Errorf("next after every wave: %v, %v, want wave 0 and no items", got, err)
		}
	})
	t.Run("wave 2's first merge conflicts, and merged sends it back once", func(t *testing.T) {
		t.Parallel()
		runDir := t.TempDir()
		for try, conflicted := range []bool{true, false} {
			if _, got, err := stage(runDir, "merge", "2"); err != nil || got["conflicted"] != conflicted {
				t.Errorf("merge try %d: %v, %v, want conflicted %v", try+1, got, err, conflicted)
			}
			if _, _, err := stage(runDir, "merged", "2"); (err == nil) == conflicted {
				t.Errorf("merged after try %d: %v", try+1, err)
			}
		}
	})
	t.Run("the ci of task 1.2 fails once, then passes", func(t *testing.T) {
		t.Parallel()
		runDir := t.TempDir()
		if got, _, err := stage(runDir, "ci", "1.2"); err == nil || !strings.Contains(got, "on try 1") {
			t.Errorf("first ci: %q, %v", got, err)
		}
		if got, _, err := stage(runDir, "ci", "1.2"); err != nil || !strings.Contains(got, "passes on try 2") {
			t.Errorf("second ci: %q, %v", got, err)
		}
		if got, _, err := stage(t.TempDir(), "ci", "1.1"); err != nil || !strings.Contains(got, "passes on try 1") {
			t.Errorf("the ci of task 1.1: %q, %v", got, err)
		}
	})
}

// TestHelloProvidersLooprail ties docs/examples/hello-providers to the
// backends docs/guide/agent-setup.md sets up, one llm row and one step for each, so
// a backend documented there cannot be left out of it. It runs hello.sh, with
// a fake looprail, and report.sh on a skipped, a passed and a failed backend.
func TestHelloProvidersLooprail(t *testing.T) {
	dir := filepath.Join("..", "..", "..", "docs", "examples", "hello-providers")
	doc, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "guide", "agent-setup.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, backends, _ := strings.Cut(string(doc), "\n## Before any backend\n")
	backends, other, _ := strings.Cut(backends, "\n## Other\n")
	var want []string
	for _, line := range strings.Split(backends, "\n") {
		if name, ok := strings.CutPrefix(line, "## "); ok {
			want = append(want, name)
		}
	}
	if len(want) == 0 || !strings.Contains(other, "`cmd acp`") {
		t.Fatalf("agent-setup.md lists the backends %v, and Command Code's cmd acp under Other: %v", want, strings.Contains(other, "`cmd acp`"))
	}
	want = append(want, "cmd")

	child, err := spec.Load(filepath.Join(dir, "hello-provider.toml"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []string
	if a := child.NamedAgent("hello"); a != nil {
		for _, row := range a.LLM {
			rows = append(rows, row.Provider)
			if row.Model != "" || (row.Provider == "cmd") != (strings.Join(row.Command, " ") == "cmd acp") {
				t.Errorf("row %+v sets a model, or a command other than cmd acp's own", row)
			}
		}
	}
	if strings.Join(rows, " ") != strings.Join(want, " ") {
		t.Errorf("hello-provider.toml has the rows %v, want one per backend of agent-setup.md, in its order: %v", rows, want)
	}

	top, err := spec.Load(filepath.Join(dir, "hello-providers.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := top.Config.Tmpdirs["TMPDIR"]; !ok {
		t.Error("hello-providers.toml gives the run no TMPDIR of its own")
	}
	for i, name := range want {
		s := top.Step(name)
		if run := "sh {{ inputs.dir }}/hello.sh " + name + " " + strconv.Itoa(i); s == nil || s.Kind != spec.KindShell || len(s.Needs) != 0 || len(s.Run) != 1 || s.Run[0] != run {
			t.Errorf("step %s is %+v, want a shell step with no needs that runs %q", name, s, run)
		}
	}
	if s := top.Step("report"); s == nil || strings.Join(s.Needs, " ") != strings.Join(want, " ") {
		t.Errorf("report is %+v, want it to need every backend's step", s)
	}

	bin := t.TempDir()
	// DOCTOR is doctor's exit code. With 1 it prints the line of a backend
	// that is not set up, with 3 it exits 1 with another FAIL line, and with
	// 2 it prints an error to stderr, as it does when the file does not load.
	// run exits 2 without --fresh, as the real one does on an earlier check's
	// checkpoint when unattended.
	fake := "#!/bin/sh\ncase $1 in\ndoctor) case $DOCTOR in\n" +
		"1) echo 'FAIL  hello: agent hello: no llm row started: llm[1]: codex-acp: not on PATH' ;;\n" +
		"2) echo 'looprail: unknown agent @hello' >&2 ;;\n" +
		"3) echo 'FAIL  nix: not on PATH'; exit 1 ;;\nesac\nexit $DOCTOR ;;\n" +
		"run) case \" $* \" in *\" --fresh \"*) exit $RUN ;; esac; exit 2 ;;\nstatus) echo '    error: the files differ' ;;\nesac\n"
	if err := os.WriteFile(filepath.Join(bin, "looprail"), []byte(fake), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ doctor, run, want string }{
		{"1", "0", "status=skipped\nreason=codex-acp: not on PATH\n"},
		{"2", "0", "status=failed\nreason=looprail doctor exited 2: looprail: unknown agent @hello"},
		{"3", "0", "status=failed\nreason=looprail doctor exited 1:  FAIL  nix: not on PATH"},
		{"0", "0", "status=passed\n"},
		{"0", "1", "status=failed\nreason=the files differ (run folder "},
	} {
		out := filepath.Join(t.TempDir(), "outputs")
		cmd := exec.Command("sh", filepath.Join(dir, "hello.sh"), "codex", "1")
		cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"), "LOOPRAIL_OUTPUTS="+out, "LOOPRAIL_CURRENT_RUN_DIR="+t.TempDir(), "DOCTOR="+tt.doctor, "RUN="+tt.run)
		stdout, err := cmd.CombinedOutput()
		got, _ := os.ReadFile(out)
		if err != nil || !strings.HasPrefix(string(got), tt.want) {
			t.Errorf("hello.sh with doctor exiting %s and run %s: outputs %q, want them to start %q; %s, %v", tt.doctor, tt.run, got, tt.want, stdout, err)
		}
	}

	report := func(args ...string) error {
		return exec.Command("sh", append([]string{filepath.Join(dir, "report.sh")}, args...)...).Run()
	}
	if err := report("claude", "passed", "ok", "codex", "skipped", "not on PATH"); err != nil {
		t.Errorf("report fails with no backend failed: %v", err)
	}
	if err := report("claude", "passed", "ok", "goose", "failed", "no credits"); err == nil {
		t.Error("report passes with a backend failed")
	}
}

// TestCodeLoopLooprail validates the named-agent code loop in testdata, and
// the --set of a named agent against it.
func TestCodeLoopLooprail(t *testing.T) {
	path := filepath.Join("testdata", "code-loop", "code-loop.toml")
	for _, tt := range []struct {
		args []string
		code int
		err  string
	}{
		{args: nil, code: 0},
		{args: []string{"--set", "@coder", "llm=1"}, code: 0},
		{args: []string{"--set", "@coder", "provider=claude,model=opus,config.effort=low"}, code: 0},
		{args: []string{"--set", "@nosuch", "model=x"}, code: 2, err: `no named agent is named "nosuch"`},
		{args: []string{"--set", "@coder", "llm=2"}, code: 2, err: "llm=2, but the agent has 2 llm rows"},
		{args: []string{"--set", "code", "model=x"}, code: 2, err: "a step has no model: the named agent it uses holds it; set it with --set @<agent>"},
		{args: []string{"--set", "*", "command=codex-acp"}, code: 2, err: "a step has no command: the named agent it uses holds it; set it with --set @<agent>"},
	} {
		code, out, errOut := runCLI(t, append(append([]string{"validate"}, tt.args...), path)...)
		if code != tt.code || !strings.Contains(errOut, tt.err) {
			t.Errorf("validate %q: exit %d, want %d; stdout %q, stderr %q, want it to hold %q", tt.args, code, tt.code, out, errOut, tt.err)
		}
	}
	f, err := spec.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if a := f.NamedAgent("coder"); a == nil || a.Lifetime != spec.LifetimeStep || len(a.LLM) != 2 || a.LLM[0].Config["effort"] != "high" {
		t.Errorf("coder is %+v, want a step agent with two llm rows, the first with effort high", a)
	}
	for name, kind := range map[string]string{"code": spec.KindAgent, "ci": spec.KindShellGate, "review": spec.KindAgentGate} {
		if s := f.Step(name); s == nil || s.Kind != kind {
			t.Errorf("step %s is %v, want a %s step", name, s, kind)
		}
	}
}
