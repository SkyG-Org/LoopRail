package simple

import (
	"fmt"
	"html/template"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Spend is the time lens: a row per step of the run on one clock, with one
// level of rows under the live looprail step, each bar from when it
// started to when it ended or now, the time it waited for a person and
// its rounds from the second on hatched; beside them, the busy time summed
// over its items and its tokens, each column on a scale of its own. Tokens
// is false when no step used a model. Items never get rows.
type Spend struct {
	Rows   []SpendRow
	Tokens bool
	Span   string
	Now    template.CSS
	Empty  string
}

// SpendRow is one step on the clock.
type SpendRow struct {
	Name, State, Words string
	Shape              template.HTML
	Under              bool
	Bar, Wait, Again   template.CSS
	Busy, BusyText     string
	Tok, TokText       string
	BusyW, TokW        template.CSS
	Marks              []Sticker
}

// spendStep is how far the time lens's clock moves at a time.
const spendStep = 15 * time.Second

// spend is the time lens.
func (d *genDraw) spend() *Spend {
	b := d.b
	sp := &Spend{}
	if b.start.IsZero() {
		sp.Empty = "The run has not started."
		return sp
	}
	// The clock moves in steps of spendStep, so the lens is not drawn again
	// with every event.
	end := b.start.Add(b.elapsed)
	if !b.ended && !b.Over {
		end = b.start.Add((b.elapsed/spendStep + 1) * spendStep)
	}
	total := end.Sub(b.start)
	if total <= 0 {
		total = time.Second
	}
	sp.Span = spanWords(total)
	if !b.ended && !b.Over {
		sp.Now = template.CSS(fmt.Sprintf("left:%.2f%%", float64(b.elapsed/spendStep*spendStep)/float64(total)*100))
	}
	pos := func(t time.Time) float64 {
		return min(max(float64(t.Sub(b.start))/float64(total)*100, 0), 100)
	}
	css := func(from, to time.Time) template.CSS {
		l := pos(from)
		return template.CSS(fmt.Sprintf("left:%.2f%%;width:%.2f%%", l, max(pos(to)-l, 0.4)))
	}
	var under *progress.Frame
	var at *progress.Node
	if f := b.focus; f != nil && len(f.Chain) > 0 {
		k := f.Chain[0]
		at = k.Node
		if k.Item != nil && k.Item.Frame != nil {
			under = k.Item.Frame
		} else {
			under = k.Node.Frame
		}
	}
	type sums struct {
		busy time.Duration
		tok  int
	}
	var all []sums
	add := func(n *progress.Node, isUnder bool) {
		row := SpendRow{Name: d.names.of(n, nil, n.Name), State: n.St, Words: stateWords[n.St], Shape: mini(n.D.Kind, 16), Under: isUnder, Marks: d.marks.node(n)}
		if n.S != nil && n.S.Started != nil {
			to := end
			if n.S.Finished != nil && !progress.Live(n.St) {
				to = *n.S.Finished
			}
			row.Bar = css(*n.S.Started, to)
			if len(n.S.Rounds) > 1 && n.S.Rounds[1].Started != nil {
				row.Again = css(*n.S.Rounds[1].Started, to)
			}
			if r := requestOf(n, nil); r != nil && !b.Over {
				if from := b.waits.OpenSince(r.ID, r.Step); !from.IsZero() {
					row.Wait = css(from, end)
				}
			}
		}
		busy, tok := d.busy(n, end)
		all = append(all, sums{busy, tok})
		row.BusyText = spanWords(busy)
		if tok > 0 {
			row.TokText = count(tok)
			sp.Tokens = true
		}
		sp.Rows = append(sp.Rows, row)
	}
	for _, n := range b.root.Nodes {
		add(n, false)
		if n == at && under != nil {
			for _, x := range under.Nodes {
				add(x, true)
			}
		}
	}
	var most sums
	for _, s := range all {
		most.busy = max(most.busy, s.busy)
		most.tok = max(most.tok, s.tok)
	}
	for i, s := range all {
		if most.busy > 0 {
			sp.Rows[i].BusyW = template.CSS(fmt.Sprintf("width:%d%%", int(s.busy*100/most.busy)))
		}
		if most.tok > 0 {
			sp.Rows[i].TokW = template.CSS(fmt.Sprintf("width:%d%%", s.tok*100/most.tok))
		}
	}
	return sp
}

// busy is the time the steps that run no looprail under n worked, summed
// over every item, to now while one runs, and the tokens they spent.
func (d *genDraw) busy(n *progress.Node, now time.Time) (time.Duration, int) {
	var busy time.Duration
	tok := 0
	span := func(from, to *time.Time) {
		if from == nil {
			return
		}
		end := now
		if to != nil {
			end = *to
		}
		if end.After(*from) {
			busy += end.Sub(*from)
		}
	}
	var walk func(x *progress.Node)
	walk = func(x *progress.Node) {
		switch {
		case len(x.Items) > 1:
			for _, it := range x.Items {
				if it.Frame != nil {
					for _, y := range it.Frame.Nodes {
						walk(y)
					}
					continue
				}
				if it.It != nil {
					span(it.It.Started, it.It.Finished)
					if t := it.It.Tokens; t != nil {
						tok += t.In + t.Out
					}
				}
			}
		case x.Frame != nil:
			for _, y := range x.Frame.Nodes {
				walk(y)
			}
		case x.D.Kind != spec.KindLooprail && x.S != nil:
			fin := x.S.Finished
			if progress.Live(x.St) {
				fin = nil
			}
			span(x.S.Started, fin)
			if t := x.S.Tokens; t != nil {
				tok += t.In + t.Out
			}
		}
	}
	walk(n)
	return busy, tok
}
