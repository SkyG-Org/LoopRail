package notify

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func TestParseList(t *testing.T) {
	for _, c := range []struct {
		list string
		want []string
	}{
		{"", nil},
		{"done.passed", []string{"done.passed"}},
		{"needs-input,done", nil},
		{"-done.passed", nil},
		{"all,-step.passed", nil},
		{"default", DefaultEvents()},
		{"error , -step.failed", nil},
	} {
		got, err := ParseList(c.list)
		if err != nil {
			t.Errorf("%q: %v", c.list, err)
			continue
		}
		want := c.want
		switch c.list {
		case "needs-input,done":
			want = append(groupKeys(GroupNeedsInput), groupKeys(GroupDone)...)
		case "-done.passed":
			want = slices.DeleteFunc(DefaultEvents(), func(k string) bool { return k == "done.passed" })
		case "all,-step.passed":
			want = slices.DeleteFunc(Keys(), func(k string) bool { return k == "step.passed" })
		case "error , -step.failed":
			want = slices.DeleteFunc(groupKeys(GroupError), func(k string) bool { return k == "step.failed" })
		}
		if !slices.Equal(got, sortedKeys(want)) {
			t.Errorf("%q: got %v, want %v", c.list, got, want)
		}
	}
	if _, err := ParseList("done,nope"); !errors.Is(err, ErrUnknownEvent) {
		t.Errorf("an unknown key: %v, want ErrUnknownEvent", err)
	}
}

func groupKeys(group string) []string {
	var out []string
	for _, k := range keys {
		if k.group == group {
			out = append(out, k.key)
		}
	}
	return out
}

// sortedKeys puts want in the order of Keys, as ParseList returns them.
func sortedKeys(want []string) []string {
	var out []string
	for _, k := range Keys() {
		if slices.Contains(want, k) {
			out = append(out, k)
		}
	}
	return out
}

func writeConfig(t *testing.T, home, body string) {
	t.Helper()
	path := filepath.Join(home, ".looprail", "notify", "config.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestResolvePrecedence(t *testing.T) {
	for _, c := range []struct {
		name   string
		flags  Flags
		env    string
		config string
		want   []string
		sw     Switch
		detail bool
	}{
		{name: "default", want: DefaultEvents(), sw: SwitchDefault},
		{name: "config off", config: `{"off": true}`, sw: SwitchConfig},
		{name: "config events", config: `{"events": "done"}`, want: groupKeys(GroupDone), sw: SwitchConfig},
		{name: "config detail", config: `{"detail": true}`, want: DefaultEvents(), sw: SwitchDefault, detail: true},
		{name: "unreadable config", config: `{nope`, sw: SwitchConfig},
		{name: "env over config", env: "needs-input", config: `{"off": true}`, want: groupKeys(GroupNeedsInput), sw: SwitchEnv},
		{name: "env off", env: "off", sw: SwitchEnv},
		{name: "env 0", env: "0", sw: SwitchEnv},
		{name: "flag over env", flags: Flags{List: "done.passed", Given: true}, env: "off", want: []string{"done.passed"}, sw: SwitchFlag},
		{name: "no-notify over flag", flags: Flags{Off: true, List: "all", Given: true}, env: "all", sw: SwitchFlag},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv(EnvNotify, c.env)
			if c.config != "" {
				writeConfig(t, home, c.config)
			}
			r, err := resolve(c.flags, nil)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(r.Events, c.want) || r.Switch != c.sw || r.Detail != c.detail {
				t.Errorf("got %v %s detail %v, want %v %s detail %v", r.Events, r.Switch, r.Detail, c.want, c.sw, c.detail)
			}
		})
	}
}

func TestResolveRefusesAnUnknownKey(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(EnvNotify, "")
	if _, err := resolve(Flags{List: "nope", Given: true}, nil); !errors.Is(err, ErrUnknownEvent) {
		t.Errorf("--notify nope: %v", err)
	}
	t.Setenv(EnvNotify, "done,nope")
	if _, err := resolve(Flags{}, nil); !errors.Is(err, ErrUnknownEvent) {
		t.Errorf("%s=done,nope: %v", EnvNotify, err)
	}
}

