package render

import (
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
	"testing"
	"time"
)

func v2Folder(t *testing.T) string {
	t.Helper()
	page, err := V2.Folder(fixtures, fixtures, fixtureEntries(t))
	if err != nil {
		t.Fatal(err)
	}
	return string(page)
}

func v2File(t *testing.T) string {
	t.Helper()
	page, err := V2.HTML(loadFixture(t, "ship.toml"))
	if err != nil {
		t.Fatal(err)
	}
	return string(page)
}

var nodeOpen = regexp.MustCompile(`<g class="node [^"]*" transform="[^"]*" data-id="([^"]+)"[^>]*>`)

// v2Node is the box the V2 page draws for the step id, up to the end of
// its last line of text.
func v2Node(t *testing.T, page, id string) string {
	t.Helper()
	for _, m := range nodeOpen.FindAllStringSubmatchIndex(page, -1) {
		if page[m[2]:m[3]] != id {
			continue
		}
		end := strings.Index(page[m[0]:], "\n</g>")
		return page[m[0] : m[0]+end]
	}
	t.Fatalf("the page has no box for %s", id)
	return ""
}

// body is the page after its styles and scripts.
func body(page string) string { return page[strings.Index(page, "<body"):] }

func TestV2DrawsEachKindsShape(t *testing.T) {
	page := v2Folder(t)
	for _, c := range []struct {
		id, kind string
		want     []string
	}{
		{"ship~inputs", "inputs", []string{`data-w="72" data-h="96"`, `<rect class="box" width="72" height="96" rx="2"/>`, `class="door-panel"`, `<circle class="door-knob" cx="60" cy="67"`, `<rect class="door-step" x="-7" y="96" width="86"`}},
		{"ship~code", "agent", []string{`data-w="108" data-h="74"`, `<rect class="box" width="108" height="74" rx="2"/>`, `<path class="cap" d="M2 0H106Q108 0 108 2V20L0 10V2Q0 0 2 0z"/>`, `<circle class="white" cx="90" cy="54" r="10"/>`}},
		{"ship~join", "shell-gate", []string{`data-w="100" data-h="86"`, `<path class="box" d="M3 0H97Q100 0 100 3V52C100 72 74 78 50 86C26 78 0 72 0 52V3Q0 0 3 0z"/>`, `<g class="shield" transform="translate(-32,0)">`}},
		{"ship~review", "agent-gate", []string{`<rect class="box" width="132" height="63" rx="3"/>`, `<g class="shield" transform="translate(0,0)">`}},
		{"ship~approve", "human", []string{`data-w="132" data-h="48"`, `<rect class="box" width="132" height="48" rx="3"/>`}},
		{"ship~notify", "api", []string{`<rect class="box" width="132" height="63" rx="3"/>`}},
		{"ship~docs", "looprail", []string{`data-w="132" data-h="63"`, ` rx="4"/>`, `class="node k-looprail nest"`}},
		{"ship~docs.stale", "decision-model", []string{`<rect class="box" width="136" height="48" rx="3"/>`}},
		{"ship~docs.post", "mcp", []string{`<rect class="box" width="132" height="48" rx="3"/>`}},
		{"fanout~check", "shell-gate", []string{`data-w="100" data-h="86"`, `<use class="ic fic" href="#icon-foreach" x="66" y="41"`}},
	} {
		box := v2Node(t, page, c.id)
		if !strings.Contains(box, `data-kind="`+c.kind+`"`) {
			t.Errorf("%s is not drawn as a %s: %s", c.id, c.kind, box)
		}
		for _, w := range c.want {
			if !strings.Contains(box, w) {
				t.Errorf("the %s box %s has no %s:\n%s", c.kind, c.id, w, box)
			}
		}
	}
	if n := strings.Count(body(page), `<g class="shield"`); n != 3 {
		t.Errorf("the page draws %d gate badges, want one on each of the three gates", n)
	}
}

