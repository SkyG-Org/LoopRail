package mcpserver

import (
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestTheUpdateLineShowsOnceASession(t *testing.T) {
	line := ""
	var refreshed []bool
	h := &handlers{o: Options{UpdateNotice: func(refresh bool) string {
		refreshed = append(refreshed, refresh)
		return line
	}}}
	answer := func() *mcp.CallToolResult {
		return text("## Show the user\nRun r1 (demo) is running.\n", "{}", "LOOPRAIL r1 running 0/1\n")
	}
	first := func(res *mcp.CallToolResult) string { return res.Content[0].(*mcp.TextContent).Text }

	current := answer()
	h.showUpdate(current, true)
	if first(current) != first(answer()) {
		t.Fatalf("a current build got a line: %q", first(current))
	}
	empty := text("The server owns no runs.\n")
	line = "looprail 2026.12.3 is out, and this is 2026.12.2+e67c989."
	h.showUpdate(empty, false)
	if strings.Contains(first(empty), line) {
		t.Fatalf("an answer with no Show the user got the line: %q", first(empty))
	}
	outdated := answer()
	h.showUpdate(outdated, false)
	if want := "## Show the user\n" + line + "\nRun r1 (demo) is running.\n"; first(outdated) != want {
		t.Fatalf("got %q, want %q", first(outdated), want)
	}
	again := answer()
	h.showUpdate(again, true)
	if first(again) != first(answer()) {
		t.Errorf("the line showed twice in a session: %q", first(again))
	}
	if len(refreshed) != 2 || !refreshed[0] || refreshed[1] {
		t.Errorf("refresh passed as %v", refreshed)
	}
	(&handlers{}).showUpdate(answer(), true)
}
