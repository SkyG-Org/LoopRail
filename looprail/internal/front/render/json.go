package render

import (
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// JSON draws a value on the server as looprail.json, of
// ../ts/common/json.ts, draws it on a page: the same markup, so the
// pages' json.css and json.js style and wire it. TestJSONFollowsTheSharedCases
// holds the two to ../ts/common/json.cases.json.

// JSONOpts are how a caller draws a value, as looprail.json.Opts.
type JSONOpts struct {
	// ID names the tree, so what a reader did to it holds across redraws.
	ID string
	// Name is the name the value goes by: a secret's masks the value
	// whole.
	Name string
	// Open is how many levels of folds start open, and More how many
	// entries a fold shows; nil for jsonOpen and jsonMore.
	Open *int
	More *int
	// NoCopy leaves out the tree's Copy, when its caller has one.
	NoCopy bool
}

const (
	jsonWide = 80
	jsonOpen = 2
	jsonMore = 50
)

// SecretName is what a secret's name holds, in any case, as
// looprail.values.secretName: web/simple's TestDetailsFollowTheSharedRules holds
// the two alike. Mask is what a hidden value shows.
var SecretName = regexp.MustCompile(`(?i)token|secret|password|key`)

const Mask = "••••"

// JSONSecret says a value named name holds a secret.
func JSONSecret(name string) bool { return SecretName.MatchString(name) }

// ParseJSON is raw as the value its JSON writes, or raw itself when it is
// not JSON.
func ParseJSON(raw string) any {
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return raw
	}
	return v
}

// JSON is v drawn as markup: a string as text, a value that fits inline as
// one line, anything else as a tree.
func JSON(v any, o JSONOpts) template.HTML {
	return template.HTML(jsonHTML(plainJSON(v), o))
}

// plainJSON is v as encoding/json reads it back: maps, slices, strings,
// float64s, bools and nil, as the page's script sees a value.
func plainJSON(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	var out any
	if json.Unmarshal(b, &out) != nil {
		return fmt.Sprint(v)
	}
	return out
}

type jsonCtx struct {
	id         string
	open, more int
}

func jsonHTML(v any, o JSONOpts) string {
	c := jsonCtx{id: o.ID, open: jsonOpen, more: jsonMore}
	if o.Open != nil {
		c.open = *o.Open
	}
	if o.More != nil {
		c.more = max(1, *o.More)
	}
	named := o.Name != ""
	masked := named && JSONSecret(o.Name)
	if s, ok := v.(string); ok && !masked {
		return `<span class="jt jt-text">` + jsonEsc(s) + `</span>`
	}
	if !masked && jsonFits(v, 0) {
		return `<span class="jt jt-line">` + jsonInline(v) + `</span>`
	}
	copyable := !o.NoCopy && !masked
	var b strings.Builder
	b.WriteString(`<div class="jt jt-tree" data-jt="` + jsonEsc(c.id) + `" data-v="` + jsonEsc(compactJSON(v)) + `"`)
	if named {
		b.WriteString(` data-name="` + jsonEsc(o.Name) + `"`)
	}
	if o.Open != nil {
		b.WriteString(` data-open="` + strconv.Itoa(c.open) + `"`)
	}
	if o.More != nil {
		b.WriteString(` data-more="` + strconv.Itoa(c.more) + `"`)
	}
	if !copyable {
		b.WriteString(` data-copy="0"`)
	}
	b.WriteString(`>`)
	if copyable {
		of := ""
		if named {
			of = " of " + jsonEsc(o.Name)
		}
		b.WriteString(`<button type="button" class="jt-copy" aria-label="Copy the value` + of + ` as JSON">Copy</button>`)
	}
	if masked {
		b.WriteString(c.hidden(v, o.Name, "", 0))
	} else {
		b.WriteString(c.fold(v, "", "", 0))
	}
	b.WriteString(`</div>`)
	return b.String()
}

// jsonEsc is looprail.escape.esc: & < > and " as their entities.
var jsonEsc = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace

// jsonQuote is s as JSON.stringify writes a string.
func jsonQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// jsonNumber is f as JSON.stringify writes it.
func jsonNumber(f float64) string {
	if math.IsInf(f, 0) || math.IsNaN(f) {
		return "null"
	}
	b, err := json.Marshal(f)
	if err != nil {
		return "null"
	}
	return string(b)
}

func sortedJSONKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	slices.Sort(ks)
	return ks
}

