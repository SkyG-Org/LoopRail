package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/install"
	"github.com/SkyG-Org/Looprail/looprail/internal/update"
)

// noticeFixture is a project and a home with an install an older build
// made, with no markers, and the install check on with stderr taken for a
// terminal.
type noticeFixture struct {
	installFixture
	stderr *bytes.Buffer
}

func newNoticeFixture(t *testing.T) noticeFixture {
	f := noticeFixture{installFixture: newInstallFixture(t), stderr: &bytes.Buffer{}}
	for _, name := range []string{update.EnvCheck, update.EnvDoNotTrack} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	on, terminal := installCheckOn, installTerminal
	installCheckOn = true
	installTerminal = func(w io.Writer) bool { return w == f.stderr }
	t.Cleanup(func() { installCheckOn, installTerminal = on, terminal })
	writeFile(t, filepath.Join(f.project, ".mcp.json"), `{"mcpServers": {"looprail": {"command": "looprail", "args": ["mcp"]}}}`)
	writeFile(t, filepath.Join(f.home, ".claude.json"), `{"mcpServers": {"looprail": {"command": "/old/looprail", "args": ["mcp", "--global"]}}}`)
	return f
}

// run runs a command in the project, and is its exit code and what it
// wrote on stderr.
func (f noticeFixture) run(t *testing.T, args ...string) (int, string) {
	t.Helper()
	f.stderr.Reset()
	env := environ{vars: os.Environ(), wd: f.project}
	code := run(context.Background(), env, args, strings.NewReader(""), io.Discard, f.stderr)
	return code, f.stderr.String()
}

func (f noticeFixture) forgetNotices(t *testing.T) {
	t.Helper()
	os.Remove(filepath.Join(install.StateDir(f.home), "notice.json"))
}

func TestInstallNoticeOncePerDayPerScope(t *testing.T) {
	f := newNoticeFixture(t)
	code, got := f.run(t, "version")
	if code != 0 {
		t.Errorf("version exit %d", code)
	}
	// Both installs are outdated: one warning names both, with the command
	// that updates each, one per line, the project's first.
	project := "the looprail install in " + f.project
	global := "the global looprail install in " + f.home
	for _, want := range []string{"looprail: warning: " + global + " (", " and " + project + " (", ") are outdated", "\n-> looprail install  ", "\n-> looprail install --global ", "\n-> looprail install --auto-update on "} {
		if !strings.Contains(got, want) {
			t.Errorf("notice lacks %q:\n%s", want, got)
		}
	}
	if n := strings.Count(got, "warning:"); n != 1 {
		t.Errorf("%d warnings, want 1:\n%s", n, got)
	}
	if strings.Contains(got, "&&") || strings.Index(got, "\n-> looprail install  ") > strings.Index(got, "\n-> looprail install --global ") {
		t.Errorf("want the project's command, then the global one's, each on its own line:\n%s", got)
	}
	if _, again := f.run(t, "version"); again != "" {
		t.Errorf("the notice showed twice in a day:\n%s", again)
	}
	if code, again := f.run(t, "validate", filepath.Join(f.project, "missing.toml")); code != 2 || strings.Contains(again, "outdated") {
		t.Errorf("validate exit %d, stderr %q", code, again)
	}
	f.forgetNotices(t)
	if code, _ := f.run(t, "validate", filepath.Join(f.project, "missing.toml")); code != 2 {
		t.Errorf("the notice changed validate's exit code to %d", code)
	}

	// The project's install alone is brought up to date: only the global
	// one is named.
	f.forgetNotices(t)
	if code, out := f.run(t, "install", "--project", f.project); code != 0 || strings.Contains(out, "outdated") {
		t.Fatalf("install exit %d: %s", code, out)
	}
	if _, got := f.run(t, "version"); strings.Contains(got, project) || !strings.Contains(got, global+" is outdated") || !strings.Contains(got, "\n-> looprail install --global ") || strings.Contains(got, "&&") {
		t.Errorf("after a project install:\n%s", got)
	}
}

