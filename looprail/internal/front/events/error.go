package events

// Error is the error event: a reply, or an input the command line gave, is
// wrong, or a reply arrived that nothing is waiting for.
type Error struct {
	Event   string `json:"event"`
	Error   string `json:"error"`
	Field   string `json:"field,omitempty"`
	ID      string `json:"id,omitempty"`
	Step    string `json:"step,omitempty"`
	Message string `json:"message,omitempty"`
}

// The two kinds of error.
const (
	BadInput   = "bad input"
	NotWaiting = "not waiting"
)

func init() {
	register(entry{
		order: 20, name: "error", direction: DirEvent,
		when:    "A reply, or an input the command line gave, is wrong, or a reply arrived that nothing is waiting for. error is bad input (with message, and field when it is about one input or continue) or not waiting (with id or step for an answer, or message for inputs or continue).",
		example: Error{Event: "error", Error: BadInput, Field: "slug", Message: `"" is 0 characters, below min_length 1`},
		fields: map[string]Doc{
			"event":   {Type: "string", What: "Always error."},
			"error":   {Type: "string", What: "bad input or not waiting."},
			"field":   {Type: "string", What: "The input the bad input is about, or continue."},
			"id":      {Type: "string", What: "The question id a not waiting answer named."},
			"step":    {Type: "string", What: "The step a not waiting answer named."},
			"message": {Type: "string", What: "Why a bad input was refused, or which reply was not waited for."},
		},
	})
}
