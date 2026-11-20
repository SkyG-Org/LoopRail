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
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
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
			page.find(t, "the snapshot", func(m map[string]any) bool { return m["type"] == "snapshot" })
			close(hold)
			if got := r.exit(t); got != tc.want {
				t.Fatalf("exit %d, want %d; stderr:\n%s", got, tc.want, r.stderr.String())
			}
			build := engine.Passed
			if tc.code != 0 {
				build = engine.Failed
			}
			page.find(t, "build "+build, stepIs("build", build))
			page.find(t, "checks passed", stepIs("checks", engine.Passed))
			probe := page.find(t, "the looprail step's probe passed", stepIs("checks/probe", engine.Passed))["step"].(map[string]any)
			if probe["path"] != "checks/probe" || probe["kind"] != "shell" {
				t.Errorf("the looprail step's step %v", probe)
			}
			done := page.find(t, "the run's end", runIsDone)["run"].(map[string]any)
			if done["exit"] != float64(tc.want) {
				t.Errorf("the page's end %v, want exit %d", done, tc.want)
			}
		})
	}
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
	t.Cleanup(func() { rec.Finish(0) })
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
	child.rec.Note(map[string]any{"event": "question", "step": "probe", "ask": "Go on?"})
	page.find(t, "the question", liveIs("checks/probe", "asks: Go on?"))
	if code, _ := (&webRun{t: t, url: r.url}).post(map[string]any{"id": "1", "text": "yes"}); code != http.StatusConflict {
		t.Errorf("a post to answer: %d, want %d", code, http.StatusConflict)
	}
	child.rec.Note(map[string]any{"event": "answer", "step": "probe", "text": "yes"})
	page.find(t, "the answer", liveIs("checks/probe", "answered: yes"))
	child.set("probe", engine.Passed, map[string]any{"verdict": "fine"})
	probe := page.find(t, "checks/probe passed", stepIs("checks/probe", engine.Passed))["step"].(map[string]any)
	if out, _ := probe["outputs"].(map[string]any); probe["kind"] != "shell" || out["verdict"] != "fine" {
		t.Errorf("the looprail step's step %v", probe)
	}
	if err := child.rec.Finish(0); err != nil {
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
	if err := parent.rec.Finish(0); err != nil {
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
