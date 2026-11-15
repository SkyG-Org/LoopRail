package catalog

import (
	"os"
	"path/filepath"
	"testing"
)

func TestABrokenFileKeepsItsName(t *testing.T) {
	dir := t.TempDir()
	for file, text := range map[string]string{
		"named.toml":  "name = \"release\"\n[[step.a]]\nkind = \"nope\"\n",
		"broken.toml": "name = \"release\n",
		"named.json":  `{"name":"ship","step":3}`,
		"blank.json":  `{"name":"  "}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for file, want := range map[string]string{"named.toml": "release", "broken.toml": "broken", "named.json": "ship", "blank.json": "blank"} {
		if got := nameOf(filepath.Join(dir, file)); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}
