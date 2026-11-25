package events

import (
	"maps"
	"time"
)

// OperatorWork is the operator_work event: the turn the run's operator
// takes now, and the turns that wait for it.
type OperatorWork struct {
	Event   string `json:"event"`
	Current *Turn  `json:"current,omitempty"`
	Queue   []Turn `json:"queue,omitempty"`
}

// Turn is one turn of the run's operator, as operator_work and
// operator_turn show it. Its lines and what it gave are in Dir.
type Turn struct {
	ID      string     `json:"id,omitempty"`
	Kind    string     `json:"kind"`
	Step    string     `json:"step,omitempty"`
	Item    *int       `json:"item,omitempty"`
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
		"kind":    {Type: "string", What: "What the turn is for: note, stuck_check, investigation, answer or reflection."},
		"step":    {Type: "string", What: "The step the turn is about, named as in step events. Absent when it is about the run."},
		"item":    {Type: "integer", What: "The for_each item the turn is about. Absent for any other step."},
		"ask":     {Type: "string", What: "The question a person put to the operator, for an answer."},
		"queued":  {Type: "string", What: "When the turn was queued, RFC 3339."},
		"started": {Type: "string", What: "When the turn started, RFC 3339. Absent while it waits for the operator's slot."},
		"dir":     {Type: "string", What: "The turn's folder, operator/turns/<n>, relative to the run folder, once it started: lines.jsonl holds its lines as they come, one JSON object of n, kind and text each, a line written again with the same n replacing the one before; transcript.md the whole of each block once it ended; and turn.json what the turn was for and, once it ended, how, with the result it gave, such as the answer."},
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
		"current": {Type: "object", What: "The turn the operator takes now, or the one taken from the queue that waits for the operator's slot. Absent when it takes none."},
		"queue":   {Type: "array", What: "The turns waiting for the operator, oldest first, each with the fields of current but started and dir. Absent when none waits."},
	}
	maps.Copy(fields, turnDocs("current"))
	register(entry{
		order: 62, name: "operator_work", direction: DirEvent,
		when: "Only a run with an operator: each time the operator's current turn or its queue changes. No event carries a turn's lines: they are appended to lines.jsonl in the turn's dir as they come, and a reader follows that file while the turn is current.",
		example: OperatorWork{Event: "operator_work",
			Current: &Turn{ID: "t3", Kind: "investigation", Step: "test", Item: &item, Queued: exampleSaved, Started: &started, Dir: "operator/turns/3"},
			Queue:   []Turn{{ID: "t4", Kind: "answer", Ask: "Why does the login test need a fixture?", Queued: exampleLater, Reply: "r3"}}},
		// full lists the fields: a turn that has not ended carries none of
		// how it ended.
		full: OperatorWork{Event: "operator_work",
			Current: &Turn{ID: "t3", Kind: "answer", Step: "test", Item: &item, Ask: "a", Queued: exampleSaved, Started: &started, Dir: "d", Reply: "r"},
			Queue:   []Turn{{ID: "t4", Kind: "answer", Queued: exampleLater}}},
		fields: fields,
	})
}
