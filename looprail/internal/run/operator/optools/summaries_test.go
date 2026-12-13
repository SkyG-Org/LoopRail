package optools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// writeRunState writes the record of the run folder dir, with steps.
func writeRunState(t *testing.T, dir string, steps ...engine.StepState) {
	t.Helper()
	b, err := json.Marshal(rundir.State{Looprail: "loop", Steps: steps})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(dir, rundir.StateFile), string(b)+"\n")
}

// writeSummary writes a failure summary at path, written at minute n of a
// fixed hour so that the order of the files is known.
func writeSummary(t *testing.T, path, text string, n int) {
	t.Helper()
	writeFile(t, path, text)
	at := time.Date(2026, 11, 22, 10, n, 0, 0, time.UTC)
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

// childRun is a run folder whose looprail step child, in its loop 1, ran a
// child run whose step inner failed, and a for_each item 1 whose child run's
// inner failed too. child failed in loops 0 and 1 itself; code never ran.
func childRun(t *testing.T) string {
	t.Helper()
	runDir := t.TempDir()
	writeRunState(t, runDir,
		engine.StepState{Name: "child", Kind: spec.KindLooprail, Status: engine.Failed, Loops: 1},
		engine.StepState{Name: "code", Kind: spec.KindAgent, Status: engine.Pending})
	loop := filepath.Join(runDir, "steps", "child", "1")
	inner := engine.StepState{Name: "inner", Kind: spec.KindAgent, Status: engine.Failed}
	writeRunState(t, filepath.Join(loop, "run"), inner)
	writeRunState(t, filepath.Join(loop, "items", "1", "run"), inner)

	writeSummary(t, filepath.Join(runDir, "steps", "child", "0", engine.FailureSummaryFile), "child loop 0", 1)
	writeSummary(t, filepath.Join(loop, "items", "0", engine.FailureSummaryFile), "child item 0", 2)
	writeSummary(t, filepath.Join(loop, engine.FailureSummaryFile), "child loop 1", 3)
	writeSummary(t, filepath.Join(loop, "run", "steps", "inner", "0", engine.FailureSummaryFile), "inner", 4)
	writeSummary(t, filepath.Join(loop, "items", "1", "run", "steps", "inner", "0", engine.FailureSummaryFile), "inner item 1", 5)
	return runDir
}

func texts(sums []Summary) []string {
	out := make([]string, len(sums))
	for i, s := range sums {
		out[i] = s.Text
	}
	return out
}

func TestFailureSummariesFindAChildRunsStep(t *testing.T) {
	runDir := childRun(t)
	for _, tc := range []struct {
		step, path, text string
	}{
		{"child/inner", "steps/child/1/run/steps/inner/0/failure-summary.md", "inner"},
		{"child[1]/inner", "steps/child/1/items/1/run/steps/inner/0/failure-summary.md", "inner item 1"},
	} {
		sums, err := FailureSummaries(runDir, tc.step, 10)
		if err != nil {
			t.Fatalf("%s: %v", tc.step, err)
		}
		if len(sums) != 1 || sums[0].Path != filepath.Join(runDir, filepath.FromSlash(tc.path)) || sums[0].Text != tc.text {
			t.Errorf("%s: summaries = %+v, want %s with %q", tc.step, sums, tc.path, tc.text)
		}
	}
}

func TestFailureSummariesOfALooprailStepLeaveOutItsRun(t *testing.T) {
	runDir := childRun(t)
	sums, err := FailureSummaries(runDir, "child", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := texts(sums), []string{"child loop 0", "child item 0", "child loop 1"}; !slices.Equal(got, want) {
		t.Errorf("child's summaries = %q, want %q, oldest first", got, want)
	}

	sums, err = FailureSummaries(runDir, "child", 2)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := texts(sums), []string{"child item 0", "child loop 1"}; !slices.Equal(got, want) {
		t.Errorf("child's newest 2 summaries = %q, want %q", got, want)
	}
}

func TestFailureSummariesOfAStepTheRunDoesNotHave(t *testing.T) {
	runDir := childRun(t)
	for _, step := range []string{"", "missing", "child/missing", "code/inner"} {
		if _, err := FailureSummaries(runDir, step, 10); err == nil {
			t.Errorf("%q: no error", step)
		}
	}
	_, err := FailureSummaries(runDir, "child/missing", 10)
	if err == nil || !strings.Contains(err.Error(), "inner") {
		t.Errorf("child/missing: %v, want the child run's steps named", err)
	}
}

func TestFailureSummariesOfAStepWithNoFolder(t *testing.T) {
	sums, err := FailureSummaries(childRun(t), "code", 10)
	if err != nil || len(sums) != 0 {
		t.Errorf("code: %+v, %v; want no summary and no error", sums, err)
	}
}
