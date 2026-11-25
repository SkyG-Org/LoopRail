// Package parity checks that the front ends read the --std protocol, and
// only it, and show the same run alike. Its tests are the looprail-dev
// check parity:
//
//   - coverage_test.go: every event and field of the protocol is consumed or
//     ignored, with a reason, by some consumer, once any consumer exists,
//     and the live page's script reads each field of the design it says
//     it consumes.
//   - layering_test.go: front/web and front/tui import none of run/engine,
//     run/flow and run/operator, but for the exemptions it lists, the new
//     TUI's files of front/tui import none of them at all, and
//     front/events and front/model reach nothing under run/.
//   - elements_test.go: every element of the live page, by its data-el,
//     has an entry in front/parity.toml, with the TUI's pane that shows it
//     or an exemption with its reason, and every pane the TUI registers is
//     in an entry.
//
// replay_test.go runs with the tests, not in the check: each recorded run
// of testdata, replayed into the page in headless Chromium and into the
// TUI with teatest, shows the same facts in each element and its pane.
//
// A consumer is a front end that reads the event stream: the model, the
// page, the TUI. It declares itself in Consumers, in coverage_test.go.
package parity

// Consumer is a front end that reads the --std events, and which of them it
// reads. A name is an event (step) or one of its fields (step.tokens.in).
// Consuming a name covers only it, so each field a consumer reads is
// named; ignoring one covers the fields under it too.
type Consumer struct {
	Name     string
	Consumes []string
	// Ignores holds the events and fields the consumer does not read, each
	// with the reason.
	Ignores map[string]string
}
