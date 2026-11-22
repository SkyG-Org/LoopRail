package render

import (
	"fmt"
	"slices"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

// flow holds the steps and links that the Line draws.
type flow struct{ Nodes []*gnode }

type gnode struct {
	*card
	Note            string
	Layer           int
	Needs           []string
	Fail, FailLabel string
	Flow            *flow
}

func layout(steps []*spec.Step, nodes []*gnode) *flow {
	byName := make(map[string]*gnode, len(nodes))
	layers := byLayer(steps)
	for i, step := range steps {
		nodes[i].Layer = layers[i]
		byName[step.Name] = nodes[i]
	}
	for i, step := range steps {
		n := nodes[i]
		for _, name := range step.Needs {
			if dep := byName[name]; dep != nil {
				n.Needs = append(n.Needs, dep.ID)
			}
		}
		if target := byName[step.OnFail]; target != nil {
			n.Fail, n.FailLabel = target.ID, "on_fail"
			if step.MaxLoops != nil {
				n.FailLabel = fmt.Sprintf("on_fail x%d", *step.MaxLoops)
			}
		}
	}
	return &flow{Nodes: nodes}
}

// byLayer puts each step one layer after every step it needs. The loader
// has already refused a cycle, so the walk settles.
func byLayer(steps []*spec.Step) []int {
	byName := make(map[string]*spec.Step, len(steps))
	for _, s := range steps {
		byName[s.Name] = s
	}
	layer := map[string]int{}
	var of func(s *spec.Step, path map[string]bool) int
	of = func(s *spec.Step, path map[string]bool) int {
		if l, ok := layer[s.Name]; ok {
			return l
		}
		if path[s.Name] {
			return 0
		}
		path[s.Name] = true
		l := 0
		for _, name := range s.Needs {
			if up := byName[name]; up != nil {
				l = max(l, of(up, path)+1)
			}
		}
		layer[s.Name] = l
		return l
	}
	out := make([]int, len(steps))
	for i, s := range steps {
		out[i] = of(s, map[string]bool{})
	}
	return out
}

// inOrder walks dependency layers in execution order. Within a layer,
// keep branches beside the steps they follow, with file order breaking ties.
func inOrder(nodes []*gnode) []*gnode {
	ordered := slices.Clone(nodes)
	slices.SortStableFunc(ordered, func(a, b *gnode) int { return a.Layer - b.Layer })
	positions := make(map[string]int, len(nodes))
	for start := 0; start < len(ordered); {
		end := start + 1
		for end < len(ordered) && ordered[end].Layer == ordered[start].Layer {
			end++
		}
		rank := func(n *gnode) int {
			sum := 0
			for _, id := range n.Needs {
				sum += positions[id]
			}
			return sum / max(1, len(n.Needs))
		}
		group := ordered[start:end]
		slices.SortStableFunc(group, func(a, b *gnode) int { return rank(a) - rank(b) })
		for i, n := range group {
			positions[n.ID] = i
		}
		start = end
	}
	return ordered
}
