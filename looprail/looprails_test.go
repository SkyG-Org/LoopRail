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

// TestRepoLooprails loads every looprail committed in the repo's
// .agents/looprails from the root, where they are run, and checks that each
// shell command calls looprail-dev rather than a script of its own.
func TestRepoLooprails(t *testing.T) {
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, ".agents", "looprails")
	files, err := filepath.Glob(filepath.Join(dir, "*.toml"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no looprail files in %s: %v", dir, err)
	}
	for _, path := range files {
		f, err := looprail.Load(path)
		if err != nil {
			t.Fatalf("%s is not valid:\n%v", path, err)
		}
		if err := f.LoadRuns(root); err != nil {
			t.Fatalf("%s is not valid:\n%v", path, err)
		}
		for _, s := range f.Steps {
			for _, cmd := range s.Run {
				if !strings.HasPrefix(cmd, "looprail-dev ") {
					t.Errorf("%s: step %s runs %q, not looprail-dev", filepath.Base(path), s.Name, cmd)
				}
			}
		}
	}
}

func TestChecksLooprail(t *testing.T) {
	f, err := looprail.Load(filepath.Join("..", ".agents", "looprails", "checks.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(f.Static) != 1 || f.Static[0].Name != "worktree" || f.Static[0].Default != "." {
		t.Errorf("checks takes inputs other than worktree, which defaults to .: %+v", f.Static)
	}
	if s := f.Step("check"); s == nil || s.ForEach != "{{ steps.list.outputs.checks }}" {
		t.Errorf("check does not run once per listed check: %+v", s)
	}
	if f.Step("failures") == nil {
		t.Error("checks has no failures step")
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
		{args: []string{"--set", "code", "model=x"}, code: 2, err: "code uses the named agent coder"},
	} {
		code, out, errOut := runCLI(t, append(append([]string{"validate"}, tt.args...), path)...)
		if code != tt.code || !strings.Contains(errOut, tt.err) {
			t.Errorf("validate %q: exit %d, want %d; stdout %q, stderr %q, want it to hold %q", tt.args, code, tt.code, out, errOut, tt.err)
		}
	}
	f, err := looprail.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if a := f.NamedAgent("coder"); a == nil || a.Lifetime != looprail.LifetimeStep || len(a.LLM) != 2 || a.LLM[0].Config["effort"] != "high" {
		t.Errorf("coder is %+v, want a step agent with two llm rows, the first with effort high", a)
	}
	for name, kind := range map[string]string{"code": looprail.KindAgent, "ci": looprail.KindShellGate, "review": looprail.KindAgentGate} {
		if s := f.Step(name); s == nil || s.Kind != kind {
			t.Errorf("step %s is %v, want a %s step", name, s, kind)
		}
	}
}
