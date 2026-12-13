package render

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/design"
	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

func livePage(t *testing.T) string {
	t.Helper()
	page, err := Live("")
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
		`<header class="top blend c-slots c-inputs c-now" data-el="header">`, `<section class="railhost" data-el="line"`, `<div class="build-version" data-el="version">`,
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

// The live page run --web serves beside the Simple page draws the
// selector of the views, Simple, Expert and Setup, once, before the theme
// toggle, as the views part, right after the run's Ask Operator control,
// and draws both, its inputs and its status bar from the Simple page's
// changes, at view. The live page served by no server draws the selector
// without Simple, with addresses of its own views, and none of the parts.
func TestLiveServedPageSwitchesToTheSimplePage(t *testing.T) {
	page := body(livePage(t))
	for _, gone := range []string{`data-to="simple"`, `data-view="view"`, `data-part=`, `data-el="status-bar"`, `data-to="state"`} {
		if strings.Contains(page, gone) {
			t.Errorf("the live page served by no server has %s", gone)
		}
	}
	if !strings.Contains(page, `<a href="#overview~line" data-to="expert"`) || !strings.Contains(page, `<a href="#overview~setup" data-to="setup"`) {
		t.Error("the live page served by no server has no selector of its own views")
	}
	b, err := LiveServed("")
	if err != nil {
		t.Fatal(err)
	}
	served := string(b)
	const sw = `<div class="viewswrap" data-part="views"><nav class="pageswitch" data-el="view-selector" aria-label="Views of the run" data-view="overview">` +
		`<a href="simple" data-to="simple" title="The Simple page of this run">Simple</a>` +
		`<a href="expert#overview~line" data-to="expert" title="The Expert page of this run, at the Line of its steps">Expert</a>` +
		`<a href="expert#overview~setup" data-to="setup" title="The agents, decision models and limits the looprail runs with">Setup</a></nav></div>`
	if n := strings.Count(served, `data-el="view-selector"`); n != 1 || !strings.Contains(served, sw) {
		t.Fatalf("the served Expert page has %d selectors, or not %s", n, sw)
	}
	if strings.Index(served, sw) > strings.Index(served, `id="theme-toggle"`) {
		t.Error("the selector comes after the theme toggle")
	}
	for _, want := range []string{` data-view="view">`, `<div class="opwrap" data-part="op"></div>` + "\n" + sw, `<span data-part="inputs"></span>`, `<div data-part="now"></div>`, `data-el="status-bar"`} {
		if !strings.Contains(served, want) {
			t.Errorf("the served Expert page has no %s", want)
		}
	}
	if strings.Contains(served, `class="modes`) || strings.Contains(served, ">Line<") {
		t.Error("the served Expert page still has a nav of modes, or an entry named Line")
	}
}

func TestStaticPageIsNotLive(t *testing.T) {
	for name, page := range map[string]string{"file": filePage(t), "folder": folderPage(t)} {
		for _, gone := range []string{pageAssets.LiveJS, pageAssets.LiveCSS, `id="runbar"`, `id="requests"`, "runchips", "runtitle", "EventSource", "--web", `data-to="simple"`, `data-part=`} {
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
	page, err := Live("")
	if err != nil {
		t.Fatal(err)
	}
	return livePageFile(t, page, fixture, scripts...)
}

// servedFile is liveFile for the Expert page run --web serves, whose
// header draws its parts, the selector of the views among them, from the
// Simple page's changes, which a script sends with sendParts.
func servedFile(t *testing.T, fixture string, scripts ...string) string {
	t.Helper()
	page, err := LiveServed("")
	if err != nil {
		t.Fatal(err)
	}
	return livePageFile(t, page, fixture, scripts...)
}

// livePageFile writes page, a live page, as liveFile does.
func livePageFile(t *testing.T, page []byte, fixture string, scripts ...string) string {
	t.Helper()
	ds := design.Of(loadFixture(t, fixture), fixtures)
	briefs := map[string]string{}
	for _, s := range ds.Steps {
		if s.Brief == "" {
			continue
		}
		b, err := os.ReadFile(s.Brief)
		if err != nil {
			t.Fatal(err)
		}
		briefs[s.Brief] = string(b)
	}
	d, err := json.Marshal(ds)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(briefs)
	if err != nil {
		t.Fatal(err)
	}
	// testViews is the views part of a run that keeps state, as the
	// Simple page's changes draw it, with 987654 for its count of changes.
	views, err := ViewSelector(Selector{Simple: "simple", Expert: "expert", View: overviewID, Label: runViews, State: true, Changes: 987654, Here: "simple"})
	if err != nil {
		t.Fatal(err)
	}
	v, err := json.Marshal(string(views))
	if err != nil {
		t.Fatal(err)
	}
	var head strings.Builder
	head.WriteString("<script>window.testDesign = " + string(d) + "; window.testBriefs = " + string(b) + "; window.testViews = " + string(v) + ";</script>")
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
// a desktop's side by side, or at sizes.
func liveScenario(t *testing.T, fixture, script string, sizes ...string) {
	t.Helper()
	if len(sizes) == 0 {
		liveScenarioWith(t, fixture, script)
		return
	}
	browsertest.Chromium(t)
	file := liveFile(t, fixture, script)
	for _, size := range sizes {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			browse(t, size, "file://"+file)
		})
	}
}

func browserTest(t *testing.T) {
	t.Helper()
	browsertest.Chromium(t)
	t.Parallel()
}

func TestLiveCore(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-core.js")
}

// The header of a busy run: the meters, saturated first and the idle
// dimmed, with what a screen reader hears; the stat groups; the identity
// line with its short run id, its path chips that show their relative
// path in a tip under the chip and copy the absolute one, falling back
// when the clipboard refuses,
// and its description that opens; the bar's edge cases and every state of
// the run, at a phone's width, about 900px and a desktop's, in both
// themes, as testdata/live-header.js checks.
func TestLiveHeader(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-header.js", "390,844", "900,900", "1400,1000")
}

// The end of a run takes over the header: each end with its word, its
// icon and its colour, legible in both themes, its words, counts and the
// command to continue it, and no overflow, at 320px, about 900px and
// 1600px wide; with no entrance on a page opened once the run was over,
// nothing that animates under reduced motion, and no end for a run
// looprail stopped following, as testdata/live-end.js checks.
func TestLiveEnd(t *testing.T) {
	browserTest(t)
	file := liveFile(t, "ship.toml", "live-end.js")
	for _, c := range []struct {
		name, size, query string
		opts              []browsertest.Option
	}{
		{"320", "320,568", "", nil}, {"900", "900,900", "", nil}, {"1600", "1600,1000", "", nil},
		{"opened", "1400,1000", "?opened", nil}, {"left", "1400,1000", "?left", nil},
		{"still", "1400,1000", "?still", []browsertest.Option{browsertest.ReducedMotion}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			browse(t, c.size, "file://"+file+c.query, c.opts...)
		})
	}
}

// The run bar's Pause, Resume and Kill show only while the run goes and the
// server offers them, post their action, and the pill says pausing and
// paused, as testdata/live-control.js checks.
func TestLiveControl(t *testing.T) {
	browserTest(t)
	liveScenario(t, "ship.toml", "live-control.js")
}

// The Expert page run --web serves shows Pause and Stop… in its status bar
// while the view stream has delivered no Now strip, and its page switch
// carries the open sections, as testdata/live-served.js checks.
func TestLiveServedStatusBarHoldsTheControls(t *testing.T) {
	browserTest(t)
	liveServedScenario(t, "live-served.js")
}

// The Expert page run --web serves shows the Simple page's Ask Operator
// control, which the Simple page's changes bring as the header's op part,
// between its views and the page switch, as the Simple page shows it; its
// badge counts the new updates; Ask Operator opens the Ask Operator view,
// where it reads Close Operator, which returns to the view it was opened
// from, and the page switch leads out of the view to either page,
// as testdata/live-opctl.js checks.
func TestLiveServedAskOperatorIsTheSimplePagesControl(t *testing.T) {
	browserTest(t)
	liveServedScenario(t, "live-opctl.js")
}

// liveServedScenario draws the Expert page run --web serves for ship.toml,
// as liveFile does, with testdata/script, at a phone's size and a
// desktop's.
func liveServedScenario(t *testing.T, script string) {
	t.Helper()
	page, err := LiveServed("")
	if err != nil {
		t.Fatal(err)
	}
	file := livePageFile(t, page, "ship.toml", script)
	for _, size := range []string{"390,844", "1400,1000"} {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			browse(t, size, "file://"+file)
		})
	}
}

