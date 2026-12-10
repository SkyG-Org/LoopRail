package events

// Error is the error event: a reply, or an input the command line gave, is
// wrong, a reply arrived that nothing is waiting for, or the run cannot
// start on a looprail of an older spec major.
type Error struct {
	Event   string `json:"event"`
	Error   string `json:"error"`
	Field   string `json:"field,omitempty"`
	ID      string `json:"id,omitempty"`
	Step    string `json:"step,omitempty"`
	Message string `json:"message,omitempty"`
	// Reply is the id of the reply that caused the error, when it had one.
	Reply string `json:"reply,omitempty"`
	// Migrate is what updating the files would do, on an OlderSpec error.
	Migrate *Migrate `json:"migrate,omitempty"`
}

// The kinds of error.
const (
	BadInput   = "bad input"
	NotWaiting = "not waiting"
	// Refused is a well-formed reply the run would not do, such as a pause
	// of a run already paused.
	Refused = "refused"
	// OlderSpec is a run that cannot start because the looprail, or a
	// looprail it runs, declares an older spec major, and no person was
	// offered to update the files.
	OlderSpec = "older spec"
)

func init() {
	fields := map[string]Doc{
		"event":   {Type: "string", What: "Always error."},
		"error":   {Type: "string", What: "bad input, not waiting, refused or older spec."},
		"field":   {Type: "string", What: "The input the bad input is about, or continue, control or operator, or the field of an answer, such as action or values."},
		"id":      {Type: "string", What: "The question id a not waiting answer named, or the agent's question whose answer a bad input refused."},
		"step":    {Type: "string", What: "The step a not waiting answer named."},
		"message": {Type: "string", What: "Why a bad input or a refused reply was refused, which reply was not waited for or why, or why an older spec run did not start and how to update its files."},
		"reply":   {Type: "string", What: "The id of the reply that caused the error. Absent when the reply had none, and for an error of the inputs the command line gave."},
		"migrate": {Type: "object", What: "On older spec only: what updating the files would do, with every field of the migrate event."},
	}
	for k, d := range migrateDocs {
		fields["migrate."+k] = Doc{Type: d.Type, What: "The migrate event's " + k + ": " + d.What}
	}
	register(entry{
		order: 20, name: "error", direction: DirEvent,
		summary: "A reply or an input the command line gave is wrong, a reply arrived that nothing waits for, or the run cannot start on a looprail of an older spec major.",
		details: []string{
			"bad input carries message, field when it is about one input, continue, control, operator or a field of an answer, and id when an agent's question refused the answer.",
			"not waiting carries id or step for an answer, or message for the other replies, such as a signal that came before its step waits.",
			"refused carries message, for a control, operator or signal reply the run would not do.",
			"older spec carries message and migrate: the looprail, or a looprail it runs, declares an older spec major, and the run was not offered to update the files.",
			"It is not offered with plain --std, --detach or --yes, --migrate auto with a step left by hand, a run an MCP server starts, one that continues from a checkpoint, or a looprail on stdin.",
			"After older spec the run ends before any step.",
		},
		example: Error{Event: "error", Error: OlderSpec,
			Message: "looprail.toml declares spec 0.9.0, and this looprail reads 1.0.0; update it before it runs. Update the files with looprail migrate --write looprail.toml",
			Migrate: &Migrate{Event: "migrate", File: "looprail.toml", From: "0.9.0", To: "1.0.0",
				Files: []MigrateFile{{Path: "looprail.toml", Version: "0.9.0", Automatic: 14,
					Diff: "--- looprail.toml\n+++ looprail.toml\n@@ -1 +1 @@\n-spec_version = \"0.9.0\"\n+spec_version = \"1.0.0\"\n"}}}},
		fields: fields,
	})
}
