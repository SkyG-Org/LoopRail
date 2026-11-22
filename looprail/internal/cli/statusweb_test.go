package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/logs"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
)

// writeStatusLooprail writes a looprail with a shell step that exits code
// and a looprail step, with the child beside it.
func writeStatusLooprail(t *testing.T, code int) string {
	t.Helper()
	dir := t.TempDir()
	child := filepath.Join(dir, "child.toml")
	writeFile(t, child, webChildLooprail)
	wf := filepath.Join(dir, "wf.toml")
	writeFile(t, wf, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "status-web"

[[step.checks]]
kind = "looprail"
description = "Runs checks."
looprail = %q

[[step.build]]
kind = "shell"
description = "Builds."
needs = ["checks"]
run = ["exit %d"]
`, relative(t, child), code))
	return wf
}

type statusWebRun struct {
	url    string
	code   chan int
	stderr *lockedBuffer
	cancel context.CancelFunc
}

// startStatusWeb runs status with flag, --web or --web2, and args, with no
// browser. When hold is set, the page waits to be fed until the test closes
// it, so a page can connect before a finished run is replayed and the page
// ends.
func startStatusWeb(t *testing.T, hold chan struct{}, flag string, args ...string) *statusWebRun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	r := &statusWebRun{code: make(chan int, 1), stderr: &lockedBuffer{}, cancel: cancel}
	urls := make(chan string, 1)
	go func() {
		r.code <- statusWith(ctx, append([]string{flag}, args...), io.Discard, r.stderr, 5*time.Millisecond, webHooks{
			open: func(string) error { return errors.New("no browser here") },
			serving: func(u string) {
				urls <- u
				if hold != nil {
					<-hold
				}
			},
		})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-r.code:
		case <-time.After(time.Minute):
			t.Error("status --web did not stop")
		}
	})
	select {
	case r.url = <-urls:
	case code := <-r.code:
		t.Fatalf("status --web ended before serving: exit %d, stderr %s", code, r.stderr.String())
	case <-time.After(30 * time.Second):
		t.Fatal("status --web never served the page")
	}
	return r
}

func (r *statusWebRun) exit(t *testing.T) int {
	t.Helper()
	select {
	case code := <-r.code:
		r.code <- code
		return code
	case <-time.After(time.Minute):
		t.Fatalf("status --web did not exit; stderr:\n%s", r.stderr.String())
		return 0
	}
}

func TestStatusWebFollowsAFinishedRun(t *testing.T) {
	for _, flag := range []string{"--web", "--web2"} {
		t.Run(flag, func(t *testing.T) { followAFinishedRun(t, flag) })
	}
}

func followAFinishedRun(t *testing.T, flag string) {
	for _, tc := range []struct {
		name       string
		code, want int
	}{{"passed", 0, 0}, {"failed", 3, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			wf := writeStatusLooprail(t, tc.code)
			dir := filepath.Join(t.TempDir(), "run")
			var stderr bytes.Buffer
			if code := Run(context.Background(), []string{"run", "--std", "--dir", dir, wf}, strings.NewReader(""), io.Discard, &stderr); code != tc.want {
				t.Fatalf("run exit %d, want %d: %s", code, tc.want, stderr.String())
			}
			hold := make(chan struct{})
			r := startStatusWeb(t, hold, flag, dir)
			page := follow(t, r.url)
			snap := page.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
			close(hold)
			if got := r.exit(t); got != tc.want {
				t.Fatalf("exit %d, want %d; stderr:\n%s", got, tc.want, r.stderr.String())
			}
			build := engine.Passed
			if tc.code != 0 {
				build = engine.Failed
			}
			steps := snapshotSteps(snap)
			if steps["build"]["status"] != build || steps["checks"]["status"] != engine.Passed {
				t.Errorf("the snapshot's steps %v", steps)
			}
			if probe := steps["checks/probe"]; probe["status"] != engine.Passed || probe["path"] != "checks/probe" || probe["kind"] != "shell" {
				t.Errorf("the looprail step's step %v", probe)
			}
			done := page.find(t, "the run's end", runIsDone)["run"].(map[string]any)
			if done["exit"] != float64(tc.want) {
				t.Errorf("the page's end %v, want exit %d", done, tc.want)
			}
		})
	}
}

// snapshotSteps are the steps of a snapshot by name.
func snapshotSteps(snap map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	steps, _ := snap["steps"].([]any)
	for _, s := range steps {
		s := s.(map[string]any)
		out[fmt.Sprint(s["name"])] = s
	}
	return out
}

// statusRecord is a record a test writes as a run in progress would.
type statusRecord struct {
	rec   *rundir.Record
	steps []engine.StepState
}

// set records name's change to status, with the step states after it.
func (r *statusRecord) set(name, status string, outputs map[string]any) {
	for i := range r.steps {
		if r.steps[i].Name == name {
			r.steps[i].Status = status
			r.steps[i].Outputs = outputs
		}
	}
	r.rec.Changed(engine.Event{Step: name, Status: status}, append([]engine.StepState(nil), r.steps...))
}

func openRecord(t *testing.T, dir string, st rundir.State) *statusRecord {
	t.Helper()
	rec, err := rundir.Open(dir, st, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rec.Finish(0, rundir.EndPassed) })
	return &statusRecord{rec: rec, steps: st.Steps}
}

// openStatusRun starts a record of the looprail writeStatusLooprail writes,
// and of its looprail step's run, as a run in progress writes them.
func openStatusRun(t *testing.T) (parent, child *statusRecord, dir string) {
	t.Helper()
	wf := writeStatusLooprail(t, 0)
	dir = filepath.Join(t.TempDir(), "run")
	parent = openRecord(t, dir, rundir.State{Looprail: "status-web", File: wf, Started: time.Now().UTC(),
		Steps: []engine.StepState{{Name: "checks", Kind: "looprail", Status: engine.Pending}, {Name: "build", Kind: "shell", Status: engine.Pending}}})
	child = openRecord(t, filepath.Join(dir, "steps", "checks", "1", "run"), rundir.State{Looprail: "web-child", Started: time.Now().UTC(),
		Steps: []engine.StepState{{Name: "probe", Kind: "shell", Status: engine.Pending}}})
	return parent, child, dir
}

func liveIs(name, text string) func(map[string]any) bool {
	return func(m map[string]any) bool {
		l, _ := m["line"].(map[string]any)
		return m["type"] == "live" && m["name"] == name && strings.Contains(fmt.Sprint(l["text"]), text)
	}
}

func TestStatusWebFollowsARunToItsEnd(t *testing.T) {
	for _, flag := range []string{"--web", "--web2"} {
		t.Run(flag, func(t *testing.T) { followARunToItsEnd(t, flag) })
	}
}

func followARunToItsEnd(t *testing.T, flag string) {
	parent, child, dir := openStatusRun(t)
	r := startStatusWeb(t, nil, flag, dir)
	page := follow(t, r.url)
	page.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })

	parent.set("checks", engine.Running, nil)
	page.find(t, "checks running", stepIs("checks", engine.Running))
	child.set("probe", engine.Running, nil)
	page.find(t, "checks/probe running", stepIs("checks/probe", engine.Running))
	asked := engine.Question{Step: "probe", Ask: "Go on?"}
	id := child.rec.Question(asked)
	post := map[string]any{"id": "1", "text": "yes"}
	if flag == "--web2" {
		q := page.findRequest(t, "question")
		if q["step"] != "checks/probe" || q["ask"] != "Go on?" || q["elsewhere"] != true {
			t.Errorf("the question on the page %v", q)
		}
		post["id"] = q["id"]
	} else {
		page.find(t, "the question", liveIs("checks/probe", "asks: Go on?"))
	}
	if code, _ := (&webRun{t: t, url: r.url}).post(post); code != http.StatusConflict {
		t.Errorf("a post to answer: %d, want %d", code, http.StatusConflict)
	}
	child.rec.Answer(id, asked, engine.Answer{Text: "yes"})
	if flag == "--web2" {
		page.find(t, "the question closed", func(m map[string]any) bool { return m["type"] == "closed" })
	} else {
		page.find(t, "the answer", liveIs("checks/probe", "answered: yes"))
	}
	child.set("probe", engine.Passed, map[string]any{"verdict": "fine"})
	probe := page.find(t, "checks/probe passed", stepIs("checks/probe", engine.Passed))["step"].(map[string]any)
	if out, _ := probe["outputs"].(map[string]any); probe["kind"] != "shell" || out["verdict"] != "fine" {
		t.Errorf("the looprail step's step %v", probe)
	}
	if err := child.rec.Finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	parent.set("checks", engine.Passed, nil)
	parent.set("build", engine.Running, nil)
	parent.set("build", engine.Passed, map[string]any{"artifact": "looprail"})
	build := page.find(t, "build passed", stepIs("build", engine.Passed))["step"].(map[string]any)
	if out, _ := build["outputs"].(map[string]any); out["artifact"] != "looprail" || build["kind"] != "shell" {
		t.Errorf("build on the page %v", build)
	}
	select {
	case code := <-r.code:
		t.Fatalf("status --web exited %d before the run finished", code)
	default:
	}
	if err := parent.rec.Finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	if got := r.exit(t); got != 0 {
		t.Fatalf("exit %d, want 0; stderr:\n%s", got, r.stderr.String())
	}
	page.find(t, "the run's end", runIsDone)
}

func TestStatusWebCtrlCLeavesTheRun(t *testing.T) {
	_, _, dir := openStatusRun(t)
	r := startStatusWeb(t, nil, "--web", dir)
	page := follow(t, r.url)
	page.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
	r.cancel()
	if got := r.exit(t); got != 130 {
		t.Fatalf("exit %d, want 130", got)
	}
	done := page.find(t, "the page's end", runIsDone)["run"].(map[string]any)
	if _, ok := done["exit"]; ok || !strings.Contains(fmt.Sprint(done["verdict"]), "the run goes on") {
		t.Errorf("the page's end %v", done)
	}
	if !strings.Contains(r.stderr.String(), "stopped watching; the run goes on") {
		t.Errorf("stderr %s", r.stderr.String())
	}
}

func TestStatusWebEndsOnADeadRun(t *testing.T) {
	t.Setenv(rundir.RunDirEnv, t.TempDir())
	project := t.TempDir()
	dir := filepath.Join(rundir.RunsDir(project), "wf-abc")
	writeDeadRun(t, dir)
	wf := filepath.Join(project, "wf.toml")
	writeFile(t, wf, `
[metadata]
spec_version = "0.1.0"
name = "wf"

[[step.build]]
kind = "shell"
description = "Builds."
run = ["true"]
`)
	st, err := rundir.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	st.File, st.Project = "wf.toml", project
	writeJSON(t, filepath.Join(dir, rundir.StateFile), st)
	r := startStatusWeb(t, nil, "--web", "--project", t.TempDir(), dir)
	if got := r.exit(t); got != 1 {
		t.Fatalf("exit %d, want 1; stderr:\n%s", got, r.stderr.String())
	}
	if !strings.Contains(r.stderr.String(), "process died") {
		t.Errorf("stderr %s", r.stderr.String())
	}
}

func TestStatusWebUsage(t *testing.T) {
	project := t.TempDir()
	writeDeadRun(t, filepath.Join(rundir.RunsDir(project), "wf-abc"))
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"status", "--web", "--json", "wf-abc"}, "usage"},
		{[]string{"status", "--web", "--watch", "wf-abc"}, "usage"},
		{[]string{"status", "--addr", "8080", "wf-abc"}, "usage"},
		{[]string{"status", "--web2", "--web", "wf-abc"}, "usage: looprail status [--json | --watch | --web | --web2 [--addr address]]"},
		{[]string{"status", "--web2", "--json", "wf-abc"}, "usage: looprail status [--json | --watch | --web | --web2 [--addr address]]"},
		{[]string{"status", "--web2", "--watch", "wf-abc"}, "usage: looprail status [--json | --watch | --web | --web2 [--addr address]]"},
		{[]string{"status", "--web", "--addr", "0.0.0.0:8080", "wf-abc"}, "is not a loopback address"},
		{[]string{"status", "--web2", "--addr", "0.0.0.0:8080", "wf-abc"}, "is not a loopback address"},
		{[]string{"status", "--web", "wf-abc"}, "from stdin"},
	} {
		var stderr bytes.Buffer
		code := Run(context.Background(), append(c.args[:1:1], append([]string{"--project", project}, c.args[1:]...)...), strings.NewReader(""), io.Discard, &stderr)
		if code != 2 || !strings.Contains(stderr.String(), c.want) {
			t.Errorf("%v: exit %d, stderr %q", c.args, code, stderr.String())
		}
	}
}

func writeJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func recordTexts(recs []any) []string {
	out := make([]string, len(recs))
	for i, r := range recs {
		out[i] = fmt.Sprint(r.(map[string]any)["text"])
	}
	return out
}

func commands(from, to int) []string {
	var out []string
	for i := from; i < to; i++ {
		out = append(out, fmt.Sprintf("command %02d", i))
	}
	return out
}

func searchRecords(t *testing.T, page string) []any {
	t.Helper()
	resp, err := http.Get(page + "search?limit=1000")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out struct {
		Records []any `json:"records"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("search: %s, %v", resp.Status, err)
	}
	return out.Records
}

