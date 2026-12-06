package migrate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
)

// Key names a key from the top of a file: a string for a table's key and
// an int for an array's element, as agents.coder.llm[0].provider.
type Key []any

func (p Key) String() string {
	var b strings.Builder
	for _, s := range p {
		switch s := s.(type) {
		case int:
			fmt.Fprintf(&b, "[%d]", s)
		case string:
			if b.Len() > 0 {
				b.WriteByte('.')
			}
			b.WriteString(tomlKey(s))
		}
	}
	return b.String()
}

// Add is p with keys after it, leaving p as it was.
func (p Key) Add(keys ...any) Key { return append(slices.Clone(p), keys...) }

func (p Key) MarshalJSON() ([]byte, error) { return json.Marshal(p.String()) }

// Table is an inline table, or a JSON object, whose keys keep their order.
type Table []KV

type KV struct {
	Key   string
	Value any
}

func (t Table) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, kv := range t {
		if i > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(kv.Key)
		v, err := marshalJSON(kv.Value)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// Doc is a looprail file as written. Its edits change only the text of the
// keys they name.
type Doc struct {
	Name string

	json     bool
	src      []byte
	root     *node
	sections []*section
	value    map[string]any
	err      error
}

// Parse reads src, which is JSON when name ends in .json and TOML
// otherwise.
func Parse(name string, src []byte) (*Doc, error) {
	d := &Doc{Name: name, json: strings.EqualFold(filepath.Ext(name), ".json")}
	if err := d.load(src); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return d, nil
}

func (d *Doc) load(src []byte) error {
	value, err := decode(src, d.json)
	if err != nil {
		return err
	}
	d.src, d.value, d.sections = src, value, nil
	if d.json {
		d.root = parseJSON(src)
	} else {
		d.root, d.sections = parseTOML(src)
	}
	return nil
}

func (d *Doc) JSON() bool     { return d.json }
func (d *Doc) Bytes() []byte  { return slices.Clone(d.src) }
func (d *Doc) String() string { return string(d.src) }

func (d *Doc) takeErr() error {
	err := d.err
	d.err = nil
	return err
}

func (d *Doc) fail(err error) error {
	if err != nil && d.err == nil {
		d.err = err
	}
	return err
}

// Get is the value at p, decoded: a string, int64, float64, bool, a
// map[string]any, a slice of values, or a TOML date or time.
func (d *Doc) Get(p Key) (any, bool) {
	var v any = d.value
	for _, s := range p {
		switch s := s.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				return nil, false
			}
			if v, ok = m[s]; !ok {
				return nil, false
			}
		case int:
			switch a := v.(type) {
			case []any:
				if s < 0 || s >= len(a) {
					return nil, false
				}
				v = a[s]
			case []map[string]any:
				if s < 0 || s >= len(a) {
					return nil, false
				}
				v = a[s]
			default:
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return v, true
}

// GetString is the string at p, and whether there is one.
func (d *Doc) GetString(p Key) (string, bool) {
	v, ok := d.Get(p)
	s, isString := v.(string)
	return s, ok && isString
}

func (d *Doc) Has(p Key) bool { return d.find(p) != nil }

// Keys lists the keys of the table at p in the order the file first names
// them.
func (d *Doc) Keys(p Key) []string {
	n := d.find(p)
	if n == nil {
		return nil
	}
	var out []string
	for _, c := range n.children {
		if c.index < 0 {
			out = append(out, c.key)
		}
	}
	return out
}

// Len is the number of elements of the array at p.
func (d *Doc) Len(p Key) int {
	n := d.find(p)
	if n == nil {
		return 0
	}
	count := 0
	for _, c := range n.children {
		if c.index >= 0 {
			count++
		}
	}
	return count
}

// Line is the line, from 1, the key at p is first named on, or 0 when there
// is none.
func (d *Doc) Line(p Key) int {
	n := d.find(p)
	if n == nil {
		return 0
	}
	for _, df := range n.defs {
		if at := df.at(); at >= 0 {
			return 1 + bytes.Count(d.src[:at], []byte("\n"))
		}
	}
	return 0
}

// Set gives the key at p the value v, adding the key, and the tables above
// it, when there is none. A map or a Table is written as an inline table.
func (d *Doc) Set(p Key, v any) error {
	if len(p) == 0 {
		return d.fail(errors.New("set needs a key"))
	}
	n := d.find(p)
	if n == nil {
		return d.fail(d.insert(p, v))
	}
	e := n.entry()
	if e == nil {
		return d.fail(fmt.Errorf("%s is a table; set its keys instead", p))
	}
	text, err := d.encode(v, indentAt(d.src, e.val.start), e.in == nil || d.multiline(e.in))
	if err != nil {
		return d.fail(err)
	}
	return d.fail(d.splice(edit{e.val, text}))
}

// Rename gives the key at p the name key, wherever the file names it.
func (d *Doc) Rename(p Key, key string) error {
	n := d.find(p)
	switch {
	case n == nil:
		return d.fail(fmt.Errorf("%s: no such key", p))
	case n.index >= 0:
		return d.fail(fmt.Errorf("%s is an array element, which has no name", p))
	case n.parent.child(key) != nil:
		return d.fail(fmt.Errorf("%s: %s already has a key %s", p, p[:len(p)-1], key))
	}
	text := tomlKey(key)
	if d.json {
		text = jsonString(key)
	}
	var edits []edit
	for _, df := range n.defs {
		if df.seg.end > df.seg.start {
			edits = append(edits, edit{df.seg, text})
		}
	}
	return d.fail(d.splice(edits...))
}

// Remove takes out the key at p, with its value, its tables and its lines.
func (d *Doc) Remove(p Key) error {
	n := d.find(p)
	if n == nil || len(p) == 0 {
		return d.fail(fmt.Errorf("%s: no such key", p))
	}
	var spans []span
	d.removals(n, &spans)
	return d.fail(d.splice(merged(spans)...))
}

// InsertTable adds an empty table at p: a [table] header in TOML, or an
// [[array]] element when p ends with the index one past an array of tables'
// last element; an empty object in JSON.
func (d *Doc) InsertTable(p Key) error {
	if d.find(p) != nil {
		return d.fail(fmt.Errorf("%s already exists", p))
	}
	if d.json {
		return d.Set(p, Table{})
	}
	return d.fail(d.insertHeader(p))
}

type span struct{ start, end int }

type edit struct {
	span
	text string
}

func (d *Doc) splice(edits ...edit) error {
	// Applied from the end, so two edits at one place land in the order given.
	slices.Reverse(edits)
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start > edits[j].start })
	out := slices.Clone(d.src)
	for _, e := range edits {
		out = slices.Concat(out[:e.start], []byte(e.text), out[e.end:])
	}
	if err := d.load(out); err != nil {
		return fmt.Errorf("the edit would break the file: %w", err)
	}
	return nil
}

