package render

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
	"github.com/SkyG-Org/Looprail/looprail/internal/spec"
)

// The landing page, site/index.html, carries render's look, so its tests
// live here, beside the files it copies. The site package serves it as
// index.html, beside the docs as docs/index.html, the guide as
// guide/index.html, install.sh and the schema; the downloads are the GitHub
// release's.
const siteRoot = "../../../.."

func sitePage(t *testing.T) string {
	t.Helper()
	return siteFile(t, "index.html")
}

func siteFile(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(siteRoot, "site", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// staticPages are the pages the site serves as they are but for the version:
// the docs, served as docs/index.html, and the guide as looprail-gen -pages
// once wrote it, frozen and served as guide/index.html.
var staticPages = []string{"docs.html", "guide.html"}

// versionMarker is what looprail-site.nix replaces with the version in each
// of staticPages.
const versionMarker = "@@LOOPRAIL_VERSION@@"

// guidePage is the frozen guide.
func guidePage(t *testing.T) string {
	t.Helper()
	return siteFile(t, "guide.html")
}

func assetText(t *testing.T, name string) string {
	t.Helper()
	b, err := assetFiles.ReadFile("assets/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

var (
	rootBlock     = regexp.MustCompile(`(?s):root \{(.*?)\}`)
	customProp    = regexp.MustCompile(`(--[\w-]+):\s*([^;]+);`)
	keyframes     = regexp.MustCompile(`@keyframes ([\w-]+) (\{(?:[^{}]|\{[^{}]*\})*\})`)
	iconSymbol    = regexp.MustCompile(`<symbol id="icon-[^"]+"[^>]*>.*?</symbol>`)
	iconLink      = regexp.MustCompile(`<link rel="icon" href="data:image/svg\+xml;base64,([^"]+)">`)
	hrefAttr      = regexp.MustCompile(`\shref="([^"]*)"`)
	inlineScripts = regexp.MustCompile(`(?s)<script>\n(.*?)\n</script>`)
	whitespace    = regexp.MustCompile(`\s+`)
	scriptText    = regexp.MustCompile(`(?s)<script>.*?</script>`)
)

// withoutScripts is the page with its scripts' text left out, so a link a
// script builds is not taken for one in the markup.
func withoutScripts(page string) string {
	return scriptText.ReplaceAllString(page, "<script></script>")
}

func squash(s string) string { return whitespace.ReplaceAllString(strings.TrimSpace(s), " ") }

// siteKit are the compiled scripts of ../ts/common/ the site carries, in
// the order it carries them: kit.js draws its shapes, with the esc of
// escape.js.
var siteKit = []string{"gen/common/escape.js", "gen/common/kit.js"}

// The page carries theme.css, the compiled theme-head.js and theme.js of
// ../ts/expert/theme/, and siteKit, as they are, and every custom property,
// keyframes and icon it shares with assets/ is the same as there, so its
// look cannot drift from render's.
func TestSiteCarriesTheRenderLook(t *testing.T) {
	page := sitePage(t)
	for _, name := range append([]string{"css/theme.css", "gen/expert/theme/theme-head.js", "gen/expert/theme/theme.js"}, siteKit...) {
		if !strings.Contains(page, strings.TrimRight(assetText(t, name), "\n")) {
			t.Errorf("the page does not carry assets/%s as it is", name)
		}
	}
	props, frames := map[string]string{}, map[string]string{}
	for _, name := range append(slices.Clone(pageStyles), "live.css", "live-line.css") {
		css := assetText(t, "css/"+name)
		for _, block := range rootBlock.FindAllStringSubmatch(css, -1) {
			for _, m := range customProp.FindAllStringSubmatch(block[1], -1) {
				props[m[1]] = squash(m[2])
			}
		}
		for _, m := range keyframes.FindAllStringSubmatch(css, -1) {
			frames[m[1]] = squash(m[2])
		}
	}
	shared := 0
	for _, block := range rootBlock.FindAllStringSubmatch(page, -1) {
		for _, m := range customProp.FindAllStringSubmatch(block[1], -1) {
			if want, ok := props[m[1]]; ok {
				shared++
				if squash(m[2]) != want {
					t.Errorf("the page sets %s to %s, render to %s", m[1], squash(m[2]), want)
				}
			}
		}
	}
	for _, m := range keyframes.FindAllStringSubmatch(page, -1) {
		if want, ok := frames[m[1]]; ok {
			shared++
			if squash(m[2]) != want {
				t.Errorf("the page's @keyframes %s is %s, render's %s", m[1], squash(m[2]), want)
			}
		}
	}
	for _, name := range []string{"drift", "rl-pulse", "live-pulse", "rail-r", "rail-flash"} {
		if !strings.Contains(page, "@keyframes "+name+" ") {
			t.Errorf("the page does not reuse @keyframes %s", name)
		}
	}
	if shared == 0 {
		t.Error("the page shares no custom property or keyframes with render")
	}
	tmpl := assetText(t, "page.html.tmpl")
	for _, icon := range iconSymbol.FindAllString(page, -1) {
		if !strings.Contains(tmpl, icon) {
			t.Errorf("the page's icon is not render's: %s", icon)
		}
	}
	m := iconLink.FindStringSubmatch(page)
	if m == nil {
		t.Fatal("the page has no data: favicon")
	}
	icon, err := base64.StdEncoding.DecodeString(m[1])
	if err != nil {
		t.Fatal(err)
	}
	favicon, err := os.ReadFile("assets/favicon.svg")
	if err != nil {
		t.Fatal(err)
	}
	if string(icon) != string(favicon) {
		t.Error("the page's favicon is not assets/favicon.svg")
	}
}

// The change looprail the page prints loads, with the briefs it names.
func TestSiteLooprailLoads(t *testing.T) {
	page := sitePage(t)
	start := strings.Index(page, `<pre><span data-n="1">`)
	if start < 0 {
		t.Fatal("the page prints no looprail")
	}
	end := strings.Index(page[start:], "</pre>")
	text := html.UnescapeString(regexp.MustCompile(`<[^>]+>`).ReplaceAllString(page[start:start+end], ""))
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "briefs"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"code.md", "review.md"} {
		if err := os.WriteFile(filepath.Join(dir, "briefs", name), []byte("Do the work.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "change.toml")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := spec.Load(file)
	if err != nil {
		t.Fatalf("the page's looprail does not load: %v\n%s", err, text)
	}
	if f.Name != "change" {
		t.Errorf("the page's looprail is %q", f.Name)
	}
}

// The GitHub release the page and install.sh download from, and the page
// that lists every release.
const (
	releaseDownloads = "https://github.com/SkyG-Org/LoopRail/releases/latest/download/"
	releasesPage     = "https://github.com/SkyG-Org/LoopRail/releases"
)

// ids are the ids of page's elements.
func ids(page string) map[string]bool {
	found := map[string]bool{}
	for _, m := range idAttr.FindAllStringSubmatch(page, -1) {
		found[m[1]] = true
	}
	return found
}

// Every link stays on the site, a section of the page, a part of the docs
// or of the guide that is there or install.sh, or goes to this repository's
// releases page or a file of its latest release.
func TestSiteLinksLand(t *testing.T) {
	page := withoutScripts(sitePage(t))
	own := map[string]bool{}
	for _, m := range idAttr.FindAllStringSubmatch(body(page), -1) {
		if own[m[1]] {
			t.Errorf("the id %s is used twice", m[1])
		}
		own[m[1]] = true
	}
	docs, guide := ids(siteFile(t, "docs.html")), ids(guidePage(t))
	for _, m := range hrefAttr.FindAllStringSubmatch(body(page), -1) {
		href := m[1]
		file, download := strings.CutPrefix(href, releaseDownloads)
		switch {
		case strings.HasPrefix(href, "#"):
			if !own[href[1:]] {
				t.Errorf("the link %s lands nowhere", href)
			}
		case strings.HasPrefix(href, "docs/#"):
			if !docs[strings.TrimPrefix(href, "docs/#")] {
				t.Errorf("the link %s lands nowhere in the docs", href)
			}
		case strings.HasPrefix(href, "guide/#"):
			if !guide[strings.TrimPrefix(href, "guide/#")] {
				t.Errorf("the link %s lands nowhere in the guide", href)
			}
		case href == "./", href == "docs/", href == "guide/", href == "install.sh", href == releasesPage:
		case download && file != "" && !strings.ContainsAny(file, "/?#"):
		default:
			t.Errorf("the link %s leaves the site", href)
		}
	}
}

// releaseFiles are the files of a release: a binary for each release target
// and SHA256SUMS.
func releaseFiles(t *testing.T) map[string]bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(siteRoot, "nix/packages/release-targets.json"))
	if err != nil {
		t.Fatal(err)
	}
	var targets []struct{ OS, Arch string }
	if err := json.Unmarshal(b, &targets); err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{"SHA256SUMS": true}
	for _, target := range targets {
		files["looprail-"+target.OS+"-"+target.Arch] = true
	}
	return files
}

// The downloads are the release targets and their checksums, in the latest
// GitHub release.
func TestSiteDownloadsAreTheReleaseTargets(t *testing.T) {
	want := map[string]bool{}
	for file := range releaseFiles(t) {
		want[releaseDownloads+file] = true
	}
	got := map[string]bool{}
	for _, m := range hrefAttr.FindAllStringSubmatch(withoutScripts(sitePage(t)), -1) {
		if strings.HasPrefix(m[1], releaseDownloads) {
			got[m[1]] = true
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("the page links %v, the release has %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(want)))
	}
}

// Each of staticPages holds the version marker once, for looprail-site.nix
// to replace. The landing page, which the build copies as it is, holds none.
func TestSiteStaticPagesHoldTheVersionMarkerOnce(t *testing.T) {
	for _, name := range staticPages {
		if n := strings.Count(siteFile(t, name), versionMarker); n != 1 {
			t.Errorf("site/%s holds %s %d times, not once", name, versionMarker, n)
		}
	}
	if strings.Contains(sitePage(t), versionMarker) {
		t.Errorf("site/index.html holds %s, which the build does not replace there", versionMarker)
	}
}

// offSite is a src or an href to another site.
var offSite = regexp.MustCompile(`\s(?:src|href)="((?:https?:)?//[^"]*)"`)

// guideLinksOut are the pages of other sites the frozen guide links to, to
// set a harness up. They are links, never loaded.
var guideLinksOut = []string{
	"https://github.com/agentclientprotocol/claude-agent-acp",
	"https://github.com/agentclientprotocol/codex-acp",
	"https://docs.x.ai/build/cli/headless-scripting#acp",
	"https://docs.x.ai/build/cli/headless-scripting",
	"https://goose-docs.ai/",
	"https://goose-docs.ai/docs/guides/sessions/smart-context-management",
	"https://www.npmjs.com/package/command-code",
	"https://code.claude.com/docs/en/env-vars",
	"https://developers.openai.com/codex/config-reference",
}

// staticPages load nothing from another site, and link to one only where the
// landing page does: this repository's releases page and the files of its
// latest release. The guide may also link to guideLinksOut.
func TestSiteStaticPagesStayOnTheSite(t *testing.T) {
	files := releaseFiles(t)
	for _, name := range staticPages {
		for _, m := range offSite.FindAllStringSubmatch(siteFile(t, name), -1) {
			file, download := strings.CutPrefix(m[1], releaseDownloads)
			guideLink := name == "guide.html" && strings.HasPrefix(m[0], " href=") && slices.Contains(guideLinksOut, m[1])
			if m[1] != releasesPage && !(download && files[file]) && !guideLink {
				t.Errorf("site/%s leaves the site: %s", name, m[0])
			}
		}
	}
}

// docsCheck is injected into the head of site/docs.html by
// TestSiteDocsInTheBrowser. Once the page has loaded it opens the cheat
// sheet, then passes when the page threw and logged no error, the sheet
// shows, and the page fetched nothing from another site. A ResizeObserver
// that deferred a notification to the next frame is reported as an error
// event but logged to no console, so it is no error here.
const docsCheck = `(function () {
  var errors = [];
  window.addEventListener('error', function (e) {
    if (!/^ResizeObserver loop/.test(e.message)) errors.push(String(e.message || e));
  });
  window.addEventListener('unhandledrejection', function (e) { errors.push('unhandled rejection: ' + String(e.reason)); });
  var logError = console.error;
  console.error = function () { errors.push(Array.prototype.join.call(arguments, ' ')); return logError.apply(console, arguments); };
  window.addEventListener('load', function () {
    setTimeout(function () {
      location.hash = '#sheet';
      setTimeout(function () {
        var off = performance.getEntriesByType('resource').map(function (r) { return r.name; }).filter(function (n) { return n.indexOf(location.origin + '/') !== 0 && n.indexOf('data:') !== 0; });
        if (off.length) errors.push('fetched from another site: ' + off.join(', '));
        if (document.getElementById('sheet').hidden) errors.push('#sheet does not show the cheat sheet');
        if (errors.length) document.body.dataset.failure = errors.join('; ');
        else document.body.dataset.test = 'passed';
      }, 2000);
    }, 2000);
  });
})();`

// The docs page works in headless Chromium, served over HTTP with nothing
// else on the server, at a desktop's and a phone's width, light and dark,
// and with reduced motion: it throws and logs no error and fetches nothing
// from another site, as docsCheck checks.
func TestSiteDocsInTheBrowser(t *testing.T) {
	browserTest(t)
	dir := t.TempDir()
	page := strings.Replace(siteFile(t, "docs.html"), "<head>", "<head><script>"+docsCheck+"</script>", 1)
	frame := strings.Replace(siteFrame, "index.html?phone", "docs.html", 1)
	for name, text := range map[string]string{"docs.html": page, "frame.html": frame} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(server.Close)
	cases := []struct {
		name, size, path string
		opts             []browsertest.Option
	}{
		{"1280-light", "1280,900", "docs.html", nil},
		{"1280-dark", "1280,900", "docs.html", []browsertest.Option{browsertest.Dark}},
		{"1280-reduced-motion", "1280,900", "docs.html", []browsertest.Option{browsertest.ReducedMotion}},
		{"375-light", "500,800", "frame.html", nil},
		{"375-dark", "500,800", "frame.html", []browsertest.Option{browsertest.Dark}},
		{"375-reduced-motion", "500,800", "frame.html", []browsertest.Option{browsertest.ReducedMotion}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			browse(t, c.size, server.URL+"/"+c.path, c.opts...)
		})
	}
}

// install.sh downloads from the release the page's downloads are in.
func TestSiteInstallScriptDownloadsFromTheRelease(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(siteRoot, "nix/packages/install.sh"))
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^\s*base=(\S+)$`).FindSubmatch(b)
	if m == nil {
		t.Fatal("install.sh sets no base")
	}
	if got := string(m[1]) + "/"; got != releaseDownloads {
		t.Errorf("install.sh downloads from %s, the page from %s", got, releaseDownloads)
	}
}

// Installing looprail, in the guide, links each file of the latest release
// where the page does.
func TestSiteInstallGuideDownloadsFromTheRelease(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(siteRoot, "docs/guide/looprail-install.md"))
	if err != nil {
		t.Fatal(err)
	}
	files := releaseFiles(t)
	got := map[string]bool{}
	for _, m := range regexp.MustCompile(`\]\(([^)\s]+)\)`).FindAllStringSubmatch(string(b), -1) {
		file := m[1][strings.LastIndex(m[1], "/")+1:]
		if !files[file] {
			continue
		}
		got[file] = true
		if m[1] != releaseDownloads+file {
			t.Errorf("the guide links %s, the page %s", m[1], releaseDownloads+file)
		}
	}
	if !maps.Equal(got, files) {
		t.Errorf("the guide links %v, the release has %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(files)))
	}
}

// schemaID is the schema's $id. The site's address is its scheme and host,
// as the site serves the schema at its root.
func schemaID(t *testing.T) *url.URL {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(siteRoot, "looprail/looprail.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		ID string `json:"$id"`
	}
	if err := json.Unmarshal(b, &schema); err != nil {
		t.Fatal(err)
	}
	id, err := url.Parse(schema.ID)
	if err != nil {
		t.Fatalf("the schema's $id %q: %v", schema.ID, err)
	}
	return id
}

// The install command the page shows before its script names the host it
// is served from is on the site's address.
func TestSiteInstallCommandIsOnTheSite(t *testing.T) {
	id := schemaID(t)
	want := "curl -fsSL " + id.Scheme + "://" + id.Host + "/install.sh | sh"
	if !strings.Contains(sitePage(t), `<code id="install-cmd">`+want+"\n") {
		t.Errorf("the page's install command is not %q", want)
	}
}

// The schema's $id is a file at the root of an https site, named for the
// spec's major version, which is where looprail-site.nix puts the schema.
func TestSiteServesTheSchemasID(t *testing.T) {
	id := schemaID(t)
	if id.Scheme != "https" || id.Host == "" || id.User != nil || id.RawQuery != "" || id.Fragment != "" {
		t.Errorf("the schema's $id %s is not a plain https address", id)
	}
	if want := fmt.Sprintf("/looprail-%d.schema.json", spec.Current().Major); id.Path != want {
		t.Errorf("the schema's $id %s is not at %s on the site", id, want)
	}
}

// The mock's Trail tags its records as the run page's Trail does.
func TestSiteTrailTagsAreTheRunPages(t *testing.T) {
	trail := assetText(t, "gen/expert/trail/live-trail.js")
	table := regexp.MustCompile(`\bTAGS = \{([^}]*)\}`).FindStringSubmatch(trail)
	if table == nil {
		t.Fatal("the compiled live-trail.js has no TAGS")
	}
	tags := map[string]bool{"$": true, "tool": true}
	for _, m := range regexp.MustCompile(`\w+: '([^']+)'`).FindAllStringSubmatch(table[1], -1) {
		tags[m[1]] = true
	}
	used := regexp.MustCompile(`rec\('[\w-]+', '([^']+)'`).FindAllStringSubmatch(sitePage(t), -1)
	if len(used) == 0 {
		t.Fatal("the mock records nothing")
	}
	for _, m := range used {
		if !tags[m[1]] {
			t.Errorf("the mock tags a record %q, which the run page never shows", m[1])
		}
	}
}

