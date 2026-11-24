package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/web"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// controlled is a looprail for the controls, working in work: hold runs
// until work/go exists, next runs after it, and hang runs until killed.
// Each shell step writes its pid to work/<step>.pid.
func controlled(t *testing.T) (wf, work string) {
	t.Helper()
	work = t.TempDir()
	wf = writeLooprail(t, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "controlled"

[[step.hold]]
kind = "shell"
description = "Holds."
run = ["echo $$ > %[1]s/hold.pid; while [ ! -f %[1]s/go ]; do sleep 0.02; done"]

[[step.next]]
kind = "shell"
description = "Comes next."
needs = ["hold"]
run = ["touch %[1]s/next-ran"]

[[step.hang]]
kind = "shell"
description = "Hangs."
needs = ["next"]
run = ["echo $$ > %[1]s/hang.pid; sleep 600"]
`, work))
	return wf, work
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// group is the process group of the step whose pid is in work/<step>.pid.
func group(t *testing.T, work, step string) int {
	t.Helper()
	var pgid int
	waitfor.WaitFor(t, step+" to start", func() bool {
		b, err := os.ReadFile(filepath.Join(work, step+".pid"))
		if err != nil {
			return false
		}
		pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			return false
		}
		pgid, err = syscall.Getpgid(pid)
		return err == nil
	})
	return pgid
}

// groupEnds waits until no process of the group survives.
func groupEnds(t *testing.T, step string, pgid int) {
	t.Helper()
	waitfor.WaitFor(t, "the processes of "+step+" to end", func() bool { return gone(-pgid) })
}

// control posts action to page's control route, from the page's origin.
func control(t *testing.T, page, action string) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(map[string]string{"action": action})
	req, _ := http.NewRequest(http.MethodPost, page+"control", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://"+req.URL.Host)
	return do(t, req)
}

func runIs(what func(map[string]any) bool) func(map[string]any) bool {
	return func(m map[string]any) bool {
		r, ok := m["run"].(map[string]any)
		return ok && what(r)
	}
}

func pauseIs(state string) func(map[string]any) bool {
	return runIs(func(r map[string]any) bool { return r["pause"] == state || state == "" && r["pause"] == nil })
}

// pauseResumeKill pauses, resumes and kills the run of controlled in dir
// through page, checking each step, then that the run kept its checkpoint.
func pauseResumeKill(t *testing.T, page, dir, work string) *pageEvents {
	t.Helper()
	ev := follow(t, page)
	ev.find(t, "the controls offered", runIs(func(r map[string]any) bool { return r["controls"] == true }))
	hold := group(t, work, "hold")
	if code, body := control(t, page, rundir.ActionPause); code != http.StatusOK {
		t.Fatalf("pause: %d %v", code, body)
	}
	ev.find(t, "the run pausing", pauseIs(engine.Pausing))
	writeFile(t, filepath.Join(work, "go"), "")
	ev.find(t, "the run paused", pauseIs(engine.Paused))
	waitfor.WaitFor(t, "the record to say paused", func() bool {
		st, err := rundir.Read(dir)
		return err == nil && st.Pause == engine.Paused
	})
	if exists(filepath.Join(work, "next-ran")) {
		t.Error("next ran while the run was paused")
	}
	if code, _ := control(t, page, rundir.ActionPause); code != http.StatusConflict {
		t.Errorf("a pause of a paused run: %d", code)
	}
	if code, body := control(t, page, rundir.ActionResume); code != http.StatusOK {
		t.Fatalf("resume: %d %v", code, body)
	}
	hang := group(t, work, "hang")
	if !exists(filepath.Join(work, "next-ran")) {
		t.Error("next did not run after the resume")
	}
	if code, body := control(t, page, rundir.ActionKill); code != http.StatusOK {
		t.Fatalf("kill: %d %v", code, body)
	}
	groupEnds(t, "hold", hold)
	groupEnds(t, "hang", hang)
	done := ev.find(t, "the run's end", runIsDone)["run"].(map[string]any)
	if done["controls"] != nil || done["pause"] != nil {
		t.Errorf("the ended run still offers its controls: %v", done)
	}
	st, err := rundir.Read(dir)
	if err != nil || st.Finished == nil || st.Exit == nil || *st.Exit == 0 || st.Pause != "" {
		t.Errorf("the killed run's record: %+v, %v", st, err)
	}
	if !rundir.HasCheckpoint(dir) {
		t.Error("the killed run lost its checkpoint")
	}
	return ev
}

func TestWebPausesResumesAndKillsTheRun(t *testing.T) {
	wf, work := controlled(t)
	dir := filepath.Join(t.TempDir(), "run")
	r := startWeb(t, context.Background(), "--dir", dir, wf)
	ev := pauseResumeKill(t, r.url, dir, work)
	res := r.exit()
	if res.code == 0 || !strings.Contains(res.stderr, "a person killed the run") {
		t.Errorf("exit %d, stderr %s", res.code, res.stderr)
	}
	done := ev.find(t, "the run's end", runIsDone)["run"].(map[string]any)
	if !strings.Contains(fmt.Sprint(done["resume"]), "looprail run --continue") {
		t.Errorf("the page does not say how to continue: %v", done)
	}
}

// A run another looprail process runs in its own, as the TUI does, writes
// no events.jsonl: status --web shows it read-only, with no controls, and
// takes no answer.
func TestStatusWebShowsARunInItsOwnProcessReadOnly(t *testing.T) {
	wf, work := controlled(t)
	dir := filepath.Join(t.TempDir(), "run")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "run", "--dir", dir, wf)
	cmd.Env = append(os.Environ(), asCLIEnv+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	t.Cleanup(func() {
		cmd.Process.Kill()
		<-ended
	})
	waitfor.WaitFor(t, "the run to hold its folder", func() bool {
		_, err := rundir.Owner(dir)
		return err == nil && exists(filepath.Join(dir, "state.json"))
	})
	group(t, work, "hold")
	r := startStatusWeb(t, nil, dir)
	ev := follow(t, r.url)
	ev.find(t, "hold running", stepIs("hold", engine.Running))
	snap := snapshotOf(t, r.url)
	if run, _ := snap["run"].(map[string]any); run["controls"] != nil {
		t.Errorf("the page of a run with no events.jsonl offers its controls: %v", run)
	}
	if code, body := control(t, r.url, rundir.ActionPause); code != http.StatusConflict {
		t.Errorf("a pause of a run with no events.jsonl: %d %v", code, body)
	}
	if exists(filepath.Join(dir, rundir.RepliesFile)) || exists(filepath.Join(dir, rundir.ControlFile)) {
		t.Error("status --web wrote to a run folder with no events.jsonl")
	}
	writeFile(t, filepath.Join(work, "go"), "")
	cmd.Process.Signal(os.Interrupt)
	if code := r.exit(t); code == 0 {
		t.Error("status --web of an interrupted run exited 0")
	}
}

// TestStatusWebControlsARunner pauses, resumes and kills a run --std,
// which a runner runs, from status --web, and checks each went to the
// run's replies.jsonl as a control reply.
func TestStatusWebControlsARunner(t *testing.T) {
	wf, work := controlled(t)
	dir := filepath.Join(t.TempDir(), "run")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(self, "run", "--std", "--dir", dir, wf)
	cmd.Env = append(os.Environ(), asCLIEnv+"=1")
	stdout, wait := startAnother(t, cmd)
	waitfor.WaitFor(t, "the runner to hold the run folder", func() bool {
		return rundir.RunnerRuns(dir) && exists(filepath.Join(dir, "state.json"))
	})
	r := startStatusWeb(t, nil, dir)
	pauseResumeKill(t, r.url, dir, work)
	if err := wait(); err == nil {
		t.Error("the killed run exited 0")
	}
	var got []any
	for _, reply := range repliesOf(t, dir, web.Mode) {
		if reply["id"] == nil {
			t.Errorf("a control reply with no id: %v", reply)
		}
		got = append(got, reply["control"])
	}
	if want := []any{"pause", "resume", "kill"}; !slices.Equal(got, want) {
		t.Errorf("the control replies %v, want %v", got, want)
	}
	if exists(filepath.Join(dir, rundir.ControlFile)) {
		t.Errorf("status --web wrote %s", rundir.ControlFile)
	}
	if strings.Contains(stdout.String(), `"event":"error"`) {
		t.Errorf("the run reported an error: %s", stdout.String())
	}
	if code := r.exit(t); code == 0 {
		t.Error("status --web of a killed run exited 0")
	}
}
