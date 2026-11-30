package spec

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// EnvNamespace starts a reference to a variable of looprail's own
// environment, {{ env.<NAME> }}. Only the request fields of an api or mcp
// step may hold one, and its value is hidden from everything the step
// writes.
const EnvNamespace = "env"

func (v *validator) request(s *Step) {
	if s.Method != "" && !slices.Contains(Methods, s.Method) {
		v.add(s.Field+".method", ruleMethod, s.Method, strings.Join(Methods, ", "))
	}
	if s.Kind != KindMCP {
		return
	}
	switch {
	case s.URL == "" && s.Command == nil:
		v.add(s.Field, ruleMCPServer, "needs url or command")
	case s.URL != "" && s.Command != nil:
		v.add(s.Field, ruleMCPServer, "sets both url and command; set one")
	case s.Command != nil && s.Headers != nil:
		v.add(s.Field+".headers", ruleMCPHeaders)
	case s.URL != "" && s.Env != nil:
		v.add(s.Field+".env", ruleMCPEnv)
	}
	if s.Command != nil && len(s.Command) == 0 {
		v.add(s.Field+".command", ruleMCPCommand)
	}
	for i, arg := range s.Command {
		if arg == "" {
			v.add(fmt.Sprintf("%s.command[%d]", s.Field, i), ruleMCPCommand)
		}
	}
}

// requestRefs parses the request fields of an api or mcp step, the only
// fields where env may be referenced, and records the variables they take.
func (v *validator) requestRefs(sc scope, s *Step) {
	sc.env = true
	s.URLT = v.template(sc, s.Field+".url", s.URL)
	if s.Headers != nil {
		s.HeadersT = map[string]tmpl.Template{}
		for _, name := range sortedKeys(s.Headers) {
			s.HeadersT[name] = v.template(sc, s.Field+".headers."+tmpl.QuoteName(name), s.Headers[name])
		}
	}
	s.CommandT = make([]tmpl.Template, len(s.Command))
	for i, arg := range s.Command {
		s.CommandT[i] = v.template(sc, fmt.Sprintf("%s.command[%d]", s.Field, i), arg)
	}
	v.valueRefs(sc, s.Field+".body", s.Body)
	if s.Arguments != nil {
		v.valueRefs(sc, s.Field+".arguments", s.Arguments)
	}
	refs := map[string]bool{}
	collect := func(t tmpl.Template) {
		for _, r := range t.Refs() {
			if r.Parts[0] == EnvNamespace && len(r.Parts) == 2 {
				refs[r.Parts[1]] = true
			}
		}
	}
	collect(s.URLT)
	for _, t := range s.HeadersT {
		collect(t)
	}
	for _, t := range s.CommandT {
		collect(t)
	}
	WalkStrings(s.Body, func(text string) {
		if t, err := tmpl.Parse(text); err == nil {
			collect(t)
		}
	})
	WalkStrings(s.Arguments, func(text string) {
		if t, err := tmpl.Parse(text); err == nil {
			collect(t)
		}
	})
	s.EnvRefs = sortedKeys(refs)
}

// valueRefs checks the templates in every string of a body or arguments
// value.
func (v *validator) valueRefs(sc scope, field string, value any) {
	switch value := value.(type) {
	case string:
		v.template(sc, field, value)
	case map[string]any:
		for _, k := range sortedKeys(value) {
			v.valueRefs(sc, field+"."+tmpl.QuoteName(k), value[k])
		}
	case []any:
		for i, e := range value {
			v.valueRefs(sc, fmt.Sprintf("%s[%d]", field, i), e)
		}
	case []map[string]any:
		for i, e := range value {
			v.valueRefs(sc, fmt.Sprintf("%s[%d]", field, i), e)
		}
	}
}

// WalkStrings calls f with every string inside a body or arguments value.
func WalkStrings(value any, f func(string)) {
	switch value := value.(type) {
	case string:
		f(value)
	case map[string]any:
		for _, e := range value {
			WalkStrings(e, f)
		}
	case []any:
		for _, e := range value {
			WalkStrings(e, f)
		}
	case []map[string]any:
		for _, e := range value {
			WalkStrings(e, f)
		}
	}
}

// RenderValue renders a body or arguments value: every string is a
// template, and a string that is one reference alone takes the referenced
// value as it is, so a list or a number keeps its type.
func RenderValue(value any, r tmpl.Resolver) (any, error) {
	switch value := value.(type) {
	case string:
		t, err := tmpl.Parse(value)
		if err != nil {
			return nil, err
		}
		if ref, ok := t.Single(); ok {
			v, ok, err := r.Resolve(ref)
			switch {
			case err != nil:
				return nil, err
			case !ok:
				return nil, fmt.Errorf("%s has no value", ref)
			}
			return v, nil
		}
		return t.Plain(r)
	case map[string]any:
		out := make(map[string]any, len(value))
		for k, e := range value {
			v, err := RenderValue(e, r)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", tmpl.QuoteName(k), err)
			}
			out[k] = v
		}
		return out, nil
	case []any:
		out := make([]any, len(value))
		for i, e := range value {
			v, err := RenderValue(e, r)
			if err != nil {
				return nil, fmt.Errorf("[%d]: %w", i, err)
			}
			out[i] = v
		}
		return out, nil
	case []map[string]any:
		out := make([]any, len(value))
		for i, e := range value {
			v, err := RenderValue(e, r)
			if err != nil {
				return nil, fmt.Errorf("[%d]: %w", i, err)
			}
			out[i] = v
		}
		return out, nil
	}
	return value, nil
}

func envRef(sc scope, p []string) (*Declaration, error) {
	switch {
	case !sc.env:
		return nil, ruleEnvPlace.Err()
	case len(p) != 2 || !envName.MatchString(p[1]):
		return nil, ruleEnvForm.Err()
	}
	return typeDecl("string"), nil
}

// RenderText renders a string as a template, as plain text.
func RenderText(text string, r tmpl.Resolver) (string, error) {
	t, err := tmpl.Parse(text)
	if err != nil {
		return "", err
	}
	return t.Plain(r)
}
