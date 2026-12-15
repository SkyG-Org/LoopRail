package simple

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// Presence is the run's operator on the page: the control of the title
// row, which shows the Expert page's Ask Operator view in the page, in
// place of the run (../../ts/expert/op/live-opview.ts). The page draws it
// only when the run has an operator.
type Presence struct {
	// Word is what the operator does, in a word or three, and Class the
	// same as a class: op-watching, op-busy, op-needs, op-done or op-stopped.
	Word, Class string
	// Line is its latest update's headline, else its latest note on the
	// run, as plain text, clipped; Title is the same whole.
	Line, Title string
	// Left is its estimate of the time left in words, empty once the run
	// ended.
	Left string
	Ring Ring
	// Updates marks each status update the model keeps, oldest first and
	// space-separated, and Run names the run: the page's script counts the
	// updates new to a browser by them. A mark is the update's place among
	// every update the run posted, so two updates that say the same are
	// two, and every server that follows the run marks it the same.
	Updates string
	Run     string
	// Worries are what worries the operator, from its latest update, as
	// plain text, clipped; the Gen view's attention lens lists them.
	Worries []string
}

// Ring is the ring around the operator's mark, each part in whole
// hundredths of the ring, so it is drawn again only as it moves by one: Done is the run's time so far, on a scale that ends at the
// latest the operator estimates the work ends, and the end arc spans from
// the earliest, From, Width long. Known says there is an estimate to draw:
// without one the ring is plain.
type Ring struct {
	Known             bool
	Done, From, Width string
}

// The words of the presence, and its classes.
const (
	wordWatching = "Watching"
	wordBusy     = "Looking into it"
	wordNeeds    = "Needs you"
	wordWrapping = "Wrapping up"
	wordDone     = "Done"
	wordLeft     = "No longer followed"
	wordStopped  = "Operator stopped"
)

// mostPresenceLine is how long the presence's line is.
const mostPresenceLine = 140

// presence is the operator on the page, nil when the run has none.
func (b *builder) presence(v *View) *Presence {
	op := b.run.Operator
	if op == nil {
		return nil
	}
	over := v.End != "" || b.Over
	p := &Presence{Updates: updateMarks(op), Run: v.Head.RunID}
	if p.Run == "" {
		p.Run = b.run.Dir
	}
	switch {
	case op.State == model.OperatorFailed:
		p.Word, p.Class = wordStopped, "op-stopped"
	case !over && b.operatorNeeds():
		p.Word, p.Class = wordNeeds, "op-needs"
	case v.End != "" && (len(op.Running) > 0 || len(op.Queue) > 0):
		// The run ended, and the operator still writes its closing note
		// on it, or a turn that waited: it is done only once none is left.
		p.Word, p.Class = wordWrapping, "op-busy"
	case len(op.Running) > 0:
		p.Word, p.Class = wordBusy, "op-busy"
	case v.End != "":
		// The run's end comes once its operator ended, but for the turns a
		// person asks for after it: no closing note is owed any more.
		p.Word, p.Class = wordDone, "op-done"
	case over:
		// The page stopped following a run that has no end: what the
		// operator does now, the page does not know.
		p.Word, p.Class = wordLeft, "op-watching"
	default:
		p.Word, p.Class = wordWatching, "op-watching"
	}
	line := "Watching the run"
	switch {
	case op.State == model.OperatorFailed && op.Error != "":
		line = op.Error
	case op.Status != nil:
		line = op.Status.Headline
	case op.Note != "":
		line = op.Note
	}
	p.Title = plain(line)
	if op.Status != nil {
		for _, w := range op.Status.Worries {
			p.Worries = append(p.Worries, text.Clip(firstPlain(w), 200))
		}
	}
	p.Line = text.Clip(p.Title, mostPresenceLine)
	if !over {
		p.Left = "unknown"
		if op.Status != nil {
			p.Left = model.ETAWords(*op.Status, b.run.Exit != nil, b.now)
		}
		p.Ring = b.ring(op.Status)
	}
	return p
}

// updateMarks marks each status update op keeps, oldest first, by its
// place among every update the run posted: the first is 1. Two updates
// that say the same are two marks, and every server that follows the run
// numbers them the same, as each reads its events from the start.
func updateMarks(op *model.Operator) string {
	if op.Status == nil {
		return ""
	}
	kept := len(op.Statuses) + 1
	last := max(op.Posted, kept)
	marks := make([]string, 0, kept)
	for n := last - kept + 1; n <= last; n++ {
		marks = append(marks, strconv.Itoa(n))
	}
	return strings.Join(marks, " ")
}

// operatorNeeds says a request waits on a person that the operator is
// part of: a failure, which the operator looks into, or a command the
// operator asks a person to run.
func (b *builder) operatorNeeds() bool {
	return slices.ContainsFunc(b.run.Requests, func(r *model.Request) bool {
		return r.Kind == model.KindQuestion && (r.Failure != nil || r.About == events.AboutOperatorCommand)
	})
}

// ring is the ring of the update s: the run's time so far against the
// latest end it estimates, and the span from its earliest end; plain once
// that end passed, as model.LiveETA says.
func (b *builder) ring(s *events.Operator) Ring {
	if s == nil || model.LiveETA(s.ETA, b.run.Exit != nil, b.now) == nil {
		return Ring{}
	}
	elapsed := b.elapsed
	total := elapsed + max(s.ETA.To.Sub(b.now), 0)
	if total <= 0 {
		return Ring{}
	}
	part := func(d time.Duration) float64 { return min(max(float64(d)/float64(total)*100, 0), 100) }
	done := part(elapsed)
	from := max(part(elapsed+s.ETA.From.Sub(b.now)), done)
	pct := func(f float64) string { return fmt.Sprintf("%.0f", f) }
	return Ring{Known: true, Done: pct(done), From: pct(from), Width: pct(100 - from)}
}
