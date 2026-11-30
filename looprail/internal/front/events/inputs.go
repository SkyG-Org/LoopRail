package events

import "github.com/SkyG-Org/Looprail/looprail/internal/spec"

// Inputs is the inputs event: the static inputs still to ask for.
type Inputs struct {
	Event  string  `json:"event"`
	Fields []Field `json:"fields"`
}

// Fields is how the inputs event shows the inputs.
func Fields(inputs []spec.Input) []Field {
	fields := make([]Field, len(inputs))
	for i, in := range inputs {
		fields[i] = Field{Name: in.Name, Type: in.Type, Description: in.Description, Values: in.Values, Min: in.Min, Max: in.Max,
			MinLength: in.MinLength, MaxLength: in.MaxLength, Default: in.Default, Schema: in.Schema.Table()}
	}
	return fields
}

func init() {
	minL := spec.Int(1)
	def := spec.Int(2)
	one := 1.0
	register(entry{
		order: 10, name: "inputs", direction: DirEvent,
		when: "Before anything runs, only when a static input is missing or wrong. An input with no default is required.",
		example: Inputs{Event: "inputs", Fields: []Field{
			{Name: "slug", Type: "string", Description: "A short name for the branch.", MinLength: &minL, Schema: map[string]any{"type": "string", "minLength": 1}},
			{Name: "count", Type: "int", Description: "How many to make.", Min: &one, Default: &def, Schema: map[string]any{"type": "integer", "minimum": 1.0}},
		}},
		fields: map[string]Doc{
			"event":  {Type: "string", What: "Always inputs."},
			"fields": {Type: "array", What: "One entry per static input still to ask for, in the file's order."},

			"fields.name":        {Type: "string", What: "The input's name."},
			"fields.type":        {Type: "string", What: "The input's type: string, int, float, bool, enum or list."},
			"fields.description": {Type: "string", What: "What the input is for."},
			"fields.values":      {Type: "array of string", What: "An enum's allowed values."},
			"fields.min":         {Type: "number", What: "A number input's lower bound."},
			"fields.max":         {Type: "number", What: "A number input's upper bound."},
			"fields.min_length":  {Type: "integer", What: "A string input's shortest length."},
			"fields.max_length":  {Type: "integer", What: "A string input's longest length."},
			"fields.default":     {Type: "any", What: "The value an empty answer takes. Absent means the input is required."},
			"fields.schema":      {Type: "object", What: "The input's JSON Schema: its type and bounds, as the keys above give them."},
		},
	})
}
