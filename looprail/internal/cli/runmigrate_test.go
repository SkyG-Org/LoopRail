package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/migrate"
	"github.com/SkyG-Org/Looprail/looprail/internal/telemetry"
)

// lastGuide is the version an updated file declares: that of the last
// migration guide, which may be below the current spec.
var lastGuide = migrate.Migrators()[len(migrate.Migrators())-1].To

// run with no mode flag at a terminal offers to update a file of an older
// major before the mode prompt: u updates it and the prompt follows, and c
// changes nothing and is exit 130.
func TestRunTextOfferComesBeforeTheModePrompt(t *testing.T) {
	noCI(t)
	atTerminal(t)
	path := filepath.Join(t.TempDir(), "hello.toml")
	writeFile(t, path, oldHello)
	code, out, errOut := typed(t, "c\n", "run", path)
	if code != 130 || !strings.Contains(out, "[u] update the files and start the run   [d] show the diff   [c] cancel") || strings.Contains(out, "Follow the run how") {
		t.Errorf("c: exit %d, stderr %q\n%s", code, errOut, out)
	}
	if readText(t, path) != oldHello {
		t.Error("the file changed after c")
	}

	code, out, errOut = typed(t, "u\n", "run", path)
	if code != 2 || !strings.Contains(errOut, "no mode picked: stdin ended") {
		t.Errorf("u: exit %d, stderr %q\n%s", code, errOut, out)
	}
	if !strings.Contains(out, "updated "+path+" to spec "+lastGuide) || strings.Index(out, "updated ") > strings.Index(out, "Follow the run how") {
		t.Errorf("no update before the mode prompt:\n%s", out)
	}
	if !strings.Contains(readText(t, path), "spec_version = \""+lastGuide+"\"") {
		t.Error("the file was not updated")
	}
}

