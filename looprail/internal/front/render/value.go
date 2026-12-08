package render

import (
	"fmt"
	"html/template"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Value draws a value on the server as looprail.json.value, of
// ../ts/common/json.ts, draws it on a page: the one value component of the
// Expert page, the Simple page and a page looprail render wrote. Each
// value gets a line of at most ValueLine characters, as ValueLineOf says
// it. A value its line holds whole shows inline, as that line; any other
// is a chip, a button that shows the line and opens the whole value in
// the value viewer, which json.js draws: a string as text cut to
// ValueText characters, anything else as a tree of folds, and a value
// whose compact JSON is longer than ValueMost as a bounded tree with one
// level open. A value whose name is a secret's shows the mask, and the
// viewer keeps it under Reveal. TestJSONFollowsTheSharedCases holds the
// markup to ../ts/common/json.cases.json, as looprail.json draws it.

// ValueOpts are how a caller draws a value, as looprail.json.ValueOpts.
type ValueOpts struct {
	// Name is the name the value goes by: a secret's masks it.
	Name string
	// Label is what the viewer's heading and the chip's label call the
	// value, Name when it is empty.
	Label string
	// Schema is the value's JSON Schema, which says an empty value is an
	// empty list.
	Schema map[string]any
}

const (
	// ValueLine is how long a value's line may be, ValueText how much of a
	// string the viewer shows, and ValueMost how long a value's compact
	// JSON may be to show whole as a tree in the viewer.
	ValueLine = 80
	ValueText = 4000
	ValueMost = 64000
)

// Value is v drawn as the value component.
func Value(v any, o ValueOpts) template.HTML {
	return template.HTML(valueHTML(plainJSON(v), o))
}

func valueHTML(v any, o ValueOpts) string {
	line := ValueLineOf(v, o.Name, o.Schema)
	if !ValueLong(line, v, o.Name) {
		return `<span class="jv jv-line">` + jsonEsc(line) + `</span>`
	}
	label := o.Label
	if label == "" {
		label = o.Name
	}
	var b strings.Builder
	b.WriteString(`<button type="button" class="jv jv-chip" data-v="` + jsonEsc(viewed(v)) + `"`)
	if o.Name != "" {
		b.WriteString(` data-name="` + jsonEsc(o.Name) + `"`)
	}
	if label != o.Name {
		b.WriteString(` data-label="` + jsonEsc(label) + `"`)
	}
	if bounds(v) {
		b.WriteString(` data-open="1"`)
	}
	of := "the whole value"
	if label != "" {
		of = "all of " + jsonEsc(label)
	}
	b.WriteString(` aria-haspopup="dialog" aria-label="View ` + of + `">` + jsonEsc(line) + `</button>`)
	return b.String()
}

// bounds says the viewer shows v as a bounded tree: it is no string, and
// its compact JSON is longer than ValueMost.
func bounds(v any) bool {
	_, text := v.(string)
	return !text && len(compactJSON(v)) > ValueMost
}

// viewed is v as the viewer shows it, as compact JSON: a string cut to
// ValueText, and a value bounds says is too long as Bounded cuts it.
func viewed(v any) string {
	if s, ok := v.(string); ok {
		return compactJSON(Clip(s, ValueText))
	}
	if bounds(v) {
		return compactJSON(Bounded(v))
	}
	return compactJSON(v)
}

// empty says v is nothing, or an empty string.
func empty(v any) bool {
	return v == nil || v == ""
}

// ValueLong says the value v, named name, whose line is line, shows as a
// chip: it is not empty, and its line does not hold it whole, which a
// secret's mask never does.
func ValueLong(line string, v any, name string) bool {
	if empty(v) {
		return false
	}
	return JSONSecret(name) || !Holds(line, v)
}

// ValueLineOf is the line of the value v, named name: the mask for a
// secret's that is not empty, else Summary of v with the value under each
// secret's key masked, at most ValueLine characters.
func ValueLineOf(v any, name string, schema map[string]any) string {
	if JSONSecret(name) && !empty(v) {
		return Mask
	}
	return Summary(HideJSON(v), ValueLine, schema)
}

// ValueTextOf is a value as plain text, as looprail.json.text says it: a
// string as it is, anything else as compact JSON, its keys sorted.
func ValueTextOf(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return compactJSON(plainJSON(v))
}

// Clip cuts s to n characters, at a word when it can, with an ellipsis,
// as looprail.json.clip.
func Clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)[:max(n-1, 0)]
	for i := len(r) - 1; i >= 0; i-- {
		if r[i] == ' ' {
			if float64(i) > float64(n)/2 {
				r = r[:i]
			}
			break
		}
	}
	return strings.TrimRight(string(r), " ,;:.") + "…"
}

