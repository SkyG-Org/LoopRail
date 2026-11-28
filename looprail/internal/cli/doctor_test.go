package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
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

func TestNixToolReports(t *testing.T) {
	for _, tt := range []struct {
		name    string
		present []string
	}{
		{"both present", []string{"nix", "nix-shell"}},
		{"only nix", []string{"nix"}},
		{"both absent", nil},
	} {
		t.Run(tt.name, func(t *testing.T) {
			bin := t.TempDir()
			for _, tool := range tt.present {
				writeExec(t, filepath.Join(bin, tool))
			}
			t.Setenv("PATH", bin)
			var want []nixToolReport
			for _, tool := range []string{"nix", "nix-shell"} {
				r := nixToolReport{Tool: tool}
				if slices.Contains(tt.present, tool) {
					r.Found, r.Path = true, filepath.Join(bin, tool)
				}
				want = append(want, r)
			}
			if got := nixToolReports(); !reflect.DeepEqual(got, want) {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}

func writeExec(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestDoctorRowChoice(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "brief.md"), "x")
	wf := filepath.Join(dir, "wf.toml")
	writeFile(t, wf, `
[metadata]
spec_version = "0.1.0"
name = "d"

[agents.coder]
lifetime = "step"

[[agents.coder.llm]]
provider = "claude"
model = "claude-opus-5-5"

[[agents.coder.llm]]
provider = "codex"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "coder" }
brief = "brief.md"
`)
	for _, tt := range []struct {
		name, set, fail string
		row             int
		pinned, rows    string
		probed          []string
	}{
		{"row 0 starts", "", "", 0, "claude-opus-5-5", "ok ok", []string{"claude", "codex"}},
		{"a failing row 0 goes on to row 1", "", "claude", 1, "", "FAIL ok", []string{"claude", "codex"}},
		{"--set @coder llm=1 pins another row", "llm=1", "", 1, "", "-:--set @coder llm=1 pins another row ok", []string{"codex"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, err := spec.Load(wf)
			if err != nil {
				t.Fatal(err)
			}
			if tt.set != "" {
				set, err := spec.ParseSet("@coder", tt.set)
				if err == nil {
					err = f.ApplySets(spec.Sets{"@coder": set})
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			var probed []string
			rc := rowChecker{done: map[string]rowResult{}, probe: func(_ context.Context, _ *namedUse, row spec.LLM) rowResult {
				probed = append(probed, row.Provider)
				if row.Provider == tt.fail {
					return rowResult{command: []string{row.Provider}, err: errors.New("model not offered")}
				}
				return rowResult{command: []string{row.Provider}}
			}}
			uses := rc.named(context.Background(), f)
			s := namedReports(uses)[0]
			if !s.OK || s.LLM == nil || *s.LLM != tt.row || s.Pinned != tt.pinned {
				t.Errorf("step %+v", s)
			}
			a := namedAgentReports(uses)[0]
			var rows []string
			for _, l := range a.LLM {
				switch {
				case !l.Checked:
					rows = append(rows, "-:"+l.Note)
				case !*l.OK:
					rows = append(rows, "FAIL")
				default:
					rows = append(rows, "ok")
				}
			}
			if got := strings.Join(rows, " "); got != tt.rows || !a.OK || a.Row == nil || *a.Row != tt.row {
				t.Errorf("agent %+v, rows %s", a, got)
			}
			if !slices.Equal(probed, tt.probed) {
				t.Errorf("probed %v, want %v", probed, tt.probed)
			}
		})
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
