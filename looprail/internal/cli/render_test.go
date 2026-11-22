package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

const renderChildLooprail = `
[metadata]
spec_version = "0.1.0"
name = "child-check"
description = "Checks what the build left."

[[step.probe]]
kind = "shell"
description = "Probes the build."
run = ["echo probing"]

[step.probe.outputs]
report = { type = "string", description = "What the probe found." }

[[step.verdict]]
kind = "shell-gate"
description = "Judges the report."
needs = ["probe"]
run = ["test -n {{ steps.probe.outputs.report }}"]
accept_exit = [0, 3]
`

// writeRenderLooprail writes a parent with a gate, a loop back through
// on_fail, and a looprail step, with the child it runs beside it.
func writeRenderLooprail(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	child := filepath.Join(dir, "child.toml")
	writeFile(t, child, renderChildLooprail)
	writeFile(t, filepath.Join(dir, "review.md"), "Review {{ inputs.tag }}.\n")
	parent := filepath.Join(dir, "parent.toml")
	writeFile(t, parent, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "demo"
description = "A gate, a loop and a looprail step."

[inputs.static]
tag = { type = "string", min_length = 1, description = "The tag to build." }
deep = { type = "bool", default = false, description = "Whether to ship." }

[inputs.derived]
branch = "release/{{ inputs.tag }}"

[limits.shell]
max_parallel = 2

[[step.build]]
kind = "shell"
description = "Builds the tag."
run = ["make build"]

[step.build.outputs]
artifact = { type = "string", description = "What the build made." }

[[step.check]]
kind = "agent-gate"
description = "Reviews the build."
needs = ["build"]
agent = { command = ["claude-agent-acp"], model = "opus" }
brief = "review.md"
accept = "pass"
on_fail = "build"
max_loops = 3

[[step.checks]]
kind = "looprail"
description = "Runs the checks on what the build left."
looprail = %q
needs = ["check"]

[[step.ship]]
kind = "human"
description = "Ships the branch."
needs = ["checks"]
when = "{{ inputs.deep }}"
ask = "Ship {{ inputs.branch }}?"
`, relative(t, child)))
	return parent
}

func renderPage(t *testing.T, args ...string) string {
	t.Helper()
	code, out, errOut := runCLI(t, append([]string{"render", "--raw"}, args...)...)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	return out
}

// element returns the text of the element opening at the first match of
// open, up to the close tag that matches it.
func element(t *testing.T, page, open, tag string) string {
	t.Helper()
	start := strings.Index(page, open)
	if start < 0 {
		t.Fatalf("the page has no %s", open)
	}
	rest := page[start+len(open):]
	openTag, closeTag := "<"+tag, "</"+tag+">"
	for i, depth := 0, 1; ; {
		o, c := strings.Index(rest[i:], openTag), strings.Index(rest[i:], closeTag)
		if c < 0 {
			t.Fatalf("%s is never closed", open)
		}
		if o >= 0 && o < c {
			depth++
			i += o + len(openTag)
			continue
		}
		if depth--; depth == 0 {
			return rest[:i+c]
		}
		i += c + len(closeTag)
	}
}

var nodeRE = regexp.MustCompile(`(?s)<g class="node [^"]*" transform="translate\((\d+),(\d+)\)"[^>]*>.*?<text class="nname"[^>]*>([^<]*)</text>`)

// nodeLefts maps each box's step name to the left of the box, in the
// coordinates of the picture it is drawn in.
func nodeLefts(t *testing.T, page string) map[string]int {
	t.Helper()
	lefts := map[string]int{}
	for _, m := range nodeRE.FindAllStringSubmatch(page, -1) {
		var x int
		if _, err := fmt.Sscanf(m[1], "%d", &x); err != nil {
			t.Fatal(err)
		}
		lefts[m[3]] = x
	}
	return lefts
}

func TestRenderShowsEveryStepAndItsKind(t *testing.T) {
	page := renderPage(t, writeRenderLooprail(t))
	if !strings.HasPrefix(page, "<!DOCTYPE html>\n<html lang=\"en\">") {
		t.Errorf("the page does not start as an HTML document: %.60q", page)
	}
	if !strings.HasSuffix(strings.TrimRight(page, "\n"), "</html>") {
		t.Errorf("the page does not end as an HTML document: %.60q", page[max(len(page)-60, 0):])
	}
	for _, want := range []string{
		"demo", "A gate, a loop and a looprail step.",
		"build", "check", "checks", "ship", // the parent's steps
		"child-check", "probe", "verdict", // the child's name and steps
		"shell", "agent-gate", "looprail step", "human", "shell-gate", // every kind
		"tag", "string, min_length 1", "deep", "bool, default false", // the inputs
		"branch", "release/{{ inputs.tag }}", // the derived input
		"max_parallel", "claude-agent-acp", "model opus",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not show %q", want)
		}
	}
}

