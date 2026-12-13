package events

// SignalReply is the signal reply: a signal to a step of kind wait that
// waits on until.signal (LRP-0044), which releases it or fails it.
type SignalReply struct {
	ReplyMeta
	// Signal names the step, or <step>[<index>] for an item of a for_each
	// step.
	Signal string `json:"signal"`
	// Fail is false for a release, which passes the step, and true for a
	// failure, which fails it.
	Fail bool `json:"fail,omitempty"`
	// Message is one line the signal carries.
	Message string `json:"message,omitempty"`
}

func init() {
	register(entry{
		order: 70, name: "signal", direction: DirReply, key: "signal",
		summary: "Sends a signal to a wait step that waits on until.signal, to release it or fail it.",
		details: []string{
			"A waiting until.signal step takes the first signal: a release passes the step, and a failure fails it, with the message as its reason. The signal event says it was taken.",
			"A step that was waiting when the run stopped keeps the signal, which it applies once the run resumes: the signal event says kept, or replaced when it took the place of one kept before.",
			"A signal that came before the step waits gets not waiting, with why: the run has not started its steps, the step has not started to wait, or it is in its retry_delay.",
			"An early signal is not kept, so a sender that may be early sends it again until it is taken.",
			"Any other signal gets refused, with why, and changes nothing: one to a step that settled, that does not wait on a signal, that names no item of a for_each step, or to a run that ended.",
			"A signal that is no step's name, a fail that is no boolean or a message that is no string gets bad input with field signal.",
		},
		example: SignalReply{ReplyMeta: ReplyMeta{ID: "r5"}, Signal: "deploy-ready", Message: "The staging deploy is up."},
		fields: map[string]Doc{
			"signal":  {Type: "string", What: "The wait step the signal is for, named as in a step event, or <step>[<index>] for an item of a for_each step."},
			"fail":    {Type: "boolean", What: "false, or absent, releases the step, which passes; true fails it."},
			"message": {Type: "string", What: "Optional: one line the signal carries, such as why the step is released or failed."},
		},
	})
}
