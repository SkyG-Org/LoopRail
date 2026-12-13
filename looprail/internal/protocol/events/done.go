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
	// WaitMs is how long the session's wait steps waited on their
	// condition, in milliseconds, summed over the steps.
	WaitMs int64 `json:"wait_ms,omitempty"`
}

func init() {
	register(entry{
		order: 90, name: "done", direction: DirEvent,
		summary: "Always the last line of a session, but for a run event that carries a title a person set once the run ended.",
		details: []string{
			"end says how the run ended, which exit alone does not: a run stopped by a signal and a run whose step failed both exit non-zero.",
			"end is interrupted when the process that started the run went away: its server, or, with run --std --stop-with-parent, its parent or its stdin's end.",
		},
		example: Done{Event: "done", Exit: 0, End: EndPassed, Changes: &Changes{Added: 1231, Removed: 123, FilesEdited: 17, FilesRead: 42}, Outputs: map[string]any{"artifact": "out/app"}, WaitMs: 2700000},
		fields: map[string]Doc{
			"event": {Type: "string", What: "Always done."},
			"exit":  {Type: "integer", What: "The run's exit code: 0 passed, 1 a step failed, 2 the invocation or the file was wrong."},
			"end":   {Type: "string", What: "How the run ended: passed, failed (a person's stop after a failure included), cancelled when a signal or the client stopped it, or interrupted. Absent from older producers."},

			"changes":              {Type: "object", What: "What the whole run's agents changed and read, those of its looprail steps included, as the last step event's run_changes. Absent when they changed and read nothing."},
			"changes.added":        {Type: "integer", What: "Lines the run's edits added."},
			"changes.removed":      {Type: "integer", What: "Lines the run's edits removed."},
			"changes.files_edited": {Type: "integer", What: "Distinct files the run's agents edited. Left out when none."},
			"changes.files_read":   {Type: "integer", What: "Distinct files the run's agents read."},

			"outputs": {Type: "object", What: "The top-level [outputs] whose step passed, a failed run's too, typed as its step's JSON; a valueless one is left out. Absent if the file declares none, none has a value, or on a looprail step's run."},
			"wait_ms": {Type: "integer", What: "How long the session's wait steps waited on their condition, in milliseconds, summed over the steps: apart from time waiting for a person and time at work. Absent when none waited."},
		},
	})
}

// How a run ended, as the done event's end and the run's record say it.
const (
	EndPassed      = "passed"
	EndFailed      = "failed"
	EndCancelled   = "cancelled"
	EndInterrupted = "interrupted"
)

// EndOf is how a run ended: end when it is one of the End values, else, as
// for a producer or a record that sends no end, passed for exit 0 and failed
// for another exit. It is empty while the run goes, with exit nil.
func EndOf(end string, exit *int) string {
	switch end {
	case EndPassed, EndFailed, EndCancelled, EndInterrupted:
		return end
	}
	switch {
	case exit == nil:
		return ""
	case *exit == 0:
		return EndPassed
	}
	return EndFailed
}
