package kinds

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

// countTo is a command that counts its runs in the file n of its cwd, and
// exits 0 from the run numbered pass on, 1 before it.
func countTo(pass int) string {
	return `n=$(cat n 2>/dev/null || echo 0); n=$((n+1)); echo $n > n; echo run $n; [ $n -ge ` + strconv.Itoa(pass) + ` ]`
}

// shellLines is each record of the step run's log as kind, text and data.
func shellLines(t *testing.T, r runResult, producer string) []string {
	t.Helper()
	var got []string
	for _, rec := range shellRecords(t, r.runDir, producer) {
		got = append(got, rec.Kind+" "+strings.TrimSpace(rec.Text)+" "+string(rec.Data))
	}
	return got
}

func TestShellRetriesAFailedAttemptUntilOnePasses(t *testing.T) {
	work := t.TempDir()
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
cwd = "{{ inputs.work }}"
run = ["echo first", "`+countTo(3)+`"]
retries = 3
`, map[string]any{"work": work})
	a := r.st.get("a")
	if r.code != 0 || a.Status != engine.Passed {
		t.Fatalf("exit %d: %+v", r.code, a)
	}
	if a.Loops != 1 {
		t.Errorf("loops %d; retries are not loops", a.Loops)
	}
	got := shellLines(t, r, "a~1")
	var calls []string
	for _, l := range got {
		if strings.HasPrefix(l, "call ") {
			calls = append(calls, l[strings.LastIndex(l, " ")+1:])
		}
	}
	want := []string{`{"index":0,"attempt":1}`, `{"index":1,"attempt":1}`, `{"index":0,"attempt":2}`, `{"index":1,"attempt":2}`, `{"index":0,"attempt":3}`, `{"index":1,"attempt":3}`}
	if !slices.Equal(calls, want) {
		t.Errorf("calls %q, want every entry of run in each attempt", calls)
	}
	if !slices.Contains(got, `output run 1 {"index":1,"attempt":1}`) || !slices.Contains(got, `result exit 1 {"index":1,"exit":1,"attempt":2}`) {
		t.Errorf("records %q", got)
	}
	for _, line := range []string{"a attempt 1 of 4 failed; trying again\n", "a attempt 2 of 4 failed; trying again\n"} {
		if !strings.Contains(r.output, line) {
			t.Errorf("output lacks %q:\n%s", line, r.output)
		}
	}
	noShellFiles(t, r.runDir)
}

func TestShellFailsAsItsLastAttemptFailedOnceTheRetriesRunOut(t *testing.T) {
	work := t.TempDir()
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
cwd = "{{ inputs.work }}"
run = ["`+countTo(99)+`"]
retries = 2
`, map[string]any{"work": work})
	a := r.st.get("a")
	if r.code != 1 || a.Status != engine.Failed {
		t.Fatalf("exit %d: %+v", r.code, a)
	}
	if n, _ := os.ReadFile(filepath.Join(work, "n")); string(n) != "3\n" {
		t.Errorf("the command ran %q times, want 3", n)
	}
	if !strings.HasSuffix(a.Error, "exited 1\nrun 3") {
		t.Errorf("error %q, want the last attempt's", a.Error)
	}
}

