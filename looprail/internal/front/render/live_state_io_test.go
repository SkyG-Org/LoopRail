package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// stateIOScenario draws the live page of fixture with scripts, as liveFile
// does, and runs it in headless Chromium at a phone's size, the 820px of a
// small laptop and a desktop's, with query in its address.
func stateIOScenario(t *testing.T, fixture, query string, scripts ...string) {
	t.Helper()
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	file := liveFile(t, fixture, scripts...)
	dir := filepath.Dir(file)
	for _, size := range []string{"390,844", "820,1000", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			browse(t, browser, filepath.Join(dir, "profile-"+size), size, "file://"+file+query)
		})
	}
}

// In and out has a State part for a looprail that declares state: what
// each run of a step saw at its start and changed, an item of a for_each
// step, a start state whose file is gone, the part following the run, and
// a looprail step and its item with the state of their runs and Open in
// State, as testdata/live-state-io.js checks on state.toml.
func TestLiveStateIO(t *testing.T) {
	stateIOScenario(t, "state.toml", "", "live-state-run.js", "live-state-io.js")
}

// An agent step that changes state shows what it saw and changed as a
// shell step does: fix of state.toml, made an agent step by ?agent.
func TestLiveStateIOOfAnAgentStep(t *testing.T) {
	stateIOScenario(t, "state.toml", "?agent", "live-state-run.js", "live-state-io.js")
}

// A looprail with no state, running none that has, shows no State part.
func TestLiveStateIOOfALooprailWithNone(t *testing.T) {
	stateIOScenario(t, "ship.toml", "", "live-state-io.js")
}

// Every rule of live-state-io.css names one of the pieces live-state-io.js
// draws, so a page whose run keeps no state shows none of its styles.
func TestLiveStateIOStylesOnlyItsPieces(t *testing.T) {
	css, err := os.ReadFile("assets/css/live-state-io.css")
	if err != nil {
		t.Fatal(err)
	}
	text := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(string(css), "")
	rules := regexp.MustCompile(`([^{}]+)\{[^{}]*\}`).FindAllStringSubmatch(text, -1)
	if len(rules) == 0 {
		t.Fatal("live-state-io.css holds no rule")
	}
	for _, r := range rules {
		for sel := range strings.SplitSeq(r[1], ",") {
			if sel = strings.TrimSpace(sel); !strings.HasPrefix(sel, ".lio-st-") {
				t.Errorf("live-state-io.css styles %q, which is none of its pieces", sel)
			}
		}
	}
}
