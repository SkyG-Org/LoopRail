package bgtask

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func parse(t *testing.T, s string) Update {
	t.Helper()
	u, ok := Parse(json.RawMessage(s))
	if !ok {
		t.Fatalf("Parse(%s) failed", s)
	}
	return u
}

func TestClientMetaDeclaresAsyncTasksAndKeepsTheRest(t *testing.T) {
	in := map[string]any{"goose": map[string]any{"customNotifications": true}}
	out := ClientMeta(in)
	if _, ok := in["jetbrains"]; ok {
		t.Fatal("ClientMeta changed its argument")
	}
	if out["goose"] == nil {
		t.Fatal("ClientMeta dropped the goose meta")
	}
	b, _ := json.Marshal(out)
	var back map[string]any
	json.Unmarshal(b, &back)
	if !Advertised(back) {
		t.Fatalf("meta %s does not declare asyncTasks", b)
	}
	if !strings.Contains(string(b), `"version":1`) {
		t.Fatalf("meta %s has no AIR version", b)
	}
	if strings.Contains(string(b), "backgroundSubagents") {
		t.Fatal("meta declares backgroundSubagents")
	}
}

func TestAdvertisedJSON(t *testing.T) {
	if !AdvertisedJSON(json.RawMessage(`{"jetbrains":{"air":{"version":1,"capabilities":["sessionFailure","asyncTasks"]}}}`)) {
		t.Fatal("asyncTasks not seen")
	}
	if AdvertisedJSON(json.RawMessage(`{"steering":{"supported":true}}`)) || AdvertisedJSON(nil) {
		t.Fatal("asyncTasks seen where there is none")
	}
}

func TestParseIgnoresOtherKinds(t *testing.T) {
	for _, s := range []string{`{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"x"}}`, `{"sessionUpdate":"async_task_spawned"}`, `not json`} {
		if _, ok := Parse(json.RawMessage(s)); ok {
			t.Errorf("Parse(%s) took it", s)
		}
	}
}

func TestBackgroundTaskThenAutonomousTurn(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	tr := New(WithClock(c.now), WithGrace(10*time.Second))
	if tr.Busy() {
		t.Fatal("an empty tracker is busy")
	}
	tr.Apply(parse(t, `{"sessionUpdate":"async_task_spawned","asyncTaskId":"b1","name":"Bash","taskType":"shell","description":"looprail-dev test affected","toolCallId":"tc1"}`))
	if !tr.Busy() {
		t.Fatal("a running task is not busy")
	}
	if got := tr.Waiting(); got != "1 background task: looprail-dev test affected" {
		t.Fatalf("Waiting = %q", got)
	}
	tr.Apply(parse(t, `{"sessionUpdate":"async_task_state_update","asyncTaskId":"b1","state":"completed","summary":"ok"}`))
	if !tr.Busy() {
		t.Fatal("not busy in the gap before the autonomous turn")
	}
	if got := tr.Waiting(); got != "the agent to carry on after its background task" {
		t.Fatalf("Waiting in the gap = %q", got)
	}
	started := tr.Apply(parse(t, `{"sessionUpdate":"async_task_spawned","asyncTaskId":"autonomous-turn-1","name":"Claude is working","taskType":"turn"}`))
	if !started {
		t.Fatal("the turn's spawn did not report a turn")
	}
	c.add(time.Minute)
	if !tr.Busy() {
		t.Fatal("not busy during the autonomous turn")
	}
	tr.Apply(parse(t, `{"sessionUpdate":"async_task_state_update","asyncTaskId":"autonomous-turn-1","state":"completed"}`))
	if tr.Busy() {
		t.Fatal("busy after the autonomous turn ended")
	}
	if len(tr.Tasks()) != 2 || !tr.Seen() {
		t.Fatalf("Tasks = %v", tr.Tasks())
	}
}

func TestGraceRunsOut(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	tr := New(WithClock(c.now), WithGrace(10*time.Second))
	tr.Apply(Update{Kind: KindSpawned, ID: "m", Type: "monitor", Name: "Monitor"})
	tr.Apply(Update{Kind: KindState, ID: "m", State: "stopped"})
	if !tr.Busy() {
		t.Fatal("not busy right after the task ended")
	}
	c.add(11 * time.Second)
	if tr.Busy() {
		t.Fatal("busy after the grace")
	}
}

