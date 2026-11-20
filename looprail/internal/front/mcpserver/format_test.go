package mcpserver

import (
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/supervisor"
)

func TestStatusShowsTheStepTable(t *testing.T) {
	start := time.Now().Add(-3 * time.Minute)
	var b strings.Builder
	writeStepTable(&b, []supervisor.Step{
		{Name: "code", Status: "running", Started: &start, Model: "claude-agent-acp opus", Brief: "/w/briefs/code.md", Input: "brief code.md", Output: "a|b", Tokens: &supervisor.Tokens{In: 120400, Out: 6100, Context: 38200}},
		{Name: "fix", Status: "passed", Tokens: &supervisor.Tokens{In: 900, Out: 50}},
		{Name: "ship", Status: "pending"},
	}, time.Now())
	got := b.String()
	for _, want := range []string{"| Step | Status | Elapsed | Model | Tokens | Brief | Input | Output |", "3m00s", "claude-agent-acp opus",
		"| 120.4k in / 6.1k out, 38.2k context |", "| 900 in / 50 out |", "[code.md](file:///w/briefs/code.md)", `a\|b`, "| ship | pending | - | - | - | - | - | - |",
		"Tokens spent: 121.3k in / 6.2k out, 38.2k context"} {
		if !strings.Contains(got, want) {
			t.Errorf("table lacks %q:\n%s", want, got)
		}
	}
}

func TestLastOutputDropsColourAndHarnessNoise(t *testing.T) {
	got := readableOutput([]string{
		"looprail: run folder /r",
		"[session/create] sessionId=690c phase=settings durationMs=16 totalMs=17",
		"[session/query] sessionId=690c resume=none apiType=native baseUrl=native",
		`time=2026-11-11T16:44:53.387-05:00 level=INFO msg="connection closed" cause="peer connection closed"`,
		`time=2026-11-11T16:44:53.387-05:00 level=ERROR msg="write failed"`,
		"\x1b[1;36m==> docs\x1b[0m",
		"\x1b[1;32mok\x1b[0m",
	})
	want := []string{"looprail: run folder /r", `time=2026-11-11T16:44:53.387-05:00 level=ERROR msg="write failed"`, "==> docs", "ok"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestStatusGivesTheViewCommands(t *testing.T) {
	var b strings.Builder
	writeStatus(&b, supervisor.Status{ID: "code-1", State: supervisor.Running, Dir: "/p/.looprail/runs/code-1"})
	got := b.String()
	for _, want := range []string{"looprail status --watch '/p/.looprail/runs/code-1'", "looprail status --web '/p/.looprail/runs/code-1'"} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}
}

func TestStatusForAStepListsItsFilesAndCommands(t *testing.T) {
	files := &engine.Files{Read: []string{"a.go", "b.go"}, ReadDropped: 3, Edited: []string{"a.go"}, Commands: []string{"go test ./..."}}
	st := supervisor.Status{ID: "code-1", State: supervisor.Running, Dir: "/p/.looprail/runs/code-1", Steps: []supervisor.Step{
		{Name: "code", Status: "running", Changes: &engine.Changes{Added: 2, FilesEdited: 1, FilesRead: 5}, Files: files},
		{Name: "review", Status: "passed", Files: files},
	}}
	res := stepStatusResult(st, "code")
	got := res.Content[0].(*mcp.TextContent).Text
	for _, want := range []string{"Step code: running, changes +2 -0, 1 file edited, 5 files read.", "Files read (5):\n- a.go\n- b.go\n- … and 3 more not listed\n",
		"Files edited (1):\n- a.go\n", "Commands run (1):\n- go test ./...\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}
	if j := res.Content[1].(*mcp.TextContent).Text; strings.Count(j, `"files"`) != 1 {
		t.Errorf("the JSON carries the files of more than the named step:\n%s", j)
	}
	plain := statusResult(st)
	if strings.Contains(plain.Content[0].(*mcp.TextContent).Text, "Files read") || strings.Contains(plain.Content[1].(*mcp.TextContent).Text, `"files"`) {
		t.Error("a status for no step lists files")
	}
}

func TestStatusShowsAFailureWithItsChoicesAndReply(t *testing.T) {
	var b strings.Builder
	writeRequest(&b, "code-1", supervisor.Request{ID: "q1", Kind: supervisor.KindQuestion, Step: "gate",
		Choices: []string{engine.ActionRetry, engine.ActionSkip, engine.ActionStop, engine.ActionFeedback, engine.ActionAsk},
		Failure: &engine.Failure{Error: "rejected", Summary: "could not generate summary", Reply: "The fixture is missing.\n", Log: "/runs/x/logs/0001/gate~1"}})
	got := b.String()
	for _, want := range []string{"step gate failed", "  Explanation: could not generate summary\n", "  The agent replied:\n    The fixture is missing.\n",
		"  Log folder: /runs/x/logs/0001/gate~1\n",
		"  Choices: retry, skip, stop, feedback, ask\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("status lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "nvestigat") {
		t.Errorf("status offers investigate:\n%s", got)
	}
}