func TestResolveIsOffInATestBinary(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(EnvNotify, "all")
	t.Setenv(EnvTestSink, "")
	r, err := Resolve(Flags{})
	if err != nil || r.On() || r.Switch != SwitchTestBinary {
		t.Errorf("got %+v, %v; want off, test_binary", r, err)
	}
	sink := filepath.Join(t.TempDir(), "sink.jsonl")
	t.Setenv(EnvTestSink, sink)
	if r, err := Resolve(Flags{}); err != nil || !r.On() || r.TestSink != sink {
		t.Errorf("with a test sink: got %+v, %v", r, err)
	}
}

// TestResolveInReadsItsEnviron checks that ResolveIn reads the variables
// and the config file of the environment it is given, never the process's,
// so a server can resolve a run's notifications in its own.
func TestResolveInReadsItsEnviron(t *testing.T) {
	t.Parallel()
	home := t.TempDir()
	writeConfig(t, home, `{"events": "done", "detail": true}`)
	env := []string{"HOME=" + home, EnvNotifyCommand + "=notify-me"}
	r, err := resolve(Flags{}, env)
	if err != nil || !slices.Equal(r.Events, groupKeys(GroupDone)) || r.Switch != SwitchConfig || !r.Detail || r.Command != "notify-me" || r.CommandSwitch != SwitchEnvCommand {
		t.Errorf("config and command: got %+v, %v", r, err)
	}
	r, err = resolve(Flags{}, []string{"HOME=" + t.TempDir(), EnvNotify + "=off"})
	if err != nil || r.On() || r.Switch != SwitchEnv || r.Command != "" || r.Detail {
		t.Errorf("%s=off in a bare home: got %+v, %v", EnvNotify, r, err)
	}
	sink := filepath.Join(t.TempDir(), "sink.jsonl")
	if r, err := ResolveIn(Flags{}, []string{"HOME=" + home, EnvTestSink + "=" + sink}); err != nil || !r.On() || r.TestSink != sink {
		t.Errorf("with a test sink: got %+v, %v", r, err)
	}
	if r, err := ResolveIn(Flags{}, []string{"HOME=" + home, EnvTestSink + "="}); err != nil || r.On() || r.Switch != SwitchTestBinary {
		t.Errorf("without a test sink: got %+v, %v", r, err)
	}
}

func TestSetOnAndDetail(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(EnvNotify, "")
	check := func(want []string, detail bool) {
		t.Helper()
		r, err := resolve(Flags{}, nil)
		if err != nil || !slices.Equal(r.Events, want) || r.Detail != detail {
			t.Errorf("got %v detail %v (%v), want %v detail %v", r.Events, r.Detail, err, want, detail)
		}
	}
	if _, err := SetOn(false, ""); err != nil {
		t.Fatal(err)
	}
	check(nil, false)
	if _, err := SetDetail(true); err != nil {
		t.Fatal(err)
	}
	if _, err := SetOn(true, "done"); err != nil {
		t.Fatal(err)
	}
	check(groupKeys(GroupDone), true)
	if _, err := SetOn(true, ""); err != nil {
		t.Fatal(err)
	}
	check(DefaultEvents(), true)
	if _, err := SetOn(true, "nope"); !errors.Is(err, ErrUnknownEvent) {
		t.Errorf("on nope: %v", err)
	}
	check(DefaultEvents(), true)
}

