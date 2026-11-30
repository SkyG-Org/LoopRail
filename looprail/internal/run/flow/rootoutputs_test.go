package flow

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// rootFile is a looprail whose second step fails unless the flag file
// exists, and whose [outputs] name the first step's output and the second's.
func rootFile(dir string) string {
	return fmt.Sprintf(`[metadata]
spec_version = "1.0.0"
name = "root"
[[step.build]]
kind = "shell"
description = "Builds."
run = ["echo path=out.bin >> $LOOPRAIL_OUTPUTS; echo x >> %[1]s/count"]
[step.build.outputs]
path = { description = "The built file.", schema = { type = "string" } }
[[step.ship]]
kind = "shell"
description = "Ships, once the flag file is there."
needs = ["build"]
run = ["test -e %[1]s/flag && echo url=u >> $LOOPRAIL_OUTPUTS"]
[step.ship.outputs]
url = { description = "Where it went.", schema = { type = "string" } }
[outputs.artifact]
description = "The built file."
from = "{{ steps.build.outputs.path }}"
[outputs.url]
description = "Where it went."
from = "{{ steps.ship.outputs.url }}"
`, dir)
}

func runRoot(t *testing.T, dir string, mode Mode) (int, Report) {
	t.Helper()
	path := filepath.Join(dir, "root.toml")
	if err := os.WriteFile(path, []byte(rootFile(dir)), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	var report Report
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: mode, Force: true, Front: stopFront{}, Output: io.Discard, Report: &report})
	if err != nil {
		t.Fatal(err)
	}
	return code, report
}

// A root run reports the outputs its [outputs] declare, as its report and
// its record say, a failed run's those of its passed steps, and a run
// continued from a checkpoint the outputs of the steps that passed before.
func TestARootRunReportsItsDeclaredOutputs(t *testing.T) {
	dir := t.TempDir()
	code, report := runRoot(t, dir, Fresh)
	if code != 1 {
		t.Fatalf("exit %d, want 1: ship fails with no flag file", code)
	}
	if got := report.Outputs; len(got) != 1 || got["artifact"] != "out.bin" {
		t.Errorf("failed run's outputs %v, want artifact alone: ship failed, so url has no value", got)
	}
	st, err := rundir.Read(filepath.Join(dir, "run"))
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Outputs) != 1 || st.Outputs["artifact"] != "out.bin" {
		t.Errorf("record's outputs %v, want artifact alone", st.Outputs)
	}

	if err := os.WriteFile(filepath.Join(dir, "flag"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	code, report = runRoot(t, dir, Continue)
	if code != 0 || !report.Continued {
		t.Fatalf("exit %d, continued %v, want a continued run that passed", code, report.Continued)
	}
	if got := report.Outputs; len(got) != 2 || got["artifact"] != "out.bin" || got["url"] != "u" {
		t.Errorf("continued run's outputs %v, want artifact from before the checkpoint and url", got)
	}
	if n, _ := os.ReadFile(filepath.Join(dir, "count")); strings.Count(string(n), "x") != 1 {
		t.Errorf("build ran %q times, want once: the checkpoint finished it", n)
	}
	if st, err = rundir.Read(filepath.Join(dir, "run")); err != nil || len(st.Outputs) != 2 {
		t.Errorf("record's outputs %v (%v), want both", st.Outputs, err)
	}
}
