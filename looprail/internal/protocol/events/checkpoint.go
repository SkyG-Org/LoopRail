package events

import "time"

// Checkpoint is the checkpoint event: it asks whether to continue a run the
// folder already started.
type Checkpoint struct {
	Event    string    `json:"event"`
	Dir      string    `json:"dir"`
	Saved    time.Time `json:"saved"`
	Finished []string  `json:"finished"`
}

func init() {
	register(entry{
		order: 30, name: "checkpoint", direction: DirEvent,
		summary: "Before any step, when the run folder holds a checkpoint and neither --continue nor --fresh was passed.",
		details: []string{"Nothing runs until the reply comes."},
		example: Checkpoint{Event: "checkpoint", Dir: "/work/.tmp/agents/looprail/runs/change-ab12cd34", Saved: exampleSaved, Finished: []string{"branch"}},
		fields: map[string]Doc{
			"event":    {Type: "string", What: "Always checkpoint."},
			"dir":      {Type: "string", What: "The run folder."},
			"saved":    {Type: "string", What: "When the checkpoint was saved, RFC 3339."},
			"finished": {Type: "array of string", What: "The steps the checkpoint marks finished."},
		},
	})
}