// The text offer of run, which nobody asked for, is not made with CI set,
// as the mode prompt is not; with a step left by hand, u writes what is
// automatic, names each place and is exit 2.
func TestRunTextOfferSkipsCIAndStopsOnAStepByHand(t *testing.T) {
	atTerminal(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "hello.toml")
	writeFile(t, path, oldHello)
	t.Setenv("CI", "1")
	code, out, errOut := typed(t, "u\n", "run", path)
	if code != 2 || strings.Contains(out, "[u] update") || readText(t, path) != oldHello {
		t.Errorf("CI: exit %d, stderr %q\n%s", code, errOut, out)
	}

	noCI(t)
	child, main := filepath.Join(dir, "local.toml"), filepath.Join(dir, "main.toml")
	writeFile(t, child, oldOllama)
	writeFile(t, main, oldRunner(child))
	code, out, errOut = typed(t, "u\n", "run", main)
	for _, want := range []string{"[u] update what is automatic and stop", child + ":10  agents.local.llm[1]", "Change the places left by hand"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if code != 2 || strings.Contains(out, "Follow the run how") {
		t.Errorf("by hand: exit %d, stderr %q\n%s", code, errOut, out)
	}
	if !strings.Contains(readText(t, main), "spec_version = \""+lastGuide+"\"") || !strings.Contains(readText(t, child), `provider = "ollama"`) {
		t.Errorf("the automatic steps were not written, or a step by hand was:\n%s", readText(t, child))
	}
}

// --tui asks for the offer, so it is made with CI set: c changes nothing
// and is exit 130. --tui --migrate updates the file unasked and runs it.
func TestTUIOfferCancelsAndMigrateRuns(t *testing.T) {
	t.Setenv("CI", "1")
	path := filepath.Join(t.TempDir(), "hello.toml")
	writeFile(t, path, oldHello)
	term := newTerminal(t)
	var stderr lockedBuffer
	code := make(chan int, 1)
	go func() {
		code <- runFront(context.Background(), runOptions{path: path, inputs: "{}"}, term.in, term, &stderr, false)
	}()
	// The offer takes keys once its footer names them.
	term.press("c cancel · ? keys", "c")
	if c := exitOf(t, code, term, &stderr); c != 130 {
		t.Errorf("c: exit %d\nterminal: %s\nstderr: %s", c, term.shown(), stderr.String())
	}
	if readText(t, path) != oldHello {
		t.Fatal("the file changed after c")
	}

	term = newTerminal(t)
	var migrateErr lockedBuffer
	code = runAtTerminal(t, context.Background(), runOptions{path: path, inputs: "{}", migrate: true}, term, &migrateErr)
	term.wait("looprail: exit 0")
	if c := exitOf(t, code, term, &migrateErr); c != 0 {
		t.Errorf("--migrate: exit %d\nterminal: %s\nstderr: %s", c, term.shown(), migrateErr.String())
	}
	if !strings.Contains(readText(t, path), "spec_version = \""+lastGuide+"\"") {
		t.Errorf("--migrate did not update the file:\n%s", readText(t, path))
	}
}

// runs resume of a run whose looprail is now of an older major does not
// continue it: it names run --fresh and changes no file. So does run
// --migrate --continue, whose flags do not go together.
func TestContinueAcrossAMajorChangesNothing(t *testing.T) {
	project := t.TempDir()
	t.Setenv(rundir.RunDirEnv, t.TempDir())
	path := filepath.Join(project, "x.toml")
	writeFile(t, path, "[metadata]\nspec_version = \"1.0.0\"\nname = \"x\"\n\n[[step.check]]\nkind = \"shell\"\ndescription = \"Checks.\"\nrun = [\"test -f ok\"]\n")
	t.Chdir(project)
	if code, _, errOut := typed(t, "", "run", "--std", "x.toml"); code == 0 {
		t.Fatalf("the first run passed: %s", errOut)
	}
	writeFile(t, path, oldHello)
	code, _, errOut := typed(t, "", "runs", "resume", "--std", "--force", "x")
	if code != 2 || !strings.Contains(errOut, "looprail run --fresh") || readText(t, path) != oldHello {
		t.Errorf("runs resume: exit %d, stderr %q", code, errOut)
	}

	code, _, errOut = typed(t, "", "run", "--std", "--migrate", "--continue", "x.toml")
	if code != 2 || !strings.Contains(errOut, "--migrate does not go with --continue") || readText(t, path) != oldHello {
		t.Errorf("run --migrate --continue: exit %d, stderr %q", code, errOut)
	}
}

// A run nobody is asked in leaves the file's bytes as they are, and its
// error names looprail migrate; one that continues names run --fresh.
func TestRunWithNoOneToAskRewritesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hello.toml")
	writeFile(t, path, oldHello)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--std"}, "looprail migrate --write"},
		{[]string{"--detach"}, "looprail migrate --write"},
		{[]string{"--web", "--yes"}, "looprail migrate --write"},
		{[]string{"--web"}, "looprail migrate --write"},
		{[]string{"--std", "--unattended"}, "looprail migrate --write"},
		{nil, "looprail migrate --write"},
		{[]string{"--std", "--continue"}, "looprail run --fresh"},
	} {
		args := slices.Concat([]string{"run", "--dir", filepath.Join(t.TempDir(), "run")}, c.args, []string{path, "{}"})
		code, _, errOut := typed(t, "u\n", args...)
		if code != 2 || !strings.Contains(errOut, c.want) {
			t.Errorf("%v: exit %d, stderr %q", c.args, code, errOut)
		}
		if readText(t, path) != oldHello {
			t.Fatalf("%v rewrote the file", c.args)
		}
	}
}

// --migrate updates unasked and runs, and writes nothing when a step is
// left by hand.
func TestRunMigrateUpdatesUnasked(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hello.toml")
	writeFile(t, path, oldHello)
	code, _, errOut := typed(t, "", "run", "--std", "--migrate", "--dir", filepath.Join(dir, "run"), path, "{}")
	if code != 0 || !strings.Contains(readText(t, path), "spec_version = \""+lastGuide+"\"") {
		t.Errorf("exit %d, stderr %q\n%s", code, errOut, readText(t, path))
	}

	child, main := filepath.Join(dir, "local.toml"), filepath.Join(dir, "main.toml")
	writeFile(t, child, oldOllama)
	writeFile(t, main, oldRunner(child))
	code, _, errOut = typed(t, "", "run", "--std", "--migrate", "--dir", filepath.Join(dir, "run2"), main, "{}")
	if code != 2 || !strings.Contains(errOut, "left by hand") || !strings.Contains(errOut, "agents.local.llm[1]") {
		t.Errorf("by hand: exit %d, stderr %q", code, errOut)
	}
	if readText(t, child) != oldOllama || readText(t, main) != oldRunner(child) {
		t.Error("a file was written with a step left by hand")
	}
}

