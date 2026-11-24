package events

// Live is the live event: one line of an agent's thinking, or one tool call
// of it.
type Live struct {
	Event string `json:"event"`
	Step  string `json:"step"`
	Item  *int   `json:"item,omitempty"`
	// Kind is thought or tool.
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// LineMax is the most characters the text of a live or operator event
// holds; a longer one is cut and ends in an ellipsis.
const LineMax = 300

func init() {
	register(entry{
		order: 80, name: "live", direction: DirEvent,
		when:    "A line of an agent's thinking, or a tool call of an agent, while its step runs. Not part of any step event, and not kept: a reader that wants a trail shows the last few. A thought goes out once its line is complete, at most 300 characters.",
		example: Live{Event: "live", Step: "code", Kind: "tool", Text: "Read main.go"},
		fields: map[string]Doc{
			"event": {Type: "string", What: "Always live."},
			"step":  {Type: "string", What: "The step the line comes from, named as in step events."},
			"item":  {Type: "integer", What: "The item of a for_each step the line comes from. Absent for any other step."},
			"kind":  {Type: "string", What: "thought for a line of thinking, tool for a tool call."},
			"text":  {Type: "string", What: "The line."},
		},
	})
}
