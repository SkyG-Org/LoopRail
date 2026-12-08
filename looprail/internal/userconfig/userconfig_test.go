package userconfig

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/notify"
)

func writeConfig(t *testing.T, home, text string, mode fs.FileMode) string {
	t.Helper()
	path := Path(home)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCheckFile(t *testing.T) {
	cases := []struct {
		name      string
		regular   bool
		owner, me int
		mode      fs.FileMode
		managed   bool
		problem   string
		fix       string
	}{
		{"yours 0600", true, 1000, 1000, 0o600, false, "", ""},
		{"yours 0400", true, 1000, 1000, 0o400, false, "", ""},
		{"yours 0644", true, 1000, 1000, 0o644, false, "has mode 0644, so other users can read it", "chmod 600 ~/c"},
		{"yours 0620", true, 1000, 1000, 0o620, false, "has mode 0620, so other users can write it", "chmod 600 ~/c"},
		{"root 0444", true, 0, 1000, 0o444, true, "", ""},
		{"root 0644", true, 0, 1000, 0o644, true, "", ""},
		{"root 0664", true, 0, 1000, 0o664, false, "is owned by root and has mode 0664, so other users can write it", ""},
		{"another user", true, 1001, 1000, 0o600, false, "is owned by user id 1001, not by you (1000)", "rm ~/c"},
		{"root's own 0644", true, 0, 0, 0o644, true, "", ""},
		{"root's own 0664", true, 0, 0, 0o664, false, "has mode 0664, so other users can write it", "chmod 600 ~/c"},
		{"root's own 0444", true, 0, 0, 0o444, true, "", ""},
		{"a folder", false, 1000, 1000, 0o700, false, "is not a regular file", "rm ~/c"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			managed, err := checkFile("~/c", tc.regular, tc.owner, tc.me, tc.mode)
			if managed != tc.managed {
				t.Errorf("managed = %v, want %v", managed, tc.managed)
			}
			switch {
			case tc.problem == "" && err != nil:
				t.Errorf("error %v, want none", err)
			case tc.problem != "" && (err == nil || err.Problem != tc.problem || !strings.HasPrefix(err.Fix, tc.fix)):
				t.Errorf("error %+v, want %q with fix %q", err, tc.problem, tc.fix)
			}
		})
	}
	if checkFolder("~/c", 1000, 0o700) != nil || checkFolder("~/c", 0, 0o777) != nil {
		t.Error("a folder only its owner or root can write failed")
	}
	if err := checkFolder("~/c", 1000, 0o775); err == nil || !strings.Contains(err.Fix, "chmod go-w") {
		t.Errorf("a folder the group can write: %v", err)
	}
}

func TestLoadStopsOnAFileOthersCanUse(t *testing.T) {
	cases := map[string]fs.FileMode{"0644": 0o644, "0660": 0o660, "0606": 0o606}
	for name, mode := range cases {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			writeConfig(t, home, "[update]\ncheck = false\n", mode)
			f, err := Load(home)
			if os.Getuid() == 0 && mode&0o022 == 0 {
				// Root's own file nobody else can write is managed.
				if err != nil || !f.Managed {
					t.Fatalf("Load as root = %v, managed %v, want a managed file", err, f.Managed)
				}
				return
			}
			var cerr *Error
			if !errors.As(err, &cerr) || !strings.Contains(cerr.Text(), "chmod 600 ~/.looprail/config.toml") {
				t.Fatalf("Load = %v, want an error with the fix", err)
			}
		})
	}
	t.Run("folder", func(t *testing.T) {
		if os.Getuid() == 0 {
			t.Skip("a folder root owns may be open to others")
		}
		home := t.TempDir()
		writeConfig(t, home, "", 0o600)
		os.Chmod(filepath.Join(home, ".looprail"), 0o777)
		if _, err := Load(home); err == nil || !strings.Contains(err.Error(), "folder other users can write") {
			t.Fatalf("Load = %v", err)
		}
	})
}

