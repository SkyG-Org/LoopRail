package notify

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// logLines collects a notifier's log lines.
type logLines struct {
	mu    sync.Mutex
	lines []string
}

func (l *logLines) log(line string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, line)
}

func (l *logLines) get() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]string(nil), l.lines...)
}

// hookEvents reads the JSON objects a command appended to path.
func hookEvents(t *testing.T, path string) []HookEvent {
	t.Helper()
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []HookEvent
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e HookEvent
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatalf("%s: %v", sc.Text(), err)
		}
		out = append(out, e)
	}
	return out
}

// appendCommand is a notify command that appends each event to path, on a
// line of its own.
func appendCommand(path string) string {
	return fmt.Sprintf("{ cat; echo; } >> %q", path)
}

func TestTheCommandReadsTheEventAsWritten(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "events.jsonl")
	pwned := filepath.Join(dir, "pwned")
	hostile := fmt.Sprintf("-rf \"quoted\" '$(touch %s)' `touch %s`\nsecond line; touch %s", pwned, pwned, pwned)
	item := 2
	var logs logLines
	s := newCommandSink(appendCommand(out), time.Minute, logs.log)
	s.Send(Notification{Key: "question.human", Group: GroupNeedsInput, Title: hostile, Step: hostile, Detail: hostile,
		Looprail: "x.toml", RunID: "r1", RunDir: "/runs/r1", Started: StartedDetached, Item: &item, WebURL: "http://127.0.0.1:1/token/"})
	s.Shutdown()
	got := hookEvents(t, out)
	if len(got) != 1 {
		t.Fatalf("got %d events, want 1; log %v", len(got), logs.get())
	}
	e := got[0]
	if e.Version != HookVersion || e.Event != "question.human" || e.Group != GroupNeedsInput || e.RunID != "r1" ||
		e.RunDir != "/runs/r1" || e.Started != StartedDetached || e.Item == nil || *e.Item != 2 {
		t.Errorf("got %+v", e)
	}
	if e.Title != hostile || e.Step != hostile || e.Detail != hostile {
		t.Errorf("the text changed on its way: %q", e.Title)
	}
	if _, err := time.Parse(time.RFC3339, e.Time); err != nil {
		t.Errorf("time %q: %v", e.Time, err)
	}
	if e.Summary == "" || !strings.Contains(e.Body, "run r1") {
		t.Errorf("summary %q, body %q", e.Summary, e.Body)
	}
	if raw, _ := os.ReadFile(out); strings.Contains(string(raw), "token") {
		t.Errorf("the event holds the page's address: %s", raw)
	}
	if _, err := os.Stat(pwned); err == nil {
		t.Error("the event's text ran a command")
	}
}

func TestACommandThatFailsFirstIsNotSwitchedOff(t *testing.T) {
	dir := t.TempDir()
	count := filepath.Join(dir, "count")
	// The first run fails, and each later one works.
	command := fmt.Sprintf(`cat >/dev/null; n=$(cat %[1]q 2>/dev/null || echo 0); echo $((n+1)) > %[1]q; [ "$n" -gt 0 ] || { echo boom >&2; exit 3; }`, count)
	var logs logLines
	s := newCommandSink(command, time.Minute, logs.log)
	for range 3 {
		s.Send(Notification{Key: "done.failed", Group: GroupDone})
	}
	s.Shutdown()
	if n, _ := os.ReadFile(count); strings.TrimSpace(string(n)) != "3" {
		t.Errorf("ran %s times, want 3", n)
	}
	if got := logs.get(); len(got) != 1 || !strings.Contains(got[0], "exit status 3: boom") {
		t.Errorf("logged %q, want one line with the exit status and stderr", got)
	}
}

func TestACommandThatHangsIsKilledWithItsChildren(t *testing.T) {
	dir := t.TempDir()
	pids := filepath.Join(dir, "pids")
	command := fmt.Sprintf(`sleep 60 & echo $! >> %q; wait`, pids)
	var logs logLines
	s := newCommandSink(command, 200*time.Millisecond, logs.log)
	start := time.Now()
	s.Send(Notification{Key: "question.human", Group: GroupNeedsInput})
	s.Send(Notification{Key: "done.passed", Group: GroupDone})
	if d := time.Since(start); d > 100*time.Millisecond {
		t.Errorf("Send took %s", d)
	}
	var lines []string
	waitfor.WaitFor(t, "both commands to start, one after the other", func() bool {
		data, _ := os.ReadFile(pids)
		lines = strings.Fields(string(data))
		return len(lines) == 2
	})
	s.Shutdown()
	for _, line := range lines {
		pid, _ := strconv.Atoi(line)
		waitfor.WaitFor(t, "the command's child to die", func() bool { return syscall.Kill(pid, 0) != nil })
	}
	if got := logs.get(); len(got) != 1 || !strings.Contains(got[0], "killed") {
		t.Errorf("logged %q", got)
	}
}

