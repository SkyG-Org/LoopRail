package gen

import (
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Scene is the picture the Gen view draws of what the run does now: the
// part of the run it is inside (Frame), the things worked on inside it
// (Pieces), an outer for_each that groups them in rows (Lanes), and the
// few stages a piece moves through (Places). The page puts every live
// value on it: where each piece is, its state, clock, round and count.
type Scene struct {
	// Frame is a ref of a looprail step, at any depth, or of one item of
	// one; empty for the whole run.
	Frame string `json:"frame,omitempty"`
	// Lanes is a for_each step that groups the pieces, one row per item;
	// nil for one row.
	Lanes *Group `json:"lanes,omitempty"`
	// Pieces is the for_each step whose items move through the places; nil
	// for one piece, the frame itself.
	Pieces *Group `json:"pieces,omitempty"`
	// Places are the stages, in the run's order.
	Places []Place `json:"places"`
}

// Group is the for_each step of lanes or pieces: Of, its design key, as
// outer/inner; Noun, what one item is, as the page counts them; Label, a
// path into an item's own value, as $.name, that names it, the item's
// label when empty.
type Group struct {
	Of    string `json:"of"`
	Noun  string `json:"noun,omitempty"`
	Label string `json:"label,omitempty"`
}

// Place is one stage of a scene: a group of steps, by their design keys,
// with the operator's label and icon, and one live fact it shows.
type Place struct {
	Label string   `json:"label"`
	Icon  string   `json:"icon,omitempty"`
	Refs  []string `json:"refs"`
	Show  *Show    `json:"show,omitempty"`
}

// Show is the one live fact a place draws: the live step's last line, the
// round of its loop, or the value of an output or a state entry.
type Show struct {
	Last  bool   `json:"last,omitempty"`
	Round bool   `json:"round,omitempty"`
	Value string `json:"value,omitempty"`
	Label string `json:"label,omitempty"`
}

// DesignKey is the design key of the step ref names, its items and round
// left out: outer[1]/inner@2 is outer/inner.
func DesignKey(ref string) string {
	r, ok := parseStep(ref)
	if !ok {
		return ""
	}
	key := ""
	for _, sg := range r.segs {
		key = join(key, sg.name)
	}
	return key
}

// under says the design key k is key or a step under it; every key is
// under the run's, "".
func under(k, key string) bool {
	return key == "" || k == key || strings.HasPrefix(k, key+"/")
}

// FrameKey is the design key of the scene's frame, "" for the run.
func (s *Scene) FrameKey() string { return DesignKey(s.Frame) }

// PieceKey is the design key of the looprail a piece moves through: the
// pieces' step, or the frame for one piece.
func (s *Scene) PieceKey() string {
	if s.Pieces != nil {
		return s.Pieces.Of
	}
	return s.FrameKey()
}

// PlaceOf is the place that holds the step of design key k, -1 for none: a
// step is in a place that names it or a looprail step above it.
func (s *Scene) PlaceOf(k string) int {
	for i, p := range s.Places {
		for _, r := range p.Refs {
			if k == r || strings.HasPrefix(k, r+"/") {
				return i
			}
		}
	}
	return -1
}

// InFrame says the step named key in the events, as outer[1]/inner, runs
// inside the scene's frame: under its looprail step, and in its item when
// the frame names one.
func (s *Scene) InFrame(key string) bool {
	if s.Frame == "" {
		return true
	}
	f, ok := parseStep(s.Frame)
	r, ok2 := parseStep(key)
	if !ok || !ok2 || len(r.segs) <= len(f.segs) {
		return false
	}
	for i, sg := range f.segs {
		if r.segs[i].name != sg.name || sg.item >= 0 && r.segs[i].item != sg.item {
			return false
		}
	}
	return true
}

// Shows says the scene draws the step named key in the events: it runs
// inside the frame, in a place.
func (s *Scene) Shows(key string) bool {
	return s.InFrame(key) && s.PlaceOf(DesignKey(key)) >= 0
}

// Live says a step or a piece in the state st is one a scene draws: it
// runs, asks, waits or failed.
func Live(st string) bool {
	return progress.Live(st) || st == progress.Stopped || st == progress.Open
}

// OffPicture are the live steps of the run the scene does not draw: each
// runs, asks, waits or failed outside its frame or in no place.
func (s *Scene) OffPicture(snap *progress.Snapshot) []progress.Leaf {
	var out []progress.Leaf
	for _, l := range snap.Tree.Leaves {
		if Live(l.Node.St) && !s.Shows(l.Node.Key) {
			out = append(out, l)
		}
	}
	return out
}

// Behind says more than half of the run's live steps are off the scene's
// picture, so the page draws its scene by rule.
func (s *Scene) Behind(snap *progress.Snapshot) bool {
	live := 0
	for _, l := range snap.Tree.Leaves {
		if Live(l.Node.St) {
			live++
		}
	}
	return live > 0 && 2*len(s.OffPicture(snap)) > live
}

// labelPath is a path into an item's own value.
var labelPath = regexp.MustCompile(`^\$(\.[A-Za-z0-9_-]+|\[\d+\])*$`)

// scene checks the scene of a report: nil when it has none, or nothing of
// it is kept.
func (c *checker) scene(raw json.RawMessage) *Scene {
	if raw == nil || string(raw) == "null" {
		c.warn("the report has no scene: the page draws one by rule. A scene frames the part of the run that works now, its pieces and the few places they move through")
		return nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		c.wrong("scene: an object with frame, lanes, pieces and places")
		return nil
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if !slices.Contains([]string{"frame", "lanes", "pieces", "places"}, k) {
			c.drop("scene.%s: a scene has frame, lanes, pieces and places", k)
		}
	}
	s := &Scene{Frame: c.ref(m["frame"], "scene.frame")}
	if s.Frame != "" {
		if _, ok := c.shape.frameOf(s.Frame); !ok {
			c.wrong("scene.frame: %s is no looprail step of this run, nor an item of one; copy a ref from run.outline, or leave frame out for the whole run", s.Frame)
			s.Frame = ""
		}
	}
	frame := s.FrameKey()
	s.Pieces = c.group(m["pieces"], "scene.pieces", func(key string) string {
		f, _ := parseStep(s.Frame)
		if !under(key, frame) || key == frame && s.Frame != "" && f.segs[len(f.segs)-1].item >= 0 {
			return "is not inside the frame"
		}
		return ""
	})
	s.Lanes = c.group(m["lanes"], "scene.lanes", func(key string) string {
		switch {
		case s.Pieces == nil:
			return "groups no pieces: lanes need pieces"
		case !under(key, frame):
			return "is not inside the frame"
		case !strings.HasPrefix(s.Pieces.Of, key+"/"):
			return "is not above the pieces' step " + s.Pieces.Of
		}
		return ""
	})
	s.Places = c.places(m["places"], s)
	if len(s.Places) == 0 {
		c.drop("scene: no place is kept, so the page draws its scene by rule")
		return nil
	}
	return s
}

// group checks the lanes or the pieces at, whose step bad says what is
// wrong with, if anything.
func (c *checker) group(raw json.RawMessage, at string, bad func(key string) string) *Group {
	if raw == nil || string(raw) == "null" {
		return nil
	}
	var in struct {
		Of    json.RawMessage `json:"of"`
		Noun  json.RawMessage `json:"noun"`
		Label json.RawMessage `json:"label"`
	}
	if json.Unmarshal(raw, &in) != nil {
		c.wrong("%s: an object with of, noun and label", at)
		return nil
	}
	of := c.ref(in.Of, at+".of")
	d, ok := c.shape.design(of)
	key := DesignKey(of)
	switch {
	case of == "":
		c.wrong("%s: it needs of, the ref of a step with for_each", at)
		return nil
	case !ok || strings.Contains(of, "@"):
		c.wrong("%s.of: %s is no step of this run; copy a ref from run.outline", at, of)
		return nil
	case d.ForEach == "":
		c.wrong("%s.of: %s is no step with for_each", at, of)
		return nil
	}
	if why := bad(key); why != "" {
		c.wrong("%s.of: %s %s", at, of, why)
		return nil
	}
	g := &Group{Of: key}
	g.Noun, _ = c.text(in.Noun, at+".noun", MaxNoun)
	g.Noun = strings.Join(strings.Fields(g.Noun), " ")
	if !c.still(g.Noun, at+".noun") {
		g.Noun = ""
	}
	if label, _ := c.text(in.Label, at+".label", MaxPlaceLabel); label != "" {
		if labelPath.MatchString(label) {
			g.Label = label
		} else {
			c.drop("%s.label: %q is no path into an item's value, as $.name; the item's label is used", at, label)
		}
	}
	return g
}

// places checks the places of the scene s, whose frame and pieces are
// checked.
func (c *checker) places(raw json.RawMessage, s *Scene) []Place {
	var list []struct {
		Label json.RawMessage `json:"label"`
		Icon  json.RawMessage `json:"icon"`
		Refs  []string        `json:"refs"`
		Show  json.RawMessage `json:"show"`
	}
	if raw == nil || json.Unmarshal(raw, &list) != nil {
		c.wrong("scene.places: a list of {label, icon, refs, show}")
		return nil
	}
	if len(list) > MaxPlaces {
		c.wrong("scene.places: %d places, %d over the limit of %d: group the steps into fewer stages", len(list), len(list)-MaxPlaces, MaxPlaces)
		list = list[:MaxPlaces]
	}
	home := s.PieceKey()
	homeDesign, _ := c.shape.design(home)
	inside := func(key string) bool {
		if s.Pieces != nil && homeDesign.Kind != spec.KindLooprail {
			return key == home
		}
		return home == "" || strings.HasPrefix(key, home+"/")
	}
	var out []Place
	taken := map[string]int{}
	for i, p := range list {
		at := fmt.Sprintf("scene.places[%d]", i)
		label, ok := c.text(p.Label, at+".label", MaxPlaceLabel)
		label = strings.Join(strings.Fields(label), " ")
		if !ok {
			c.wrong("%s: a place needs a label, in your own words", at)
			continue
		}
		if !c.still(label, at+".label") {
			continue
		}
		if address(label) {
			c.drop("%s.label: it holds a web address", at)
			continue
		}
		pl := Place{Label: label, Icon: c.icon(p.Icon, at+".icon")}
		for _, r := range p.Refs {
			key := DesignKey(strings.TrimSpace(r))
			switch {
			case key == "" || c.shape.designs[key].Step == "":
				c.wrong("%s.refs: %s is no step of this run; copy a ref from run.outline", at, r)
			case !inside(key):
				c.wrong("%s.refs: %s is not a step a piece moves through, inside %s", at, r, cmpOr(home, "the run"))
			case taken[key] > 0:
				c.wrong("%s.refs: %s is in places[%d] already, where it is kept", at, r, taken[key]-1)
			default:
				taken[key] = i + 1
				pl.Refs = append(pl.Refs, key)
			}
		}
		if len(pl.Refs) == 0 {
			c.drop("%s: a place needs a step of the run in refs", at)
			continue
		}
		if step := c.shape.namedBy(label, pl.Refs); step != "" {
			if c.refuse {
				c.refused("%s.label: %q is the name or the description of its step %s: name the stage in your own words", at, label, step)
				continue
			}
			c.drop("%s.label: %q is the name or the description of its step %s; it is kept on this last try, so name the stage in your own words next time", at, label, step)
		}
		pl.Show = c.show(p.Show, at+".show")
		out = append(out, pl)
	}
	if c.oneToOne(out, home) {
		c.wrong("scene.places: they are the steps of %s one to one, which the Simple page draws already: group the steps into a few stages, and leave out what a person need not see", cmpOr(home, "the run"))
	}
	return out
}

// oneToOne says the places are the steps of the looprail of home one to
// one: each place one of its steps, and each of its steps in a place.
func (c *checker) oneToOne(places []Place, home string) bool {
	kids := c.shape.kids[home]
	if len(kids) < 2 || len(places) != len(kids) {
		return false
	}
	for _, p := range places {
		if len(p.Refs) != 1 {
			return false
		}
		parent, name := "", p.Refs[0]
		if i := strings.LastIndex(name, "/"); i >= 0 {
			parent, name = name[:i], name[i+1:]
		}
		if parent != home || !slices.Contains(kids, name) {
			return false
		}
	}
	return true
}

func cmpOr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

// show checks the live fact of a place.
func (c *checker) show(raw json.RawMessage, at string) *Show {
	if raw == nil || string(raw) == "null" {
		return nil
	}
	var in struct {
		Last  bool            `json:"last"`
		Round bool            `json:"round"`
		Value json.RawMessage `json:"value"`
		Label json.RawMessage `json:"label"`
	}
	if json.Unmarshal(raw, &in) != nil {
		c.drop(`%s: one of {"last": true}, {"round": true} or {"value": "<ref>", "label": "..."}`, at)
		return nil
	}
	sh := &Show{Last: in.Last, Round: in.Round}
	if v := c.ref(in.Value, at+".value"); v != "" {
		if !(strings.HasPrefix(v, RefOutput) || strings.HasPrefix(v, RefState)) || !c.shape.has(v) {
			c.drop("%s.value: %s is no output or state entry of this run", at, v)
		} else {
			sh.Value = v
			sh.Label, _ = c.text(in.Label, at+".label", MaxPlaceLabel)
			if !c.still(sh.Label, at+".label") {
				sh.Label = ""
			}
		}
	}
	n := 0
	for _, on := range []bool{sh.Last, sh.Round, sh.Value != ""} {
		if on {
			n++
		}
	}
	switch {
	case n == 0:
		return nil
	case n > 1:
		c.drop("%s: a place shows one fact, so only the first is kept", at)
		switch {
		case sh.Last:
			sh.Round, sh.Value, sh.Label = false, "", ""
		case sh.Round:
			sh.Value, sh.Label = "", ""
		}
	}
	return sh
}

// still says text, at at, holds no count, status, time or round, which the
// page draws live beside it and which would go out of date. When it holds
// one it is wrong: refused while the checker refuses, and else dropped.
func (c *checker) still(text, at string) bool {
	if m := states.FindString(text); m != "" {
		c.wrong("%s: %q says %q, a count or a status: the page draws each live", at, text, m)
		return false
	}
	if m := clocks.FindString(text); m != "" {
		c.wrong("%s: %q says %q, a time or a round: the page draws each live", at, text, m)
		return false
	}
	return true
}

// namedBy is the design key of the step of refs, the place's own steps,
// whose own name or description the label is, empty for none. A step of
// the run in another place, or in none, may share the label.
func (s *shape) namedBy(label string, refs []string) string {
	norm := func(x string) string {
		return strings.ToLower(strings.Trim(strings.Join(strings.Fields(x), " "), " .!?:;"))
	}
	l := norm(label)
	for _, key := range refs {
		d := s.designs[key]
		name := key[strings.LastIndex(key, "/")+1:]
		if l == norm(name) || l == norm(strings.NewReplacer("_", " ", "-", " ").Replace(name)) || d.Description != "" && l == norm(d.Description) {
			return key
		}
	}
	return ""
}