func TestLoadReportsWhereTheFileIsWrong(t *testing.T) {
	cases := []struct {
		name, text, want string
	}{
		{"malformed", "[notify]\nenabled = \n", "config.toml:2:"},
		{"unknown key", "[notify]\nevnts = \"all\"\n", "config.toml:2:1: notify.evnts is not a setting; did you mean notify.events?"},
		{"wrong type", "[update]\n  check = \"no\"\n", "config.toml:2:3: update.check takes true or false, not a string"},
		{"unknown table", "[notfy]\nenabled = true\n", "config.toml:1:1: [notfy] is not a table of the config file; did you mean [notify]?"},
		{"bad event", "[notify]\nevents = \"nope\"\n", "config.toml:2:1: notify.events:"},
		{"limit below 1", "[global_limits]\nagent = 0\n", "config.toml:2:1: global_limits.agent: 0 is not"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			home := t.TempDir()
			writeConfig(t, home, tc.text, 0o600)
			_, err := Load(home)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("Load = %v, want %q", err, tc.want)
			}
		})
	}
}

const example = `# My settings.
[telemetry]
enabled = false # off for me

[notify]
# the events
events = "needs-input,error,done,-done.passed"
detail = true
command = "~/bin/looprail-notify.sh"

[update]
check = false

[run]
dir = "~/looprail-runs"

[global_limits]
agent = 2
shell = 20
`

func TestTheExampleLoadsFromTheFile(t *testing.T) {
	home := t.TempDir()
	writeConfig(t, home, example, 0o600)
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range f.Settings(Environment{Release: true, Getenv: func(string) string { return "" }}) {
		if s.Key.Name == "telemetry.enabled" || s.Key.Name == "notify.enabled" {
			continue
		}
		set := f.HasKey(s.Key.Name)
		if set && s.Source.Kind != SourceFile || !set && s.Source.Kind != SourceDefault {
			t.Errorf("%s: source %s", s.Key.Name, s.Source)
		}
	}
	if got := f.KindLimits(); got["agent"] != 2 || got["shell"] != 20 || len(got) != 2 {
		t.Errorf("kind limits %v", got)
	}
	if got := f.RunDir(); got != filepath.Join(home, "looprail-runs") {
		t.Errorf("run dir %q", got)
	}
}

func TestEnvironmentOutranksTheFile(t *testing.T) {
	home := t.TempDir()
	writeConfig(t, home, example, 0o600)
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"LOOPRAIL_NOTIFY": "error", "LOOPRAIL_UPDATE_CHECK": "on", "LOOPRAIL_RUN_DIR": "/runs", "LOOPRAIL_TELEMETRY": "on"}
	e := Environment{Release: true, Getenv: func(k string) string { return env[k] }}
	got := map[string]Setting{}
	for _, s := range f.Settings(e) {
		got[s.Key.Name] = s
	}
	if s := got["notify.events"]; s.Value != "error" || s.Source.String() != "env LOOPRAIL_NOTIFY" || s.File != "needs-input,error,done,-done.passed" {
		t.Errorf("notify.events = %+v", s)
	}
	if s := got["update.check"]; s.Value != true || s.Source.Kind != SourceEnv {
		t.Errorf("update.check = %+v", s)
	}
	if s := got["run.dir"]; s.Value != "/runs" || s.Source.Kind != SourceEnv {
		t.Errorf("run.dir = %+v", s)
	}
	if s := got["telemetry.enabled"]; s.Value != false || s.Source.Kind != SourceFile {
		t.Errorf("telemetry on in the environment beat the file's false: %+v", s)
	}
	env = map[string]string{"DO_NOT_TRACK": "1", "LOOPRAIL_UPDATE_CHECK": "on"}
	if s := f.Setting(Keys[0], e); s.Source.String() != "forced DO_NOT_TRACK" {
		t.Errorf("telemetry with DO_NOT_TRACK: %+v", s)
	}
	k, _ := Lookup("update.check")
	if s := f.Setting(k, e); s.Value != false || s.Source.String() != "forced DO_NOT_TRACK" {
		t.Errorf("update.check with DO_NOT_TRACK and on in the environment: %+v", s)
	}
	if s := f.Setting(Keys[0], Environment{Getenv: e.Getenv}); s.Source.String() != "forced "+ForcedNotRelease {
		t.Errorf("telemetry of a dev build: %+v", s)
	}
}

