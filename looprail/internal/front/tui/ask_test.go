package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const runs = `{"event":"run","state":"running"}`

// agentAsks is the question q1 a step's agent asks, of kind and the
// fields given, as JSON members after the kind. A choice's ask ends with
// its options, as the run writes it for a client that reads only ask.
func agentAsks(kind, more string) string {
	if more != "" {
		more = "," + more
	}
	ask := "Which way?"
	if kind == "choice" && strings.Contains(more, "options") {
		ask += "\\n\\nAnswer with one option's id.\\n\\n- `fast`: Fast (Skips the slow tests.)\\n- `safe`"
	}
	return `{"event":"question","id":"q1","step":"plan","ask":"` + ask + `","source":"agent","kind":"` + kind + `"` + more + `}`
}

const twoOptions = `"options":[{"id":"fast","label":"Fast","description":"Skips the slow tests."},{"id":"safe"}]`

const twoFields = `"schema":{"type":"object","properties":{"name":{"type":"string","minLength":1},"count":{"type":"integer","minimum":1,"default":2}},"required":["name"]}`

func TestEachKindDrawsItsControlAndSendsValuesOfItsShape(t *testing.T) {
	cases := []struct {
		name, kind, more string
		keys             []tea.Msg
		shows            []string
		want             any
	}{
		{"confirm", "confirm", `"default":true`, presses("n"), []string{"Yes or no", "y  Yes", "n  No"}, false},
		{"choice", "choice", twoOptions, presses("2"), []string{"Pick one", "1  Fast  · fast", "Skips the slow tests.", "2  safe"}, "safe"},
		{"multi_choice", "multi_choice", twoOptions + `,"default":["fast"]`, presses("2", "enter"),
			[]string{"Pick any", "1  [x] Fast", "2  [x] safe"}, []any{"fast", "safe"}},
		{"form", "form", twoFields, append([]tea.Msg{typing("login")}, presses("enter", "enter", "enter")...),
			[]string{"Fill in the form", "name", "required", "count", "[ Send the answer ]"}, map[string]any{"name": "login", "count": 2.0}},
		{"text", "text", `"default":"main"`, presses("enter"), []string{"Your answer", "main"}, "main"},
		{"text edited with ctrl keys", "text", `"default":"main"`, presses("ctrl+a", "ctrl+d", "ctrl+f", "enter"), []string{"Your answer"}, "ain"},
		{"a kind the screen does not know", "rating", "", append([]tea.Msg{typing("five stars")}, presses("enter")...),
			[]string{"Your answer", "five stars"}, "five stars"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			replies, r := answering(t, []string{runs, agentAsks(c.kind, c.more)}, 1, c.keys...)
			if len(replies) != 1 || replies[0]["answer"] != "q1" || !reflect.DeepEqual(replies[0]["values"], c.want) || replies[0]["action"] != nil {
				t.Errorf("replies %v, want values %v", replies, c.want)
			}
			screen := r.screenText()
			for _, want := range c.shows {
				if !strings.Contains(screen, want) {
					t.Errorf("the box shows no %q:\n%s", want, screen)
				}
			}
			if strings.Contains(screen, "Answer with") {
				t.Errorf("the box shows the text for clients that read only ask:\n%s", screen)
			}
		})
	}
}

func TestAFormWithABadFieldShowsItsErrorAndSendsNothingUntilFixed(t *testing.T) {
	d := drive(t, 120, runs, agentAsks("form", twoFields))
	d.after(time.Second)
	r := d.run.Requests[0]
	p := d.requests()
	d.press("enter", "backspace", "x", "enter", "enter")
	a := p.askOf(r)
	if p.sent["q1"] != "" || a.at != 0 {
		t.Fatalf("the form sent %q with the keys on %d, want nothing sent and the keys on name", p.sent["q1"], a.at)
	}
	shown := plain(p.View(&d.a.st, 120, 30))
	for _, want := range []string{"! is required", `! "x" is not a whole number`} {
		if !strings.Contains(shown, want) {
			t.Errorf("the form shows no %q:\n%s", want, shown)
		}
	}
	// The same keys, on a run folder: the one reply is the fixed form's.
	bad := presses("enter", "backspace", "x", "enter", "enter")
	fixed := presses("l", "o", "g", "i", "n", "enter", "backspace", "3", "enter", "enter")
	replies, _ := answering(t, []string{runs, agentAsks("form", twoFields)}, 1, append(bad, fixed...)...)
	if want := map[string]any{"name": "login", "count": 3.0}; len(replies) != 1 || !reflect.DeepEqual(replies[0]["values"], want) {
		t.Errorf("replies %v, want one with values %v", replies, want)
	}
}

