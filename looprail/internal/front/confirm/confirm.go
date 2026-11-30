// Package confirm is the confirmation a person gives before a new run
// starts, as the web page and the terminal UI show it alike: the resolved
// inputs, the models of each agent and the limits of the confirm event, what
// a person edited, what is wrong with it, and the reply that starts the run.
// It reads the confirm event and writes the confirm reply, and imports
// nothing under run/.
package confirm

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec/schema"
)

// Failover is the model choice that has an agent try its models in order,
// where a row pins the agent to that one model.
const Failover = -1

// Error is what is wrong with one field: an input's name, or models.<agent>,
// limits.<key> or kinds.<kind>, as the run's bad input errors name them.
type Error struct {
	Field string
	Msg   string
}

// Text is the text a person typed, or picked, for each field.
type Text struct {
	// Inputs, Limits and Kinds are by name, and Models by agent, a row or
	// Failover.
	Inputs map[string]string
	Models map[string]int
	Limits map[string]string
	Kinds  map[string]string
}

// Draft is a confirmation a person edits: the confirm event as the run sent
// it, and the text of every field now.
type Draft struct {
	Ev   *events.Confirm
	Text Text
	// Errors are what is wrong, by field: what Check found, and what the
	// run said of the latest reply.
	Errors map[string]string
}

// New is the draft of ev, with every field as ev shows it.
func New(ev *events.Confirm) *Draft {
	d := &Draft{Ev: ev, Errors: map[string]string{}}
	d.Text = d.Initial()
	return d
}

// Initial is the text of every field as the confirm event shows it.
func (d *Draft) Initial() Text {
	t := Text{Inputs: map[string]string{}, Models: map[string]int{}, Limits: map[string]string{}, Kinds: map[string]string{}}
	for _, in := range d.Ev.Inputs {
		t.Inputs[in.Name] = ValueText(in.Value)
	}
	for _, a := range d.Ev.Agents {
		t.Models[a.Name] = Failover
		if a.Pinned != nil {
			t.Models[a.Name] = *a.Pinned
		}
	}
	for _, l := range d.Ev.Limits {
		t.Limits[l.Key] = LimitText(l.Max)
	}
	for _, l := range d.Ev.Kinds {
		t.Kinds[l.Key] = LimitText(l.Max)
	}
	return t
}