func TestRenderShowsTheGateTheLoopAndTheEdges(t *testing.T) {
	page := renderPage(t, writeRenderLooprail(t))
	for _, want := range []string{
		"accept", "pass", // the agent-gate's verdict
		"accept_exit", "<code>0</code>, <code>3</code>", // the shell-gate's exit codes
		"on_fail", "max_loops", "3", // the loop
		"when", "{{ inputs.deep }}",
		"a failure sends the run back to this step",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not show %q", want)
		}
	}
	// inputs -> build, build -> check, check -> checks, checks -> ship, and probe -> verdict
	// in the child.
	if got := strings.Count(page, `class="e needs"`); got != 5 {
		t.Errorf("%d needs edges, want 5", got)
	}
	if got := strings.Count(page, `class="e fail"`); got != 1 {
		t.Errorf("%d on_fail edges, want 1", got)
	}
	if !strings.Contains(page, ">on_fail x3<") {
		t.Error("the on_fail edge is not labelled with its max_loops")
	}
	lefts := nodeLefts(t, page)
	for _, pair := range [][2]string{{"build", "check"}, {"check", "checks"}, {"checks", "ship"}, {"probe", "verdict"}} {
		first, then := pair[0], pair[1]
		if lefts[first] >= lefts[then] {
			t.Errorf("%s (x %d) is not drawn left of %s (x %d)", first, lefts[first], then, lefts[then])
		}
	}
}

// writeAheadLooprail writes a looprail whose gate sends its rejection on
// to a later step, which then returns the run to the gate.
func writeAheadLooprail(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "review.md"), "Review the change.\n")
	file := filepath.Join(dir, "ahead.toml")
	writeFile(t, file, `
[metadata]
spec_version = "0.1.0"
name = "ahead"

[[step.code]]
kind = "shell"
description = "Builds the change."
run = ["make"]

[[step.review]]
kind = "agent-gate"
description = "Reviews the change."
needs = ["code"]
agent = { command = ["claude-agent-acp"] }
brief = "review.md"
accept = "accept"
on_fail = "push-fix"
max_loops = 2

[[step.push-fix]]
kind = "shell"
description = "Pushes a fix for what the review rejected."
needs = ["review"]
run = ["true"]

[[step.ship]]
kind = "shell"
description = "Ships the change."
needs = ["push-fix"]
run = ["true"]
`)
	return file
}

var failEdgeRE = regexp.MustCompile(`<path class="e fail" data-from="step-review" data-to="step-push-fix" d="M (-?\d+) [^"]* (-?\d+) (-?\d+)"`)

func TestRenderDrawsAGateThatSendsItsRejectionAhead(t *testing.T) {
	page := renderPage(t, writeAheadLooprail(t))
	lefts := nodeLefts(t, page)
	if lefts["review"] >= lefts["push-fix"] {
		t.Errorf("review (x %d) is not drawn left of push-fix (x %d)", lefts["review"], lefts["push-fix"])
	}
	m := failEdgeRE.FindStringSubmatch(page)
	if m == nil {
		t.Fatal("the page draws no on_fail edge from review to push-fix")
	}
	var from, to int
	if _, err := fmt.Sscanf(m[1]+" "+m[2], "%d %d", &from, &to); err != nil {
		t.Fatal(err)
	}
	if from >= to {
		t.Errorf("the on_fail edge runs from x %d to x %d, not left to right", from, to)
	}
	for _, want := range []string{">on_fail x2<", "a rejection goes on to this step, and the run then returns to the gate"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not show %q", want)
		}
	}
}

func TestRenderNestsTheChildUnderTheLooprailStep(t *testing.T) {
	page := renderPage(t, writeRenderLooprail(t))
	box := element(t, page, `<g class="node k-looprail nest"`, "g")
	for _, want := range []string{">probe<", ">verdict<"} {
		if !strings.Contains(box, want) {
			t.Errorf("the looprail step's box does not hold %q", want)
		}
	}
	if strings.Contains(box, ">ship<") {
		t.Error("the looprail step's box holds ship, which is not the child's")
	}
	run := element(t, page, `<article class="card k-looprail" id="step-checks"`, "article")
	for _, want := range []string{"child-check", "Runs the checks on what the build left.", `href="#step-checks.probe"`, "Open its first step"} {
		if !strings.Contains(run, want) {
			t.Errorf("the looprail step's card does not hold %q", want)
		}
	}
	verdict := element(t, page, `<article class="card k-shell-gate" id="step-checks.verdict"`, "article")
	for _, want := range []string{`<a href="#overview">demo</a>`, `<a href="#step-checks">checks (child-check)</a>`, "accept_exit"} {
		if !strings.Contains(verdict, want) {
			t.Errorf("the nested step's card does not hold %q", want)
		}
	}
	if strings.Contains(verdict, "make build") {
		t.Error("the nested step's card holds the parent's step")
	}
}

func TestRenderOutlineNestsTheChildSteps(t *testing.T) {
	page := renderPage(t, writeRenderLooprail(t))
	tree := element(t, page, `<ul class="tree">`, "ul")
	group := element(t, tree, `<li class="group" data-id="step-checks"`, "li")
	for _, want := range []string{`data-id="step-checks.probe"`, `data-id="step-checks.verdict"`} {
		if !strings.Contains(group, want) {
			t.Errorf("the outline does not hold %s under checks", want)
		}
	}
	for _, out := range []string{`data-id="step-build"`, `data-id="step-ship"`} {
		if strings.Contains(group, out) {
			t.Errorf("the outline holds %s under checks", out)
		}
		if !strings.Contains(tree, out) {
			t.Errorf("the outline does not hold %s", out)
		}
	}
}

