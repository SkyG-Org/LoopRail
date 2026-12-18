package spec

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

var listDecl = typeDecl("array")

// scope is what a step's references may see.
type scope struct {
	step *Step
	each bool
	// fields are what the items of the step's for_each list are known to
	// hold, and closed is set when they hold nothing else.
	fields map[string]*Declaration
	closed bool
	// item is the schema of an item of the list, when it is known.
	item *schema.Schema
	// env is set in the request fields of an api or mcp step, the only
	// place an env reference may go.
	env bool
}

func (v *validator) refs(s *Step) {
	s.templates = nil
	sc := scope{step: s}
	if s.ForEach != "" {
		v.forEach(s, &sc)
	}
	if s.When != "" {
		e, err := tmpl.ParseWhen(s.When)
		if err != nil {
			v.errs = append(v.errs, atErr(s.Field+".when", "", err))
		} else if t := v.exprType(sc, s.Field+".when", e); t != "" && t != string(schema.KindBoolean) {
			v.add(s.Field+".when", ruleWhenNotBool)
		} else {
			s.WhenExpr = e
		}
	}
	s.CwdT = v.template(sc, s.Field+".cwd", s.Cwd)
	s.AskT = v.template(sc, s.Field+".ask", s.Ask)
	s.StateT = v.template(sc, s.Field+".state", s.State)
	s.Commands = v.commands(sc, s.Field+".run", s.Run)
	if s.Brief != "" {
		if text, ok := v.readBrief(s.Field+".brief", s.Brief); ok {
			s.BriefText = text
			s.BriefT = v.template(sc, s.Field+".brief", text)
		}
	}
	if s.Kind == KindAPI || s.Kind == KindMCP {
		v.requestRefs(sc, s)
	}
	if s.Kind == KindHuman && s.Input != nil {
		v.humanRefs(sc, s)
	}
	if s.Kind == KindScript && s.ScriptInput != nil {
		v.scriptRefs(sc, s.Field+".input", s.ScriptInput)
	}
	if s.Kind == KindWait && s.Until != nil {
		v.waitRefs(sc, s)
	}
}

// commands parses a list of shell commands, a shell step's run or a wait
// step's until.command, each a template under the shell quoting rules.
func (v *validator) commands(sc scope, field string, run []string) []tmpl.Template {
	out := make([]tmpl.Template, len(run))
	for i, c := range run {
		at := fmt.Sprintf("%s[%d]", field, i)
		out[i] = v.template(sc, at, c)
		if err := out[i].CheckShell(); err != nil {
			v.errs = append(v.errs, atErr(at, "", err))
		}
	}
	return out
}

func (v *validator) forEach(s *Step, sc *scope) {
	field := s.Field + ".for_each"
	t, err := tmpl.Parse(s.ForEach)
	if err != nil {
		v.errs = append(v.errs, atErr(field, "", err))
		return
	}
	r, ok := t.Single()
	if !ok {
		v.add(field, ruleForEachSingle)
		return
	}
	d, ok := v.listRef(s, field, r, func() { v.add(field, ruleForEachList, r) })
	if !ok {
		return
	}
	s.ForEachRef = &r
	sc.each = true
	if d == nil {
		return
	}
	sc.item = d.Schema.Items()
	sc.fields, sc.closed = v.itemShape(r)
}

// listRef checks r as one reference to a list, by the rules of a for_each
// reference: it resolves from step s, and names an array. notList reports
// one that names something else. The declaration is nil when what r names
// is not known until the looprail it comes from loads.
func (v *validator) listRef(s *Step, field string, r tmpl.Ref, notList func()) (*Declaration, bool) {
	d, ok := v.ref(scope{step: s}, field, r)
	if !ok {
		return nil, false
	}
	if d == nil && v.unloaded(r) {
		return nil, true
	}
	if d == nil || !isArray(d) {
		notList()
		return nil, false
	}
	return d, true
}

func (v *validator) template(sc scope, field, text string) tmpl.Template {
	if text == "" {
		return nil
	}
	t, err := tmpl.Parse(text)
	if err != nil {
		v.errs = append(v.errs, atErr(field, "", err))
		return nil
	}
	for _, r := range t.Refs() {
		v.ref(sc, field, r)
	}
	sc.step.templates = append(sc.step.templates, t)
	return t
}