func TestStatusWebServesAFinishedRunsWholeTrail(t *testing.T) {
	parent, child, dir := openStatusRun(t)
	build := parent.rec.Log().Step("build", 1, nil, nil)
	probe := child.rec.Log().Step("probe", 1, nil, nil)
	for i, text := range commands(0, 30) {
		w := build
		if i%2 == 1 {
			w = probe
		}
		w.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: text})
	}
	if err := child.rec.Finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	if err := parent.rec.Finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	hold := make(chan struct{})
	r := startStatusWeb(t, hold, "--web2", dir)
	page := follow(t, r.url)
	snap := page.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
	recs, _ := snap["records"].([]any)
	if got := recordTexts(recs); !slices.Equal(got, commands(20, 30)) {
		t.Errorf("the snapshot's records %v", got)
	}
	if len(recs) == 10 {
		if s := recs[9].(map[string]any)["step"]; s != "checks/probe" {
			t.Errorf("the last record's step %v, want checks/probe", s)
		}
		if s := recs[8].(map[string]any)["step"]; s != "build" {
			t.Errorf("the record before it's step %v, want build", s)
		}
	}
	found := recordTexts(searchRecords(t, r.url))
	slices.Reverse(found)
	if !slices.Equal(found, commands(0, 30)) {
		t.Errorf("the search found %v", found)
	}
	recent := fmt.Sprint(snapshotSteps(snap)["checks/probe"]["recent"])
	if !strings.Contains(recent, "command 29") || strings.Contains(recent, "command 28") {
		t.Errorf("checks/probe's live lines %s", recent)
	}
	close(hold)
	if got := r.exit(t); got != 0 {
		t.Fatalf("exit %d, want 0; stderr:\n%s", got, r.stderr.String())
	}
}

