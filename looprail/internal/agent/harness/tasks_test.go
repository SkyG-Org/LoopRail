package harness

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
	"github.com/SkyG-Org/Looprail/looprail/internal/agent/acptest"
	"github.com/SkyG-Org/Looprail/looprail/internal/waitfor"
)

func endsWithJSON(text string) bool {
	return strings.HasSuffix(strings.TrimSpace(text), "}")
}

// waits records what OnWaiting and OnTask hear.
type waits struct {
	mu      sync.Mutex
	waiting []string
	updates []bgtask.Update
}

// spec gives s a short Grace unless it sets one. A test whose fake sends
// what the turn waits for after end_turn sets a long one: the fake sends it
// from another process, so how soon it arrives is not the test's to bound.
func (w *waits) spec(s Spec) Spec {
	s.Final, s.Grace = endsWithJSON, cmp.Or(s.Grace, 50*time.Millisecond)
	s.OnWaiting = func(text string) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.waiting = append(w.waiting, text)
	}
	s.OnTask = func(u bgtask.Update) {
		w.mu.Lock()
		defer w.mu.Unlock()
		w.updates = append(w.updates, u)
	}
	return s
}

func (w *waits) heard() ([]string, []bgtask.Update) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string{}, w.waiting...), append([]bgtask.Update{}, w.updates...)
}

func TestTheClientDeclaresAsyncTasks(t *testing.T) {
	s, _, err := startSpec(t, Spec{}, "-air", "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if !s.BackgroundTasks() {
		t.Error("the fake did not advertise asyncTasks, so the client did not declare it")
	}
	s, _, err = startSpec(t, Spec{}, "-reply", "{}")
	if err != nil {
		t.Fatal(err)
	}
	if s.BackgroundTasks() {
		t.Error("a harness without the capability counts as having it")
	}
}

