package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// notifySink has the runs this test starts write their notifications to a
// file, in place of the desktop, with the default settings, and returns it.
func notifySink(t *testing.T) string {
	t.Helper()
	sink := filepath.Join(t.TempDir(), "notifications.jsonl")
	t.Setenv("HOME", t.TempDir())
	t.Setenv(notify.EnvNotify, "")
	t.Setenv(notify.EnvNotifyCommand, "")
	t.Setenv(notify.EnvTestSink, sink)
	return sink
}

// notified is what the sink holds so far.
func notified(t *testing.T, sink string) []notify.Record {
	f, err := os.Open(sink)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []notify.Record
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var r notify.Record
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("%s: %v", sc.Text(), err)
		}
		out = append(out, r)
	}
	return out
}

func notifiedKeys(recs []notify.Record) []string {
	var out []string
	for _, r := range recs {
		if r.Closed != 0 {
			out = append(out, "closed")
			continue
		}
		out = append(out, r.Key)
	}
	return out
}

// waitNotified waits until the sink holds key, and returns what it holds.
func waitNotified(t *testing.T, sink, key string) []notify.Record {
	t.Helper()
	var recs []notify.Record
	waitfor.WaitFor(t, "a "+key+" notification", func() bool {
		recs = notified(t, sink)
		return slices.Contains(notifiedKeys(recs), key)
	})
	return recs
}

func record(recs []notify.Record, key string) notify.Record {
	for _, r := range recs {
		if r.Key == key {
			return r
		}
	}
	return notify.Record{}
}