func recordIs(text string) func(map[string]any) bool {
	return func(m map[string]any) bool {
		r, _ := m["record"].(map[string]any)
		return m["type"] == "record" && r["text"] == text
	}
}

func TestStatusWebShowsRecordsAsTheyAreWritten(t *testing.T) {
	parent, child, dir := openStatusRun(t)
	r := startStatusWeb(t, nil, "--web", dir)
	page := follow(t, r.url)
	page.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })

	probe := child.rec.Log().Step("probe", 1, nil, nil)
	for _, c := range []struct {
		entry logs.Entry
		live  string
	}{
		{logs.Entry{Source: logs.SourceAgent, Kind: logs.KindCall, Text: "Read go.mod", Data: logs.AgentCallData{ID: "t1"}}, "call: Read go.mod"},
		{logs.Entry{Source: logs.SourceAgent, Kind: logs.KindResult, Text: "done: Read go.mod", Data: logs.AgentResultData{ID: "t1"}}, "done: Read go.mod"},
		{logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: "go test ./..."}, "go test ./..."},
		{logs.Entry{Source: logs.SourceHarness, Kind: logs.KindStderr, Text: "harness says hi"}, "harness says hi"},
	} {
		probe.Write(c.entry)
		rec := page.find(t, "the record "+c.entry.Text, recordIs(c.entry.Text))["record"].(map[string]any)
		if rec["step"] != "checks/probe" {
			t.Errorf("record %v, want step checks/probe", rec)
		}
		page.find(t, "the live line "+c.live, liveIs("checks/probe", c.live))
	}
	probe.Message("All good.")
	probe.Close()
	page.find(t, "the message", liveIs("checks/probe", "All good."))
	parent.rec.Log().Step("build", 1, nil, nil).Write(logs.Entry{Source: logs.SourceAPI, Kind: logs.KindCall, Text: "GET https://example.com"})
	page.find(t, "build's call", liveIs("build", "GET https://example.com"))
}

