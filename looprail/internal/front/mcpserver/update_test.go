package mcpserver

import (
	"strings"
	"testing"
)

func TestTheUpdateLineShowsOnceASession(t *testing.T) {
	line := ""
	var refreshed []bool
	h := &handlers{o: Options{UpdateNotice: func(refresh bool) string {
		refreshed = append(refreshed, refresh)
		return line
	}}}
	answer := func() *StatusOutput {
		return &StatusOutput{Runs: []RunOutput{{ID: "r1", State: "running"}}, Next: "Call it."}
	}

	current := answer()
	h.showUpdate(current, true)
	if current.Update != "" {
		t.Fatalf("a current build got a line: %q", current.Update)
	}
	line = "looprail 2026.12.3 is out, and this is 2026.12.2+e67c989."
	outdated := answer()
	h.showUpdate(outdated, false)
	if outdated.Update != line || !strings.Contains(blocks(outdated.result(""))[0], `"update": "looprail 2026.12.3 is out`) {
		t.Fatalf("got %q, want %q", outdated.Update, line)
	}
	again := answer()
	h.showUpdate(again, true)
	if again.Update != "" {
		t.Errorf("the line showed twice in a session: %q", again.Update)
	}
	if len(refreshed) != 2 || !refreshed[0] || refreshed[1] {
		t.Errorf("refresh passed as %v", refreshed)
	}
	(&handlers{}).showUpdate(answer(), true)
}
