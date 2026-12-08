package web2

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html/template"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render"
)

// The rules of a value in words and of a secret are looprail.values's, in
// ../ts/common/values.ts, which the Expert page's State view says values
// by: TestDetailsFollowTheSharedRules holds the two to the same pattern
// and cases. A value whole is drawn by render.JSON, as looprail.json
// draws it.

// secretName is what a secret's name holds, in any case: such an input or
// entry shows mask until a person reveals it. It goes by the name alone,
// and is render's, which draws a value's secret keys by it.
var secretName = render.SecretName

// mask is what a hidden value shows.
const mask = render.Mask

const (
	// chipCount is how many inputs the header shows as chips, and chipWidth
	// how long a chip's value is cut to.
	chipCount = 3
	chipWidth = 24
	// lineWidth is how long a value is cut to in the card, fullWidth how
	// long its Show all is, and mostRows how many rows a group shows: a
	// state can hold a thousand entries.
	lineWidth = 80
	fullWidth = 4000
	mostRows  = 50
)

// Details is the Run details card, at the foot of the stack, and the
// inputs the header shows as chips. Build leaves it nil when the run has
// neither inputs nor state.
type Details struct {
	// Sum is what the closed card says it holds.
	Sum string
	// Chips are the run's first inputs, More how many more it has, and
	// Inputs how many it has in all.
	Chips  []InputChip
	More   int
	Inputs int
	// Groups are the run's inputs, its state, and the inputs and state of
	// the run of the item a person pinned.
	Groups []Group
}

// InputChip is one input as the header shows it: name=value, its value
// cut, hidden when it is a secret.
type InputChip struct {
	Name, Value, Title string
}

// Group is one table of the card: its heading, what it says when it has
// no row, its rows and how many it leaves out.
type Group struct {
	ID, Head, Note string
	Rows           []Row
	Cut            int
}

