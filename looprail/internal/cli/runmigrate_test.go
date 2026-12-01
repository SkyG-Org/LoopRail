package cli

import (
	"context"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
	if !strings.Contains(out, "updated "+path+" to spec 1.0.0") || strings.Index(out, "updated ") > strings.Index(out, "Follow the run how") {
		t.Errorf("no update before the mode prompt:\n%s", out)
	}
	if !strings.Contains(readText(t, path), `spec_version = "1.0.0"`) {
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
	if code != 0 || !strings.Contains(readText(t, path), `spec_version = "1.0.0"`) {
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
		if !strings.Contains(readText(t, p), `spec_version = "1.0.0"`) {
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
	if !strings.Contains(readText(t, path), `spec_version = "1.0.0"`) {
		t.Errorf("the file was not updated:\n%s", readText(t, path))
	}
}
