package spec

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/tmpl"
)

// The kinds of a human step's input (LRP-0040), those of the ask_human tool.
const (
	InputText        = string(askhuman.KindText)
	InputConfirm     = string(askhuman.KindConfirm)
	InputChoice      = string(askhuman.KindChoice)
	InputMultiChoice = string(askhuman.KindMultiChoice)
	InputForm        = string(askhuman.KindForm)
)

// InputKinds are the kinds an input may have.
var InputKinds = []string{InputText, InputConfirm, InputChoice, InputMultiChoice, InputForm}

// inputKeys are the fields of input, and inputValueKeys those that hold any
// value, whose keys the decoder does not mark as decoded.
var (
	inputKeys      = []string{"kind", "options", "schema", "default", "attachments"}
	inputValueKeys = []string{"options", "schema", "default"}
)

// HumanInput is a human step's input: the kind of answer it asks for, and
// what goes with it.
type HumanInput struct {
	Kind        string            `toml:"kind"`
	Options     any               `toml:"options"`
	Schema      map[string]any    `toml:"schema"`
	Default     any               `toml:"default"`
	Attachments []HumanAttachment `toml:"attachments"`

	// Written are the options the file writes, once the file is validated.
	Written []HumanOption `toml:"-"`
	// OptionsRef is the list options references, when it is one.
	OptionsRef *tmpl.Ref `toml:"-"`
	// SchemaJSON is a form's schema as JSON, its properties in the order the
	// file writes them.
	SchemaJSON json.RawMessage `toml:"-"`
	// PathsT are the attachments' paths, parsed.
	PathsT []tmpl.Template `toml:"-"`

	optionsT  tmpl.Template
	propOrder []string
}

// HumanAttachment is a file a human step's question shows.
type HumanAttachment struct {
	Path  string `toml:"path"`
	Label string `toml:"label"`
}

// Choice tells whether the input asks for a pick among options.
func (in *HumanInput) Choice() bool {
	return in.Kind == InputChoice || in.Kind == InputMultiChoice
}

// DefaultValue is the input's default as a JSON value, as a question carries
// it, or nil when it has none.
func (in *HumanInput) DefaultValue() any {
	if in == nil || in.Default == nil {
		return nil
	}
	return jsonValue(plain(in.Default))
}

func jsonValue(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if json.Unmarshal(b, &out) != nil {
		return v
	}
	return out
}

// HumanOption is one option of a human step's choice or multi_choice
// question.
type HumanOption struct {
	ID          string
	Label       string
	Description string
	Group       string
	Selected    bool
	// Value is the option as its list gives it: a string, or the whole
	// object with every field it holds.
	Value any
}

// OptionsError is what is wrong with a list of options. Index is the
// option's, from 0. Shape marks a list that mixes strings and objects, or
// an entry that is neither.
type OptionsError struct {
	Index int
	Shape bool
	Msg   string
}

func (e *OptionsError) Error() string {
	return fmt.Sprintf("option %d %s", e.Index+1, e.Msg)
}

// optionFields are the fields of an object option the format reads, with
// the type each must have.
var optionFields = []struct {
	name string
	kind schema.Kind
}{
	{"id", schema.KindString},
	{"label", schema.KindString},
	{"description", schema.KindString},
	{"group", schema.KindString},
	{"selected", schema.KindBoolean},
}

// ParseOptions reads the options of a choice or multi_choice question of
// kind: a list all of strings, each its own id and label, or all of
// objects, each with an id. Ids are distinct, not blank, have no spaces
// around them and are not stop. A choice has at most one option selected.
// An empty list gives no options and no error.
func ParseOptions(kind string, list []any) ([]HumanOption, error) {
	out := make([]HumanOption, 0, len(list))
	ids := map[string]bool{}
	selected := 0
	for i, v := range list {
		if _, obj := v.(map[string]any); obj && i > 0 && isString(list[0]) || isString(v) && i > 0 && !isString(list[0]) {
			return nil, &OptionsError{Index: i, Shape: true, Msg: "is not of the shape of the first; a list of options is all strings or all objects"}
		}
		o, err := parseOption(v)
		if err != nil {
			err.Index = i
			return nil, err
		}
		switch {
		case strings.TrimSpace(o.ID) == "":
			return nil, &OptionsError{Index: i, Msg: "has a blank id"}
		case strings.TrimSpace(o.ID) != o.ID:
			return nil, &OptionsError{Index: i, Msg: fmt.Sprintf("has the id %q, which has spaces around it", o.ID)}
		case strings.EqualFold(o.ID, "stop"):
			return nil, &OptionsError{Index: i, Msg: fmt.Sprintf("has the id %q, which ends the run when it is answered", o.ID)}
		case ids[o.ID]:
			return nil, &OptionsError{Index: i, Msg: fmt.Sprintf("has the id %q, which is listed twice", o.ID)}
		}
		ids[o.ID] = true
		if o.Selected {
			selected++
		}
		if kind == InputChoice && selected > 1 {
			return nil, &OptionsError{Index: i, Msg: "is selected, and so is another; a choice has at most one option selected"}
		}
		out = append(out, o)
	}
	return out, nil
}

