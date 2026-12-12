// Package bgtask follows the background work an ACP agent reports with the
// AIR asyncTasks extension, which claude-agent-acp speaks: background Bash
// and Monitor tasks, and the autonomous turns that their notifications start
// after the prompt has ended. looprail, and any other program that drives an
// ACP agent, uses it to tell whether a turn is still live when session/prompt
// returns.
//
// Background subagents are not in it: the client never declares the AIR
// backgroundSubagents capability, so a subagent keeps holding the prompt.
package bgtask

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	// Capability is the AIR capability that turns the task updates on.
	Capability = "asyncTasks"
	// StopMethod stops one task without cancelling the prompt.
	StopMethod = "_session/async_task/stop"
	// DefaultIdleLimit is how long a wait may go without an update.
	DefaultIdleLimit = time.Hour
	// DefaultGrace is how long a finished task's autonomous turn may take to
	// start. The adapter publishes the task's end before the turn its
	// notification starts, so nothing is live for a moment in between.
	DefaultGrace = 15 * time.Second
	// DefaultQuiet is how long an autonomous turn that is not announced as a
	// task (claude-agent-acp before 0.99) may go without sending anything
	// before it is taken to have ended.
	DefaultQuiet = time.Minute
)

const airVersion = 1

// ClientMeta returns meta, a client's capabilities _meta, with the AIR
// asyncTasks capability declared. meta is not changed.
func ClientMeta(meta map[string]any) map[string]any {
	out := make(map[string]any, len(meta)+1)
	for k, v := range meta {
		out[k] = v
	}
	jb, _ := out["jetbrains"].(map[string]any)
	jb = cloneMap(jb)
	air := cloneMap(asMap(jb["air"]))
	air["version"] = airVersion
	caps, _ := air["capabilities"].([]any)
	if !slices.Contains(caps, any(Capability)) {
		caps = append(slices.Clone(caps), Capability)
	}
	air["capabilities"] = caps
	jb["air"] = air
	out["jetbrains"] = jb
	return out
}

// Advertised reports whether an agent's initialize _meta advertises the
// asyncTasks capability.
func Advertised(meta map[string]any) bool {
	air := asMap(asMap(meta["jetbrains"])["air"])
	caps, _ := air["capabilities"].([]any)
	return slices.Contains(caps, any(Capability))
}