// ref checks that a reference resolves from the step and returns its
// declaration when its type is known.
func (v *validator) ref(sc scope, field string, r tmpl.Ref) (*Declaration, bool) {
	d, err := v.resolve(sc, r)
	if err != nil {
		v.errs = append(v.errs, atErr(field, "{{ "+r.String()+" }}: ", err))
		return nil, false
	}
	return d, true
}

func (v *validator) resolve(sc scope, r tmpl.Ref) (*Declaration, error) {
	p := r.Parts
	switch p[0] {
	case "inputs":
		return v.input(p)
	case "steps":
		return v.stepRef(sc, p)
	case StateNamespace:
		return v.stateRef(p)
	case "each":
		if !sc.each {
			return nil, ruleEachOutside.Err()
		}
		return eachField(sc, p)
	case EnvNamespace:
		return envRef(sc, p)
	case OutputsNamespace:
		return nil, ruleOutputsPlace.Err()
	}
	return nil, ruleNamespace.Err(p[0])
}

func (v *validator) input(p []string) (*Declaration, error) {
	if len(p) != 2 {
		return nil, ruleInputForm.Err()
	}
	for i := range v.f.Static {
		if v.f.Static[i].Name == p[1] {
			return &v.f.Static[i].Declaration, nil
		}
	}
	if slices.ContainsFunc(v.f.Derived, func(d Derived) bool { return d.Name == p[1] }) {
		return typeDecl("string"), nil
	}
	return nil, ruleNoSuchInput.Err(p[1])
}

func (v *validator) stepRef(sc scope, p []string) (*Declaration, error) {
	if len(p) < 3 {
		return nil, ruleStepRefForm.Err()
	}
	target := v.byName[p[1]]
	switch {
	case target == nil:
		return nil, ruleNoSuchStep.Err(p[1])
	case !v.upstream[sc.step.Name][target.Name]:
		return nil, ruleUnreachable.Err(p[1])
	}
	if p[2] != "outputs" {
		if len(p) > 3 {
			return nil, ruleStepFieldParts.Err(p[2])
		}
		switch p[2] {
		case "status":
			return statusDecl(), nil
		case "loops":
			return typeDecl("integer"), nil
		case "accepted":
			return typeDecl("boolean"), nil
		}
		return nil, ruleStepField.Err(p[2])
	}
	return stepOutput(target, p)
}

// stepOutput resolves steps.<name>.outputs, or one output of it. An output
// of a looprail step whose looprail has not loaded is accepted, with no
// declaration: LoadRuns checks it once the looprail loads.
func stepOutput(target *Step, p []string) (*Declaration, error) {
	if target.ForEach != "" {
		if len(p) > 3 {
			return nil, ruleForEachOutputs.Err(p[1])
		}
		return listDecl, nil
	}
	if len(p) != 4 {
		return nil, ruleOutputForm.Err(tmpl.QuoteName(p[1]))
	}
	if target.Kind == KindLooprail && target.Child == nil {
		return nil, nil
	}
	d, ok := target.Out[p[3]]
	if !ok {
		return nil, ruleNoSuchOutput.Err(p[1], p[3], describeOutputs(target))
	}
	return d, nil
}

func describeOutputs(s *Step) string {
	if len(s.Out) == 0 {
		return "none"
	}
	return strings.Join(sortedKeys(s.Out), ", ")
}

// exprType checks a when expression and returns its type: boolean, string,
// number, array, object, or "" when it is not known until the run.
func (v *validator) exprType(sc scope, field string, e tmpl.Expr) string {
	switch e := e.(type) {
	case tmpl.Lit:
		return litType(e.Value)
	case tmpl.RefExpr:
		d, ok := v.ref(sc, field, e.Ref)
		if !ok || d == nil {
			return ""
		}
		return declType(d)
	case tmpl.Not:
		v.boolOperand(sc, field, "!", e.X)
		return string(schema.KindBoolean)
	case tmpl.Binary:
		if e.Op == "&&" || e.Op == "||" {
			v.boolOperand(sc, field, e.Op, e.L)
			v.boolOperand(sc, field, e.Op, e.R)
			return string(schema.KindBoolean)
		}
		v.compare(sc, field, e)
		return string(schema.KindBoolean)
	}
	return ""
}

func (v *validator) boolOperand(sc scope, field, op string, e tmpl.Expr) {
	if t := v.exprType(sc, field, e); t != "" && t != string(schema.KindBoolean) {
		v.add(field, ruleWhenOperand, op, article(t))
	}
}

