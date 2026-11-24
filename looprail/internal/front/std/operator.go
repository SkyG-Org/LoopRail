package std

import (
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// Operator sends an operator event, its text cut to 300 characters. It
// makes Std a flow.OperatorObserver.
func (s *Std) Operator(ev engine.OperatorEvent) {
	s.emit(events.Operator{Event: "operator", Kind: ev.Kind, Step: ev.Step, Item: ev.Item, Text: cut(strings.TrimSpace(ev.Text)),
		Tokens: tokens(ev.Tokens), Seconds: ev.Seconds, Verdict: ev.Verdict, Edited: ev.Edited})
}
