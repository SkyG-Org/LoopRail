package notify

import (
	"errors"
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

func ptr[T any](v T) *T { return &v }

func TestResolvePrecedence(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		flags  Flags
		env    string
		file   File
		want   []string
		sw     Switch
		detail bool
	}{
		{name: "default", want: DefaultEvents(), sw: SwitchDefault},
		{name: "file off", file: File{Enabled: ptr(false)}, sw: SwitchConfig},
		{name: "file on", file: File{Enabled: ptr(true)}, want: DefaultEvents(), sw: SwitchConfig},
		{name: "file events", file: File{Events: ptr("done")}, want: groupKeys(GroupDone), sw: SwitchConfig},
		{name: "file off over its events", file: File{Enabled: ptr(false), Events: ptr("done")}, sw: SwitchConfig},
		{name: "file detail", file: File{Detail: true}, want: DefaultEvents(), sw: SwitchDefault, detail: true},
		{name: "env over file", env: "needs-input", file: File{Enabled: ptr(false)}, want: groupKeys(GroupNeedsInput), sw: SwitchEnv},
		{name: "env off over file", env: "off", file: File{Events: ptr("all")}, sw: SwitchEnv},
		{name: "env 0", env: "0", sw: SwitchEnv},
		{name: "flag over env", flags: Flags{List: "done.passed", Given: true}, env: "off", want: []string{"done.passed"}, sw: SwitchFlag},
		{name: "no-notify over flag", flags: Flags{Off: true, List: "all", Given: true}, env: "all", sw: SwitchFlag},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, err := resolve(c.flags, []string{EnvNotify + "=" + c.env}, c.file)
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
	t.Parallel()
	if _, err := resolve(Flags{List: "nope", Given: true}, []string{}, File{}); !errors.Is(err, ErrUnknownEvent) {
		t.Errorf("--notify nope: %v", err)
	}
	if _, err := resolve(Flags{}, []string{EnvNotify + "=done,nope"}, File{}); !errors.Is(err, ErrUnknownEvent) {
		t.Errorf("%s=done,nope: %v", EnvNotify, err)
	}
}

// TestResolveIsOffInATestBinary checks that a test binary notifies only
// into EnvTestSink's file, whatever the environment and the file say.
func TestResolveIsOffInATestBinary(t *testing.T) {
	t.Parallel()
	file := File{Events: ptr("all"), Command: "true"}
	r, err := Resolve(Flags{}, []string{EnvNotify + "=all", EnvNotifyCommand + "=true"}, file)
	if err != nil || r.On() || r.Switch != SwitchTestBinary || r.Command != "" {
		t.Errorf("got %+v, %v; want off, test_binary, no command", r, err)
	}
	sink := filepath.Join(t.TempDir(), "sink.jsonl")
	if r, err := Resolve(Flags{}, []string{EnvTestSink + "=" + sink}, file); err != nil || !r.On() || r.TestSink != sink {
		t.Errorf("with a test sink: got %+v, %v", r, err)
	}
}

func TestResolveCommandPrecedence(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		flags Flags
		env   string
		file  string
		want  string
		sw    Switch
	}{
		{name: "none"},
		{name: "file", file: "from-file", want: "from-file", sw: SwitchConfig},
		{name: "env over file", env: "from-env", file: "from-file", want: "from-env", sw: SwitchEnvCommand},
		{name: "flag over env", flags: Flags{Command: "from-flag", CommandGiven: true}, env: "from-env", want: "from-flag", sw: SwitchFlag},
		{name: "an empty flag runs none", flags: Flags{CommandGiven: true}, env: "from-env", file: "from-file"},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, err := resolve(c.flags, []string{EnvNotifyCommand + "=" + c.env}, File{Command: c.file})
			if err != nil {
				t.Fatal(err)
			}
			if r.Command != c.want || r.CommandSwitch != c.sw {
				t.Errorf("got %q from %q, want %q from %q", r.Command, r.CommandSwitch, c.want, c.sw)
			}
		})
	}
}
