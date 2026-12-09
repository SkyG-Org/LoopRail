package askhuman

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Answer is what a client sent for a question. A client that knows the kinds
// sends values: a boolean, an option id, a list of ids or the form's object.
// One that knows only the legacy view sends action, one of its choices, or
// text.
type Answer struct {
	Action string `json:"action,omitempty"`
	Text   string `json:"text,omitempty"`
	Values any    `json:"values,omitempty"`
}

var errEmpty = errors.New("the answer is empty")

// empty reports an answer with nothing in it: no action, no text and no
// values, or values that are blank text. An empty list or object is not
// empty here: it is a multi_choice answer that picks none, or a form's.
func (a Answer) empty() bool {
	return strings.TrimSpace(a.Action) == "" && strings.TrimSpace(a.Text) == "" && (a.Values == nil || blankText(a.Values))
}

// Value turns an answer into the value of the question's kind: a string for
// text, a boolean for confirm, an option id for choice, a list of distinct
// option ids for multi_choice and an object the schema accepts for form. An
// empty answer, with no action, no text and no values or values that are
// blank text, is the request's default when it has one. So is a form's
// object with no field left once its blank fields are left out. A problem
// with a form's field is a *FieldError.
func (r Request) Value(a Answer) (any, error) {
	empty := a.empty()
	if empty && r.Default == nil {
		return nil, errEmpty
	}
	form, err := r.form()
	if err != nil {
		return nil, err
	}
	if empty {
		return r.shape(form, r.Default)
	}
	switch r.EffectiveKind() {
	case KindText:
		return r.shape(form, firstText(a.Text, a.Action, a.Values))
	case KindConfirm, KindChoice:
		if a.Values != nil {
			return r.shape(form, a.Values)
		}
		return r.shape(form, firstText(a.Action, a.Text, nil))
	case KindMultiChoice:
		if a.Values != nil {
			return r.shape(form, a.Values)
		}
		list, ok := splitList(firstText(a.Text, a.Action, nil).(string), nil)
		if !ok {
			return nil, errors.New("answer with option ids separated by commas, or a JSON list of them")
		}
		return r.shape(form, list)
	case KindForm:
		v := a.Values
		if v == nil {
			var obj map[string]any
			if err := json.Unmarshal([]byte(a.Text), &obj); err != nil || obj == nil {
				return nil, errors.New("answer a form with a JSON object of its fields")
			}
			v = obj
		}
		if obj, ok := v.(map[string]any); ok && r.Default != nil && blankForm(obj) {
			v = r.Default
		}
		return r.shape(form, v)
	}
	return nil, fmt.Errorf("kind %q is not one of %s", r.Kind, kindList())
}

// form is the parsed schema of a form question, and nil for another kind.
func (r Request) form() (*Form, error) {
	if r.EffectiveKind() != KindForm {
		return nil, nil
	}
	return ParseForm(r.Schema)
}

// firstText is the first of the texts that is not blank, or values when it is
// a string.
func firstText(a, b string, values any) any {
	switch {
	case strings.TrimSpace(a) != "":
		return a
	case strings.TrimSpace(b) != "":
		return b
	case values != nil:
		return values
	}
	return ""
}

// shape checks a value against the question's kind and returns it as the
// answer holds it. form is the parsed schema of a form question.
func (r Request) shape(form *Form, v any) (any, error) {
	switch r.EffectiveKind() {
	case KindText:
		s, ok := v.(string)
		if !ok {
			return nil, errors.New("a text answer is a string")
		}
		return s, nil
	case KindConfirm:
		return confirmValue(v)
	case KindChoice:
		return r.choiceValue(v)
	case KindMultiChoice:
		return r.multiValue(v)
	case KindForm:
		return formValue(form, v)
	}
	return nil, fmt.Errorf("kind %q is not one of %s", r.Kind, kindList())
}

func confirmValue(v any) (any, error) {
	switch t := v.(type) {
	case bool:
		return t, nil
	case string:
		if b, ok := parseYesNo(t); ok {
			return b, nil
		}
	}
	return nil, fmt.Errorf("%s is not yes or no", jsonText(v))
}

func (r Request) choiceValue(v any) (any, error) {
	s, ok := v.(string)
	if !ok {
		return nil, fmt.Errorf("%s is not an option id", jsonText(v))
	}
	id := strings.TrimSpace(s)
	if !r.hasOption(id) {
		return nil, fmt.Errorf("%q is not an option; answer one of %s", id, strings.Join(r.optionIDs(), ", "))
	}
	return id, nil
}

func (r Request) multiValue(v any) (any, error) {
	var list []any
	switch t := v.(type) {
	case []any:
		list = t
	case []string:
		list = anyList(t)
	default:
		return nil, fmt.Errorf("%s is not a list of option ids", jsonText(v))
	}
	ids := []string{}
	for _, x := range list {
		s, ok := x.(string)
		if !ok {
			return nil, fmt.Errorf("%s is not an option id", jsonText(x))
		}
		id := strings.TrimSpace(s)
		if !r.hasOption(id) {
			return nil, fmt.Errorf("%q is not an option; answer from %s", id, strings.Join(r.optionIDs(), ", "))
		}
		for _, seen := range ids {
			if seen == id {
				return nil, fmt.Errorf("option %q is given twice", id)
			}
		}
		ids = append(ids, id)
	}
	return ids, nil
}

func formValue(form *Form, v any) (any, error) {
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s is not an object of the form's fields", jsonText(v))
	}
	return form.Value(obj)
}

// checkDefault checks the request's default as shape does an answer, so an
// empty answer, which Value turns into the default, always fits: a form's
// default holds every required field. form is the parsed schema of a form
// question.
func (r Request) checkDefault(form *Form) error {
	_, err := r.shape(form, r.Default)
	return err
}

// Legacy is the question as a client that reads only ask and choices shows
// it: yes and no for confirm, the option ids for choice and no choices
// otherwise, with the options, or a form's fields, listed in the text.
func (r Request) Legacy() (ask string, choices []string) {
	var b strings.Builder
	b.WriteString(r.Prompt)
	switch r.EffectiveKind() {
	case KindConfirm:
		return b.String(), []string{"yes", "no"}
	case KindChoice:
		writeOptions(&b, r.Options, "Answer with one option's id.")
		return b.String(), r.optionIDs()
	case KindMultiChoice:
		writeOptions(&b, r.Options, "Answer with the ids of the options you pick, separated by commas.")
	case KindForm:
		if form, err := ParseForm(r.Schema); err == nil {
			writeFields(&b, form)
		}
	}
	return b.String(), nil
}

func writeOptions(b *strings.Builder, options []Option, how string) {
	b.WriteString("\n\n")
	b.WriteString(how)
	b.WriteString("\n")
	for _, o := range options {
		fmt.Fprintf(b, "\n- `%s`", o.ID)
		if o.Label != "" {
			fmt.Fprintf(b, ": %s", o.Label)
		}
		if o.Description != "" {
			fmt.Fprintf(b, " (%s)", o.Description)
		}
	}
}

func writeFields(b *strings.Builder, form *Form) {
	b.WriteString("\n\nAnswer with a JSON object of these fields:\n")
	for _, f := range form.Fields {
		words := f.Type
		if len(f.Enum) > 0 {
			words += ", one of " + strings.Join(f.Enum, ", ")
		}
		if f.Required {
			words += ", required"
		}
		fmt.Fprintf(b, "\n- `%s` (%s)", f.Name, words)
		if f.Title != "" {
			fmt.Fprintf(b, ": %s", f.Title)
		}
	}
}
