package oprun

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// An ended run's ask and reflect load its looprail with the @<agent> sets
// it started with, which only its state.json holds, so a set-only model or
// command reaches the operator's agent. A run an older looprail recorded
// has no sets. A set of an agent the file no longer defines is left out, so
// the operator still opens, and a set the file's agent no longer takes
// names the run.
func TestAnEndedRunsOperatorTakesTheSetsTheRunStartedWith(t *testing.T) {
	model, command, row := "big", []string{"my-acp", "--fast"}, 3
	for _, tc := range []struct {
		name string
		sets spec.Sets
		err  string
	}{
		{"with sets", spec.Sets{"@ops": {Model: &model, Command: command}}, ""},
		{"recorded before sets", nil, ""},
		{"an agent edited out", spec.Sets{"@ops": {Model: &model, Command: command}, "@gone": {Model: &model}}, ""},
		{"a set the agent no longer takes", spec.Sets{"@ops": {LLM: &row}}, "applying the sets the run in"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work, dir := t.TempDir(), t.TempDir()
			text := "[metadata]\nspec_version = \"1.0.0\"\nname = \"w\"\n\n[operator]\nagent = { name = \"ops\" }\n\n" +
				"[agents.ops]\nlifetime = \"run\"\n\n[[agents.ops.llm]]\ncommand = [\"claude-agent-acp\"]\n\n" +
				"[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n"
			if err := os.WriteFile(filepath.Join(work, "w.toml"), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(rundir.State{Looprail: "w", File: "w.toml", Project: work, Sets: tc.sets})
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), b, 0o644); err != nil {
				t.Fatal(err)
			}
			_, f, err := runFile(dir)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("runFile: %v, want %q", err, tc.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			set := f.NamedAgents["ops"].Set
			switch {
			case tc.sets == nil && set != nil:
				t.Errorf("a run with no sets set %+v", set)
			case tc.sets != nil && (set == nil || set.Model == nil || *set.Model != model || strings.Join(set.Command, " ") != "my-acp --fast"):
				t.Errorf("the operator's agent has the set %+v", set)
			}
		})
	}
}