// TestRunNotifiesTheDesktop runs a looprail with a human step detached,
// answers it and lets it pass; one with a failing step under --std and
// --unattended; and one on --web cancelled while it waits, and checks what
// each notifies through the runner's sink.
func TestRunNotifiesTheDesktop(t *testing.T) {
	t.Run("detached", func(t *testing.T) {
		sink := notifySink(t)
		wf := writeLooprail(t, askingLooprail)
		dir := filepath.Join(t.TempDir(), "run")
		hook := filepath.Join(t.TempDir(), "hook.jsonl")
		var stdout, stderr lockedBuffer
		args := []string{"run", "--detach", "--dir", dir, "--notify-command", "{ cat; echo; } >> '" + hook + "'", wf, "{}"}
		if code := Run(context.Background(), args, strings.NewReader(""), &stdout, &stderr); code != 0 {
			t.Fatalf("run --detach: exit %d\n%s", code, stderr.String())
		}
		t.Cleanup(func() {
			rundir.KillOwner(dir)
			waitfor.WaitFor(t, "the run to end", func() bool { return !rundir.Running(dir) })
		})
		q := record(waitNotified(t, sink, "question.human"), "question.human")
		id := filepath.Base(dir)
		if q.Started != notify.StartedDetached || q.RunID != id || q.Step != "ask" || q.Action != "" {
			t.Errorf("got %+v", q)
		}
		for _, want := range []string{"step ask", "started with --detach, run " + id, dir, "looprail runs status " + id} {
			if !strings.Contains(q.Body, want) {
				t.Errorf("body %q lacks %q", q.Body, want)
			}
		}
		if strings.Contains(q.Summary+q.Body, "Go on") {
			t.Errorf("the notification shows the question's text: %s\n%s", q.Summary, q.Body)
		}
		if code, _, errOut := runCLI(t, "answer", "--text", "yes", dir); code != 0 {
			t.Fatalf("answer: exit %d\n%s", code, errOut)
		}
		recs := waitNotified(t, sink, "done.passed")
		if got := notifiedKeys(recs); !slices.Equal(got, []string{"question.human", "closed", "done.passed"}) {
			t.Errorf("notified %v", got)
		}
		if recs[1].Closed != q.ID {
			t.Errorf("closed %d, want the question's %d", recs[1].Closed, q.ID)
		}
		var hooked []notify.HookEvent
		waitfor.WaitFor(t, "the notify command's done.passed", func() bool {
			hooked = hookEvents(t, hook)
			return len(hooked) == 2
		})
		if h := hooked[0]; h.Event != "question.human" || h.RunID != id || h.RunDir != dir || h.Started != notify.StartedDetached || h.Step != "ask" {
			t.Errorf("the command read %+v", h)
		}
		if hooked[1].Event != "done.passed" {
			t.Errorf("the command read %+v last", hooked[1])
		}
	})

	t.Run("std unattended", func(t *testing.T) {
		sink := notifySink(t)
		wf := writeLooprail(t, `
[metadata]
spec_version = "1.0.0"
name = "breaks"

[[step.lint]]
kind = "shell"
description = "Fails."
run = ["echo the-secret-output; exit 3"]
`)
		var stdout, stderr lockedBuffer
		code := Run(context.Background(), []string{"run", "--std", "--unattended", "--dir", filepath.Join(t.TempDir(), "run"), wf, "{}"}, strings.NewReader(""), &stdout, &stderr)
		if code != 1 {
			t.Fatalf("exit %d\n%s", code, stderr.String())
		}
		recs := notified(t, sink)
		if got := notifiedKeys(recs); !slices.Equal(got, []string{"step.failed", "done.failed"}) {
			t.Fatalf("notified %v", got)
		}
		for _, r := range recs {
			if r.Started != notify.StartedStd || strings.Contains(r.Body, "secret") || strings.Contains(r.Body, "exit") {
				t.Errorf("%s: started %s, body %q", r.Key, r.Started, r.Body)
			}
		}
		if !strings.Contains(recs[1].Body, "failed at step lint") {
			t.Errorf("done.failed body %q does not name the step", recs[1].Body)
		}
	})

	t.Run("web cancelled", func(t *testing.T) {
		sink := notifySink(t)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		r, _ := waitingRun(t, ctx)
		q := record(waitNotified(t, sink, "question.human"), "question.human")
		if q.Started != notify.StartedWeb || q.Action != r.url {
			t.Errorf("started %s, click %q; want web and %q", q.Started, q.Action, r.url)
		}
		token := strings.Split(r.url, "/")[3]
		if strings.Contains(q.Summary+q.Body, token) {
			t.Error("the notification's text holds the page's token")
		}
		cancel()
		r.exit()
		recs := notified(t, sink)
		done := record(recs, "done.cancelled")
		if done.Key == "" || done.Action != "" || !strings.Contains(done.Body, "looprail run --continue") {
			t.Errorf("notified %v; done.cancelled %+v", notifiedKeys(recs), done)
		}
		events, err := os.ReadFile(filepath.Join(movedRunDir(t, recs), rundir.EventsFile))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(events), token) {
			t.Error("events.jsonl holds the page's token")
		}
	})
}

// movedRunDir is the run folder the notifications name.
func movedRunDir(t *testing.T, recs []notify.Record) string {
	t.Helper()
	for _, r := range recs {
		if r.RunDir != "" {
			return r.RunDir
		}
	}
	t.Fatal("no notification names the run folder")
	return ""
}

func TestOnlyAnExplicitNotifyWarnsOfNoBus(t *testing.T) {
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "disabled:")
	on := notify.Resolved{Settings: notify.Settings{Events: notify.DefaultEvents()}}
	var stderr strings.Builder
	warnNoBus(runOptions{notify: on}, &stderr)
	if stderr.Len() != 0 {
		t.Errorf("the default warned: %q", stderr.String())
	}
	on.Explicit = true
	warnNoBus(runOptions{notify: on}, &stderr)
	if !strings.Contains(stderr.String(), "--notify: no session bus; the run goes on without notifications") {
		t.Errorf("an explicit --notify warned %q", stderr.String())
	}
	stderr.Reset()
	on.Command = "true"
	warnNoBus(runOptions{notify: on}, &stderr)
	if !strings.Contains(stderr.String(), "through the notify command only") {
		t.Errorf("with a notify command, warned %q", stderr.String())
	}
}

