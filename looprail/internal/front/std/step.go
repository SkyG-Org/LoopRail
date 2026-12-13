package std

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// stepsState is whether the file's steps were listed, and the state each
// step was listed with ahead of its own event.
type stepsState struct {
	mu     sync.Mutex
	listed bool
	early  map[string]engine.Event
	// changes is the run's total as the latest step events carry it.
	changes *engine.Changes
}

// liveState is what Std heard through Live and Operator that the step
// events carry, by step and by liveKey of a for_each item.
type liveState struct {
	mu sync.Mutex
	// tools counts the tool calls each step and item started.
	tools map[string]int
	// notes is the operator's latest note on each step, cut.
	notes map[string]string
	// looped is the loop path of each step of a looprail step's run, as its
	// latest event gave it: a new loop of the step counts its tools afresh.
	looped map[string]string
}

// Changed sends a step event. It makes Std an engine.Observer. The first one
// with the run's steps comes with every other step of the file, in the
// file's order, so a reader knows them all before any runs. A step it sent
// early that way isn't sent again for that same state.
func (s *Std) Changed(ev engine.Event, steps []engine.StepState) {
	var st *engine.StepState
	for i := range steps {
		if steps[i].Name == ev.Step {
			st = &steps[i]
		}
	}
	s.changed(ev, steps, st)
}

// ChildChanged sends the step event of a looprail step's step, with the
// outputs st holds. It makes Std a flow.ChildObserver.
func (s *Std) ChildChanged(ev engine.Event, st *engine.StepState) {
	s.changed(ev, nil, st)
}

// changed sends ev, st being its step's state, nil when not known.
func (s *Std) changed(ev engine.Event, steps []engine.StepState, st *engine.StepState) {
	s.steps.mu.Lock()
	defer s.steps.mu.Unlock()
	s.steps.changes = engine.Latest(s.steps.changes, ev.Run)
	ev.Run = s.steps.changes
	if s.steps.listed || steps == nil {
		if early, ok := s.steps.early[ev.Step]; ok && ev.Item == nil {
			delete(s.steps.early, ev.Step)
			if sameState(early, ev) {
				return
			}
		}
		s.emit(s.stepEvent(ev, st))
		return
	}
	s.steps.listed = true
	s.steps.early = map[string]engine.Event{}
	for i, other := range steps {
		if other.Name == ev.Step {
			s.emit(s.stepEvent(ev, &steps[i]))
			continue
		}
		if other.Status != engine.Pending {
			s.steps.early[other.Name] = stateEvent(other)
		}
		s.emit(s.stepEvent(stateEvent(other), &steps[i]))
	}
	if st == nil {
		s.emit(s.stepEvent(ev, nil))
	}
}

// runChanges is the run's total as the latest step event carried it.
func (s *Std) runChanges() *engine.Changes {
	s.steps.mu.Lock()
	defer s.steps.mu.Unlock()
	return s.steps.changes
}

func stateEvent(st engine.StepState) engine.Event {
	return engine.Event{Step: st.Name, Kind: st.Kind, Status: st.Status, Loops: st.Loops, Accepted: st.Accepted, Error: st.Error,
		Outcome: st.Outcome, Started: st.Started, Finished: st.Finished, Model: st.Model, Brief: st.Brief, Input: st.Input,
		Output: st.Output, Tokens: st.Tokens, Changes: st.Changes, Files: st.Files, Waiting: st.Waiting, Retry: st.Retry, Feedback: st.Feedback, Session: st.Session}
}

// stepEvent is the step event of ev, with what st, the step's state, and
// what Std heard of the step add to it.
func (s *Std) stepEvent(ev engine.Event, st *engine.StepState) events.Step {
	out := stepEvent(ev)
	ended := ev.Status != engine.Running && ev.Status != engine.Pending
	if st != nil && ev.Item == nil {
		out.Failover = st.Failover
	}
	if st != nil && ev.Item == nil && ended {
		switch {
		case st.Outputs != nil:
			out.Outputs = st.Outputs
		case st.Entries != nil:
			out.Outputs = map[string]any{"entries": st.Entries}
		}
	}
	if st != nil && ev.Item != nil {
		i := *ev.Item
		if ended && i < len(st.Items) && st.Items[i].Index == i {
			out.Outputs = st.Items[i].Outputs
		}
		if i < len(st.Each) {
			out.Label = label(st.Each[i])
		}
	}
	s.live.mu.Lock()
	s.live.newLoop(ev.Step, ev.LoopPath)
	out.Tools = s.live.tools[liveKey(ev.Step, ev.Item)]
	if ev.Item == nil {
		out.Note = s.live.notes[ev.Step]
	}
	s.live.mu.Unlock()
	return out
}

