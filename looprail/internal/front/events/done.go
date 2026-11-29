package events

// Done is the done event, the last line of a run.
type Done struct {
	Event string `json:"event"`
	Exit  int    `json:"exit"`
	// End is how the run ended: passed, failed, cancelled or interrupted.
	End string `json:"end,omitempty"`
	// Changes is what the run's agents changed and read.
	Changes *Changes `json:"changes,omitempty"`
	// Outputs are the values of the looprail's [outputs] that have one, by name.
	Outputs map[string]any `json:"outputs,omitempty"`
}

func init() {
	register(entry{
		order: 90, name: "done", direction: DirEvent,
		when:    "Always the last line of a session, but for a run event that carries a title a person set once the run ended. exit is the run's exit code: 0 passed, 1 a step failed, 2 the invocation or the file was wrong. end says how the run ended, which the exit code alone does not: a run stopped by a signal and a run whose step failed both exit non-zero.",
		example: Done{Event: "done", Exit: 0, End: "passed", Changes: &Changes{Added: 1231, Removed: 123, FilesEdited: 17, FilesRead: 42}, Outputs: map[string]any{"artifact": "out/app"}},
		fields: map[string]Doc{
			"event": {Type: "string", What: "Always done."},
			"exit":  {Type: "integer", What: "The run's exit code."},
			"end":   {Type: "string", What: "How the run ended: passed, failed (a person's stop after a failure included), cancelled when a signal or the client stopped it, or interrupted when its server went away. Absent from older producers."},

			"changes":              {Type: "object", What: "What the whole run's agents changed and read, those of its looprail steps included, as the last step event's run_changes. Absent when they changed and read nothing."},
			"changes.added":        {Type: "integer", What: "Lines the run's edits added."},
			"changes.removed":      {Type: "integer", What: "Lines the run's edits removed."},
			"changes.files_edited": {Type: "integer", What: "Distinct files the run's agents edited. Left out when none."},
			"changes.files_read":   {Type: "integer", What: "Distinct files the run's agents read."},

			"outputs": {Type: "object", What: "The looprail's declared outputs, by name, each with the JSON type its step wrote: the top-level [outputs] entries whose step passed, a failed run's included. An output with no value is absent, and the field is absent when the file declares none or none has a value. A looprail step's run sends none of its own."},
		},
	})
}
