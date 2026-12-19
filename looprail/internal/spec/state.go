package spec

import (
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// StateNamespace is the namespace of a reference to the run's state, as in
// {{ state.errors }}.
const StateNamespace = "state"

// state checks the entries of [state]: each is declared as an output is,
// may set a default that checks out against it, and one with no empty value must. A name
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
		errs := s.check(field)
		v.errs = append(v.errs, errs...)
		if len(errs) == 0 && s.Default == nil && !s.hasEmpty() {
			v.add(field+".default", ruleStateDefaultRequired)
		}
	}
}

// stateRef resolves state.<name> to the entry's declaration.
func (v *validator) stateRef(p []string) (*Declaration, error) {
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
func (f *File) StateDecl(name string) *Declaration {
	for i := range f.State {
		if f.State[i].Name == name {
			return &f.State[i].Declaration
		}
	}
	return nil
}

// Initial is the value the run's state starts from: the entry's default,
// or the empty value of its type.
func (s StateValue) Initial() any {
	if s.Default != nil {
		if v, err := s.Schema.Check(plain(s.Default)); err == nil {
			return v
		}
	}
	if v, ok := s.Schema.Empty(); ok {
		return v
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
		return nil, f.UndeclaredState(name)
	}
	value = Normalize(plain(value))
	switch op {
	case StateSet:
		v, err := d.Schema.Check(value)
		if err != nil {
			return nil, fmt.Errorf("state %s is %s: %w", name, describeType(d), err)
		}
		return v, nil
	case StateAppend:
		if !isArrayType(d.Schema) {
			return nil, fmt.Errorf("state %s is %s, and only a list takes append", name, describeType(d))
		}
		entries, ok := value.([]any)
		if !ok {
			return nil, fmt.Errorf("state %s: append takes a list of the entries to add, not %s", name, show(value))
		}
		was, _ := cur.([]any)
		checked, err := d.Schema.Check(append(slices.Clone(was), entries...))
		if err != nil {
			return nil, fmt.Errorf("state %s is %s: %w", name, describeType(d), err)
		}
		return checked, nil
	}
	return nil, fmt.Errorf("%q is not a change of state; use %s or %s", op, StateSet, StateAppend)
}

// UndeclaredState is the error of a read or a change of the state entry
// name, which f does not declare.
func (f *File) UndeclaredState(name string) error {
	return fmt.Errorf("state %s is not declared; %s", name, f.describeState())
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

// describeType names a declaration's type as an error about it does: an array,
// a string, one of a, b.
func describeType(d *Declaration) string {
	return typeWords(d.Schema)
}

// isArrayType tells whether the type of a schema is exactly array.
func isArrayType(s *schema.Schema) bool {
	return slices.Equal(s.Types(), []string{"array"})
}

// OutputsNamespace starts a reference to an output of the step it is
// written on, {{ outputs.<output> }}. Only a value of state_update may hold
// one.
const OutputsNamespace = "outputs"

// StateUpdates is a step's state_update table: which of its outputs go into
// the run's state once it ends.
type StateUpdates struct {
	Set    map[string]string   `toml:"set"`
	Append []map[string]string `toml:"append"`
}

// StateUpdate is one change a step's state_update makes: Op, StateSet or
// StateAppend, on the state entry State of the file the step is written in,
// with the value of the step's output Output. Field names it in errors, as
// step.checks.state_update.append[0].failures.
type StateUpdate struct {
	Op     string
	State  string
	Output string
	Field  string
}

// Value is what File.ChangeState takes to apply the update with the
// output's value out: out itself to set; to append, the items of a list,
// or a list holding out alone for any other value.
func (u StateUpdate) Value(out any) any {
	if u.Op != StateAppend {
		return out
	}
	out = plain(out)
	if l, ok := out.([]any); ok {
		return l
	}
	return []any{out}
}

// ApplyUpdate checks the update with the output's value out against the
// state's declaration, and returns the value it leaves, given the value cur
// the entry holds now. An error names the update, the state and the rule.
func (f *File) ApplyUpdate(cur any, u StateUpdate, out any) (any, error) {
	v, err := f.ChangeState(cur, u.Op, u.State, u.Value(out))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", u.Field, err)
	}
	return v, nil
}

// stateUpdate checks a step's state_update and lists its changes in s.Updates,
// in the order they apply: set first, by state name, then each entry of
// append in order, by state name within it. The outputs of a looprail step
// whose looprail has not loaded are checked once it has.
func (v *validator) stateUpdate(s *Step) {
	s.Updates = nil
	u := s.StateUpdate
	if u == nil {
		return
	}
	field := s.Field + ".state_update"
	if u.Set == nil && u.Append == nil {
		v.add(field, ruleStateUpdateEmpty, "needs set, append or both")
	}
	if u.Set != nil && len(u.Set) == 0 {
		v.add(field+".set", ruleStateUpdateEmpty, "is empty; name a state and the output it takes")
	}
	if len(u.Set) > 0 && s.ForEach != "" {
		v.add(field+".set", ruleStateUpdateForEach)
	}
	for _, name := range sortedKeys(u.Set) {
		v.update(s, StateUpdate{Op: StateSet, State: name, Field: field + ".set." + tmpl.QuoteName(name)}, u.Set[name])
	}
	if u.Append != nil && len(u.Append) == 0 {
		v.add(field+".append", ruleStateUpdateEmpty, "is empty; list at least one entry")
	}
	for i, entry := range u.Append {
		at := fmt.Sprintf("%s.append[%d]", field, i)
		if len(entry) == 0 {
			v.add(at, ruleStateUpdateEmpty, "is empty; name a state and the output it takes")
		}
		for _, name := range sortedKeys(entry) {
			v.update(s, StateUpdate{Op: StateAppend, State: name, Field: at + "." + tmpl.QuoteName(name)}, entry[name])
		}
	}
}

func (v *validator) update(s *Step, u StateUpdate, value string) {
	st := v.f.StateDecl(u.State)
	if st == nil {
		v.add(u.Field, ruleStateUpdateState, u.State, v.f.describeState())
	}
	out, ok := v.updateOutput(s, u.Field, value)
	if !ok || st == nil {
		return
	}
	u.Output = out
	s.Updates = append(s.Updates, u)
	if u.Op == StateAppend && !isArrayType(st.Schema) {
		v.add(u.Field, ruleStateUpdateAppend, stateName(u.State), describeType(st))
		return
	}
	d := s.Out[out]
	if d == nil {
		return
	}
	if err := fitsState(u, d, st); err != nil {
		v.errs = append(v.errs, atErr(u.Field, "", err))
	}
}

// updateOutput reads a value of state_update, one {{ outputs.<output> }}
// reference, and returns the output it names.
func (v *validator) updateOutput(s *Step, field, value string) (string, bool) {
	t, err := tmpl.Parse(value)
	if err != nil {
		v.errs = append(v.errs, atErr(field, "", err))
		return "", false
	}
	r, ok := t.Single()
	if !ok || r.Parts[0] != OutputsNamespace || len(r.Parts) != 2 {
		v.add(field, ruleStateUpdateValue)
		return "", false
	}
	out := r.Parts[1]
	if s.Kind == KindLooprail && s.Child == nil {
		return out, true
	}
	if _, ok := s.Out[out]; !ok {
		v.errs = append(v.errs, atErr(field, "{{ "+r.String()+" }}: ", ruleNoSuchOutput.Err(s.Name, out, describeOutputs(s))))
		return "", false
	}
	return out, true
}

func stateName(name string) string { return "state " + tmpl.QuoteName(name) }

// fitsState says why the output's declaration out cannot go into the
// state's declaration st by the update's op.
func fitsState(u StateUpdate, out, st *Declaration) error {
	outName, stName := OutputsNamespace+"."+tmpl.QuoteName(u.Output), stateName(u.State)
	if u.Op == StateAppend && out.Schema.Kind() != schema.KindArray {
		if k := out.Schema.Kind(); itemFields(st.Schema) != nil && k != schema.KindUnknown && k != schema.KindObject {
			return ruleStateUpdateAppendItems.Err(outName, describeType(out), stName)
		}
		return nil
	}
	return fits(outName, stName, out.Schema, st.Schema)
}

// fits says why a value declared by out cannot stand where st declares one:
// another type, an enum value st lacks, items of another type, or a field
// st's items declare that out's items lack or type otherwise. A side that
// declares no type, or no items, is not compared.
func fits(outName, stName string, out, st *schema.Schema) error {
	outKind, stKind := out.Kind(), st.Kind()
	svals, sHas := st.Values()
	ovals, oHas := out.Values()
	wholeOut, wholeSt := slices.Equal(out.Types(), []string{"number"}), slices.Equal(st.Types(), []string{"integer"})
	switch {
	case outKind == schema.KindUnknown:
		return nil
	case stKind != schema.KindUnknown && outKind != stKind, sHas && !oHas, wholeOut && wholeSt:
		return ruleStateUpdateType.Err(outName, typeWords(out), stName, typeWords(st))
	case sHas && oHas:
		for _, val := range ovals {
			if !slices.ContainsFunc(svals, func(x any) bool { return reflect.DeepEqual(x, val) }) {
				return ruleStateUpdateEnum.Err(outName, valueTexts([]any{val})[0], stName, strings.Join(valueTexts(svals), ", "))
			}
		}
	case outKind == schema.KindArray:
		if oi, si := out.Items(), st.Items(); oi != nil && si != nil {
			if err := fits("each item of "+outName, "each item of "+stName, oi, si); err != nil {
				return err
			}
		}
		outItems, stItems := itemFields(out), itemFields(st)
		if outItems == nil || stItems == nil {
			return nil
		}
		for _, f := range sortedKeys(stItems) {
			o := outItems[f]
			if o == nil {
				return ruleStateUpdateItemField.Err(outName, f, stName)
			}
			of := fmt.Sprintf("the field %s of the items of %s", tmpl.QuoteName(f), outName)
			sf := fmt.Sprintf("the field %s of the items of %s", tmpl.QuoteName(f), stName)
			if err := fits(of, sf, o.Schema, stItems[f].Schema); err != nil {
				return err
			}
		}
	}
	return nil
}

// hasEmpty tells whether the entry can start from the empty value of its type:
// its schema has exactly one type, and the empty value of that type passes it.
func (s StateValue) hasEmpty() bool {
	v, ok := s.Schema.Empty()
	if !ok {
		return false
	}
	_, err := s.Schema.Check(v)
	return err == nil
}