func TestUpdatesAfterThePromptExtendTheWait(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	tr := New(WithClock(c.now), WithGrace(10*time.Second), WithQuiet(20*time.Second))
	tr.Apply(Update{Kind: KindSpawned, ID: "b"})
	tr.Apply(Update{Kind: KindState, ID: "b", State: "completed"})
	// The turn starts within the grace, and then may pause longer than it.
	c.add(5 * time.Second)
	tr.Working()
	for range 4 {
		c.add(15 * time.Second)
		tr.Working()
	}
	if !tr.Busy() {
		t.Fatal("a turn that keeps sending was given up")
	}
	c.add(21 * time.Second)
	if tr.Busy() {
		t.Fatal("busy after the agent went quiet")
	}
	tr.Working()
	if tr.Busy() {
		t.Fatal("a Touch after the wait ran out made it busy again")
	}
}

func TestUpdatesDuringThePromptExtendNothing(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	tr := New(WithClock(c.now), WithGrace(10*time.Second), WithQuiet(time.Minute))
	tr.PromptStarted()
	tr.Apply(Update{Kind: KindSpawned, ID: "b"})
	tr.Apply(Update{Kind: KindState, ID: "b", State: "completed"})
	for range 3 {
		c.add(4 * time.Second)
		tr.Working()
	}
	tr.PromptEnded()
	if tr.Busy() {
		t.Fatal("a task that ended early in the prompt holds the turn after it")
	}
}

func TestPromptStartedDropsTheAwaitedTurn(t *testing.T) {
	tr := New()
	tr.Apply(Update{Kind: KindSpawned, ID: "b"})
	tr.Apply(Update{Kind: KindState, ID: "b", State: "failed"})
	tr.PromptStarted()
	if tr.Busy() {
		t.Fatal("busy after a prompt took the notification")
	}
}

func TestWaitReturnsWhenTheTurnEnds(t *testing.T) {
	tr := New(WithGrace(time.Hour))
	tr.Apply(Update{Kind: KindSpawned, ID: "b", Description: "sleep 1"})
	done := make(chan error, 1)
	go func() { done <- tr.Wait(context.Background(), time.Hour) }()
	tr.Apply(Update{Kind: KindState, ID: "b", State: "completed"})
	tr.Apply(Update{Kind: KindSpawned, ID: "turn", Type: TurnType})
	tr.Apply(Update{Kind: KindState, ID: "turn", State: "completed"})
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Wait did not return")
	}
}

func TestWaitFailsWhenIdle(t *testing.T) {
	tr := New()
	tr.Apply(Update{Kind: KindSpawned, ID: "b", Description: "looprail-dev test affected"})
	tr.Apply(Update{Kind: KindSpawned, ID: "c", Name: "Monitor", Type: "monitor"})
	err := tr.Wait(context.Background(), 30*time.Millisecond)
	var idle *IdleError
	if !errors.As(err, &idle) {
		t.Fatalf("Wait = %v, want an IdleError", err)
	}
	want := "with no update for 2 background tasks: looprail-dev test affected, Monitor"
	if !strings.Contains(err.Error(), want) || len(idle.Live) != 2 {
		t.Fatalf("error %q does not say %q", err, want)
	}
}

// TestForgetEndsTheWait forgets a live task, and another that ended and
// whose autonomous turn is awaited: nothing is live or awaited after, and a
// wait returns at once, while a task that ended keeps its own state.
func TestForgetEndsTheWait(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	tr := New(WithClock(c.now), WithGrace(10*time.Second))
	tr.Apply(Update{Kind: KindSpawned, ID: "b", Description: "sleep 600"})
	tr.Apply(Update{Kind: KindSpawned, ID: "m", Type: "monitor", Name: "Monitor"})
	tr.Apply(Update{Kind: KindState, ID: "m", State: "completed"})
	tr.Forget("b", "m", "unknown")
	if tr.Busy() || len(tr.Live()) > 0 {
		t.Fatalf("busy %v, live %+v after Forget", tr.Busy(), tr.Live())
	}
	if err := tr.Wait(context.Background(), time.Second); err != nil {
		t.Fatalf("Wait = %v", err)
	}
	tasks := tr.Tasks()
	if len(tasks) != 2 || tasks[0].State != "stopped" || tasks[1].State != "completed" {
		t.Errorf("tasks %+v", tasks)
	}
}

