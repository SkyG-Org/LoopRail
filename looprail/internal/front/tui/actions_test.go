package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

const (
	designed   = `{"event":"design","looprail":"w","path":"/w/w.toml","steps":[{"step":"approve","kind":"human"},{"step":"ci","kind":"shell"}],"limits":{"shell":2}}`
	controlled = `{"event":"run","state":"running","controls":true,"operator":true}`
	ciFailed   = `{"event":"step","step":"ci","status":"failed","error":"exit status 1"}`
	ciAsks     = `{"event":"question","id":"q9","step":"ci","ask":"Step ci failed. Continue, or stop?","choices":["retry","skip","stop","feedback","ask"],"failure":{"error":"run[0] (sh ci.sh) exited 1"}}`
	approveAsk = `{"event":"question","id":"q4","step":"approve","ask":"Ship it?","choices":["yes","no"]}`
)

func TestTheKeySheetListsEveryKeyOfTheActionTable(t *testing.T) {
	d := drive(t, 120, designed, controlled)
	d.press("?")
	if d.a.overlay != overlayKeys {
		t.Fatalf("? opened %q", d.a.overlay)
	}
	sheet := strings.Join(d.a.sheet(), "\n")
	for _, act := range d.a.actions() {
		if len(act.keys) == 0 {
			continue
		}
		if !strings.Contains(sheet, act.name) || !strings.Contains(sheet, keyText(act.keys[0])) {
			t.Errorf("the key sheet does not list %q with %q", act.name, act.keys[0])
		}
	}
	for _, k := range boxKeys {
		if !strings.Contains(sheet, k[1]) {
			t.Errorf("the key sheet does not list the box's %q", k[0])
		}
	}
	if screen := d.screen(); !strings.Contains(screen, "Every key") {
		t.Errorf("the screen does not draw the sheet:\n%s", screen)
	}
	d.press("x")
	if d.a.overlay != "" {
		t.Error("a key did not close the sheet")
	}
}

func TestTheActionListFiltersTheActionsThatApplyAndEnterDoesOne(t *testing.T) {
	d := drive(t, 120, designed, controlled)
	d.press("ctrl+p")
	if d.a.overlay != overlayActions {
		t.Fatalf("ctrl+p opened %q", d.a.overlay)
	}
	var want []string
	for _, act := range d.a.actions() {
		if act.when(d.a) && act.name != "List every action" {
			want = append(want, act.name)
		}
	}
	var got []string
	for _, act := range d.a.matches() {
		got = append(got, act.name)
	}
	if !slices.Equal(got, want) || !slices.Contains(got, "Show Trail") || slices.Contains(got, "Resume the run") {
		t.Errorf("the action list holds %q, want the actions that apply %q", got, want)
	}
	for _, r := range "trail" {
		d.press(string(r))
	}
	if m := d.a.matches(); len(m) == 0 || m[0].name != "Show Trail" {
		t.Fatalf("the filter trail leaves %d actions", len(m))
	}
	if screen := d.screen(); !strings.Contains(screen, "> trail") || !strings.Contains(screen, "▸ Show Trail") {
		t.Errorf("the action list draws:\n%s", screen)
	}
	d.press("enter")
	if d.a.overlay != "" || d.a.view != "Trail" {
		t.Errorf("Enter on Show Trail left the overlay %q and the view %q", d.a.overlay, d.a.view)
	}

	k := drive(t, 120, designed, controlled)
	k.press("ctrl+p", "k", "i", "l", "l", "enter")
	if k.a.dialog == nil || k.a.dialog.title != "Kill the run?" {
		t.Error("the action list did not open the kill confirm")
	}
}

func TestCtrlPFromTheBoxComesBackToIt(t *testing.T) {
	d := drive(t, 120, designed, controlled, approveAsk)
	d.after(time.Second)
	d.press("ctrl+p")
	if d.a.overlay != overlayActions || d.a.boxed {
		t.Fatalf("ctrl+p in the box: overlay %q, boxed %v", d.a.overlay, d.a.boxed)
	}
	d.press("esc")
	if d.a.overlay != "" || !d.a.boxed {
		t.Errorf("Esc in the action list: overlay %q, boxed %v", d.a.overlay, d.a.boxed)
	}
}

// enterTwice is the one key two actions share: Enter brings back the box
// while it waits dimmed, and opens what is selected otherwise.
var enterTwice = map[string]bool{"Answer what the run asks|Open what is selected": true}

