package web2

import (
	"fmt"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/askhuman"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/progress"
)

// The shapes of the forms the page answers with, which its script turns
// into the reply the server's reply route takes.
const (
	shapeQuestion = "question"
	shapeAgent    = "agent"
	shapeInputs   = "inputs"
	shapeConfirm  = "confirm"
	shapeMigrate  = "migrate"
	shapeContinue = "continue"
	shapeCommand  = "command"
)

// Ask is the action area: the open request the page shows, and the pager
// through the others.
type Ask struct {
	Card        *Card
	N, Index    int
	Prev, Next  string
	FocusedNote string
	// InPanel says the Steps panel shows the request's card, so the action
	// area points there in place of drawing a second form for it.
	InPanel bool
}

// Card is one open request, and the form that answers it.
type Card struct {
	ID, Shape, Kind string
	// Where is the step it is about, or what it is about when no step.
	Where, Ask string
	Failure    *events.Failure
	Buttons    []Button
	// Text says it takes a free text, Options the ids a multi_choice
	// question takes, and Fields a form's, the inputs' or the
	// confirmation's fields.
	Text     bool
	Options  []Button
	Fields   []Field
	Errors   []string
	Proposal string
	// TextLabel is the label over the free text, and TextValue the text it
	// starts with.
	TextLabel, TextValue string
	// Node is the loop path of the step, which "See … on the Line" opens,
	// and NodeName its name.
	Node, NodeName string
	Since          *Clock
	Note           string
	Fail           bool
	// Cwd is the folder the command the operator asks to run runs in, and
	// OpLines what the operator did about a failed step: its latest
	// investigation and proposal, as their events say them.
	Cwd     string
	OpLines []string
}

// Button is one answer a button gives. NoValidate is set on one that
// answers with none of the form's fields, as Cancel and Decline do, so a
// required field left blank does not hold it.
type Button struct {
	Value, Label string
	Primary      bool
	Danger       bool
	NoValidate   bool
}

// Field is one field of a form.
type Field struct {
	Name, Label, Description, Value, Error string
	// Choices make it a select.
	Choices  []string
	Long     bool
	Required bool
}

