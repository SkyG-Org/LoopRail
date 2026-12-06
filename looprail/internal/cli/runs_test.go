package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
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

// projectRuns makes the project's own runs folder the one listRuns reads, in
// place of the shared folder TestMain sets.
func projectRuns(t *testing.T, project string) {
	t.Helper()
	t.Setenv(rundir.RunDirEnv, filepath.Join(project, ".looprail", "runs"))
}

func TestRunsListsNewestFirst(t *testing.T) {
	p := t.TempDir()
	projectRuns(t, p)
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
spec_version = "1.0.0"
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
	if !strings.Contains(colored.String(), blue+"a"+reset+"=1") || !strings.Contains(colored.String(), blue+"b"+reset+"=two") {
		t.Errorf("input keys are not colored:\n%q", colored.String())
	}
}

func TestRunsTableColumnOrder(t *testing.T) {
	started := time.Date(2025, 3, 4, 5, 6, 0, 0, time.Local)
	runs := []runInfo{{Run: "x-1", Looprail: "x", File: "x.toml", Started: started, State: "passed", Steps: "1/1",
		Resumable: true, Inputs: map[string]any{"a": 1, "b": "two"}}}
	header, blocks := runsTable(runs, ".", false)
	if got := strings.Fields(header); strings.Join(got, " ") != "RUN STARTED LOOPRAIL STATE STEPS CHECKPOINT FILE INPUTS" {
		t.Errorf("header: %q", header)
	}
	if len(blocks) != 1 || len(blocks[0]) != 2 {
		t.Fatalf("blocks: %q", blocks)
	}
	if got := strings.Join(strings.Fields(blocks[0][0]), " "); got != "x-1 2025-03-04 05:06 x passed 1/1 yes x.toml a=1" {
		t.Errorf("first line: %q", blocks[0][0])
	}
	if col := strings.Index(header, "INPUTS"); strings.Index(blocks[0][0], "a=1") != col || strings.Index(blocks[0][1], "b=two") != col {
		t.Errorf("inputs are not under INPUTS:\n%s\n%s", header, strings.Join(blocks[0], "\n"))
	}
}

// A paused run shows as paused while a process holds it, and as unfinished
// once none does.
func TestRunsShowAPausedRun(t *testing.T) {
	p := t.TempDir()
	projectRuns(t, p)
	writeRun(t, p, "x-1", `{"loop":"x","started":"2026-11-09T09:00:00Z","pause":"paused","steps":[]}`, false)
	dir := filepath.Join(p, ".looprail", "runs", "x-1")
	lock, err := rundir.Hold(dir, rundir.RunLock)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := listRuns(p)
	if err != nil || len(runs) != 1 || runs[0].State != "paused" {
		t.Fatalf("a held paused run lists as %+v, %v", runs, err)
	}
	lock.Close()
	if runs, err = listRuns(p); err != nil || len(runs) != 1 || runs[0].State != "unfinished" {
		t.Errorf("a paused run nobody holds lists as %+v, %v", runs, err)
	}
}

// runs resume passes --unattended on to run, which hands it to the runner,
// and leaves it out when it was not given.
func TestRunsResumePassesUnattended(t *testing.T) {
	for _, given := range []bool{false, true} {
		p, name := resumableRun(t)
		args := []string{"--dir", p, name}
		if given {
			args = append([]string{"--unattended"}, args...)
		}
		var got []string
		start := func(_ context.Context, a []string, _ io.Reader, _, _ io.Writer) int {
			got = a
			return 0
		}
		var stderr bytes.Buffer
		if code := resumeWith(t.Context(), args, strings.NewReader(""), io.Discard, &stderr, start); code != 0 {
			t.Fatalf("exit %d: %s", code, stderr.String())
		}
		opts, err := parseRunArgs(got, io.Discard)
		if err != nil || opts.run().Unattended != given {
			t.Errorf("--unattended %v: run %q is unattended %v, %v", given, got, opts.unattended, err)
		}
	}
}

