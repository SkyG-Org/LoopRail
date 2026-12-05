package telemetry_test

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry/telemetrytest"
)

func telemetryDir(t *testing.T) string {
	t.Helper()
	dir, err := telemetry.Dir()
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func filesIn(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestRecordQueuesOneLineAndMakesTheID(t *testing.T) {
	telemetrytest.On(t)
	telemetry.Record(telemetry.CommandEvent{Command: "validate", Exit: 1, Ms: 12})

	events := telemetrytest.Queued(t)
	if len(events) != 1 {
		t.Fatalf("queued %d events, want 1", len(events))
	}
	st := telemetry.Status()
	if !st.On || st.Switch != telemetry.SwitchDefault || st.ID == "" {
		t.Fatalf("status = %+v, want on with an ID", st)
	}
	ev := events[0]
	want := map[string]any{"v": 1.0, "id": st.ID, "version": telemetrytest.Version, "event": "command", "command": "validate", "exit": 1.0, "ms": 12.0}
	for k, v := range want {
		if ev[k] != v {
			t.Errorf("%s = %v, want %v", k, ev[k], v)
		}
	}
	for _, k := range []string{"at", "os", "arch"} {
		if ev[k] == "" || ev[k] == nil {
			t.Errorf("%s is missing from %v", k, ev)
		}
	}
	if _, ok := ev["page"]; ok {
		t.Errorf("an empty page was queued: %v", ev)
	}
}

func TestTheIDStaysAndResetsWhenDeleted(t *testing.T) {
	telemetrytest.On(t)
	telemetry.Record(telemetry.CommandEvent{Command: "list"})
	first := telemetry.Status().ID
	telemetry.Record(telemetry.CommandEvent{Command: "list"})
	if again := telemetry.Status().ID; again != first {
		t.Fatalf("the ID changed from %s to %s", first, again)
	}
	if err := os.Remove(filepath.Join(telemetryDir(t), "id")); err != nil {
		t.Fatal(err)
	}
	if id := telemetry.Status().ID; id != "" {
		t.Fatalf("status made an ID: %s", id)
	}
	telemetry.Record(telemetry.CommandEvent{Command: "list"})
	if id := telemetry.Status().ID; id == "" || id == first {
		t.Fatalf("the ID after deleting it is %q, want a new one", id)
	}
}

// TestSwitches checks the switch Status names, and that under each switch
// that turns telemetry off, recording, flushing and starting with an event
// already queued writes no file, to the home or to the working folder a
// missing home could fall back to, and opens no connection.
func TestSwitches(t *testing.T) {
	writeConfig := func(body string) func(t *testing.T) {
		return func(t *testing.T) {
			dir := telemetryDir(t)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	writeTOML := func(body string, mode os.FileMode) func(t *testing.T) {
		return func(t *testing.T) {
			path := filepath.Join(os.Getenv("HOME"), ".looprail", "config.toml")
			if err := os.WriteFile(path, []byte(body), mode); err != nil {
				t.Fatal(err)
			}
			os.Chmod(path, mode)
		}
	}
	setenv := func(kv ...string) func(t *testing.T) {
		return func(t *testing.T) {
			for i := 0; i < len(kv); i += 2 {
				t.Setenv(kv[i], kv[i+1])
			}
		}
	}
	version := func(v string) func(t *testing.T) {
		return func(*testing.T) { telemetry.SetVersion(v) }
	}
	both := func(a, b func(t *testing.T)) func(t *testing.T) {
		return func(t *testing.T) { a(t); b(t) }
	}
	cases := []struct {
		name  string
		setup func(t *testing.T)
		want  telemetry.Switch
	}{
		{"on", func(*testing.T) {}, telemetry.SwitchDefault},
		{"version dev", version("dev"), telemetry.SwitchVersion},
		{"version empty", version(""), telemetry.SwitchVersion},
		{"version dirty", version(telemetrytest.Version + "-dirty"), telemetry.SwitchVersion},
		{"version dev build", version("2026.1.1-dev+0000000"), telemetry.SwitchVersion},
		{"version dev build dirty", version("2026.1.1-dev+0000000-dirty"), telemetry.SwitchVersion},
		{"env off", setenv(telemetry.EnvTelemetry, "off"), telemetry.SwitchEnv},
		{"env 0", setenv(telemetry.EnvTelemetry, "0"), telemetry.SwitchEnv},
		{"env false", setenv(telemetry.EnvTelemetry, "false"), telemetry.SwitchEnv},
		{"env OFF", setenv(telemetry.EnvTelemetry, "OFF"), telemetry.SwitchEnv},
		{"env False", setenv(telemetry.EnvTelemetry, "False"), telemetry.SwitchEnv},
		{"do not track", setenv(telemetry.EnvDoNotTrack, "1"), telemetry.SwitchDoNotTrack},
		{"config off", writeConfig(`{"off":true}`), telemetry.SwitchConfig},
		{"config malformed", writeConfig(`{"off":`), telemetry.SwitchConfig},
		{"config.toml off", writeTOML("[telemetry]\nenabled = false\n", 0o600), telemetry.SwitchConfig},
		{"config.toml on", writeTOML("[telemetry]\nenabled = true\n", 0o600), telemetry.SwitchDefault},
		{"config.toml open to others", writeTOML("[telemetry]\nenabled = true\n", 0o644), telemetry.SwitchConfig},
		{"config.toml malformed", writeTOML("[telemetry\n", 0o600), telemetry.SwitchConfig},
		{"an older off beats config.toml on", both(writeConfig(`{"off":true}`), writeTOML("[telemetry]\nenabled = true\n", 0o600)), telemetry.SwitchConfig},
		{"a moved older off gives way to config.toml", both(writeConfig(`{"off":true,"migrated":true}`), writeTOML("[telemetry]\nenabled = true\n", 0o600)), telemetry.SwitchDefault},
		{"disabled version", writeConfig(`{"disabled_version":"` + telemetrytest.Version + `"}`), telemetry.SwitchDisabledVersion},
		{"no home", setenv("HOME", ""), telemetry.SwitchNoHome},
		{"missing home", func(t *testing.T) { t.Setenv("HOME", filepath.Join(t.TempDir(), "gone")) }, telemetry.SwitchNoHome},
		{"version before env", both(version("dev"), setenv(telemetry.EnvTelemetry, "off")), telemetry.SwitchVersion},
		{"env before do not track", setenv(telemetry.EnvTelemetry, "off", telemetry.EnvDoNotTrack, "1"), telemetry.SwitchEnv},
		{"env on does not beat do not track", setenv(telemetry.EnvTelemetry, "on", telemetry.EnvDoNotTrack, "1"), telemetry.SwitchDoNotTrack},
		{"do not track before config", both(setenv(telemetry.EnvDoNotTrack, "1"), writeConfig(`{"off":true}`)), telemetry.SwitchDoNotTrack},
		{"config before disabled version", writeConfig(`{"off":true,"disabled_version":"` + telemetrytest.Version + `"}`), telemetry.SwitchConfig},
		{"an older disabled version", writeConfig(`{"disabled_version":"2025.1.1+0000000"}`), telemetry.SwitchDefault},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := telemetrytest.On(t)
			home := os.Getenv("HOME")
			cwd, err := os.Getwd()
			if err != nil {
				t.Fatal(err)
			}
			telemetry.Record(telemetry.CommandEvent{Command: "queued"})
			tc.setup(t)
			places := []string{filepath.Join(home, ".looprail", "telemetry"), filepath.Join(cwd, ".looprail")}
			before := map[string][]string{}
			for _, p := range places {
				before[p] = filesIn(t, p)
			}

			st := telemetry.Status()
			if st.Switch != tc.want || st.On != (tc.want == telemetry.SwitchDefault) {
				t.Fatalf("status = %+v, want switch %s", st, tc.want)
			}
			telemetry.Record(telemetry.CommandEvent{Command: "run"})
			telemetry.Flush()
			telemetry.Start()
			telemetry.WaitForTest()
			if st.On {
				if len(c.Items()) != 2 {
					t.Fatalf("sent %d events, want 2", len(c.Items()))
				}
				return
			}
			for _, p := range places {
				if after := filesIn(t, p); !reflect.DeepEqual(before[p], after) {
					t.Fatalf("telemetry off wrote files to %s: %v, then %v", p, before[p], after)
				}
			}
			if c.Conns() != 0 {
				t.Fatalf("telemetry off opened %d connections", c.Conns())
			}
		})
	}
}

func TestSetEnabledWritesTheSwitch(t *testing.T) {
	telemetrytest.On(t)
	if err := telemetry.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	if st := telemetry.Status(); st.On || st.Switch != telemetry.SwitchConfig {
		t.Fatalf("after off, status = %+v", st)
	}
	if err := telemetry.SetEnabled(true); err != nil {
		t.Fatal(err)
	}
	if st := telemetry.Status(); !st.On {
		t.Fatalf("after on, status = %+v", st)
	}
	t.Setenv("HOME", "")
	if err := telemetry.SetEnabled(false); err == nil {
		t.Fatal("SetEnabled with no home did not fail")
	}
}

// A test binary must never reach the built-in endpoint, whatever else is on.
func TestATestBinaryNeverDialsTheBuiltInEndpoint(t *testing.T) {
	c := telemetrytest.On(t)
	var dials atomic.Int32
	rt := &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		dials.Add(1)
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	client := telemetry.NewTestClient(1001, rt, nil)
	client.SetVersion(telemetrytest.Version)
	t.Cleanup(client.Wait)

	t.Setenv(telemetry.EnvURL, "")
	if st := telemetry.Status(); st.On || st.Switch != telemetry.SwitchTestBinary {
		t.Fatalf("status = %+v, want off by test_binary", st)
	}
	client.Record(telemetry.CommandEvent{Command: "run"})
	client.Start()
	client.Flush()
	client.Wait()
	if n := dials.Load(); n != 0 {
		t.Fatalf("a test binary with no %s dialled %d times", telemetry.EnvURL, n)
	}
	if files := filesIn(t, telemetryDir(t)); len(files) != 0 {
		t.Fatalf("telemetry off wrote %v", files)
	}

	t.Setenv(telemetry.EnvURL, c.URL)
	client.Record(telemetry.CommandEvent{Command: "run"})
	client.Flush()
	client.Wait()
	if dials.Load() == 0 || len(c.Items()) != 1 {
		t.Fatalf("with the URL set, dials = %d and events = %d, want a send", dials.Load(), len(c.Items()))
	}
}

func TestAnUnusableHomeDropsEventsQuietly(t *testing.T) {
	cases := map[string]func(t *testing.T) string{
		"missing": func(t *testing.T) string { return filepath.Join(t.TempDir(), "gone") },
		"read-only": func(t *testing.T) string {
			if os.Geteuid() == 0 {
				t.Skip("root writes to a read-only folder")
			}
			home := t.TempDir()
			if err := os.Chmod(home, 0o500); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.Chmod(home, 0o700) })
			return home
		},
	}
	for name, home := range cases {
		t.Run(name, func(t *testing.T) {
			c := telemetrytest.On(t)
			dir := home(t)
			t.Setenv("HOME", dir)
			out := captureOutput(t, func() {
				telemetry.Record(telemetry.CommandEvent{Command: "run"})
				telemetry.Start()
				telemetry.Notice(os.Stderr)
				telemetry.WaitForTest()
				if b := telemetry.Batch(); string(b) != "[]" {
					t.Errorf("batch = %s, want []", b)
				}
			})
			if out != "" {
				t.Fatalf("telemetry wrote %q", out)
			}
			if c.Conns() != 0 {
				t.Fatalf("telemetry opened %d connections", c.Conns())
			}
			if _, err := os.Stat(filepath.Join(dir, ".looprail")); err == nil {
				t.Fatal("telemetry wrote to the home")
			}
		})
	}
}

