package progress

import "time"

// minWork is how much work, person and wait time left out, a run does
// before an estimate is tried: less is too little to go on.
const minWork = 5 * time.Minute

// overrun is how close to the slowest sample the running work may come
// before no estimate is given: it already ran about as long as any.
const overrun = 20 * time.Second

// Soon is the low end of a range under which it reads as up to its high
// end.
const Soon = 30 * time.Second

// Kind is how an estimate was made.
type Kind string

const (
	// Unknown is no estimate: Why says why.
	Unknown Kind = "Unknown"
	// Range is a time left from Lo to Hi.
	Range Kind = "Range"
	// Floor is a range whose ends round the same: at least Lo.
	Floor Kind = "Floor"
)

// Why is why an estimate is unknown.
type Why string

const (
	// LittleWork is under five minutes of work, person and wait time left
	// out, or no step started.
	LittleWork Why = "little_work"
	// NoSamples is a first pass of a step not seen to end, and fewer than
	// two items of the for_each step finished.
	NoSamples Why = "no_samples"
	// OneSample is one earlier pass of the step: one is no range.
	OneSample Why = "one_sample"
	// Overran is work that already ran about as long as every sample.
	Overran Why = "overran"
	// MoreLeft is, for the run as a whole, steps left that the samples do
	// not cover.
	MoreLeft Why = "more_left"
	// Ended is a run that ended: nothing is left.
	Ended Why = "ended"
	// Holding is a step that runs now that is a wait step waiting on its
	// condition: when the condition holds is not work, and nothing times
	// it.
	Holding Why = "waiting"
)

// Source is what an estimate's samples are.
type Source string

const (
	// Passes are the earlier passes of the step that runs now.
	Passes Source = "passes"
	// Items are the items of the for_each step that passed.
	Items Source = "items"
)

// Estimate is how long the running work has left. It is never one number:
// a range from the fastest to the slowest of at least two samples, or
// none.
type Estimate struct {
	Kind Kind
	// Why says why the estimate is unknown; empty when it is not.
	Why Why
	// Step is the step it estimates, by its own name, and Key its name in
	// the events; empty when there are no samples.
	Step, Key string
	// Lo and Hi are the time left, the fastest and the slowest sample less
	// how far in the work is; zero when Kind is Unknown. Lo is never below
	// zero, though the work may be in further than the fastest sample took,
	// and a Lo of Soon or less reads as up to Hi.
	Lo, Hi time.Duration
	Basis  Basis
}

// Basis is what an estimate is drawn from.
type Basis struct {
	// From is what the samples are; empty when there are none.
	From Source
	// Samples are how long each took, the time the run waited for a person
	// or on a wait step left out: an earlier pass, or an item timed from its
	// step's start.
	// Fastest and Slowest are their spread.
	Samples          []time.Duration
	Fastest, Slowest time.Duration
	// Of is how many items the for_each step has, for Items.
	Of int
	// In is how far in the work is, person and wait time left out: the pass
	// that runs now, or the for_each step since it started.
	In time.Duration
	// Unseen says some samples began before the waits began, so they may
	// hold time the run waited for a person that none took out.
	Unseen bool
}

// Estimate is how long the step that runs now has left: from its earlier
// passes, else from the items of the for_each step it is in.
func (s *Snapshot) Estimate() Estimate {
	if s.Ended {
		return Estimate{Kind: Unknown, Why: Ended}
	}
	if f := s.Focus; f != nil && f.Leaf != nil && f.Leaf.St == Waiting {
		return Estimate{Kind: Unknown, Why: Holding, Step: f.Leaf.Name, Key: f.Leaf.Key}
	}
	work := s.Elapsed - s.Waits.idle(s.Start, s.Now, s.Now, "")
	if s.Start.IsZero() || work < minWork {
		return Estimate{Kind: Unknown, Why: LittleWork}
	}
	if e, ok := s.repeat(); ok {
		return e
	}
	if e, ok := s.counted(); ok {
		return e
	}
	return Estimate{Kind: Unknown, Why: NoSamples}
}