// card returns the card of the step with the id.
func card(t *testing.T, page, id string) string {
	t.Helper()
	return element(t, page, `" id="`+id+`" data-order=`, "article")
}

var cardRE = regexp.MustCompile(`<article class="card [^"]*" id="([^"]*)" data-order="(\d+)"`)

// TestRenderStepsInTheOrderTheyRun checks the order the cards stand in,
// which is the order the stepper walks: by column, top to bottom within a
// column, with a looprail step's steps right after it.
func TestRenderStepsInTheOrderTheyRun(t *testing.T) {
	page := renderPage(t, writeRenderLooprail(t))
	var got []string
	for i, m := range cardRE.FindAllStringSubmatch(page, -1) {
		got = append(got, m[1])
		if m[2] != fmt.Sprint(i+1) {
			t.Errorf("card %s is numbered %s, want %d", m[1], m[2], i+1)
		}
	}
	want := []string{"step-inputs", "step-build", "step-check", "step-checks", "step-checks.probe", "step-checks.verdict", "step-ship"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("cards %v, want %v", got, want)
	}
}

func TestRenderDrawsAnInputsNode(t *testing.T) {
	page := renderPage(t, writeRenderLooprail(t))
	if !strings.Contains(page, `class="node k-inputs"`) {
		t.Error("the graph has no inputs node")
	}
	in := card(t, page, "step-inputs")
	for _, want := range []string{"<h3>Inputs</h3>", "tag", "branch"} {
		if !strings.Contains(in, want) {
			t.Errorf("the inputs card does not hold %q", want)
		}
	}
}

func TestRenderShowsTheDescriptions(t *testing.T) {
	page := renderPage(t, writeRenderLooprail(t))
	for id, want := range map[string]string{
		"step-build":          `<p class="desc">Builds the tag.</p>`,
		"step-checks.probe":   `<p class="desc">Probes the build.</p>`,
		"step-checks.verdict": `<p class="desc">Judges the report.</p>`,
		"step-ship":           `<p class="desc">Ships the branch.</p>`,
	} {
		if !strings.Contains(card(t, page, id), want) {
			t.Errorf("card %s does not show %s", id, want)
		}
	}
	overview := element(t, page, `<section class="overview" id="overview"`, "section")
	for _, want := range []string{"The tag to build.", "Whether to ship."} {
		if !strings.Contains(overview, want) {
			t.Errorf("the overview does not show the input description %q", want)
		}
	}
	build := card(t, page, "step-build")
	if !strings.Contains(build, "What the build made.") {
		t.Error("build's card does not show its output's description")
	}
	if !strings.Contains(page, "<title>build: Builds the tag.</title>") {
		t.Error("build's box does not carry its description as its title")
	}
}

func TestRenderShowsReadsAndUsedBy(t *testing.T) {
	page := renderPage(t, writeRenderLooprail(t))
	verdict := card(t, page, "step-checks.verdict")
	if !strings.Contains(verdict, `<a class="ref" href="#step-checks.probe"><code>steps.probe.outputs.report</code></a><span class="type">string</span><p class="idesc">What the probe found.</p>`) {
		t.Errorf("verdict does not read probe's report: %s", verdict)
	}
	probe := card(t, page, "step-checks.probe")
	if !strings.Contains(probe, `Used by <a href="#step-checks.verdict"><code>verdict</code></a>`) {
		t.Errorf("probe's report is not used by verdict: %s", probe)
	}
	ship := card(t, page, "step-ship")
	for _, want := range []string{
		`<a class="ref" href="#overview"><code>inputs.branch</code></a>`,
		`<a class="ref" href="#overview"><code>inputs.deep</code></a>`,
		"Whether to ship.",
	} {
		if !strings.Contains(ship, want) {
			t.Errorf("ship does not read %s", want)
		}
	}
	box := element(t, page, `<g class="node k-human"`, "g")
	if !strings.Contains(box, `data-reads="w1.branch w1.deep w1.tag "`) {
		t.Errorf("ship's box does not say it reads branch, deep and tag (through branch): %.200s", box)
	}
	build := card(t, page, "step-build")
	if !strings.Contains(build, "Used by no step.") || !strings.Contains(build, "Reads no input and no other step") {
		t.Error("build's card does not say that nothing reads its output and it reads nothing")
	}
}

var (
	// faviconRE is the page's icon, a data URL the page carries itself.
	faviconRE = regexp.MustCompile(`<link rel="icon" href="data:image/svg[^"]*">`)
	hrefRE    = regexp.MustCompile(`href="([^"]*)"`)
	idRE      = regexp.MustCompile(` id="([^"]*)"`)
	urlRE     = regexp.MustCompile(`url\(([^)]*)\)`)
)

func TestRenderIsSelfContained(t *testing.T) {
	selfContained(t, renderPage(t, writeRenderLooprail(t)))
}

