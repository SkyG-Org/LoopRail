package engine

import (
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
// written once, before the unit starts, and never again.
const StartStateFile = "start-state.json"

// State is a unit's hold on the run's state, as LRP-0029 has it. The unit
// reads the state as it was when it started, with its own changes on top:
// what another step changes meanwhile reaches the steps that start after.
// A unit of an agent or shell step may change it; any other reads it only.
// A nil State is a unit that has none, and reads an empty state.
type State struct {
	file *spec.File
	log  *logs.Writer
	// change applies a change to the run's state, nil for a unit that only
	// reads it.
	change func(op, name string, value any) error

	mu   sync.Mutex
	view map[string]any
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
	return s.apply(spec.StateSet, name, value)
}

// Append adds entries to the list name.
func (s *State) Append(name string, entries []any) error {
	return s.apply(spec.StateAppend, name, entries)
}

// apply checks the change against the declaration, then has the run apply
// it. A change that fails the check changes nothing and never reaches the
// run. Each change that holds goes into the unit's log.
func (s *State) apply(op, name string, value any) error {
	if !s.Writable() {
		return ErrStateReadOnly
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v, err := s.file.ChangeState(s.view[name], op, name, value)
	if err != nil {
		return err
	}
	if err := s.change(op, name, value); err != nil {
		return err
	}
	s.view[name] = v
	if s.log != nil {
		s.log.Write(stateEntry(op, name, value))
	}
	return nil
}

// stateEntry is the log record of a change to the run's state: the op, the
// entry and the value set or the entries appended.
func stateEntry(op, name string, value any) logs.Entry {
	shown, _ := json.Marshal(value)
	return logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindState, Text: fmt.Sprintf("%s %s %s", op, name, shown),
		Data: logs.StateData{Op: op, Name: name, Value: value}}
}

type stateChange struct {
	op, name string
	value    any
	// loop and item are those of the unit that asks for the change.
	loop  int
	item  *int
	reply chan error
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
		if v, err := sv.Check(kept); err == nil {
			st[sv.Name] = spec.Normalize(v)
		}
	}
	return st
}

// stateFor is the hold on the state a unit of n's loop and item gets,
// seeing the state sc was taken with.
func (r *run) stateFor(n *node, sc *scope, loop int, item *int, log *logs.Writer) *State {
	s := &State{file: r.e.File, log: log, view: maps.Clone(sc.state)}
	if n.step.Kind == spec.KindAgent || n.step.Kind == spec.KindShell {
		s.change = func(op, name string, value any) error {
			reply := make(chan error, 1)
			c := &stateChange{op: op, name: name, value: value, loop: loop, item: item, reply: reply}
			select {
			case r.msgs <- msg{kind: msgState, n: n, state: c}:
			case <-r.ctx.Done():
				return r.ctx.Err()
			}
			return <-reply
		}
	}
	return s
}

// changeState applies a change a unit of n made to the run's state, keeps
// it in the checkpoint and tells the observer.
func (r *run) changeState(n *node, c *stateChange) error {
	v, err := r.e.File.ChangeState(r.state[c.name], c.op, c.name, c.value)
	if err != nil {
		return err
	}
	r.state[c.name] = v
	r.ck.setState(maps.Clone(r.state))
	r.stateChanged(&StateChange{Step: n.step.Name, Loop: c.loop, Item: c.item, Op: c.op, Name: c.name, At: time.Now().UTC()})
	return nil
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
// unit's folder dir, for a file that declares [state]. A file already there
// is the unit's own from an earlier invocation, and is kept.
func (r *run) writeStartState(dir string, st *State) error {
	if len(r.e.File.State) == 0 {
		return nil
	}
	b, err := json.Marshal(st.All())
	if err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, StartStateFile), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := f.Write(append(b, '\n')); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// startStateOf is the StartStateFile of the unit's folder dir relative to
// the run folder, as Event says, empty for a file with no [state].
func (r *run) startStateOf(dir string) string {
	if len(r.e.File.State) == 0 {
		return ""
	}
	return InRunDir(r.e.RunDir, filepath.Join(dir, StartStateFile))
}
