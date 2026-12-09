package mcpserver

import (
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

// goldenStatus is a run with every part a full status shows, at fixed
// times, so its full status never changes unless the format does.
func goldenStatus() supervisor.Status {
	at := func(m int) *time.Time {
		t := time.Date(2026, 11, 2, 10, m, 0, 0, time.UTC)
		return &t
	}
	exit, accepted := 1, true
	return supervisor.Status{
		ID: "release-3f9a01c2", Looprail: "release", Dir: "/p/.looprail/runs/release-3f9a01c2", State: supervisor.NeedsInput,
		Title: "Ship 1.4", Note: "found when the server started", Started: *at(0), LastEvent: at(9), Exit: &exit,
		Steps: []supervisor.Step{
			{Name: "plan", Status: "passed", Started: at(0), Finished: at(2), Model: "sonnet", Accepted: &accepted, Tokens: &supervisor.Tokens{In: 1200, Out: 300}},
			{Name: "code", Status: "passed", Started: at(2), Finished: at(7), Brief: "/p/briefs/code.md", Input: "brief code.md", Output: "a|b",
				Changes: &engine.Changes{Added: 4, Removed: 1, FilesEdited: 1, FilesRead: 3}, Files: &engine.Files{Read: []string{"a.go"}, Edited: []string{"a.go"}, Commands: []string{"go test ./..."}}},
			{Name: "test", Status: "failed", Started: at(7), Finished: at(8), Error: "exit 1\nmore", OperatorNote: "flaky"},
			{Name: "ship", Status: "pending"},
		},
		Changes: &engine.Changes{Added: 4, Removed: 1, FilesEdited: 1, FilesRead: 3},
		Outputs: map[string]any{"version": "1.4.0"},
		Operator: &supervisor.Operator{State: "running", Note: "watching the tests", Status: &engine.StatusUpdate{Posted: *at(8), Headline: "The tests fail on a fixture",
			Detail: "The test step failed twice on the same missing file.", Worries: []string{"the fixture may be gone for good"}, Confidence: "medium",
			ETA: &engine.ETA{From: *at(12), To: *at(20), Basis: "2 steps left, each about 4 min"}}},
		Pending: []supervisor.Request{{ID: "q1", Kind: supervisor.KindQuestion, Step: "test", Choices: []string{engine.ActionRetry, engine.ActionSkip, engine.ActionStop},
			Failure: &engine.Failure{Error: "exit 1", Summary: "a test failed", Output: "FAIL TestLogin\n", Log: "/p/.looprail/runs/release-3f9a01c2/logs/0003"}},
			// A human step's typed question, with its options under groups
			// and one selected.
			{ID: "q2", Kind: supervisor.KindQuestion, Step: "ship", Ask: "Which tickets next?", QuestionKind: engine.QuestionMultiChoice,
				Options: []engine.Option{{ID: "none", Label: "None of them"}, {ID: "1412", Label: "Fix login", Group: "Worth doing", Selected: true},
					{ID: "1398", Group: "Worth doing"}, {ID: "1300", Group: "Later"}},
				Default: []any{"1412"}}},
		Limited: []string{"code"},
		Errors:  []string{"a warning"},
		Output:  []string{"\x1b[1mbuilding\x1b[0m", "[session/create] sessionId=1 x", "done"},
	}
}
