package mcpserver

import "github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"

// Answer is what a tool, or a resource of runs, answers with, as the
// parity checks of front/parity read it: the import rules hold the server
// to the Runs interface, element coverage names in front/parity.toml the
// tool or resource that shows each element of the page, and the field
// provenance check walks each Out by reflection.
type Answer struct {
	// Name is the tool's name, or the resource's, as looprail-run-steps.
	Name     string
	Resource bool
	// Run says the answer is of runs: the tool reads, writes or starts a
	// run, or the resource is a run's or the list of runs. Element
	// coverage fails on one no element of front/parity.toml names.
	Run bool
	// Out are zero values of the types the answer's JSON is, nil for an
	// answer of text a person reads or of something other than a run.
	// Every JSON field of each names the --std events and fields it shows
	// in its std tag, or is a server fact of front/parity.toml.
	Out []any
	// Std is the --std event an Out of protocol/events is, as the run sent
	// it, as get_looprail_design gives the design event.
	Std string
	// Replies are the --std replies the tool sends a run, itself or through
	// the process calls of Runs, as reflect does.
	Replies []string
}

// Answers are every tool of Catalog and every resource of runs, with what
// each answers with. TestAnswersAreEveryToolAndRunResource fails on a tool
// the server lists, or a resource of runs it lists or has a template of,
// that Answers leaves out, and on a name of Answers the server has not;
// TestEachReplyGoesToALiveRunAsItsType fails on a tool that sends a reply
// its Replies do not name, or names one it does not send.
func Answers() []Answer {
	status := []any{StatusOutput{}}
	tool := func(name string, run bool, out ...any) Answer { return Answer{Name: name, Run: run, Out: out} }
	writes := func(name string, replies ...string) Answer {
		return Answer{Name: name, Run: true, Out: status, Replies: replies}
	}
	resource := func(name string, out ...any) Answer { return Answer{Name: name, Resource: true, Run: true, Out: out} }
	design := Answer{Name: "get_looprail_design", Run: true, Out: []any{events.Design{}}, Std: "design"}
	designPart := design
	designPart.Name, designPart.Resource = "looprail-run-design", true
	return []Answer{
		tool("validate_looprail", false),
		tool("list_looprails", false),
		writes("start_looprail"),
		writes("resume_looprail", "control"),
		writes("cancel_looprail", "control"),
		tool("get_looprail_status", true, StatusOutput{}),
		tool(EventsTool, true, EventsOutput{}),
		design,
		tool("get_looprail_steps", true, StepsOutput{}, StepPartOutput{}),
		tool("get_looprail_requests", true, RequestsOutput{}, RequestPartOutput{}),
		tool("get_looprail_state", true, StatePartOutput{}),
		tool("get_looprail_operator", true, OperatorPartOutput{}, TurnPartOutput{}),
		tool("get_looprail_trail", true, TrailOutput{}),
		tool("get_looprail_logs", true, LogsOutput{}),
		tool("get_looprail_output", true, OutputOutput{}),
		tool("get_looprail_limits", true, LimitsOutput{}),
		tool("get_looprail_inputs", true, InputsOutput{}, PrefixInputsOutput{}),
		writes("provide_looprail_input", "answer", "inputs", "continue",
			"confirm", "migrate", "authorize"),
		writes("control_looprail_run", "control"),
		writes("set_looprail_title", "title"),
		writes("stop_operator_turn", "operator"),
		{Name: "signal_looprail", Run: true, Out: []any{signalOut{}}, Replies: []string{"signal"}},
		{Name: "ask_operator", Run: true, Replies: []string{"operator"}},
		{Name: "reflect", Run: true, Replies: []string{"operator"}},
		tool("get_looprail_capacity", true, CapacityOutput{}),
		tool("get_looprail_file_spec", false),
		tool("get_looprail_guide", false),
		tool("get_looprail_migration", false),
		tool("migrate_looprail", false),
		tool("get_looprail_cli", false),
		resource("looprail-runs", StatusOutput{}),
		resource("looprail-run", StatusOutput{}),
		designPart,
		resource("looprail-run-steps", StepsOutput{}),
		resource("looprail-run-step", StepPartOutput{}),
		resource("looprail-run-requests", RequestsOutput{}),
		resource("looprail-run-request", RequestPartOutput{}),
		resource("looprail-run-state", StatePartOutput{}),
		resource("looprail-run-step-state", StatePartOutput{}),
		resource("looprail-run-operator", OperatorPartOutput{}),
		resource("looprail-run-operator-turn", TurnPartOutput{}),
		resource("looprail-run-trail", TrailOutput{}),
		resource("looprail-run-step-logs", LogsOutput{}),
		resource("looprail-run-step-output"),
		resource("looprail-run-events", EventsOutput{}),
		resource("looprail-run-limits", LimitsOutput{}),
		resource("looprail-run-inputs", InputsOutput{}),
		resource("looprail-run-prefix-inputs", PrefixInputsOutput{}),
	}
}
