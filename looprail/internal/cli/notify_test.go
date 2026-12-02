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
		var stdout, stderr lockedBuffer
		if code := Run(context.Background(), []string{"run", "--detach", "--dir", dir, wf, "{}"}, strings.NewReader(""), &stdout, &stderr); code != 0 {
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
		for _, want := range []string{"step ask", "started with --detach, run " + id, dir, "looprail status " + id} {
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
	if !strings.Contains(stderr.String(), "--notify: no session bus") {
		t.Errorf("an explicit --notify warned %q", stderr.String())
	}
}

func TestNotifyCommand(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(notify.EnvNotify, "")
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
	data, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".looprail", "notify", "config.json"))
	if err != nil || !strings.Contains(string(data), `"events": "needs-input,-question.agent"`) || !strings.Contains(string(data), `"detail": true`) {
		t.Errorf("config.json: %s, %v", data, err)
	}
	code, out, _ := runCLI(t, "notify", "status", "--json")
	var st notifyStatus
	if err := json.Unmarshal([]byte(out), &st); code != 0 || err != nil || st.Switch != string(notify.SwitchTestBinary) || !st.Detail {
		t.Errorf("status --json: exit %d, %v, %+v", code, err, st)
	}
	if code, out, _ := runCLI(t, "notify", "status"); code != 0 || !strings.Contains(out, "Switch: test_binary\n") || !strings.Contains(out, "Detail: on\n") {
		t.Errorf("status: exit %d\n%s", code, out)
	}
}