func TestUpdateKeepsCommentsAndOrder(t *testing.T) {
	home := t.TempDir()
	path := writeConfig(t, home, example, 0o600)
	if _, err := Update(home, func(e *Editor) error { return e.Set("notify.detail", false) }); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(home, func(e *Editor) error { return e.Set("global_limits.mcp", 7) }); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(home, func(e *Editor) error { return e.Unset("update.check") }); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	want := strings.Replace(strings.Replace(strings.Replace(example, "detail = true", "detail = false", 1), "shell = 20\n", "shell = 20\nmcp = 7\n", 1), "check = false\n", "", 1)
	if string(data) != want {
		t.Errorf("the file is\n%s\nwant\n%s", data, want)
	}
	fi, _ := os.Stat(path)
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode())
	}
}

func TestUpdateMakesTheFileWithItsTable(t *testing.T) {
	home := t.TempDir()
	if _, err := Update(home, func(e *Editor) error { return e.Set("notify.events", "error") }); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(Path(home))
	if !strings.HasPrefix(string(data), header) || !strings.Contains(string(data), "[notify]\nevents = \"error\"\n") {
		t.Errorf("the new file is\n%s", data)
	}
	if err := func() error {
		_, err := Update(home, func(e *Editor) error { return e.Set("notify.events", "nope") })
		return err
	}(); err == nil {
		t.Error("a bad event was written")
	}
}

func TestUpdateWritesTheTargetOfALink(t *testing.T) {
	home := t.TempDir()
	target := filepath.Join(t.TempDir(), "mine.toml")
	if err := os.WriteFile(target, []byte("# mine\n[update]\ncheck = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, ".looprail"), 0o700)
	if err := os.Symlink(target, Path(home)); err != nil {
		t.Fatal(err)
	}
	f, err := Update(home, func(e *Editor) error { return e.Set("update.check", false) })
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(Path(home)); err != nil || fi.Mode()&fs.ModeSymlink == 0 {
		t.Fatalf("the link is gone: %v", err)
	}
	if data, _ := os.ReadFile(target); string(data) != "# mine\n[update]\ncheck = false\n" {
		t.Errorf("the target is %q", data)
	}
	if b, ok := f.Bool("update.check"); !ok || b {
		t.Errorf("update.check = %v, %v", b, ok)
	}
}

func TestAManagedFileIsReadAndNeverWritten(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("only root owns a file it can make managed")
	}
	home := t.TempDir()
	target := filepath.Join(t.TempDir(), "managed.toml")
	if err := os.WriteFile(target, []byte("[update]\ncheck = false\n"), 0o444); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(home, ".looprail"), 0o700)
	if err := os.Symlink(target, Path(home)); err != nil {
		t.Fatal(err)
	}
	f, err := Load(home)
	if err != nil || !f.Managed {
		t.Fatalf("Load = %+v, %v", f, err)
	}
	_, err = Update(home, func(e *Editor) error { return e.Set("update.check", true) })
	var cerr *Error
	if !errors.As(err, &cerr) || !strings.Contains(cerr.Problem, "managed and read-only") {
		t.Fatalf("Update = %v", err)
	}
}

