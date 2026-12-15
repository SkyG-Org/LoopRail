package simple

import (
	"encoding/json"
	"fmt"
	"html/template"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
	"github.com/SkyG-Org/Looprail/looprail/lrinfo"
)

// The components of a report posted before the Gen view's fourth version,
// which the page still draws under its visuals, as genblock draws them, and
// the outline of the whole run, which the page draws by rule, folded.

// Block is one component of a report, as the page draws it.
type Block struct {
	El string
	// MD is a text's or a callout's Markdown as HTML, Kind a callout's.
	MD   template.HTML
	Kind string
	// Label is a section's, an items' or a rounds' heading, and Icon its
	// step kind's picture.
	Label string
	Icon  template.HTML
	// Missing says the block names a part of the run that is not in it: it
	// is drawn as plain text, so marked.
	Missing bool
	Fold    bool
	Note    string
	// State, Words, Count and Time are the parts' state, in a class and in
	// words, how many of them finished, and how long they took.
	State, Words, Count, Time string
	// Live is the step under it that runs, asks or failed now.
	Live  *SinceRow
	Links *Links
	// OpNote is the latest note on the one step it names.
	OpNote *OpNote
	Body   []Block
	// Phases, Rows and More are a steps', an items' or a rounds' lines.
	Phases []PhaseRow
	Rows   []GenRow
	More   string
	Bar    bool
	// Request is the open request a callout names.
	Request *Asking
	Facts   []GenFact
}

// Links lead to a part of the run on the Simple page.
type Links struct {
	Simple string
}

// OpNote is the latest note on a step, and who wrote it.
type OpNote struct {
	Text, By string
}

// PhaseRow is one phase of a steps or items component.
type PhaseRow struct {
	Label                     string
	Icon                      template.HTML
	State, Words, Count, Time string
	Live                      string
	Rows                      []GenRow
}

// GenRow is one step, item or round.
type GenRow struct {
	Shape                         template.HTML
	Name, State, Words, Time, Sub string
	Links                         *Links
	Phases                        []PhaseDot
}

// PhaseDot is the state of one phase of an item.
type PhaseDot struct {
	Label, State, Words string
}

// GenFact is one row of a facts component: its value as text, and as a
// link when it is a web address the run itself holds.
type GenFact struct {
	Label, Value, Href string
}

// SinceRow is the step that runs now under a part.
type SinceRow struct {
	Shape              template.HTML
	Name, State, Words string
	Text, By           string
	Links              *Links
}

type drawer struct {
	b *builder
	f *gen.Finder
}

func (d drawer) blocks(body []gen.Component) []Block {
	out := make([]Block, 0, len(body))
	for _, c := range body {
		out = append(out, d.block(c))
	}
	return out
}

func (d drawer) block(c gen.Component) Block {
	bl := Block{El: c.El, Label: c.Label, Missing: c.Missing, Fold: c.Fold, Note: c.Note, Kind: c.Kind}
	if c.Icon != "" {
		bl.Icon = mini(c.Icon, 18)
	}
	if c.MD != "" {
		bl.MD = reportMD(c.MD)
	}
	if c.Missing {
		bl.Words = gen.NotInRun
		bl.Body = d.blocks(c.Body)
		return bl
	}
	switch c.El {
	case gen.ElSection:
		d.section(&bl, c)
		bl.Body = d.blocks(c.Body)
	case gen.ElSteps:
		d.steps(&bl, c)
	case gen.ElItems:
		d.items(&bl, c)
	case gen.ElRounds:
		d.rounds(&bl, c)
	case gen.ElCallout:
		d.callout(&bl, c)
	case gen.ElFacts:
		bl.Facts = d.facts(c.Rows)
	}
	return bl
}

// targets are what refs name, false when one names nothing of the run.
func (d drawer) targets(refs ...string) ([]gen.Target, bool) {
	var out []gen.Target
	for _, r := range refs {
		ts, ok := d.f.Find(r)
		if !ok {
			return nil, false
		}
		out = append(out, ts...)
	}
	return out, true
}

func (d drawer) section(bl *Block, c gen.Component) {
	refs := c.Refs
	if c.Ref != "" {
		refs = []string{c.Ref}
	}
	if len(refs) == 0 {
		return
	}
	ts, ok := d.targets(refs...)
	if !ok {
		bl.Missing, bl.Words = true, gen.NotInRun
		return
	}
	d.state(bl, ts, len(refs) > 1)
	if len(ts) == 1 {
		t := ts[0]
		bl.Links = links(t.Loop())
		if bl.Icon == "" && t.Index < 0 {
			bl.Icon = mini(t.Node.D.Kind, 18)
		}
		if bl.Label == "" {
			bl.Label = t.Key()
		}
		bl.OpNote = noteOf(t.Node)
	}
}

