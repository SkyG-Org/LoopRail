package std

import (
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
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

// liveState is the unfinished line of thinking of each step and item.
type liveState struct {
	mu      sync.Mutex
	partial map[string]thought
}

type thought struct {
	step string
	item *int
	text string
}

// Changed sends a step event. It makes Std an engine.Observer. The first one
// with the run's steps comes with every other step of the file, in the
// file's order, so a reader knows them all before any runs. A step it sent
// early that way isn't sent again for that same state.
func (s *Std) Changed(ev engine.Event, steps []engine.StepState) {
	if ev.Status != engine.Running && ev.Status != engine.Pending {
		s.flushStep(ev.Step, ev.Item)
	}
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
		s.emit(stepEvent(ev))
		return
	}
	s.steps.listed = true
	s.steps.early = map[string]engine.Event{}
	for _, st := range steps {
		if st.Name == ev.Step {
			s.emit(stepEvent(ev))
			continue
		}
		if st.Status != engine.Pending {
			s.steps.early[st.Name] = stateEvent(st)
		}
		s.emit(stepEvent(stateEvent(st)))
	}
	if !slices.ContainsFunc(steps, func(st engine.StepState) bool { return st.Name == ev.Step }) {
		s.emit(stepEvent(ev))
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

// stepEvent is the step event of ev. Only a gate says whether it accepted.
func stepEvent(ev engine.Event) events.Step {
	out := events.Step{Event: "step", Step: ev.Step, Item: ev.Item, Status: ev.Status, Loops: ev.Loops, Error: ev.Error, Outcome: ev.Outcome,
		Started: ev.Started, Finished: ev.Finished, Model: ev.Model, Brief: ev.Brief, Input: ev.Input, Output: ev.Output,
		Tokens: tokens(ev.Tokens), Changes: changes(ev.Changes), Run: changes(ev.Run), Files: files(ev.Files),
		Waiting: ev.Waiting, Retry: ev.Retry, Feedback: ev.Feedback, Session: ev.Session}
	if ev.Kind == spec.KindShellGate || ev.Kind == spec.KindAgentGate {
		accepted := ev.Accepted
		out.Accepted = &accepted
	}
	return out
}

func tokens(t *engine.Tokens) *events.Tokens {
	if t == nil {
		return nil
	}
	return &events.Tokens{In: t.In, Out: t.Out, Context: t.Context}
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

// Live sends the lines of an agent's thinking and its tool calls as live
// events. It makes Std an engine.LiveObserver. Thinking comes in raw chunks,
// so a line goes out once it is complete.
func (s *Std) Live(step string, item *int, kind engine.LiveKind, text string) {
	switch kind {
	case engine.LiveTool:
		s.sendLive(step, item, kind, text)
	case engine.LiveThought:
		key := liveKey(step, item)
		s.live.mu.Lock()
		if s.live.partial == nil {
			s.live.partial = map[string]thought{}
		}
		lines := strings.Split(s.live.partial[key].text+text, "\n")
		s.live.partial[key] = thought{step: step, item: item, text: lines[len(lines)-1]}
		s.live.mu.Unlock()
		for _, l := range lines[:len(lines)-1] {
			s.sendLive(step, item, kind, l)
		}
	}
}

func liveKey(step string, item *int) string {
	if item != nil {
		return step + "[" + strconv.Itoa(*item) + "]"
	}
	return step
}

func (s *Std) sendLive(step string, item *int, kind engine.LiveKind, text string) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	s.emit(events.Live{Event: "live", Step: step, Item: item, Kind: string(kind), Text: cut(text)})
}

// cut cuts text to events.LineMax characters, ending a cut one in an
// ellipsis.
func cut(text string) string {
	if r := []rune(text); len(r) > events.LineMax {
		return string(r[:events.LineMax]) + "…"
	}
	return text
}

func (s *Std) flushLive() {
	s.live.mu.Lock()
	rest := s.live.partial
	s.live.partial = nil
	s.live.mu.Unlock()
	for _, th := range rest {
		s.sendLive(th.step, th.item, engine.LiveThought, th.text)
	}
}

func (s *Std) flushStep(step string, item *int) {
	key := liveKey(step, item)
	s.live.mu.Lock()
	th, ok := s.live.partial[key]
	delete(s.live.partial, key)
	s.live.mu.Unlock()
	if ok {
		s.sendLive(th.step, th.item, engine.LiveThought, th.text)
	}
}
