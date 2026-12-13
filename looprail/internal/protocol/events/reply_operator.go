package events

// OperatorReply is the operator reply: ask the run's operator a question,
// have it reflect on the run, or stop one of its turns.
type OperatorReply struct {
	ReplyMeta
	Operator string `json:"operator"`
	Question string `json:"question,omitempty"`
	Turn     string `json:"turn,omitempty"`
}

// The actions of an operator reply.
const (
	OperatorAsk     = "ask"
	OperatorReflect = "reflect"
	OperatorStop    = "stop"
)

func init() {
	register(entry{
		order: 50, name: "operator", direction: DirReply, key: "operator",
		summary: "Puts a person's question to the run's operator, has it reflect on a run that ended, or stops a turn by its id.",
		details: []string{
			"Only once the run has an operator, as the run event's operator says, and the run never waits for it.",
			"The outcome of ask and reflect is the operator_turn event of the turn they made, whose reply is this reply's id; a stop's is the operator_turn of the turn it stopped.",
			"Any other action, or an ask with no question or a stop with no turn, gets bad input with field operator; one while the run has no operator gets not waiting.",
			"One the operator would not do, such as a reflect while the run goes or a stop of no turn it runs or queues, gets refused.",
		},
		example: OperatorReply{ReplyMeta: ReplyMeta{ID: "r3"}, Operator: OperatorAsk, Question: "Why does the login test need a fixture?"},
		fields: map[string]Doc{
			"operator": {Type: "string", What: "ask, reflect or stop."},
			"question": {Type: "string", What: "For ask, the question."},
			"turn":     {Type: "string", What: "For stop, the id of the turn, as operator_work or operator_turn showed it."},
		},
	})
}
