package tui

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/exp/teatest"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	runmodel "github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// detailFolder is a recorded run folder: an agent step code that failed
// and passed on its second run, with its records and brief, a shell step
// test with its output.log, and a shell step lint whose output.log is gone.
const detailFolder = "testdata/detail"

// replayFolder copies the recorded folder, replays its events into the
// program as replay does, presses keys, waits until the screen shows
// until, then leaves with Ctrl-C.
func replayFolder(t *testing.T, until string, keys ...string) replayed {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(detailFolder)); err != nil {
		t.Fatal(err)
	}
	state, err := json.Marshal(map[string]any{"looprail": "fix", "project": dir})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), state, 0o644); err != nil {
		t.Fatal(err)
	}
	tm := teatest.NewTestModel(t, testApp(panes), teatest.WithInitialTermSize(120, 40))
	if err := attach.Attach(t.Context(), dir, attach.Adapt(viewer{send: tm.Send})); err != nil {
		t.Fatal(err)
	}
	for _, k := range keys {
		tm.Send(press(k))
	}
	if until != "" {
		var screen bytes.Buffer
		waitfor.WaitFor(t, "the screen to show "+until, func() bool {
			if _, err := io.Copy(&screen, tm.Output()); err != nil {
				return false
			}
			return strings.Contains(plain(screen.String()), until)
		})
	}
	tm.Send(ctrlC)
	r := replayed{a: tm.FinalModel(t, teatest.WithFinalTimeout(10*time.Second)).(*app)}
	t.Cleanup(func() {
		for _, s := range r.a.slots {
			if d, ok := s.pane.(*detailPane); ok {
				d.stop()
			}
		}
	})
	return r
}

func wantAll(t *testing.T, what, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Errorf("%s shows no %q:\n%s", what, want, got)
		}
	}
}

func TestTheDetailShowsAPassedStepsOutputsAndTokens(t *testing.T) {
	r := replayFolder(t, "I fixed the login fixture.", "enter")
	wantAll(t, "the detail of code", r.shows("detail"),
		"passed  code  1m05s  claude-agent-acp opus  run 2",
		"verdict=pass",
		"summary = Fixed the login fixture.",
		"verdict = pass",
		"Tokens      12.0k in / 3.4k out",
		"Changes     +10 -2, 1 file edited, 2 files read",
		"Tool calls  7",
		"Read · 2", "  go.mod", "Edited · 1", "  testdata/login.json", "Ran · 1", "  go test ./internal/check",
		"brief brief.md",
		"read testdata/login.json",
		"Fix the login test", "fixture",
	)
	if r.a.st.Focus != "detail" {
		t.Errorf("opening the step put the focus on %q, want the detail", r.a.st.Focus)
	}
}

func TestTheDetailShowsTheSelectedStepBeforeItIsOpened(t *testing.T) {
	r := replayFolder(t, "PASS", "j")
	wantAll(t, "the detail of test", r.shows("detail"), "passed  test  3s", "Output", "PASS")
	if r.a.st.Opened != "" || r.a.st.Focus != "steps" {
		t.Errorf("selecting test opened %q, the focus on %q", r.a.st.Opened, r.a.st.Focus)
	}
}

func TestBracketsMoveBetweenARetriedStepsAttempts(t *testing.T) {
	earlier := replayFolder(t, "I ran out of turns before the verdict.", "enter", "[")
	detail := earlier.shows("detail")
	wantAll(t, "the first attempt of code", detail,
		"Attempts · 2", "> Attempt 1  retried  failed  30s", "  Attempt 2  current  passed  1m05s",
		"the agent wrote no verdict", "I will read the login fixture first.")
	if strings.Contains(detail, "verdict=pass") || strings.Contains(detail, "12.0k in") {
		t.Errorf("the first attempt shows the second's outputs:\n%s", detail)
	}
	later := replayFolder(t, "I fixed the login fixture.", "enter", "[", "[", "]")
	wantAll(t, "the second attempt of code", later.shows("detail"),
		"  Attempt 1  retried  failed  30s", "> Attempt 2  current  passed  1m05s", "verdict=pass")
	if screen := later.screenText(); !strings.Contains(screen, "[/] attempt") {
		t.Errorf("the footer names no attempt keys:\n%s", screen)
	}
}

