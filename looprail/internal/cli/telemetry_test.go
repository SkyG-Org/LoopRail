package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/catalog"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry/telemetrytest"
)

// telemetryOn turns telemetry on against a collector that fails every
// send, so whatever a command records is back in the queue once the
// background sends end.
func telemetryOn(t *testing.T) *telemetrytest.Collector {
	t.Helper()
	c := telemetrytest.On(t)
	c.Reply(telemetrytest.Fail)
	return c
}

// queued waits for the background sends and returns the queue.
func queued(t *testing.T) []map[string]any {
	t.Helper()
	telemetry.WaitForTest()
	return telemetrytest.Queued(t)
}

// rawQueue is the queue file's bytes, for checks that nothing of a file or
// an argument reached it.
func rawQueue(t *testing.T) string {
	t.Helper()
	telemetry.WaitForTest()
	dir, err := telemetry.Dir()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "queue.jsonl"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func eventsNamed(events []map[string]any, name string) []map[string]any {
	var out []map[string]any
	for _, ev := range events {
		if ev["event"] == name {
			out = append(out, ev)
		}
	}
	return out
}

func onlyCommand(t *testing.T, events []map[string]any) map[string]any {
	t.Helper()
	cmds := eventsNamed(events, "command")
	if len(cmds) != 1 {
		t.Fatalf("want one command event, got %v", events)
	}
	return cmds[0]
}

func TestTelemetryRecordsACommand(t *testing.T) {
	telemetryOn(t)
	wf := writeLooprail(t, goodLooprail)
	if code, _, _ := runCLI(t, "validate", wf); code != 0 {
		t.Fatalf("exit %d", code)
	}
	events := queued(t)
	if len(events) != 1 {
		t.Fatalf("want one event, got %v", events)
	}
	ev := events[0]
	ms, _ := ev["ms"].(float64)
	if ev["event"] != "command" || ev["command"] != "validate" || ev["exit"] != 0.0 || ms < 0 || ms > 60_000 {
		t.Errorf("event %v", ev)
	}
	if _, ok := ev["page"]; ok {
		t.Errorf("validate has a page: %v", ev)
	}
}

func TestTelemetryRecordsTheRulesAnInvalidFileBreaks(t *testing.T) {
	telemetryOn(t)
	dir := t.TempDir()
	child := filepath.Join(dir, "secret-child.toml")
	writeFile(t, child, "[metadata]\nspec_version = \"1.0.0\"\ndescription = \"private words\"\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"true\"]\n")
	wf := filepath.Join(dir, "secret-parent.toml")
	writeFile(t, wf, "[metadata]\nspec_version = \"1.0.0\"\nname = \"parent\"\n\n[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nlooprail = "+strconv.Quote(relative(t, child))+"\n")
	if code, _, _ := runCLI(t, "validate", wf); code != 2 {
		t.Fatalf("exit %d", code)
	}
	events := queued(t)
	var rules []string
	for _, ev := range eventsNamed(events, "error") {
		if ev["class"] != "invalid_file" || ev["where"] != "validate" {
			t.Errorf("error event %v", ev)
		}
		rules = append(rules, fmt.Sprint(ev["rule"]))
	}
	slices.Sort(rules)
	if !slices.Equal(rules, []string{"looprail-invalid", "name-required"}) {
		t.Errorf("rules %v", rules)
	}
	if cmd := onlyCommand(t, events); cmd["command"] != "validate" || cmd["exit"] != 2.0 {
		t.Errorf("command %v", cmd)
	}
	raw := rawQueue(t)
	for _, s := range []string{dir, "secret", "private words", "parent", "step.run"} {
		if strings.Contains(raw, s) {
			t.Errorf("the queue holds %q: %s", s, raw)
		}
	}
}

// TestRecordInvalidFileCountsEachRuleOnceAndAtMostTen covers recordInvalidFile,
// the invalid-file event of validate. TestRunTelemetryCapsInvalidFileRules in
// the runner package covers the same cap in runTelemetry.invalidFile, the
// event of a run.
func TestRecordInvalidFileCountsEachRuleOnceAndAtMostTen(t *testing.T) {
	telemetryOn(t)
	var errs []catalog.LoadError
	for i := range 12 {
		rule := fmt.Sprintf("rule-%d", i)
		errs = append(errs, catalog.LoadError{Rule: rule, Errors: []catalog.LoadError{{Rule: rule}, {Rule: "rule-0"}}})
	}
	recordInvalidFile(errs)
	var rules []string
	for _, ev := range queued(t) {
		rules = append(rules, fmt.Sprint(ev["rule"]))
	}
	want := []string{"rule-0", "rule-1", "rule-2", "rule-3", "rule-4", "rule-5", "rule-6", "rule-7", "rule-8", "rule-9"}
	if !slices.Equal(rules, want) {
		t.Errorf("rules %v", rules)
	}
}

func TestTelemetryNeverRecordsAnUnknownCommand(t *testing.T) {
	telemetryOn(t)
	if code, _, _ := runCLI(t, "nosuchcommand"); code != 2 {
		t.Fatalf("exit %d", code)
	}
	events := queued(t)
	if cmd := onlyCommand(t, events); cmd["command"] != "unknown" || cmd["exit"] != 2.0 {
		t.Errorf("command %v", cmd)
	}
	errs := eventsNamed(events, "error")
	if len(errs) != 1 || errs[0]["class"] != "invalid_invocation" {
		t.Errorf("errors %v", errs)
	}
	if raw := rawQueue(t); strings.Contains(raw, "nosuchcommand") {
		t.Errorf("the queue holds the word typed: %s", raw)
	}
}

func TestTelemetryNamesCommandsFromTheFixedList(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want string
	}{
		{nil, "none"},
		{[]string{"-h"}, "help"},
		{[]string{"--help"}, "help"},
		{[]string{"help", "validate"}, "help"},
		{[]string{"version"}, "version"},
	} {
		t.Run(fmt.Sprint(tt.args), func(t *testing.T) {
			telemetryOn(t)
			runCLI(t, tt.args...)
			events := queued(t)
			if cmd := onlyCommand(t, events); cmd["command"] != tt.want {
				t.Errorf("command %v", cmd)
			}
			if errs := eventsNamed(events, "error"); len(errs) != 0 {
				t.Errorf("errors %v", errs)
			}
		})
	}
}