// runs resume --std passes --stop-with-parent on to run with its grace, the
// default one for the flag alone, and refuses it without --std.
func TestRunsResumePassesStopWithParent(t *testing.T) {
	for _, c := range []struct {
		flag string
		want time.Duration
	}{{"--stop-with-parent", defaultGrace}, {"--stop-with-parent=30s", 30 * time.Second}} {
		p, name := resumableRun(t)
		var got []string
		start := func(_ context.Context, a []string, _ io.Reader, _, _ io.Writer) int {
			got = a
			return 0
		}
		var stderr bytes.Buffer
		if code := resumeWith(t.Context(), []string{"--std", c.flag, "--dir", p, name}, strings.NewReader(""), io.Discard, &stderr, start); code != 0 {
			t.Fatalf("%s: exit %d: %s", c.flag, code, stderr.String())
		}
		opts, err := parseRunArgs(got, io.Discard)
		if err != nil || !opts.std || opts.run().KillAfter != c.want {
			t.Errorf("%s: run %q kills after %s, %v; want %s", c.flag, got, opts.stopWithParent, err, c.want)
		}
	}
	p, name := resumableRun(t)
	var stderr bytes.Buffer
	ran := false
	start := func(context.Context, []string, io.Reader, io.Writer, io.Writer) int { ran = true; return 0 }
	if code := resumeWith(t.Context(), []string{"--tui", "--stop-with-parent", "--dir", p, name}, strings.NewReader(""), io.Discard, &stderr, start); code != 2 || ran || !strings.Contains(stderr.String(), "--stop-with-parent goes with --std") {
		t.Errorf("--stop-with-parent without --std: exit %d, ran %v, stderr %q", code, ran, stderr.String())
	}
}

// runs resume --std with no run named refuses, even when a run could be
// resumed, as its help says.
func TestRunsResumeStdNeedsTheRun(t *testing.T) {
	p, _ := resumableRun(t)
	ran := false
	start := func(context.Context, []string, io.Reader, io.Writer, io.Writer) int { ran = true; return 0 }
	var stderr bytes.Buffer
	if code := resumeWith(t.Context(), []string{"--std", "--dir", p}, strings.NewReader(""), io.Discard, &stderr, start); code != 2 || ran {
		t.Errorf("exit %d, ran %v", code, ran)
	}
	if !strings.Contains(stderr.String(), "--std needs the run named") {
		t.Errorf("stderr %q", stderr.String())
	}
}

// The usage line runs prints on bad arguments shows the same runs resume
// flags as the runs resume usage line.
func TestRunsUsageShowsTheResumeUsage(t *testing.T) {
	var runs, resume bytes.Buffer
	if code := runsCmd(t.Context(), []string{"extra"}, strings.NewReader(""), io.Discard, &runs); code != 2 {
		t.Fatalf("runs extra: exit %d", code)
	}
	if code := runsCmd(t.Context(), []string{"resume", "a", "b"}, strings.NewReader(""), io.Discard, &resume); code != 2 {
		t.Fatalf("runs resume a b: exit %d", code)
	}
	_, want, _ := strings.Cut(strings.TrimSpace(resume.String()), "usage: ")
	if want == "" || !strings.HasSuffix(strings.TrimSpace(runs.String()), "| "+want) {
		t.Errorf("runs usage %q does not end with the resume usage %q", runs.String(), want)
	}
	for _, flag := range []string{"--web", "--web2", "--tui", "--std", "--detach", "--unattended", "--addr"} {
		if !strings.Contains(runs.String(), flag) {
			t.Errorf("runs usage lacks %s: %q", flag, runs.String())
		}
	}
}

func TestRunsResumePassesAddrWithWeb(t *testing.T) {
	p, name := resumableRun(t)
	var got []string
	start := func(_ context.Context, a []string, _ io.Reader, _, _ io.Writer) int {
		got = a
		return 0
	}
	var stderr bytes.Buffer
	args := []string{"--web", "--addr", "127.0.0.1:8123", "--dir", p, name}
	if code := resumeWith(t.Context(), args, strings.NewReader(""), io.Discard, &stderr, start); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	opts, err := parseRunArgs(got, io.Discard)
	if err != nil || !opts.web || opts.addr != "127.0.0.1:8123" {
		t.Errorf("run %q serves the web on %q, %v", got, opts.addr, err)
	}

	got, stderr = nil, bytes.Buffer{}
	if code := resumeWith(t.Context(), []string{"--addr", "127.0.0.1:8123", "--dir", p, name}, strings.NewReader(""), io.Discard, &stderr, start); code != 2 || got != nil {
		t.Errorf("--addr without --web: exit %d, ran %q", code, got)
	}
	if !strings.Contains(stderr.String(), "--addr goes with --web") {
		t.Errorf("stderr %q", stderr.String())
	}
}
