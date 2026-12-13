package events

// ControlReply is the control reply: pause, resume or kill the run.
type ControlReply struct {
	ReplyMeta
	Control string `json:"control"`
}

// The actions of a control reply.
const (
	ControlPause  = "pause"
	ControlResume = "resume"
	ControlKill   = "kill"
)

func init() {
	register(entry{
		order: 40, name: "control", direction: DirReply, key: "control",
		summary: "Pauses, resumes or kills the run, once it takes controls, as the run event's controls says.",
		details: []string{
			"A pause lets the units already running finish and starts no other, and the run event says pausing and then paused.",
			"resume lets the run go on; kill ends it at once, and done follows.",
			"Any other action gets bad input with field control, and a control while the run takes none gets not waiting.",
			"One the run would not do, such as a pause of a paused run, gets refused.",
		},
		example: ControlReply{ReplyMeta: ReplyMeta{ID: "r2"}, Control: ControlPause},
		fields: map[string]Doc{
			"control": {Type: "string", What: "pause, resume or kill."},
		},
	})
}
