package std

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func designFile() *spec.File {
	coder := func() *spec.NamedAgent {
		return &spec.NamedAgent{Lifetime: "run", LLM: []*spec.LLM{{Provider: "claude-agent-acp", Model: "opus"}}}
	}
	child := &spec.File{Name: "review", Description: "Reviews one part.", Path: "/w/review.toml", Dir: "/w",
		NamedAgents: map[string]*spec.NamedAgent{"coder": coder()}, Limits: map[string]int{"shell": 3},
		Steps: []*spec.Step{
			{Name: "check", Kind: spec.KindAgentGate, Description: "Checks it.", OnFail: "fix", Brief: "briefs/check.md",
				Agent: &spec.Agent{Name: "coder"}, BriefText: "Check {{ inputs.part }}."},
			{Name: "fix", Kind: spec.KindAgent, Description: "Fixes it.", Needs: []string{"check"}, Brief: "/b/fix.md"},
		}}
	return &spec.File{Name: "change", Description: "Changes it.", Path: "/w/change.toml", Dir: "/w",
		NamedAgents: map[string]*spec.NamedAgent{"coder": coder()}, Limits: map[string]int{"agent.claude-agent-acp": 2},
		Steps: []*spec.Step{
			{Name: "code", Kind: spec.KindShell, Description: "Writes it."},
			{Name: "review", Kind: spec.KindLooprail, Description: "Reviews it.", Needs: []string{"code"},
				ForEach: "{{ steps.code.outputs.parts }}", Child: child},
		}}
}

func TestTheDesignListsTheStepsOfTheLooprailsItRuns(t *testing.T) {
	got := Design(designFile(), ".")
	want := events.Design{Event: "design", Looprail: "change", Description: "Changes it.", Path: "/w/change.toml",
		Steps: []events.DesignStep{
			{Step: "code", Kind: spec.KindShell, Description: "Writes it."},
			{Step: "review", Kind: spec.KindLooprail, Description: "Reviews it.", Needs: []string{"code"}, ForEach: "{{ steps.code.outputs.parts }}",
				Runs: &events.DesignRuns{Looprail: "review", Description: "Reviews one part.", Path: "/w/review.toml"}},
			{Step: "review/check", Kind: spec.KindAgentGate, Description: "Checks it.", OnFail: "review/fix", Brief: "/w/briefs/check.md", Agents: []string{"coder"}},
			{Step: "review/fix", Kind: spec.KindAgent, Description: "Fixes it.", Needs: []string{"review/check"}, Brief: "/b/fix.md"},
		},
		Agents: []events.DesignAgent{{Name: "coder", Lifetime: "run", LLM: []events.DesignLLM{{Provider: "claude-agent-acp", Model: "opus"}},
			Files: []string{"/w/change.toml", "/w/review.toml"}}},
		Limits: map[string]int{"agent.claude-agent-acp": 2, "shell": 3},
	}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		t.Errorf("got  %s\nwant %s", g, w)
	}
}

func TestAnAgentDefinedDifferentlyIsListedTwice(t *testing.T) {
	f := designFile()
	f.Steps[1].Child.NamedAgents["coder"].Lifetime = "step"
	got := Design(f, ".").Agents
	if len(got) != 2 || got[0].Lifetime != "run" || got[1].Lifetime != "step" || len(got[1].Files) != 1 || got[1].Files[0] != "/w/review.toml" {
		t.Errorf("agents %+v", got)
	}
}

// Begin sends one design line, which names briefs and holds none of their
// text.
func TestBeginSendsTheDesign(t *testing.T) {
	var out bytes.Buffer
	s := New(strings.NewReader(""), &out)
	if err := s.Begin(designFile(), "."); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out.String(), "\n"); n != 1 {
		t.Fatalf("%d lines: %s", n, out.String())
	}
	if strings.Contains(out.String(), "Check {{ inputs.part }}") {
		t.Errorf("the design holds a brief's text: %s", out.String())
	}
	line, err := events.Decode(out.Bytes())
	if err != nil || line.Name != "design" {
		t.Fatalf("decoded %+v, %v", line, err)
	}
}

