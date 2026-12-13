package notify

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

var update = flag.Bool("update", false, "rewrite the golden lists of the recorded runs")

// recordings are the runs the front ends' parity tests recorded.
const recordings = "../front/parity/testdata"

// TestRecordedRuns feeds each recorded run through the classifier, with the
// default events and with every event, and compares what it raises with
// testdata/recorded/<run>.txt. It pins the order the runs send their
// events in, which the hold of a failed step relies on. -update rewrites
// the lists.
func TestRecordedRuns(t *testing.T) {
	runs, err := filepath.Glob(filepath.Join(recordings, "*", "events.jsonl"))
	if err != nil || len(runs) == 0 {
		t.Fatalf("no recorded runs in %s: %v", recordings, err)
	}
	for _, path := range runs {
		name := filepath.Base(filepath.Dir(path))
		t.Run(name, func(t *testing.T) {
			var b strings.Builder
			for _, set := range []struct {
				name   string
				events []string
			}{{"default", DefaultEvents()}, {"all", Keys()}} {
				fmt.Fprintf(&b, "# %s\n", set.name)
				for _, line := range recorded(t, path, set.events) {
					fmt.Fprintln(&b, line)
				}
			}
			golden := filepath.Join("testdata", "recorded", name+".txt")
			if *update {
				if err := os.MkdirAll(filepath.Dir(golden), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(golden, []byte(b.String()), 0o644); err != nil {
					t.Fatal(err)
				}
				return
			}
			want, err := os.ReadFile(golden)
			if err != nil {
				t.Fatalf("%v; run the test with -update", err)
			}
			if b.String() != string(want) {
				t.Errorf("%s raises\n%s\nwant\n%s", name, b.String(), want)
			}
		})
	}
}

// recorded is what the run at path raises, a line each: the outcome and,
// for a notification, its summary.
func recorded(t *testing.T, path string, keys []string) []string {
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	st := NewState(Settings{Events: keys, Started: StartedStd}, "", time.Time{})
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		line, err := events.Decode(sc.Bytes())
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		notes := Classify(line, st)
		for i, word := range outcome(notes) {
			if n := notes[i]; n.Key != "" {
				word += "  " + n.Summary()
			}
			out = append(out, word)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