func TestUpdateNeverReplacesABadFile(t *testing.T) {
	home := t.TempDir()
	path := writeConfig(t, home, "[update\n", 0o600)
	if _, err := Update(home, func(e *Editor) error { return e.Set("update.check", true) }); err == nil {
		t.Fatal("a malformed file was replaced")
	}
	os.WriteFile(path, []byte("[update]\ncheck = true\n"), 0o644)
	os.Chmod(path, 0o644)
	if _, err := Update(home, func(e *Editor) error { return e.Set("update.check", false) }); err == nil {
		t.Fatal("a file others can read was written")
	}
	if data, _ := os.ReadFile(path); string(data) != "[update]\ncheck = true\n" {
		t.Errorf("the file changed: %q", data)
	}
}

// TestUpdateNeverMakesTheFileInAnOpenFolder checks the folder a write would
// make the file in, while a load with no file still works as before.
func TestUpdateNeverMakesTheFileInAnOpenFolder(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("a folder root owns may be open to others")
	}
	home := t.TempDir()
	dir := filepath.Join(home, ".looprail")
	os.MkdirAll(dir, 0o700)
	os.Chmod(dir, 0o777)
	if _, err := Load(home); err != nil {
		t.Fatalf("Load with no file = %v", err)
	}
	_, err := Update(home, func(e *Editor) error { return e.Set("update.check", false) })
	if err == nil || !strings.Contains(err.Error(), "folder other users can write") {
		t.Fatalf("Update = %v", err)
	}
	if _, err := Create(home); err == nil {
		t.Fatal("Create made the file")
	}
	if _, err := os.Stat(Path(home)); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the file was made: %v", err)
	}
}

// TestTelemetryOnRepairsABadStateFile writes a telemetry file that does not
// parse anew, as telemetry on did before the config file.
func TestTelemetryOnRepairsABadStateFile(t *testing.T) {
	home := t.TempDir()
	writeLegacy(t, telemetryJSON(home), `{"off":`, 0o600)
	if !telemetryOff(t, home) {
		t.Fatal("a bad file did not keep telemetry off")
	}
	if _, err := Update(home, func(e *Editor) error { return e.Set("telemetry.enabled", true) }); err != nil {
		t.Fatal(err)
	}
	if telemetryOff(t, home) {
		data, _ := os.ReadFile(telemetryJSON(home))
		t.Fatalf("telemetry is still off, with %s", data)
	}
}

func TestTwoUpdatesAtOnceBothLand(t *testing.T) {
	home := t.TempDir()
	var wg sync.WaitGroup
	errs := make(chan error, len(Keys))
	for _, kind := range []string{"agent", "shell", "mcp", "api"} {
		wg.Go(func() {
			_, err := Update(home, func(e *Editor) error { return e.Set("global_limits."+kind, 3) })
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if got := f.KindLimits(); len(got) != 4 {
		t.Errorf("kind limits %v", got)
	}
}

func writeLegacy(t *testing.T, path, text string, mode fs.FileMode) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o700)
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	os.Chmod(path, mode)
}

func telemetryOff(t *testing.T, home string) bool {
	t.Helper()
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	b, ok := f.Bool("telemetry.enabled")
	return ok && !b
}

func TestMoveTelemetry(t *testing.T) {
	home := t.TempDir()
	writeLegacy(t, telemetryJSON(home), `{"off":true,"notice_shown":true,"disabled_version":"x"}`, 0o600)
	if !telemetryOff(t, home) {
		t.Fatal("off before the move")
	}
	var errOut bytes.Buffer
	if _, err := Open(home, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), "moved your settings from ~/.looprail/telemetry/config.json into ~/.looprail/config.toml: telemetry.enabled = false") {
		t.Errorf("stderr %q", errOut.String())
	}
	if !telemetryOff(t, home) {
		t.Fatal("not off after the move")
	}
	var state map[string]any
	data, _ := os.ReadFile(telemetryJSON(home))
	json.Unmarshal(data, &state)
	if state["off"] != true || state["migrated"] != true || state["notice_shown"] != true || state["disabled_version"] != "x" {
		t.Errorf("telemetry's state is %s", data)
	}
	errOut.Reset()
	if _, err := Open(home, &errOut); err != nil || errOut.Len() != 0 {
		t.Errorf("a second move: %v, %q", err, errOut.String())
	}
	if _, err := Update(home, func(e *Editor) error { return e.Set("telemetry.enabled", true) }); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(telemetryJSON(home))
	json.Unmarshal(data, &state)
	if state["off"] != false {
		t.Errorf("the mirror an older looprail reads is %s", data)
	}
}

