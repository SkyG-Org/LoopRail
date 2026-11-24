package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

func TestLivePageShowsAbsolutePaths(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"child.toml":  "[metadata]\nspec_version = \"0.1.0\"\nname = \"child\"\n[[step.s]]\nkind = \"shell\"\ndescription = \"Runs s.\"\nrun = [\"true\"]\n",
		"parent.toml": "[metadata]\nspec_version = \"0.1.0\"\nname = \"parent\"\n[[step.c]]\nkind = \"looprail\"\ndescription = \"Runs the child.\"\nlooprail = \"child.toml\"\n",
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := spec.Load(filepath.Join(dir, "parent.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := f.LoadRuns(dir); err != nil {
		t.Fatal(err)
	}
	child := `<span class="path">` + filepath.Join(dir, "child.toml") + `</span>`
	static, err := HTML(f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(static), child) {
		t.Errorf("the rendered page shows the looprail step's path absolute")
	}
	live, err := Live(f, dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{child, `<span class="path">` + filepath.Join(dir, "parent.toml") + `</span>`} {
		if !strings.Contains(string(live), want) {
			t.Errorf("the live page has no %s", want)
		}
	}
}

func livePage(t *testing.T) string {
	t.Helper()
	page, err := Live(loadFixture(t, "ship.toml"), fixtures)
	if err != nil {
		t.Fatal(err)
	}
	return string(page)
}

var (
	stepTag    = regexp.MustCompile(`<li data-id="[^"]+" data-name="[^"]*" data-kind="[^"]+"[^>]*>`)
	outlineTag = regexp.MustCompile(`<li (?:class="group" )?data-id="[^"]+"[^>]*>`)
	cardTag    = regexp.MustCompile(`<article class="card [^"]*"[^>]*>`)
)

// The live page draws no graph, marks every step with its path, and
// carries the run bar, the requests and both live assets.
func TestLivePage(t *testing.T) {
	page := livePage(t)
	for _, want := range []string{
		`<ol class="stepdata" hidden>`, `data-path="code"`, `data-path="docs/stale"`,
		`<article class="card k-agent" id="step-code" data-path="code"`,
		`<div id="runbar" class="runbar" role="status" aria-live="polite">`,
		`<section id="requests" class="requests" aria-label="What the run asks" hidden></section>`,
		`<span class="path runwhere" hidden><span class="runlabel">run</span> <span class="rundir"></span></span>`,
		`<span class="runcheckpoint"></span>`, `<p class="runtitle" hidden></p>`,
		`Served by looprail run --web`, pageAssets.LiveCSS, pageAssets.LiveJS,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the live page has no %.80s", want)
		}
	}
	for _, gone := range []string{`<svg class="flow"`, `<g class="node`, `class="stage"`, `class="side"`} {
		if strings.Contains(page, gone) {
			t.Errorf("the live page still draws the graph: %s", gone)
		}
	}
	for _, re := range []*regexp.Regexp{stepTag, outlineTag, cardTag} {
		tags := re.FindAllString(body(page), -1)
		if len(tags) == 0 {
			t.Fatalf("the live page has no %s", re)
		}
		for _, tag := range tags {
			inputs := strings.Contains(tag, "k-inputs") || strings.Contains(tag, `data-kind="inputs"`) || strings.Contains(tag, `data-text="inputs derived limits `)
			if !inputs && !strings.Contains(tag, ` data-path="`) {
				t.Errorf("a step has no path: %s", tag)
			}
		}
	}
	abs, err := filepath.Abs(filepath.Join(fixtures, "ship.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(page, `<span class="path">`+abs+`</span>`) {
		t.Errorf("the live page does not show %s absolute", abs)
	}
}

func TestStaticPageIsNotLive(t *testing.T) {
	for name, page := range map[string]string{"file": filePage(t), "folder": folderPage(t)} {
		for _, gone := range []string{pageAssets.LiveJS, pageAssets.LiveCSS, `id="runbar"`, `id="requests"`, "runwhere", "runtitle", "EventSource", "--web"} {
			if strings.Contains(page, gone) {
				t.Errorf("the static %s page has %.80s", name, gone)
			}
		}
	}
}

// liveScenario renders fixture with Live, injects the prelude that fakes
// the server and then testdata/script, and runs it in headless Chromium at
// a phone's size and a desktop's.
func liveScenario(t *testing.T, fixture, script string) {
	t.Helper()
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	page, err := Live(loadFixture(t, fixture), fixtures)
	if err != nil {
		t.Fatal(err)
	}
	var scripts strings.Builder
	for _, name := range []string{"live-prelude.js", script} {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		scripts.WriteString("<script>")
		scripts.Write(b)
		scripts.WriteString("</script>")
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "live.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+scripts.String(), 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, size := range []string{"390,844", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			browse(t, browser, filepath.Join(dir, "profile-"+size), size, "file://"+file)
		})
	}
}

func TestLiveCore(t *testing.T) {
	liveScenario(t, "ship.toml", "live-core.js")
}

// The run bar's Pause, Resume and Kill show only while the run goes and the
// server offers them, post their action, and the pill says pausing and
// paused, as testdata/live-control.js checks.
func TestLiveControl(t *testing.T) {
	liveScenario(t, "ship.toml", "live-control.js")
}