func isString(v any) bool {
	_, ok := v.(string)
	return ok
}

func parseOption(v any) (HumanOption, *OptionsError) {
	switch t := v.(type) {
	case string:
		return HumanOption{ID: t, Value: t}, nil
	case map[string]any:
		o := HumanOption{Value: t}
		id, ok := t["id"]
		if !ok {
			return o, &OptionsError{Msg: "has no id"}
		}
		if o.ID, ok = id.(string); !ok {
			return o, &OptionsError{Msg: "has an id that is no string"}
		}
		for _, f := range optionFields[1:] {
			x, set := t[f.name]
			if !set {
				continue
			}
			var ok bool
			switch f.name {
			case "label":
				o.Label, ok = x.(string)
			case "description":
				o.Description, ok = x.(string)
			case "group":
				o.Group, ok = x.(string)
			case "selected":
				o.Selected, ok = x.(bool)
			}
			if !ok {
				return o, &OptionsError{Msg: fmt.Sprintf("has a %s that is no %s", f.name, f.kind)}
			}
		}
		return o, nil
	}
	return HumanOption{}, &OptionsError{Shape: true, Msg: "is neither a string nor an object"}
}

// humanInput checks a human step's input, all but what its references
// name.
func (v *validator) humanInput(s *Step) {
	in := s.Input
	if in == nil {
		return
	}
	field := s.Field + ".input"
	if s.Choices != nil {
		v.add(field, ruleHumanInput, "a step sets choices or input, not both; a choice question takes options")
	}
	switch {
	case in.Kind == "":
		v.add(field+".kind", ruleHumanInput, "is required; use one of "+joinOr(InputKinds))
		return
	case !slices.Contains(InputKinds, in.Kind):
		v.add(field+".kind", ruleHumanInput, fmt.Sprintf("%q is not a kind of input; use one of %s", in.Kind, joinOr(InputKinds)))
		return
	}
	v.humanOptions(s)
	v.humanForm(s)
	v.humanDefault(s)
	v.humanAttachments(s)
}

func (v *validator) humanOptions(s *Step) {
	in := s.Input
	field := s.Field + ".input.options"
	switch {
	case in.Options == nil && in.Choice():
		v.add(field, ruleHumanOptionsKind, fmt.Sprintf("is required; %s question needs options", article(in.Kind)))
		return
	case in.Options != nil && !in.Choice():
		v.add(field, ruleHumanOptionsKind, fmt.Sprintf("%s question takes no options; only choice and multi_choice do", article(in.Kind)))
		return
	case in.Options == nil:
		return
	}
	switch o := plain(in.Options).(type) {
	case string:
		t, err := tmpl.Parse(o)
		if err != nil {
			v.errs = append(v.errs, atErr(field, "", err))
			return
		}
		r, ok := t.Single()
		if !ok {
			v.add(field, ruleHumanOptionsShape, "must be a list, or one reference to a list such as {{ steps.curate.outputs.options }}")
			return
		}
		in.OptionsRef, in.optionsT = &r, t
	case []any:
		if len(o) == 0 {
			v.add(field, ruleHumanOptionsKind, fmt.Sprintf("is empty; %s question needs at least one option", article(in.Kind)))
			return
		}
		opts, err := ParseOptions(in.Kind, o)
		var oe *OptionsError
		if errors.As(err, &oe) {
			r := ruleHumanOption
			if oe.Shape {
				r = ruleHumanOptionsShape
			}
			v.add(fmt.Sprintf("%s[%d]", field, oe.Index), r, oe.Msg)
			return
		}
		in.Written = opts
	default:
		v.add(field, ruleHumanOptionsShape, "must be a list, or one reference to a list")
	}
}

