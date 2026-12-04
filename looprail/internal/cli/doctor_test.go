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

// agentStep is an agent step, named name, that runs the named agent of the
// same name.
func agentStep(name string) string {
	return fmt.Sprintf("\n[[step.%s]]\nkind = \"agent\"\ndescription = \"Runs %s.\"\nagent = { name = %q }\nbrief = \"brief.md\"\n", name, name, name)
}

func TestDoctor(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	good := agentVector(t, "-models", "small,big")
	child := writeChild(t, t.TempDir(), `
[metadata]
spec_version = "1.0.0"
name = "child"

[inputs.static]
slug = { description = "The slug.", schema = { type = "string" } }
`+agentStep("fix")+namedAgent("fix", good, "big"))
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(fmt.Sprintf(`
[metadata]
spec_version = "1.0.0"
name = "d"

[inputs.static]
issue = { description = "The issue.", schema = { type = "integer" } }
`+agentStep("code")+`
[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = { name = "review" }
brief = "brief.md"
accept = "ok"

[[step.run]]
kind = "looprail"
description = "Runs run."
looprail = %q
`, child)+namedAgent("code", good, "big")+namedAgent("review", good, "big")), 0o644)
	code, out, errOut := doctor(t, wf)
	for _, want := range []string{"ok    code: agent code llm[0]: harness ", "ok    review: agent review llm[0]: harness ", "ok    run/fix: agent fix llm[0]: harness ", ", model big"} {
		if code != 0 || !strings.Contains(out, want) {
			t.Fatalf("exit %d, no %q\n%s\n%s", code, want, out, errOut)
		}
	}
}

func TestDoctorFails(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "")
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "brief.md"), []byte("x"), 0o644)
	wf := filepath.Join(dir, "wf.toml")
	os.WriteFile(wf, []byte(`
[metadata]
spec_version = "1.0.0"
name = "d"
`+agentStep("code")+agentStep("ok")+agentStep("missing")+`
[[step.file]]
kind = "decision-model"
description = "Runs file."
decision-model = { name = "triage" }
state = "s"

[step.file.questions.ok]
type = "yes-no"

[[decision-models.triage.llm]]
provider = "typesafe"
model = "jev-latest"
`+namedAgent("code", agentVector(t, "-models", "small,big"), "huge")+namedAgent("ok", agentVector(t), "")+namedAgent("missing", `["looprail-no-such-harness"]`, "")), 0o644)
	code, out, _ := doctor(t, wf)
	for _, want := range []string{
		"FAIL  code: agent code: agent code: no llm row started: llm[0]: ",
		"model huge is not offered; the harness offers small, big",
		"ok    ok: agent ok llm[0]: harness ",
		"(its default model)",
		"FAIL  missing: agent missing: agent missing: no llm row started: llm[0]: looprail-no-such-harness: starting looprail-no-such-harness",
		"FAIL  file: no llm row has its key: TYPESAFE_API_KEY not set",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor output has no %q:\n%s", want, out)
		}
	}
	if code != 1 {
		t.Errorf("exit %d", code)
	}

	os.WriteFile(wf, []byte("[metadata]\nspec_version = \"1.0.0\"\nname = \"d\"\n[[step.x]]\nkind = \"agent\"\ndescription = \"Runs x.\"\n"), 0o644)
	if code, _, errOut := doctor(t, wf); code != 2 || !strings.Contains(errOut, "step.x.agent: an agent step needs agent") {
		t.Errorf("invalid file: exit %d, %s", code, errOut)
	}
}

// A decision model pinned with --set @<name> llm=<row> is checked on that row
// alone.
func TestDoctorChecksThePinnedDecisionRow(t *testing.T) {
	t.Setenv("TYPESAFE_API_KEY", "")
	t.Setenv("GEMINI_API_KEY", "set")
	wf := filepath.Join(t.TempDir(), "wf.toml")
	os.WriteFile(wf, []byte(`
[metadata]
spec_version = "1.1.0"
name = "d"

[[step.file]]
kind = "decision-model"
description = "Runs file."
decision-model = { name = "triage" }
state = "s"

[step.file.questions.ok]
type = "yes-no"

[[decision-models.triage.llm]]
provider = "typesafe"
model = "jev-latest"

[[decision-models.triage.llm]]
provider = "google"
model = "gemini-decision-1"
`), 0o644)
	for _, tt := range []struct {
		pin  string
		code int
		want string
	}{
		{"", 0, "ok    file: "},
		{"llm=1", 0, "ok    file: "},
		{"llm=0", 1, "FAIL  file: no llm row has its key: TYPESAFE_API_KEY not set"},
	} {
		args := []string{"doctor", wf}
		if tt.pin != "" {
			args = []string{"doctor", "--set", "@triage", tt.pin, wf}
		}
		var out, errOut bytes.Buffer
		code := Run(context.Background(), args, nil, &out, &errOut)
		if code != tt.code || !strings.Contains(out.String(), tt.want) {
			t.Errorf("%q: exit %d, no %q\n%s%s", tt.pin, code, tt.want, out.String(), errOut.String())
		}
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
spec_version = "1.0.0"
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
spec_version = "1.0.0"
name = "d"

[[step.code]]
kind = "agent"
description = "Runs code."
agent = { name = "code" }
brief = "brief.md"

[[step.review]]
kind = "agent-gate"
description = "Runs review."
agent = { name = "review" }
brief = "brief.md"
accept = "ok"
`+namedAgent("code", `["claude-agent-acp"]`, "looprail-no-such-model")+namedAgent("review", `["claude-agent-acp"]`, "sonnet")), 0o644)
	code, out, errOut := doctor(t, wf)
	if code != 1 || !strings.Contains(out, "FAIL  code: agent code: agent code: no llm row started: llm[0]: claude-agent-acp: ") || !strings.Contains(out, "ok    review: agent review llm[0]: harness claude-agent-acp, model sonnet") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	t.Logf("%s", out)
}
