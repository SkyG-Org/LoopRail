package render

import (
	"bytes"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

func folderPage(t *testing.T) string {
	t.Helper()
	page, err := Folder(fixtures, fixtures, fixtureEntries(t))
	if err != nil {
		t.Fatal(err)
	}
	return string(page)
}

func filePage(t *testing.T) string {
	t.Helper()
	page, err := HTML(loadFixture(t, "ship.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(page)
}

// body is the page after its styles and scripts.
func body(page string) string { return page[strings.Index(page, "<body"):] }

// The page draws no graph: no picture of the steps, no Graph view and
// no switch between views, only the Line and a step's details beside the
// list of the steps.
func TestPageDrawsNoGraph(t *testing.T) {
	for name, page := range map[string]string{"folder": folderPage(t), "file": filePage(t), "live": livePage(t)} {
		page = body(page)
		for _, gone := range []string{
			`<svg class="flow"`, `<g class="node`, `<main class="stage"`, `class="graph`, `data-graph=`, `class="legend"`,
			`class="side"`, `data-pane="graph"`, `data-pane="right"`, `class="workspace-nav`, `data-mode=`, `id="arrow`,
		} {
			if strings.Contains(page, gone) {
				t.Errorf("the %s page still has %s", name, gone)
			}
		}
		want := []string{`<section class="railhost"`, `<ol class="stepdata" hidden>`, `<aside class="detail js-only"`, `<ul class="tree">`}
		if name == "live" {
			// The live page's scripts draw the looprail from the design.
			want = want[:1]
		}
		for _, want := range want {
			if !strings.Contains(page, want) {
				t.Errorf("the %s page has no %s", name, want)
			}
		}
	}
	for _, gone := range []string{"door.js", "live-graph.js", "live-graph.css"} {
		if _, err := assetFiles.Open(path.Join("assets", path.Ext(gone)[1:], gone)); err == nil {
			t.Errorf("assets/ still has %s", gone)
		}
	}
	for _, script := range []string{pageAssets.JS, pageAssets.LiveJS} {
		if strings.Contains(script, "looprailGraph") {
			t.Error("a page script still drives the graph")
		}
	}
}

// Every step the Line view reads is on the page, nested as the looprails
// it runs are, with its kind and its column.
func TestStepListNestsTheLooprailsItRuns(t *testing.T) {
	page := folderPage(t)
	for _, want := range []string{
		`<li data-id="ship~inputs" data-name="inputs" data-kind="inputs" data-layer="0">`,
		`<li data-id="ship~code" data-name="code" data-kind="agent" data-layer="1"`,
		`<li data-id="ship~docs" data-name="docs" data-kind="looprail"`,
		`<li data-id="ship~docs.stale" data-name="stale" data-kind="decision-model"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the step list has no %s", want)
		}
	}
	docs := page[strings.Index(page, `<li data-id="ship~docs" `):]
	if !strings.HasPrefix(docs[strings.Index(docs, ">")+1:], "<ol>") || !strings.Contains(docs[:strings.Index(docs, "</ol></li>")], `data-id="ship~docs.stale"`) {
		t.Error("the steps of the looprail docs runs are not nested under its step")
	}
}

// The page carries what the Line view and the chooser read: each step's
// needs, on_fail and for_each, each card's brief and run, the title's
// lead, and a link to each looprail on the index.
func TestPageCarriesWhatTheLineAndTheChooserRead(t *testing.T) {
	page := folderPage(t)
	for _, want := range []string{
		`data-id="ship~join"`, `data-needs="ship~lint ship~vet "`, `data-fail="ship~code" data-fail-label="on_fail x3"`,
		`data-id="fanout~check"`, `data-foreach`,
		`<section class="railhost"`, `<div class="lrpick" id="lrpick" data-el="chooser" hidden>`,
		`<a class="lrpick-open" href="#ship~line" role="button" aria-haspopup="dialog" title="Choose a looprail">ship</a>`,
		`<li><a class="wf" href="#ship~line">`, `<li><a class="wf" href="#docs~line">`, `<span class="wfrunby">Run by <code>ship</code></span>`,
		`<pre class="brieftext"># Code`, `<div class="runhead"><code class="inname">docs</code>`,
		`id="theme-open"`, `aria-haspopup="dialog"`, `localStorage.getItem('looprail-theme')`, `localStorage.getItem('looprail-theme-style')`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the folder page has no %s", want)
		}
	}
	for _, gone := range []string{`data-mode="overview"`, `id="picker"`, `class="activity`} {
		if strings.Contains(page, gone) {
			t.Errorf("the page still has %s", gone)
		}
	}
	file := body(filePage(t))
	if strings.Contains(file, `id="lrpick"`) || strings.Contains(file, `lrpick-open`) {
		t.Error("a single looprail's page has a chooser")
	}
	if !strings.Contains(file, `<a href="#overview~line" title="Show the line">ship</a>`) {
		t.Error("a single looprail's name does not show its line")
	}
}

var (
	idAttr   = regexp.MustCompile(`\sid="([^"]+)"`)
	hashLink = regexp.MustCompile(`\shref="#([^"~]*)(~[^"]*)?"`)
)

// Every id on the page is its own, and every link within it lands.
func TestPageLinksLand(t *testing.T) {
	for name, page := range map[string]string{"folder": folderPage(t), "file": filePage(t)} {
		ids := map[string]bool{}
		for _, m := range idAttr.FindAllStringSubmatch(body(page), -1) {
			if ids[m[1]] {
				t.Errorf("%s: the id %s is used twice", name, m[1])
			}
			ids[m[1]] = true
		}
		for _, m := range hashLink.FindAllStringSubmatch(body(page), -1) {
			if !ids[m[1]] {
				t.Errorf("%s: the link #%s%s lands nowhere", name, m[1], m[2])
			}
		}
	}
}

// A human step's choices and input show in its configuration as the file
// writes them, and what it writes says what its typed answer and each of a
// form's fields hold.
func TestAHumanStepShowsItsInput(t *testing.T) {
	ship := body(filePage(t))
	if !strings.Contains(ship, "<dt>choices</dt>\n<dd><code>ship</code>, <code>hold</code></dd>") {
		t.Error("the approve step shows no choices")
	}
	page, err := HTML(loadFixture(t, "human.toml"))
	if err != nil {
		t.Fatal(err)
	}
	b := body(string(page))
	for _, want := range []string{
		"<dt>input.kind</dt>\n<dd><code>form</code></dd>",
		`<dt>input.schema</dt>`, `data-name="input.schema"`,
		"<dt>input.attachments</dt>\n<dd><code>notes.md (The notes)</code></dd>",
		"<dt>input.kind</dt>\n<dd><code>multi_choice</code></dd>",
		`<dt>input.options</dt>`, `{&quot;group&quot;:&quot;Later&quot;,&quot;id&quot;:&quot;b&quot;,&quot;selected&quot;:true}`,
		`<code class="ref">answer</code><span class="type">object, required name</span><p class="idesc">The form the person filled in, an object of its fields.</p>`,
		`<code class="ref">name</code><span class="type">string</span><p class="idesc">The release&#39;s name.</p>`,
		`<code class="ref">count</code><span class="type">integer</span><p class="idesc">How many</p>`,
		`<code class="ref">answer</code><span class="type">array of object</span><p class="idesc">The options the person picked, as their list gives them, in its order.</p>`,
	} {
		if !strings.Contains(b, want) {
			t.Errorf("the page of human.toml has no %s", want)
		}
	}
}

// Every style and script in assets/ is on the page, in a known place, and a
// live one on the live page only, but those that draw [state], which the
// page of a looprail that keeps state carries too.
func TestPageCarriesEveryAsset(t *testing.T) {
	static, live := filePage(t), livePage(t)
	err := fs.WalkDir(assetFiles, "assets", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || p == "assets/page.html.tmpl" {
			return err
		}
		name := path.Base(p)
		if isLive(name) {
			b, err := assetFiles.ReadFile(p)
			if err != nil {
				return err
			}
			if !strings.Contains(live, string(b)) || strings.Contains(static, string(b)) {
				t.Errorf("the live asset %s is not on the live page alone", p)
			}
			return nil
		}
		switch path.Ext(p) {
		case ".css":
			if !slices.Contains(pageStyles, name) && !slices.Contains(stateStyles, name) {
				t.Errorf("pageStyles leaves out %s", p)
			}
		case ".js":
			if path.Dir(p) == "assets/vendor" {
				if !slices.Contains(vendorScripts, name) {
					t.Errorf("vendorScripts leaves out %s", p)
				}
				return nil
			}
			if !slices.Contains(pageScripts, name) && !slices.Contains(stateScripts, name) && name != "theme-head.js" {
				t.Errorf("pageScripts leaves out %s", p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range []string{static, live} {
		if !strings.Contains(page, pageAssets.CSS) || !strings.Contains(page, pageAssets.JS) || !strings.Contains(page, pageAssets.ThemeJS) {
			t.Error("the page does not carry its styles and scripts as they are")
		}
	}
	stated, err := HTML(loadFixture(t, "state.toml"))
	if err != nil {
		t.Fatal(err)
	}
	scripts := scriptPaths()
	for dir, names := range map[string][]string{"css": stateStyles, "js": stateScripts} {
		for _, name := range names {
			p := "assets/" + dir + "/" + name
			if dir == "js" {
				p = scripts[name]
			}
			b, err := assetFiles.ReadFile(p)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(stated), string(b)) {
				t.Errorf("the page of a looprail that keeps state does not carry %s", name)
			}
		}
	}
}

// TestPageScriptsTypeCheck type-checks the scripts the page's browser tests
// put on it with --checkJs, with the TypeScript compiler nix develop
// provides, against the declarations of the page's own TypeScript. Each
// test script is checked as the browser loads it: with the live prelude
// for a live one, but never with another test's script.
func TestPageScriptsTypeCheck(t *testing.T) {
	tsc := lookTSC(t)
	decls := declarations(t, tsc)
	for _, test := range pageTestScripts(t) {
		name := filepath.Base(test)
		if name == "live-prelude.js" {
			continue
		}
		files := slices.Clone(decls)
		if strings.HasPrefix(name, "live-") {
			files = append(files, "testdata/live-prelude.js")
		}
		if out, err := typeCheck(tsc, append(files, test)); err != nil {
			t.Errorf("tsc on %s: %v\n%s", name, err, out)
		}
	}
}

// pageTestScripts are the scripts the page's browser tests put on it: every
// testdata/*.js but site.js, which TestSiteScriptsTypeCheck checks.
func pageTestScripts(t *testing.T) []string {
	t.Helper()
	all, err := filepath.Glob("testdata/*.js")
	if err != nil {
		t.Fatal(err)
	}
	return slices.DeleteFunc(all, func(p string) bool { return filepath.Base(p) == "site.js" })
}

// declarations are the files that declare what a test script may call:
// what the Expert page's TypeScript, in ../ts/expert/ and ../ts/common/,
// declares, and testdata/test-globals.d.ts, what only the tests put on
// window.
func declarations(t *testing.T, tsc string) []string {
	t.Helper()
	return append(emitDeclarations(t, tsc), "testdata/test-globals.d.ts")
}

// emitDeclarations has tsc build the Expert page's TypeScript as
// declarations alone, in a temporary folder, with the paths the files have
// under ../ts/. It returns those, and the hand-written declarations under
// ../ts/, which tsc reads but never emits.
func emitDeclarations(t *testing.T, tsc string) []string {
	t.Helper()
	dir := t.TempDir()
	if out, err := exec.Command(tsc, "-p", filepath.Join("..", "ts", "expert"), "--declaration", "--emitDeclarationOnly", "--outDir", dir).CombinedOutput(); err != nil {
		t.Fatalf("tsc on the page's TypeScript: %v\n%s", err, out)
	}
	var files []string
	for _, root := range []string{dir, filepath.Join("..", "ts", "common"), filepath.Join("..", "ts", "expert")} {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(p, ".d.ts") {
				files = append(files, p)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(files) == 0 {
		t.Fatal("tsc declared nothing")
	}
	return files
}

// The type check fails a script that calls what the root does not have,
// which a check for syntax alone passes: a namespace it does not hold, and
// what looprail.kit, looprail.live and the views live returns do not.
func TestPageScriptsTypeCheckCatchesAnUnknownCall(t *testing.T) {
	tsc := lookTSC(t)
	decls := declarations(t, tsc)
	for _, call := range []string{"looprail.nope();", "looprail.kit.nope();", "looprail.live.nope();", "looprail.live.run().nope;"} {
		bad := filepath.Join(t.TempDir(), "bad.js")
		if err := os.WriteFile(bad, []byte(call+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		out, err := typeCheck(tsc, append(slices.Clone(decls), bad))
		if err == nil {
			t.Errorf("tsc passed a script that calls %s", call)
			continue
		}
		if !strings.Contains(string(out), "nope") {
			t.Errorf("tsc failed on %s for another reason:\n%s", call, out)
		}
	}
}

func lookTSC(t *testing.T) string {
	t.Helper()
	tsc, err := exec.LookPath("tsc")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("tsc not found; nix develop provides it")
		}
		t.Skip("tsc not found; run the test in nix develop")
	}
	return tsc
}

// typeCheck runs tsc on files as one program of browser scripts. Strict
// mode stays off: the test scripts are plain JavaScript, so an implicit any
// is not an error, but a wrong property, call or argument is.
func typeCheck(tsc string, files []string) ([]byte, error) {
	args := append([]string{"--allowJs", "--checkJs", "--strict", "false", "--noEmit", "--noResolve", "--skipLibCheck",
		"--target", "es2020", "--lib", "es2020,dom,dom.iterable", "--types", ""}, files...)
	return exec.Command(tsc, args...).CombinedOutput()
}

func TestPageInTheBrowser(t *testing.T) {
	browsertest.Chromium(t)
	t.Parallel()
	script, err := os.ReadFile("testdata/page.js")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	fixture := func(name, page string) string {
		file := filepath.Join(dir, name)
		page = strings.Replace(page, "<head>", "<head><script>"+string(script)+"</script>", 1)
		if err := os.WriteFile(file, []byte(page), 0o600); err != nil {
			t.Fatal(err)
		}
		return file
	}
	folder, file := fixture("folder.html", folderPage(t)), fixture("file.html", filePage(t))
	for _, size := range []string{"390,844", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			browse(t, size, "file://"+folder)
			browse(t, size, "file://"+file+"?page=file")
		})
	}
}

// The Line view draws the on_fail paths testdata/page.js does not meet: a gate that
// sends its rejection on to a later step, and gates and on_fail steps
// around and inside a split.
func TestLineReturnPaths(t *testing.T) {
	browsertest.Chromium(t)
	t.Parallel()
	script, err := os.ReadFile("testdata/returns.js")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{"ahead", "lanes"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page, err := HTML(loadFixture(t, name+".toml"))
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, name+".html")
			page = bytes.Replace(page, []byte("<head>"), []byte("<head><script>"+string(script)+"</script>"), 1)
			if err := os.WriteFile(file, page, 0o600); err != nil {
				t.Fatal(err)
			}
			browse(t, "1440,1000", "file://"+file+"?page="+name)
		})
	}
}

// The Line view of a looprail with no inputs draws its first steps, and
// its last steps that nothing joins, as stacked lanes, each on one spur,
// with no rail above the first spur or below the last, as the live page
// does and testdata/splits.js checks.
func TestLineSplits(t *testing.T) {
	browsertest.Chromium(t)
	t.Parallel()
	script, err := os.ReadFile("testdata/splits.js")
	if err != nil {
		t.Fatal(err)
	}
	page, err := HTML(loadFixture(t, "forks.toml"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "forks.html")
	page = bytes.Replace(page, []byte("<head>"), []byte("<head><script>"+string(script)+"</script>"), 1)
	if err := os.WriteFile(file, page, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, size := range []string{"390,844", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			browse(t, size, "file://"+file)
		})
	}
}

func browse(t *testing.T, size, url string, opts ...browsertest.Option) {
	t.Helper()
	browseWithin(t, 20*time.Second, size, url, opts...)
}

func browseIn(t *testing.T, p *browsertest.Profile, size, url string) {
	t.Helper()
	p.Browse(t, 20*time.Second, size, url)
}

// browseWithin is browse with a virtual time budget of its own, for a page
// whose checks need longer. The deadline grows with the budget.
func browseWithin(t *testing.T, budget time.Duration, size, url string, opts ...browsertest.Option) {
	t.Helper()
	browsertest.Browse(t, budget, size, url, opts...)
}
