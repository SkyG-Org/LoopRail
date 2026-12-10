package events

// Signal is the signal event: the run took a signal reply, or kept it for
// a step that was waiting when the run stopped.
type Signal struct {
	Event string `json:"event"`
	// Signal is the step, or <step>[<index>], the signal named.
	Signal string `json:"signal"`
	// Outcome is SignalTaken, SignalKept or SignalReplaced.
	Outcome string `json:"outcome"`
	Reply   string `json:"reply,omitempty"`
}

// The outcomes of a signal the run did not refuse.
const (
	SignalTaken    = "taken"
	SignalKept     = "kept"
	SignalReplaced = "replaced"
)

func init() {
	register(entry{
		order: 57, name: "signal", direction: DirEvent,
		summary: "The run took a signal reply, or kept it for a step that was waiting when the run stopped.",
		details: []string{
			"taken: the waiting step took the signal, which settles it; its step event follows.",
			"kept: the step was waiting when the run stopped, and applies the signal once the run resumes. replaced: as kept, in place of a signal kept before.",
			"A signal the run refuses gets an error event instead: not waiting when it came before the step waits, and refused otherwise.",
		},
		example: Signal{Event: "signal", Signal: "deploy-ready", Outcome: SignalTaken, Reply: "r5"},
		fields: map[string]Doc{
			"event":   {Type: "string", What: "Always signal."},
			"signal":  {Type: "string", What: "The step the signal named, or <step>[<index>] for an item of a for_each step."},
			"outcome": {Type: "string", What: "taken, kept or replaced."},
			"reply":   {Type: "string", What: "The id the signal reply carried. Absent when it carried none."},
		},
	})
}