func TestADesignWithNothingOptionalLeavesItOut(t *testing.T) {
	b, err := json.Marshal(Design(&spec.File{Name: "bare", Path: "/w/bare.toml"}, "."))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"event":"design","looprail":"bare","path":"/w/bare.toml","steps":[]}`; string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}

// loadFiles writes each file to a new folder and loads the first, and the
// looprails it runs, from that folder.
func loadFiles(t *testing.T, files ...[2]string) *spec.File {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f[0]), []byte(f[1]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	f, err := spec.Load(filepath.Join(dir, files[0][0]))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	return f
}

const stateMain = `[metadata]
spec_version = "0.5.0"
name = "main"

[state.passes]
type = "int"
description = "How many passes ran."

[state.mode]
type = "enum"
description = "How hard to look."
values = ["quick", "deep"]
default = "quick"

[[step.go]]
kind = "shell"
description = "Goes."
when = "{{ state.mode == 'deep' }}"
run = ["sh x.sh {{ state.passes }} {{ state.passes }}"]

[[step.clean]]
kind = "shell-gate"
description = "Passes once nothing is left."
needs = ["go"]
run = ["test \"$(jq '.errors | length' $LOOPRAIL_STATE)\" = 0"]
accept_exit = [0]
on_fail = "go"
max_loops = 2