func merged(spans []span) []edit {
	slices.SortFunc(spans, func(a, b span) int { return a.start - b.start })
	var out []edit
	for _, s := range spans {
		if n := len(out); n > 0 && s.start < out[n-1].end {
			out[n-1].end = max(out[n-1].end, s.end)
			continue
		}
		out = append(out, edit{span: s})
	}
	return out
}

// node is one key or array element of the file. A TOML key can be named in
// several places, each a def: a header, a dotted key, a key/value line.
type node struct {
	key      string
	index    int
	parent   *node
	children []*node
	defs     []*def
	aot      bool
}

func (n *node) child(key string) *node {
	for _, c := range n.children {
		if c.index < 0 && c.key == key {
			return c
		}
	}
	return nil
}

func (n *node) elem(i int) *node {
	for _, c := range n.children {
		if c.index == i {
			return c
		}
	}
	return nil
}

func (n *node) add(key string, index int) *node {
	c := &node{key: key, index: index, parent: n}
	n.children = append(n.children, c)
	return c
}

func (n *node) entry() *def {
	for _, df := range n.defs {
		if df.kind == defEntry {
			return df
		}
	}
	return nil
}

func (n *node) container() *def {
	for _, df := range n.defs {
		if df.sec != nil || df.list != nil {
			return df
		}
	}
	return nil
}

