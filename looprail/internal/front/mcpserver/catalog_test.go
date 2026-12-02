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
	// budget_test.go holds each tool's strings to their budget.
	for _, r := range Resources() {
		if r.URI == "" || r.Description == "" {
			t.Errorf("resource %q is incomplete", r.URI)
		}
	}
}
