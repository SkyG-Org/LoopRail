package events

// InputsReply is the inputs reply: values for the inputs an inputs event
// asked for, or, with Cancel, the end of the run before any step.
type InputsReply struct {
	ReplyMeta
	Inputs map[string]any `json:"inputs"`
	// Cancel declines the inputs event: the run ends before any step, and
	// Inputs is ignored.
	Cancel bool `json:"cancel,omitempty"`
}

func init() {
	register(entry{
		order: 10, name: "inputs", direction: DirReply, key: "inputs",
		summary: "Answers an inputs event, merged over the inputs the command line gave.",
		details: []string{
			"Each input still wrong gets a bad input error, and the run waits again.",
			"With cancel true it declines the inputs event instead: the run ends before any step, with exit 130, and the values are ignored.",
			"A cancel other than true or false gets a bad input error with field cancel.",
		},
		example: InputsReply{Inputs: map[string]any{"slug": "fix-login"}},
		fields: map[string]Doc{
			"inputs": {Type: "object", What: "Values for the inputs the inputs event asked for, by name."},
			"cancel": {Type: "boolean", What: "True ends the run before any step, instead of giving the inputs. Absent or false gives them."},
		},
	})
}
