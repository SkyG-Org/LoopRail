package simple

import (
	"cmp"
	"html/template"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// ViewGen is the value of the Simple page's view that draws the Gen view,
// as its address simple?view=gen says.
const ViewGen = "gen"

// GenURL is the address of the Gen view, beside the Simple page's.
const GenURL = "simple?view=" + ViewGen

// Gen is the Gen view of a run with an operator: a quiet page the
// operator's report composes. Under the page's header, in this order and
// nothing else: what asks a person, only when something does; one sentence
// of what the run does now; one picture, only when the report asks for
// one; the live agent step, a full card when nothing else is drawn, else
// one row; and a closed row of chips, each a panel one click away. The
// page puts every state, count, clock and round on it, and shows the
// agent's own words unchanged.
type Gen struct {
	Asks    []AskRow
	Now     NowView
	Picture *Picture
	Agent   *AgentCard
	Row     *AgentRow
	Chips   []Chip
	// NotDrawn counts the live steps neither the picture nor the agent card
	// draws, and Simple links to the Simple page.
	NotDrawn int
	Simple   string
	// LiveKey is what the view is apart from its activity: the page's
	// server sends a change of it at once, and a change of activity alone
	// in batches.
	LiveKey string
}

// Links lead to a part of the run on the Simple page.
type Links struct {
	Simple string
}

func links(loop string) *Links {
	if loop == "" {
		return nil
	}
	return &Links{Simple: "simple?pin=" + url.QueryEscape(loop)}
}

// pinOf is the link to the step or item of loop on the Simple page, the
// Simple page itself for none.
func pinOf(loop string) string {
	if l := links(loop); l != nil {
		return l.Simple
	}
	return "simple"
}

// Decision is a question the run asked and the answer it got, as the
// server read them from the run's records: its id, step and question,
// when it was asked, the answer and when it came.
type Decision struct {
	ID, Step, Ask, Answer string
	Asked, At             time.Time
}

// The bounds of the view.
const (
	// mostAttLines is how many last lines a failed part's row shows.
	mostAttLines = 3
	// stampFor is how long after a request is answered Now shows it.
	stampFor = 4 * time.Minute
	// doneFor is how long a picture whose steps all finished stays, drawn
	// as done, before the page draws a fact by rule in its place.
	doneFor = 30 * time.Second
	// becauseLine is the most characters of because that fit under now on
	// one line.
	becauseLine = 90
	// mostSaid, mostTouched and mostEarlier bound the chips' panels.
	mostSaid    = 7
	mostTouched = 8
	// silenceRow is the least gap between an agent's records that What it
	// said shows as a row of its own.
	silenceRow = 90 * time.Second
	// callFor is how long a call runs before the pulse names it.
	callFor = 15 * time.Second
)

// genDraw draws the Gen view of one render: the run, the finder of its
// references, the report, and the values its tokens take.
type genDraw struct {
	b      *builder
	f      *gen.Finder
	rep    gen.Report
	posted bool
	values *gen.Values
}

// genOf is the Gen view of the run, nil when it has no operator.
func (b *builder) genOf(v *View) *Gen {
	op := b.run.Operator
	if op == nil {
		return nil
	}
	d := &genDraw{b: b, f: gen.NewFinder(b.snap)}
	if op.Report != nil {
		if r, err := gen.Parse(op.Report.Report); err == nil {
			d.rep, d.posted = r, true
		}
	}
	d.values = &gen.Values{Find: d.f, Run: b.run, Now: b.now, Logs: b.agentLog, Waits: b.waits.Waits}
	g := &Gen{Simple: "simple"}
	g.Asks = d.asks()
	g.Now = d.nowView(v, len(g.Asks) > 0)
	g.Picture = d.picture()
	leaf, live := gen.AgentOf(b.snap, d.agentRef())
	if b.Over {
		live = false
	}
	if live {
		absorbed := g.Picture != nil && g.Picture.Shape == gen.ShapeFact && g.Picture.ref != "" && gen.Within(leaf.Node.Key, g.Picture.ref) && len(g.Asks) == 0
		switch {
		case absorbed:
			g.Picture.Row = d.agentRow(leaf)
		case g.Picture != nil || len(g.Asks) > 0:
			g.Row = d.agentRow(leaf)
		default:
			g.Agent = d.agentCard(leaf)
		}
	}
	g.NotDrawn = d.notDrawn(g, leaf, live)
	g.Chips = d.chips(g, leaf, live)
	g.LiveKey = d.liveKey(g)
	return g
}

// agentRef is the agent step the report names, empty for none.
func (d *genDraw) agentRef() string {
	if d.rep.Agent != nil {
		return d.rep.Agent.Ref
	}
	return ""
}

// agentLog is what the log of the step named key says, nil for nothing.
func (b *builder) agentLog(key string) *gen.Activity {
	if b.Agents == nil {
		return nil
	}
	return b.Agents[key]
}

// ago says how long ago t was, in words.
func (d *genDraw) ago(t time.Time) string {
	return gen.Words(d.b.now.Sub(t)) + " ago"
}

// TextPart is one part of a text the view draws: words, the operator's or
// the page's, or a value the page computes, which Clock, when set, counts
// on in the browser.
type TextPart struct {
	Text  string
	Value bool
	Clock *Clock
}

// fill is the operator's text s with its tokens filled.
func (d *genDraw) fill(s string) []TextPart {
	var out []TextPart
	for _, p := range d.values.Fill(s) {
		tp := TextPart{Text: p.Text, Value: p.Token}
		if !p.Since.IsZero() {
			tp.Clock = d.wordsClock(p.Since)
		}
		out = append(out, tp)
	}
	return out
}

// wordsClock is a clock in words that counts on from since.
func (d *genDraw) wordsClock(since time.Time) *Clock {
	return &Clock{Text: gen.Words(d.b.now.Sub(since)), Since: since.UTC().Format(time.RFC3339), Words: true}
}

// plainParts are words of the page's own, as one part.
func plainParts(s string) []TextPart { return []TextPart{{Text: s}} }

// AskRow is one row of what asks a person: an open request, with the
// Answer button of today, a live agent step quiet past its quiet_ok, or a
// failed part with its last lines. Op says the heading is the operator's
// crux, Lean marks its lean on an option, Why its reason, and Full the
// whole question.
type AskRow struct {
	Kind, Class string
	Icon        template.HTML
	Head        string
	Waited      *Clock
	Who, Href   string
	Crux        []TextPart
	Op          bool
	Options     []AskOption
	Why         []TextPart
	Full        string
	Ask         *Asking
	// A stall's: how long it is quiet, the call it is in and since when,
	// its quiet_ok, and the key a press on Keep waiting hides the row by.
	Quiet   *Clock
	Call    string
	QuietOK string
	Hush    string
	Note    []TextPart
	Lines   []Line
}

// AskOption is one option of a request: its id and label, and the
// operator's lean on it with how sure it is.
type AskOption struct {
	ID, Label string
	Lean      bool
	Sure      string
}

// sureWords say how sure a lean is.
var sureWords = map[string]string{"low": "not sure", "some": "fairly sure", "high": "checked"}

// asks are the rows of what asks a person: each open request, each live
// agent step quiet past its quiet_ok, and each failed part, whatever the
// report says; the operator's notes on them add its words.
func (d *genDraw) asks() []AskRow {
	b := d.b
	var out []AskRow
	if !b.Over {
		for _, r := range b.run.Requests {
			out = append(out, d.requestRow(r.ID))
		}
		for _, l := range gen.LiveAgents(b.snap) {
			if row, ok := d.stallRow(l); ok {
				out = append(out, row)
			}
		}
	}
	if !b.Over || b.run.End != "passed" {
		for _, l := range b.tree.Leaves {
			n := l.Node
			if n.St != progress.Failed && n.St != progress.Stopped || n.Q != nil {
				continue
			}
			out = append(out, d.faultRow(l))
		}
	}
	return out
}

// requestRow is the row of the open request id.
func (d *genDraw) requestRow(id string) AskRow {
	b := d.b
	r := b.run.Request(id)
	a := asking(r)
	row := AskRow{Kind: "request", Class: "st-asking", Icon: icon("human", 16), Head: "Needs you", Ask: a, Href: "simple", Who: "the run"}
	if a.Fail {
		row.Class, row.Head = "st-failed", "Failed, and the run asks what to do"
	}
	if from := b.waits.OpenSince(r.ID, r.Step); !from.IsZero() {
		row.Waited = d.wordsClock(from)
	}
	if n, _ := b.find(r.Step); n != nil {
		row.Who, row.Href = n.Name, pinOf(n.Loop)
	} else if r.Step != "" {
		row.Who = r.Step
	}
	q := firstPlain(r.Ask)
	if a.Fail {
		q = a.Words
	}
	row.Crux, row.Full = plainParts(text.Clip(firstSentence(q), 140)), text.Clip(strings.TrimSpace(r.Ask), 1400)
	note := d.rep.NoteOn(gen.RefRequest + id)
	if note != nil && note.Crux != "" {
		row.Crux, row.Op = d.fill(note.Crux), true
	}
	for _, o := range r.Options {
		row.Options = append(row.Options, AskOption{ID: o.ID, Label: cmpOr(o.Label, o.ID)})
	}
	for _, c := range r.Choices {
		row.Options = append(row.Options, AskOption{ID: c, Label: c})
	}
	if note != nil && note.Lean != "" {
		for i := range row.Options {
			if row.Options[i].ID == note.Lean {
				row.Options[i].Lean, row.Options[i].Sure = true, sureWords[note.Sure]
			}
		}
		row.Why = d.fill(note.Why)
	}
	return row
}

// firstSentence is the first sentence of s.
func firstSentence(s string) string {
	s = strings.TrimSpace(s)
	for i, r := range s {
		if strings.ContainsRune(".?!", r) && (i+1 == len(s) || s[i+1] == ' ') {
			return s[:i+1]
		}
	}
	return s
}

func cmpOr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

// quietOK is how long the live agent step of the leaf may stay quiet: the
// report's quiet_ok when its agent is that step, else the setting.
func (d *genDraw) quietOK(key string) time.Duration {
	if a := d.rep.Agent; a != nil && a.Ref != "" && gen.Within(key, a.Ref) {
		if q := a.QuietFor(); q > 0 {
			return q
		}
	}
	return cmp.Or(d.b.QuietOK, gen.DefaultQuietOK)
}

// stallRow is the row of the live agent step l, when it is quiet past its
// quiet_ok and asks nothing.
func (d *genDraw) stallRow(l progress.Leaf) (AskRow, bool) {
	n := l.Node
	if n.St != progress.Running || n.Q != nil {
		return AskRow{}, false
	}
	a := d.b.agentLog(n.Key)
	started := progress.Started(n)
	ok := d.quietOK(n.Key)
	quiet := a.Quiet(d.b.now, started)
	if quiet < ok {
		return AskRow{}, false
	}
	last := started
	if a != nil && a.Last.After(last) {
		last = a.Last
	}
	row := AskRow{Kind: "stall", Class: "stall", Icon: icon("wait", 16), Head: "Quiet past what the operator allows", Href: pinOf(n.Loop), Who: n.Name,
		Quiet: d.wordsClock(last), QuietOK: "quiet_ok " + gen.Words(ok), Hush: n.Loop + "@" + last.UTC().Format(time.RFC3339)}
	if c := a.OpenCall(); c != nil {
		row.Call = "inside one " + cmpOr(c.Tool, "tool") + " call since " + c.At.Local().Format("15:04")
	} else {
		row.Call = "no call in flight"
	}
	if note := d.rep.NoteOn(gen.RefStall + gen.DesignKey(n.Key)); note != nil {
		row.Crux, row.Op, row.Why = d.fill(note.Crux), true, d.fill(note.Why)
	} else if note := d.noteOn(gen.RefStall, n.Key); note != nil {
		row.Crux, row.Op, row.Why = d.fill(note.Crux), true, d.fill(note.Why)
	} else {
		row.Note = plainParts("No note, call or file edit from " + n.Name + " since then.")
	}
	return row, true
}

// noteOn is the operator's note of the kind prefix on the step named key
// in the events, nil for none.
func (d *genDraw) noteOn(prefix, key string) *gen.Note {
	for i, n := range d.rep.Attention {
		if ref, ok := strings.CutPrefix(n.Ref, prefix); ok && gen.Within(key, ref) {
			return &d.rep.Attention[i]
		}
	}
	return nil
}

// faultRow is the row of the failed part l, with its last lines.
func (d *genDraw) faultRow(l progress.Leaf) AskRow {
	b := d.b
	n := l.Node
	name := n.Name
	if len(l.Chain) > 0 {
		name = crumb(l.Chain) + " › " + name
	}
	row := AskRow{Kind: "fault", Class: "st-" + n.St, Icon: mini(n.D.Kind, 18), Head: "Failed, and the run stopped", Who: name, Href: pinOf(n.Loop),
		Crux: plainParts(n.Name + " " + nodeWords(n)), Lines: lastLines(b.Lines[n.Key], nil)}
	if len(row.Lines) > mostAttLines {
		row.Lines = row.Lines[len(row.Lines)-mostAttLines:]
	}
	if n.S != nil && n.S.Error != "" {
		row.Lines = append(row.Lines, Line{Kind: "error", Text: text.Clip(firstPlain(n.S.Error), 200)})
	}
	if note := d.noteOn(gen.RefFault, n.Key); note != nil {
		row.Crux, row.Op = d.fill(note.Crux), true
	}
	return row
}

// NowView is the view's sentence of what the run does now: the report's,
// the page's by rule before the first report and once the run ended (Op
// false), with because under it when it fits one line, and the stamp of a
// request answered in the last few minutes.
type NowView struct {
	Text    []TextPart
	Op      bool
	Because []TextPart
	Stamp   *Stamp
}

// Stamp says a person answered a request: the answer, how long ago, and
// the link to the decision.
type Stamp struct {
	Answer string
	Ago    *Clock
	Href   string
}

// nowView is the view's sentence of now.
func (d *genDraw) nowView(v *View, asks bool) NowView {
	b := d.b
	var nv NowView
	end, ended := b.waits.End()
	switch {
	case b.Over && d.posted && (!ended || !d.rep.Posted.Before(end.Add(-10*time.Second))):
		nv.Text, nv.Op = d.fill(d.rep.Now), true
	case b.Over:
		nv.Text = plainParts(endWords(b))
	case d.posted && d.rep.Now != "":
		nv.Text, nv.Op = d.fill(d.rep.Now), true
		if bc := d.rep.Because; bc != "" && len([]rune(gen.Plain(d.values.Fill(bc)))) <= becauseLine {
			nv.Because = d.fill(bc)
		}
	default:
		nv.Text = plainParts(d.ruleNow())
	}
	if !asks && !b.Over {
		var last *Decision
		for i := range b.Decisions {
			if dc := &b.Decisions[i]; b.now.Sub(dc.At) < stampFor && (last == nil || dc.At.After(last.At)) {
				last = dc
			}
		}
		if last != nil {
			nv.Stamp = &Stamp{Answer: text.Clip(text.OneLine(last.Answer), 60), Ago: d.wordsClock(last.At), Href: d.stepHref(last.Step)}
		}
	}
	return nv
}

// endWords say how the run ended.
func endWords(b *builder) string {
	if b.run.End == "passed" {
		return "Finished: everything that ran passed"
	}
	return "The run ended: " + cmpOr(b.run.End, "it stopped")
}

// ruleNow is the sentence by rule before the operator's first report: the
// longest-running live step's name and description.
func (d *genDraw) ruleNow() string {
	l, ok := d.longest()
	if !ok {
		return "Starting"
	}
	n := l.Node
	if desc := firstSentence(firstPlain(n.D.Description)); desc != "" {
		return text.Clip(n.Name+": "+desc, 140)
	}
	return n.Name + " " + nodeWords(n)
}

// longest is the live step that runs no looprail and has run longest.
func (d *genDraw) longest() (progress.Leaf, bool) {
	var best progress.Leaf
	found := false
	for _, l := range d.b.tree.Leaves {
		if !progress.Live(l.Node.St) || l.Node.D.Kind == spec.KindLooprail {
			continue
		}
		if !found || progress.Started(l.Node).Before(progress.Started(best.Node)) {
			best, found = l, true
		}
	}
	return best, found
}

// stepHref is the link to the step named key in the events.
func (d *genDraw) stepHref(key string) string {
	if n, _ := d.b.find(key); n != nil {
		return pinOf(n.Loop)
	}
	return "simple"
}

// icon is the page's icon name, one of the 12 of its sprite.
func icon(name string, px int) template.HTML {
	return template.HTML(`<svg class="gn-ic" width="` + strconv.Itoa(px) + `" height="` + strconv.Itoa(px) + `" aria-hidden="true"><use href="#icon-` + template.HTMLEscapeString(name) + `"/></svg>`)
}

// liveKey is what the view is apart from its activity.
func (d *genDraw) liveKey(g *Gen) string {
	parts := []string{strconv.Itoa(len(g.Asks)), strconv.Itoa(g.NotDrawn)}
	for _, a := range g.Asks {
		parts = append(parts, a.Kind+":"+a.Who)
	}
	if p := g.Picture; p != nil {
		parts = append(parts, p.Shape, p.State, p.Note, p.key)
	}
	switch {
	case g.Agent != nil:
		parts = append(parts, "card", partsText(g.Agent.Name), g.Agent.Class)
	case g.Row != nil:
		parts = append(parts, "row", partsText(g.Row.Name), g.Row.Class)
	}
	return strings.Join(parts, "\x00")
}

// notDrawn counts the live steps that run no looprail and ask nothing
// which neither the picture nor the agent card draws.
func (d *genDraw) notDrawn(g *Gen, leaf progress.Leaf, agent bool) int {
	if d.b.Over {
		return 0
	}
	n := 0
	for _, l := range d.b.tree.Leaves {
		k := l.Node
		if k.St != progress.Running && k.St != progress.Waiting || k.D.Kind == spec.KindLooprail {
			continue
		}
		if agent && k == leaf.Node {
			continue
		}
		if p := g.Picture; p != nil && p.shows(k.Key) {
			continue
		}
		n++
	}
	return n
}
