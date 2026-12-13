package parity

import (
	"context"
	"slices"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/cli"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/mcpserver"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// offer is what one front end offers from outside a run: the way it
// answers a question, and the way it sends a signal to a wait step on
// until.signal (LRP-0044).
type offer struct {
	front, answer, signal string
}

// offers are the front ends that take an answer from outside the run, each
// with the name of its way to answer and to signal.
var offers = []offer{
	{"--std", "answer", "signal"},
	{"command line", "runs answer", "runs signal"},
	{"MCP", "provide_looprail_input", "signal_looprail"},
}

// Every front end that answers a question from outside a run sends a
// signal too.
func TestEveryFrontEndThatAnswersSignals(t *testing.T) {
	msgs, err := events.Protocol()
	if err != nil {
		t.Fatal(err)
	}
	var replies []string
	for _, m := range msgs {
		if m.Direction == events.DirReply {
			replies = append(replies, m.Name)
		}
	}
	doc, err := cli.HelpDocument(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var commands []string
	for _, c := range doc.Commands {
		commands = append(commands, c.Name)
	}
	tools, err := mcpserver.Catalog()
	if err != nil {
		t.Fatal(err)
	}
	var toolNames []string
	for _, tool := range tools {
		toolNames = append(toolNames, tool.Name)
	}
	names := map[string][]string{"--std": replies, "command line": commands, "MCP": toolNames}
	for _, o := range offers {
		has := names[o.front]
		if !slices.Contains(has, o.answer) {
			t.Errorf("%s offers no %s", o.front, o.answer)
		}
		if !slices.Contains(has, o.signal) {
			t.Errorf("%s answers with %s, but offers no %s to signal a wait step", o.front, o.answer, o.signal)
		}
	}
}
