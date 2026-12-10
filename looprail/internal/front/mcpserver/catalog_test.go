package mcpserver

import (
	"testing"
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
	for _, s := range runStates {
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