// stepEvent is the step event of ev alone. Only a gate says whether it
// accepted.
func stepEvent(ev engine.Event) events.Step {
	out := events.Step{Event: "step", Step: ev.Step, LoopPath: ev.LoopPath, Item: ev.Item, Status: ev.Status, Loops: ev.Loops, Error: ev.Error, Outcome: ev.Outcome,
		Started: ev.Started, Finished: ev.Finished, Model: ev.Model, Brief: ev.Brief, Input: ev.Input, Output: ev.Output,
		Tokens: tokens(ev.Tokens), Changes: changes(ev.Changes), Run: changes(ev.Run), Files: files(ev.Files),
		Waiting: ev.Waiting, Retry: ev.Retry, Feedback: ev.Feedback, Session: ev.Session, Log: ev.Log, OutputLog: ev.OutputLog, StartState: ev.StartState}
	if ev.Kind == spec.KindShellGate || ev.Kind == spec.KindAgentGate {
		accepted := ev.Accepted
		out.Accepted = &accepted
	}
	return out
}

// label is a for_each item's value as JSON, as the web page labels it, cut.
func label(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		b = fmt.Append(nil, v)
	}
	return cut(string(b))
}

func tokens(t *engine.Tokens) *events.Tokens {
	if t == nil {
		return nil
	}
	return &events.Tokens{In: t.In, Out: t.Out, Context: t.Context, Unknown: t.Unknown}
}

func changes(c *engine.Changes) *events.Changes {
	if c == nil {
		return nil
	}
	return &events.Changes{Added: c.Added, Removed: c.Removed, FilesEdited: c.FilesEdited, FilesRead: c.FilesRead}
}

func files(f *engine.Files) *events.Files {
	if f == nil {
		return nil
	}
	return &events.Files{Read: f.Read, ReadDropped: f.ReadDropped, Edited: f.Edited, EditedDropped: f.EditedDropped,
		Commands: f.Commands, CommandsDropped: f.CommandsDropped}
}

// sameState says whether two events of one step tell a reader the same
// thing: status, loop, retry, what it waits for and its token counts. An
// event that carries changed files is never the same.
func sameState(a, b engine.Event) bool {
	return a.Status == b.Status && a.Loops == b.Loops && a.Retry == b.Retry &&
		a.Waiting == b.Waiting && tokensOf(a) == tokensOf(b) && b.Files == nil
}

func tokensOf(ev engine.Event) engine.Tokens {
	if ev.Tokens == nil {
		return engine.Tokens{}
	}
	return *ev.Tokens
}

// Live counts the tool calls the step's agents start, which its step
// events carry. It makes Std an engine.LiveObserver. It sends nothing: what
// an agent thinks and does stays in the step's log, which a step event
// names.
func (s *Std) Live(step string, item *int, kind engine.LiveKind, text string) {
	if kind != engine.LiveTool || !strings.HasPrefix(text, "call: ") {
		return
	}
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	if s.live.tools == nil {
		s.live.tools = map[string]int{}
	}
	s.live.tools[step]++
	if item != nil {
		s.live.tools[liveKey(step, item)]++
	}
}

// newLoop forgets the tool calls counted of step and its items when its
// loop path is not the one its events gave before. l.mu must be held.
func (l *liveState) newLoop(step, loopPath string) {
	if loopPath == "" || l.looped[step] == loopPath {
		return
	}
	if l.looped == nil {
		l.looped = map[string]string{}
	}
	if _, ok := l.looped[step]; ok {
		for k := range l.tools {
			if rest, ok := strings.CutPrefix(k, step); ok && (rest == "" || strings.HasPrefix(rest, "[") && !strings.Contains(rest, "/")) {
				delete(l.tools, k)
			}
		}
	}
	l.looped[step] = loopPath
}

func liveKey(step string, item *int) string {
	if item != nil {
		return step + "[" + strconv.Itoa(*item) + "]"
	}
	return step
}

// note keeps the operator's latest note on step, cut, for the step's
// events.
func (s *Std) note(step, text string) {
	s.live.mu.Lock()
	defer s.live.mu.Unlock()
	if s.live.notes == nil {
		s.live.notes = map[string]string{}
	}
	s.live.notes[step] = text
}

// cut cuts text to events.LineMax characters, ending a cut one in an
// ellipsis.
func cut(text string) string { return cutTo(text, events.LineMax) }

// cutTo cuts text to n characters, ending a cut one in an ellipsis.
func cutTo(text string, n int) string {
	if r := []rune(text); len(r) > n {
		return string(r[:n]) + "…"
	}
	return text
}