func TestResolveCommandPrecedence(t *testing.T) {
	for _, c := range []struct {
		name   string
		flags  Flags
		env    string
		config string
		want   string
		sw     Switch
	}{
		{name: "none"},
		{name: "config", config: `{"command": "from-config"}`, want: "from-config", sw: SwitchConfig},
		{name: "env over config", env: "from-env", config: `{"command": "from-config"}`, want: "from-env", sw: SwitchEnvCommand},
		{name: "flag over env", flags: Flags{Command: "from-flag", CommandGiven: true}, env: "from-env", want: "from-flag", sw: SwitchFlag},
		{name: "an empty flag runs none", flags: Flags{CommandGiven: true}, env: "from-env", config: `{"command": "from-config"}`},
		{name: "unreadable config", config: `{"command": "x"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv(EnvNotify, "")
			t.Setenv(EnvNotifyCommand, c.env)
			if c.config != "" {
				writeConfig(t, home, c.config)
			}
			r, err := resolve(c.flags, nil)
			if err != nil {
				t.Fatal(err)
			}
			if r.Command != c.want || r.CommandSwitch != c.sw {
				t.Errorf("got %q from %q, want %q from %q", r.Command, r.CommandSwitch, c.want, c.sw)
			}
		})
	}
}

func TestResolveDropsTheCommandInATestBinary(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(EnvNotify, "")
	t.Setenv(EnvNotifyCommand, "true")
	t.Setenv(EnvTestSink, "")
	if r, err := Resolve(Flags{Command: "true", CommandGiven: true}); err != nil || r.Command != "" {
		t.Errorf("got %+v, %v; want no command", r, err)
	}
}

func TestAConfigFileOthersCouldWriteIsIgnored(t *testing.T) {
	body := `{"events": "done", "detail": true, "command": "touch pwned"}`
	for _, c := range []struct {
		name string
		make func(t *testing.T, path string)
		want string
	}{
		{"0644", func(t *testing.T, path string) { chmod(t, path, 0o644) }, "mode 0644"},
		{"0660", func(t *testing.T, path string) { chmod(t, path, 0o660) }, "mode 0660"},
		{"0666", func(t *testing.T, path string) { chmod(t, path, 0o666) }, "mode 0666"},
		{"symlink", func(t *testing.T, path string) {
			target := filepath.Join(t.TempDir(), "elsewhere.json")
			if err := os.Rename(path, target); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, path); err != nil {
				t.Fatal(err)
			}
		}, "symbolic link"},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv(EnvNotify, "")
			t.Setenv(EnvNotifyCommand, "")
			writeConfig(t, home, body)
			path, _ := ConfigPath()
			c.make(t, path)
			r, err := resolve(Flags{}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if r.Command != "" || r.Detail || r.Switch != SwitchDefault || !slices.Equal(r.Events, DefaultEvents()) {
				t.Errorf("got %+v, want the defaults", r)
			}
			if !strings.Contains(r.Warning, c.want) || !strings.Contains(r.Warning, path) {
				t.Errorf("warning %q lacks %q", r.Warning, c.want)
			}
		})
	}
}

// otherOwner is a file owned by another user.
type otherOwner struct{ fs.FileInfo }

func (o otherOwner) Sys() any {
	st := *o.FileInfo.Sys().(*syscall.Stat_t)
	st.Uid++
	return &st
}

func TestAConfigFileOfAnotherUserIsIgnored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := ownFile(path, fi); err != nil {
		t.Errorf("an own file at 0600: %v", err)
	}
	var insecure *insecureConfigError
	if err := ownFile(path, otherOwner{fi}); !errors.As(err, &insecure) || !strings.Contains(err.Error(), "owned by user id") {
		t.Errorf("another user's file: %v", err)
	}
}

func chmod(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func TestSetCommandWritesAPrivateFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(EnvNotify, "")
	t.Setenv(EnvNotifyCommand, "")
	dir := filepath.Join(home, ".looprail", "notify")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if warning, err := SetCommand("notify-me"); err != nil || warning != "" {
		t.Fatal(warning, err)
	}
	path, _ := ConfigPath()
	for p, want := range map[string]os.FileMode{path: 0o600, dir: 0o700} {
		if fi, err := os.Stat(p); err != nil || fi.Mode().Perm() != want {
			t.Errorf("%s: %v, %v; want %04o", p, fi.Mode().Perm(), err, want)
		}
	}
	if r, _ := resolve(Flags{}, nil); r.Command != "notify-me" || r.CommandSwitch != SwitchConfig {
		t.Errorf("got %q from %q", r.Command, r.CommandSwitch)
	}
	if _, err := SetCommand(""); err != nil {
		t.Fatal(err)
	}
	if r, _ := resolve(Flags{}, nil); r.Command != "" {
		t.Errorf("cleared, got %q", r.Command)
	}
}

// A write over a file the notifier ignores replaces it, and says that the
// settings it held are gone.
func TestSetCommandOverAnIgnoredFileWarns(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(EnvNotify, "")
	t.Setenv(EnvNotifyCommand, "")
	writeConfig(t, home, `{"events": "done", "detail": true}`)
	path, _ := ConfigPath()
	chmod(t, path, 0o644)
	warning, err := SetCommand("notify-me")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(warning, "replaced "+path) || !strings.Contains(warning, "mode 0644") {
		t.Errorf("warning %q does not say the file was replaced, and why", warning)
	}
	if r, _ := resolve(Flags{}, nil); r.Command != "notify-me" || r.Detail || r.Warning != "" {
		t.Errorf("got %+v, want the command alone", r)
	}
}
