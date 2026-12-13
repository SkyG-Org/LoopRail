package mcpserver

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// maxAnswer is the most bytes a status answer that a client polls may
// hold: a brief or since status, and the status a reply answers with on a
// live run. A client such as Claude Code refuses a tool result much larger.
const maxAnswer = 16 << 10

// nestedTickets is how many tickets the nested run works on, done is how
// many of them passed, and the next two run while the last one failed its
// review.
const (
	nestedTickets = 8
	nestedDone    = 5
)

// nestedEvents are the events of a long nested run, as Planned Next Simple
// makes one: batch runs run-waves, which runs single-ticket for each
// ticket, whose code step runs implement, review and docs, each looprail
// step's run given the ticket's task as its input, several KiB long.
func nestedEvents(t *testing.T) [][]byte {
	t.Helper()
	at := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC)
	var out [][]byte
	add := func(ev any) {
		b, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, b)
	}
	task := func(i int) string {
		return fmt.Sprintf("# Ticket %d\n\n", i) + strings.Repeat(fmt.Sprintf("The task of ticket %d, as its issue says it, line after line. ", i), 120)
	}
	var tickets []any
	for i := range nestedTickets {
		tickets = append(tickets, map[string]any{"number": 1000 + i, "task": task(i)})
	}
	inputs := map[string]map[string]any{"": {"count": nestedTickets, "label": "next"}}
	run := func() {
		add(events.Run{Event: "run", State: events.RunRunning, Inputs: inputs, Controls: true})
	}
	step := func(name, status string, item *int, outputs map[string]any) {
		s := events.Step{Event: "step", Step: name, Item: item, Status: status, Loops: 1, Started: &at, Model: "claude/opus", Brief: name + "/brief.md",
			Input: "the ticket's task", Log: "logs/" + name}
		if status != "running" && status != "pending" {
			s.Finished = &at
			s.Output = "Done: " + strings.Repeat("what the step did. ", 10)
			s.Outputs = outputs
		}
		if status == "failed" {
			s.Error = "the review found problems"
		}
		add(s)
	}
	big := func(i int) map[string]any {
		return map[string]any{"summary": strings.Repeat(fmt.Sprintf("ticket %d merged. ", i), 60), "pr": 2000 + i}
	}
	run()
	step("plan", "running", nil, nil)
	step("plan", "passed", nil, map[string]any{"tickets": tickets})
	step("batch", "running", nil, nil)
	inputs["batch[0]/"] = map[string]any{"tickets": tickets}
	run()
	step("batch[0]/select", "running", nil, nil)
	step("batch[0]/select", "passed", nil, nil)
	step("batch[0]/run-waves", "running", nil, nil)
	inputs["batch[0]/run-waves[0]/"] = map[string]any{"tickets": tickets}
	run()
	each := "batch[0]/run-waves[0]/single-ticket"
	step(each, "running", nil, nil)
	for i := range nestedTickets {
		item := i
		add(events.Step{Event: "step", Step: each, Item: &item, Status: "running", Loops: 1, Started: &at, Label: fmt.Sprintf(`{"number":%d}`, 1000+i)})
		t := fmt.Sprintf("%s[%d]/", each, i)
		inputs[t] = map[string]any{"task": task(i), "number": 1000 + i}
		inputs[t+"code[0]/"] = map[string]any{"task": task(i)}
		inputs[t+"code[0]/docs[0]/"] = map[string]any{"task": task(i)}
		run()
		steps := []string{t + "prepare", t + "code", t + "code[0]/implement", t + "code[0]/review", t + "code[0]/docs", t + "code[0]/docs[0]/update", t + "code[0]/docs[0]/check", t + "code[0]/merge", t + "finish"}
		for _, s := range steps {
			step(s, "pending", nil, nil)
		}
		switch {
		case i < nestedDone:
			for _, s := range steps {
				step(s, "running", nil, nil)
				step(s, "passed", nil, big(i))
			}
			add(events.Step{Event: "step", Step: each, Item: &item, Status: "passed", Loops: 1, Started: &at, Finished: &at, Label: fmt.Sprintf(`{"number":%d}`, 1000+i), Outputs: big(i), Log: fmt.Sprintf("logs/%s[%d]", each, i)})
		case i < nestedTickets-1:
			for _, s := range steps[:2] {
				step(s, "running", nil, nil)
			}
			step(steps[0], "passed", nil, big(i))
			step(steps[2], "running", nil, nil)
		default:
			step(steps[0], "running", nil, nil)
			step(steps[0], "passed", nil, big(i))
			step(steps[1], "running", nil, nil)
			step(steps[2], "running", nil, nil)
			step(steps[2], "passed", nil, big(i))
			step(steps[3], "running", nil, nil)
			step(steps[3], "failed", nil, big(i))
		}
	}
	add(events.Question{Event: "question", ID: "q1", Step: fmt.Sprintf("%s[%d]/code[0]/implement", each, nestedTickets-2), Ask: "Which of the two fixes should the implementer keep?"})
	return out
}