// selfContained checks that the page reaches nothing outside itself, that
// its ids are unique and that every link and url() names one of them. Its
// icon is a data URL, so it reaches nothing either.
func selfContained(t *testing.T, page string) {
	t.Helper()
	if strings.Count(page, `<link rel="icon"`) != 1 || len(faviconRE.FindAllString(page, -1)) != 1 {
		t.Error("the page has not one icon, as a data URL")
	}
	page = faviconRE.ReplaceAllString(page, "")
	for _, bad := range []string{"http://", "https://", "<link", "<img", " src=", "@import"} {
		if strings.Contains(page, bad) {
			t.Errorf("the page reaches outside itself with %q", bad)
		}
	}
	if got := strings.Count(page, "<script"); got != 1 || !strings.Contains(page, "<script>document.documentElement") {
		t.Errorf("the page has %d scripts, want one inline script", got)
	}
	ids := map[string]bool{}
	for _, m := range idRE.FindAllStringSubmatch(page, -1) {
		if ids[m[1]] {
			t.Errorf("id %q is on more than one element", m[1])
		}
		ids[m[1]] = true
	}
	for _, m := range hrefRE.FindAllStringSubmatch(page, -1) {
		target, ok := strings.CutPrefix(m[1], "#")
		if !ok {
			t.Errorf("href %q leaves the page", m[1])
			continue
		}
		target, _, _ = strings.Cut(target, "~")
		if !ids[target] {
			t.Errorf("href %q points at no element of the page", m[1])
		}
	}
	markup := regexp.MustCompile(`(?s)<script>.*?</script>`).ReplaceAllString(page, "")
	for _, m := range urlRE.FindAllStringSubmatch(markup, -1) {
		target, ok := strings.CutPrefix(m[1], "#")
		if !ok || !ids[target] {
			t.Errorf("url(%s) is not an element of the page", m[1])
		}
	}
}

func TestRenderEscapesTheLooprailsText(t *testing.T) {
	wf := writeLooprail(t, `
[metadata]
spec_version = "0.1.0"
name = "escapes"
description = "<script>alert('x')</script> & <b>bold</b>"

[[step.a]]
kind = "shell"
description = "Ends the script: </script><script>alert(1)</script>"
run = ["echo '<not a tag>' && true"]
`)
	page := renderPage(t, wf)
	for _, bad := range []string{"<script>alert", "<b>bold", "<not a tag>"} {
		if strings.Contains(page, bad) {
			t.Errorf("the page holds %q unescaped", bad)
		}
	}
	if got := strings.Count(page, "<script"); got != 1 {
		t.Errorf("the page opens %d scripts, want only its own", got)
	}
	if got := strings.Count(page, "</script"); got != 1 {
		t.Errorf("the page closes %d scripts, want only its own", got)
	}
	for _, want := range []string{"&lt;script&gt;", "&amp;", "&lt;not a tag&gt;"} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not hold %q", want)
		}
	}
}