func TestStringsAreNamesOrInvalid(t *testing.T) {
	telemetrytest.On(t)
	telemetry.Record(telemetry.ErrorEvent{
		Class: "nonsense",
		Where: "my file.toml",
		Rule:  strings.Repeat("a", 100),
		Kind:  "Agent",
	})
	telemetry.Record(telemetry.RunEndEvent{
		Via:       telemetry.ViaMCP,
		Outcome:   telemetry.OutcomeNotStarted,
		Steps:     map[string]int{"agent-gate": 1, "x y": 2, "Z": 3},
		Harnesses: []string{"claude", "/tmp/My Harness", "claude"},
	})
	events := telemetrytest.Queued(t)
	if len(events) != 2 {
		t.Fatalf("queued %d events, want 2", len(events))
	}
	errEv, runEv := events[0], events[1]
	want := map[string]any{"class": "invalid", "where": "invalid", "rule": strings.Repeat("a", 64), "kind": "invalid"}
	for k, v := range want {
		if errEv[k] != v {
			t.Errorf("%s = %v, want %v", k, errEv[k], v)
		}
	}
	if runEv["via"] != "mcp" || runEv["outcome"] != "not_started" {
		t.Errorf("enums were changed: %v", runEv)
	}
	if steps := runEv["steps"].(map[string]any); !reflect.DeepEqual(steps, map[string]any{"agent-gate": 1.0, "invalid": 5.0}) {
		t.Errorf("steps = %v", steps)
	}
	if h := runEv["harnesses"]; !reflect.DeepEqual(h, []any{"claude", "invalid"}) {
		t.Errorf("harnesses = %v", h)
	}
	if _, ok := runEv["mode"]; ok {
		t.Errorf("an empty mode was queued: %v", runEv)
	}
}