// bgtask's TestBackgroundTaskThenAutonomousTurn runs this on the tracker with
// updates fed by hand. This one adds the wiring over a real ACP session:
// Session.Prompt waits on the tracker after end_turn, returns the autonomous
// turn's text instead of the first reply's, and reports the task to OnWaiting
// and OnTask.
func TestTheTurnWaitsForABackgroundTaskAndItsAutonomousTurn(t *testing.T) {
	w := &waits{}
	s, _, err := startSpec(t, w.spec(Spec{IdleLimit: time.Minute, Grace: time.Minute}), "-air",
		"-before", acptest.Script("spawn:b1:shell:looprail-dev test affected"),
		"-reply", "I'll wait for the background notification.",
		"-after", acptest.Script("state:b1:completed", "turn:1", "say:The tests pass.\n", `say:{"ok":`, `say:true}`, "turn-end:1"))
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.Prompt(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if turn.Text != "The tests pass.\n{\"ok\":true}" {
		t.Errorf("last message %q", turn.Text)
	}
	// The updates may all be in before the wait begins, so what it waited
	// for is checked where a task never ends.
	_, updates := w.heard()
	if len(updates) != 4 || updates[0].Kind != bgtask.KindSpawned || updates[0].ToolCallID != "tc-b1" {
		t.Errorf("updates %+v", updates)
	}
	if tasks := s.Tasks(); len(tasks) != 2 || !tasks[0].Terminal() || !tasks[1].Turn() {
		t.Errorf("tasks %+v", tasks)
	}
}

// The order of the issue: the task is heard of only after end_turn, and the
// autonomous turn's message comes before the task's end.
//
// bgtask's tests feed the tracker updates in that order. This one adds that a
// real ACP session delivers them so, after end_turn, and that Session.Prompt
// still returns the message that ends in the JSON.
//
// The reply is not Final, so the turn waits Grace for a task to be reported.
// The task's end starts an autonomous turn, which the adapter announces, as
// claude-agent-acp does from 0.99, and which says nothing: its end ends the
// wait, so the long Grace is never sat out. That holds also when the whole
// task, from its report to its turn's end, comes between the turn's look at
// the reply and its wait for a task to be reported.
func TestTheTurnWaitsForATaskReportedAfterEndTurn(t *testing.T) {
	w := &waits{}
	const grace = time.Minute
	s, _, err := startSpec(t, w.spec(Spec{IdleLimit: time.Minute, Grace: grace}), "-air",
		"-reply", "I'm waiting for the six repeated test runs.",
		"-after", acptest.Script("spawn:b1:shell:go test -count=6", "say:All six passed.\n", `say:{"ok":true}`, "state:b1:completed",
			"turn:1", "turn-end:1"))
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	turn, err := s.Prompt(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(began); d > grace/6 {
		t.Errorf("the turn took %v, near the %v grace it should never sit out", d, grace)
	}
	if !strings.HasSuffix(turn.Text, "All six passed.\n{\"ok\":true}") {
		t.Errorf("last message %q", turn.Text)
	}
}

// bgtask's TestWaitFailsWhenIdle checks the tracker's IdleError. This one adds
// that Session.Prompt surfaces it to the caller with the tasks named, within
// the limit, and that OnWaiting hears the wait begin and end.
func TestATaskThatNeverEndsFailsAfterTheIdleLimit(t *testing.T) {
	w := &waits{}
	s, _, err := startSpec(t, w.spec(Spec{IdleLimit: 300 * time.Millisecond}), "-air",
		"-before", acptest.Script("spawn:b1:shell:sleep 600", "spawn:b2:monitor:watch the CI run"),
		"-reply", "I'll wait.")
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	_, err = s.Prompt(context.Background(), "x")
	var idle *bgtask.IdleError
	if !errors.As(err, &idle) || err.Error() != "waited 300ms with no update for 2 background tasks: sleep 600, watch the CI run" {
		t.Fatalf("err %v", err)
	}
	if d := time.Since(began); d > 10*time.Second {
		t.Errorf("the idle limit took %v", d)
	}
	if waiting, _ := w.heard(); len(waiting) != 2 || waiting[0] != "2 background tasks: sleep 600, watch the CI run" || waiting[1] != "" {
		t.Errorf("waiting %q", waiting)
	}
}

// TestAnAnsweredTurnAbandonsItsTasksAfterTheIdleLimit is
// TestATaskThatNeverEndsFailsAfterTheIdleLimit with a Final reply: the turn
// has its answer, so it ends with no error at the idle limit, asks the
// harness to stop both tasks, names them in the log and in Abandoned, and
// the next prompt does not wait for them, also when the harness stopped
// neither, or started an autonomous turn for each stop that never ends.
func TestAnAnsweredTurnAbandonsItsTasksAfterTheIdleLimit(t *testing.T) {
	for _, tt := range []struct {
		name  string
		flags []string
		note  string
	}{
		{"stopped", nil, "stopped"},
		{"not stopped", []string{"-keep-tasks"}, "could not stop it: the harness did not stop it"},
		{"a turn for each stop", []string{"-stop-turn"}, "stopped"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := &waits{}
			s, stderr, err := startSpec(t, w.spec(Spec{IdleLimit: 300 * time.Millisecond}), append([]string{"-air",
				"-before", acptest.Script("spawn:b1:shell:sleep 600", "spawn:b2:monitor:watch the CI run"),
				"-reply", `Done. {"ok":true}`}, tt.flags...)...)
			if err != nil {
				t.Fatal(err)
			}
			began := time.Now()
			turn, err := s.Prompt(context.Background(), "x")
			if err != nil {
				t.Fatalf("err %v", err)
			}
			if d := time.Since(began); d < 300*time.Millisecond || d > 10*time.Second {
				t.Errorf("the turn ended after %v, want the idle limit", d)
			}
			if len(turn.Abandoned) != 2 || turn.Abandoned[0].ID != "b1" || turn.Abandoned[1].ID != "b2" {
				t.Errorf("abandoned %+v", turn.Abandoned)
			}
			if !strings.HasSuffix(turn.Text, `Done. {"ok":true}`) {
				t.Errorf("last message %q", turn.Text)
			}
			for _, task := range []string{"sleep 600", "watch the CI run"} {
				if line := fmt.Sprintf("looprail: abandoned background task %q: %s\n", task, tt.note); !strings.Contains(stderr.String(), line) {
					t.Errorf("stderr has no %q: %s", line, stderr.String())
				}
			}
			if live := s.client.tasks.Live(); len(live) > 0 {
				t.Errorf("tasks still live %+v", live)
			}
			began = time.Now()
			turn, err = s.Prompt(context.Background(), "y")
			if err != nil || len(turn.Abandoned) > 0 {
				t.Fatalf("the next prompt: abandoned %+v, err %v", turn.Abandoned, err)
			}
			if d := time.Since(began); d >= 300*time.Millisecond {
				t.Errorf("the next prompt took %v, as if it waited for the abandoned tasks", d)
			}
		})
	}
}

func TestAnUnlimitedWaitDoesNotFailOnTime(t *testing.T) {
	s, _, err := startSpec(t, (&waits{}).spec(Spec{IdleLimit: 0}), "-air",
		"-before", acptest.Script("spawn:b1:shell:sleep 600"), "-reply", "I'll wait.")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_, err = s.Prompt(ctx, "x")
	var idle *bgtask.IdleError
	if errors.As(err, &idle) || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err %v", err)
	}
}

