// Package parity checks that the front ends, the pages, the TUI and the
// MCP server, read the --std protocol, and only it, and show the same run
// alike. Its tests but the page's replay are the looprail-dev check
// parity:
//
//   - coverage_test.go: every event and field of the protocol is consumed
//     or ignored, with a reason, by each consumer on its own, and the
//     page's scripts read each field of the design it says it consumes.
//   - provenance_test.go: every JSON field of every MCP tool's answer and
//     resource's payload names the --std names it shows in a std tag, or is
//     a server fact of front/parity.toml, and every server fact is in an
//     answer. What the tags name is what the MCP consumer consumes.
//   - replies_test.go: every reply of the protocol is sent by an MCP tool
//     or ignored with a reason, and the MCP server writes to a run by no
//     other way than a reply or the process calls of its Runs interface.
//   - layering_test.go: the front ends import none of run/engine,
//     run/flow, run/operator, run/supervisor and run/rundir, but for the
//     exemptions it lists, the new TUI's files of front/tui import none of
//     them at all, and protocol/events and front/model reach nothing under
//     run/.
//   - elements_test.go and mcp_elements_test.go: every element of the live
//     page, by its data-el, has an entry in front/parity.toml, with the
//     TUI's pane that shows it and the MCP tools and resources that do, or
//     exemptions with their reasons; every pane the TUI registers, and
//     every MCP tool and resource of runs, is in an entry, and each view of
//     the MCP App names its resources.
//   - mcp_replay_test.go: each recorded run of testdata, replayed into the
//     MCP server and read through its tools, shows the TUI's facts, each
//     tool answers what its resource gives, and a task's _meta holds the
//     run's resource.
//
// replay_test.go runs with the tests, not in the check: each recorded run
// of testdata, replayed into the page in headless Chromium and into the
// TUI with teatest, shows the same facts in each element and its pane.
//
// A consumer is a front end that reads the event stream: the model, the
// page, the TUI and the MCP server. Each declares itself in Consumers, in
// coverage_test.go: the model there, the page in page_consumer_test.go, the
// TUI in tui_consumer_test.go, and the MCP server by its std tags. A new
// field of an event is consumed or ignored, with a reason, by each of them,
// and a new element of the live page, by its data-el, or a new pane of the
// TUI needs its entry in front/parity.toml, or the check fails.
// docs/contributing/parity.md says where a change starts.
//
// layering_test.go also holds the import rules of the packages outside
// front/ that their doc comments state, and that every package of the
// module has a doc comment.
package parity

// Consumer is a front end that reads the --std events, and which of them it
// reads. A name is an event (step) or one of its fields (step.tokens.in).
// Consuming a name covers only it, so each field a consumer reads is
// named; ignoring one covers the fields under it too. A consumer covers a
// name for itself alone.
type Consumer struct {
	Name     string
	Consumes []string
	// Ignores holds the events and fields the consumer does not read, each
	// with the reason.
	Ignores map[string]string
}
