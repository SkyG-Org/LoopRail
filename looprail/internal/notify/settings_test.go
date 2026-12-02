package notify

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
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
			r, err := resolve(c.flags)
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
	if _, err := resolve(Flags{List: "nope", Given: true}); !errors.Is(err, ErrUnknownEvent) {
		t.Errorf("--notify nope: %v", err)
	}
	t.Setenv(EnvNotify, "done,nope")
	if _, err := resolve(Flags{}); !errors.Is(err, ErrUnknownEvent) {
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

func TestSetOnAndDetail(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv(EnvNotify, "")
	check := func(want []string, detail bool) {
		t.Helper()
		r, err := resolve(Flags{})
		if err != nil || !slices.Equal(r.Events, want) || r.Detail != detail {
			t.Errorf("got %v detail %v (%v), want %v detail %v", r.Events, r.Detail, err, want, detail)
		}
	}
	if err := SetOn(false, ""); err != nil {
		t.Fatal(err)
	}
	check(nil, false)
	if err := SetDetail(true); err != nil {
		t.Fatal(err)
	}
	if err := SetOn(true, "done"); err != nil {
		t.Fatal(err)
	}
	check(groupKeys(GroupDone), true)
	if err := SetOn(true, ""); err != nil {
		t.Fatal(err)
	}
	check(DefaultEvents(), true)
	if err := SetOn(true, "nope"); !errors.Is(err, ErrUnknownEvent) {
		t.Errorf("on nope: %v", err)
	}
	check(DefaultEvents(), true)
}
