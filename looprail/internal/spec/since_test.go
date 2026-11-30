package spec

import (
	"errors"
	"maps"
	"slices"
	"testing"
)

// laterSpec makes this looprail read 1.0.1, and the places enter the format
// in it, until the test ends.
func laterSpec(t *testing.T, places ...string) {
	t.Helper()
	table, cur := maps.Clone(SinceTable), current
	t.Cleanup(func() { SinceTable, current = table, cur })
	current = mustParseVersion("1.0.1")
	SinceTable = maps.Clone(table)
	for _, p := range places {
		SinceTable[p] = Since{Version: "1.0.1", LRP: 1}
	}
}

func versioned(v, body string) string {
	return "[metadata]\nspec_version = \"" + v + "\"\nname = \"x\"\n" + body
}

func TestSinceGatesEachPlace(t *testing.T) {
	for _, tt := range []struct {
		name, place, body, field, what string
	}{
		{"step field", "step.when", metaStep + "when = \"{{ true }}\"\n", "step.a.when", ""},
		{"nested field", "llm.model", "\n[[step.a]]\nkind = \"agent\"\ndescription = \"Runs a.\"\nbrief = \"b.md\"\nagent = { name = \"x\" }\n\n[agents.x]\nlifetime = \"step\"\n\n[[agents.x.llm]]\nprovider = \"claude\"\nmodel = \"m\"\n", "agents.x.llm.model", ""},
		{"base field", "input.default", "\n[inputs.static.who]\ndescription = \"Who.\"\nschema = { type = \"string\" }\ndefault = \"x\"\n" + metaStep, "inputs.static.who.default", ""},
		{"implicit table", "agents", "\n[[agents.x.llm]]\nprovider = \"claude\"\n" + metaStep, "agents", ""},
		{"kind", KindPlace(KindShell), metaStep, "step.a.kind", "the kind shell "},
	} {
		t.Run(tt.name, func(t *testing.T) {
			laterSpec(t, tt.place)
			dir := writeDir(t, map[string]string{"b.md": "Do it."})
			load := func(v string) error {
				_, err := Parse([]byte(versioned(v, tt.body)), Source{Path: "test.toml", Dir: dir})
				return err
			}
			got := sinceErrors(load("1.0.0"))
			want := tt.what + "needs spec_version 1.0.1; this file declares 1.0.0"
			if len(got) != 1 || got[0].Field != tt.field || got[0].Msg != want {
				t.Errorf("1.0.0: got %v, want %s: %s", got, tt.field, want)
			}
			if got := sinceErrors(load("1.0.1")); len(got) > 0 {
				t.Errorf("1.0.1: %v", got)
			}
		})
	}
}

func sinceErrors(err error) Errors {
	var errs Errors
	errors.As(err, &errs)
	return slices.DeleteFunc(errs, func(e FieldError) bool { return e.Rule != "spec-since" })
}

func TestSinceLoadsAtTheDeclaredVersion(t *testing.T) {
	laterSpec(t, "step.when", KindPlace(KindShell))
	body := metaStep + "when = \"{{ true }}\"\n"
	if _, err := parse(t, versioned("1.0.1", body)); err != nil {
		t.Errorf("1.0.1: %v", err)
	}
	json := `{"metadata": {"spec_version": "1.0.0", "name": "x"}, "step": {"a": {"kind": "shell", "description": "Runs a.", "run": ["true"], "when": "{{ true }}"}}}`
	_, err := Parse([]byte(json), Source{JSON: true})
	var errs Errors
	if !errors.As(err, &errs) || len(errs) != 2 || errs[0].Field != "step.a.when" || errs[1].Field != "step.a.kind" {
		t.Errorf("JSON at 1.0.0: %v", err)
	}
}

func TestEveryPlaceHasASince(t *testing.T) {
	for _, p := range Places() {
		if _, ok := SinceTable[p]; !ok {
			t.Errorf("the place %s has no entry in SinceTable", p)
		}
	}
	for _, k := range Kinds {
		if _, ok := SinceTable[KindPlace(k)]; !ok {
			t.Errorf("the kind %s has no entry in SinceTable", k)
		}
	}
}

// The fields spec 1.0.0 removed are no places of the format, though the
// loader still names them in its errors.
func TestRemovedFieldsAreNoPlaces(t *testing.T) {
	removed := []string{"agent.provider", "agent.command", "agent.model", "llm.endpoint", "llm.auth_env"}
	for _, p := range removed {
		if _, ok := SinceTable[p]; ok {
			t.Errorf("SinceTable has %s", p)
		}
		if slices.Contains(Places(), p) {
			t.Errorf("Places lists %s", p)
		}
	}
}