func TestRenderWritesTheFile(t *testing.T) {
	wf := writeRenderLooprail(t)
	out := filepath.Join(t.TempDir(), "page.html")
	code, stdout, errOut := runCLI(t, "render", "--out", out, wf)
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if stdout != "wrote "+out+"\n" {
		t.Errorf("stdout %q", stdout)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != renderPage(t, wf) {
		t.Error("the file and stdout do not hold the same page")
	}
}

// TestRenderReportsTheSameErrorsAsValidate keeps stdout for the page, so the
// errors go to stderr, and writes no file.
func TestRenderReportsTheSameErrorsAsValidate(t *testing.T) {
	wf := writeLooprail(t, strings.Replace(goodLooprail, "{{ inputs.who }}", "{{ inputs.tag }}", 1))
	_, wantOut, _ := runCLI(t, "validate", wf)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	out := filepath.Join(tmp, "p.html")
	for _, flags := range [][]string{nil, {"--raw"}, {"--out", out}} {
		code, stdout, errOut := runCLI(t, append(append([]string{"render"}, flags...), wf)...)
		if code != 2 {
			t.Errorf("%v: exit %d, want 2", flags, code)
		}
		if errOut != wantOut {
			t.Errorf("%v: stderr %q, want validate's %q", flags, errOut, wantOut)
		}
		if stdout != "" {
			t.Errorf("%v: stdout %q, want nothing", flags, stdout)
		}
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("render wrote %v for a file that does not load", left)
	}
	if code, _, errOut := runCLI(t, "render", filepath.Join(t.TempDir(), "missing.toml")); code != 2 || !strings.Contains(errOut, "is not valid:") {
		t.Errorf("a missing file: exit %d, stderr %q", code, errOut)
	}
}

func TestRenderReportsAChildsError(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "child.toml")
	writeFile(t, child, "[metadata]\nspec_version = \"0.1.0\"\ndescription = \"no name\"\n[[step.a]]\nkind = \"shell\"\nrun = [\"true\"]\n")
	wf := filepath.Join(dir, "parent.toml")
	writeFile(t, wf, "[metadata]\nspec_version = \"0.1.0\"\nname = \"parent\"\n\n[[step.run]]\nkind = \"looprail\"\ndescription = \"Runs run.\"\nlooprail = "+fmt.Sprintf("%q", relative(t, child))+"\n")
	code, _, errOut := runCLI(t, "render", wf)
	if code != 2 || !strings.Contains(errOut, ".looprail: ") || !strings.Contains(errOut, "\nmetadata.name: is required") {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

func TestRenderUsage(t *testing.T) {
	wf := writeRenderLooprail(t)
	for _, args := range [][]string{{"render", "a", "b"}, {"render", "--nope", "a"}, {"render", "--raw", "--out", filepath.Join(t.TempDir(), "p.html"), wf}} {
		if code, _, _ := runCLI(t, args...); code != 2 {
			t.Errorf("%v: exit %d", args, code)
		}
	}
}

// renderDefault runs render with no flags, the temp dir moved to a test dir
// and open replaced, so no browser starts.
func renderDefault(t *testing.T, wf string, h renderHooks) (int, string, string, string) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	var out, errOut bytes.Buffer
	code := renderCmd(context.Background(), []string{wf}, &out, &errOut, h)
	return code, out.String(), errOut.String(), tmp
}

func TestRenderOpensThePageFromTheTempDir(t *testing.T) {
	wf := writeRenderLooprail(t)
	var opened []string
	code, stdout, errOut, tmp := renderDefault(t, wf, renderHooks{
		open: func(path string) error { opened = append(opened, path); return nil },
	})
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if len(opened) != 1 {
		t.Fatalf("opened %v, want one page", opened)
	}
	path := opened[0]
	if filepath.Dir(path) != tmp || !strings.HasPrefix(filepath.Base(path), "looprail-demo-") || !strings.HasSuffix(path, ".html") {
		t.Errorf("the page is at %s, want looprail-demo-*.html in %s", path, tmp)
	}
	if stdout != "wrote "+path+"\n" {
		t.Errorf("stdout %q", stdout)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != renderPage(t, wf) {
		t.Error("the file and --raw do not hold the same page")
	}
}

func TestRenderServesThePageWhenNoBrowserOpens(t *testing.T) {
	wf := writeRenderLooprail(t)
	want := renderPage(t, wf)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	urls := make(chan string, 1)
	type result struct {
		code           int
		stdout, stderr string
	}
	done := make(chan result, 1)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	go func() {
		var out, errOut bytes.Buffer
		code := renderCmd(ctx, []string{wf}, &out, &errOut, renderHooks{
			open:    func(string) error { return errors.New("no browser here") },
			serving: func(url string) { urls <- url },
		})
		done <- result{code, out.String(), errOut.String()}
	}()
	var url string
	select {
	case url = <-urls:
	case r := <-done:
		t.Fatalf("render returned before serving: exit %d, stderr %q", r.code, r.stderr)
	case <-time.After(10 * time.Second):
		t.Fatal("render never served the page")
	}
	if !strings.HasPrefix(url, "http://127.0.0.1:") || !strings.HasSuffix(url, "/") {
		t.Errorf("url %q", url)
	}
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != want {
		t.Errorf("GET %s: %s, and the body is not the page", url, resp.Status)
	}
	select {
	case r := <-done:
		t.Fatalf("render stopped serving before Ctrl-C: exit %d", r.code)
	default:
	}
	cancel()
	var r result
	select {
	case r = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("render kept serving after the context ended")
	}
	if r.code != 0 {
		t.Errorf("exit %d, want 0", r.code)
	}
	if !strings.Contains(r.stderr, "could not open a browser: no browser here") {
		t.Errorf("stderr %q", r.stderr)
	}
	if !strings.Contains(r.stdout, "serving "+url) {
		t.Errorf("stdout %q does not give the url", r.stdout)
	}
}

func TestRenderRawAndOutWriteNoTempFile(t *testing.T) {
	wf := writeRenderLooprail(t)
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	out := filepath.Join(t.TempDir(), "page.html")
	for _, flags := range [][]string{{"--raw"}, {"--out", out}} {
		var stdout, errOut bytes.Buffer
		code := renderCmd(context.Background(), append(flags, wf), &stdout, &errOut, renderHooks{
			open: func(path string) error { t.Errorf("%v opened %s", flags, path); return nil },
		})
		if code != 0 {
			t.Errorf("%v: exit %d, stderr %q", flags, code, errOut.String())
		}
	}
	if left, _ := os.ReadDir(tmp); len(left) != 0 {
		t.Errorf("--raw or --out wrote %v to the temp dir", left)
	}
}

// TestRenderStepsTopToBottomInAColumn checks that within a column the
// stepper, the outline and the cards follow the boxes as drawn, which put
// a step beside the step it needs rather than in file order.
func TestRenderStepsTopToBottomInAColumn(t *testing.T) {
	page := renderPage(t, writeLooprail(t, `
[metadata]
spec_version = "0.1.0"
name = "columns"

[[step.a1]]
kind = "shell"
description = "First root."
run = ["true"]

[[step.a2]]
kind = "shell"
description = "Second root."
run = ["true"]

[[step.b]]
kind = "shell"
description = "Needs the second root."
needs = ["a2"]
run = ["true"]

[[step.c]]
kind = "shell"
description = "Needs the first root."
needs = ["a1"]
run = ["true"]
`))
	tops := map[string]int{}
	for _, m := range nodeRE.FindAllStringSubmatch(page, -1) {
		var y int
		fmt.Sscanf(m[2], "%d", &y)
		tops[m[3]] = y
	}
	if tops["c"] >= tops["b"] {
		t.Errorf("c (y %d) is not drawn above b (y %d), beside a1", tops["c"], tops["b"])
	}
	var cards []string
	for _, m := range cardRE.FindAllStringSubmatch(page, -1) {
		cards = append(cards, m[1])
	}
	want := []string{"step-a1", "step-a2", "step-c", "step-b"}
	if fmt.Sprint(cards) != fmt.Sprint(want) {
		t.Errorf("cards %v, want %v", cards, want)
	}
	tree := element(t, page, `<ul class="tree">`, "ul")
	var outline []string
	for _, m := range regexp.MustCompile(`<li data-id="([^"]*)"`).FindAllStringSubmatch(tree, -1) {
		outline = append(outline, m[1])
	}
	if fmt.Sprint(outline) != fmt.Sprint(want) {
		t.Errorf("outline %v, want %v", outline, want)
	}
}

// readsOf returns what the box of the step with the id says it reads.
func readsOf(t *testing.T, page, id string) string {
	t.Helper()
	m := regexp.MustCompile(`<g class="node[^"]*" transform="[^"]*" data-id="` + regexp.QuoteMeta(id) + `" data-reads="([^"]*)"`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no box %s", id)
	}
	return m[1]
}

// TestRenderReadersReachThroughDerivedInputs checks that a step reading
// an input a looprail step passes on counts as reading the parent's input, and
// every static input a derived one is made from, at any depth.
func TestRenderReadersReachThroughDerivedInputs(t *testing.T) {
	dir := t.TempDir()
	grand := filepath.Join(dir, "grand.toml")
	writeFile(t, grand, `
[metadata]
spec_version = "0.1.0"
name = "grand"
[inputs.static]
branch = { type = "string", description = "The branch." }
[[step.deepest]]
kind = "shell"
description = "Reads the branch two blocks down."
run = ["echo {{ inputs.branch }}"]
`)
	child := filepath.Join(dir, "child.toml")
	writeFile(t, child, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "kid"
[inputs.static]
branch = { type = "string", description = "The branch." }
[[step.far]]
kind = "shell"
description = "Reads the branch one block down."
run = ["echo {{ inputs.branch }}"]
[[step.deeper]]
kind = "looprail"
description = "Runs deeper."
looprail = %q
`, relative(t, grand)))
	parent := filepath.Join(dir, "parent.toml")
	writeFile(t, parent, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "par"
[inputs.static]
tag = { type = "string", description = "The tag." }
[inputs.derived]
branch = "r/{{ inputs.tag }}"
[[step.near]]
kind = "shell"
description = "Reads the branch."
run = ["echo {{ inputs.branch }}"]
[[step.kid]]
kind = "looprail"
description = "Runs kid."
looprail = %q
`, relative(t, child)))
	page := renderPage(t, parent)
	for id, want := range map[string]string{
		"step-near":               "w1.branch w1.tag ",
		"step-kid.far":            "w1.branch w1.tag w2.branch ",
		"step-kid.deeper.deepest": "w1.branch w1.tag w2.branch w3.branch ",
	} {
		if got := readsOf(t, page, id); got != want {
			t.Errorf("%s reads %q, want %q", id, got, want)
		}
	}
}

func TestRenderSaysWhereEachItemsInputComesFrom(t *testing.T) {
	dir := t.TempDir()
	child := filepath.Join(dir, "child.toml")
	writeFile(t, child, `
[metadata]
spec_version = "0.1.0"
name = "each"
[inputs.static]
name = { type = "string", description = "The name." }
mode = { type = "string", default = "fast", description = "The mode." }
item = { type = "string", default = "", description = "The item." }
`+"[[step.s]]\nkind = \"shell\"\ndescription = \"Runs.\"\nrun = [\"true\"]\n")
	parent := filepath.Join(dir, "parent.toml")
	writeFile(t, parent, fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "loop"
[[step.list]]
kind = "shell"
description = "Lists."
run = ["true"]
[step.list.outputs]
items = { type = "list", description = "The items." }
[[step.all]]
kind = "looprail"
description = "Runs all."
looprail = %q
needs = ["list"]
for_each = "{{ steps.list.outputs.items }}"
`, relative(t, child)))
	run := card(t, renderPage(t, parent), "step-all")
	for _, want := range []string{
		"Taken from the field name of each item that is an object holding it. Any other item fails its run, because the input is required.",
		"Taken from the field mode of each item that is an object holding it. Any other item leaves it at its default.",
		"An item that is not an object is passed as it is, and an object passes its field item. An object without the field leaves it at its default.",
	} {
		if !strings.Contains(run, want) {
			t.Errorf("the looprail step's card does not say %q", want)
		}
	}
}

// writeRenderFolder writes a folder of two looprails, main running sub,
// and returns it.
func writeRenderFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	sub := filepath.Join(dir, "sub.toml")
	writeFile(t, sub, renderChildLooprail)
	writeFile(t, filepath.Join(dir, "main.toml"), fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "main"
description = "Builds, then runs the checks."

[[step.build]]
kind = "shell"
description = "Builds."
run = ["make"]

[[step.checks]]
kind = "looprail"
description = "Runs checks."
looprail = %q
needs = ["build"]
`, relative(t, sub)))
	writeFile(t, filepath.Join(dir, "notes.md"), "Not a looprail.\n")
	return dir
}

