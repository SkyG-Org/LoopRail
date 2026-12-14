package gen

import (
	"slices"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
)

// cover is what a report's references cover: each step they name, with
// every part under it, and each item.
type cover struct {
	nodes map[*progress.Node]bool
	items map[*progress.Item]bool
}

// coverOf is what the components of body cover in the run f reads.
func (f *Finder) coverOf(body []Component) cover {
	c := cover{nodes: map[*progress.Node]bool{}, items: map[*progress.Item]bool{}}
	var walk func([]Component)
	mark := func(ref string) {
		ts, _ := f.Find(ref)
		for _, t := range ts {
			switch {
			case t.Index >= 0 && t.Item != nil:
				c.items[t.Item] = true
			case t.Index < 0:
				c.nodes[t.Node] = true
			}
		}
	}
	walk = func(list []Component) {
		for _, comp := range list {
			if comp.Missing {
				continue
			}
			switch comp.El {
			case ElSection:
				mark(comp.Ref)
				for _, r := range comp.Refs {
					mark(r)
				}
				walk(comp.Body)
			case ElSteps:
				if fr, _, ok := f.Frame(comp.Of); ok {
					for _, n := range fr.Nodes {
						if len(comp.Only) == 0 || slices.Contains(comp.Only, n.Name) {
							c.nodes[n] = true
						}
					}
				}
			case ElItems, ElRounds, ElCallout:
				mark(comp.Ref)
			case ElFacts:
				for _, row := range comp.Rows {
					mark(row.Ref)
				}
			}
		}
	}
	walk(body)
	return c
}

// Uncovered are the components the page draws by rule for each part of the
// run that no reference of body covers, as it stands now: the run's steps
// it leaves out, in a row; each for_each step with two items or more as
// its items; and each step that sent the run back as its rounds. With an
// empty body it is the whole run, which is the outline before the first
// report.
func (f *Finder) Uncovered(body []Component) []Component {
	c := f.coverOf(body)
	var row []string
	var more []Component
	var walk func(fr *progress.Frame, root, held bool)
	walk = func(fr *progress.Frame, root, held bool) {
		for _, n := range fr.Nodes {
			in := held || c.nodes[n]
			if root && !in {
				row = append(row, n.Name)
			}
			if !in && SendsBack(n) && n.Rej > 0 {
				more = append(more, Component{El: ElRounds, Ref: n.Key})
			}
			if len(n.Items) > 1 {
				all := true
				for _, it := range n.Items {
					all = all && c.items[it]
				}
				if !in && !all {
					more = append(more, Component{El: ElItems, Ref: n.Key})
				}
				for _, it := range n.Items {
					if it.Frame != nil {
						walk(it.Frame, false, in || c.items[it])
					}
				}
				continue
			}
			if n.Frame != nil {
				walk(n.Frame, false, in)
			}
		}
	}
	walk(f.snap.Root, true, false)
	var out []Component
	if len(row) > 0 {
		out = append(out, Component{El: ElSteps, Only: row})
	}
	return append(out, more...)
}
