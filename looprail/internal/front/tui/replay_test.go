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

// testApp is the program over reg, whose box takes keys at once after it
// opens: the tests of the moment it drops them set its clock.
func testApp(reg *Registry) *app {
	a := newApp(reg, "test")
	a.guard = 0
	return a
}

// replay runs the program over reg on a 120 by 40 terminal, replays the
// event lines of the events.jsonl at events into it through attach, as a
// run folder no runner holds, then leaves with Ctrl-C. Each of msgs, as a
// key, goes to the program after the events, before Ctrl-C.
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
	tm := teatest.NewTestModel(t, testApp(reg), teatest.WithInitialTermSize(120, 40))
	if err := attach.Attach(t.Context(), dir, attach.Adapt(viewer{send: tm.Send})); err != nil {
		t.Fatal(err)
	}
	for _, m := range msgs {
		tm.Send(m)
	}
	tm.Send(ctrlC)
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

var ctrlC = tea.KeyMsg{Type: tea.KeyCtrlC}

// namedKeys are the keys press names that type no rune.
var namedKeys = map[string]tea.KeyMsg{
	"enter":     {Type: tea.KeyEnter},
	"alt+enter": {Type: tea.KeyEnter, Alt: true},
	"tab":       {Type: tea.KeyTab},
	"shift+tab": {Type: tea.KeyShiftTab},
	"esc":       {Type: tea.KeyEsc},
	"up":        {Type: tea.KeyUp},
	"down":      {Type: tea.KeyDown},
	"left":      {Type: tea.KeyLeft},
	"right":     {Type: tea.KeyRight},
	"pgdown":    {Type: tea.KeyPgDown},
	"backspace": {Type: tea.KeyBackspace},
	"ctrl+j":    {Type: tea.KeyCtrlJ},
	"ctrl+n":    {Type: tea.KeyCtrlN},
	"ctrl+p":    {Type: tea.KeyCtrlP},
	"ctrl+d":    {Type: tea.KeyCtrlD},
	"ctrl+o":    {Type: tea.KeyCtrlO},
	"ctrl+f":    {Type: tea.KeyCtrlF},
	"ctrl+a":    {Type: tea.KeyCtrlA},
	"ctrl+g":    {Type: tea.KeyCtrlG},
	"ctrl+l":    {Type: tea.KeyCtrlL},
	"ctrl+c":    ctrlC,
}

// press is the key named as bubbletea names it, as j or enter.
func press(name string) tea.KeyMsg {
	if k, ok := namedKeys[name]; ok {
		return k
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(name)}
}

// presses are the keys named.
func presses(names ...string) []tea.Msg {
	var out []tea.Msg
	for _, n := range names {
		out = append(out, press(n))
	}
	return out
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
