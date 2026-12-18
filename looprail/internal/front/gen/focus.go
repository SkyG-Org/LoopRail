package gen

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// The shapes of a picture.
const (
	ShapeFact  = "fact"
	ShapeFlow  = "flow"
	ShapeItems = "items"
	ShapeLoop  = "loop"
	ShapeFork  = "fork"
	ShapeScene = "scene"
	// ShapeNone is the shape a report gives focus to clear the picture
	// of the last: the page then draws none.
	ShapeNone = "none"
)

// Shapes are the shapes of a picture, and the fields each needs beside
// shape and why.
var Shapes = map[string][]string{
	ShapeFact:  {"ref", "value", "label"},
	ShapeFlow:  {"places"},
	ShapeItems: {"of", "noun", "each"},
	ShapeLoop:  {"ref", "work", "judge", "noun"},
	ShapeFork:  {"ref", "pass", "fail"},
	ShapeScene: {"places"},
}

// optional are the fields a shape may hold beside those it needs.
var optional = map[string][]string{
	ShapeScene: {"frame", "lanes", "pieces"},
}

// Focus is the one picture a report asks the page for, of one of the
// Shapes, with why: a fact, one live value with its label, on the step
// Ref; a flow, 2 to 5 places a run moves through; items, the items of the
// for_each step Of, each through 2 to 5 stops (Each); a loop, the rounds
// of the gate Ref's loop, Work the step it sends back to and Judge the
// step that judges; a fork, the gate Ref and what follows it either way;
// or a scene, as version 2 of the format drew one: Frame, Lanes, Pieces
// and Places.
type Focus struct {
	Shape  string  `json:"shape"`
	Why    string  `json:"why,omitempty"`
	Ref    string  `json:"ref,omitempty"`
	Value  string  `json:"value,omitempty"`
	Label  string  `json:"label,omitempty"`
	Of     string  `json:"of,omitempty"`
	Noun   string  `json:"noun,omitempty"`
	Each   []Place `json:"each,omitempty"`
	Work   string  `json:"work,omitempty"`
	Judge  string  `json:"judge,omitempty"`
	Pass   string  `json:"pass,omitempty"`
	Fail   string  `json:"fail,omitempty"`
	Frame  string  `json:"frame,omitempty"`
	Lanes  *Group  `json:"lanes,omitempty"`
	Pieces *Group  `json:"pieces,omitempty"`
	Places []Place `json:"places,omitempty"`
}

// Scene is the focus as a scene, nil for another shape.
func (f *Focus) Scene() *Scene {
	if f == nil || f.Shape != ShapeScene {
		return nil
	}
	return &Scene{Frame: f.Frame, Lanes: f.Lanes, Pieces: f.Pieces, Places: f.Places}
}

// Name is the focus as more names it: shape:ref.
func (f Focus) Name() string {
	return f.Shape + ":" + f.Key()
}

// Key is the step the picture is of: its ref, the for_each step of items,
// a flow's first step, and a scene's frame.
func (f Focus) Key() string {
	switch f.Shape {
	case ShapeItems:
		return f.Of
	case ShapeFlow:
		if len(f.Places) > 0 && len(f.Places[0].Refs) > 0 {
			return f.Places[0].Refs[0]
		}
	case ShapeScene:
		return f.Frame
	}
	return f.Ref
}

// Refs are the steps the picture draws.
func (f *Focus) Refs() []string {
	switch f.Shape {
	case ShapeFlow:
		var out []string
		for _, p := range f.Places {
			out = append(out, p.Refs...)
		}
		return out
	case ShapeItems:
		return []string{f.Of}
	case ShapeLoop:
		return []string{f.Ref, f.Work, f.Judge}
	case ShapeScene:
		return nil
	}
	return []string{f.Ref}
}

// Shows says the picture draws the step named key in the events.
func (f *Focus) Shows(key string) bool {
	if s := f.Scene(); s != nil {
		return s.Shows(key)
	}
	for _, r := range f.Refs() {
		if r != "" && within(key, strings.SplitN(r, "@", 2)[0]) {
			return true
		}
	}
	return false
}

// focus checks the report's one picture, and says whether the report
// cleared the last one's: a focus of the shape none, which holds nothing
// else.
func (c *checker) focus(raw json.RawMessage) (*Focus, bool) {
	var m map[string]json.RawMessage
	if raw == nil || json.Unmarshal(raw, &m) != nil || m == nil {
		return c.picture(raw), false
	}
	var shape string
	if json.Unmarshal(m["shape"], &shape) != nil || strings.TrimSpace(shape) != ShapeNone {
		return c.picture(raw), false
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if k != "shape" && k != "why" {
			c.drop("focus.%s: a focus of the shape none clears the picture and holds nothing else", k)
		}
	}
	return nil, true
}

