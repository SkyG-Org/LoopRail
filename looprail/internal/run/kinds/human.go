package kinds

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Human asks a person through the task's Attention. The answer is the
// step's answer output, and stop ends the run at the step. A step with
// input asks a typed question (LRP-0040), and sets answer to a value of its
// kind, and a form one output per field besides.
type Human struct{}

func (Human) Run(ctx context.Context, t *engine.Task) engine.Result {
	ask, err := t.Step.AskT.Plain(t.Scope)
	if err != nil {
		return engine.Result{Err: fmt.Errorf("ask: %w", err), Stop: true}
	}
	if t.Attention == nil {
		return engine.Result{Err: errors.New("nobody can be asked"), Stop: true}
	}
	q := engine.Question{Step: t.Step.Name, Ask: ask, Choices: t.Step.Choices}
	var in *typedInput
	if t.Step.Input != nil {
		// What the step's input names is looked up as the step runs: a
		// list or a file that does not fit fails the step, so its failover
		// applies, and nobody is asked.
		in, err = newTypedInput(t, ask)
		if err != nil {
			return engine.Result{Err: err}
		}
		if in.none {
			return engine.Result{Outputs: map[string]any{"answer": []any{}}}
		}
		q = in.question(t.Step.Name)
	}
	if t.HasItem {
		i := t.Index
		q.Item = &i
	}
	answer, err := t.Attention.Ask(ctx, q)
	var nobody *engine.NobodyError
	if errors.As(err, &nobody) {
		return engine.Result{Err: nobody, Stop: true}
	}
	if err != nil {
		return engine.Result{Err: fmt.Errorf("no answer came: %w", err), Stop: true}
	}
	if answer.Values == nil && answer.Stops() {
		return engine.Result{Outputs: map[string]any{"answer": answer.Value()}, Err: errors.New("a person answered stop"), Stop: true}
	}
	if in == nil {
		return engine.Result{Outputs: map[string]any{"answer": answer.Value()}}
	}
	out, err := in.outputs(answer)
	if err != nil {
		return engine.Result{Err: fmt.Errorf("the answer does not fit the question: %w", err)}
	}
	return engine.Result{Outputs: out}
}

// typedInput is a human step's input as the step asks it: the question
// with its options, default and attachments resolved, and the options as
// their list gives them, which answer holds whole.
type typedInput struct {
	req     askhuman.Request
	options []spec.HumanOption
	// none marks a multi_choice over an empty list, which asks nobody.
	none bool
}

func newTypedInput(t *engine.Task, ask string) (*typedInput, error) {
	in := t.Step.Input
	ti := &typedInput{req: askhuman.Request{Prompt: ask, Kind: askhuman.Kind(in.Kind), Schema: in.SchemaJSON, Default: in.DefaultValue()}}
	if in.Choice() {
		opts, err := resolveOptions(t, in)
		if err != nil {
			return nil, fmt.Errorf("input.options: %w", err)
		}
		if len(opts) == 0 {
			if in.Kind == spec.InputMultiChoice {
				return &typedInput{none: true}, nil
			}
			return nil, fmt.Errorf("input.options: {{ %s }} is empty; a choice needs at least one option", in.OptionsRef)
		}
		ti.options = opts
		var selected []any
		for _, o := range opts {
			ti.req.Options = append(ti.req.Options, askhuman.Option{ID: o.ID, Label: o.Label, Description: o.Description, Group: o.Group, Selected: o.Selected})
			if o.Selected {
				selected = append(selected, o.ID)
			}
		}
		switch {
		case in.Kind == spec.InputChoice && len(selected) == 1:
			ti.req.Default = selected[0]
		case in.Kind == spec.InputMultiChoice && len(selected) > 0:
			ti.req.Default = selected
		}
	}
	atts, err := attachments(t, in)
	if err != nil {
		return nil, fmt.Errorf("input.attachments: %w", err)
	}
	ti.req.Attachments = atts
	if err := ti.req.Check(); err != nil {
		return nil, fmt.Errorf("input: %w", err)
	}
	return ti, nil
}