func TestNotifyCommand(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(notify.EnvNotify, "")
	t.Setenv(notify.EnvNotifyCommand, "")
	t.Setenv(notify.EnvTestSink, "")
	for _, c := range []struct {
		args []string
		code int
		out  string
	}{
		{[]string{"notify", "off"}, 0, "Notifications are off: this is a test binary.\n"},
		{[]string{"notify", "on", "-done.passed"}, 0, ""},
		{[]string{"notify", "on", "-done.passed,-step.failed"}, 0, ""},
		{[]string{"notify", "on", "-nope"}, 2, ""},
		{[]string{"notify", "on", "needs-input,-question.agent"}, 0, ""},
		{[]string{"notify", "on", "nope"}, 2, ""},
		{[]string{"notify", "detail", "on"}, 0, "Notification detail is on.\n"},
		{[]string{"notify", "detail", "maybe"}, 2, ""},
		{[]string{"notify"}, 2, ""},
		{[]string{"notify", "test"}, 1, "No notification was sent: off in a test binary.\n"},
		{[]string{"notify", "off", "--json"}, 2, ""},
	} {
		code, out, _ := runCLI(t, c.args...)
		if code != c.code || c.out != "" && out != c.out {
			t.Errorf("%v: exit %d, %q; want %d, %q", c.args, code, out, c.code, c.out)
		}
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".looprail", "config.toml"))
	if err != nil || !strings.Contains(string(data), `events = "needs-input,-question.agent"`) || !strings.Contains(string(data), `detail = true`) {
		t.Errorf("config.toml: %s, %v", data, err)
	}
	code, out, _ := runCLI(t, "notify", "status", "--json")
	var st notifyStatus
	if err := json.Unmarshal([]byte(out), &st); code != 0 || err != nil || st.Switch != string(notify.SwitchTestBinary) || !st.Detail {
		t.Errorf("status --json: exit %d, %v, %+v", code, err, st)
	}
	if code, out, _ := runCLI(t, "notify", "status"); code != 0 || !strings.Contains(out, "\n  Switch   test_binary\n") || !strings.Contains(out, "\n  Detail   on\n") {
		t.Errorf("status: exit %d\n%s", code, out)
	}
}

// hookEvents is the complete lines a notify command appended to path.
func hookEvents(t *testing.T, path string) []notify.HookEvent {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	lines := strings.Split(string(data), "\n")
	var out []notify.HookEvent
	for _, line := range lines[:len(lines)-1] {
		var e notify.HookEvent
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		out = append(out, e)
	}
	return out
}