// Items is how many items a list holds, in words.
func Items(n int) string {
	if n == 0 {
		return "empty list"
	}
	return jsonCount(n, "item", "items")
}

// Words is a value as a line says it: a list by its size, nothing or an
// empty string as empty, an empty list when its schema says a list, and
// anything else as ValueTextOf says it.
func Words(v any, schema map[string]any) string {
	if l, ok := v.([]any); ok {
		return Items(len(l))
	}
	if empty(v) {
		if t, _ := schema["type"].([]any); schema["type"] == "array" || len(t) == 1 && t[0] == "array" {
			return "empty list"
		}
		return "empty"
	}
	return ValueTextOf(v)
}

// Summary is a value cut to a line of about n characters: a list by its
// size and as many of its first items as fit, anything else as Words says
// it, clipped.
func Summary(v any, n int, schema map[string]any) string {
	l, ok := v.([]any)
	if !ok || len(l) == 0 {
		return Clip(Words(v, schema), n)
	}
	head := Items(len(l)) + ": "
	hw := utf8.RuneCountInString(head)
	var shown []string
	used := hw
	for _, x := range l {
		t := Clip(ValueTextOf(x), max(n-hw, 8))
		w := utf8.RuneCountInString(t)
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

// Holds says the line Summary drew of v shows all of it: a list with
// every item there and whole, or a value it did not clip. It compares the
// line with the whole value written out, since an item clipped at a word
// can sit mid-line with whole items after it.
func Holds(line string, v any) bool {
	if l, ok := v.([]any); ok {
		if len(l) == 0 {
			return true
		}
		whole := make([]string, len(l))
		for i, x := range l {
			whole[i] = ValueTextOf(x)
		}
		return line == Items(len(l))+": "+strings.Join(whole, ", ")
	}
	return line == ValueTextOf(v)
}

// boundsBy are the ways Bounded cuts a value, from the least to the most:
// how many entries a list or an object keeps, how long a string or a key
// is cut to, and how deep it goes.
var boundsBy = []struct{ items, text, depth int }{
	{50, 400, 8}, {20, 200, 6}, {10, 100, 5}, {5, 60, 4}, {3, 40, 3},
}

// Bounded is v cut until its compact JSON fits ValueMost: each list and
// object keeps its first entries, and an entry says how many more there
// are; each long string and key is cut; and a list or an object deeper
// than the bound is said in words. It tries each of boundsBy in turn, and
// keeps the last.
func Bounded(v any) any {
	v = plainJSON(v)
	var out any
	for _, b := range boundsBy {
		out = cutValue(v, b.items, b.text, b.depth)
		if len(compactJSON(out)) <= ValueMost {
			break
		}
	}
	return out
}

// cutValue is v with at most items entries in each list and object, the
// last of them saying how many more it leaves out, each string and key
// cut to text characters, and each list or object at depth said in
// words. The value of a secret's key whose cut no longer names a secret
// is the mask, as HideJSON masks it.
func cutValue(v any, items, text, depth int) any {
	switch x := v.(type) {
	case string:
		return Clip(x, text)
	case []any:
		if depth == 0 {
			return "[" + jsonCount(len(x), "item", "items") + "]"
		}
		keep := len(x)
		if keep > items {
			keep = items - 1
		}
		out := make([]any, 0, keep+1)
		for _, e := range x[:keep] {
			out = append(out, cutValue(e, items, text, depth-1))
		}
		if keep < len(x) {
			out = append(out, fmt.Sprintf("… %d more not shown", len(x)-keep))
		}
		return out
	case map[string]any:
		if depth == 0 {
			return "{" + jsonCount(len(x), "key", "keys") + "}"
		}
		keys := sortedJSONKeys(x)
		keep := len(keys)
		if keep > items {
			keep = items - 1
		}
		out := make(map[string]any, keep+1)
		left := len(keys) - keep
		for _, k := range keys[:keep] {
			short := Clip(k, text)
			if _, taken := out[short]; taken {
				left++
				continue
			}
			if JSONSecret(k) && !JSONSecret(short) {
				// The cut key no longer says it is a secret's, so
				// nothing would mask its value: mask it here.
				out[short] = Mask
				continue
			}
			out[short] = cutValue(x[k], items, text, depth-1)
		}
		if left > 0 {
			out["…"] = strconv.Itoa(left) + " more not shown"
		}
		return out
	}
	return v
}
