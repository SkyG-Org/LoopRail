// Package progress is how far a run is, how long its finished work took
// and how long its running work has left, from the model of the run, the
// waits no event times and a time. The Simple page of run --web draws it, and
// the operator reads it from a run folder, so the two never disagree. It
// holds numbers, never words: each reader says them its own way. It holds
// the tree of steps and items, the place that runs now and the waits for a
// person; optools.RunProgress reads it from a run folder.
//
// It imports nothing under internal/run/.
package progress

import (
	"regexp"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// Options narrow how a snapshot reads a run.
type Options struct {
	// Pin is the loop path of the step or item the focus keeps to; empty
	// for none.
	Pin string
	// Ended says the run ended, though the model holds no exit.
	Ended bool
}

// Snapshot is a run read at a time: its tree, the place that runs now,
// and the run's clock.
type Snapshot struct {
	Run   *model.Run
	Waits *Waits
	Now   time.Time
	Tree  *Tree
	Root  *Frame
	// Focus is the place that runs now; nil when no step started or the
	// run is done.
	Focus *Focus
	// Start is when the run's first step started, zero before one did.
	// Elapsed is the run's clock: from Start to Now, or to the run's end
	// once it Ended.
	Start   time.Time
	Elapsed time.Duration
	Ended   bool
}

// New reads run at now, with the waits w. It never returns nil, and a nil w
// is waits that begin at now, NewWaits(now).
func New(run *model.Run, w *Waits, now time.Time, o Options) *Snapshot {
	if w == nil {
		w = NewWaits(now)
	}
	s := &Snapshot{Run: run, Waits: w, Now: now, Tree: NewTree(run)}
	s.Root = s.Tree.Root()
	s.Focus = s.Tree.FocusOf(s.Root, o.Pin)
	s.Ended = run.Exit != nil || o.Ended
	first, last := runBounds(run)
	s.Start = first
	end := now
	if s.Ended {
		end = last
		if at, seen := w.End(); seen {
			end = at
		}
	}
	if !first.IsZero() {
		s.Elapsed = max(end.Sub(first), 0)
	}
	return s
}

// Waited is how long the run waited for a person, within its clock.
func (s *Snapshot) Waited() time.Duration { return s.clocked(s.Waits.Waited) }

// Held is how long the run's wait steps waited on their condition, within
// its clock.
func (s *Snapshot) Held() time.Duration { return s.clocked(s.Waits.Held) }

// clocked is what count counts within the run's clock.
func (s *Snapshot) clocked(count func(from, to, now time.Time, step string) time.Duration) time.Duration {
	if s.Start.IsZero() {
		return count(s.Waits.Since(), s.Now, s.Now, "")
	}
	end := s.Now
	if s.Ended {
		end = s.Start.Add(s.Elapsed)
	}
	return count(s.Start, end, s.Now, "")
}

// Late says the waits began after the run started, so they hold none of
// the time it waited for a person before then.
func (s *Snapshot) Late() bool { return !s.Start.IsZero() && s.Waits.Unseen(s.Start) }

// Progress is how far a run is.
type Progress struct {
	// Done counts the steps of the run itself that passed or were skipped,
	// of Total.
	Done, Total int
	// Step is the step that runs now, by its own name, Key its name in the
	// events and State its state; each empty when none runs. Others counts
	// the other steps live now.
	Step, Key, State string
	Others           int
	// Items are where the place that runs now is in each for_each step on
	// the way to it, outermost first.
	Items []Place
	// Rounds are the steps on the way that run a round after their first.
	Rounds []Round
	// SentBack are the gates that sent the run back, at any depth.
	SentBack []Back
}

// Place is where the place that runs now is in a for_each step: item Item
// of Of, from 1, with its Label; Item is 0 for the step that runs now,
// whose items run side by side. Passed counts the items that passed.
type Place struct {
	Step, Key string
	Item      int
	Label     string
	Passed    int
	Of        int
}

// Round is a step that runs its round Round, from 1.
type Round struct {
	Step, Key string
	Round     int
}

// Back is a gate that sent the run back Times times, at least that many
// when More; Max is its max_loops when it is known.
type Back struct {
	Step, Key string
	Times     int
	More      bool
	Max       int
}

// Progress is how far the run is.
func (s *Snapshot) Progress() Progress {
	p := Progress{Done: PassedCount(s.Root.Nodes), Total: len(s.Root.Nodes)}
	if f := s.Focus; f != nil {
		for _, k := range f.Chain {
			if k.Item != nil && len(k.Node.Items) > 1 {
				p.Items = append(p.Items, Place{Step: k.Node.Name, Key: k.Node.Key, Item: k.Item.Index + 1, Label: k.Item.Label,
					Passed: ItemsPassed(k.Node.Items), Of: len(k.Node.Items)})
			}
			if k.Node.S != nil && k.Node.S.Loops > 1 {
				p.Rounds = append(p.Rounds, Round{Step: k.Node.Name, Key: k.Node.Key, Round: k.Node.S.Loops})
			}
		}
		if l := f.Leaf; l != nil {
			p.Step, p.Key, p.State, p.Others = l.Name, l.Key, l.St, f.Others
			if len(l.Items) > 1 {
				p.Items = append(p.Items, Place{Step: l.Name, Key: l.Key, Passed: ItemsPassed(l.Items), Of: len(l.Items)})
			}
			if l.S != nil && l.S.Loops > 1 && !Gate(l.D.Kind, l.S) {
				p.Rounds = append(p.Rounds, Round{Step: l.Name, Key: l.Key, Round: l.S.Loops})
			}
		}
	}
	Each(s.Root, func(n *Node) {
		if n.Rej > 0 {
			p.SentBack = append(p.SentBack, Back{Step: n.Name, Key: n.Key, Times: n.Rej, More: n.More, Max: n.Max})
		}
	})
	return p
}

// Timing is how long a run's finished work took. Every duration leaves out
// the time the run waited for a person in it, which Waited holds, and the
// time its wait steps waited on their condition, which Held holds.
type Timing struct {
	// Elapsed is the run's clock, Waited the time in it the run waited for
	// a person, and Held the time its wait steps waited.
	Elapsed, Waited, Held time.Duration
	// Steps are the steps with a finished pass or item, in the design's
	// order, the steps of a looprail step after it.
	Steps []StepTiming
}

// StepTiming is how long a step took: its last pass once it Finished, its
// earlier passes, and its items that passed.
type StepTiming struct {
	Step, Key          string
	Finished           bool
	Took, Waited, Held time.Duration
	Passes             []Pass
	Items              []ItemTiming
}

// Pass is one finished pass of a step: an attempt, or a loop before.
type Pass struct {
	Started, Finished  time.Time
	Took, Waited, Held time.Duration
}

// ItemTiming is how long after its for_each step started an item passed,
// its index from 0: items run side by side.
type ItemTiming struct {
	Item               int
	Label              string
	Took, Waited, Held time.Duration
}

// Timing is how long the run's finished work took.
func (s *Snapshot) Timing() Timing {
	t := Timing{Elapsed: s.Elapsed, Waited: s.Waited(), Held: s.Held()}
	Each(s.Root, func(n *Node) {
		if n.S == nil {
			return
		}
		st := StepTiming{Step: n.Name, Key: n.Key, Passes: s.passes(n.S)}
		if p, ok := s.pass(n.S.Started, n.S.Finished, n.S.Name); ok && model.Settled(n.S.Status) {
			st.Finished, st.Took, st.Waited, st.Held = true, p.Took, p.Waited, p.Held
		}
		if n.S.Started != nil {
			st.Items = s.itemTimes(n, *n.S.Started)
		}
		if st.Finished || len(st.Passes) > 0 || len(st.Items) > 0 {
			t.Steps = append(t.Steps, st)
		}
	})
	return t
}

// passes are the finished earlier passes of step: its attempts, and its
// loops before.
func (s *Snapshot) passes(step *model.Step) []Pass {
	var out []Pass
	add := func(st, fin *time.Time) {
		if p, ok := s.pass(st, fin, step.Name); ok {
			out = append(out, p)
		}
	}
	for _, a := range step.Attempts {
		add(a.Started, a.Finished)
	}
	for _, e := range s.Run.Earlier {
		if Loopless(e.Name) == step.Name {
			add(e.Started, e.Finished)
		}
	}
	return out
}

// pass is the pass of the step named step from st to fin, the time its
// questions waited for a person and it waited on its condition left out;
// false when it did not finish.
func (s *Snapshot) pass(st, fin *time.Time, step string) (Pass, bool) {
	if st == nil || fin == nil || !fin.After(*st) {
		return Pass{}, false
	}
	return Pass{Started: *st, Finished: *fin, Took: fin.Sub(*st) - s.Waits.idle(*st, *fin, s.Now, step),
		Waited: s.Waits.Waited(*st, *fin, s.Now, step), Held: s.Waits.Held(*st, *fin, s.Now, step)}, true
}

// itemTimes are the items of n that passed after from, each timed from
// from, the time the run waited for a person or on a wait step left out.
func (s *Snapshot) itemTimes(n *Node, from time.Time) []ItemTiming {
	var out []ItemTiming
	for _, it := range n.Items {
		if it.St != Passed {
			continue
		}
		end, ok := s.itemEnd(n, it)
		if ok && end.After(from) {
			out = append(out, ItemTiming{Item: it.Index, Label: it.Label, Took: end.Sub(from) - s.Waits.idle(from, end, s.Now, ""),
				Waited: s.Waits.Waited(from, end, s.Now, ""), Held: s.Waits.Held(from, end, s.Now, "")})
		}
	}
	return out
}

// itemEnd is when an item finished: its run's last step, for a looprail
// step's item, else when the waits saw it settle.
func (s *Snapshot) itemEnd(n *Node, it *Item) (time.Time, bool) {
	if it.Frame != nil {
		var end time.Time
		Each(it.Frame, func(x *Node) {
			if x.S != nil && x.S.Finished != nil && x.S.Finished.After(end) {
				end = *x.S.Finished
			}
		})
		return end, !end.IsZero()
	}
	return s.Waits.ItemEnd(LoopOf(n.S), it.Index)
}

// EachStep is the for_each step with two items or more the focus is in,
// the outermost, or the focus itself when it runs per item.
func (s *Snapshot) EachStep() *Node {
	f := s.Focus
	if f == nil {
		return nil
	}
	if f.Tiles != nil {
		return f.Tiles.Node
	}
	if f.Leaf != nil && len(f.Leaf.Items) > 1 {
		return f.Leaf
	}
	return nil
}

// Each calls fn for every step of f, and of every frame under it.
func Each(f *Frame, fn func(*Node)) {
	for _, n := range f.Nodes {
		fn(n)
		if n.Frame != nil {
			Each(n.Frame, fn)
		}
		for _, it := range n.Items {
			if it.Frame != nil && it.Frame != n.Frame {
				Each(it.Frame, fn)
			}
		}
	}
}

// loopMark is the loop of a looprail step in a loop path, as @2.
var loopMark = regexp.MustCompile(`@\d+`)

// Loopless is a loop path without the loop of each looprail step: the
// name the step's events give it.
func Loopless(loopPath string) string { return loopMark.ReplaceAllString(loopPath, "") }

// runBounds are when the run's first step started and its last one
// finished.
func runBounds(run *model.Run) (first, last time.Time) {
	for _, list := range [][]*model.Step{run.Steps, run.Earlier} {
		for _, s := range list {
			if s.Started != nil && (first.IsZero() || s.Started.Before(first)) {
				first = *s.Started
			}
			if s.Finished != nil && s.Finished.After(last) {
				last = *s.Finished
			}
			if s.Started != nil && s.Started.After(last) {
				last = *s.Started
			}
		}
	}
	return first, last
}
