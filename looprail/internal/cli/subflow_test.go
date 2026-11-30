package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

func TestFakeAgent(t *testing.T) { acptest.Serve() }

func agentVector(t *testing.T, flags ...string) string {
	cmd := acptest.Command(t, "TestFakeAgent", flags...)
	b, _ := json.Marshal(cmd)
	return string(b)
}

// namedAgent is the table of a named agent whose one llm row starts command,
// a JSON argv, with a session for one step. A model, when not empty, is the
// row's. A step names the agent with agent = { name = "<name>" }.
func namedAgent(name, command, model string) string {
	text := fmt.Sprintf("\n[agents.%s]\nlifetime = \"step\"\n\n[[agents.%s.llm]]\ncommand = %s\n", name, name, command)
	if model != "" {
		text += fmt.Sprintf("model = %q\n", model)
	}
	return text
}

// relative is path as seen from the directory the test runs in, which is
// where looprail resolves a looprail step's looprail.
func relative(t *testing.T, path string) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(wd, path)
	if err != nil {
		t.Fatal(err)
	}
	return rel
}

func writeChild(t *testing.T, dir, text string) string {
	t.Helper()
	path := filepath.Join(dir, "child.toml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "brief.md"), []byte("Change {{ inputs.slug }}.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return relative(t, path)
}

func TestLooprailStepForEachWithOverride(t *testing.T) {
	work := t.TempDir()
	child := writeChild(t, t.TempDir(), fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "change"

[inputs.static]
slug = { description = "The slug.", schema = { type = "string" } }
label = { description = "The label.", schema = { type = "string" } }

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "coder" }
brief = "brief.md"

[step.code.outputs]
message = { description = "The message.", schema = { type = "string" } }

[[step.write]]
kind = "shell"
description = "Runs write."
needs = ["code"]
run = ["echo {{ inputs.slug }}={{ steps.code.outputs.message }} >> %s/results"]
%s
`, work, namedAgent("coder", agentVector(t, "-models", "m1", "-reply", `{"message":"first"}`), "m1")))
	wf := writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "batch"

[[step.intake]]
kind = "shell"
description = "Runs intake."
run = ["""echo '{"groups":[{"slug":"a","label":"plain"},{"slug":"b","label":"needs-evidence","extra":1}]}' > $LOOPRAIL_OUTPUTS"""]

[step.intake.outputs]
groups = { description = "The groups.", schema = { type = "array" } }

[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = %q
for_each = "{{ steps.intake.outputs.groups }}"
needs = ["intake"]

[[step.run.override]]
match = { label = "needs-evidence" }
agent = { name = "second" }

[[step.after]]
kind = "shell"
description = "Runs after."
needs = ["run"]
run = ["true"]
%s`, child, namedAgent("second", agentVector(t, "-models", "m1,m2", "-reply", `{"message":"second"}`), "m2")))
	dir := filepath.Join(t.TempDir(), "run")
	s := start(t, nil, "run", "--std", "--dir", dir, wf, "{}")
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	lines := strings.Fields(readLog(t, filepath.Join(work, "results")))
	slices.Sort(lines)
	if !slices.Equal(lines, []string{"a=first", "b=second"}) {
		t.Errorf("results %q", lines)
	}
	steps := s.steps()
	if steps["run"] != "passed" || steps["after"] != "passed" || steps["run[1]/code"] != "passed" {
		t.Errorf("steps %v", steps)
	}
	st, err := rundir.Read(filepath.Join(dir, "steps", "run", "1", "items", "1", "run"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Looprail != "change" || st.Inputs["slug"] != "b" || st.Steps[0].Outputs["message"] != "second" {
		t.Errorf("child record %+v", st)
	}
}

func TestLooprailStepSharesLimitsAcrossTheRun(t *testing.T) {
	work := t.TempDir()
	child := writeChild(t, t.TempDir(), fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "child"

[inputs.static]
item = { description = "The item.", schema = { type = "integer" } }

[limits.shell]
max_parallel = 1

[[step.one]]
kind = "shell"
description = "Runs one."
run = ["mkdir %[1]s/lock || exit 9; sleep 0.2; rmdir %[1]s/lock; echo {{ inputs.item }} >> %[1]s/done"]
`, work))
	wf := writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "parent"

[[step.list]]
kind = "shell"
description = "Runs list."
run = ["""echo '{"items":[1,2,3,4]}' > $LOOPRAIL_OUTPUTS"""]

[step.list.outputs]
items = { description = "The items.", schema = { type = "array" } }

[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = %q
for_each = "{{ steps.list.outputs.items }}"
needs = ["list"]
`, child))
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}")
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d: two shells ran at once across the child runs\nstderr: %s", code, s.stderr)
	}
	if lines := strings.Fields(readLog(t, filepath.Join(work, "done"))); len(lines) != 4 {
		t.Errorf("done %q", lines)
	}
}

func TestLooprailStepContinuesOnItsOwnRecord(t *testing.T) {
	work := t.TempDir()
	child := writeChild(t, t.TempDir(), fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "child"

[[step.steps]]
kind = "shell"
description = "Runs steps."
run = [
  "echo c0 >> %[1]s/log",
  "echo c1 >> %[1]s/log; if [ ! -f %[1]s/flag ]; then touch %[1]s/flag %[1]s/waiting; sleep 60; fi",
]
`, work))
	sp := stopped{wf: writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "parent"

[[step.first]]
kind = "shell"
description = "Runs first."
run = ["echo p >> %s/log"]

[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = %q
needs = ["first"]
`, work, child)), work: work, dir: filepath.Join(t.TempDir(), "run"), inputs: "{}"}
	ctx, cancel := context.WithCancel(context.Background())
	s := startCtx(t, ctx, nil, "run", "--std", "--dir", sp.dir, sp.wf, sp.inputs)
	waitFile(t, filepath.Join(work, "waiting"))
	cancel()
	if code := s.exit(); code != 1 {
		t.Fatalf("exit %d", code)
	}
	s = start(t, nil, "run", "--std", "--continue", "--dir", sp.dir, sp.wf, sp.inputs)
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if got := readLog(t, filepath.Join(work, "log")); got != "p\nc0\nc1\nc1\n" {
		t.Errorf("log %q", got)
	}
}

func TestLooprailStepChildIsValidatedFirst(t *testing.T) {
	work := t.TempDir()
	child := writeChild(t, t.TempDir(), `
[metadata]
spec_version = "1.0.0"
name = "child"

[[step.x]]
kind = "shell"
description = "Runs x."
run = ["true"]
needs = ["nothing"]
`)
	wf := writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "parent"

[[step.first]]
kind = "shell"
description = "Runs first."
run = ["touch %s/ran"]

[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = %q
`, work, child))
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}")
	if code := s.exit(); code != 2 {
		t.Fatalf("exit %d", code)
	}
	if !strings.Contains(s.stderr.String(), "step.run.looprail") || !strings.Contains(s.stderr.String(), `step.x.needs[0]: no step is named "nothing"`) {
		t.Errorf("stderr %s", s.stderr)
	}
	if _, err := os.Stat(filepath.Join(work, "ran")); err == nil {
		t.Error("a step ran before the referenced looprail was validated")
	}
}
