package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

const waitingStep = `
[inputs.static]
work = { type = "string", description = "The work." }

[[step.a]]
kind = "shell"
description = "Runs a."
cwd = "{{ inputs.work }}"
run = ["echo a >> log", "if [ ! -f flag ]; then touch flag waiting; sleep 60; fi"]
`

func briefLooprail(t *testing.T, extra string) (wf, brief string) {
	t.Helper()
	wf = writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "briefed"
%s
[[step.code]]
kind = "agent"
description = "Runs code."
needs = ["a"]
agent = { command = %s, model = "m1" }
brief = "brief.md"
%s
[step.code.outputs]
message = { type = "string", description = "The message." }
`, waitingStep, agentVector(t, "-models", "m1", "-reply", `{"message":"done"}`), extra))
	brief = filepath.Join(filepath.Dir(wf), "brief.md")
	writeBrief(t, brief, "Change it.\n")
	return wf, brief
}

func writeBrief(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func wantRefused(t *testing.T, s *session, want string) {
	t.Helper()
	declineProceed(t, s, want)
	if code := s.exit(); code != 2 || !strings.Contains(s.stderr.String(), want) {
		t.Fatalf("exit %d, want 2 with %q\nstderr: %s", code, want, s.stderr)
	}
	for _, ev := range s.seen {
		if ev["event"] == "step" {
			t.Errorf("a refused continue ran a step: %v", ev)
		}
	}
}

// declineProceed reads the proceed event, which says why the checkpoint no
// longer matches, and answers it as a person who does not continue.
func declineProceed(t *testing.T, s *session, why string) {
	t.Helper()
	ev := s.next()
	if ev["event"] != "proceed" || !strings.Contains(fmt.Sprint(ev["why"]), why) {
		t.Fatalf("event %v, want proceed saying %q", ev, why)
	}
	s.send(`{"continue":false}`)
}

func wantContinued(t *testing.T, s *session, work string) {
	t.Helper()
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if steps := s.steps(); steps["a"] != "passed" || steps["code"] != "passed" {
		t.Errorf("steps %v", steps)
	}
	if got := readLog(t, filepath.Join(work, "log")); got != "a\n" {
		t.Errorf("log %q", got)
	}
}

func TestContinueRefusedWhenABriefChanged(t *testing.T) {
	wf, brief := briefLooprail(t, "")
	sp := stopFileMidway(t, wf)
	writeBrief(t, brief, "Change it differently.\n")

	s := start(t, nil, "run", "--std", "--continue", "--dir", sp.dir, sp.wf, sp.inputs)
	wantRefused(t, s, fmt.Sprintf("the brief %s changed since the checkpoint", brief))
	if got := readLog(t, filepath.Join(sp.work, "log")); got != "a\n" {
		t.Errorf("log %q", got)
	}

	s = start(t, nil, "run", "--std", "--fresh", "--dir", sp.dir, sp.wf, sp.inputs)
	if code := s.exit(); code != 0 {
		t.Fatalf("--fresh: exit %d\nstderr: %s", code, s.stderr)
	}
	if steps := s.steps(); steps["a"] != "passed" || steps["code"] != "passed" {
		t.Errorf("--fresh: steps %v", steps)
	}
	if got := readLog(t, filepath.Join(sp.work, "log")); got != "a\na\n" {
		t.Errorf("--fresh: log %q", got)
	}
}

func TestContinueRefusedWhenAFailoverBriefChanged(t *testing.T) {
	wf, brief := briefLooprail(t, `failover = "agent"`)
	sp := stopFileMidway(t, wf)
	writeBrief(t, brief, "Change it differently.\n")

	s := start(t, nil, "run", "--std", "--continue", "--dir", sp.dir, sp.wf, sp.inputs)
	wantRefused(t, s, fmt.Sprintf("the brief %s changed since the checkpoint", brief))
}

func TestContinueWithAnUnchangedBrief(t *testing.T) {
	wf, _ := briefLooprail(t, "")
	sp := stopFileMidway(t, wf)

	s := start(t, nil, "run", "--std", "--continue", "--dir", sp.dir, sp.wf, sp.inputs)
	wantContinued(t, s, sp.work)
}

func TestContinueWithTheLooprailPathTypedDifferently(t *testing.T) {
	wf, _ := briefLooprail(t, "")
	sp := stopFileMidway(t, relative(t, wf))

	s := start(t, nil, "run", "--std", "--continue", "--dir", sp.dir, wf, sp.inputs)
	wantContinued(t, s, sp.work)
}

func TestContinueRefusedForACheckpointWithoutBriefs(t *testing.T) {
	wf, _ := briefLooprail(t, "")
	sp := stopFileMidway(t, wf)
	path := filepath.Join(sp.dir, rundir.CheckpointFile)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	delete(raw, "briefs")
	if b, err = json.Marshal(raw); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}

	s := start(t, nil, "run", "--std", "--continue", "--dir", sp.dir, sp.wf, sp.inputs)
	wantRefused(t, s, "saved by an older looprail that did not record briefs, so use --fresh")
}

func childBriefLooprail(t *testing.T, override string) (wf, brief string) {
	t.Helper()
	childDir := t.TempDir()
	child := writeChild(t, childDir, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "child"

[inputs.static]
slug = { type = "string", description = "The slug." }

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = %s, model = "m1" }
brief = "brief.md"

[step.code.outputs]
message = { type = "string", description = "The message." }
`, agentVector(t, "-models", "m1", "-reply", `{"message":"done"}`)))
	wf = writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "parent"
