package mcpserver

import (
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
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

// deepTickets is how many tickets the deep run works on, deepDone how many
// of them passed, and deepTask how many times its tasks repeat their line:
// a run of several hundred steps, each run event of which gives every
// ticket's task as an input of three runs.
//
// The deep run is made, not recorded: a recorded run as deep holds an
// events log of megabytes, with the text of real tickets, too large and
// too private for testdata; #1587 tracks a recorded one. Measured on three
// such runs, of 393, 960 and 1217 steps, get_looprail_steps gave the whole
// run in one answer of 2.6, 4.6 and 10.5 MB before it had pages, and
// get_looprail_events its last events in one of 2.6, 5.1 and 10.9 MB. Paged,
// they give 63, 145 and 174 pages of steps, and pages of events, none over
// 16383 bytes.
const (
	deepTickets = 40
	deepDone    = 37
	deepTask    = 12
)

// nestedEvents are the events of a long nested run, as Planned Next Simple
// makes one: batch runs run-waves, which runs single-ticket for each
// ticket, whose code step runs implement, review and docs, each looprail
// step's run given the ticket's task as its input, several KiB long.
func nestedEvents(t *testing.T) [][]byte {
	t.Helper()
	return ticketEvents(t, nestedTickets, nestedDone, 120)
}

// ticketEvents are the events of a nested run as nestedEvents makes them,
// of count tickets, done of which passed, whose tasks repeat their line
// reps times.
func ticketEvents(t *testing.T, count, done, reps int) [][]byte {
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
		return fmt.Sprintf("# Ticket %d\n\n", i) + strings.Repeat(fmt.Sprintf("The task of ticket %d, as its issue says it, line after line. ", i), reps)
	}
	var tickets []any
	for i := range count {
		tickets = append(tickets, map[string]any{"number": 1000 + i, "task": task(i)})
	}
	inputs := map[string]map[string]any{"": {"count": count, "label": "next"}}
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
	for i := range count {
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
		case i < done:
			for _, s := range steps {
				step(s, "running", nil, nil)
				step(s, "passed", nil, big(i))
			}
			add(events.Step{Event: "step", Step: each, Item: &item, Status: "passed", Loops: 1, Started: &at, Finished: &at, Label: fmt.Sprintf(`{"number":%d}`, 1000+i), Outputs: big(i), Log: fmt.Sprintf("logs/%s[%d]", each, i)})
		case i < count-1:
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
	add(events.Question{Event: "question", ID: "q1", Step: fmt.Sprintf("%s[%d]/code[0]/implement", each, count-2), Ask: "Which of the two fixes should the implementer keep?"})
	return out
}

// nestedRun is the nested run of nestedEvents, live, as the server follows
// it, and the cursor of its first event, after which come all the others.
func nestedRun(t *testing.T) (*tracker, runView, uint64) {
	t.Helper()
	tr, rv, first := followRun(t, nestedEvents(t))
	if !live(rv.state) || len(rv.m.Steps) <= maxSteps || len(rv.m.Inputs) != 3+3*nestedTickets {
		t.Fatalf("the nested run is %s with %d steps and %d runs with inputs", rv.state, len(rv.m.Steps), len(rv.m.Inputs))
	}
	return tr, rv, first
}

// deepRun is the nested run of deepTickets tickets, live, as the server
// follows it.
func deepRun(t *testing.T) (*tracker, runView) {
	t.Helper()
	tr, rv, _ := followRun(t, ticketEvents(t, deepTickets, deepDone, deepTask))
	if len(rv.m.Steps) < 300 {
		t.Fatalf("the deep run has %d steps", len(rv.m.Steps))
	}
	return tr, rv
}

// followRun is the live run nested of the events lines, as the server
// follows it once it read them all, and the cursor of its first event,
// after which come all the others.
func followRun(t *testing.T, lines [][]byte) (*tracker, runView, uint64) {
	t.Helper()
	dir, w, _ := liveFolder(t)
	tr := startTracker(t, newFakeRuns(Facts{ID: "nested", Dir: dir, Events: dir, Started: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), Live: true, Gen: 1}))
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
	part, err := stepPartOutput(rv, each, partQuery{}, time.Now())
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

// Following next_page from the first page gives every step of a deep run,
// each once and in run order, and next_page of a step that came short
// every output, item and attempt it left out, an output over a page in
// pieces: every page holds one record at least, no more than its limit,
// and no more than maxPage bytes.
func TestEveryPageOfADeepRunsStepsStaysSmall(t *testing.T) {
	_, rv := deepRun(t)
	now := time.Now()
	each := "batch[0]/run-waves[0]/single-ticket"
	for _, limit := range []int{0, 7} {
		var names []string
		short := map[string]StepRowOutput{}
		for page, n := "", 0; n == 0 || page != ""; n++ {
			out, err := stepsOutput(rv, stepsQuery{page: page, limit: limit}, now)
			if err != nil {
				t.Fatal(err)
			}
			rows := append(out.Steps, out.Earlier...)
			checkPage(t, fmt.Sprintf("steps page %d of limit %d", n, limit), asJSON(out), len(rows), limit)
			for _, r := range rows {
				names = append(names, r.Name)
				if r.ItemsLeftOut > 0 || len(r.LeftOut) > 0 {
					short[r.Name] = r
				}
			}
			page = out.NextPage
		}
		var want []string
		for _, s := range append(slices.Clone(rv.m.Steps), rv.m.Earlier...) {
			want = append(want, s.Name)
		}
		if !slices.Equal(names, want) {
			t.Errorf("the pages of limit %d give %d steps, want the run's %d", limit, len(names), len(want))
		}
		if len(short) != 2 || !slices.Equal(short["plan"].LeftOut, []string{"outputs"}) || short[each].ItemsLeftOut != deepTickets {
			t.Fatalf("the steps that come short are %v", short)
		}
		for name := range short {
			stepParts(t, rv, name, limit, now)
		}
	}
}

// stepParts follows the pages of get_looprail_steps with the step name
// of the run rv, checks each, and fails t unless their parts, joined from
// their pieces, are the whole step's.
func stepParts(t *testing.T, rv runView, name string, limit int, now time.Time) {
	t.Helper()
	whole, err := wholeStep(rv, name, now)
	if err != nil {
		t.Fatal(err)
	}
	pieces := followParts(t, name, whole, limit, func(page string) (StepPartOutput, error) {
		return stepPartOutput(rv, name, partQuery{page: page, limit: limit}, now)
	})
	if name == "plan" && pieces < 2 {
		t.Errorf("the plan step's outputs, over a page, come in %d pieces", pieces)
	}
}

// followParts follows the pages of the step name, whole, that pageOf gives,
// checks each, fails t unless their parts and their fields, joined from
// their pieces, are the whole step's, and gives how many pieces came.
func followParts(t *testing.T, name string, whole StepPartOutput, limit int, pageOf func(page string) (StepPartOutput, error)) int {
	t.Helper()
	head := whole
	head.Step.Items, head.Step.Outputs, head.Attempts = nil, nil, nil
	if whole.Item != nil {
		item := *whole.Item
		item.Outputs, head.Item = nil, &item
	}
	moved := map[string]bool{}
	for _, p := range headParts(&head) {
		moved[p.of()] = true
	}
	want, got := map[string]string{}, map[string]string{}
	fields := func(m map[string]string, of string, v any, skip string) int {
		var fs map[string]json.RawMessage
		if err := json.Unmarshal([]byte(compact(t, v)), &fs); err != nil {
			t.Fatal(err)
		}
		n := 0
		for k, raw := range fs {
			if k != skip && k != "outputs" {
				m[of+"."+k] = compact(t, raw)
				if moved[of+"."+k] {
					n++
				}
			}
		}
		return n
	}
	// add puts the parts of out in m, its attempts from the one first
	// numbers, and gives how many it holds.
	add := func(m map[string]string, out StepPartOutput, first int) int {
		n := fields(m, "step", out.Step, "items")
		outputs := out.Step.Outputs
		if out.Item != nil {
			n += fields(m, "item", *out.Item, "")
			outputs = out.Item.Outputs
		}
		for k, v := range outputs {
			m["outputs."+k], n = compact(t, v), n+1
		}
		for _, it := range out.Step.Items {
			m[fmt.Sprintf("items[%d]", it.Index)], n = compact(t, it), n+1
		}
		for i, a := range out.Attempts {
			m[fmt.Sprintf("attempts[%d]", first+i)], n = compact(t, a), n+1
		}
		return n
	}
	add(want, whole, 0)
	pieces := 0
	for page, n := "", 0; n == 0 || page != ""; n++ {
		out, err := pageOf(page)
		if err != nil {
			t.Fatal(err)
		}
		if out.Step.Name != whole.Step.Name || out.Step.Status != whole.Step.Status {
			t.Errorf("page %d of %s gives the step %s, %s", n, name, out.Step.Name, out.Step.Status)
		}
		// A page that starts in the attempts starts at the one its cursor
		// names, and one that starts before them at the first.
		first := 0
		if page != "" {
			key, err := pageKey(page, partsPage)
			if err != nil {
				t.Fatal(err)
			}
			if f := strings.Split(key, "\x00"); f[0] == "attempts" {
				first, _ = strconv.Atoi(f[1])
			}
		}
		k := add(got, out, first)
		if p := out.Piece; p != nil {
			if k != 0 || p.From != len(got[p.Of]) || p.Size != len(want[p.Of]) {
				t.Fatalf("page %d of %s gives %d parts and a piece of %s from %d of %d", n, name, k, p.Of, p.From, p.Size)
			}
			got[p.Of] += p.Text
			k, pieces = 1, pieces+1
		}
		checkPage(t, fmt.Sprintf("page %d of %s of limit %d", n, name, limit), asJSON(out), k, limit)
		page = out.NextPage
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("the pages of %s give the parts %v, want %v", name, slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}
	return pieces
}

// A step or an item whose own fields are over a page, such as its retries'
// feedback, its error or its label, still comes in pages of at most
// maxPage: in a page of steps without its largest fields, which left_out
// names, keeping its name, status and dropped_attempts, and with step in
// pages that give every field, a field over a page in pieces.
func TestAStepLargeForOtherReasonsStaysSmall(t *testing.T) {
	text := func(what string, kib int) string { return strings.Repeat(what+" ", kib<<10/(len(what)+1)) }
	step := StepOutput{Name: "review", Kind: "agent", Status: "failed", Output: text("output", 2), Error: text("error", 20),
		Retries: []string{text("feedback 1", 8), text("feedback 2", 8), text("feedback 3", 8)}, Outputs: map[string]any{"a": text("a", 3), "b": text("b", 3)}}
	attempts := []AttemptOutput{{Kind: "retry", Status: "failed", Feedback: text("attempt 1", 6)}, {Kind: "retry", Status: "failed", Feedback: text("attempt 2", 6)}}
	row := StepRowOutput{StepOutput: step, Attempts: attempts, Dropped: 3}
	shortRow(&row, func(r StepRowOutput) bool {
		return len(asJSON(StepsOutput{RunID: "big", Steps: []StepRowOutput{r}, NextPage: pageCursor(stepsPage, "next")})) <= maxPage
	})
	if n := len(asJSON(StepsOutput{RunID: "big", Steps: []StepRowOutput{row}, NextPage: pageCursor(stepsPage, "next")})); n > maxPage {
		t.Errorf("the short row is %d bytes", n)
	}
	if row.Name != "review" || row.Status != "failed" || row.Dropped != 3 || len(row.LeftOut) < 3 || !slices.Equal(row.LeftOut[:3], []string{"outputs", "attempts", "retries"}) {
		t.Errorf("the short row is %s, %s, %d dropped, leaving out %v", row.Name, row.Status, row.Dropped, row.LeftOut)
	}
	each := StepOutput{Name: "rollout", Kind: "shell", Status: "running", Error: text("error", 4)}
	for name, whole := range map[string]StepPartOutput{
		"review":     {RunID: "big", Step: step, Attempts: attempts, Dropped: 3},
		"rollout[1]": {RunID: "big", Step: each, Item: &ItemOutput{Index: 1, Status: "failed", Label: text("label", 18), Error: text("error", 9), Outputs: map[string]any{"a": text("a", 2)}}},
	} {
		for _, limit := range []int{0, 1} {
			pieces := followParts(t, name, whole, limit, func(page string) (StepPartOutput, error) {
				out := whole
				return out, pageStep(&out, partQuery{page: page, limit: limit})
			})
			if pieces < 2 {
				t.Errorf("%s of limit %d, with a field over a page, comes in %d pieces", name, limit, pieces)
			}
		}
	}
}

// compact is v as compact JSON, as a piece's text cuts it.
func compact(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// checkPage fails t when the page body of n records holds more than maxPage
// bytes, no record, or more than limit, pageRecords when 0.
func checkPage(t *testing.T, what, body string, n, limit int) {
	t.Helper()
	if len(body) > maxPage || n < 1 || n > pageLimit(limit) {
		t.Errorf("the %s holds %d records in %d bytes", what, n, len(body))
	}
}

// Following after from 0 gives every event the server keeps of a deep run,
// each once and in order, and the newest page stays small too: an event too
// large for a page alone comes with its largest fields left out, which
// left_out names, and the run comes in short.
func TestEveryPageOfADeepRunsEventsStaysSmall(t *testing.T) {
	tr, _ := deepRun(t)
	zero := 0
	_, all, err := tr.events("nested", &zero, maxRecords)
	if err != nil || len(all.Events) != keepEvents || all.Later != 0 {
		t.Fatalf("the server keeps %d events of the deep run, %d after: %v", len(all.Events), all.Later, err)
	}
	for _, limit := range []int{0, 7} {
		var got []json.RawMessage
		after := &zero
		for n := 0; after != nil; n++ {
			rv, p, err := tr.events("nested", after, pageLimit(limit))
			if err != nil {
				t.Fatal(err)
			}
			out := eventsOutput(rv, p)
			checkPage(t, fmt.Sprintf("events page %d of limit %d", n, limit), asJSON(out), len(out.Events), limit)
			got = append(got, out.Events...)
			after = out.After
		}
		if len(got) != len(all.Events) {
			t.Fatalf("the pages of limit %d give %d events, want %d", limit, len(got), len(all.Events))
		}
		short := 0
		for i, ev := range got {
			var have, want map[string]any
			if json.Unmarshal(ev, &have) != nil || json.Unmarshal(all.Events[i], &want) != nil || have["event"] != want["event"] {
				t.Fatalf("event %d is %s, want %s", i, ev, all.Events[i])
			}
			left, _ := have["left_out"].([]any)
			for _, name := range left {
				delete(want, name.(string))
			}
			if left != nil {
				short++
				delete(have, "left_out")
			}
			if !reflect.DeepEqual(have, want) {
				t.Errorf("event %d gives %s, want %s but for what it leaves out", i, ev, all.Events[i])
			}
		}
		if short == 0 {
			t.Error("no event of the deep run is too large for a page alone")
		}
	}
	rv, p, err := tr.events("nested", nil, pageRecords)
	if err != nil {
		t.Fatal(err)
	}
	out := eventsOutput(rv, p)
	checkPage(t, "newest events page", asJSON(out), len(out.Events), 0)
	if out.After != nil || out.More == "" || out.Cursor != all.Cursor || len(out.Steps) >= len(rv.m.Steps) || !strings.Contains(out.Next, "get_looprail_status") {
		t.Errorf("the newest page gives %d events up to %d, %d steps, after %v, more %q, next %q", len(out.Events), out.Cursor, len(out.Steps), out.After, out.More, out.Next)
	}
}

// under gives the step or item it names and the steps below it, as many as
// the run has, and no other; a path the run has not is an error.
func TestStepsUnderAPathAreThoseBelowIt(t *testing.T) {
	_, rv, _ := nestedRun(t)
	each := "batch[0]/run-waves[0]/single-ticket"
	for under, want := range map[string]int{each + "[2]": 1 + 9, each: 1 + 9*nestedTickets, "batch[0]/run-waves": 1 + 1 + 9*nestedTickets} {
		out, err := stepsOutput(rv, stepsQuery{under: under, limit: maxRecords}, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		for out.NextPage != "" {
			more, err := stepsOutput(rv, stepsQuery{under: under, limit: maxRecords, page: out.NextPage}, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			out.Steps, out.NextPage = append(out.Steps, more.Steps...), more.NextPage
		}
		if len(out.Steps) != want {
			t.Errorf("under %s gives %d steps, want %d", under, len(out.Steps), want)
		}
		for _, s := range out.Steps {
			if !below(s.Name, under) && !(s.Name == each && len(s.Items) == 1 && s.Items[0].Index == 2) {
				t.Errorf("under %s gives the step %s, with %d items", under, s.Name, len(s.Items))
			}
		}
	}
	if _, err := stepsOutput(rv, stepsQuery{under: each + "[99]"}, time.Now()); err == nil {
		t.Error("under a path the run has not gives no error")
	}
}

// A run whose own inputs and open question are each over a page comes in
// an events page without them, which its left_out names and next says
// where to get, and the page still stays small and holds its events.
func TestAnEventsPageLeavesOutARunTooLargeForIt(t *testing.T) {
	var lines [][]byte
	add := func(ev any) {
		lines = append(lines, []byte(compact(t, ev)+"\n"))
	}
	task := strings.Repeat("The task, as its issue says it, line after line. ", 400)
	add(events.Run{Event: "run", State: events.RunRunning, Inputs: map[string]map[string]any{"": {"task": task}}, Controls: true})
	add(events.Step{Event: "step", Step: "plan", Status: "running", Loops: 1})
	add(events.Question{Event: "question", ID: "q1", Step: "plan", Ask: strings.Repeat("Which of the two fixes should the planner keep? ", 400)})
	tr, _, _ := followRun(t, lines)
	rv, p, err := tr.events("nested", nil, pageRecords)
	if err != nil {
		t.Fatal(err)
	}
	out := eventsOutput(rv, p)
	checkPage(t, "events page", asJSON(out), len(out.Events), 0)
	if !slices.Contains(out.LeftOut, "inputs") || !slices.Contains(out.LeftOut, "pending") || out.Inputs != nil || len(out.Pending) != 0 {
		t.Errorf("the page leaves out %v, with %d inputs and %d pending", out.LeftOut, len(out.Inputs), len(out.Pending))
	}
	if !strings.Contains(out.Next, "get_looprail_requests") || !strings.Contains(out.Next, "get_looprail_inputs") {
		t.Errorf("next is %q", out.Next)
	}
}

// A step whose page alone fits in maxPage, however close to it, comes
// whole: only a step over a page comes short.
func TestAStepThatFitsAPageComesWhole(t *testing.T) {
	big := map[string]any{"report": strings.Repeat("what the step found. ", 15200/21)}
	tr, _, _ := followRun(t, [][]byte{
		[]byte(compact(t, events.Run{Event: "run", State: events.RunRunning, Controls: true})),
		[]byte(compact(t, events.Step{Event: "step", Step: "big", Status: "passed", Loops: 1, Outputs: big})),
		[]byte(compact(t, events.Step{Event: "step", Step: "next", Status: "running", Loops: 1})),
		[]byte(compact(t, events.Question{Event: "question", ID: "q1", Step: "next", Ask: "Go on?"})),
	})
	rv, err := tr.one("nested")
	if err != nil {
		t.Fatal(err)
	}
	out, err := stepsOutput(rv, stepsQuery{limit: 1}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	n := len(asJSON(out))
	if n <= maxPage-room || n > maxPage {
		t.Fatalf("the page of the big step is %d bytes, want it within %d of %d", n, room, maxPage)
	}
	if s := out.Steps[0]; s.Name != "big" || s.LeftOut != nil || s.Outputs == nil || out.NextPage == "" {
		t.Errorf("the big step comes as %s, leaving out %v, next page %q", s.Name, s.LeftOut, out.NextPage)
	}
}

// stepNames are the names of the steps and earlier steps of the
// get_looprail_steps answer out.
func stepNames(out map[string]any) []string {
	var names []string
	for _, key := range []string{"steps", "earlier"} {
		rows, _ := out[key].([]any)
		for _, r := range rows {
			names = append(names, r.(map[string]any)["name"].(string))
		}
	}
	return names
}

// pagedSteps follows the pages of get_looprail_steps with args from page,
// none for the first, checks each, and gives the names of their steps and
// the first answer.
func pagedSteps(t *testing.T, cs *mcp.ClientSession, args map[string]any, page string) ([]string, map[string]any) {
	t.Helper()
	limit, _ := args["limit"].(int)
	var names []string
	var first map[string]any
	for n := 0; n == 0 || page != ""; n++ {
		call := maps.Clone(args)
		if page != "" {
			call["page"] = page
		}
		res := callTool(t, cs, "get_looprail_steps", call)
		body := res.Content[0].(*mcp.TextContent).Text
		out := asValue(t, body).(map[string]any)
		if first == nil {
			first = out
		}
		checkPage(t, fmt.Sprintf("page %d of %v", n, args), body, len(stepNames(out)), limit)
		names = append(names, stepNames(out)...)
		page, _ = out["next_page"].(string)
	}
	return names, first
}

// toolError calls a tool that should refuse args, and gives its error.
func toolError(t *testing.T, cs *mcp.ClientSession, name string, args map[string]any) string {
	t.Helper()
	res, err := cs.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		return err.Error()
	}
	if !res.IsError {
		t.Fatalf("%s %v gives no error", name, args)
	}
	return res.Content[0].(*mcp.TextContent).Text
}

// get_looprail_steps, through the tool, keeps the steps under a path, then
// those that changed since a cursor, and cuts them in pages of limit: its
// pages give each step it keeps once, in run order. A page of a since
// answer that follows once the cursor expired lists every step from the
// first, with expired, and its pages then give every step.
func TestTheStepsToolPagesUnderSinceAndLimit(t *testing.T) {
	lines := nestedEvents(t)
	dir, w, _ := liveFolder(t)
	s, cs := resourceSession(t, newFakeRuns(Facts{ID: "nested", Dir: dir, Events: dir, Started: time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), Live: true, Gen: 1}), 0)
	half := len(lines) / 2
	for _, l := range lines[:half] {
		write(t, w, string(l))
	}
	var rv runView
	waitfor.WaitFor(t, "the first half of the run's events", func() bool {
		_, p, err := s.h.t.events("nested", nil, 1)
		return err == nil && p.Cursor == half
	})
	rv, _ = s.h.t.one("nested")
	cursor := rv.version
	for _, l := range lines[half:] {
		write(t, w, string(l))
	}
	waitfor.WaitFor(t, "the run's question", func() bool {
		rv, _ = s.h.t.one("nested")
		return len(rv.m.Requests) == 1
	})
	_, changes, ok, err := s.h.t.since("nested", cursor)
	if err != nil || !ok {
		t.Fatalf("since %d: known %v, %v", cursor, ok, err)
	}
	changed := map[string]bool{}
	for _, d := range changes {
		if d.What == DeltaStep {
			changed[d.Name] = true
		}
	}
	var all []string
	for _, s := range append(slices.Clone(rv.m.Steps), rv.m.Earlier...) {
		all = append(all, s.Name)
	}
	each := "batch[0]/run-waves[0]/single-ticket"
	keep := func(under string, since bool) []string {
		return slices.DeleteFunc(slices.Clone(all), func(name string) bool { return !below(name, under) || since && !changed[name] })
	}
	for _, c := range []struct {
		under string
		since bool
		limit int
	}{{"", false, 0}, {"", false, 7}, {"", true, 7}, {each, false, 5}, {each, true, 3}, {each + "[6]", true, 2}} {
		args := map[string]any{"run_id": "nested"}
		if c.under != "" {
			args["under"] = c.under
		}
		if c.since {
			args["since"] = cursor
		}
		if c.limit > 0 {
			args["limit"] = c.limit
		}
		want := keep(c.under, c.since)
		if c.since && (len(want) == 0 || len(want) == len(keep(c.under, false))) {
			t.Fatalf("under %q, %d of %d steps changed since the cursor", c.under, len(want), len(keep(c.under, false)))
		}
		if got, _ := pagedSteps(t, cs, args, ""); !slices.Equal(got, want) {
			t.Errorf("the pages of %v give %v, want %v", args, got, want)
		}
	}

	page := toolJSON(t, cs, "get_looprail_steps", map[string]any{"run_id": "nested", "since": cursor, "limit": 2})
	next, _ := page["next_page"].(string)
	if next == "" || page["expired"] != nil {
		t.Fatalf("the first page since the cursor has next_page %q, expired %v", next, page["expired"])
	}
	unknown := cursor ^ 1<<51
	got, first := pagedSteps(t, cs, map[string]any{"run_id": "nested", "since": unknown}, next)
	if first["expired"] != float64(unknown) || !slices.Equal(got, all) {
		t.Errorf("the pages of an expired cursor, from a next_page of a since answer, give %d steps of %d, expired %v", len(got), len(all), first["expired"])
	}

	if msg := toolError(t, cs, "get_looprail_steps", map[string]any{"run_id": "nested", "page": next}); !strings.Contains(msg, "next_page of an answer of the steps that changed, with since") {
		t.Errorf("a since answer's next_page with no since gives %q", msg)
	}
	plain, _ := toolJSON(t, cs, "get_looprail_steps", map[string]any{"run_id": "nested", "limit": 2})["next_page"].(string)
	if msg := toolError(t, cs, "get_looprail_steps", map[string]any{"run_id": "nested", "since": cursor, "page": plain}); !strings.Contains(msg, "next_page of an answer of the steps, without since") {
		t.Errorf("a next_page of an answer without since, with since, gives %q", msg)
	}
	if msg := toolError(t, cs, "get_looprail_steps", map[string]any{"run_id": "nested", "step": each + "[0]", "page": plain}); !strings.Contains(msg, "asks for one step, with step") {
		t.Errorf("a next_page of a list of steps, with step, gives %q", msg)
	}
	if msg := toolError(t, cs, "get_looprail_steps", map[string]any{"run_id": "nested", "step": each, "under": each}); !strings.Contains(msg, "under takes no step") {
		t.Errorf("under with step gives %q", msg)
	}
}

// get_looprail_events of an ended run carries the run as a brief status of
// it gives it: every step, its outputs, tokens and changes.
func TestTheEventsOfAnEndedRunCarryItsBriefStatus(t *testing.T) {
	_, cs := resourceSession(t, newFakeRuns(recordedRuns(t)...), 0)
	for _, id := range []string{"passed", "failure", "foreach"} {
		evs := toolJSON(t, cs, "get_looprail_events", map[string]any{"run_id": id})
		brief := structured(t, callTool(t, cs, "get_looprail_status", map[string]any{"run_id": id, "detail": "brief"})).(map[string]any)["runs"].([]any)[0].(map[string]any)
		if steps, _ := brief["steps"].([]any); len(steps) < 2 || evs["left_out"] != nil {
			t.Fatalf("%s: the brief status gives %d steps, the events leave out %v", id, len(steps), evs["left_out"])
		}
		for _, key := range []string{"state", "steps", "outputs", "tokens", "changes", "done", "total"} {
			if !reflect.DeepEqual(evs[key], brief[key]) {
				t.Errorf("%s: the events give %s %v, the brief status %v", id, key, evs[key], brief[key])
			}
		}
	}
}
