package harness

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	acp "github.com/coder/acp-go-sdk"

	"github.com/SkyG-Org/Looprail/looprail/bgtask"
)

// otherUpdate is the method a session/update notification of a kind the SDK
// does not know is renamed to before the SDK reads it.
const otherUpdate = "_looprail/session_update"

// sdkKinds are the sessionUpdate kinds acp-go-sdk decodes. It does not drop
// any other kind: it guesses a variant from the update's fields, so an
// async_task_state_update with a toolCallId would reach SessionUpdate as a
// tool call update.
var sdkKinds = map[string]bool{
	"user_message_chunk": true, "agent_message_chunk": true, "agent_thought_chunk": true,
	"tool_call": true, "tool_call_update": true, "plan": true, "plan_update": true, "plan_removed": true,
	"available_commands_update": true, "current_mode_update": true, "config_option_update": true,
	"session_info_update": true, "usage_update": true,
}

// updateFilter renames each session/update notification of a kind the SDK
// does not know to otherUpdate, which reaches HandleExtensionMethod through
// the same queue as the other notifications, so the task updates keep their
// place among the message chunks.
type updateFilter struct {
	r   *bufio.Reader
	buf []byte
	err error
	// long is set inside a line longer than the reader's buffer, which is
	// passed on as it comes: no task update is that long, and holding it
	// whole would hold whatever the harness sends.
	long bool
}

func newUpdateFilter(r io.Reader) *updateFilter {
	return &updateFilter{r: bufio.NewReaderSize(r, 1<<20)}
}

func (f *updateFilter) Read(p []byte) (int, error) {
	for len(f.buf) == 0 && f.err == nil {
		chunk, err := f.r.ReadSlice('\n')
		whole := !f.long && err == nil
		f.long = errors.Is(err, bufio.ErrBufferFull)
		if f.long {
			err = nil
		}
		if whole {
			f.buf = renameUpdate(chunk)
		} else {
			f.buf = append([]byte(nil), chunk...)
		}
		f.err = err
	}
	n := copy(p, f.buf)
	f.buf = f.buf[n:]
	if len(f.buf) == 0 && f.err != nil {
		return n, f.err
	}
	return n, nil
}

func renameUpdate(line []byte) []byte {
	if !bytes.Contains(line, []byte(`"session/update"`)) {
		return line
	}
	var msg struct {
		Method string          `json:"method"`
		ID     json.RawMessage `json:"id"`
		Params struct {
			Update struct {
				Kind string `json:"sessionUpdate"`
			} `json:"update"`
		} `json:"params"`
	}
	if json.Unmarshal(line, &msg) != nil || msg.Method != "session/update" || msg.ID != nil || sdkKinds[msg.Params.Update.Kind] {
		return line
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(line, &m) != nil {
		return line
	}
	m["method"] = json.RawMessage(`"` + otherUpdate + `"`)
	b, err := json.Marshal(m)
	if err != nil {
		return line
	}
	return append(b, '\n')
}

// HandleExtensionMethod hears the session updates updateFilter renamed:
// the background task updates go to the tracker, and the other kinds are
// ignored. It also hears grok's compactions, as grokCompaction says.
func (c *client) HandleExtensionMethod(_ context.Context, method string, params json.RawMessage) (any, error) {
	c.handling.Lock()
	defer c.handling.Unlock()
	c.tasks.Touch()
	if method == grokNotification {
		if cp, ok := grokCompaction(params); ok {
			c.mu.Lock()
			c.grokCompacting = cp.Status == CompactionStarted
			c.covered = true
			c.mu.Unlock()
			c.compacted(cp)
		}
		return nil, nil
	}
	if method != otherUpdate {
		return nil, acp.NewMethodNotFound(method)
	}
	var n struct {
		Update json.RawMessage `json:"update"`
	}
	if json.Unmarshal(params, &n) != nil {
		return nil, nil
	}
	u, ok := bgtask.Parse(n.Update)
	if !ok {
		return nil, nil
	}
	started := c.tasks.Apply(u)
	c.mu.Lock()
	if end, ok := c.ends[u.ID]; ok && u.Kind == bgtask.KindState && (bgtask.Task{State: u.State}).Terminal() {
		close(end)
		delete(c.ends, u.ID)
	}
	if started || (u.Kind == bgtask.KindState && bgtask.Task{State: u.State}.Terminal() && !c.tasks.Prompting()) {
		// After the prompt, what the agent says next answers the task's
		// notification: an autonomous turn, which claude-agent-acp before 0.99
		// does not announce, so its message is the new last message. During the
		// prompt a task's end is no message boundary.
		c.fresh = true
	}
	c.mu.Unlock()
	if dropped := c.tasks.Dropped(); len(dropped) > 0 && c.onDropped != nil {
		c.onDropped(dropped)
	}
	if c.onTask != nil {
		c.onTask(u)
	}
	select {
	case c.applied <- struct{}{}:
	default:
	}
	c.reportWaiting()
	return nil, nil
}

// awaitEnd returns a channel closed when the harness next reports that the
// task ended, and a func that stops the wait.
func (c *client) awaitEnd(id string) (<-chan struct{}, func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ends == nil {
		c.ends = map[string]chan struct{}{}
	}
	end, ok := c.ends[id]
	if !ok {
		end = make(chan struct{})
		c.ends[id] = end
	}
	return end, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.ends[id] == end {
			delete(c.ends, id)
		}
	}
}

