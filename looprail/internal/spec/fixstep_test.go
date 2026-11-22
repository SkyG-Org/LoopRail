package spec

import (
	"reflect"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

func TestAFixStepRunsInTheFailedStepsFolderAndEnv(t *testing.T) {
	cwd, err := tmpl.Parse("{{ inputs.dir }}")
	if err != nil {
		t.Fatal(err)
	}
	failed := &Step{Name: "code", Kind: KindAgent, Cwd: "{{ inputs.dir }}", CwdT: cwd, Env: map[string]string{"CI": "1"}, EnvRefs: []string{"TOKEN"}}
	s, err := FixStep("fix-1", KindShell, "Copies it.", []string{"echo {{ not a ref }}"}, "", failed, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.CwdT, cwd) || s.Env["CI"] != "1" || !reflect.DeepEqual(s.EnvRefs, []string{"TOKEN"}) || s.Name != "fix-1" {
		t.Errorf("fix step %+v", s)
	}
	s.Env["CI"] = "2"
	if failed.Env["CI"] != "1" {
		t.Error("the fix step shares the failed step's env")
	}
	if line, err := s.Commands[0].Shell(nil); err != nil || line != "echo {{ not a ref }}" || s.Run[0] != line {
		t.Errorf("command %q, %v", line, err)
	}
	agent := &Agent{Command: []string{"x"}}
	s, err = FixStep("fix-2", KindAgent, "Adds it.", nil, "Add {{ it }}.", failed, agent, nil)
	if err != nil {
		t.Fatal(err)
	}
	if brief, err := s.BriefT.Plain(nil); err != nil || brief != "Add {{ it }}." || s.Agent != agent {
		t.Errorf("brief %q, %v, agent %+v", brief, err, s.Agent)
	}
}

func TestAFixStepNeedsWhatItsKindRuns(t *testing.T) {
	failed := &Step{Name: "ci", Kind: KindShell}
	for _, c := range []struct {
		kind, brief string
		commands    []string
		agent       *Agent
		want        string
	}{
		{kind: KindShell, want: "no command"},
		{kind: KindAgent, agent: &Agent{Command: []string{"x"}}, want: "no brief"},
		{kind: KindAgent, brief: "b", want: "no agent"},
		{kind: KindHuman, want: "a shell or an agent step"},
	} {
		if _, err := FixStep("fix-1", c.kind, "", c.commands, c.brief, failed, c.agent, nil); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v, want %q", c.kind, err, c.want)
		}
	}
}
