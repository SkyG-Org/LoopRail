package harness

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	acp "github.com/coder/acp-go-sdk"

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
// TestATaskThatNeverEndsFailsAfterTheIdleLimit with a Final reply and the
// agent's own turn live too: the turn has its answer, so it ends with no
// error at the idle limit, asks the harness to stop both tasks and the
// agent's turn, which it cancels when the harness does not stop it, names
// them in the log and in Abandoned, and the next prompt does not wait for
// them, also when the harness stopped none, or started an autonomous turn
// for each task's stop that never ends, after the agent's turn was asked to
// stop: those turns are stopped too, before the prompt returns.
func TestAnAnsweredTurnAbandonsItsTasksAfterTheIdleLimit(t *testing.T) {
	for _, tt := range []struct {
		name    string
		flags   []string
		note    string
		turn    string
		dropped int
	}{
		{"stopped", nil, "stopped", "stopped", 0},
		{"not stopped", []string{"-keep-tasks"}, "could not stop it: the harness did not stop it", "cancelled", 0},
		{"a turn for each stop", []string{"-stop-turn"}, "stopped", "stopped", 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := &waits{}
			s, stderr, err := startSpec(t, w.spec(Spec{IdleLimit: 300 * time.Millisecond}), append([]string{"-air",
				"-before", acptest.Script("spawn:b1:shell:sleep 600", "spawn:b2:monitor:watch the CI run", "turn:1"),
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
			if len(turn.Abandoned) != 3 || turn.Abandoned[0].ID != "b1" || turn.Abandoned[1].ID != "b2" || !turn.Abandoned[2].Turn() {
				t.Errorf("abandoned %+v", turn.Abandoned)
			}
			if !strings.HasSuffix(turn.Text, `Done. {"ok":true}`) {
				t.Errorf("last message %q", turn.Text)
			}
			lines := []string{"looprail: abandoned the agent's own turn: " + tt.turn + "\n"}
			for _, task := range []string{"sleep 600", "watch the CI run"} {
				lines = append(lines, fmt.Sprintf("looprail: abandoned background task %q: %s\n", task, tt.note))
			}
			for _, line := range lines {
				if !strings.Contains(stderr.String(), line) {
					t.Errorf("stderr has no %q: %s", line, stderr.String())
				}
			}
			const dropped = "looprail: abandoned an autonomous turn the agent started after its tasks were stopped: stopped\n"
			if n := strings.Count(stderr.String(), dropped); n != tt.dropped {
				t.Errorf("stderr has %d of %q, want %d: %s", n, dropped, tt.dropped, stderr.String())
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

// pipeSession is a Session for a test in a synctest bubble: its tracker's
// clock is the bubble's, and with an agent its connection goes over pipes to
// that agent, which the test's end closes.
func pipeSession(t *testing.T, agent acp.Agent, spec Spec) *Session {
	c := &client{applied: make(chan struct{}, 1), log: &syncBuffer{}}
	s := &Session{spec: spec, client: c, id: "s1", async: true, exited: make(chan struct{})}
	c.tasks = bgtask.New(bgtask.WithGrace(s.grace()))
	if agent != nil {
		toAgentR, toAgentW := io.Pipe()
		toClientR, toClientW := io.Pipe()
		s.conn = acp.NewClientSideConnection(c, toAgentW, toClientR)
		s.conn.SetLogger(slog.New(slog.DiscardHandler))
		acp.NewAgentSideConnection(agent, toClientW, toAgentR).SetLogger(slog.New(slog.DiscardHandler))
		t.Cleanup(func() {
			toAgentW.Close()
			toClientW.Close()
		})
	}
	return s
}

// hear hands the client a task update as the harness sends it.
func hear(s *Session, update string) {
	params := fmt.Sprintf(`{"sessionId":"s1","update":%s}`, update)
	s.client.HandleExtensionMethod(context.Background(), otherUpdate, json.RawMessage(params))
}

const (
	turnStarted = `{"sessionUpdate":"async_task_spawned","asyncTaskId":"autonomous-turn-1","taskType":"turn"}`
	turnEnded   = `{"sessionUpdate":"async_task_state_update","asyncTaskId":"autonomous-turn-1","state":"completed"}`
	// turnNote is an update of a turn that has ended, which leaves it so.
	turnNote = `{"sessionUpdate":"async_task_progress","asyncTaskId":"autonomous-turn-1","description":"more"}`
)

// settle decides whether a task reported late keeps the turn going. Each
// case runs on the bubble's clock, so when settle returns is exact: an
// update applied before the wait or during it, or a task live at the
// deadline though nothing woke the wait, keeps it; nothing by the deadline
// drops it, and an update after that is kept for the next look.
func TestSettleKeepsATaskReportedByTheDeadline(t *testing.T) {
	const grace = 10 * time.Second
	cause := errors.New("the harness exited")
	for _, tt := range []struct {
		name string
		// before runs before settle, and during halfway to the deadline.
		before, during func(s *Session, cancel context.CancelCauseFunc)
		busy           bool
		err            error
		took           time.Duration
	}{
		{name: "applied before the wait", busy: true, before: func(s *Session, _ context.CancelCauseFunc) {
			hear(s, turnStarted)
			hear(s, turnEnded)
		}},
		{name: "live before the wait", busy: true, before: func(s *Session, _ context.CancelCauseFunc) {
			s.client.tasks.Apply(bgtask.Update{Kind: bgtask.KindSpawned, ID: "b1"})
		}},
		{name: "applied during the wait", busy: true, took: grace / 2, during: func(s *Session, _ context.CancelCauseFunc) {
			hear(s, turnStarted)
			hear(s, turnEnded)
		}},
		{name: "live at the deadline with no signal", busy: true, took: grace, during: func(s *Session, _ context.CancelCauseFunc) {
			s.client.tasks.Apply(bgtask.Update{Kind: bgtask.KindSpawned, ID: "b1"})
		}},
		{name: "nothing by the deadline", took: grace},
		{name: "cancelled", err: cause, took: grace / 2, during: func(_ *Session, cancel context.CancelCauseFunc) {
			cancel(cause)
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := pipeSession(t, nil, Spec{Grace: grace})
				ctx, cancel := context.WithCancelCause(context.Background())
				defer cancel(nil)
				if tt.before != nil {
					tt.before(s, cancel)
				}
				if tt.during != nil {
					go func() {
						time.Sleep(grace / 2)
						tt.during(s, cancel)
					}()
				}
				start := time.Now()
				busy, err := s.settle(ctx, start.Add(grace))
				if took := time.Since(start); busy != tt.busy || !errors.Is(err, tt.err) || took != tt.took {
					t.Fatalf("busy %v, err %v after %v; want %v, %v after %v", busy, err, took, tt.busy, tt.err, tt.took)
				}
				if tt.busy || tt.err != nil {
					return
				}
				hear(s, turnStarted)
				if busy || len(s.client.applied) != 1 {
					t.Fatalf("a late update: busy %v, %d signals buffered", busy, len(s.client.applied))
				}
				if busy, err := s.settle(ctx, time.Now().Add(grace)); !busy || err != nil {
					t.Errorf("the next look: busy %v, err %v; want the late update kept", busy, err)
				}
			})
		})
	}
}

// waitTasks waits for a task yet to be reported until one grace after the
// prompt, or after something was last live, with no idle limit too: an
// update that leaves nothing live does not move that deadline.
func TestTheWaitForALateTaskEndsAtItsDeadline(t *testing.T) {
	const grace = 10 * time.Second
	for _, tt := range []struct {
		name    string
		updates []string
		took    time.Duration
	}{
		{"updates that leave nothing live", []string{turnNote, turnNote, turnNote, turnNote, turnNote}, grace},
		// The task ends at 8s, its turn is awaited one grace, then a task to
		// be reported one grace more.
		{"a task live for a while", []string{`{"sessionUpdate":"async_task_spawned","asyncTaskId":"b1"}`,
			`{"sessionUpdate":"async_task_state_update","asyncTaskId":"b1","state":"completed"}`}, 8*time.Second + 2*grace},
	} {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				s := pipeSession(t, &stopAgent{}, Spec{Grace: grace, Final: endsWithJSON})
				s.client.tasks.Apply(bgtask.Update{Kind: bgtask.KindSpawned, ID: "autonomous-turn-1", Type: bgtask.TurnType})
				s.client.tasks.Apply(bgtask.Update{Kind: bgtask.KindState, ID: "autonomous-turn-1", State: "completed"})
				sent := make(chan struct{})
				go func() {
					defer close(sent)
					for _, u := range tt.updates {
						time.Sleep(4 * time.Second)
						hear(s, u)
					}
				}()
				start := time.Now()
				abandoned, err := s.waitTasks(context.Background())
				if took := time.Since(start); abandoned != nil || err != nil || took != tt.took {
					t.Errorf("abandoned %+v, err %v after %v; want none after %v", abandoned, err, took, tt.took)
				}
				<-sent
			})
		})
	}
}

// stopAgent is a harness whose stops never answer, and which counts the
// session/cancel notifications it gets.
type stopAgent struct {
	acp.Agent
	cancels atomic.Int32
}

func (a *stopAgent) HandleExtensionMethod(ctx context.Context, _ string, _ json.RawMessage) (any, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func (a *stopAgent) Cancel(context.Context, acp.CancelNotification) error {
	a.cancels.Add(1)
	return nil
}

// Abandoning N tasks the harness does not stop takes one stopWait, not N:
// the stops go out at once. The agent's own turn, not stopped, is
// cancelled with no wait left for the harness to report its end, and the
// log names each task in the order they started.
func TestAbandonStopsTheTasksAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		agent := &stopAgent{}
		s := pipeSession(t, agent, Spec{})
		for _, id := range []string{"b1", "b2", "b3"} {
			s.client.tasks.Apply(bgtask.Update{Kind: bgtask.KindSpawned, ID: id, Description: "task " + id})
		}
		s.client.tasks.Apply(bgtask.Update{Kind: bgtask.KindSpawned, ID: "autonomous-turn-1", Type: bgtask.TurnType})
		start := time.Now()
		s.abandon(context.Background(), s.client.tasks.Live())
		if took := time.Since(start); took != stopWait {
			t.Errorf("abandon took %v, want one stopWait, %v", took, stopWait)
		}
		synctest.Wait()
		if n := agent.cancels.Load(); n != 1 {
			t.Errorf("%d session/cancel, want 1", n)
		}
		if live := s.client.tasks.Live(); len(live) > 0 {
			t.Errorf("still live %+v", live)
		}
		var lines []string
		for _, line := range strings.Split(strings.TrimSpace(s.client.log.(*syncBuffer).String()), "\n") {
			note, _, _ := strings.Cut(line, ": could not stop it")
			lines = append(lines, note)
		}
		want := []string{`looprail: abandoned background task "task b1"`, `looprail: abandoned background task "task b2"`,
			`looprail: abandoned background task "task b3"`, "looprail: abandoned the agent's own turn: cancelled, though the harness did not report the turn ended"}
		if !slices.Equal(lines, want) {
			t.Errorf("log %q, want %q", lines, want)
		}
	})
}

