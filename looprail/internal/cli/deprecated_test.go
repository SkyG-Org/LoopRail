package cli

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const deprecatedWarning = "looprail: warning: step.hello.run is deprecated since 0.1.0 (LRP-0007); use a script\n"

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
	if code != 0 || out != wf+" is valid\n" || errOut != deprecatedWarning {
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
spec_version = "1.0.0"
name = "parent"

[inputs.static]
who = { description = "Who to greet.", schema = { type = "string" } }

[[step.greet]]
kind = "looprail"
description = "Greets them."
looprail = "child.toml"
`)
	code, out, errOut := runCLI(t, "validate", "parent.toml")
	if code != 0 || out != "parent.toml is valid\n" || errOut != "looprail: warning: child.toml: "+strings.TrimPrefix(deprecatedWarning, "looprail: warning: ") {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
}

// inlineOperatorLooprail sets an inline agent on a disabled operator, which
// spec 1.0.0 no longer loads.
const inlineOperatorLooprail = `
[metadata]
spec_version = "1.0.0"
name = "inline"

[[step.hello]]
kind = "shell"
description = "Greets them."
run = ["echo hello"]

[operator]
enabled = false
agent = { command = ["x"], model = "m" }
`

const (
	inlineRemoved   = "operator.agent.command: command is no longer a field; spec 1.0.0 removed inline agents (LRP-0031); name a named agent, as the migration guide to 1.0.0 says\n"
	providerRemoved = "agents.local.llm[0].provider: \"ollama\" is no longer a provider; spec 1.0.0 runs ACP harnesses only (LRP-0031); use goose, a [harnesses.<name>] of the file, or set command\n"
	endpointRemoved = "agents.local.llm[0].endpoint: endpoint is no longer a field; spec 1.0.0 runs ACP harnesses only (LRP-0031), and a harness takes none\n"
)

const removedProviderLooprail = `
[metadata]
spec_version = "1.0.0"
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
`

// Nothing is deprecated at 1.0.0: what 0.9.0 and 0.10.0 deprecated, an inline
// agent and a backend looprail called itself, no longer loads, so validate,
// doctor and run refuse it instead of warning.
func TestValidateRefusesAnInlineAgent(t *testing.T) {
	wf := writeLooprail(t, inlineOperatorLooprail)
	code, out, errOut := runCLI(t, "validate", wf)
	if code != 2 || out != "" || !strings.Contains(errOut, "looprail: "+wf+" is not valid:\n") || !strings.Contains(errOut, inlineRemoved) || strings.Contains(errOut, "warning") {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
}

func TestValidateRefusesARemovedProvider(t *testing.T) {
	wf := writeLooprail(t, removedProviderLooprail)
	writeFile(t, filepath.Join(filepath.Dir(wf), "brief.md"), "Say hello.")
	code, out, errOut := runCLI(t, "validate", wf)
	if code != 2 || out != "" || !strings.Contains(errOut, providerRemoved) || !strings.Contains(errOut, endpointRemoved) || strings.Contains(errOut, "warning") {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
}

func TestDoctorRefusesAnInlineAgentAndTheProjectGivesNoWarning(t *testing.T) {
	wf := writeLooprail(t, inlineOperatorLooprail)
	if code, out, errOut := doctor(t, wf); code != 2 || out != "" || !strings.Contains(errOut, inlineRemoved) {
		t.Errorf("exit %d, out %q, err %q", code, out, errOut)
	}
	project := t.TempDir()
	writeFile(t, filepath.Join(project, ".agents", "looprails", "inline.toml"), inlineOperatorLooprail)
	if got := projectWarnings(project); len(got) != 0 {
		t.Errorf("a looprail that does not load warns of %q", got)
	}
}

func TestRunRefusesAnInlineAgent(t *testing.T) {
	wf := writeLooprail(t, inlineOperatorLooprail)
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}")
	if code := s.exit(); code != 2 {
		t.Fatalf("exit %d\nstderr: %s", code, s.stderr)
	}
	if got := s.stderr.String(); !strings.Contains(got, inlineRemoved) {
		t.Errorf("stderr %q, want it to hold %q", got, inlineRemoved)
	}
}