func TestRenderFolderShowsEveryLooprail(t *testing.T) {
	page := renderPage(t, writeRenderFolder(t))
	selfContained(t, page)
	for _, want := range []string{
		`<section class="index" id="index"`, `<select id="picker"`,
		`<option value="main">main</option>`, `<option value="sub">child-check</option>`,
		`<div class="view" data-view="main" data-name="main">`, `<div class="view" data-view="sub" data-name="child-check">`,
		`<section class="overview" id="main"`, `<section class="overview" id="sub"`,
		`<a class="wf" href="#main~graph">`, `<a class="wf" href="#sub~graph">`,
		"Builds, then runs the checks.", "Checks what the build left.",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not hold %s", want)
		}
	}
	if strings.Contains(page, "notes") {
		t.Error("the page holds notes.md, which is not a looprail file")
	}
	for _, id := range []string{"main~build", "main~checks", "main~checks.probe", "sub~probe", "sub~verdict"} {
		card(t, page, id)
	}
	run := card(t, page, "main~checks")
	if !strings.Contains(run, `<a class="btn" href="#sub">Open this looprail</a>`) {
		t.Errorf("the looprail step's card does not link to its looprail's view: %s", run)
	}
	sub := element(t, page, `<section class="overview" id="sub"`, "section")
	if !strings.Contains(sub, `<h3>Run by</h3>`) || !strings.Contains(sub, `<a href="#main">main</a>, in its looprail step <a href="#main~checks"><code>checks</code></a>`) {
		t.Errorf("sub's overview does not say main runs it: %s", sub)
	}
	main := element(t, page, `<section class="overview" id="main"`, "section")
	if strings.Contains(main, "Run by") {
		t.Error("main's overview says something runs it")
	}
	index := element(t, page, `<section class="index" id="index"`, "section")
	if !strings.Contains(index, "Run by <code>main</code>") {
		t.Errorf("the index does not say main runs sub: %s", index)
	}
}

