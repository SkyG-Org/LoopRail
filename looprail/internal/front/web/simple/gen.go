package simple

import (
	"encoding/json"
	"html/template"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// ViewGen is the value of the Simple page's view that draws the Gen view,
// as its address simple?view=gen says.
const ViewGen = "gen"

// GenURL is the address of the Gen view, beside the Simple page's.
const GenURL = "simple?view=" + ViewGen

// Gen is the Gen view of a run with an operator: one picture of what the
// run does now, the operator's scene or, before its first and while its
// scene is behind, the scene by rule, with every live value put on it by
// the page. Top to bottom: what asks a person, the trail of what the run
// finished on the way into the scene's frame, the headline and why with
// who drew the scene and when, the scene, and a footer that counts the
// run's steps on the picture. The header, the run's state and its
// controls are the page's own, around it.
type Gen struct {
	// Attention are the rows of what asks a person, at most mostAttention,
	// with the count of the rest; none while nothing asks.
	Attention []AttRow
	AttMore   int
	// Trail are the chips of the parts of the run finished before the
	// frame, then the frame's.
	Trail []TrailChip
	Hero  Hero
	// Loose are the marks of the report on parts the scene does not draw,
	// each with that part's live state.
	Loose []Sticker
	Scene *SceneView
	Foot  Foot
	// LiveKey is what the scene is, apart from its activity: the page's
	// server sends a change of it at once, and a change of activity alone
	// in batches.
	LiveKey string
}

// Hero is the head of the view: the headline, the operator's sentence, and
// who drew the scene and when. The estimate and the run's clock are the
// page's own, drawn beside it.
type Hero struct {
	Title    string
	Why      string
	By       string
	Reported bool
	// Rule says the scene is the page's, by rule.
	Rule bool
}

// AttRow is one row of what asks a person: an open request with its
// Answer button, a part that failed with its last lines, a gate that sent
// the run back while its loop is live, or steps queued for a slot. Note
// is the operator's one line on it, from a do mark.
type AttRow struct {
	Class string
	Shape template.HTML
	Name  string
	Words string
	Ask   *Asking
	Href  string
	Note  *Sticker
	Marks []Sticker
	Lines []Line
}

// Sticker is a mark of the report as the page pins it: its tag and words,
// Stale when its part changed state since the report, and for a mark the
// scene does not draw, the part's name and live state.
type Sticker struct {
	Tag, Why     string
	Stale        bool
	Where        string
	State, Words string
}

// Links lead to a part of the run on the Simple page.
type Links struct {
	Simple string
}

// The bounds of the view.
const (
	mostAttention = 5
	// mostLines is how many last lines a failed part's attention row
	// shows.
	mostAttLines = 3
)

// genOf is the Gen view of the run, nil when it has no operator.
func (b *builder) genOf(v *View) *Gen {
	op := b.run.Operator
	if op == nil {
		return nil
	}
	var rep gen.Report
	posted := false
	if op.Report != nil {
		if r, err := gen.Parse(op.Report.Report); err == nil {
			rep, posted = r, true
		}
	}
	f := gen.NewFinder(b.snap)
	d := &genDraw{b: b, f: f, rep: rep, posted: posted, marks: newStickers(f, rep, b)}
	g := &Gen{}
	scene, behind := rep.Scene, false
	if scene != nil && scene.Behind(b.snap) {
		scene, behind = nil, true
	}
	if scene == nil {
		scene = gen.DefaultScene(b.snap)
	}
	g.Hero = d.hero(v, behind)
	all := d.attention()
	g.Attention = all[:min(len(all), mostAttention)]
	g.AttMore = len(all) - len(g.Attention)
	g.Trail = d.trail(scene)
	g.Scene = d.scene(scene)
	g.Foot = d.foot(scene, g.Scene.drawn)
	g.Loose = d.marks.loose()
	g.LiveKey = g.Scene.key + "\x00" + strconv.Itoa(len(g.Foot.Off)) + "\x00" + strconv.Itoa(g.Foot.More)
	return g
}

// genDraw draws the Gen view of one render: the run, the finder of its
// references, the report and its stickers.
type genDraw struct {
	b      *builder
	f      *gen.Finder
	rep    gen.Report
	posted bool
	marks  *stickers
}

// ago says how long ago d was, in whole minutes.
func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < 2*time.Hour:
		return plural(int(d/time.Minute), "min ago", "min ago")
	}
	return plural(int(d/time.Hour), "h ago", "h ago")
}

