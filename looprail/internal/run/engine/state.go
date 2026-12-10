package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// StateObserver is an Observer that also hears the run's state: once as the
// run starts, with by nil, and after each change, with by the change that
// made it. It hears them in the order the run applies them. StateChanged
// must not block.
type StateObserver interface {
	StateChanged(state map[string]any, by *StateChange)
}

// StateChange is a change a unit made to the run's state: the unit's step,
// loop and item, nil for a step with no items, the op, spec.StateSet or
// spec.StateAppend, the entry it changed and when the run applied it, in
// UTC.
type StateChange struct {
	Step string
	Loop int
	Item *int
	Op   string
	Name string
	At   time.Time
}

// StartStateFile is the file in a unit's folder that holds the state as
// the unit saw it at its start, for a file that declares [state]. It is
// written before the unit starts, in each invocation that starts it.
const StartStateFile = "start-state.json"

// State is a unit's hold on the run's state, as LRP-0029 has it. The unit
// reads the state as it was when it started, with its own changes on top:
// what another step changes meanwhile reaches the steps that start after.
// A unit of an agent or shell step may change it; any other reads it only.
// A nil State is a unit that has none, and reads an empty state.
type State struct {
	file *spec.File
	log  *logs.Writer
	// change has the run apply ops, and record cmd with them when it is
	// not nil, nil for a unit that only reads the state. It returns how
	// many of ops the run applied.
	change func(ops []StateOp, cmd *ranCommand) (int, error)

	mu   sync.Mutex
	view map[string]any
}

// StateOp is one change to the run's state: the op, spec.StateSet or
// spec.StateAppend, the entry it changes, and the value set or the list of
// entries appended.
type StateOp struct {
	Op, Name string
	Value    any
}

// ranCommand is a shell command of a unit that exited 0: its index in the
// step's run, and the outputs file as it left it.
type ranCommand struct {
	i       int
	outputs string
}

// ErrStateReadOnly is the error of a change by a step that only reads the
// state, such as a gate.
var ErrStateReadOnly = errors.New("this step reads the state and cannot change it; only agent and shell steps change it")

// Declared lists the entries of the file's [state], in file order.
func (s *State) Declared() []spec.StateValue {
	if s == nil {
		return nil
	}
	return s.file.State
}

// Writable says whether the unit may change the state.
func (s *State) Writable() bool {
	return s != nil && s.change != nil
}

// Get is the value of the entry name as the unit sees it.
func (s *State) Get(name string) (any, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.view[name]
	return v, ok
}

