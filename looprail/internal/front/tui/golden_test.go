package tui

import (
	"flag"
	"os"
	"testing"
)

// updating says the test runs with -update, the flag teatest registers for
// its goldens, which rewrites scriptGolden too.
func updating() bool {
	f := flag.Lookup("update")
	return f != nil && f.Value.String() == "true"
}

// scriptRun is the recorded run of front/parity/testdata whose script
// step count ran on its runtime jq, and scriptGolden the detail of that
// step it keeps.
const (
	scriptRun    = "../parity/testdata/script"
	scriptGolden = "testdata/script-detail.golden"
)

// The detail of a script step names its runtime and follows its log, as a
// shell step's its command.
func TestTheDetailOfAScriptStepKeepsItsGolden(t *testing.T) {
	r := replayRunFolder(t, scriptRun, "tally", "$ jq -c -f", "j", "enter")
	got := r.shows("detail")
	if updating() {
		if err := os.WriteFile(scriptGolden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(scriptGolden)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("the detail of count differs from %s; run with -update and check the diff:\n%s", scriptGolden, got)
	}
}
