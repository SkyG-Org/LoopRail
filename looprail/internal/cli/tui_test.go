package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry/telemetrytest"
)

// terminal stands in for the terminal the TUI draws on.
type terminal struct {
	t       *testing.T
	mu      sync.Mutex
	b       bytes.Buffer
	from    int
	changed chan struct{}
	// keys is what the person types: a pipe, as a terminal is a file the
	// screen can stop reading.
	keys *os.File
	in   *os.File
}

func newTerminal(t *testing.T) *terminal {
	in, keys, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		keys.Close()
		in.Close()
	})
	return &terminal{t: t, changed: make(chan struct{}, 1), keys: keys, in: in}
}

func (s *terminal) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.b.Write(p)
	select {
	case s.changed <- struct{}{}:
	default:
	}
	return len(p), nil
}

// escapes are the terminal's control sequences, which wait looks past.
var escapes = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]|\x1b\][^\x07]*\x07`)

// wait waits for the terminal to show text after what it last matched.
func (s *terminal) wait(text string) {
	s.t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		s.mu.Lock()
		rest := escapes.ReplaceAllString(s.b.String()[s.from:], "")
		i := strings.Index(rest, text)
		if i >= 0 {
			s.from = s.b.Len()
		}
		s.mu.Unlock()
		if i >= 0 {
			return
		}
		select {
		case <-s.changed:
		case <-deadline:
			s.t.Fatalf("the terminal never showed %q; after the last match it shows:\n%s", text, rest)
		}
	}
}

// shown is all the terminal showed, without its control sequences.
func (s *terminal) shown() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return escapes.ReplaceAllString(s.b.String(), "")
}

// press types keys, once the terminal showed show.
func (s *terminal) press(show, keys string) {
	s.t.Helper()
	s.wait(show)
	if _, err := io.WriteString(s.keys, keys); err != nil {
		s.t.Fatal(err)
	}
}

// runAtTerminal runs the looprail at wf as run at a terminal does, on
// term, and returns its exit code on the channel.
func runAtTerminal(t *testing.T, ctx context.Context, opts runOptions, term *terminal, stderr io.Writer) chan int {
	opts.yes = true
	code := make(chan int, 1)
	go func() { code <- runFront(ctx, opts, term.in, term, stderr, false) }()
	return code
}

func exitOf(t *testing.T, code chan int, term *terminal, stderr *lockedBuffer) int {
	t.Helper()
	select {
	case c := <-code:
		return c
	case <-time.After(60 * time.Second):
		t.Fatalf("run never ended\nterminal: %s\nstderr: %s", term.shown(), stderr.String())
	}
	return 0
}

const flakyLooprail = `
[metadata]
spec_version = "1.0.0"
name = "flaky"

[inputs.static]
word = { description = "A word.", schema = { type = "string" } }
work = { description = "The work.", schema = { type = "string" } }

[[step.flaky]]
kind = "shell"
description = "Fails the first time."
cwd = "{{ inputs.work }}"
run = ["test -e tried || { touch tried; echo FIRST TRY; exit 1; }", "echo said={{ inputs.word }} >> $LOOPRAIL_OUTPUTS"]