func (v *validator) humanForm(s *Step) {
	in := s.Input
	field := s.Field + ".input.schema"
	switch {
	case in.Schema != nil && in.Kind != InputForm:
		v.add(field, ruleHumanForm, fmt.Sprintf("%s question takes no schema; only form does", article(in.Kind)))
		return
	case in.Schema == nil && in.Kind == InputForm:
		v.add(field, ruleHumanForm, "is required; a form needs a schema")
		return
	case in.Schema == nil:
		return
	}
	in.Schema = plain(in.Schema).(map[string]any)
	raw, err := orderedJSON(in.Schema, in.propOrder)
	if err != nil {
		v.add(field, ruleHumanForm, err.Error())
		return
	}
	if _, err := askhuman.ParseForm(raw); err != nil {
		var se *askhuman.SchemaError
		if errors.As(err, &se) && se.Property != "" {
			v.add(field+".properties."+tmpl.QuoteName(se.Property), ruleHumanForm, strings.TrimPrefix(err.Error(), fmt.Sprintf("property %q: ", se.Property)))
			return
		}
		v.add(field, ruleHumanForm, strings.TrimPrefix(err.Error(), "the schema: "))
		return
	}
	if props, _ := in.Schema["properties"].(map[string]any); props["answer"] != nil {
		v.add(field+".properties.answer", ruleHumanForm, "answer is an output every human step sets; name the field otherwise")
		return
	}
	in.SchemaJSON = raw
}

func (v *validator) humanDefault(s *Step) {
	in := s.Input
	if in.Default == nil {
		return
	}
	field := s.Field + ".input.default"
	if in.Choice() {
		v.add(field, ruleHumanDefault, fmt.Sprintf("%s question takes no default; set selected on its options", article(in.Kind)))
		return
	}
	if in.Kind == InputForm && in.SchemaJSON == nil {
		return
	}
	req := askhuman.Request{Prompt: "-", Kind: askhuman.Kind(in.Kind), Schema: in.SchemaJSON, Default: in.DefaultValue()}
	if _, err := req.Value(askhuman.Answer{}); err != nil {
		v.add(field, ruleHumanDefault, fmt.Sprintf("does not fit %s question: %v", article(in.Kind), err))
	}
}

func (v *validator) humanAttachments(s *Step) {
	atts := s.Input.Attachments
	field := s.Field + ".input.attachments"
	if len(atts) > askhuman.MaxAttachments {
		v.add(field, ruleHumanAttachments, fmt.Sprintf("holds %d files, more than the %d a question shows", len(atts), askhuman.MaxAttachments))
	}
	for i, a := range atts {
		if strings.TrimSpace(a.Path) == "" {
			v.add(fmt.Sprintf("%s[%d].path", field, i), ruleHumanAttachments, "is required, and must not be blank")
		}
	}
}

// humanRefs checks what a human step's input references: the paths of its
// attachments, and the list its options reference, by the rules of a
// for_each reference.
func (v *validator) humanRefs(sc scope, s *Step) {
	in := s.Input
	in.PathsT = make([]tmpl.Template, len(in.Attachments))
	for i, a := range in.Attachments {
		in.PathsT[i] = v.template(sc, fmt.Sprintf("%s.input.attachments[%d].path", s.Field, i), a.Path)
	}
	if in.OptionsRef == nil {
		return
	}
	s.templates = append(s.templates, in.optionsT)
	field := s.Field + ".input.options"
	r := *in.OptionsRef
	d, ok := v.listRef(s, field, r, func() {
		v.add(field, ruleHumanOptionsRef, r, "is not an array; options reference a list")
	})
	if !ok || d == nil {
		return
	}
	if item := d.Schema.Items(); item != nil {
		if msg := optionItems(item); msg != "" {
			v.add(field, ruleHumanOptionsRef, r, msg)
		}
		return
	}
	if fields, closed := v.itemShape(r); closed && fields["id"] == nil {
		v.add(field, ruleHumanOptionsRef, r, "holds items with no id; an option needs one")
	}
}

// optionItems says why items of the schema cannot be options, or "" when
// they can or their shape is not known.
func optionItems(item *schema.Schema) string {
	switch item.Kind() {
	case schema.KindString, schema.KindUnknown:
		return ""
	case schema.KindObject:
	default:
		return fmt.Sprintf("holds items of type %s; options are strings or objects", item.Kind())
	}
	props := item.Properties()
	if len(props) == 0 {
		return ""
	}
	if !slices.ContainsFunc(props, func(p schema.Property) bool { return p.Name == "id" }) {
		return "holds objects with no id property; an option needs one"
	}
	for _, f := range optionFields {
		for _, p := range props {
			if k := p.Schema.Kind(); p.Name == f.name && k != f.kind && k != schema.KindUnknown {
				return fmt.Sprintf("holds objects whose %s is %s; an option's %s is %s", f.name, article(string(k)), f.name, article(string(f.kind)))
			}
		}
	}
	return ""
}

