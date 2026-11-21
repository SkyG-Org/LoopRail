package cli

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/install"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry"
	"github.com/SkyG-Org/LoopRail/looprail/internal/telemetry/telemetrytest"
)

// telemetryInstall turns telemetry on, then makes an install fixture with
// every harness found, so the fixture's home is telemetry's home too.
func telemetryInstall(t *testing.T) installFixture {
	telemetrytest.On(t)
	return newInstallFixture(t)
}

func runInstallOut(t *testing.T, f installFixture, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errOut lockedBuffer
	code = runInstall(append([]string{"--dir", f.project}, args...), &out, &errOut, selfCommand(t), selfCommand(t))
	return code, out.String(), errOut.String()
}

// installEvents is the install events in the queue.
func installEvents(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, ev := range telemetrytest.Queued(t) {
		if ev["event"] == "install" {
			out = append(out, ev)
		}
	}
	return out
}

// wantInstallEvent checks the one install event queued, and that it holds
// nothing of the fixture's paths or the harnesses' display names.
func wantInstallEvent(t *testing.T, f installFixture, scope string, failed int) {
	t.Helper()
	events := installEvents(t)
	if len(events) != 1 {
		t.Fatalf("queued %d install events, want 1: %v", len(events), events)
	}
	ev := events[0]
	if ev["scope"] != scope {
		t.Errorf("scope %v, want %s", ev["scope"], scope)
	}
	if ev["failed"] != float64(failed) {
		t.Errorf("failed %v, want %d", ev["failed"], failed)
	}
	var harnesses []string
	for _, h := range ev["harnesses"].([]any) {
		harnesses = append(harnesses, h.(string))
	}
	// In project scope goose has no config file, but its skill is written.
	want := []string{"claude", "codex", "goose", "grok", "pi"}
	if !slices.Equal(harnesses, want) {
		t.Errorf("harnesses %v, want %v", harnesses, want)
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{f.project, f.home, filepath.Base(f.project), "Claude Code", "Codex", "Grok", "SKILL.md", "mcp.json"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the event holds %q: %s", leak, raw)
		}
	}
	for key := range ev {
		if !slices.Contains([]string{"v", "id", "at", "version", "os", "arch", "event", "scope", "harnesses", "failed"}, key) {
			t.Errorf("the event holds the field %q: %s", key, raw)
		}
	}
}

func TestInstallRecordsProjectEvent(t *testing.T) {
	f := telemetryInstall(t)
	if code, out, errOut := runInstallOut(t, f); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errOut)
	}
	wantInstallEvent(t, f, "project", 0)
}

func TestInstallRecordsGlobalEvent(t *testing.T) {
	f := telemetryInstall(t)
	if code, out, errOut := runInstallOut(t, f, "--global"); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out, errOut)
	}
	wantInstallEvent(t, f, "global", 0)
}

func TestInstallRecordsFailedFiles(t *testing.T) {
	f := telemetryInstall(t)
	writeFile(t, filepath.Join(f.project, ".mcp.json"), "{not json")
	if code, out, errOut := runInstallOut(t, f); code != 1 {
		t.Fatalf("exit %d, want 1: %s %s", code, out, errOut)
	}
	wantInstallEvent(t, f, "project", 1)
}

func TestInstallEventHarnessNames(t *testing.T) {
	r := install.Report{Scope: "project", Files: []install.File{
		{Path: "/p/.mcp.json", Harnesses: []string{"Claude Code"}, Status: install.Failed},
		{Path: "/p/.codex/config.toml", Harnesses: []string{"Codex"}, Status: install.Unchanged},
		{Path: "/p/.agents/skills/looprail/SKILL.md", Harnesses: []string{"Codex", "goose", "pi", "Someone else"}, Status: install.Created},
	}}
	e := installEvent(r)
	if e.Scope != telemetry.ScopeProject || e.Failed != 1 || !slices.Equal(e.Harnesses, []string{"codex", "goose", "pi"}) {
		t.Errorf("event %+v", e)
	}
}

// TestInstallPrintsNoticeEveryTime checks install's text output prints the
// notice on stderr on every run while telemetry is on, and leaves stdout as
// it is with telemetry off.
func TestInstallPrintsNoticeEveryTime(t *testing.T) {
	f := telemetryInstall(t)
	for range 2 {
		if code, out, errOut := runInstallOut(t, f); code != 0 || errOut != telemetry.NoticeText() {
			t.Fatalf("exit %d, stderr %q, want the notice: %s", code, errOut, out)
		}
	}
	_, on, _ := runInstallOut(t, f)
	t.Setenv(telemetry.EnvTelemetry, "off")
	code, off, errOut := runInstallOut(t, f)
	if code != 0 || errOut != "" {
		t.Fatalf("telemetry off: exit %d, stderr %q", code, errOut)
	}
	if on != off {
		t.Errorf("stdout with telemetry on:\n%s\nwith it off:\n%s", on, off)
	}
}

func TestInstallJSONPrintsNoNotice(t *testing.T) {
	f := telemetryInstall(t)
	f.install(t)
	code, on, errOut := runInstallOut(t, f, "--json")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if n := len(installEvents(t)); n != 2 {
		t.Errorf("queued %d install events, want 2", n)
	}
	t.Setenv(telemetry.EnvTelemetry, "off")
	_, off, _ := runInstallOut(t, f, "--json")
	if on != off {
		t.Errorf("stdout with telemetry on:\n%s\nwith it off:\n%s", on, off)
	}
}

// TestDoctorKeepsOutputWithTelemetry checks doctor prints the same with
// telemetry on as off. Its stderr is no terminal, so Notice prints nothing.
func TestDoctorKeepsOutputWithTelemetry(t *testing.T) {
	telemetrytest.On(t)
	t.Setenv("PATH", t.TempDir())
	t.Chdir(t.TempDir())
	doctor := func(args ...string) (int, string, string) {
		var out, errOut lockedBuffer
		code := doctorCmd(context.Background(), args, &out, &errOut)
		return code, out.String(), errOut.String()
	}
	for _, args := range [][]string{nil, {"--json"}} {
		code, on, errOn := doctor(args...)
		t.Setenv(telemetry.EnvTelemetry, "off")
		codeOff, off, errOff := doctor(args...)
		t.Setenv(telemetry.EnvTelemetry, "")
		if code != codeOff || on != off || errOn != errOff || errOn != "" {
			t.Errorf("doctor %v: on exit %d %q %q, off exit %d %q %q", args, code, on, errOn, codeOff, off, errOff)
		}
	}
	if events := telemetrytest.Queued(t); len(events) != 0 {
		t.Errorf("doctor queued %v", events)
	}
}
