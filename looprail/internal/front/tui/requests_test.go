package tui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

const inputsEvent = `{"event":"inputs","fields":[{"name":"slug","type":"string","description":"A short name for the branch.","min_length":1},{"name":"count","type":"int","min":1,"default":2}]}`

// answering runs the program over the panes on the events lines, in a
// run folder a runner holds as the screen attaches to it, waits until it
// shows a request, types keys, and waits until the run's replies hold want
// lines, which it gives, decoded, with the program as it was then.
func answering(t *testing.T, lines []string, want int, keys ...tea.Msg) ([]map[string]any, replayed) {
	t.Helper()
	dir := t.TempDir()
	claim, err := rundir.ClaimRun(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { claim.Release() })
	w, err := rundir.OpenEvents(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	for _, l := range lines {
		if err := w.Write([]byte(l)); err != nil {
			t.Fatal(err)
		}
	}
	tm := teatest.NewTestModel(t, newApp(panes, "test"), teatest.WithInitialTermSize(120, 40))
	t.Cleanup(func() { tm.Quit() })
	ctx, cancel := context.WithCancel(t.Context())
	attached := make(chan struct{})
	go func() {
		defer close(attached)
		attach.Attach(ctx, dir, attach.Adapt(viewer{send: tm.Send}))
	}()
	t.Cleanup(func() {
		cancel()
		<-attached
	})
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return strings.Contains(plain(string(b)), "tab to answer") },
		teatest.WithDuration(10*time.Second))
	for _, k := range keys {
		tm.Send(k)
	}
	var replies []map[string]any
	waitfor.WaitFor(t, "the replies", func() bool {
		b, _ := os.ReadFile(filepath.Join(dir, rundir.RepliesFile))
		replies = nil
		for _, l := range strings.Split(strings.TrimSpace(string(b)), "\n") {
			var r map[string]any
			if json.Unmarshal([]byte(l), &r) == nil {
				delete(r, "from")
				replies = append(replies, r)
			}
		}
		return len(replies) >= want
	})
	tm.Send(tea.KeyMsg{Type: tea.KeyCtrlC})
	return replies, replayed{a: tm.FinalModel(t, teatest.WithFinalTimeout(10*time.Second)).(*app)}
}

// typing is the keys that type text.
func typing(text string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)} }

var (
	ctrlEnter = tea.KeyMsg{Type: tea.KeyCtrlJ}
	nextField = tea.KeyMsg{Type: tea.KeyCtrlN}
)

func TestTheInputsFormSendsTheTypedValues(t *testing.T) {
	replies, r := answering(t, []string{`{"event":"run","state":"starting"}`, inputsEvent}, 1,
		press("shift+tab"), typing("fix-login"), nextField, typing("3"), ctrlEnter)
	if len(replies) != 1 {
		t.Fatalf("replies %v, want one", replies)
	}
	got := replies[0]
	inputs, _ := got["inputs"].(map[string]any)
	if inputs["slug"] != "fix-login" || inputs["count"] != 3.0 || len(inputs) != 2 || got["id"] == "" {
		t.Errorf("the inputs reply %v", got)
	}
	if r.a.st.Focus != "requests" {
		t.Errorf("the focus is on %q", r.a.st.Focus)
	}
}

func TestAFieldWhoseTextDoesNotConvertKeepsTheFormWithItsError(t *testing.T) {
	r := replay(t, panes, writeEvents(t, `{"event":"run","state":"starting"}`, inputsEvent),
		press("shift+tab"), typing("x"), nextField, typing("many"), ctrlEnter)
	form := r.shows("requests")
	if !strings.Contains(form, "! \"many\" is not") {
		t.Errorf("the form shows no error beside count:\n%s", form)
	}
}

func TestAnErrorForAFieldShowsBesideIt(t *testing.T) {
	r := replay(t, panes, writeEvents(t, `{"event":"run","state":"starting"}`, inputsEvent,
		`{"event":"error","error":"bad input","field":"slug","message":"\"\" is 0 characters, below min_length 1","reply":"r1"}`))
	form := r.shows("requests")
	lines := strings.Split(form, "\n")
	at := -1
	for i, l := range lines {
		if strings.Contains(l, "slug") && strings.Contains(l, "required") {
			at = i
		}
		if strings.Contains(l, "count") && strings.Contains(l, "default 2") && at >= 0 {
			between := strings.Join(lines[at:i], "\n")
			if !strings.Contains(between, `! "" is 0 characters, below min_length 1`) {
				t.Errorf("the error is not beside slug:\n%s", form)
			}
			return
		}
	}
	t.Errorf("the form shows no fields slug then count:\n%s", form)
}

func TestAChoiceKeySendsTheAnswerByTheQuestionsID(t *testing.T) {
	replies, _ := answering(t, []string{
		`{"event":"run","state":"running"}`,
		`{"event":"question","id":"q4","step":"approve","ask":"Ship **it**?","choices":["yes","no"]}`,
	}, 1, press("shift+tab"), press("2"))
	if len(replies) != 1 || replies[0]["answer"] != "q4" || replies[0]["action"] != "no" || replies[0]["text"] != nil {
		t.Errorf("replies %v, want the answer no to q4", replies)
	}
}

