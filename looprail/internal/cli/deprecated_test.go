package cli

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const deprecatedWarning = "warning: step.hello.run is deprecated since 0.1.0 (LRP-0007); use a script\n"

func deprecateRun(t *testing.T) {
	t.Helper()
	table := spec.DeprecatedTable
	t.Cleanup(func() { spec.DeprecatedTable = table })
	spec.DeprecatedTable = maps.Clone(table)
	spec.DeprecatedTable["step.run"] = spec.Deprecated{Version: "0.1.0", LRP: 7, Use: "a script"}
}

func TestValidateWarnsOfDeprecatedFields(t *testing.T) {
	deprecateRun(t)
	wf := writeLooprail(t, goodLooprail)
	code, out, errOut := runCLI(t, "validate", wf)
	if code != 0 || out != wf+" is valid\n"+deprecatedWarning || errOut != "" {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
	code, out, errOut = runCLI(t, "validate", "--json", wf)
	if code != 0 || strings.Contains(out, "warning") || errOut != deprecatedWarning {
		t.Errorf("--json: exit %d, out %q, err %q", code, out, errOut)
	}
}

func TestValidateWithNoDeprecatedFieldsIsUnchanged(t *testing.T) {
	wf := writeLooprail(t, goodLooprail)
	if code, out, errOut := runCLI(t, "validate", wf); code != 0 || out != wf+" is valid\n" || errOut != "" {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
}

func TestDoctorListsDeprecatedFieldsWithoutFailing(t *testing.T) {
	deprecateRun(t)
	wf := writeLooprail(t, goodLooprail)
	code, out, errOut := doctor(t, wf)
	if code != 0 || !strings.HasSuffix(out, deprecatedWarning) {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
}

func TestDoctorWarnsOfTheProjectsLooprails(t *testing.T) {
	deprecateRun(t)
	project := t.TempDir()
	good := filepath.Join(project, ".agents", "looprails", "good.toml")
	writeFile(t, good, goodLooprail)
	writeFile(t, filepath.Join(project, ".agents", "looprails", "bad.toml"), "name = \"bad\"\n")
	got := projectWarnings(project)
	want := []string{good + ": step.hello.run is deprecated since 0.1.0 (LRP-0007); use a script"}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestValidateWarnsOfTheLooprailsItRuns(t *testing.T) {
	deprecateRun(t)
	project := t.TempDir()
	t.Chdir(project)
	writeFile(t, "child.toml", goodLooprail)
	writeFile(t, "parent.toml", `
[metadata]
spec_version = "0.1.0"
name = "parent"

[inputs.static]
who = { type = "string", description = "Who to greet." }

[[step.greet]]
kind = "looprail"
description = "Greets them."
looprail = "child.toml"
`)
	code, out, _ := runCLI(t, "validate", "parent.toml")
	if code != 0 || out != "parent.toml is valid\nwarning: child.toml: "+strings.TrimPrefix(deprecatedWarning, "warning: ") {
		t.Errorf("exit %d, out %q", code, out)
	}
}

// inlineOperatorLooprail sets an inline agent on a disabled operator, which
// loads and runs with nothing to start.
const inlineOperatorLooprail = `
[metadata]
spec_version = "0.3.0"
name = "inline"

[[step.hello]]
kind = "shell"
description = "Greets them."
run = ["echo hello"]

[operator]
enabled = false
agent = { command = ["x"], model = "m" }
`

const inlineWarnings = "warning: operator.agent.command is deprecated since 0.9.0 (LRP-0030); use a row of the named agent's llm\n" +
	"warning: operator.agent.model is deprecated since 0.9.0 (LRP-0030); use `model` on a row of the named agent's llm\n"

func TestValidateWarnsOfAnInlineAgentAndExitsZero(t *testing.T) {
	wf := writeLooprail(t, inlineOperatorLooprail)
	code, out, errOut := runCLI(t, "validate", wf)
	if code != 0 || out != wf+" is valid\n"+inlineWarnings || errOut != "" {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
}

func TestValidateWarnsOfANonACPProvider(t *testing.T) {
	wf := writeLooprail(t, `
[metadata]
spec_version = "0.1.0"
name = "local"

[agents.local]
lifetime = "step"

[[agents.local.llm]]
provider = "ollama"
model = "gemma4"
endpoint = "http://127.0.0.1:11434/v1"

[[step.hello]]
kind = "agent"
description = "Says hello."
agent = { name = "local" }
brief = "brief.md"
`)
	writeFile(t, filepath.Join(filepath.Dir(wf), "brief.md"), "Say hello.")
	code, out, errOut := runCLI(t, "validate", wf)
	want := wf + " is valid\n" +
		"warning: agents.local.llm[0].provider \"ollama\" is deprecated since 0.10.0 (LRP-0035); use an ACP harness: pi or goose, or a [harnesses.<name>] table\n" +
		"warning: agents.local.llm[0].endpoint is deprecated since 0.10.0 (LRP-0035); use an ACP harness, which takes no endpoint\n"
	if code != 0 || out != want || errOut != "" {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
}

func TestDoctorWarnsOfAnInlineAgentWithoutFailing(t *testing.T) {
	project := t.TempDir()
	writeFile(t, filepath.Join(project, ".agents", "looprails", "inline.toml"), inlineOperatorLooprail)
	got := projectWarnings(project)
	path := filepath.Join(project, ".agents", "looprails", "inline.toml")
	var want []string
	for line := range strings.Lines(strings.ReplaceAll(inlineWarnings, "warning: ", "")) {
		want = append(want, path+": "+strings.TrimSuffix(line, "\n"))
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestRunWarnsOfAnInlineAgentAndRuns(t *testing.T) {
	wf := writeLooprail(t, inlineOperatorLooprail)
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}")
	if code := s.exit(); code != 0 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if got := s.stderr.String(); !strings.Contains(got, inlineWarnings) {
		t.Errorf("stderr %q, want it to hold %q", got, inlineWarnings)
	}
}

func TestDoctorOfAFileListsInlineAgentWarningsAndExitsZero(t *testing.T) {
	wf := writeLooprail(t, inlineOperatorLooprail)
	code, out, errOut := doctor(t, wf)
	if code != 0 || !strings.HasSuffix(out, inlineWarnings) {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
}