// handled waits for the task update being handled, if any, so the update
// that ended a wait reaches onTask and onWaiting before the turn returns.
func (c *client) handled() {
	c.handling.Lock()
	defer c.handling.Unlock()
}

// reportWaiting tells onWaiting what the turn waits for, when a wait is on
// and it changed.
func (c *client) reportWaiting() {
	c.mu.Lock()
	if !c.waiting || c.onWaiting == nil {
		c.mu.Unlock()
		return
	}
	now := c.tasks.Waiting()
	changed := now != c.waitingFor
	c.waitingFor = now
	c.mu.Unlock()
	if changed {
		c.onWaiting(now)
	}
}

func (c *client) setWaiting(on bool) {
	c.mu.Lock()
	c.waiting = on
	c.mu.Unlock()
	if on {
		c.reportWaiting()
		return
	}
	c.mu.Lock()
	was := c.waitingFor
	c.waitingFor = ""
	c.mu.Unlock()
	if was != "" && c.onWaiting != nil {
		c.onWaiting("")
	}
}

func (c *client) lastText() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.text.String()
}

// BackgroundTasks reports whether the harness speaks the AIR asyncTasks
// extension: it advertised it, or sent a task update.
func (s *Session) BackgroundTasks() bool {
	return s.async || s.client.tasks.Seen()
}

// Tasks returns every background task the harness reported.
func (s *Session) Tasks() []bgtask.Task {
	return s.client.tasks.Tasks()
}

// waitTasks keeps the session's turn going after session/prompt returned
// while a background task or an autonomous turn is live, so their updates
// and the autonomous turns' messages are heard. When the last message is
// not Final, it waits for a task that is yet to be reported until a
// deadline: the grace from the wait's start, or from the last time
// something was live. An update that leaves nothing live does not move it.
// A wait that goes IdleLimit with no update is an IdleError, unless the
// last message is Final: the turn has its answer, so the tasks still live,
// the agent's own turn among them, are stopped and returned, with that
// answer, which what the agent says of their stop does not replace.
func (s *Session) waitTasks(ctx context.Context) (*abandonment, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	go func() {
		select {
		case <-s.exited:
			cancel(fmt.Errorf("the harness exited (%v) while looprail waited for its background tasks", s.cmd.ProcessState))
		case <-s.conn.Done():
			// A harness that exits closes its connection first, so its exit
			// status is waited for, as call does.
			select {
			case <-s.exited:
				cancel(fmt.Errorf("the harness exited (%v) while looprail waited for its background tasks", s.cmd.ProcessState))
			case <-time.After(closeWait):
				cancel(errors.New("the harness closed its connection while looprail waited for its background tasks"))
			}
		case <-ctx.Done():
		}
	}()
	s.client.setWaiting(true)
	defer s.client.setWaiting(false)
	deadline := time.Now().Add(s.grace())
	for {
		// A task reported between this look and Wait's own is waited for
		// with the deadline left as it was: its end sets the tracker's own
		// grace for the turn it starts, which Wait sits out.
		busy := s.client.tasks.Busy()
		err := s.client.tasks.Wait(ctx, s.spec.IdleLimit)
		s.client.handled()
		if err != nil {
			if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
				return nil, cause
			}
			var idle *bgtask.IdleError
			if errors.As(err, &idle) {
				if text := s.client.lastText(); s.spec.Final != nil && s.spec.Final(text) {
					s.abandon(ctx, idle.Live)
					return &abandonment{tasks: idle.Live, text: text}, nil
				}
				return nil, err
			}
			return nil, fmt.Errorf("waiting for background tasks: %w", err)
		}
		if busy {
			deadline = time.Now().Add(s.grace())
		}
		s.client.reportWaiting()
		if s.spec.Final == nil || s.spec.Final(s.client.lastText()) || !s.BackgroundTasks() {
			return nil, nil
		}
		busy, err = s.settle(ctx, deadline)
		if err != nil || !busy {
			return nil, err
		}
	}
}

