package optools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/operator"
)

func init() {
	toolCalls["operator.request_command"] = struct {
		defaults, most []map[string]any
		reads          bool
	}{defaults: []map[string]any{{"command": strings.Repeat("c", 100<<10), "why": "w"}}}
	toolCalls["operator.command_result"] = struct {
		defaults, most []map[string]any
		reads          bool
	}{defaults: []map[string]any{{"n": 1}}}
}

// TestRequestCommandOnlyAsks asks for a command in an investigation and
// finds it recorded as asked, in the folder it names, journalled for the
// run's process and never run; a note turn and a fourth command a turn
// are refused.
func TestRequestCommandOnlyAsks(t *testing.T) {
	f := newFixture(t)
	c := connect(t, f.runDir)
	startTurn(t, f.runDir, operator.TurnNote)
	if msg := c.fails("operator.request_command", map[string]any{"command": "true", "why": "w"}); !strings.Contains(msg, "investigation") {
		t.Errorf("a note turn asked: %s", msg)
	}
	turn := startTurn(t, f.runDir, operator.TurnInvestigation)
	var out commandOut
	c.call("operator.request_command", map[string]any{"command": "touch ran", "cwd": "src", "why": "to see"}, &out)
	if out.N != 1 {
		t.Fatalf("asked %+v", out)
	}
	folder, err := operator.Open(f.runDir)
	if err != nil {
		t.Fatal(err)
	}
	cmd, err := folder.ReadCommand(1)
	if err != nil || cmd.State != operator.CommandAsked || cmd.Cwd != filepath.Join(f.project, "src") || cmd.Turn != turn.N {
		t.Errorf("the record %+v, %v", cmd, err)
	}
	if entries := journal(t, f.runDir, turn); len(entries) != 1 || entries[0].Command == nil || entries[0].Command.N != 1 {
		t.Errorf("journal %+v", entries)
	}
	if _, err := os.Stat(filepath.Join(f.project, "src", "ran")); err == nil {
		t.Error("the command ran")
	}
	var res commandResultOut
	c.call("operator.command_result", map[string]any{"n": 1}, &res)
	if res.Outcome != "waiting for a person's answer" || res.Output != nil {
		t.Errorf("the result %+v", res)
	}
	c.call("operator.request_command", map[string]any{"command": "true", "why": "w"}, nil)
	c.call("operator.request_command", map[string]any{"command": "true", "why": "w"}, nil)
	if msg := c.fails("operator.request_command", map[string]any{"command": "true", "why": "w"}); !strings.Contains(msg, "3 commands") {
		t.Errorf("a fourth command: %s", msg)
	}
	if msg := c.fails("operator.request_command", map[string]any{"command": "true", "cwd": "nowhere", "why": "w"}); !strings.Contains(msg, "cwd") {
		t.Errorf("a missing folder: %s", msg)
	}
}
