package specdoc

import (
	"regexp"
	"strconv"
	"strings"
)

// This file moves the 0.x declarations of an LRP's examples into `schema`,
// by the table of the migration guide to 1.0.0. An LRP's text never changes,
// so its examples keep the types and bounds they were written with, and the
// tests that load them move them first.

type mvNode interface{}
type mvRaw string
type mvArr struct{ elems []mvNode }
type mvTbl struct {
	keys  []string
	vals  []mvNode
	multi bool
}

func (t *mvTbl) get(k string) (mvNode, bool) {
	for i, x := range t.keys {
		if x == k {
			return t.vals[i], true
		}
	}
	return nil, false
}
func (t *mvTbl) set(k string, v mvNode) { t.keys = append(t.keys, k); t.vals = append(t.vals, v) }

type mvParser struct{ s string }

func (p *mvParser) skip(i int) int {
	for i < len(p.s) {
		c := p.s[i]
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
			i++
		} else if c == '#' {
			mvWarn("comment inside declaration dropped")
			for i < len(p.s) && p.s[i] != '\n' {
				i++
			}
		} else {
			break
		}
	}
	return i
}

func (p *mvParser) value(i int) (mvNode, int) {
	i = p.skip(i)
	switch p.s[i] {
	case '{':
		t := &mvTbl{}
		start := i
		i++
		for {
			i = p.skip(i)
			if p.s[i] == ',' {
				i++
				continue
			}
			if p.s[i] == '}' {
				i++
				break
			}
			var key string
			key, i = p.key(i)
			i = p.skip(i)
			if p.s[i] != '=' {
				panic("expected = at " + strconv.Itoa(i) + ": " + p.s[i:min(len(p.s), i+30)])
			}
			i++
			var v mvNode
			v, i = p.value(i)
			t.set(key, v)
		}
		t.multi = strings.Contains(p.s[start:i], "\n")
		return t, i
	case '[':
		a := &mvArr{}
		i++
		for {
			i = p.skip(i)
			if p.s[i] == ',' {
				i++
				continue
			}
			if p.s[i] == ']' {
				i++
				break
			}
			var v mvNode
			v, i = p.value(i)
			a.elems = append(a.elems, v)
		}
		return a, i
	case '"', '\'':
		q := p.s[i]
		if strings.HasPrefix(p.s[i:], strings.Repeat(string(q), 3)) {
			end := strings.Index(p.s[i+3:], strings.Repeat(string(q), 3))
			return mvRaw(p.s[i : i+3+end+3]), i + 3 + end + 3
		}
		j := i + 1
		for p.s[j] != q {
			if q == '"' && p.s[j] == '\\' {
				j++
			}
			j++
		}
		return mvRaw(p.s[i : j+1]), j + 1
	}
	j := i
	for j < len(p.s) && !strings.ContainsRune(",}]\n#", rune(p.s[j])) {
		j++
	}
	return mvRaw(strings.TrimSpace(p.s[i:j])), j
}

func (p *mvParser) key(i int) (string, int) {
	j := i
	if p.s[i] == '"' {
		j++
		for p.s[j] != '"' {
			if p.s[j] == '\\' {
				j++
			}
			j++
		}
		j++
		return p.s[i:j], j
	}
	for j < len(p.s) && (p.s[j] == '_' || p.s[j] == '-' || p.s[j] == '.' || p.s[j] >= '0' && p.s[j] <= '9' || p.s[j] >= 'a' && p.s[j] <= 'z' || p.s[j] >= 'A' && p.s[j] <= 'Z') {
		j++
	}
	return p.s[i:j], j
}

var mvOldTypes = map[string]string{`"string"`: "string", `"enum"`: "string", `"bool"`: "boolean", `"int"`: "integer", `"float"`: "number", `"list"`: "array"}

func mvIsOld(t *mvTbl) bool {
	v, ok := t.get("type")
	if !ok {
		return false
	}
	r, ok := v.(mvRaw)
	if !ok {
		return false
	}
	_, ok = mvOldTypes[string(r)]
	return ok
}

var mvRenames = map[string]string{"min_length": "minLength", "max_length": "maxLength", "min": "minimum", "max": "maximum"}

