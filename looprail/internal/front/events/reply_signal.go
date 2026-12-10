package events

// SignalReply is the signal reply: a signal to a step of kind wait that
// waits on until.signal, which releases it or fails it.
//
// It is planned, by LRP-0044, draft, and wait steps (LRP-0041, draft) are
// not implemented, so the run refuses every signal today. The planned
// behaviour: a signal reaches only a waiting until.signal step; a release
// passes it and a failure fails it; anything else is refused; a signal to
// a stopped run is kept in the run folder and applied on resume, and the
// last one kept wins.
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
		summary: "Planned, LRP-0044, draft: sends a signal to a wait step that waits on until.signal, to release it or fail it, and is refused today.",
		details: []string{
			"Wait steps are not implemented, so every signal gets not waiting today, with a message that no step takes a signal yet.",
			"Planned: a signal reaches only a waiting until.signal step. A release passes the step, and a failure fails it.",
			"Planned: anything else is refused, such as a signal to a step that does not wait on a signal.",
			"Planned: a signal to a stopped run is kept in the run folder and applied on resume, and the last one kept wins.",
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