func TestCancellingEndsTheWaitAtOnce(t *testing.T) {
	w := &waits{}
	s, _, err := startSpec(t, w.spec(Spec{IdleLimit: time.Hour}), "-air",
		"-before", acptest.Script("spawn:b1:shell:sleep 600"), "-reply", "I'll wait.")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := s.Prompt(ctx, "x")
		done <- err
	}()
	waitfor.WaitFor(t, "the turn to wait", func() bool {
		waiting, _ := w.heard()
		return len(waiting) > 0
	})
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the wait did not end when the context did")
	}
}

// bgtask's tests end a wait with nothing live on the tracker alone. This one
// adds that Session.Prompt over a real ACP session returns the turn at once,
// with no wait and no error, when the reply has no JSON and no task is live.
func TestNoJSONAndNothingLiveEndsTheTurn(t *testing.T) {
	s, _, err := startSpec(t, (&waits{}).spec(Spec{IdleLimit: time.Hour}), "-air", "-reply", "I give up.")
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.Prompt(context.Background(), "x")
	if err != nil || !strings.HasSuffix(turn.Text, "I give up.") {
		t.Fatalf("turn %q, err %v", turn.Text, err)
	}
}

// Updates of kinds the SDK does not know, which an AIR client gets, would
// otherwise decode as a tool call update: one that names a call the gate
// refused, in progress, would fail the step, and any would start a new
// message.
func TestUnknownUpdatesChangeNothing(t *testing.T) {
	s, _, err := startSpec(t, (&waits{}).spec(Spec{IdleLimit: time.Minute, ReadOnly: true}), "-air", "-ask", "execute",
		"-before", acptest.Script("say:First, ",
			`raw:{"sessionUpdate":"goal_update","toolCallId":"t-1-0","status":"in_progress","goal":"x"}`,
			`raw:{"sessionUpdate":"prompt_suggestion","toolCallId":"t-1-0","status":"in_progress","title":"y"}`,
			"spawn:b1:shell:make",
			`raw:{"sessionUpdate":"async_task_state_update","asyncTaskId":"b1","state":"completed","toolCallId":"t-1-0","status":"in_progress"}`),
		"-reply", `{"verdict":"ok"}`)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := s.Prompt(context.Background(), "x")
	if err != nil {
		t.Fatal(err)
	}
	// A task's end during the prompt is no message boundary either.
	if !strings.HasPrefix(turn.Text, "First, ") || !strings.HasSuffix(turn.Text, `{"verdict":"ok"}`) {
		t.Errorf("last message %q", turn.Text)
	}
}
