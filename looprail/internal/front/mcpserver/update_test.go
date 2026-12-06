package mcpserver

import (
	"strings"
	"testing"
)

// The line shows once a session, but every answer asks for it, so a stale
// cache is checked again after the line was shown.
func TestTheUpdateLineShowsOnceASession(t *testing.T) {
	line := ""
	asked := 0
	h := &handlers{o: Options{UpdateNotice: func() string {
		asked++
		return line
	}}}
	answer := func() *StatusOutput {
		return &StatusOutput{Runs: []RunOutput{{ID: "r1", State: "running"}}, Next: "Call it."}
	}

	current := answer()
	h.showUpdate(current)
	if current.Update != "" {
		t.Fatalf("a current build got a line: %q", current.Update)
	}
	line = "looprail 2026.12.3 is out, and this is 2026.12.2+e67c989."
	outdated := answer()
	h.showUpdate(outdated)
	if outdated.Update != line || !strings.Contains(blocks(outdated.result(""))[0], `"update": "looprail 2026.12.3 is out`) {
		t.Fatalf("got %q, want %q", outdated.Update, line)
	}
	for range 2 {
		again := answer()
		h.showUpdate(again)
		if again.Update != "" {
			t.Errorf("the line showed twice in a session: %q", again.Update)
		}
	}
	if asked != 4 {
		t.Errorf("asked for the line %d times in 4 answers", asked)
	}
	(&handlers{}).showUpdate(answer())
}