func TestRenderFolderListsAFileThatDoesNotLoad(t *testing.T) {
	dir := writeRenderFolder(t)
	writeFile(t, filepath.Join(dir, "broken.toml"), "[metadata]\nspec_version = \"0.1.0\"\nname = \"broken\"\n[[step.a]]\nkind = \"<shell>\"\ndescription = \"Breaks.\"\n")
	code, page, errOut := runCLI(t, "render", "--raw", dir)
	if code != 0 {
		t.Fatalf("exit %d, want 0 while two looprails render; stderr %q", code, errOut)
	}
	_, wantErr, _ := runCLI(t, "validate", filepath.Join(dir, "broken.toml"))
	if errOut != wantErr {
		t.Errorf("stderr %q, want validate's %q", errOut, wantErr)
	}
	selfContained(t, page)
	index := element(t, page, `<section class="index" id="index"`, "section")
	if !strings.Contains(index, "Does not load") || !strings.Contains(index, "broken.toml") {
		t.Errorf("the index does not list broken.toml as not loading: %s", index)
	}
	if strings.Contains(page, "<shell>") || !strings.Contains(index, "&lt;shell&gt;") {
		t.Errorf("the index does not show the error escaped: %s", index)
	}
	for _, want := range []string{`data-view="main"`, `data-view="sub"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not hold %s", want)
		}
	}
}

func TestRenderFolderWhereNothingLoads(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "a.toml"), "[metadata]\nspec_version = \"0.1.0\"\ndescription = \"no name\"\n")
	writeFile(t, filepath.Join(dir, "b.json"), "{")
	code, out, errOut := runCLI(t, "render", "--raw", dir)
	if code != 2 || out != "" {
		t.Errorf("exit %d, stdout %q, want 2 and nothing", code, out)
	}
	for _, want := range []string{"a.toml is not valid:", "b.json is not valid:", "no looprail file in " + dir + " loads"} {
		if !strings.Contains(errOut, want) {
			t.Errorf("stderr %q does not say %q", errOut, want)
		}
	}
}

func TestRenderEmptyFolder(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "README.md"), "Nothing here.\n")
	code, out, errOut := runCLI(t, "render", "--raw", dir)
	if code != 2 || out != "" || !strings.Contains(errOut, dir+" holds no looprail files") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestRenderWithNoArgumentDrawsTheProjectsLooprails(t *testing.T) {
	project := t.TempDir()
	writeFile(t, filepath.Join(project, ".agents", "looprails", "sub.toml"), renderChildLooprail)
	t.Chdir(project)
	code, page, errOut := runCLI(t, "render", "--raw")
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	if !strings.Contains(page, `data-name="child-check"`) {
		t.Errorf("the page does not hold the project's looprail")
	}
}

func TestRenderWithNoArgumentAndNoLooprailsFolderFails(t *testing.T) {
	t.Chdir(t.TempDir())
	code, out, errOut := runCLI(t, "render", "--raw")
	if code != 2 || out != "" || !strings.Contains(errOut, filepath.Join(".agents", "looprails")+" is not a folder here") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out, errOut)
	}
}

func TestRenderOpensAFolderFromTheTempDir(t *testing.T) {
	dir := writeRenderFolder(t)
	var opened string
	code, _, errOut, tmp := renderDefault(t, dir, renderHooks{
		open: func(path string) error { opened = path; return nil },
	})
	if code != 0 {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	want := "looprail-" + filepath.Base(dir) + "-"
	if filepath.Dir(opened) != tmp || !strings.HasPrefix(filepath.Base(opened), want) {
		t.Errorf("the page is at %s, want %s*.html in %s", opened, want, tmp)
	}
}

func TestRenderLeavesOutTheLiveParts(t *testing.T) {
	page := renderPage(t, writeRenderLooprail(t))
	for _, live := range []string{"data-path=", `id="runbar"`, `id="requests"`, "EventSource", "run --web"} {
		if strings.Contains(page, live) {
			t.Errorf("the static page holds %s, which only run --web serves", live)
		}
	}
}

// writeBriefLooprails writes a parent with an agent gate and a looprail
// step, and the child it runs, whose agent's brief sits in a folder
// beside it, and returns the folder of both.
func writeBriefLooprails(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "gate.md"), "Check {{ inputs.tag }} & say </pre><script>alert(1)</script>.\n")
	child := filepath.Join(dir, "review.toml")
	writeFile(t, filepath.Join(dir, "briefs", "judge.md"), "Judge {{ steps.prep.outputs.notes }}.\nSecond line.\n")
	writeFile(t, child, `
[metadata]
spec_version = "0.1.0"
name = "review"

[[step.prep]]
kind = "shell"
description = "Writes notes."
run = ["echo notes"]

[step.prep.outputs]
notes = { type = "string", description = "The notes." }

[[step.judge]]
kind = "agent"
description = "Judges the notes."
needs = ["prep"]
agent = { command = ["claude-agent-acp"] }
brief = "briefs/judge.md"
`)
	writeFile(t, filepath.Join(dir, "main.toml"), fmt.Sprintf(`
[metadata]
spec_version = "0.1.0"
name = "main"

[inputs.static]
tag = { type = "string", description = "The tag." }

[[step.gate]]
kind = "agent-gate"
description = "Checks the tag."
agent = { command = ["claude-agent-acp"] }
brief = "gate.md"
accept = "pass"

[[step.checks]]
kind = "looprail"
description = "Runs checks."
looprail = %q
needs = ["gate"]
`, relative(t, child)))
	return dir
}

func briefOf(t *testing.T, page, id string) string {
	t.Helper()
	c := card(t, page, id)
	if !strings.Contains(c, `<section class="sec brief">`) {
		t.Fatalf("the card of %s has no brief: %s", id, c)
	}
	return element(t, c, `<section class="sec brief">`, "section")
}

func TestRenderShowsEachStepsBrief(t *testing.T) {
	dir := writeBriefLooprails(t)
	page := renderPage(t, filepath.Join(dir, "main.toml"))
	selfContained(t, page)
	gate := briefOf(t, page, "step-gate")
	for _, want := range []string{
		`<p class="path">gate.md</p>`,
		"Check {{ inputs.tag }} &amp; say &lt;/pre&gt;&lt;script&gt;alert(1)&lt;/script&gt;.",
	} {
		if !strings.Contains(gate, want) {
			t.Errorf("the gate's brief does not hold %s: %s", want, gate)
		}
	}
	if got := strings.Count(page, "<script"); got != 1 {
		t.Errorf("the page opens %d scripts, want only its own", got)
	}
	judge := briefOf(t, page, "step-checks.judge")
	for _, want := range []string{`<p class="path">briefs/judge.md</p>`, "Judge {{ steps.prep.outputs.notes }}.\nSecond line.\n</pre>"} {
		if !strings.Contains(judge, want) {
			t.Errorf("the child's brief does not hold %q: %s", want, judge)
		}
	}
	for _, id := range []string{"step-checks", "step-checks.prep"} {
		if strings.Contains(card(t, page, id), "sec brief") {
			t.Errorf("%s has no brief, but its card shows one", id)
		}
	}
}

func TestRenderFolderShowsEachStepsBrief(t *testing.T) {
	dir := writeBriefLooprails(t)
	page := renderPage(t, dir)
	briefOf(t, page, "main~gate")
	for _, id := range []string{"main~checks.judge", "review~judge"} {
		if !strings.Contains(briefOf(t, page, id), "Judge {{ steps.prep.outputs.notes }}.") {
			t.Errorf("%s does not show its brief's text", id)
		}
	}
}