// compactJSON is v as JSON on one line, its objects' keys sorted.
func compactJSON(v any) string {
	switch v := v.(type) {
	case nil:
		return "null"
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return jsonNumber(v)
	case string:
		return jsonQuote(v)
	case []any:
		parts := make([]string, len(v))
		for i, x := range v {
			parts[i] = compactJSON(x)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		ks := sortedJSONKeys(v)
		parts := make([]string, len(ks))
		for i, k := range ks {
			parts[i] = jsonQuote(k) + ":" + compactJSON(v[k])
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	return "null"
}

func jsonHasSecret(v any) bool {
	switch v := v.(type) {
	case []any:
		return slices.ContainsFunc(v, jsonHasSecret)
	case map[string]any:
		for k, x := range v {
			if JSONSecret(k) || jsonHasSecret(x) {
				return true
			}
		}
	}
	return false
}

func jsonFolds(v any) bool {
	switch v := v.(type) {
	case []any:
		return len(v) > 0
	case map[string]any:
		return len(v) > 0
	}
	return false
}

func jsonFits(v any, n int) bool {
	return !jsonFolds(v) || !jsonHasSecret(v) && utf8.RuneCountInString(compactJSON(v))+n <= jsonWide
}

func jsonPunct(s string) string { return `<span class="jt-p">` + s + `</span>` }

func jsonInline(v any) string {
	switch v := v.(type) {
	case bool:
		return `<span class="jt-bool">` + strconv.FormatBool(v) + `</span>`
	case float64:
		return `<span class="jt-num">` + jsonNumber(v) + `</span>`
	case string:
		return `<span class="jt-str">` + jsonEsc(jsonQuote(v)) + `</span>`
	case []any:
		parts := make([]string, len(v))
		for i, x := range v {
			parts[i] = jsonInline(x)
		}
		return jsonPunct("[") + strings.Join(parts, jsonPunct(", ")) + jsonPunct("]")
	case map[string]any:
		ks := sortedJSONKeys(v)
		parts := make([]string, len(ks))
		for i, k := range ks {
			parts[i] = `<span class="jt-key">` + jsonEsc(jsonQuote(k)) + `</span>` + jsonPunct(": ") + jsonInline(v[k])
		}
		return jsonPunct("{") + strings.Join(parts, jsonPunct(", ")) + jsonPunct("}")
	}
	return `<span class="jt-null">null</span>`
}

var jsonPointer = strings.NewReplacer("~", "~0", "/", "~1")

func jsonLabel(k any) (string, int) {
	if i, ok := k.(int); ok {
		s := strconv.Itoa(i)
		return `<span class="jt-idx">` + s + `</span>` + jsonPunct(": "), len(s) + 2
	}
	q := jsonQuote(k.(string))
	return `<span class="jt-key">` + jsonEsc(q) + `</span>` + jsonPunct(": "), utf8.RuneCountInString(q) + 2
}

func (c jsonCtx) node(v, k any, path string, depth int) string {
	head, width := jsonLabel(k)
	if name, ok := k.(string); ok && JSONSecret(name) {
		return `<div class="jt-r">` + head + c.hidden(v, name, path, depth) + `</div>`
	}
	if jsonFits(v, width) {
		return `<div class="jt-r">` + head + jsonInline(v) + `</div>`
	}
	return c.fold(v, head, path, depth)
}

func (c jsonCtx) hidden(v any, name, path string, depth int) string {
	var body string
	if s, ok := v.(string); ok && depth == 0 {
		body = `<span class="jt-text">` + jsonEsc(s) + `</span>`
	} else if jsonFits(v, 0) {
		body = jsonInline(v)
	} else {
		body = c.fold(v, "", path, depth)
	}
	return `<details class="jt-sec" data-jk="` + jsonEsc("s"+path) + `"><summary><span class="jt-mask" aria-hidden="true">` + Mask +
		`</span><span class="jt-rv">Reveal<span class="jt-sr"> ` + jsonEsc(name) + `</span></span><span class="jt-hd">Hide<span class="jt-sr"> ` + jsonEsc(name) +
		`</span></span></summary>` + body + `</details>`
}

func jsonCount(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

func (c jsonCtx) fold(v any, head, path string, depth int) string {
	list, isList := v.([]any)
	obj, _ := v.(map[string]any)
	ks := sortedJSONKeys(obj)
	n, open, shut, words := len(ks), "{", "}", jsonCount(len(ks), "key", "keys")
	if isList {
		n, open, shut, words = len(list), "[", "]", jsonCount(len(list), "item", "items")
	}
	var b strings.Builder
	b.WriteString(`<details class="jt-n" data-jk="` + jsonEsc("f"+path) + `"`)
	if depth < c.open {
		b.WriteString(` open`)
	}
	b.WriteString(`><summary>` + head + jsonPunct(open) + `<span class="jt-c">` + words + `</span><span class="jt-p jt-shut">` + shut + `</span></summary><div class="jt-kids">`)
	upto := min(n, c.more)
	for i := range upto {
		if isList {
			b.WriteString(c.node(list[i], i, path+"/"+strconv.Itoa(i), depth+1))
		} else {
			b.WriteString(c.node(obj[ks[i]], ks[i], path+"/"+jsonPointer.Replace(ks[i]), depth+1))
		}
	}
	if upto < n {
		left := n - upto
		next := min(c.more, left)
		more := "Show " + strconv.Itoa(next) + " more"
		if left > next {
			more += " of " + strconv.Itoa(left)
		}
		b.WriteString(`<button type="button" class="jt-more" data-jk="` + jsonEsc("m"+path) + `">` + more + `</button>`)
	}
	b.WriteString(`</div><span class="jt-p jt-end">` + shut + `</span></details>`)
	return b.String()
}

// HideJSON is v with the value under every secret's key, at any depth, as
// Mask, as looprail.json.hide: for a value a line says in words.
func HideJSON(v any) any {
	switch v := v.(type) {
	case []any:
		out := make([]any, len(v))
		for i, x := range v {
			out[i] = HideJSON(x)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, x := range v {
			if JSONSecret(k) {
				out[k] = Mask
			} else {
				out[k] = HideJSON(x)
			}
		}
		return out
	}
	return v
}
