// Package parity checks that the front ends read the --std protocol, and
// only it. Its tests are the looprail-dev check parity:
//
//   - coverage_test.go: every event and field of the protocol is consumed or
//     ignored, with a reason, by some consumer, once any consumer exists,
//     and the live page's script reads each field of the design it says
//     it consumes.
//   - layering_test.go: front/web and front/tui import none of run/engine,
//     run/flow and run/operator, but for the exemptions it lists, the new
//     TUI's files of front/tui import none of them at all, and
//     front/events and front/model reach nothing under run/.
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