// compare checks an == or != comparison: both sides must be of one type,
// and a choice or enum compared with a literal must name one of its values.
func (v *validator) compare(sc scope, field string, e tmpl.Binary) {
	lt, rt := v.exprType(sc, field, e.L), v.exprType(sc, field, e.R)
	if lt != "" && rt != "" && lt != rt {
		v.add(field, ruleWhenTypes, e.Op, article(lt), article(rt))
		return
	}
	for _, pair := range [][2]tmpl.Expr{{e.L, e.R}, {e.R, e.L}} {
		ref, isRef := pair[0].(tmpl.RefExpr)
		lit, isLit := pair[1].(tmpl.Lit)
		if !isRef || !isLit {
			continue
		}
		d, err := v.resolve(sc, ref.Ref)
		if err != nil || d == nil {
			continue
		}
		values, ok := d.Schema.Values()
		if !ok {
			continue
		}
		if s, ok := lit.Value.(string); ok && !hasValue(values, s) {
			v.add(field, ruleWhenEnum, s, ref.Ref, strings.Join(valueTexts(values), ", "))
		}
	}
}

func litType(v any) string {
	switch v.(type) {
	case string:
		return "string"
	case bool:
		return string(schema.KindBoolean)
	}
	return "number"
}

func declType(d *Declaration) string {
	return string(d.Schema.Kind())
}

// isArray tells whether a value of the declaration may be an array: its type is
// array, or not known.
func isArray(d *Declaration) bool {
	k := d.Schema.Kind()
	return k == schema.KindArray || k == schema.KindUnknown
}

type inputValues map[string]any

func (in inputValues) Resolve(r tmpl.Ref) (any, bool, error) {
	if len(r.Parts) != 2 || r.Parts[0] != "inputs" {
		return nil, false, fmt.Errorf("%s is not an input", r)
	}
	v, ok := in[r.Parts[1]]
	return v, ok, nil
}

// Derive computes the derived inputs from the static ones and returns both.
func (f *File) Derive(static map[string]any) (map[string]any, error) {
	all := make(map[string]any, len(static)+len(f.Derived))
	for k, v := range static {
		all[k] = v
	}
	for _, d := range f.Derived {
		text, err := d.T.Plain(inputValues(static))
		if err != nil {
			return nil, fmt.Errorf("inputs.derived.%s: %w", tmpl.QuoteName(d.Name), err)
		}
		all[d.Name] = text
	}
	return all, nil
}

// itemShape works out what the items of a for_each list hold: the items
// of a list output declare theirs with items, and the entries of a for_each
// step hold its source's item fields plus its own outputs. The shape is
// closed only when every field is declared.
func (v *validator) itemShape(r tmpl.Ref) (map[string]*Declaration, bool) {
	p := r.Parts
	if p[0] == StateNamespace && len(p) == 2 {
		if d := v.f.StateDecl(p[1]); d != nil {
			if fields := itemFields(d.Schema); fields != nil {
				return fields, true
			}
		}
		return nil, false
	}
	if p[0] != "steps" || len(p) < 3 || v.byName[p[1]] == nil {
		return nil, false
	}
	src := v.byName[p[1]]
	if len(p) == 4 {
		if d := src.Out[p[3]]; d != nil {
			if fields := itemFields(d.Schema); fields != nil {
				return fields, true
			}
		}
		return nil, false
	}
	fields, closed := map[string]*Declaration{}, false
	if t, err := tmpl.Parse(src.ForEach); err == nil {
		if ref, ok := t.Single(); ok {
			var from map[string]*Declaration
			from, closed = v.itemShape(ref)
			for k, d := range from {
				fields[k] = d
			}
		}
	}
	maps.Copy(fields, src.Out)
	return fields, closed && !v.unloaded(r)
}

// itemFields lists the properties of the items of an array schema, or nil when
// the items name none: no field is then known not to exist.
func itemFields(arr *schema.Schema) map[string]*Declaration {
	props := arr.Items().Properties()
	if len(props) == 0 {
		return nil
	}
	out := make(map[string]*Declaration, len(props))
	for _, p := range props {
		out[p.Name] = &Declaration{Schema: p.Schema}
	}
	return out
}

