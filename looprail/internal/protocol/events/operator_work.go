package events

import (
	"maps"
	"time"
)

// OperatorWork is the operator_work event: the turns the run's operator
// takes now, and the turns that wait for it. Current is the oldest of
// Running, for a reader that shows one turn.
type OperatorWork struct {
	Event   string `json:"event"`
	Current *Turn  `json:"current,omitempty"`
	Running []Turn `json:"running,omitempty"`
	Queue   []Turn `json:"queue,omitempty"`
}

// Turn is one turn of the run's operator, as operator_work and
// operator_turn show it. Its lines and what it gave are in Dir.
type Turn struct {
	ID      string     `json:"id,omitempty"`
	Kind    string     `json:"kind"`
	Step    string     `json:"step,omitempty"`
	Item    *int       `json:"item,omitempty"`
	Steps   []string   `json:"steps,omitempty"`
	Ask     string     `json:"ask,omitempty"`
	Queued  time.Time  `json:"queued"`
	Started *time.Time `json:"started,omitempty"`
	Ended   *time.Time `json:"ended,omitempty"`
	Outcome string     `json:"outcome,omitempty"`
	Verdict string     `json:"verdict,omitempty"`
	Error   string     `json:"error,omitempty"`
	// Dir is the turn's folder, relative to the run folder, once it
	// started.
	Dir string `json:"dir,omitempty"`
	// Reply is the id of the operator reply that asked for the turn.
	Reply string `json:"reply,omitempty"`
}

// turnDocs are the fields of a Turn under prefix, such as current.
func turnDocs(prefix string) map[string]Doc {
	docs := map[string]Doc{
		"id":      {Type: "string", What: "The turn's id, t1, t2, ... in the order the operator queued them, unique within the operator's process. An operator reply stops a turn by it."},
		"kind":    {Type: "string", What: "What the turn is for: note, stuck_check, investigation, proposal for an answer to a step agent's question, answer, reflection, status for a status update or report for a progress report."},
		"step":    {Type: "string", What: "The step the turn is about, named as in step events. Absent when it is about the run."},
		"item":    {Type: "integer", What: "The for_each item the turn is about. Absent for any other step."},
		"steps":   {Type: "array", What: "The steps a note turn writes a note on, one each, when it takes several at once; step is then the first of them. Absent for a turn about one step or the run."},
		"ask":     {Type: "string", What: "The question a person put to the operator, for an answer."},
		"queued":  {Type: "string", What: "When the turn was queued, RFC 3339."},
		"started": {Type: "string", What: "When the turn started, RFC 3339. Absent while it waits for the operator's slot."},
		"dir":     {Type: "string", What: "Its folder, operator/turns/<n> in the run folder, once started: lines.jsonl has its lines as they come, transcript.md each whole block once ended, turn.json its purpose, how it ended and its result."},
		"reply":   {Type: "string", What: "The id of the operator reply that asked for the turn. Absent for a turn the run asked for, or a reply with no id."},
		"ended":   {Type: "string", What: "When the turn ended, RFC 3339."},
		"outcome": {Type: "string", What: "How the turn ended: done, stopped by a person, cancelled when its caller or run stopped waiting, ran_out of time or tokens, or failed."},
		"verdict": {Type: "string", What: "How an investigation ended: answer, give_up, or stopped. Absent for any other turn."},
		"error":   {Type: "string", What: "Why the turn failed or ran out. Absent otherwise."},
	}
	out := make(map[string]Doc, len(docs))
	for k, d := range docs {
		out[prefix+"."+k] = d
	}
	return out
}

func init() {
	item := 1
	started := exampleSaved.Add(time.Second)
	fields := map[string]Doc{
		"event":   {Type: "string", What: "Always operator_work."},
		"current": {Type: "object", What: "The oldest turn of running, for a reader that shows one turn. Absent when the operator takes none."},
		"running": {Type: "array", What: "Every turn the operator takes now, oldest first, each with the fields of current: one taken from a queue that waits for the operator's slot has no started. Absent when it takes none."},
		"queue":   {Type: "array", What: "The turns waiting for the operator, oldest first, each with the fields of current but started and dir. Absent when none waits."},
	}
	// The turns of running and queue hold the fields of current. The pages
	// list current's alone, and the JSON Schema describes all three.
	for _, list := range []string{"current", "running", "queue"} {
		maps.Copy(fields, turnDocs(list))
	}
	register(entry{
		order: 62, name: "operator_work", direction: DirEvent,
		summary: "Only a run with an operator: each time one of the operator's running turns or its queue changes.",
		details: []string{
			"The operator takes a person's questions, investigations and notes in lanes of their own, so several turns run at once.",
			"No event carries a turn's lines: they are appended to lines.jsonl in the turn's dir as they come, and a reader follows that file while the turn runs.",
			"Each line of lines.jsonl is one JSON object of n, kind and text, and a line written again with the same n replaces the one before.",
		},
		example: OperatorWork{Event: "operator_work",
			Current: &Turn{ID: "t3", Kind: "investigation", Step: "test", Item: &item, Queued: exampleSaved, Started: &started, Dir: "operator/turns/3"},
			Running: []Turn{
				{ID: "t3", Kind: "investigation", Step: "test", Item: &item, Queued: exampleSaved, Started: &started, Dir: "operator/turns/3"},
				{ID: "t5", Kind: "note", Step: "lint", Steps: []string{"lint", "build"}, Queued: exampleSaved, Started: &started, Dir: "operator/turns/4"},
			},
			Queue: []Turn{{ID: "t4", Kind: "answer", Ask: "Why does the login test need a fixture?", Queued: exampleLater, Reply: "r3"}}},
		// full lists the fields: a turn that has not ended carries none of
		// how it ended.
		full: OperatorWork{Event: "operator_work",
			Current: &Turn{ID: "t3", Kind: "answer", Step: "test", Item: &item, Steps: []string{"test"}, Ask: "a", Queued: exampleSaved, Started: &started, Dir: "d", Reply: "r"},
			Running: []Turn{{ID: "t3", Kind: "answer", Queued: exampleSaved}},
			Queue:   []Turn{{ID: "t4", Kind: "answer", Queued: exampleLater}}},
		fields: fields,
	})
}