// TestInstallNoticeCurrentOncePerDay checks that a current install is
// checked at most once a day, with auto-update off and on: an install made
// outdated after a clean check goes unseen until the next day's.
func TestInstallNoticeCurrentOncePerDay(t *testing.T) {
	for _, auto := range []bool{false, true} {
		f := newNoticeFixture(t)
		if err := install.SaveSettings(f.home, install.Settings{AutoUpdate: auto}); err != nil {
			t.Fatal(err)
		}
		global, project, err := installCommands()
		if err != nil {
			t.Fatal(err)
		}
		var out, errOut bytes.Buffer
		for _, args := range [][]string{{"--project", f.project}, {"--global"}} {
			if code := runInstall(args, nil, &out, &errOut, global, project); code != 0 {
				t.Fatalf("install %v: exit %d: %s", args, code, errOut.String())
			}
		}
		if _, got := f.run(t, "version"); got != "" {
			t.Errorf("auto %v: a current install: %q", auto, got)
		}
		old := `{"mcpServers": {"looprail": {"command": "/old/looprail", "args": ["mcp", "--global"]}}}`
		claude := filepath.Join(f.home, ".claude.json")
		writeFile(t, claude, old)
		if _, got := f.run(t, "version"); got != "" || string(readBytes(t, claude)) != old {
			t.Errorf("auto %v: the install was checked again within the day: %q", auto, got)
		}
		f.forgetNotices(t)
		want := "is outdated"
		if auto {
			want = "Updated the global looprail install"
		}
		if _, got := f.run(t, "version"); !strings.Contains(got, want) {
			t.Errorf("auto %v: the next day's check: %q", auto, got)
		}
	}
}

func TestInstallNoticeSilentCommands(t *testing.T) {
	f := newNoticeFixture(t)
	for _, args := range [][]string{
		{"statusline"},
		{"hook", "post-tool-use"},
		{"help", "--json"},
		{"version", "--json"},
		{"list", "--json"},
		{"install", "--check"},
	} {
		if _, got := f.run(t, args...); strings.Contains(got, "outdated") {
			t.Errorf("%v printed the notice:\n%s", args, got)
		}
	}
	f.stderr.Reset()
	if _, got := f.run(t, "version"); !strings.Contains(got, "outdated") {
		t.Errorf("the silent commands used up the notice: %q", got)
	}
}

func TestInstallNoticeSwitches(t *testing.T) {
	for _, env := range [][2]string{{update.EnvCheck, "off"}, {update.EnvDoNotTrack, "1"}} {
		f := newNoticeFixture(t)
		t.Setenv(env[0], env[1])
		if _, got := f.run(t, "version"); got != "" {
			t.Errorf("%s=%s: %q", env[0], env[1], got)
		}
	}
	f := newNoticeFixture(t)
	installTerminal = func(io.Writer) bool { return false }
	if _, got := f.run(t, "version"); got != "" {
		t.Errorf("not at a terminal: %q", got)
	}
}

// TestInstallNoticeInDevBuild checks that a dev build, which has no release
// to compare, checks the install as a release build does.
func TestInstallNoticeInDevBuild(t *testing.T) {
	f := newNoticeFixture(t)
	for _, v := range []string{"dev", "2026.12.3-dev+0000000", oldRelease} {
		SetVersion(v)
		f.forgetNotices(t)
		if _, got := f.run(t, "version"); !strings.Contains(got, "outdated") {
			t.Errorf("%s: %q", v, got)
		}
	}
	SetVersion("dev")
}

