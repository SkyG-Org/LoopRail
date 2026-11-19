package cli

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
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