func (n *node) under(anc *node) bool {
	for ; n != nil; n = n.parent {
		if n == anc {
			return true
		}
	}
	return false
}

func (n *node) depth() int {
	d := 0
	for p := n.parent; p != nil; p = p.parent {
		d++
	}
	return d
}

func (d *Doc) find(p Key) *node {
	n := d.root
	for _, s := range p {
		switch s := s.(type) {
		case string:
			n = n.child(s)
		case int:
			n = n.elem(s)
		default:
			return nil
		}
		if n == nil {
			return nil
		}
	}
	return n
}

type defKind int

const (
	// defSeg is a key segment that names the node in a header or a
	// dotted key, and nothing more.
	defSeg defKind = iota
	// defHeader is a [table] or [[array]] section, or the top of a TOML
	// file.
	defHeader
	// defEntry is a key with its value: a line of a section, or an
	// element of an inline table, an array or a JSON object.
	defEntry
)

type def struct {
	kind defKind
	seg  span
	// line is a section's key/value lines, from the start of its line to
	// after its newline.
	line span
	val  span
	// in is the list the entry is element item of.
	in   *list
	item int
	// list is the entry's value when it is an inline table or an array,
	// and sec the section a header starts.
	list *list
	sec  *section
}

func (df *def) at() int {
	switch {
	case df.seg.end > df.seg.start:
		return df.seg.start
	case df.kind == defEntry:
		return df.val.start
	case df.sec != nil && df.sec.node != nil && df.sec.node.parent != nil:
		return df.sec.start
	}
	return -1
}

// list is an inline table, an array or a JSON object: where it opens and
// closes, and each element's text with the comma after it.
type list struct {
	open, close int
	table       bool
	items       []item
}

type item struct {
	start, end int
	comma      int
}

// section is a TOML header and the key/value lines under it: start is the
// start of the header's line, and content the end of its last key/value
// line, or of the header's line when it has none.
type section struct {
	node           *node
	start, content int
}

func (d *Doc) removals(n *node, out *[]span) {
	for _, df := range n.defs {
		switch {
		case df.kind == defHeader && df.sec != nil && n.parent != nil:
			*out = append(*out, d.sectionSpan(df.sec))
		case df.kind == defEntry && df.in != nil:
			*out = append(*out, d.itemSpans(df.in, df.item)...)
		case df.kind == defEntry && df.line.end > df.line.start:
			*out = append(*out, df.line)
		}
	}
	for _, c := range n.children {
		d.removals(c, out)
	}
}

// sectionSpan is a section's header and lines, with the comment lines just
// above its header and the blank lines after it.
func (d *Doc) sectionSpan(s *section) span {
	start := s.start
	for start > 0 {
		prev := lineStart(d.src, start-1)
		line := bytes.TrimSpace(d.src[prev:start])
		if len(line) == 0 || line[0] != '#' {
			break
		}
		start = prev
	}
	if start != s.start && start > 0 && len(bytes.TrimSpace(d.src[lineStart(d.src, start-1):start])) > 0 {
		start = s.start
	}
	end := s.content
	for end < len(d.src) {
		next := lineEnd(d.src, end)
		if len(bytes.TrimSpace(d.src[end:next])) > 0 {
			break
		}
		end = next
	}
	if end == len(d.src) {
		for start > 0 {
			prev := lineStart(d.src, start-1)
			if len(bytes.TrimSpace(d.src[prev:start])) > 0 {
				break
			}
			start = prev
		}
	}
	return span{start, end}
}

