package flow

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// scriptFile is a looprail whose script step runs scripts/x, after a gate
// that fails until the file go exists, so its first run stops with a
// checkpoint before the script runs.
const scriptFile = `[metadata]
spec_version = "` + spec.Version + `"
name = "script-file"

[runtimes.sh]
command = ["sh", "-eu"]

[state.said]
description = "What the script printed."
schema = { type = "string" }
default = ""

[[step.gate]]
kind = "shell"
description = "Fails until go exists."
run = ["test -f go"]

[[step.say]]
kind = "script"
description = "Runs scripts/x."
needs = ["gate"]
runtime = "sh"
file = "scripts/x"
state_update = { set = { said = "{{ outputs.said }}" } }

[step.say.outputs]
said = { description = "What it printed.", schema = { type = "string" } }
`

// loadScriptFile loads the looprail in dir as a run loads it, to continue
// a run or not.
func loadScriptFile(t *testing.T, dir string, continuing bool) (*spec.File, error) {
	t.Helper()
	path := filepath.Join(dir, "script-file.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return spec.Parse(data, spec.Source{Path: path, Dir: dir, Continuing: continuing})
}

// A continued run runs the text of a script file as the run first loaded
// it, whether the file was edited or removed since (LRP-0047), through the
// checkpoint it saved.
func TestAContinuedRunRunsTheScriptItFirstLoaded(t *testing.T) {
	for _, c := range []struct {
		name  string
		after func(t *testing.T, path string)
	}{
		{"edited", func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte(`echo '{"said": "new"}'`+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{"removed", func(t *testing.T, path string) {
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := writeLooprails(t, map[string]string{"script-file.toml": scriptFile})
			inDir(t, dir)
			script := filepath.Join(dir, "scripts", "x")
			if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(script, []byte(`echo '{"said": "old"}'`+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			runDir := filepath.Join(dir, "run")
			f, err := loadScriptFile(t, dir, false)
			if err != nil {
				t.Fatal(err)
			}
			if code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: runDir, Mode: Fresh, Front: stopFront{}, Output: io.Discard}); code != 1 || err != nil {
				t.Fatalf("first run: exit %d, %v; want it stopped at the gate", code, err)
			}
			cp, err := rundir.ReadCheckpoint(runDir)
			if err != nil {
				t.Fatal(err)
			}
			if got := cp.Scripts[spec.Resolved(script)]; !strings.Contains(got, "old") {
				t.Fatalf("the checkpoint saved the script %q, want the text first loaded", got)
			}
			c.after(t, script)
			if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			f, err = loadScriptFile(t, dir, true)
			if err != nil {
				t.Fatalf("loading to continue: %v", err)
			}
			var report Report
			if code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: runDir, Mode: Continue, Front: stopFront{}, Output: io.Discard, Report: &report}); code != 0 || err != nil {
				t.Fatalf("continued: exit %d, %v", code, err)
			}
			if got := report.State["said"]; got != "old" {
				t.Errorf("state.said %v, want old, from the text the run first loaded", got)
			}
		})
	}
}

// A file loaded to continue a run, whose script file cannot be read, fails
// with script-source when no checkpoint holds the file's text.
func TestAnUnreadScriptFailsARunWithNoSavedText(t *testing.T) {
	dir := writeLooprails(t, map[string]string{"script-file.toml": scriptFile})
	inDir(t, dir)
	f, err := loadScriptFile(t, dir, true)
	if err != nil {
		t.Fatalf("loading to continue: %v", err)
	}
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: stopFront{}, Output: io.Discard})
	if code != 2 || !isScriptSource(err) {
		t.Fatalf("exit %d, %v; want script-source at step.say.file", code, err)
	}
	if _, err := loadScriptFile(t, dir, false); !isScriptSource(err) {
		t.Errorf("loading to start a run: %v, want script-source at step.say.file", err)
	}
}

// isScriptSource tells whether err is script-source at step.say.file alone.
func isScriptSource(err error) bool {
	var errs spec.Errors
	return errors.As(err, &errs) && len(errs) == 1 && errs[0].Rule == "script-source" && errs[0].Field == "step.say.file"
}