// TestTelemetryRecordsAFlagError gives every command that parses its
// arguments a flag it does not have: dispatch refuses it with exit 2 and
// records one invalid invocation, and nothing for a quiet command.
func TestTelemetryRecordsAFlagError(t *testing.T) {
	for _, n := range allNodes() {
		if n.run == nil || n.rawArgs {
			continue
		}
		t.Run(n.path, func(t *testing.T) {
			telemetryOn(t)
			if code, _, _ := runCLI(t, append(strings.Fields(n.path), "--nosuchflag")...); code != 2 {
				t.Fatalf("exit %d", code)
			}
			errs := eventsNamed(queued(t), "error")
			if n.isQuiet() {
				if len(errs) != 0 {
					t.Errorf("a quiet command recorded %v", errs)
				}
				return
			}
			if len(errs) != 1 || errs[0]["class"] != "invalid_invocation" || errs[0]["where"] != whereName(n.path) {
				t.Errorf("errors %v", errs)
			}
		})
	}
}

func TestTelemetryHelpIsNoFlagError(t *testing.T) {
	telemetryOn(t)
	runCLI(t, "validate", "--help")
	if errs := eventsNamed(queued(t), "error"); len(errs) != 0 {
		t.Errorf("errors %v", errs)
	}
}

func TestTelemetryRecordsTheSpecPage(t *testing.T) {
	for _, tt := range []struct {
		args []string
		page string
	}{
		{[]string{"spec", "kinds/api"}, "kinds/api"},
		{[]string{"spec", "zebrapagename42"}, "unknown"},
		{[]string{"spec"}, "index"},
		{[]string{"spec", "--all"}, "all"},
		{[]string{"spec", "--json"}, "json"},
	} {
		t.Run(tt.page, func(t *testing.T) {
			telemetryOn(t)
			runCLI(t, tt.args...)
			if cmd := onlyCommand(t, queued(t)); cmd["command"] != "spec" || cmd["page"] != tt.page {
				t.Errorf("command %v", cmd)
			}
			noContent(t, "zebrapagename42")
		})
	}
}

func TestQuietCommandsRecordNothingAndStartNoSender(t *testing.T) {
	c := telemetryOn(t)
	telemetry.Record(telemetry.CommandEvent{Command: "list"})
	for _, args := range [][]string{
		{"hook", "post-tool-use"},
		{"hook", "post-tool-use", "--nosuchflag"},
		{"statusline"},
		{"statusline", "--nosuchflag"},
		{"telemetry", "status"},
		{"telemetry", "show"},
		{"telemetry", "--nosuchflag"},
	} {
		runCLI(t, args...)
	}
	if events := queued(t); len(events) != 1 || events[0]["command"] != "list" {
		t.Errorf("queue %v", events)
	}
	if n := c.Conns(); n != 0 {
		t.Errorf("%d connections to the collector", n)
	}
	runCLI(t, "version")
	telemetry.WaitForTest()
	if len(c.Batches()) == 0 {
		t.Error("version started no sender")
	}
}

func TestTelemetryRecordsAPanicAndPanicsOn(t *testing.T) {
	telemetryOn(t)
	got := func() (got any) {
		defer func() { got = recover() }()
		recorded([]string{"run"}, func(ev *telemetry.CommandEvent) int {
			ev.Command = "run"
			panic("boom")
		})
		return nil
	}()
	if got != "boom" {
		t.Errorf("recovered %v, want the panic", got)
	}
	events := queued(t)
	if len(events) != 1 || events[0]["event"] != "error" || events[0]["class"] != "panic" || events[0]["where"] != "run" {
		t.Errorf("queue %v", events)
	}
}

func TestTelemetryOffWritesNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(telemetry.EnvURL, "http://127.0.0.1:1/t/v1")
	runCLI(t, "validate", writeLooprail(t, goodLooprail))
	runCLI(t, "nosuchcommand")
	telemetry.WaitForTest()
	if _, err := os.Stat(filepath.Join(home, ".looprail")); !os.IsNotExist(err) {
		t.Errorf("telemetry off wrote %s: %v", filepath.Join(home, ".looprail"), err)
	}
}

func TestTelemetryCommandSwitches(t *testing.T) {
	telemetryOn(t)
	t.Setenv("COLUMNS", "200")
	want := func(args []string, out string) {
		t.Helper()
		code, got, errOut := runCLI(t, args...)
		if code != 0 || got != out || errOut != "" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q, want %q", args, code, got, errOut, out)
		}
	}
	status := []string{"telemetry", "status"}
	want(status, "Telemetry is on.\n  Switch  default (nothing turns it off)\n  ID      none yet\n  File    ~/.looprail/config.toml\n")
	want([]string{"telemetry", "off"}, "Telemetry is off.\n")
	want(status, "Telemetry is off.\n  Switch  config (telemetry.enabled = false in ~/.looprail/config.toml turns it off, as looprail telemetry off writes it)\n  ID      none yet\n  File    ~/.looprail/config.toml\n")
	want([]string{"telemetry", "on"}, "Telemetry is on.\n")

	runCLI(t, "version")
	telemetry.WaitForTest()
	id := telemetry.Status().ID
	if id == "" {
		t.Fatal("recording made no ID")
	}
	want(status, "Telemetry is on.\n  Switch  default (nothing turns it off)\n  ID      "+id+"\n  File    ~/.looprail/config.toml\n")

	t.Setenv(telemetry.EnvTelemetry, "off")
	want(status, "Telemetry is off.\n  Switch  LOOPRAIL_TELEMETRY (LOOPRAIL_TELEMETRY turns it off)\n  ID      "+id+"\n  File    ~/.looprail/config.toml\n")
	want([]string{"telemetry", "on"}, "Telemetry is still off: LOOPRAIL_TELEMETRY turns it off.\n")
	t.Setenv(telemetry.EnvTelemetry, "")
	t.Setenv(telemetry.EnvDoNotTrack, "1")
	want(status, "Telemetry is off.\n  Switch  DO_NOT_TRACK (DO_NOT_TRACK turns it off)\n  ID      "+id+"\n  File    ~/.looprail/config.toml\n")
}

func TestTelemetryCommandUsage(t *testing.T) {
	for args, usage := range map[string]string{
		"telemetry":          "looprail telemetry off | on | status | show",
		"telemetry nope":     "looprail telemetry off | on | status | show",
		"telemetry on off":   "looprail telemetry on",
		"telemetry status x": "looprail telemetry status [flags]",
	} {
		code, out, errOut := runCLI(t, strings.Fields(args)...)
		if code != 2 || out != "" || errOut != "looprail: usage: "+usage+"\n" {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
	if code, _, _ := runCLI(t, "telemetry", "--no-such-flag"); code != 2 {
		t.Errorf("--no-such-flag: exit %d", code)
	}
	if commandNode("telemetry") == nil {
		t.Error("telemetry has no help")
	}
}

func TestTelemetryShowPrintsTheBatch(t *testing.T) {
	telemetryOn(t)
	if _, out, _ := runCLI(t, "telemetry", "show"); out != "[]\n" {
		t.Errorf("empty queue: %q", out)
	}
	telemetry.Record(telemetry.CommandEvent{Command: "list", Exit: 0, Ms: 12})
	code, out, _ := runCLI(t, "telemetry", "show")
	var items []telemetrytest.Item
	if err := json.Unmarshal([]byte(out), &items); code != 0 || err != nil {
		t.Fatalf("exit %d, %v: %s", code, err, out)
	}
	if len(items) != 1 {
		t.Fatalf("items %v", items)
	}
	it := items[0]
	if it.Type != "event" || it.Payload.Name != "command" || it.Payload.Website != telemetry.Website || it.Payload.Data["command"] != "list" {
		t.Errorf("item %+v", it)
	}
	if events := queued(t); len(events) != 1 {
		t.Errorf("show changed the queue: %v", events)
	}
}

// telemetry status --json fits the schema help --json gives it.
func init() {
	outputCases["telemetry status"] = []outputCase{{"on", func(t *testing.T) []string {
		telemetryOn(t)
		return []string{"telemetry", "status", "--json"}
	}, nil}}
}

func TestTelemetryStatusJSON(t *testing.T) {
	telemetryOn(t)
	runCLI(t, "telemetry", "off")
	code, out, errOut := runCLI(t, "telemetry", "status", "--json")
	var st telemetryStatus
	if err := json.Unmarshal([]byte(out), &st); code != 0 || err != nil || st.On || st.Switch != string(telemetry.SwitchConfig) || st.File != "~/.looprail/config.toml" {
		t.Errorf("exit %d, %v, %+v\n%s", code, err, st, errOut)
	}
}
