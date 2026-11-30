package events

import (
	"errors"
	"slices"
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// Confirm is the confirm event: everything a run is about to start with,
// resolved, for a person to confirm or change.
type Confirm struct {
	Event string `json:"event"`
	// File is the looprail's path, "-" for stdin.
	File   string         `json:"file,omitempty"`
	Inputs []ConfirmInput `json:"inputs,omitempty"`
	Agents []ConfirmAgent `json:"agents,omitempty"`
	Limits []ConfirmLimit `json:"limits,omitempty"`
	Kinds  []ConfirmLimit `json:"kinds,omitempty"`
}

// The sources of a confirmed input.
const (
	// SourceGiven is an input the command line gave.
	SourceGiven = "given"
	// SourceDefault is an input that takes its default.
	SourceDefault = "default"
	// SourceRequired is an input nothing gave and that has no default.
	SourceRequired = "required"
)

// The sources of a confirmed limit.
const (
	// LimitFile is a cap the looprail's own [limits] sets.
	LimitFile = "file"
	// LimitNested is a cap only a looprail it runs sets.
	LimitNested = "nested"
	// LimitFlag is a cap --limit or --kind-limit sets.
	LimitFlag = "flag"
	// LimitDefault is a kind limit's built-in value.
	LimitDefault = "default"
	// LimitNone is a key no cap holds.
	LimitNone = "none"
)

// ConfirmInput is one static input of the confirm event, with the value the
// run would take.
type ConfirmInput struct {
	Name        string         `json:"name"`
	Type        string         `json:"type"`
	Description string         `json:"description,omitempty"`
	Values      []string       `json:"values,omitempty"`
	Min         *float64       `json:"min,omitempty"`
	Max         *float64       `json:"max,omitempty"`
	MinLength   *spec.Int      `json:"min_length,omitempty"`
	MaxLength   *spec.Int      `json:"max_length,omitempty"`
	Default     any            `json:"default,omitempty"`
	Schema      map[string]any `json:"schema,omitempty"`
	Value       any            `json:"value,omitempty"`
	Source      string         `json:"source"`
}

// Field is the input as the inputs event shows it.
func (c ConfirmInput) Field() Field {
	return Field{Name: c.Name, Type: c.Type, Description: c.Description, Values: c.Values, Min: c.Min, Max: c.Max,
		MinLength: c.MinLength, MaxLength: c.MaxLength, Default: c.Default, Schema: c.Schema}
}

// ConfirmAgent is a named agent with more than one model of its own, the
// choices of how the run uses them.
type ConfirmAgent struct {
	Name string `json:"name"`
	// Models names each of the agent's configured models, in its order.
	Models []string `json:"models"`
	// Pinned is the index of the model the run is pinned to, and absent
	// when the agent fails over in its order.
	Pinned *int `json:"pinned,omitempty"`
}

// ConfirmLimit is one limit's cap and where it comes from.
type ConfirmLimit struct {
	Key    string `json:"key"`
	Max    int    `json:"max,omitempty"`
	Source string `json:"source"`
}

// ErrDeclined is the error of a confirmation a person declined.
var ErrDeclined = errors.New("cancelled at the confirmation, before any step ran")

// ConfirmReply is the confirm reply: a person's choice on a confirm event.
type ConfirmReply struct {
	ReplyMeta
	Confirm *ConfirmChoice `json:"confirm"`
}

// ConfirmChoice is what a confirm reply holds.
type ConfirmChoice struct {
	// Start is true to start the run, false to cancel it.
	Start  bool            `json:"start"`
	Inputs map[string]any  `json:"inputs,omitempty"`
	Models map[string]*int `json:"models,omitempty"`
	Limits map[string]int  `json:"limits,omitempty"`
	Kinds  map[string]int  `json:"kinds,omitempty"`
}

// The fields of the bad input errors a confirm reply causes, besides an
// input's own name.
const (
	ConfirmModels = "models."
	ConfirmLimits = "limits."
	ConfirmKinds  = "kinds."
)

func init() {
	three := 3
	low := 1.0
	register(entry{
		order: 8, name: "confirm", direction: DirEvent,
		when: "Before anything runs, only for a new run a person starts with --web or the terminal UI. Never with --std or --detach, for a run an MCP server starts, for one that continues from a checkpoint, or with --yes. The run waits for the confirm reply: start true starts it, false cancels it. A wrong value gets a bad input error, with field an input's name, or models.<agent>, limits.<key> or kinds.<kind>, and the run waits again. It replaces the inputs event: a required input is asked for here.",
		example: Confirm{Event: "confirm", File: "looprail.toml",
			Inputs: []ConfirmInput{
				{Name: "slug", Type: "string", Description: "A short name for the branch.", Schema: map[string]any{"type": "string"}, Value: "fix-login", Source: SourceGiven},
				{Name: "count", Type: "int", Min: &low, Default: 2, Schema: map[string]any{"type": "integer", "minimum": 1.0}, Value: 2, Source: SourceDefault},
			},
			Agents: []ConfirmAgent{{Name: "coder", Models: []string{"claude opus-5-5", "codex gpt-5"}, Pinned: &three}},
			Limits: []ConfirmLimit{{Key: "agent.claude-agent-acp", Max: 2, Source: LimitFile}, {Key: "shell", Source: LimitNone}},
			Kinds:  []ConfirmLimit{{Key: "agent", Max: 30, Source: LimitDefault}},
		},
		fields: map[string]Doc{
			"event": {Type: "string", What: "Always confirm."},
			"file":  {Type: "string", What: "The looprail's path, or - when it comes on stdin."},

			"inputs":             {Type: "array", What: "One entry per static input, in the file's order, with the value the run would take."},
			"inputs.name":        {Type: "string", What: "The input's name."},
			"inputs.type":        {Type: "string", What: "The input's type: string, int, float, bool, enum or list."},
			"inputs.description": {Type: "string", What: "What the input is for."},
			"inputs.values":      {Type: "array of string", What: "An enum's allowed values."},
			"inputs.min":         {Type: "number", What: "A number input's lower bound."},
			"inputs.max":         {Type: "number", What: "A number input's upper bound."},
			"inputs.min_length":  {Type: "integer", What: "A string input's shortest length."},
			"inputs.max_length":  {Type: "integer", What: "A string input's longest length."},
			"inputs.default":     {Type: "any", What: "The value an empty answer takes. Absent means the input is required."},
			"inputs.schema":      {Type: "object", What: "The input's JSON Schema: its type and bounds, as the keys above give them."},
			"inputs.value":       {Type: "any", What: "The value the run would take: the one the command line gave, else the default. Absent for a required input nothing gave."},
			"inputs.source":      {Type: "string", What: "Where value comes from: given, default or required."},

			"agents":        {Type: "array", What: "One entry per named agent, in name order. An agent with one model is shown, and not changed."},
			"agents.name":   {Type: "string", What: "The agent's name."},
			"agents.models": {Type: "array of string", What: "The agent's configured models, each as its provider and model, in the order the agent tries them."},
			"agents.pinned": {Type: "integer", What: "The index in models of the one model the run is pinned to, which it never fails over from. Absent when the agent uses its models in order."},

			"limits":        {Type: "array", What: "The limits that cap this run's steps, one per key a step counts against."},
			"limits.key":    {Type: "string", What: "The limit's key: shell, agent.<command> or decision-model.<provider>."},
			"limits.max":    {Type: "integer", What: "The cap on steps of the key running at once in this run. Absent when no cap holds."},
			"limits.source": {Type: "string", What: "Where the cap comes from: file, nested (only a looprail it runs sets it), flag or none."},

			"kinds":        {Type: "array", What: "The kind limits, which cap the steps of a kind across every run of your home."},
			"kinds.key":    {Type: "string", What: "The kind: agent, shell, mcp or api."},
			"kinds.max":    {Type: "integer", What: "The cap on steps of the kind running at once across every run."},
			"kinds.source": {Type: "string", What: "Where the cap comes from: default or flag."},
		},
	})
	register(entry{
		order: 5, name: "confirm", direction: DirReply, key: "confirm",
		when:    "Answers a confirm event: start true starts the run with the choices, false cancels it before any step. An absent input, limit or model keeps what the confirm event showed.",
		example: ConfirmReply{Confirm: &ConfirmChoice{Start: true, Inputs: map[string]any{"slug": "fix-login"}, Models: map[string]*int{"coder": &three}, Limits: map[string]int{"shell": 4}}},
		fields: map[string]Doc{
			"confirm":        {Type: "object", What: "The choice."},
			"confirm.start":  {Type: "boolean", What: "True starts the run, false cancels it."},
			"confirm.inputs": {Type: "object", What: "Values for the inputs, by name."},
			"confirm.models": {Type: "object", What: "By agent name, the index of the model to pin the run to, or null to use the agent's models in order."},
			"confirm.limits": {Type: "object", What: "By limit key, the cap on this run."},
			"confirm.kinds":  {Type: "object", What: "By kind, the cap across every run of your home."},
		},
	})
}

// Has says whether field names an input, an agent's models or a limit of
// the confirm event, as the field of a bad input error does.
func (c *Confirm) Has(field string) bool {
	switch {
	case strings.HasPrefix(field, ConfirmModels):
		return slices.ContainsFunc(c.Agents, func(a ConfirmAgent) bool { return ConfirmModels+a.Name == field })
	case strings.HasPrefix(field, ConfirmLimits):
		return slices.ContainsFunc(c.Limits, func(l ConfirmLimit) bool { return ConfirmLimits+l.Key == field })
	case strings.HasPrefix(field, ConfirmKinds):
		return slices.ContainsFunc(c.Kinds, func(l ConfirmLimit) bool { return ConfirmKinds+l.Key == field })
	}
	return slices.ContainsFunc(c.Inputs, func(in ConfirmInput) bool { return in.Name == field })
}
