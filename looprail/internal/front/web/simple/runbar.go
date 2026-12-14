package simple

import (
	"cmp"
	"fmt"
	"html/template"
	"slices"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// RunBar is the header's run bar, as the Expert page's draws it: the run's
// state, the limit slots in use and the run's totals, which the section
// Slots & totals holds and sums up on one line while it is collapsed.
type RunBar struct {
	// State is the pill's class, st-<state>, and Words what it says.
	State, Words string
	Meters       []Meter
	// Tokens are the parts of the agents' tokens, and Changed what they
	// changed and read; each empty while there is none.
	Tokens  []Piece
	Changed *Changed
	// TokSum is the tokens as the folded line says them: the context, else
	// the tokens in and out; nil while there are none.
	TokSum *Piece
	// Busy and Slots are the slots in use and the slots there are, across
	// the limits that cap.
	Busy, Slots int
}

// Empty is whether the section Slots & totals has nothing to show: no
// limit slots, no tokens and no changes. Its chevron is hidden then.
func (r RunBar) Empty() bool {
	return len(r.Meters) == 0 && len(r.Tokens) == 0 && r.Changed == nil
}

// Meter is a limit that caps: its key, its name without the agent. prefix,
// its slots in use and waiting, and whether it is saturated (full, or with
// a step waiting) or idle. Fill is the width of its bar.
type Meter struct {
	Key, Name          string
	Used, Max, Waiting int
	Full, Idle         bool
	Fill               template.CSS
}

// Piece is one value of a total and its word, as 39.70M in.
type Piece struct {
	N, W string
}

// Changed is what the run's agents changed and read.
type Changed struct {
	Added, Removed, Edited, Read int
}

// runBar is the header's run bar, as looprail.live paints the Expert
// page's from the same events.
func (b *builder) runBar(v *View) RunBar {
	var r RunBar
	switch {
	case v.End != "":
		r.State, r.Words = "st-"+v.End, v.End
	case b.Over:
		r.State, r.Words = "st-pending", "not followed"
	case b.run.Pause != "":
		r.State, r.Words = "st-asking", b.run.Pause
	case b.run.Idle():
		r.State, r.Words = "st-waiting", "waiting"
	case b.run.State == events.RunRunning:
		r.State, r.Words = "st-running", b.run.State
	default:
		r.State, r.Words = "st-pending", cmp.Or(b.run.State, "starting")
	}
	if !b.Over && v.End == "" {
		r.Meters = meters(b.run.Limits)
	}
	for _, m := range r.Meters {
		r.Busy += m.Used
		r.Slots += m.Max
	}
	t := b.tokens()
	r.Tokens = tokenPieces(t)
	switch {
	case t == nil:
	case t.Context > 0:
		r.TokSum = &Piece{count(t.Context), "ctx"}
	case t.In+t.Out > 0:
		r.TokSum = &Piece{count(t.In + t.Out), "tok"}
	}
	if c := b.run.Changes; c != nil {
		r.Changed = &Changed{Added: c.Added, Removed: c.Removed, Edited: c.FilesEdited, Read: c.FilesRead}
	}
	return r
}

// meters are the limits that cap, saturated first, then by name, so the
// order holds still while nothing fills or empties.
func meters(ls map[string]events.Limit) []Meter {
	var out []Meter
	for key, l := range ls {
		if l.Max <= 0 {
			continue
		}
		waiting := 0
		if l.Waiting != nil {
			waiting = *l.Waiting
		}
		m := Meter{Key: key, Name: strings.TrimPrefix(key, "agent."), Used: l.InUse, Max: l.Max, Waiting: waiting}
		m.Full, m.Idle = m.Used >= m.Max || waiting > 0, m.Used == 0 && waiting == 0
		m.Fill = template.CSS(fmt.Sprintf("width:%d%%", min(100, (m.Used*100+m.Max/2)/m.Max)))
		out = append(out, m)
	}
	slices.SortFunc(out, func(a, b Meter) int {
		if a.Full != b.Full {
			if a.Full {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Key, b.Key))
	})
	return out
}

// tokens adds up the tokens of every step of the run; nil while none
// reported any.
func (b *builder) tokens() *events.Tokens {
	var t *events.Tokens
	for _, s := range slices.Concat(b.run.Steps, b.run.Earlier) {
		if s.Tokens == nil {
			continue
		}
		if t == nil {
			t = &events.Tokens{}
		}
		t.In += s.Tokens.In
		t.Out += s.Tokens.Out
		t.Context += s.Tokens.Context
		t.Unknown = t.Unknown || s.Tokens.Unknown
	}
	return t
}

// tokenPieces are the parts of t, as the Expert page's TOKENS group: in
// and out, a cut-off turn's unknown spend, and the context.
func tokenPieces(t *events.Tokens) []Piece {
	if t == nil {
		return nil
	}
	var out []Piece
	if t.In > 0 || t.Out > 0 {
		out = append(out, Piece{count(t.In), "in"}, Piece{count(t.Out), "out"})
	}
	if t.Unknown {
		if t.In > 0 || t.Out > 0 {
			out = append(out, Piece{"+", "unknown"})
		} else {
			out = append(out, Piece{"unknown", "(cut off)"})
		}
	}
	if t.Context > 0 {
		out = append(out, Piece{count(t.Context), "ctx"})
	}
	return out
}

// count is n as looprail.kit.count writes it: 999, 1.2k, 3.40M, 1.00B.
func count(n int) string {
	f := float64(n)
	switch {
	case n < 1000:
		return strconv.Itoa(n)
	case n < 1e6:
		return strconv.FormatFloat(f/1e3, 'f', 1, 64) + "k"
	case n < 1e9:
		return strconv.FormatFloat(f/1e6, 'f', 2, 64) + "M"
	}
	return strconv.FormatFloat(f/1e9, 'f', 2, 64) + "B"
}
