package events

// Operator is the operator event: one thing the run's operator did.
type Operator struct {
	Event   string  `json:"event"`
	Kind    string  `json:"kind"`
	Step    string  `json:"step,omitempty"`
	Item    *int    `json:"item,omitempty"`
	Text    string  `json:"text,omitempty"`
	Tokens  *Tokens `json:"tokens,omitempty"`
	Seconds float64 `json:"seconds,omitempty"`
	Verdict string  `json:"verdict,omitempty"`
	Edited  bool    `json:"edited,omitempty"`
}

func init() {
	register(entry{
		order: 60, name: "operator", direction: DirEvent,
		summary: "The run's operator did something, as kind says, or a person ran the fix step it proposed.",
		details: []string{
			"Only a run with an operator sends it, and the run never waits for it. When the operator failed, its failure question stands and is answered as before.",
			"A note is on a step or on the run, and the whole note is in the run folder's operator/notes.md; title is for the run's title the operator set.",
			"replaced is for a session it closed and starts anew, with why in text: its turn count, its context size or an error.",
			"proposal is for a fix step or for an answer to a step agent's question, fix for a fix step a person ran, and command for a command it asked a person to run and then for what came of it.",
			"queued is the question it asks once the run ended with turns still queued, whether to finish them; queue_answer is the answer it heard, with text finish or close and who gave it.",
			"queue_answer's text reads as finish: a person answered, or close: no answer in 30s.",
		},
		example: Operator{Event: "operator", Kind: "investigation", Step: "test", Text: "The fixture testdata/login.json was never copied to .tmp/.", Tokens: &Tokens{In: 18200, Out: 900}, Seconds: 41.5, Verdict: "answer"},
		fields: map[string]Doc{
			"event":          {Type: "string", What: "Always operator."},
			"kind":           {Type: "string", What: "What the operator did: started, replaced, note, title, investigation once one ended, script it ran, proposal, gave_up, reflect, failed, fix, queued, queue_answer or command."},
			"step":           {Type: "string", What: "The step it is about, named as in step events. Absent when it is about the run itself."},
			"item":           {Type: "integer", What: "The for_each item it is about. Absent for any other step."},
			"text":           {Type: "string", What: "The note for note, the title for title, why for failed, the question for queued, the answer and who gave it for queue_answer, else a line on what it did; at most 300 characters. Absent when none."},
			"tokens":         {Type: "object", What: "What the operator's turn spent. Absent for an event that is not a turn's."},
			"tokens.in":      {Type: "integer", What: "Input tokens of the turn, cached tokens included."},
			"tokens.out":     {Type: "integer", What: "Output tokens of the turn."},
			"tokens.context": {Type: "integer", What: "The context size of the turn."},
			"seconds":        {Type: "number", What: "How long the turn took. Absent for an event that is not a turn's."},
			"verdict":        {Type: "string", What: "How an investigation ended: answer when the operator responded with its sections, give_up when it found no answer, stopped when a person stopped it from the web page."},
			"edited":         {Type: "boolean", What: "Set on a fix event when a person replaced the proposed command or brief with an answer's text."},
		},
	})
}
