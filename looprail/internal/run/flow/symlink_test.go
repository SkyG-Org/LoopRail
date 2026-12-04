package flow

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// briefedStop passes a, stops at b until may-pass is there, and holds a
// brief in c, which never runs.
const briefedStop = `[metadata]
spec_version = "1.0.0"
name = "briefed"

[agents.a]
lifetime = "step"
[[agents.a.llm]]
command = ["a"]
model = "m1"

[[step.a]]
kind = "shell"
description = "Passes."
run = ["echo a >> log"]

[[step.b]]
kind = "shell"
description = "Fails until it may pass."
needs = ["a"]
run = ["test -f may-pass"]

[[step.c]]
kind = "agent"
description = "Never runs."
needs = ["b"]
when = "{{ 'run' == 'never' }}"
agent = { name = "a" }
brief = "brief.md"
`

// A project opened through a symlink continues from its real path: both
// find the same default run folder, and the brief matches. The record keeps
// the folder each invocation ran from.
func TestAProjectThroughASymlinkContinuesFromItsRealPath(t *testing.T) {
	t.Setenv(rundir.RunDirEnv, t.TempDir())
	real := spec.Resolved(writeLooprails(t, map[string]string{"briefed.toml": briefedStop, "brief.md": "Do it.\n"}))
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	run := func(dir string, mode Mode) (string, int) {
		t.Helper()
		inDir(t, dir)
		f := loadIn(t, dir, "briefed.toml")
		runDir := rundir.DefaultDir("briefed.toml", f.Name, map[string]any{})
		code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: runDir, Mode: mode, Front: stopFront{}, Output: io.Discard})
		if err != nil {
			t.Fatalf("in %s: %v", dir, err)
		}
		return runDir, code
	}
	project := func(runDir string) string {
		t.Helper()
		st, err := rundir.Read(runDir)
		if err != nil {
			t.Fatal(err)
		}
		return st.Project
	}

	viaLink, code := run(link, Fresh)
	if code != 1 {
		t.Fatalf("through the symlink: exit %d, want b to stop the run", code)
	}
	if got := project(viaLink); got != link {
		t.Errorf("the record's project is %s, want the symlink %s", got, link)
	}
	if err := os.WriteFile(filepath.Join(real, "may-pass"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	viaReal, code := run(real, Continue)
	if code != 0 {
		t.Fatalf("continued from the real path: exit %d", code)
	}
	if viaReal != viaLink {
		t.Errorf("the real path's run folder %s is not the symlink's %s", viaReal, viaLink)
	}
	if got := project(viaReal); got != real {
		t.Errorf("the continued record's project is %s, want %s", got, real)
	}
	if log, err := os.ReadFile(filepath.Join(real, "log")); err != nil || string(log) != "a\n" {
		t.Errorf("log %q, %v: want a to run once", log, err)
	}
}
