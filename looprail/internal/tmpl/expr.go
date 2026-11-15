// Package tmpl parses the {{ }} references and the small when-expression
// language of a looprail file, and renders them.
package tmpl

import (
	"strconv"
	"strings"
)

// Ref is a dotted reference such as steps.code.outputs.message. A part that
// is not a plain name is written in double quotes: steps."needs work".status.
type Ref struct {
	Parts []string
}

func (r Ref) String() string {
	parts := make([]string, len(r.Parts))
	for i, p := range r.Parts {
		parts[i] = QuoteName(p)
	}
	return strings.Join(parts, ".")
}

// QuoteName returns name as it is written in a reference or a field path.
func QuoteName(name string) string {
	if name != "" && strings.IndexFunc(name, func(r rune) bool { return !isNameRune(r) }) < 0 {
		return name
	}
	return strconv.Quote(name)
}

type Expr interface{ expr() }

// Lit is a literal: a string, an int64, a float64 or a bool.
type Lit struct{ Value any }

type RefExpr struct{ Ref Ref }

type Not struct{ X Expr }

// Binary is one of ==, !=, && and ||.
type Binary struct {
	Op   string
	L, R Expr
}

func (Lit) expr()     {}
func (RefExpr) expr() {}
func (Not) expr()     {}
func (Binary) expr()  {}

// ParseExpr parses the inside of a {{ }} block.
func ParseExpr(s string) (Expr, error) {
	p := &parser{s: s}
	e, err := p.or()
	if err != nil {
		return nil, err
	}
	p.space()
	if p.i < len(p.s) {
		return nil, ruleUnexpected.Err(p.s[p.i:], p.i+1)
	}
	return e, nil
}

type parser struct {
	s string
	i int
}

func (p *parser) space() {
	for p.i < len(p.s) && (p.s[p.i] == ' ' || p.s[p.i] == '\t' || p.s[p.i] == '\n' || p.s[p.i] == '\r') {
		p.i++
	}
}

func (p *parser) take(op string) bool {
	p.space()
	if strings.HasPrefix(p.s[p.i:], op) {
		p.i += len(op)
		return true
	}
	return false
}

func (p *parser) or() (Expr, error) {
	l, err := p.and()
	for err == nil && p.take("||") {
		var r Expr
		r, err = p.and()
		l = Binary{Op: "||", L: l, R: r}
	}
	return l, err
}

func (p *parser) and() (Expr, error) {
	l, err := p.not()
	for err == nil && p.take("&&") {
		var r Expr
		r, err = p.not()
		l = Binary{Op: "&&", L: l, R: r}
	}
	return l, err
}

func (p *parser) not() (Expr, error) {
	p.space()
	if strings.HasPrefix(p.s[p.i:], "!") && !strings.HasPrefix(p.s[p.i:], "!=") {
		p.i++
		x, err := p.not()
		return Not{X: x}, err
	}
	return p.cmp()
}

func (p *parser) cmp() (Expr, error) {
	l, err := p.primary()
	if err != nil {
		return nil, err
	}
	for _, op := range []string{"==", "!="} {
		if p.take(op) {
			r, err := p.primary()
			return Binary{Op: op, L: l, R: r}, err
		}
	}
	return l, nil
}

func (p *parser) primary() (Expr, error) {
	p.space()
	if p.i >= len(p.s) {
		return nil, ruleEndsEarly.Err()
	}
	c := p.s[p.i]
	switch {
	case c == '(':
		p.i++
		e, err := p.or()
		if err != nil {
			return nil, err
		}
		if !p.take(")") {
			return nil, ruleParen.Err(p.i + 1)
		}
		return e, nil
	case c == '\'' || c == '"':
		s, err := p.quoted()
		return Lit{Value: s}, err
	case c == '-' || c >= '0' && c <= '9':
		return p.number()
	case isNameStart(rune(c)):
		return p.ref()
	}
	return nil, ruleUnexpected.Err(p.s[p.i:], p.i+1)
}

func (p *parser) quoted() (string, error) {
	q := p.s[p.i]
	end := strings.IndexByte(p.s[p.i+1:], q)
	if end < 0 {
		return "", ruleString.Err(p.i + 1)
	}
	s := p.s[p.i+1 : p.i+1+end]
	p.i += end + 2
	return s, nil
}

func (p *parser) number() (Expr, error) {
	start := p.i
	p.i++
	for p.i < len(p.s) && strings.IndexByte("0123456789.eE+-", p.s[p.i]) >= 0 {
		p.i++
	}
	text := p.s[start:p.i]
	if n, err := strconv.ParseInt(text, 10, 64); err == nil {
		return Lit{Value: n}, nil
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil {
		return nil, ruleNumber.Err(text)
	}
	return Lit{Value: f}, nil
}

func (p *parser) name() string {
	start := p.i
	for p.i < len(p.s) && isNameRune(rune(p.s[p.i])) {
		p.i++
	}
	return p.s[start:p.i]
}

func (p *parser) ref() (Expr, error) {
	first := p.name()
	switch first {
	case "true":
		return Lit{Value: true}, nil
	case "false":
		return Lit{Value: false}, nil
	}
	parts := []string{first}
	for p.i < len(p.s) && p.s[p.i] == '.' {
		p.i++
		if p.i < len(p.s) && p.s[p.i] == '"' {
			s, err := p.quoted()
			if err != nil {
				return nil, err
			}
			parts = append(parts, s)
			continue
		}
		part := p.name()
		if part == "" {
			return nil, ruleName.Err(p.i + 1)
		}
		parts = append(parts, part)
	}
	return RefExpr{Ref: Ref{Parts: parts}}, nil
}

func isNameStart(r rune) bool {
	return r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
}

func isNameRune(r rune) bool {
	return isNameStart(r) || r == '-' || r >= '0' && r <= '9'
}
