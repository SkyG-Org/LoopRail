package render

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
)

const briefLooprail = `[metadata]
spec_version = "0.1.0"
name = "briefs"
[[step.none]]
kind = "agent"
description = "Has an empty brief."
agent = { command = ["claude-agent-acp"] }
brief = "empty.md"
[[step.blank]]
kind = "agent"
description = "Has a brief of only whitespace."
needs = ["none"]
agent = { command = ["claude-agent-acp"] }
brief = "blank.md"
[[step.real]]
kind = "agent"
description = "Has a brief."
needs = ["blank"]
agent = { command = ["claude-agent-acp"] }
brief = "real.md"
`

// briefSection is the brief section of the card id, on either design.
func briefSection(t *testing.T, page, id string) string {
	t.Helper()
	card := strings.Index(page, ` id="`+id+`"`)
	if card < 0 {
		t.Fatalf("the page has no card %s", id)
	}
	rest := page[card:]
	start := strings.Index(rest, `<section class="sec brief">`)
	if start < 0 {
		t.Fatalf("the card %s has no brief", id)
	}
	rest = rest[start:]
	return rest[:strings.Index(rest, "</section>")]
}

// An empty brief and a brief of only whitespace both say the brief file is
// empty, on both designs, and a real brief still shows its text.
func TestBlankBriefsSayTheBriefIsEmpty(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"briefs.toml": briefLooprail,
		"empty.md":    "",
		"blank.md":    "  \n\t\n",
		"real.md":     "# Real\n\nDo the work.\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := spec.Load(filepath.Join(dir, "briefs.toml"))
	if err != nil {
		t.Fatal(err)
	}
	classic, err := HTML(f)
	if err != nil {
		t.Fatal(err)
	}
	v2, err := V2.HTML(f)
	if err != nil {
		t.Fatal(err)
	}
	for design, page := range map[string]string{"classic": string(classic), "V2": string(v2)} {
		for _, step := range []string{"none", "blank"} {
			sec := briefSection(t, page, cardID(t, page, step))
			if !strings.Contains(sec, `<p class="empty">The brief file is empty.</p>`) || strings.Contains(sec, `<pre class="brieftext">`) {
				t.Errorf("%s: the brief of %s does not say it is empty: %s", design, step, sec)
			}
		}
		sec := briefSection(t, page, cardID(t, page, "real"))
		if !strings.Contains(sec, "<pre class=\"brieftext\"># Real\n\nDo the work.\n</pre>") || strings.Contains(sec, `class="empty"`) {
			t.Errorf("%s: the real brief does not show its text: %s", design, sec)
		}
	}
}

// cardID is the id of the step's card, read from its entry in the step list.
func cardID(t *testing.T, page, step string) string {
	t.Helper()
	at := strings.Index(page, `<span class="nm">`+step+`</span>`)
	if at < 0 {
		t.Fatalf("the step list has no %s", step)
	}
	li := page[strings.LastIndex(page[:at], `<li data-id="`)+len(`<li data-id="`):]
	return li[:strings.Index(li, `"`)]
}

// The V2 filter finds a step by a word only its brief has: the step's card
// carries the brief, which the filter reads with the step list's text.
// v2.js filters on the same word in the browser.
func TestV2CardCarriesTheBriefTheFilterReads(t *testing.T) {
	page := body(v2Folder(t))
	li := page[strings.Index(page, `<li data-id="ship~code" `):]
	li = li[:strings.Index(li, ">")]
	if strings.Contains(li, "keep it small") {
		t.Fatalf("the test needs a word the step list does not have; ship~code reads %s", li)
	}
	if !strings.Contains(briefSection(t, page, "ship~code"), "- Keep it small.") {
		t.Error("the card of ship~code does not carry its brief for the filter to read")
	}
}
