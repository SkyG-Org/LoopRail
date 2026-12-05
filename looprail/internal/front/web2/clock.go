package web2

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
)

// minWork is how much work, person time left out, a run does before the
// time line tries an estimate: less is too little to go on.
const minWork = 5 * time.Minute

// Clock is a time the page shows, which the page's script counts on from
// Since while it is set: Base seconds, plus the time since Since. Text is
// the time at the render, which only the whole page shows: the parts of an
// Update leave it out, so that Base and Since, which a running clock keeps
// from one render to the next, make the same HTML while nothing changes.
type Clock struct {
	Base  int64
	Since string
	Text  string
}

// clockOf is a clock that shows value now, and counts on while running.
// A running clock counts from when the page began following the run, to
// the second, rather than from now: its Base and Since stay the same from
// one render to the next as long as it runs.
func (b *builder) clockOf(value time.Duration, running bool) Clock {
	c := Clock{Base: int64(value / time.Second), Text: clock(value)}
	if running {
		from := b.waits.Since().Truncate(time.Second)
		base := value - b.now.Sub(from)
		c.Base, c.Since = int64(math.Floor(base.Seconds())), from.UTC().Format(time.RFC3339)
	}
	return c
}

// clock is a duration as a clock shows it: 4:05, or 1:02:05.
func clock(d time.Duration) string {
	s := max(int64(d/time.Second), 0)
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// span is a duration in words: 45 s, 12 min, 1 h 05 min.
func spanWords(d time.Duration) string {
	s := max(int64((d+time.Second/2)/time.Second), 0)
	switch {
	case s < 60:
		return fmt.Sprintf("%d s", s)
	case s < 600:
		if s%60 == 0 {
			return fmt.Sprintf("%d min", s/60)
		}
		return fmt.Sprintf("%d min %02d s", s/60, s%60)
	case s < 3600:
		return fmt.Sprintf("%d min", (s+30)/60)
	}
	return fmt.Sprintf("%d h %02d min", s/3600, s/60%60)
}

// minutes is a remaining time in whole minutes, at least 1.
func minutes(d time.Duration) int64 { return max(int64((d+30*time.Second)/time.Minute), 1) }

// inWords is how long something runs so far, in whole minutes: a time
// line drawn again every few seconds says the same until a minute passes.
func inWords(d time.Duration) string {
	if d < time.Minute {
		return "under a minute"
	}
	return fmt.Sprintf("%d min", int64(d/time.Minute))
}

// TimeLine is what the page says of time: the estimate, or none, with what
// it is drawn from and what it leaves out, the run's clock and the time it
// waited for a person, which no estimate counts.
type TimeLine struct {
	// Head is the estimate, Kind how it was made: Unknown, Range or
	// Floor. Source says what it is drawn from, and NotCounted what it
	// leaves out.
	Head, Kind, Source, NotCounted string
	Elapsed                        Clock
	// Stopped says the run's clock waits on a person: nothing runs.
	Stopped bool
	// Waited is how long the run waited for a person, as the page saw it,
	// and WaitedNote what that leaves out; nil when it waited for none.
	Waited     *Clock
	WaitedNote string
	// Late says the page began following the run after it started, and
	// what it may know less of for that; empty when it saw the run start.
	Late string
	// Queue is how many steps wait for a slot of a limit.
	Queue string
	// Done says the run ended: Head is its duration.
	Done bool
}

// sample is how long one earlier run took, person time left out.
type sample = time.Duration

// spread is the fastest and the slowest of samples.
func spread(samples []sample) (lo, hi sample) {
	lo, hi = samples[0], samples[0]
	for _, s := range samples[1:] {
		lo, hi = min(lo, s), max(hi, s)
	}
	return lo, hi
}

// estimate is the time line's estimate, from what the run did so far. It
// never gives one number: a range from the fastest to the slowest of at
// least two samples, of the same step's earlier passes or of the items of
// the for_each step the run is in, or none.
func (b *builder) estimate(tl *TimeLine) {
	tl.Head, tl.Kind = "Can't tell yet", "Unknown"
	tl.NotCounted = "Not counted: steps after this one, more rounds if a gate sends the run back, and any time the run waits for you."
	work := b.elapsed - b.waits.waited(b.start, b.now, b.now, "")
	known := b.knownWords()
	if known != "" {
		tl.Head += " · " + known
	}
	if b.start.IsZero() || work < minWork {
		tl.Source, tl.NotCounted = "Under 5 minutes of work so far: too little to go on.", ""
		return
	}
	if b.repeat(tl) || b.counted(tl) {
		return
	}
	tl.Source = "No step has run twice yet and fewer than 2 items have finished, so there is nothing to measure from."
}

// knownWords is what the page knows of what is left: the steps of the run
// not started yet, and the lists not known yet.
func (b *builder) knownWords() string {
	var parts []string
	left := 0
	for _, n := range b.root.nodes {
		if n.st == stPending || n.st == stAgain {
			left++
		}
	}
	if left > 0 {
		parts = append(parts, plural(left, "more step", "more steps"))
	}
	frames := []*frame{b.root}
	if b.focus != nil && b.focus.frame != b.root {
		frames = append(frames, b.focus.frame)
	}
	lists := 0
	for _, f := range frames {
		for _, n := range f.nodes {
			if n.hatch {
				lists++
			}
		}
	}
	if lists > 0 {
		parts = append(parts, plural(lists, "list not known yet", "lists not known yet"))
	}
	return strings.Join(parts, ", ")
}

// repeat estimates the step the focus is on from its earlier passes in
// this run, as a send-back runs it again.
func (b *builder) repeat(tl *TimeLine) bool {
	f := b.focus
	if f == nil || f.leaf == nil || f.leaf.st != stRunning || f.leaf.s == nil || f.leaf.s.Started == nil || len(f.leaf.items) > 0 {
		return false
	}
	s := f.leaf.s
	var samples []sample
	unseen := b.waits.unseen(*s.Started)
	add := func(st, fin *time.Time) {
		if st != nil && fin != nil && fin.After(*st) {
			samples = append(samples, fin.Sub(*st)-b.waits.waited(*st, *fin, b.now, s.Name))
			unseen = unseen || b.waits.unseen(*st)
		}
	}
	for _, a := range s.Attempts {
		add(a.Started, a.Finished)
	}
	for _, e := range b.run.Earlier {
		if loopless(e.Name) == s.Name {
			add(e.Started, e.Finished)
		}
	}
	if len(samples) == 0 {
		return false
	}
	in := b.now.Sub(*s.Started) - b.waits.waited(*s.Started, b.now, b.now, s.Name)
	lo, hi := spread(samples)
	defer b.unseenNote(tl, unseen, "passes")
	if len(samples) == 1 {
		tl.Source = fmt.Sprintf("Repeat: the one earlier pass of %s took %s. One pass is not enough for a range. This pass is %s in.", f.leaf.name, spanWords(lo), inWords(in))
		return true
	}
	tl.Source = fmt.Sprintf("Repeat: %d earlier passes of %s took %s to %s. This pass is %s in.", len(samples), f.leaf.name, spanWords(lo), spanWords(hi), inWords(in))
	if hi-in <= 20*time.Second {
		tl.Source += " It already ran longer than every earlier pass, so there is no estimate."
		return true
	}
	tl.Head, tl.Kind = b.rangeWords(f.leaf.name, lo-in, hi-in)
	return true
}

// counted estimates the for_each step the focus is in from its items that
// finished: what is left is bound by the slowest of them, and the item
// running longest has no bound at all.
func (b *builder) counted(tl *TimeLine) bool {
	n := b.eachStep()
	if n == nil || n.s == nil || n.s.Started == nil || n.st == stPassed {
		return false
	}
	from := *n.s.Started
	var samples []sample
	for _, it := range n.items {
		if it.st != stPassed {
			continue
		}
		end, ok := b.itemEnd(n, it)
		if ok && end.After(from) {
			samples = append(samples, end.Sub(from)-b.waits.waited(from, end, b.now, ""))
		}
	}
	if len(samples) < 2 || len(samples) >= len(n.items) {
		return false
	}
	lo, hi := spread(samples)
	in := b.now.Sub(from) - b.waits.waited(from, b.now, b.now, "")
	defer b.unseenNote(tl, b.waits.unseen(from), "items")
	tl.Source = fmt.Sprintf("Counted: %d of %d items of %s finished after %s to %s. The item running longest has no bound.",
		len(samples), len(n.items), n.name, spanWords(lo), spanWords(hi))
	if hi-in <= 20*time.Second {
		tl.Source += " The items left already ran longer than every finished one, so there is no estimate."
		return true
	}
	tl.Head, tl.Kind = b.rangeWords(n.name, lo-in, hi-in)
	return true
}

// unseenNote warns, when the samples of an estimate began before the page
// began following the run, that they may hold time the run waited for a
// person: the page did not see those questions, so it took none of them
// out. what names the samples: passes or items.
func (b *builder) unseenNote(tl *TimeLine, unseen bool, what string) {
	if !unseen {
		return
	}
	tl.Source += fmt.Sprintf(" Some of these %s ran before this page began following the run: any time the run waited for you then is not known, and may be inside these times.", what)
	tl.NotCounted = "Not counted: steps after this one and more rounds if a gate sends the run back. Taken out: only the time the run waited for you while this page was open."
}

// eachStep is the for_each step with two items or more the focus is in,
// the outermost, or the focus itself when it runs per item.
func (b *builder) eachStep() *node {
	f := b.focus
	if f == nil {
		return nil
	}
	if f.tiles != nil {
		return f.tiles.n
	}
	if f.leaf != nil && len(f.leaf.items) > 1 {
		return f.leaf
	}
	return nil
}

// itemEnd is when an item finished: its run's last step, for a looprail
// step's item, else when the page saw it settle.
func (b *builder) itemEnd(n *node, it *item) (time.Time, bool) {
	if it.frame != nil {
		var end time.Time
		each(it.frame, func(x *node) {
			if x.s != nil && x.s.Finished != nil && x.s.Finished.After(end) {
				end = *x.s.Finished
			}
		})
		return end, !end.IsZero()
	}
	return b.waits.itemEnd(n.key, it.i)
}

// rangeWords is the headline of a range of what is left of step: a floor
// when the fastest is already behind.
func (b *builder) rangeWords(step string, lo, hi time.Duration) (string, string) {
	if lo <= 30*time.Second {
		return fmt.Sprintf("%s: up to about %s more", step, roughly(hi)), "Range"
	}
	if roughly(lo) == roughly(hi) {
		return fmt.Sprintf("%s: at least about %s more", step, roughly(lo)), "Floor"
	}
	return fmt.Sprintf("%s: about %s to %s more", step, roughly(lo), roughly(hi)), "Range"
}

// roughly is a time left in words, to the minute from 10 minutes up.
func roughly(d time.Duration) string {
	if d >= 10*time.Minute {
		return fmt.Sprintf("%d min", minutes(d))
	}
	return spanWords(d.Round(10 * time.Second))
}

// each calls fn for every step of f, and of every frame under it.
func each(f *frame, fn func(*node)) {
	for _, n := range f.nodes {
		fn(n)
		if n.frame != nil {
			each(n.frame, fn)
		}
		for _, it := range n.items {
			if it.frame != nil && it.frame != n.frame {
				each(it.frame, fn)
			}
		}
	}
}

// loopless is a loop path without the loop of each looprail step: the
// name the step's events give it.
func loopless(loopPath string) string { return loopMark.ReplaceAllString(loopPath, "") }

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

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// times is how often: once, twice, 3 times.
func times(n int) string {
	switch n {
	case 1:
		return "once"
	case 2:
		return "twice"
	}
	return fmt.Sprintf("%d times", n)
}