func TestEventsDescribeEveryField(t *testing.T) {
	events := telemetry.Events()
	if len(events) != 5 {
		t.Fatalf("%d events, want 5", len(events))
	}
	for _, e := range events {
		ev, ok := reflect.New(e.Type).Elem().Interface().(telemetry.Event)
		if !ok || telemetry.EventName(ev) != e.Name {
			t.Errorf("%s: its struct %v does not send it", e.Name, e.Type)
		}
		if e.When == "" {
			t.Errorf("%s says nothing of when it is sent", e.Name)
		}
		for i := range e.Type.NumField() {
			f := e.Type.Field(i)
			if f.Tag.Get("json") == "" || f.Tag.Get("desc") == "" {
				t.Errorf("%s.%s needs a json and a desc tag", e.Type.Name(), f.Name)
			}
		}
	}
	env := reflect.TypeFor[telemetry.Envelope]()
	for f := range env.Fields() {
		if f.Tag.Get("json") == "" || f.Tag.Get("desc") == "" {
			t.Errorf("Envelope.%s needs a json and a desc tag", f.Name)
		}
	}
	seen := map[telemetry.ErrorClass]bool{}
	for _, c := range telemetry.ErrorClasses() {
		if c.Class == "" || c.When == "" || seen[c.Class] {
			t.Errorf("error class %q is empty, undescribed or listed twice", c.Class)
		}
		seen[c.Class] = true
	}
}

