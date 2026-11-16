package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/looprail"
)

// TestRepoLooprailsLoad loads the looprail files committed in the repo's
// .agents/looprails, and their briefs, from the root, where they are run.
func TestRepoLooprailsLoad(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"single-ticket"} {
		rel := filepath.Join(".agents", "looprails", name+".toml")
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			t.Fatal(err)
		}
		f, err := looprail.Parse(data, looprail.Source{Path: filepath.Join(root, rel), Dir: filepath.Join(root, ".agents", "looprails")})
		if err != nil {
			t.Fatalf("%s is not valid:\n%v", rel, err)
		}
		if err := f.LoadRuns(root); err != nil {
			t.Fatalf("%s is not valid:\n%v", rel, err)
		}
		if f.Name != name {
			t.Errorf("%s is named %q", rel, f.Name)
		}
		if f.Step("review") != nil || f.Step("followups") == nil {
			t.Errorf("%s reviews the pull request or does not file follow-ups", rel)
		}
		if hasInput(f, "skip_ci") {
			t.Errorf("%s still has skip_ci; landing does not wait for GitHub CI", rel)
		}
	}
}

func TestMultiTicketLooprailLoads(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join(".agents", "looprails", "multi-ticket.toml")
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	f, err := looprail.Parse(data, looprail.Source{Path: filepath.Join(root, rel), Dir: filepath.Join(root, ".agents", "looprails")})
	if err != nil {
		t.Fatalf("%s is not valid:\n%v", rel, err)
	}
	if err := f.LoadRuns(root); err != nil {
		t.Fatalf("%s is not valid:\n%v", rel, err)
	}
	for _, name := range []string{"prs", "validate", "group", "file", "batch", "single", "finish", "report"} {
		if f.Step(name) == nil {
			t.Errorf("%s has no step %q", rel, name)
		}
	}
	if s := f.Step("single"); s != nil && (s.Kind != looprail.KindLooprail || s.Looprail != ".agents/looprails/single-ticket.toml") {
		t.Errorf("%s runs single as %s %q, not as a looprail step of single-ticket", rel, s.Kind, s.Looprail)
	}
	for _, s := range f.Steps {
		for _, cmd := range s.Run {
			if strings.Contains(cmd, "looprail run") {
				t.Errorf("%s: step %s runs looprail itself: %s", rel, s.Name, cmd)
			}
		}
	}
}

func TestWaveTicketsLooprailLoads(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join(".agents", "looprails", "wave-tickets.toml")
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	f, err := looprail.Parse(data, looprail.Source{Path: filepath.Join(root, rel), Dir: filepath.Join(root, ".agents", "looprails")})
	if err != nil {
		t.Fatalf("%s is not valid:\n%v", rel, err)
	}
	if err := f.LoadRuns(root); err != nil {
		t.Fatalf("%s is not valid:\n%v", rel, err)
	}
	for _, name := range []string{"plan", "w", "check", "more", "report"} {
		if f.Step(name) == nil {
			t.Errorf("%s has no step %q", rel, name)
		}
	}
	if hasInput(f, "skip_ci") {
		t.Errorf("%s still has skip_ci; landing does not wait for GitHub CI", rel)
	}
}

func TestLandLooprailDoesNotWaitForCI(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	rel := filepath.Join(".agents", "looprails", "land.toml")
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	f, err := looprail.Parse(data, looprail.Source{Path: filepath.Join(root, rel), Dir: filepath.Join(root, ".agents", "looprails")})
	if err != nil {
		t.Fatalf("%s is not valid:\n%v", rel, err)
	}
	if err := f.LoadRuns(root); err != nil {
		t.Fatalf("%s is not valid:\n%v", rel, err)
	}
	if hasInput(f, "skip_ci") {
		t.Errorf("%s still has skip_ci; landing does not wait for GitHub CI", rel)
	}
	if f.Step("ci") != nil || f.Step("ci-fix") != nil || f.Step("ci-triage") != nil {
		t.Errorf("%s still has GitHub CI steps", rel)
	}
	if f.Step("mergeable") == nil {
		t.Errorf("%s has no mergeable step", rel)
	}
	if f.Step("merge") == nil || f.Step("sync") == nil {
		t.Errorf("%s is missing merge or sync", rel)
	}
}

func hasInput(f *looprail.File, name string) bool {
	for _, in := range f.Static {
		if in.Name == name {
			return true
		}
	}
	return false
}

// TestRepoLooprailScripts checks that every committed looprail loads, that
// each shell command is one script under .agents/looprails/scripts that
// exists, and that every script there is run by some step.
func TestRepoLooprailScripts(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".agents", "looprails")
	files, err := filepath.Glob(filepath.Join(dir, "*.toml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no looprail files in %s: %v", dir, err)
	}
	const prefix = "sh .agents/looprails/scripts/"
	used := map[string]bool{}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f, err := looprail.Parse(data, looprail.Source{Path: path, Dir: dir})
		if err != nil {
			t.Fatalf("%s is not valid:\n%v", path, err)
		}
		if err := f.LoadRuns(root); err != nil {
			t.Fatalf("%s is not valid:\n%v", path, err)
		}
		for _, s := range f.Steps {
			for _, cmd := range s.Run {
				if !strings.HasPrefix(cmd, prefix) {
					t.Errorf("%s: step %s runs code inline instead of a script: %s", filepath.Base(path), s.Name, cmd)
					continue
				}
				script := strings.Fields(cmd)[1]
				used[script] = true
				if _, err := os.Stat(filepath.Join(root, script)); err != nil {
					t.Errorf("%s: step %s runs %s, which is missing", filepath.Base(path), s.Name, script)
				}
			}
		}
	}
	scripts, err := filepath.Glob(filepath.Join(dir, "scripts", "*", "*.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range scripts {
		rel, _ := filepath.Rel(root, s)
		if !used[filepath.ToSlash(rel)] {
			t.Errorf("%s is run by no looprail step", rel)
		}
	}
}

// TestDemoLooprail loads the dummy looprail looprail-dev demo serves, and runs
// its shell scripts on a good and a bad answer of its agent gate, so it keeps
// working as the format changes without calling an agent.
func TestDemoLooprail(t *testing.T) {
	dir := filepath.Join("testdata", "demo")
	f, err := looprail.Load(filepath.Join(dir, "demo.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for name, kind := range map[string]string{"understand": looprail.KindAgentGate, "verify": looprail.KindShell, "call": looprail.KindShell} {
		if s := f.Step(name); s == nil || s.Kind != kind {
			t.Errorf("step %s is %v, want a %s step", name, s, kind)
		}
	}
	script := func(name string, args ...string) (string, error) {
		out := filepath.Join(t.TempDir(), "outputs.json")
		cmd := exec.Command("sh", append([]string{filepath.Join(dir, name)}, args...)...)
		cmd.Env = append(os.Environ(), "NBOT_LR_OUTPUTS="+out)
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
	parent, err := looprail.Load(filepath.Join(dir, "parallel.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	for name, kind := range map[string]string{"split": looprail.KindAgent, "each": looprail.KindLooprail, "report": looprail.KindShell} {
		if s := parent.Step(name); s == nil || s.Kind != kind {
			t.Errorf("parallel step %s is %v, want a %s step", name, s, kind)
		}
	}
	child := parent.Step("each").Child
	if child == nil {
		t.Fatal("the each step did not load sub-ask.toml")
	}
	for name, kind := range map[string]string{"draft": looprail.KindAgent, "refine": looprail.KindAgent, "verify": looprail.KindShellGate} {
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
