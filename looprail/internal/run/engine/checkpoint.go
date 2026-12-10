package engine

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Checkpoint is what a run has finished, so a caller can continue it. Work
// in flight has no entry: a unit that did not finish runs again.
type Checkpoint struct {
	Steps map[string]*StepCheckpoint `json:"steps"`
	// State is the run's state as its last change left it, which a
	// continued run picks up.
	State map[string]any `json:"state,omitempty"`
}

type StepCheckpoint struct {
	// Status is passed or skipped for a finished step, and pending
	// otherwise.
	Status string `json:"status"`
	Loops  int    `json:"loops"`
	// Retry is the retry of run Loops that Items and Units belong to, as
	// StepState.Retry counts them: 0 for the first attempt.
	Retry    int            `json:"retry,omitempty"`
	Returns  int            `json:"returns,omitempty"`
	Accepted bool           `json:"accepted,omitempty"`
	Outputs  map[string]any `json:"outputs,omitempty"`
	Entries  []any          `json:"entries,omitempty"`
	Error    string         `json:"error,omitempty"`
	Outcome  string         `json:"outcome,omitempty"`
	Failover string         `json:"failover,omitempty"`
	// Active says run Loops, in its retry Retry, was in flight, or that a
	// looprail step failed in it, so that its child continues there. Items
	// and Units belong to it.
	Active bool `json:"active,omitempty"`
	// Items are the for_each items that finished, by index.
	Items map[string]ItemState `json:"items,omitempty"`
	// Units are the shell commands that exited 0, by unit: "step" for the
	// step itself, or an item's index.
	Units map[string]*UnitProgress `json:"units,omitempty"`
}

type UnitProgress struct {
	Commands []int `json:"commands"`
	// Outputs is the outputs file as the last of those commands left it.
	Outputs string `json:"outputs,omitempty"`
}

// CheckpointSaver keeps the checkpoint. Save is called after each unit of
// work, one call at a time.
type CheckpointSaver interface {
	Save(Checkpoint) error
}

// Finished reports whether the checkpoint says the step is done.
func (s *StepCheckpoint) Finished() bool {
	return s != nil && (s.Status == Passed || s.Status == Skipped)
}

const stepUnit = "step"

func unitKey(item int, hasItem bool) string {
	if hasItem {
		return strconv.Itoa(item)
	}
	return stepUnit
}

// checkpoints holds the run's checkpoint. The engine's loop and the
// workers both update it, so it has its own lock.
type checkpoints struct {
	mu     sync.Mutex
	steps  map[string]*StepCheckpoint
	state  map[string]any
	saver  CheckpointSaver
	failed func(error)
	err    error
}

// restore sets a step's state from the checkpoint a run continues. A step
// that was in flight, or a looprail step that failed, runs again as the same
// loop and retry, so its finished commands and items, and its child's
// checkpoint, count. Only the file's steps are restored: a checkpointed step
// the file does not have, such as a fix step of the run before, is not.
func restore(st StepState, resume *Checkpoint) StepState {
	if resume == nil || resume.Steps[st.Name] == nil {
		return st
	}
	c := resume.Steps[st.Name]
	st.Loops, st.Returns = c.Loops, c.Returns
	if c.Finished() {
		st.Status, st.Accepted, st.Outputs, st.Entries = c.Status, c.Accepted, c.Outputs, c.Entries
		st.Error, st.Outcome, st.Failover = c.Error, c.Outcome, c.Failover
		return st
	}
	if c.Active {
		st.Loops--
		st.Retry = c.Retry
	}
	return st
}

// of is the checkpoint of f's steps alone, so that a step f does not have
// is neither restored nor saved again.
func (c *Checkpoint) of(f *spec.File) *Checkpoint {
	if c == nil {
		return nil
	}
	out := &Checkpoint{Steps: map[string]*StepCheckpoint{}, State: c.State}
	for _, s := range f.Steps {
		if sc, ok := c.Steps[s.Name]; ok {
			out.Steps[s.Name] = sc
		}
	}
	return out
}

func newCheckpoints(resume *Checkpoint, saver CheckpointSaver, failed func(error)) *checkpoints {
	c := &checkpoints{steps: map[string]*StepCheckpoint{}, saver: saver, failed: failed}
	if resume != nil {
		for name, s := range resume.Steps {
			cp := *s
			c.steps[name] = &cp
		}
	}
	return c
}

func (c *checkpoints) entry(name string) *StepCheckpoint {
	s := c.steps[name]
	if s == nil {
		s = &StepCheckpoint{Status: Pending}
		c.steps[name] = s
	}
	return s
}

func (c *checkpoints) save() {
	if c.saver == nil || c.err != nil {
		return
	}
	cp := Checkpoint{Steps: make(map[string]*StepCheckpoint, len(c.steps)), State: maps.Clone(c.state)}
	for name, s := range c.steps {
		copied := *s
		copied.Items = maps.Clone(s.Items)
		copied.Units = make(map[string]*UnitProgress, len(s.Units))
		for k, u := range s.Units {
			cu := *u
			cu.Commands = slices.Clone(u.Commands)
			copied.Units[k] = &cu
		}
		cp.Steps[name] = &copied
	}
	if err := c.saver.Save(cp); err != nil {
		c.err = err
		c.failed(fmt.Errorf("writing the checkpoint: %w", err))
	}
}