// state puts the joint state of ts on bl: how many finished of them when
// summed, else of what the one holds, the time they took, and the step
// under them that is live now.
func (d drawer) state(bl *Block, ts []gen.Target, summed bool) {
	var states []string
	var from, to *time.Time
	running := false
	for _, t := range ts {
		st := t.State()
		states = append(states, st)
		s, e := t.Span()
		if s != nil && (from == nil || s.Before(*from)) {
			from = s
		}
		if e != nil && (to == nil || e.After(*to)) {
			to = e
		}
		running = running || progress.Live(st)
	}
	bl.State = gen.Joint(states)
	bl.Words = jointWords(bl.State)
	switch {
	case summed || len(ts) > 1:
		done := 0
		for _, st := range states {
			if gen.Done(st) {
				done++
			}
		}
		bl.Count = fmt.Sprintf("%d of %d", done, len(ts))
	default:
		if k, n := ts[0].Count(); n > 0 {
			bl.Count = fmt.Sprintf("%d of %d", k, n)
		}
	}
	bl.Time = d.took(from, to, running)
	if l := d.f.Live(ts); l != nil {
		row := d.leafRow(*l)
		bl.Live = &row
	}
}

// took is the time from from to to, or, while it runs, to now in whole
// minutes, so the outline is not drawn again every second: the live cards
// count the seconds.
func (d drawer) took(from, to *time.Time, running bool) string {
	if from == nil {
		return ""
	}
	if to == nil || running {
		return "for " + inWords(d.b.now.Sub(*from))
	}
	return spanWords(to.Sub(*from))
}

func jointWords(st string) string {
	if st == gen.Partly {
		return "partly done"
	}
	return stateWords[st]
}

func (d drawer) leafRow(l progress.Leaf) SinceRow {
	n := l.Node
	name := n.Name
	if len(l.Chain) > 0 {
		name = crumb(append(slices.Clone(l.Chain), progress.Link{Node: n}))
	}
	return SinceRow{Shape: mini(n.D.Kind, 16), Name: name, State: n.St, Words: nodeWords(n), Links: links(n.Loop)}
}

func (d drawer) steps(bl *Block, c gen.Component) {
	fr, _, ok := d.f.Frame(c.Of)
	if !ok {
		bl.Missing, bl.Words = true, gen.NotInRun
		return
	}
	var nodes []*progress.Node
	for _, n := range fr.Nodes {
		if len(c.Only) == 0 || slices.Contains(c.Only, n.Name) {
			nodes = append(nodes, n)
		}
	}
	placed := map[*progress.Node]bool{}
	for _, p := range c.Phases {
		var in []*progress.Node
		for _, n := range nodes {
			if slices.Contains(p.Refs, n.Name) {
				in = append(in, n)
				placed[n] = true
			}
		}
		bl.Phases = append(bl.Phases, d.phase(p, in))
	}
	for _, n := range nodes {
		if !placed[n] {
			bl.Rows = append(bl.Rows, d.nodeRow(n))
		}
	}
	states := make([]string, len(nodes))
	for i, n := range nodes {
		states[i] = n.St
	}
	bl.State = gen.Joint(states)
	bl.Words = jointWords(bl.State)
}

func (d drawer) phase(p gen.Phase, nodes []*progress.Node) PhaseRow {
	row := PhaseRow{Label: p.Label}
	if p.Icon != "" {
		row.Icon = mini(p.Icon, 16)
	}
	var ts []gen.Target
	for _, n := range nodes {
		row.Rows = append(row.Rows, d.nodeRow(n))
		ts = append(ts, gen.Target{Node: n, Index: -1})
	}
	var bl Block
	if len(ts) > 0 {
		d.state(&bl, ts, true)
	}
	row.State, row.Words, row.Count, row.Time = bl.State, bl.Words, bl.Count, bl.Time
	if bl.Live != nil {
		row.Live = bl.Live.Name + " " + bl.Live.Words
	}
	return row
}

