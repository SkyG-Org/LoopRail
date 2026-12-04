package mcpserver

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/full-status.json")

func blocks(res *mcp.CallToolResult) []string {
	var out []string
	for _, c := range res.Content {
		out = append(out, c.(*mcp.TextContent).Text)
	}
	return out
}

// noRendering fails when an answer's text renders the status rather than
// carry its data.
func noRendering(t *testing.T, name string, res *mcp.CallToolResult) {
	t.Helper()
	for _, b := range blocks(res) {
		for _, gone := range []string{"## Show the user", "| Step |", "## Waiting on you", "## Details", "## Next", "Tokens spent:"} {
			if strings.Contains(b, gone) {
				t.Errorf("%s renders %q:\n%s", name, gone, b)
			}
		}
	}
}

// The full status is its data, as JSON in the first block, the same as its
// structured content, with the machine line and the cursor in a block of
// their own after it.
func TestFullStatusIsItsData(t *testing.T) {
	st := goldenStatus()
	st.Version = 7
	res, out := runResult(st, view{detail: DetailFull, step: "code"})
	got := blocks(res)
	if *updateGolden {
		if err := os.WriteFile("testdata/full-status.json", []byte(got[0]), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile("testdata/full-status.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != string(want) {
		t.Fatalf("the full status changed:\n%s", got[0])
	}
	if got[0] != asJSON(out) {
		t.Error("the JSON block is not the structured content")
	}
	if got[1] != "looprail-run: release-3f9a01c2 needs_input 2/4\ncursor: 7\n" {
		t.Errorf("trailer %q", got[1])
	}
	noRendering(t, "full", res)
	run := out.Runs[0]
	if *out.Cursor != 7 || run.Line != "looprail-run: release-3f9a01c2 needs_input 2/4" || run.Pending[0].Answer == "" || out.Next != nextStep(st) {
		t.Errorf("structured %+v", out)
	}
	if len(run.Steps) != 4 || run.LastOutput == nil || run.Follow == nil || run.Exit == nil || run.LastEvent == nil || run.Outputs["version"] != "1.4.0" || run.Steps[1].Files == nil {
		t.Errorf("the full status lacks a part: %+v", run)
	}
}

func runningStatus(now time.Time) supervisor.Status {
	began := now.Add(-3*time.Minute - 10*time.Second)
	st := supervisor.Status{ID: "r-1", Looprail: "release", Dir: "/r", State: supervisor.Running, Version: 12, Output: []string{"a line"}}
	for i := range 9 {
		s := supervisor.Step{Name: fmt.Sprintf("s%d", i), Status: "pending"}
		switch {
		case i < 5:
			s.Status = "passed"
		case i == 5:
			s.Name, s.Status, s.Started = "code", "running", &began
		}
		st.Steps = append(st.Steps, s)
	}
	return st
}

// A brief or since answer of a live run gives only the steps that run or
// failed, with the counts, and no whole status; its next polls since the
// cursor with a short wait.
func TestShortAnswersCarryNoWholeStatus(t *testing.T) {
	var cursor uint64 = 9
	st := runningStatus(time.Now())
	for name, v := range map[string]view{"brief": {detail: DetailBrief}, "since": {since: &cursor}} {
		res, out := runResult(st, v)
		noRendering(t, name, res)
		data := blocks(res)[0]
		if strings.Contains(data, "last_output") || strings.Contains(data, `"s0"`) || !strings.Contains(data, `"run_id": "r-1"`) {
			t.Errorf("%s carries the whole status:\n%s", name, data)
		}
		run := out.Runs[0]
		if len(run.Steps) != 1 || run.Steps[0].Name != "code" || run.Steps[0].Elapsed != "3m10s" || run.Done != 5 || run.Total != 9 || run.Operator != nil || run.Follow != nil {
			t.Errorf("%s steps %+v", name, run)
		}
		if want := `get_looprail_status {"run_id":"r-1","since":12,"wait_for":"step","wait_seconds":10}`; !strings.Contains(out.Next, want) {
			t.Errorf("%s next %q lacks %s", name, out.Next, want)
		}
		if blocks(res)[1] != "looprail-run: r-1 running 5/9\ncursor: 12\n" {
			t.Errorf("%s trailer %q", name, blocks(res)[1])
		}
	}
}

func TestNormalStatusLeavesOutTheDetails(t *testing.T) {
	res, out := runResult(goldenStatus(), view{detail: DetailNormal})
	noRendering(t, "normal", res)
	run := out.Runs[0]
	if run.LastOutput != nil || run.Follow != nil || run.Exit != nil || run.LastEvent != nil {
		t.Errorf("normal carries the details: %+v", run)
	}
	if len(run.Steps) != 4 || run.Steps[0].Accepted == nil || run.Operator == nil || run.Tokens == nil || run.Changes == nil || len(run.Pending) != 1 || run.Steps[1].Files != nil {
		t.Errorf("normal lacks a part: %+v", run)
	}
}

func TestBriefGivesEveryStepOnceTheRunEnded(t *testing.T) {
	st := runningStatus(time.Now())
	st.State = supervisor.Passed
	_, out := runResult(st, view{detail: DetailBrief})
	if len(out.Runs[0].Steps) != 9 || !strings.HasPrefix(out.Next, "The run passed. Show the user its steps once more") {
		t.Errorf("brief of an ended run: %d steps, next %q", len(out.Runs[0].Steps), out.Next)
	}
}

func TestSinceListsWhatChanged(t *testing.T) {
	var cursor uint64 = 9
	changes := []supervisor.Delta{
		{What: supervisor.DeltaStep, Name: "code", From: "pending", To: "running"},
		{What: supervisor.DeltaStep, Name: "plan", From: "running", To: "passed"},
		{What: supervisor.DeltaStep, Name: "test", From: "failed", To: "running"},
		{What: supervisor.DeltaRequest, Name: "q1", Kind: supervisor.KindQuestion, Step: "test", To: supervisor.RequestOpen},
		{What: supervisor.DeltaRequest, Name: "inputs", Kind: supervisor.KindInputs, From: supervisor.RequestOpen, To: supervisor.RequestClosed},
		{What: supervisor.DeltaState, From: "running", To: "needs_input"},
	}
	_, out := runResult(runningStatus(time.Now()), view{since: &cursor, changes: changes})
	var texts []string
	for _, c := range out.Changes {
		texts = append(texts, c.Text)
	}
	want := "step code started; step plan passed; step test went from failed to running; question q1 (step test) opened; inputs request was answered or closed; the run went from running to needs_input"
	if got := strings.Join(texts, "; "); got != want || *out.Since != 9 {
		t.Errorf("changes %q", got)
	}
	res, out := runResult(runningStatus(time.Now()), view{since: &cursor})
	if len(out.Changes) != 0 || *out.Since != 9 || strings.Contains(blocks(res)[0], `"changes"`) {
		t.Errorf("since with no change: %+v", out.Changes)
	}
	var expired uint64 = 1
	if _, out := runResult(runningStatus(time.Now()), view{expired: &expired}); *out.Expired != 1 || len(out.Runs[0].Steps) != 9 {
		t.Errorf("an expired cursor: %+v", out)
	}
}

func TestListingGivesEachRunInShort(t *testing.T) {
	now := time.Now()
	var all []supervisor.Status
	for i, state := range []supervisor.State{supervisor.Interrupted, supervisor.Passed, supervisor.Running, supervisor.NeedsInput} {
		st := runningStatus(now)
		st.ID, st.State = fmt.Sprintf("r-%d", i), state
		if state == supervisor.NeedsInput {
			st.Pending = []supervisor.Request{{ID: "q1", Kind: supervisor.KindQuestion}}
		}
		st.Resumable = state == supervisor.Interrupted
		all = append(all, st)
	}
	kept, more, err := filterRuns(all, "", 3)
	if err != nil || more != 1 || len(kept) != 3 || kept[0].ID != "r-1" {
		t.Fatalf("limit 3: %d kept, %d more, %v", len(kept), more, err)
	}
	if live, _, _ := filterRuns(all, "live", 0); len(live) != 2 || live[0].ID != "r-2" {
		t.Errorf("live: %+v", live)
	}
	if passed, _, _ := filterRuns(all, "passed", 0); len(passed) != 1 || passed[0].ID != "r-1" {
		t.Errorf("passed: %+v", passed)
	}
	if _, _, err := filterRuns(all, "done", 0); err == nil {
		t.Error("an unknown state is taken")
	}
	res, out := listResult(all, DetailBrief, 2)
	noRendering(t, "a listing", res)
	got := blocks(res)
	if len(got) != 2 || strings.Count(got[1], MachineLinePrefix) != 4 || strings.Contains(got[1], "cursor:") || len(out.Runs) != 4 || out.More != 2 {
		t.Errorf("blocks %q, structured %d runs, %d more", got, len(out.Runs), out.More)
	}
	for _, r := range out.Runs {
		if len(r.Steps) != 1 || r.Done != 5 || r.LastOutput != nil || r.Tokens != nil {
			t.Errorf("%s is not in short: %+v", r.ID, r)
		}
	}
	if !out.Runs[0].Resumable || out.Runs[3].Pending[0].ID != "q1" {
		t.Errorf("runs %+v", out.Runs)
	}
	if want := `get_looprail_status {"detail":"normal","run_id":"r-3","wait_seconds":0} to see what run r-3 asks`; !strings.Contains(out.Next, want) {
		t.Errorf("next %q", out.Next)
	}
	_, full := listResult(all, DetailFull, 0)
	if r := full.Runs[2]; len(r.Steps) != 9 || r.LastOutput == nil || r.Follow == nil {
		t.Errorf("a full listing: %+v", r)
	}
}