// resolveOptions are the input's options: those the file writes, or the
// list its reference names, checked item by item.
func resolveOptions(t *engine.Task, in *spec.HumanInput) ([]spec.HumanOption, error) {
	if in.OptionsRef == nil {
		return in.Written, nil
	}
	v, ok, err := t.Scope.Resolve(*in.OptionsRef)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("{{ %s }} has no value", in.OptionsRef)
	}
	list, isList := v.([]any)
	if !isList {
		return nil, fmt.Errorf("{{ %s }} is not a list", in.OptionsRef)
	}
	opts, err := spec.ParseOptions(in.Kind, list)
	if err != nil {
		return nil, fmt.Errorf("{{ %s }}: %w", in.OptionsRef, err)
	}
	return opts, nil
}

// attachments renders the paths of the input's files and looks each up, as
// ask_human does: a file that is missing, too large or outside the step's
// working directory and the run's folders is an error.
func attachments(t *engine.Task, in *spec.HumanInput) ([]askhuman.Attachment, error) {
	if len(in.Attachments) == 0 {
		return nil, nil
	}
	atts := make([]askhuman.Attachment, len(in.Attachments))
	for i, a := range in.Attachments {
		path, err := in.PathsT[i].Plain(t.Scope)
		if err != nil {
			return nil, fmt.Errorf("[%d].path: %w", i, err)
		}
		atts[i] = askhuman.Attachment{Path: path, Label: a.Label}
	}
	cwd, err := filepath.Abs(t.Cwd)
	if err != nil {
		cwd = t.Cwd
	}
	return askhuman.ResolveAttachments(atts, cwd, t.RunDir)
}

// question is the engine's question for the input: its kind and its legacy
// view, and the check of an answer.
func (ti *typedInput) question(step string) engine.Question {
	req := ti.req
	ask, choices := req.Legacy()
	q := engine.Question{Step: step, Ask: ask, Prompt: req.Prompt, Choices: choices, Kind: string(req.EffectiveKind()), Schema: req.Schema, Default: req.Default}
	for _, o := range req.Options {
		q.Options = append(q.Options, engine.Option(o))
	}
	for _, a := range req.Attachments {
		q.Attachments = append(q.Attachments, engine.Attachment(a))
	}
	q.Check = ti.check
	return q
}

// check refuses an answer that does not fit the question, so the question
// still waits: one with files, with text beside its value, or declining,
// which only an agent's question takes. The text stop alone ends the run.
func (ti *typedInput) check(ans engine.Answer) error {
	switch {
	case ans.Declined || ans.Action == engine.ActionDecline:
		return &engine.BadAnswer{Field: "action", Msg: "a human step's question cannot be declined; answer it, or answer stop to end the run"}
	case len(ans.Files) > 0:
		return &engine.BadAnswer{Field: "files", Msg: "a human step's question takes no files; answer it with values"}
	case strings.TrimSpace(ans.Text) != "" && (ans.Values != nil || ans.Action != ""):
		return &engine.BadAnswer{Field: "text", Msg: "a human step's question takes its value alone, with no text beside it"}
	case ans.Values == nil && ans.Action == "" && engine.IsStop(ans.Text):
		return nil
	}
	if _, err := ti.req.Value(legacyAnswer(ans)); err != nil {
		var fe *askhuman.FieldError
		if errors.As(err, &fe) {
			return &engine.BadAnswer{Field: "values." + fe.Field, Msg: err.Error()}
		}
		return &engine.BadAnswer{Field: "values", Msg: err.Error()}
	}
	return nil
}

// outputs are the step's outputs for the answer: answer, the value of the
// question's kind with each option picked whole, in the order of the
// options, and for a form one output per field the answer holds.
func (ti *typedInput) outputs(ans engine.Answer) (map[string]any, error) {
	v, err := ti.req.Value(legacyAnswer(ans))
	if err != nil {
		return nil, err
	}
	out := map[string]any{}
	switch t := v.(type) {
	case []string:
		picked := []any{}
		for _, o := range ti.options {
			if slices.Contains(t, o.ID) {
				picked = append(picked, o.Value)
			}
		}
		out["answer"] = picked
	case map[string]any:
		for k, x := range t {
			out[k] = x
		}
		out["answer"] = t
	default:
		out["answer"] = v
		if id, ok := v.(string); ok && ti.req.EffectiveKind() == askhuman.KindChoice {
			i := slices.IndexFunc(ti.options, func(o spec.HumanOption) bool { return o.ID == id })
			out["answer"] = ti.options[i].Value
		}
	}
	return out, nil
}
