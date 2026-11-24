package flow

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// checkFix is LRP-0029's check-fix loop with shell steps in place of the
// checks and the fixer: the first check finds two errors, the fixer fixes
// one a pass, and the gate sends the run back to the check until none is
// left.
const checkFix = `[metadata]
spec_version = "0.4.0"
name = "check-fix"

[state.errors]
type = "list"
description = "The check failures not yet fixed."
items = { file = { type = "string" }, message = { type = "string" } }

[state.passes]
type = "int"
description = "How many times the check has run."

[[step.check]]
kind = "shell"
description = "Runs the checks and records what failed."
run = [
  "test -f fixed-a || echo 'errors+={\"file\": \"a.go\", \"message\": \"bad\"}' >> $LOOPRAIL_STATE_UPDATES",
  "test -f fixed-b || echo 'errors+={\"file\": \"b.go\", \"message\": \"bad\"}' >> $LOOPRAIL_STATE_UPDATES",
  "P={{ state.passes }}; echo passes=$((P + 1)) >> $LOOPRAIL_STATE_UPDATES",
]

[[step.fix]]
kind = "shell"
description = "Fixes the first open error, and clears every error."
needs = ["check"]
run = ["if grep -q a.go $LOOPRAIL_STATE; then touch fixed-a; else touch fixed-b; fi; echo 'errors=[]' >> $LOOPRAIL_STATE_UPDATES"]

[[step.clean]]
kind = "shell-gate"
description = "Passes once no error is left open."
needs = ["fix"]
run = ["test -f fixed-a && test -f fixed-b"]
accept_exit = [0]
on_fail = "check"
max_loops = 5

[outputs.errors]
description = "The errors still open when the run ended."
from = "{{ state.errors }}"

[outputs.passes]
description = "How many times the check ran."
from = "{{ state.passes }}"
`

func writeLooprails(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func loadIn(t *testing.T, dir, name string) *spec.File {
	t.Helper()
	f, err := spec.Load(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	return f
}

// inDir runs the test's commands in dir, as a run in that folder does.
func inDir(t *testing.T, dir string) {
	t.Helper()
	t.Chdir(dir)
}

func TestTheCheckFixLoopRunsUntilNoErrorIsLeft(t *testing.T) {
	dir := writeLooprails(t, map[string]string{"check-fix.toml": checkFix})
	inDir(t, dir)
	f := loadIn(t, dir, "check-fix.toml")
	var report Report
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: stopFront{}, Output: io.Discard, Report: &report})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	if want := map[string]any{"errors": []any{}, "passes": int64(2)}; !reflect.DeepEqual(report.State, want) {
		t.Errorf("state %v, want %v: two checks, one fix each", report.State, want)
	}
	st, err := rundir.Read(filepath.Join(dir, "run"))
	if err != nil {
		t.Fatal(err)
	}
	if st.State["passes"] != float64(2) {
		t.Errorf("state.json holds the state %v, want passes 2", st.State)
	}
}

func TestAParentReadsItsChildsState(t *testing.T) {
	child := strings.Replace(checkFix, `run = ["test -f fixed-a && test -f fixed-b"]`, `run = ["true"]`, 1)
	dir := writeLooprails(t, map[string]string{"check-fix.toml": child, "release.toml": `[metadata]
spec_version = "0.4.0"
name = "release"

[state.open_errors]
type = "list"
description = "The errors the check-fix run left open."
items = { file = { type = "string" } }

[[step.child]]
kind = "looprail"
description = "Checks and fixes the tree."
looprail = "check-fix.toml"

[[step.tally]]
kind = "shell"
description = "Records each error the child left open."
needs = ["child"]
for_each = "{{ steps.child.outputs.errors }}"
run = ["F={{ each.file }}; printf 'open_errors+={\"file\": \"%s\"}\\n' \"$F\" >> $LOOPRAIL_STATE_UPDATES"]

[[step.passes]]
kind = "shell"
description = "Reads how many checks the child ran."
needs = ["child"]
run = ["N={{ steps.child.outputs.passes }}; test \"$N\" = 1"]
`})
	inDir(t, dir)
	f := loadIn(t, dir, "release.toml")
	var report Report
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: stopFront{}, Output: io.Discard, Report: &report})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	// The child's fixer clears the list, so it hands back no open error,
	// and the parent's own state stays as it started.
	if want := map[string]any{"open_errors": []any{}}; !reflect.DeepEqual(report.State, want) {
		t.Errorf("parent state %v, want %v: the child's state is its own", report.State, want)
	}
}

