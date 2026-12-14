package std

import (
	"strings"

	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
	"github.com/SkyG-Org/Looprail/looprail/internal/text"
)

// Operator sends an operator event, its text cut to 300 characters, after
// the run event of a title it set, which shows only while no person's
// title stands; a title on a step and item, that item's run's title, sends
// none. It makes Std a flow.OperatorObserver. A note on a step is also
// kept, cut the same way, for the step's next events.
// A status event carries its update, cut to the bounds its fields' docs
// state, and a report event its report, which report.post bounded.
func (s *Std) Operator(ev engine.OperatorEvent) {
	if ev.Kind == engine.OperatorTitle && ev.Step == "" {
		s.operatorTitle(strings.TrimSpace(ev.Text))
	}
	line := text.ClipHard(strings.TrimSpace(ev.Text), events.LineMax+1)
	if ev.Kind == engine.OperatorNote && ev.Step != "" {
		s.note(ev.Step, line)
	}
	out := events.Operator{Event: "operator", Kind: ev.Kind, Step: ev.Step, Item: ev.Item, Text: line,
		Tokens: ev.Tokens, Seconds: ev.Seconds, Verdict: ev.Verdict, Edited: ev.Edited, Plain: ev.Plain}
	if ev.Kind == engine.OperatorStatus && ev.Status != nil {
		statusUpdate(&out, ev.Status)
	}
	if ev.Kind == engine.OperatorReport && len(ev.Report) > 0 {
		out.Report = ev.Report
	}
	s.emit(out)
}

// statusUpdate puts u on out, each text cut to its bound.
func statusUpdate(out *events.Operator, u *engine.StatusUpdate) {
	out.Headline = text.ClipHard(strings.TrimSpace(u.Headline), events.LineMax+1)
	out.Detail = text.ClipHard(strings.TrimSpace(u.Detail), events.DetailMax+1)
	for _, w := range u.Worries {
		if len(out.Worries) == events.WorriesMax {
			break
		}
		if w = strings.TrimSpace(w); w != "" {
			out.Worries = append(out.Worries, text.ClipHard(w, events.LineMax+1))
		}
	}
	if u.ETA != nil {
		out.ETA = &events.ETA{From: u.ETA.From.UTC(), To: u.ETA.To.UTC(), Basis: text.ClipHard(strings.TrimSpace(u.ETA.Basis), events.LineMax+1), Source: u.ETA.Source, Check: text.ClipHard(strings.TrimSpace(u.ETA.Check), events.LineMax+1)}
	}
	out.Confidence = u.Confidence
}