// RunEstimate is how long the run has left: the step's estimate when no
// other step is left that its samples do not cover, else unknown. Neither
// counts more rounds a gate's send-back may bring.
func (s *Snapshot) RunEstimate() Estimate {
	e := s.Estimate()
	if e.Kind == Unknown {
		return e
	}
	var target *Node
	Each(s.Root, func(n *Node) {
		if n.Key == e.Key {
			target = n
		}
	})
	if left, _ := leftBeside(s.Root, target); left {
		return Estimate{Kind: Unknown, Why: MoreLeft, Step: e.Step, Key: e.Key, Basis: e.Basis}
	}
	return e
}

// leftBeside says a step of f has not settled that is not target, under it
// or a looprail step it is in, and holds that target is in f.
func leftBeside(f *Frame, target *Node) (left, holds bool) {
	for _, n := range f.Nodes {
		if n == target {
			holds = true
			continue
		}
		var under, in bool
		for _, sub := range frames(n) {
			l, h := leftBeside(sub, target)
			under, in = under || l, in || h
		}
		holds = holds || in
		left = left || under || !in && !settledState(n.St)
	}
	return left, holds
}

// frames are the frames under n.
func frames(n *Node) []*Frame {
	var out []*Frame
	if n.Frame != nil {
		out = append(out, n.Frame)
	}
	for _, it := range n.Items {
		if it.Frame != nil && it.Frame != n.Frame {
			out = append(out, it.Frame)
		}
	}
	return out
}

// repeat estimates the step the focus is on from its earlier passes, as a
// send-back runs it again.
func (s *Snapshot) repeat() (Estimate, bool) {
	f := s.Focus
	if f == nil || f.Leaf == nil || f.Leaf.St != Running || f.Leaf.S == nil || f.Leaf.S.Started == nil || len(f.Leaf.Items) > 0 {
		return Estimate{}, false
	}
	step := f.Leaf.S
	passes := s.passes(step)
	if len(passes) == 0 {
		return Estimate{}, false
	}
	b := Basis{From: Passes, Unseen: s.Waits.Unseen(*step.Started)}
	for _, p := range passes {
		b.Samples = append(b.Samples, p.Took)
		b.Unseen = b.Unseen || s.Waits.Unseen(p.Started)
	}
	b.In = s.Now.Sub(*step.Started) - s.Waits.idle(*step.Started, s.Now, s.Now, step.Name)
	return ranged(f.Leaf, b), true
}

// counted estimates the for_each step the focus is in from its items that
// passed: what is left is bound by the slowest of them, and the item
// running longest has no bound at all.
func (s *Snapshot) counted() (Estimate, bool) {
	n := s.EachStep()
	if n == nil || n.S == nil || n.S.Started == nil || n.St == Passed || n.St == Waiting {
		return Estimate{}, false
	}
	from := *n.S.Started
	items := s.itemTimes(n, from)
	if len(items) < 2 || len(items) >= len(n.Items) {
		return Estimate{}, false
	}
	b := Basis{From: Items, Of: len(n.Items), Unseen: s.Waits.Unseen(from)}
	for _, it := range items {
		b.Samples = append(b.Samples, it.Took)
	}
	b.In = s.Now.Sub(from) - s.Waits.idle(from, s.Now, s.Now, "")
	return ranged(n, b), true
}

// ranged is the estimate of the step of n from b.
func ranged(n *Node, b Basis) Estimate {
	b.Fastest, b.Slowest = spread(b.Samples)
	e := Estimate{Kind: Unknown, Step: n.Name, Key: n.Key, Basis: b}
	switch {
	case len(b.Samples) < 2:
		e.Why = OneSample
	case b.Slowest-b.In <= overrun:
		e.Why = Overran
	default:
		e.Lo, e.Hi = max(b.Fastest-b.In, 0), b.Slowest-b.In
		e.Kind = Range
		if e.Lo > Soon && Rounded(e.Lo) == Rounded(e.Hi) {
			e.Kind = Floor
		}
	}
	return e
}

// Rounded is a time left as an estimate tells it: to the minute from 10
// minutes up, at least 1, else to 10 seconds.
func Rounded(d time.Duration) time.Duration {
	if d >= 10*time.Minute {
		return max((d+30*time.Second)/time.Minute, 1) * time.Minute
	}
	return d.Round(10 * time.Second)
}

// spread is the fastest and the slowest of samples.
func spread(samples []time.Duration) (lo, hi time.Duration) {
	lo, hi = samples[0], samples[0]
	for _, s := range samples[1:] {
		lo, hi = min(lo, s), max(hi, s)
	}
	return lo, hi
}
