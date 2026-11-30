package cli

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
)

// confirmLooprail has an input with a default, one with none, a cap of its
// own on the shell steps and a shell step that says what it was given.
const confirmLooprail = `
[metadata]
spec_version = "1.0.0"
name = "confirm"

[inputs.static]
count = { description = "How many.", schema = { type = "integer", minimum = 1 }, default = 2 }
slug = { description = "A name.", schema = { type = "string" } }

[limits.shell]
max_parallel = 4

[[step.write]]
kind = "shell"
description = "Writes."
run = ["echo wrote-{{ inputs.count }}-{{ inputs.slug }}"]
`

// confirmPage is the confirmation a page of run --web shows.
func confirmPage(t *testing.T, r *webRun) (*pageEvents, map[string]any) {
	t.Helper()
	ev := follow(t, r.url)
	return ev, ev.findRequest(t, "confirm")
}

// A new run on the web page waits for its confirmation before any step: the
// page shows every input, limit and kind limit as resolved, a wrong value is
// refused beside its field, and the run takes what was confirmed.
func TestWebConfirmationHoldsTheRunUntilItIsConfirmed(t *testing.T) {
	wf := writeLooprail(t, confirmLooprail)
	dir := filepath.Join(t.TempDir(), "run")
	r := startWebAsking(t, context.Background(), webHooks{}, false, "--dir", dir, "--limit", "shell=3", wf, `{"slug":"fix"}`)
	ev, req := confirmPage(t, r)
	cf, _ := req["confirm"].(map[string]any)
	inputs, _ := cf["inputs"].([]any)
	if len(inputs) != 2 || cf["file"] != wf {
		t.Fatalf("the confirmation %v", cf)
	}
	count, slug := inputs[0].(map[string]any), inputs[1].(map[string]any)
	if count["name"] != "count" || count["value"] != "2" || count["source"] != "default" || slug["value"] != "fix" || slug["source"] != "given" {
		t.Errorf("the inputs %v", inputs)
	}
	limits, _ := cf["limits"].([]any)
	if len(limits) != 1 || limits[0].(map[string]any)["key"] != "shell" || limits[0].(map[string]any)["max"] != 3.0 || limits[0].(map[string]any)["source"] != "flag" {
		t.Errorf("the limits %v", limits)
	}
	if kinds, _ := cf["kinds"].([]any); len(kinds) != 4 {
		t.Errorf("the kind limits %v", kinds)
	}
	// Nothing ran while the run waits.
	for _, m := range ev.all() {
		if s, _ := m["step"].(map[string]any); s != nil && s["status"] != "pending" {
			t.Fatalf("a step moved before the confirmation: %v", m)
		}
		if run, _ := m["run"].(map[string]any); run != nil && run["state"] == "done" {
			t.Fatalf("the run ended before the confirmation: %v", m)
		}
	}
	// A wrong value is refused beside its field, and the run goes on waiting.
	code, body := r.post(map[string]any{"id": "confirm", "confirm": map[string]any{"start": true, "inputs": map[string]string{"count": "0", "slug": "fix"}}})
	if code != http.StatusUnprocessableEntity || !strings.Contains(strings.ToLower(textOf(body)), "count") {
		t.Fatalf("a count of 0: %d %v", code, body)
	}
	code, body = r.post(map[string]any{"id": "confirm", "confirm": map[string]any{"start": true, "inputs": map[string]string{"count": "3", "slug": "fix"},
		"limits": map[string]string{"shell": "0"}}})
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("a limit of 0: %d %v", code, body)
	}
	code, body = r.post(map[string]any{"id": "confirm", "confirm": map[string]any{"start": true, "inputs": map[string]string{"count": "3", "slug": "fix"},
		"limits": map[string]string{"shell": "2"}}})
	if code != http.StatusOK {
		t.Fatalf("a confirmed run: %d %v", code, body)
	}
	if res := r.exit(); res.code != 0 {
		t.Fatalf("exit %d: %s", res.code, res.stderr)
	}
	b, err := os.ReadFile(filepath.Join(dir, rundir.EventsFile))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "wrote-3-fix") && !strings.Contains(string(b), `"count":3`) {
		t.Errorf("the run did not use the confirmed count:\n%s", b)
	}
}

// Cancel ends the run with exit 130 before any step, and leaves nothing
// running.
func TestWebConfirmationCancelRunsNothing(t *testing.T) {
	wf := writeLooprail(t, confirmLooprail)
	dir := filepath.Join(t.TempDir(), "run")
	r := startWebAsking(t, context.Background(), webHooks{}, false, "--dir", dir, wf, `{"slug":"fix"}`)
	confirmPage(t, r)
	code, body := r.post(map[string]any{"id": "confirm", "confirm": map[string]any{"start": false}})
	if code != http.StatusOK {
		t.Fatalf("cancel: %d %v", code, body)
	}
	res := r.exit()
	if res.code != 130 || !strings.Contains(res.stderr, "cancelled at the confirmation") {
		t.Errorf("exit %d: %s", res.code, res.stderr)
	}
}

// --yes skips the confirmation, and --std never shows one.
func TestYesAndStdSkipTheConfirmation(t *testing.T) {
	wf := writeLooprail(t, confirmLooprail)
	r := startWebAsking(t, context.Background(), webHooks{}, true, "--dir", filepath.Join(t.TempDir(), "run"), wf, `{"slug":"fix"}`)
	if res := r.exit(); res.code != 0 {
		t.Fatalf("run --web --yes: exit %d: %s", res.code, res.stderr)
	}
	opts, err := parseRunArgs([]string{"--web", "--yes", wf}, nil)
	if err != nil || opts.confirms() {
		t.Errorf("--yes: %v, confirms %v", err, opts.confirms())
	}
	for _, args := range [][]string{{"--web", wf}, {"--tui", wf}} {
		if opts, err := parseRunArgs(args, nil); err != nil || !opts.confirms() {
			t.Errorf("%v: %v, confirms %v", args, err, opts.confirms())
		}
	}
	if opts, err := parseRunArgs([]string{"--web", "--continue", wf}, nil); err != nil || opts.confirms() {
		t.Errorf("--continue: %v, confirms %v", err, opts.confirms())
	}
	if opts.run().Confirm {
		t.Error("the runner is told to confirm for --yes")
	}
	s := start(t, nil, "run", "--std", "--dir", filepath.Join(t.TempDir(), "run"), wf, `{"slug":"fix"}`)
	if code := s.exit(); code != 0 {
		t.Fatalf("run --std: exit %d", code)
	}
	for _, ev := range s.seen {
		if ev["event"] == "confirm" {
			t.Errorf("--std sent a confirm event: %v", ev)
		}
	}
}

func textOf(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}
