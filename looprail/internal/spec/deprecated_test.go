package spec

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

// deprecate replaces the table with entries for the test.
func deprecate(t *testing.T, entries map[string]Deprecated) {
	t.Helper()
	table := DeprecatedTable
	t.Cleanup(func() { DeprecatedTable = table })
	DeprecatedTable = entries
}

func TestDeprecationsListWhatAFileSets(t *testing.T) {
	deprecate(t, map[string]Deprecated{
		"step.when":          {Version: "0.1.0", LRP: 7, Use: "needs"},
		"step.retries":       {Version: "0.1.0", LRP: 8},
		KindPlace(KindShell): {Version: "0.1.0", LRP: 9, Use: "the kind agent"},
		"step.cwd":           {Version: "0.1.0", LRP: 7},
	})
	f, err := parse(t, versioned("1.0.0", metaStep+"when = \"{{ true }}\"\n"+
		"\n[[step.b]]\nkind = \"shell\"\ndescription = \"Runs b.\"\nrun = [\"true\"]\nretries = 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range f.Deprecations() {
		got = append(got, d.String())
	}
	want := []string{
		"step.a.when is deprecated since 0.1.0 (LRP-0007); use needs",
		"step.b.retries is deprecated since 0.1.0 (LRP-0008)",
		"step.a.kind is deprecated since 0.1.0 (LRP-0009); use the kind agent",
		"step.b.kind is deprecated since 0.1.0 (LRP-0009); use the kind agent",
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

const namedStep = "\n[[step.b]]\nkind = \"agent\"\ndescription = \"Runs b.\"\nbrief = \"briefs/intake.md\"\n"

func deprecationLines(t *testing.T, text string) []string {
	t.Helper()
	f, err := parse(t, text)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, d := range f.Deprecations() {
		out = append(out, d.String())
	}
	return out
}

func TestNothingIsDeprecatedAt100(t *testing.T) {
	if len(DeprecatedTable) != 0 {
		t.Errorf("DeprecatedTable holds %v, but spec %s deprecates nothing", slices.Sorted(maps.Keys(DeprecatedTable)), Version)
	}
	body := versioned("1.0.0", metaStep+namedStep+"agent = { name = \"x\" }\n\n[agents.x]\nlifetime = \"step\"\n\n[[agents.x.llm]]\nprovider = \"claude\"\nmodel = \"opus\"\n")
	if got := deprecationLines(t, body); len(got) != 0 {
		t.Errorf("a file warns of %q", got)
	}
}

func TestADeprecatedRowFieldIsReportedOnItsRowAlone(t *testing.T) {
	deprecate(t, map[string]Deprecated{
		"llm.model": {Version: "1.1.0", LRP: 40, Only: "a model that ends in .old", Use: "a newer model",
			Row: func(f *File, l *LLM) (bool, string) { return strings.HasSuffix(l.Model, ".old"), "" }},
	})
	rows := func(models ...string) string {
		var b strings.Builder
		for _, m := range models {
			b.WriteString("\n[[agents.x.llm]]\nprovider = \"claude\"\nmodel = \"" + m + "\"\n")
		}
		return versioned("1.0.0", metaStep+namedStep+"agent = { name = \"x\" }\n\n[agents.x]\nlifetime = \"step\"\n"+b.String())
	}
	if got, want := deprecationLines(t, rows("opus", "m.old")), []string{"agents.x.llm[1].model is deprecated since 1.1.0 (LRP-0040); use a newer model"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := deprecationLines(t, rows("opus", "sonnet")); len(got) != 0 {
		t.Errorf("rows with no deprecated field warn of %q", got)
	}
}