// AdvertisedJSON is Advertised for the raw initialize result's _meta.
func AdvertisedJSON(meta json.RawMessage) bool {
	var m map[string]any
	if json.Unmarshal(meta, &m) != nil {
		return false
	}
	return Advertised(m)
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func cloneMap(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// The sessionUpdate kinds of the task lifecycle.
const (
	KindSpawned  = "async_task_spawned"
	KindProgress = "async_task_progress"
	KindState    = "async_task_state_update"
)

// IsKind reports whether a sessionUpdate kind belongs to the task lifecycle.
func IsKind(kind string) bool {
	return kind == KindSpawned || kind == KindProgress || kind == KindState
}

// Update is one task lifecycle update. Empty fields were not sent.
type Update struct {
	Kind        string `json:"kind"`
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
	State       string `json:"state,omitempty"`
	Summary     string `json:"summary,omitempty"`
	ToolCallID  string `json:"tool_call_id,omitempty"`
}

// Parse reads the update object of a session/update notification. It
// reports false for any other kind, or one without a task id.
func Parse(update json.RawMessage) (Update, bool) {
	var w struct {
		Kind        string `json:"sessionUpdate"`
		ID          string `json:"asyncTaskId"`
		Name        string `json:"name"`
		Type        string `json:"taskType"`
		Description string `json:"description"`
		State       string `json:"state"`
		Summary     string `json:"summary"`
		ToolCallID  string `json:"toolCallId"`
	}
	if json.Unmarshal(update, &w) != nil || !IsKind(w.Kind) || w.ID == "" {
		return Update{}, false
	}
	return Update(w), true
}

// TurnType is the taskType of the task that stands for an autonomous turn.
const TurnType = "turn"

// Task is one task as the tracker last heard of it.
type Task struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
	State       string `json:"state"`
	Summary     string `json:"summary,omitempty"`
	ToolCallID  string `json:"tool_call_id,omitempty"`
}

// Turn reports whether the task stands for an autonomous turn.
func (t Task) Turn() bool { return t.Type == TurnType }

// Terminal reports whether the task has ended.
func (t Task) Terminal() bool { return terminal(t.State) }

func terminal(state string) bool {
	return state == "completed" || state == "failed" || state == "stopped"
}

// Label is how a person is told of the task: its description, or its name.
func (t Task) Label() string {
	if t.Turn() {
		return "the agent's own turn"
	}
	for _, s := range []string{t.Description, t.Name, t.ID} {
		if s = strings.TrimSpace(firstLine(s)); s != "" {
			return clip(s, 80)
		}
	}
	return t.ID
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return s
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// Tracker holds a session's tasks and says whether its turn is still live.
// The zero value is not ready: use New.
type Tracker struct {
	grace time.Duration
	quiet time.Duration
	now   func() time.Time

	mu    sync.Mutex
	tasks map[string]*Task
	order []string
	// expect is when the autonomous turn that a finished task's
	// notification starts is no longer awaited.
	expect time.Time
	// prompting is set while a prompt is open: the agent reads a task's
	// notification in that turn, and what it sends is the prompt's.
	prompting bool
	// announces is set once the agent has reported a turn of its own as a
	// task: its turns then say when they end, and no quiet window is needed.
	announces bool
	// dropping is set from Abandon until the next prompt ends: an
	// autonomous turn the agent starts then answers an abandoned task's
	// stop, and holds nothing. It lasts through that prompt, since the
	// turn's update may be heard after the prompt went out, and the agent
	// starts no turn of its own while a prompt is open.
	dropping bool
	// dropped holds the autonomous turns taken as stopped while dropping,
	// outside a prompt, until Dropped hands them out: the agent still runs
	// them until it is asked to stop them.
	dropped []Task
	last    time.Time
	seen    bool
	change  chan struct{}
}

// Option changes a Tracker.
type Option func(*Tracker)

// WithGrace sets how long a finished task's autonomous turn is awaited.
func WithGrace(d time.Duration) Option { return func(t *Tracker) { t.grace = d } }

// WithQuiet sets how long an unannounced autonomous turn may be silent.
func WithQuiet(d time.Duration) Option { return func(t *Tracker) { t.quiet = d } }

// WithClock sets the tracker's clock.
func WithClock(now func() time.Time) Option { return func(t *Tracker) { t.now = now } }

// New returns an empty tracker.
func New(opts ...Option) *Tracker {
	t := &Tracker{grace: DefaultGrace, quiet: DefaultQuiet, now: time.Now, tasks: map[string]*Task{}, change: make(chan struct{})}
	for _, o := range opts {
		o(t)
	}
	t.last = t.now()
	return t
}

// Apply records a task update. It reports whether the update started an
// autonomous turn, whose messages follow.
func (t *Tracker) Apply(u Update) (turnStarted bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.seen = true
	now := t.now()
	t.last = now
	task := t.tasks[u.ID]
	if task == nil {
		task = &Task{ID: u.ID, State: "running"}
		t.tasks[u.ID] = task
		t.order = append(t.order, u.ID)
	}
	was := task.Terminal()
	set := func(dst *string, v string) {
		if v != "" {
			*dst = v
		}
	}
	set(&task.Name, u.Name)
	set(&task.Type, u.Type)
	set(&task.Description, u.Description)
	set(&task.State, u.State)
	set(&task.Summary, u.Summary)
	set(&task.ToolCallID, u.ToolCallID)
	if task.State == "pending" || task.State == "paused" {
		task.State = "running"
	}
	switch {
	case u.Kind == KindSpawned && task.Turn() && t.dropping:
		task.State = "stopped"
		if !t.prompting {
			t.dropped = append(t.dropped, *task)
		}
	case u.Kind == KindSpawned && task.Turn():
		t.announces = true
		t.expect = time.Time{}
		turnStarted = true
	case !was && task.Terminal() && !task.Turn():
		t.expect = now.Add(t.grace)
	}
	t.signal()
	return turnStarted
}

// Touch records that the session sent something, which resets the idle
// time.
func (t *Tracker) Touch() { t.touch(false) }

// Working is Touch for what the model itself sends: a message, a thought or
// a tool call. When the prompt has ended and a finished task's autonomous
// turn is awaited, it is that turn's: an adapter that does not announce its
// turns as tasks (claude-agent-acp before 0.99) is known to work only by
// what it sends, so the turn is held live until it has been quiet a while.
// During a prompt nothing is extended, so a task that ended early in the
// prompt, whose notification the prompt's turn read, holds nothing after it.
// Nor is it once the agent has announced a turn, since its turns then say
// when they end.
func (t *Tracker) Working() { t.touch(true) }

func (t *Tracker) touch(working bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	t.last = now
	if working && !t.prompting && !t.announces && now.Before(t.expect) {
		if until := now.Add(t.quiet); until.After(t.expect) {
			t.expect = until
		}
	}
	t.signal()
}

// PromptStarted records that a prompt went out: the agent reads any task
// notification in that prompt's turn, so no autonomous turn is awaited.
func (t *Tracker) PromptStarted() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.expect = time.Time{}
	t.prompting = true
	t.last = t.now()
	t.signal()
}

// PromptEnded records that the prompt's response came: what the agent sends
// from now on belongs to an autonomous turn.
func (t *Tracker) PromptEnded() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.prompting = false
	t.dropping = false
	t.signal()
}

