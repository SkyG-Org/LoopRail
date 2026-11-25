package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/logs"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// StateObserver is an Observer that also hears the run's state: once as the
// run starts, with by nil, and after each change, with by the change and
// the unit that made it. StateChanged must not block.
type StateObserver interface {
	StateChanged(values map[string]any, by *StateEdit)
}

// StateEdit is one change of the run's state: the unit that made it, the
// step's run as Loops counts them and its for_each item, nil outside one,
// and the change, set or append on the entry Name.
type StateEdit struct {
	Step string
	Loop int
	Item *int
	Op   string
	Name string
}

// StartState is the file in the folder of each unit of a file with a
// [state] that holds the state as the unit started, one JSON object. The
// unit's own changes never reach it, as they reach state.json.
const StartState = "start-state.json"

// State is a unit's hold on the run's state, as LRP-0029 has it. The unit
// reads the state as it was when it started, with its own changes on top:
// what another step changes meanwhile reaches the steps that start after.
// A unit of an agent or shell step may change it; any other reads it only.
// A nil State is a unit that has none, and reads an empty state.
type State struct {
	file *spec.File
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
// run.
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
	return nil
}

// stateChange is a change a unit asks the run for: by names the unit and
// the change, and log is the unit's, which the change goes into once the
// run applied it.
type stateChange struct {
	by    StateEdit
	value any
	log   *logs.Writer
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

// stateFor is the hold on the state a unit of n's run loop gets, seeing
// the state sc was taken with.
func (r *run) stateFor(n *node, sc *scope, loop int, log *logs.Writer) *State {
	s := &State{file: r.e.File, view: maps.Clone(sc.state)}
	if n.step.Kind == spec.KindAgent || n.step.Kind == spec.KindShell {
		s.change = func(op, name string, value any) error {
			reply := make(chan error, 1)
			c := &stateChange{by: StateEdit{Step: n.step.Name, Loop: loop, Item: itemOf(sc), Op: op, Name: name}, value: value, log: log, reply: reply}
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

// changeState applies a change a unit made to the run's state, keeps it in
// the checkpoint, writes it into the unit's log and tells the observer. It
// runs on the run's loop, so the log's records of the changes and what the
// observer hears of them come in one order.
func (r *run) changeState(c *stateChange) error {
	op, name := c.by.Op, c.by.Name
	v, err := r.e.File.ChangeState(r.state[name], op, name, c.value)
	if err != nil {
		return err
	}
	r.state[name] = v
	r.ck.setState(maps.Clone(r.state))
	if c.log != nil {
		shown, _ := json.Marshal(c.value)
		c.log.Write(logs.Entry{Source: logs.SourceLooprail, Kind: logs.KindState, Text: fmt.Sprintf("%s %s %s", op, name, shown),
			Data: logs.StateData{Op: op, Name: name, Value: c.value}})
	}
	by := c.by
	r.stateChanged(&by)
	return nil
}

func (r *run) stateChanged(by *StateEdit) {
	if so, ok := r.e.Observer.(StateObserver); ok && len(r.e.File.State) > 0 {
		so.StateChanged(maps.Clone(r.state), by)
	}
}

// writeStartState writes the state a unit starts with, sc's, into its
// folder dir, for a file with a [state].
func (r *run) writeStartState(sc *scope, dir string) error {
	if len(r.e.File.State) == 0 {
		return nil
	}
	b, err := json.Marshal(sc.state)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, StartState), append(b, '\n'), 0o644)
}

// startStateOf is the StartState of a unit whose folder is dir, relative
// to the run folder as Event says, and empty for a file with no [state].
func (r *run) startStateOf(dir string) string {
	if len(r.e.File.State) == 0 {
		return ""
	}
	return InRunDir(r.e.RunDir, filepath.Join(dir, StartState))
}