func TestInstallAutoUpdate(t *testing.T) {
	f := newNoticeFixture(t)
	mcp := filepath.Join(f.project, ".mcp.json")
	before := string(readBytes(t, mcp))
	f.run(t, "version")
	if got := string(readBytes(t, mcp)); got != before {
		t.Fatalf("with auto-update off a command wrote %s", mcp)
	}

	var out, errOut bytes.Buffer
	if code := runInstall([]string{"--auto-update", "on", "--project", f.project}, nil, &out, &errOut, []string{"/new/looprail"}, []string{"looprail"}); code != 0 {
		t.Fatalf("exit %d: %s %s", code, out.String(), errOut.String())
	}
	if !install.LoadSettings(f.home).AutoUpdate || !strings.Contains(out.String(), "Auto-update is on") || strings.Count(out.String(), "Updated the") != 2 {
		t.Errorf("--auto-update on:\n%s", out.String())
	}
	if e := jsonEntry(t, filepath.Join(f.home, ".claude.json")); e.Command != "/new/looprail" {
		t.Errorf("turning it on did not update the global install: %+v", e)
	}

	// Another binary finds the global install outdated, and updates it.
	f.forgetNotices(t)
	if _, got := f.run(t, "version"); !strings.Contains(got, "Updated the global looprail install in "+f.home) || strings.Contains(got, "outdated") {
		t.Errorf("auto-update: %q", got)
	}
	self, _ := os.Executable()
	if e := jsonEntry(t, filepath.Join(f.home, ".claude.json")); e.Command != self {
		t.Errorf("the global install was not updated: %+v", e)
	}
	if _, got := f.run(t, "version"); got != "" {
		t.Errorf("a current install: %q", got)
	}

	// A file it cannot write is reported once a day.
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	skill := filepath.Join(f.home, ".claude/skills/looprail/SKILL.md")
	writeFile(t, skill, "mine\n")
	dir := filepath.Dir(skill)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	f.forgetNotices(t)
	if _, got := f.run(t, "version"); !strings.Contains(got, "could not update the global looprail install") || !strings.Contains(got, skill) {
		t.Errorf("a failed update: %q", got)
	}
	// Nor tried again within the day: a file it could write stays as it is.
	claude := filepath.Join(f.home, ".claude.json")
	writeFile(t, claude, `{"mcpServers": {"looprail": {"command": "/old/looprail", "args": ["mcp", "--global"]}}}`)
	if _, got := f.run(t, "version"); got != "" {
		t.Errorf("the failure was reported twice in a day: %q", got)
	}
	if e := jsonEntry(t, claude); e.Command != "/old/looprail" {
		t.Errorf("the failed update was tried again within the day: %+v", e)
	}

	out.Reset()
	if code := runInstall([]string{"--auto-update", "off"}, nil, &out, &errOut, selfCommand(t), selfCommand(t)); code != 0 || install.LoadSettings(f.home).AutoUpdate {
		t.Errorf("--auto-update off: exit %d: %s", code, out.String())
	}
	if code := runInstall([]string{"--auto-update", "on", "--check"}, nil, &out, &errOut, selfCommand(t), selfCommand(t)); code != 2 {
		t.Errorf("--auto-update with --check: exit %d", code)
	}
}

func TestInstallCheckCommand(t *testing.T) {
	t.Setenv("COLUMNS", "1000")
	f := newNoticeFixture(t)
	check := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		code := runInstall(append([]string{"--check", "--project", f.project}, args...), nil, &out, &errOut, selfCommand(t), selfCommand(t))
		return code, out.String()
	}
	code, out := check()
	if code != 1 || !strings.Contains(out, "\n  install  outdated: ") || !hasCheck(out, "old", ".mcp.json", "outdated, the MCP registration for Claude Code, "+install.ReasonNoMarker) || !strings.Contains(out, "\n-> looprail install ") {
		t.Errorf("legacy: exit %d:\n%s", code, out)
	}
	code, out = check("--json")
	var r install.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil || code != 1 || !*r.Outdated || len(r.Files) == 0 {
		t.Errorf("--json: exit %d, %v:\n%s", code, err, out)
	}

	f.install(t)
	if code, out := check(); code != 0 || !strings.Contains(out, "\n  install  current\n") || strings.Contains(out, "->") {
		t.Errorf("after install: exit %d:\n%s", code, out)
	}
	if code, _ := check("--global"); code != 1 {
		t.Errorf("the global install: exit %d", code)
	}

	// A config an older build wrote, which this one no longer writes, is
	// named in the text too, though the install is current.
	retired := filepath.Join(f.project, ".old/mcp.json")
	writeFile(t, retired, `{"mcpServers": {"looprail": {"command": "looprail", "args": ["mcp"]}}}`)
	manifest := filepath.Join(install.StateDir(f.home), "manifest.json")
	var m install.Manifest
	if err := json.Unmarshal(readBytes(t, manifest), &m); err != nil {
		t.Fatal(err)
	}
	m.Files[retired] = install.ManifestEntry{Sum: "sha256:x", Kind: install.KindMCP, Scope: f.project, Harnesses: []string{"Old"}}
	data, _ := json.Marshal(m)
	writeFile(t, manifest, string(data))
	if code, out := check(); code != 0 || !strings.Contains(out, "\n  install  current\n") || !strings.Contains(out, retired+" was written by an older looprail install") {
		t.Errorf("a retired config: exit %d:\n%s", code, out)
	}
	elsewhere := installFixture{project: t.TempDir(), home: f.home}
	var out2, errOut bytes.Buffer
	if code := runInstall([]string{"--check", "--project", elsewhere.project}, nil, &out2, &errOut, selfCommand(t), selfCommand(t)); code != 0 || !strings.Contains(out2.String(), "\n  install  not installed\n") || !strings.Contains(out2.String(), "\n-> looprail install  installs it\n") {
		t.Errorf("no install: exit %d:\n%s", code, out2.String())
	}
}