// hero is the head of the view: the report's headline and why, with who
// drew the scene: the operator, or the page by rule before the first
// scene and while the operator's is behind.
func (d *genDraw) hero(v *View, behind bool) Hero {
	b := d.b
	h := Hero{Title: v.Head.Title}
	if h.Title == "" {
		h.Title = v.Looprail
	}
	if d.posted {
		h.Reported = true
		if d.rep.Title != "" {
			h.Title = d.rep.Title
		}
		h.Why = d.rep.Why
	}
	switch {
	case behind:
		h.Rule, h.By = true, "the operator's picture is behind; drawn by rule"
	case d.posted && d.rep.Scene != nil:
		drawn := d.rep.Drawn
		if drawn.IsZero() {
			drawn = d.rep.Posted
		}
		h.By = "drawn by the operator · " + ago(b.now.Sub(drawn))
	case d.posted:
		h.Rule, h.By = true, "drawn by rule · words by the operator · "+ago(b.now.Sub(d.rep.Posted))
	default:
		h.Rule, h.By = true, "drawn by rule until the operator's first report"
	}
	return h
}

// attention are the rows of what asks a person: each open request, a do
// mark on it or its step as its note, then each part that failed with its
// last lines, then each gate that sent the run back while its loop is
// live, then the steps queued for a slot. None once the run is over.
func (d *genDraw) attention() []AttRow {
	b := d.b
	if b.Over {
		return nil
	}
	var out []AttRow
	for _, r := range b.run.Requests {
		a := asking(r)
		if a.Words == "" {
			a.Words = startWords(r)
		}
		row := AttRow{Class: "st-asking", Ask: a, Name: "the run"}
		if a.Fail {
			row.Class = "st-failed"
		}
		n, chain := b.find(r.Step)
		var item *progress.Item
		if n != nil {
			row.Shape = mini(n.D.Kind, 18)
			row.Name = n.Name
			if len(chain) > 0 {
				row.Name = crumb(chain) + " › " + row.Name
			}
			if r.Item != nil && *r.Item < len(n.Items) {
				item = n.Items[*r.Item]
				row.Name += " · " + item.Name
			}
			if l := links(n.Loop); l != nil {
				row.Href = l.Simple
			}
		} else if r.Step != "" {
			row.Name = r.Step
		}
		marks := d.marks.request(r.ID)
		if n != nil {
			marks = append(marks, d.marks.node(n)...)
			if item != nil {
				marks = append(marks, d.marks.item(item)...)
			}
		}
		for _, m := range marks {
			if m.Tag == gen.TagDo && row.Note == nil {
				row.Note = &m
				continue
			}
			row.Marks = append(row.Marks, m)
		}
		out = append(out, row)
	}
	for _, l := range b.tree.Leaves {
		n := l.Node
		if n.St != progress.Failed && n.St != progress.Stopped || n.Q != nil {
			continue
		}
		name := n.Name
		if len(l.Chain) > 0 {
			name = crumb(l.Chain) + " › " + name
		}
		row := AttRow{Class: "st-" + n.St, Shape: mini(n.D.Kind, 18), Name: name, Words: nodeWords(n), Marks: d.marks.node(n), Lines: lastLines(b.Lines[n.Key], nil)}
		if len(row.Lines) > mostAttLines {
			row.Lines = row.Lines[len(row.Lines)-mostAttLines:]
		}
		if n.S != nil && n.S.Error != "" {
			row.Lines = append(row.Lines, Line{Kind: "error", Text: text.Clip(firstPlain(n.S.Error), 200)})
		}
		if l := links(n.Loop); l != nil {
			row.Href = l.Simple
		}
		out = append(out, row)
	}
	progress.Each(b.root, func(n *progress.Node) {
		if !gen.SendsBack(n) || n.Rej == 0 || !loopLive(b.root, n) {
			return
		}
		row := AttRow{Class: "st-sent", Shape: mini(n.D.Kind, 18), Name: n.Name, Words: sentWords(n), Marks: d.marks.node(n)}
		if l := links(n.Loop); l != nil {
			row.Href = l.Simple
		}
		out = append(out, row)
	})
	if q := b.queue(); q != "" {
		out = append(out, AttRow{Class: "st-pending", Name: "queued", Words: q})
	}
	return out
}

// sentWords say how often the gate n sent the run back, and the round of
// its loop with its max_loops.
func sentWords(n *progress.Node) string {
	words := "sent the run back " + atLeast(n.More) + times(n.Rej)
	if n.S != nil {
		words += " · round " + strconv.Itoa(max(n.S.Loops, 1))
		if n.Max > 0 {
			words += " of at most " + strconv.Itoa(n.Max)
		}
	}
	return words
}

// loopLive says the frame that holds n runs something now: the loop its
// send-back opened is live.
func loopLive(root *progress.Frame, n *progress.Node) bool {
	var in *progress.Frame
	var look func(f *progress.Frame)
	look = func(f *progress.Frame) {
		for _, x := range f.Nodes {
			if in != nil {
				return
			}
			if x == n {
				in = f
				return
			}
			if x.Frame != nil {
				look(x.Frame)
			}
			for _, it := range x.Items {
				if it.Frame != nil {
					look(it.Frame)
				}
			}
		}
	}
	look(root)
	return in != nil && slices.ContainsFunc(in.Nodes, func(x *progress.Node) bool { return progress.Live(x.St) })
}

