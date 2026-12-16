package simple

import (
	"html/template"
	"strconv"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// Card is one piece of a scene at its live step, or one live step of a
// scene of one piece: its kind's icon, its name and the step it is at, a
// clock that counts since it started, its last line and how long ago it
// was written, its context tokens, tool calls and round, the report's
// sticker on it as its note, and the Answer button of its open request.
// Between says its live step is in no place: it is drawn between the
// places around it, with the step's own name.
type Card struct {
	Class, Name, Way, Href string
	Shape                  template.HTML
	Clock                  *Clock
	Line, LineKind         string
	Ago                    *Clock
	Context, Tools, Round  string
	Note                   *Sticker
	Ask                    *Asking
	Between                bool
	// key and rank order the cards, and name each in the live key.
	key   string
	rank  int
	since time.Time
}

// cardRank orders the cards: asking and failed first, then running, then
// waiting on a condition.
func cardRank(st string) int {
	switch st {
	case progress.Asking, progress.Failed, progress.Stopped:
		return 0
	case progress.Running:
		return 1
	}
	return 2
}

// card is the card of the live leaf l, named name, of the piece it when it
// is one: its link opens the piece, else the step.
func (d *genDraw) card(l progress.Leaf, name string, it *progress.Item) Card {
	b := d.b
	n := l.Node
	c := Card{Class: "st-" + n.St, Shape: mini(n.D.Kind, 18), Name: name, key: n.Loop, rank: cardRank(n.St), since: progress.Started(n)}
	loop := n.Loop
	if it != nil {
		loop = it.Loop
	}
	if ln := links(loop); ln != nil {
		c.Href = ln.Simple
	}
	if !c.since.IsZero() {
		c.Clock = b.sinceClock(c.since, n.St != progress.Failed)
	}
	lines := b.Lines[n.Key]
	if len(lines) > 0 {
		last := lines[len(lines)-1]
		c.Line, c.LineKind = text.Clip(text.OneLine(last.Text), 160), last.Kind
		c.Ago = lineAgo(last.At, b.now, true)
	}
	if n.S != nil {
		if t := n.S.Tokens; t != nil && t.Context > 0 {
			c.Context = count(t.Context) + " context"
		}
		if n.S.Tools > 0 {
			c.Tools = plural(n.S.Tools, "tool call", "tool calls")
		}
		if n.S.Loops > 1 {
			c.Round = "round " + strconv.Itoa(n.S.Loops)
		}
	}
	c.Ask = asking(n.Q)
	c.Note = stickerNote(d.marks.node(n))
	if it != nil {
		if note := stickerNote(d.marks.item(it)); note != nil {
			c.Note = note
		}
		if c.Ask == nil {
			c.Ask = asking(it.Q)
		}
	}
	return c
}

// itemCard is the card of the live item it of a for_each step that runs
// no looprail, named name.
func (d *genDraw) itemCard(n *progress.Node, it *progress.Item, name string) Card {
	c := Card{Class: "st-" + it.St, Shape: mini(n.D.Kind, 18), Name: name, key: it.Loop, rank: cardRank(it.St)}
	if ln := links(it.Loop); ln != nil {
		c.Href = ln.Simple
	}
	if it.It != nil && it.It.Started != nil {
		c.since = *it.It.Started
		c.Clock = d.b.sinceClock(c.since, it.St != progress.Failed)
	}
	c.Ask = asking(it.Q)
	c.Note = stickerNote(d.marks.item(it))
	return c
}

// sinceClock is a clock that counts from since, while running.
func (b *builder) sinceClock(since time.Time, running bool) *Clock {
	c := Clock{Text: clock(b.now.Sub(since))}
	if running {
		c.Since = since.UTC().Format(time.RFC3339)
	}
	return &c
}