func TestInstallDoctorLine(t *testing.T) {
	f := newNoticeFixture(t)
	fakePath(t)
	t.Chdir(f.project)
	t.Setenv("COLUMNS", "1000")
	code, out, _ := runCLI(t, "doctor")
	// An outdated install is news, never a failure, and its hints are the
	// command that updates each.
	if !hasCheck(out, "old", "install", "global outdated, ") || !strings.Contains(out, "; project outdated, ") ||
		!strings.Contains(out, "\n-> looprail install  ") || !strings.Contains(out, "\n-> looprail install --global ") || strings.Contains(out, "&&") {
		t.Errorf("doctor exit %d:\n%s", code, out)
	}
	if hasCheck(out, "FAIL", "install", "") {
		t.Errorf("the install line fails doctor:\n%s", out)
	}
}

func TestInstallMCPNotice(t *testing.T) {
	f := newNoticeFixture(t)
	env := environ{vars: os.Environ(), wd: f.project}
	got := mcpInstallNotice(context.Background(), env, f.project)
	if !strings.HasPrefix(got, "The global looprail install in "+f.home+" (") || !strings.Contains(got, " and the looprail install in "+f.project+" (") ||
		!strings.Contains(got, "Run looprail install and looprail install --global to update them") || strings.Contains(got, "\n") {
		t.Errorf("MCP notice: %q", got)
	}
	if got := mcpInstallNotice(context.Background(), environ{vars: append(os.Environ(), update.EnvCheck+"=off"), wd: f.project}, f.project); got != "" {
		t.Errorf("switched off: %q", got)
	}
	if got := mcpInstallNotice(context.Background(), env, f.home); !strings.HasPrefix(got, "The global looprail install in "+f.home+" is outdated") || strings.Contains(got, "the looprail install in") {
		t.Errorf("a project in the home folder is checked as the global install only: %q", got)
	}
	if again := mcpInstallNotice(context.Background(), env, f.project); again != got {
		t.Errorf("an outdated install is named every session: %q", again)
	}
}

// TestInstallMCPNoticeCurrentOncePerDay checks that with auto-update off
// an MCP session checks a current install at most once a day.
func TestInstallMCPNoticeCurrentOncePerDay(t *testing.T) {
	f := newNoticeFixture(t)
	global, project, err := installCommands()
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	for _, args := range [][]string{{"--project", f.project}, {"--global"}} {
		if code := runInstall(args, nil, &out, &errOut, global, project); code != 0 {
			t.Fatalf("install %v: exit %d: %s", args, code, errOut.String())
		}
	}
	env := environ{vars: os.Environ(), wd: f.project}
	if got := mcpInstallNotice(context.Background(), env, f.project); got != "" {
		t.Errorf("a current install: %q", got)
	}
	writeFile(t, filepath.Join(f.home, ".claude.json"), `{"mcpServers": {"looprail": {"command": "/old/looprail", "args": ["mcp", "--global"]}}}`)
	if got := mcpInstallNotice(context.Background(), env, f.project); got != "" {
		t.Errorf("the current install was checked again within the day: %q", got)
	}
	// A newer build checks it again the same day.
	old := version
	version = old + ".next"
	t.Cleanup(func() { version = old })
	if got := mcpInstallNotice(context.Background(), env, f.project); !strings.Contains(got, "global looprail install in "+f.home) {
		t.Errorf("a newer build's check within the day: %q", got)
	}
	f.forgetNotices(t)
	if got := mcpInstallNotice(context.Background(), env, f.project); !strings.Contains(got, "global looprail install in "+f.home) {
		t.Errorf("the next day's check: %q", got)
	}
}