// nestedRun is the nested run of nestedEvents, live, as the server follows
// it, and the cursor of its first event, after which come all the others.
func nestedRun(t *testing.T) (*tracker, runView, uint64) {
	t.Helper()
	dir, w, _ := liveFolder(t)
	tr := startTracker(t, newFakeRuns(Facts{ID: "nested", Dir: dir, Events: dir, Started: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), Live: true, Gen: 1}))
	lines := nestedEvents(t)
	write(t, w, string(lines[0]))
	var rv runView
	waitfor.WaitFor(t, "the run's first event", func() bool {
		rv, _ = tr.one("nested")
		return rv.m.State == events.RunRunning
	})
	first := rv.version
	for _, l := range lines[1:] {
		write(t, w, string(l))
	}
	waitfor.WaitFor(t, "the run's question", func() bool {
		rv, _ = tr.one("nested")
		return len(rv.m.Requests) == 1
	})
	if !live(rv.state) || len(rv.m.Steps) <= maxSteps || len(rv.m.Inputs) != 3+3*nestedTickets {
		t.Fatalf("the nested run is %s with %d steps and %d runs with inputs", rv.state, len(rv.m.Steps), len(rv.m.Inputs))
	}
	return tr, rv, first
}

// answerSize is how many bytes the answer res holds in its text blocks.
func answerSize(res *mcp.CallToolResult) int {
	n := 0
	for _, c := range res.Content {
		n += len(c.(*mcp.TextContent).Text)
	}
	return n
}

// On a long nested run, a brief status, a since status from its first
// cursor or one it no longer knows, and the status a reply answers with
// while it is live, each stay under maxAnswer: what grows with the run's
// depth and length is left to the parts that read it.
func TestAStatusOfALongNestedRunStaysSmall(t *testing.T) {
	tr, rv, first := nestedRun(t)
	_, changes, ok, err := tr.since("nested", first)
	if err != nil || !ok || len(changes) <= maxChanges {
		t.Fatalf("since %d: %d changes, known %v, %v", first, len(changes), ok, err)
	}
	expired := rv.version + 100
	for name, v := range map[string]view{
		"brief":          {detail: DetailBrief},
		"since":          {since: &first, changes: changes},
		"expired cursor": {expired: &expired, detail: DetailBrief},
		"reply":          replyView(rv, ""),
	} {
		res, out := runResult(rv, v)
		if n := answerSize(res); n > maxAnswer {
			t.Errorf("the %s answer holds %d bytes, more than %d", name, n, maxAnswer)
		}
		run := out.Runs[0]
		if len(run.Inputs) != 1 || run.Inputs[""] == nil || run.InputRuns != 2+3*nestedTickets {
			t.Errorf("the %s answer gives the inputs of %d runs and counts %d others", name, len(run.Inputs), run.InputRuns)
		}
	}
}

// A since status gives the newest changes, counts the others and names the
// call that gives every step that changed.
func TestASinceStatusCapsItsChanges(t *testing.T) {
	tr, rv, first := nestedRun(t)
	_, changes, _, err := tr.since("nested", first)
	if err != nil {
		t.Fatal(err)
	}
	out := runStatus(rv, view{since: &first, changes: changes})
	if len(out.Changes) != maxChanges || out.ChangesLeftOut != len(changes)-maxChanges || out.Changes[maxChanges-1].Version != changes[len(changes)-1].Version {
		t.Errorf("%d changes of %d, %d left out", len(out.Changes), len(changes), out.ChangesLeftOut)
	}
	if want := "get_looprail_steps " + call(map[string]any{"run_id": "nested", "since": first}); !strings.Contains(out.Next, want) {
		t.Errorf("next does not name %s: %s", want, out.Next)
	}
}

