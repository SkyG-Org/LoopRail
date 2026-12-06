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
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func TestTmpdirsReachShellStepsAndChildrenAndAreRemoved(t *testing.T) {
	// Steps see the folders through a short link, so the cache's own path
	// may be as long as a test folder's.
	cache := t.TempDir()
	resolved, err := filepath.EvalSymlinks(cache)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CACHE_HOME", cache)
	out := t.TempDir()
	dir := writeLooprails(t, map[string]string{
		"child.toml": fmt.Sprintf(`[metadata]
spec_version = "1.0.0"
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
spec_version = "1.0.0"
name = "parent"
[config.tmpdirs]
TMPDIR = {}
PRIV = { share = false }
GOCACHE = { max_size = "1KB", on_full = "fail" }
[[step.a]]
kind = "shell"
description = "Shows the folders, and leaves a file."
run = ["echo \"$TMPDIR|$PRIV|$GOCACHE|$(ls -A $TMPDIR | wc -l)|$(cd $TMPDIR && pwd -P)\" > %[1]s/a.out", "touch $TMPDIR/left"]
[[step.gate]]
kind = "shell-gate"
description = "Shows its TMPDIR."
needs = ["a"]
run = ["echo \"$TMPDIR\" > %[1]s/gate.out"]
accept_exit = [0]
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
	if g := read("gate.out"); g[0] != a[0] {
		t.Errorf("the shell gate saw TMPDIR %q, want the run's %q", g[0], a[0])
	}
	if a[0] == "" || a[1] == "" || a[0] == a[1] || a[0] == a[2] || a[3] != "0" || !strings.HasPrefix(a[4], resolved+string(filepath.Separator)) {
		t.Errorf("a saw %v: want two different folders under %s, the first empty", a, resolved)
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

func TestTmpdirsAreRemovedWhenTheRunIsCancelled(t *testing.T) {
	cache := t.TempDir()
	t.Setenv("XDG_CACHE_HOME", cache)
	out := t.TempDir()
	dir := writeLooprails(t, map[string]string{"wf.toml": fmt.Sprintf(`[metadata]
spec_version = "1.0.0"
name = "wf"
[config.tmpdirs]
TMPDIR = {}
[[step.wait]]
kind = "shell"
description = "Waits to be cancelled."
run = ["echo \"$TMPDIR\" > %[1]s/tmp.out.part && mv %[1]s/tmp.out.part %[1]s/tmp.out && sleep 60"]
`, out)})
	f := loadIn(t, dir, "wf.toml")
	ctx, cancel := context.WithCancel(context.Background())
	done, ended := make(chan error, 1), make(chan struct{})
	t.Cleanup(func() {
		cancel()
		<-ended
	})
	go func() {
		defer close(ended)
		_, err := Run(ctx, Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: stopFront{}, Output: io.Discard})
		done <- err
	}()
	started := filepath.Join(out, "tmp.out")
	waitfor.WaitFor(t, "the step to start", func() bool { _, err := os.Stat(started); return err == nil })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(started)
	if err != nil {
		t.Fatal(err)
	}
	if tmp := strings.TrimSpace(string(b)); tmp == "" || exists(tmp) {
		t.Errorf("the step's TMPDIR %q is left after the run was cancelled", tmp)
	}
	if left, _ := os.ReadDir(filepath.Join(cache, "looprails")); len(left) != 0 {
		t.Errorf("the cache holds %v after the cancelled run", left)
	}
}
