package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
)

// stateRunDir is the run folder of one run of looprail-dev demo state,
// recorded in /tmp/state-run: the ship-tickets run, whose three tickets
// each run single-ticket and, under it, checks, and ticket 415 goes round
// fix and clean three times.
const stateRunDir = "testdata/state-run"

// stateRun is status --web serving a copy of the recorded state run. Its
// page holds the whole run and stays up until release, or the test's end.
type stateRun struct {
	*statusWebRun
	// dir is the copy of the run folder.
	dir     string
	release func()
}

// serveStateRun copies the recorded state run to a temp folder and serves
// status --web on it.
func serveStateRun(t *testing.T) *stateRun {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "state-run")
	if err := os.CopyFS(dir, os.DirFS(stateRunDir)); err != nil {
		t.Fatal(err)
	}
	return serveRun(t, dir)
}

// serveRun serves status --web on the run folder dir, a run that ended,
// until release or the test's end.
func serveRun(t *testing.T, dir string) *stateRun {
	t.Helper()
	hold := make(chan struct{})
	var once sync.Once
	release := func() { once.Do(func() { close(hold) }) }
	r := startStatusWeb(t, hold, dir)
	// Registered after startStatusWeb's, so it runs first: the page lets
	// go before status --web is stopped.
	t.Cleanup(release)
	return &stateRun{statusWebRun: r, dir: dir, release: release}
}

// statesOf are a snapshot's state views by key.
func statesOf(t *testing.T, snap map[string]any) map[string]map[string]any {
	t.Helper()
	out := map[string]map[string]any{}
	states, _ := snap["states"].([]any)
	for _, s := range states {
		v := s.(map[string]any)
		key, _ := v["key"].(string)
		if _, ok := out[key]; ok {
			t.Errorf("two state views of %q", key)
		}
		out[key] = v
	}
	return out
}

// entryChanges is how often the state view v's entry name changed.
func entryChanges(v map[string]any, name string) any {
	e, _ := v["entries"].(map[string]any)[name].(map[string]any)
	return e["changes"]
}

// startStateOf is what content?of=state answers for path.
func startStateOf(t *testing.T, page, path string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(page + "content?of=state&path=" + url.QueryEscape(path))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var r map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, r
}

func TestStatusWebShowsEachRunsStateOfTheRecordedRun(t *testing.T) {
	r := serveStateRun(t)
	snap := snapshotOf(t, r.url)
	states := statesOf(t, snap)
	keys := slices.Sorted(maps.Keys(states))
	want := []string{"", "ticket@1[0]/", "ticket@1[0]/checks@1/", "ticket@1[1]/", "ticket@1[1]/checks@1/", "ticket@1[1]/checks@2/",
		"ticket@1[1]/checks@3/", "ticket@1[2]/", "ticket@1[2]/checks@1/", "ticket@1[2]/checks@2/"}
	if !slices.Equal(keys, want) {
		t.Fatalf("state views %q, want %q", keys, want)
	}
	for i, key := range []string{"ticket@1[0]/", "ticket@1[1]/", "ticket@1[2]/"} {
		if p := states[key]["prefix"]; p != fmt.Sprintf("ticket[%d]/", i) {
			t.Errorf("%s's prefix %v", key, p)
		}
	}
	root := states[""]
	if root["prefix"] != "" || root["values"].(map[string]any)["phase"] != "done" || entryChanges(root, "open_tickets") != float64(6) {
		t.Errorf("the run's own state %v", root)
	}
	if got := entryChanges(states["ticket@1[1]/"], "errors"); got != float64(13) {
		t.Errorf("ticket 415's errors changed %v times, want 13", got)
	}

	steps := snapshotSteps(snap)
	for n := 1; n <= 3; n++ {
		key := fmt.Sprintf("ticket@1[1]/checks@%d/", n)
		v := states[key]
		if v["prefix"] != "ticket[1]/checks/" || entryChanges(v, "checked") != float64(2) {
			t.Errorf("%s %v, want its own two changes of checked under ticket[1]/checks/", key, v)
		}
		lint := lintOf(steps, key+"lint")
		if lint == nil {
			t.Fatalf("no step view of %slint", key)
		}
		code, got := startStateOf(t, r.url, lint["start_state"].(string))
		if want := map[string]any{"state": map[string]any{"checked": float64(0), "failures": []any{}}}; code != http.StatusOK || !reflect.DeepEqual(got, want) {
			t.Errorf("%slint started from %d %v, want the defaults", key, code, got)
		}
	}
	for _, path := range []string{"steps/plan/1/state.json", "state.json", "events.jsonl"} {
		if code, got := startStateOf(t, r.url, path); code != http.StatusNotFound || got["error"] == nil {
			t.Errorf("%s: %d %v, want a 404 with an error", path, code, got)
		}
	}
}