// An agent's name, kind and note, and a shield's name, push it wider than
// its shape's own size; the eye and the badge keep their room.
func TestV2ShapesGrowWithTheirText(t *testing.T) {
	agent := &gnode{Name: "a-much-longer-agent-name", Kind: "agent", Note: "when, for_each, max_loops 3", Card: &card{ForEach: "x"}}
	agent.shape()
	size(agent)
	if agent.BW <= agentW || agent.BH != agentNoteH || agent.TX != agentPadX {
		t.Errorf("the agent is %dx%d with its text at %d", agent.BW, agent.BH, agent.TX)
	}
	if agent.TX+textW(agent.Note, kindSize)+eyeW > agent.BW {
		t.Errorf("the agent's note runs into its eye")
	}
	gate := &gnode{Name: "integration-tests", Kind: "shell-gate", Card: &card{}}
	gate.shape()
	size(gate)
	if gate.BW != textW(gate.Name, nameSize)+nodePadX+badgeW || gate.BH != shieldH || !gate.Badge {
		t.Errorf("the shield is %dx%d", gate.BW, gate.BH)
	}
	if !strings.HasPrefix(gate.Shield(), "M3 0H"+strconv.Itoa(gate.BW-3)) {
		t.Errorf("the shield's outline %s is not as wide as its box", gate.Shield())
	}
}

// The edges meet each shape at mid height, whatever its size.
func TestV2EdgesMeetEachShapeAtMidHeight(t *testing.T) {
	f := loadFixture(t, "ship.toml")
	d := newDoc(f, V2)
	fl := d.Views[0].Flow
	byID := map[string]*gnode{}
	for _, n := range fl.Nodes {
		byID[n.ID] = n
	}
	for _, e := range fl.Edges {
		if e.Class != "needs" {
			continue
		}
		from := byID[e.From]
		var x, y int
		if _, err := fmt.Sscanf(e.D, "M %d %d", &x, &y); err != nil {
			t.Fatal(err)
		}
		if x != from.X+from.W || y != from.Y+from.H/2 {
			t.Errorf("the edge from %s (%s) leaves at %d,%d, not the middle of its right side %d,%d", from.Name, from.Kind, x, y, from.X+from.W, from.Y+from.H/2)
		}
	}
}

