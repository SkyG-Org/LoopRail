package gen

import (
	"maps"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// DefaultScene is the scene the page draws by rule, before the operator's
// first scene and while its scene is behind. It reads the run's steps,
// their needs and kinds, their for_each and their nested looprails only:
//
//   - the frame is the deepest part of the run that holds most of its live
//     steps, or, on the way down to it, the for_each looprail step the
//     pieces are under;
//   - the pieces are the deepest for_each step on that way, and the lanes
//     the for_each step above it on that way, if any;
//   - the places are the steps a piece moves through, a stage ending at
//     each gate and each human step.
func DefaultScene(snap *progress.Snapshot) *Scene {
	sh := shapeOf(snap.Run)
	var live []string
	for _, l := range snap.Tree.Leaves {
		if Live(l.Node.St) {
			live = append(live, l.Node.D.Step)
		}
	}
	// The way down: each looprail step that holds most of the live steps.
	var way []string
	key := ""
	for {
		counts := map[string]int{}
		for _, k := range live {
			if k == key || !under(k, key) {
				continue
			}
			rest := strings.TrimPrefix(k, key+"/")
			if key == "" {
				rest = k
			}
			first, _, deeper := strings.Cut(rest, "/")
			if deeper {
				counts[join(key, first)]++
			}
		}
		next := ""
		for _, child := range slices.Sorted(maps.Keys(counts)) {
			if 2*counts[child] > len(live) {
				next = child
			}
		}
		if next == "" {
			break
		}
		way = append(way, next)
		key = next
	}
	var eachs []string
	for _, k := range way {
		if sh.designs[k].ForEach != "" {
			eachs = append(eachs, k)
		}
	}
	s := &Scene{}
	switch n := len(eachs); {
	case n >= 2:
		s.Frame = eachs[n-2]
		s.Lanes = &Group{Of: eachs[n-2]}
		s.Pieces = &Group{Of: eachs[n-1]}
	case n == 1:
		s.Frame = eachs[0]
		s.Pieces = &Group{Of: eachs[0]}
	default:
		s.Frame = key
		// One step with for_each that runs no looprail, which every live
		// step of the frame is: its items are the pieces.
		steps := slices.Compact(slices.Sorted(slices.Values(slices.DeleteFunc(slices.Clone(live), func(k string) bool { return !under(k, key) }))))
		if len(steps) == 1 {
			if d := sh.designs[steps[0]]; d.ForEach != "" && d.Kind != spec.KindLooprail {
				s.Pieces = &Group{Of: steps[0]}
			}
		}
	}
	s.Places = rulePlaces(sh, s)
	return s
}

// rulePlaces are the places of a scene by rule: the steps of the looprail a
// piece moves through, in the run's order, a stage ending at each gate and
// each human step, at most MaxPlaces, the closest stages merged.
func rulePlaces(sh *shape, s *Scene) []Place {
	home := s.PieceKey()
	if d := sh.designs[home]; s.Pieces != nil && d.Kind != spec.KindLooprail {
		return []Place{{Label: d.Step[strings.LastIndex(d.Step, "/")+1:], Refs: []string{home}}}
	}
	var groups [][]string
	var cur []string
	for _, name := range sh.kids[home] {
		k := join(home, name)
		cur = append(cur, k)
		if d := sh.designs[k]; strings.HasSuffix(d.Kind, "gate") || d.Kind == spec.KindHuman {
			groups = append(groups, cur)
			cur = nil
		}
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}
	for len(groups) > MaxPlaces {
		best := 0
		for i := range len(groups) - 1 {
			if len(groups[i])+len(groups[i+1]) < len(groups[best])+len(groups[best+1]) {
				best = i
			}
		}
		groups[best] = append(groups[best], groups[best+1]...)
		groups = slices.Delete(groups, best+1, best+2)
	}
	out := make([]Place, 0, len(groups))
	for _, g := range groups {
		name := func(k string) string { return k[strings.LastIndex(k, "/")+1:] }
		label := name(g[0])
		if len(g) > 1 {
			label += " … " + name(g[len(g)-1])
		}
		out = append(out, Place{Label: label, Refs: g})
	}
	return out
}
