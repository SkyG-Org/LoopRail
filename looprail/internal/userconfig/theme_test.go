package userconfig

import (
	"os"
	"strings"
	"testing"
)

// The look's three keys take only their own values, naming them when
// config set refuses another; SaveTheme writes them under [web], unsets
// each at its default, and writes nothing to a file others can read.
func TestTheLookIsSavedUnderWeb(t *testing.T) {
	for name, values := range map[string][]string{KeyThemeMode: ThemeModes, KeyThemeStyle: ThemeStyles, KeyColorVision: ColorVisions} {
		k, ok := Lookup(name)
		if !ok || k.Default != values[0] || k.Section() != "web" {
			t.Fatalf("%s is %+v", name, k)
		}
		for _, v := range values {
			if _, err := k.Parse(v); err != nil {
				t.Errorf("%s %s: %v", name, v, err)
			}
		}
		if _, err := k.Parse("nope"); err == nil || !strings.Contains(err.Error(), name+": takes "+list(values)+`, not "nope"`) {
			t.Errorf("%s nope: %v", name, err)
		}
	}

	home := t.TempDir()
	if got, err := ReadTheme(home); got != DefaultTheme() || err != nil {
		t.Errorf("no file: %+v %v", got, err)
	}
	want := Theme{Mode: "dark", Style: "moss", Vision: "deuteranopia"}
	if err := SaveTheme(home, want); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(Path(home))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "[web]\ntheme_mode = \"dark\"\ntheme_style = \"moss\"\ncolor_vision = \"deuteranopia\"\n") {
		t.Errorf("the file holds:\n%s", text)
	}
	if got, err := ReadTheme(home); got != want || err != nil {
		t.Errorf("read back: %+v %v", got, err)
	}
	if err := SaveTheme(home, Theme{Mode: "light", Style: "autumn", Vision: "none"}); err != nil {
		t.Fatal(err)
	}
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if f.HasKey(KeyThemeStyle) || f.HasKey(KeyColorVision) || !f.HasKey(KeyThemeMode) {
		t.Errorf("the defaults are not unset:\n%s", f.Text())
	}
	if err := SaveTheme(home, DefaultTheme()); err != nil {
		t.Fatal(err)
	}
	if f, _ := Load(home); f.HasKey(KeyThemeMode) {
		t.Errorf("Reset left the mode:\n%s", f.Text())
	}

	if err := SaveTheme(home, Theme{Mode: "dark", Style: "nope", Vision: "none"}); err == nil || !strings.Contains(err.Error(), "web.theme_style: takes autumn,") {
		t.Errorf("an unknown style: %v", err)
	}
	if f, _ := Load(home); f.HasKey(KeyThemeMode) {
		t.Error("an unknown style wrote the mode")
	}

	// checkFile counts a 0644 file its owner can write and others can only read as
	// managed when its owner is root, so root loads it and it is not refused. The
	// root rows of TestCheckFile hold that rule; this file's refusal cannot be shown
	// as root, which every shell in this container runs as.
	if os.Getuid() == 0 {
		t.Skip("a 0644 file is root's own managed file, so it is not refused as root")
	}

	open := t.TempDir()
	path := writeConfig(t, open, "[web]\nfirst_page = \"simple\"\n", 0o644)
	if err := SaveTheme(open, want); err == nil {
		t.Error("a file others can read was written")
	}
	if b, _ := os.ReadFile(path); string(b) != "[web]\nfirst_page = \"simple\"\n" {
		t.Errorf("the refused file changed:\n%s", b)
	}
	if got, err := ReadTheme(open); got != DefaultTheme() || err == nil {
		t.Errorf("a file that does not load: %+v %v", got, err)
	}
}
