package userconfig

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/feature"
)

// testFlags are a live flag, x, and a retired one, old.
var testFlags = []feature.Flag{
	{Name: "x", Doc: "Turns x on.", Stage: feature.Preview},
	{Name: "old", Doc: "Turned old on.", Stage: feature.Retired, Why: "old is always on"},
}

func envOf(vars map[string]string) Environment {
	return Environment{Getenv: func(k string) string { return vars[k] }}
}

func TestAFlagIsAKeyOfTheFeaturesTable(t *testing.T) {
	RegisterFlags(t, testFlags...)
	k, ok := Lookup("features.x")
	if !ok || k.Type != Bool || k.Default != "false" || k.Env != "LOOPRAIL_FEATURE_X" || k.Doc != "Turns x on." {
		t.Fatalf("features.x = %+v, %v", k, ok)
	}
	if _, ok := Lookup("features.old"); ok {
		t.Error("a retired flag is a key")
	}
	if s := Sections(); s[len(s)-1] != FeaturesSection {
		t.Errorf("sections %v", s)
	}
	if !slices.Contains(Names(), "features.x") || slices.Contains(Names(), "features.old") {
		t.Errorf("names %v", Names())
	}
	if got := k.Order(); got != "env LOOPRAIL_FEATURE_X > file > default" {
		t.Errorf("order %q", got)
	}
}

func TestOnlyRetiredFlagsKeepTheTable(t *testing.T) {
	RegisterFlags(t, testFlags[1])
	if !slices.Contains(Sections(), FeaturesSection) {
		t.Errorf("sections %v", Sections())
	}
}

func TestEveryFlagIsOffByDefault(t *testing.T) {
	RegisterFlags(t, testFlags...)
	for _, k := range Keys {
		if k.Section() == FeaturesSection && (k.Default != "false" || k.Type != Bool) {
			t.Errorf("%s: %s, default %s", k.Name, k.Type, k.Default)
		}
	}
	if Feature(nil, envOf(nil), "x") {
		t.Error("x is on with no file and no variable")
	}
}

func TestAFlagFromTheFile(t *testing.T) {
	RegisterFlags(t, testFlags...)
	for text, want := range map[string]bool{"[features]\nx = true\n": true, "[features]\nx = false\n": false, "": false, "[features]\n": false} {
		home := t.TempDir()
		writeConfig(t, home, text, 0o600)
		f, err := Load(home)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		if got := Feature(f, envOf(nil), "x"); got != want {
			t.Errorf("%q: x is %v", text, got)
		}
	}
}

func TestAFlagTheFileGetsWrong(t *testing.T) {
	RegisterFlags(t, testFlags...)
	for text, want := range map[string]string{
		"[features]\nx = \"yes\"\n":   "config.toml:2:1: features.x takes true or false, not a string",
		"[features]\nnope = true\n":   "config.toml:2:1: features.nope is not a setting; looprail config list shows them all",
		"[features]\n  xy = true\n":   "config.toml:2:3: features.xy is not a setting; did you mean features.x?",
		"[featres]\nx = true\n":       "config.toml:1:1: [featres] is not a table of the config file; did you mean [features]?",
		"features = true\n":           "features is a table, [features], not a boolean",
		"[features]\nold = \"no\"\n":  "",
		"[features]\nold = true\n":    "",
		"[features]\nx = true\nY=1\n": "config.toml:3:1: features.Y is not a setting; did you mean features.x?",
	} {
		home := t.TempDir()
		writeConfig(t, home, text, 0o600)
		_, err := Load(home)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%q: Load = %v, want %q", text, err, want)
		}
	}
}