func TestARefusedFieldOfAFormShowsWhyOnceAndTakesTheKeys(t *testing.T) {
	d := drive(t, 120, runs, agentAsks("form", twoFields))
	d.after(time.Second)
	r := d.run.Requests[0]
	p := d.requests()
	d.press("l", "o", "g", "i", "n", "enter", "enter", "enter")
	id := p.sent["q1"]
	if id == "" || p.askOf(r).at != 2 {
		t.Fatalf("the form sent %q with the keys on %d, want it sent from the button", id, p.askOf(r).at)
	}
	d.feed(`{"event":"error","error":"bad input","id":"q1","field":"values.count","message":"must be odd","reply":"` + id + `"}`)
	shown := plain(p.View(&d.a.st, 120, 30))
	if strings.Count(shown, "must be odd") != 1 || !strings.Contains(shown, "! must be odd") {
		t.Errorf("the pane shows the refusal other than once, under count:\n%s", shown)
	}
	if a := p.askOf(d.run.Requests[0]); a.at != 1 {
		t.Errorf("the keys are on %d, want the refused field count", a.at)
	}
}

// No reason of a refusal is dropped: one that names a field the form does
// not have shows at the question's own lines, and a refusal with a field
// error and ones that name no field shows each, within the box's height.
func TestEachReasonOfARefusedFormShows(t *testing.T) {
	d := drive(t, 120, runs, agentAsks("form", twoFields))
	d.after(time.Second)
	p := d.requests()
	d.press("l", "o", "g", "i", "n", "enter", "enter", "enter")
	id := p.sent["q1"]
	if id == "" {
		t.Fatal("the form sent nothing")
	}
	d.feed(`{"event":"error","error":"bad input","id":"q1","field":"values.colour","message":"is not a field of the form","reply":"`+id+`"}`,
		`{"event":"error","error":"bad input","id":"q1","field":"values.count","message":"must be odd","reply":"`+id+`"}`,
		`{"event":"error","error":"bad input","id":"q1","message":"the answer came too late","reply":"`+id+`"}`,
		`{"event":"error","error":"bad input","id":"q1","message":"the step has ended","reply":"`+id+`"}`)
	shown := plain(p.View(&d.a.st, 120, 40))
	for _, want := range []string{"The run refused the answer: colour: is not a field of the form", "! must be odd", "the answer came too late", "the step has ended"} {
		if strings.Count(shown, strings.TrimPrefix(want, "! ")) != 1 || !strings.Contains(shown, want) {
			t.Errorf("the pane shows %q other than once:\n%s", want, shown)
		}
	}
	// Each reason is a line of the height: a short box still fits them all.
	short := plain(p.View(&d.a.st, 120, 8))
	if n := strings.Count(short, "\n") + 1; n > 8 {
		t.Errorf("a box of 8 lines draws %d:\n%s", n, short)
	}
	for _, want := range []string{"the answer came too late", "the step has ended"} {
		if !strings.Contains(short, want) {
			t.Errorf("a short box drops %q:\n%s", want, short)
		}
	}
}