// An autonomous turn the agent starts after abandon returned is stopped,
// and the next prompt opens only once that stop, its session/cancel
// included, is done, so the cancel cannot reach the prompt's turn. A stop
// that starts once a prompt is open sends no session/cancel, and nothing of
// either stop is left behind.
func TestTheNextPromptWaitsForTheStopOfADroppedTurn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		agent := &stopAgent{}
		s := pipeSession(t, agent, Spec{})
		s.client.onDropped = s.stopDropped
		s.client.tasks.Apply(bgtask.Update{Kind: bgtask.KindSpawned, ID: "b1"})
		s.abandon(context.Background(), s.client.tasks.Live())
		hear(s, turnStarted)
		start := time.Now()
		s.promptStarted(context.Background())
		if took := time.Since(start); took != stopWait {
			t.Errorf("the prompt opened after %v, want once the stop's stopWait ran out, %v", took, stopWait)
		}
		if n := agent.cancels.Load(); n != 1 {
			t.Fatalf("%d session/cancel before the prompt opened, want 1", n)
		}
		s.stopDropped([]bgtask.Task{{ID: "autonomous-turn-2", Type: bgtask.TurnType}})
		s.waitDropped(context.Background())
		synctest.Wait()
		if n := agent.cancels.Load(); n != 1 {
			t.Errorf("%d session/cancel, want none sent once the prompt opened", n)
		}
		if len(s.dropStops) > 0 {
			t.Errorf("%d stops left behind", len(s.dropStops))
		}
		log := s.client.log.(*syncBuffer).String()
		for _, line := range []string{
			"looprail: abandoned an autonomous turn the agent started after its tasks were stopped: cancelled, though the harness did not report the turn ended\n",
			"looprail: abandoned an autonomous turn the agent started after its tasks were stopped: could not stop it: ",
		} {
			if !strings.Contains(log, line) {
				t.Errorf("the log has no %q: %s", line, log)
			}
		}
	})
}
