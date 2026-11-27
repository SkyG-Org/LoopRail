package web

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// shellRun is a shell step named build whose commands a test calls and
// whose output.log it writes, as a shell step does, with the page that
// follows it.
type shellRun struct {
	a    *attached
	page *client
	logs *logs.Log
	unit *logs.Writer
	out  string
}

const buildOutput = "steps/build/1/output.log"

func startShellRun(t *testing.T) *shellRun {
	t.Helper()
	dir := t.TempDir()
	a := attachTo(t, dir)
	// The tailer's first poll comes before the test writes anything.
	waitfor.WaitFor(t, "the tailer's first poll", func() bool {
		a.w.tail.mu.Lock()
		defer a.w.tail.mu.Unlock()
		return a.w.tail.follower != nil
	})
	if err := os.MkdirAll(filepath.Join(dir, "steps", "build", "1"), 0o755); err != nil {
		t.Fatal(err)
	}
	l, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	return &shellRun{a: a, page: a.page(), logs: l, unit: l.Step("build", 1, nil, nil), out: filepath.Join(dir, buildOutput)}
}

// started feeds the step's event that names its output.log.
func (r *shellRun) started(t *testing.T) {
	t.Helper()
	at := time.Now().UTC().Add(-time.Minute)
	r.a.feed(t, events.Step{Event: "step", Step: "build", Status: "running", Loops: 1, Started: &at, OutputLog: buildOutput})
}

// call writes the call record of the command line.
func (r *shellRun) call(line string) {
	r.unit.Start(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: line})
}

// write appends text to the output.log.
func (r *shellRun) write(t *testing.T, text string) {
	t.Helper()
	f, err := os.OpenFile(r.out, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(text); err != nil {
		t.Fatal(err)
	}
}

// command calls line and writes what a shell step writes of it.
func (r *shellRun) command(t *testing.T, line, output string) {
	t.Helper()
	r.call(line)
	r.write(t, "$ "+line+"\n"+output)
}

func (r *shellRun) poll() { r.a.w.tail.poll(true) }

// recent are the step's lines the page shows, as kind: text, and before
// an event named the step, every line it keeps of it.
func (r *shellRun) recent() []string {
	w := r.a.w
	w.mu.Lock()
	defer w.mu.Unlock()
	var lines []liveLine
	if w.steps["build"] != nil {
		lines = w.stepNow("build").Recent
	} else if ls := w.live["build"]; ls != nil {
		for _, l := range ls.lines {
			lines = append(lines, l.liveLine)
		}
	}
	var out []string
	for _, l := range lines {
		out = append(out, l.Kind+": "+l.Text)
	}
	return out
}

// live are the step's lines the page heard, in the order it heard them.
func (r *shellRun) live(t *testing.T) []string {
	t.Helper()
	var out []string
	for _, m := range heard(t, r.page) {
		if m.Type == "live" && m.Name == "build" {
			out = append(out, m.Line.Kind+": "+m.Line.Text)
		}
	}
	return out
}

func (r *shellRun) shows(t *testing.T, want []string) {
	t.Helper()
	if got := r.recent(); !slices.Equal(got, want) {
		t.Errorf("build's lines %q, want %q", got, want)
	}
	if got := r.live(t); !slices.Equal(got, want) {
		t.Errorf("the page heard %q, want %q", got, want)
	}
}

var twoCommands = []string{"command: echo a", "log: $ echo a", "log: a", "command: echo b", "log: $ echo b", "log: b"}

// A command's output read after the next command was called shows before
// that call, on the page and in what it heard.
func TestACommandsOutputReadLateShowsBeforeTheNextCommand(t *testing.T) {
	r := startShellRun(t)
	r.started(t)
	r.command(t, "echo a", "a\n")
	r.command(t, "echo b", "b\n")
	r.poll()
	r.shows(t, twoCommands)
}

// The records of a command whose output.log no event named yet wait for
// the event, so its output comes among them.
func TestCommandsWaitForTheEventThatNamesTheirOutput(t *testing.T) {
	r := startShellRun(t)
	r.command(t, "echo a", "a\n")
	r.command(t, "echo b", "b\n")
	r.poll()
	if got := r.recent(); len(got) != 0 {
		t.Fatalf("build's lines before its event %q", got)
	}
	r.started(t)
	r.poll()
	r.shows(t, twoCommands)
}

// A command whose output.log no event names is heard once holdFor passed.
func TestCommandsWaitForTheirOutputForAWhileOnly(t *testing.T) {
	r := startShellRun(t)
	r.call("echo a")
	r.poll()
	if got := r.recent(); len(got) != 0 {
		t.Fatalf("build's lines while held %q", got)
	}
	r.a.w.tail.mu.Lock()
	r.a.w.tail.heldSince = time.Now().Add(-holdFor)
	r.a.w.tail.mu.Unlock()
	r.poll()
	if got, want := r.recent(), []string{"command: echo a"}; !slices.Equal(got, want) {
		t.Errorf("build's lines once held for holdFor %q, want %q", got, want)
	}
}

// A line of the output.log that names a command whose call the page did
// not hear yet waits for it, and one that names no command shows as output
// once it waited holdFor.
func TestALineThatNamesACommandWaitsForItsCall(t *testing.T) {
	r := startShellRun(t)
	r.started(t)
	r.command(t, "echo a", "a\n")
	r.write(t, "$ echo b\nb\n")
	r.poll()
	r.poll()
	if got, want := r.recent(), twoCommands[:3]; !slices.Equal(got, want) {
		t.Fatalf("build's lines before echo b's call %q, want %q", got, want)
	}
	r.call("echo b")
	r.write(t, "$ not a command\nafter\n")
	r.poll()
	if got, want := r.recent(), twoCommands; !slices.Equal(got, want) {
		t.Fatalf("build's lines while a line waits %q, want %q", got, want)
	}
	r.a.w.tail.omu.Lock()
	r.a.w.tail.outputs["build"].waited = time.Now().Add(-holdFor)
	r.a.w.tail.omu.Unlock()
	r.poll()
	r.shows(t, append(slices.Clone(twoCommands), "log: $ not a command", "log: after"))
}