func TestATextAnswerIsSentWithCtrlEnter(t *testing.T) {
	replies, _ := answering(t, []string{
		`{"event":"run","state":"running"}`,
		`{"event":"question","id":"q1","step":"name","ask":"What is it called?"}`,
	}, 1, press("shift+tab"), press("enter"), typing("Login fix"), ctrlEnter)
	if len(replies) != 1 || replies[0]["answer"] != "q1" || replies[0]["text"] != "Login fix" || replies[0]["action"] != nil {
		t.Errorf("replies %v, want the text answer to q1", replies)
	}
}

func TestACheckpointTakesContinueOrStartOver(t *testing.T) {
	checkpoint := `{"event":"checkpoint","dir":"/w/.looprail/runs/x","saved":"2026-11-24T10:00:00Z","finished":["plan"]}`
	replies, r := answering(t, []string{`{"event":"run","state":"starting"}`, checkpoint}, 1, press("shift+tab"), press("s"))
	if len(replies) != 1 || replies[0]["continue"] != false {
		t.Errorf("replies %v, want continue false", replies)
	}
	if shown := r.shows("requests"); !strings.Contains(shown, "Finished: plan.") || !strings.Contains(shown, "/w/.looprail/runs/x") {
		t.Errorf("the checkpoint shows:\n%s", shown)
	}
	proceed := `{"event":"proceed","dir":"/w/.looprail/runs/x","why":"the looprail file changed since the checkpoint"}`
	replies, _ = answering(t, []string{`{"event":"run","state":"starting"}`, checkpoint, proceed}, 1, press("shift+tab"), press("c"))
	if len(replies) != 1 || replies[0]["continue"] != true {
		t.Errorf("replies %v, want continue true", replies)
	}
}

func TestTwoQuestionsAreListedAndAClosedOneLeavesTheList(t *testing.T) {
	asked := []string{
		`{"event":"run","state":"running"}`,
		`{"event":"question","id":"q1","step":"approve","ask":"Ship it?","choices":["yes","no"]}`,
		`{"event":"question","id":"q2","step":"name","item":1,"ask":"What is it called?"}`,
	}
	both := replay(t, panes, writeEvents(t, asked...)).shows("requests")
	for _, want := range []string{"2 requests wait", "> Step approve asks", "  Step name[1] asks", "Ship it?"} {
		if !strings.Contains(both, want) {
			t.Errorf("the pane shows no %q:\n%s", want, both)
		}
	}
	moved := replay(t, panes, writeEvents(t, asked...), press("shift+tab"), press("j")).shows("requests")
	if !strings.Contains(moved, "> Step name[1] asks") || !strings.Contains(moved, "What is it called?") {
		t.Errorf("j did not select the second question:\n%s", moved)
	}
	closed := replay(t, panes, writeEvents(t, append(asked, `{"event":"closed","id":"q1","reply":"r1"}`)...)).shows("requests")
	if strings.Contains(closed, "approve") || strings.Contains(closed, "requests wait") || !strings.Contains(closed, "Step name[1] asks") {
		t.Errorf("the closed question is still listed:\n%s", closed)
	}
	gone := replay(t, panes, writeEvents(t, append(asked, `{"event":"closed","id":"q1"}`, `{"event":"closed","id":"q2"}`)...))
	if gone.shows("requests") != "" {
		t.Errorf("the pane is open with no request:\n%s", gone.screenText())
	}
}

func TestAFailureIsListedAndOpenedForTheFailurePane(t *testing.T) {
	r := replay(t, panes, writeEvents(t,
		`{"event":"run","state":"running"}`,
		`{"event":"step","step":"ci","status":"failed","error":"exit status 1"}`,
		`{"event":"question","id":"q1","step":"ci","ask":"Step ci failed. Continue, or stop?","choices":["retry","skip","stop"],"failure":{"error":"run[0] (sh ci.sh) exited 1"}}`,
	), press("shift+tab"), press("enter"))
	shown := r.shows("requests")
	if !strings.Contains(shown, "Step ci failed") || !strings.Contains(shown, "run[0] (sh ci.sh) exited 1") || !strings.Contains(shown, "failure pane") {
		t.Errorf("the failure shows:\n%s", shown)
	}
	if r.a.st.Opened != "ci" {
		t.Errorf("enter opened %q, want ci", r.a.st.Opened)
	}
}

func TestARefusalShowsInThePane(t *testing.T) {
	run := runmodel.New()
	run.Apply(&events.Question{ID: "q2", Step: "approve", Ask: "Ship it?", Choices: []string{"yes", "no"}})
	run.Apply(&events.Error{Error: events.NotWaiting, ID: "q2", Message: "q2 was answered elsewhere", Reply: "r-mine"})
	run.Apply(&events.Error{Error: events.Refused, Message: "not this one", Reply: "r-other"})
	p := newRequestsPane()
	p.at, p.sent["q2"] = "q2", "r-mine"
	st := &State{Run: run, Focus: "requests"}
	p.Update(changedMsg{run: run}, st)
	shown := plain(p.View(st, 100, 30))
	if !strings.Contains(shown, "The run no longer waits for this: q2 was answered elsewhere") || strings.Contains(shown, "not this one") {
		t.Errorf("the pane shows:\n%s", shown)
	}
}

// writeEvents is an events.jsonl of lines.
func writeEvents(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), rundir.EventsFile)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}
