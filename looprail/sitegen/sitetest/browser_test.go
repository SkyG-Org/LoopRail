package sitetest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
	"github.com/SkyG-Org/Looprail/looprail/sitegen/build"
)

// phoneFrame holds the page its fragment names in a frame of a phone's
// width, since a headless window is never narrower than 500 px, and passes
// the page's verdict up to the body browsertest reads.
const phoneFrame = `<!DOCTYPE html><html><head><style>html, body { margin: 0 } iframe { border: 0; display: block }</style></head><body>
<iframe id="f" width="375" height="800"></iframe>
<script>
var f = document.getElementById('f');
f.src = location.hash.slice(1);
setInterval(function () {
  var b = f.contentDocument && f.contentDocument.body;
  if (b && b.dataset.failure) document.body.dataset.failure = b.dataset.failure;
  else if (b && b.dataset.test) document.body.dataset.test = b.dataset.test;
}, 50);
</script></body></html>`

// serveSite serves the build out over HTTP, as the site is, with head(name)
// put first in the head of the page at name, and phone.html, which shows
// the path its fragment names in a frame of a phone's width.
func serveSite(t *testing.T, out string, head func(name string) string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		if r.URL.Path == "/phone.html" {
			w.Write([]byte(phoneFrame))
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" || strings.HasSuffix(r.URL.Path, "/") {
			name = path.Join(name, "index.html")
		}
		page, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(name)))
		if err != nil || !filepath.IsLocal(filepath.FromSlash(name)) {
			http.NotFound(w, r)
			return
		}
		w.Write([]byte(strings.Replace(string(page), "<head>", "<head>"+head(name), 1)))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

// testVersion is the version the browser tests build the site with.
const testVersion = "2026.12.7"

// guarded is what serveSite puts first on every page a browser test serves
// but the header's: a policy that blocks every request to another site, the
// built version as window.testBuilt and testdata/guard.js, then the
// testdata scripts the page's name, as Pages names it, maps to.
func guarded(t *testing.T, scripts map[string][]string) func(string) string {
	t.Helper()
	guard := testdata(t, "guard.js")
	b, err := json.Marshal(map[string]string{"version": testVersion, "href": build.Repo + "/releases/tag/looprail-" + testVersion})
	if err != nil {
		t.Fatal(err)
	}
	policy := `<meta http-equiv="Content-Security-Policy" content="default-src 'self' data: blob: 'unsafe-inline'">`
	head := policy + "<script>window.testBuilt = " + string(b) + ";</script><script>" + guard + "</script>"
	own := map[string]string{}
	for name, files := range scripts {
		for _, f := range files {
			own[name] += "<script>" + testdata(t, f) + "</script>"
		}
	}
	return func(name string) string { return head + own[name] }
}

// testdata is the text of testdata/name. No script may hold </script.
func testdata(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.ToLower(string(b)), "</script") {
		t.Fatalf("testdata/%s holds </script", name)
	}
	return string(b)
}

// widths are the windows every page is opened in: a desktop's and a
// phone's, light and dark, and with reduced motion. path makes the URL of
// the page at name, its query telling testdata/pages.js what the tab
// emulates.
var widths = []struct {
	name, size, query string
	phone             bool
	opts              []browsertest.Option
}{
	{"1280-light", "1280,900", "", false, nil},
	{"1280-dark", "1280,900", "?dark", false, []browsertest.Option{browsertest.Dark}},
	{"1280-reduced-motion", "1280,900", "?reduced", false, []browsertest.Option{browsertest.ReducedMotion}},
	{"375-light", "500,800", "?phone", true, nil},
	{"375-dark", "500,800", "?phone&dark", true, []browsertest.Option{browsertest.Dark}},
	{"375-reduced-motion", "500,800", "?phone&reduced", true, []browsertest.Option{browsertest.ReducedMotion}},
}

// at is the URL of the page at name on the site at base, as widths' w
// opens it.
func at(base, name, query string, phone bool) string {
	if phone {
		return base + "phone.html#/" + name + query
	}
	return base + name + query
}

// TestEveryPageInTheBrowser opens each page of a release build in headless
// Chromium, served over HTTP, at each of widths. testdata/pages.js checks
// that the header and the footer hold Home, Docs, Cheatsheet and Spec, the
// brand reads Looprails and links Home, the header holds the GitHub link,
// the version label shows the built version, the rails are drawn behind the
// page and code is highlighted with no tokeniser script; testdata/guard.js,
// that the page throws, rejects and logs nothing and requests nothing from
// another site but GitHub's latest release, which it answers.
func TestEveryPageInTheBrowser(t *testing.T) {
	browsertest.Chromium(t)
	t.Parallel()
	scripts := map[string][]string{}
	for _, name := range Pages {
		scripts[name] = []string{"pages.js"}
	}
	base := serveSite(t, Build(t, testVersion), guarded(t, scripts))
	for _, name := range Pages {
		for _, w := range widths {
			t.Run(name+"/"+w.name, func(t *testing.T) {
				t.Parallel()
				browsertest.Browse(t, 10*time.Second, w.size, at(base, name, w.query, w.phone), w.opts...)
			})
		}
	}
}