// TestInstallMCPCheckRecordsOnlyWithAKey checks that an MCP session's check
// of a current install records nothing once the session ends, and nothing
// when it cannot name its binary, so a key never matches across binaries.
func TestInstallMCPCheckRecordsOnlyWithAKey(t *testing.T) {
	f := newNoticeFixture(t)
	global, project, err := installCommands()
	if err != nil {
		t.Fatal(err)
	}
	var out, errOut bytes.Buffer
	if code := runInstall([]string{"--global"}, nil, &out, &errOut, global, project); code != 0 {
		t.Fatalf("install --global: exit %d: %s", code, errOut.String())
	}
	home, scopes, err := installScopes(environ{vars: os.Environ(), wd: f.project}, f.project)
	if err != nil {
		t.Fatal(err)
	}
	g, now := scopes[0], time.Now()
	recorded := func() bool {
		key, ok := noticeKey("mcp ", g)
		return ok && !install.NoticeDue(home, key, now)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	if r := mcpCheckScope(ended, home, g, now); r != nil || recorded() {
		t.Errorf("a check after the session ended: %v, recorded %v", r, recorded())
	}
	self := installExecutable
	installExecutable = func() (string, error) { return "", errors.New("no path") }
	if r := mcpCheckScope(context.Background(), home, g, now); r != nil {
		t.Errorf("a check with no binary path: %v", r)
	}
	installExecutable = self
	if _, err := os.Stat(filepath.Join(install.StateDir(home), "notice.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a check recorded with no key or after the session: %v", err)
	}
	if r := mcpCheckScope(context.Background(), home, g, now); r != nil || !recorded() {
		t.Errorf("a current install's check: %v, recorded %v", r, recorded())
	}
}

// TestInstallMCPNoticeOffRequestPath checks that the install check of an
// MCP session runs from its start, that an answer before it finishes does
// not wait for it and shows the release line at once, and that the first
// answer after it has its line too.
func TestInstallMCPNoticeOffRequestPath(t *testing.T) {
	f := newNoticeFixture(t)
	release := make(chan struct{})
	commands := installCommands
	installCommands = func() ([]string, []string, error) {
		<-release
		return commands()
	}
	t.Cleanup(func() { installCommands = commands })
	n := startMCPNotice(context.Background(), environ{vars: os.Environ(), wd: f.project}, f.project)
	out := "looprail 2026.12.3 is out, and this is 2026.12.2+e67c989."
	n.release = func() string { return out }
	if got := n.text(); got != out {
		t.Errorf("an answer before the check finished: %q", got)
	}
	close(release)
	<-n.done
	if got := n.text(); !strings.HasPrefix(got, out+"\n") || !strings.Contains(got, "global looprail install in "+f.home) {
		t.Errorf("the first answer after the check: %q", got)
	}
}

// TestInstallMCPNoticeStopWaitsForAnUpdate checks that an MCP session that
// ends lets an auto-update it started finish, within the bound, and starts
// no other.
func TestInstallMCPNoticeStopWaitsForAnUpdate(t *testing.T) {
	f := newNoticeFixture(t)
	if err := install.SaveSettings(f.home, install.Settings{AutoUpdate: true}); err != nil {
		t.Fatal(err)
	}
	started, finish := make(chan struct{}), make(chan struct{})
	var writes []string
	write := installWrite
	installWrite = func(o install.Options) install.Report {
		writes = append(writes, installKey(o))
		started <- struct{}{}
		<-finish
		writes = append(writes, "done "+installKey(o))
		return install.Report{Scope: "global", Dir: o.Home}
	}
	t.Cleanup(func() { installWrite = write })
	n := startMCPNotice(context.Background(), environ{vars: os.Environ(), wd: f.project}, f.project)
	<-started
	if n.stop(0) {
		t.Fatal("the check ended while its update was held")
	}
	close(finish)
	if !n.stop(time.Minute) {
		t.Fatal("the check did not end once its update finished")
	}
	if want := []string{"global", "done global"}; !slices.Equal(writes, want) {
		t.Errorf("writes %q, want %q: the update was cut off, or another started after stop", writes, want)
	}
}

// TestInstallMCPAutoUpdateFailedOncePerDay checks that under mcp a global
// install it cannot update is reported, and tried again, at most once a
// day.
func TestInstallMCPAutoUpdateFailedOncePerDay(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes into a read-only folder")
	}
	f := newNoticeFixture(t)
	if err := install.SaveSettings(f.home, install.Settings{AutoUpdate: true}); err != nil {
		t.Fatal(err)
	}
	skill := filepath.Join(f.home, ".claude/skills/looprail/SKILL.md")
	writeFile(t, skill, "mine\n")
	dir := filepath.Dir(skill)
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	env := environ{vars: os.Environ(), wd: f.project}
	if got := mcpInstallNotice(context.Background(), env, f.project); !strings.Contains(got, "could not update the global looprail install") || !strings.Contains(got, skill) {
		t.Errorf("a failed update: %q", got)
	}
	claude := filepath.Join(f.home, ".claude.json")
	old := `{"mcpServers": {"looprail": {"command": "/old/looprail", "args": ["mcp", "--global"]}}}`
	writeFile(t, claude, old)
	if got := mcpInstallNotice(context.Background(), env, f.project); strings.Contains(got, "global") {
		t.Errorf("the failure was reported twice in a day: %q", got)
	}
	if string(readBytes(t, claude)) != old {
		t.Error("the failed update was tried again within the day")
	}
}
