package events

// Closed is the closed event: a question no longer waits.
type Closed struct {
	Event string `json:"event"`
	ID    string `json:"id"`
	Reply string `json:"reply,omitempty"`
}

func init() {
	register(entry{
		order: 55, name: "closed", direction: DirEvent,
		summary: "A question no longer waits: an answer that carries an id, or any answer to an agent's question, answered it, or the run stopped waiting.",
		details: []string{
			"The run stops waiting when it is cancelled or killed.",
			"A wait step's entry, a question with waiting_on wait, closes once the step stops waiting: its condition held, it failed or timed out, or the run stopped.",
			"An answer without an id to any other question is followed by none, so a client that sends no id reads the events it always has.",
			"A later answer to the question gets not waiting.",
		},
		example: Closed{Event: "closed", ID: "q3", Reply: "r2"},
		fields: map[string]Doc{
			"event": {Type: "string", What: "Always closed."},
			"id":    {Type: "string", What: "The question's id."},
			"reply": {Type: "string", What: "The id the answer that answered it carried. Absent when the run stopped waiting for it, or when the answer that closed an agent's question carried none."},
		},
	})
}