// The page carries what the Line view and the chooser read: each box's
// needs, on_fail and for_each, each card's brief and run, the title's
// lead, and a link to each looprail on the index.
func TestV2PageCarriesWhatTheLineAndTheChooserRead(t *testing.T) {
	page := v2Folder(t)
	for _, want := range []string{
		`data-id="ship~join"`, `data-needs="ship~lint ship~vet "`, `data-fail="ship~code" data-fail-label="on_fail x3"`,
		`data-id="fanout~check"`, `data-foreach`,
		`<section class="railhost"`, `<div class="lrpick" id="lrpick" hidden>`,
		`<a class="lrpick-open" href="#ship~line" role="button" aria-haspopup="dialog" title="Choose a looprail">ship</a>`,
		`<li><a class="wf" href="#ship~line">`, `<li><a class="wf" href="#docs~line">`, `<span class="wfrunby">Run by <code>ship</code></span>`,
		`<pre class="brieftext"># Code`, `<div class="runhead"><code class="inname">docs</code>`,
		`<button class="btn" data-mode="line">Line</button>`, `<button class="btn" data-mode="graph">Graph</button>`,
		`id="theme-toggle"`, `localStorage.getItem('looprail-theme')`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the V2 folder page has no %s", want)
		}
	}
	for _, gone := range []string{`data-mode="overview"`, `id="picker"`, `class="activity`} {
		if strings.Contains(page, gone) {
			t.Errorf("the V2 page still has %s", gone)
		}
	}
	file := body(v2File(t))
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
func TestV2PageLinksLand(t *testing.T) {
	for name, page := range map[string]string{"folder": v2Folder(t), "file": v2File(t)} {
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

// Every style and script in v2/ is on the page, in a known place, and a
// live one on the live page only.
func TestV2CarriesEveryAsset(t *testing.T) {
	static, live := v2File(t), v2Live(t)
	err := fs.WalkDir(v2Files, "v2", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || p == "v2/page.html.tmpl" {
			return err
		}
		name := path.Base(p)
		if isLive(name) {
			b, err := v2Files.ReadFile(p)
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
			if !slices.Contains(v2Styles, name) {
				t.Errorf("v2Styles leaves out %s", p)
			}
		case ".js":
			if !slices.Contains(v2Scripts, name) && name != "theme-head.js" {
				t.Errorf("v2Scripts leaves out %s", p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, page := range []string{static, live} {
		if !strings.Contains(page, v2.CSS) || !strings.Contains(page, v2.JS) || !strings.Contains(page, v2.ThemeJS) {
			t.Error("the page does not carry the V2 styles and scripts as they are")
		}
	}
}

// TestV2ScriptsParse type-checks nothing but finds a syntax error in any
// v2 script, with the TypeScript compiler nix develop provides.
func TestV2ScriptsParse(t *testing.T) {
	tsc, err := exec.LookPath("tsc")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("tsc not found; nix develop provides it")
		}
		t.Skip("tsc not found; run the test in nix develop")
	}
	files, err := filepath.Glob("v2/js/*.js")
	if err != nil {
		t.Fatal(err)
	}
	tests, err := filepath.Glob("testdata/v2*.js")
	if err != nil {
		t.Fatal(err)
	}
	files = append(files, tests...)
	args := append([]string{"--allowJs", "--noEmit", "--noResolve", "--skipLibCheck", "--target", "es2020", "--lib", "es2020,dom,dom.iterable", "--types", ""}, files...)
	out, err := exec.Command(tsc, args...).CombinedOutput()
	if err != nil {
		t.Fatalf("tsc: %v\n%s", err, out)
	}
}

func TestV2PageInTheBrowser(t *testing.T) {
	browser, err := exec.LookPath("chromium")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("chromium not found; nix develop provides it")
		}
		t.Skip("chromium not found; run the test in nix develop")
	}
	script, err := os.ReadFile("testdata/v2.js")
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
	folder, file := fixture("folder.html", v2Folder(t)), fixture("file.html", v2File(t))
	for _, size := range []string{"390,844", "1440,1000"} {
		t.Run(size, func(t *testing.T) {
			// The reload is a second browser on the same profile, not the
			// page navigating itself: a navigation under
			// --virtual-time-budget can hang Chromium on a loaded runner.
			profile := filepath.Join(dir, "profile-"+size)
			browse(t, browser, profile, size, "file://"+folder)
			browse(t, browser, profile, size, "file://"+folder+"?phase=reload")
			browse(t, browser, filepath.Join(dir, "profile-file-"+size), size, "file://"+file+"?page=file")
		})
	}
}

// browse opens url in a headless browser with its own profile and fails
// unless the page marks its body data-test="passed". The deadline only
// catches a browser that hangs: the page's own checks run within the
// virtual time budget, which a loaded machine, running every package's
// tests at once, can take well over that budget in wall time to spend.
func browse(t *testing.T, browser, profile, size, url string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	// As in TestResponsiveRunNavigation: --no-zygote lets Chromium start on
	// the CI runner, and nix develop's LD_LIBRARY_PATH points a system
	// Chromium at the wrong glibc. --disable-extensions keeps out the
	// extensions a machine's policy forces into every profile, whose
	// background pages can keep the browser busy past the timeout.
	args := []string{"--headless", "--no-sandbox", "--no-zygote", "--disable-gpu", "--disable-dev-shm-usage", "--no-proxy-server", "--disable-extensions",
		"--user-data-dir=" + profile, "--window-size=" + size, "--virtual-time-budget=20000", "--dump-dom", url}
	cmd := exec.CommandContext(ctx, browser, args...)
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool { return strings.HasPrefix(kv, "LD_LIBRARY_PATH=") })
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("browser: %v\n%s", err, out)
	}
	tag := regexp.MustCompile(`<body[^>]*>`).FindString(string(out))
	if strings.Contains(tag, `data-test="passed"`) {
		return
	}
	if m := regexp.MustCompile(`data-failure="([^"]*)"`).FindStringSubmatch(tag); m != nil {
		t.Fatalf("%s: %s", url, html.UnescapeString(m[1]))
	}
	t.Fatalf("%s: the browser did not finish the checks: %.2000s", url, out)
}
