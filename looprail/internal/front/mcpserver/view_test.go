package mcpserver

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

func blocks(res *mcp.CallToolResult) []string {
	var out []string
	for _, c := range res.Content {
		out = append(out, c.(*mcp.TextContent).Text)
	}
	return out
}

// The full status is the status as it always was, byte for byte, with the
// machine line and the cursor in a block of their own after the JSON.
func TestFullStatusIsUnchanged(t *testing.T) {
	want, err := os.ReadFile("testdata/full-status.txt")
	if err != nil {
		t.Fatal(err)
	}
	st := goldenStatus()
	st.Version = 7
	res, out := runResult(st, view{detail: DetailFull, step: "code"})
	got := blocks(res)
	if len(got) != 3 || got[0] != string(want) {
		t.Fatalf("the full status changed:\n%s", got[0])
	}
	if got[2] != "looprail-run: release-3f9a01c2 needs_input 2/4\ncursor: 7\n" {
		t.Errorf("trailer %q", got[2])
	}
	if *out.Cursor != 7 || out.Runs[0].Line != "looprail-run: release-3f9a01c2 needs_input 2/4" || out.Runs[0].Pending[0].Answer == "" || out.Next != nextStep(st) {
		t.Errorf("structured %+v", out)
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

func TestBriefStatusOfARunningRunIsShort(t *testing.T) {
	res, _ := runResult(runningStatus(time.Now()), view{detail: DetailBrief})
	all := strings.Join(blocks(res)[:1], "") + blocks(res)[2]
	if n := strings.Count(all, "\n"); n > 10 {
		t.Errorf("a brief status has %d lines:\n%s", n, all)
	}
	for _, want := range []string{"Run r-1 (release) is running.\n", "Steps: 5/9 done, running: code 3m\n",
		`get_looprail_status {"detail":"brief","run_id":"r-1","wait_for":"step","wait_seconds":120}`, "looprail-run: r-1 running 5/9\ncursor: 12\n"} {
		if !strings.Contains(all, want) {
			t.Errorf("brief lacks %q:\n%s", want, all)
		}
	}
	if strings.Contains(all, "| Step |") || strings.Contains(all, "## Details") {
		t.Errorf("brief shows the table or the details:\n%s", all)
	}
}

// The JSON copy and the structured content of a brief, since or normal
// answer and of a listing hold only what their text shows, never the
// whole status.
func TestShortAnswersCarryNoWholeStatus(t *testing.T) {
	var cursor uint64 = 9
	st := runningStatus(time.Now())
	for name, v := range map[string]view{"brief": {detail: DetailBrief}, "since": {since: &cursor}} {
		res, out := runResult(st, v)
		copied := blocks(res)[1]
		if strings.Contains(copied, "last_output") || strings.Contains(copied, `"s0"`) || !strings.Contains(copied, `"run_id": "r-1"`) {
			t.Errorf("%s copies the whole status:\n%s", name, copied)
		}
		if run := out.Runs[0]; len(run.Steps) != 1 || run.Steps[0].Name != "code" || run.Done != 5 || run.Total != 9 {
			t.Errorf("%s structured steps %+v", name, run)
		}
	}
	res, _ := runResult(goldenStatus(), view{detail: DetailNormal})
	if copied := blocks(res)[1]; strings.Contains(copied, "last_output") || strings.Contains(copied, "/p/briefs/code.md") {
		t.Errorf("normal copies the whole status:\n%s", copied)
	}
	res, out := listResult([]supervisor.Status{st}, DetailBrief, 0)
	if copied := blocks(res)[1]; strings.Contains(copied, "last_output") || strings.Contains(copied, `"s0"`) || len(out.Runs[0].Steps) != 1 {
		t.Errorf("a listing copies the whole status:\n%s", copied)
	}
}

func TestNormalStatusLeavesOutTheDetails(t *testing.T) {
	var b strings.Builder
	writeView(&b, goldenStatus(), view{detail: DetailNormal})
	got := b.String()
	for _, gone := range []string{"To follow the run", "## Details", "Last output:"} {
		if strings.Contains(got, gone) {
			t.Errorf("normal holds %q:\n%s", gone, got)
		}
	}
	for _, want := range []string{"| plan | passed (accepted) |", "Operator: running.", "## Waiting on you", "## Next"} {
		if !strings.Contains(got, want) {
			t.Errorf("normal lacks %q:\n%s", want, got)
		}
	}
}

func TestBriefShowsTheFinalTableOnceTheRunEnded(t *testing.T) {
	st := runningStatus(time.Now())
	st.State = supervisor.Passed
	var b strings.Builder
	writeView(&b, st, view{detail: DetailBrief})
	if got := b.String(); !strings.Contains(got, "| Step | Status |") || !strings.Contains(got, "The run passed. Show the user the final table above") {
		t.Errorf("brief of an ended run:\n%s", got)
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
	res, out := runResult(runningStatus(time.Now()), view{since: &cursor, changes: changes})
	got := blocks(res)[0]
	for _, want := range []string{"Since cursor 9:\n- step code started\n- step plan passed\n- step test went from failed to running\n- question q1 (step test) opened\n- inputs request was answered or closed\n- the run went from running to needs_input\n",
		"Steps: 5/9 done", `get_looprail_status {"run_id":"r-1","since":12,"wait_for":"step","wait_seconds":120}`} {
		if !strings.Contains(got, want) {
			t.Errorf("since lacks %q:\n%s", want, got)
		}
	}
	if len(out.Changes) != len(changes) || out.Changes[0].Text != "step code started" || *out.Since != 9 {
		t.Errorf("structured changes %+v", out.Changes)
	}
	res, _ = runResult(runningStatus(time.Now()), view{since: &cursor})
	if got := blocks(res)[0]; !strings.Contains(got, "No step or request changed since cursor 9.") {
		t.Errorf("since with no change:\n%s", got)
	}
}

func TestListingIsOneLinePerRun(t *testing.T) {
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
	got := blocks(res)
	for _, want := range []string{"4 runs:\n", "- Run r-0 (release) is interrupted: 5/9 done, running: code 3m; resume_looprail continues it\n",
		"- Run r-3 (release) is needs_input: 5/9 done, running: code 3m; waits for q1 (question)\n", "2 older runs are not listed",
		`get_looprail_status {"detail":"normal","run_id":"r-3","wait_seconds":0} to see what run r-3 asks`} {
		if !strings.Contains(got[0], want) {
			t.Errorf("listing lacks %q:\n%s", want, got[0])
		}
	}
	if strings.Count(got[2], MachineLinePrefix) != 4 || len(out.Runs) != 4 || out.More != 2 {
		t.Errorf("machine lines %q, structured %d runs, %d more", got[2], len(out.Runs), out.More)
	}
}

func TestStepsLine(t *testing.T) {
	now := time.Now()
	began := now.Add(-65 * time.Minute)
	got := stepsLine([]supervisor.Step{{Name: "a", Status: "skipped"}, {Name: "b", Status: "failed"}, {Name: "c", Status: "running", Started: &began, Waiting: "a slot"}}, now)
	if got != "1/3 done, running: c 1h05m (waiting for a slot), failed: b" {
		t.Errorf("steps line %q", got)
	}
	for d, want := range map[time.Duration]string{42 * time.Second: "42s", 3*time.Minute + 59*time.Second: "3m", 2 * time.Hour: "2h00m"} {
		if got := shortElapsed(d); got != want {
			t.Errorf("%s is %q, want %q", d, got, want)
		}
	}
}
