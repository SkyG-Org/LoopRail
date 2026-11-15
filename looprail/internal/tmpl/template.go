package tmpl

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Segment is literal text, or a reference when Ref is set.
type Segment struct {
	Text string
	Ref  *Ref
}

type Template []Segment

// Resolver looks a reference up. ok is false when the reference names
// something that has no value yet, such as an output of a skipped step.
type Resolver interface {
	Resolve(Ref) (value any, ok bool, err error)
}

// Parse splits s into text and references. Each {{ }} holds one reference.
func Parse(s string) (Template, error) {
	var t Template
	for {
		open := strings.Index(s, "{{")
		if open < 0 {
			break
		}
		end := strings.Index(s[open:], "}}")
		if end < 0 {
			return nil, ruleUnclosed.Err(open + 1)
		}
		e, err := ParseExpr(s[open+2 : open+end])
		if err != nil {
			return nil, fmt.Errorf("{{%s}}: %w", s[open+2:open+end], err)
		}
		r, ok := e.(RefExpr)
		if !ok {
			return nil, ruleExpression.Err(s[open+2 : open+end])
		}
		if open > 0 {
			t = append(t, Segment{Text: s[:open]})
		}
		t = append(t, Segment{Ref: &r.Ref})
		s = s[open+end+2:]
	}
	if s != "" {
		t = append(t, Segment{Text: s})
	}
	return t, nil
}

// ParseWhen parses a when field, which is one {{ }} block holding an
// expression.
func ParseWhen(s string) (Expr, error) {
	inner := strings.TrimSpace(s)
	if !strings.HasPrefix(inner, "{{") || !strings.HasSuffix(inner, "}}") || strings.Count(inner, "{{") != 1 {
		return nil, ruleWhenForm.Err()
	}
	return ParseExpr(inner[2 : len(inner)-2])
}

// Single returns the reference when the template is exactly one reference,
// allowing surrounding spaces.
func (t Template) Single() (Ref, bool) {
	var ref *Ref
	for _, s := range t {
		switch {
		case s.Ref != nil && ref == nil:
			ref = s.Ref
		case s.Ref == nil && strings.TrimSpace(s.Text) == "":
		default:
			return Ref{}, false
		}
	}
	if ref == nil {
		return Ref{}, false
	}
	return *ref, true
}

func (t Template) Refs() []Ref {
	var refs []Ref
	for _, s := range t {
		if s.Ref != nil {
			refs = append(refs, *s.Ref)
		}
	}
	return refs
}

func lookup(r Resolver, ref Ref) (any, error) {
	v, ok, err := r.Resolve(ref)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("%s has no value", ref)
	}
	return v, nil
}

// Plain renders the template as text. A list or an object is written as
// JSON.
func (t Template) Plain(r Resolver) (string, error) {
	var b strings.Builder
	for _, s := range t {
		if s.Ref == nil {
			b.WriteString(s.Text)
			continue
		}
		v, err := lookup(r, *s.Ref)
		if err != nil {
			return "", err
		}
		text, err := plainText(v)
		if err != nil {
			return "", fmt.Errorf("%s: %w", s.Ref, err)
		}
		b.WriteString(text)
	}
	return b.String(), nil
}

func plainText(v any) (string, error) {
	switch v.(type) {
	case []any, map[string]any:
		b, err := json.Marshal(v)
		return string(b), err
	}
	return Text(v)
}

// Text writes a scalar value as text.
func Text(v any) (string, error) {
	switch v := v.(type) {
	case string:
		return v, nil
	case bool:
		return strconv.FormatBool(v), nil
	case int64:
		return strconv.FormatInt(v, 10), nil
	case int:
		return strconv.Itoa(v), nil
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), nil
	case json.Number:
		return v.String(), nil
	}
	return "", fmt.Errorf("a %T is not a single value", v)
}