func TestAChildHandsBackTheStateItEndedWith(t *testing.T) {
	child := `[metadata]
spec_version = "0.4.0"
name = "child"

[state.errors]
type = "list"
description = "The open errors."
items = { file = { type = "string" } }

[[step.check]]
kind = "shell"
description = "Finds two errors."
run = ["echo 'errors=[{\"file\": \"a.go\"}, {\"file\": \"b.go\"}]' >> $LOOPRAIL_STATE_UPDATES"]

[outputs.errors]
description = "The open errors."
from = "{{ state.errors }}"
`
	dir := writeLooprails(t, map[string]string{"child.toml": child, "parent.toml": `[metadata]
spec_version = "0.4.0"
name = "parent"

[state.open_errors]
type = "list"
description = "The errors the child left open."
items = { file = { type = "string" } }

[[step.child]]
kind = "looprail"
description = "Runs the child."
looprail = "child.toml"

[[step.tally]]
kind = "shell"
description = "Records each error the child left open."
needs = ["child"]
for_each = "{{ steps.child.outputs.errors }}"
run = ["F={{ each.file }}; printf 'open_errors+={\"file\": \"%s\"}\\n' \"$F\" >> $LOOPRAIL_STATE_UPDATES"]
`})
	inDir(t, dir)
	f := loadIn(t, dir, "parent.toml")
	var report Report
	code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: Fresh, Front: stopFront{}, Output: io.Discard, Report: &report})
	if err != nil || code != 0 {
		t.Fatalf("exit %d, %v", code, err)
	}
	got, _ := report.State["open_errors"].([]any)
	files := map[any]bool{}
	for _, e := range got {
		files[e.(map[string]any)["file"]] = true
	}
	if len(got) != 2 || !files["a.go"] || !files["b.go"] {
		t.Errorf("parent state %v, want both errors the child left, from items appending at once", report.State)
	}
}

func TestContinueKeepsTheStateAndFreshStartsOver(t *testing.T) {
	dir := writeLooprails(t, map[string]string{"count.toml": `[metadata]
spec_version = "0.4.0"
name = "count"

[state.passes]
type = "int"
description = "How many times a ran."

[[step.a]]
kind = "shell"
description = "Counts."
run = ["P={{ state.passes }}; echo passes=$((P + 1)) >> $LOOPRAIL_STATE_UPDATES"]

[[step.b]]
kind = "shell"
description = "Fails until it may pass, and records what it saw."
needs = ["a"]
run = ["cp $LOOPRAIL_STATE seen.json", "test -f may-pass"]
`})
	inDir(t, dir)
	f := loadIn(t, dir, "count.toml")
	run := func(mode Mode, redo ...string) (int, map[string]any) {
		t.Helper()
		var report Report
		code, err := Run(context.Background(), Config{File: f, Static: map[string]any{}, Dir: filepath.Join(dir, "run"), Mode: mode, Redo: redo, Front: stopFront{}, Output: io.Discard, Report: &report})
		if err != nil {
			t.Fatal(err)
		}
		return code, report.State
	}
	seen := func() string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(dir, "seen.json"))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(b))
	}
	if code, st := run(Fresh); code == 0 || st["passes"] != int64(1) {
		t.Fatalf("first run: exit %d, state %v; want b to fail after a counted 1", code, st)
	}
	if code, st := run(Continue); code == 0 || st["passes"] != int64(1) || seen() != `{"passes":1}` {
		t.Fatalf("continue: exit %d, state %v, b saw %s; want a kept and passes still 1", code, st, seen())
	}
	if code, st := run(Continue, "a"); code == 0 || st["passes"] != int64(2) || seen() != `{"passes":2}` {
		t.Fatalf("continue --redo a: exit %d, state %v, b saw %s; want a to count on from the kept 1", code, st, seen())
	}
	if code, st := run(Fresh); code == 0 || st["passes"] != int64(1) {
		t.Fatalf("fresh: exit %d, state %v; want passes counted from the default again", code, st)
	}
	if err := os.WriteFile(filepath.Join(dir, "may-pass"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if code, st := run(Continue); code != 0 || st["passes"] != int64(1) {
		t.Fatalf("last continue: exit %d, state %v", code, st)
	}
}
