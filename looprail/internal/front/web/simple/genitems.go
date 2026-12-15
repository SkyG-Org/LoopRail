package simple

import (
	"fmt"
	"html/template"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/gen"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
)

// ItemFlow is the items lens: for one for_each step, a column per step
// each item runs, between not started and done, the count in each, a cell
// per item in the column of its live step; the failed and asking items in
// a row on top with their stickers, how many items reached each column,
// and one line per gate with how many items it sent back. Empty says the
// run has no step that runs per item.
type ItemFlow struct {
	Name    string
	Top     []ItemCell
	Columns []ItemColumn
	Gates   []string
	Both    bool
	Empty   string
}

// ItemColumn is one column of the item flow: its step or state, the items
// in it now and how many reached it, as a share of all.
type ItemColumn struct {
	Label   string
	Shape   template.HTML
	Count   int
	Reached template.CSS
	Cells   []ItemCell
	// Bar is drawn in place of the cells past mostCellsCol: the count, with
	// the failed and asking cells still drawn.
	Bar bool
}

// ItemCell is one item: Again marks one on round 2 or later.
type ItemCell struct {
	Class, Title, Href, Label string
	Again                     bool
	Marks                     []Sticker
	urgent                    bool
}

// itemFlow is the items lens, of the for_each step the report's focus
// names, or else of the one with the most live items, or else the first.
func (d *genDraw) itemFlow() *ItemFlow {
	b := d.b
	var n *progress.Node
	if d.posted && d.rep.Focus != "" {
		if ts, ok := d.f.Find(d.rep.Focus); ok {
			for _, t := range ts {
				for _, k := range append(t.Chain, progress.Link{Node: t.Node}) {
					if len(k.Node.Items) > 1 && n == nil {
						n = k.Node
					}
				}
			}
		}
	}
	if n == nil {
		n = busiestEach(b.root)
	}
	if n == nil {
		progress.Each(b.root, func(x *progress.Node) {
			if n == nil && len(x.Items) > 1 {
				n = x
			}
		})
	}
	if n == nil {
		return &ItemFlow{Empty: "No step of this run runs per item yet."}
	}
	fl := &ItemFlow{Name: d.names.of(n, nil, n.Name)}
	var steps []*progress.Node
	for _, it := range n.Items {
		if it.Frame != nil {
			steps = it.Frame.Nodes
			break
		}
	}
	cols := []ItemColumn{{Label: "not started"}}
	if len(steps) == 0 {
		cols = append(cols, ItemColumn{Label: "running"})
	}
	for _, s := range steps {
		cols = append(cols, ItemColumn{Label: d.names.of(s, nil, s.Name), Shape: mini(s.D.Kind, 16)})
	}
	cols = append(cols, ItemColumn{Label: "done"})
	last := len(cols) - 1
	reached := make([]int, len(cols))
	sent := map[string]int{}
	for _, it := range n.Items {
		c := ItemCell{urgent: urgent(it.St), Class: segClass(it.St), Title: d.names.of(n, it, it.Name) + " · " + stateWords[it.St], Label: tileLabel(it.Label), Marks: d.marks.item(it)}
		if l := links(it.Loop); l != nil {
			c.Href = l.Simple
		}
		var in []int
		if it.Frame != nil {
			for i, x := range it.Frame.Nodes {
				if x.S != nil && x.S.Loops > 1 {
					c.Again = true
				}
				if x.S != nil && i+1 < last {
					reached[i+1]++
				}
				if (progress.Live(x.St) || x.St == progress.Stopped) && i+1 < last {
					in = append(in, i+1)
				}
				if gen.SendsBack(x) && x.Rej > 0 {
					sent[x.Name]++
				}
			}
		}
		switch {
		case gen.Done(it.St):
			in = []int{last}
			reached[last]++
		case len(steps) == 0 && (progress.Live(it.St) || it.St == progress.Stopped):
			in = []int{1}
			reached[1]++
		case len(in) == 0:
			in = []int{0}
		}
		reached[0]++
		if len(in) > 1 {
			fl.Both = true
		}
		if urgent(it.St) {
			fl.Top = append(fl.Top, c)
		}
		for _, k := range in {
			cols[k].Count++
			cols[k].Cells = append(cols[k].Cells, c)
		}
	}
	for i := range cols {
		if len(n.Items) > 0 {
			cols[i].Reached = template.CSS(fmt.Sprintf("width:%d%%", reached[i]*100/len(n.Items)))
		}
		if len(cols[i].Cells) > mostCellsCol {
			cols[i].Bar = true
			var keep []ItemCell
			for _, c := range cols[i].Cells {
				if c.urgent {
					keep = append(keep, c)
				}
			}
			cols[i].Cells = keep
		}
	}
	fl.Columns = cols
	for _, s := range steps {
		if gen.SendsBack(s) {
			fl.Gates = append(fl.Gates, d.names.of(s, nil, s.Name)+" sent back "+plural(sent[s.Name], "item", "items"))
		}
	}
	return fl
}

// urgent says an item or a step asks a person or failed: the views draw it
// whatever they fold.
func urgent(st string) bool {
	return st == progress.Asking || st == progress.Failed || st == progress.Stopped
}
