package tui

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/exp/teatest"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/attach"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// replayed is the program after a replay: what each pane shows can be
// read from it.
type replayed struct{ a *app }

// replay runs the program over reg on a 120 by 40 terminal, replays the
// event lines of the events.jsonl at events into it through attach, as a
// run folder no runner holds, then leaves with q. Each of msgs, as a key,
// goes to the program after the events, before q.
func replay(t *testing.T, reg *Registry, events string, msgs ...tea.Msg) replayed {
	t.Helper()
	b, err := os.ReadFile(events)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, rundir.EventsFile), b, 0o644); err != nil {
		t.Fatal(err)
	}
	tm := teatest.NewTestModel(t, newApp(reg, "test"), teatest.WithInitialTermSize(120, 40))
	if err := attach.Attach(t.Context(), dir, attach.Adapt(viewer{send: tm.Send})); err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		tm.Send(m)
	}
	tm.Send(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	return replayed{a: tm.FinalModel(t, teatest.WithFinalTimeout(10*time.Second)).(*app)}
}

// shows is what the pane name draws, without colour, or "" when it is
// not open.
func (r replayed) shows(name string) string {
	for _, s := range r.a.slots {
		if s.def.Name == name && s.def.open(&r.a.st) {
			return plain(s.pane.View(&r.a.st, 120, 40))
		}
	}
	return ""
}

// screenText is the whole screen, without colour.
func (r replayed) screenText() string { return plain(r.a.View()) }

var escapes = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

func plain(s string) string { return escapes.ReplaceAllString(s, "") }

// press is the key named as bubbletea names it, as j or enter.
func press(name string) tea.KeyMsg {
	switch name {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "shift+tab":
		return tea.KeyMsg{Type: tea.KeyShiftTab}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(name)}
}

// teaIO has a program read keys from in and draw on out.
func teaIO(in io.Reader, out io.Writer) []tea.ProgramOption {
	return []tea.ProgramOption{tea.WithInput(in), tea.WithOutput(out)}
}

// syncBuffer is a terminal a program draws on while a test reads it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

// shows says what the terminal holds, without colour, contains want.
func (s *syncBuffer) shows(want string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Contains(plain(s.b.String()), want)
}
