package render

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// setupOf is the Setup section of page.
func setupOf(t *testing.T, page string) string {
	t.Helper()
	i := strings.Index(page, `<section class="setup"`)
	if i < 0 {
		t.Fatal("the page has no Setup view")
	}
	return page[i : i+strings.Index(page[i:], "\n</section>")]
}

func setupPage(t *testing.T, sets spec.Sets) string {
	t.Helper()
	f := loadFixture(t, "setup.toml")
	if err := f.ApplySets(sets); err != nil {
		t.Fatal(err)
	}
	page, err := HTML(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(page)
}

func wantAll(t *testing.T, what, text string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("%s has no %s", what, want)
		}
	}
}

// The Setup view lists every named agent, with its lifetime, its llm rows
// in order, the file that defines it, the harness each row starts and its
// limit key, and links each to the steps that name it.
func TestSetupListsTheNamedAgents(t *testing.T) {
	setup := setupOf(t, setupPage(t, nil))
	coder := setup[strings.Index(setup, `data-agent="coder"`):strings.Index(setup, `data-agent="prober"`)]
	wantAll(t, "the coder's card", coder,
		`<span class="type">lifetime item</span>`, `counts against <code>agent.claude-agent-acp</code>`,
		`Defined in this looprail <span class="path">`,
		`<h4>llm 0</h4>`, `<dd><code>claude</code></dd>`, `<dd><code>opus</code></dd>`, `<dd><code>effort = high</code></dd>`,
		`<dd><code>claude-agent-acp</code> <span class="note">the built-in claude harness</span></dd>`,
		`<h4>llm 1</h4>`, `<dd><code>amp-acp --stdio</code> <span class="note">[harnesses.amp] of setup</span></dd>`,
		`<h4>llm 2</h4>`, `<dd><code>openrouter/llama-3.3-70b-versatile</code></dd>`,
		`<dd><code>pi-acp</code> <span class="note">the built-in pi harness</span></dd>`,
		`Used by <a href="#step-code"><code>code</code></a>`,
	)
	if strings.Index(coder, "llm 0") > strings.Index(coder, "llm 1") || strings.Index(coder, "llm 1") > strings.Index(coder, "llm 2") {
		t.Error("the coder's llm rows are out of order")
	}
	reviewer := setup[strings.Index(setup, `data-agent="reviewer"`):strings.Index(setup, `<div class="group smodels">`)]
	wantAll(t, "the reviewer's card, defined in the looprail setup runs", reviewer,
		`<span class="type">lifetime step</span>`, `counts against <code>agent.codex-acp</code>`,
		`Defined in <code>setup-review</code> <span class="path">setup-review.toml</span>`,
		`<dd><code>codex-acp</code> <span class="note">the built-in codex harness</span></dd>`,
		`Used by <a href="#step-review.review"><code>review/review</code></a>`,
	)
}

// A looprail that defines no named agent says so in its Setup view, in
// place of the list.
func TestSetupOfALooprailWithNoNamedAgent(t *testing.T) {
	page, err := HTML(loadFixture(t, "docs.toml"))
	if err != nil {
		t.Fatal(err)
	}
	setup := setupOf(t, string(page))
	wantAll(t, "docs's Setup", setup, `<p class="empty">Defines no named agent.</p>`)
	if strings.Contains(setup, "data-agent=") {
		t.Error("docs's Setup lists a named agent")
	}
}

// A --set @<name> pins show on the agent's card, the pinned row marked,
// and an env value it sets never shows.
func TestSetupShowsWhatSetPins(t *testing.T) {
	set, err := spec.ParseSet("@coder", "llm=1,config.effort=low")
	if err != nil {
		t.Fatal(err)
	}
	coder := setupOf(t, setupPage(t, spec.Sets{"@coder": set}))
	wantAll(t, "the pinned coder", coder,
		`Pinned for this run by <code>--set @coder</code>: <code>llm=1</code>, <code>config.effort=low</code>`,
		`<li class="pinned"><h4>llm 1 <span class="note">pinned</span></h4>`,
	)
}

// The decision models show their llm rows, the limit key of each row's
// provider and the steps that name them. No section lists
// inline agents, and no row names an endpoint or a key.
func TestSetupListsDecisionModelsAndNothingInline(t *testing.T) {
	setup := setupOf(t, setupPage(t, nil))
	wantAll(t, "the Setup view", setup,
		`<li class="sitem" data-model="triage">`, `counts against <code>decision-model.typesafe</code>`,
		`<dt>llm 0</dt><dd><code>typesafe</code> <span class="note">model</span> <code>jev-latest</code></dd>`,
		`Used by <a href="#step-stale"><code>stale</code></a>`,
		`data-agent="prober"`, `data-agent="sorter"`, `Used by <a href="#step-probe"><code>probe</code></a>`, `Used by <a href="#step-sort"><code>sort</code></a>`,
	)
	for _, gone := range []string{"Inline agents", `class="group sinline"`, "endpoint", "auth_env", "looprail calls", "runs over HTTP"} {
		if strings.Contains(setup, gone) {
			t.Errorf("the Setup view holds %q", gone)
		}
	}
	docs := setupOf(t, filePage(t))
	wantAll(t, "ship's Setup, whose decision model is in the looprail it runs", docs,
		`data-model="triage"`, `Defined in <code>docs</code>`, `<code>jev-1.14.0</code>`, `<a href="#step-docs.stale"><code>docs/stale</code></a>`,
		`data-agent="coder"`, `data-agent="reviewer"`, `Used by <a href="#step-code"><code>code</code></a>`,
	)
}

