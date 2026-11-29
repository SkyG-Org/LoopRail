package flow

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

func TestTmpdirsReachShellStepsAndChildrenAndAreRemoved(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	// The path of a temp folder must be short, which a test folder's is not.
	cache, err := os.MkdirTemp(filepath.Join(home, ".cache"), "t")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(cache) })
	t.Setenv("XDG_CACHE_HOME", cache)
	out := t.TempDir()
	dir := writeLooprails(t, map[string]string{
		"child.toml": fmt.Sprintf(`[metadata]
spec_version = "0.7.0"
name = "child"
[config.tmpdirs]
CHILDONLY = {}
GOCACHE = { max_size = "1GB" }
[[step.show]]
kind = "shell"
description = "Shows the folders."
run = ["echo \"$TMPDIR|$PRIV|$GOCACHE|$CHILDONLY\" > %[1]s/child.out"]
`, out),
		"parent.toml": fmt.Sprintf(`[metadata]
spec_version = "0.7.0"
name = "parent"
[config.tmpdirs]
TMPDIR = {}
PRIV = { share = false }
GOCACHE = { max_size = "1KB", on_full = "fail" }
[[step.a]]
kind = "shell"
description = "Shows the folders, and leaves a file."
run = ["echo \"$TMPDIR|$PRIV|$GOCACHE|$(ls -A $TMPDIR | wc -l)\" > %[1]s/a.out", "touch $TMPDIR/left"]
[[step.child]]
kind = "looprail"
description = "Runs the child."
needs = ["a"]
looprail = "child.toml"
[[step.big]]
kind = "shell"
description = "Fills the cache."
needs = ["child"]
run = ["head -c 2000 /dev/zero > $GOCACHE/big"]
`, out),
	})
	f := loadIn(t, dir, "parent.toml")
	var report Report
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: stopFront{}, Output: io.Discard, Report: &report})
	if err != nil {
		t.Fatal(err)
	}
	if code == 0 {
		t.Fatal("the step that fills a fail folder past its limit must fail the run")
	}
	var big engine.StepState
	for _, st := range report.Steps {
		if st.Name == "big" {
			big = st
		}
	}
	if big.Status != engine.Failed || !strings.Contains(big.Error, "GOCACHE") || !strings.Contains(big.Error, "1KB") {
		t.Errorf("big: %s, %q; want it failed over GOCACHE and its 1KB limit", big.Status, big.Error)
	}
	read := func(name string) []string {
		b, err := os.ReadFile(filepath.Join(out, name))
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSpace(string(b)), "|")
	}
	a, c := read("a.out"), read("child.out")
	if a[0] == "" || a[1] == "" || a[0] == a[1] || a[0] == a[2] || a[3] != "0" || !strings.HasPrefix(a[0], cache) {
		t.Errorf("a saw %v: want two different folders under %s, the first empty", a, cache)
	}
	if c[0] != a[0] || c[1] != "" || c[2] != a[2] || c[3] == "" {
		t.Errorf("the child saw %v; want the parent's shared folders, not PRIV, and its own CHILDONLY", c)
	}
	for _, path := range []string{a[0], a[1], a[2], c[3]} {
		if _, err := os.Stat(path); err == nil {
			t.Errorf("%s is left after the run", path)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(cache, "looprails")); len(left) != 0 {
		t.Errorf("the cache holds %v after the run", left)
	}
}