// unloaded tells whether r names a looprail step whose looprail has not
// loaded yet, so what its outputs are is not known.
func (v *validator) unloaded(r tmpl.Ref) bool {
	p := r.Parts
	if p[0] != "steps" || len(p) < 2 {
		return false
	}
	s := v.byName[p[1]]
	return s != nil && s.Kind == KindLooprail && s.Child == nil
}

// fileOutputs checks the entries of [outputs]: each has a description, and
// its from is one reference to the outputs of a step of the file, or to an
// entry of its state.
func (v *validator) fileOutputs() {
	for i := range v.f.Outputs {
		o := &v.f.Outputs[i]
		field := "outputs." + tmpl.QuoteName(o.Name)
		v.description(field, o.Description)
		v.outputFrom(field+".from", o)
	}
}

func (v *validator) outputFrom(field string, o *Output) {
	t, err := tmpl.Parse(o.From)
	if err != nil {
		v.errs = append(v.errs, atErr(field, "", err))
		return
	}
	r, ok := t.Single()
	if ok && r.Parts[0] == OutputsNamespace {
		v.errs = append(v.errs, atErr(field, "{{ "+r.String()+" }}: ", ruleOutputsPlace.Err()))
		return
	}
	if ok && r.Parts[0] == StateNamespace {
		d, err := v.stateRef(r.Parts)
		if err != nil {
			v.errs = append(v.errs, atErr(field, "{{ "+r.String()+" }}: ", err))
			return
		}
		o.Ref, o.Declaration = r, d
		return
	}
	if !ok || r.Parts[0] != "steps" || len(r.Parts) < 3 || r.Parts[2] != "outputs" {
		v.add(field, ruleOutputFrom)
		return
	}
	target := v.byName[r.Parts[1]]
	if target == nil {
		v.errs = append(v.errs, atErr(field, "{{ "+r.String()+" }}: ", ruleNoSuchStep.Err(r.Parts[1])))
		return
	}
	d, err := stepOutput(target, r.Parts)
	if err != nil {
		v.errs = append(v.errs, atErr(field, "{{ "+r.String()+" }}: ", err))
		return
	}
	o.Ref, o.Declaration = r, d
}

// outputDecls declares what each entry of [outputs] holds, as the looprail
// step that runs the file reads it.
func (f *File) outputDecls() map[string]*Declaration {
	out := map[string]*Declaration{}
	for _, o := range f.Outputs {
		d := Declaration{}
		if o.Declaration != nil {
			d = *o.Declaration
		}
		d.Description = o.Description
		out[o.Name] = &d
	}
	return out
}

func eachField(sc scope, p []string) (*Declaration, error) {
	if len(p) == 1 {
		if sc.item == nil {
			return nil, nil
		}
		return &Declaration{Schema: sc.item}, nil
	}
	d, ok := sc.fields[p[1]]
	switch {
	case ok && len(p) > 2:
		return nil, ruleEachFieldParts.Err(tmpl.QuoteName(p[1]), refTypeName(d.Schema))
	case !ok && sc.closed:
		return nil, ruleNoSuchItem.Err(p[1], strings.Join(sortedKeys(sc.fields), ", "))
	}
	return d, nil
}

// Refs lists the references the step's templates and its when expression
// hold, the for_each source included, once the file has loaded. A reference
// may appear more than once. The templates are the ones the validator
// checked, so a templated field the validator learns is listed here too.
func (s *Step) Refs() []tmpl.Ref {
	var out []tmpl.Ref
	if s.ForEachRef != nil {
		out = append(out, *s.ForEachRef)
	}
	out = append(out, exprRefs(s.WhenExpr)...)
	for _, t := range s.templates {
		out = append(out, t.Refs()...)
	}
	return out
}

func exprRefs(e tmpl.Expr) []tmpl.Ref {
	switch e := e.(type) {
	case tmpl.RefExpr:
		return []tmpl.Ref{e.Ref}
	case tmpl.Not:
		return exprRefs(e.X)
	case tmpl.Binary:
		return append(exprRefs(e.L), exprRefs(e.R)...)
	}
	return nil
}

// refTypeName names the type of a schema as a load message does: a string, a
// number, a boolean, an array or an object, and the schema's own types when it
// has no one kind.
func refTypeName(s *schema.Schema) string {
	if k := s.Kind(); k != schema.KindUnknown {
		return article(string(k))
	}
	return s.TypeName()
}
