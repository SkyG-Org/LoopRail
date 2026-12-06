package events

// Run is the run event: the run's own state, as a whole, each time a part
// of it changes.
type Run struct {
	Event string `json:"event"`
	// State is starting, running or done.
	State string `json:"state"`
	Title string `json:"title,omitempty"`
	// TitleBy is who set Title: operator or person.
	TitleBy string `json:"title_by,omitempty"`
	// Dir is the run folder; Logs and Checkpoint are relative to it.
	Dir        string `json:"dir,omitempty"`
	Logs       string `json:"logs,omitempty"`
	Checkpoint string `json:"checkpoint,omitempty"`
	// Inputs holds each run's input values, by the prefix its steps show
	// under.
	Inputs   map[string]map[string]any `json:"inputs,omitempty"`
	Pause    string                    `json:"pause,omitempty"`
	Controls bool                      `json:"controls,omitempty"`
	Operator bool                      `json:"operator,omitempty"`
	Resume   string                    `json:"resume,omitempty"`
}

// Who set a run's title, as the run event's title_by says it.
const (
	TitleByOperator = "operator"
	TitleByPerson   = "person"
)

// The states of a run.
const (
	RunStarting = "starting"
	RunRunning  = "running"
	RunDone     = "done"
)

func init() {
	register(entry{
		order: 5, name: "run", direction: DirEvent,
		summary: "The run's own state, whole, each time a part of it changes.",
		details: []string{
			"Each session of a run, the first and each --continue, starts again at starting, so a reader of the run folder's events.jsonl knows where a session begins.",
			"A title a person sets once the run ended appends the run's last run event to events.jsonl again, after the done event, with that title, so a front that reads the events later shows it.",
			"A file that does not load sends none.",
		},
		example: Run{Event: "run", State: RunRunning, Title: "Fix the login fixture", TitleBy: TitleByPerson, Dir: "/work/.tmp/agents/looprail/runs/change-ab12cd34", Logs: "logs", Checkpoint: "checkpoint.json",
			Inputs: map[string]map[string]any{"": {"slug": "fix-login"}, "checks[1]/": {"target": "unit"}}, Pause: "paused", Controls: true, Operator: true},
		fields: map[string]Doc{
			"event":      {Type: "string", What: "Always run."},
			"state":      {Type: "string", What: "starting once the looprail is loaded, running once its steps start, after the inputs and the checkpoint question, and done just before the done event."},
			"title":      {Type: "string", What: "The run's title, once a person or its operator set one: a person's, set with the title reply, wins over the operator's. Absent before."},
			"title_by":   {Type: "string", What: "Who set title: operator or person. Absent with title."},
			"dir":        {Type: "string", What: "The run folder, absolute, once the run knows it: after the inputs are in. Absent before."},
			"logs":       {Type: "string", What: "The run's log folder, relative to dir: logs. Absent with dir."},
			"checkpoint": {Type: "string", What: "The run's checkpoint, relative to dir: checkpoint.json, which exists while the run has something to continue from. Absent with dir."},
			"inputs":     {Type: "object", What: "Each run's input values, the derived ones included, by the prefix its steps show under: the empty key for the run itself, and as checks[1]/ for a looprail step's run. Absent before the run starts."},
			"pause":      {Type: "string", What: "pausing while the units that started before a pause finish, paused once they did. Absent while the run goes."},
			"controls":   {Type: "boolean", What: "Set while the run takes a control reply: pause, resume or kill."},
			"operator":   {Type: "boolean", What: "Set while the run has an operator an operator reply can ask, have reflect, or stop a turn of."},
			"resume":     {Type: "string", What: "On the last run event, the command that continues the run, when it stopped with its checkpoint kept. Absent otherwise."},
		},
	})
}
