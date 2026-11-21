package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/LoopRail/looprail/internal/spec"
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
	page, err := V2.HTML(f)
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
func TestV2SetupListsTheNamedAgents(t *testing.T) {
	setup := setupOf(t, setupPage(t, nil))
	coder := setup[strings.Index(setup, `data-agent="coder"`):strings.Index(setup, `data-agent="reviewer"`)]
	wantAll(t, "the coder's card", coder,
		`<span class="type">lifetime item</span>`, `counts against <code>agent.claude-agent-acp</code>`,
		`Defined in this looprail <span class="path">`,
		`<h4>llm 0</h4>`, `<dd><code>claude</code></dd>`, `<dd><code>opus</code></dd>`, `<dd><code>effort = high</code></dd>`,
		`<dd><code>claude-agent-acp</code> <span class="note">the built-in claude harness</span></dd>`,
		`<h4>llm 1</h4>`, `<dd><code>amp-acp --stdio</code> <span class="note">[harnesses.amp] of setup</span></dd>`,
		`<h4>llm 2</h4>`, `<dd><code>https://api.groq.com/openai/v1</code></dd>`, `<dd><code>GROQ_API_KEY</code> <span class="note">the variable&#39;s name; its value is never shown</span></dd>`,
		`<dd><code>none</code> <span class="note">looprail calls openai-compatible itself</span></dd>`,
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

// A --set @<name> pins show on the agent's card, the pinned row marked,
// and an env value it sets never shows.
func TestV2SetupShowsWhatSetPins(t *testing.T) {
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

// The decision models show their llm rows, jev-latest for a row that names
// no model, their limit key and the steps that name them; the inline agents
// show each step's provider, command, model and limit key.
func TestV2SetupListsDecisionModelsAndInlineAgents(t *testing.T) {
	setup := setupOf(t, setupPage(t, nil))
	wantAll(t, "the Setup view", setup,
		`<li class="sitem" data-model="triage">`, `counts against <code>decision-model.jev</code>`,
		`<dt>llm 0</dt><dd><code>jev</code> <span class="note">model</span> <code>jev-latest</code></dd>`,
		`Used by <a href="#step-stale"><code>stale</code></a>`,
		`<tr><td><a href="#step-probe"><code>probe</code></a> <span class="note">agent-gate</span></td><td><span class="note">none</span></td><td><code>claude-agent-acp</code></td><td>sonnet</td><td><code>agent.claude-agent-acp</code></td></tr>`,
		`<tr><td><a href="#step-sort"><code>sort</code></a> <span class="note">agent</span></td><td><code>grok</code></td><td><code>grok agent stdio</code></td><td>the harness&#39;s default</td><td><code>agent.grok</code></td></tr>`,
	)
	if strings.Contains(setup, `href="#step-code"><code>code</code></a> <span class="note">agent</span>`) {
		t.Error("a step that names an agent is listed as an inline agent")
	}
	docs := setupOf(t, v2File(t))
	wantAll(t, "ship's Setup, whose decision model is in the looprail it runs", docs,
		`data-model="triage"`, `Defined in <code>docs</code>`, `<code>jev-1.14.0</code>`, `<a href="#step-docs.stale"><code>docs/stale</code></a>`,
		`Defines no named agent.`,
	)
}

// The Limits table shows each key the run uses with its max_parallel and
// where it comes from, and a key a step counts against that nothing sets
// as no cap.
func TestV2SetupShowsTheLimits(t *testing.T) {
	setup := setupOf(t, setupPage(t, nil))
	wantAll(t, "the Limits table", setup,
		`<tr data-limit="shell" data-max="4"><td><code>shell</code></td><td class="lmax">4</td><td class="lsrc">from this file</td><td><a href="#step-lint"><code>lint</code></a></td></tr>`,
		`<tr data-limit="agent.claude-agent-acp" data-max="2"><td><code>agent.claude-agent-acp</code></td><td class="lmax">2</td><td class="lsrc">from this file</td><td><a href="#step-code"><code>code</code></a>, <a href="#step-probe"><code>probe</code></a></td></tr>`,
		`<td class="lsrc">from the looprail step <a href="#step-review"><code>review</code></a>, whose looprail setup-review sets the largest</td><td><a href="#step-review.review"><code>review/review</code></a></td>`,
		`<tr data-limit="agent.grok" data-max="0"><td><code>agent.grok</code></td><td class="lmax">no cap</td><td class="lsrc">nothing sets it: no cap</td><td><a href="#step-sort"><code>sort</code></a></td></tr>`,
		`<tr data-limit="decision-model.jev" data-max="0">`,
	)
	if strings.Contains(setup, `<th>In use</th>`) || strings.Contains(setup, "Kind limits") {
		t.Error("a static page shows the slots of a run")
	}
}

// A live run's page shows the limits the run resolved, --limit first, its
// slots and the home's kind limits.
func TestV2LiveSetupShowsTheLimitsTheRunUses(t *testing.T) {
	page, err := V2.LiveRun(loadFixture(t, "setup.toml"), fixtures, RunLimits{
		Overrides: map[string]int{"shell": 2, "agent.extra": 5},
		Kinds:     map[string]int{"agent": 30, "shell": 80},
	})
	if err != nil {
		t.Fatal(err)
	}
	setup := setupOf(t, string(page))
	wantAll(t, "the live Limits table", setup,
		`<th>In use</th><th>Waiting</th>`,
		`<tr data-limit="shell" data-max="2"><td><code>shell</code></td><td class="lmax">2</td><td class="lsrc">from --limit</td><td><a href="#step-lint"><code>lint</code></a></td><td class="luse">0</td><td class="lwait">0</td></tr>`,
		`<tr data-limit="agent.extra" data-max="5"><td><code>agent.extra</code></td><td class="lmax">5</td><td class="lsrc">from --limit</td><td><span class="note">none</span></td>`,
		`<h3>Kind limits of the home</h3>`, `<tr><td><code>agent</code></td><td>30</td></tr>`, `<tr><td><code>shell</code></td><td>80</td></tr>`,
	)
}

// No API key reaches the page, only the name of the variable that holds it.
func TestV2SetupNeverShowsAKey(t *testing.T) {
	const key = "gsk-never-on-the-page"
	t.Setenv("GROQ_API_KEY", key)
	page, err := V2.LiveRun(loadFixture(t, "setup.toml"), fixtures, RunLimits{})
	if err != nil {
		t.Fatal(err)
	}
	for name, page := range map[string]string{"static": setupPage(t, nil), "live": string(page)} {
		if strings.Contains(page, key) {
			t.Errorf("the %s page shows a key's value", name)
		}
		if !strings.Contains(setupOf(t, page), `<dd><code>GROQ_API_KEY</code>`) {
			t.Errorf("the %s page does not name the key's variable", name)
		}
	}
}

// Every link of the Setup view lands on the page, and the header switches
// between the Line and the Setup of each looprail.
func TestV2SetupLinksLand(t *testing.T) {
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
	wantAll(t, "the page", page, `<nav class="modes js-only" data-view="overview" aria-label="Views of setup"><a href="#overview~line" data-to="line">Line</a><a href="#overview~setup" data-to="setup">Setup</a></nav>`)
	wantAll(t, "the folder page", body(v2Folder(t)), `<a href="#ship~setup" data-to="setup">Setup</a>`, `<a href="#docs~setup" data-to="setup">Setup</a>`)
}

// A folder's step named setup takes another id, so #<looprail>~setup
// always opens the Setup view.
func TestV2FolderStepNamedSetupKeepsTheAddress(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "x.toml")
	err := os.WriteFile(file, []byte(`[metadata]
spec_version = "0.1.0"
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
	page, err := V2.Folder(dir, dir, []Entry{{Path: file, File: f}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(page), `id="x~setup"`) || !strings.Contains(string(page), `id="x~setup-2"`) {
		t.Error("the step named setup took the address of the Setup view")
	}
}

// testdata/v2-setup.js opens the Setup view from the header and by its
// address, checks it shows in place of the Line and the step's details,
// and goes back to the Line; without the script the Setup is part of the
// plain page.
func TestV2SetupInTheBrowser(t *testing.T) {
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	script, err := os.ReadFile("testdata/v2-setup.js")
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
			browse(t, browser, filepath.Join(dir, "profile-"+size), size, "file://"+file)
		})
	}
}

// The live Setup view counts each key's slots in use and waiting from the
// limits message, and shows a key --limit set that the files do not, as
// testdata/v2-live-setup.js checks.
func TestV2LiveSetup(t *testing.T) {
	liveScenario(t, "setup.toml", "v2-live-setup.js")
}