%s
[[step.slugs]]
kind = "shell"
description = "Runs slugs."
needs = ["a"]
run = ["""echo '{"items":[{"slug":"x"}]}' > $LOOPRAIL_OUTPUTS"""]

[step.slugs.outputs]
items = { type = "list", description = "The items." }

[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = %q
for_each = "{{ steps.slugs.outputs.items }}"
needs = ["slugs"]
%s
`, waitingStep, child, override))
	return wf, filepath.Join(childDir, "brief.md")
}

func TestContinueRefusedWhenAChildBriefChanged(t *testing.T) {
	wf, brief := childBriefLooprail(t, "")
	sp := stopFileMidway(t, wf)
	writeBrief(t, brief, "Change {{ inputs.slug }} differently.\n")

	s := start(t, nil, "run", "--std", "--continue", "--dir", sp.dir, sp.wf, sp.inputs)
	wantRefused(t, s, fmt.Sprintf("the brief %s changed since the checkpoint", brief))
}

func TestContinueRefusedWhenAnOverriddenChildBriefChanged(t *testing.T) {
	wf, brief := childBriefLooprail(t, fmt.Sprintf(`
[[step.run.override]]
match = { slug = "x" }
agent = { command = %s, model = "m2" }
`, agentVector(t, "-models", "m1,m2", "-reply", `{"message":"other"}`)))
	sp := stopFileMidway(t, wf)
	writeBrief(t, brief, "Change {{ inputs.slug }} differently.\n")

	s := start(t, nil, "run", "--std", "--continue", "--dir", sp.dir, sp.wf, sp.inputs)
	wantRefused(t, s, fmt.Sprintf("the brief %s changed since the checkpoint", brief))
}

func TestForceContinuesPastAChangedBrief(t *testing.T) {
	wf, brief := briefLooprail(t, "")
	sp := stopFileMidway(t, wf)
	writeBrief(t, brief, "Change it differently.\n")

	s := start(t, nil, "run", "--std", "--continue", "--force", "--dir", sp.dir, sp.wf, sp.inputs)
	wantContinued(t, s, sp.work)
	if !strings.Contains(s.stderr.String(), "continuing anyway") || !strings.Contains(s.stderr.String(), "changed since the checkpoint") {
		t.Errorf("stderr %q", s.stderr)
	}
}

func TestForceNeedsContinue(t *testing.T) {
	var stderr bytes.Buffer
	if _, err := parseRunArgs([]string{"--force", "wf.toml"}, &stderr); err == nil || !strings.Contains(err.Error(), "--force goes with --continue") {
		t.Errorf("err %v", err)
	}
}
