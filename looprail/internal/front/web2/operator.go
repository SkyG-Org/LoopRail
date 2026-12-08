package web2

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
)

// Presence is the run's operator on the page: the control under the Now
// strip, and the briefing sheet it opens. The page draws it only when the
// run has an operator.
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
	// updates new to a browser by them. A mark is the update's content, so
	// every server that follows the run marks it the same.
	Updates string
	Run     string
	Sheet   Sheet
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

// Sheet is the briefing sheet: what needs a person, the operator's
// updates, the time left, its worries and the questions put to it. A part
// with nothing to show is left out.
type Sheet struct {
	// Stopped is why the operator failed, empty while it works: the sheet
	// then keeps its updates and asks it nothing.
	Stopped string
	Needs   []*Card
	Status  *Status
	// Note is the operator's latest note on the run, shown before its
	// first update.
	Note    string
	Time    *SheetTime
	Worries []string
	Ask     *OpAsk
}

// SheetTime is the time left as the operator estimates it, and as the page
// counted it from what the run did.
type SheetTime struct {
	// Operator is the operator's estimate in words, Confidence how sure it
	// is, By who made the range, Basis what it rests on and Check how far
	// it is from looprail's, as plain text.
	Operator, Confidence, By, Basis, Check string
	// Page is the page's own estimate in words, and Why why it has none.
	Page, Why string
}

// OpAsk is the part of the sheet that puts a person's question to the
// operator: the questions it offers, and the answers it works on now.
type OpAsk struct {
	Chips   []string
	Working []Working
}

// Working is a question the operator works on now, which Stop stops by its
// turn's id.
type Working struct {
	ID, Ask string
}

// Status is the operator's latest status update. Headline and Detail are
// the operator's Markdown, which the template renders, and At is when the
// page saw it come, empty when it did not.
type Status struct {
	Headline, Detail, At string
	// Earlier are the earlier updates, newest first.
	Earlier []Earlier
}

// Earlier is an earlier update: its Markdown, and when the page saw it
// come.
type Earlier struct {
	Headline, Detail, At string
}

// turnAnswer is the kind of the operator's turn that answers a person.
const turnAnswer = "answer"

// chips are the questions the sheet offers to put to the operator.
var chips = []string{"What is happening?", "How long left?", "Why is this slow?"}

// The words of the presence, and its classes.
const (
	wordWatching = "Watching"
	wordBusy     = "Looking into it"
	wordNeeds    = "Needs you"
	wordDone     = "Done"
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
	s := &p.Sheet
	s.Status = b.status()
	s.Note = op.Note
	if !over {
		s.Needs = b.operatorCards()
	}
	switch {
	case op.State == model.OperatorFailed:
		p.Word, p.Class = wordStopped, "op-stopped"
		s.Stopped = op.Error
	case len(s.Needs) > 0:
		p.Word, p.Class = wordNeeds, "op-needs"
	case len(op.Running) > 0:
		p.Word, p.Class = wordBusy, "op-busy"
	case over:
		p.Word, p.Class = wordDone, "op-done"
	default:
		p.Word, p.Class = wordWatching, "op-watching"
	}
	line := "Watching the run"
	switch {
	case s.Stopped != "":
		line = s.Stopped
	case s.Status != nil:
		line = s.Status.Headline
	case op.Note != "":
		line = op.Note
	}
	p.Title = plain(line)
	p.Line = clip(p.Title, mostPresenceLine)
	if !over {
		p.Left = "unknown"
		if op.Status != nil {
			p.Left = model.ETAWords(*op.Status, b.now)
		}
		p.Ring = b.ring(op.Status)
		s.Time = b.sheetTime(op.Status)
	}
	if op.Status != nil {
		s.Worries = op.Status.Worries
	}
	if op.State != model.OperatorFailed {
		s.Ask = &OpAsk{Chips: chips}
		for _, t := range op.Running {
			if t.Kind == turnAnswer && t.Ask != "" {
				s.Ask.Working = append(s.Ask.Working, Working{ID: t.ID, Ask: t.Ask})
			}
		}
	}
	return p
}

// updateMarks marks each status update op keeps, oldest first, by a hash
// of its content.
func updateMarks(op *model.Operator) string {
	if op.Status == nil {
		return ""
	}
	marks := make([]string, 0, len(op.Statuses)+1)
	for _, ev := range append(slices.Clone(op.Statuses), *op.Status) {
		text, err := json.Marshal(ev)
		if err != nil {
			text = []byte(ev.Headline)
		}
		h := fnv.New64a()
		h.Write(text)
		marks = append(marks, strconv.FormatUint(h.Sum64(), 36))
	}
	return strings.Join(marks, " ")
}

// operatorCards are the open requests the sheet holds: each failure, with
// the operator's response, and each command the operator asks a person to
// run, drawn as the Ask area draws them.
func (b *builder) operatorCards() []*Card {
	var cards []*Card
	for _, r := range b.order() {
		if r.Kind == model.KindQuestion && (r.Failure != nil || r.About == events.AboutOperatorCommand) {
			cards = append(cards, b.card(r))
		}
	}
	return cards
}

// status is the operator's latest status update with the earlier ones,
// nil before the first.
func (b *builder) status() *Status {
	op := b.run.Operator
	if op == nil || op.Status == nil {
		return nil
	}
	latest := op.Status
	s := &Status{Headline: latest.Headline, Detail: latest.Detail, At: b.updateAt(0)}
	for i := len(op.Statuses) - 1; i >= 0; i-- {
		ev := op.Statuses[i]
		s.Earlier = append(s.Earlier, Earlier{Headline: ev.Headline, Detail: ev.Detail, At: b.updateAt(len(op.Statuses) - i)})
	}
	return s
}

// updateAt is when the page saw the update back updates before the latest
// come, as a clock shows it, empty when it did not see it.
func (b *builder) updateAt(back int) string {
	at, seen := b.waits.UpdateAt(back)
	if !seen {
		return ""
	}
	return at.Local().Format("15:04")
}

// ring is the ring of the update s: the run's time so far against the
// latest end it estimates, and the span from its earliest end.
func (b *builder) ring(s *events.Operator) Ring {
	if s == nil || s.ETA == nil {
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

// sheetTime is the time left as the operator estimates it, beside the
// page's own estimate.
func (b *builder) sheetTime(s *events.Operator) *SheetTime {
	t := &SheetTime{Operator: "unknown"}
	if s != nil {
		t.Operator, t.Confidence = model.ETAWords(*s, b.now), s.Confidence
		if s.ETA != nil {
			t.By, t.Basis, t.Check = sourceWords[s.ETA.Source], plain(s.ETA.Basis), plain(s.ETA.Check)
		}
	}
	e := b.snap.Estimate()
	if e.Kind == progress.Unknown {
		t.Page, t.Why = "unknown", whyWords[e.Why]
		return t
	}
	t.Page = rangeWords(e)
	return t
}

// sourceWords say, beside "Operator estimates", who made its range.
var sourceWords = map[string]string{
	events.ETAOperator: "its own judgement",
	events.ETAComputed: "computed from the run's timings",
}

// whyWords say why the page has no estimate of its own.
var whyWords = map[progress.Why]string{
	progress.LittleWork: "Under 5 minutes of work so far: too little to go on.",
	progress.NoSamples:  "No step has run twice yet and fewer than 2 items have finished, so there is nothing to measure from.",
	progress.OneSample:  "One earlier pass of the step is not enough for a range.",
	progress.Overran:    "The work already ran longer than every earlier pass or item.",
	progress.MoreLeft:   "Steps are left that nothing measured yet.",
	progress.Ended:      "The run ended.",
}
