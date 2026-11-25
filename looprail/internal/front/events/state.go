package events

import "time"

// State is the state event: one run's whole [state], as the run starts and
// after each change.
type State struct {
	Event string `json:"event"`
	// Run is the prefix the run's steps show under, as the keys of the run
	// event's inputs, and LoopPath that prefix with the loop of each
	// looprail step in it.
	Run      string         `json:"run"`
	LoopPath string         `json:"loop_path"`
	Values   map[string]any `json:"values"`
	At       time.Time      `json:"at"`
	// Change is the change the event follows, nil on the event a run
	// starts with.
	Change *StateChange `json:"change,omitempty"`
}

// StateChange is one change of a run's state, and the step run that made
// it.
type StateChange struct {
	Step string `json:"step"`
	Loop int    `json:"loop"`
	Item *int   `json:"item,omitempty"`
	Op   string `json:"op"`
	Name string `json:"name"`
}

func init() {
	item := 1
	register(entry{
		order: 45, name: "state", direction: DirEvent,
		when: "A run of a looprail with a [state] sends its whole state once as it starts, with its defaults, or with the values a --continue kept, and again after each change a step made. The run and each run of a looprail step send their own, told apart by run and loop_path: a looprail step that runs its looprail again starts a new loop_path with the defaults. The changes of one run come in the order its log's state records have them. A run whose looprails declare no [state] sends none.",
		example: State{Event: "state", Run: "checks[1]/", LoopPath: "checks@2[1]/", At: exampleLater,
			Values: map[string]any{"errors": []any{map[string]any{"file": "a.go"}}, "passes": 2},
			Change: &StateChange{Step: "checks[1]/fix", Loop: 2, Item: &item, Op: "append", Name: "errors"}},
		fields: map[string]Doc{
			"event":       {Type: "string", What: "Always state."},
			"run":         {Type: "string", What: "The run whose state it is, as the prefix its steps show under: empty for the run itself, as checks[1]/ for a looprail step's run, as the keys of the run event's inputs."},
			"loop_path":   {Type: "string", What: "run with the loop of each looprail step in it after its name, from 1, as ticket@1[1]/checks@2/, as a step event's loop_path begins. Two runs of one looprail step share run and differ in it. Empty for the run itself."},
			"values":      {Type: "object", What: "Every entry of the run's [state], by its name, with the value it holds now."},
			"at":          {Type: "string", What: "When the run started from these values or the change was made, RFC 3339."},
			"change":      {Type: "object", What: "The change the values follow. Absent on the event the run starts with."},
			"change.step": {Type: "string", What: "The step that made the change, named as its step event names it."},
			"change.loop": {Type: "integer", What: "The step's run that made it, as the step event's loops counts them."},
			"change.item": {Type: "integer", What: "The for_each item that made it, from 0. Absent for a step that does not run per item."},
			"change.op":   {Type: "string", What: "set, which replaced the entry's value, or append, which added entries to a list."},
			"change.name": {Type: "string", What: "The entry it changed."},
		},
	})
}
