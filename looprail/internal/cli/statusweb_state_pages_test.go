package cli

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

// startStates are the start_state of every run a snapshot's step views
// name: of a step, its attempts and their items.
func startStates(snap map[string]any) []string {
	var out []string
	var add func(v map[string]any)
	add = func(v map[string]any) {
		if p, _ := v["start_state"].(string); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
		for _, key := range []string{"attempts", "items"} {
			list, _ := v[key].([]any)
			for _, x := range list {
				if m, ok := x.(map[string]any); ok {
					add(m)
				}
			}
		}
	}
	steps, _ := snap["steps"].([]any)
	for _, s := range steps {
		if m, ok := s.(map[string]any); ok {
			add(m)
		}
	}
	return out
}

// TestStatusWebPageDrawsTheRecordedStateRun serves the recorded state run
// once and loads the page status --web serves for it in a headless
// browser, fed its snapshot and records, once for each of the render
// package's scripts:
//
//   - live-state-io.js, also fed what each run of a step saw at its start
//     as content?of=state gives it, checks the State part of In and out:
//     fix of ticket 415 with its three runs, the third seeing one error and
//     mode deep and setting errors to the empty list, no run of a step of
//     415 seeing other than its first change's before, and ticket and its
//     items with the outputs and state of their runs and Open in State.
//   - live-state-view.js checks that the State view lists the run, its
//     three tickets by their labels and the checks under each, opens on the
//     run, shows the 13 changes of ticket 415's errors in their History,
//     oldest first, and offers the three runs of its checks.
//   - live-state-line.js checks that the Line shows the state chips the run
//     gives plan and ticket, the same kinds on the line of single-ticket
//     opened with Go inside, the pips of the item rows, and the trace of
//     errors of single-ticket, which Clear, the same chip and Esc end.
func TestStatusWebPageDrawsTheRecordedStateRun(t *testing.T) {
	browsertest.Chromium(t)
	r := serveStateRun(t)
	t.Run("pages", func(t *testing.T) {
		t.Run("state io", func(t *testing.T) {
			t.Parallel()
			drawStateIO(t, r.url)
		})
		for _, script := range []string{"live-state-view.js", "live-state-line.js"} {
			t.Run(script, func(t *testing.T) {
				t.Parallel()
				drawStatus(t, r.url, "../front/render/testdata/"+script)
			})
		}
	})
	r.release()
	if code := r.exit(t); code != 0 {
		t.Errorf("status --web exit %d: %s", code, r.stderr.String())
	}
}

// drawStateIO is drawStatus for live-state-io.js, which also needs the
// start state of every run the snapshot names, as window.testStates.
func drawStateIO(t *testing.T, url string) {
	t.Helper()
	snap := snapshotOf(t, url)
	states := map[string]any{}
	for _, p := range startStates(snap) {
		code, got := startStateOf(t, url, p)
		if code != http.StatusOK {
			t.Fatalf("content?of=state of %s: %d %v", p, code, got)
		}
		states[p] = got["state"]
	}
	if len(states) < 10 {
		t.Fatalf("the snapshot names %d start states", len(states))
	}
	records := searchRecords(t, url)
	slices.Reverse(records)
	resp, err := http.Get(url + "expert")
	if err != nil {
		t.Fatal(err)
	}
	page, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("GET the page: %s, %v", resp.Status, err)
	}
	fed, _ := json.Marshal(map[string]any{"snapshot": snap, "records": records})
	held, _ := json.Marshal(states)
	scripts := "<script>window.statusFed = " + string(fed) + "; window.testDesign = window.statusFed.snapshot.design; window.testStates = " + string(held) + ";</script>"
	for _, path := range []string{"../front/render/testdata/live-prelude.js", "../front/render/testdata/live-state-io.js"} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		scripts += "<script>" + string(b) + "</script>"
	}
	tmp, err := os.MkdirTemp("", "lr-state-io-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(tmp) })
	file := filepath.Join(tmp, "status.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+scripts, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	browsertest.Browse(t, 20*time.Second, "1440,1000", "file://"+file)
}
