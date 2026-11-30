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
	// Reply is the id of the reply that caused the error, when it had one.
	Reply string `json:"reply,omitempty"`
}

// The kinds of error.
const (
	BadInput   = "bad input"
	NotWaiting = "not waiting"
	// Refused is a well-formed reply the run would not do, such as a pause
	// of a run already paused.
	Refused = "refused"
)

func init() {
	register(entry{
		order: 20, name: "error", direction: DirEvent,
		when:    "A reply, or an input the command line gave, is wrong, or a reply arrived that nothing is waiting for. error is bad input (with message, field when it is about one input, continue, control, operator or a field of an answer, and id when an agent's question refused the answer), not waiting (with id or step for an answer, or message for the other replies), or refused (with message) for a control or operator reply the run would not do. An error a reply caused carries the reply's id as reply, when the reply had one.",
		example: Error{Event: "error", Error: BadInput, Field: "slug", Message: `"" is 0 characters, below minLength 1`, Reply: "r1"},
		fields: map[string]Doc{
			"event":   {Type: "string", What: "Always error."},
			"error":   {Type: "string", What: "bad input, not waiting or refused."},
			"field":   {Type: "string", What: "The input the bad input is about, or continue, control or operator, or the field of an answer, such as action or values."},
			"id":      {Type: "string", What: "The question id a not waiting answer named, or the agent's question whose answer a bad input refused."},
			"step":    {Type: "string", What: "The step a not waiting answer named."},
			"message": {Type: "string", What: "Why a bad input or a refused reply was refused, or which reply was not waited for."},
			"reply":   {Type: "string", What: "The id of the reply that caused the error. Absent when the reply had none, and for an error of the inputs the command line gave."},
		},
	})
}