func TestAStepWithoutRetriesRunsOnceAndLogsNoAttempt(t *testing.T) {
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["exit 4"]
`, nil)
	if r.code != 1 {
		t.Fatalf("exit %d", r.code)
	}
	if got := shellLines(t, r, "a~1"); !slices.Equal(got, []string{`call exit 4 {"index":0}`, `result exit 4 {"index":0,"exit":4}`}) {
		t.Errorf("records %q", got)
	}
	if strings.Contains(r.output, "trying again") {
		t.Errorf("output %q", r.output)
	}
}

func TestShellGateRetriesARejectionAndKeepsTheLastAttempts(t *testing.T) {
	work := t.TempDir()
	r := runLooprail(t, `
[[step.g]]
kind = "shell-gate"
description = "Checks g."
cwd = "{{ inputs.work }}"
run = ["`+countTo(2)+` && echo 'ok=yes' > \"$LOOPRAIL_OUTPUTS\""]
accept_exit = [0]
retries = 1

[step.g.outputs]
ok = { description = "Whether it passed.", schema = { type = "string" } }
`, map[string]any{"work": work})
	g := r.st.get("g")
	if r.code != 0 || g.Status != engine.Passed || !g.Accepted || g.Outputs["ok"] != "yes" {
		t.Fatalf("exit %d: %+v", r.code, g)
	}
}

func TestShellGateRejectsWhenItsLastAttemptIsRejected(t *testing.T) {
	r := runLooprail(t, `
[[step.g]]
kind = "shell-gate"
description = "Checks g."
run = ["exit 3"]
accept_exit = [0]
retries = 1
`, nil)
	if g := r.st.get("g"); r.code != 1 || g.Outcome != engine.Rejected {
		t.Fatalf("exit %d: %+v", r.code, g)
	}
}

func TestRetryDelayPausesBeforeEachRetry(t *testing.T) {
	r := runLooprail(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
run = ["exit 1"]
retries = 1
retry_delay = "300ms"
`, nil)
	if r.code != 1 {
		t.Fatalf("exit %d", r.code)
	}
	recs := shellRecords(t, r.runDir, "a~1")
	var first, second time.Time
	for _, rec := range recs {
		switch {
		case rec.Kind == logs.KindResult && first.IsZero():
			first = rec.At
		case rec.Kind == logs.KindCall && !first.IsZero():
			second = rec.At
		}
	}
	if second.IsZero() || second.Sub(first) < 300*time.Millisecond {
		t.Errorf("the retry started %v after the first attempt ended, want 300ms or more", second.Sub(first))
	}
	if !strings.Contains(r.output, "a attempt 1 of 2 failed; trying again in 300ms\n") {
		t.Errorf("output %q", r.output)
	}
}

// gone waits until no process has the pid written in the file path.
func gone(t *testing.T, path string) {
	t.Helper()
	var pid int
	waitfor.WaitFor(t, "the child's pid", func() bool {
		data, _ := os.ReadFile(path)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(data)))
		return pid > 0
	})
	waitfor.WaitFor(t, "the child to exit", func() bool {
		return errors.Is(syscall.Kill(pid, 0), syscall.ESRCH)
	})
}

// afterReady is a time limit that starts once the file path exists, so an
// attempt cannot time out before its command wrote it.
func afterReady(path string) timeLimit {
	return func(ctx context.Context, limit time.Duration) (context.Context, context.CancelFunc) {
		actx, cancel := context.WithCancelCause(ctx)
		go func() {
			waitfor.Until(func() bool {
				_, err := os.Stat(path)
				return err == nil || actx.Err() != nil
			})
			time.AfterFunc(limit, func() { cancel(errTimedOut) })
		}()
		return actx, func() { cancel(context.Canceled) }
	}
}

