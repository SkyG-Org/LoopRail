package simple

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// The rules of a value in words and of a secret are render's, which
// draws every value of the card and of the header's chips with
// render.Value, the one value component of the pages, as looprail.json
// draws it in ../../ts/common/json.ts: TestDetailsFollowTheSharedRules holds
// the secret's rule to looprail.values's.

// secretName is what a secret's name holds, in any case: such an input or
// entry shows mask until a person reveals it. It goes by the name alone,
// and is render's, which draws a value's secret keys by it.
var secretName = render.SecretName

// mask is what a hidden value shows.
const mask = render.Mask

const (
	// chipCount is how many inputs the header shows as chips, and mostRows
	// how many rows a group shows: a state can hold a thousand entries.
	chipCount = 3
	mostRows  = 50
)

// Details is the Run details card, at the foot of the stack, and the
// inputs the header shows as chips. Build leaves it nil when the run has
// neither inputs nor state.
type Details struct {
	// Sum is what the closed card says it holds.
	Sum string
	// Chips are the run's first inputs, More how many more it has, and
	// Inputs how many it has in all. All is every input, which the +N chip
	// opens in a modal.
	Chips  []InputChip
	More   int
	Inputs int
	All    []InputChip
	// Groups are the run's inputs, its state, and the inputs and state of
	// the run of the item a person pinned.
	Groups []Group
}

// InputChip is one input as the header shows it: its name and its value as
// render.Value draws it, and Title, the value in words for a tooltip, the
// mask for a secret's.
type InputChip struct {
	Name, Title string
	Value       template.HTML
}

// Group is one table of the card: its heading, what it says when it has
// no row, its rows and how many it leaves out.
type Group struct {
	ID, Head, Note string
	Rows           []Row
	Cut            int
}

// Row is one input or state entry: its name, its value as render.Value
// draws it, whether it is its default, or the default it differs from,
// when that is known, and for an entry how it changed.
type Row struct {
	Name string
	// Value is the value as render.Value draws it: its line, or a chip
	// that opens the whole value in the viewer, a secret's masked.
	Value template.HTML
	// AtDefault says the input holds its default, which the person left as
	// it was. Default is the input's default, as render.Value draws it,
	// when the person gave a value that differs from it.
	AtDefault bool
	Default   template.HTML
	// Note is how a state entry changed.
	Note string
}

// details is the Run details card, nil when there is nothing to show.
func (b *builder) details() *Details {
	d := &Details{}
	inputs, has := b.run.Inputs[""]
	if has {
		g := Group{ID: "in", Head: "Inputs"}
		names := b.inputOrder(inputs)
		for _, name := range names {
			g.Rows = append(g.Rows, b.inputRow(g.ID, name, inputs[name]))
		}
		if len(names) == 0 {
			g.Note = "No inputs"
		}
		d.Groups = append(d.Groups, g)
		for i, name := range names {
			c := chipOf(name, inputs[name])
			if i < chipCount {
				d.Chips = append(d.Chips, c)
			}
			d.All = append(d.All, c)
		}
		d.More, d.Inputs = max(len(names)-chipCount, 0), len(names)
	}
	var decls []events.DesignState
	if b.run.Design != nil {
		decls = b.run.Design.State
	}
	if g := stateGroup("st", "State", b.run.RunState(""), decls); g != nil {
		d.Groups = append(d.Groups, *g)
	}
	if f, label := b.pinnedRun(); f != nil {
		if in, ok := b.run.Inputs[f.Prefix+"/"]; ok && len(in) > 0 {
			g := Group{ID: "pin-in", Head: "Inputs of " + label}
			for _, name := range sortedKeys(in) {
				g.Rows = append(g.Rows, b.inputRow(g.ID, name, in[name]))
			}
			d.Groups = append(d.Groups, g)
		}
		if g := stateGroup("pin-st", "State of "+label, b.stateOf(f), b.declsOf(f)); g != nil {
			d.Groups = append(d.Groups, *g)
		}
	}
	rows := 0
	var sum []string
	for i := range d.Groups {
		g := &d.Groups[i]
		rows += len(g.Rows)
		switch g.ID {
		case "in":
			sum = append(sum, plural(len(g.Rows), "input", "inputs"))
		case "st":
			sum = append(sum, plural(len(g.Rows), "state entry", "state entries"))
		}
		if g.Cut = max(len(g.Rows)-mostRows, 0); g.Cut > 0 {
			g.Rows = g.Rows[:mostRows]
		}
	}
	if rows == 0 {
		return nil
	}
	d.Sum = strings.Join(sum, " · ")
	return d
}

