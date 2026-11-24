package render

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/std"
)

func livePage(t *testing.T) string {
	t.Helper()
	page, err := Live()
	if err != nil {
		t.Fatal(err)
	}
	return string(page)
}

// The live page is drawn with no looprail: it carries the run bar, the
// requests, both live assets and the elements its scripts draw the
// looprail around, and draws no view of its own.
func TestLivePage(t *testing.T) {
	page := livePage(t)
	for _, want := range []string{
		`<div id="runbar" class="runbar" data-el="run-bar" role="status" aria-live="polite">`,
		`<section id="requests" class="requests" data-el="requests" aria-label="What the run asks" hidden></section>`,
		`<header class="top" data-el="header">`, `<section class="railhost" data-el="line"`, `<div class="build-version" data-el="version">`,
		`Served by looprail run --web`, pageAssets.LiveCSS, pageAssets.LiveJS,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the live page has no %.80s", want)
		}
	}
	for _, gone := range []string{`class="view"`, `class="stepdata"`, `<article class="card`, `class="setup"`, `class="title vtitle"`} {
		if strings.Contains(body(page), gone) {
			t.Errorf("the live page draws a looprail: %s", gone)
		}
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

// liveFile writes the live page with the design the runner sends for
// fixture, the text of the briefs it names, the prelude that fakes the
// server and then each of scripts from testdata, and answers its path.
func liveFile(t *testing.T, fixture string, scripts ...string) string {
	t.Helper()
	page, err := Live()
	if err != nil {
		t.Fatal(err)
	}
	design := std.Design(loadFixture(t, fixture), fixtures)
	briefs := map[string]string{}
	for _, s := range design.Steps {
		if s.Brief == "" {
			continue
		}
		b, err := os.ReadFile(s.Brief)
		if err != nil {
			t.Fatal(err)
		}
		briefs[s.Brief] = string(b)
	}
	d, err := json.Marshal(design)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(briefs)
	if err != nil {
		t.Fatal(err)
	}
	var head strings.Builder
	head.WriteString("<script>window.testDesign = " + string(d) + "; window.testBriefs = " + string(b) + ";</script>")
	for _, name := range append([]string{"live-prelude.js"}, scripts...) {
		b, err := os.ReadFile(filepath.Join("testdata", name))
		if err != nil {
			t.Fatal(err)
		}
		head.WriteString("<script>")
		head.Write(b)
		head.WriteString("</script>")
	}
	file := filepath.Join(t.TempDir(), "live.html")
	if err := os.WriteFile(file, []byte(strings.Replace(string(page), "<head>", "<head>"+head.String(), 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

// liveScenario draws the live page of fixture, as liveFile does, with
// testdata/script, and runs it in headless Chromium at a phone's size and
// a desktop's.
func liveScenario(t *testing.T, fixture, script string) {
	t.Helper()
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	file := liveFile(t, fixture, script)
	dir := filepath.Dir(file)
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

// Every element of the web inventory on the live page is found by its
// data-el, as testdata/live-elements.js checks.
func TestLiveElementsAreFoundByTheirName(t *testing.T) {
	liveScenario(t, "rows.toml", "live-elements.js")
}