// TestMoveStopsAnywhere stops the move between its steps: with the config
// file written and the older file not yet marked or renamed. Telemetry
// stays off, and the next move finishes it.
func TestMoveStopsAnywhere(t *testing.T) {
	home := t.TempDir()
	writeLegacy(t, telemetryJSON(home), `{"off":true}`, 0o600)
	writeLegacy(t, notifyJSON(home), `{"events":"error","detail":true}`, 0o600)
	writeConfig(t, home, "[telemetry]\nenabled = false\n[notify]\nevents = \"error\"\ndetail = true\n", 0o600)
	if !telemetryOff(t, home) {
		t.Fatal("not off between the steps")
	}
	var errOut bytes.Buffer
	if _, err := Open(home, &errOut); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(errOut.String(), ": nothing new") || strings.Contains(errOut.String(), "kept") {
		t.Errorf("stderr %q", errOut.String())
	}
	if _, err := os.Stat(notifyJSON(home) + MovedSuffix); err != nil {
		t.Error("notify's file was not renamed")
	}
	if !telemetryOff(t, home) {
		t.Fatal("not off after")
	}
}

func TestMoveNotify(t *testing.T) {
	home := t.TempDir()
	writeLegacy(t, notifyJSON(home), `{"off":true,"events":"error,done","detail":true,"command":"notify-me"}`, 0o600)
	var errOut bytes.Buffer
	f, err := Open(home, &errOut)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]any{"notify.enabled": false, "notify.events": "error,done", "notify.detail": true, "notify.command": "notify-me"} {
		if v, src, ok := f.Value(name); !ok || v != want || src.Kind != SourceFile {
			t.Errorf("%s = %v from %s", name, v, src)
		}
	}
	if _, err := os.Stat(notifyJSON(home)); !errors.Is(err, fs.ErrNotExist) {
		t.Error("notify's file is still there")
	}
	if _, err := os.Stat(notifyJSON(home) + MovedSuffix); err != nil {
		t.Error("notify's file was not kept")
	}
	if !strings.Contains(errOut.String(), `notify.enabled = false, notify.events = "error,done", notify.detail = true, notify.command = "notify-me"`) {
		t.Errorf("stderr %q", errOut.String())
	}
}

func TestMoveConflicts(t *testing.T) {
	home := t.TempDir()
	writeLegacy(t, telemetryJSON(home), `{"off":true}`, 0o600)
	writeLegacy(t, notifyJSON(home), `{"events":"error","command":"theirs"}`, 0o600)
	writeConfig(t, home, "[telemetry]\nenabled = true\n[notify]\nevents = \"done\"\n", 0o600)
	if !telemetryOff(t, home) {
		t.Fatal("telemetry on before the move")
	}
	var errOut bytes.Buffer
	f, err := Open(home, &errOut)
	if err != nil {
		t.Fatal(err)
	}
	if b, ok := f.Bool("telemetry.enabled"); !ok || b {
		t.Error("the older off did not beat enabled = true")
	}
	if s, _ := f.String("notify.events"); s != "done" {
		t.Errorf("notify.events = %q, want the file's", s)
	}
	if s, _ := f.String("notify.command"); s != "theirs" {
		t.Errorf("notify.command = %q, want the older file's", s)
	}
	out := errOut.String()
	if strings.Count(out, "looprail: kept ") != 2 || !strings.Contains(out, `kept notify.events = "done" from ~/.looprail/config.toml over "error"`) {
		t.Errorf("stderr %q", out)
	}
}

