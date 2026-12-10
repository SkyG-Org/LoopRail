package mcpserver

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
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
	rv := goldenRun()
	rv.version = 7
	res, out := runResult(rv, view{detail: DetailFull, step: "code"})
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
	if *out.Cursor != 7 || run.Line != "looprail-run: release-3f9a01c2 needs_input 2/4" || run.Pending[0].Answer == "" || out.Next != nextStep(rv) {
		t.Errorf("structured %+v", out)
	}
	if len(run.Steps) != 4 || run.LastOutput == nil || run.Follow == nil || run.Exit == nil || run.LastEvent == nil || run.Outputs["version"] != "1.4.0" || run.Steps[1].Files == nil {
		t.Errorf("the full status lacks a part: %+v", run)
	}
}

func runningRun(now time.Time) runView {
	began := now.Add(-3*time.Minute - 10*time.Second)
	m := &model.Run{Design: &events.Design{Looprail: "release"}}
	for i := range 9 {
		s := &model.Step{Name: fmt.Sprintf("s%d", i), Status: "pending"}
		switch {
		case i < 5:
			s.Status = "passed"
		case i == 5:
			s.Name, s.Status, s.Started = "code", "running", &began
		}
		s.Path = s.Name
		m.Steps = append(m.Steps, s)
	}
	rv := fixture(runRunning, supervisor.Run{ID: "r-1", Dir: "/r", Output: []string{"a line"}}, m)
	rv.version = 12
	return rv
}

// A brief or since answer of a live run gives only the steps that run or
// failed, with the counts, and no whole status; its next polls since the
// cursor with a short wait.
func TestShortAnswersCarryNoWholeStatus(t *testing.T) {
	var cursor uint64 = 9
	rv := runningRun(time.Now())
	for name, v := range map[string]view{"brief": {detail: DetailBrief}, "since": {since: &cursor}} {
		res, out := runResult(rv, v)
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
	res, out := runResult(goldenRun(), view{detail: DetailNormal})
	noRendering(t, "normal", res)
	run := out.Runs[0]
	if run.LastOutput != nil || run.Follow != nil || run.Exit != nil || run.LastEvent != nil {
		t.Errorf("normal carries the details: %+v", run)
	}
	if len(run.Steps) != 4 || run.Steps[0].Accepted == nil || run.Operator == nil || run.Tokens == nil || run.Changes == nil || len(run.Pending) != 2 || run.Steps[1].Files != nil {
		t.Errorf("normal lacks a part: %+v", run)
	}
}

func TestBriefGivesEveryStepOnceTheRunEnded(t *testing.T) {
	rv := runningRun(time.Now())
	rv = fixture(runPassed, rv.facts, rv.m)
	_, out := runResult(rv, view{detail: DetailBrief})
	if len(out.Runs[0].Steps) != 9 || !strings.HasPrefix(out.Next, "The run passed. Show the user its steps once more") {
		t.Errorf("brief of an ended run: %d steps, next %q", len(out.Runs[0].Steps), out.Next)
	}
}

func TestSinceListsWhatChanged(t *testing.T) {
	var cursor uint64 = 9
	changes := []Delta{
		{What: DeltaStep, Name: "code", From: "pending", To: "running"},
		{What: DeltaStep, Name: "plan", From: "running", To: "passed"},
		{What: DeltaStep, Name: "test", From: "failed", To: "running"},
		{What: DeltaRequest, Name: "q1", Kind: model.KindQuestion, Step: "test", To: RequestOpen},
		{What: DeltaRequest, Name: "inputs", Kind: model.KindInputs, From: RequestOpen, To: RequestClosed},
		{What: DeltaState, From: "running", To: "needs_input"},
	}
	_, out := runResult(runningRun(time.Now()), view{since: &cursor, changes: changes})
	var texts []string
	for _, c := range out.Changes {
		texts = append(texts, c.Text)
	}
	want := "step code started; step plan passed; step test went from failed to running; question q1 (step test) opened; inputs request was answered or closed; the run went from running to needs_input"
	if got := strings.Join(texts, "; "); got != want || *out.Since != 9 {
		t.Errorf("changes %q", got)
	}
	// closed names the requests closed after the cursor that are not open
	// again: q2 opened again, q1 opened after it closed.
	changes = append(changes,
		Delta{What: DeltaRequest, Name: "q2", From: RequestOpen, To: RequestClosed},
		Delta{What: DeltaRequest, Name: "q2", To: RequestOpen},
		Delta{What: DeltaRequest, Name: "q1", From: RequestOpen, To: RequestClosed})
	if _, out := runResult(runningRun(time.Now()), view{since: &cursor, changes: changes}); !slices.Equal(out.Runs[0].Closed, []string{"inputs", "q1"}) {
		t.Errorf("closed %q", out.Runs[0].Closed)
	}
	res, out := runResult(runningRun(time.Now()), view{since: &cursor})
	if len(out.Changes) != 0 || len(out.Runs[0].Closed) != 0 || *out.Since != 9 || strings.Contains(blocks(res)[0], `"changes"`) {
		t.Errorf("since with no change: %+v", out.Changes)
	}
	var expired uint64 = 1
	if _, out := runResult(runningRun(time.Now()), view{expired: &expired}); *out.Expired != 1 || len(out.Runs[0].Steps) != 9 {
		t.Errorf("an expired cursor: %+v", out)
	}
}

func TestListingGivesEachRunInShort(t *testing.T) {
	now := time.Now()
	var all []runView
	for i, state := range []string{runInterrupted, runPassed, runRunning, runNeedsInput} {
		rv := runningRun(now)
		f, m := rv.facts, rv.m
		f.ID, f.Live, f.Resumable = fmt.Sprintf("r-%d", i), false, state == runInterrupted
		if state == runNeedsInput {
			m.Requests = []*model.Request{{ID: "q1", Kind: model.KindQuestion}}
		}
		all = append(all, fixture(state, f, m))
	}
	kept, more, err := filterRuns(all, "", 3)
	if err != nil || more != 1 || len(kept) != 3 || kept[0].facts.ID != "r-1" {
		t.Fatalf("limit 3: %d kept, %d more, %v", len(kept), more, err)
	}
	if live, _, _ := filterRuns(all, "live", 0); len(live) != 2 || live[0].facts.ID != "r-2" {
		t.Errorf("live: %+v", live)
	}
	if passed, _, _ := filterRuns(all, "passed", 0); len(passed) != 1 || passed[0].facts.ID != "r-1" {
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