func (d drawer) nodeRow(n *progress.Node) GenRow {
	t := gen.Target{Node: n, Index: -1}
	s, e := t.Span()
	r := GenRow{Shape: mini(n.D.Kind, 16), Name: n.Name, State: n.St, Words: nodeWords(n), Time: d.took(s, e, progress.Live(n.St)), Links: links(n.Loop)}
	if k, of := t.Count(); of > 0 {
		r.Sub = fmt.Sprintf("%d of %d", k, of)
	}
	return r
}

// items draws the items of a for_each step: a row each up to
// mostItemRows, else those that ask or failed first, then those running,
// then a count of the rest.
func (d drawer) items(bl *Block, c gen.Component) {
	ts, ok := d.f.Find(c.Ref)
	if !ok || len(ts) == 0 {
		bl.Missing, bl.Words = true, gen.NotInRun
		return
	}
	n := ts[0].Node
	bl.Bar = c.Show == gen.ShowBar
	bl.Label = n.Name
	if bl.Icon == "" {
		bl.Icon = mini(n.D.Kind, 18)
	}
	d.state(bl, ts[:1], false)
	bl.Links = links(n.Loop)
	if n.Hatch {
		bl.More = "The list is not known yet."
		return
	}
	shown := slices.Clone(n.Items)
	if len(shown) > mostItemRows {
		slices.SortStableFunc(shown, func(a, b *progress.Item) int { return gen.ItemRank(a.St) - gen.ItemRank(b.St) })
		shown = slices.DeleteFunc(shown, func(it *progress.Item) bool { return gen.ItemRank(it.St) > 1 })
		shown = shown[:min(len(shown), mostItemRows)]
		rest := len(n.Items) - len(shown)
		passed := 0
		for _, it := range n.Items {
			if it.St == progress.Passed && !slices.Contains(shown, it) {
				passed++
			}
		}
		bl.More = fmt.Sprintf("and %d more items: %d passed", rest, passed)
	}
	label := c.Label
	if label == "" {
		label = "{label}"
	}
	for _, it := range shown {
		t := gen.Target{Node: n, Item: it, Index: it.Index}
		s, e := t.Span()
		row := GenRow{Name: patternOf(label, it.Label, it.Index+1, itemFields(it.Raw)), State: it.St, Words: itemWords(it), Time: d.took(s, e, progress.Live(it.St)), Links: links(it.Loop)}
		if k, of := t.Count(); of > 0 {
			row.Sub = fmt.Sprintf("%d of %d", k, of)
		}
		for _, p := range c.Phases {
			row.Phases = append(row.Phases, d.dot(p, it))
		}
		bl.Rows = append(bl.Rows, row)
	}
}

// dot is the state of the phase p in the item it.
func (d drawer) dot(p gen.Phase, it *progress.Item) PhaseDot {
	var states []string
	if it.Frame != nil {
		for _, n := range it.Frame.Nodes {
			if slices.Contains(p.Refs, n.Name) {
				states = append(states, n.St)
			}
		}
	}
	st := gen.Joint(states)
	return PhaseDot{Label: p.Label, State: st, Words: jointWords(st)}
}

var holes = regexp.MustCompile(`\{(label|n|item\.[A-Za-z0-9_-]+)\}`)

// patternOf fills the pattern s: {label} with label, {n} with n and
// {item.<field>} with that field of the item's value.
func patternOf(s, label string, n int, item map[string]any) string {
	out := holes.ReplaceAllStringFunc(s, func(h string) string {
		switch h = h[1 : len(h)-1]; {
		case h == "label":
			return label
		case h == "n":
			if n == 0 {
				return ""
			}
			return strconv.Itoa(n)
		}
		v, ok := item[strings.TrimPrefix(h, "item.")]
		if !ok {
			return ""
		}
		if s, ok := v.(string); ok {
			return text.Clip(s, 60)
		}
		b, _ := json.Marshal(v)
		return text.Clip(string(b), 60)
	})
	return strings.Join(strings.Fields(out), " ")
}

func itemFields(raw string) map[string]any {
	var m map[string]any
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	return m
}