// picture checks the report's one picture of one of the Shapes.
func (c *checker) picture(raw json.RawMessage) *Focus {
	if raw == nil || string(raw) == "null" {
		return nil
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil || m == nil {
		c.wrong("focus: one picture, an object with shape, why and the fields of its shape; for more than one, keep the others in more")
		return nil
	}
	f := &Focus{Shape: c.ref(m["shape"], "focus.shape")}
	need, ok := Shapes[f.Shape]
	if !ok {
		c.wrong("focus.shape: %q is none of fact, flow, items, loop, fork or scene, nor none to clear the picture", f.Shape)
		return nil
	}
	for _, k := range slices.Sorted(maps.Keys(m)) {
		if k != "shape" && k != "why" && !slices.Contains(need, k) && !slices.Contains(optional[f.Shape], k) {
			c.drop("focus.%s: a %s has %s", k, f.Shape, strings.Join(append(append([]string{"shape", "why"}, need...), optional[f.Shape]...), ", "))
		}
	}
	missing := false
	for _, k := range need {
		if m[k] == nil || string(m[k]) == "null" {
			c.wrong("focus.%s: a %s needs %s", k, f.Shape, strings.Join(need, ", "))
			missing = true
		}
	}
	if missing {
		return nil
	}
	f.Why = c.say(m["why"], "focus.why", MaxWhy)
	if f.Why == "" {
		c.warn("focus has no why: say in a few words why this picture says more than the sentence")
	}
	good := true
	step := func(k, what string) string {
		ref := c.ref(m[k], "focus."+k)
		if _, ok := c.shape.design(ref); !ok || strings.Contains(ref, "@") {
			c.wrong("focus.%s: %s is no step of this run; copy a ref from run.outline", k, ref)
			good = false
			return ""
		}
		if what != "" {
			if why := c.kindWrong(ref, what); why != "" {
				c.wrong("focus.%s: %s %s", k, ref, why)
				good = false
			}
		}
		return ref
	}
	words := func(k string, most int) string {
		s := c.say(m[k], "focus."+k, most)
		if s == "" {
			good = false
		}
		return s
	}
	switch f.Shape {
	case ShapeFact:
		f.Ref = step("ref", "")
		f.Value = c.say(m["value"], "focus.value", MaxLabel)
		if !OneToken(f.Value) {
			c.wrong("focus.value: %q is not one token: a fact's value is one live token, as {clock:REF}, never a typed value", f.Value)
			good = false
		}
		f.Label = words("label", MaxLabel)
	case ShapeFlow:
		f.Places = c.stops(m["places"], "focus.places", "")
		good = good && f.Places != nil
	case ShapeItems:
		f.Of = step("of", "foreach")
		f.Noun = words("noun", MaxNoun)
		if f.Of != "" {
			f.Each = c.stops(m["each"], "focus.each", DesignKey(f.Of))
			good = good && f.Each != nil
		}
	case ShapeLoop:
		f.Ref = step("ref", "gate")
		f.Work, f.Judge = step("work", ""), step("judge", "")
		f.Noun = words("noun", MaxNoun)
	case ShapeFork:
		f.Ref = step("ref", "gate")
		f.Pass, f.Fail = words("pass", MaxBranch), words("fail", MaxBranch)
	case ShapeScene:
		s := c.scene(m)
		if s == nil {
			return nil
		}
		f.Frame, f.Lanes, f.Pieces, f.Places = s.Frame, s.Lanes, s.Pieces, s.Places
	}
	if !good {
		return nil
	}
	return f
}

// kindWrong says how the step ref is not of the kind what names: a gate
// that sends the run back, or a step with for_each; empty when it is.
func (c *checker) kindWrong(ref, what string) string {
	d, _ := c.shape.design(ref)
	switch {
	case what == "gate" && (d.OnFail == "" || d.Kind == spec.KindLooprail):
		return "is no gate that sends the run back"
	case what == "foreach" && d.ForEach == "":
		return "is no step with for_each"
	}
	return ""
}

// stops checks the places of a flow, or the stops of items under the
// for_each step under: 2 to 5, each a label and the steps it holds.
func (c *checker) stops(raw json.RawMessage, at, under string) []Place {
	var list []struct {
		Label json.RawMessage `json:"label"`
		Refs  []string        `json:"refs"`
	}
	if json.Unmarshal(raw, &list) != nil {
		c.wrong("%s: a list of {label, refs}", at)
		return nil
	}
	if len(list) < MinStops || len(list) > MaxStops {
		c.wrong("%s: %d of them; give %d to %d, or a scene for more", at, len(list), MinStops, MaxStops)
		return nil
	}
	var out []Place
	for i, p := range list {
		pat := fmt.Sprintf("%s[%d]", at, i)
		pl := Place{Label: c.say(p.Label, pat+".label", MaxPlaceLabel)}
		if pl.Label == "" {
			c.wrong("%s.label: each needs a label in your own words", pat)
			return nil
		}
		for _, r := range p.Refs {
			r = strings.TrimSpace(r)
			key := DesignKey(r)
			switch {
			case key == "" || c.shape.designs[key].Step == "":
				c.wrong("%s.refs: %s is no step of this run; copy a ref from run.outline", pat, r)
				return nil
			case under != "" && key != under && !strings.HasPrefix(key, under+"/"):
				c.wrong("%s.refs: %s is not a step of %s", pat, r, under)
				return nil
			}
			pl.Refs = append(pl.Refs, r)
		}
		if len(pl.Refs) == 0 {
			c.wrong("%s.refs: each holds a step of the run", pat)
			return nil
		}
		out = append(out, pl)
	}
	return out
}
