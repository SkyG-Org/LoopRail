package std

import (
	"bytes"
	"encoding/json"
	"reflect"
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
	got := design(designFile(), ".")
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
	got := design(f, ".").Agents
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
	b, err := json.Marshal(design(&spec.File{Name: "bare", Path: "/w/bare.toml"}, "."))
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"event":"design","looprail":"bare","path":"/w/bare.toml","steps":[]}`; string(b) != want {
		t.Errorf("got  %s\nwant %s", b, want)
	}
}
