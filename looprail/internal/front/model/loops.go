package model

import (
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// The loops of a looprail step. The steps of its run in its latest loop
// are the run's Steps, under their names, as w[0]/ci. When the looprail
// step runs again, the steps of its loop before move to Earlier, each
// named by its loop path, as w@1[0]/ci, so the new loop's steps start
// afresh and no step of one loop shows another's state. A step moves once:
// its loop path never changes.

// Round is one loop of a looprail step, as its own events and those of its
// run's steps tell it.
type Round struct {
	// N is the loop, as Loops counts them, from 1.
	N        int
	Status   string
	Started  *time.Time
	Finished *time.Time
	// Items counts the for_each items the loop ran.
	Items int
	// own says the looprail step's own events set the round, rather than
	// its run's steps.
	own bool
}

// LoopName is what a front end calls loop n of a looprail step that ran
// more than once. The page gets it with each round of a looprail step.
func LoopName(n int) string {
	return "loop " + strconv.Itoa(n)
}

// loopSeg is one looprail step's place in a loop path: its name, its loop
// and its item, as w@3[0].
var loopSeg = regexp.MustCompile(`^(.*)@(\d+)(\[(\d+)\])?$`)

// enclosing is one looprail step an event's step runs under: its name in
// Steps, as wave[0]/w, and the loop it runs the step in.
type enclosing struct {
	name string
	loop int
	item *int
}

// within lists the looprail steps above step, from the top run down, with
// their loops as its loop path has them, or nil for no loop path.
func within(step, loopPath string) []enclosing {
	if loopPath == "" {
		return nil
	}
	steps, loops := strings.Split(step, "/"), strings.Split(loopPath, "/")
	if len(steps) != len(loops) {
		return nil
	}
	out := make([]enclosing, 0, len(steps)-1)
	at := ""
	for k := range len(steps) - 1 {
		m := loopSeg.FindStringSubmatch(loops[k])
		if m == nil {
			return nil
		}
		n, _ := strconv.Atoi(m[2])
		e := enclosing{name: at + m[1], loop: n}
		if m[4] != "" {
			i, _ := strconv.Atoi(m[4])
			e.item = &i
		}
		out = append(out, e)
		at += steps[k] + "/"
	}
	return out
}

// under says name is a step of the run of the looprail step at, or of one
// of its items.
func under(name, at string) bool {
	return strings.HasPrefix(name, at+"/") || strings.HasPrefix(name, at+"[")
}

// loopOf is the loop the steps under the looprail step name are of, 0
// when none is known.
func (m *Run) loopOf(name string) int {
	return m.loops[name]
}

// Loops are the loops of the looprail steps whose runs' steps Steps holds,
// by name, for Behind.
func (m *Run) Loops() map[string]int {
	return maps.Clone(m.loops)
}

// Behind says whether the step, whose loop path loopPath is, as a log
// record names them, ran in an earlier loop of a looprail step above it
// than loops, as Loops gives them, holds: its steps are in Earlier. A
// record of a looprail step's own run, as w[0] at w@1[0], is behind once
// that looprail step went on to a later loop.
func Behind(loops map[string]int, step, loopPath string) bool {
	path := within(step, loopPath)
	if e, ok := own(step, loopPath); ok && path != nil {
		path = append(path, e)
	}
	for _, e := range path {
		cur := loops[e.name]
		if e.loop != cur {
			return e.loop < cur
		}
	}
	return false
}

// own is the looprail step a step whose loop path ends in a loop, as
// w[0] at w@1[0], is itself or an item of: its name in Steps, as w, and
// the loop.
func own(step, loopPath string) (enclosing, bool) {
	steps, loops := strings.Split(step, "/"), strings.Split(loopPath, "/")
	if len(steps) != len(loops) {
		return enclosing{}, false
	}
	m := loopSeg.FindStringSubmatch(loops[len(loops)-1])
	if m == nil {
		return enclosing{}, false
	}
	n, _ := strconv.Atoi(m[2])
	at := strings.Join(steps[:len(steps)-1], "/")
	if at != "" {
		at += "/"
	}
	return enclosing{name: at + m[1], loop: n}, true
}

// routed says whether ev is about an earlier loop than the one Steps
// holds, and moves to Earlier the steps of each looprail step whose loop
// ev shows to have passed.
func (m *Run) routed(ev *events.Step, c *Change) bool {
	for _, e := range within(ev.Step, ev.LoopPath) {
		cur := m.loopOf(e.name)
		switch {
		case e.loop < cur:
			return true
		case e.loop > cur:
			m.nextLoop(e.name, e.loop, c)
		}
	}
	return false
}

// nextLoop moves the steps under the looprail step name to Earlier, as its
// loop goes on to loop.
func (m *Run) nextLoop(name string, loop int, c *Change) {
	if m.loops == nil {
		m.loops = map[string]int{}
	}
	if m.loopOf(name) == 0 {
		m.loops[name] = loop
		return
	}
	kept := m.Steps[:0]
	for _, s := range m.Steps {
		if !under(s.Name, name) {
			kept = append(kept, s)
			continue
		}
		from := s.Name
		s.LoopPath = m.loopPath(s)
		s.Name, s.Earlier = s.LoopPath, true
		c.Moved = append(c.Moved, Move{From: from, To: s.Name})
		m.keepEarlier(s)
		c.earlier(s.Name)
	}
	clear(m.Steps[len(kept):])
	m.Steps = kept
	for k := range m.loops {
		if under(k, name) {
			delete(m.loops, k)
		}
	}
	m.loops[name] = loop
	m.reindex()
}

// loopPath is the loop path of the step s of Steps: the one its events
// gave, or one made from the loops of the looprail steps above it.
func (m *Run) loopPath(s *Step) string {
	if s.LoopPath != "" {
		return s.LoopPath
	}
	parts := strings.Split(s.Name, "/")
	if len(parts) == 1 {
		return s.Name
	}
	out, at := make([]string, len(parts)), ""
	for k, p := range parts[:len(parts)-1] {
		base, item := p, ""
		if i := strings.LastIndex(p, "["); i > 0 && strings.HasSuffix(p, "]") {
			base, item = p[:i], p[i:]
		}
		loop := max(m.loopOf(at+base), 1)
		out[k] = base + "@" + strconv.Itoa(loop) + item
		at += p + "/"
	}
	out[len(parts)-1] = parts[len(parts)-1]
	return strings.Join(out, "/")
}

func (m *Run) keepEarlier(s *Step) {
	if m.earlier == nil {
		m.earlier = map[string]int{}
	}
	if i, ok := m.earlier[s.Name]; ok {
		m.Earlier[i] = s
		return
	}
	m.earlier[s.Name] = len(m.Earlier)
	m.Earlier = append(m.Earlier, s)
}

// earlierStep is the step of an earlier loop at the loop path of ev, made
// on first use.
func (m *Run) earlierStep(ev *events.Step) *Step {
	if i, ok := m.earlier[ev.LoopPath]; ok {
		return m.Earlier[i]
	}
	path := PathOf(ev.Step)
	s := &Step{Name: ev.LoopPath, Path: path, Kind: m.kind(path), Status: Pending, Session: m.Session, LoopPath: ev.LoopPath, Earlier: true}
	m.keepEarlier(s)
	return s
}

// ownLoop notes the loop a looprail step's own event shows it running, and
// moves its earlier loop's steps away once it runs again.
func (m *Run) ownLoop(s *Step, ev *events.Step, c *Change) {
	if ev.Item != nil || ev.Started == nil || ev.Loops < 1 || !m.looprail(s) {
		return
	}
	if ev.Loops > m.loopOf(s.Name) {
		m.nextLoop(s.Name, ev.Loops, c)
	}
}

func (m *Run) looprail(s *Step) bool {
	return s.Kind == spec.KindLooprail || m.kind(s.Path) == spec.KindLooprail
}

// round keeps the loop the looprail step s is on, as its own event ev
// tells it. An event with no start, as when a gate sends the run back to
// before the step, leaves the loop as it ended.
func (s *Step) round(ev *events.Step) {
	if ev.Item != nil || s.Loops < 1 || ev.Started == nil {
		return
	}
	r := s.roundOf(s.Loops)
	r.own, r.Status, r.Started, r.Finished = true, s.Status, s.Started, s.Finished
	r.Items = max(r.Items, len(s.Items))
}

func (s *Step) roundOf(n int) *Round {
	for i := range s.Rounds {
		if s.Rounds[i].N == n {
			return &s.Rounds[i]
		}
	}
	s.Rounds = append(s.Rounds, Round{N: n, Status: Pending})
	slices.SortFunc(s.Rounds, func(a, b Round) int { return a.N - b.N })
	return s.roundOf(n)
}

// heard fills in, from the event ev of a step of its run, the rounds of
// each looprail step above it that its own events have not told, as when a
// replayed record holds each loop's runs but the looprail step's latest
// state only.
func (m *Run) heard(ev *events.Step) {
	path := within(ev.Step, ev.LoopPath)
	loops := strings.Split(ev.LoopPath, "/")
	current := true
	for k, e := range path {
		name := e.name
		if !current {
			name = strings.Join(loops[:k], "/") + "/" + loopSeg.FindStringSubmatch(loops[k])[1]
		}
		current = current && e.loop == m.loopOf(e.name)
		p := m.Step(name)
		if p == nil {
			return
		}
		r := p.roundOf(e.loop)
		if r.own {
			continue
		}
		if e.item != nil {
			r.Items = max(r.Items, *e.item+1)
		}
		if ev.Started != nil && (r.Started == nil || ev.Started.Before(*r.Started)) {
			r.Started = ev.Started
		}
		if ev.Finished != nil && (r.Finished == nil || ev.Finished.After(*r.Finished)) {
			r.Finished = ev.Finished
		}
		switch {
		case r.Status == Failed || ev.Status == Failed:
			r.Status = Failed
		case ev.Status == Running:
			r.Status = Running
		case Settled(ev.Status) && r.Status != Running:
			r.Status = Passed
		}
	}
}