// Prompting reports whether a prompt is open.
func (t *Tracker) Prompting() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.prompting
}

// Forget marks the tasks as stopped without awaiting a turn for them: a
// cancelled turn's tasks, including one the agent would not stop, no longer
// hold the session's later turns.
func (t *Tracker) Forget(ids ...string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, id := range ids {
		if task := t.tasks[id]; task != nil && !task.Terminal() {
			task.State = "stopped"
		}
	}
	t.expect = time.Time{}
	t.signal()
}

// Abandon is Forget for the tasks a turn that has its answer gives up on,
// before they are asked to stop: until the next prompt ends, an autonomous
// turn the agent starts, as it may for a task's stop, is taken as stopped
// too, so that no later turn waits for it. Call it after the prompt ended.
func (t *Tracker) Abandon(ids ...string) {
	t.Forget(ids...)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.dropping = true
}

// Dropped returns the autonomous turns Apply took as stopped since the last
// call, after Abandon and outside a prompt, which the agent still runs.
func (t *Tracker) Dropped() []Task {
	t.mu.Lock()
	defer t.mu.Unlock()
	d := t.dropped
	t.dropped = nil
	return d
}

func (t *Tracker) signal() {
	close(t.change)
	t.change = make(chan struct{})
}

// Seen reports whether the agent has sent any task update in the session,
// which shows it speaks the extension.
func (t *Tracker) Seen() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.seen
}

// Live returns the tasks that have not ended, in the order they started.
func (t *Tracker) Live() []Task {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.live()
}

func (t *Tracker) live() []Task {
	var out []Task
	for _, id := range t.order {
		if task := t.tasks[id]; !task.Terminal() {
			out = append(out, *task)
		}
	}
	return out
}

// Tasks returns every task heard of, in the order they started.
func (t *Tracker) Tasks() []Task {
	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Task, 0, len(t.order))
	for _, id := range t.order {
		out = append(out, *t.tasks[id])
	}
	return out
}