// On the Expert page run --web serves, the header's +N chip opens every
// input of the run in a modal of its own, and over an open modal too: the
// header's row of inputs stays pressable above the scrim, and Esc closes
// the inputs modal alone, as testdata/live-inputs.js checks.
func TestLiveServedInputsChipOpensEveryInput(t *testing.T) {
	browserTest(t)
	page, err := LiveServed("")
	if err != nil {
		t.Fatal(err)
	}
	file := livePageFile(t, page, "ship.toml", "live-inputs.js")
	for _, size := range []string{"390,844", "1400,1000"} {
		t.Run(size, func(t *testing.T) {
			t.Parallel()
			browse(t, size, "file://"+file)
		})
	}
}

// Every element of the web inventory on the live page is found by its
// data-el, as testdata/live-elements.js checks.
func TestLiveElementsAreFoundByTheirName(t *testing.T) {
	browserTest(t)
	liveScenario(t, "rows.toml", "live-elements.js")
}

// What the run produced shows once it is over, and not while it goes: the
// run bar's Outputs (n) button and the Outputs modal, a row per output
// with its value whole and Copy, and Copy all. The modal opens by itself
// when the page sees the run end, at most once and only once no other
// modal is open; a page opened on a run already over, ?phase=over, shows
// the button only, and a run that starts and ends with no paint between,
// ?phase=quick, still opens the modal by itself, as
// testdata/live-outputs.js checks at a phone's size and a desktop's.
func TestLiveOutputs(t *testing.T) {
	browserTest(t)
	file := liveFile(t, "ship.toml", "live-outputs.js")
	for _, size := range []string{"390,844", "1440,1000"} {
		for _, phase := range []string{"", "?phase=over", "?phase=quick"} {
			t.Run(size+phase, func(t *testing.T) {
				t.Parallel()
				browse(t, size, "file://"+file+phase)
			})
		}
	}
}
