package sitetest

import (
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
	"github.com/SkyG-Org/Looprail/looprail/sitegen/build"
	"github.com/SkyG-Org/Looprail/looprail/sitegen/linkcheck"
)

func TestMain(m *testing.M) {
	os.Exit(browsertest.Run(m))
}

// latest is the one request a page makes to another site.
const latest = "https://api.github.com/repos/SkyG-Org/LoopRail/releases/latest"

var (
	release = regexp.MustCompile(`<a class="ver" id="release"(?: href="([^"]*)")?>([^<]*)</a>`)
	github  = regexp.MustCompile(`(?s)<div class="tools" role="group"[^>]*>.*?</button>\s*<a class="btn github" href="([^"]*)" aria-label="GitHub"[^>]*>\s*<svg[^>]*aria-hidden="true"`)
)

func TestEveryPageShowsTheBuiltVersionAndTheGitHubLink(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ version, label, href string }{
		{"2026.12.7", "2026.12.7", build.Repo + "/releases/tag/looprail-2026.12.7"},
		{"", "dev", ""},
	} {
		out := Build(t, c.version)
		for _, name := range Pages {
			head := header.FindString(Page(t, out, name))
			if m := release.FindStringSubmatch(head); m == nil || m[2] != c.label || html.UnescapeString(m[1]) != c.href {
				t.Errorf("%s of the build %q: the release label is %q, want %s linking %q", name, c.version, m, c.label, c.href)
			}
			if m := github.FindStringSubmatch(head); m == nil || m[1] != build.Repo {
				t.Errorf("%s: no GitHub link to %s after the theme toggle: %q", name, build.Repo, m)
			}
		}
	}
}

func TestThePagesRequestNothingFromAnotherSiteButTheLatestRelease(t *testing.T) {
	t.Parallel()
	out := Build(t, "2026.12.7")
	site := linkcheck.Site{Pages: map[string][]byte{}}
	for _, name := range Pages {
		site.Pages[name] = []byte(Page(t, out, name))
	}
	// Only a link that leaves the site counts here: Home keeps the guide
	// anchors of site/index.html until a later task repoints them and turns
	// on the whole link check.
	for _, p := range linkcheck.Check(site, []string{latest}) {
		if strings.Contains(p.Link, "://") || strings.HasPrefix(p.Link, "//") {
			t.Error(p)
		}
	}
}

// harness runs first on every page the browser tests serve. It stands in
// for GitHub: fetch answers from window.testStub, "ok", "fail" (no answer)
// or "limited" (a 403), after 50ms, and notes what the header showed when the
// page asked. It keeps what the page logs. On the top page it then checks
// the header, opens docs/index.html in a frame, a second page of the same
// visit, and checks that one asked nothing.
const harness = `
(function () {
    "use strict";
    var top = window.top,
        fetches = (top.testFetches = top.testFetches || []),
        logs = (top.testLogs = top.testLogs || []),
        built = top.testBuilt,
        asked = null,
        stub = { version: "2027.1.2", url: "https://github.com/SkyG-Org/LoopRail/releases/tag/looprail-2027.1.2" };
    ["log", "info", "warn", "error", "debug"].forEach(function (k) {
        console[k] = function () {
            logs.push(k + ": " + Array.prototype.join.call(arguments, " "));
        };
    });
    window.addEventListener("error", function (e) { logs.push("error: " + e.message); });
    window.addEventListener("unhandledrejection", function (e) { logs.push("unhandled: " + e.reason); });
    window.fetch = function (url) {
        var label = document.getElementById("release");
        fetches.push(String(url));
        asked = {
            text: label && label.textContent,
            href: label && label.getAttribute("href"),
            height: document.querySelector("header.top").getBoundingClientRect().height,
        };
        return new Promise(function (resolve, reject) {
            setTimeout(function () {
                if (top.testStub === "fail") reject(new TypeError("Failed to fetch"));
                else if (top.testStub === "limited")
                    resolve(new Response('{"message":"API rate limit exceeded"}', { status: 403, headers: { "Content-Type": "application/json" } }));
                else
                    resolve(new Response(JSON.stringify({ tag_name: "looprail-" + stub.version, html_url: stub.url }), { status: 200, headers: { "Content-Type": "application/json" } }));
            }, 50);
        });
    };
    if (top !== window) return;

    function must(ok, message) {
        if (!ok) throw new Error(message);
    }
    function luminance(rgb) {
        var c = rgb.match(/[\d.]+/g).slice(0, 3).map(function (v) {
            v = v / 255;
            return v <= 0.04045 ? v / 12.92 : Math.pow((v + 0.055) / 1.055, 2.4);
        });
        return 0.2126 * c[0] + 0.7152 * c[1] + 0.0722 * c[2];
    }
    function contrast(a, b) {
        var x = luminance(a), y = luminance(b);
        return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
    }
    function label(doc, text, href, when) {
        var l = doc.getElementById("release");
        must(l.textContent === text && l.getAttribute("href") === href,
            when + ", the label shows " + l.textContent + " linking " + l.getAttribute("href") + ", want " + text + " linking " + href);
    }
    function checkHeader(after) {
        var header = document.querySelector("header.top"),
            l = document.getElementById("release"),
            logo = document.querySelector(".brand svg").getBoundingClientRect(),
            word = document.querySelector(".brand .nm").getBoundingClientRect(),
            box = l.getBoundingClientRect(),
            style = getComputedStyle(l),
            rem = parseFloat(getComputedStyle(document.documentElement).fontSize),
            height = header.getBoundingClientRect().height;
        must(fetches.length === 1 && fetches[0] === "` + latest + `", "the page asked " + JSON.stringify(fetches));
        must(asked !== null, "the page never asked GitHub");
        must(asked.text === built.version && asked.href === built.href,
            "before the answer, the label shows " + asked.text + " linking " + asked.href + ", want " + built.version + " linking " + built.href);
        label(document, after.version, after.url, "after the answer");
        must(logs.length === 0, "the page logged " + JSON.stringify(logs));
        must(height === asked.height, "the header is " + height + "px high after the answer and " + asked.height + "px before it");
        l.style.display = "none";
        var without = header.getBoundingClientRect().height;
        l.style.display = "";
        must(height === without, "the header is " + height + "px high with the label and " + without + "px without it");
        must(box.left >= logo.right && box.top >= word.top + word.height / 2 && box.bottom <= logo.bottom + 0.5,
            "the label is not under the wordmark, beside the logo: label " + JSON.stringify(box) + ", logo " + JSON.stringify(logo) + ", wordmark " + JSON.stringify(word));
        must(/monospace/.test(style.fontFamily) && style.fontWeight === "500" && Math.abs(parseFloat(style.fontSize) - 0.69 * rem) < 0.01,
            "the label's font is " + style.fontWeight + " " + style.fontSize + " " + style.fontFamily);
        var ratio = contrast(style.color, getComputedStyle(header).backgroundColor);
        must(ratio >= 4.5, "the label reads at " + ratio.toFixed(2) + ":1 on the header");
        var gh = document.querySelector("header .tools a.github");
        must(gh && gh.getAttribute("aria-label") === "GitHub" && gh.textContent.trim() === "",
            "the GitHub link's name is not GitHub");
        must(gh.previousElementSibling && gh.previousElementSibling.id === "theme-toggle", "the GitHub link is not next to the theme toggle");
        must(gh.tabIndex === 0, "the GitHub link is out of the tab order");
        gh.focus();
        must(document.activeElement === gh, "the GitHub link takes no focus");
        gh.blur();
    }
    function fail(e) {
        document.body.dataset.failure = e.message;
    }
    window.addEventListener("load", function () {
        setTimeout(function () {
            var after = top.testStub === "ok" ? stub : { version: built.version, url: built.href };
            try {
                checkHeader(after);
            } catch (e) {
                return fail(e);
            }
            var frame = document.createElement("iframe");
            frame.src = "docs/index.html";
            frame.addEventListener("load", function () {
                setTimeout(function () {
                    try {
                        must(fetches.length === 1, "the second page asked too: " + JSON.stringify(fetches));
                        label(frame.contentDocument, after.version, after.url, "on the second page");
                        must(logs.length === 0, "the second page logged " + JSON.stringify(logs));
                        document.body.dataset.test = "passed";
                    } catch (e) {
                        fail(e);
                    }
                }, 300);
            });
            document.body.appendChild(frame);
        }, 500);
    });
})();
`