// run --web with a person there opens the page on a file of an older
// major, with the offer: update rewrites it and the file it runs, and the
// run starts after the confirmation.
func TestWebOfferUpdatesAndStarts(t *testing.T) {
	atTerminal(t)
	dir := t.TempDir()
	child, main := filepath.Join(dir, "hello.toml"), filepath.Join(dir, "main.toml")
	writeFile(t, child, oldHello)
	writeFile(t, main, oldRunner(child))
	r := startWebAsking(t, context.Background(), webHooks{}, false, "--dir", filepath.Join(dir, "run"), main, "{}")
	ev := follow(t, r.url)
	ev.findRequest(t, "migrate")
	if code, body := r.post(map[string]any{"id": "migrate", "migrate": map[string]any{"update": true}}); code != http.StatusOK {
		t.Fatalf("update: %d %v", code, body)
	}
	ev.findRequest(t, "confirm")
	if code, body := r.post(map[string]any{"id": "confirm", "confirm": map[string]any{"start": true}}); code != http.StatusOK {
		t.Fatalf("confirm: %d %v", code, body)
	}
	if res := r.exit(); res.code != 0 {
		t.Fatalf("exit %d: %s", res.code, res.stderr)
	}
	for _, p := range []string{child, main} {
		if !strings.Contains(readText(t, p), "spec_version = \""+lastGuide+"\"") {
			t.Errorf("%s was not updated:\n%s", p, readText(t, p))
		}
	}
}

// run --web asks for the offer, so it is made with CI set; with a step left
// by hand, update writes what is automatic, and the run ends with exit 2,
// naming each place.
func TestWebOfferStopsOnAStepByHand(t *testing.T) {
	t.Setenv("CI", "1")
	atTerminal(t)
	dir := t.TempDir()
	child, main := filepath.Join(dir, "local.toml"), filepath.Join(dir, "main.toml")
	writeFile(t, child, oldOllama)
	writeFile(t, main, oldRunner(child))
	r := startWebAsking(t, context.Background(), webHooks{}, false, "--dir", filepath.Join(dir, "run"), main, "{}")
	follow(t, r.url).findRequest(t, "migrate")
	r.post(map[string]any{"id": "migrate", "migrate": map[string]any{"update": true}})
	if res := r.exit(); res.code != 2 || !strings.Contains(res.stderr, "left by hand") || !strings.Contains(res.stderr, "agents.local.llm[1]") {
		t.Errorf("exit %d, stderr %q", res.code, res.stderr)
	}
	if !strings.Contains(readText(t, main), "spec_version = \""+lastGuide+"\"") || !strings.Contains(readText(t, child), `provider = "ollama"`) {
		t.Errorf("the automatic steps were not written, or a step by hand was:\n%s", readText(t, child))
	}
}

