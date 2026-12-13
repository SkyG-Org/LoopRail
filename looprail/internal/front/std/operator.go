package std

import (
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// Operator sends an operator event, its text cut to 300 characters, after
// the run event of a title it set, which shows only while no person's
// title stands. It makes Std a flow.OperatorObserver. A
// note on a step is also kept, cut the same way, for the step's next events.
// A status event carries its update, cut to the bounds its fields' docs
// state.
func (s *Std) Operator(ev engine.OperatorEvent) {
	if ev.Kind == engine.OperatorTitle {
		s.operatorTitle(strings.TrimSpace(ev.Text))
	}
	text := cut(strings.TrimSpace(ev.Text))
	if ev.Kind == engine.OperatorNote && ev.Step != "" {
		s.note(ev.Step, text)
	}
	out := events.Operator{Event: "operator", Kind: ev.Kind, Step: ev.Step, Item: ev.Item, Text: text,
		Tokens: tokens(ev.Tokens), Seconds: ev.Seconds, Verdict: ev.Verdict, Edited: ev.Edited}
	if ev.Kind == engine.OperatorStatus && ev.Status != nil {
		statusUpdate(&out, ev.Status)
	}
	s.emit(out)
}

// statusUpdate puts u on out, each text cut to its bound.
func statusUpdate(out *events.Operator, u *engine.StatusUpdate) {
	out.Headline = cut(strings.TrimSpace(u.Headline))
	out.Detail = cutTo(strings.TrimSpace(u.Detail), events.DetailMax)
	for _, w := range u.Worries {
		if len(out.Worries) == events.WorriesMax {
			break
		}
		if w = strings.TrimSpace(w); w != "" {
			out.Worries = append(out.Worries, cut(w))
		}
	}
	if u.ETA != nil {
		out.ETA = &events.ETA{From: u.ETA.From.UTC(), To: u.ETA.To.UTC(), Basis: cut(strings.TrimSpace(u.ETA.Basis)), Source: u.ETA.Source, Check: cut(strings.TrimSpace(u.ETA.Check))}
	}
	out.Confidence = u.Confidence
}
