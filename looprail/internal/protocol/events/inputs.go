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
		fields[i] = Field{Name: in.Name, Description: in.Description, Default: in.Default, Schema: in.Schema.Table()}
	}
	return fields
}

func init() {
	register(entry{
		order: 10, name: "inputs", direction: DirEvent,
		summary: "Before anything runs, only when a static input is missing or wrong.",
		details: []string{"An input with no default is required."},
		example: Inputs{Event: "inputs", Fields: []Field{
			{Name: "slug", Description: "A short name for the branch.", Schema: map[string]any{"type": "string", "minLength": 1}},
			{Name: "count", Description: "How many to make.", Default: 2, Schema: map[string]any{"type": "integer", "minimum": 1.0}},
		}},
		fields: map[string]Doc{
			"event":  {Type: "string", What: "Always inputs."},
			"fields": {Type: "array", What: "One entry per static input still to ask for, in the file's order."},

			"fields.name":        {Type: "string", What: "The input's name."},
			"fields.description": {Type: "string", What: "What the input is for."},
			"fields.default":     {Type: "any", What: "The value an empty answer takes. Absent means the input is required."},
			"fields.schema":      {Type: "object", What: "The input's JSON Schema: its type and bounds."},
		},
	})
}
