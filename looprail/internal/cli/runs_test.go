package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/ui"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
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
	if code := runPath(t.Context(), environ{}, "runs", []string{"--project", p}, strings.NewReader(""), &out, &errb); code != 0 {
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
	if code := runPath(t.Context(), environ{}, "runs", []string{"--dir", project}, strings.NewReader(""), &out, &errb); code != 0 {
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
	if code := resumeWith(t.Context(), []string{"--std", id}, strings.NewReader(""), io.Discard, &errb, runCmd); code != 0 {
		t.Errorf("runs resume from another folder: exit %d: %s", code, errb.String())
	}
}

func TestPickRun(t *testing.T) {
	runs := []runInfo{{Run: "x-aa"}, {Run: "x-bb"}}
	var out bytes.Buffer
	if r, err := pickRun(environ{}, runs, ".", "x-b", false, strings.NewReader(""), &out); err != nil || r.Run != "x-bb" {
		t.Errorf("prefix: %v %v", r, err)
	}
	if _, err := pickRun(environ{}, runs, ".", "x-", false, strings.NewReader(""), &out); err == nil {
		t.Error("an ambiguous prefix was accepted")
	}
	if r, err := pickRun(environ{}, runs, ".", "", false, strings.NewReader("2\n"), &out); err != nil || r.Run != "x-bb" {
		t.Errorf("number: %v %v", r, err)
	}
	if _, err := pickRun(environ{}, runs, ".", "", true, strings.NewReader("2\n"), &out); err == nil {
		t.Error("--std picked without a name")
	}
}

func TestRunsTableColorKeepsColumnsAligned(t *testing.T) {
	runs := []runInfo{{Run: "x-1", Looprail: "x", State: "passed", Steps: "1/1", Inputs: map[string]any{"a": 1, "b": "two"}}}
	var plain, colored bytes.Buffer
	co := &ui.Out{W: &colored, Color: true, Width: 200}
	writeRuns(&ui.Out{W: &plain, Width: 200}, runs, ".")
	writeRuns(co, runs, ".")
	strip := regexp.MustCompile("\x1b\\[[0-9;]*m")
	if got := strip.ReplaceAllString(colored.String(), ""); got != plain.String() {
		t.Errorf("colored table differs from plain once stripped:\n%q\n%q", got, plain.String())
	}
	if strings.Contains(plain.String(), "\x1b") || !strings.Contains(colored.String(), co.Paint(ui.Good, "passed")) {
		t.Error("color on or off is wrong")
	}
	if !strings.Contains(colored.String(), co.Faint("a")+"=1, "+co.Faint("b")+"=two") {
		t.Errorf("input keys are not faint:\n%q", colored.String())
	}
}

func TestRunsTableColumnOrder(t *testing.T) {
	started := time.Date(2025, 3, 4, 5, 6, 0, 0, time.Local)
	runs := []runInfo{{Run: "x-1", Looprail: "x", File: "x.toml", Started: started, State: "passed", Steps: "1/1",
		Resumable: true, Inputs: map[string]any{"a": 1, "b": "two"}}}
	var out bytes.Buffer
	writeRuns(&ui.Out{W: &out, Width: 200}, runs, ".")
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 2 || strings.Join(strings.Fields(lines[0]), " ") != "RUN STARTED LOOPRAIL STATE STEPS CHECKPOINT FILE INPUTS" {
		t.Fatalf("table:\n%s", out.String())
	}
	if got := strings.Join(strings.Fields(lines[1]), " "); got != "x-1 2025-03-04 05:06 x passed 1/1 yes x.toml a=1, b=two" {
		t.Errorf("row: %q", lines[1])
	}

	header, blocks := runsTable(runs, ".", &ui.Out{})
	if got := strings.Fields(header.text()); strings.Join(got, " ") != "RUN STARTED LOOPRAIL STATE STEPS CHECKPOINT FILE INPUTS" {
		t.Errorf("picker header: %q", header.text())
	}
	if len(blocks) != 1 || len(blocks[0]) != 2 {
		t.Fatalf("blocks: %v", blocks)
	}
	first, second := blocks[0][0].text(), blocks[0][1].text()
	if got := strings.Join(strings.Fields(first), " "); got != "x-1 2025-03-04 05:06 x passed 1/1 yes x.toml a=1" {
		t.Errorf("first line: %q", first)
	}
	if col := strings.Index(header.text(), "INPUTS"); strings.Index(first, "a=1") != col || strings.Index(second, "b=two") != col {
		t.Errorf("inputs are not under INPUTS:\n%s\n%s\n%s", header.text(), first, second)
	}
}

// runs in a pipe prints the table plain, and at 60 columns leaves out the
// columns that do not fit, saying so, with no line wider than 60.
func TestRunsTableFitsSixtyColumnsInAPipe(t *testing.T) {
	p := t.TempDir()
	projectRuns(t, p)
	writeRun(t, p, "x-new", `{"loop":"a-looprail-with-a-long-name","file":".agents/looprails/a-looprail-with-a-long-name.toml","inputs":{"ticket":"a ticket with a long title that goes on"},"started":"2026-11-09T10:00:00Z","exit":1,"steps":[{"name":"a","status":"failed"}]}`, true)
	writeRun(t, p, "x-old", `{"loop":"x","started":"2026-11-09T09:00:00Z","exit":0,"steps":[{"name":"a","status":"passed"}]}`, false)
	var out, errb bytes.Buffer
	env := environ{vars: []string{"COLUMNS=60", "FORCE_COLOR=1"}}
	if code := runPath(t.Context(), environ{vars: []string{"COLUMNS=60"}}, "runs", []string{"--project", p}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if strings.Contains(out.String(), "\x1b") {
		t.Errorf("a pipe got an escape:\n%q", out.String())
	}
	if !strings.Contains(out.String(), "hidden at this width: FILE") || !strings.Contains(out.String(), "x-new") {
		t.Errorf("table:\n%s", out.String())
	}
	for _, l := range strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n") {
		if ui.Width(l) > 60 {
			t.Errorf("%d columns: %q", ui.Width(l), l)
		}
	}
	out.Reset()
	if code := runPath(t.Context(), env, "runs", []string{"--project", p}, strings.NewReader(""), &out, &errb); code != 0 || !strings.Contains(out.String(), "\x1b") {
		t.Errorf("FORCE_COLOR: exit %d, table %q", code, out.String())
	}
}

// --dir is the deprecated name of --project on runs and runs resume.
func TestRunsDirIsTheDeprecatedProject(t *testing.T) {
	for _, name := range []string{"runs", "runs resume"} {
		doc, err := helpDocument(name)
		if err != nil || len(doc.Commands) != 1 {
			t.Fatalf("%s: %v %v", name, doc.Commands, err)
		}
		deprecated := map[string]bool{}
		for _, f := range doc.Commands[0].Flags {
			deprecated[f.Name] = f.Deprecated
		}
		if dep, ok := deprecated["--dir"]; !ok || !dep {
			t.Errorf("%s: --dir is not deprecated: %v", name, deprecated)
		}
		if dep, ok := deprecated["--project"]; !ok || dep {
			t.Errorf("%s: --project is missing or deprecated: %v", name, deprecated)
		}
		if strings.Contains(doc.Commands[0].Usage+doc.Commands[0].Example, "--dir") {
			t.Errorf("%s: the usage or the example names --dir", name)
		}
	}
}

// runs resume --detach --json prints the resumed run as one JSON object in
// place of run's id line, and --json without --detach is refused.
func TestRunsResumeDetachJSON(t *testing.T) {
	p, name := resumableRun(t)
	var got []string
	start := func(_ context.Context, a []string, _ io.Reader, stdout, _ io.Writer) int {
		got = a
		io.WriteString(stdout, name+"\n")
		return 0
	}
	var stdout, stderr bytes.Buffer
	if code := resumeWith(t.Context(), []string{"--detach", "--json", "--dir", p, name}, strings.NewReader(""), &stdout, &stderr, start); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	var r resumedRun
	dec := json.NewDecoder(&stdout)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&r); err != nil || r.Run != name || r.Dir != filepath.Join(p, ".looprail", "runs", name) || dec.More() {
		t.Errorf("printed %+v, %v", r, err)
	}
	if !slices.Contains(got, "--detach") || slices.Contains(got, "--json") {
		t.Errorf("run got %q", got)
	}

	got, stdout, stderr = nil, bytes.Buffer{}, bytes.Buffer{}
	if code := resumeWith(t.Context(), []string{"--json", "--project", p, name}, strings.NewReader(""), &stdout, &stderr, start); code != 2 || got != nil {
		t.Errorf("--json without --detach: exit %d, ran %q", code, got)
	}
	if !strings.Contains(stderr.String(), "looprail: --json goes with --detach\nlooprail: usage: looprail runs resume") {
		t.Errorf("stderr %q", stderr.String())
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
		args := []string{"--project", p, name}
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
		if code := resumeWith(t.Context(), []string{"--std", c.flag, "--project", p, name}, strings.NewReader(""), io.Discard, &stderr, start); code != 0 {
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
	if code := resumeWith(t.Context(), []string{"--std", "--project", p}, strings.NewReader(""), io.Discard, &stderr, start); code != 2 || ran {
		t.Errorf("exit %d, ran %v", code, ran)
	}
	if !strings.Contains(stderr.String(), "--std needs the run named") {
		t.Errorf("stderr %q", stderr.String())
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
	args := []string{"--web", "--addr", "127.0.0.1:8123", "--project", p, name}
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

// detachedResumeArgs are the arguments of a runs resume --detach --json of
// a run that passes, which the test waits for the end of.
func detachedResumeArgs(t *testing.T) []string {
	p, name := resumableRun(t)
	dir := filepath.Join(p, ".looprail", "runs", name)
	writeFile(t, filepath.Join(dir, "checkpoint.json"), `{"loop":"x","hash":"h","briefs":{},"inputs":{},"saved":"2026-11-09T10:05:00Z","steps":{}}`)
	t.Cleanup(func() {
		waitfor.WaitFor(t, "the resumed run to end", func() bool { return !rundir.Running(dir) })
	})
	return []string{"runs", "resume", "--detach", "--json", "--force", "--project", p, name}
}

func TestRunsResumeDetachJSONResumesTheRun(t *testing.T) {
	args := detachedResumeArgs(t)
	code, out, errOut := runCLI(t, args...)
	var r resumedRun
	if err := json.Unmarshal([]byte(out), &r); code != 0 || err != nil || r.Run != args[len(args)-1] {
		t.Fatalf("exit %d, %v, stdout %q, stderr %q", code, err, out, errOut)
	}
	waitfor.WaitFor(t, "the run to pass", func() bool {
		st, err := rundir.Read(r.Dir)
		return err == nil && st.Exit != nil && *st.Exit == 0
	})
}

// A cancelled run reads cancelled in the watch, in the status line and in
// looprail runs, as its record says, and not failed for its exit code.
func TestACancelledRunReadsCancelled(t *testing.T) {
	p, home := t.TempDir(), t.TempDir()
	projectRuns(t, p)
	dir := filepath.Join(p, ".looprail", "runs", "wf-1")
	startEvents(t, dir, "wf", "build").done(130, rundir.EndCancelled)
	writeRun(t, p, "wf-1", `{"loop":"wf","started":"2026-11-09T09:00:00Z","finished":"2026-11-09T09:05:00Z","exit":130,"end":"cancelled","steps":[]}`, false)

	w := startWatch(t, dir)
	if got := w.exit(t); got != 1 || !strings.Contains(w.out.String(), "run wf-1  cancelled") {
		t.Errorf("the watch exits %d:\n%s", got, w.out.String())
	}
	runs, err := listRuns(p)
	if err != nil || len(runs) != 1 || runs[0].State != rundir.EndCancelled {
		t.Fatalf("looprail runs lists %+v, %v", runs, err)
	}
	var colored bytes.Buffer
	co := &ui.Out{W: &colored, Color: true, Width: 200}
	writeRuns(co, runs, p)
	if !strings.Contains(colored.String(), co.Paint(ui.Bad, "cancelled")) {
		t.Errorf("a cancelled run is not drawn as bad:\n%q", colored.String())
	}
	got := hookFor(t, map[string]any{"tool_name": "mcp__looprail__get_looprail_status", "tool_input": map[string]any{"run_id": "wf-1"}, "cwd": p}, home)
	if !strings.HasPrefix(got, "⚙ wf wf-1: cancelled, ") {
		t.Errorf("the status line: %q", got)
	}
}