// rounds draws a row per round of a step that can send the run back: its
// state, its time and the steps that ran in it.
func (d drawer) rounds(bl *Block, c gen.Component) {
	ts, ok := d.f.Find(c.Ref)
	if !ok || len(ts) == 0 {
		bl.Missing, bl.Words = true, gen.NotInRun
		return
	}
	t := ts[0]
	bl.Label = t.Node.Name
	bl.Icon = mini(t.Node.D.Kind, 18)
	bl.Links = links(t.Node.Loop)
	label := c.Label
	if label == "" || !strings.Contains(label, "{n}") {
		label = "round {n}"
	}
	for k := 1; k <= t.Rounds(); k++ {
		r := gen.Target{Node: t.Node, Index: -1, Round: k, In: t.In}
		st := r.State()
		s, e := r.Span()
		var ran []string
		for _, n := range r.Ran() {
			ran = append(ran, n.Name)
		}
		bl.Rows = append(bl.Rows, GenRow{Name: patternOf(label, "", k, nil), State: st, Words: stateWords[st], Time: d.took(s, e, progress.Live(st)), Sub: strings.Join(ran, " · ")})
	}
	if t.Rounds() > 0 {
		bl.Count = plural(t.Rounds(), "round", "rounds")
	}
	bl.State = t.Node.St
	bl.Words = nodeWords(t.Node)
}

func (d drawer) callout(bl *Block, c gen.Component) {
	if bl.Kind == "" {
		bl.Kind = "info"
	}
	switch {
	case c.Ref == "":
	case strings.HasPrefix(c.Ref, gen.RefRequest):
		if r := d.b.run.Request(strings.TrimPrefix(c.Ref, gen.RefRequest)); r != nil && !d.b.Over {
			bl.Request = asking(r)
		}
	default:
		ts, ok := d.f.Find(c.Ref)
		if !ok {
			bl.Missing, bl.Words = true, gen.NotInRun
			return
		}
		d.state(bl, ts, false)
		if len(ts) == 1 {
			bl.Links = links(ts[0].Loop())
			bl.OpNote = noteOf(ts[0].Node)
		}
	}
}

// facts are the rows' values, as the run holds them now.
func (d drawer) facts(rows []gen.Fact) []GenFact {
	out := make([]GenFact, 0, len(rows))
	for _, r := range rows {
		f := GenFact{Label: r.Label}
		v, ok := d.value(r.Ref)
		switch s, isText := v.(string); {
		case !ok:
			f.Value = "not set yet"
		case isText:
			f.Value = text.Clip(text.OneLine(s), 200)
			if web(s) {
				f.Href = s
			}
		default:
			b, _ := json.Marshal(v)
			f.Value = text.Clip(string(b), 200)
		}
		out = append(out, f)
	}
	return out
}

// web says s is a web address and nothing else.
func web(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && !strings.ContainsAny(s, " \t\n")
}

// value is what ref names: an input's, an output's or a state entry's
// value, or a step's state in words.
func (d drawer) value(ref string) (any, bool) {
	run := d.b.run
	switch {
	case strings.HasPrefix(ref, gen.RefInput):
		v, ok := run.Inputs[""][strings.TrimPrefix(ref, gen.RefInput)]
		return v, ok
	case strings.HasPrefix(ref, gen.RefOutput):
		name := strings.TrimPrefix(ref, gen.RefOutput)
		if step, out, ok := gen.StepOutput(name); ok {
			if s := run.Step(step); s != nil {
				v, ok := s.Outputs[out]
				return v, ok
			}
			return nil, false
		}
		v, ok := run.Outputs[name]
		return v, ok
	case strings.HasPrefix(ref, gen.RefState):
		st := run.RunState("")
		if st == nil {
			return nil, false
		}
		v, ok := st.Values[strings.TrimPrefix(ref, gen.RefState)]
		return v, ok
	}
	ts, ok := d.f.Find(ref)
	if !ok || len(ts) == 0 {
		return nil, false
	}
	states := make([]string, len(ts))
	for i, t := range ts {
		states[i] = t.State()
	}
	return jointWords(gen.Joint(states)), true
}

func links(loop string) *Links {
	if loop == "" {
		return nil
	}
	q := url.QueryEscape(loop)
	return &Links{Simple: "simple?pin=" + q}
}

// noteOf is the latest note on the step of n, nil when it has none.
func noteOf(n *progress.Node) *OpNote {
	if n.S == nil || strings.TrimSpace(n.S.Note) == "" {
		return nil
	}
	by := byOperator
	if n.S.NotePlain {
		by = byRule
	}
	return &OpNote{Text: text.Clip(firstPlain(n.S.Note), 200), By: by}
}

// reported renders a report's Markdown: raw HTML as text, and a link as
// its words alone.
var reported = lrinfo.MD{Prefix: "r-", Demote: 3, Breaks: true, ShowHTML: true, Link: func(string, bool) (string, bool) { return "", false }}

func reportMD(s string) template.HTML {
	h, _ := reported.HTML(s)
	return template.HTML(h)
}
