package mcpserver

import (
	"strings"
	"testing"
)

// The run view has no JavaScript test runner, so these are tripwires for
// what its hand checks cover: a live run keeps refreshing while a field has
// the focus, which it gets back by its data-key, and an empty number is
// left out rather than sent as null.
func TestRunAppRefreshesWhileAFieldIsHeld(t *testing.T) {
	page := AppHTML(RunAppURI)
	if page == "" {
		t.Fatal("no page for the run app")
	}
	for _, gone := range []string{`activeElement.matches("input, textarea, select")`, `parseInt(v, 10) : f.type === "float" ? parseFloat(v) : v`} {
		if strings.Contains(page, gone) {
			t.Errorf("the page still holds %q", gone)
		}
	}
	for _, want := range []string{`"data-key": dk`, `"data-key": key + " text"`, `n.dataset.key === key`, "function fieldValue", "delete d.values[name]", "compositionstart",
		// An agent's question: its text set as textContent, an answer of each
		// kind, and decline.
		"n.textContent = s", `p.source === "agent"`, `kind === "confirm"`, `kind === "choice"`, `kind === "multi_choice"`, `kind === "form"`, `{ action: "decline" }`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page holds no %q", want)
		}
	}
}

// The run view draws a JSON value with the pages' own looprail.json and
// json.css, inlined: it may load nothing from elsewhere.
func TestRunAppCarriesTheJSONView(t *testing.T) {
	page := AppHTML(RunAppURI)
	for _, want := range []string{"function view(", "function keep(", ".jt-tree {", "looprail.json.view(e, ", "looprail.json.view(p.schema, "} {
		if !strings.Contains(page, want) {
			t.Errorf("the page holds no %q", want)
		}
	}
	if strings.Contains(page, "__JSON_") {
		t.Error("the page holds a placeholder")
	}
}

// A human step's typed question takes the same card, worded for a step:
// its options under their groups, the selected ones picked, and stop in
// place of decline.
func TestRunAppShowsAStepsTypedQuestion(t *testing.T) {
	page := AppHTML(RunAppURI)
	for _, want := range []string{`p.source === "agent" || p.question_kind`, "function groupedOptions", `said("div", "muted", g)`,
		"groupedOptions(p.options, ", `o.selected ? "primary"`, "filter((o) => o.selected)", `" asks a "`, `provide({ text: "stop" })`, "kids.flat(Infinity)"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page holds no %q", want)
		}
	}
}

// A sign-in takes a card of its own: each server or harness with where it
// stands, the methods, link and terminal lines of the harness acted on,
// and its input a password field emptied once sent.
func TestRunAppShowsASignIn(t *testing.T) {
	page := AppHTML(RunAppURI)
	for _, want := range []string{`p.kind === "authorize"`, "function harnessActions", "function actingHarness", `{ action: "method", method: m.id }`,
		`type: "password", autocomplete: "off"`, `text.value = ""; d.raw.input = ""`, `{ action: "skip" }`, `h.terminal.join(`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page holds no %q", want)
		}
	}
}
