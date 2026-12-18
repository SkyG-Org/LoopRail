package simple

import (
	"cmp"
	"html/template"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// Picture is the one picture the view draws, of the report's focus, or a
// fact by rule: its shape, the icon of its step's kind, its live state as
// a pill, its link, its caption by the page, a note by the page when it is
// drawn as done or by rule, and the parts of its shape. Row is the agent's
// one row, when the picture is a fact on the live agent step.
type Picture struct {
	Shape        string
	Icon         template.HTML
	State, Words string
	Href         string
	Caption      []TextPart
	Note         string
	Fact         *FactView
	Flow         []FlowPlace
	Items        *ItemsView
	Loop         []RoundView
	Fork         *ForkView
	Scene        *SceneView
	Row          *AgentRow
	// ref is the step a fact is of, key what the picture is apart from
	// its activity, and focus the focus it draws.
	ref   string
	key   string
	focus *gen.Focus
}

// shows says the picture draws the step named key in the events.
func (p *Picture) shows(key string) bool {
	if p.focus != nil {
		return p.focus.Shows(key)
	}
	return p.ref != "" && gen.Within(key, p.ref)
}

// FactView is one large live value: its number and its unit, and its
// label under it, the operator's words unless By says the page's.
type FactView struct {
	Value []BigPart
	Label []TextPart
	By    bool
}

// BigPart is a piece of a fact's value: a number, or a unit, drawn small.
type BigPart struct {
	Text  string
	Unit  bool
	Clock *Clock
}

// FlowPlace is one place of a flow: its label, the icon of its first
// step, its state (run, ask, done or todo) and its clock while live.
type FlowPlace struct {
	Label        []TextPart
	Icon         template.HTML
	State, Words string
	Clock        *Clock
	Href         string
}

// ItemsView are the items of a for_each step: a tile per item, shaded by
// the stop it is at, with a legend, or with 6 items or fewer a card per
// item with its stops as a bar. Many says the tiles are small, as past
// manyTiles of them.
type ItemsView struct {
	Tiles  []ItemTile
	Many   bool
	Cards  []ItemCard
	Legend []LegendEntry
}

// ItemTile is one item as a tile.
type ItemTile struct {
	Class, Title, Href string
}

// ItemCard is one item as a card: its label, state and stops.
type ItemCard struct {
	Label, State, Words, Href string
	Stops                     []StopView
}

// StopView is one stop of an item: its label and whether the item passed
// it, is at it, or has not reached it.
type StopView struct {
	Label []TextPart
	Class string
}

// LegendEntry is one entry of the tiles' legend.
type LegendEntry struct {
	Label []TextPart
	Class string
}

// RoundView is one round of a gate's loop: its head, whether it was sent
// back, passed, or is live, and the gate's own words on it.
type RoundView struct {
	Head  string
	Class string
	Quote string
	Href  string
	Icon  template.HTML
}

// ForkView is a gate and what follows it either way: Took is pass or fail
// once it settled.
type ForkView struct {
	Gate               string
	Icon               template.HTML
	PassHead, FailHead string
	Pass, Fail         []TextPart
	Took               string
}

// The states of a place of a picture.
const (
	pRun  = "run"
	pAsk  = "ask"
	pDone = "done"
	pTodo = "todo"
	pFail = "fail"
)

// pillOf is the pill of a place's state: its st- class and its words.
var pillOf = map[string][2]string{
	pRun: {"st-running", "working"}, pAsk: {"st-asking", "needs you"}, pDone: {"st-passed", "done"},
	pTodo: {"st-pending", "not yet"}, pFail: {"st-failed", "failed"},
}

// placeState is the joint state of what refs name, each under in when it
// is set: ask when one asks, run when one runs, fail when one failed,
// done once one started and none is live, else todo; with when the live
// one started, the kind of its first step, and the loop of the live one or
// the first.
func (d *genDraw) placeState(refs []string, in func(progress.Leaf) bool) (st string, since time.Time, kind, loop string) {
	var ts []gen.Target
	for _, r := range refs {
		found, _ := d.f.Find(r)
		ts = append(ts, found...)
	}
	started := false
	for _, t := range ts {
		if kind == "" && t.Node.D.Kind != spec.KindLooprail {
			kind = t.Node.D.Kind
		}
		if loop == "" {
			loop = t.Loop()
		}
		if s, _ := t.Span(); s != nil {
			started = true
		}
	}
	st = pTodo
	if started {
		st = pDone
	}
	for _, l := range d.b.tree.Leaves {
		if !progress.Live(l.Node.St) || in != nil && !in(l) || !slices.ContainsFunc(ts, func(t gen.Target) bool { return t.Round == 0 && t.Holds(l) }) {
			continue
		}
		s := progress.Started(l.Node)
		switch l.Node.St {
		case progress.Asking:
			st = pAsk
		case progress.Failed:
			if st != pAsk {
				st = pFail
			}
		default:
			if st != pAsk && st != pFail {
				st = pRun
			}
		}
		if since.IsZero() || !s.IsZero() && s.Before(since) {
			since, loop = s, l.Node.Loop
		}
		if l.Node.D.Kind != spec.KindLooprail {
			kind = l.Node.D.Kind
		}
	}
	if kind == "" {
		kind = spec.KindLooprail
	}
	return st, since, kind, loop
}

// picture is the view's one picture: the report's focus, drawn as done
// once all its steps finished, and after doneFor a fact by rule on the
// longest-running live step; once the run ended, a fact by rule on the
// run. Nil when the report asks for none.
func (d *genDraw) picture() *Picture {
	b := d.b
	if b.Over {
		return d.endFact()
	}
	f := d.rep.Focus
	if f == nil {
		return nil
	}
	p := d.focus(f)
	if p == nil || p.State != pDone || strings.HasPrefix(f.Value, "{"+gen.TokenWaited) {
		return p
	}
	end := d.lastEnd(f)
	l, ok := d.longest()
	if !ok || end.IsZero() || b.now.Sub(end) < doneFor || end.Before(d.rep.Posted) && b.now.Sub(d.rep.Posted) < doneFor {
		p.Note = "drawn as done"
		return p
	}
	rule := d.ruleFact(l)
	rule.Note = "the operator's picture has finished; the page shows the longest live step"
	return rule
}

// lastEnd is when the last of the focus's steps ended.
func (d *genDraw) lastEnd(f *gen.Focus) time.Time {
	var end time.Time
	refs := f.Refs()
	if f.Shape == gen.ShapeScene {
		for _, p := range f.Places {
			refs = append(refs, p.Refs...)
		}
	}
	for _, r := range refs {
		ts, _ := d.f.Find(r)
		for _, t := range ts {
			if _, e := t.Span(); e != nil && e.After(end) {
				end = *e
			}
		}
	}
	return end
}

// focus draws the report's focus f.
func (d *genDraw) focus(f *gen.Focus) *Picture {
	p := &Picture{Shape: f.Shape, focus: f}
	refs := f.Refs()
	if f.Shape == gen.ShapeScene {
		for _, pl := range f.Places {
			refs = append(refs, pl.Refs...)
		}
		if f.Frame != "" {
			refs = []string{f.Frame}
		}
	}
	st, _, kind, loop := d.placeState(refs, nil)
	p.State, p.Words = st, pillOf[st][1]
	p.Icon, p.Href = mini(kind, 16), pinOf(loop)
	switch f.Shape {
	case gen.ShapeFact:
		d.fact(p, f)
	case gen.ShapeFlow:
		p.Caption = plainParts("where it is now")
		for _, pl := range f.Places {
			fp := FlowPlace{Label: d.fill(pl.Label)}
			s, since, k, lp := d.placeState(pl.Refs, nil)
			fp.State, fp.Icon, fp.Href = s, mini(k, 18), pinOf(lp)
			switch s {
			case pRun, pAsk:
				if !since.IsZero() {
					fp.Clock = d.wordsClock(since)
				}
				if s == pAsk {
					fp.Words = "asking"
				}
			default:
				fp.Words = pillOf[s][1]
			}
			p.Flow = append(p.Flow, fp)
			p.key += s
		}
	case gen.ShapeItems:
		d.items(p, f)
	case gen.ShapeLoop:
		d.loop(p, f)
	case gen.ShapeFork:
		d.fork(p, f)
	case gen.ShapeScene:
		p.Scene = d.scene(f.Scene())
		p.key = p.Scene.key
	}
	p.key = f.Name() + ":" + p.State + ":" + p.key
	return p
}

// fact draws a fact: its value, one token, large, and its label.
func (d *genDraw) fact(p *Picture, f *gen.Focus) {
	p.ref = f.Ref
	parts := d.values.Fill(f.Value)
	fv := &FactView{Label: d.fill(f.Label)}
	for _, part := range parts {
		var c *Clock
		if !part.Since.IsZero() {
			c = d.wordsClock(part.Since)
			c.Big = true
		}
		fv.Value = append(fv.Value, bigParts(part.Text, c)...)
	}
	p.Fact = fv
	if strings.HasPrefix(f.Value, "{"+gen.TokenWaited+":") {
		p.Icon, p.State, p.Words = icon("human", 16), pAsk, "waiting"
		if r := d.b.run.Request(strings.TrimSuffix(strings.TrimPrefix(f.Value, "{"+gen.TokenWaited+":"), "}")); r == nil {
			p.State, p.Words = pDone, "answered"
		}
	}
}

var digits = regexp.MustCompile(`\d+`)

// bigParts splits a value into its numbers and its units, which a fact
// draws small; a clock that counts on is one part, which the page's
// script splits as it counts.
func bigParts(s string, c *Clock) []BigPart {
	if c != nil {
		return []BigPart{{Text: s, Clock: c}}
	}
	var out []BigPart
	from := 0
	for _, loc := range digits.FindAllStringIndex(s, -1) {
		if u := strings.TrimSpace(s[from:loc[0]]); u != "" {
			out = append(out, BigPart{Text: u, Unit: true})
		}
		out = append(out, BigPart{Text: s[loc[0]:loc[1]]})
		from = loc[1]
	}
	if u := strings.TrimSpace(s[from:]); u != "" {
		out = append(out, BigPart{Text: u, Unit: true})
	}
	return out
}

// ruleFact is a fact by rule on the live step l: the time it runs.
func (d *genDraw) ruleFact(l progress.Leaf) *Picture {
	n := l.Node
	p := &Picture{Shape: gen.ShapeFact, Icon: mini(n.D.Kind, 16), State: pRun, Words: pillOf[pRun][1], Href: pinOf(n.Loop), ref: n.Key}
	s := progress.Started(n)
	c := d.wordsClock(s)
	c.Big = true
	p.Fact = &FactView{Value: []BigPart{{Text: c.Text, Clock: c}}, Label: plainParts("still running: " + n.Name), By: true}
	p.key = "rule:" + n.Key
	return p
}

// endFact is the fact by rule once the run ended: its time, and how many
// agent steps ran.
func (d *genDraw) endFact() *Picture {
	b := d.b
	agents := 0
	for _, l := range b.tree.Leaves {
		if (l.Node.D.Kind == spec.KindAgent || l.Node.D.Kind == spec.KindAgentGate) && l.Node.S != nil && l.Node.S.Started != nil {
			agents++
		}
	}
	p := &Picture{Shape: gen.ShapeFact, Icon: mini(spec.KindLooprail, 16), State: pDone, Words: "finished", Href: "simple", Note: "the run, by rule", key: "end"}
	if b.run.End != "passed" {
		p.State, p.Words = pFail, cmp.Or(b.run.End, "stopped")
	}
	p.Fact = &FactView{Value: bigParts(gen.Words(b.snap.Elapsed), nil), Label: plainParts(plural(agents, "agent step", "agent steps")), By: true}
	return p
}

// items draws the items of a for_each step: a tile per item shaded by
// the stop it is at, or with few items a card each with its stops.
func (d *genDraw) items(p *Picture, f *gen.Focus) {
	ts, _ := d.f.Find(f.Of)
	var its []*progress.Item
	var nodes []*progress.Node
	for _, t := range ts {
		if t.Index >= 0 {
			if t.Item != nil {
				its, nodes = append(its, t.Item), append(nodes, t.Node)
			}
			continue
		}
		for _, it := range t.Node.Items {
			its, nodes = append(its, it), append(nodes, t.Node)
		}
	}
	done, running := 0, 0
	iv := &ItemsView{}
	for i, it := range its {
		st := pTodo
		switch {
		case gen.Done(it.St):
			st, done = pDone, done+1
		case it.St == progress.Asking:
			st, running = pAsk, running+1
		case it.St == progress.Failed:
			st = pFail
		case progress.Live(it.St):
			st, running = pRun, running+1
		}
		in := func(l progress.Leaf) bool {
			return slices.ContainsFunc(l.Chain, func(k progress.Link) bool { return k.Item == it }) || l.Node == nodes[i]
		}
		stop := -1
		var stops []StopView
		for j, e := range f.Each {
			s, _, _, _ := d.placeState(e.Refs, in)
			if it.Frame == nil && nodes[i].D.Kind != spec.KindLooprail {
				s = st
			}
			if (s == pRun || s == pAsk) && stop < 0 {
				stop = j
			}
			stops = append(stops, StopView{Label: d.fill(e.Label), Class: s})
		}
		label := itemLabel(it, "")
		if len(its) <= 6 {
			iv.Cards = append(iv.Cards, ItemCard{Label: label, State: st, Words: pillOf[st][1], Href: pinOf(it.Loop), Stops: stops})
		} else {
			cls := st
			if st == pRun && stop >= 0 {
				cls += " s" + strconv.Itoa(stop+1)
			}
			iv.Tiles = append(iv.Tiles, ItemTile{Class: cls, Title: label + " · " + pillOf[st][1], Href: pinOf(it.Loop)})
		}
		p.key += st
	}
	if len(iv.Tiles) > 0 {
		for j, e := range f.Each {
			iv.Legend = append(iv.Legend, LegendEntry{Label: d.fill(e.Label), Class: "run s" + strconv.Itoa(j+1)})
		}
		iv.Legend = append(iv.Legend, LegendEntry{Label: plainParts("done"), Class: pDone}, LegendEntry{Label: plainParts("not yet"), Class: pTodo})
	}
	iv.Many = len(iv.Tiles) > manyTiles
	p.Items = iv
	p.Icon = icon("foreach", 16)
	words := strconv.Itoa(done) + " of " + strconv.Itoa(len(its)) + " " + nouns(f.Noun, len(its)) + " done"
	if running > 0 {
		words += " · " + strconv.Itoa(running) + " in progress"
	}
	p.Caption = []TextPart{{Text: words, Value: true}}
}

// nouns is noun for n of them: plural past one.
func nouns(noun string, n int) string {
	if n == 1 || noun == "" || strings.HasSuffix(noun, "s") {
		return cmp.Or(noun, "items")
	}
	return noun + "s"
}

// loop draws the rounds of a gate's loop: each settled round with the
// gate's own words and whether it sent the run back, and the live round.
func (d *genDraw) loop(p *Picture, f *gen.Focus) {
	ts, _ := d.f.Find(f.Ref)
	if len(ts) == 0 {
		return
	}
	t := ts[0]
	p.Icon = mini(t.Node.D.Kind, 16)
	rounds := t.Rounds()
	sent := 0
	judges := d.quotesOf(f.Judge)
	for r := 1; r <= rounds; r++ {
		rt := gen.Target{Node: t.Node, Index: -1, Round: r, In: t.In}
		st := rt.State()
		if r == rounds && (progress.Live(st) && st != progress.Failed || st == progress.Pending) {
			break
		}
		rv := RoundView{Href: pinOf(t.Loop())}
		if gen.Done(st) {
			rv.Class, rv.Head = "pass", f.Noun+" "+strconv.Itoa(r)+": passed"
		} else {
			rv.Class, rv.Head = "back", f.Noun+" "+strconv.Itoa(r)+": sent back"
			sent++
		}
		if _, end := rt.Span(); end != nil {
			rv.Quote = quoteBefore(judges, *end)
		}
		p.Loop = append(p.Loop, rv)
	}
	if len(p.Loop) == 0 || p.Loop[len(p.Loop)-1].Class == "back" {
		js, _, _, jl := d.placeState([]string{f.Judge}, nil)
		ws, _, _, wl := d.placeState([]string{f.Work}, nil)
		who, ic, href := "in between", icon("agent", 14), pinOf(wl)
		switch {
		case js == pRun:
			who, ic, href = "the judge is reading", mini(t.Node.D.Kind, 14), pinOf(jl)
		case ws == pAsk:
			who = "the work asks you"
		case ws == pRun:
			who = "being worked on"
		}
		if js != pDone || ws != pDone || len(p.Loop) == 0 {
			p.Loop = append(p.Loop, RoundView{Class: "live", Head: f.Noun + " " + strconv.Itoa(len(p.Loop)+1) + ": " + who, Icon: ic, Href: href})
		}
	}
	p.Caption = []TextPart{{Text: plural(sent, "sent back so far", "sent back so far"), Value: true}}
	p.key = strconv.Itoa(len(p.Loop)) + ":" + strconv.Itoa(sent)
}

// quotesOf are the thoughts and messages of the steps ref names, at any
// round the server kept, oldest first.
func (d *genDraw) quotesOf(ref string) []gen.Quote {
	var out []gen.Quote
	for key, a := range d.b.Agents {
		if gen.Within(key, ref) || gen.DesignKey(key) == gen.DesignKey(ref) {
			out = append(out, a.Quotes...)
		}
	}
	slices.SortFunc(out, func(a, b gen.Quote) int { return a.At.Compare(b.At) })
	return out
}

// quoteBefore is the last quotable line of qs written by end, empty for
// none.
func quoteBefore(qs []gen.Quote, end time.Time) string {
	for i := len(qs) - 1; i >= 0; i-- {
		if !qs[i].At.After(end.Add(2*time.Second)) && gen.Quotable(qs[i].Text) {
			return text.Clip(text.OneLine(qs[i].Text), 240)
		}
	}
	return ""
}

// fork draws a gate and what follows it either way.
func (d *genDraw) fork(p *Picture, f *gen.Focus) {
	ts, _ := d.f.Find(f.Ref)
	fv := &ForkView{Gate: f.Ref[strings.LastIndex(f.Ref, "/")+1:], Pass: d.fill(f.Pass), Fail: d.fill(f.Fail), PassHead: "if it passes", FailHead: "if not"}
	if len(ts) > 0 {
		t := ts[0]
		fv.Icon = mini(t.Node.D.Kind, 30)
		switch st := t.State(); {
		case gen.Done(st):
			fv.Took, fv.PassHead = "pass", "it passed"
		case st == progress.Sent || st == progress.Failed || t.Node.Rej > 0 && !progress.Live(st):
			fv.Took, fv.FailHead = "fail", "it went the other way"
		}
	}
	p.Icon = icon("decision-model", 16)
	p.Caption = plainParts("not decided yet")
	if fv.Took != "" {
		p.Caption = plainParts("settled")
	}
	p.Fork = fv
	p.key = fv.Took
}

// manyTiles is how many tiles of items the picture draws at full size.
const manyTiles = 60
