package render

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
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
		`id="theme-toggle"`, `localStorage.getItem('looprail-theme')`,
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

// Every style and script in assets/ is on the page, in a known place, and a
// live one on the live page only.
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
			if !slices.Contains(pageStyles, name) {
				t.Errorf("pageStyles leaves out %s", p)
			}
		case ".js":
			if !slices.Contains(pageScripts, name) && name != "theme-head.js" {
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
}

// TestPageScriptsTypeCheck type-checks the page's scripts with --checkJs, with
// the TypeScript compiler nix develop provides and the globals
// testdata/globals.d.ts declares. Each test script is checked as the
// browser loads it: on a page with every page script and, for a live one,
// the live prelude, but never with another test's script.
func TestPageScriptsTypeCheck(t *testing.T) {
	tsc := lookTSC(t)
	page, err := filepath.Glob("assets/js/*.js")
	if err != nil {
		t.Fatal(err)
	}
	page = append([]string{"testdata/globals.d.ts"}, page...)
	if out, err := typeCheck(tsc, page); err != nil {
		t.Fatalf("tsc on the page's scripts: %v\n%s", err, out)
	}
	for _, test := range pageTestScripts(t) {
		name := filepath.Base(test)
		if name == "live-prelude.js" {
			continue
		}
		files := slices.Clone(page)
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

// The type check fails a script that calls what LooprailKit does not have,
// which a check for syntax alone passes.
func TestPageScriptsTypeCheckCatchesAnUnknownCall(t *testing.T) {
	tsc := lookTSC(t)
	kit, err := os.ReadFile("assets/js/kit.js")
	if err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(t.TempDir(), "kit.js")
	if err := os.WriteFile(bad, append(kit, []byte("\nLooprailKit.nope();\n")...), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := typeCheck(tsc, []string{"testdata/globals.d.ts", bad})
	if err == nil {
		t.Fatal("tsc passed a script that calls LooprailKit.nope")
	}
	if !strings.Contains(string(out), "nope") {
		t.Errorf("tsc failed for another reason:\n%s", out)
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
// mode stays off: the scripts are plain JavaScript, so an implicit any is
// not an error, but a wrong property, call or argument is.
func typeCheck(tsc string, files []string) ([]byte, error) {
	args := append([]string{"--allowJs", "--checkJs", "--strict", "false", "--noEmit", "--noResolve", "--skipLibCheck",
		"--target", "es2020", "--lib", "es2020,dom,dom.iterable", "--types", ""}, files...)
	return exec.Command(tsc, args...).CombinedOutput()
}

func TestPageInTheBrowser(t *testing.T) {
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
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
			profile := filepath.Join(dir, "profile-"+size)
			browse(t, browser, profile, size, "file://"+folder)
			browse(t, browser, filepath.Join(dir, "profile-file-"+size), size, "file://"+file+"?page=file")
		})
	}
}

// The Line view draws the on_fail paths testdata/page.js does not meet: a gate that
// sends its rejection on to a later step, and gates and on_fail steps
// around and inside a split.
func TestLineReturnPaths(t *testing.T) {
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	script, err := os.ReadFile("testdata/returns.js")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, name := range []string{"ahead", "lanes"} {
		t.Run(name, func(t *testing.T) {
			page, err := HTML(loadFixture(t, name+".toml"))
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(dir, name+".html")
			page = bytes.Replace(page, []byte("<head>"), []byte("<head><script>"+string(script)+"</script>"), 1)
			if err := os.WriteFile(file, page, 0o600); err != nil {
				t.Fatal(err)
			}
			browse(t, browser, filepath.Join(dir, "profile-"+name), "1440,1000", "file://"+file+"?page="+name)
		})
	}
}

// browse opens url in a headless browser with its own profile and fails
// unless the page marks its body data-test="passed". The deadline only
// catches a browser that hangs: the page's own checks run within the
// virtual time budget, which a loaded machine, running every package's
// tests at once, can take well over that budget in wall time to spend. A
// browser that prints the whole page and then hangs on exit is stopped and
// judged by its page, as awaitDump says. flags go to the browser as well.
func browse(t *testing.T, browser, profile, size, url string, flags ...string) {
	t.Helper()
	browseWithin(t, 20*time.Second, browser, profile, size, url, flags...)
}

// browseWithin is browse with a virtual time budget of its own, for a page
// whose checks need longer. The deadline grows with the budget.
func browseWithin(t *testing.T, budget time.Duration, browser, profile, size, url string, flags ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), budget*9/2)
	defer cancel()
	// As in TestResponsiveRunNavigation: --no-zygote lets Chromium start on
	// the CI runner, and nix develop's LD_LIBRARY_PATH points a system
	// Chromium at the wrong glibc. --disable-extensions keeps out the
	// extensions a machine's policy forces into every profile, whose
	// background pages can keep the browser busy past the timeout.
	args := []string{"--headless", "--no-sandbox", "--no-zygote", "--disable-gpu", "--disable-dev-shm-usage", "--no-proxy-server", "--disable-extensions",
		"--user-data-dir=" + profile, "--window-size=" + size, "--virtual-time-budget=" + strconv.FormatInt(budget.Milliseconds(), 10)}
	args = append(append(args, flags...), "--dump-dom", url)
	cmd := exec.Command(browser, args...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "LD_LIBRARY_PATH=") })
	// Its own process group, so stopping the browser stops its helpers too.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = 2 * time.Second
	var stdout, stderr syncBuffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("browser: %v", err)
	}
	stopped, err := awaitDump(ctx, cmd, &stdout)
	out := stdout.String()
	if err != nil && !stopped {
		t.Fatalf("browser: %v\n%s%s", err, stderr.String(), out)
	}
	if stopped {
		t.Log("the browser printed the page but did not exit; it was stopped")
	}
	tag := regexp.MustCompile(`<body[^>]*>`).FindString(out)
	if strings.Contains(tag, `data-test="passed"`) {
		return
	}
	if m := regexp.MustCompile(`data-failure="([^"]*)"`).FindStringSubmatch(tag); m != nil {
		t.Fatalf("%s: %s", url, html.UnescapeString(m[1]))
	}
	t.Fatalf("%s: the browser did not finish the checks: %.2000s", url, out)
}

// awaitDump waits for the browser to exit or ctx to end. Headless Chromium
// can hang on shutdown after it has printed the whole page, so once the
// dump ends with </html> the browser gets a moment to exit, then SIGTERM,
// then SIGKILL. stopped says the
// browser was stopped after a full dump, when its exit status means nothing.
func awaitDump(ctx context.Context, cmd *exec.Cmd, stdout *syncBuffer) (stopped bool, err error) {
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	group := -cmd.Process.Pid
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	var since time.Time
	signal := syscall.SIGTERM
	for {
		select {
		case err := <-done:
			return stopped, err
		case <-ctx.Done():
			_ = syscall.Kill(group, syscall.SIGKILL)
			<-done
			return false, fmt.Errorf("no full page within the time limit: %w", ctx.Err())
		case <-tick.C:
			if !strings.HasSuffix(strings.TrimSpace(stdout.String()), "</html>") {
				continue
			}
			if since.IsZero() {
				since = time.Now()
			}
			if time.Since(since) < 3*time.Second {
				continue
			}
			_ = syscall.Kill(group, signal)
			stopped, since, signal = true, time.Now(), syscall.SIGKILL
		}
	}
}

// syncBuffer is a bytes.Buffer the browser's output can be written to while
// awaitDump reads it.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}
