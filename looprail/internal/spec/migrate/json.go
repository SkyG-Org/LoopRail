package migrate

import "encoding/json"

// jsonScan finds where each key of a JSON file is. Like tomlScan it runs
// only on a file that decodes.
type jsonScan struct {
	src []byte
	pos int
}

func parseJSON(src []byte) *node {
	p := &jsonScan{src: src}
	root := &node{index: -1}
	p.space()
	val, l := p.value(root)
	root.defs = append(root.defs, &def{kind: defEntry, val: val, list: l})
	return root
}

func (p *jsonScan) value(n *node) (span, *list) {
	start := p.pos
	if p.pos >= len(p.src) {
		return span{start, start}, nil
	}
	var l *list
	switch p.src[p.pos] {
	case '{':
		l = p.object(n)
	case '[':
		l = p.array(n)
	case '"':
		p.str()
	default:
		for p.pos < len(p.src) && !isJSONStop(p.src[p.pos]) {
			p.pos++
		}
	}
	return span{start, p.pos}, l
}

func isJSONStop(c byte) bool {
	switch c {
	case ',', ']', '}', ' ', '\t', '\r', '\n':
		return true
	}
	return false
}

func (p *jsonScan) object(n *node) *list {
	l := &list{open: p.pos, table: true}
	p.pos++
	for p.space(); p.pos < len(p.src) && p.src[p.pos] != '}'; p.space() {
		start := p.pos
		p.str()
		seg := span{start, p.pos}
		var key string
		_ = json.Unmarshal(p.src[start:p.pos], &key)
		p.space()
		p.pos++
		p.space()
		c := n.child(key)
		if c == nil {
			c = n.add(key, -1)
		}
		val, sub := p.value(c)
		c.defs = append(c.defs, &def{kind: defEntry, seg: seg, val: val, list: sub, in: l, item: len(l.items)})
		l.items = append(l.items, p.comma(item{start: start, end: val.end, comma: -1}))
	}
	l.close = p.pos
	p.pos++
	return l
}

func (p *jsonScan) array(n *node) *list {
	l := &list{open: p.pos}
	p.pos++
	for p.space(); p.pos < len(p.src) && p.src[p.pos] != ']'; p.space() {
		e := n.add("", len(n.children))
		val, sub := p.value(e)
		e.defs = append(e.defs, &def{kind: defEntry, val: val, list: sub, in: l, item: len(l.items)})
		l.items = append(l.items, p.comma(item{start: val.start, end: val.end, comma: -1}))
	}
	l.close = p.pos
	p.pos++
	return l
}

func (p *jsonScan) comma(it item) item {
	p.space()
	if p.pos < len(p.src) && p.src[p.pos] == ',' {
		it.comma = p.pos
		p.pos++
	}
	return it
}

func (p *jsonScan) str() {
	p.pos = keyEnd(p.src, p.pos)
}

// keyEnd is the end of the JSON string that starts at start.
func keyEnd(src []byte, start int) int {
	i := start + 1
	for i < len(src) && src[i] != '"' {
		if src[i] == '\\' {
			i++
		}
		i++
	}
	return i + 1
}

func (p *jsonScan) space() {
	for p.pos < len(p.src) {
		switch p.src[p.pos] {
		case ' ', '\t', '\r', '\n':
			p.pos++
		default:
			return
		}
	}
}