func TestTheDetailFollowsAShellStepsOutput(t *testing.T) {
	r := replayFolder(t, "PASS", "j", "enter")
	wantAll(t, "the detail of test", r.shows("detail"), "passed  test  3s", "Output", "internal/check", "PASS")
}

func TestAnOutputLogThatIsGoneIsNoLongerKept(t *testing.T) {
	r := replayFolder(t, "no longer kept", "j", "j", "enter")
	wantAll(t, "the detail of lint", r.shows("detail"), "failed  lint", "exit status 1", "Output", "steps/lint/1/output.log", "no longer kept")
}

func TestEscClosesTheDetail(t *testing.T) {
	r := replayFolder(t, "", "enter", "esc")
	if r.a.st.Opened != "" || r.a.st.Focus != "steps" {
		t.Errorf("esc left %q open, the focus on %q", r.a.st.Opened, r.a.st.Focus)
	}
}

// TestTheDetailShowsTheModelsFacts reads the events into a model of its
// own, and finds each fact of each step there on the pane.
func TestTheDetailNamesAScriptStepsRuntime(t *testing.T) {
	run := runmodel.New()
	run.Apply(&events.Design{Event: "design", Looprail: "tally", Path: "/tally.toml", Steps: []events.DesignStep{
		{Step: "count", Kind: "script", Description: "Counts.", Runtime: "helper"},
	}})
	run.Apply(&events.Step{Event: "step", Step: "count", Status: "running", Loops: 1, Input: "runtime helper: an inline script", OutputLog: "steps/count/output.log"})
	s := run.Step("count")
	if s == nil {
		t.Fatal("the model has no count step")
	}
	lines := (&detailPane{}).facts(&State{Run: run}, shown{step: s}, stepFacet(s), 80)
	got := strings.Join(lines, "\n")
	for _, want := range []string{"Runtime     helper", "runtime helper: an inline script"} {
		if !strings.Contains(got, want) {
			t.Errorf("the detail shows no %q:\n%s", want, got)
		}
	}
}

func TestTheDetailShowsTheModelsFacts(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(detailFolder, "events.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	run := runmodel.New()
	for _, raw := range bytes.Split(bytes.TrimSpace(b), []byte("\n")) {
		line, err := events.Decode(raw)
		if err != nil {
			t.Fatal(err)
		}
		run.Apply(line.Value)
	}
	for i, name := range []string{"code", "test", "lint"} {
		keys := append(slices.Repeat([]string{"j"}, i), "enter")
		r := replayFolder(t, "", keys...)
		want := run.Step(name)
		got := r.a.st.Run.Step(name)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("the program's model of %s is %+v, want %+v", name, got, want)
		}
		facts := []string{stepWords[want.Status] + "  " + name, want.Model, want.Error, want.Output, want.Input}
		if want.Tokens != nil {
			facts = append(facts, tokensText(*want.Tokens))
		}
		if want.Changes != nil {
			facts = append(facts, changesText(want.Changes))
		}
		for k, v := range want.Outputs {
			facts = append(facts, k+" = "+wholeValue(v))
		}
		if f := want.Files; f != nil {
			facts = append(append(append(facts, f.Read...), f.Edited...), f.Commands...)
		}
		facts = append(facts, want.Decision)
		for _, a := range want.Attempts {
			facts = append(facts, "Attempt 1  retried  "+stepWords[a.Status])
		}
		wantAll(t, "the detail of "+name, r.shows("detail"), facts...)
	}
}