// A short status gives a for_each step's running and failed items only,
// without outputs, with how many there are, and get_looprail_steps with
// step gives every item.
func TestAShortStatusGivesTheItemsAtWork(t *testing.T) {
	_, rv, _ := nestedRun(t)
	each := "batch[0]/run-waves[0]/single-ticket"
	out := runStatus(rv, view{detail: DetailBrief})
	var got *StepOutput
	for i, s := range out.Runs[0].Steps {
		if s.Name == each {
			got = &out.Runs[0].Steps[i]
		}
	}
	if got == nil {
		t.Fatalf("the brief status has no step %s", each)
	}
	if got.ItemsTotal != nestedTickets || got.ItemCounts["passed"] != nestedDone || got.ItemCounts["running"] != nestedTickets-nestedDone || len(got.Items) != nestedTickets-nestedDone {
		t.Errorf("the items: %d of %d, by status %v", len(got.Items), got.ItemsTotal, got.ItemCounts)
	}
	for _, it := range got.Items {
		if it.Status != "running" || it.Outputs != nil {
			t.Errorf("item %d is %s, with outputs %v", it.Index, it.Status, it.Outputs)
		}
	}
	part, err := stepPartOutput(rv, each, time.Now())
	if err != nil || len(part.Step.Items) != nestedTickets || part.Step.ItemsTotal != 0 || part.Step.Items[0].Outputs == nil {
		t.Errorf("get_looprail_steps gives %d items, total %d: %v", len(part.Step.Items), part.Step.ItemsTotal, err)
	}
}

// A normal or full status of a live run of more steps than maxSteps lists
// the steps a brief one does, counts the others and names the call that
// gives them.
func TestAFullStatusOfALongLiveRunListsTheStepsAtWork(t *testing.T) {
	_, rv, _ := nestedRun(t)
	out := runStatus(rv, view{})
	run := out.Runs[0]
	brief := runStatus(rv, view{detail: DetailBrief}).Runs[0]
	if len(run.Steps) != len(brief.Steps) || run.StepsLeftOut != len(rv.m.Steps)-len(run.Steps) || run.Follow == nil {
		t.Errorf("%d steps of %d, %d left out", len(run.Steps), len(rv.m.Steps), run.StepsLeftOut)
	}
	if want := `get_looprail_steps {"run_id":"nested"}`; !strings.Contains(out.Next, want) {
		t.Errorf("next does not name %s: %s", want, out.Next)
	}
}

// get_looprail_inputs gives the index of every run's inputs, and each
// run's values whole by its prefix, so no value a status leaves out is
// lost.
func TestTheInputsPartGivesEveryRunsInputs(t *testing.T) {
	_, rv, _ := nestedRun(t)
	index := inputsOutput(rv)
	if len(index.Runs) != len(rv.m.Inputs) || index.Runs[0].Prefix != "" {
		t.Fatalf("the index has %d runs, the first %q", len(index.Runs), index.Runs[0].Prefix)
	}
	for _, r := range index.Runs[1:] {
		got, err := prefixInputsOutput(rv, strings.TrimSuffix(r.Prefix, "/"))
		if err != nil {
			t.Fatal(err)
		}
		if len(got.Inputs) != len(r.Sizes) || asJSON(got.Inputs) != asJSON(rv.m.Inputs[r.Prefix]) {
			t.Errorf("%s gives %v", r.Prefix, got.Inputs)
		}
		for name, size := range r.Sizes {
			b, _ := json.Marshal(got.Inputs[name])
			if len(b) != size {
				t.Errorf("%s%s is %d bytes, the index says %d", r.Prefix, name, len(b), size)
			}
		}
	}
	body, _, err := runPart(rv, runRef{id: "nested", part: partInputs, arg: index.Runs[1].Prefix}, time.Now())
	if err != nil || !strings.Contains(body, `"prefix": "`+index.Runs[1].Prefix+`"`) {
		t.Errorf("the resource of %s gives %s, %v", index.Runs[1].Prefix, body, err)
	}
	if _, err := prefixInputsOutput(rv, "nowhere[0]/"); err == nil {
		t.Error("a prefix the run has not gives no error")
	}
}