// order is the requests in the order the pager goes through them: those
// that keep the run from starting first, then the questions as they were
// asked.
func (b *builder) order() []*model.Request {
	reqs := slices.Clone(b.run.Requests)
	slices.SortStableFunc(reqs, func(a, c *model.Request) int {
		return boolInt(a.Kind == model.KindQuestion) - boolInt(c.Kind == model.KindQuestion)
	})
	return reqs
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// asks is the action area: the request a person turned to, else that of
// the step or item the focus is on, else the first.
func (b *builder) asks() *Ask {
	reqs := b.order()
	if len(reqs) == 0 {
		return nil
	}
	i := slices.IndexFunc(reqs, func(r *model.Request) bool { return r.ID == b.Ask })
	if i < 0 && b.focus != nil {
		var want *model.Request
		if b.focus.Leaf != nil {
			want = b.focus.Leaf.Q
		}
		if want == nil && b.focus.Tiles != nil && b.focus.Tiles.Item != nil {
			want = b.focus.Tiles.Item.Q
		}
		if want != nil && reqs[0].Kind == model.KindQuestion {
			i = slices.Index(reqs, want)
		}
	}
	i = max(i, 0)
	a := &Ask{N: len(reqs), Index: i + 1, Card: b.card(reqs[i])}
	pin := b.Pin
	if i > 0 {
		a.Prev = b.href(pin, reqs[i-1].ID)
	}
	if i+1 < len(reqs) {
		a.Next = b.href(pin, reqs[i+1].ID)
	}
	return a
}

// card is the form that answers r.
func (b *builder) card(r *model.Request) *Card {
	c := &Card{ID: r.ID}
	for _, e := range r.Errors {
		if e.Field == "" {
			c.Errors = append(c.Errors, e.Message)
		}
	}
	fieldErr := func(name string) string {
		for _, e := range r.Errors {
			if e.Field == name {
				return e.Message
			}
		}
		return ""
	}
	switch r.Kind {
	case model.KindMigrate:
		b.migrateCard(c, r)
	case model.KindConfirm:
		c.Shape, c.Where = shapeConfirm, "The run, before its first step"
		c.Ask = "Start the run with these inputs?"
		if r.Confirm != nil {
			for _, in := range r.Confirm.Inputs {
				c.Fields = append(c.Fields, inputField(in.Name, in.Description, in.Schema, firstOf(in.Value, in.Default), fieldErr(in.Name)))
			}
		}
		c.Buttons = []Button{{Value: "start", Label: "Start the run", Primary: true}, {Value: "cancel", Label: "Cancel", Danger: true, NoValidate: true}}
	case model.KindInputs:
		c.Shape, c.Where, c.Ask = shapeInputs, "The run, before its first step", "The run needs its inputs."
		for _, f := range r.Fields {
			c.Fields = append(c.Fields, inputField(f.Name, f.Description, f.Schema, f.Default, fieldErr(f.Name)))
		}
		c.Buttons = []Button{{Value: "start", Label: "Start the run", Primary: true}, {Value: "cancel", Label: "Cancel the run", Danger: true, NoValidate: true}}
	case model.KindCheckpoint:
		c.Shape, c.Where = shapeContinue, "The run, before its first step"
		c.Ask = fmt.Sprintf("This run folder has a checkpoint, with %s finished. Continue from it?", plural(len(r.Finished), "step", "steps"))
		if r.Saved != nil {
			c.Ask = fmt.Sprintf("This run folder has a checkpoint saved %s, with %s finished. Continue from it?", r.Saved.Local().Format("2 Jan 15:04"), plural(len(r.Finished), "step", "steps"))
		}
		c.Buttons = []Button{{Value: "yes", Label: "Continue from it", Primary: true}, {Value: "no", Label: "Start over"}}
	case model.KindProceed:
		c.Shape, c.Where = shapeContinue, "The run, before its first step"
		c.Ask = strings.TrimSpace(r.Why + " Proceed anyway?")
		c.Buttons = []Button{{Value: "yes", Label: "Proceed", Primary: true}, {Value: "no", Label: "Stop", Danger: true}}
	default:
		b.questionCard(c, r)
	}
	return c
}

func (b *builder) migrateCard(c *Card, r *model.Request) {
	c.Shape, c.Where = shapeMigrate, "The looprail files, before the run loads them"
	m := r.Migrate
	if m == nil {
		c.Ask = "Update the looprail files to the current spec?"
	} else {
		auto, hand := 0, 0
		for _, f := range m.Files {
			auto += f.Automatic
			hand += f.ByHand
		}
		c.Ask = fmt.Sprintf("%s loads files as old as spec %s, and looprail reads %s. Update %s: %d changes looprail makes, %d left to you?",
			m.File, m.From, m.To, plural(len(m.Files), "file", "files"), auto, hand)
		c.Note = "The Expert page shows the diff of each file."
		if n := len(m.Warnings); n > 0 {
			c.Note = fmt.Sprintf("%s will still not load once updated. The Expert page lists why, and shows the diff of each file.", plural(n, "file", "files"))
		}
	}
	c.Buttons = []Button{{Value: "update", Label: "Update the files", Primary: true}, {Value: "keep", Label: "Do not update"}}
}

// questionCard is the form of a question: an agent's, in its kind's shape,
// or a step's, a failure's or the operator's, by its choices or as text.
func (b *builder) questionCard(c *Card, r *model.Request) {
	c.Shape, c.Ask, c.Failure, c.Fail = shapeQuestion, r.Ask, r.Failure, r.Failure != nil
	c.Where = "The run itself"
	if r.About != "" {
		c.Where = "The run itself: " + strings.ReplaceAll(r.About, "_", " ")
	}
	if n, chain := b.find(r.Step); n != nil {
		c.Where = crumb(append(chain, progress.Link{Node: n}))
		c.Node, c.NodeName = n.Loop, n.Name
		if r.Item != nil {
			c.Node += fmt.Sprintf("[%d]", *r.Item)
			c.Where += fmt.Sprintf(" · item %d", *r.Item+1)
		}
	} else if r.Step != "" {
		c.Where = r.Step
	}
	if at := b.waits.OpenSince(r.ID, r.Step); !at.IsZero() {
		cl := b.clockOf(b.now.Sub(at), true)
		c.Since = &cl
	}
	if r.Source == events.SourceAgent {
		b.agentCard(c, r)
		return
	}
	if r.About == events.AboutOperatorCommand {
		commandCard(c, r)
		return
	}
	if r.Failure != nil {
		c.OpLines = b.opLines(r)
	}
	for i, ch := range r.Choices {
		c.Buttons = append(c.Buttons, Button{Value: ch, Label: ch, Primary: i == 0 && ch != "stop", Danger: ch == "stop"})
	}
	if len(r.Choices) == 0 {
		c.Text, c.Buttons = true, []Button{{Value: "send", Label: "Send", Primary: true}}
	}
}

// commandCard is the form of a command the operator asks a person to run:
// a box that holds the command, which Run edited sends.
func commandCard(c *Card, r *model.Request) {
	c.Shape, c.Where = shapeCommand, "The run's operator"
	c.Text, c.TextLabel = true, "The command Run edited runs"
	if r.Command != nil {
		c.TextValue = r.Command.Run
		c.Cwd = r.Command.Cwd
	}
	c.Buttons = []Button{{Value: "run", Label: "Run it", Primary: true}, {Value: "run_edited", Label: "Run edited"}, {Value: "decline", Label: "Decline", NoValidate: true}}
}

// agentCard is the form of an agent's question, in its kind's shape.
func (b *builder) agentCard(c *Card, r *model.Request) {
	q := askhuman.Request{Kind: askhuman.Kind(r.QuestionKind), Schema: r.Schema, Default: r.Default}
	for _, o := range r.Options {
		q.Options = append(q.Options, askhuman.Option{ID: o.ID, Label: o.Label, Description: o.Description})
	}
	if suffix, _ := q.Legacy(); suffix != "" {
		c.Ask = strings.TrimSuffix(r.Ask, suffix)
	}
	c.Shape, c.Kind = shapeAgent, string(q.EffectiveKind())
	label := func(o events.Option) string {
		if o.Label != "" {
			return o.Label
		}
		return o.ID
	}
	switch q.EffectiveKind() {
	case askhuman.KindChoice:
		for i, o := range r.Options {
			c.Buttons = append(c.Buttons, Button{Value: o.ID, Label: label(o), Primary: i == 0})
		}
	case askhuman.KindConfirm:
		c.Buttons = []Button{{Value: "yes", Label: "Yes", Primary: true}, {Value: "no", Label: "No"}}
	case askhuman.KindMultiChoice:
		for _, o := range r.Options {
			c.Options = append(c.Options, Button{Value: o.ID, Label: label(o)})
		}
		c.Buttons = []Button{{Value: "send", Label: "Send", Primary: true}}
	case askhuman.KindForm:
		if form, err := askhuman.ParseForm(r.Schema); err == nil {
			for _, f := range form.Fields {
				fd := Field{Name: f.Name, Label: f.Name, Description: f.Description, Choices: f.Enum, Required: f.Required, Value: textIf(f.Default)}
				if f.Title != "" {
					fd.Label = f.Title
				}
				if f.Type == askhuman.TypeBoolean && len(fd.Choices) == 0 {
					fd.Choices = []string{"yes", "no"}
				}
				c.Fields = append(c.Fields, fd)
			}
		}
		c.Buttons = []Button{{Value: "send", Label: "Send", Primary: true}}
	default:
		c.Text, c.Buttons = true, []Button{{Value: "send", Label: "Send", Primary: true}}
	}
	c.Buttons = append(c.Buttons, Button{Value: "decline", Label: "Leave it to the agent", NoValidate: true})
	if p := r.Proposal; p != nil {
		c.Proposal = strings.TrimSpace(textIf(p.Value) + " " + p.Text)
	}
	if n := len(r.Attachments); n > 0 {
		c.Note = fmt.Sprintf("The question shows %s: the Expert page opens them.", plural(n, "file", "files"))
	}
	for _, e := range r.Errors {
		for i := range c.Fields {
			if c.Fields[i].Name == e.Field {
				c.Fields[i].Error = e.Message
			}
		}
		if e.Field != "" && !slices.ContainsFunc(c.Fields, func(f Field) bool { return f.Name == e.Field }) {
			c.Errors = append(c.Errors, e.Message)
		}
	}
}

// find is the step of the tree whose event name is key, and the way down
// to it.
func (b *builder) find(key string) (*progress.Node, []progress.Link) {
	if key == "" {
		return nil, nil
	}
	var found *progress.Node
	var way []progress.Link
	var look func(f *progress.Frame, chain []progress.Link)
	look = func(f *progress.Frame, chain []progress.Link) {
		for _, n := range f.Nodes {
			if found != nil {
				return
			}
			if n.Key == key {
				found, way = n, chain
				return
			}
			if n.Frame != nil && (len(n.Items) <= 1) {
				var it *progress.Item
				if len(n.Items) == 1 {
					it = n.Items[0]
				}
				look(n.Frame, append(slices.Clone(chain), progress.Link{Node: n, Item: it}))
			}
			if len(n.Items) > 1 {
				for _, it := range n.Items {
					if it.Frame != nil {
						look(it.Frame, append(slices.Clone(chain), progress.Link{Node: n, Item: it}))
					}
				}
			}
		}
	}
	look(b.root, nil)
	return found, way
}

// inputField is the field of an input of the run.
func inputField(name, description string, schema map[string]any, value any, err string) Field {
	f := Field{Name: name, Label: name, Description: description, Value: textIf(value), Error: err}
	if enum, ok := schema["enum"].([]any); ok {
		for _, v := range enum {
			f.Choices = append(f.Choices, textOf(v))
		}
	}
	if t, _ := schema["type"].(string); t == "boolean" && len(f.Choices) == 0 {
		f.Choices = []string{"true", "false"}
	}
	if t, _ := schema["type"].(string); t == "array" || t == "object" {
		f.Long = true
	}
	return f
}

func firstOf(a, b any) any {
	if a != nil {
		return a
	}
	return b
}

// textIf is a value as a person types it, empty for none.
func textIf(v any) string {
	if v == nil {
		return ""
	}
	return textOf(v)
}

// opLines are the operator's latest investigation and proposal about the
// step and item of the failure r, as their events say them.
func (b *builder) opLines(r *model.Request) []string {
	op := b.run.Operator
	if op == nil {
		return nil
	}
	var lines []string
	for _, kind := range []string{opInvestigation, opProposal} {
		for _, ev := range slices.Backward(op.Events) {
			if ev.Kind == kind && ev.Step == r.Step && sameItem(ev.Item, r.Item) && ev.Text != "" {
				lines = append(lines, ev.Text)
				break
			}
		}
	}
	return lines
}

func sameItem(a, c *int) bool {
	return a == nil && c == nil || a != nil && c != nil && *a == *c
}

// The kinds of the operator's events a failure's card shows.
const (
	opInvestigation = "investigation"
	opProposal      = "proposal"
)
