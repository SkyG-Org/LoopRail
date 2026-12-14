package simple

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/SkyG-Org/Looprail/looprail/internal/front/model"
	"github.com/SkyG-Org/Looprail/looprail/internal/protocol/events"
)

// handler is a tag with an event handler, as onerror.
var handler = regexp.MustCompile(`<[^>]*\son[a-z]+=`)

// Prose is rendered with no raw HTML, no script and no link to anything
// but the web, mail and the page; raw HTML shows as the text it is.
func TestMarkdownLetsNoHTMLThrough(t *testing.T) {
	for _, in := range []string{
		"<script>alert(1)</script>",
		"Look: <script>alert(1)</script>",
		`<img src=x onerror="alert(1)">`,
		`Look: <img src=x onerror="alert(1)">`,
		"[x](javascript:alert(1))",
		"[x](data:text/html,<script>alert(1)</script>)",
		`<a href="javascript:alert(1)">x</a>`,
		`Look: <a href="https://evil.example">x</a>`,
		"![x](https://evil.example/x.png)",
		"Look: &lt;b&gt;bold&lt;/b&gt;",
		`Look: \<b>bold\</b>`,
	} {
		for _, got := range []string{string(md(in)), string(mdInline(in))} {
			low := strings.ToLower(got)
			for _, bad := range []string{"<script", "<img", `href="javascript:`, `href="data:`, "<a href=\"https://evil"} {
				if strings.Contains(low, bad) {
					t.Errorf("%q renders %q, which holds %s", in, got, bad)
				}
			}
			if handler.MatchString(low) {
				t.Errorf("%q renders %q, a tag with a handler", in, got)
			}
		}
		if strings.ContainsAny(plain(in), "<>") {
			t.Errorf("%q strips to %q", in, plain(in))
		}
	}
	if got := plain("See ![the logo](https://example.com/x.png) here."); got != "See here." {
		t.Errorf("an image strips to %q, although the body drops it", got)
	}
	for in, want := range map[string]string{
		"Use <T> generics on Vec<String>, then `git show <short commit>`.": "Use ‹T› generics on Vec‹String›, then git show ‹short commit›.",
		"<name>\n\nis yours.":     "‹name› is yours.",
		"Keep<!-- a note --> it.": "Keep it.",
		`Go <a id="x"></a>there.`: "Go there.",
	} {
		if got := plain(in); got != want {
			t.Errorf("%q strips to %q, not to %q as the body shows it", in, got, want)
		}
	}
	if got := string(md("<script>alert(1)</script>")); !strings.Contains(got, "&lt;script&gt;") {
		t.Errorf("raw HTML is not shown as text: %q", got)
	}
	if got := string(md("See [the run](https://example.com/run) and <https://example.com>.")); strings.Count(got, `rel="noopener noreferrer" target="_blank"`) != 2 {
		t.Errorf("a link opens in the same tab: %q", got)
	}
	if got := string(md("[x](relative/path)")); strings.Contains(got, "<a") {
		t.Errorf("a relative link is kept: %q", got)
	}
	if got := string(md("one\ntwo")); got != "<p>one<br>\ntwo</p>\n" {
		t.Errorf("a line break is not kept as one: %q", got)
	}
}

// The triage question of Planned Next (Simple) is one clean line wherever
// the page says it: the Now strip and what the page announces. A step's
// description renders in its Steps panel, its heading, list and code.
func TestMarkdownIsRenderedAndStripped(t *testing.T) {
	ask := "# Planned Next (Simple) triage\n\n## Ready\n\n- #876 Make `--web2` render markdown\n- #877 Keep the *clock* still\n\n" +
		strings.Repeat("Each ticket above is ready to start. ", 12) + "\nApprove?"
	v := viewOf(t, "", &events.Question{Event: "question", ID: "q1", Ask: ask, Choices: []string{"yes", "no"},
		Failure: &events.Failure{Summary: "The **tests** failed.", Error: "# not a heading `x`", Output: "## not a heading either"}})
	if v.Now.Sub != "Planned Next (Simple) triage" {
		t.Errorf("the Now strip says %q", v.Now.Sub)
	}
	u, err := UpdateOf(v)
	if err != nil {
		t.Fatal(err)
	}
	if u.Asking != "Planned Next (Simple) triage" {
		t.Errorf("the page announces %q", u.Asking)
	}
	run := model.New()
	run.Apply(&events.Design{Event: "design", Looprail: "demo", Steps: []events.DesignStep{
		{Step: "build", Kind: "shell", Description: ask},
	}})
	b, err := Page(Build(Input{Run: run, Now: time.Now(), Pin: "build"}))
	if err != nil {
		t.Fatal(err)
	}
	page := string(b)
	for _, want := range []string{
		`<h3 id="q-planned-next-simple-triage">Planned Next (Simple) triage</h3>`,
		`<h4 id="q-ready">Ready</h4>`,
		"<li>#876 Make <code>--web2</code> render markdown</li>",
		"<em>clock</em>",
		"ready to start.<br>\nApprove?",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page holds no %s", want)
		}
	}
}