// serve serves the build out with harness first in every page's head,
// GitHub's answer stub, and the built version and link as window.testBuilt.
func serve(t *testing.T, out, stub, version, href string) string {
	t.Helper()
	var built struct {
		Version string  `json:"version"`
		Href    *string `json:"href"`
	}
	built.Version = version
	if href != "" {
		built.Href = &href
	}
	b, _ := json.Marshal(built)
	s, _ := json.Marshal(stub)
	scripts := "<script>window.testStub = " + string(s) + "; window.testBuilt = " + string(b) + ";</script><script>" + harness + "</script>"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" || strings.HasSuffix(r.URL.Path, "/") {
			name = path.Join(name, "index.html")
		}
		page, err := os.ReadFile(filepath.Join(out, filepath.FromSlash(name)))
		if err != nil || !filepath.IsLocal(filepath.FromSlash(name)) {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write([]byte(strings.Replace(string(page), "<head>", "<head>"+scripts, 1)))
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/"
}

// TestTheReleaseLabelShowsTheLatestRelease loads Home with GitHub's answer
// stubbed. The label shows the built version until the answer, then the
// answer's, or the built version still when GitHub fails or refuses, with
// nothing logged and the header no taller. A second page of the visit asks
// GitHub nothing. The label reads at 4.5:1, and the GitHub link has its name
// and takes focus, in light and dark, wide and narrow.
func TestTheReleaseLabelShowsTheLatestRelease(t *testing.T) {
	browsertest.Chromium(t)
	t.Parallel()
	href := build.Repo + "/releases/tag/looprail-2026.12.7"
	builds := map[string]string{"2026.12.7": Build(t, "2026.12.7"), "": Build(t, "")}
	for _, c := range []struct {
		name, version, stub, size string
		dark                      bool
	}{
		{"light wide", "2026.12.7", "ok", "1280,800", false},
		{"dark wide", "2026.12.7", "ok", "1280,800", true},
		{"light narrow", "2026.12.7", "ok", "390,800", false},
		{"dark narrow", "2026.12.7", "ok", "390,800", true},
		{"GitHub fails", "2026.12.7", "fail", "1280,800", false},
		{"GitHub refuses", "2026.12.7", "limited", "390,800", true},
		{"dev build", "", "ok", "1280,800", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			label, link := c.version, href
			if c.version == "" {
				label, link = "dev", ""
			}
			var opts []browsertest.Option
			if c.dark {
				opts = append(opts, browsertest.Dark)
			}
			browsertest.Browse(t, 5*time.Second, c.size, serve(t, builds[c.version], c.stub, label, link), opts...)
		})
	}
}