// itemSpans is what removing element i of l takes out: its own lines when
// it has them, or the element and one comma beside it.
func (d *Doc) itemSpans(l *list, i int) []span {
	it := l.items[i]
	end := it.end
	if it.comma >= 0 {
		end = it.comma + 1
	}
	var out []span
	if i > 0 && i == len(l.items)-1 && it.comma < 0 {
		prev := l.items[i-1]
		out = append(out, span{prev.comma, prev.comma + 1})
	}
	ls := lineStart(d.src, it.start)
	if ls > l.open && blank(d.src[ls:it.start]) {
		if le, ok := restOfLine(d.src, end); ok && le <= lineStart(d.src, l.close) {
			return append(out, span{ls, le})
		}
	}
	switch {
	case i < len(l.items)-1:
		return []span{{it.start, l.items[i+1].start}}
	case i > 0:
		return []span{{l.items[i-1].end, end}}
	}
	return []span{{l.open + 1, l.close}}
}

func (d *Doc) insert(p Key, v any) error {
	at := len(p) - 1
	anc := d.find(p[:at])
	for anc == nil {
		at--
		anc = d.find(p[:at])
	}
	c := anc
	for c.container() == nil {
		c = c.parent
	}
	rest := p[c.depth():]
	for i, s := range rest {
		idx, isIndex := s.(int)
		if isIndex && (i != len(rest)-1 || c != anc || idx != d.Len(p[:len(p)-1])) {
			return fmt.Errorf("%s: an array grows only at its end, element %d", p, d.Len(p[:len(p)-1]))
		}
	}
	cont := c.container()
	if !d.json && cont.sec != nil && c.parent == nil && c == anc && len(rest) > 1 && len(d.sections) > 0 {
		if err := d.insertHeader(p[:len(p)-1]); err != nil {
			return err
		}
		return d.Set(p, v)
	}
	if d.json {
		v = nest(rest[1:], v)
		rest = rest[:1]
	}
	val, err := d.encode(v, d.listIndent(cont), cont.list == nil || d.multiline(cont.list))
	if err != nil {
		return err
	}
	text := val
	if _, isIndex := rest[0].(int); !isIndex {
		text = d.keyText(rest) + " = " + val
		if d.json {
			text = jsonString(rest[0].(string)) + ": " + val
		}
	}
	if cont.list != nil {
		return d.splice(d.listInsert(cont.list, text)...)
	}
	return d.splice(d.sectionInsert(cont.sec, text))
}

// listIndent is the indent of a new element of the list cont holds.
func (d *Doc) listIndent(cont *def) string {
	switch {
	case cont.list == nil:
		return ""
	case len(cont.list.items) > 0:
		return indentAt(d.src, cont.list.items[0].start)
	}
	return indentAt(d.src, cont.list.open) + d.unit()
}

func nest(rest Key, v any) any {
	for i := len(rest) - 1; i >= 0; i-- {
		v = Table{{Key: rest[i].(string), Value: v}}
	}
	return v
}

func (d *Doc) keyText(p Key) string {
	parts := make([]string, len(p))
	for i, s := range p {
		parts[i] = tomlKey(s.(string))
	}
	return strings.Join(parts, ".")
}

func (d *Doc) sectionInsert(s *section, text string) edit {
	at := s.content
	text += "\n"
	if at == len(d.src) && at > 0 && d.src[at-1] != '\n' {
		text = "\n" + text
	}
	if s.node.parent == nil && at == 0 && len(d.sections) > 0 {
		text += "\n"
	}
	return edit{span{at, at}, text}
}

func (d *Doc) listInsert(l *list, text string) []edit {
	multi := d.multiline(l)
	if len(l.items) == 0 {
		if multi {
			outer := indentAt(d.src, l.close)
			return []edit{{span{l.open + 1, l.close}, "\n" + outer + d.unit() + text + "\n" + outer}}
		}
		if l.table && !d.json {
			text = " " + text + " "
		}
		return []edit{{span{l.open + 1, l.close}, text}}
	}
	last := l.items[len(l.items)-1]
	after := last.end
	if last.comma >= 0 {
		after = last.comma + 1
	}
	if lineStart(d.src, last.start) > l.open {
		if le, ok := restOfLine(d.src, after); ok && le <= lineStart(d.src, l.close) {
			nl := le - 1
			if nl > 0 && d.src[nl-1] == '\r' {
				nl--
			}
			line := "\n" + indentAt(d.src, last.start) + text
			if last.comma >= 0 {
				return []edit{{span{nl, nl}, line + ","}}
			}
			return []edit{{span{last.end, last.end}, ","}, {span{nl, nl}, line}}
		}
	}
	if last.comma >= 0 {
		return []edit{{span{after, after}, " " + text + ","}}
	}
	return []edit{{span{last.end, last.end}, ", " + text}}
}