// Busy reports whether the turn is still live: a task or an autonomous turn
// runs, or a task just ended and the turn its notification starts is
// awaited.
func (t *Tracker) Busy() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.busy()
}

func (t *Tracker) busy() bool {
	return len(t.live()) > 0 || t.now().Before(t.expect)
}

// Waiting says what a live turn waits for, such as "2 background tasks:
// looprail-dev test, sleep 60", or "" when nothing is live.
func (t *Tracker) Waiting() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return Describe(t.live(), t.now().Before(t.expect))
}

// Describe says what a wait waits for: the live tasks, and whether a
// finished task's autonomous turn is awaited.
func Describe(live []Task, awaited bool) string {
	var labels []string
	turn := false
	for _, task := range live {
		if task.Turn() {
			turn = true
			continue
		}
		labels = append(labels, task.Label())
	}
	switch {
	case len(labels) == 0 && turn:
		return "the agent, which carries on after its background task"
	case len(labels) == 0 && awaited:
		return "the agent to carry on after its background task"
	case len(labels) == 0:
		return ""
	}
	noun := "background tasks"
	if len(labels) == 1 {
		noun = "background task"
	}
	return fmt.Sprintf("%d %s: %s", len(labels), noun, strings.Join(labels, ", "))
}

// IdleError ends a wait that went IdleLimit without an update.
type IdleError struct {
	Limit time.Duration
	// For is what the wait waited for, as Waiting says it.
	For  string
	Live []Task
}

func (e *IdleError) Error() string {
	return fmt.Sprintf("waited %s with no update for %s", FormatLimit(e.Limit), e.For)
}

// Wait blocks while the turn is live. It returns nil once nothing is live,
// an IdleError when limit passes with no update (never when limit is 0, which
// is unlimited), or the context's error.
func (t *Tracker) Wait(ctx context.Context, limit time.Duration) error {
	for {
		t.mu.Lock()
		if !t.busy() {
			t.mu.Unlock()
			return nil
		}
		now := t.now()
		var wake time.Duration = -1
		if now.Before(t.expect) {
			wake = t.expect.Sub(now)
		}
		if limit > 0 {
			idle := now.Sub(t.last)
			if idle >= limit {
				err := &IdleError{Limit: limit, For: Describe(t.live(), now.Before(t.expect)), Live: t.live()}
				t.mu.Unlock()
				return err
			}
			if left := limit - idle; wake < 0 || left < wake {
				wake = left
			}
		}
		change := t.change
		t.mu.Unlock()
		if err := sleep(ctx, change, wake); err != nil {
			return err
		}
	}
}

// sleep waits for a change, for wake to pass (never when it is negative) or
// for the context to end.
func sleep(ctx context.Context, change <-chan struct{}, wake time.Duration) error {
	var timer <-chan time.Time
	if wake >= 0 {
		tm := time.NewTimer(wake)
		defer tm.Stop()
		timer = tm.C
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-change:
	case <-timer:
	}
	return nil
}

// LimitPattern is the form of a duration ParseLimit reads: a number and a
// unit, or several, as 1h30m. It is stricter than time.ParseDuration, which
// also takes .5h or a sign, so a looprail's schema can say the same.
var LimitPattern = regexp.MustCompile(`^([0-9]+(\.[0-9]+)?(ns|us|µs|ms|s|m|h))+$`)

// ParseLimit reads an idle limit: a Go duration such as 30m or 2h, or
// "unlimited", which is 0.
func ParseLimit(s string) (time.Duration, error) {
	if s == "unlimited" {
		return 0, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 || !LimitPattern.MatchString(s) {
		return 0, fmt.Errorf("%q is not a duration such as 30m or 2h, or unlimited", s)
	}
	return d, nil
}

// FormatLimit writes a limit as ParseLimit reads it.
func FormatLimit(d time.Duration) string {
	if d <= 0 {
		return "unlimited"
	}
	switch {
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour)
	case d%time.Minute == 0:
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	return d.String()
}
