package events

// Limits is the limits event: how many units hold or wait for a slot of
// each limit key.
type Limits struct {
	Event  string           `json:"event"`
	Limits map[string]Limit `json:"limits"`
}

// Limit is one limit key's slots. Waiting is set only when the key has a
// cap.
type Limit struct {
	Max     int  `json:"max,omitempty"`
	InUse   int  `json:"in_use"`
	Waiting *int `json:"waiting,omitempty"`
}

func init() {
	waiting := 1
	register(entry{
		order: 70, name: "limits", direction: DirEvent,
		summary: "How many units hold a slot of each limit key, and how many wait for one.",
		details: []string{"At most once every 250 ms, and only when the numbers changed; the last numbers always go out before done."},
		example: Limits{Event: "limits", Limits: map[string]Limit{
			"agent.claude-agent-acp": {Max: 2, InUse: 2, Waiting: &waiting},
			"shell":                  {InUse: 1},
		}},
		fields: map[string]Doc{
			"event":  {Type: "string", What: "Always limits."},
			"limits": {Type: "object", What: "One entry per limit key in use or capped. The key is the limit's name, such as shell or agent.claude-agent-acp."},

			"limits.max":     {Type: "integer", What: "The cap, from the file or --limit. Absent when the key has no cap."},
			"limits.in_use":  {Type: "integer", What: "How many units hold a slot of the key."},
			"limits.waiting": {Type: "integer", What: "How many units wait for a slot. Present only when the key has a cap."},
		},
	})
}
