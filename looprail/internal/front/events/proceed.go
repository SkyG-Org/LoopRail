package events

// Proceed is the proceed event: it asks whether to continue from a
// checkpoint although the looprail, a brief or the inputs changed since it
// was saved.
type Proceed struct {
	Event string `json:"event"`
	Dir   string `json:"dir"`
	Why   string `json:"why"`
}

func init() {
	register(entry{
		order: 35, name: "proceed", direction: DirEvent,
		summary: "Before any step, when a continued run's checkpoint no longer matches the looprail, a brief or the inputs, and --force was not passed.",
		details: []string{
			"Nothing runs until a continue reply comes: true continues anyway, false ends the run as a refused continue.",
			"A continue reply that names no question answers this, as one that names proceed does. One that names checkpoint gets not waiting here.",
		},
		example: Proceed{Event: "proceed", Dir: "/work/.tmp/agents/looprail/runs/change-ab12cd34", Why: "the looprail file changed since the checkpoint"},
		fields: map[string]Doc{
			"event": {Type: "string", What: "Always proceed."},
			"dir":   {Type: "string", What: "The run folder."},
			"why":   {Type: "string", What: "Why the checkpoint no longer matches."},
		},
	})
}