// lintOf is the step view whose loop path is loopPath: of the latest loop,
// named by its step and carrying the loop path, or of an earlier one, named
// by it.
func lintOf(steps map[string]map[string]any, loopPath string) map[string]any {
	for name, s := range steps {
		if name == loopPath || s["loop_path"] == loopPath {
			return s
		}
	}
	return nil
}

const continuedState = `[metadata]
spec_version = "1.0.0"
name = "count"

[state.n]
description = "A count."
schema = { type = "integer" }

[[step.count]]
kind = "shell"
description = "Counts twice."
run = ["echo n=1 >> $LOOPRAIL_STATE_UPDATES", "echo n=2 >> $LOOPRAIL_STATE_UPDATES"]

[[step.gate]]
kind = "shell-gate"
description = "Passes once ok is there."
needs = ["count"]
run = ["test -f %s"]
accept_exit = [0]

[[step.after]]
kind = "shell"
description = "Counts once more."
needs = ["gate"]
run = ["N={{ state.n }}; echo n=$((N + 1)) >> $LOOPRAIL_STATE_UPDATES"]
`

// stateEvents are the state events among the lines out holds.
func stateEvents(t *testing.T, out []byte) []map[string]any {
	t.Helper()
	var evs []map[string]any
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 64<<10), 4<<20)
	for sc.Scan() {
		var m map[string]any
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatalf("%s: %v", sc.Text(), err)
		}
		if m["event"] == "state" {
			evs = append(evs, m)
		}
	}
	return evs
}

func TestStatusWebShowsAContinuedRunsStateAsTheLiveRunDid(t *testing.T) {
	ok := filepath.Join(t.TempDir(), "ok")
	wf := writeLooprail(t, fmt.Sprintf(continuedState, ok))
	dir := filepath.Join(t.TempDir(), "run")
	var first, second, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"run", "--std", "--dir", dir, wf}, strings.NewReader(""), &first, &stderr); code != 1 {
		t.Fatalf("the first session's exit %d, want 1: %s", code, stderr.String())
	}
	if err := os.WriteFile(ok, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code := Run(context.Background(), []string{"run", "--std", "--continue", "--dir", dir, wf}, strings.NewReader(""), &second, &stderr); code != 0 {
		t.Fatalf("the continued session's exit %d: %s", code, stderr.String())
	}
	live := append(stateEvents(t, first.Bytes()), stateEvents(t, second.Bytes())...)
	changes := 0
	for _, ev := range live {
		if ev["change"] != nil {
			changes++
		}
	}
	if len(live) != 5 || changes != 3 {
		t.Fatalf("the live run's state events %v, want a start and the changes of each session", live)
	}

	r := serveRun(t, dir)
	root := statesOf(t, snapshotOf(t, r.url))[""]
	if root["changes"] != float64(changes) || !reflect.DeepEqual(root["values"], live[len(live)-1]["values"]) {
		t.Errorf("the continued run's state %v, want %d changes and the values %v", root, changes, live[len(live)-1]["values"])
	}
	n, _ := root["entries"].(map[string]any)["n"].(map[string]any)
	if n["changes"] != float64(3) || !reflect.DeepEqual(n["writers"], []any{"count", "after"}) {
		t.Errorf("the entry n %v, want 3 changes by count and after", n)
	}
	r.release()
	if code := r.exit(t); code != 0 {
		t.Errorf("status --web exit %d: %s", code, r.stderr.String())
	}
}

func TestContentGivesTheStateAnAgentStepStartedWith(t *testing.T) {
	wf := writeLooprail(t, fmt.Sprintf(`[metadata]
spec_version = "1.0.0"
name = "agent-state"

[state.n]
description = "A count."
schema = { type = "integer" }

[[step.count]]
kind = "shell"
description = "Counts."
run = ["echo n=4 >> $LOOPRAIL_STATE_UPDATES"]

[[step.code]]
kind = "agent"
description = "Codes."
needs = ["count"]
agent = { name = "coder" }
brief = "brief.md"

[step.code.outputs]
message = { description = "The message.", schema = { type = "string" } }
%s`, namedAgent("coder", agentVector(t, "-models", "m1", "-reply", `{"message":"done"}`), "m1")))
	writeBrief(t, filepath.Join(filepath.Dir(wf), "brief.md"), "Code it.\n")
	dir := filepath.Join(t.TempDir(), "run")
	var stderr bytes.Buffer
	if code := Run(context.Background(), []string{"run", "--std", "--dir", dir, wf}, strings.NewReader(""), io.Discard, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	r := serveRun(t, dir)
	code := snapshotSteps(snapshotOf(t, r.url))["code"]
	path, _ := code["start_state"].(string)
	if path == "" {
		t.Fatalf("the agent step's view %v names no start_state", code)
	}
	if status, got := startStateOf(t, r.url, path); status != http.StatusOK || !reflect.DeepEqual(got, map[string]any{"state": map[string]any{"n": float64(4)}}) {
		t.Errorf("the agent step started from %d %v, want n 4", status, got)
	}
}
