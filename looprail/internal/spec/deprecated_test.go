package spec

import (
	"maps"
	"slices"
	"testing"
)

func deprecate(t *testing.T, entries map[string]Deprecated) {
	t.Helper()
	table := DeprecatedTable
	t.Cleanup(func() { DeprecatedTable = table })
	DeprecatedTable = maps.Clone(table)
	maps.Copy(DeprecatedTable, entries)
}

func TestDeprecationsListWhatAFileSets(t *testing.T) {
	deprecate(t, map[string]Deprecated{
		"step.when":          {Version: "0.1.0", LRP: 7, Use: "needs"},
		"agent.model":        {Version: "0.1.0", LRP: 8},
		KindPlace(KindShell): {Version: "0.1.0", LRP: 9, Use: "the kind agent"},
		"step.cwd":           {Version: "0.1.0", LRP: 7},
	})
	f, err := parse(t, versioned("0.1.0", metaStep+"when = \"{{ true }}\"\n"+
		"\n[[step.b]]\nkind = \"agent\"\ndescription = \"Runs b.\"\nbrief = \"briefs/intake.md\"\nagent = { command = [\"x\"], model = \"m\" }\n"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range f.Deprecations() {
		got = append(got, d.String())
	}
	want := []string{
		"step.a.when is deprecated since 0.1.0 (LRP-0007); use needs",
		"step.b.agent.model is deprecated since 0.1.0 (LRP-0008)",
		"step.a.kind is deprecated since 0.1.0 (LRP-0009); use the kind agent",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestEveryDeprecationIsAPlace(t *testing.T) {
	places := map[string]bool{}
	for _, p := range Places() {
		places[p] = true
	}
	for _, k := range Kinds {
		places[KindPlace(k)] = true
	}
	for p := range DeprecatedTable {
		if !places[p] {
			t.Errorf("DeprecatedTable names %s, which is no place of the format", p)
		}
	}
}
