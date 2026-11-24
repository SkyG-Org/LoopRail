package spec

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// StateNamespace is the namespace of a reference to the run's state, as in
// {{ state.errors }}.
const StateNamespace = "state"

// state checks the entries of [state]: each is declared as an output is,
// may set a default that checks out against it, and an enum must. A name
// may not be an input's or a step's.
func (v *validator) state() {
	for i := range v.f.State {
		s := &v.f.State[i]
		field := StateNamespace + "." + tmpl.QuoteName(s.Name)
		v.description(field, s.Description)
		switch {
		case slices.ContainsFunc(v.f.Static, func(in Input) bool { return in.Name == s.Name }),
			slices.ContainsFunc(v.f.Derived, func(d Derived) bool { return d.Name == s.Name }):
			v.add(field, ruleStateNameTaken, s.Name, "an input")
		case v.byName[s.Name] != nil:
			v.add(field, ruleStateNameTaken, s.Name, "a step")
		}
		s.Default = plain(s.Default)
		errs := s.check(OutputTypes)
		for _, e := range errs {
			v.errs = append(v.errs, e.under(field+"."))
		}
		if len(errs) == 0 && s.Type == "enum" && s.Default == nil {
			v.add(field+".default", ruleStateEnumDefault)
		}
	}
}

// stateRef resolves state.<name> to the entry's declaration.
func (v *validator) stateRef(p []string) (*Decl, error) {
	if len(p) != 2 {
		return nil, ruleStateForm.Err()
	}
	if d := v.f.StateDecl(p[1]); d != nil {
		return d, nil
	}
	return nil, ruleNoSuchState.Err(p[1])
}

// plain turns the lists of tables TOML decodes a default into, such as
// []map[string]any, into the []any a list's value is.
func plain(v any) any {
	switch v := v.(type) {
	case []map[string]any:
		out := make([]any, len(v))
		for i, m := range v {
			out[i] = plain(m)
		}
		return out
	case []any:
		for i, e := range v {
			v[i] = plain(e)
		}
	case map[string]any:
		for k, e := range v {
			v[k] = plain(e)
		}
	}
	return v
}

// StateDecl is the declaration of the state entry name, nil when the file
// declares none of that name.
func (f *File) StateDecl(name string) *Decl {
	for i := range f.State {
		if f.State[i].Name == name {
			return &f.State[i].Decl
		}
	}
	return nil
}

// Initial is the value the run's state starts from: the entry's default,
// or the empty value of its type.
func (s StateValue) Initial() any {
	if s.Default != nil {
		if v, err := s.Check(s.Default); err == nil {
			return Normalize(v)
		}
	}
	switch s.Type {
	case "bool":
		return false
	case "int":
		return int64(0)
	case "float":
		return float64(0)
	case "list":
		return []any{}
	}
	return ""
}

// InitialState is the state a run of the file starts from.
func (f *File) InitialState() map[string]any {
	out := make(map[string]any, len(f.State))
	for _, s := range f.State {
		out[s.Name] = s.Initial()
	}
	return out
}

// StateOps are the two ways a step changes the state: set replaces a
// value, and append adds entries to a list.
const (
	StateSet    = "set"
	StateAppend = "append"
)

// ChangeState checks a change of the state entry name against its
// declaration and returns the value it leaves, given the value cur the
// entry holds now. Set takes the new value, and append a list of the
// entries to add. A change that fails says which entry and which rule,
// and leaves cur as it was.
func (f *File) ChangeState(cur any, op, name string, value any) (any, error) {
	d := f.StateDecl(name)
	if d == nil {
		return nil, fmt.Errorf("state %s is not declared; %s", name, f.describeState())
	}
	value = Normalize(plain(value))
	switch op {
	case StateSet:
		v, err := d.Check(value)
		if err != nil {
			return nil, fmt.Errorf("state %s is %s: %w", name, describeType(d), err)
		}
		return Normalize(v), nil
	case StateAppend:
		if d.Type != "list" {
			return nil, fmt.Errorf("state %s is %s, and only a list takes append", name, describeType(d))
		}
		entries, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("state %s: append takes a list of the entries to add, not %s", name, show(value))
		}
		checked, err := d.Check(entries)
		if err != nil {
			return nil, fmt.Errorf("state %s is %s: %w", name, describeType(d), err)
		}
		was, _ := cur.([]any)
		return append(slices.Clone(was), checked.([]any)...), nil
	}
	return nil, fmt.Errorf("%q is not a change of state; use %s or %s", op, StateSet, StateAppend)
}

func (f *File) describeState() string {
	if len(f.State) == 0 {
		return "the looprail declares no state"
	}
	names := make([]string, len(f.State))
	for i, s := range f.State {
		names[i] = s.Name
	}
	return "the looprail declares " + strings.Join(names, ", ")
}

// describeType names a declaration's type as an error about it does: a
// list, an int, an enum of a, b.
func describeType(d *Decl) string {
	if d.Type == "enum" {
		return "an enum of " + strings.Join(d.Values, ", ")
	}
	return article(d.Type)
}