func mvSchemaOf(t *mvTbl) *mvTbl {
	s := &mvTbl{}
	typ := string(t.vals[mvIndexOf(t, "type")].(mvRaw))
	s.set("type", mvRaw(`"`+mvOldTypes[typ]+`"`))
	if typ == `"enum"` {
		v, ok := t.get("values")
		if !ok {
			mvWarn("enum without values")
		} else {
			s.set("enum", v)
		}
	}
	for _, k := range []string{"min_length", "max_length", "min", "max"} {
		if v, ok := t.get(k); ok {
			s.set(mvRenames[k], v)
		}
	}
	if v, ok := t.get("items"); ok {
		it := v.(*mvTbl)
		req := &mvArr{}
		props := &mvTbl{}
		for i, name := range it.keys {
			req.elems = append(req.elems, mvRaw(mvQuoteKey(name)))
			f, ok := it.vals[i].(*mvTbl)
			if !ok || !mvIsOld(f) {
				panic("item field not a decl: " + name)
			}
			ps := mvSchemaOf(f)
			if d, ok := f.get("description"); ok {
				ps.set("description", d)
			}
			props.set(name, ps)
		}
		s.set("items", mvMk("type", mvRaw(`"object"`), "required", req, "properties", props))
	}
	for i, k := range t.keys {
		switch k {
		case "type", "values", "min_length", "max_length", "min", "max", "items", "description", "default":
		default:
			mvWarn("unhandled key %s in decl %v", k, t.vals[i])
		}
	}
	return s
}

func mvQuoteKey(k string) string {
	if strings.HasPrefix(k, `"`) {
		return k
	}
	return `"` + k + `"`
}

func mvMk(kv ...any) *mvTbl {
	t := &mvTbl{}
	for i := 0; i < len(kv); i += 2 {
		t.set(kv[i].(string), kv[i+1])
	}
	return t
}

func mvIndexOf(t *mvTbl, k string) int {
	for i, x := range t.keys {
		if x == k {
			return i
		}
	}
	return -1
}

func mvConvert(t *mvTbl) *mvTbl {
	out := &mvTbl{multi: t.multi}
	if v, ok := t.get("description"); ok {
		out.set("description", v)
	}
	out.set("schema", mvSchemaOf(t))
	if v, ok := t.get("default"); ok {
		out.set("default", v)
	}
	return out
}

// rendering