func links(loop string) *Links {
	if loop == "" {
		return nil
	}
	return &Links{Simple: "simple?pin=" + url.QueryEscape(loop)}
}

// jointWords are the words of a joint state.
func jointWords(st string) string {
	if st == gen.Partly {
		return "partly done"
	}
	return stateWords[st]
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

// stickers are the report's marks, by the parts they are pinned on, which
// the scene and the attention rows take as they draw their parts: what
// none took is loose.
type stickers struct {
	b        *builder
	posted   time.Time
	all      []*pinned
	nodes    map[*progress.Node][]*pinned
	items    map[*progress.Item][]*pinned
	rounds   map[*progress.Node][]*pinned
	requests map[string][]*pinned
}

type pinned struct {
	s     Sticker
	drawn bool
	ref   string
	ts    []gen.Target
}

func newStickers(f *gen.Finder, rep gen.Report, b *builder) *stickers {
	s := &stickers{b: b, posted: rep.Posted, nodes: map[*progress.Node][]*pinned{}, items: map[*progress.Item][]*pinned{},
		rounds: map[*progress.Node][]*pinned{}, requests: map[string][]*pinned{}}
	for _, m := range rep.Marks {
		p := &pinned{s: Sticker{Tag: m.Tag, Why: m.Why}, ref: m.Ref}
		s.all = append(s.all, p)
		if id, ok := strings.CutPrefix(m.Ref, gen.RefRequest); ok {
			p.s.Stale = b.run.Request(id) == nil
			s.requests[id] = append(s.requests[id], p)
			continue
		}
		ts, _ := f.Find(m.Ref)
		p.ts = ts
		for _, t := range ts {
			start, end := t.Span()
			p.s.Stale = p.s.Stale || after(start, rep.Posted) || after(end, rep.Posted)
			switch {
			case t.Round > 0:
				s.rounds[t.Node] = append(s.rounds[t.Node], p)
			case t.Index >= 0 && t.Item != nil:
				s.items[t.Item] = append(s.items[t.Item], p)
			case t.Index < 0:
				s.nodes[t.Node] = append(s.nodes[t.Node], p)
			}
		}
	}
	return s
}

func after(t *time.Time, than time.Time) bool { return t != nil && !than.IsZero() && t.After(than) }

func take(list []*pinned) []Sticker {
	var out []Sticker
	for _, p := range list {
		p.drawn = true
		if !slices.Contains(out, p.s) {
			out = append(out, p.s)
		}
	}
	return out
}

// node are the stickers on the step of n, its rounds' with them.
func (s *stickers) node(n *progress.Node) []Sticker {
	return take(append(slices.Clone(s.nodes[n]), s.rounds[n]...))
}

// item are the stickers on the item it.
func (s *stickers) item(it *progress.Item) []Sticker { return take(s.items[it]) }

// request are the stickers on the request id.
func (s *stickers) request(id string) []Sticker { return take(s.requests[id]) }

// steps are the stickers on any step or round whose design key in says is
// in a place.
func (s *stickers) steps(in func(key string) bool) []Sticker {
	var list []*pinned
	for _, p := range s.all {
		if slices.ContainsFunc(p.ts, func(t gen.Target) bool { return t.Index < 0 && in(t.Node.D.Step) }) {
			list = append(list, p)
		}
	}
	return take(list)
}

// loose are the stickers nothing drew, each with its part's name and live
// state.
func (s *stickers) loose() []Sticker {
	var out []Sticker
	for _, p := range s.all {
		if p.drawn {
			continue
		}
		st := p.s
		st.Where = p.ref
		switch {
		case strings.HasPrefix(p.ref, gen.RefRequest):
			if r := s.b.run.Request(strings.TrimPrefix(p.ref, gen.RefRequest)); r != nil {
				st.State, st.Words = progress.Asking, "open"
			} else {
				st.State, st.Words = progress.Passed, "answered"
			}
		case len(p.ts) > 0:
			states := make([]string, len(p.ts))
			for i, t := range p.ts {
				states[i] = t.State()
			}
			st.State = gen.Joint(states)
			st.Words = jointWords(st.State)
		default:
			st.State, st.Words = progress.Pending, "not started"
		}
		out = append(out, st)
	}
	return out
}

// stickerNote is the first sticker of list, nil for none: a card's note.
func stickerNote(list []Sticker) *Sticker {
	if len(list) == 0 {
		return nil
	}
	return &list[0]
}

// lineAgo is the clock of how long ago at was, which the page counts on.
func lineAgo(at, now time.Time, running bool) *Clock {
	if at.IsZero() {
		return nil
	}
	c := Clock{Text: clock(now.Sub(at))}
	if running {
		c.Since = at.UTC().Format(time.RFC3339)
	}
	return &c
}
