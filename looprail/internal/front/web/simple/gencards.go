package simple

import (
	"encoding/json"
	"html/template"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// Card is one piece of a scene at its live step, or one live step of a
// scene of one piece: its kind's icon, its name and the step it is at, a
// clock that counts since it started, its round, and the Answer button of
// its open request. Its last line, tokens and tool calls are the agent
// card's. Between says its live step is in no place: it is drawn between
// the places around it, with the step's own name.
type Card struct {
	Class, Name, Way, Href string
	Shape                  template.HTML
	Clock                  *Clock
	Round                  string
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
	if n.S != nil && n.S.Loops > 1 {
		c.Round = "round " + strconv.Itoa(n.S.Loops)
	}
	c.Ask = asking(n.Q)
	if it != nil && c.Ask == nil {
		c.Ask = asking(it.Q)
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

// value is what ref names: an output's or a state entry's value, in
// words, false while it has none.
func (d *genDraw) value(ref string) (string, bool) {
	run := d.b.run
	var v any
	var ok bool
	switch {
	case strings.HasPrefix(ref, gen.RefOutput):
		name := strings.TrimPrefix(ref, gen.RefOutput)
		if step, out, isStep := gen.StepOutput(name); isStep {
			if s := run.Step(step); s != nil {
				v, ok = s.Outputs[out]
			}
		} else {
			v, ok = run.Outputs[name]
		}
	case strings.HasPrefix(ref, gen.RefState):
		if st := run.RunState(""); st != nil {
			v, ok = st.Values[strings.TrimPrefix(ref, gen.RefState)]
		}
	}
	if !ok {
		return "", false
	}
	if s, isText := v.(string); isText {
		return text.Clip(text.OneLine(s), 80), true
	}
	b, _ := json.Marshal(v)
	return text.Clip(string(b), 80), true
}