func TestNoticeText(t *testing.T) {
	text := telemetry.NoticeText()
	for _, want := range []string{"anonymous", "looprail telemetry off", "LOOPRAIL_TELEMETRY=off", telemetry.DocsURL} {
		if !strings.Contains(text, want) {
			t.Errorf("the notice lacks %q:\n%s", want, text)
		}
	}
}

func TestNoticePrintsOnceToATerminal(t *testing.T) {
	telemetrytest.On(t)
	var term, pipe bytes.Buffer
	client := telemetry.NewTestClient(1001, http.DefaultTransport, func(w io.Writer) bool { return w == &term })
	client.SetVersion(telemetrytest.Version)

	client.Notice(&pipe)
	if pipe.Len() != 0 {
		t.Fatalf("the notice went to a non-terminal: %q", pipe.String())
	}
	t.Setenv(telemetry.EnvTelemetry, "off")
	client.Notice(&term)
	if term.Len() != 0 {
		t.Fatalf("the notice printed with telemetry off: %q", term.String())
	}
	os.Unsetenv(telemetry.EnvTelemetry)
	client.Notice(&term)
	client.Notice(&term)
	if term.String() != telemetry.NoticeText() {
		t.Fatalf("the terminal got %q, want the notice once", term.String())
	}
}

func TestSetTerminalForTestIsRestoredByReset(t *testing.T) {
	telemetrytest.On(t)
	var term bytes.Buffer
	telemetrytest.Terminal(t, &term)
	telemetry.ResetForTest()
	telemetry.SetVersion(telemetrytest.Version)
	telemetry.Notice(&term)
	if term.Len() != 0 {
		t.Fatalf("the notice took a buffer for a terminal after ResetForTest: %q", term.String())
	}
	var other bytes.Buffer
	telemetrytest.Terminal(t, &term)
	telemetry.Notice(&other)
	if other.Len() != 0 {
		t.Fatalf("Terminal made another writer a terminal: %q", other.String())
	}
	telemetry.Notice(&term)
	if term.String() != telemetry.NoticeText() {
		t.Fatalf("the terminal got %q, want the notice", term.String())
	}
}

func TestDevNullIsNotATerminal(t *testing.T) {
	f, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if telemetry.IsTerminal(f) || telemetry.IsTerminal(&bytes.Buffer{}) {
		t.Fatal("a non-terminal counts as a terminal")
	}
}

// captureOutput runs fn with stdout and stderr going to a pipe, and returns
// what reached it.
func captureOutput(t *testing.T, fn func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan string)
	go func() {
		var b bytes.Buffer
		_, _ = b.ReadFrom(r)
		done <- b.String()
	}()
	stdout, stderr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = w, w
	func() {
		defer func() { os.Stdout, os.Stderr = stdout, stderr }()
		fn()
	}()
	w.Close()
	out := <-done
	r.Close()
	return out
}
