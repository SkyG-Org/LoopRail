package render

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// fixedSleep is a timer with a literal delay, as setTimeout(r, 40).
var fixedSleep = regexp.MustCompile(`setTimeout\([^,]+,\s*[0-9]+\s*\)`)

// The live page's scenarios wait on what a step causes, with until, never
// with a fixed sleep, which fails on a loaded machine and hides a wait that
// waits for nothing. Only testdata/live-prelude.js holds timers with a
// literal delay: until's poll and the requestAnimationFrame stub.
func TestLiveScenariosUseNoFixedSleep(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("testdata", "live-*.js"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 2 {
		t.Fatalf("found %d live scenarios in testdata", len(files))
	}
	for _, f := range files {
		if filepath.Base(f) == "live-prelude.js" {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, at := range fixedSleep.FindAllIndex(src, -1) {
			line := 1 + strings.Count(string(src[:at[0]]), "\n")
			t.Errorf("%s:%d: %s is a fixed sleep; wait with until on what the step causes", f, line, src[at[0]:at[1]])
		}
	}
}

// A wait step that waits shows the condition it waits on and its facts on
// the Line view and in its details, with its settings; only a wait on
// until.signal offers Release… and Fail…, which ask first and say what
// became of the signal, as testdata/live-wait.js checks on
// testdata/looprails/waits.toml.
func TestLiveWaits(t *testing.T) {
	browserTest(t)
	liveScenario(t, "waits.toml", "live-wait.js")
}