// TestMoveNotifyBadEvents moves an older notify file whose events are not
// valid: as before, they keep notifications off rather than stop a command,
// and the move drops them, so they never block it.
func TestMoveNotifyBadEvents(t *testing.T) {
	home := t.TempDir()
	writeLegacy(t, notifyJSON(home), `{"events":"error,no-such-event","detail":true}`, 0o600)
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if v, src, ok := f.Value("notify.enabled"); !ok || v != false || src.Kind != SourceLegacy {
		t.Errorf("before the move notify.enabled = %v from %s, want off", v, src)
	}
	if _, err := notify.Resolve(notify.Flags{}, []string{"HOME=" + home}, f.Notify()); err != nil {
		t.Errorf("the older events stop the notifier: %v", err)
	}
	var errOut bytes.Buffer
	if f, err = Open(home, &errOut); err != nil {
		t.Fatal(err)
	}
	if v, src, ok := f.Value("notify.enabled"); !ok || v != false || src.Kind != SourceFile {
		t.Errorf("after the move notify.enabled = %v from %s", v, src)
	}
	if _, _, ok := f.Value("notify.events"); ok {
		t.Error("the events that are not valid were moved")
	}
	if b, _ := f.Bool("notify.detail"); !b {
		t.Error("notify.detail was not moved")
	}
	if _, err := os.Stat(notifyJSON(home) + MovedSuffix); err != nil {
		t.Error("notify's file was not renamed")
	}
	if out := errOut.String(); !strings.Contains(out, `kept notify.events unset, as "error,no-such-event" from ~/.looprail/notify/config.json is not valid`) || !strings.Contains(out, "notifications stay off") {
		t.Errorf("stderr %q", out)
	}

	home = t.TempDir()
	writeLegacy(t, notifyJSON(home), `{"events":"no-such-event"}`, 0o600)
	writeConfig(t, home, "[notify]\nevents = \"error\"\n", 0o600)
	if f, err = Load(home); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := f.Value("notify.enabled"); ok {
		t.Error("the older events turn off the file's own events")
	}
	errOut.Reset()
	if f, err = Open(home, &errOut); err != nil {
		t.Fatal(err)
	}
	if s, _ := f.String("notify.events"); s != "error" {
		t.Errorf("notify.events = %q, want the file's", s)
	}
	if out := errOut.String(); !strings.Contains(out, `kept notify.events = "error" from ~/.looprail/config.toml over "no-such-event"`) {
		t.Errorf("stderr %q", out)
	}
}

func TestAnInsecureNotifyFileIsNotMoved(t *testing.T) {
	home := t.TempDir()
	writeLegacy(t, notifyJSON(home), `{"command":"evil"}`, 0o644)
	var errOut bytes.Buffer
	f, err := Open(home, &errOut)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := f.String("notify.command"); ok {
		t.Error("the command of a file others can write counts")
	}
	if _, err := os.Stat(notifyJSON(home)); err != nil {
		t.Error("the file was moved")
	}
	if f.Exists || !strings.Contains(errOut.String(), "warning: ignoring ~/.looprail/notify/config.json") {
		t.Errorf("exists %v, stderr %q", f.Exists, errOut.String())
	}
}

func TestMovingAtOnceAgrees(t *testing.T) {
	home := t.TempDir()
	writeLegacy(t, telemetryJSON(home), `{"off":true}`, 0o600)
	writeLegacy(t, notifyJSON(home), `{"events":"error"}`, 0o600)
	var wg sync.WaitGroup
	outs := make([]bytes.Buffer, 4)
	for i := range outs {
		wg.Go(func() { Open(home, &outs[i]) })
	}
	wg.Wait()
	moved := 0
	for i := range outs {
		if strings.Contains(outs[i].String(), "moved") {
			moved++
		}
	}
	if moved != 1 {
		t.Errorf("%d moves said so", moved)
	}
	if !telemetryOff(t, home) {
		t.Error("telemetry on")
	}
}