func mvInline(n mvNode) string {
	switch n := n.(type) {
	case mvRaw:
		return string(n)
	case *mvArr:
		parts := make([]string, len(n.elems))
		for i, e := range n.elems {
			parts[i] = mvInline(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case *mvTbl:
		if len(n.keys) == 0 {
			return "{}"
		}
		parts := make([]string, len(n.keys))
		for i, k := range n.keys {
			parts[i] = k + " = " + mvInline(n.vals[i])
		}
		return "{ " + strings.Join(parts, ", ") + " }"
	}
	panic("mvNode")
}

const mvWidth = 110

func mvRender(n mvNode, indent, used int, force bool) string {
	pad := strings.Repeat(" ", indent)
	in := pad[:0] + mvInline(n)
	switch v := n.(type) {
	case mvRaw:
		return string(v)
	case *mvArr:
		if !strings.Contains(in, "\n") && used+len(in) <= mvWidth {
			return in
		}
		var b strings.Builder
		b.WriteString("[\n")
		for i, e := range v.elems {
			b.WriteString(pad + "  " + mvInline(e))
			if i < len(v.elems)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(pad + "]")
		return b.String()
	case *mvTbl:
		if !(force || v.multi) && !strings.Contains(in, "\n") && used+len(in) <= mvWidth {
			return in
		}
		if len(v.keys) == 0 {
			return "{}"
		}
		var b strings.Builder
		b.WriteString("{\n")
		for i, k := range v.keys {
			b.WriteString(pad + "  " + k + " = " + mvRender(v.vals[i], indent+2, indent+2+len(k)+3, false))
			if i < len(v.keys)-1 {
				b.WriteString(",")
			}
			b.WriteString("\n")
		}
		b.WriteString(pad + "}")
		return b.String()
	}
	panic("mvNode")
}

// file processing

var (
	mvHeaderRe = regexp.MustCompile(`^\[\[?([^\[\]]+)\]\]?\s*(#.*)?$`)
	mvKeyLine  = regexp.MustCompile(`^(\s*)((?:"[^"]*"|[A-Za-z0-9_\-]+))\s*=\s*\{`)
	mvOutLine  = regexp.MustCompile(`^(\s*)outputs\s*=\s*\{`)
	mvStepOut  = regexp.MustCompile(`^step\.("[^"]*"|[^."]+)\.outputs$`)
	mvStepOutN = regexp.MustCompile(`^step\.("[^"]*"|[^."]+)\.outputs\.("[^"]*"|[^."]+)$`)
	mvInN      = regexp.MustCompile(`^inputs\.static\.("[^"]*"|[^."]+)$`)
	mvStN      = regexp.MustCompile(`^state\.("[^"]*"|[^."]+)$`)
)

func mvHeaderKind(h string) string {
	h = strings.TrimSpace(h)
	switch {
	case h == "inputs.static", h == "state", mvStepOut.MatchString(h):
		return "A"
	case mvInN.MatchString(h), mvStN.MatchString(h), mvStepOutN.MatchString(h):
		return "C"
	}
	return ""
}

func mvProcess(text string, ext string) (string, int) {
	lines := strings.SplitAfter(text, "\n")
	var out strings.Builder
	n := 0
	mode := ""
	inRaw := false
	isEnd := func(l string) bool {
		switch ext {
		case ".go":
			return strings.Count(l, "`")%2 == 1
		case ".md":
			return strings.HasPrefix(l, "```")
		}
		return false
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		_ = inRaw
		if isEnd(l) {
			mode = ""
			out.WriteString(l)
			continue
		}
		if m := mvHeaderRe.FindStringSubmatch(strings.TrimRight(l, "\r\n")); m != nil && !strings.HasPrefix(l, " ") {
			mode = mvHeaderKind(m[1])
			out.WriteString(l)
			if mode == "C" {
				// gather body
				j := i + 1
				for j < len(lines) && mvHeaderRe.FindStringSubmatch(strings.TrimRight(lines[j], "\r\n")) == nil && !isEnd(lines[j]) {
					j++
				}
				body := strings.Join(lines[i+1:j], "")
				nb, ok := mvConvertSection(body)
				if ok {
					n++
				}
				out.WriteString(nb)
				i = j - 1
				mode = ""
			}
			continue
		}
		if m := mvOutLine.FindStringSubmatchIndex(l); m != nil {
			rest := strings.Join(lines[i:], "")
			ind := l[m[2]:m[3]]
			p := &mvParser{s: rest}
			start := strings.Index(rest, "{")
			v, end := p.value(start)
			t := v.(*mvTbl)
			changed := false
			nt := &mvTbl{multi: t.multi}
			for k, key := range t.keys {
				if d, ok := t.vals[k].(*mvTbl); ok && mvIsOld(d) {
					nt.set(key, mvConvert(d))
					changed = true
				} else {
					nt.set(key, t.vals[k])
				}
			}
			if changed {
				n++
				out.WriteString(ind + "outputs = " + mvRender(nt, len(ind), len(ind)+10, false))
				// skip consumed lines
				consumed := rest[:end]
				i += strings.Count(consumed, "\n")
				// remainder of the last line
				tail := rest[end:]
				if k := strings.Index(tail, "\n"); k >= 0 {
					out.WriteString(tail[:k+1])
				} else {
					out.WriteString(tail)
				}
				continue
			}
		}
		if mode == "A" {
			if m := mvKeyLine.FindStringSubmatchIndex(l); m != nil {
				rest := strings.Join(lines[i:], "")
				ind := l[m[2]:m[3]]
				key := l[m[4]:m[5]]
				p := &mvParser{s: rest}
				v, end := p.value(strings.Index(rest, "{"))
				if d, ok := v.(*mvTbl); ok && mvIsOld(d) {
					n++
					c := mvConvert(d)
					out.WriteString(ind + key + " = " + mvRender(c, len(ind), len(ind)+len(key)+3, false))
					consumed := rest[:end]
					i += strings.Count(consumed, "\n")
					tail := rest[end:]
					if k := strings.Index(tail, "\n"); k >= 0 {
						out.WriteString(tail[:k+1])
					} else {
						out.WriteString(tail)
					}
					continue
				}
			}
		}
		out.WriteString(l)
	}
	return out.String(), n
}

func mvConvertSection(body string) (string, bool) {
	head, trail := mvSplitTrailer(body)
	trim := strings.TrimRight(head, " \t\r\n")
	trail = head[len(trim):] + trail
	p := &mvParser{s: trim}
	t := &mvTbl{}
	i := 0
	for {
		i = p.skip(i)
		if i >= len(trim) {
			break
		}
		var key string
		key, i = p.key(i)
		i = p.skip(i)
		if trim[i] != '=' {
			mvWarn("section parse: %q", trim[i:min(len(trim), i+30)])
			return body, false
		}
		i++
		var v mvNode
		v, i = p.value(i)
		t.set(key, v)
	}
	if !mvIsOld(t) {
		return body, false
	}
	c := mvConvert(t)
	var b strings.Builder
	b.WriteString("\n"[:0])
	lead := body[:len(body)-len(strings.TrimLeft(body, "\r\n"))]
	b.WriteString(lead)
	for k, key := range c.keys {
		b.WriteString(key + " = " + mvRender(c.vals[k], 0, len(key)+3, false) + "\n")
	}
	b.WriteString(strings.TrimPrefix(trail, "\n"))
	return b.String(), true
}

// splitTrailer splits off the trailing blank and comment lines of a body.
func mvSplitTrailer(body string) (string, string) {
	lines := strings.SplitAfter(body, "\n")
	j := len(lines)
	for j > 0 {
		t := strings.TrimSpace(lines[j-1])
		if t == "" || strings.HasPrefix(t, "#") {
			j--
			continue
		}
		break
	}
	return strings.Join(lines[:j], ""), strings.Join(lines[j:], "")
}

func mvWarn(string, ...any) {}

// withSchemas moves the declarations of an example of an LRP into schema.
func withSchemas(text string) string {
	out, _ := mvProcess(text, "")
	return out
}