func TestDeclineSendsDeclineAndTheProposalKeySendsItsValue(t *testing.T) {
	proposed := agentAsks("choice", twoOptions+`,"proposal":{"value":"safe","evidence":"The last run's tests flaked."}`)
	replies, r := answering(t, []string{runs, proposed}, 1, press("ctrl+g"))
	if len(replies) != 1 || replies[0]["action"] != "decline" || replies[0]["values"] != nil {
		t.Errorf("ctrl+g replies %v, want the action decline", replies)
	}
	screen := r.screenText()
	for _, want := range []string{"The run's operator proposes: safe", "Why: The last run's tests flaked.", "ctrl+o answers with it"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the box shows no %q:\n%s", want, screen)
		}
	}
	replies, _ = answering(t, []string{runs, proposed}, 1, press("ctrl+o"))
	if len(replies) != 1 || replies[0]["values"] != "safe" {
		t.Errorf("ctrl+o replies %v, want the proposal's value", replies)
	}
}

func TestAFileTypedIsStoredAndSentWithTheAnswer(t *testing.T) {
	file := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(file, []byte("use the fixture"), 0o644); err != nil {
		t.Fatal(err)
	}
	attached := agentAsks("confirm", `"attachments":[{"path":"/w/plan.md","label":"The plan","size":2048}]`)
	replies, r := answering(t, []string{runs, attached}, 1, press("ctrl+l"), typing(file), press("enter"), press("y"))
	if len(replies) != 1 || replies[0]["values"] != true {
		t.Fatalf("replies %v, want yes", replies)
	}
	files, _ := replies[0]["files"].([]any)
	if len(files) != 1 {
		t.Fatalf("the reply sends files %v, want one", replies[0]["files"])
	}
	if b, err := os.ReadFile(files[0].(string)); err != nil || string(b) != "use the fixture" || files[0] == file {
		t.Errorf("the file sent is %v, holding %q (%v); want a stored copy of %s", files[0], b, err, file)
	}
	screen := r.screenText()
	for _, want := range []string{"Files the agent shows", "The plan  /w/plan.md · 2 KB", "Files to send with the answer", file} {
		if !strings.Contains(screen, want) {
			t.Errorf("the box shows no %q:\n%s", want, screen)
		}
	}
}

func TestARefusedAnswerShowsWhyAndTheQuestionStillWaits(t *testing.T) {
	d := drive(t, 120, runs, agentAsks("choice", twoOptions))
	d.after(time.Second)
	d.press("1")
	id := d.requests().sent["q1"]
	if id == "" {
		t.Fatal("1 sent nothing")
	}
	d.feed(`{"event":"error","error":"bad input","id":"q1","field":"values","message":"\"fast\" is not open to you","reply":"` + id + `"}`)
	shown := plain(d.requests().View(&d.a.st, 120, 30))
	if !strings.Contains(shown, `The run refused the answer: "fast" is not open to you`) || strings.Count(shown, "is not open to you") != 1 || !strings.Contains(shown, "Pick one") {
		t.Errorf("the pane shows:\n%s", shown)
	}
	if len(d.run.Requests) != 1 {
		t.Errorf("the requests are %v, want q1 still waiting", d.run.Requests)
	}
	d.feed(`{"event":"closed","id":"q1","reply":"elsewhere"}`)
	if p := d.requests(); len(d.run.Requests) != 0 || p != nil && p.asks["q1"] != nil || d.a.boxed || strings.Contains(d.screen(), "Which way?") {
		t.Errorf("the closed question is still held: requests %v, boxed %v", d.run.Requests, d.a.boxed)
	}
}

// stepAsks is the question q1 a human step with input asks, of kind and the
// fields given, as JSON members after the kind.
func stepAsks(kind, more string) string {
	return `{"event":"question","id":"q1","step":"pick","ask":"Which tickets?","kind":"` + kind + `",` + more + `}`
}

// grouped are options whose groups interleave, one with none, two of them
// selected, as the run sends them with the selected ones as the default.
const grouped = `"options":[{"id":"a","label":"Fix login","group":"Worth doing","selected":true},{"id":"b","label":"Drop IE","group":"Not worth doing"},` +
	`{"id":"c","label":"Speed up CI","group":"Worth doing"},{"id":"d","label":"Triage"},{"id":"e","label":"Port to Rust","group":"Not worth doing","selected":true}],"default":["a","e"]`

