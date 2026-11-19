package cli

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
)

func writeRun(t *testing.T, project, name, state string, checkpoint bool) {
	t.Helper()
	dir := filepath.Join(project, ".looprail", "runs", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(state), 0o644); err != nil {
		t.Fatal(err)
	}
	if checkpoint {
		cp := `{"loop":"x","hash":"h","briefs":{},"inputs":{"k":"v"},"saved":"2026-11-09T10:05:00Z","steps":{}}`
		if err := os.WriteFile(filepath.Join(dir, "checkpoint.json"), []byte(cp), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRunsListsNewestFirst(t *testing.T) {
	p := t.TempDir()
	writeRun(t, p, "x-old", `{"loop":"x","started":"2026-11-09T09:00:00Z","exit":0,"steps":[{"name":"a","status":"passed"}]}`, false)
	writeRun(t, p, "x-new", `{"loop":"x","file":"x.toml","started":"2026-11-09T10:00:00Z","exit":1,"steps":[{"name":"a","status":"passed"},{"name":"b","status":"failed"}]}`, true)
	var out, errb bytes.Buffer
	if code := runsCmd(t.Context(), []string{"--dir", p}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	got := out.String()
	if strings.Index(got, "x-new") > strings.Index(got, "x-old") || !strings.Contains(got, "failed (exit 1)") || !strings.Contains(got, "1/2") {
		t.Errorf("list:\n%s", got)
	}
}

func TestRunsSharedRunDir(t *testing.T) {
	shared, project := t.TempDir(), t.TempDir()
	writeRun(t, project, "x-local", `{"loop":"x","started":"2026-11-09T09:00:00Z","steps":[]}`, false)
	t.Setenv(rundir.RunDirEnv, shared)
	dir := filepath.Join(shared, "x-shared")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"loop":"x","started":"2026-11-09T10:00:00Z","steps":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	if code := runsCmd(t.Context(), []string{"--dir", project}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if got := out.String(); !strings.Contains(got, "x-shared") || strings.Contains(got, "x-local") {
		t.Errorf("list:\n%s", got)
	}
}

func TestSharedRunResumesFromAnotherDir(t *testing.T) {
	shared, project, elsewhere := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv(rundir.RunDirEnv, shared)
	writeFile(t, filepath.Join(project, "x.toml"), `
[metadata]
spec_version = "0.1.0"
name = "x"

[[step.check]]
kind = "shell"
description = "Checks."
run = ["test -f ok"]
`)
	t.Chdir(project)
	var errb bytes.Buffer
	if code := Run(t.Context(), []string{"run", "--std", "x.toml"}, strings.NewReader(""), io.Discard, &errb); code == 0 {
		t.Fatalf("the first run passed: %s", errb.String())
	}
	entries, err := os.ReadDir(shared)
	if err != nil || len(entries) != 1 {
		t.Fatalf("shared folder: %v %v", entries, err)
	}
	id := entries[0].Name()
	dir := filepath.Join(shared, id)
	writeFile(t, filepath.Join(project, "ok"), "")

	t.Chdir(elsewhere)
	st, err := rundir.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	if st.Project != project {
		t.Errorf("recorded project %q, want %q", st.Project, project)
	}
	if _, err := loadRecorded(st, projectOf(st, dir, ".")); err != nil {
		t.Errorf("status --web from another folder: %v", err)
	}
	errb.Reset()
	if code := runsCmd(t.Context(), []string{"resume", "--std", id}, strings.NewReader(""), io.Discard, &errb); code != 0 {
		t.Errorf("runs resume from another folder: exit %d: %s", code, errb.String())
	}
}

func TestPickRun(t *testing.T) {
	runs := []runInfo{{Run: "x-aa"}, {Run: "x-bb"}}
	var out bytes.Buffer
	if r, err := pickRun(runs, ".", "x-b", false, strings.NewReader(""), &out); err != nil || r.Run != "x-bb" {
		t.Errorf("prefix: %v %v", r, err)
	}
	if _, err := pickRun(runs, ".", "x-", false, strings.NewReader(""), &out); err == nil {
		t.Error("an ambiguous prefix was accepted")
	}
	if r, err := pickRun(runs, ".", "", false, strings.NewReader("2\n"), &out); err != nil || r.Run != "x-bb" {
		t.Errorf("number: %v %v", r, err)
	}
	if _, err := pickRun(runs, ".", "", true, strings.NewReader("2\n"), &out); err == nil {
		t.Error("--std picked without a name")
	}
}

func TestRunsTableColorKeepsColumnsAligned(t *testing.T) {
	runs := []runInfo{{Run: "x-1", Looprail: "x", State: "passed", Steps: "1/1", Inputs: map[string]any{"a": 1, "b": "two"}}}
	var plain, colored bytes.Buffer
	writeRuns(&plain, runs, ".", false)
	writeRuns(&colored, runs, ".", true)
	strip := regexp.MustCompile("\x1b\\[[0-9;]*m")
	if got := strip.ReplaceAllString(colored.String(), ""); got != plain.String() {
		t.Errorf("colored table differs from plain once stripped:\n%q\n%q", got, plain.String())
	}
	if strings.Contains(plain.String(), "\x1b") || !strings.Contains(colored.String(), "\x1b[32m") {
		t.Error("color on or off is wrong")
	}
}