// TestAbandonDropsTheTurnsOfTheStop abandons a live task: the autonomous
// turns the agent starts for its stop, before the next prompt or during it,
// are taken as stopped, and one it starts after that prompt ended holds the
// wait again. Dropped hands out once each turn started outside a prompt,
// which the agent still runs; one started during the prompt is not, since
// stopping it could stop the prompt's own turn.
func TestAbandonDropsTheTurnsOfTheStop(t *testing.T) {
	tr := New()
	tr.Apply(Update{Kind: KindSpawned, ID: "b", Description: "sleep 600"})
	tr.PromptEnded()
	tr.Abandon("b")
	tr.Apply(Update{Kind: KindState, ID: "b", State: "stopped"})
	if tr.Apply(Update{Kind: KindSpawned, ID: "turn-1", Type: TurnType}) {
		t.Error("a dropped turn is reported started")
	}
	if d := tr.Dropped(); len(d) != 1 || d[0].ID != "turn-1" || !d[0].Turn() {
		t.Errorf("dropped %+v, want turn-1", d)
	}
	if d := tr.Dropped(); len(d) > 0 {
		t.Errorf("dropped %+v handed out twice", d)
	}
	tr.PromptStarted()
	tr.Apply(Update{Kind: KindSpawned, ID: "turn-2", Type: TurnType})
	if tr.Busy() || len(tr.Live()) > 0 {
		t.Fatalf("busy %v, live %+v before the next prompt ended", tr.Busy(), tr.Live())
	}
	if d := tr.Dropped(); len(d) > 0 {
		t.Errorf("dropped %+v during the prompt", d)
	}
	tr.PromptEnded()
	tr.Apply(Update{Kind: KindSpawned, ID: "turn-3", Type: TurnType})
	if live := tr.Live(); len(live) != 1 || live[0].ID != "turn-3" {
		t.Errorf("live %+v after the next prompt ended, want turn-3", live)
	}
}

func TestWaitUnlimitedEndsOnlyWithTheContext(t *testing.T) {
	tr := New()
	tr.Apply(Update{Kind: KindSpawned, ID: "b"})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := tr.Wait(ctx, 0); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait = %v", err)
	}
}

func TestTouchKeepsAWaitAlive(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	tr := New(WithClock(c.now))
	tr.Apply(Update{Kind: KindSpawned, ID: "b"})
	c.add(50 * time.Minute)
	tr.Touch()
	c.add(50 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if err := tr.Wait(ctx, time.Hour); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Wait = %v, want it still waiting", err)
	}
	c.add(11 * time.Minute)
	if err := tr.Wait(context.Background(), time.Hour); err == nil {
		t.Fatal("Wait did not fail after an idle hour")
	}
}

func TestLimits(t *testing.T) {
	for in, want := range map[string]time.Duration{"30m": 30 * time.Minute, "2h": 2 * time.Hour, "unlimited": 0, "90s": 90 * time.Second} {
		got, err := ParseLimit(in)
		if err != nil || got != want {
			t.Errorf("ParseLimit(%q) = %v, %v", in, got, err)
		}
		if back, _ := ParseLimit(FormatLimit(got)); back != got {
			t.Errorf("FormatLimit(%v) = %q does not read back", got, FormatLimit(got))
		}
	}
	for _, in := range []string{"", "soon", "-1h", "0s", " 30m", ".5h", "1.h"} {
		if _, err := ParseLimit(in); err == nil {
			t.Errorf("ParseLimit(%q) took it", in)
		}
	}
	if FormatLimit(30*time.Minute) != "30m" || FormatLimit(time.Hour) != "1h" || FormatLimit(0) != "unlimited" {
		t.Error("FormatLimit")
	}
}

// An agent that announces its turns says when they end, and what it sends
// that is not the model's (a title, a prompt suggestion, a usage count) is
// no sign of a turn: neither holds the wait past the grace.
func TestNoQuietWindowForAnnouncedTurnsOrBookkeeping(t *testing.T) {
	c := &clock{t: time.Unix(1000, 0)}
	tr := New(WithClock(c.now), WithGrace(10*time.Second), WithQuiet(time.Minute))
	tr.Apply(Update{Kind: KindState, ID: "b", State: "completed"})
	c.add(5 * time.Second)
	tr.Touch()
	c.add(6 * time.Second)
	if tr.Busy() {
		t.Fatal("a bookkeeping update held the wait past the grace")
	}
	tr.Apply(Update{Kind: KindSpawned, ID: "autonomous-turn-1", Type: TurnType})
	tr.Apply(Update{Kind: KindState, ID: "autonomous-turn-1", State: "completed"})
	tr.Apply(Update{Kind: KindState, ID: "c", State: "completed"})
	c.add(5 * time.Second)
	tr.Working()
	c.add(6 * time.Second)
	if tr.Busy() {
		t.Fatal("the quiet window held an agent that announces its turns")
	}
}

// A task's label is the first line of its description that is not blank,
// cut to 80 characters.
func TestALabelIsTheFirstLineCut(t *testing.T) {
	long := Task{ID: "t1", Description: "\n  \n" + strings.Repeat("é", 100) + "\nsecond"}
	if got, want := long.Label(), strings.Repeat("é", 79)+"…"; got != want {
		t.Errorf("Label = %q, want %q", got, want)
	}
}