// settle waits until deadline for a background task to be reported, and
// reports whether one was. Any task update applied counts, also one whose
// task has already ended: a task can be reported, end and have its
// autonomous turn end between the caller's look at the last message and
// this wait, which leaves nothing live, and the caller looks again. An
// update applied before that look may wake it once for nothing. At the
// deadline, a task that is live counts though no update woke the wait.
func (s *Session) settle(ctx context.Context, deadline time.Time) (bool, error) {
	if s.client.tasks.Busy() {
		return true, nil
	}
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-s.client.applied:
		return true, nil
	case <-timer.C:
		return s.client.tasks.Busy(), nil
	case <-ctx.Done():
		if cause := context.Cause(ctx); !errors.Is(cause, context.Canceled) {
			return false, cause
		}
		return false, fmt.Errorf("waiting for background tasks: %w", ctx.Err())
	}
}

func (s *Session) grace() time.Duration {
	if s.spec.Grace > 0 {
		return s.spec.Grace
	}
	return bgtask.DefaultGrace
}

// abandonment is how a turn that has its answer ended its wait: the tasks it
// gave up on, and its last message when it did.
type abandonment struct {
	tasks []bgtask.Task
	text  string
}

// stopWait is how long the harness has to stop the abandoned tasks, which
// it is asked to stop all at once.
const stopWait = 5 * time.Second

// abandon gives up on the live tasks of a turn that has its answer: it
// forgets them all, so no later turn waits for them, stopped or not, then
// asks the harness to stop each, all at once and within one stopWait. The
// agent's own turn is stopped too, with session/cancel when the harness
// does not stop it as a task: the turn's text is already its last message,
// and what the agent goes on to do would land after the step ended. Until
// the next prompt, an autonomous turn the harness starts for a stopped task
// is forgotten too, and stopped as soon as it is reported, as stopDropped
// says: a harness can start one after the agent's own turn was asked to
// stop. The log names each task, and whether it stopped. It returns once no
// task update is being handled, and the stops of such turns reported so far
// are done, all within the one stopWait.
func (s *Session) abandon(ctx context.Context, live []bgtask.Task) {
	ids := make([]string, 0, len(live))
	for _, task := range live {
		ids = append(ids, task.ID)
	}
	s.client.tasks.Abandon(ids...)
	ctx, cancel := context.WithTimeout(ctx, stopWait)
	defer cancel()
	notes := make([]string, len(live))
	var wg sync.WaitGroup
	for i, task := range live {
		// No prompt is open: abandon runs after session/prompt returned,
		// and the next is sent only once Prompt returns.
		wg.Go(func() { notes[i] = s.stop(ctx, task, true) })
	}
	wg.Wait()
	for i, task := range live {
		name := fmt.Sprintf("background task %q", task.Label())
		if task.Turn() {
			name = task.Label()
		}
		s.client.logf("looprail: abandoned %s: %s\n", name, notes[i])
	}
	s.client.handled()
	s.waitDropped(ctx)
}

