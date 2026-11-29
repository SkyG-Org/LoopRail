package events

import "errors"

// ErrInputsDeclined is the error of an inputs request a person declined.
var ErrInputsDeclined = errors.New("cancelled at the inputs, before any step ran")

// InputsReply is the inputs reply: values for the inputs an inputs event
// asked for, or a decline of the request.
type InputsReply struct {
	ReplyMeta
	Inputs map[string]any `json:"inputs"`
	// Cancel declines the request: the run ends before any step.
	Cancel bool `json:"cancel,omitempty"`
}

func init() {
	register(entry{
		order: 10, name: "inputs", direction: DirReply, key: "inputs",
		when:    "Answers an inputs event. Merged over the inputs the command line gave. Each input still wrong gets a bad input error, and the run waits again. With cancel true it declines the request instead: the run ends before any step, as a cancel at the confirmation does, and the values are ignored.",
		example: InputsReply{Inputs: map[string]any{"slug": "fix-login"}},
		fields: map[string]Doc{
			"inputs": {Type: "object", What: "Values for the inputs the inputs event asked for, by name. Ignored when cancel is true, but the key still names the reply."},
			"cancel": {Type: "boolean", What: "True declines the request: the run ends before any step, with exit 130 and the end cancelled. Absent or false gives the values."},
		},
	})
}
