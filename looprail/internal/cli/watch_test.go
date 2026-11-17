package cli

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/LoopRail/looprail/internal/run/engine"
	"github.com/SkyG-Org/LoopRail/looprail/internal/run/rundir"
	"github.com/SkyG-Org/LoopRail/looprail/internal/waitfor"
)

type watchRun struct {
	out, errOut *lockedBuffer
	code        chan int
	cancel      context.CancelFunc
}

func startWatch(t *testing.T, args ...string) *watchRun {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	w := &watchRun{out: &lockedBuffer{}, errOut: &lockedBuffer{}, code: make(chan int, 1), cancel: cancel}
	go func() {
		w.code <- statusWith(ctx, append([]string{"--watch"}, args...), w.out, w.errOut, 5*time.Millisecond, webHooks{})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-w.code:
		case <-time.After(time.Minute):
			t.Error("watch did not stop")
		}
	})
	return w
}

func (w *watchRun) exit(t *testing.T) int {
	t.Helper()
	select {
	case code := <-w.code:
		w.code <- code
		return code
	case <-time.After(time.Minute):
		t.Fatalf("watch did not exit; output:\n%s", w.out.String())
		return 0
	}
}

func stepLine(name, status string) string { return "  " + name + "  " + status }

func TestWatchPrintsALinePerChange(t *testing.T) {
	for _, tc := range []struct {
		name string
		exit int
		want int
	}{{"passed", 0, 0}, {"failed", 3, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "run")
			steps := []engine.StepState{{Name: "build", Kind: "shell", Status: engine.Pending}, {Name: "test", Kind: "shell", Status: engine.Pending}}
			rec, err := rundir.Open(dir, rundir.State{Looprail: "wf", Started: time.Now().UTC(), Steps: steps}, false)
			if err != nil {
				t.Fatal(err)
			}
			w := startWatch(t, dir)
			waitfor.WaitFor(t, "the watch to start", func() bool { return strings.Contains(w.out.String(), "watching wf") })

			changes := []struct{ step, status string }{
				{"build", engine.Running}, {"build", engine.Passed}, {"test", engine.Running}, {"test", engine.Passed},
			}
			for _, c := range changes {
				for i := range steps {
					if steps[i].Name == c.step {
						steps[i].Status = c.status
					}
				}
				rec.Changed(engine.Event{Step: c.step, Status: c.status}, append([]engine.StepState(nil), steps...))
				waitfor.WaitFor(t, c.step+" "+c.status, func() bool { return strings.Contains(w.out.String(), stepLine(c.step, c.status)) })
			}
			if err := rec.Finish(tc.exit); err != nil {
				t.Fatal(err)
			}
			if got := w.exit(t); got != tc.want {
				t.Fatalf("exit %d, want %d; output:\n%s", got, tc.want, w.out.String())
			}
			out := w.out.String()
			for _, c := range changes {
				if n := strings.Count(out, stepLine(c.step, c.status)); n != 1 {
					t.Errorf("%q printed %d times, want once:\n%s", stepLine(c.step, c.status), n, out)
				}
			}
			if !strings.Contains(out, "STATUS") {
				t.Errorf("no final table:\n%s", out)
			}
		})
	}
}

func TestWatchExitsOnAnInterruptedRun(t *testing.T) {
	project := t.TempDir()
	dir := filepath.Join(rundir.RunsDir(project), "wf-abc")
	writeDeadRun(t, dir)
	w := startWatch(t, "--project", project, "wf-abc")
	if got := w.exit(t); got != 1 {
		t.Fatalf("exit %d, want 1; output:\n%s%s", got, w.out.String(), w.errOut.String())
	}
	if out := w.out.String(); !strings.Contains(out, "interrupted") || !strings.Contains(out, "looprail runs resume") {
		t.Errorf("no resume hint:\n%s", out)
	}
}

func writeDeadRun(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	st, _ := json.Marshal(rundir.State{Looprail: "wf", Started: time.Now().UTC(),
		Steps: []engine.StepState{{Name: "build", Kind: "shell", Status: engine.Running}}})
	if err := os.WriteFile(filepath.Join(dir, rundir.StateFile), st, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, rundir.CheckpointFile), []byte(`{"inputs":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStatusTakesARunID(t *testing.T) {
	project := t.TempDir()
	writeDeadRun(t, filepath.Join(rundir.RunsDir(project), "wf-abc"))
	var out, errOut strings.Builder
	if code := Run(context.Background(), []string{"status", "--project", project, "wf-abc"}, nil, &out, &errOut); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut.String())
	}
	if !strings.Contains(out.String(), "wf: not finished") {
		t.Errorf("status of the run id:\n%s", out.String())
	}
	if code := Run(context.Background(), []string{"status", "--project", project, "wf-nope"}, nil, &out, &errOut); code != 2 {
		t.Errorf("an unknown run id exits %d, want 2", code)
	}
}
