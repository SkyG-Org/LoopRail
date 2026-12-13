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
	"github.com/SkyG-Org/Looprail/looprail/internal/front/content"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

const inputsEvent = `{"event":"inputs","fields":[{"name":"slug","description":"A short name for the branch.","schema":{"type":"string","minLength":1}},{"name":"count","default":2,"schema":{"type":"integer","minimum":1}}]}`

// answering runs the program over the panes on the events lines, in a
// run folder a runner holds as the screen attaches to it, waits until the
// box shows a request, types keys, and waits until the run's replies hold
// want lines, which it gives, decoded, with the program as it was then.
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
	tm := teatest.NewTestModel(t, testApp(panes), teatest.WithInitialTermSize(120, 40))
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
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return strings.Contains(plain(string(b)), "esc answer later") },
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
	tm.Send(ctrlC)
	return replies, replayed{a: tm.FinalModel(t, teatest.WithFinalTimeout(10*time.Second)).(*app)}
}

// typing is the keys that type text.
func typing(text string) tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)} }

// driven is the program driven a message at a time, with no terminal and
// its commands left unrun, on a clock the test moves.
type driven struct {
	t     *testing.T
	a     *app
	run   *runmodel.Run
	clock time.Time
}

func drive(t *testing.T, width int, lines ...string) *driven {
	t.Helper()
	d := &driven{t: t, a: newApp(panes, "test"), run: runmodel.New(), clock: time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)}
	d.a.now = func() time.Time { return d.clock }
	d.a.Update(tea.WindowSizeMsg{Width: width, Height: 30})
	d.a.Update(attachedMsg{reader: content.Open(t.TempDir()), reply: func([]byte) error { return nil }})
	d.feed(lines...)
	return d
}

func (d *driven) feed(lines ...string) {
	d.t.Helper()
	for _, raw := range lines {
		line, err := events.Decode([]byte(raw))
		if err != nil {
			d.t.Fatal(err)
		}
		if c := d.run.Apply(line.Value); !c.Empty() {
			d.a.Update(changedMsg{run: d.run.Clone(), change: c})
		}
	}
}

func (d *driven) press(names ...string) {
	for _, n := range names {
		d.a.Update(press(n))
	}
}

// after moves the clock on by by.
func (d *driven) after(by time.Duration) { d.clock = d.clock.Add(by) }

func (d *driven) screen() string { return plain(d.a.View()) }

func (d *driven) requests() *requestsPane { return d.a.requests() }

// footer is the screen's last line.
func (d *driven) footer() string {
	lines := strings.Split(d.screen(), "\n")
	return strings.TrimRight(lines[len(lines)-1], " ")
}

func TestTheInputsFormIsFocusedWhenTheRunOpensWithInputsMissing(t *testing.T) {
	d := drive(t, 120, `{"event":"run","state":"starting"}`, inputsEvent)
	if !d.a.boxed || d.a.st.Focus != "requests" {
		t.Fatalf("the box has the keys %v, the focus is on %q", d.a.boxed, d.a.st.Focus)
	}
	d.after(time.Second)
	screen := d.screen()
	for _, want := range []string{"The run needs its inputs", "▸ slug", "[ Start the run now? ]    [ Cancel ]", "● 1 needs you", "enter next field"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen shows no %q:\n%s", want, screen)
		}
	}
	d.press("f", "i", "x")
	if got := d.requests().form(d.run.Requests[0]).fields[0].value(); got != "fix" {
		t.Errorf("the first field holds %q, want what was typed", got)
	}
}

