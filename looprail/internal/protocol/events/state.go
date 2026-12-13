package events

import "time"

// State is the state event: one run's [state], whole, as it starts and
// after each change.
type State struct {
	Event string `json:"event"`
	// Run is the prefix the run's steps show under, as the keys of the run
	// event's inputs: empty for the run itself.
	Run string `json:"run"`
	// LoopPath tells the runs of a looprail step apart, as the loop_path
	// of their step events starts: absent for the run itself.
	LoopPath string         `json:"loop_path,omitempty"`
	Values   map[string]any `json:"values"`
	// Change is the change that made Values, nil as the run starts.
	Change *StateChange `json:"change,omitempty"`
}

// StateChange is one change a step made to a run's state.
type StateChange struct {
	Step string `json:"step"`
	Loop int    `json:"loop"`
	// Item is the for_each item that made it, nil for a step with no
	// items.
	Item *int      `json:"item,omitempty"`
	Op   string    `json:"op"`
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

func init() {
	register(entry{
		order: 45, name: "state", direction: DirEvent,
		summary: "A run's [state] started or changed.",
		details: []string{
			"Only a looprail that declares [state] sends it, and each looprail step's run of a file that declares one.",
			"It goes out once as the run's steps start, with the state it starts from, and after each change a step makes, with the change.",
			"A continued run sends the run's first state event again, with the state its checkpoint kept.",
			"Each run of a looprail step has its own, with its own loop_path, so a looprail step that ran three times sends three that start from the defaults.",
			"The events of one run go out in the order it applied the changes.",
		},
		example: State{
			Event: "state", Run: "ticket[1]/checks/", LoopPath: "ticket@1[1]/checks@2/",
			Values: map[string]any{"failures": []any{map[string]any{"file": "cmd/billing/main.go", "message": "imported and not used: fmt"}}, "checked": 1},
			Change: &StateChange{Step: "ticket[1]/checks/lint", Loop: 1, Op: "append", Name: "failures", At: exampleSaved},
		},
		fields: map[string]Doc{
			"event":       {Type: "string", What: "Always state."},
			"run":         {Type: "string", What: "The run whose state it is: the prefix its steps show under, as the keys of the run event's inputs, as ticket[1]/checks/. Empty for the run itself."},
			"loop_path":   {Type: "string", What: "On a looprail step's run: how its step events' loop_path starts, as ticket@1[1]/checks@2/, which tells the runs of a looprail step that runs more than once apart. Absent for the run itself."},
			"values":      {Type: "object", What: "The run's whole state now, each entry by its name."},
			"change":      {Type: "object", What: "The change that made values. Absent on the run's first state event of a session, which holds the state it starts from."},
			"change.step": {Type: "string", What: "The step that made the change, named as its step events name it."},
			"change.loop": {Type: "integer", What: "The run of the step that made it, from 1, as the step's loops counts them."},
			"change.item": {Type: "integer", What: "The for_each item that made it, from 0. Absent for a step that does not run per item."},
			"change.op":   {Type: "string", What: "set, which replaced the entry, or append, which added to a list."},
			"change.name": {Type: "string", What: "The entry it changed."},
			"change.at":   {Type: "string", What: "When the run applied it, RFC 3339 in UTC."},
		},
	})
}