func TestSiteMarkupIsBalanced(t *testing.T) {
	if where := unbalanced(sitePage(t)); where != "" {
		t.Error(where)
	}
}

// The page's own script and its browser test type-check against the
// declarations of escape.ts and kit.ts, whose compiled scripts it carries.
func TestSiteScriptsTypeCheck(t *testing.T) {
	tsc := lookTSC(t)
	scripts := inlineScripts.FindAllStringSubmatch(sitePage(t), -1)
	if len(scripts) == 0 {
		t.Fatal("the page has no script")
	}
	own := filepath.Join(t.TempDir(), "site-page.js")
	if err := os.WriteFile(own, []byte(scripts[len(scripts)-1][1]), 0o600); err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, d := range emitDeclarations(t, tsc) {
		for _, name := range siteKit {
			// gen/common/kit.js is declared in common/kit.d.ts.
			if strings.HasSuffix(filepath.ToSlash(d), strings.TrimSuffix(strings.TrimPrefix(name, "gen"), ".js")+".d.ts") {
				files = append(files, d)
			}
		}
	}
	if len(files) != len(siteKit) {
		t.Fatalf("tsc declared %d of the site's %d scripts", len(files), len(siteKit))
	}
	files = append(files, own, "testdata/site.js")
	if out, err := typeCheck(tsc, files); err != nil {
		t.Fatalf("tsc on the page's script: %v\n%s", err, out)
	}
}