func TestEnterWalksTheFieldsToTheButtonAndOnlyTheButtonSends(t *testing.T) {
	d := drive(t, 120, `{"event":"run","state":"starting"}`, inputsEvent)
	d.after(time.Second)
	r := d.run.Requests[0]
	p := d.requests()
	d.press("f", "i", "x", "enter")
	if f := p.form(r); f.at != 1 || p.sent[r.ID] != "" {
		t.Fatalf("Enter on the first field went to %d and sent %q", f.at, p.sent[r.ID])
	}
	d.press("3", "enter")
	if f := p.form(r); f.at != 2 || p.sent[r.ID] != "" {
		t.Fatalf("Enter on the last field went to %d and sent %q", f.at, p.sent[r.ID])
	}
	if foot := d.footer(); !strings.HasPrefix(foot, "enter starts the run") || !strings.HasSuffix(foot, suffix) {
		t.Errorf("the footer on the button: %q", foot)
	}
	d.press("tab", "down")
	if f := p.form(r); f.at != 3 || p.sent[r.ID] != "" {
		t.Fatalf("the moves past Start left the keys on %d, sent %q, want Cancel", f.at, p.sent[r.ID])
	}
	if !strings.Contains(d.screen(), "[ Start the run now? ]  ▸ [ Cancel ]") {
		t.Errorf("the screen does not mark Cancel:\n%s", d.screen())
	}
	if foot := d.footer(); !strings.HasPrefix(foot, "enter cancels the run") {
		t.Errorf("the footer on Cancel: %q", foot)
	}
	d.press("up", "up", "shift+tab", "tab", "down")
	if f := p.form(r); f.at != 2 || p.sent[r.ID] != "" {
		t.Fatalf("the moves left the keys on %d, sent %q", f.at, p.sent[r.ID])
	}
	d.press("enter")
	if p.sent[r.ID] == "" {
		t.Error("Enter on the button sent nothing")
	}
}

func TestCancelOnTheInputsFormSendsTheDecliningReply(t *testing.T) {
	replies, _ := answering(t, []string{`{"event":"run","state":"starting"}`, inputsEvent}, 1,
		typing("fix-login"), press("enter"), press("enter"), press("tab"), press("enter"))
	if len(replies) != 1 {
		t.Fatalf("replies %v, want one", replies)
	}
	got := replies[0]
	if got["cancel"] != true || got["inputs"] != nil || got["id"] == "" {
		t.Errorf("the inputs reply %v, want cancel true and no values", got)
	}
}