// All is the whole state as the unit sees it.
func (s *State) All() map[string]any {
	if s == nil {
		return map[string]any{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.view)
}

// Set replaces the value of the entry name.
func (s *State) Set(name string, value any) error {
	_, err := s.apply([]StateOp{{Op: spec.StateSet, Name: name, Value: value}}, nil)
	return err
}

// Append adds entries to the list name.
func (s *State) Append(name string, entries []any) error {
	_, err := s.apply([]StateOp{{Op: spec.StateAppend, Name: name, Value: entries}}, nil)
	return err
}

// Change applies ops in order, as Set and Append do. The first that fails
// stops there, and those before it hold. It returns how many applied.
func (s *State) Change(ops []StateOp) (int, error) {
	return s.apply(ops, nil)
}

// CommandDone applies ops, the changes the unit's shell command i made, as
// Change does, and records that the command exited 0 and left outputs, as
// Task.CommandDone does. The checkpoint saves the changes and the record
// in one write, so a continued run has both or neither, and never runs the
// command again on the state it changed. When an op fails, the command is
// not recorded.
func (s *State) CommandDone(i int, outputs string, ops []StateOp) (int, error) {
	return s.apply(ops, &ranCommand{i: i, outputs: outputs})
}

// apply checks ops against the declaration, then has the run apply them,
// recording cmd with them when every one holds. An op that fails the check
// never reaches the run, nor do those after it. Each op the run applies
// goes into the unit's log.
func (s *State) apply(ops []StateOp, cmd *ranCommand) (int, error) {
	if !s.Writable() {
		return 0, ErrStateReadOnly
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	view := maps.Clone(s.view)
	left := make([]any, 0, len(ops))
	var failed error
	for _, op := range ops {
		v, err := s.file.ChangeState(view[op.Name], op.Op, op.Name, op.Value)
		if err != nil {
			failed, cmd = err, nil
			break
		}
		view[op.Name] = v
		left = append(left, v)
	}
	held := ops[:len(left)]
	if len(held) == 0 && cmd == nil {
		return 0, failed
	}
	n, err := s.change(held, cmd)
	for j, op := range held[:n] {
		s.view[op.Name] = left[j]
		if s.log != nil {
			s.log.Write(stateEntry(op.Op, op.Name, op.Value))
		}
	}
	if err != nil {
		return n, err
	}
	return n, failed
}

// stateEntry is the log record of a change to the run's state: the op, the
// entry and the value set or the entries appended.
func stateEntry(op, name string, value any) logs.Entry {
	shown, _ := json.Marshal(value)
	return logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindState, Text: fmt.Sprintf("%s %s %s", op, name, shown),
		Data: logs.StateData{Op: op, Name: name, Value: value}}
}

// stateChange is what a msgState asks for: the ops to apply, and the
// command to record with them, nil for none.
type stateChange struct {
	ops     []StateOp
	command *ranCommand
	// loop, item and key are those of the unit that asks for the change.
	loop  int
	item  *int
	key   string
	reply chan stateApplied
}

// stateApplied is the run's answer to a stateChange: how many of its ops
// it applied, and why it stopped before the rest.
type stateApplied struct {
	n   int
	err error
}

// initialState is the state a run starts from: the defaults, with what the
// checkpoint it continues kept. A kept value that no longer fits its
// declaration starts from the default again.
func initialState(f *spec.File, resume *Checkpoint) map[string]any {
	st := f.InitialState()
	if resume == nil {
		return st
	}
	for _, sv := range f.State {
		kept, ok := resume.State[sv.Name]
		if !ok {
			continue
		}
		if v, err := sv.Schema.Check(kept); err == nil {
			st[sv.Name] = v
		}
	}
	return st
}

// stateFor is the hold on the state a unit of n's loop and sc's item gets,
// seeing the state sc was taken with.
func (r *run) stateFor(n *node, sc *scope, loop int, log *logs.Writer) *State {
	s := &State{file: r.e.File, log: log, view: maps.Clone(sc.state)}
	if changes(n) {
		s.change = r.changer(n, loop, itemOf(sc), unitKey(sc.index, sc.hasEach))
	}
	return s
}

// changes says whether a unit of n may change the state: one of an agent
// or a shell step.
func changes(n *node) bool {
	return n.step.Kind == spec.KindAgent || n.step.Kind == spec.KindShell
}

// changer has the run apply a unit's changes, as State.change says: it
// sends them to the engine's goroutine as those of n's unit of loop, item
// and key, and waits for the answer.
func (r *run) changer(n *node, loop int, item *int, key string) func([]StateOp, *ranCommand) (int, error) {
	return func(ops []StateOp, cmd *ranCommand) (int, error) {
		reply := make(chan stateApplied, 1)
		c := &stateChange{ops: ops, command: cmd, loop: loop, item: item, key: key, reply: reply}
		select {
		case r.msgs <- msg{kind: msgState, n: n, state: c}:
		case <-r.ctx.Done():
			return 0, r.ctx.Err()
		}
		a := <-reply
		return a.n, a.err
	}
}

// holdRequest is what a msgHold asks for: a hold on the state for a turn
// in the live session of n, as a unit of n's loop and item, whose state
// records go to log. writable says whether the turn may change the state,
// which it does only when a unit of n may.
type holdRequest struct {
	loop     int
	item     *int
	log      *logs.Writer
	writable bool
	reply    chan *State
}

// turnState is the hold on the state a turn about a failure gets in the
// live session of n, as a unit of n's loop and item: it sees the run's
// state as it is when the turn starts, not when the step failed, and the
// changes it makes are n's. It asks the engine's goroutine for it, so it
// may be called on any.
func (r *run) turnState(ctx context.Context, n *node, loop int, item *int, log *logs.Writer, writable bool) (*State, error) {
	reply := make(chan *State, 1)
	h := &holdRequest{loop: loop, item: item, log: log, writable: writable, reply: reply}
	select {
	case r.msgs <- msg{kind: msgHold, n: n, hold: h}:
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-r.ctx.Done():
		return nil, r.ctx.Err()
	}
	return <-reply, nil
}

// hold answers a holdRequest of n on the engine's goroutine.
func (r *run) hold(n *node, h *holdRequest) *State {
	s := &State{file: r.e.File, log: h.log, view: maps.Clone(r.state)}
	if h.writable && changes(n) {
		index := 0
		if h.item != nil {
			index = *h.item
		}
		s.change = r.changer(n, h.loop, h.item, unitKey(index, h.item != nil))
	}
	return s
}

// changeState applies the ops a unit of n asked for to the run's state, in
// order, and tells the observer of each. It keeps them in the checkpoint in
// one save with the command they came with. An op that fails stops there:
// those before it are kept, and the command is not recorded.
func (r *run) changeState(n *node, c *stateChange) stateApplied {
	var out stateApplied
	for _, op := range c.ops {
		v, err := r.e.File.ChangeState(r.state[op.Name], op.Op, op.Name, op.Value)
		if err != nil {
			out.err = err
			break
		}
		r.state[op.Name] = v
		out.n++
		r.stateChanged(&StateChange{Step: n.step.Name, Loop: c.loop, Item: c.item, Op: op.Op, Name: op.Name, At: time.Now().UTC()})
	}
	var cmd *commandRecord
	if c.command != nil && out.err == nil {
		cmd = &commandRecord{name: n.step.Name, loop: c.loop, key: c.key, i: c.command.i, outputs: c.command.outputs}
	}
	r.ck.setState(maps.Clone(r.state), cmd)
	return out
}

// unitOutputs are the outputs one unit of a step ended with: the step's
// own, item nil, or those of a for_each item.
type unitOutputs struct {
	item    *int
	outputs map[string]any
}

// updated is a change a step's state_update made: the update, the unit it
// came from, the value it gave the state and the value it added.
type updated struct {
	u           spec.StateUpdate
	item        *int
	left, value any
}

// update applies n's state_update with the outputs its units ended with,
// unit by unit in item order, and each unit's updates in the order they
// apply. An update whose output has no value in a unit is passed over. The
// updates hold all or none: one that fails the state's check changes
// nothing, and its error is returned. The change is saved with the next
// checkpoint, which the step's settling makes, so a continued run never
// applies it twice.
func (r *run) update(n *node, units []unitOutputs) error {
	if len(n.step.Updates) == 0 {
		return nil
	}
	next := maps.Clone(r.state)
	var done []updated
	for _, unit := range units {
		for _, u := range n.step.Updates {
			out, ok := unit.outputs[u.Output]
			if !ok {
				continue
			}
			v, err := r.e.File.ApplyUpdate(next[u.State], u, out)
			if err != nil {
				return itemErr(unit.item, err)
			}
			next[u.State] = v
			done = append(done, updated{u: u, item: unit.item, left: v, value: u.Value(out)})
		}
	}
	for _, d := range done {
		r.state[d.u.State] = d.left
		r.stateChanged(&StateChange{Step: n.step.Name, Loop: n.st.Loops, Item: d.item, Op: d.u.Op, Name: d.u.State, At: time.Now().UTC()})
		w := r.log.Step(n.step.Name, n.st.Loops, d.item, nil)
		w.Write(stateEntry(d.u.Op, d.u.State, d.value))
		w.Close()
	}
	if len(done) > 0 {
		r.ck.keepState(maps.Clone(r.state))
	}
	return nil
}

func itemErr(item *int, err error) error {
	if item == nil {
		return err
	}
	return fmt.Errorf("item %d: %w", *item, err)
}

// endsWithOutputs says whether n's run ends with outputs that its
// state_update applies: it passed, or it failed keeping them while the run
// goes on. A step that fails because the run stops applies nothing, as it
// settles nothing in the checkpoint.
func (r *run) endsWithOutputs(n *node, out outcome) bool {
	if out.res.Err == nil {
		return !out.skipped
	}
	return keepsOutputs(n, out.res) && !r.stopping && r.ctx.Err() == nil
}

// keepsOutputs says whether a failure res of n leaves outputs that its
// state_update applies: a gate's rejection, or any failure of a looprail
// step, which hands back the outputs its looprail has.
func keepsOutputs(n *node, res Result) bool {
	return outcomeOf(res) == Rejected || n.step.Kind == spec.KindLooprail
}

// updateFailed is res failed by err, an update that broke the state's
// check: a gate's rejection becomes a failure, and a failure keeps its own
// error first.
func updateFailed(res Result, err error) Result {
	if res.Err != nil {
		err = fmt.Errorf("%w; and %w", res.Err, err)
	}
	res.Err, res.Rejected = err, false
	return res
}

// stateChanged tells the observer the run's state, and the change by that
// made it, nil as the run starts.
func (r *run) stateChanged(by *StateChange) {
	if so, ok := r.e.Observer.(StateObserver); ok && len(r.e.File.State) > 0 {
		so.StateChanged(maps.Clone(r.state), by)
	}
}

// writeStartState writes the state st sees into the StartStateFile of the
// unit's folder dir, for a file that declares [state]. A unit an earlier
// invocation started, and this one continues, replaces the file it wrote:
// the unit starts again from the state as it is now.
func (r *run) writeStartState(dir string, st *State) error {
	if len(r.e.File.State) == 0 {
		return nil
	}
	b, err := json.Marshal(st.All())
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, StartStateFile), append(b, '\n'), 0o644)
}

// startStateOf is the StartStateFile of the unit's folder dir relative to
// the run folder, as Event says, empty for a file with no [state].
func (r *run) startStateOf(dir string) string {
	if len(r.e.File.State) == 0 {
		return ""
	}
	return InRunDir(r.e.RunDir, filepath.Join(dir, StartStateFile))
}