func TestNotifyCommandSetShowAndTest(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(notify.EnvNotify, "")
	t.Setenv(notify.EnvNotifyCommand, "")
	t.Setenv(notify.EnvTestSink, filepath.Join(t.TempDir(), "sink.jsonl"))
	hook := filepath.Join(t.TempDir(), "hook.jsonl")
	command := "{ cat; echo; } >> '" + hook + "'"
	if code, _, errOut := runCLI(t, "notify", "command", "set", command); code != 0 {
		t.Fatalf("command set: exit %d\n%s", code, errOut)
	}
	if fi, err := os.Stat(filepath.Join(home, ".looprail", "config.toml")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("config.toml: %v, %v; want 0600", fi.Mode().Perm(), err)
	}
	code, out, _ := runCLI(t, "notify", "command", "show", "--json")
	var shown notifyCommandShow
	if err := json.Unmarshal([]byte(out), &shown); code != 0 || err != nil || shown.Command != command || shown.Source != "config" {
		t.Errorf("command show --json: exit %d, %v, %+v", code, err, shown)
	}
	t.Setenv(notify.EnvNotifyCommand, "true")
	if code, out, _ := runCLI(t, "notify", "status"); code != 0 || !strings.Contains(out, "\n  Command  true (from LOOPRAIL_NOTIFY_COMMAND)\n") {
		t.Errorf("status: exit %d\n%s", code, out)
	}
	t.Setenv(notify.EnvNotifyCommand, "")
	code, out, _ = runCLI(t, "notify", "status", "--json")
	var st notifyStatus
	if err := json.Unmarshal([]byte(out), &st); code != 0 || err != nil || st.Command != command || st.CommandSource != "config" {
		t.Errorf("status --json: exit %d, %v, %+v", code, err, st)
	}
	if code, out, _ := runCLI(t, "notify", "test"); code != 0 || !strings.Contains(out, "Ran the notify command: exit status 0.") {
		t.Errorf("test: exit %d\n%s", code, out)
	}
	if got := hookEvents(t, hook); len(got) != 1 || got[0].Event != "test" || got[0].Version != notify.HookVersion {
		t.Errorf("the command read %+v", got)
	}
	t.Setenv(notify.EnvNotifyCommand, "echo nope >&2; exit 4")
	if code, out, _ := runCLI(t, "notify", "test"); code != 1 || !strings.Contains(out, "exit status 4: nope") {
		t.Errorf("test with a failing command: exit %d\n%s", code, out)
	}
	t.Setenv(notify.EnvNotifyCommand, "")
	if code, out, _ := runCLI(t, "notify", "command", "clear"); code != 0 || !strings.Contains(out, "cleared") {
		t.Errorf("command clear: exit %d\n%s", code, out)
	}
	if code, out, _ := runCLI(t, "notify", "command", "show"); code != 0 || out != "Command: none\n" {
		t.Errorf("command show: exit %d, %q", code, out)
	}
	if code, _, _ := runCLI(t, "notify", "command", "set", " "); code != 2 {
		t.Errorf("an empty command: exit %d", code)
	}
	open, problem := openMode()
	if err := os.Chmod(filepath.Join(home, ".looprail", "config.toml"), open); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"notify", "status"}, {"notify", "off"}, {"telemetry", "status"}, {"config", "list"}} {
		if code, _, errOut := runCLI(t, args...); code != 2 || !strings.Contains(errOut, problem) || !strings.Contains(errOut, "chmod 600") {
			t.Errorf("%v with a %04o file: exit %d, stderr %q", args, open, code, errOut)
		}
	}
}

// notify's --json output is notify status's.
func init() {
	outputCases["notify status"] = outputCases["notify"]
	delete(outputCases, "notify")
}

// TestNotifyAndTelemetryActionsAreCommands checks each action has help of
// its own and is a command of help --json, and that the old notify
// spellings are hidden, name what replaces them and say until when they
// work.
func TestNotifyAndTelemetryActionsAreCommands(t *testing.T) {
	actions := []string{"notify on", "notify off", "notify status", "notify test", "telemetry off", "telemetry on", "telemetry status", "telemetry show"}
	for _, path := range actions {
		code, out, errOut := runCLI(t, append([]string{"help"}, strings.Fields(path)...)...)
		if n := commandNode(path); code != 0 || n == nil || !strings.HasPrefix(out, "looprail "+path+" - "+n.summary+"\n") && !strings.HasPrefix(out, "looprail "+path+"\n"+n.summary+"\n") {
			t.Errorf("help %s: exit %d\n%s%s", path, code, out, errOut)
		}
	}
	if names := commandNames(); !slices.Equal(slices.DeleteFunc(slices.Clone(names), func(n string) bool { return !slices.Contains(actions, n) }), []string{"telemetry off", "telemetry on", "telemetry status", "telemetry show", "notify on", "notify off", "notify status", "notify test"}) {
		t.Errorf("help --json lists %v", names)
	}
	code, out, _ := runCLI(t, "help", "notify")
	if code != 0 || strings.Contains(out, "detail on") || !strings.Contains(out, "Usage\n  looprail notify on [events] | off | status | test\n") || strings.Contains(out, "notify detail") || strings.Contains(out, "command set <") || strings.Contains(out, "command clear") || strings.Contains(out, "command show") {
		t.Errorf("help notify: exit %d\n%s", code, out)
	}
	for path, by := range map[string]string{"notify detail": "config set", "notify command set": "config set", "notify command clear": "config unset", "notify command show": "config get"} {
		n := commandNode(path)
		if n == nil || !n.hidden || n.replacedBy != by || n.until != notifyMovesUntil || !strings.Contains(strings.Join(n.details, " "), notifyMovesUntil) {
			t.Errorf("%s: %+v", path, n)
		}
	}
}
