package events

// ContinueReply is the continue reply: whether to continue from a
// checkpoint.
type ContinueReply struct {
	ReplyMeta
	Continue *bool `json:"continue"`
}

func init() {
	accepted := true
	register(entry{
		order: 20, name: "continue", direction: DirReply, key: "continue",
		summary: "Answers a checkpoint event.",
		details: []string{"Anything other than true or false gets bad input with field continue."},
		example: ContinueReply{Continue: &accepted},
		fields: map[string]Doc{
			"continue": {Type: "boolean", What: "True continues from the checkpoint. False starts from the first step."},
		},
	})
}