// stopDropped asks the harness to stop each autonomous turn the agent
// started after a turn abandoned its tasks, outside a prompt, as a stop's
// answer: the turn holds no wait, but what it does would land after the
// step that abandoned it ended. Each stop has its own stopWait, and the log
// says how it went. The next prompt is sent only once the stops started
// before it are done, and Close and Kill wait for them too. A stop started
// once the next prompt is open does not cancel the turn, which would cancel
// that prompt's turn.
func (s *Session) stopDropped(turns []bgtask.Task) {
	s.dropMu.Lock()
	defer s.dropMu.Unlock()
	mayCancel := !s.client.tasks.Prompting()
	for _, task := range turns {
		done := make(chan struct{})
		s.dropStops = append(s.dropStops, done)
		go func() {
			defer func() {
				s.dropMu.Lock()
				s.dropStops = slices.DeleteFunc(s.dropStops, func(c chan struct{}) bool { return c == done })
				s.dropMu.Unlock()
				close(done)
			}()
			ctx, cancel := context.WithTimeout(context.Background(), stopWait)
			defer cancel()
			s.client.logf("looprail: abandoned an autonomous turn the agent started after its tasks were stopped: %s\n", s.stop(ctx, task, mayCancel))
		}()
	}
}

// waitDropped waits for the stops stopDropped started so far, until ctx
// ends. Each has its own stopWait, so the wait is bounded.
func (s *Session) waitDropped(ctx context.Context) {
	s.dropMu.Lock()
	stops := slices.Clone(s.dropStops)
	s.dropMu.Unlock()
	for _, done := range stops {
		select {
		case <-done:
		case <-ctx.Done():
			return
		}
	}
}

// promptStarted opens a prompt for the tracker, then waits for the stops of
// dropped turns started before it: once it is open, no new stop cancels a
// turn, and the session/cancel of an earlier one goes out, and is waited
// for, before session/prompt does.
func (s *Session) promptStarted(ctx context.Context) {
	s.dropMu.Lock()
	s.client.tasks.PromptStarted()
	s.dropMu.Unlock()
	s.waitDropped(ctx)
}

// stop asks the harness to stop one abandoned task, and says how that went.
// An autonomous turn the harness does not stop is cancelled when mayCancel
// is set, which is when no prompt is open whose turn session/cancel would
// end. A turn's stop has half of ctx's time, and session/cancel the rest:
// it goes out only while time is left, and the turn's end is waited for.
func (s *Session) stop(ctx context.Context, task bgtask.Task, mayCancel bool) string {
	cancelling := task.Turn() && mayCancel
	stopCtx := ctx
	if deadline, ok := ctx.Deadline(); ok && cancelling {
		var cancel context.CancelFunc
		stopCtx, cancel = context.WithTimeout(ctx, time.Until(deadline)/2)
		defer cancel()
	}
	err := s.stopTask(stopCtx, task.ID)
	if err == nil {
		return "stopped"
	}
	if !cancelling || ctx.Err() != nil {
		return "could not stop it: " + err.Error()
	}
	end, done := s.client.awaitEnd(task.ID)
	defer done()
	if s.conn.Cancel(ctx, acp.CancelNotification{SessionId: s.id}) != nil {
		return "could not stop it: " + err.Error()
	}
	// A harness may read session/cancel after a prompt sent next, and
	// cancel that prompt instead, as acp-go-sdk's agents do: it queues
	// notifications but serves each request at once. The turn's end shows
	// the cancel was read, so it is waited for, within ctx.
	select {
	case <-end:
		return "cancelled"
	case <-ctx.Done():
	case <-s.conn.Done():
	}
	return "cancelled, though the harness did not report the turn ended"
}

// stopTask asks the harness to stop one background task, as claude-agent-acp
// takes it: {sessionId, asyncTaskId}, answered {stopped}. It stops an
// autonomous turn's task by interrupting the turn.
func (s *Session) stopTask(ctx context.Context, id string) error {
	raw, err := s.conn.CallExtension(ctx, bgtask.StopMethod, map[string]string{"sessionId": string(s.id), "asyncTaskId": id})
	if err != nil {
		return err
	}
	var resp struct {
		Stopped bool `json:"stopped"`
	}
	if json.Unmarshal(raw, &resp) != nil || !resp.Stopped {
		return errors.New("the harness did not stop it")
	}
	return nil
}
