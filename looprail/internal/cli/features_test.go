package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/feature"
	"github.com/SkyG-Org/Looprail/looprail/internal/userconfig"
)

// TestConfigTakesAFeatureFlag runs looprail config on a flag x and a
// retired flag old, which only this test registers, so it does not run in
// parallel.
func TestConfigTakesAFeatureFlag(t *testing.T) {
	userconfig.RegisterFlags(t,
		feature.Flag{Name: "x", Doc: "Turns x on.", Stage: feature.Preview},
		feature.Flag{Name: "old", Doc: "Turned old on.", Stage: feature.Retired, Why: "old is always on"})
	home := t.TempDir()
	path := writeUserConfig(t, home, "[features]\nold = true\n")
	retired := "features.old is no longer a flag (old is always on); remove it with: looprail config unset features.old"

	code, out, errOut := runConfig(t, home, nil, "config", "list")
	if code != 0 || !strings.Contains(errOut, "warning: "+retired) || !slices.Contains(squeezedLines(out), "x false (default)") || slices.ContainsFunc(squeezedLines(out), func(l string) bool { return strings.HasPrefix(l, "old ") }) {
		t.Errorf("list with a retired flag: exit %d\n%s%s", code, out, errOut)
	}
	if code, _, errOut := runConfig(t, home, nil, "config", "set", "features.old", "true"); code != 2 || !strings.Contains(errOut, retired) {
		t.Errorf("set a retired flag: exit %d, %q", code, errOut)
	}
	if code, out, errOut := runConfig(t, home, nil, "config", "unset", "features.old"); code != 0 || !strings.Contains(out, "features.old is unset") {
		t.Errorf("unset a retired flag: exit %d, %q, %q", code, out, errOut)
	}
	if code, out, errOut := runConfig(t, home, nil, "config", "set", "features.x", "on"); code != 0 || out != "features.x: default false -> true\n" {
		t.Errorf("set: exit %d, %q, %q", code, out, errOut)
	}
	if data, _ := os.ReadFile(path); string(data) != "[features]\nx = true\n" {
		t.Errorf("the file is %q", data)
	}
	code, out, _ = runConfig(t, home, []string{"LOOPRAIL_FEATURE_X=off"}, "config", "get", "--verbose", "features.x")
	for _, want := range []string{"value false", "source env LOOPRAIL_FEATURE_X", "file true", "default false", "order env LOOPRAIL_FEATURE_X > file > default", "about Turns x on."} {
		if code != 0 || !slices.Contains(squeezedLines(out), want) {
			t.Errorf("get --verbose lacks %q: exit %d\n%s", want, code, out)
		}
	}
	if code, out, _ := runConfig(t, home, nil, "config", "get", "features.x"); code != 0 || out != "true\n" {
		t.Errorf("get: exit %d, %q", code, out)
	}
	if code, _, errOut := runConfig(t, home, []string{"LOOPRAIL_FEATURE_X=maybe"}, "config", "list"); code != 2 || !strings.Contains(errOut, "LOOPRAIL_FEATURE_X=maybe") {
		t.Errorf("a variable that is no boolean: exit %d, %q", code, errOut)
	}
	if code, _, errOut := runConfig(t, home, nil, "config", "get", "features.xy"); code != 2 || !strings.Contains(errOut, "did you mean features.x?") {
		t.Errorf("a name near a flag: exit %d, %q", code, errOut)
	}
	if code, out, _ := runConfig(t, home, nil, "config", "unset", "features.x"); code != 0 || out != "features.x is unset: the default, false, is in force.\n" {
		t.Errorf("unset: exit %d, %q", code, out)
	}
	if got := completions(processEnviron(), []string{"config", "set", "fea"}).values(); !slices.Equal(got, []string{"features.gen", "features.x"}) {
		t.Errorf("completion of the key: %v", got)
	}
	if got := completions(processEnviron(), []string{"config", "set", "features.x", ""}).values(); !slices.Equal(got, []string{"true", "false"}) {
		t.Errorf("completion of the value: %v", got)
	}

	c := &configRun{env: environ{vars: []string{"HOME=" + home}}, home: home}
	f, err := userconfig.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	c.cfg = f
	v := newConfigView(c, "features.x", false)
	v = pressKeys(v, "enter", "ctrl+u", "true", "enter")
	if s, _ := v.current(); s.Key.Name != "features.x" || s.Value != true || s.Source.Kind != userconfig.SourceFile {
		t.Errorf("the view's toggle: %+v, note %q", s, v.note)
	}
	if !strings.Contains(v.View(), "features.x") {
		t.Errorf("the view lacks the flag:\n%s", v.View())
	}

	// doctor and runs resume load the file on their own, and still say a
	// flag's variable that is no boolean.
	t.Setenv("HOME", home)
	t.Setenv("LOOPRAIL_FEATURE_X", "maybe")
	if c := checkConfig(); c.OK || !strings.Contains(c.Error, "LOOPRAIL_FEATURE_X=maybe") {
		t.Errorf("doctor's config check: %+v", c)
	}
	ran := false
	start := func(context.Context, []string, io.Reader, io.Writer, io.Writer) int { ran = true; return 0 }
	var stderr bytes.Buffer
	if code := resumeWith(t.Context(), []string{"--project", t.TempDir()}, strings.NewReader(""), io.Discard, &stderr, start); code != 2 || ran || !strings.Contains(stderr.String(), "LOOPRAIL_FEATURE_X=maybe") {
		t.Errorf("runs resume: exit %d, ran %v, %q", code, ran, stderr.String())
	}
}
