package std

import (
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// Operator sends an operator event, its text cut to 300 characters. It
// makes Std a flow.OperatorObserver. A note on a step is also kept, cut the
// same way, for the step's next events.
func (s *Std) Operator(ev engine.OperatorEvent) {
	text := cut(strings.TrimSpace(ev.Text))
	if ev.Kind == engine.OperatorNote && ev.Step != "" {
		s.note(ev.Step, text)
	}
	s.emit(events.Operator{Event: "operator", Kind: ev.Kind, Step: ev.Step, Item: ev.Item, Text: text,
		Tokens: tokens(ev.Tokens), Seconds: ev.Seconds, Verdict: ev.Verdict, Edited: ev.Edited})
}
