package mcpserver

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// goldenNow is the moment the goldens are read at, a day after the
// recorded runs, so a step that still runs at its stop has run as long in
// each.
var goldenNow = time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC)

// goldens are the folder of the goldens, one file a recorded run.
const goldens = "testdata/runs"

// recordedNames are the recorded runs of front/parity/testdata, by the
// names of their folders.
func recordedNames(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(parityData)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(parityData, e.Name(), rundir.EventsFile)); err == nil {
			out = append(out, e.Name())
		}
	}
	if len(out) < 3 {
		t.Fatalf("%s holds %d recorded runs, want at least 3", parityData, len(out))
	}
	return out
}

// goldenStop is the recorded run fixture of front/parity/testdata,
// replayed through the model the server follows to its first stop: while
// its first question waits, or at its end. Its server facts, its version
// and the times the server read it are fixed, so its answers change only
// when their format, or the recording, does.
func goldenStop(t *testing.T, fixture string) runView {
	t.Helper()
	lines := eventLines(t, filepath.Join(parityData, fixture))
	stop := stops(t, lines)[0]
	dir := t.TempDir()
	var b strings.Builder
	live := true
	for _, l := range lines[:stop] {
		b.Write(l)
		b.WriteByte('\n')
		if ev, err := events.Decode(l); err == nil && ev.Name == "done" {
			live = false
		}
	}
	if err := os.WriteFile(filepath.Join(dir, rundir.EventsFile), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	started := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	rv, err := startTracker(t, newFakeRuns(Facts{ID: fixture, Dir: dir, Events: dir, Started: started, Live: live})).one(fixture)
	if err != nil {
		t.Fatal(err)
	}
	rv.facts.Dir, rv.facts.Events = "/p/.looprail/runs/"+fixture, "/p/.looprail/runs/"+fixture
	last := goldenNow.Add(-time.Hour)
	rv.lastEvent, rv.posted, rv.updated, rv.version = &last, last, last, 7
	return rv
}

// goldenParts are the tools whose answers each golden keeps, and the part
// of the run each reads.
var goldenParts = map[string]runRef{
	"get_looprail_design": {part: partDesign}, "get_looprail_steps": {part: partSteps}, "get_looprail_requests": {part: partRequests},
	"get_looprail_state": {part: partState}, "get_looprail_operator": {part: partOperator}, "get_looprail_limits": {part: partLimits},
	"get_looprail_inputs": {part: partInputs},
}

// golden is what the golden of a recorded run keeps: the full status and
// the answer of each tool of goldenParts, or its error.
func golden(t *testing.T, rv runView) string {
	t.Helper()
	out := map[string]any{"get_looprail_status": runStatusAt(rv, view{detail: DetailFull}, goldenNow)}
	for tool, ref := range goldenParts {
		v, err := partValue(rv, ref, goldenNow)
		if err != nil {
			v = map[string]string{"error": err.Error()}
		}
		out[tool] = v
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b) + "\n"
}

// Each recorded run of front/parity/testdata, replayed to its first stop,
// keeps the full status and the answers of the tools that read a part of
// it that testdata/runs/<run>.json holds, unless the format changes:
// go test -run TestEachRecordedRunKeepsItsGolden -update rewrites them.
func TestEachRecordedRunKeepsItsGolden(t *testing.T) {
	if *updateGolden {
		if err := os.MkdirAll(goldens, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, fixture := range recordedNames(t) {
		t.Run(fixture, func(t *testing.T) {
			got, file := golden(t, goldenStop(t, fixture)), filepath.Join(goldens, fixture+".json")
			if *updateGolden {
				if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if got != string(want) {
				t.Errorf("the answers of %s changed:\n%s", fixture, got)
			}
		})
	}
}