func TestStatusWebFollowsAContinuedRun(t *testing.T) {
	parent, _, dir := openStatusRun(t)
	first := parent.rec.Log().Step("build", 1, nil, nil)
	for _, text := range commands(0, 3) {
		first.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: text})
	}
	r := startStatusWeb(t, nil, "--web", dir)
	page := follow(t, r.url)
	page.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
	first.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: "command 03"})
	page.find(t, "the first session's last record", recordIs("command 03"))

	// A --continue opens the run folder's logs as their next session.
	next, err := logs.Open(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if next.Session() != 2 {
		t.Fatalf("session %d, want 2", next.Session())
	}
	second := next.Step("build", 2, nil, nil)
	for _, text := range commands(4, 7) {
		second.Write(logs.Entry{Source: logs.SourceShell, Kind: logs.KindCall, Text: text})
	}
	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
	page.find(t, "the second session's last record", recordIs("command 06"))
	if err := parent.rec.Finish(0, rundir.EndPassed); err != nil {
		t.Fatal(err)
	}
	if got := r.exit(t); got != 0 {
		t.Fatalf("exit %d, want 0; stderr:\n%s", got, r.stderr.String())
	}
	snap := page.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
	got, _ := snap["records"].([]any)
	for _, m := range page.all() {
		if m["type"] == "record" {
			got = append(got, m["record"])
		}
	}
	if texts := recordTexts(got); !slices.Equal(texts, commands(0, 7)) {
		t.Errorf("the page's records %v", texts)
	}
	sessions := map[string]bool{}
	for _, r := range got {
		sessions[fmt.Sprint(r.(map[string]any)["session"])] = true
	}
	if len(sessions) != 2 {
		t.Errorf("the records' sessions %v, want 1 and 2", sessions)
	}
}