// insertHeader adds [p] after the last table under p's nearest table, or
// at the end of the file.
func (d *Doc) insertHeader(p Key) error {
	var keys []string
	arr := false
	n := d.root
	for i, s := range p {
		switch s := s.(type) {
		case string:
			keys = append(keys, tomlKey(s))
			if n != nil {
				n = n.child(s)
			}
		case int:
			switch {
			case i == len(p)-1 && n == nil && s == 0, i == len(p)-1 && n != nil && n.aot && s == len(n.children):
				arr = true
			case n != nil && n.aot && s == len(n.children)-1:
				n = n.elem(s)
			default:
				return fmt.Errorf("%s: a header can name only the last element of an array of tables, or one past it", p)
			}
		}
	}
	header := "[" + strings.Join(keys, ".") + "]"
	if arr {
		header = "[" + header + "]"
	}
	anc := d.root
	for i := len(p); i > 0; i-- {
		if a := d.find(p[:i]); a != nil {
			anc = a
			break
		}
	}
	at := len(d.src)
	if anc.parent != nil {
		for _, s := range d.sections {
			if s.node != nil && s.node.under(anc) {
				at = s.content
			}
		}
	}
	text := "\n" + header + "\n"
	switch {
	case at == len(d.src) && (len(d.src) == 0 || bytes.HasSuffix(d.src, []byte("\n\n"))):
		text = header + "\n"
	case at == len(d.src) && d.src[at-1] != '\n':
		text = "\n\n" + header + "\n"
	}
	return d.splice(edit{span{at, at}, text})
}

// encode writes v as a value of the file: in JSON, laid out over lines with
// indent before each when multi, or on one line, with a space after each
// colon and comma as a person writes it. An array of plain values stays on
// one line either way.
func (d *Doc) encode(v any, indent string, multi bool) (string, error) {
	if !d.json {
		return tomlValue(v)
	}
	b, err := marshalJSON(v)
	if err != nil {
		return "", err
	}
	f := &jsonLayout{src: b, unit: d.unit()}
	f.value(indent, multi)
	return f.out.String(), nil
}

// jsonLayout lays out the compact JSON that marshalJSON writes.
type jsonLayout struct {
	src  []byte
	i    int
	unit string
	out  strings.Builder
}

func (f *jsonLayout) value(indent string, multi bool) {
	switch f.src[f.i] {
	case '{', '[':
		f.list(indent, multi)
	case '"':
		start := f.i
		f.i = f.stringEnd(f.i) + 1
		f.out.Write(f.src[start:f.i])
	default:
		start := f.i
		for f.i < len(f.src) && !strings.ContainsRune(",]}", rune(f.src[f.i])) {
			f.i++
		}
		f.out.Write(f.src[start:f.i])
	}
}

func (f *jsonLayout) list(indent string, multi bool) {
	open, table := f.src[f.i], f.src[f.i] == '{'
	end := byte(']')
	if table {
		end = '}'
	}
	f.i++
	f.out.WriteByte(open)
	if f.src[f.i] == end {
		f.i++
		f.out.WriteByte(end)
		return
	}
	if !table && !f.nested() {
		multi = false
	}
	inner := indent + f.unit
	for first := true; ; first = false {
		switch {
		case multi && first:
			f.out.WriteString("\n" + inner)
		case multi:
			f.out.WriteString(",\n" + inner)
		case !first:
			f.out.WriteString(", ")
		}
		if table {
			f.value(inner, multi)
			f.i++
			f.out.WriteString(": ")
		}
		f.value(inner, multi)
		if f.src[f.i] == end {
			break
		}
		f.i++
	}
	f.i++
	if multi {
		f.out.WriteString("\n" + indent)
	}
	f.out.WriteByte(end)
}