[step.flaky.outputs]
said = { description = "The word said.", schema = { type = "string" } }
`

// TestTUIRun runs a looprail to its end at a terminal: the screen asks for
// the input the command line left out, and the failure question of a step
// that fails, and the run ends with its outputs and its exit code.
func TestTUIRun(t *testing.T) {
	work := t.TempDir()
	wf := writeLooprail(t, flakyLooprail)
	term := newTerminal(t)
	var stderr lockedBuffer
	code := runAtTerminal(t, context.Background(), runOptions{path: wf, inputs: `{"work":"` + work + `"}`}, term, &stderr)
	// The form has the keys once its footer names them: in the first
	// moments after a box opens by itself it drops them. Enter goes from
	// word to work, which the command line gave and stays empty, then to
	// the button, and from the button sends the form.
	term.press("enter next field", "hello\r\r\r")
	term.wait("FIRST TRY")
	// The keys go once the failure question is open: the step's output
	// shows as it runs, before the run asks.
	term.press("←/→ evidence", "1")
	term.wait("looprail: exit 0, every step passed or was skipped")
	if c := exitOf(t, code, term, &stderr); c != 0 {
		t.Fatalf("exit %d\nterminal: %s\nstderr: %s", c, term.shown(), stderr.String())
	}
	if got := stderr.String(); strings.Contains(got, "FIRST TRY") {
		t.Errorf("the step's output reached stderr under the screen, where it scrolls it:\n%s", got)
	}
	shown := term.shown()
	for _, want := range []string{"passed      flaky", "said", "hello", "S U C C E S S F U L L Y"} {
		if !strings.Contains(shown[strings.LastIndex(shown, "passed      flaky"):], want) {
			t.Errorf("the end shows no %q:\n%s", want, shown)
		}
	}
}

// TestTUIRunThatFailsShowsItsErrorAndExitsOne answers a person's step
// with stop, and the end names the step's error and exit 1.
func TestTUIRunThatFailsShowsItsErrorAndExitsOne(t *testing.T) {
	wf := writeLooprail(t, "[metadata]\nspec_version = \"1.0.0\"\nname = \"w\"\n\n[[step.approve]]\nkind = \"human\"\ndescription = \"Approves.\"\nask = \"Ship it?\"\n")
	term := newTerminal(t)
	var stderr lockedBuffer
	code := runAtTerminal(t, context.Background(), runOptions{path: wf, inputs: "{}"}, term, &stderr)
	term.press("enter confirms", "\r"+"stop"+"\r")
	if c := exitOf(t, code, term, &stderr); c != 1 {
		t.Fatalf("exit %d, want 1\nterminal: %s\nstderr: %s", c, term.shown(), stderr.String())
	}
	shown := term.shown()
	end := shown[strings.LastIndex(shown, "failed      approve"):]
	for _, want := range []string{"a person answered stop", "looprail: exit 1, a step failed"} {
		if !strings.Contains(end, want) {
			t.Errorf("the end shows no %q:\n%s", want, shown)
		}
	}
}

// TestLeavingTheTUIAndKeepingTheRunKeepsIt leaves the screen with q while
// a step runs, picks the choice that keeps the run going, and the run goes
// on in its runner, named by the command that follows it again.
func TestLeavingTheTUIAndKeepingTheRunKeepsIt(t *testing.T) {
	wf := writeLooprail(t, "[metadata]\nspec_version = \"1.0.0\"\nname = \"w\"\n\n[[step.wait]]\nkind = \"shell\"\ndescription = \"Waits.\"\nrun = [\"sleep 30\"]\n")
	term := newTerminal(t)
	var stderr lockedBuffer
	code := runAtTerminal(t, context.Background(), runOptions{path: wf, inputs: "{}"}, term, &stderr)
	term.press("running     wait", "q")
	term.press("Leave; the run keeps going in the background", "2")
	term.wait("Attach to it again with: looprail runs status ")
	if c := exitOf(t, code, term, &stderr); c != 0 {
		t.Fatalf("exit %d\nstderr: %s", c, stderr.String())
	}
	shown := term.shown()
	id := strings.TrimSpace(shown[strings.LastIndex(shown, "looprail runs status ")+len("looprail runs status "):])
	dir := filepath.Join(rundir.RunsDir("."), id)
	t.Cleanup(func() { rundir.KillOwner(dir) })
	if id == "" || strings.ContainsAny(id, "/ ") || !rundir.Running(dir) {
		t.Fatalf("the run %q is not going on in %s:\n%s", id, dir, shown)
	}
	starts, _ := filepath.Glob(filepath.Join(rundir.RunsDir("."), ".start-*"))
	if !slices.ContainsFunc(starts, rundir.Kept) {
		t.Errorf("no folder the runner started in of %v has the keep marker", starts)
	}
}

func TestTUINeedsATerminal(t *testing.T) {
	var stderr bytes.Buffer
	code := Run(context.Background(), []string{"run", "wf.toml"}, strings.NewReader(""), io.Discard, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "pass --std") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

// TestTUIPrintsTheNoticeOnce checks the terminal UI prints the telemetry
// notice to a terminal before its first run, and never again.
func TestTUIPrintsTheNoticeOnce(t *testing.T) {
	telemetryOn(t)
	var stderr lockedBuffer
	telemetrytest.Terminal(t, &stderr)
	wf := writeLooprail(t, tinyLooprail)
	for i := range 2 {
		term := newTerminal(t)
		code := exitOf(t, runAtTerminal(t, context.Background(), runOptions{path: wf, inputs: `{"word":"w"}`}, term, &stderr), term, &stderr)
		if code != 0 {
			t.Fatalf("run %d: exit %d\nstderr: %s", i, code, stderr.String())
		}
		got := stderr.String()
		if !strings.HasPrefix(got, telemetry.NoticeText()) || strings.Count(got, telemetry.NoticeText()) != 1 {
			t.Fatalf("after run %d stderr is %q, want the notice once, first", i, got)
		}
	}
}
