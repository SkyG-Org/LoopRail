package std

import (
	"errors"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/engine"
)

// A title reply goes to the function SetTitler gave, the run event shows a
// person's title over the operator's and says who set it, an operator
// title while a person's stands changes no run event, and an empty title
// gives the title back to the operator.
func TestATitleReplyWinsOverTheOperator(t *testing.T) {
	a := newAttached(t)
	s := a.s
	s.Begin(designFile(), ".")
	a.until("run")
	a.send(`{"title":"Too early","id":"r0"}`)
	want(t, a.next(), map[string]any{"event": "error", "error": "not waiting", "reply": "r0"})

	s.SetTitler(func(title string) error {
		if strings.Contains(title, "no") {
			return errors.New("the run ended")
		}
		s.PersonTitle(strings.TrimSpace(title))
		return nil
	})
	s.Operator(engine.OperatorEvent{Kind: engine.OperatorTitle, Text: "Fix flaky trail test"})
	want(t, a.next(), map[string]any{"event": "run", "title": "Fix flaky trail test", "title_by": "operator"})
	a.until("operator")

	a.send(`{"title":" Ship the release ","id":"r1"}`)
	want(t, a.next(), map[string]any{"event": "run", "title": "Ship the release", "title_by": "person"})
	s.Operator(engine.OperatorEvent{Kind: engine.OperatorTitle, Text: "Another title"})
	want(t, a.next(), map[string]any{"event": "operator", "kind": "title", "text": "Another title"})

	a.send(`{"title":3,"id":"r2"}`)
	want(t, a.next(), map[string]any{"event": "error", "error": "bad input", "field": "title", "reply": "r2"})
	a.send(`{"title":"no more","id":"r3"}`)
	want(t, a.next(), map[string]any{"event": "error", "error": "refused", "message": "the run ended", "reply": "r3"})

	a.send(`{"title":"","id":"r4"}`)
	want(t, a.next(), map[string]any{"event": "run", "title": "Another title", "title_by": "operator"})
	s.SetTitler(nil)
	a.send(`{"title":"Late","id":"r5"}`)
	want(t, a.next(), map[string]any{"event": "error", "error": "not waiting", "reply": "r5"})
}