func TestTheVariableOutranksTheFile(t *testing.T) {
	RegisterFlags(t, testFlags...)
	for _, tc := range []struct {
		file, env string
		want      bool
	}{
		{"", "on", true},
		{"[features]\nx = false\n", "on", true},
		{"[features]\nx = false\n", "YES", true},
		{"[features]\nx = true\n", "off", false},
		{"[features]\nx = true\n", "0", false},
		{"[features]\nx = true\n", "", true},
		{"[features]\nx = true\n", "  ", true},
	} {
		home := t.TempDir()
		writeConfig(t, home, tc.file, 0o600)
		f, err := Load(home)
		if err != nil {
			t.Fatal(err)
		}
		e := envOf(map[string]string{"LOOPRAIL_FEATURE_X": tc.env})
		if err := CheckEnvironment(e); err != nil {
			t.Errorf("%q: %v", tc.env, err)
		}
		if got := Feature(f, e, "x"); got != tc.want {
			t.Errorf("file %q, LOOPRAIL_FEATURE_X=%q: %v", tc.file, tc.env, got)
		}
		k, _ := Lookup("features.x")
		s := f.Setting(k, e)
		if strings.TrimSpace(tc.env) != "" && (s.Value != tc.want || s.Source.String() != "env LOOPRAIL_FEATURE_X") {
			t.Errorf("file %q, LOOPRAIL_FEATURE_X=%q: %+v", tc.file, tc.env, s)
		}
	}
	err := CheckEnvironment(envOf(map[string]string{"LOOPRAIL_FEATURE_X": "maybe"}))
	if err == nil || !strings.Contains(err.Error(), "LOOPRAIL_FEATURE_X=maybe: features.x takes on, off, true, false, 1, 0, yes or no") {
		t.Errorf("maybe: %v", err)
	}
}

func TestARetiredFlagLoadsWithAWarning(t *testing.T) {
	RegisterFlags(t, testFlags...)
	home := t.TempDir()
	writeConfig(t, home, "[features]\nold = true\nx = true\n", 0o600)
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	line := "features.old is no longer a flag (old is always on); remove it with: looprail config unset features.old"
	if !slices.Equal(f.Warnings, []string{line}) || f.HasKey("features.old") || !Feature(f, envOf(nil), "x") {
		t.Errorf("warnings %q, values %v", f.Warnings, f.values)
	}
	if _, err := Update(home, func(e *Editor) error { return e.Set("features.old", false) }); err == nil || err.Error() != line {
		t.Errorf("set a retired flag: %v", err)
	}
	f, err = Update(home, func(e *Editor) error { return e.Unset("features.old") })
	if err != nil || len(f.Warnings) != 0 {
		t.Fatalf("unset a retired flag: %v, %q", err, f.Warnings)
	}
	if data, _ := os.ReadFile(Path(home)); string(data) != "[features]\nx = true\n" {
		t.Errorf("the file is %q", data)
	}
	if err := UnknownKey("features.old"); err.Error() != line {
		t.Errorf("UnknownKey = %v", err)
	}
}

func TestFeaturePanicsOnAFlagThatIsNotThere(t *testing.T) {
	RegisterFlags(t, testFlags...)
	for _, name := range []string{"nope", "old"} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("Feature(%q) did not panic", name)
				}
			}()
			Feature(nil, envOf(nil), name)
		}()
	}
}

// pageFlags are the flags the Configuration page lists in its Feature
// flags section.
func pageFlags(t *testing.T) []string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "..", "site", "mds", "configuration.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(data), "\n## Feature flags\n")
	if !ok {
		t.Fatal("configuration.md has no Feature flags section")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	var out []string
	for _, m := range regexp.MustCompile("(?m)^\\| `features\\.([a-z][a-z0-9_]*)` \\|").FindAllStringSubmatch(section, -1) {
		out = append(out, m[1])
	}
	return out
}

// checkPage says which flags the page and the registry disagree on.
func checkPage(listed []string, flags []feature.Flag) error {
	var names []string
	for _, f := range flags {
		names = append(names, f.Name)
	}
	var errs []string
	for _, n := range names {
		if !slices.Contains(listed, n) {
			errs = append(errs, fmt.Sprintf("features.%s is not in the Feature flags list of site/mds/configuration.md", n))
		}
	}
	for _, n := range listed {
		if !slices.Contains(names, n) {
			errs = append(errs, fmt.Sprintf("site/mds/configuration.md lists features.%s, which is no flag of feature.Flags", n))
		}
	}
	if errs != nil {
		return fmt.Errorf("%s", strings.Join(errs, "\n"))
	}
	return nil
}

func TestTheConfigurationPageListsEveryFlag(t *testing.T) {
	listed := pageFlags(t)
	if err := checkPage(listed, feature.Flags); err != nil {
		t.Error(err)
	}
	if err := checkPage(listed, append(slices.Clone(feature.Flags), testFlags[0])); err == nil {
		t.Error("a flag missing from the page passes")
	}
}
