package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func doctor(t *testing.T, path string) (int, string, string) {
	t.Helper()
	var out, errOut bytes.Buffer
	code := Run(context.Background(), []string{"doctor", path}, nil, &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestDoctor(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	good := agentVector(t, "-models", "small,big")
	child := writeChild(t, t.TempDir(), fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "child"

[inputs.static]
slug = { type = "string", description = "The slug." }

[[step.fix]]
kind = "agent"
description = "Runs fix."
agent = { command = %s, model = "big" }
brief = "brief.md"
`, good))
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "d"

[inputs.static]
issue = { type = "int", description = "The issue." }

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = %s, model = "big" }
brief = "brief.md"

[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = { command = %s, model = "big" }
brief = "brief.md"
accept = "ok"

[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = %q
`, good, good, child)), 0o644)
	code, out, errOut := doctor(t, wf)
	if code != 0 || !strings.Contains(out, "ok    code, review, run/fix: harness ") || !strings.Contains(out, ", model big") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
}

func TestDoctorFails(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "d"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = %s, model = "huge" }
brief = "brief.md"

[[step.ok]]
kind = "agent"
description = "Runs ok."
agent = { command = %s }
brief = "brief.md"

[[step.missing]]
kind = "agent"
description = "Runs missing."
agent = { command = ["looprail-no-such-harness"] }
brief = "brief.md"

[[step.file]]
kind = "decision-model"
description = "Runs file."
decision-model = { name = "triage" }
state = "s"

[step.file.questions.ok]
type = "yes-no"

[[decision-models.triage.llm]]
provider = "jev"
`, agentVector(t, "-models", "small,big"), agentVector(t))), 0o644)
	code, out, _ := doctor(t, wf)
	for _, want := range []string{
		"FAIL  code: harness ",
		"model huge is not offered; the harness offers small, big",
		"ok    ok: harness ",
		"(its default model)",
		"FAIL  missing: harness looprail-no-such-harness (its default model): starting looprail-no-such-harness",
		"FAIL  file: decision-model provider jev is not implemented",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output has no %q:\n%s", want, out)
		}
	}
	if code != 1 {
		t.Errorf("exit %d", code)
	}

	os.WriteFile(wf, []byte("[metadata]\nspec_version = \"0.1.0\"\nname = \"d\"\n[[step.x]]\nkind = \"agent\"\ndescription = \"Runs x.\"\n"), 0o644)
	if code, _, errOut := doctor(t, wf); code != 2 || !strings.Contains(errOut, "step.x.agent: an agent step needs agent") {
		t.Errorf("invalid file: exit %d, %s", code, errOut)
	}
}

// TestDoctorClaudeAgentACP checks the real Claude adapter answers
// initialize and opens a session. It runs only where claude-agent-acp is
// on PATH, as it is in nix develop.
func TestDoctorClaudeAgentACP(t *testing.T) {
	if _, err := exec.LookPath("claude-agent-acp"); err != nil {
		t.Skip("claude-agent-acp is not on PATH")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(`
[metadata]
spec_version = "0.1.0"
name = "d"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { command = ["claude-agent-acp"], model = "looprail-no-such-model" }
brief = "brief.md"

[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = { command = ["claude-agent-acp"], model = "sonnet" }
brief = "brief.md"
accept = "ok"
`), 0o644)
	code, out, errOut := doctor(t, wf)
	if code != 1 || !strings.Contains(out, "FAIL  code: harness claude-agent-acp, model looprail-no-such-model") || !strings.Contains(out, "ok    review: harness claude-agent-acp, model sonnet") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	t.Logf("%s", out)
}