// The Limits table shows each key the run uses with its max_parallel and
// where it comes from, and a key a step counts against that nothing sets
// as no cap.
func TestSetupShowsTheLimits(t *testing.T) {
	setup := setupOf(t, setupPage(t, nil))
	wantAll(t, "the Limits table", setup,
		`<tr data-limit="shell" data-max="4"><td><code>shell</code></td><td class="lmax">4</td><td class="lsrc">from this file</td><td><a href="#step-lint"><code>lint</code></a></td></tr>`,
		`<tr data-limit="agent.claude-agent-acp" data-max="2"><td><code>agent.claude-agent-acp</code></td><td class="lmax">2</td><td class="lsrc">from this file</td><td><a href="#step-code"><code>code</code></a>, <a href="#step-probe"><code>probe</code></a></td></tr>`,
		`<td class="lsrc">from the looprail step <a href="#step-review"><code>review</code></a>, whose looprail setup-review sets the largest</td><td><a href="#step-review.review"><code>review/review</code></a></td>`,
		`<tr data-limit="agent.grok" data-max="0"><td><code>agent.grok</code></td><td class="lmax">no cap</td><td class="lsrc">nothing sets it: no cap</td><td><a href="#step-sort"><code>sort</code></a></td></tr>`,
		`<tr data-limit="decision-model.typesafe" data-max="0">`,
	)
	if strings.Contains(setup, `<th>In use</th>`) || strings.Contains(setup, "Kind limits") {
		t.Error("a static page shows the slots of a run")
	}
}

// Every link of the Setup view lands on the page, and the header's
// selector of the views of each looprail leads to its Line, as Expert,
// and to its Setup.
func TestSetupLinksLand(t *testing.T) {
	page := body(setupPage(t, nil))
	ids := map[string]bool{}
	for _, m := range idAttr.FindAllStringSubmatch(page, -1) {
		ids[m[1]] = true
	}
	for _, m := range hashLink.FindAllStringSubmatch(setupOf(t, page), -1) {
		if !ids[m[1]] {
			t.Errorf("the link #%s%s lands nowhere", m[1], m[2])
		}
	}
	wantAll(t, "the page", page, `<nav class="pageswitch js-only" data-el="view-selector" aria-label="Views of setup" data-view="overview"><a href="#overview~line" data-to="expert"`, `>Expert</a><a href="#overview~setup" data-to="setup"`)
	wantAll(t, "the folder page", body(folderPage(t)), `<a href="#ship~setup" data-to="setup"`, `<a href="#docs~setup" data-to="setup"`)
}

// A folder's step named setup takes another id, so #<looprail>~setup
// always opens the Setup view.
func TestFolderStepNamedSetupKeepsTheAddress(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "x.toml")
	err := os.WriteFile(file, []byte(`[metadata]
spec_version = "1.0.0"
name = "x"

[[step.setup]]
kind = "shell"
description = "Sets up."
run = ["true"]
`), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	f, err := spec.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	page, err := Folder(dir, dir, []Entry{{Path: file, File: f}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(page), `id="x~setup"`) || !strings.Contains(string(page), `id="x~setup-2"`) {
		t.Error("the step named setup took the address of the Setup view")
	}
}

// testdata/setup.js opens the Setup view from the header and by its
// address, checks it shows in place of the Line and the step's details,
// and goes back to the Line; without the script the Setup is part of the
// plain page.
func TestSetupInTheBrowser(t *testing.T) {
	browserTest(t)
	script, err := os.ReadFile("testdata/setup.js")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "setup.html")
	page := strings.Replace(setupPage(t, nil), "<head>", "<head><script>"+string(script)+"</script>", 1)
	if err := os.WriteFile(file, []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, size := range []string{"390,844", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			browse(t, size, "file://"+file)
		})
	}
}

// The live Setup view, drawn from the design, shows its named agents and
// limits, counts each key's slots in use and waiting from the limits
// message, shows a key --limit set that the files do not, and the home's
// kind limits, as testdata/live-setup.js checks.
func TestLiveSetup(t *testing.T) {
	browserTest(t)
	liveScenario(t, "setup.toml", "live-setup.js")
}