func TestNoKeyMeansTwoThingsAmongTheActionsThatApply(t *testing.T) {
	for name, keys := range map[string][]string{"steps": nil, "a step opened": {"enter"}, "trail": {"tab"}, "operator": {"tab", "tab"}, "setup": {"tab", "tab", "tab"}} {
		t.Run(name, func(t *testing.T) {
			d := drive(t, 120, designed, controlled)
			d.press(keys...)
			seen := map[string]string{}
			for _, act := range d.a.actions() {
				if !act.when(d.a) {
					continue
				}
				for _, k := range act.keys {
					if other, ok := seen[k]; ok && !(k == "enter" && enterTwice[other+"|"+act.name]) {
						t.Errorf("%s does both %q and %q", k, other, act.name)
					}
					seen[k] = act.name
				}
			}
		})
	}
}

func TestTheFooterFitsEightyColumnsAndEndsWithTheKeys(t *testing.T) {
	for name, c := range map[string]struct {
		lines []string
		keys  []string
	}{
		"the steps":          {lines: []string{designed, controlled}},
		"a step opened":      {lines: []string{designed, controlled}, keys: []string{"enter"}},
		"the trail":          {lines: []string{designed, controlled}, keys: []string{"tab"}},
		"the operator":       {lines: []string{designed, controlled}, keys: []string{"tab", "tab"}},
		"a question":         {lines: []string{designed, controlled, approveAsk}},
		"a question later":   {lines: []string{designed, controlled, approveAsk}, keys: []string{"esc"}},
		"a failure":          {lines: []string{designed, controlled, ciFailed, ciAsks}},
		"two requests":       {lines: []string{designed, controlled, approveAsk, ciFailed, ciAsks}},
		"the kill confirm":   {lines: []string{designed, controlled}, keys: []string{"K"}},
		"the inputs' button": {lines: []string{`{"event":"run","state":"starting"}`, inputsEvent}, keys: []string{"enter", "enter"}},
	} {
		t.Run(name, func(t *testing.T) {
			d := drive(t, 80, c.lines...)
			d.after(time.Second)
			d.press(c.keys...)
			foot := d.footer()
			if w := lipgloss.Width(foot); w > 80 || strings.Contains(foot, "…") {
				t.Errorf("the footer is %d columns: %q", w, foot)
			}
			if !strings.HasSuffix(foot, suffix) {
				t.Errorf("the footer %q does not end with %q", foot, suffix)
			}
			for _, l := range strings.Split(d.screen(), "\n") {
				if w := lipgloss.Width(l); w > 80 {
					t.Errorf("a line is %d columns: %q", w, l)
				}
			}
		})
	}
}

func TestTheFooterKeepsTheViewPauseKillAndLeaveKeysAtEightyColumns(t *testing.T) {
	for name, c := range map[string]struct {
		keys []string
		want []string
	}{
		"the steps":        {want: []string{"tab view", "p pause", "K kill", "q leave"}},
		"a step opened":    {keys: []string{"enter"}, want: []string{"tab view", "p pause", "K kill", "q leave"}},
		"the trail":        {keys: []string{"tab"}, want: []string{"tab view", "p pause", "K kill", "q leave"}},
		"the operator":     {keys: []string{"tab", "tab"}, want: []string{"tab view", "p pause", "K kill", "q leave"}},
		"paused":           {want: []string{"tab view", "p resume", "K kill", "q leave"}},
		"a question later": {keys: []string{"esc"}, want: []string{"a answer", "tab view", "p pause", "K kill", "q leave"}},
	} {
		t.Run(name, func(t *testing.T) {
			lines := []string{designed, controlled}
			if name == "a question later" {
				lines = append(lines, approveAsk)
			}
			d := drive(t, 80, lines...)
			d.after(time.Second)
			d.press(c.keys...)
			if name == "paused" {
				d.feed(`{"event":"run","state":"running","controls":true,"operator":true,"pause":"paused"}`)
			}
			foot := d.footer()
			for _, w := range c.want {
				if !strings.Contains(foot, w) {
					t.Errorf("the footer %q has no %q", foot, w)
				}
			}
		})
	}
}

// failsLoud is a failure with a long output and the operator's answer,
// more than the box has room for at 80 by 24.
var failsLoud = func() string {
	out := strings.Repeat(`line of output\n`, 60) + `boom`
	return `{"event":"question","id":"q9","step":"ci","ask":"Step ci failed. Continue, or stop?","choices":["retry","skip","stop","feedback","ask","fix"],"failure":{"error":"run[0] (echo boom; exit 1) exited 1","output":"` + out + `","log":"/w/.looprail/runs/w-ab12/logs/1/ci~1","operator":{"verdict":"answer","what_happened":"The step echoed boom and exited 1, as its command says it does every time.","likely_cause":"The command fails on purpose.","confidence":"high","recommended":{"choice":"fix","text":"Change the command to exit 0.","evidence":"exit 1"},"fix":{"number":1,"kind":"shell","description":"Run the command without the exit.","commands":["echo boom"]},"looked_at":["ci.sh"]}}}`
}()

