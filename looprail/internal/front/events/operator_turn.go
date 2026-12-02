package events

import (
	"maps"
	"time"
)

// OperatorTurn is the operator_turn event: a turn of the run's operator
// ended, or left the queue without starting.
type OperatorTurn struct {
	Event string `json:"event"`
	Turn  Turn   `json:"turn"`
}

func init() {
	started := exampleSaved.Add(time.Second)
	fields := map[string]Doc{
		"event": {Type: "string", What: "Always operator_turn."},
		"turn":  {Type: "object", What: "The turn, as operator_work showed it, with how it ended."},
	}
	maps.Copy(fields, turnDocs("turn"))
	register(entry{
		order: 64, name: "operator_turn", direction: DirEvent,
		summary: "Only a run with an operator: a turn ended, or a person stopped it while it waited.",
		details: []string{
			"A run sends one first for each turn its operator folder already holds, so a continued run's history shows.",
			"The outcome of an operator reply that asks or has the operator reflect is the operator_turn of the turn it made, whose reply is the reply's id.",
			"The answer or the reflection is in the turn's dir, as turn.json's result.",
			"turn.json in the turn's dir holds what the turn was for and, once it ended, how, with the result it gave; transcript.md holds the whole of each block once the turn ended.",
		},
		example: OperatorTurn{Event: "operator_turn", Turn: Turn{ID: "t4", Kind: "answer", Ask: "Why does the login test need a fixture?",
			Queued: exampleSaved, Started: &started, Ended: &exampleLater, Outcome: "done", Dir: "operator/turns/4", Reply: "r3"}},
		fields: fields,
	})
}
