package migrate

import (
	"bytes"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
)

func decode(src []byte, isJSON bool) (map[string]any, error) {
	if !isJSON {
		var m map[string]any
		if _, err := toml.Decode(string(src), &m); err != nil {
			return nil, err
		}
		return m, nil
	}
	dec := json.NewDecoder(bytes.NewReader(src))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, errors.New("JSON holds more than one value")
	}
	m, ok := numbers(v).(map[string]any)
	if !ok {
		return nil, errors.New("a JSON looprail file is an object")
	}
	return m, nil
}

func numbers(v any) any {
	switch v := v.(type) {
	case json.Number:
		if n, err := v.Int64(); err == nil {
			return n
		}
		f, _ := v.Float64()
		return f
	case map[string]any:
		for k, e := range v {
			v[k] = numbers(e)
		}
	case []any:
		for i, e := range v {
			v[i] = numbers(e)
		}
	}
	return v
}

// tomlScan finds where each key of a TOML file is. It runs only on a file
// that decodes, so it checks nothing.
type tomlScan struct {
	src      []byte
	pos      int
	root     *node
	sections []*section
}

func parseTOML(src []byte) (*node, []*section) {
	p := &tomlScan{src: src, root: &node{index: -1}}
	sec := &section{node: p.root}
	p.root.defs = append(p.root.defs, &def{kind: defHeader, sec: sec})
	cur := p.root
	for p.skipSpace(); p.pos < len(src); p.skipSpace() {
		switch src[p.pos] {
		case '\r', '\n':
			p.pos++
		case '#':
			p.skipComment()
		case '[':
			cur, sec = p.header()
		default:
			p.keyValue(cur, sec)
		}
	}
	return p.root, p.sections
}

func (p *tomlScan) header() (*node, *section) {
	start := lineStart(p.src, p.pos)
	arr := bytes.HasPrefix(p.src[p.pos:], []byte("[["))
	p.pos++
	if arr {
		p.pos++
	}
	segs := p.key()
	p.skipSpace()
	p.pos++
	if arr {
		p.pos++
	}
	p.endLine()
	sec := &section{start: start, content: p.pos}
	n := p.walk(p.root, segs[:len(segs)-1])
	last := segs[len(segs)-1]
	c := n.child(last.name)
	if c == nil {
		c = n.add(last.name, -1)
	}
	if arr {
		c.aot = true
		c.defs = append(c.defs, &def{kind: defSeg, seg: last.span})
		c = c.add("", len(c.children))
		c.defs = append(c.defs, &def{kind: defHeader, sec: sec})
	} else {
		c.defs = append(c.defs, &def{kind: defHeader, seg: last.span, sec: sec})
	}
	sec.node = c
	p.sections = append(p.sections, sec)
	return c, sec
}

// walk follows the dotted keys segs from n, adding each as it goes; a key
// that is an array of tables leads to its last element.
func (p *tomlScan) walk(n *node, segs []keySeg) *node {
	for _, s := range segs {
		c := n.child(s.name)
		if c == nil {
			c = n.add(s.name, -1)
		}
		c.defs = append(c.defs, &def{kind: defSeg, seg: s.span})
		n = c
		if c.aot && len(c.children) > 0 {
			n = c.children[len(c.children)-1]
		}
	}
	return n
}

func (p *tomlScan) keyValue(cur *node, sec *section) {
	start := lineStart(p.src, p.pos)
	leaf, seg := p.leaf(cur)
	val, l := p.value(leaf)
	p.endLine()
	leaf.defs = append(leaf.defs, &def{kind: defEntry, seg: seg, line: span{start, p.pos}, val: val, list: l})
	sec.content = p.pos
}

// leaf reads `key =` and returns the node it names under n.
func (p *tomlScan) leaf(n *node) (*node, span) {
	segs := p.key()
	p.skipSpace()
	p.pos++
	p.skipSpace()
	n = p.walk(n, segs[:len(segs)-1])
	last := segs[len(segs)-1]
	c := n.child(last.name)
	if c == nil {
		c = n.add(last.name, -1)
	}
	return c, last.span
}

type keySeg struct {
	name string
	span
}

func (p *tomlScan) key() []keySeg {
	var segs []keySeg
	for {
		p.skipSpace()
		start := p.pos
		var name string
		switch {
		case p.pos >= len(p.src):
			return append(segs, keySeg{"", span{start, start}})
		case p.src[p.pos] == '"':
			p.str()
			name = unescape(string(p.src[start+1 : p.pos-1]))
		case p.src[p.pos] == '\'':
			p.str()
			name = string(p.src[start+1 : p.pos-1])
		default:
			for p.pos < len(p.src) && isBare(p.src[p.pos]) {
				p.pos++
			}
			name = string(p.src[start:p.pos])
		}
		segs = append(segs, keySeg{name, span{start, p.pos}})
		p.skipSpace()
		if p.pos >= len(p.src) || p.src[p.pos] != '.' {
			return segs
		}
		p.pos++
	}
}

