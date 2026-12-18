package simple

import (
	"cmp"
	"fmt"
	"html/template"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// AgentCard is the live agent step at work, top to bottom: its head, the
// pulse, what it is doing in the operator's words with their age, its
// parts of its work when the agent named them, a quote of its own words, the
// heartbeat of its records, what comes next, and its facts with the
// chips of what it said and touched. Class is amber when it is quiet past
// its typical gap, ask while it waits for an answer.
type AgentCard struct {
	Class    string
	Icon     template.HTML
	Name     []TextPart
	Op       bool
	Meta     string
	InStep   *Clock
	Pulse    Pulse
	Doing    []TextPart
	DoingAge string
	Parts    []PartView
	Quote    *QuoteView
	Beat     *Beat
	Next     []TextPart
	Facts    string
	More     string
	Said     *Chip
	Touched  *Chip
	Href     string
}

// Pulse is the agent's last sign of life, by the page: Words before the
// clock, the clock of the silence, and Tail after it.
type Pulse struct {
	Class, Words, Tail string
	Clock              *Clock
}

// PartView is one part the agent named itself, done, current or ahead.
type PartView struct {
	Name, Class string
}

// QuoteView is the agent's own words: a pinned line with the operator's
// reason and the newest under it, or the newest alone.
type QuoteView struct {
	Pinned  bool
	Text    string
	Seq     uint64
	Ago     string
	Because []TextPart
	Newer   string
	Href    string
	Empty   bool
}

// Beat is the heartbeat: a strip as wide as the step's time so far, a tick
// for each thought or message and each file edit, and where the round
// before ended.
type Beat struct {
	Fill   template.CSS
	Ticks  []Tick
	Before template.CSS
	Label  string
}

// Tick is one mark of the heartbeat.
type Tick struct {
	Style template.CSS
	File  bool
}

// AgentRow is the agent step in one row: its icon, name, state word,
// clock, tool calls, and its newest line with its age.
type AgentRow struct {
	Class string
	Icon  template.HTML
	Name  []TextPart
	Word  string
	Clock *Clock
	Tools string
	More  string
	Line  string
	Ago   string
	Href  string
}

// agentName is the operator's name for the step of the leaf, when its
// report names that step, else the step's own name.
func (d *genDraw) agentName(n *progress.Node) ([]TextPart, bool) {
	if a := d.rep.Agent; a != nil && a.As != "" && a.Ref != "" && gen.Within(n.Key, a.Ref) {
		return d.fill(a.As), true
	}
	return plainParts(n.Name), false
}

// agentIcon is the icon of an agent step, or an agent gate.
func agentIcon(n *progress.Node, px int) template.HTML {
	if n.D.Kind == spec.KindAgentGate {
		return icon("agent-gate", px)
	}
	return icon("agent", px)
}

// pulse is the pulse of the agent step n: asking, amber when silent past
// its typical gap, inside a call or with no record (gen.Activity.Silent),
// else its last sign and the call it is in.
func (d *genDraw) pulse(n *progress.Node, a *gen.Activity) Pulse {
	if n.St == progress.Asking || n.Q != nil {
		return Pulse{Class: "ask", Words: "paused on its question"}
	}
	started := progress.Started(n)
	last := started
	if a != nil && a.Last.After(last) {
		last = a.Last
	}
	quiet := a.Silent(d.b.now, started)
	c := a.OpenCall()
	if quiet >= a.Amber(started) {
		p := Pulse{Class: "amber", Words: "quiet ", Clock: d.wordsClock(last)}
		if c != nil {
			p.Tail = " · inside one " + cmp.Or(c.Tool, "tool") + " call"
		} else {
			p.Tail = " · no record since it started"
		}
		return p
	}
	p := Pulse{Words: "last sign ", Clock: d.wordsClock(last), Tail: " ago"}
	if c != nil && d.b.now.Sub(c.At) >= callFor {
		p.Tail += " · in a " + cmp.Or(c.Tool, "tool") + " call for " + gen.Words(d.b.now.Sub(c.At))
	}
	return p
}

// agentCard is the full card of the live agent step of the leaf l.
func (d *genDraw) agentCard(l progress.Leaf) *AgentCard {
	b := d.b
	n := l.Node
	a := b.agentLog(n.Key)
	c := &AgentCard{Icon: agentIcon(n, 22), Href: pinOf(n.Loop), Pulse: d.pulse(n, a)}
	c.Class = c.Pulse.Class
	c.Name, c.Op = d.agentName(n)
	started := progress.Started(n)
	var meta []string
	if n.S != nil && n.S.Loops > 1 {
		meta = append(meta, "round "+strconv.Itoa(n.S.Loops))
	}
	if !started.IsZero() {
		c.InStep = d.wordsClock(started)
	}
	if n.S != nil && n.S.Model != "" {
		meta = append(meta, n.S.Model)
	}
	c.Meta = strings.Join(meta, " · ")
	ag := d.rep.Agent
	mine := ag != nil && (ag.Ref == "" || gen.Within(n.Key, ag.Ref))
	if mine && ag.Doing != "" {
		c.Doing = d.fill(ag.Doing)
		c.DoingAge = "the operator wrote this " + d.ago(d.rep.Posted) + " · " + plural(a.Since(d.rep.Posted), "agent note", "agent notes") + " since"
	}
	if mine && len(ag.Parts) > 0 {
		for i, part := range ag.Parts {
			cls := ""
			switch {
			case i < ag.At:
				cls = "done"
			case i == ag.At:
				cls = "cur"
			}
			c.Parts = append(c.Parts, PartView{Name: part, Class: cls})
		}
	}
	c.Quote = d.quote(n, a, mine)
	c.Beat = d.beat(n, a)
	if mine && ag.Next != "" {
		c.Next = d.fill(ag.Next)
	}
	tools := 0
	if n.S != nil {
		tools = n.S.Tools
	}
	files, notes := 0, 0
	if a != nil {
		tools, files, notes = max(tools, a.Calls), len(a.Files), a.Notes
	}
	c.Facts = plural(tools, "tool call", "tool calls") + " · " + plural(files, "file edited", "files edited") + " · " + plural(notes, "note", "notes")
	if more := len(gen.LiveAgents(b.snap)) - 1; more > 0 {
		c.More = "+ " + plural(more, "more agent working", "more agents working")
	}
	c.Said = d.saidChip(n, a)
	c.Touched = d.touchedChip(n, a)
	return c
}

// quote is the agent's own words the card shows: the pinned line, when
// the report pins one of this step's, with the newest under it, else the
// newest.
func (d *genDraw) quote(n *progress.Node, a *gen.Activity, mine bool) *QuoteView {
	newest := a.Newest()
	q := &QuoteView{Href: pinOf(n.Loop)}
	if pin := d.rep.Agent; mine && pin.Pin != nil {
		if p := a.Find(pin.Pin.Seq); p != nil {
			q.Pinned, q.Text, q.Seq, q.Ago, q.Because = true, strings.TrimSpace(p.Text), p.Seq(), d.ago(p.At), d.fill(pin.Pin.Because)
			if newest != nil && newest.Seq() != p.Seq() {
				q.Newer = "latest, " + d.ago(newest.At) + ": " + text.OneLine(newest.Text)
			}
			return q
		}
	}
	if newest == nil {
		q.Empty = true
		return q
	}
	q.Text, q.Seq, q.Ago = strings.TrimSpace(newest.Text), newest.Seq(), d.ago(newest.At)
	return q
}

// beat is the heartbeat of the step n.
func (d *genDraw) beat(n *progress.Node, a *gen.Activity) *Beat {
	started := progress.Started(n)
	if started.IsZero() || a == nil {
		return nil
	}
	el := d.b.now.Sub(started)
	width := max(el, a.Before, time.Minute)
	pct := func(t time.Duration) template.CSS {
		return template.CSS(fmt.Sprintf("left:%.1f%%", 100*float64(max(t, 0))/float64(width)))
	}
	bt := &Beat{Fill: template.CSS(fmt.Sprintf("width:%.1f%%", 100*float64(el)/float64(width))),
		Label: plural(a.Notes, "note", "notes") + " and " + plural(len(a.Edits), "file edit", "file edits") + " so far"}
	for _, q := range a.Quotes {
		bt.Ticks = append(bt.Ticks, Tick{Style: pct(q.At.Sub(started))})
	}
	for _, e := range a.Edits {
		bt.Ticks = append(bt.Ticks, Tick{Style: pct(e.Sub(started)), File: true})
	}
	if a.Before > 0 {
		bt.Before = pct(a.Before)
	}
	return bt
}

// agentRow is the one row of the live agent step of the leaf l.
func (d *genDraw) agentRow(l progress.Leaf) *AgentRow {
	n := l.Node
	a := d.b.agentLog(n.Key)
	r := &AgentRow{Icon: agentIcon(n, 16), Href: pinOf(n.Loop), Word: "working"}
	r.Name, _ = d.agentName(n)
	p := d.pulse(n, a)
	r.Class = p.Class
	switch p.Class {
	case "ask":
		r.Word = "stopped, waiting for your answer"
	case "amber":
		r.Word = "quiet " + p.Clock.Text + p.Tail
	}
	if s := progress.Started(n); !s.IsZero() {
		r.Clock = d.wordsClock(s)
	}
	tools := 0
	if n.S != nil {
		tools = n.S.Tools
	}
	if a != nil {
		tools = max(tools, a.Calls)
	}
	r.Tools = plural(tools, "call", "calls")
	if more := len(gen.LiveAgents(d.b.snap)) - 1; more > 0 {
		r.More = "+ " + plural(more, "more agent working", "more agents working")
	}
	if q := a.Newest(); q != nil && p.Class != "ask" {
		r.Line, r.Ago = text.OneLine(q.Text), d.ago(q.At)
	}
	return r
}

// Chip is one chip of the view: its label, the key the page keeps it
// open by, and its panel.
type Chip struct {
	Key, Label string
	Panel      Panel
}

// Panel is what a chip opens: its head, a link to the Simple page, and
// its rows, or a picture.
type Panel struct {
	Head, Href, HrefLabel string
	Rows                  []PanelRow
	Picture               *Picture
	Legend                bool
}

// PanelRow is one row of a panel: a gutter, the text, and whose words
// it is: the operator's (Op), the agent's (Agent), or the page's.
type PanelRow struct {
	Gutter  string
	Text    []TextPart
	Op      bool
	Agent   bool
	Silence bool
	Icon    template.HTML
}

// chips are the chip row's chips, each drawn only when it holds
// something: why this view, what the agent said and touched when its card
// is a row, the pictures more names, the earlier reports, the decisions.
func (d *genDraw) chips(g *Gen, l progress.Leaf, agent bool) []Chip {
	var out []Chip
	if d.posted {
		out = append(out, d.whyChip(g))
	}
	if agent && g.Agent == nil {
		a := d.b.agentLog(l.Node.Key)
		for _, c := range []*Chip{d.saidChip(l.Node, a), d.touchedChip(l.Node, a)} {
			if c != nil {
				out = append(out, *c)
			}
		}
	}
	for i, f := range d.rep.Shelf {
		if i >= gen.MaxMore || d.b.Over {
			break
		}
		f := f
		p := d.focus(&f)
		out = append(out, Chip{Key: "gen-more-" + strconv.Itoa(i), Label: "more: " + shapeWords[f.Shape],
			Panel: Panel{Head: "A picture the operator set aside", Href: p.Href, HrefLabel: "Simple ↗", Picture: p}})
	}
	if n := len(d.rep.Earlier); n > 0 {
		c := Chip{Key: "gen-earlier", Label: "Earlier · " + strconv.Itoa(n), Panel: Panel{Head: "What the operator said before", Href: "simple", HrefLabel: "Simple ↗"}}
		for _, e := range slices.Backward(d.rep.Earlier) {
			c.Panel.Rows = append(c.Panel.Rows, PanelRow{Gutter: d.ago(e.At), Text: plainParts(e.Now), Op: true})
		}
		out = append(out, c)
	}
	if ds := d.b.Decisions; len(ds) > 0 {
		c := Chip{Key: "gen-decisions", Label: "Decisions · " + strconv.Itoa(len(ds)), Panel: Panel{Head: "Answered requests", Href: d.stepHref(ds[0].Step), HrefLabel: "Simple ↗"}}
		for _, dc := range ds {
			c.Panel.Rows = append(c.Panel.Rows, PanelRow{Icon: icon("human", 14), Text: []TextPart{{Text: text.Clip(firstPlain(dc.Ask), 90)},
				{Text: " → “" + text.Clip(text.OneLine(dc.Answer), 60) + "” after " + gen.Words(dc.At.Sub(dc.Asked)), Value: true}}})
		}
		out = append(out, c)
	}
	return out
}

// shapeWords name a picture set aside, as its chip does.
var shapeWords = map[string]string{gen.ShapeFact: "the value", gen.ShapeFlow: "the stages", gen.ShapeItems: "the items", gen.ShapeLoop: "the rounds", gen.ShapeFork: "the fork", gen.ShapeScene: "the scene"}

// whyChip is Why this view: what matters, the picture's shape and why,
// when it was chosen, and because.
func (d *genDraw) whyChip(g *Gen) Chip {
	c := Chip{Key: "gen-why", Label: "Why this view", Panel: Panel{Head: "Why this view", Href: "simple", HrefLabel: "Simple ↗", Legend: true}}
	rows := &c.Panel.Rows
	if d.rep.Matters != "" {
		*rows = append(*rows, PanelRow{Gutter: "matters", Text: d.fill(d.rep.Matters), Op: true})
	}
	if f := d.rep.Focus; f != nil {
		*rows = append(*rows, PanelRow{Gutter: "picture", Text: d.fill(f.Shape + cond(f.Why != "", ": "+f.Why)), Op: true})
		if !d.rep.Drawn.IsZero() {
			held := "chosen " + d.ago(d.rep.Drawn)
			if every := d.b.RedrawEvery; every > 0 {
				held += "; a redraw is held to once per " + gen.Words(every)
			}
			*rows = append(*rows, PanelRow{Gutter: "chosen", Text: plainParts(held)})
		}
	}
	if d.rep.Because != "" {
		*rows = append(*rows, PanelRow{Gutter: "because", Text: d.fill(d.rep.Because), Op: true})
	}
	return c
}

func cond(ok bool, s string) string {
	if ok {
		return s
	}
	return ""
}

// saidChip is What it said: the step's newest thoughts and messages,
// unchanged, newest first, each with its age, a silence of silenceRow or
// more a row of its own; nil while it said nothing.
func (d *genDraw) saidChip(n *progress.Node, a *gen.Activity) *Chip {
	if a == nil || len(a.Quotes) == 0 {
		return nil
	}
	name, _ := d.agentName(n)
	quotable := 0
	for _, q := range a.Quotes {
		if gen.Quotable(q.Text) {
			quotable++
		}
	}
	c := &Chip{Key: "gen-said", Label: "What it said · " + strconv.Itoa(quotable),
		Panel: Panel{Head: "What " + gen.Plain(d.values.Fill(partsText(name))) + " said, in its own words, newest first", Href: pinOf(n.Loop), HrefLabel: "full log in Simple ↗"}}
	var rows []PanelRow
	prev := progress.Started(n)
	for _, q := range a.Quotes {
		if !prev.IsZero() && q.At.Sub(prev) >= silenceRow {
			rows = append(rows, PanelRow{Silence: true, Text: plainParts("silence, " + gen.Words(q.At.Sub(prev)))})
		}
		prev = q.At
		if gen.Quotable(q.Text) {
			rows = append(rows, PanelRow{Gutter: d.ago(q.At), Text: plainParts(strings.TrimSpace(q.Text)), Agent: true})
		}
	}
	if q := a.Quiet(d.b.now, prev); q >= silenceRow {
		rows = append(rows, PanelRow{Silence: true, Text: plainParts("silence, " + gen.Words(q))})
	}
	if len(rows) > mostSaid {
		rows = rows[len(rows)-mostSaid:]
	}
	slices.Reverse(rows)
	c.Panel.Rows = rows
	return c
}

func partsText(ps []TextPart) string {
	var b strings.Builder
	for _, p := range ps {
		b.WriteString(p.Text)
	}
	return b.String()
}

// touchedChip is What it touched: the files the step edited, newest
// first; nil while it edited none.
func (d *genDraw) touchedChip(n *progress.Node, a *gen.Activity) *Chip {
	if a == nil || len(a.Files) == 0 {
		return nil
	}
	c := &Chip{Key: "gen-touched", Label: "What it touched · " + strconv.Itoa(len(a.Files)), Panel: Panel{Head: "Files edited in this step", Href: pinOf(n.Loop), HrefLabel: "Simple ↗"}}
	for i, f := range slices.Backward(a.Files) {
		if i < len(a.Files)-mostTouched {
			break
		}
		c.Panel.Rows = append(c.Panel.Rows, PanelRow{Gutter: "edited", Text: []TextPart{{Text: f, Value: true}}})
	}
	return c
}
