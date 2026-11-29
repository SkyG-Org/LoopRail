package lrinfo

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/render/browsertest"
)

func TestMain(m *testing.M) { os.Exit(browsertest.Run(m)) }

// A code block names its language once: on the figure while it fits, and on
// the region a keyboard scrolls while it does not, also after it stops.
func TestACodeBlockIsNamedOnce(t *testing.T) {
	browsertest.Chromium(t)
	t.Parallel()
	block := func(id, body string) string {
		return "<div id=\"" + id + "\">" + CodeOpen("toml") + body + CodeClose("toml") + "</div>"
	}
	html := Page(Doc{Title: "t", Brand: "b", Blocks: []Block{{
		ID: "s", Title: "S",
		HTML: block("short", "a = 1") + block("long", "a = \""+strings.Repeat("x", 600)+"\""),
	}}})
	check := `<script>
addEventListener("load", () => setTimeout(() => {
  const named = (id) => Array.from(document.querySelectorAll("#" + id + ", #" + id + " *"))
    .filter((n) => n.getAttribute("aria-label") === "TOML code").map((n) => n.tagName.toLowerCase());
  const fail = (function () {
    let got = named("short").join();
    if (got !== "figure") return "the short block is named on " + got;
    got = named("long").join();
    if (got !== "pre") return "the scrolling block is named on " + got;
    if (document.querySelector("#long pre").getAttribute("role") !== "region") return "the scrolling block is no region";
    document.querySelector("#long pre").style.whiteSpace = "pre-wrap";
    document.querySelector("#long pre").style.wordBreak = "break-all";
    dispatchEvent(new Event("resize"));
    got = named("long").join();
    if (got !== "figure") return "the block that stopped scrolling is named on " + got;
    return "";
  })();
  if (fail) document.body.dataset.failure = fail; else document.body.dataset.test = "passed";
}, 1000));
</script>
</body>`
	file := filepath.Join(t.TempDir(), "page.html")
	if err := os.WriteFile(file, []byte(strings.Replace(html, "</body>", check, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	browsertest.Browse(t, 5*time.Second, "800,600", "file://"+file)
}
