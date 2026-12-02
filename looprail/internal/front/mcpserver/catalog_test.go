package mcpserver

import (
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/run/supervisor"
)

func TestCatalogMatchesTheStatesAndTheTools(t *testing.T) {
	tools, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != len(toolNames) {
		t.Fatalf("got %d tools", len(tools))
	}
	known := map[string]bool{}
	for _, s := range States() {
		known[s.Name] = s.Meaning != ""
	}
	for _, s := range []supervisor.State{supervisor.AwaitingInputs, supervisor.Running, supervisor.NeedsInput, supervisor.Passed, supervisor.Failed, supervisor.Cancelled, supervisor.Interrupted} {
		if !known[string(s)] {
			t.Errorf("state %s has no description", s)
		}
	}
	// Every session pays for the status tool's description; the rest is in
	// the guide.
	for _, tool := range tools {
		if tool.Name == "get_looprail_status" && len(tool.Description) > 300 {
			t.Errorf("get_looprail_status's description has %d characters", len(tool.Description))
		}
	}
	for _, r := range Resources() {
		if r.URI == "" || r.Description == "" {
			t.Errorf("resource %q is incomplete", r.URI)
		}
	}
}
