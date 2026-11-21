package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRedoRunsAStepAndWhatFollowsAgain(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	wf := filepath.Join(dir, "wf.toml")
	text := "[metadata]\nspec_version = \"0.1.0\"\nname = \"redo\"\n"
	marker := filepath.Join(dir, "failed-once")
	for _, s := range []struct{ name, needs, then string }{{"a", "", ""}, {"b", `needs = ["a"]`, ""}, {"side", `needs = ["a"]`, ""},
		{"c", `needs = ["b", "side"]`, `, "test -f ` + marker + ` || { touch ` + marker + `; exit 1; }"`}} {
		text += "\n[[step." + s.name + "]]\nkind = \"shell\"\ndescription = \"Logs " + s.name + ".\"\n" + s.needs + "\nrun = [\"echo " + s.name + " >> " + log + "\"" + s.then + "]\n"
	}
	if err := os.WriteFile(wf, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	runDir := filepath.Join(dir, "run")
	run := func(args ...string) (int, string) {
		var out, errb bytes.Buffer
		code := runCmd(t.Context(), append(append([]string{"--std", "--dir", runDir}, args...), wf, "{}"), strings.NewReader(""), &out, &errb)
		return code, errb.String()
	}
	if code, stderr := run(); code != 1 {
		t.Fatalf("first run: exit %d, %s", code, stderr)
	}
	if code, stderr := run("--continue", "--redo", "nope"); code != 2 || !strings.Contains(stderr, `the looprail has no step "nope"`) {
		t.Errorf("unknown step: exit %d, %s", code, stderr)
	}
	code, stderr := run("--continue", "--redo", "b")
	if code != 0 {
		t.Fatalf("redo: exit %d, %s", code, stderr)
	}
	got, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Fields(string(got))
	// side is not downstream of b, so the redo leaves it; c needs it too, so
	// the first run logs it before c fails.
	if len(lines) != 6 || strings.Join(lines[3:], " ") != "c b c" {
		t.Errorf("steps ran %v", lines)
	}
	if !strings.Contains(stderr, "running again (--redo): b, c") {
		t.Errorf("stderr %q", stderr)
	}
	var errb bytes.Buffer
	if _, err := parseRunArgs([]string{"--redo", "b", "wf.toml"}, &errb); err == nil || !strings.Contains(err.Error(), "--redo goes with --continue") {
		t.Errorf("--redo without --continue: %v", err)
	}
}
