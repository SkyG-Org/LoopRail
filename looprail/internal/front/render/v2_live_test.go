package render

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func v2Live(t *testing.T) string {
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

// The live V2 page draws no graph, marks every step with its path, and
// carries the run bar, the requests and both live assets.
func TestV2LivePage(t *testing.T) {
	page := v2Live(t)
	for _, want := range []string{
		`<ol class="stepdata" hidden>`, `data-path="code"`, `data-path="docs/stale"`,
		`<article class="card k-agent" id="step-code" data-path="code"`,
		`<div id="runbar" class="runbar" role="status" aria-live="polite">`,
		`<section id="requests" class="requests" aria-label="What the run asks" hidden></section>`,
		`<span class="path runwhere" hidden><span class="runlabel">run</span> <span class="rundir"></span></span>`,
		`<span class="runcheckpoint"></span>`, `<p class="runtitle" hidden></p>`,
		`Served by looprail run --web`, v2.LiveCSS, v2.LiveJS,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the live V2 page has no %.80s", want)
		}
	}
	for _, gone := range []string{`<svg class="flow"`, `<g class="node`, `class="stage"`, `class="side"`} {
		if strings.Contains(page, gone) {
			t.Errorf("the live V2 page still draws the graph: %s", gone)
		}
	}
	for _, re := range []*regexp.Regexp{stepTag, outlineTag, cardTag} {
		tags := re.FindAllString(body(page), -1)
		if len(tags) == 0 {
			t.Fatalf("the live V2 page has no %s", re)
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
		t.Errorf("the live V2 page does not show %s absolute", abs)
	}
}

func TestV2StaticPageIsNotLive(t *testing.T) {
	for name, page := range map[string]string{"file": v2File(t), "folder": v2Folder(t)} {
		for _, gone := range []string{v2.LiveJS, v2.LiveCSS, `id="runbar"`, `id="requests"`, "runwhere", "runtitle", "EventSource", "--web"} {
			if strings.Contains(page, gone) {
				t.Errorf("the static V2 %s page has %.80s", name, gone)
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
	for _, name := range []string{"v2-live-prelude.js", script} {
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

func TestV2LiveCore(t *testing.T) {
	liveScenario(t, "ship.toml", "v2-live-core.js")
}

// The run bar's Pause, Resume and Kill show only while the run goes and the
// server offers them, post their action, and the pill says pausing and
// paused, as testdata/v2-live-control.js checks.
func TestV2LiveControl(t *testing.T) {
	liveScenario(t, "ship.toml", "v2-live-control.js")
}
