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
		when:    "Answers a question, with action, text or both, or for an agent's question with values and files as well or alone. Answer by the question's id: answer is a question id first, and a step name only when no waiting question has that id, so a step named like an id, such as q2, is answered by name only while no question q2 waits. The step name is kept for older producers. For a for_each step, answer each question by its id. An action the question does not offer gets bad input with field action, and the question still waits. An answer with text alone means what it always has: stop stops, and anything else continues past a failure. A question with source agent also takes the action decline, whether its choices list it or not, which leaves the answer to the agent; text alone never stops the run; and an answer that does not fit the question's kind gets bad input with the question's id and the field, such as values, and the question still waits.",
		example: AnswerReply{Answer: "q3", Action: "feedback", Text: "The login fixture is in testdata; use it."},
		fields: map[string]Doc{
			"answer": {Type: "string", What: "The question's id, or, for older producers, a step name when no question with that id is waiting."},
			"action": {Type: "string", What: "One of the question's choices. For a failure, retry runs the step again with text as the person's feedback (a step that is not an agent step first has the agent it needs fix it in its live session, when text is set), skip continues past it, stop ends the run, feedback tells the agent's live session text as what a person who reviewed the failure says and runs the gate again, spending a retry, and ask puts text, or why it failed when text is empty, to that session and asks again with its reply, spending none, and fix runs the fix step the operator proposed, as the step fix-<number> of this run only. For a human step it becomes the step's answer output. For an agent's question, decline leaves the answer to the agent."},
			"text":   {Type: "string", What: "The answer as text, required when action and values are left out. Alone, it becomes a human step's answer output, and stop ends the run; with action, it is a note beside the choice, with retry the feedback the step runs again with, with feedback what the agent is told, with ask the question the agent answers, and with fix the command or brief that replaces the proposed one, recorded as edited by a person. A failover answer with text alone is refused and asked again, unless the text is stop. For an agent's question it is the answer of a text question, or a note beside values."},
			"values": {Type: "any", What: "The answer to an agent's question in its kind's shape: a string for text, a boolean for confirm, an option id for choice, a list of option ids for multi_choice, an object of the schema for form. Any other question refuses it with bad input."},
			"files":  {Type: "array of string", What: "The paths of files the answer gives an agent's question. Absent when none."},
		},
	})
}