// inputOrder is the names of inputs: those the run asked a person for
// first, in the order it asked, then the rest by name.
func (b *builder) inputOrder(inputs map[string]any) []string {
	var names []string
	for _, a := range askedOf(b.run) {
		if _, ok := inputs[a.name]; ok {
			names = append(names, a.name)
		}
	}
	for _, name := range sortedKeys(inputs) {
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return names
}

// inputRow is the row of the run's input name, its value v.
func (b *builder) inputRow(group, name string, v any) Row {
	r := valueRow(name, v, nil)
	if group == "in" {
		b.markDefault(&r, name, v)
	}
	return r
}

// asked is one input as the run asked a person for it, in the confirmation
// or the inputs form: its default, when it has one, and its source as the
// confirmation says it, given, default or required; required for the
// inputs form, which asks only for what is missing.
type asked struct {
	name       string
	def        any
	hasDefault bool
	source     string
}

// askedOf is each input run asked a person for, in the order it asked:
// the confirmation's, then the inputs form's, which take the place of the
// confirmation's of the same name. The model keeps both once they were
// answered, so a page that attached after them reads them all the same.
// An input the confirmation says takes its default has one, though the
// event leaves out a null default.
func askedOf(run *model.Run) []asked {
	var out []asked
	add := func(a asked) {
		if i := slices.IndexFunc(out, func(x asked) bool { return x.name == a.name }); i >= 0 {
			out[i] = a
			return
		}
		out = append(out, a)
	}
	if c := run.Confirmed; c != nil {
		for _, in := range c.Inputs {
			add(asked{name: in.Name, def: in.Default, hasDefault: in.Default != nil || in.Source == events.SourceDefault, source: in.Source})
		}
	}
	for _, f := range run.Asked {
		add(asked{name: f.Name, def: f.Default, hasDefault: f.Default != nil, source: events.SourceRequired})
	}
	return out
}

// markDefault marks the row r of the run's input name, its value v, by
// the confirmation or the inputs form that asked for it, when one did: at
// its default when the person left it there, else with the default when
// the input has one that v differs from. It marks nothing when neither
// asked for it, and shows no secret's default.
func (b *builder) markDefault(r *Row, name string, v any) {
	all := askedOf(b.run)
	i := slices.IndexFunc(all, func(a asked) bool { return a.name == name })
	if i < 0 {
		return
	}
	switch a := all[i]; {
	case !a.hasDefault:
	case jsonText(a.def) == jsonText(v):
		r.AtDefault = a.source != events.SourceGiven
	case !secretName.MatchString(name):
		r.Default = render.Value(a.def, render.ValueOpts{Label: "the default of " + name})
	}
}

// chipOf is the header's chip of the input name.
func chipOf(name string, v any) InputChip {
	c := InputChip{Name: name, Value: render.Value(v, render.ValueOpts{Name: name})}
	if secretName.MatchString(name) {
		c.Title = name + ": hidden"
	} else {
		c.Title = name + " = " + render.ValueLineOf(v, name, nil)
	}
	return c
}

// valueRow is the row of the input or entry name, its value v, whose JSON
// Schema is schema.
func valueRow(name string, v any, schema map[string]any) Row {
	return Row{Name: name, Value: render.Value(v, render.ValueOpts{Name: name, Schema: schema})}
}

// valueOf is v as render.Value draws it, labelled label, for the Steps
// panel.
func valueOf(label string, v any) template.HTML {
	return render.Value(v, render.ValueOpts{Label: label})
}

// parsedJSON is s as the value its JSON writes, when s, trimmed, starts
// with { or [ and is JSON; ok is false otherwise.
func parsedJSON(s string) (v any, ok bool) {
	t := strings.TrimSpace(s)
	if !strings.HasPrefix(t, "{") && !strings.HasPrefix(t, "[") {
		return nil, false
	}
	v = render.ParseJSON(t)
	_, text := v.(string)
	return v, !text
}

// stateGroup is the table of the state st, its entries declared by decls:
// nil when there is none. Before any state event, the entries show their
// defaults, as the run starts with.
func stateGroup(id, head string, st *model.State, decls []events.DesignState) *Group {
	if st == nil && len(decls) == 0 {
		return nil
	}
	g := &Group{ID: id, Head: head}
	var names []string
	schema := map[string]map[string]any{}
	for _, d := range decls {
		names = append(names, d.Name)
		schema[d.Name] = d.Schema
	}
	if st != nil {
		for _, name := range sortedKeys(st.Values) {
			if !slices.Contains(names, name) {
				names = append(names, name)
			}
		}
	}
	for _, name := range names {
		var v any
		if st != nil {
			v = st.Values[name]
		} else if i := slices.IndexFunc(decls, func(d events.DesignState) bool { return d.Name == name }); i >= 0 {
			v = decls[i].Default
		}
		r := valueRow(name, v, schema[name])
		switch e := entryOf(st, name); {
		case st == nil:
			r.Note = "at start"
		case e == nil:
			r.Note = "never changed"
		default:
			r.Note = changeNote(e.Changes, &e.Last)
		}
		g.Rows = append(g.Rows, r)
	}
	if len(g.Rows) == 0 {
		return nil
	}
	return g
}

func entryOf(st *model.State, name string) *model.StateEntry {
	if st == nil {
		return nil
	}
	return st.Entries[name]
}

// changeNote is how often an entry changed and the step that changed it
// last, as looprail.values.changes says it.
func changeNote(n int, last *events.StateChange) string {
	count := plural(n, "change", "changes")
	if last == nil || last.Step == "" {
		return count
	}
	verb := "set"
	if last.Op == "append" {
		verb = "appended"
	}
	return count + " · last " + verb + " by " + last.Step
}

// pinnedRun is the run of the item a person pinned, and the way down to
// it; nil when none is pinned.
func (b *builder) pinnedRun() (*progress.Frame, string) {
	if b.Pin == "" || b.focus == nil || !b.focus.Pinned {
		return nil, ""
	}
	for i, k := range b.focus.Chain {
		if k.Item != nil && k.Item.Loop == b.Pin && k.Item.Frame != nil {
			return k.Item.Frame, crumb(b.focus.Chain[:i+1])
		}
	}
	return nil, ""
}

// stateOf is the state of the run f: by its loop path, else the latest of
// the runs its steps show under.
func (b *builder) stateOf(f *progress.Frame) *model.State {
	if st := b.run.RunState(f.Loop + "/"); st != nil {
		return st
	}
	for _, st := range slices.Backward(b.run.States) {
		if st.Key != "" && st.Prefix == f.Prefix+"/" {
			return st
		}
	}
	return nil
}

// keepsState says the run's looprail, or one a step of it runs, declares
// state, as looprail.state.any does on the Expert page.
func (b *builder) keepsState() bool {
	d := b.run.Design
	if d == nil {
		return false
	}
	if len(d.State) > 0 {
		return true
	}
	return slices.ContainsFunc(d.Steps, func(s events.DesignStep) bool { return s.Runs != nil && len(s.Runs.State) > 0 })
}

// changes counts the changes the run made to its states, its own and
// those of the looprails it runs.
func (b *builder) changes() int {
	n := 0
	for _, st := range b.run.States {
		n += st.Changes
	}
	return n
}

// declsOf is the [state] of the looprail the run f runs.
func (b *builder) declsOf(f *progress.Frame) []events.DesignState {
	if b.run.Design == nil {
		return nil
	}
	for _, d := range b.run.Design.Steps {
		if d.Step == f.Key && d.Runs != nil {
			return d.Runs.State
		}
	}
	return nil
}

// jsonText is v as JSON on one line, with <, > and & as they are: the
// page's template escapes it.
func jsonText(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return fmt.Sprint(v)
	}
	return strings.TrimSuffix(b.String(), "\n")
}
