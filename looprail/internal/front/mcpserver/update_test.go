package mcpserver

import (
	"strings"
	"testing"
)

// Each line shows once a session, but every answer asks for them, so a
// stale cache is checked again after a line was shown.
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
	// A line that comes later, as the install check's does, shows alone in
	// the next answer, and once.
	install := "The looprail install in /work/app is outdated."
	line += "\n" + install
	later := answer()
	h.showUpdate(later)
	if later.Update != install {
		t.Errorf("a later line: got %q, want %q", later.Update, install)
	}
	again := answer()
	h.showUpdate(again)
	if again.Update != "" {
		t.Errorf("the later line showed twice in a session: %q", again.Update)
	}
	(&handlers{}).showUpdate(answer())
}
