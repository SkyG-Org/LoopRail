package guide_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
	"github.com/SkyG-Org/Looprail/looprail/sitegen/sitetest"
)

func TestMain(m *testing.M) { os.Exit(browsertest.Run(m)) }

// checks runs before the page's own scripts, catches every error and
// console.error, and once the page loaded marks the body with what failed:
// an error, a search that finds nothing, a missing entry of the contents, a
// background of the wrong theme or code left uncoloured.
const checks = `<script>
(function () {
  var errors = [];
  addEventListener("error", function (e) { errors.push(String(e.message)); });
  var consoleError = console.error;
  console.error = function () {
    errors.push(Array.prototype.join.call(arguments, " "));
    consoleError.apply(console, arguments);
  };
  addEventListener("load", function () { setTimeout(function () {
    var fail = (function () {
      if (errors.length) return "errors: " + errors.join("; ");
      var q = document.getElementById("q");
      q.value = "validate";
      q.dispatchEvent(new Event("input"));
      var results = document.getElementById("results");
      if (results.hidden || !results.querySelector("a[role=option]")) return "the search finds nothing for validate";
      if (results.querySelector("a[role=option] .t").textContent !== "validate") return "the search's first result is " + results.querySelector("a[role=option]").textContent;
      if (!document.querySelector("#toc details.group a[href='#command-validate']")) return "the contents have no entry for validate";
      var dark = matchMedia("(prefers-color-scheme: dark)").matches;
      var bg = getComputedStyle(document.body).backgroundColor.match(/\d+/g).map(Number);
      var light = (bg[0] + bg[1] + bg[2]) / 3;
      if (dark ? light > 80 : light < 170) return "the background is rgb(" + bg + ") in the " + (dark ? "dark" : "light") + " theme";
      if (!document.querySelector("#content pre code .tk-s")) return "no code block holds a coloured string";
      if (!document.querySelector("#content pre .copy")) return "no code block has a copy button";
      return "";
    })();
    if (fail) document.body.dataset.failure = fail; else document.body.dataset.test = "passed";
  }, 500); });
})();
</script>`

// The page draws in light and in dark with no error, and its contents and
// search work.
func TestThePageWorksInABrowser(t *testing.T) {
	browsertest.Chromium(t)
	out := sitetest.Build(t, "")
	page := sitetest.Page(t, out, "guide/index.html")
	head := strings.Index(page, "<head>")
	if head < 0 {
		t.Fatal("the page has no <head>")
	}
	file := filepath.Join(out, "guide", "checked.html")
	page = page[:head+len("<head>")] + checks + page[head+len("<head>"):]
	if err := os.WriteFile(file, []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, theme := range []struct {
		name string
		opts []browsertest.Option
	}{{"light", nil}, {"dark", []browsertest.Option{browsertest.Dark}}} {
		t.Run(theme.name, func(t *testing.T) {
			browsertest.Browse(t, 5*time.Second, "1400,900", "file://"+file, theme.opts...)
		})
	}
}