[[step.child]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"
needs = ["clean"]
`

const stateChild = `[metadata]
spec_version = "0.5.0"
name = "child"

[state.errors]
type = "list"
description = "The errors not yet fixed."
items = { message = { type = "string", description = "What is wrong." }, file = { type = "string" } }

[[step.checks]]
kind = "shell"
description = "Checks."
run = ["echo 'errors=[]' >> $LOOPRAIL_STATE_UPDATES"]

[step.checks.outputs]
failures = { type = "list", description = "The failures." }

[[step.fix]]
kind = "shell"
description = "Fixes one."
needs = ["checks"]
for_each = "{{ steps.checks.outputs.failures }}"
run = ["fix {{ steps.checks.outputs.failures }}"]

[[step.grand]]
kind = "looprail"
description = "Runs the grandchild."
looprail = "grand.toml"
needs = ["fix"]

[outputs.open]
description = "The errors still open."
from = "{{ state.errors }}"

[outputs.failures]
description = "The failures."
from = "{{ steps.checks.outputs.failures }}"
`

const stateGrand = `[metadata]
spec_version = "0.5.0"
name = "grand"

[state.count]
type = "int"
description = "How many."
default = 3

[[step.tally]]
kind = "shell"
description = "Counts."
run = ["echo {{ state.count }}"]

[outputs.count]
description = "The count."
from = "{{ state.count }}"
`

func TestTheDesignCarriesTheStateAndWhatStepsTakeOfIt(t *testing.T) {
	f := loadFiles(t, [2]string{"main.toml", stateMain}, [2]string{"child.toml", stateChild}, [2]string{"grand.toml", stateGrand})
	d := Design(f, f.Dir)
	want := []events.DesignState{
		{Name: "passes", Type: "int", Description: "How many passes ran."},
		{Name: "mode", Type: "enum", Description: "How hard to look.", Default: "quick", Values: []string{"quick", "deep"}},
	}
	if !reflect.DeepEqual(d.State, want) {
		t.Errorf("state %+v", d.State)
	}
	steps := map[string]events.DesignStep{}
	for _, s := range d.Steps {
		steps[s.Step] = s
	}
	if got := steps["go"].State; !slices.Equal(got, []string{"passes", "mode"}) {
		t.Errorf("go reads %q", got)
	}
	if steps["go"].StateFile || !steps["clean"].StateFile || steps["child/checks"].StateFile {
		t.Errorf("state_file go %v, clean %v, child/checks %v", steps["go"].StateFile, steps["clean"].StateFile, steps["child/checks"].StateFile)
	}
	if got := steps["child/fix"].Takes; !reflect.DeepEqual(got, []events.DesignTake{{Step: "child/checks", Output: "failures"}}) {
		t.Errorf("child/fix takes %+v", got)
	}
	if steps["go"].Takes != nil || steps["child/checks"].State != nil {
		t.Errorf("go takes %+v, child/checks reads %q", steps["go"].Takes, steps["child/checks"].State)
	}
	runs := steps["child"].Runs
	wantChild := []events.DesignState{{Name: "errors", Type: "list", Description: "The errors not yet fixed.",
		Items: []events.DesignItem{{Name: "file", Type: "string"}, {Name: "message", Type: "string", Description: "What is wrong."}}}}
	if !reflect.DeepEqual(runs.State, wantChild) || !reflect.DeepEqual(runs.StateOutputs, map[string]string{"open": "errors"}) {
		t.Errorf("child runs %+v", runs)
	}
	grand := steps["child/grand"].Runs
	if !reflect.DeepEqual(grand.State, []events.DesignState{{Name: "count", Type: "int", Description: "How many.", Default: int64(3)}}) ||
		!reflect.DeepEqual(grand.StateOutputs, map[string]string{"count": "count"}) {
		t.Errorf("grand runs %+v", grand)
	}
	if got := steps["child/grand/tally"].State; !slices.Equal(got, []string{"count"}) {
		t.Errorf("child/grand/tally reads %q", got)
	}
}

func TestOnlyTheStateFileItselfSetsStateFile(t *testing.T) {
	for run, want := range map[string]bool{
		"jq . $LOOPRAIL_STATE":                  true,
		"jq . ${LOOPRAIL_STATE}":                true,
		"cat $LOOPRAIL_STATE":                   true,
		`jq . "$LOOPRAIL_STATE"`:                true,
		"echo a=1 >> $LOOPRAIL_STATE_UPDATES":   false,
		"echo a=1 >> ${LOOPRAIL_STATE_UPDATES}": false,
		"echo $LOOPRAIL_STATEFUL":               false,
	} {
		if got := readsStateFile(&spec.Step{Kind: spec.KindShell, Run: []string{"true", run}}); got != want {
			t.Errorf("%s: state_file %v", run, got)
		}
	}
	if readsStateFile(&spec.Step{Kind: spec.KindAgent, Run: []string{"cat $LOOPRAIL_STATE"}}) {
		t.Error("an agent step reads the state file")
	}
}

// A file with no [state], running a looprail with none, has the design it
// had before the design carried the state.
func TestADesignWithNoStateIsAsBefore(t *testing.T) {
	const main = `[metadata]
spec_version = "0.5.0"
name = "main"

[inputs.static]
part = { type = "string", description = "The part." }

[[step.plan]]
kind = "shell"
description = "Plans."
run = ["plan {{ inputs.part }}"]

[[step.each]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"
needs = ["plan"]
`
	const child = `[metadata]
spec_version = "0.5.0"
name = "child"

[[step.check]]
kind = "shell-gate"
description = "Checks."
run = ["check"]
accept_exit = [0]
`
	f := loadFiles(t, [2]string{"main.toml", main}, [2]string{"child.toml", child})
	b, err := json.Marshal(Design(f, f.Dir))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"event":"design","looprail":"main","path":"` + f.Path + `","steps":[` +
		`{"step":"plan","kind":"shell","description":"Plans."},` +
		`{"step":"each","kind":"looprail","description":"Runs the child.","needs":["plan"],` +
		`"runs":{"looprail":"child","path":"` + filepath.Join(f.Dir, "child.toml") + `"}},` +
		`{"step":"each/check","kind":"shell-gate","description":"Checks."}]}`
	if string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}