// siteFrame holds the page in a frame of the phone's width, since a
// headless window is never narrower than 500 px, and passes its verdict up
// to the body browse reads.
const siteFrame = `<!DOCTYPE html><html><head><style>html, body { margin: 0 } iframe { border: 0; display: block }</style></head><body>
<iframe id="f" width="375" height="800" src="index.html?phone"></iframe>
<script>
setInterval(function () {
  var b = document.getElementById('f').contentDocument.body;
  if (b && b.dataset.failure) document.body.dataset.failure = b.dataset.failure;
  else if (b && b.dataset.test) document.body.dataset.test = b.dataset.test;
}, 50);
</script></body></html>`

// The page works in headless Chromium at a desktop's and a phone's width,
// light and dark, with reduced motion, and in a window tall enough to show
// several sections at once, served over HTTP as the site is: the ride, the
// eye, the scroll, the rebuilds, the mock with Pause, Resume and Kill, the
// theme button, the callouts, the TOML's colours and the layout, as
// testdata/site.js checks. The checks wait for the hero's tour, a whole loop
// of the mock and a ride to each chip, so they get a longer budget.
func TestSiteInTheBrowser(t *testing.T) {
	browserTest(t)
	script, err := os.ReadFile("testdata/site.js")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	page := strings.Replace(sitePage(t), "<head>", "<head><script>"+string(script)+"</script>", 1)
	for name, text := range map[string]string{"index.html": page, "frame.html": siteFrame} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	server := httptest.NewServer(http.FileServer(http.Dir(dir)))
	t.Cleanup(server.Close)
	cases := []struct {
		name, size, path string
		opts             []browsertest.Option
	}{
		{"1200-light", "1200,900", "index.html", nil},
		{"1200-dark", "1200,900", "index.html?dark", []browsertest.Option{browsertest.Dark}},
		{"375-light", "500,800", "frame.html", nil},
		{"375-dark", "500,800", "frame.html?dark", []browsertest.Option{browsertest.Dark}},
		{"reduced-motion", "1200,900", "index.html?reduced", []browsertest.Option{browsertest.ReducedMotion}},
		{"1200-tall", "1200,2057", "index.html", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := c.path
			if strings.HasPrefix(path, "frame.html?") {
				// The frame passes the query on to the page.
				frame := strings.Replace(siteFrame, "index.html?phone", "index.html?phone&"+strings.TrimPrefix(path, "frame.html?"), 1)
				name := "frame-" + c.name + ".html"
				if err := os.WriteFile(filepath.Join(dir, name), []byte(frame), 0o600); err != nil {
					t.Fatal(err)
				}
				path = name
			}
			browseWithin(t, 36*time.Second, c.size, server.URL+"/"+path, c.opts...)
		})
	}
}