func TestAStepsTypedQuestionShowsItsGroupsInOrderWithTheSelectedPicked(t *testing.T) {
	replies, r := answering(t, []string{runs, stepAsks("multi_choice", grouped)}, 1, presses("3", "enter")...)
	if want := []any{"a", "c", "e"}; len(replies) != 1 || !reflect.DeepEqual(replies[0]["values"], want) || replies[0]["text"] != nil {
		t.Errorf("replies %v, want values %v alone", replies, want)
	}
	screen := r.screenText()
	var rows []string
	for _, l := range strings.Split(screen, "\n") {
		if l = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "│")), "▸")); l != "" {
			rows = append(rows, l)
		}
	}
	want := []string{"Pick any", "1  [ ] Triage  · d", "Worth doing", "2  [x] Fix login  · a", "3  [x] Speed up CI  · c", "Not worth doing", "4  [ ] Drop IE  · b", "5  [x] Port to Rust  · e"}
	at := slices.Index(rows, want[0])
	if at < 0 || len(rows) < at+len(want) || !slices.Equal(rows[at:at+len(want)], want) {
		t.Errorf("the box shows, from %q:\n%s\nwant the rows %q", want[0], screen, want)
	}
}

func TestAStepsTypedQuestionTakesNoDeclineProposalOrFile(t *testing.T) {
	d := drive(t, 120, runs, stepAsks("choice", `"options":[{"id":"x"},{"id":"y","selected":true}],"default":"y","attachments":[{"path":"/w/plan.md","label":"The plan","size":2048}]`))
	d.after(time.Second)
	p := d.requests()
	d.press("ctrl+g", "ctrl+o", "ctrl+l")
	a := p.askOf(d.run.Requests[0])
	if p.sent["q1"] != "" || a.adding || a.said != "" || a.at != 1 {
		t.Errorf("the keys sent %q, adding %v, said %q, the keys on %d; want nothing done and the keys on the selected y", p.sent["q1"], a.adding, a.said, a.at)
	}
	screen := d.screen()
	for _, no := range []string{keyDecline, keyProposal, keyAddFile, "agent"} {
		if strings.Contains(screen, no) {
			t.Errorf("the screen shows %q:\n%s", no, screen)
		}
	}
	for _, want := range []string{"Files the step shows", "The plan  /w/plan.md", "▸ 2  y", "enter sends"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen shows no %q:\n%s", want, screen)
		}
	}
	d.press("enter")
	if p.sent["q1"] == "" {
		t.Error("enter sent nothing")
	}
}

func TestTheOptionTheKeysAreOnStaysInSightInALongList(t *testing.T) {
	var opts []string
	for i := 1; i <= 30; i++ {
		group := "Early"
		if i > 15 {
			group = "Late"
		}
		opts = append(opts, fmt.Sprintf(`{"id":"t%d","label":"Ticket %d","group":"%s"}`, i, i, group))
	}
	d := drive(t, 120, runs, stepAsks("multi_choice", `"options":[`+strings.Join(opts, ",")+`]`))
	d.after(time.Second)
	cursor := func() string {
		for _, l := range strings.Split(d.screen(), "\n") {
			if _, row, ok := strings.Cut(l, "▸ "); ok {
				return "▸ " + strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(row), "│"))
			}
		}
		return ""
	}
	if got := cursor(); got != "▸ 1  [ ] Ticket 1  · t1" {
		t.Errorf("the cursor row at first is %q:\n%s", got, d.screen())
	}
	for i := 2; i <= 30; i++ {
		d.press("down")
		if got, want := cursor(), fmt.Sprintf("[ ] Ticket %d  · t%d", i, i); !strings.HasSuffix(got, want) {
			t.Fatalf("after %d downs the cursor row is %q, want one that ends %q:\n%s", i-1, got, want, d.screen())
		}
	}
	d.press(" ", "home")
	if got := cursor(); got != "▸ 1  [ ] Ticket 1  · t1" {
		t.Errorf("home leaves the cursor row %q:\n%s", got, d.screen())
	}
	if a := d.requests().askOf(d.run.Requests[0]); !a.picked[29] || slices.Contains(a.picked[:29], true) {
		t.Errorf("space on the last option picked %v, want it alone", a.picked)
	}
}
