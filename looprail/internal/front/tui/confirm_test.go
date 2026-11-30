package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

const confirmEvent = `{"event":"confirm","file":"ship.toml","inputs":[` +
	`{"name":"task","description":"What to build.","schema":{"type":"string"},"value":"fix login","source":"given"},` +
	`{"name":"count","default":2,"schema":{"type":"integer","minimum":1},"value":2,"source":"default"}],` +
	`"agents":[{"name":"coder","models":["claude opus-5-5","codex gpt-5"]},{"name":"reviewer","models":["claude sonnet-5-5"]}],` +
	`"limits":[{"key":"agent.claude-agent-acp","max":2,"source":"file"},{"key":"shell","source":"none"}],` +
	`"kinds":[{"key":"agent","max":30,"source":"default"}]}`

var confirmLines = []string{`{"event":"run","state":"starting"}`, confirmEvent}

// The confirmation shows every choice of the run before it starts, in 80
// columns and 24 lines, with Start under the keys.
func TestTheConfirmationSummarisesEveryChoiceAndStartHasTheKeys(t *testing.T) {
	d := drive(t, 80, confirmLines...)
	d.a.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	d.after(time.Second)
	if !d.a.boxed || d.a.st.Focus != "requests" {
		t.Fatalf("the box has the keys %v, the focus is on %q", d.a.boxed, d.a.st.Focus)
	}
	screen := d.screen()
	for _, want := range []string{"Review the run before it starts", "Nothing runs until you start", "Inputs", "task", "fix login", "given", "count", "default",
		"Models", "Failover: claude opus-5-5, then codex gpt-5", "reviewer  claude sonnet-5-5  one model", "Limits", "no cap", "[ Start the run ]", "[ Cancel ]", "enter starts the run"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the screen shows no %q:\n%s", want, screen)
		}
	}
	if n := len(strings.Split(screen, "\n")); n > 24 {
		t.Errorf("the screen is %d lines, want 24", n)
	}
}

func TestEnterStartsAnUnchangedConfirmation(t *testing.T) {
	replies, _ := answering(t, confirmLines, 1, press("enter"))
	got, _ := replies[0]["confirm"].(map[string]any)
	inputs, _ := got["inputs"].(map[string]any)
	limits, _ := got["limits"].(map[string]any)
	models, _ := got["models"].(map[string]any)
	if got["start"] != true || inputs["task"] != "fix login" || inputs["count"] != 2.0 || limits["agent.claude-agent-acp"] != 2.0 || len(limits) != 1 ||
		got["kinds"].(map[string]any)["agent"] != 30.0 || models["coder"] != nil || len(models) != 1 {
		t.Errorf("the confirm reply %v", replies[0])
	}
}

func TestCancelSendsNoStart(t *testing.T) {
	replies, _ := answering(t, confirmLines, 1, press("down"), press("enter"))
	got, _ := replies[0]["confirm"].(map[string]any)
	if got["start"] != false || len(got) != 1 {
		t.Errorf("the confirm reply %v", replies[0])
	}
}

// An edit is marked, shown in the summary, and reset with Ctrl-R, and the
// choice of models is Failover or Pin model of a configured model.
func TestEditingMarksResetsAndPinsOnlyConfiguredModels(t *testing.T) {
	d := drive(t, 80, confirmLines...)
	d.after(time.Second)
	r := d.run.Requests[0]
	s := d.requests().confirmOf(r)
	d.press("i", "x")
	if got := s.draft.Text.Inputs["task"]; got != "xfix login" && got != "fix loginx" {
		t.Fatalf("the task holds %q after a typed x", got)
	}
	if !strings.Contains(d.screen(), "*edited") {
		t.Errorf("an edited input is not marked:\n%s", d.screen())
	}
	d.press("ctrl+r")
	if got := s.draft.Text.Inputs["task"]; got != "fix login" || s.draft.Edited("task") {
		t.Errorf("Ctrl-R left the task %q", got)
	}
	d.press("esc", "m")
	screen := d.screen()
	for _, want := range []string{"Failover", "Pin model", "models in order: claude opus-5-5, codex gpt-5", "claude sonnet-5-5 · one model, read-only"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the models editor shows no %q:\n%s", want, screen)
		}
	}
	d.press("right")
	if got := s.draft.Text.Models["coder"]; got != 0 {
		t.Fatalf("Pin model left the coder on %d", got)
	}
	d.press("down", "right", "right", "right")
	if got := s.draft.Text.Models["coder"]; got != 1 {
		t.Errorf("→ cycles through the configured models, %d is not one of the two", got)
	}
	if !strings.Contains(d.screen(), "Pin model uses only this one") {
		t.Errorf("the pin row is not shown:\n%s", d.screen())
	}
	d.press("esc")
	if !strings.Contains(d.screen(), "Pin codex gpt-5") || !strings.Contains(d.screen(), "*edited") {
		t.Errorf("the summary does not show the pin:\n%s", d.screen())
	}
	d.press("m", "left")
	if got := s.draft.Text.Models["coder"]; got != -1 {
		t.Errorf("Failover left the coder pinned to %d", got)
	}
}

// A wrong limit keeps Start from sending, and takes the keys to its field,
// with its error beside it.
func TestAWrongValueKeepsStartAndFocusesItsField(t *testing.T) {
	d := drive(t, 80, confirmLines...)
	d.after(time.Second)
	r := d.run.Requests[0]
	p := d.requests()
	s := p.confirmOf(r)
	d.press("l", "backspace", "0", "esc", "enter")
	if p.sent[r.ID] != "" {
		t.Fatalf("a wrong limit was sent: %q", p.sent[r.ID])
	}
	if s.sec == "" || s.current().field != "limits.agent.claude-agent-acp" {
		t.Errorf("the keys are on %q in %q", s.current().field, s.sec)
	}
	if screen := d.screen(); !strings.Contains(screen, "! \"0\" is not a whole number of at least 1") {
		t.Errorf("the error is not beside the field:\n%s", screen)
	}
	d.press("backspace", "3", "esc", "enter")
	if p.sent[r.ID] == "" {
		t.Error("a right limit was not sent")
	}
}

// The run's refusal of a value goes beside its field, and the keys to it.
func TestTheRunsErrorMovesTheKeysToItsField(t *testing.T) {
	d := drive(t, 80, confirmLines...)
	d.after(time.Second)
	r := d.run.Requests[0]
	p := d.requests()
	d.press("enter")
	id := p.sent[r.ID]
	if id == "" {
		t.Fatal("the confirmation sent nothing")
	}
	d.feed(`{"event":"error","error":"bad input","field":"task","message":"is too short","reply":"` + id + `"}`)
	s := p.confirmOf(r)
	if s.sec == "" || s.current().field != "task" || !strings.Contains(d.screen(), "! is too short") {
		t.Errorf("the keys are on %q in %q:\n%s", s.current().field, s.sec, d.screen())
	}
}

// A confirmation closes once the run's steps start, with its state.
func TestTheConfirmationClosesWhenTheRunRuns(t *testing.T) {
	d := drive(t, 80, confirmLines...)
	d.after(time.Second)
	p := d.requests()
	if len(p.confirms) != 1 {
		t.Fatalf("confirmations %v", p.confirms)
	}
	d.feed(`{"event":"run","state":"running"}`)
	d.press("down")
	if len(p.confirms) != 0 {
		t.Errorf("a closed confirmation is kept: %v", p.confirms)
	}
}