func TestTheInputsFormSendsTheTypedValues(t *testing.T) {
	replies, r := answering(t, []string{`{"event":"run","state":"starting"}`, inputsEvent}, 1,
		typing("fix-login"), press("enter"), typing("3"), press("enter"), press("enter"))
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

func TestAStringFieldTakesNewLinesAndPastedLines(t *testing.T) {
	d := drive(t, 120, `{"event":"run","state":"starting"}`, inputsEvent)
	d.after(time.Second)
	d.press("a", "alt+enter", "b", "ctrl+j", "c")
	d.a.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d\ne"), Paste: true})
	if got := d.requests().form(d.run.Requests[0]).fields[0].value(); got != "a\nb\ncd\ne" {
		t.Errorf("the field holds %q", got)
	}
}

func TestAnInputWithValuesIsPickedWithTheArrows(t *testing.T) {
	d := drive(t, 120, `{"event":"run","state":"starting"}`,
		`{"event":"inputs","fields":[{"name":"mode","default":"fast","schema":{"type":"string","enum":["fast","thorough"]}}]}`)
	d.after(time.Second)
	in := d.requests().form(d.run.Requests[0]).fields[0]
	d.press("x", "right")
	if got := in.value(); got != "fast" {
		t.Errorf("x then → picked %q, want fast", got)
	}
	d.press("right")
	if got := in.value(); got != "thorough" {
		t.Errorf("→ again picked %q", got)
	}
	if foot := d.footer(); !strings.Contains(foot, "←/→ pick") {
		t.Errorf("the footer on a picked input: %q", foot)
	}
}

func TestAFieldWhoseTextDoesNotConvertKeepsTheFormWithTheFocusOnIt(t *testing.T) {
	d := drive(t, 120, `{"event":"run","state":"starting"}`, inputsEvent)
	d.after(time.Second)
	r := d.run.Requests[0]
	d.press("x", "enter", "m", "a", "n", "y", "enter", "enter")
	p := d.requests()
	if f := p.form(r); f.at != 1 || p.sent[r.ID] != "" {
		t.Errorf("the keys are on %d and the form sent %q", f.at, p.sent[r.ID])
	}
	if form := plain(p.View(&d.a.st, 120, 30)); !strings.Contains(form, "! \"many\" is not") {
		t.Errorf("the form shows no error under count:\n%s", form)
	}
}

func TestAnErrorFromTheRunMovesTheFocusToItsField(t *testing.T) {
	d := drive(t, 120, `{"event":"run","state":"starting"}`, inputsEvent)
	d.after(time.Second)
	r := d.run.Requests[0]
	p := d.requests()
	d.press("enter", "enter", "enter")
	id := p.sent[r.ID]
	if id == "" {
		t.Fatal("the form sent nothing")
	}
	d.feed(`{"event":"error","error":"bad input","field":"slug","message":"\"\" is 0 characters, below min_length 1","reply":"` + id + `"}`)
	if f := p.form(r); f.at != 0 {
		t.Errorf("the keys are on %d, want the slug the run found wrong", f.at)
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

func TestKeysInTheFirstMomentsAfterTheBoxTookThemAreDropped(t *testing.T) {
	d := drive(t, 120, `{"event":"run","state":"running"}`)
	d.feed(`{"event":"question","id":"q4","step":"approve","ask":"Ship it?","choices":["yes","no"]}`)
	if !d.a.boxed {
		t.Fatal("the question did not take the keys")
	}
	p := d.requests()
	d.after(500 * time.Millisecond)
	d.press("2", "down", "esc")
	if l := p.list(d.run.Requests[0]); p.sent["q4"] != "" || l.at != 0 || !d.a.boxed {
		t.Fatalf("a key 500ms after the box took the keys moved it to %d, sent %q, boxed %v", l.at, p.sent["q4"], d.a.boxed)
	}
	if foot := d.footer(); !strings.Contains(foot, "in a moment") {
		t.Errorf("the footer while the keys are dropped: %q", foot)
	}
	d.after(400 * time.Millisecond)
	d.press("2")
	if p.sent["q4"] == "" {
		t.Error("a key 900ms after the box took the keys sent nothing")
	}
}

func TestTheBoxAPersonOpensTakesKeysAtOnce(t *testing.T) {
	d := drive(t, 120, `{"event":"run","state":"running"}`,
		`{"event":"question","id":"q4","step":"approve","ask":"Ship it?","choices":["yes","no"]}`)
	d.after(time.Second)
	d.press("esc", "a", "2")
	if d.requests().sent["q4"] == "" {
		t.Error("a key straight after a brought the box back was dropped")
	}
}

func TestEscAnswersLaterAndAOrEnterBringsTheBoxBack(t *testing.T) {
	d := drive(t, 120, `{"event":"run","state":"running"}`,
		`{"event":"question","id":"q4","step":"approve","ask":"Ship it?","choices":["yes","no"]}`)
	d.after(time.Second)
	d.press("esc")
	if d.a.boxed || d.a.st.Focus != "steps" {
		t.Fatalf("Esc left the keys with the box: boxed %v, focus %q", d.a.boxed, d.a.st.Focus)
	}
	screen := d.screen()
	if !strings.Contains(screen, "● Step approve asks") || !strings.Contains(screen, "a answers") || strings.Contains(screen, "Ship it?") {
		t.Errorf("the box answered later is not one line:\n%s", screen)
	}
	if foot := d.footer(); !strings.Contains(foot, "a answer") {
		t.Errorf("the footer names no a: %q", foot)
	}
	d.press("a")
	if !d.a.boxed {
		t.Error("a did not bring the box back")
	}
	d.press("esc", "enter")
	if !d.a.boxed {
		t.Error("Enter, with no step to open, did not bring the box back")
	}
	if d.requests().sent["q4"] != "" {
		t.Error("leaving the box and coming back answered the question")
	}
}

func TestEnterBringsTheBoxBackOverTheStepsAndOOpensTheStep(t *testing.T) {
	d := drive(t, 120, designed, controlled, approveAsk)
	d.after(time.Second)
	d.press("esc", "j")
	if d.a.boxed || !paneOf[*stepsPane](d.a, "steps").opens(&d.a.st) {
		t.Fatal("the box kept the keys, or the steps have no row to open")
	}
	if foot := d.footer(); !strings.Contains(foot, "a answer") || !strings.Contains(foot, "o open") || strings.Contains(foot, "enter open") {
		t.Errorf("the footer over a box answered later: %q", foot)
	}
	d.press("enter")
	if !d.a.boxed || d.a.st.Opened != "" {
		t.Fatalf("Enter over the steps: boxed %v, opened %q; want the box back", d.a.boxed, d.a.st.Opened)
	}
	d.press("esc", "o")
	if d.a.boxed || d.a.st.Opened != "ci" {
		t.Errorf("o over the steps: boxed %v, opened %q; want ci opened", d.a.boxed, d.a.st.Opened)
	}
	if d.requests().sent["q4"] != "" {
		t.Error("bringing the box back answered the question")
	}
}

func TestARequestNeverTakesTheKeysFromAPersonTypingOrInAnOverlay(t *testing.T) {
	design := `{"event":"design","looprail":"w","path":"/w/w.toml","steps":[{"step":"approve","kind":"human"}]}`
	asks := `{"event":"question","id":"q4","step":"approve","ask":"Ship it?","choices":["yes","no"]}`
	d := drive(t, 120, design, `{"event":"run","state":"running"}`)
	d.press("/")
	d.feed(asks)
	if d.a.boxed {
		t.Fatal("the question took the keys from the filter being typed")
	}
	d.press("a", "p", "?", "q")
	if steps := paneOf[*stepsPane](d.a, "steps"); steps.filter != "ap?q" || d.a.left {
		t.Errorf("the filter holds %q, left %v; want what was typed", steps.filter, d.a.left)
	}
	if foot := d.footer(); !strings.HasSuffix(foot, typingSuffix) {
		t.Errorf("the footer while the filter is typed: %q", foot)
	}
	d.press("ctrl+p", "esc")
	if d.a.boxed || d.a.overlay != "" {
		t.Fatal("the question took the keys from the filter after the action list")
	}
	d.press("backspace", "backspace")
	d.press("enter")
	if !d.a.boxed {
		t.Error("the question did not take the keys once the filter was done")
	}

	o := drive(t, 120, design, `{"event":"run","state":"running"}`)
	o.press("?")
	o.feed(asks)
	if o.a.boxed || o.a.overlay != overlayKeys {
		t.Fatal("the question took the keys from the key sheet")
	}
	o.press("x")
	if !o.a.boxed {
		t.Error("the question did not take the keys once the sheet closed")
	}
}

func TestAQuestionsChoicesAreAListPickedByNumberOrConfirmed(t *testing.T) {
	asks := []string{
		`{"event":"run","state":"running"}`,
		`{"event":"question","id":"q4","step":"approve","ask":"Ship **it**?","choices":["yes","no"]}`,
	}
	for name, keys := range map[string][]tea.Msg{"by its number": presses("2"), "moved to and confirmed": presses("down", "enter")} {
		t.Run(name, func(t *testing.T) {
			replies, r := answering(t, asks, 1, keys...)
			if len(replies) != 1 || replies[0]["answer"] != "q4" || replies[0]["action"] != "no" || replies[0]["text"] != nil {
				t.Errorf("replies %v, want the answer no to q4", replies)
			}
			box := r.screenText()
			for _, want := range []string{"1  yes", "2  no", "3  Type another answer…"} {
				if !strings.Contains(box, want) {
					t.Errorf("the box shows no %q:\n%s", want, box)
				}
			}
		})
	}
}

func TestATypedAnswerIsAChoiceWhoseLineEnterSends(t *testing.T) {
	replies, _ := answering(t, []string{
		`{"event":"run","state":"running"}`,
		`{"event":"question","id":"q1","step":"name","ask":"What is it called?"}`,
	}, 1, press("enter"), typing("Login fix"), press("enter"))
	if len(replies) != 1 || replies[0]["answer"] != "q1" || replies[0]["text"] != "Login fix" || replies[0]["action"] != nil {
		t.Errorf("replies %v, want the text answer to q1", replies)
	}
}

// The operator's command question shows the command, and its edit line
// starts with it, so run_edited sends the person's edit of it.
func TestTheOperatorsCommandIsRunEditedFromItsOwnText(t *testing.T) {
	replies, r := answering(t, []string{
		`{"event":"run","state":"running"}`,
		`{"event":"question","id":"q2","step":"","about":"operator_command","ask":"Run this:\n\n` + "```sh\\nmake test\\n```" + `","choices":["run","run_edited","decline"],"command":{"run":"make test","cwd":"/w"}}`,
	}, 1, press("2"), typing(" -v"), press("enter"))
	if len(replies) != 1 || replies[0]["answer"] != "q2" || replies[0]["action"] != "run_edited" || replies[0]["text"] != "make test -v" {
		t.Errorf("replies %v, want run_edited with make test -v", replies)
	}
	box := r.screenText()
	for _, want := range []string{"The operator asks you to run a command", "make test", "1  Run it", "3  Decline"} {
		if !strings.Contains(box, want) {
			t.Errorf("the box shows no %q:\n%s", want, box)
		}
	}
}

func TestEscLeavesTheLineAndKeepsTheQuestion(t *testing.T) {
	d := drive(t, 120, `{"event":"run","state":"running"}`,
		`{"event":"question","id":"q4","step":"approve","ask":"Ship it?","choices":["yes","no"]}`)
	d.after(time.Second)
	d.press("3", "o", "k")
	l := d.requests().list(d.run.Requests[0])
	if !l.typing || !d.a.boxTyping() || !strings.HasSuffix(d.footer(), typingSuffix) {
		t.Fatalf("3 opened no line: typing %v, footer %q", l.typing, d.footer())
	}
	d.press("esc")
	if l.typing || !d.a.boxed || d.requests().sent["q4"] != "" {
		t.Errorf("Esc on the line: typing %v, boxed %v, sent %q", l.typing, d.a.boxed, d.requests().sent["q4"])
	}
}

func TestACheckpointTakesContinueOrStartOver(t *testing.T) {
	checkpoint := `{"event":"checkpoint","dir":"/w/.looprail/runs/x","saved":"2026-11-24T10:00:00Z","finished":["plan"]}`
	replies, r := answering(t, []string{`{"event":"run","state":"starting"}`, checkpoint}, 1, press("2"))
	if len(replies) != 1 || replies[0]["continue"] != false {
		t.Errorf("replies %v, want continue false", replies)
	}
	if shown := r.shows("requests"); !strings.Contains(shown, "Finished: plan.") || !strings.Contains(shown, "/w/.looprail/runs/x") ||
		!strings.Contains(shown, "1  Continue from the checkpoint") || !strings.Contains(shown, "2  Start over") {
		t.Errorf("the checkpoint shows:\n%s", shown)
	}
	proceed := `{"event":"proceed","dir":"/w/.looprail/runs/x","why":"the looprail file changed since the checkpoint"}`
	replies, _ = answering(t, []string{`{"event":"run","state":"starting"}`, checkpoint, proceed}, 1, press("enter"))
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
	moved := replay(t, panes, writeEvents(t, asked...), press("ctrl+n"))
	if shown := moved.shows("requests"); !strings.Contains(shown, "> Step name[1] asks") || !strings.Contains(shown, "What is it called?") {
		t.Errorf("ctrl+n did not show the second question:\n%s", shown)
	}
	if screen := moved.screenText(); !strings.Contains(screen, "● 2 need you") || !strings.Contains(screen, "ctrl+n next request") {
		t.Errorf("the screen does not count both, or names no ctrl+n:\n%s", screen)
	}
	closed := replay(t, panes, writeEvents(t, append(asked, `{"event":"closed","id":"q1","reply":"r1"}`)...)).shows("requests")
	if strings.Contains(closed, "approve") || strings.Contains(closed, "requests wait") || !strings.Contains(closed, "Step name[1] asks") {
		t.Errorf("the closed question is still listed:\n%s", closed)
	}
	gone := replay(t, panes, writeEvents(t, append(asked, `{"event":"closed","id":"q1"}`, `{"event":"closed","id":"q2"}`)...))
	if gone.shows("requests") != "" || gone.a.boxed {
		t.Errorf("the pane is open with no request:\n%s", gone.screenText())
	}
}

func TestAFailureIsListedAndTheBoxShowsItsChoices(t *testing.T) {
	r := replay(t, panes, writeEvents(t,
		`{"event":"run","state":"running"}`,
		`{"event":"step","step":"ci","status":"failed","error":"exit status 1"}`,
		`{"event":"question","id":"q1","step":"ci","ask":"Step ci failed. Continue, or stop?","choices":["retry","skip","stop"],"failure":{"error":"run[0] (sh ci.sh) exited 1"}}`,
	))
	if shown := r.shows("requests"); !strings.Contains(shown, "Step ci failed") || !strings.Contains(shown, "run[0] (sh ci.sh) exited 1") {
		t.Errorf("the failure shows:\n%s", shown)
	}
	screen := r.screenText()
	for _, want := range []string{"ci failed", "What went wrong", "▸ 1  Retry ci", "2  Skip", "3  Stop the run"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the box shows no %q:\n%s", want, screen)
		}
	}
	if r.a.st.Focus != "failure" {
		t.Errorf("the focus is on %q, want the failure", r.a.st.Focus)
	}
}

func TestARefusalShowsInThePane(t *testing.T) {
	run := runmodel.New()
	run.Apply(&events.Question{ID: "q2", Step: "approve", Ask: "Ship it?", Choices: []string{"yes", "no"}})
	run.Apply(&events.Error{Error: events.NotWaiting, ID: "q2", Message: "q2 was answered elsewhere", Reply: "r-mine"})
	run.Apply(&events.Error{Error: events.Refused, Message: "not this one", Reply: "r-other"})
	p := newRequestsPane()
	p.sent["q2"] = "r-mine"
	st := &State{Run: run, Focus: "requests", Asking: "q2"}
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

func TestAnArrayFieldIsTypedAsJSONAndAWrongEntryShowsTheMessage(t *testing.T) {
	d := drive(t, 120, `{"event":"run","state":"starting"}`,
		`{"event":"inputs","fields":[{"name":"tags","schema":{"type":"array","items":{"type":"string"}}},{"name":"flag","schema":{"type":"boolean"}}]}`)
	d.after(time.Second)
	r := d.run.Requests[0]
	f := d.requests().form(r)
	if f.fields[0].area == nil || !f.fields[1].picked() {
		t.Fatalf("the controls are %+v and %+v", f.fields[0], f.fields[1])
	}
	d.press("[", "1", "]", "enter", "right", "enter", "enter")
	p := d.requests()
	if f := p.form(r); f.at != 0 || p.sent[r.ID] != "" {
		t.Errorf("the keys are on %d and the form sent %q", f.at, p.sent[r.ID])
	}
	if form := plain(p.View(&d.a.st, 120, 30)); !strings.Contains(form, "! [0]: 1 is not a string") {
		t.Errorf("the form shows no error under tags:\n%s", form)
	}
}
