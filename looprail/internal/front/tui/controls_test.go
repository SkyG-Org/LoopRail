package tui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/teatest"

	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// followed is a program that follows recorded event lines and records the
// replies its panes append.
type followed struct {
	t   *testing.T
	tm  *teatest.TestModel
	run *runmodel.Run
	mu  sync.Mutex
	got []string
}

func follows(t *testing.T, lines ...string) *followed {
	t.Helper()
	f := &followed{t: t, run: runmodel.New()}
	f.tm = teatest.NewTestModel(t, testApp(panes), teatest.WithInitialTermSize(120, 40))
	f.tm.Send(attachedMsg{reply: func(reply []byte) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.got = append(f.got, string(reply))
		return nil
	}})
	f.feed(lines...)
	return f
}

// feed applies recorded event lines, as attach does, and gives the program
// the change.
func (f *followed) feed(lines ...string) {
	f.t.Helper()
	for _, raw := range lines {
		line, err := events.Decode([]byte(raw))
		if err != nil {
			f.t.Fatal(err)
		}
		if c := f.run.Apply(line.Value); !c.Empty() {
			f.tm.Send(changedMsg{run: f.run.Clone(), change: c})
		}
	}
}

func (f *followed) press(names ...string) {
	for _, n := range names {
		f.tm.Send(press(n))
	}
}

// end leaves the program and gives what it shows and the replies it
// appended, each as its control, with its id left out.
func (f *followed) end() (replayed, []string) {
	f.tm.Quit()
	r := replayed{a: f.tm.FinalModel(f.t, teatest.WithFinalTimeout(10*time.Second)).(*app)}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, reply := range f.got {
		var m map[string]any
		if err := json.Unmarshal([]byte(reply), &m); err != nil || m["id"] == nil {
			f.t.Fatalf("the reply %q is no JSON object with an id", reply)
		}
		delete(m, "id")
		b, _ := json.Marshal(m)
		out = append(out, string(b))
	}
	return r, out
}

const (
	running = `{"event":"run","state":"running","controls":true}`
	pausing = `{"event":"run","state":"running","controls":true,"pause":"paused"}`
)

func wantReplies(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("replies %q, want %q", got, want)
	}
}

func TestPAppendsAPauseAndOnceThePausedStateIsKnownAResume(t *testing.T) {
	f := follows(t, running)
	f.press("p")
	f.feed(pausing)
	f.press("p")
	r, got := f.end()
	wantReplies(t, got, `{"control":"pause"}`, `{"control":"resume"}`)
	if screen := r.screenText(); !strings.Contains(screen, "p resume") || strings.Contains(screen, "p pause") {
		t.Errorf("the footer of a paused run:\n%s", screen)
	}
}

func TestKThenKillInTheChoicesAppendsAKill(t *testing.T) {
	for name, keys := range map[string][]string{"by its number": {"K", "2"}, "moved to and confirmed": {"K", "down", "enter"}} {
		t.Run(name, func(t *testing.T) {
			f := follows(t, running)
			f.press(keys...)
			r, got := f.end()
			wantReplies(t, got, `{"control":"kill"}`)
			if r.a.dialog != nil {
				t.Errorf("the confirm is still open: %q", r.a.dialog.title)
			}
		})
	}
}

func TestTheConfirmSaysTheRunKeepsItsCheckpointAndSelectsCancel(t *testing.T) {
	f := follows(t, running)
	f.press("K")
	r, got := f.end()
	wantReplies(t, got)
	screen := r.screenText()
	if !strings.Contains(screen, "Kill the run?") || !strings.Contains(screen, "The run keeps its checkpoint") {
		t.Errorf("the confirm:\n%s", screen)
	}
	if !strings.Contains(screen, "▸ 1  Cancel") || !strings.Contains(screen, "  2  Kill the run now") {
		t.Errorf("the confirm does not select Cancel first:\n%s", screen)
	}
}

func TestKThenCancellingAppendsNothing(t *testing.T) {
	for _, other := range []string{"esc", "enter", "1"} {
		t.Run(other, func(t *testing.T) {
			f := follows(t, running)
			f.press("K", other)
			r, got := f.end()
			wantReplies(t, got)
			if r.a.dialog != nil {
				t.Errorf("the confirm is still open: %q", r.a.dialog.title)
			}
		})
	}
	f := follows(t, running)
	f.press("K", "p", "j", "q")
	r, got := f.end()
	wantReplies(t, got)
	if r.a.dialog == nil {
		t.Error("a key the confirm does not take closed it")
	}
}

func TestTheControlKeysDoNothingOnARunThatEndedOrOneNotOffered(t *testing.T) {
	for name, lines := range map[string][]string{
		"ended":         {running, `{"event":"done","exit":0}`},
		"no controls":   {`{"event":"run","state":"running"}`},
		"not followed":  {running, `{"event":"done","exit":1,"end":"failed"}`},
		"no run at all": nil,
	} {
		t.Run(name, func(t *testing.T) {
			f := follows(t, lines...)
			f.press("p", "K", "y")
			r, got := f.end()
			wantReplies(t, got)
			screen := r.screenText()
			if r.shows("controls") != "" || strings.Contains(screen, "pause") || strings.Contains(screen, "kill the run") {
				t.Errorf("the screen of a run with no controls:\n%s", screen)
			}
		})
	}
}

func TestTheControlKeysDoNothingOnARunNoRunnerRuns(t *testing.T) {
	f := follows(t, running)
	f.tm.Send(overMsg{})
	f.press("p", "K", "y")
	_, got := f.end()
	wantReplies(t, got)
}

func TestTheFooterListsTheControlKeysWhileTheRunTakesThem(t *testing.T) {
	f := follows(t, running)
	r, _ := f.end()
	if screen := r.screenText(); !strings.Contains(screen, "p pause") || !strings.Contains(screen, "K kill") {
		t.Errorf("the footer:\n%s", screen)
	}
}

func TestARefusalShowsOnTheControlsLine(t *testing.T) {
	f := follows(t, pausing)
	f.press("p")
	var sent map[string]any
	waitfor.WaitFor(t, "the pause reply", func() bool {
		f.mu.Lock()
		defer f.mu.Unlock()
		return len(f.got) > 0 && json.Unmarshal([]byte(f.got[0]), &sent) == nil
	})
	f.feed(fmt.Sprintf(`{"event":"error","error":"refused","message":"the run is ending","reply":%q}`, sent["id"]))
	r, _ := f.end()
	if c := r.shows("controls"); !strings.Contains(c, "refused: the run is ending") {
		t.Errorf("the controls after a refusal:\n%s", c)
	}
}