// ValueText is an input's value as the text a person edits: a string as it
// is, and an array or an object as JSON.
func ValueText(v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case string:
		return v
	case json.Number:
		return v.String()
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// FieldSchema is the schema of an input as its event shows it. An input with
// no schema, or one that does not load, takes any value.
func FieldSchema(table map[string]any) *schema.Schema {
	s, problems := schema.Parse(plainNumbers(table))
	if s == nil || len(problems) > 0 {
		s, _ = schema.Parse(map[string]any{})
	}
	return s
}

// LimitText is a cap as the text a person edits: empty for none.
func LimitText(max int) string {
	if max <= 0 {
		return ""
	}
	return strconv.Itoa(max)
}

// Field names of the fields the draft edits, as Error.Field does.
func InputField(name string) string  { return name }
func ModelField(agent string) string { return events.ConfirmModels + agent }
func LimitField(key string) string   { return events.ConfirmLimits + key }
func KindField(key string) string    { return events.ConfirmKinds + key }

// Edited says whether the field now holds other than the confirm event
// showed.
func (d *Draft) Edited(field string) bool {
	init := d.Initial()
	switch {
	case strings.HasPrefix(field, events.ConfirmModels):
		a := strings.TrimPrefix(field, events.ConfirmModels)
		return d.Text.Models[a] != init.Models[a]
	case strings.HasPrefix(field, events.ConfirmLimits):
		k := strings.TrimPrefix(field, events.ConfirmLimits)
		return strings.TrimSpace(d.Text.Limits[k]) != init.Limits[k]
	case strings.HasPrefix(field, events.ConfirmKinds):
		k := strings.TrimPrefix(field, events.ConfirmKinds)
		return strings.TrimSpace(d.Text.Kinds[k]) != init.Kinds[k]
	}
	return d.Text.Inputs[field] != init.Inputs[field]
}

// Fields are every field of the draft, in the order the confirmation shows
// them: the inputs, the models, the limits and then the kind limits.
func (d *Draft) Fields() []string {
	var out []string
	for _, in := range d.Ev.Inputs {
		out = append(out, InputField(in.Name))
	}
	for _, a := range d.Ev.Agents {
		out = append(out, ModelField(a.Name))
	}
	for _, l := range d.Ev.Limits {
		out = append(out, LimitField(l.Key))
	}
	for _, l := range d.Ev.Kinds {
		out = append(out, KindField(l.Key))
	}
	return out
}

// Section is a part of the confirmation, as the screens group the fields.
type Section string

// The sections of a confirmation.
const (
	Inputs Section = "inputs"
	Models Section = "models"
	Limits Section = "limits"
)

// SectionOf is the section a field belongs to.
func SectionOf(field string) Section {
	switch {
	case strings.HasPrefix(field, events.ConfirmModels):
		return Models
	case strings.HasPrefix(field, events.ConfirmLimits), strings.HasPrefix(field, events.ConfirmKinds):
		return Limits
	}
	return Inputs
}

// Reset puts the field back to what the confirm event showed.
func (d *Draft) Reset(field string) {
	init := d.Initial()
	switch {
	case strings.HasPrefix(field, events.ConfirmModels):
		a := strings.TrimPrefix(field, events.ConfirmModels)
		d.Text.Models[a] = init.Models[a]
	case strings.HasPrefix(field, events.ConfirmLimits):
		k := strings.TrimPrefix(field, events.ConfirmLimits)
		d.Text.Limits[k] = init.Limits[k]
	case strings.HasPrefix(field, events.ConfirmKinds):
		k := strings.TrimPrefix(field, events.ConfirmKinds)
		d.Text.Kinds[k] = init.Kinds[k]
	default:
		d.Text.Inputs[field] = init.Inputs[field]
	}
	delete(d.Errors, field)
}

// ResetSection puts every field of the section back.
func (d *Draft) ResetSection(s Section) {
	for _, f := range d.Fields() {
		if SectionOf(f) == s {
			d.Reset(f)
		}
	}
}

// EditedIn counts the fields of the section a person changed.
func (d *Draft) EditedIn(s Section) int {
	n := 0
	for _, f := range d.Fields() {
		if SectionOf(f) == s && d.Edited(f) {
			n++
		}
	}
	return n
}

// Set sets the text of an input, a limit or a kind limit, by its field.
func (d *Draft) Set(field, text string) {
	switch {
	case strings.HasPrefix(field, events.ConfirmLimits):
		d.Text.Limits[strings.TrimPrefix(field, events.ConfirmLimits)] = text
	case strings.HasPrefix(field, events.ConfirmKinds):
		d.Text.Kinds[strings.TrimPrefix(field, events.ConfirmKinds)] = text
	case !strings.HasPrefix(field, events.ConfirmModels):
		d.Text.Inputs[field] = text
	}
	delete(d.Errors, field)
}

// SetModel has the agent use its models in order, with Failover, or only
// the model row.
func (d *Draft) SetModel(agent string, row int) {
	d.Text.Models[agent] = row
	delete(d.Errors, ModelField(agent))
}

// Check says what is wrong with each field, in the order the confirmation
// shows them, and keeps it in Errors. A draft with none can be sent.
func (d *Draft) Check() []Error {
	_, errs := d.choice()
	d.Errors = map[string]string{}
	for _, e := range errs {
		d.Errors[e.Field] = e.Msg
	}
	return errs
}

// Choice is the reply that starts the run with what the draft holds, and
// every error when it holds something wrong.
func (d *Draft) Choice() (events.ConfirmChoice, []Error) {
	ch, errs := d.choice()
	d.Errors = map[string]string{}
	for _, e := range errs {
		d.Errors[e.Field] = e.Msg
	}
	return ch, errs
}

func (d *Draft) choice() (events.ConfirmChoice, []Error) {
	var errs []Error
	ch := events.ConfirmChoice{Start: true, Inputs: map[string]any{}, Models: map[string]*int{}, Limits: map[string]int{}, Kinds: map[string]int{}}
	for _, in := range d.Ev.Inputs {
		text := strings.TrimSpace(d.Text.Inputs[in.Name])
		sch := FieldSchema(in.Schema)
		switch {
		case text == "" && in.Default != nil:
			ch.Inputs[in.Name] = in.Default
		case text == "":
			errs = append(errs, Error{in.Name, "is required"})
		default:
			// A string is as typed, spaces and all.
			if slices.Equal(sch.Types(), []string{"string"}) {
				text = d.Text.Inputs[in.Name]
			}
			v, err := sch.FromText(text)
			if err != nil {
				errs = append(errs, Error{in.Name, err.Error()})
				continue
			}
			ch.Inputs[in.Name] = v
		}
	}
	for _, a := range d.Ev.Agents {
		row := d.Text.Models[a.Name]
		switch {
		case len(a.Models) < 2:
		case row == Failover:
			ch.Models[a.Name] = nil
		case row < 0 || row >= len(a.Models):
			errs = append(errs, Error{ModelField(a.Name), "pick one of the agent's models"})
		default:
			ch.Models[a.Name] = &row
		}
	}
	limits := func(shown []events.ConfirmLimit, text map[string]string, field func(string) string, into map[string]int) {
		for _, l := range shown {
			t := strings.TrimSpace(text[l.Key])
			if t == "" {
				if l.Max > 0 {
					errs = append(errs, Error{field(l.Key), "needs a whole number of at least 1"})
				}
				continue
			}
			n, err := strconv.Atoi(t)
			if err != nil || n < 1 {
				errs = append(errs, Error{field(l.Key), fmt.Sprintf("%q is not a whole number of at least 1", t)})
				continue
			}
			into[l.Key] = n
		}
	}
	limits(d.Ev.Limits, d.Text.Limits, LimitField, ch.Limits)
	limits(d.Ev.Kinds, d.Text.Kinds, KindField, ch.Kinds)
	return ch, errs
}

// Apply keeps what the run said was wrong with the latest reply, one
// message per field, and drops what it said before.
func (d *Draft) Apply(errs []events.Error) {
	d.Errors = map[string]string{}
	for _, e := range errs {
		if e.Field != "" {
			if old := d.Errors[e.Field]; old != "" {
				e.Message = old + " " + e.Message
			}
			d.Errors[e.Field] = e.Message
		}
	}
}

// First is the first field in error, in the order the confirmation shows
// them, or "".
func (d *Draft) First() string {
	for _, f := range d.Fields() {
		if d.Errors[f] != "" {
			return f
		}
	}
	return ""
}

// ModelName is the name of the model the agent's draft picks, or Failover's
// words.
func (d *Draft) ModelName(a events.ConfirmAgent) string {
	if row := d.Text.Models[a.Name]; row >= 0 && row < len(a.Models) {
		return a.Models[row]
	}
	return "Failover"
}

// Line is one field as the summary shows it: its label and what it holds.
type Line struct {
	Field  string
	Label  string
	Value  string
	Note   string
	Edited bool
	Error  string
}

// Lines are the lines of a section's summary, one per field.
func (d *Draft) Lines(s Section) []Line {
	var out []Line
	add := func(l Line) {
		l.Edited, l.Error = d.Edited(l.Field), d.Errors[l.Field]
		out = append(out, l)
	}
	switch s {
	case Inputs:
		for _, in := range d.Ev.Inputs {
			v := d.Text.Inputs[in.Name]
			note := in.Source
			if in.Source == events.SourceRequired {
				note = "required"
			}
			if v == "" {
				v = "—"
			}
			add(Line{Field: InputField(in.Name), Label: in.Name, Value: v, Note: note})
		}
	case Models:
		for _, a := range d.Ev.Agents {
			v := "Failover: " + strings.Join(a.Models, ", then ")
			note := ""
			if len(a.Models) < 2 {
				v, note = a.Models[0], "one model"
			}
			if row := d.Text.Models[a.Name]; len(a.Models) > 1 && row >= 0 && row < len(a.Models) {
				v = "Pin " + a.Models[row]
			}
			add(Line{Field: ModelField(a.Name), Label: a.Name, Value: v, Note: note})
		}
	case Limits:
		for _, l := range d.Ev.Limits {
			v := strings.TrimSpace(d.Text.Limits[l.Key])
			if v == "" {
				v = "no cap"
			}
			add(Line{Field: LimitField(l.Key), Label: l.Key, Value: v, Note: "this run, " + SourceText(l.Source)})
		}
		for _, l := range d.Ev.Kinds {
			v := strings.TrimSpace(d.Text.Kinds[l.Key])
			if v == "" {
				v = "no cap"
			}
			add(Line{Field: KindField(l.Key), Label: l.Key + " (all runs)", Value: v, Note: "your home, " + SourceText(l.Source)})
		}
	}
	return out
}

// SourceText says where a limit's cap comes from, as the confirmation
// shows it.
func SourceText(source string) string {
	switch source {
	case events.LimitFile:
		return "from the looprail"
	case events.LimitNested:
		return "from a looprail it runs"
	case events.LimitFlag:
		return "from the command line"
	case events.LimitDefault:
		return "built in"
	}
	return "not capped"
}

// Same says whether two drafts hold the same text.
func Same(a, b Text) bool {
	return maps.Equal(a.Inputs, b.Inputs) && maps.Equal(a.Models, b.Models) && maps.Equal(a.Limits, b.Limits) && maps.Equal(a.Kinds, b.Kinds)
}

// plainNumbers copies a decoded schema with each json.Number a whole number
// or a float, the forms the schema package reads.
func plainNumbers(v any) any {
	switch t := v.(type) {
	case json.Number:
		if n, err := t.Int64(); err == nil {
			return n
		}
		f, _ := t.Float64()
		return f
	case []any:
		out := make([]any, len(t))
		for i, e := range t {
			out[i] = plainNumbers(e)
		}
		return out
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, e := range t {
			out[k] = plainNumbers(e)
		}
		return out
	}
	return v
}
