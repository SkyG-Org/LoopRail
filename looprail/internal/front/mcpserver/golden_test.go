package mcpserver

import (
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

// goldenRun is a run with every part a full status shows, at fixed
// times, so its full status never changes unless the format does.
func goldenRun() runView {
	at := func(m int) *time.Time {
		t := time.Date(2026, 11, 2, 10, m, 0, 0, time.UTC)
		return &t
	}
	f := supervisor.Run{ID: "release-3f9a01c2", Dir: "/p/.looprail/runs/release-3f9a01c2", Note: "found when the server started", Started: *at(0),
		Exit: ptr(1), Errors: []string{"a warning"}, Output: []string{"\x1b[1mbuilding\x1b[0m", "[session/create] sessionId=1 x", "done"}}
	failure := question("q1", "test")
	failure.Choices = []string{"retry", "skip", "stop"}
	failure.Failure = &events.Failure{Error: "exit 1", Summary: "a test failed", Output: "FAIL TestLogin\n", Log: "/p/.looprail/runs/release-3f9a01c2/logs/0003"}
	// A human step's typed question, with its options under groups and one
	// selected.
	pick := question("q2", "ship")
	pick.Ask, pick.QuestionKind, pick.Default = "Which tickets next?", "multi_choice", []any{"1412"}
	pick.Options = []events.Option{{ID: "none", Label: "None of them"}, {ID: "1412", Label: "Fix login", Group: "Worth doing", Selected: true},
		{ID: "1398", Group: "Worth doing"}, {ID: "1300", Group: "Later"}}
	m := &model.Run{State: events.RunRunning, Session: 1, Title: "Ship 1.4", TitleBy: events.TitleByPerson, Design: &events.Design{Looprail: "release"},
		Inputs: map[string]map[string]any{"": {"version": "1.4.0"}}, Controls: true, Logs: "logs", Checkpoint: "checkpoint.json",
		States:  []*model.State{{Session: 1, Values: map[string]any{"tickets": []any{"1412"}}, Changes: 2}},
		Earlier: []*model.Step{{Name: "fix@1/check", Path: "fix/check", LoopPath: "fix@1/check", Status: "failed", Started: at(3), Finished: at(4), Error: "exit 2"}},
		Steps: []*model.Step{
			{Name: "plan", Path: "plan", Status: "passed", Started: at(0), Finished: at(2), Model: "sonnet", Accepted: ptr(true), Tokens: &events.Tokens{In: 1200, Out: 300}},
			{Name: "code", Path: "code", Status: "passed", Outcome: "limited", Started: at(2), Finished: at(7), Brief: "/p/briefs/code.md", Input: "brief code.md", Output: "a|b",
				Changes: &events.Changes{Added: 4, Removed: 1, FilesEdited: 1, FilesRead: 3}, Files: &events.Files{Read: []string{"a.go"}, Edited: []string{"a.go"}, Commands: []string{"go test ./..."}},
				Log: "logs/0002/code~1"},
			{Name: "test", Path: "test", Status: "failed", Started: at(7), Finished: at(8), Error: "exit 1\nmore", Note: "flaky"},
			{Name: "ship", Path: "ship", Status: "pending"},
		},
		Changes: &events.Changes{Added: 4, Removed: 1, FilesEdited: 1, FilesRead: 3},
		Outputs: map[string]any{"version": "1.4.0"},
		Operator: &model.Operator{State: "running", Note: "watching the tests", Status: &events.Operator{Kind: "status", Headline: "The tests fail on a fixture",
			Detail: "The test step failed twice on the same missing file.", Worries: []string{"the fixture may be gone for good"}, Confidence: "medium",
			ETA: &events.ETA{From: *at(12), To: *at(20), Basis: "2 steps left, each about 4 min"}}},
		Requests: []*model.Request{failure, pick},
	}
	rv := fixture(runNeedsInput, f, m)
	rv.lastEvent, rv.posted = at(9), *at(8)
	return rv
}
