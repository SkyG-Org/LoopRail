package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// TestRepoLooprails loads every looprail committed in the repo's
// .agents/looprails from the root, where they are run, and checks that each
// shell command calls looprail-dev rather than a script of its own.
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
	f, err := spec.Load(filepath.Join("..", "..", "..", ".agents", "looprails", "checks.toml"))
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

// TestDocExamples loads the example looprails of docs/examples, each with its
// briefs, as `looprail validate` does, and checks that the docs that show a
// file or a brief show it as it is.
func TestDocExamples(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	shown := map[string]string{
		"docs/examples/tidy/tidy.toml":                         "README.md",
		"docs/examples/tidy/briefs/check.md":                   "docs/examples.md",
		"docs/examples/implement-review/implement-review.toml": "docs/examples.md",
	}
	files, err := filepath.Glob(filepath.Join(root, "docs", "examples", "*", "*.toml"))
	if err != nil || len(files) < 2 {
		t.Fatalf("the docs have %d example looprails: %v", len(files), err)
	}
	for _, path := range files {
		if code, out, errOut := runCLI(t, "validate", path); code != 0 {
			t.Errorf("validate %s: exit %d\n%s%s", path, code, out, errOut)
		}
	}
	for file, doc := range shown {
		lang := "toml"
		if strings.HasSuffix(file, ".md") {
			lang = "markdown"
		}
		if block := "```" + lang + "\n" + read(file) + "```\n"; !strings.Contains(read(doc), block) {
			t.Errorf("%s does not show %s as it is", doc, file)
		}
	}
	f, err := spec.Load(filepath.Join(root, "docs", "examples", "implement-review", "implement-review.toml"))
	if err != nil {
		t.Fatal(err)
	}
	for name, back := range map[string]string{"checks": "code", "reviewed": "code"} {
		if s := f.Step(name); s == nil || s.Kind != spec.KindShellGate || s.OnFail != back {
			t.Errorf("implement-review's %s is %+v, want a shell gate that sends the run back to %s", name, s, back)
		}
	}
	if s := f.Step("reviewed"); s == nil || s.MaxLoops == nil || *s.MaxLoops != 1 {
		t.Error("implement-review's review findings go back to the coder other than once")
	}
}
