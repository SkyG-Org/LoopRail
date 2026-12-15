package simple

import (
	"html/template"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// Card is one live step: running, asking, waiting or failed. Its kind's
// icon, its name and the way down to it, a clock that counts since it
// started, its last line and how long ago it was written, its context
// tokens, tool calls and round, and the report's sticker on it as its
// note. A for_each step with more than mostCards live items is one card,
// with a cell per item.
type Card struct {
	Class, Name, Way, Href string
	Shape                  template.HTML
	Clock                  *Clock
	Line, LineKind         string
	Ago                    *Clock
	Context, Tools, Round  string
	Note                   *Sticker
	Cells                  []BandCell
	Count                  string
	// key and rank order the cards, and name each in the live key.
	key   string
	rank  int
	since time.Time
}

// cards are the live steps' cards, at most mostCards, asking and failed
// first, then those running longest; the words that count the rest; and
// the live key, the cards' names and states apart from their activity.
func (d *genDraw) cards() ([]Card, string, string) {
	b := d.b
	if b.Over || b.ended {
		return nil, "", ""
	}
	var out []Card
	grouped := map[*progress.Node][]progress.Leaf{}
	var order []*progress.Node
	for _, l := range b.tree.Leaves {
		if !progress.Live(l.Node.St) {
			continue
		}
		if each := outerEach(l.Chain); each != nil {
			if _, ok := grouped[each]; !ok {
				order = append(order, each)
			}
			grouped[each] = append(grouped[each], l)
			continue
		}
		out = append(out, d.card(l))
	}
	for _, each := range order {
		leaves := grouped[each]
		if liveItems(each) <= mostCards {
			for _, l := range leaves {
				out = append(out, d.card(l))
			}
			continue
		}
		out = append(out, d.eachCard(each, leaves))
	}
	slices.SortStableFunc(out, func(a, c Card) int {
		if a.rank != c.rank {
			return a.rank - c.rank
		}
		return a.since.Compare(c.since)
	})
	more := ""
	if len(out) > mostCards {
		more = "+" + strconv.Itoa(len(out)-mostCards) + " more running"
		out = out[:mostCards]
	}
	keys := make([]string, len(out))
	for i, c := range out {
		keys[i] = c.key + ":" + c.Class + ":" + c.Round + ":" + c.Count
	}
	return out, more, strings.Join(keys, ",") + "\x00" + more
}

// outerEach is the outermost for_each looprail step on chain with two
// items or more, nil when none is.
func outerEach(chain []progress.Link) *progress.Node {
	for _, k := range chain {
		if len(k.Node.Items) > 1 {
			return k.Node
		}
	}
	return nil
}

// cardRank orders the cards: asking and failed first, then running, then
// waiting on a condition.
func cardRank(st string) int {
	switch st {
	case progress.Asking, progress.Failed:
		return 0
	case progress.Running:
		return 1
	}
	return 2
}

// card is the card of the live leaf l.
func (d *genDraw) card(l progress.Leaf) Card {
	b := d.b
	n := l.Node
	c := Card{Class: "st-" + n.St, Shape: mini(n.D.Kind, 18), Name: d.names.of(n, nil, n.Name), key: n.Loop, rank: cardRank(n.St), since: progress.Started(n)}
	if len(l.Chain) > 0 {
		parts := make([]string, 0, len(l.Chain))
		for _, k := range l.Chain {
			p := d.names.of(k.Node, nil, k.Node.Name)
			if k.Item != nil && len(k.Node.Items) > 1 {
				p += " · " + d.names.of(k.Node, k.Item, k.Item.Name)
			}
			parts = append(parts, p)
		}
		c.Way = strings.Join(parts, " › ")
	}
	if ln := links(n.Loop); ln != nil {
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
	if len(n.Items) > 1 {
		live := 0
		for _, it := range n.Items {
			if progress.Live(it.St) {
				live++
			}
			c.Cells = append(c.Cells, BandCell{Class: segClass(it.St), Title: d.names.of(n, it, it.Name) + " · " + stateWords[it.St], Marks: d.marks.item(it)})
		}
		c.Count = plural(live, "item live", "items live")
	}
	c.Note = stickerNote(d.marks.node(n))
	for _, k := range l.Chain {
		if k.Item != nil && c.Note == nil {
			c.Note = stickerNote(d.marks.item(k.Item))
		}
	}
	return c
}

// eachCard is the one card of the for_each step each, whose live leaves
// are leaves: a cell per item, and the newest line of its live steps.
func (d *genDraw) eachCard(each *progress.Node, leaves []progress.Leaf) Card {
	b := d.b
	c := Card{Class: "st-" + each.St, Shape: mini(each.D.Kind, 18), Name: d.names.of(each, nil, each.Name), key: each.Loop, rank: cardRank(each.St), since: progress.Started(each)}
	if ln := links(each.Loop); ln != nil {
		c.Href = ln.Simple
	}
	if !c.since.IsZero() {
		c.Clock = b.sinceClock(c.since, true)
	}
	var newest Line
	for _, l := range leaves {
		lines := b.Lines[l.Node.Key]
		if len(lines) > 0 && lines[len(lines)-1].At.After(newest.At) {
			newest = lines[len(lines)-1]
		}
	}
	if newest.Text != "" {
		c.Line, c.LineKind, c.Ago = text.Clip(text.OneLine(newest.Text), 160), newest.Kind, lineAgo(newest.At, b.now, true)
	}
	for _, it := range each.Items {
		cell := BandCell{Class: segClass(it.St), Title: d.names.of(each, it, it.Name) + " · " + stateWords[it.St], Marks: d.marks.item(it)}
		if ln := links(it.Loop); ln != nil {
			cell.Href = ln.Simple
		}
		c.Cells = append(c.Cells, cell)
	}
	c.Count = plural(liveItems(each), "item live", "items live")
	c.Note = stickerNote(d.marks.node(each))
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