// longInputs is an inputs form of more fields than the box has room for.
var longInputs = func() string {
	var fields []string
	for i := range 16 {
		fields = append(fields, `{"name":"field`+strconv.Itoa(i)+`","description":"Field number `+strconv.Itoa(i)+` of the form.","schema":{"type":"string"}}`)
	}
	return `{"event":"inputs","fields":[` + strings.Join(fields, ",") + `]}`
}()

func TestTheScreenIsNeverTallerThanTheTerminalWithARequestOpen(t *testing.T) {
	passed := `{"event":"step","step":"approve","status":"passed"}`
	starting := `{"event":"run","state":"starting"}`
	choices := []string{"Retry ci", "Skip", "Stop the run", "Feedback…", "Ask the agent…"}
	for name, c := range map[string]struct {
		lines []string
		keys  []string
		want  []string
	}{
		"a failure":                  {lines: []string{designed, controlled, passed, ciFailed, ciAsks}, want: choices},
		"a failure with much to say": {lines: []string{designed, controlled, passed, ciFailed, failsLoud}, want: append([]string{"Run fix-1"}, choices...)},
		"its output scrolled":        {lines: []string{designed, controlled, passed, ciFailed, failsLoud}, keys: []string{"pgup", "pgup"}, want: append([]string{"Run fix-1"}, choices...)},
		"a long inputs form":         {lines: []string{designed, starting, longInputs}, want: []string{"▸ field0"}},
		"the form's last field":      {lines: []string{designed, starting, longInputs}, keys: slices.Repeat([]string{"enter"}, 15), want: []string{"▸ field15"}},
	} {
		for _, size := range [][2]int{{80, 24}, {100, 30}, {60, 14}, {40, 8}} {
			t.Run(fmt.Sprintf("%s at %dx%d", name, size[0], size[1]), func(t *testing.T) {
				d := drive(t, size[0], c.lines...)
				d.a.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				d.after(time.Second)
				d.press(c.keys...)
				screen := d.screen()
				lines := strings.Split(screen, "\n")
				if len(lines) > size[1] {
					t.Errorf("the screen is %d lines in a terminal of %d:\n%s", len(lines), size[1], screen)
				}
				if foot := d.footer(); !strings.Contains(foot, "actions") {
					t.Errorf("the last line is not the footer: %q", foot)
				}
				if size[1] < 24 {
					return
				}
				if !strings.HasPrefix(lines[0], "w ") || !strings.Contains(lines[0], "looprail test") {
					t.Errorf("the first line is not the header's: %q", lines[0])
				}
				for _, w := range c.want {
					if !strings.Contains(screen, w) {
						t.Errorf("the screen shows no %q:\n%s", w, screen)
					}
				}
			})
		}
	}
}

func TestLeavingARunThatGoesOnAsksFirst(t *testing.T) {
	d := drive(t, 120, designed, controlled)
	d.a.untilOver = true
	d.press("q")
	if d.a.dialog == nil || d.a.dialog.title != "Leave this screen?" || d.a.left {
		t.Fatal("q on a run that goes on did not ask first")
	}
	if screen := d.screen(); !strings.Contains(screen, "▸ 1  Stay here") || !strings.Contains(screen, "2  Leave; the run keeps going in the background") {
		t.Errorf("the leave prompt does not select Stay first:\n%s", screen)
	}
	d.press("esc")
	if d.a.dialog != nil || d.a.left {
		t.Fatal("Esc did not stay")
	}
	d.press("ctrl+c", "2")
	if !d.a.left || !d.a.keep {
		t.Errorf("leaving the run going: left %v, keep %v", d.a.left, d.a.keep)
	}
	k := drive(t, 120, designed, controlled)
	k.a.untilOver = true
	k.press("q", "3")
	if !k.a.left || k.a.keep {
		t.Errorf("leaving and killing the run: left %v, keep %v", k.a.left, k.a.keep)
	}
	s := drive(t, 120, designed, controlled)
	s.press("q")
	if s.a.dialog != nil || !s.a.left {
		t.Error("q on a followed run did not leave at once")
	}
}

