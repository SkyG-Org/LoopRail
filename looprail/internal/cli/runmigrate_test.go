package cli

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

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
	if !strings.Contains(out, "updated "+path+" to spec "+spec.Version) || strings.Index(out, "updated ") > strings.Index(out, "Follow the run how") {
		t.Errorf("no update before the mode prompt:\n%s", out)
	}
	if !strings.Contains(readText(t, path), "spec_version = \""+spec.Version+"\"") {
		t.Error("the file was not updated")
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
	if code != 0 || !strings.Contains(readText(t, path), "spec_version = \""+spec.Version+"\"") {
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
		if !strings.Contains(readText(t, p), "spec_version = \""+spec.Version+"\"") {
			t.Errorf("%s was not updated:\n%s", p, readText(t, p))
		}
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
	if !strings.Contains(readText(t, path), "spec_version = \""+spec.Version+"\"") {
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
		if !strings.Contains(readText(t, p), "spec_version = \""+spec.Version+"\"") {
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
	if !strings.Contains(readText(t, main), "spec_version = \""+spec.Version+"\"") {
		t.Errorf("the automatic steps were not written:\n%s", readText(t, main))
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
