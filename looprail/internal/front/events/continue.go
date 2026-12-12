package events

// ContinueReply is the continue reply: whether to continue from a
// checkpoint, as the question it names asks.
type ContinueReply struct {
	ReplyMeta
	Continue *bool `json:"continue"`
	// Question is the event the reply answers, QuestionCheckpoint or
	// QuestionProceed. Empty, it answers whichever of the two is open.
	Question string `json:"question,omitempty"`
}

// The questions a continue reply answers, by the event that asks each.
const (
	QuestionCheckpoint = "checkpoint"
	QuestionProceed    = "proceed"
)

func init() {
	accepted := true
	register(entry{
		order: 20, name: "continue", direction: DirReply, key: "continue",
		summary: "Answers a checkpoint or proceed event.",
		details: []string{
			"Anything other than true or false gets bad input with field continue.",
			"The first reply answers the open question and closes it. Any reply read while none is open, as one more before the next question's event, gets not waiting.",
			"A reply that names no question answers the open one. One that names a question answers only it, so a late or repeated reply naming checkpoint never answers the proceed event after it.",
		},
		example: ContinueReply{Continue: &accepted, Question: QuestionCheckpoint},
		fields: map[string]Doc{
			"continue": {Type: "boolean", What: "To a checkpoint event, true continues from the checkpoint and false starts from the first step. To a proceed event, true continues anyway and false ends the run."},
			"question": {Type: "string", What: "The event the reply answers, checkpoint or proceed. Absent, the reply answers the question that is open. Named, it gets not waiting while the other one waits. Any other value gets bad input."},
		},
	})
}