func TestAReadOnlyHomeMovesNothing(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes to a read-only folder")
	}
	home := t.TempDir()
	writeLegacy(t, telemetryJSON(home), `{"off":true}`, 0o600)
	os.Chmod(filepath.Join(home, ".looprail"), 0o500)
	t.Cleanup(func() { os.Chmod(filepath.Join(home, ".looprail"), 0o700) })
	var errOut bytes.Buffer
	if _, err := Open(home, &errOut); err != nil || errOut.Len() != 0 {
		t.Fatalf("Open = %v, %q", err, errOut.String())
	}
	if !telemetryOff(t, home) {
		t.Error("telemetry on")
	}
}

func TestSetRefusesAnEmptyNotifyValueAFileMayHold(t *testing.T) {
	for _, c := range []struct{ key, text, want string }{
		{"notify.command", "", "config unset notify.command"},
		{"notify.command", "  ", "config unset notify.command"},
		{"notify.events", "", "config unset notify.events"},
		{"notify.events", " , ", "config unset notify.events"},
		{"notify.events", "\n", "config unset notify.events"},
		{"notify.events", ",\r", "config unset notify.events"},
		{"notify.events", "needs-input,error", ""},
		{"notify.detail", "on", ""},
		{"notify.detail", "No", ""},
		{"notify.command", "cat", ""},
	} {
		k, _ := Lookup(c.key)
		_, err := k.Parse(c.text)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s %q: %v, want %q", c.key, c.text, err, c.want)
		}
	}
	home := t.TempDir()
	writeConfig(t, home, "[notify]\nevents = \"\"\ncommand = \"\"\n", 0o600)
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if v, _, _ := f.Value("notify.events"); v != "" {
		t.Errorf("notify.events = %v", v)
	}
}

func TestUnknownKeyNamesWhatToUse(t *testing.T) {
	for name, want := range map[string]string{
		"notify.evnts":           "did you mean notify.events?",
		"LOOPRAIL_TELEMETRY_URL": "only by the environment variable LOOPRAIL_TELEMETRY_URL",
		"models":                 "only by the environment variable LOOPRAIL_MODELS",
		"frobnicate":             "looprail config list",
	} {
		if err := UnknownKey(name); !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// web.first_page takes simple or expert, defaults to simple, and
// LOOPRAIL_WEB_FIRST_PAGE outranks the file; config set refuses any other
// value, in another letter case too, naming the two.
func TestFirstPageIsSimpleOrExpert(t *testing.T) {
	k, ok := Lookup("web.first_page")
	if !ok || k.Default != FirstPageSimple || k.Env != EnvFirstPage {
		t.Fatalf("web.first_page is %+v", k)
	}
	for _, v := range []string{"simple", "expert"} {
		if _, err := k.Parse(v); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	for _, v := range []string{"fancy", "Expert", " simple"} {
		if _, err := k.Parse(v); err == nil || !strings.Contains(err.Error(), fmt.Sprintf("web.first_page: takes simple or expert, not %q", v)) {
			t.Errorf("%q: %v", v, err)
		}
	}
	home := t.TempDir()
	none := func(string) string { return "" }
	if got, err := FirstPage(home, none); got != FirstPageSimple || err != nil {
		t.Errorf("unset: %q %v", got, err)
	}
	if err := os.MkdirAll(filepath.Join(home, ".looprail"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".looprail", "config.toml"), []byte("[web]\nfirst_page = \"expert\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := FirstPage(home, none); got != FirstPageExpert || err != nil {
		t.Errorf("the file's expert: %q %v", got, err)
	}
	env := func(v string) func(string) string {
		return func(k string) string {
			if k == EnvFirstPage {
				return v
			}
			return ""
		}
	}
	if got, err := FirstPage(home, env("simple")); got != FirstPageSimple || err != nil {
		t.Errorf("the environment over the file: %q %v", got, err)
	}
	if _, err := FirstPage(home, env("fancy")); err == nil || !strings.Contains(err.Error(), "takes simple or expert") {
		t.Errorf("fancy in the environment: %v", err)
	}
}