func TestShutdownWaitsForTheQueueThenKills(t *testing.T) {
	out := filepath.Join(t.TempDir(), "events.jsonl")
	s := newCommandSink("sleep 0.2; "+appendCommand(out), time.Minute, func(string) {})
	s.Send(Notification{Key: "done.passed", Group: GroupDone})
	s.Shutdown()
	if got := hookEvents(t, out); len(got) != 1 || got[0].Event != "done.passed" {
		t.Errorf("got %+v, want the queued done", got)
	}

	var logs logLines
	s = newCommandSink("sleep 60", 100*time.Millisecond, logs.log)
	for range 3 {
		s.Send(Notification{Key: "done.passed", Group: GroupDone})
	}
	start := time.Now()
	s.Shutdown()
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("Shutdown took %s", d)
	}
}

func TestTheDesktopAndTheCommandGetEveryNotificationAlone(t *testing.T) {
	events := lines(running, `{"event":"question","id":"q1","step":"a","ask":"?"}`, `{"event":"done","exit":0,"end":"passed"}`)
	for _, c := range []struct {
		name    string
		desktop func(hang chan struct{}) (Sink, error)
		command func(out string) string
		// cmdTimeout is short only where the command hangs or fails. A
		// command that must run for both notifications gets the real
		// timeout, within which the queue drains on Close: two shells under
		// -race can take longer than a short one.
		cmdTimeout time.Duration
	}{
		{"no session bus", func(chan struct{}) (Sink, error) { return nil, ErrNoBus }, appendCommand, 0},
		{"a desktop that hangs", func(hang chan struct{}) (Sink, error) { return &fakeSink{block: hang}, nil }, appendCommand, 0},
		{"a command that hangs", nil, func(string) string { return "sleep 60" }, 300 * time.Millisecond},
		{"a command that fails", nil, func(string) string { return "exit 1" }, 300 * time.Millisecond},
	} {
		t.Run(c.name, func(t *testing.T) {
			out := filepath.Join(t.TempDir(), "events.jsonl")
			desktop := &fakeSink{}
			hang := make(chan struct{})
			t.Cleanup(func() { close(hang) })
			open := func() (Sink, error) { return desktop, nil }
			if c.desktop != nil {
				open = func() (Sink, error) { return c.desktop(hang) }
			}
			var logs logLines
			n := Start(Config{Settings: Settings{Events: DefaultEvents(), Command: c.command(out)}, Log: logs.log,
				newSink: func(Settings) (Sink, error) { return open() }, timeout: 50 * time.Millisecond, cmdTimeout: c.cmdTimeout})
			n.Write(events)
			n.Close()
			if c.desktop == nil {
				if got := fmt.Sprint(desktop.keys()); got != "[question.human done.passed]" {
					t.Errorf("the desktop got %s", got)
				}
				return
			}
			var keys []string
			for _, e := range hookEvents(t, out) {
				keys = append(keys, e.Event)
			}
			if fmt.Sprint(keys) != "[question.human done.passed]" {
				t.Errorf("the command got %v; log %v", keys, logs.get())
			}
		})
	}
}

func TestCloseWaitsForTheCommandOnlyWhenThereIsOne(t *testing.T) {
	c := Config{Settings: Settings{Events: DefaultEvents()}}
	c.defaults()
	if c.wait != closeWait {
		t.Errorf("wait %s with no command", c.wait)
	}
	c = Config{Settings: Settings{Events: DefaultEvents(), Command: "true"}}
	c.defaults()
	if c.wait != closeWait+commandTimeout {
		t.Errorf("wait %s with a command", c.wait)
	}
}

// TestTheJSONAlwaysHoldsSixFields pins the fields docs/guide/notifications.md
// says are always there, as an empty notification has them.
func TestTheJSONAlwaysHoldsSixFields(t *testing.T) {
	raw, err := json.Marshal(hookEvent(Notification{}, time.Time{}))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for k := range fields {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	if got := fmt.Sprint(keys); got != "[body event group summary time version]" {
		t.Errorf("an empty notification's JSON holds %s", got)
	}
}

func TestAFullCommandQueueKeepsRoomForTheRunsEnd(t *testing.T) {
	var logs logLines
	// No worker reads the queue, as with a command that is behind.
	s := &commandSink{log: logs.log, queue: make(chan []byte, commandQueue+endRoom)}
	for i := range commandQueue + 3 {
		s.Send(Notification{Key: "step.failed", Group: GroupError, Step: fmt.Sprint(i)})
	}
	s.Send(Notification{Key: "done.passed", Group: GroupDone})
	s.Send(Notification{Key: "step.failed", Group: GroupError, Step: "after"})
	close(s.queue)
	var got []string
	for payload := range s.queue {
		var e HookEvent
		if err := json.Unmarshal(payload, &e); err != nil {
			t.Fatal(err)
		}
		got = append(got, e.Event+":"+e.Step)
	}
	if len(got) != commandQueue+1 || got[commandQueue-1] != fmt.Sprintf("step.failed:%d", commandQueue-1) || got[commandQueue] != "done.passed:" {
		t.Errorf("queued %v, want the first %d and then the run's end", got, commandQueue)
	}
	if l := logs.get(); len(l) != 1 || !strings.Contains(l[0], "dropped") {
		t.Errorf("logged %v, want one line for the drops", l)
	}
}