func TestATimedOutCommandsGroupGetsSIGTERM(t *testing.T) {
	work := t.TempDir()
	runners := Runners()
	runners[spec.KindShell] = Shell{within: afterReady(filepath.Join(work, "ready"))}
	start := time.Now()
	r := runLooprailWith(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
cwd = "{{ inputs.work }}"
run = ["trap 'echo got TERM; exit 3' TERM; sleep 30 & echo $! > child; touch ready; wait", "touch after"]
timeout = "300ms"
`, map[string]any{"work": work}, nil, runners)
	a := r.st.get("a")
	if r.code != 1 || a.Status != engine.Failed {
		t.Fatalf("exit %d: %+v", r.code, a)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("the step took %v", took)
	}
	gone(t, filepath.Join(work, "child"))
	if _, err := os.Stat(filepath.Join(work, "after")); err == nil {
		t.Error("the command after the timed-out one ran")
	}
	if !strings.HasPrefix(a.Error, "run[0] (trap 'echo got TERM; exit 3' TERM; sleep 30 & echo $! > child; touch ready; wait) timed out after 300ms\ngot TERM") || strings.Contains(a.Error, "log: ") {
		t.Errorf("error %q", a.Error)
	}
	got := shellLines(t, r, "a~1")
	if len(got) != 3 || got[1] != `result timed out after 300ms {"index":0,"exit":-1}` || got[2] != `output got TERM {"index":0}` {
		t.Errorf("records %q", got)
	}
}

func TestATimedOutGroupThatIgnoresSIGTERMGetsSIGKILLAfterTheGrace(t *testing.T) {
	work := t.TempDir()
	runners := Runners()
	runners[spec.KindShell] = Shell{grace: 300 * time.Millisecond, within: afterReady(filepath.Join(work, "ready"))}
	start := time.Now()
	r := runLooprailWith(t, `
[[step.a]]
kind = "shell"
description = "Runs a."
cwd = "{{ inputs.work }}"
run = ["trap '' TERM; sleep 30 & echo $! > child; touch ready; wait"]
timeout = "200ms"
`, map[string]any{"work": work}, nil, runners)
	if r.code != 1 {
		t.Fatalf("exit %d: %+v", r.code, r.st.get("a"))
	}
	if took := time.Since(start); took < 500*time.Millisecond || took > 10*time.Second {
		t.Errorf("the step took %v, want the timeout and the grace", took)
	}
	gone(t, filepath.Join(work, "child"))
	got := shellLines(t, r, "a~1")
	if len(got) < 2 || got[1] != `result timed out after 200ms; SIGKILL after 300ms, as SIGTERM did not stop it {"index":0,"exit":-1}` {
		t.Errorf("records %q", got)
	}
}

func TestAStopDuringTheGraceKillsTheGroupAtOnce(t *testing.T) {
	work := t.TempDir()
	runners := Runners()
	runners[spec.KindShell] = Shell{grace: 2 * time.Minute, within: afterReady(filepath.Join(work, "ready"))}
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n"+`
[[step.a]]
kind = "shell"
description = "Runs a."
cwd = "`+work+`"
run = ["trap 'touch termed' TERM; (trap '' TERM; exec sleep 30) & echo $! > child; touch ready; wait; wait"]
timeout = "200ms"
`), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runDir := t.TempDir()
	e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: runners, Observer: &states{}, RunDir: runDir, Output: io.Discard}
	done := make(chan struct{})
	go func() {
		defer close(done)
		e.Run(ctx)
	}()
	waitfor.WaitFor(t, "the timed-out command's SIGTERM", func() bool {
		_, err := os.Stat(filepath.Join(work, "termed"))
		return err == nil
	})
	stopped := time.Now()
	cancel()
	select {
	case <-done:
	case <-time.After(30 * time.Second):
		t.Fatal("the stopped run waited out the grace")
	}
	if took := time.Since(stopped); took > 10*time.Second {
		t.Errorf("the run took %v to stop", took)
	}
	gone(t, filepath.Join(work, "child"))
	got := shellLines(t, runResult{runDir: runDir}, "a~1")
	if len(got) < 2 || got[1] != `result timed out after 200ms {"index":0,"exit":-1}` {
		t.Errorf("records %q", got)
	}
}

func TestATimedOutGateFailsAndIsNotAcceptedByItsExit(t *testing.T) {
	r := runLooprail(t, `
[[step.g]]
kind = "shell-gate"
description = "Checks g."
run = ["trap 'exit 0' TERM; sleep 30 & wait"]
accept_exit = [0, 1, 143]
timeout = "200ms"
retries = 1
`, nil)
	g := r.st.get("g")
	if r.code != 1 || g.Status != engine.Failed || g.Outcome != "" {
		t.Fatalf("exit %d: %+v, want failed and not rejected", r.code, g)
	}
	if n := countKind(shellRecords(t, r.runDir, "g~1"), logs.KindCall); n != 2 {
		t.Errorf("%d calls, want one per attempt", n)
	}
}

func TestAPIStepRetriesAFailedRequest(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			io.WriteString(w, "busy")
			return
		}
		io.WriteString(w, `{"id": "x1"}`)
	}))
	defer srv.Close()
	r := runLooprail(t, `
[[step.post]]
kind = "api"
description = "Posts."
url = "{{ inputs.base }}"
retries = 5

[step.post.outputs]
id = { description = "The id.", schema = { type = "string" } }
`, map[string]any{"base": srv.URL})
	post := r.st.get("post")
	if r.code != 0 || post.Outputs["id"] != "x1" || post.Outputs["status_code"] != int64(200) {
		t.Fatalf("exit %d: %+v", r.code, post)
	}
	recs := stepLog(t, r, "post")
	var got []string
	for _, kind := range []string{logs.KindCall, logs.KindResult} {
		for _, rec := range recs[kind] {
			got = append(got, kind+" "+string(rec.Data))
		}
	}
	want := []string{`call {"attempt":1}`, `call {"attempt":2}`, `call {"attempt":3}`,
		`result {"status":503,"attempt":1}`, `result {"status":503,"attempt":2}`, `result {"status":200,"attempt":3}`}
	if !slices.Equal(got, want) {
		t.Errorf("records %q", got)
	}
}

func TestAPIStepTimesOut(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer srv.Close()
	defer close(release)
	r := runLooprail(t, `
[[step.post]]
kind = "api"
description = "Posts."
url = "{{ inputs.base }}"
timeout = "200ms"
retries = 1
`, map[string]any{"base": srv.URL})
	post := r.st.get("post")
	if r.code != 1 || !strings.HasPrefix(post.Error, "GET "+srv.URL+" timed out after 200ms") {
		t.Fatalf("exit %d: %+v", r.code, post)
	}
	recs := stepLog(t, r, "post")
	if len(recs[logs.KindCall]) != 2 || len(recs[logs.KindResult]) != 2 || recs[logs.KindResult][1].Text != "GET "+srv.URL+" timed out after 200ms" {
		t.Errorf("records %+v", recs)
	}
}

func TestAStopDuringTheRetryDelayStopsAtOnce(t *testing.T) {
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"false\"]\nretries = 5\nretry_delay = \"1h\"\n"), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	runs := 0
	done := make(chan engine.Result, 1)
	go func() {
		done <- attempts(ctx, &engine.Task{Step: f.Step("a"), Output: io.Discard}, withTimeLimit, func(context.Context, attempt) (engine.Result, bool) {
			runs++
			cancel()
			return engine.Result{Err: errors.New("failed")}, true
		})
	}()
	select {
	case res := <-done:
		if runs != 1 || res.Err == nil {
			t.Errorf("%d runs, result %+v", runs, res)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("attempts did not stop")
	}
}

func TestATimedOutAttemptIsRetriedWithATimeoutOfItsOwn(t *testing.T) {
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n\n[[step.a]]\nkind = \"shell\"\ndescription = \"Runs a.\"\nrun = [\"false\"]\ntimeout = \"100ms\"\nretries = 1\n"), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	res := attempts(context.Background(), &engine.Task{Step: f.Step("a"), Output: io.Discard}, withTimeLimit, func(ctx context.Context, a attempt) (engine.Result, bool) {
		<-ctx.Done()
		seen = append(seen, strconv.Itoa(a.n)+" "+strconv.FormatBool(timedOut(ctx)))
		return engine.Result{Err: errors.New("timed out")}, true
	})
	if res.Err == nil || !slices.Equal(seen, []string{"1 true", "2 true"}) {
		t.Errorf("attempts %q, result %+v", seen, res)
	}
}

// unitSaves records the commands of step a's unit in each checkpoint saved.
type unitSaves struct {
	mu   sync.Mutex
	seen []string
}

func (u *unitSaves) Save(cp engine.Checkpoint) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if a := cp.Steps["a"]; a != nil && a.Active {
		if unit := a.Units["step"]; unit != nil {
			u.seen = append(u.seen, fmt.Sprint(unit.Commands)+" "+strings.TrimSpace(unit.Outputs))
		} else {
			u.seen = append(u.seen, "none")
		}
	}
	return nil
}

func TestARetryHasTheCheckpointForgetTheCommandsOfEarlierAttempts(t *testing.T) {
	work := t.TempDir()
	f, err := spec.Parse([]byte("[metadata]\nspec_version = \""+spec.Version+"\"\nname = \"t\"\n"+`
[[step.a]]
kind = "shell"
description = "Runs a."
cwd = "`+work+`"
run = ["n=$(cat n 2>/dev/null || echo 0); echo x=$n > \"$LOOPRAIL_OUTPUTS\"", "`+countTo(2)+`"]
retries = 1

[step.a.outputs]
x = { description = "The run it was written in.", schema = { type = "string" } }
`), spec.Source{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	saves := &unitSaves{}
	e := &engine.Engine{File: f, Inputs: map[string]any{}, Runners: Runners(), Observer: &states{}, RunDir: t.TempDir(), Output: io.Discard, Checkpoints: saves}
	if code := e.Run(context.Background()); code != 0 {
		t.Fatalf("exit %d", code)
	}
	saves.mu.Lock()
	defer saves.mu.Unlock()
	var units []string
	for _, s := range saves.seen {
		if len(units) == 0 || units[len(units)-1] != s {
			units = append(units, s)
		}
	}
	if want := []string{"[0] x=0", "none", "[0] x=1", "[0 1] x=1"}; !slices.Equal(units, want) {
		t.Errorf("the unit's checkpoint went %q, want %q", units, want)
	}
}
