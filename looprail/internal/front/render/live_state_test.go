package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// liveScenarioWith draws the live page of fixture with each of scripts
// from testdata, as liveFile does, and runs it in headless Chromium at a
// phone's size and a desktop's, as liveScenario does with one.
func liveScenarioWith(t *testing.T, fixture string, scripts ...string) {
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
	for _, size := range []string{"390,844", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			browse(t, browser, filepath.Join(dir, "profile-"+size), size, "file://"+file)
		})
	}
}

// The live page holds the run's state views and looprailState answers
// from them and the design: what each run declares, the tree of the runs,
// what each step does with state, the history of an entry, what a run of
// a step saw at its start, and the pieces the other scripts draw, as
// testdata/live-state.js checks on a run of testdata/looprails/state.toml
// that testdata/live-state-run.js sets.
func TestLiveState(t *testing.T) {
	liveScenarioWith(t, "state.toml", "live-state-run.js", "live-state.js")
}

// A looprail that declares no state has looprailState say so, and the
// page shows nothing of it.
func TestLiveStateOfALooprailWithNone(t *testing.T) {
	liveScenarioWith(t, "ship.toml", "live-state.js")
}

// Every rule of live-state.css names one of the pieces live-state.js
// draws, so a page whose run keeps no state shows none of its styles.
func TestLiveStateStylesOnlyItsPieces(t *testing.T) {
	css, err := os.ReadFile("assets/css/live-state.css")
	if err != nil {
		t.Fatal(err)
	}
	text := regexp.MustCompile(`(?s)/\*.*?\*/`).ReplaceAllString(string(css), "")
	rules := regexp.MustCompile(`([^{}]+)\{[^{}]*\}`).FindAllStringSubmatch(text, -1)
	if len(rules) == 0 {
		t.Fatal("live-state.css holds no rule")
	}
	for _, r := range rules {
		for sel := range strings.SplitSeq(r[1], ",") {
			if sel = strings.TrimSpace(sel); !strings.HasPrefix(sel, ".lst-") {
				t.Errorf("live-state.css styles %q, which is none of its pieces", sel)
			}
		}
	}
}