// run --web --migrate with a step left by hand opens no page: it writes
// nothing and is exit 2, naming each place, as run --migrate is.
func TestWebMigrateByHandOpensNoPage(t *testing.T) {
	dir := t.TempDir()
	child, main := filepath.Join(dir, "local.toml"), filepath.Join(dir, "main.toml")
	writeFile(t, child, oldOllama)
	writeFile(t, main, oldRunner(child))
	opts, err := parseRunArgs([]string{"--web", "--migrate", "--dir", filepath.Join(dir, "run"), main, "{}"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	opened := false
	h := webHooks{open: func(string) error { opened = true; return nil }, serving: func(string) { opened = true }}
	var stderr lockedBuffer
	code := runWeb(context.Background(), opts, strings.NewReader(""), &stderr, h)
	if code != 2 || opened || !strings.Contains(stderr.String(), "left by hand") || !strings.Contains(stderr.String(), "agents.local.llm[1]") {
		t.Errorf("exit %d, page opened %v, stderr %q", code, opened, stderr.String())
	}
	if readText(t, child) != oldOllama || readText(t, main) != oldRunner(child) {
		t.Error("a file was written with a step left by hand")
	}
}

// run --web --migrate on a file of an older major opens the page, updates
// the file unasked, and starts the run after the confirmation.
func TestWebMigrateUpdatesUnaskedAndStarts(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "hello.toml")
	writeFile(t, path, oldHello)
	r := startWebAsking(t, context.Background(), webHooks{}, false, "--migrate", "--dir", filepath.Join(dir, "run"), path, "{}")
	ev := follow(t, r.url)
	ev.findRequest(t, "confirm")
	if code, body := r.post(map[string]any{"id": "confirm", "confirm": map[string]any{"start": true}}); code != http.StatusOK {
		t.Fatalf("confirm: %d %v", code, body)
	}
	if res := r.exit(); res.code != 0 {
		t.Fatalf("exit %d: %s", res.code, res.stderr)
	}
	if !strings.Contains(readText(t, path), "spec_version = \""+lastGuide+"\"") {
		t.Errorf("the file was not updated:\n%s", readText(t, path))
	}
}

// run --std --offer-migrate sends the migrate event before any step: update
// writes every file and the same run goes on, false cancels it with exit
// 130, and a step left by hand writes the automatic steps and ends it with
// exit 2, naming each place.
func TestStdOfferMigrate(t *testing.T) {
	// offered starts the run on path, checks its first event is the offer
	// of n files, and answers it with update.
	offered := func(path string, n int, update bool) *session {
		s := start(t, nil, "run", "--std", "--offer-migrate", "--dir", filepath.Join(t.TempDir(), "run"), path, "{}")
		ev := s.next()
		if files, _ := ev["files"].([]any); ev["event"] != "migrate" || len(files) != n {
			t.Fatalf("the first event is not the offer of %d files: %v", n, ev)
		}
		s.send(fmt.Sprintf(`{"migrate": {"update": %t}}`, update))
		return s
	}
	// ended reads every event left, and gives the exit code.
	ended := func(s *session) int {
		for range s.events {
		}
		return <-s.code
	}
	dir := t.TempDir()
	child, main := filepath.Join(dir, "hello.toml"), filepath.Join(dir, "main.toml")
	writeFile(t, child, oldHello)
	writeFile(t, main, oldRunner(child))

	if code := ended(offered(main, 2, false)); code != 130 {
		t.Errorf("false: exit %d", code)
	}
	if readText(t, child) != oldHello || readText(t, main) != oldRunner(child) {
		t.Fatal("a file changed after update false")
	}

	s := offered(main, 2, true)
	if code := s.exit(); code != 0 || s.steps()["code"] != "passed" {
		t.Errorf("true: exit %d, steps %v\n%s", code, s.steps(), s.stderr)
	}
	for _, p := range []string{child, main} {
		if !strings.Contains(readText(t, p), "spec_version = \""+lastGuide+"\"") {
			t.Errorf("%s was not updated:\n%s", p, readText(t, p))
		}
	}

	child, main = filepath.Join(dir, "local.toml"), filepath.Join(dir, "by-hand.toml")
	writeFile(t, child, oldOllama)
	writeFile(t, main, oldRunner(child))
	s = offered(main, 2, true)
	if code := ended(s); code != 2 || !strings.Contains(s.stderr.String(), "left by hand") || !strings.Contains(s.stderr.String(), "agents.local.llm[1]") {
		t.Errorf("by hand: exit %d, stderr %q", code, s.stderr)
	}
	if !strings.Contains(readText(t, main), "spec_version = \""+lastGuide+"\"") {
		t.Errorf("the automatic steps were not written:\n%s", readText(t, main))
	}
}

// run --std --offer-migrate offers nothing when nobody can answer: in a run
// an MCP server started, whose stdin no person reads, nor for a looprail on
// stdin, which cannot be rewritten. Each fails as a run with nobody to ask
// does, with no migrate event, and the file keeps its bytes.
func TestStdOfferMigrateWithNobodyToAsk(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hello.toml")
	writeFile(t, path, oldHello)
	for _, c := range []struct {
		name, stdin, path, want string
		mcp                     bool
	}{
		{"an MCP server's run", "", path, "looprail migrate --write", true},
		{"a looprail on stdin", oldHello, "-", "the looprail on stdin cannot be rewritten", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if c.mcp {
				t.Setenv(telemetry.EnvVia, string(telemetry.ViaMCP))
			}
			code, out, errOut := typed(t, c.stdin, "run", "--std", "--offer-migrate", "--dir", filepath.Join(t.TempDir(), "run"), c.path, "{}")
			if code != 2 || !strings.Contains(errOut, c.want) {
				t.Errorf("exit %d, stderr %q", code, errOut)
			}
			for line := range strings.Lines(out) {
				var ev map[string]any
				if json.Unmarshal([]byte(line), &ev) == nil && ev["event"] == "migrate" {
					t.Errorf("the run offered to update: %s", line)
				}
			}
			if readText(t, path) != oldHello {
				t.Fatal("the file was rewritten")
			}
		})
	}
}

// --offer-migrate goes with --std alone, and not with a flag with which the
// run never asks.
func TestOfferMigrateConflicts(t *testing.T) {
	for _, c := range []struct {
		args []string
		want string
	}{
		{nil, "goes with --std"},
		{[]string{"--web"}, "goes with --std"},
		{[]string{"--tui"}, "goes with --std"},
		{[]string{"--detach"}, "goes with --std"},
		{[]string{"--std", "--migrate"}, "not go with --migrate"},
		{[]string{"--std", "--yes"}, "not go with --yes"},
		{[]string{"--std", "--unattended"}, "not go with --unattended"},
		{[]string{"--std", "--continue"}, "not go with --continue"},
	} {
		_, err := parseRunArgs(append(c.args, "--offer-migrate", "x.toml"), io.Discard)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: %v", c.args, err)
		}
	}
}