// Only a wait on until.signal that takes a signal now offers Release and
// Fail, each behind a confirm; no other wait has a way to end it.
func TestOnlyASignalWaitOffersReleaseAndFail(t *testing.T) {
	for _, until := range []string{"file", "command", "api", "signal"} {
		t.Run(until, func(t *testing.T) {
			takes := strconv.FormatBool(until == "signal")
			d := drive(t, 160, `{"event":"design","looprail":"w","steps":[{"step":"window","kind":"wait","wait":{"until":"`+until+`"}}]}`,
				`{"event":"run","state":"running","controls":true}`, `{"event":"step","step":"window","status":"running","loops":1}`,
				`{"event":"question","id":"q1","step":"window","waiting_on":"wait","description":"the window","until":"`+until+`","takes_signal":`+takes+`}`)
			offered := slices.ContainsFunc(d.a.actions(), func(act action) bool {
				return (act.name == "Release the wait step" || act.name == "Fail the wait step") && act.when(d.a)
			})
			if offered != (until == "signal") || strings.Contains(d.footer(), "R release") != (until == "signal") {
				t.Fatalf("a wait on until.%s offers Release or Fail: %v; the footer: %q", until, offered, d.footer())
			}
			d.press("R")
			if until != "signal" {
				if d.a.dialog != nil {
					t.Errorf("R on a wait on until.%s opened %q", until, d.a.dialog.title)
				}
				return
			}
			if d.a.dialog == nil || d.a.dialog.title != "Release step window?" {
				t.Fatalf("R opened %+v", d.a.dialog)
			}
			d.press("esc", "F")
			if d.a.dialog == nil || d.a.dialog.title != "Fail step window?" || !strings.Contains(d.screen(), "3  Fail it with a message") {
				t.Errorf("F opened %+v:\n%s", d.a.dialog, d.screen())
			}
		})
	}
}

// Fail with a message and Release each send the signal reply once
// confirmed, through the run's folder, and show what came of it: a refusal
// with its reason, which leaves the step waiting, and the release taken.
func TestReleaseAndFailSendTheSignalAndShowWhatCameOfIt(t *testing.T) {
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
	write := func(lines ...string) {
		for _, l := range lines {
			if err := w.Write([]byte(l)); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(`{"event":"design","looprail":"deploy","steps":[{"step":"window","kind":"wait","description":"The release window","wait":{"until":"signal"}}]}`,
		`{"event":"run","state":"running","controls":true}`, `{"event":"step","step":"window","status":"running","loops":1}`,
		`{"event":"question","id":"q1","step":"window","waiting_on":"wait","description":"The release window","until":"signal","takes_signal":true}`)
	tm := teatest.NewTestModel(t, testApp(panes), teatest.WithInitialTermSize(160, 40))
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
	shows := func(want string) {
		t.Helper()
		teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return strings.Contains(plain(string(b)), want) }, teatest.WithDuration(10*time.Second))
	}
	signal := func(n int) map[string]any {
		t.Helper()
		var r map[string]any
		waitfor.WaitFor(t, "the signal reply", func() bool {
			b, _ := os.ReadFile(filepath.Join(dir, rundir.RepliesFile))
			lines := strings.Split(strings.TrimSpace(string(b)), "\n")
			return len(lines) >= n && json.Unmarshal([]byte(lines[n-1]), &r) == nil
		})
		return r
	}
	shows("R release")
	for _, k := range []tea.Msg{press("F"), press("3"), typing("too slow"), press("enter")} {
		tm.Send(k)
	}
	if r := signal(1); r["signal"] != "window" || r["fail"] != true || r["message"] != "too slow" {
		t.Fatalf("Fail sent %v", r)
	} else {
		write(`{"event":"error","error":"refused","message":"step window is not waiting: it has settled","reply":"` + r["id"].(string) + `"}`)
	}
	shows("the run refused the failure to step window: step window is not waiting: it has settled")
	tm.Send(press("R"))
	shows("Release step window?")
	tm.Send(press("2"))
	if r := signal(2); r["signal"] != "window" || r["fail"] != nil || r["message"] != nil {
		t.Fatalf("Release sent %v", r)
	} else {
		write(`{"event":"signal","signal":"window","outcome":"taken","reply":"`+r["id"].(string)+`"}`, `{"event":"closed","id":"q1"}`,
			`{"event":"step","step":"window","status":"passed","loops":1}`)
	}
	shows("step window took the release")
	tm.Send(ctrlC)
	final := plain(tm.FinalModel(t, teatest.WithFinalTimeout(10*time.Second)).(*app).View())
	if !strings.Contains(final, "Ended        its condition held") || strings.Contains(final, "R release") {
		t.Errorf("once released the screen is:\n%s", final)
	}
}