// nested says whether the array at f.i holds an object or an array, which
// lays it out over lines.
func (f *jsonLayout) nested() bool {
	for i := f.i; i < len(f.src); i++ {
		switch f.src[i] {
		case '"':
			i = f.stringEnd(i)
		case '{', '[':
			return true
		case ']':
			return false
		}
	}
	return false
}

// stringEnd gives the index of the quote that closes the string opened at
// i, past each escaped character.
func (f *jsonLayout) stringEnd(i int) int {
	for i++; f.src[i] != '"'; i++ {
		if f.src[i] == '\\' {
			i++
		}
	}
	return i
}

func marshalJSON(v any) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

// unit is the indent of the file's first indented line, or two spaces.
func (d *Doc) unit() string {
	for line := range bytes.SplitSeq(d.src, []byte("\n")) {
		if ws := len(line) - len(bytes.TrimLeft(line, " \t")); ws > 0 && ws < len(line) {
			return string(line[:ws])
		}
	}
	return "  "
}

func lineStart(src []byte, at int) int {
	return bytes.LastIndexByte(src[:at], '\n') + 1
}

func lineEnd(src []byte, at int) int {
	if i := bytes.IndexByte(src[at:], '\n'); i >= 0 {
		return at + i + 1
	}
	return len(src)
}

func indentAt(src []byte, at int) string {
	ls := lineStart(src, at)
	end := ls
	for end < len(src) && (src[end] == ' ' || src[end] == '\t') {
		end++
	}
	return string(src[ls:end])
}

func blank(b []byte) bool { return len(bytes.TrimSpace(b)) == 0 }

// restOfLine is the end of the line at, after its newline, when nothing
// but blanks and a comment follow at on it.
func restOfLine(src []byte, at int) (int, bool) {
	le := lineEnd(src, at)
	rest := bytes.TrimSpace(src[at:le])
	if len(rest) > 0 && rest[0] != '#' {
		return 0, false
	}
	if le == len(src) && (le == 0 || src[le-1] != '\n') {
		return 0, false
	}
	return le, true
}

func jsonString(s string) string {
	b, _ := marshalJSON(s)
	return string(b)
}

func tomlKey(s string) string {
	if s != "" && strings.Trim(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_-") == "" {
		return s
	}
	return tomlString(s)
}

func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 || r == 0x7f {
				fmt.Fprintf(&b, `\u%04X`, r)
				continue
			}
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func tomlValue(v any) (string, error) {
	switch v := v.(type) {
	case string:
		return tomlString(v), nil
	case bool:
		return strconv.FormatBool(v), nil
	case int:
		return strconv.Itoa(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case float64:
		s := strconv.FormatFloat(v, 'g', -1, 64)
		if !strings.ContainsAny(s, ".eIN") {
			s += ".0"
		}
		return strings.NewReplacer("+Inf", "inf", "-Inf", "-inf", "NaN", "nan").Replace(s), nil
	case Table:
		if len(v) == 0 {
			return "{}", nil
		}
		parts := make([]string, len(v))
		for i, kv := range v {
			s, err := tomlValue(kv.Value)
			if err != nil {
				return "", err
			}
			parts[i] = tomlKey(kv.Key) + " = " + s
		}
		return "{ " + strings.Join(parts, ", ") + " }", nil
	case map[string]any:
		t := Table{}
		for _, k := range slices.Sorted(maps.Keys(v)) {
			t = append(t, KV{Key: k, Value: v[k]})
		}
		return tomlValue(t)
	case []string:
		return tomlValue(anySlice(v))
	case []any:
		parts := make([]string, len(v))
		for i, e := range v {
			s, err := tomlValue(e)
			if err != nil {
				return "", err
			}
			parts[i] = s
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	}
	return "", fmt.Errorf("cannot write %T as a TOML value", v)
}

func anySlice[T any](s []T) []any {
	out := make([]any, len(s))
	for i, e := range s {
		out[i] = e
	}
	return out
}

func (d *Doc) multiline(l *list) bool {
	return bytes.Contains(d.src[l.open:l.close], []byte("\n"))
}
