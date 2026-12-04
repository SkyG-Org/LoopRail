package lrinfo

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

const checkMain = `[metadata]
spec_version = "1.0.0"
name = "job"
description = "Checks a thing."

[agents.looker]
lifetime = "step"

[[agents.looker.llm]]
command = ["claude-agent-acp"]
model = "sonnet"

[[step.look]]
kind = "agent"
description = "Looks at it."
agent = { name = "looker" }
brief = "briefs/look.md"

[[step.more]]
kind = "looprail"
description = "Runs more."
looprail = "sub.toml"
needs = ["look"]

[[step.say]]
kind = "shell"
description = "Says it."
needs = ["more"]
run = ["echo done"]
`

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCheckListsStepsAndEveryFileARunReads(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{
		"looprail.toml":   checkMain,
		"briefs/look.md":  "Look at it.\n",
		"sub.toml":        "[metadata]\nspec_version = \"1.0.0\"\nname = \"sub\"\n\n[agents.inner]\nlifetime = \"step\"\n\n[[agents.inner.llm]]\ncommand = [\"claude-agent-acp\"]\n\n[[step.inner]]\nkind = \"agent\"\ndescription = \"Inner.\"\nagent = { name = \"inner\" }\nbrief = \"briefs/inner.md\"\n",
		"briefs/inner.md": "Inner.\n",
	})
	c, err := Check(filepath.Join(dir, "looprail.toml"), dir)
	if err != nil {
		t.Fatal(err)
	}
	wantSteps := []Step{
		{Name: "look", Kind: "agent", Description: "Looks at it."},
		{Name: "more", Kind: "looprail", Description: "Runs more.", Looprail: "sub.toml"},
		{Name: "say", Kind: "shell", Description: "Says it."},
	}
	if !reflect.DeepEqual(c.Steps, wantSteps) {
		t.Fatalf("steps = %+v", c.Steps)
	}
	// Reads resolves symlinks, and the temporary folder can sit under one.
	real := spec.Resolved(dir)
	wantReads := []string{filepath.Join(real, "briefs/inner.md"), filepath.Join(real, "briefs/look.md"), filepath.Join(real, "sub.toml")}
	if !reflect.DeepEqual(c.Reads, wantReads) {
		t.Fatalf("reads = %v", c.Reads)
	}
}

func TestCheckRefusesAMissingBriefOrRunFile(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string]string{"looprail.toml": checkMain, "briefs/look.md": "Look.\n"})
	if _, err := Check(filepath.Join(dir, "looprail.toml"), dir); err == nil || !strings.Contains(err.Error(), "sub.toml") {
		t.Fatalf("a missing run file: err = %v", err)
	}
	writeFiles(t, dir, map[string]string{"sub.toml": "[metadata]\nspec_version = \"1.0.0\"\nname = \"sub\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"A.\"\nrun = [\"true\"]\n"})
	os.Remove(filepath.Join(dir, "briefs/look.md"))
	if _, err := Check(filepath.Join(dir, "looprail.toml"), dir); err == nil || !strings.Contains(err.Error(), "brief") {
		t.Fatalf("a missing brief: err = %v", err)
	}
}

func TestOutlineFollowsTheFileWithoutReadingBriefs(t *testing.T) {
	steps, err := Outline([]byte(checkMain))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range steps {
		names = append(names, s.Kind+":"+s.Name)
	}
	if got := strings.Join(names, " "); got != "agent:look looprail:more shell:say" {
		t.Fatalf("outline = %s", got)
	}
	if _, err := Outline([]byte("[[step.a]\n")); err == nil {
		t.Fatal("a file that doesn't parse gave no error")
	}
}
