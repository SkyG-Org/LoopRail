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
		when:    "The run's operator did something: it started, replaced one of its sessions, wrote a note on a step or on the run, ended an investigation, ran a script, proposed a fix step, gave up, reflected or failed, or a person ran its fix step, or, once the run ended with turns still queued, it asked whether to finish them and heard the answer. Only a run with an operator sends it, and the run never waits for it. When it failed, its failure question stands and is answered as before. text is at most 300 characters; the whole note is in the run folder's operator/notes.md.",
		example: Operator{Event: "operator", Kind: "investigation", Step: "test", Text: "The fixture testdata/login.json was never copied to .tmp/.", Tokens: &Tokens{In: 18200, Out: 900}, Seconds: 41.5, Verdict: "answer"},
		fields: map[string]Doc{
			"event":          {Type: "string", What: "Always operator."},
			"kind":           {Type: "string", What: "What the operator did: started, replaced for a session it closed and starts anew, with why in text (its turn count, its context size or an error), note, title for the run's title it set, investigation, script, proposal for a fix step or for an answer to a step agent's question, gave_up, reflect, failed, fix for a fix step a person ran, queued for the question it asks once the run ended with turns queued, with the question in text, or queue_answer for its answer, with text finish or close and who gave it, as finish: a person answered or close: no answer in 30s."},
			"step":           {Type: "string", What: "The step it is about, named as in step events. Absent when it is about the run itself."},
			"item":           {Type: "integer", What: "The for_each item it is about. Absent for any other step."},
			"text":           {Type: "string", What: "The note for note, the title for title, why it failed for failed, the question for queued, the answer and who gave it for queue_answer, and a line on what it did for the others, at most 300 characters. Absent when it has none."},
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
