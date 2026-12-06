package optools

import (
	"context"
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

func TestAFixStepIsCheckedBeforeItIsSaved(t *testing.T) {
	_, noSh := exec.LookPath("sh")
	for _, tc := range []struct {
		name  string
		in    fixStepIn
		want  string
		needs bool
	}{
		{name: "shell run", in: fixStepIn{Kind: "shell", Description: "Copy it.", Run: []string{"cp a b"}, Verify: []string{"test -f b"}}},
		{name: "shell script", in: fixStepIn{Kind: "shell", Description: "Copy it.", Script: "set -e\nif [ ! -f b ]; then\n  cp a b\nfi\n"}},
		{name: "agent", in: fixStepIn{Kind: "agent", Description: "Add the import.", Brief: "Add the import to main.go."}},
		{name: "no description", in: fixStepIn{Kind: "shell", Description: "  ", Run: []string{"true"}}, want: "description is empty"},
		{name: "unknown kind", in: fixStepIn{Kind: "api", Description: "d", Run: []string{"true"}}, want: `kind is shell or agent, not "api"`},
		{name: "shell with nothing to run", in: fixStepIn{Kind: "shell", Description: "d"}, want: "needs run"},
		{name: "shell with run and script", in: fixStepIn{Kind: "shell", Description: "d", Run: []string{"true"}, Script: "true"}, want: "run or script, not both"},
		{name: "shell with a brief", in: fixStepIn{Kind: "shell", Description: "d", Run: []string{"true"}, Brief: "b"}, want: "has no brief"},
		{name: "empty command", in: fixStepIn{Kind: "shell", Description: "d", Run: []string{"true", " "}}, want: "run[1] is empty"},
		{name: "command of several lines", in: fixStepIn{Kind: "shell", Description: "d", Run: []string{"cd x\nmake"}}, want: "run[0] holds several lines"},
		{name: "env reference in run", in: fixStepIn{Kind: "shell", Description: "d", Run: []string{"login {{ env.TOKEN }}"}}, want: "run[0] holds {{ env.NAME }}"},
		{name: "env reference in verify", in: fixStepIn{Kind: "shell", Description: "d", Run: []string{"true"}, Verify: []string{"check {{env.TOKEN}}"}}, want: "verify[0] holds {{ env.NAME }}"},
		{name: "env reference in script", in: fixStepIn{Kind: "shell", Description: "d", Script: "login {{ env.TOKEN }}"}, want: "script holds {{ env.NAME }}"},
		{name: "script that does not parse", in: fixStepIn{Kind: "shell", Description: "d", Script: "if true; then\n  echo x\n"}, want: "script does not parse as sh", needs: true},
		{name: "agent with no brief", in: fixStepIn{Kind: "agent", Description: "d"}, want: "needs a brief"},
		{name: "agent with commands", in: fixStepIn{Kind: "agent", Description: "d", Brief: "b", Run: []string{"true"}}, want: "runs no commands"},
		{name: "agent with verify", in: fixStepIn{Kind: "agent", Description: "d", Brief: "b", Verify: []string{"true"}}, want: "runs no commands"},
		{name: "env reference in brief", in: fixStepIn{Kind: "agent", Description: "d", Brief: "Use {{ env.TOKEN }}."}, want: "brief holds {{ env.NAME }}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.needs && noSh != nil {
				t.Skip("no sh on PATH")
			}
			_, err := fixProposal(context.Background(), tc.in)
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("refused: %v", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Errorf("error %v, want one with %q", err, tc.want)
			}
		})
	}
}

func TestAFixStepKeepsWhatItIsGiven(t *testing.T) {
	p, err := fixProposal(context.Background(), fixStepIn{Kind: " shell ", Description: " Copy it. ", Script: "\ncp a b\n",
		Verify: []string{"test -f b"}, Reverts: " rm b ", Checked: []string{"a exists", " ", "cp is on PATH"}})
	if err != nil {
		t.Fatal(err)
	}
	if p.Kind != operator.ProposalShell || p.Description != "Copy it." || p.Script != "cp a b" || p.Reverts != "rm b" ||
		!slices.Equal(p.Verify, []string{"test -f b"}) || !slices.Equal(p.Checked, []string{"a exists", "cp is on PATH"}) {
		t.Errorf("proposal %+v", p)
	}
}

// respond nudges an investigation that named a cause with no fix step
// once, and takes the next call; it does not nudge a turn with a fix step,
// with no cause to name, or whose failure may run no more fix steps.
func TestRespondNudgesOnceForAFixStep(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)
	folder, _ := operator.Open(f.runDir)
	caused := map[string]any{"what_happened": "The test failed.", "likely_cause": "No fixture.", "how_sure": "high"}

	turn := startTurn(t, f.runDir, operator.TurnInvestigation)
	if msg := c.fails("respond", caused); !strings.Contains(msg, "you named a cause and proposed no fix step") || !strings.Contains(msg, Name("propose.fix_step")) {
		t.Errorf("first respond: %s", msg)
	}
	if entries := journal(t, f.runDir, turn); len(entries) != 0 {
		t.Errorf("the nudge was recorded: %+v", entries)
	}
	c.call("respond", map[string]any{"what_happened": "The test failed.", "likely_cause": "No fixture.", "how_sure": "high", "would_help": "a person must add it"}, nil)
	if entries := journal(t, f.runDir, turn); len(entries) != 1 || entries[0].Response.WouldHelp != "a person must add it" {
		t.Errorf("journal %+v", entries)
	}

	startTurn(t, f.runDir, operator.TurnInvestigation)
	c.call("propose.fix_step", map[string]any{"kind": "shell", "description": "Copy it.", "run": []string{"cp a b"}}, nil)
	c.call("respond", caused, nil)

	startTurn(t, f.runDir, operator.TurnAnswer)
	c.call("respond", caused, nil)

	startTurn(t, f.runDir, operator.TurnInvestigation)
	if msg := c.fails("respond", map[string]any{"what_happened": "It failed.", "how_sure": "low"}); strings.Contains(msg, "proposed no fix step") {
		t.Errorf("respond with no cause was nudged: %s", msg)
	}

	turn = startTurn(t, f.runDir, operator.TurnInvestigation)
	turn.FixesTried = engine.MaxFixSteps
	if err := folder.SetCurrent("", turn); err != nil {
		t.Fatal(err)
	}
	if msg := c.fails("propose.fix_step", map[string]any{"kind": "shell", "description": "Copy it.", "run": []string{"cp a b"}}); !strings.Contains(msg, "already ran 2 fix steps") {
		t.Errorf("a third fix step: %s", msg)
	}
	c.call("respond", caused, nil)
}
