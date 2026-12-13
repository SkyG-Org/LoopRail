package events

// AnswerReply is the answer reply: it answers a question, with an action,
// text, values or files.
type AnswerReply struct {
	ReplyMeta
	Answer string   `json:"answer"`
	Action string   `json:"action,omitempty"`
	Text   string   `json:"text,omitempty"`
	Values any      `json:"values,omitempty"`
	Files  []string `json:"files,omitempty"`
}

func init() {
	register(entry{
		order: 30, name: "answer", direction: DirReply, key: "answer",
		summary: "Answers a question by its id, with action, text or both, or a typed question with values, and an agent's with files as well or alone.",
		details: []string{
			"For a failure, retry runs the step again with text as the person's feedback; with text, a step that is not an agent step first has the agent it needs fix it in its live session.",
			"skip continues past the failure and stop ends the run; feedback tells the agent's live session text as what a person who reviewed the failure says and runs the gate again, spending a retry.",
			"ask puts text, or why it failed when text is empty, to that session and asks again with its reply, spending none; fix runs the operator's proposed fix step as the step fix-<number> of this run only.",
			"With fix, text is the command or brief that replaces the proposed one, recorded as edited by a person. For a human step, action, or text alone, becomes the step's answer output.",
			"Text alone means what it always has: stop stops, and anything else continues past a failure; to a failover, though, it is refused and asked again unless it is stop.",
			"Text alone stops no agent's question, but stop stops a human step's typed one, which refuses text beside a value, files and decline. An answer that does not fit gets bad input naming the id and field.",
		},
		example: AnswerReply{Answer: "q3", Action: "feedback", Text: "The login fixture is in testdata; use it."},
		fields: map[string]Doc{
			"answer": {Type: "string", What: "The question's id, or for older producers a step name when no waiting question has that id: a step named q2 is answered by name only while no q2 waits. Answer a for_each step's questions by id."},
			"action": {Type: "string", What: "One of the question's choices, or for an agent's question decline, listed or not, which leaves the answer to the agent. Any other gets bad input with field action, and the question still waits."},
			"text":   {Type: "string", What: "The answer as text, required without action, values or files; with action, a note beside the choice; for an agent's question, a text answer or a note beside values; a human step's takes no note."},
			"values": {Type: "any", What: "A typed question's answer in its kind's shape: text a string, confirm a boolean, choice an option id, multi_choice a list of ids, form an object of the schema. Null gets bad input: values is null."},
			"files":  {Type: "array of string", What: "The paths of files the answer gives an agent's question. Absent when none. A human step's typed question gets bad input on files; one with no kind on values, for values or files alike."},
		},
	})
}