// Row is one input or state entry: its name, its value as a line, the
// whole value when the line does not hold it, whether it is its default,
// or the default it differs from, when that is known, and for an entry
// how it changed.
type Row struct {
	// Keep names the row's Show all and reveal, and with ":default" its
	// view default, which the page's script keeps open as it swaps the
	// card.
	Keep, Name, Value, Full string
	// Tree is the whole value as a tree, in place of Full, when it is not
	// text.
	Tree template.HTML
	// Long says the line does not hold the value whole, so the row has View
	// all; a secret's line, the mask, never does.
	Long   bool
	Secret bool
	// AtDefault says the input holds its default, which the person left as
	// it was. Default is the input's default, as view default shows it,
	// when the person gave a value that differs from it.
	AtDefault bool
	Default   string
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
		for _, name := range names[:min(len(names), chipCount)] {
			d.Chips = append(d.Chips, chipOf(name, inputs[name]))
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
	for _, a := range b.waits.asked {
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
	r := valueRow(group, name, v, nil)
	if group == "in" {
		b.markDefault(&r, name, v)
	}
	return r
}

// markDefault marks the row r of the run's input name, its value v, by
// the confirmation or the inputs form the page saw ask for it, when it
// saw one: at its default when the person left it there, else with the
// default when the input has one that v differs from. It marks nothing
// when the page did not see it asked, and shows no secret's default.
func (b *builder) markDefault(r *Row, name string, v any) {
	i := slices.IndexFunc(b.waits.asked, func(a asked) bool { return a.name == name })
	if i < 0 {
		return
	}
	switch a := b.waits.asked[i]; {
	case !a.hasDefault:
	case jsonText(a.def) == jsonText(v):
		r.AtDefault = a.source != "given"
	case !r.Secret:
		r.Default = clip(fullText(render.HideJSON(a.def)), fullWidth)
	}
}

// chipOf is the header's chip of the input name.
func chipOf(name string, v any) InputChip {
	if secretName.MatchString(name) {
		return InputChip{Name: name, Value: mask, Title: name + ": hidden"}
	}
	shown := render.HideJSON(v)
	return InputChip{Name: name, Value: clip(words(shown, nil), chipWidth), Title: name + " = " + clip(valueText(shown), 300)}
}

// valueRow is the row of the input or entry name, its value v. Its line
// masks the value of each secret key in v, and its whole value is a tree
// when v is not text, as looprail.json draws one.
func valueRow(group, name string, v any, schema map[string]any) Row {
	r := Row{Keep: group + ":" + name, Name: name, Value: summary(render.HideJSON(v), lineWidth, schema)}
	empty := v == nil || v == ""
	if !empty && !holds(r.Value, v) {
		r.Long = true
		r.Full, r.Tree = whole(r.Keep, name, v)
	}
	if secretName.MatchString(name) {
		r.Secret, r.Full, r.Tree, r.Value = true, clip(words(v, schema), fullWidth), "", mask
		if !empty {
			r.Full, r.Tree = whole(r.Keep, "", v)
		}
	}
	return r
}

// treeMost is how long, as compact JSON, a value may be to show whole as
// a tree: a longer one shows as a bounded tree, so no update of the page
// carries it whole.
const treeMost = 64000

// whole is the value v whole, as Show all, View all and reveal show it:
// text as it is, cut, and anything else as valueTree draws it, named
// name, with the id keep.
func whole(keep, name string, v any) (string, template.HTML) {
	if _, ok := v.(string); ok {
		return clip(fullText(v), fullWidth), ""
	}
	return "", valueTree("dv:"+keep, name, v)
}

// valueTree is v as render.JSON draws it, as the tree id named name: text
// cut to fullWidth, and a value whose compact JSON is longer than
// treeMost as a bounded tree, which bounded makes of it, with one level
// open. A secret's stays under Reveal either way.
func valueTree(id, name string, v any) template.HTML {
	if s, ok := v.(string); ok {
		return render.JSON(clip(s, fullWidth), render.JSONOpts{ID: id, Name: name})
	}
	if len(jsonText(v)) <= treeMost {
		return render.JSON(v, render.JSONOpts{ID: id, Name: name})
	}
	one := 1
	return render.JSON(bounded(v), render.JSONOpts{ID: id, Name: name, Open: &one})
}

// bounds are the ways bounded cuts a value, from the least to the most:
// how many entries a list or an object keeps, how long a string or a key
// is cut to, and how deep it goes.
var bounds = []struct{ items, text, depth int }{
	{50, 400, 8}, {20, 200, 6}, {10, 100, 5}, {5, 60, 4}, {3, 40, 3},
}

// bounded is v cut until its compact JSON fits treeMost: each list and
// object keeps its first entries, and an entry says how many more there
// are; each long string and key is cut; and a list or an object deeper
// than the bound is said in words. It tries each of bounds in turn, and
// keeps the last.
func bounded(v any) any {
	var out any
	for _, b := range bounds {
		out = cut(v, b.items, b.text, b.depth)
		if len(jsonText(out)) <= treeMost {
			break
		}
	}
	return out
}

// cut is v with at most items entries in each list and object, the last
// of them saying how many more it leaves out, each string and key cut to
// text characters, and each list or object at depth said in words. The
// value of a secret's key whose cut no longer names a secret is the mask,
// as render.HideJSON masks it.
func cut(v any, items, text, depth int) any {
	switch x := v.(type) {
	case string:
		return clip(x, text)
	case []any:
		if depth == 0 {
			return "[" + plural(len(x), "item", "items") + "]"
		}
		keep := len(x)
		if keep > items {
			keep = items - 1
		}
		out := make([]any, 0, keep+1)
		for _, e := range x[:keep] {
			out = append(out, cut(e, items, text, depth-1))
		}
		if keep < len(x) {
			out = append(out, fmt.Sprintf("… %d more not shown", len(x)-keep))
		}
		return out
	case map[string]any:
		if depth == 0 {
			return "{" + plural(len(x), "key", "keys") + "}"
		}
		keys := sortedKeys(x)
		keep := len(keys)
		if keep > items {
			keep = items - 1
		}
		out := make(map[string]any, keep+1)
		left := len(keys) - keep
		for _, k := range keys[:keep] {
			short := clip(k, text)
			if _, taken := out[short]; taken {
				left++
				continue
			}
			if render.JSONSecret(k) && !render.JSONSecret(short) {
				// The cut key no longer says it is a secret's, so
				// nothing would mask its value: mask it here.
				out[short] = render.Mask
				continue
			}
			out[short] = cut(x[k], items, text, depth-1)
		}
		if left > 0 {
			out["…"] = fmt.Sprintf("%d more not shown", left)
		}
		return out
	}
	return v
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

// holds says the line summary drew of v shows all of it: a list with
// every item there and whole, or a value it did not clip. It compares the
// line with the whole value written out, since an item clipped at a word
// can sit mid-line with whole items after it.
func holds(line string, v any) bool {
	if l, ok := v.([]any); ok {
		if len(l) == 0 {
			return true
		}
		whole := make([]string, len(l))
		for i, x := range l {
			whole[i] = valueText(x)
		}
		return line == items(len(l))+": "+strings.Join(whole, ", ")
	}
	return line == valueText(v)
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
		r := valueRow(id, name, v, schema[name])
		switch e := entryOf(st, name); {
		case st == nil:
			r.Note = "at start"
		case e == nil:
			r.Note = "never changed"
		default:
			r.Note = changes(e.Changes, &e.Last)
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

// changes is how often an entry changed and the step that changed it
// last, as looprail.values.changes says it.
func changes(n int, last *events.StateChange) string {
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

// ---- a value in words, as looprail.values says it ----

// valueText is a value as plain text, as looprail.values.text says it: a
// string as it is, anything else as JSON.
func valueText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return jsonText(v)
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

// fullText is the whole of a value, as Show all shows it: a string as it
// is, anything else as indented JSON.
func fullText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return fmt.Sprint(v)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// items is how many items a list holds, in words.
func items(n int) string {
	if n == 0 {
		return "empty list"
	}
	return plural(n, "item", "items")
}

// words is a value as a line says it: a list by its size, nothing or an
// empty string as empty, an empty list when its schema says a list, and
// anything else as text.
func words(v any, schema map[string]any) string {
	if l, ok := v.([]any); ok {
		return items(len(l))
	}
	if v == nil || v == "" {
		if t, _ := schema["type"].([]any); schema["type"] == "array" || len(t) == 1 && t[0] == "array" {
			return "empty list"
		}
		return "empty"
	}
	return valueText(v)
}

// summary is a value cut to a line of about n characters: a list by its
// size and as many of its first items as fit, anything else as words says
// it, clipped.
func summary(v any, n int, schema map[string]any) string {
	l, ok := v.([]any)
	if !ok || len(l) == 0 {
		return clip(words(v, schema), n)
	}
	head := items(len(l)) + ": "
	var shown []string
	used := len([]rune(head))
	for _, x := range l {
		t := clip(valueText(x), max(n-len([]rune(head)), 8))
		w := len([]rune(t))
		if len(shown) > 0 && used+w+2 > n {
			break
		}
		shown = append(shown, t)
		used += w + 2
	}
	s := head + strings.Join(shown, ", ")
	if len(shown) < len(l) {
		s += ", …"
	}
	return s
}