// setState keeps the run's state, which every save from now on holds, and
// records cmd, when not nil, in the same save. It saves at once when the
// state changed from what the checkpoint holds, or cmd was recorded.
func (c *checkpoints) setState(st map[string]any, cmd *commandRecord) {
	c.mu.Lock()
	defer c.mu.Unlock()
	before := c.state
	c.state = st
	recorded := cmd != nil && c.record(*cmd)
	if recorded || len(st) > 0 && before != nil && !sameState(before, st) {
		c.save()
	}
}

// keepState keeps the run's state for the next save, without one of its
// own, so a change goes into the same save as the step that made it.
func (c *checkpoints) keepState(st map[string]any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.state = st
}

func sameState(a, b map[string]any) bool {
	x, errA := json.Marshal(a)
	y, errB := json.Marshal(b)
	return errA == nil && errB == nil && bytes.Equal(x, y)
}

// begin marks run loop of a step, in its retry, as in flight. Progress kept
// for that same run and retry, from the checkpoint a run continues, stays:
// a new retry starts afresh. A looprail step saves at once, as its child
// keeps its progress in a checkpoint of its own, which a run that stops
// mid-step re-enters only when this one says where. So does a wait step,
// whose progress file in its unit folder a resume carries on only when
// this one says the loop is still in flight.
func (c *checkpoints) begin(st StepState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.entry(st.Name)
	if !e.Active || e.Loops != st.Loops || e.Retry != st.Retry {
		e.Items, e.Units = nil, nil
	}
	e.Status, e.Active, e.Loops, e.Retry, e.Returns = Pending, true, st.Loops, st.Retry, st.Returns
	if st.Kind == spec.KindLooprail || st.Kind == spec.KindWait {
		c.save()
	}
}

// settle records a step that is no longer running: finished when it passed
// or was skipped, and to run again otherwise. A looprail step that failed
// stays active in the loop and retry it failed in, with the items it
// finished there, so a run that continues re-enters them and the child
// continues from its own checkpoint.
func (c *checkpoints) settle(st StepState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := &StepCheckpoint{Status: Pending, Loops: st.Loops, Returns: st.Returns}
	if was := c.steps[st.Name]; st.Kind == spec.KindLooprail && st.Status == Failed &&
		was != nil && was.Active && was.Loops == st.Loops && was.Retry == st.Retry {
		e.Active, e.Retry, e.Items = true, st.Retry, was.Items
	}
	if st.Status == Passed || st.Status == Skipped {
		e.Status, e.Accepted, e.Outputs, e.Entries = st.Status, st.Accepted, st.Outputs, st.Entries
		e.Error, e.Outcome, e.Failover = st.Error, st.Outcome, st.Failover
	}
	c.steps[st.Name] = e
	c.save()
}

// resumes reports whether run loop of a step re-enters a loop that the
// checkpoint left active.
func (c *checkpoints) resumes(name string, loop int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.current(name, loop) != nil
}

func (c *checkpoints) current(name string, loop int) *StepCheckpoint {
	e := c.steps[name]
	if e == nil || !e.Active || e.Loops != loop {
		return nil
	}
	return e
}

func (c *checkpoints) unit(name string, loop int, key string) *UnitProgress {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.current(name, loop)
	if e == nil || e.Units[key] == nil {
		return nil
	}
	u := *e.Units[key]
	u.Commands = slices.Clone(u.Commands)
	return &u
}

// commandRecord is a shell command that exited 0: the step, its loop, the
// unit's key, the command's index in the step's run and the outputs file
// as it left it.
type commandRecord struct {
	name    string
	loop    int
	key     string
	i       int
	outputs string
}

func (c *checkpoints) command(cmd commandRecord) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.record(cmd) {
		c.save()
	}
}

// record keeps cmd for the next save, and says whether it did: a command
// of a loop that is not in flight is not kept. The caller holds c.mu.
func (c *checkpoints) record(cmd commandRecord) bool {
	e := c.current(cmd.name, cmd.loop)
	if e == nil {
		return false
	}
	if e.Units == nil {
		e.Units = map[string]*UnitProgress{}
	}
	u := e.Units[cmd.key]
	if u == nil {
		u = &UnitProgress{}
		e.Units[cmd.key] = u
	}
	if !slices.Contains(u.Commands, cmd.i) {
		u.Commands = append(u.Commands, cmd.i)
	}
	u.Outputs = cmd.outputs
	return true
}

// resetUnit forgets the commands a unit recorded, so a resume runs them
// all again.
func (c *checkpoints) resetUnit(name string, loop int, key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.current(name, loop)
	if e == nil || e.Units[key] == nil {
		return
	}
	delete(e.Units, key)
	c.save()
}

func (c *checkpoints) item(name string, loop, i int) (ItemState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.current(name, loop)
	if e == nil {
		return ItemState{}, false
	}
	it, ok := e.Items[strconv.Itoa(i)]
	return it, ok
}

func (c *checkpoints) itemDone(name string, loop int, it ItemState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e := c.current(name, loop)
	if e == nil {
		return
	}
	if e.Items == nil {
		e.Items = map[string]ItemState{}
	}
	e.Items[strconv.Itoa(it.Index)] = it
	delete(e.Units, strconv.Itoa(it.Index))
	c.save()
}
