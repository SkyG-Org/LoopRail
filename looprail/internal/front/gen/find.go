package gen

import (
	"slices"
	"strconv"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Target is one part of the run a reference names, as the run stands: a
// step, an item of it when Index is 0 or more, or a round of it when Round
// is. Item is nil for an item not known yet. In is the frame the step is
// a step of, and Chain the looprail steps above it.
type Target struct {
	Node  *progress.Node
	Item  *progress.Item
	Index int
	Round int
	In    *progress.Frame
	Chain []progress.Link
}

// Finder resolves references against a run read at a time.
type Finder struct {
	snap *progress.Snapshot
}

// NewFinder resolves references against snap.
func NewFinder(snap *progress.Snapshot) *Finder { return &Finder{snap: snap} }

// Snapshot is the run read at a time the finder resolves against.
func (f *Finder) Snapshot() *progress.Snapshot { return f.snap }

type at struct {
	frame *progress.Frame
	chain []progress.Link
}

// Find is what ref names in the run now: a step of a looprail step that
// runs per item stands for that step in every item. It is false when the
// run has no such step, item or round; a step of a looprail step that has
// not run is found in its design.
func (f *Finder) Find(ref string) ([]Target, bool) {
	r, ok := parseStep(ref)
	if !ok {
		return nil, false
	}
	frames := []at{{frame: f.snap.Root}}
	var out []Target
	for i, sg := range r.segs {
		last := i == len(r.segs)-1
		var next []at
		for _, a := range frames {
			n := nodeNamed(a.frame, sg.name)
			if n == nil {
				continue
			}
			if last {
				t := Target{Node: n, Index: sg.item, Round: r.round, In: a.frame, Chain: a.chain}
				if sg.item >= 0 {
					if sg.item < len(n.Items) {
						t.Item = n.Items[sg.item]
					} else if n.D.ForEach == "" {
						continue
					}
				}
				out = append(out, t)
				continue
			}
			next = append(next, f.under(n, sg.item, a.chain)...)
		}
		frames = next
	}
	if len(out) == 0 {
		_, known := shapeOf(f.snap.Run).design(ref)
		return nil, known
	}
	return out, true
}

// under are the frames n runs: that of its item item, of each of its items
// with item -1, or its own; drawn from the design while it has not run.
func (f *Finder) under(n *progress.Node, item int, chain []progress.Link) []at {
	if n.D.Kind != spec.KindLooprail {
		return nil
	}
	switch {
	case item >= 0 && item < len(n.Items) && n.Items[item].Frame != nil:
		it := n.Items[item]
		return []at{{frame: it.Frame, chain: link(chain, n, it)}}
	case item < 0 && len(n.Items) > 1:
		var out []at
		for _, it := range n.Items {
			if it.Frame != nil {
				out = append(out, at{frame: it.Frame, chain: link(chain, n, it)})
			}
		}
		return out
	case item < 0 && n.Frame != nil:
		var it *progress.Item
		if len(n.Items) == 1 {
			it = n.Items[0]
		}
		return []at{{frame: n.Frame, chain: link(chain, n, it)}}
	}
	return []at{{frame: f.snap.Tree.DesignFrame(n.D.Step, n.Key, n.Loop+"@1"), chain: link(chain, n, nil)}}
}

func link(chain []progress.Link, n *progress.Node, it *progress.Item) []progress.Link {
	return append(slices.Clone(chain), progress.Link{Node: n, Item: it})
}

func nodeNamed(f *progress.Frame, name string) *progress.Node {
	for _, n := range f.Nodes {
		if n.Name == name {
			return n
		}
	}
	return nil
}

// Frame is the frame of of, as a steps component names it: the run's for
// "", else the run of a looprail step or of one item of it; false when of
// names none.
func (f *Finder) Frame(of string) (*progress.Frame, []progress.Link, bool) {
	if of == "" {
		return f.snap.Root, nil, true
	}
	ts, ok := f.Find(of)
	if !ok || len(ts) != 1 || ts[0].Round > 0 {
		return nil, nil, false
	}
	t := ts[0]
	item := t.Index
	if item < 0 && len(t.Node.Items) > 1 {
		return nil, nil, false
	}
	under := f.under(t.Node, item, t.Chain)
	if len(under) != 1 {
		return nil, nil, false
	}
	return under[0].frame, under[0].chain, true
}

// State is the target's state, as front/progress words it: a round before
// the one its step is on was sent back.
func (t Target) State() string {
	switch {
	case t.Round > 0:
		s := t.Node.S
		switch {
		case s == nil || t.Round > max(s.Loops, len(s.Rounds)):
			return progress.Pending
		case t.Round == max(s.Loops, len(s.Rounds)):
			return t.Node.St
		}
		if r := roundOf(s, t.Round); r != nil && r.Status == model.Passed {
			return progress.Passed
		}
		return progress.Sent
	case t.Index >= 0:
		if t.Item == nil {
			return progress.Pending
		}
		return t.Item.St
	}
	return t.Node.St
}

func roundOf(s *model.Step, n int) *model.Round {
	for i := range s.Rounds {
		if s.Rounds[i].N == n {
			return &s.Rounds[i]
		}
	}
	return nil
}

// Span is when the target started and ended, nil while it did not; a
// round before the latest whose run no attempt keeps has neither.
func (t Target) Span() (start, end *time.Time) {
	s := t.Node.S
	switch {
	case t.Index >= 0:
		if t.Item == nil || t.Item.It == nil {
			return nil, nil
		}
		return t.Item.It.Started, t.Item.It.Finished
	case s == nil:
		return nil, nil
	case t.Round > 0:
		if r := roundOf(s, t.Round); r != nil {
			return r.Started, r.Finished
		}
		if t.Round == s.Loops {
			return s.Started, s.Finished
		}
		for _, a := range s.Attempts {
			if a.Loop == t.Round {
				return a.Started, a.Finished
			}
		}
		return nil, nil
	}
	return s.Started, s.Finished
}

// Count is how many of the parts the target holds finished, and how many
// it holds: the steps of the looprail it runs, or the items of a for_each
// step; zero of zero for a step that holds none.
func (t Target) Count() (done, of int) {
	if t.Round > 0 {
		return 0, 0
	}
	if t.Index >= 0 {
		if t.Item == nil || t.Item.Frame == nil {
			return 0, 0
		}
		return progress.PassedCount(t.Item.Frame.Nodes), len(t.Item.Frame.Nodes)
	}
	if len(t.Node.Items) > 1 {
		return progress.ItemsPassed(t.Node.Items), len(t.Node.Items)
	}
	if t.Node.Frame != nil {
		return progress.PassedCount(t.Node.Frame.Nodes), len(t.Node.Frame.Nodes)
	}
	return 0, 0
}

// Loop is the loop path that names the target, which the pages pin and
// open: an item's, else its step's.
func (t Target) Loop() string {
	if t.Index >= 0 && t.Item != nil {
		return t.Item.Loop
	}
	return t.Node.Loop
}

// Key is the target's name in the events, as outer[1]/inner, with its item
// or round.
func (t Target) Key() string {
	k := t.Node.Key
	if t.Index >= 0 {
		k += "[" + strconv.Itoa(t.Index) + "]"
	}
	if t.Round > 0 {
		k += "@" + strconv.Itoa(t.Round)
	}
	return k
}

// Holds says the leaf l is the target or runs inside it.
func (t Target) Holds(l progress.Leaf) bool {
	if t.Index >= 0 {
		return t.Item != nil && slices.ContainsFunc(l.Chain, func(k progress.Link) bool { return k.Item == t.Item })
	}
	return l.Node == t.Node || slices.ContainsFunc(l.Chain, func(k progress.Link) bool { return k.Node == t.Node })
}

// Live is the step that runs, asks or failed under the targets now, the
// one the page's focus would pick: asking first, then failed, then the one
// running longest; nil when none is.
func (f *Finder) Live(ts []Target) *progress.Leaf {
	var best *progress.Leaf
	for i, l := range f.snap.Tree.Leaves {
		if !progress.Live(l.Node.St) || !slices.ContainsFunc(ts, func(t Target) bool { return t.Round == 0 && t.Holds(l) }) {
			continue
		}
		if best == nil || liveRank(l.Node.St) < liveRank(best.Node.St) ||
			liveRank(l.Node.St) == liveRank(best.Node.St) && progress.Started(l.Node).Before(progress.Started(best.Node)) {
			best = &f.snap.Tree.Leaves[i]
		}
	}
	return best
}

func liveRank(st string) int {
	switch st {
	case progress.Asking:
		return 0
	case progress.Failed:
		return 1
	case progress.Running:
		return 2
	}
	return 3
}

// Joint is the state of several targets drawn as one: asking, failed,
// waiting, running, stopped or sent when one of them is, in that order,
// passed when each passed or was skipped, pending when none started, and
// Partly when some are done and the rest wait.
func Joint(states []string) string {
	if len(states) == 0 {
		return progress.Pending
	}
	for _, st := range []string{progress.Asking, progress.Failed, progress.Waiting, progress.Running, progress.Stopped, progress.Sent} {
		if slices.Contains(states, st) {
			return st
		}
	}
	done := 0
	for _, st := range states {
		if st == progress.Passed || st == progress.Skipped {
			done++
		}
	}
	switch done {
	case len(states):
		return progress.Passed
	case 0:
		return progress.Pending
	}
	return Partly
}

// Partly is the joint state of targets some of which are done while the
// others have not started.
const Partly = "partly"

// Done says a state is settled for good: passed or skipped.
func Done(st string) bool { return st == progress.Passed || st == progress.Skipped }

// Ran are the steps of the target's frame that ran in its round: those
// whose step reached that loop, in the frame's order.
func (t Target) Ran() []*progress.Node {
	if t.Round == 0 || t.In == nil {
		return nil
	}
	var out []*progress.Node
	for _, n := range t.In.Nodes {
		if n.S != nil && n.S.Loops >= t.Round {
			out = append(out, n)
		}
	}
	return out
}

// Rounds is how many rounds the step of t ran so far.
func (t Target) Rounds() int {
	s := t.Node.S
	if s == nil || s.Loops == 0 && len(s.Rounds) == 0 {
		return 0
	}
	return max(s.Loops, len(s.Rounds))
}

// SendsBack says the step of the node can send the run back: it has an
// on_fail.
func SendsBack(n *progress.Node) bool {
	return n.D.OnFail != "" && n.D.Kind != spec.KindLooprail
}
