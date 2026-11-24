package events

// InputsReply is the inputs reply: values for the inputs an inputs event
// asked for.
type InputsReply struct {
	ReplyMeta
	Inputs map[string]any `json:"inputs"`
}

func init() {
	register(entry{
		order: 10, name: "inputs", direction: DirReply, key: "inputs",
		when:    "Answers an inputs event. Merged over the inputs the command line gave. Each input still wrong gets a bad input error, and the run waits again.",
		example: InputsReply{Inputs: map[string]any{"slug": "fix-login"}},
		fields: map[string]Doc{
			"inputs": {Type: "object", What: "Values for the inputs the inputs event asked for, by name."},
		},
	})
}
