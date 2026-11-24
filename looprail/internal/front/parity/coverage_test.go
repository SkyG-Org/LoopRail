package parity

import (
	"slices"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/events"
)

// manifest is every event and every field of one, as PROTOCOL.md lists
// them: step, step.tokens, step.tokens.in, ...
func manifest(t *testing.T) []string {
	t.Helper()
	msgs, err := events.Protocol()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, m := range msgs {
		if m.Direction != events.DirEvent {
			continue
		}
		names = append(names, m.Name)
		for _, f := range m.Fields {
			names = append(names, m.Name+"."+f.Name)
		}
	}
	return names
}

// covers says whether ignoring or consuming decl covers name. Consuming
// covers only the name itself; ignoring covers what is under it too.
func covers(decl, name string, ignored bool) bool {
	return decl == name || ignored && strings.HasPrefix(name, decl+".")
}

// uncovered is each name of the manifest no consumer consumes or ignores.
func uncovered(names []string, consumers []Consumer) []string {
	var out []string
	for _, name := range names {
		found := slices.ContainsFunc(consumers, func(c Consumer) bool {
			if slices.ContainsFunc(c.Consumes, func(d string) bool { return covers(d, name, false) }) {
				return true
			}
			for d := range c.Ignores {
				if covers(d, name, true) {
					return true
				}
			}
			return false
		})
		if !found {
			out = append(out, name)
		}
	}
	return out
}

// declarationProblems is each name a consumer declares that is not in the
// manifest, and each ignore with no reason.
func declarationProblems(names []string, consumers []Consumer) []string {
	var out []string
	for _, c := range consumers {
		for _, d := range c.Consumes {
			if !slices.Contains(names, d) {
				out = append(out, c.Name+" consumes "+d+", which is no event or field")
			}
		}
		for d, why := range c.Ignores {
			if !slices.Contains(names, d) {
				out = append(out, c.Name+" ignores "+d+", which is no event or field")
			}
			if strings.TrimSpace(why) == "" {
				out = append(out, c.Name+" ignores "+d+" with no reason")
			}
		}
	}
	slices.Sort(out)
	return out
}

func TestEveryEventAndFieldIsConsumedOrIgnored(t *testing.T) {
	names := manifest(t)
	for _, p := range declarationProblems(names, Consumers) {
		t.Error(p)
	}
	if len(Consumers) == 0 {
		t.Logf("no consumer yet; %d events and fields to cover once one exists", len(names))
		return
	}
	for _, name := range uncovered(names, Consumers) {
		t.Errorf("no consumer consumes or ignores %s", name)
	}
}

func TestTheManifestHoldsEveryEventAndItsFields(t *testing.T) {
	names := manifest(t)
	for _, want := range []string{"step", "step.tokens.in", "question.failure.operator.fix.commands", "done.exit", "step.output_log"} {
		if !slices.Contains(names, want) {
			t.Errorf("the manifest has no %s", want)
		}
	}
	for _, reply := range []string{"answer", "answer.text", "continue"} {
		if slices.Contains(names, reply) {
			t.Errorf("the manifest holds the reply %s", reply)
		}
	}
}

func TestCoverageNamesWhatNoConsumerReads(t *testing.T) {
	names := []string{"trail", "trail.step", "trail.text", "step", "step.tokens", "step.tokens.in", "step.tokens.out"}
	consumers := []Consumer{
		{Name: "page", Consumes: []string{"step", "step.tokens", "step.tokens.in"}, Ignores: map[string]string{"trail": "it shows no trail"}},
		{Name: "tui", Consumes: []string{"trail.nope"}, Ignores: map[string]string{"step.gone": ""}},
	}
	if got := uncovered(names, consumers); !slices.Equal(got, []string{"step.tokens.out"}) {
		t.Errorf("uncovered %q", got)
	}
	want := []string{"tui consumes trail.nope, which is no event or field", "tui ignores step.gone with no reason", "tui ignores step.gone, which is no event or field"}
	if got := declarationProblems(names, consumers); !slices.Equal(got, want) {
		t.Errorf("problems %q, want %q", got, want)
	}
}