// humanOutputs are the outputs a human step sets: answer, and one per
// property of a form. src declares the list its options reference, nil
// when they reference none or what it holds is not known.
func humanOutputs(s *Step, src *Declaration) map[string]*Declaration {
	in := s.Input
	if in == nil {
		return map[string]*Declaration{"answer": typeDecl("string")}
	}
	out := map[string]*Declaration{}
	switch in.Kind {
	case InputConfirm:
		out["answer"] = typeDecl("boolean")
	case InputChoice:
		out["answer"] = derivedDecl(choiceSchema(in, src))
	case InputMultiChoice:
		out["answer"] = derivedDecl(map[string]any{"type": "array", "items": choiceSchema(in, src)})
	case InputForm:
		props, _ := in.Schema["properties"].(map[string]any)
		whole := maps.Clone(in.Schema)
		delete(whole, "description")
		bare := map[string]any{}
		for name, p := range props {
			t, _ := p.(map[string]any)
			t = maps.Clone(t)
			delete(t, "title")
			delete(t, "description")
			delete(t, "default")
			bare[name] = t
			out[name] = derivedDecl(t)
		}
		whole["properties"] = bare
		out["answer"] = derivedDecl(whole)
	default:
		out["answer"] = typeDecl("string")
	}
	return out
}

// choiceSchema is the schema of one option a choice over the input's
// options picks: an enum of written strings, an object for written objects,
// and the items of a referenced list.
func choiceSchema(in *HumanInput, src *Declaration) any {
	if in.OptionsRef != nil {
		if src == nil || src.Schema.Items() == nil {
			return map[string]any{}
		}
		item := src.Schema.Items()
		if b, ok := item.IsBool(); ok {
			return b
		}
		return item.Table()
	}
	if len(in.Written) == 0 {
		return map[string]any{}
	}
	if !isString(in.Written[0].Value) {
		return map[string]any{"type": "object"}
	}
	ids := make([]any, len(in.Written))
	for i, o := range in.Written {
		ids[i] = o.ID
	}
	return map[string]any{"type": "string", "enum": ids}
}

// derivedDecl declares an output whose schema is derived from the file. A
// schema the load rules refuse at its top, such as an item's that holds a
// description, declares nothing about the value.
func derivedDecl(v any) *Declaration {
	if t, ok := v.(map[string]any); ok {
		t = maps.Clone(t)
		delete(t, "description")
		v = t
	}
	s, problems := schema.Parse(v)
	if s == nil || len(problems) > 0 {
		return &Declaration{Schema: emptySchema()}
	}
	return &Declaration{Schema: s}
}

// optionOutputs derives the answer of each human step whose options
// reference a list, once the outputs of every step are known, upstream
// first so a list from another human step's answer is known too.
func (v *validator) optionOutputs() {
	for _, s := range v.upstreamFirst() {
		if s.Kind != KindHuman || s.Input == nil || s.Input.OptionsRef == nil || s.Out == nil {
			continue
		}
		d, err := v.resolve(scope{step: s}, *s.Input.OptionsRef)
		if err != nil {
			d = nil
		}
		maps.Copy(s.Out, humanOutputs(s, d))
	}
}

// upstreamFirst orders the file's steps so each comes after every step it
// needs.
func (v *validator) upstreamFirst() []*Step {
	steps := slices.Clone(v.f.Steps)
	slices.SortStableFunc(steps, func(a, b *Step) int {
		return cmp.Compare(len(v.upstream[a.Name]), len(v.upstream[b.Name]))
	})
	return steps
}

// orderedJSON writes a schema table as JSON, its properties in order and
// the rest sorted, so a form shows its fields as the file writes them.
func orderedJSON(table map[string]any, order []string) (json.RawMessage, error) {
	props, ok := table["properties"].(map[string]any)
	if !ok {
		return json.Marshal(table)
	}
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range sortedKeys(table) {
		if i > 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(k)
		b.Write(key)
		b.WriteByte(':')
		if k != "properties" {
			val, err := json.Marshal(table[k])
			if err != nil {
				return nil, err
			}
			b.Write(val)
			continue
		}
		b.WriteByte('{')
		for j, name := range ordered(order, props) {
			if j > 0 {
				b.WriteByte(',')
			}
			key, _ := json.Marshal(name)
			val, err := json.Marshal(props[name])
			if err != nil {
				return nil, err
			}
			b.Write(key)
			b.WriteByte(':')
			b.Write(val)
		}
		b.WriteByte('}')
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}
