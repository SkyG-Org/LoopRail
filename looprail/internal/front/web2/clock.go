package web2

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
)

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
	// Head is the estimate, Kind how it was made: Operator, Unknown,
	// Range or Floor. Confidence is how sure the operator is of its own.
	// Source says what it is drawn from, and NotCounted what it leaves
	// out.
	Head, Kind, Confidence, Source, NotCounted string
	Elapsed                                    Clock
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

// estimate is the time line's estimate: the operator's own, when its
// latest status update gives one, else the page's, from what the run did
// so far, in words: progress makes it, and never gives one number.
func (b *builder) estimate(tl *TimeLine) {
	if b.operatorEstimate(tl) {
		return
	}
	tl.Head, tl.Kind = "Can't tell yet", "Unknown"
	tl.NotCounted = "Not counted: steps after this one, more rounds if a gate sends the run back, and any time the run waits for you."
	if known := b.knownWords(); known != "" {
		tl.Head += " · " + known
	}
	e := b.snap.Estimate()
	bs := e.Basis
	switch {
	case e.Why == progress.LittleWork:
		tl.Source, tl.NotCounted = "Under 5 minutes of work so far: too little to go on.", ""
		return
	case bs.From == progress.Passes && len(bs.Samples) == 1:
		tl.Source = fmt.Sprintf("Repeat: the one earlier pass of %s took %s. One pass is not enough for a range. This pass is %s in.", e.Step, spanWords(bs.Fastest), inWords(bs.In))
	case bs.From == progress.Passes:
		tl.Source = fmt.Sprintf("Repeat: %d earlier passes of %s took %s to %s. This pass is %s in.", len(bs.Samples), e.Step, spanWords(bs.Fastest), spanWords(bs.Slowest), inWords(bs.In))
		if e.Why == progress.Overran {
			tl.Source += " It already ran longer than every earlier pass, so there is no estimate."
		}
	case bs.From == progress.Items:
		tl.Source = fmt.Sprintf("Counted: %d of %d items of %s finished after %s to %s. The item running longest has no bound.",
			len(bs.Samples), bs.Of, e.Step, spanWords(bs.Fastest), spanWords(bs.Slowest))
		if e.Why == progress.Overran {
			tl.Source += " The items left already ran longer than every finished one, so there is no estimate."
		}
	default:
		tl.Source = "No step has run twice yet and fewer than 2 items have finished, so there is nothing to measure from."
		return
	}
	if e.Kind != progress.Unknown {
		tl.Head, tl.Kind = rangeWords(e), string(e.Kind)
	}
	b.unseenNote(tl, bs)
}

// operatorEstimate puts the operator's own estimate on the time line, with
// its confidence, what it rests on and the page's own range for the whole
// run beside it, when it has one, and says it did. An update whose
// estimate is looprail's, or none, leaves the time line to the page's own,
// as does the operator's own once its latest end passed, since a status
// turn that runs out or fails posts no newer one.
func (b *builder) operatorEstimate(tl *TimeLine) bool {
	op := b.run.Operator
	if op == nil || op.Status == nil || op.Status.ETA == nil || op.Status.ETA.Source != events.ETAOperator || !b.now.Before(op.Status.ETA.To) {
		return false
	}
	s := op.Status
	words := model.ETAWords(*s, b.now)
	tl.Head, tl.Kind = strings.ToUpper(words[:1])+words[1:], "Operator"
	if s.Confidence != "" {
		tl.Confidence = s.Confidence + " confidence"
	}
	tl.Source = "The operator's own estimate"
	if basis := plain(s.ETA.Basis); basis != "" {
		tl.Source += ", from " + strings.TrimSuffix(basis, ".")
	}
	tl.Source += "."
	check := plain(s.ETA.Check)
	switch e := b.snap.RunEstimate(); {
	case e.Kind != progress.Unknown:
		tl.Source += " From the run's timings alone: " + rangeWords(e) + "."
		if check != "" {
			tl.Source += " As the operator posted its own, looprail's was more than 3 times apart from it."
		}
	case check != "":
		tl.Source += " Check: " + strings.TrimSuffix(check, ".") + "."
	}
	tl.NotCounted = "Not counted: more rounds if a gate sends the run back, unless the operator allowed for them, and any time the run waits for you."
	return true
}

// knownWords is what the page knows of what is left: the steps of the run
// not started yet, and the lists not known yet.
func (b *builder) knownWords() string {
	var parts []string
	left := 0
	for _, n := range b.root.Nodes {
		if n.St == progress.Pending || n.St == progress.Again {
			left++
		}
	}
	if left > 0 {
		parts = append(parts, plural(left, "more step", "more steps"))
	}
	frames := []*progress.Frame{b.root}
	if b.focus != nil && b.focus.Frame != b.root {
		frames = append(frames, b.focus.Frame)
	}
	lists := 0
	for _, f := range frames {
		for _, n := range f.Nodes {
			if n.Hatch {
				lists++
			}
		}
	}
	if lists > 0 {
		parts = append(parts, plural(lists, "list not known yet", "lists not known yet"))
	}
	return strings.Join(parts, ", ")
}

// unseenNote warns, when the samples of an estimate began before the page
// began following the run, that they may hold time the run waited for a
// person: the page did not see those questions, so it took none of them
// out.
func (b *builder) unseenNote(tl *TimeLine, bs progress.Basis) {
	if !bs.Unseen {
		return
	}
	what := "passes"
	if bs.From == progress.Items {
		what = "items"
	}
	tl.Source += fmt.Sprintf(" Some of these %s ran before this page began following the run: any time the run waited for you then is not known, and may be inside these times.", what)
	tl.NotCounted = "Not counted: steps after this one and more rounds if a gate sends the run back. Taken out: only the time the run waited for you while this page was open."
}

// rangeWords is the headline of an estimate's range: a floor when its ends
// round the same, up to its high end when the fastest is already behind.
func rangeWords(e progress.Estimate) string {
	switch {
	case e.Kind == progress.Floor:
		return fmt.Sprintf("%s: at least about %s more", e.Step, roughly(e.Lo))
	case e.Lo <= progress.Soon:
		return fmt.Sprintf("%s: up to about %s more", e.Step, roughly(e.Hi))
	}
	return fmt.Sprintf("%s: about %s to %s more", e.Step, roughly(e.Lo), roughly(e.Hi))
}

// roughly is a time left in words, as progress rounds it.
func roughly(d time.Duration) string {
	r := progress.Rounded(d)
	if d >= 10*time.Minute {
		return fmt.Sprintf("%d min", int64(r/time.Minute))
	}
	return spanWords(r)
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
