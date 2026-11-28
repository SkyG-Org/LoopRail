package browsertest

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestMain(m *testing.M) { os.Exit(Run(m)) }

// testPage writes a page whose script runs check once a timer of wait
// virtual time fires, and marks the body with what it found.
func testPage(t *testing.T, wait time.Duration, check string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "page.html")
	src := `<!doctype html><html><head><script>
addEventListener("load", () => setTimeout(() => {
  const fail = (function () {` + check + `})();
  if (fail) document.body.dataset.failure = fail; else document.body.dataset.test = "passed";
}, ` + strconv.FormatInt(wait.Milliseconds(), 10) + `));
</script></head><body><p>page</p></body></html>`
	if err := os.WriteFile(file, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	return "file://" + file
}

// A tab has the window height it asks for, its page the width, the media
// it emulates and no other, and runs a page's timers in virtual time: in real
// time, an hour's timer would outlast the test binary's timeout.
func TestBrowseEmulates(t *testing.T) {
	Chromium(t)
	t.Parallel()
	cases := []struct {
		name, size, check string
		opts              []Option
	}{
		{"phone", "390,844", `return outerHeight === 844 && innerWidth === 390 ? "" : "window height " + outerHeight + ", page width " + innerWidth;`, nil},
		{"light", "1440,1000", `return matchMedia("(prefers-color-scheme: dark)").matches || matchMedia("(prefers-reduced-motion: reduce)").matches ? "emulated" : "";`, nil},
		{"dark", "1200,900", `return matchMedia("(prefers-color-scheme: dark)").matches ? "" : "not dark";`, []Option{Dark}},
		{"still", "1200,900", `return matchMedia("(prefers-reduced-motion: reduce)").matches ? "" : "moves";`, []Option{ReducedMotion}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			out := Browse(t, time.Hour+time.Minute, c.size, testPage(t, time.Hour, c.check), c.opts...)
			if !strings.Contains(out, "<p>page</p>") {
				t.Errorf("the page reads %.200s", out)
			}
		})
	}
}

// Tabs of one profile share its storage, and tabs of two profiles do not.
func TestProfilesKeepTheirStorage(t *testing.T) {
	Chromium(t)
	t.Parallel()
	set := testPage(t, 15*time.Second, `localStorage.setItem("k", "v"); return "";`)
	got := testPage(t, 15*time.Second, `return localStorage.getItem("k") === "v" ? "" : "no k";`)
	none := testPage(t, 15*time.Second, `return localStorage.getItem("k") === null ? "" : "k leaked";`)
	p := NewProfile(t)
	p.Browse(t, 20*time.Second, "800,600", set)
	p.Browse(t, 20*time.Second, "800,600", got)
	Browse(t, 20*time.Second, "800,600", none)
}