func isBare(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

func (p *tomlScan) value(n *node) (span, *list) {
	start := p.pos
	if p.pos >= len(p.src) {
		return span{start, start}, nil
	}
	var l *list
	switch p.src[p.pos] {
	case '"', '\'':
		p.str()
	case '[':
		l = p.array(n)
	case '{':
		l = p.inline(n)
	default:
		p.scalar()
	}
	return span{start, p.pos}, l
}

func (p *tomlScan) array(n *node) *list {
	l := &list{open: p.pos}
	p.pos++
	for p.skipAll(); p.pos < len(p.src) && p.src[p.pos] != ']'; p.skipAll() {
		e := n.add("", len(n.children))
		val, sub := p.value(e)
		e.defs = append(e.defs, &def{kind: defEntry, val: val, list: sub, in: l, item: len(l.items)})
		l.items = append(l.items, p.comma(item{start: val.start, end: val.end, comma: -1}))
	}
	l.close = p.pos
	p.pos++
	return l
}

func (p *tomlScan) inline(n *node) *list {
	l := &list{open: p.pos, table: true}
	p.pos++
	for p.skipAll(); p.pos < len(p.src) && p.src[p.pos] != '}'; p.skipAll() {
		start := p.pos
		leaf, seg := p.leaf(n)
		val, sub := p.value(leaf)
		leaf.defs = append(leaf.defs, &def{kind: defEntry, seg: seg, val: val, list: sub, in: l, item: len(l.items)})
		l.items = append(l.items, p.comma(item{start: start, end: val.end, comma: -1}))
	}
	l.close = p.pos
	p.pos++
	return l
}

func (p *tomlScan) comma(it item) item {
	p.skipAll()
	if p.pos < len(p.src) && p.src[p.pos] == ',' {
		it.comma = p.pos
		p.pos++
	}
	return it
}

func (p *tomlScan) str() {
	q := p.src[p.pos]
	triple := bytes.Repeat([]byte{q}, 3)
	if bytes.HasPrefix(p.src[p.pos:], triple) {
		p.pos += 3
		for p.pos < len(p.src) {
			switch {
			case q == '"' && p.src[p.pos] == '\\':
				p.pos += 2
			case bytes.HasPrefix(p.src[p.pos:], triple):
				n := 3
				for n < 5 && p.pos+n < len(p.src) && p.src[p.pos+n] == q {
					n++
				}
				p.pos += n
				return
			default:
				p.pos++
			}
		}
		return
	}
	p.pos++
	for p.pos < len(p.src) && p.src[p.pos] != q {
		if q == '"' && p.src[p.pos] == '\\' {
			p.pos++
		}
		p.pos++
	}
	p.pos++
}

// scalar skips a number, a boolean or a date, whose date and time may be
// apart by a space.
func (p *tomlScan) scalar() {
	start := p.pos
	for {
		for p.pos < len(p.src) && !strings.ContainsRune(" \t\r\n,]}#", rune(p.src[p.pos])) {
			p.pos++
		}
		if p.pos-start == 10 && p.src[start+4] == '-' && p.pos+1 < len(p.src) && p.src[p.pos] == ' ' && isDigit(p.src[p.pos+1]) {
			p.pos++
			continue
		}
		return
	}
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func (p *tomlScan) skipSpace() {
	for p.pos < len(p.src) && (p.src[p.pos] == ' ' || p.src[p.pos] == '\t') {
		p.pos++
	}
}

func (p *tomlScan) skipComment() {
	for p.pos < len(p.src) && p.src[p.pos] != '\n' {
		p.pos++
	}
}

// skipAll skips blanks, newlines and comments, as inside an array or an
// inline table.
func (p *tomlScan) skipAll() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\r', '\n':
			p.pos++
		case '#':
			p.skipComment()
		default:
			return
		}
	}
}

// endLine skips the rest of a line: blanks, a comment and its newline.
func (p *tomlScan) endLine() {
	p.skipSpace()
	if p.pos < len(p.src) && p.src[p.pos] == '#' {
		p.skipComment()
	}
	if p.pos < len(p.src) && p.src[p.pos] == '\r' {
		p.pos++
	}
	if p.pos < len(p.src) && p.src[p.pos] == '\n' {
		p.pos++
	}
}

// unescape reads the body of a TOML basic string.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] != '\\' || i+1 >= len(s) {
			b.WriteByte(s[i])
			continue
		}
		i++
		switch c := s[i]; c {
		case 'b':
			b.WriteByte('\b')
		case 't':
			b.WriteByte('\t')
		case 'n':
			b.WriteByte('\n')
		case 'f':
			b.WriteByte('\f')
		case 'r':
			b.WriteByte('\r')
		case 'e':
			b.WriteByte(0x1b)
		case 'x', 'u', 'U':
			size := map[byte]int{'x': 2, 'u': 4, 'U': 8}[c]
			if i+size >= len(s) {
				b.WriteString(s[i-1:])
				return b.String()
			}
			r, err := strconv.ParseUint(s[i+1:i+1+size], 16, 32)
			if err != nil || !utf8.ValidRune(rune(r)) {
				b.WriteString(s[i-1 : i+1+size])
			} else {
				b.WriteRune(rune(r))
			}
			i += size
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}
